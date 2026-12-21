// Package agent implements the headless agent loop: it drives a Provider,
// executes tool calls, and emits AgentEvents. Ported from pi
// packages/agent/src/agent-loop.ts, keeping event names and ordering 1:1.
package agent

import (
	"context"
	"fmt"
	"time"

	"github.com/AlvinPlayz23/myagent/internal/agent/compaction"
	"github.com/AlvinPlayz23/myagent/internal/llm"
	"github.com/AlvinPlayz23/myagent/internal/tools"
	"github.com/AlvinPlayz23/myagent/internal/types"
)

// EventSink receives every AgentEvent emitted by the loop, in order.
type EventSink func(context.Context, types.AgentEvent) error

// EventHook decorates an EventSink. The plugin hook layer implements it so
// session lifecycle hooks observe exactly the events the UI sees, without
// internal/agent importing internal/plugin (which would be an import cycle).
type EventHook interface {
	// WrapSink returns a sink that observes events and forwards them to inner.
	WrapSink(inner EventSink) EventSink
}

// MessageQueue supplies steering (mid-turn) and follow-up (post-stop) messages.
// Implementations must be safe for the loop to poll between turns. A nil
// MessageQueue means no queued messages.
type MessageQueue interface {
	// Steering returns messages to inject before the next assistant response.
	Steering() []types.Message
	// FollowUp returns messages to process after the agent would otherwise stop.
	FollowUp() []types.Message
}

// Config bundles the dependencies a single agent run needs.
type Config struct {
	Provider           llm.Provider
	Model              llm.Model
	Registry           *tools.Registry
	SystemPrompt       string
	Temperature        *float64
	MaxTokens          *int
	Effort             llm.Effort
	Queue              MessageQueue // optional
	CompactionSettings compaction.Settings
	// MaxBackgroundTasks bounds outstanding background tool tasks (running or
	// undelivered) per run. Nonpositive means DefaultMaxBackgroundTasks.
	MaxBackgroundTasks int
	// Hooks, when non-nil, decorates the event sink (session.start,
	// prompt.submit, session.end). Tool hooks are applied to the registry
	// instead; see plugin.WrapHooks.
	Hooks EventHook
}

// Loop is a reusable agent driver over a fixed Config and conversation.
// A Loop has a single owner: Run/Messages/Compact must not be called
// concurrently on the same Loop.
type Loop struct {
	cfg      Config
	messages []types.Message
	emit     EventSink
	sched    *backgroundScheduler // set only for the duration of Run
	ended    bool                 // agent_end was emitted for the current Run
}

// New creates a Loop seeded with prior conversation messages (may be nil).
func New(cfg Config, history []types.Message, emit EventSink) *Loop {
	msgs := make([]types.Message, len(history))
	copy(msgs, history)
	if cfg.Hooks != nil && emit != nil {
		if wrapped := cfg.Hooks.WrapSink(emit); wrapped != nil {
			emit = wrapped
		}
	}
	return &Loop{cfg: cfg, messages: msgs, emit: emit}
}

// Messages returns the full conversation accumulated so far.
func (l *Loop) Messages() []types.Message { return l.messages }

// Run drives the agent to completion for the given prompts. It mirrors pi's
// runAgentLoop: emit agent_start/turn_start, the prompt messages, then the
// tool-call loop, finishing with agent_end. On an early exit (abort or error)
// background completions still waiting to be delivered are flushed to history
// and the event stream first. Returns the messages produced during this run
// (prompts + assistant + tool results + any flushed completions).
func (l *Loop) Run(ctx context.Context, prompts []types.Message) (produced []types.Message, _ error) {
	// Background tasks are owned by this run: cancelled and joined on every
	// exit path so none can outlive it or leak into a later Run.
	l.sched = newBackgroundScheduler(ctx, l.cfg.MaxBackgroundTasks)
	l.ended = false
	defer func() {
		// Safety net for the exit paths that never reach agent_end (abort,
		// sink failure, panic): the launch acknowledgement promised every task
		// a report, so nothing undelivered may be dropped. runLoop already
		// drained ahead of its own agent_end, so this is a no-op there.
		l.drainCompletions(ctx, &produced)
		l.sched = nil
		if l.ended {
			return
		}
		// Abort and early provider errors skip the normal end event, but
		// session.end hooks (logs, notifications, cleanup) must still fire
		// exactly once. The run context is usually dead here, so the final emit
		// gets a non-cancellable, time-bounded context.
		endCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), drainTimeout)
		defer cancel()
		_ = l.emitEnd(endCtx)
	}()

	// Heal interruption damage from a prior aborted run before the next
	// provider request: normalize legacy abort texts and strip unpairable
	// partial calls in place, and repair non-tail dangling pairs in memory.
	// Tail repairs (insertion at the end of history) are emitted below so
	// they persist; middle repairs cannot be represented as append-only
	// session writes, so they stay in-memory and are re-applied on resume.
	l.normalizeAbortHistory()
	l.dropOrphanToolResults()
	l.repairDanglingMiddle()

	if err := l.emit(ctx, types.AgentEvent{Type: types.EventAgentStart}); err != nil {
		return produced, err
	}
	if err := l.emit(ctx, types.AgentEvent{Type: types.EventTurnStart}); err != nil {
		return produced, err
	}

	// Synthesize results for tool calls dangling at the tail of history
	// (abort during streaming, or the emit race). Emitted before the new
	// prompts so persisted order stays [assistant, results, user] — the
	// order strict providers require.
	if err := l.repairDanglingTail(ctx, &produced); err != nil {
		return produced, err
	}

	for i := range prompts {
		l.messages = append(l.messages, prompts[i])
		produced = append(produced, prompts[i])
	}
	for i := range prompts {
		p := prompts[i]
		if err := l.emit(ctx, types.AgentEvent{Type: types.EventMessageStart, Message: &p}); err != nil {
			return produced, err
		}
		if err := l.emit(ctx, types.AgentEvent{Type: types.EventMessageEnd, Message: &p}); err != nil {
			return produced, err
		}
	}

	if err := l.runLoop(ctx, &produced, true); err != nil {
		return produced, err
	}
	return produced, nil
}

// emitMessageLocked emits message_start/message_end for a message whose
// persistence the loop's history depends on: an assistant tool-call turn or a
// tool result. History is appended by the caller only after these emits
// succeed, while the sinks (TUI runner, server session) persist the message
// BEFORE forwarding it — so if a cancel lands mid-emit, the sink may already
// have written the message to the session file while reporting the cancelled
// context back. Treating that error as fatal would leave the session file and
// in-memory history diverged: a persisted tool result with no matching
// assistant call (strict Responses-API providers reject the next request
// with "No function call found for function call output with call_id …"),
// or a dangling assistant call with missing results.
//
// The first pair rides the run context. If it fails while the run is aborted,
// the pair is retried once on a non-cancellable, time-bounded context (the
// same pattern drainCompletions uses) and the caller proceeds on success:
// after an abort no further provider request is made in this run, and the
// healed history is what the next run sends. A failure on a live context is a
// genuine persistence failure and stays fatal, so history only ever contains
// messages the sink accepted.
func (l *Loop) emitMessageLocked(ctx context.Context, msg *types.Message) error {
	return l.emitMessageLockedFrom(ctx, msg, false)
}

// emitMessageLockedFrom is emitMessageLocked for a stream that already
// emitted message_start: the start must not be repeated (a second start with
// a now-final message would paint a duplicate transcript block), so only the
// end is (re-)emitted. The retry re-emits just the end as well — a sink that
// persisted on the first attempt may persist again on the retry, which is
// harmless next to losing the message from history. When alreadyStarted is
// false the full pair is emitted, exactly as emitMessageLocked.
func (l *Loop) emitMessageLockedFrom(ctx context.Context, msg *types.Message, alreadyStarted bool) error {
	if l.emit == nil {
		return nil
	}
	emitEnd := func(ectx context.Context) error {
		if !alreadyStarted {
			if err := l.emit(ectx, types.AgentEvent{Type: types.EventMessageStart, Message: msg}); err != nil {
				return err
			}
		}
		return l.emit(ectx, types.AgentEvent{Type: types.EventMessageEnd, Message: msg})
	}
	if err := emitEnd(ctx); err != nil {
		if !runWasAborted(ctx) {
			return err
		}
		retryCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), drainTimeout)
		defer cancel()
		return emitEnd(retryCtx)
	}
	return nil
}

// emitEnd emits the terminal agent_end event at most once per Run. The defer in
// Run uses it as a safety net for abort/error exits; normal paths call it
// directly so they still get the sink's error.
func (l *Loop) emitEnd(ctx context.Context) error {
	if l.ended {
		return nil
	}
	l.ended = true
	if l.emit == nil {
		return nil
	}
	return l.emit(ctx, types.AgentEvent{Type: types.EventAgentEnd, Messages: l.messages})
}

// runLoop is the shared inner driver. Ported from pi runLoop.
func (l *Loop) runLoop(ctx context.Context, produced *[]types.Message, firstTurn bool) error {
	pending := l.steering()

outer:
	for {
		hasMoreToolCalls := true

		for hasMoreToolCalls || len(pending) > 0 || l.hasReadyCompletions() {
			if !firstTurn {
				if err := l.emit(ctx, types.AgentEvent{Type: types.EventTurnStart}); err != nil {
					return err
				}
			} else {
				firstTurn = false
			}

			// Inject pending (steering/follow-up) messages before responding.
			if len(pending) > 0 {
				for i := range pending {
					m := pending[i]
					if err := l.emit(ctx, types.AgentEvent{Type: types.EventMessageStart, Message: &m}); err != nil {
						return err
					}
					if err := l.emit(ctx, types.AgentEvent{Type: types.EventMessageEnd, Message: &m}); err != nil {
						return err
					}
					l.messages = append(l.messages, m)
					*produced = append(*produced, m)
				}
				pending = nil
			}

			// Inject finished background tasks (after steering, never inside a
			// tool batch or during a provider stream).
			if err := l.injectCompletions(ctx, produced); err != nil {
				return err
			}

			// Compact immediately before every provider request. In particular,
			// this runs after an assistant tool-call and all of its tool results
			// have been appended, keeping that exchange intact before the next
			// model request can exceed the context window.
			if err := l.maybeCompact(ctx); err != nil {
				return err
			}

			message, err := l.streamAssistant(ctx)
			if err != nil {
				return err
			}
			l.messages = append(l.messages, message)
			*produced = append(*produced, message)

			if message.StopReason == types.StopError || message.StopReason == types.StopAborted {
				msg := message
				if err := l.emit(ctx, types.AgentEvent{Type: types.EventTurnEnd, Message: &msg}); err != nil {
					return err
				}
				l.drainCompletions(ctx, produced)
				return l.emitEnd(ctx)
			}

			toolCalls := message.ToolCalls()
			var toolResults []types.Message
			hasMoreToolCalls = false
			if len(toolCalls) > 0 {
				var terminate bool
				if message.StopReason == types.StopLength {
					toolResults, terminate, err = l.failTruncatedToolCalls(ctx, toolCalls)
				} else {
					toolResults, terminate, err = l.executeToolCalls(ctx, toolCalls)
				}
				for i := range toolResults {
					l.messages = append(l.messages, toolResults[i])
					*produced = append(*produced, toolResults[i])
				}
				if err != nil {
					return err
				}
				hasMoreToolCalls = !terminate
			}

			msg := message
			if err := l.emit(ctx, types.AgentEvent{Type: types.EventTurnEnd, Message: &msg, ToolResults: toolResults}); err != nil {
				return err
			}
			// Tool cancellation is terminal. Tool-result messages above are kept so
			// the assistant's tool calls remain structurally paired in persisted
			// context, but they must never trigger another provider request.
			if runWasAborted(ctx) {
				return ctx.Err()
			}

			pending = l.steering()
		}

		// Agent would stop. Check for follow-up messages, then wait for any
		// background tasks still running (idle, no provider calls) until a
		// completion or queued input resumes the run.
		for {
			if steer := l.steering(); len(steer) > 0 {
				pending = steer
				continue outer
			}
			if followUp := l.followUp(); len(followUp) > 0 {
				pending = followUp
				continue outer
			}
			running, ready := l.schedState()
			if ready > 0 {
				continue outer
			}
			if running == 0 {
				break outer
			}
			if err := l.waitIdle(ctx); err != nil {
				return err
			}
		}
	}

	// Reaching here means no worker is running and done is empty (see the idle loop
	// above), so this drain is a no-op today. It is kept so "agent_end is the last
	// event and its Messages snapshot is complete" holds by construction rather than
	// by an argument about the idle loop's exit conditions.
	l.drainCompletions(ctx, produced)
	return l.emitEnd(ctx)
}

// streamAssistant runs a single provider stream, emitting message_* events and
// returning the final assistant Message. Ported from pi streamAssistantResponse.
func (l *Loop) streamAssistant(ctx context.Context) (types.Message, error) {
	req := llm.Request{
		SystemPrompt: l.cfg.SystemPrompt,
		Messages:     l.messages,
		Tools:        l.providerTools(),
		Temperature:  l.cfg.Temperature,
		MaxTokens:    l.cfg.MaxTokens,
		Effort:       l.cfg.Effort,
	}

	events, err := l.cfg.Provider.Stream(ctx, l.cfg.Model, req)
	if err != nil {
		return types.Message{}, err
	}

	var final *types.Message
	started := false
	for ev := range events {
		switch ev.Type {
		case "start":
			started = true
			if ev.Partial != nil {
				if err := l.emit(ctx, types.AgentEvent{Type: types.EventMessageStart, Message: ev.Partial}); err != nil {
					return types.Message{}, err
				}
			}
		case "done":
			final = ev.Message
		case "error":
			final = ev.Error
		case "retry":
			// Transient failure; the provider will re-issue the request. Surface
			// it as a retry event and keep consuming — no message state changes.
			// The cause is forwarded so UIs can show it on expand.
			retryErr := ""
			if ev.Error != nil {
				retryErr = ev.Error.ErrorMessage
			}
			if err := l.emit(ctx, types.AgentEvent{
				Type:        types.EventRetry,
				Attempt:     ev.Attempt,
				MaxAttempts: ev.MaxAttempts,
				RetryError:  retryErr,
			}); err != nil {
				return types.Message{}, err
			}
		default:
			// Streaming deltas: forward as message_update carrying the raw event.
			evCopy := ev
			if err := l.emit(ctx, types.AgentEvent{
				Type:                  types.EventMessageUpdate,
				AssistantMessageEvent: &evCopy,
				Message:               ev.Partial,
			}); err != nil {
				return types.Message{}, err
			}
		}
	}

	if final == nil {
		// Provider closed the channel without a terminal event: synthesize.
		final = &types.Message{
			Role:         types.RoleAssistant,
			StopReason:   types.StopError,
			ErrorMessage: "stream ended without a terminal event",
			Timestamp:    time.Now().UnixMilli(),
		}
	}
	// Mint IDs for tool calls the gateway never identified BEFORE the final
	// message_end persists this turn: the sink writes the session file inside
	// the emit, so minting afterwards would leave the persisted assistant
	// carrying an empty call_id while its tool results carry the minted IDs —
	// the exact orphan the next request would be rejected for.
	*final = ensureToolCallIDs(*final)
	if !started {
		if err := l.emitMessageLocked(ctx, final); err != nil {
			return types.Message{}, err
		}
	} else if err := l.emitMessageLockedFrom(ctx, final, true); err != nil {
		return types.Message{}, err
	}
	return *final, nil
}

// executeToolCalls runs each tool call sequentially in call order, emitting
// tool_execution_* events and building toolResult messages. Ported from pi
// executeToolCallsSequential.
func (l *Loop) executeToolCalls(ctx context.Context, toolCalls []types.ContentBlock) ([]types.Message, bool, error) {
	var results []types.Message
	allTerminate := len(toolCalls) > 0
	for _, tc := range toolCalls {
		// Once cancellation is observed, do not announce or execute this or any
		// later tool. We still append an interrupted result below so persisted
		// history keeps every assistant tool call structurally paired and valid
		// when the session is resumed.
		abortedBeforeStart := runWasAborted(ctx)
		if !abortedBeforeStart {
			if err := l.emit(ctx, types.AgentEvent{
				Type:       types.EventToolExecutionStart,
				ToolCallID: tc.ID,
				ToolName:   tc.Name,
				Args:       tc.Arguments,
			}); err != nil && !runWasAborted(ctx) {
				return results, false, err
			}
		}

		var result *types.ToolResult
		var isError bool
		if abortedBeforeStart {
			result, isError = types.TextResult(InterruptedText, nil), true
		} else {
			result, isError = l.runTool(ctx, tc)
		}

		if !abortedBeforeStart {
			if err := l.emit(ctx, types.AgentEvent{
				Type:       types.EventToolExecutionEnd,
				ToolCallID: tc.ID,
				ToolName:   tc.Name,
				Result:     result,
				IsError:    isError,
			}); err != nil && !runWasAborted(ctx) {
				return results, false, err
			}
		}

		msg := l.toolResultMessage(tc, result, isError)
		if err := l.emitMessageLocked(ctx, &msg); err != nil {
			return results, false, err
		}
		results = append(results, msg)

		if !result.Terminate {
			allTerminate = false
		}
	}
	return results, allTerminate, nil
}

// runTool validates and executes a single tool call, converting a returned
// error into an error ToolResult. Ported from pi prepareToolCall +
// executePreparedToolCall. A panicking tool is recovered and reported as an
// error result: model-controlled arguments must never crash the process.
func (l *Loop) runTool(ctx context.Context, tc types.ContentBlock) (result *types.ToolResult, isError bool) {
	tool := l.cfg.Registry.Get(tc.Name)
	if tool == nil {
		return types.TextResult(fmt.Sprintf("Tool %s not found", tc.Name), nil), true
	}
	if ctx.Err() != nil {
		return types.TextResult(InterruptedText, nil), true
	}
	defer func() {
		if r := recover(); r != nil {
			result = types.TextResult(fmt.Sprintf("Tool %s panicked: %v", tc.Name, r), nil)
			isError = true
		}
	}()
	if bg, ok := tool.(BackgroundTool); ok && l.sched != nil {
		task, err := bg.PrepareBackground(ctx, tc.ID, tc.Arguments, l.cfg)
		if err == nil {
			var ack *types.ToolResult
			if ack, err = l.sched.start(task); err == nil {
				return ack, false
			}
		}
		if ctx.Err() != nil {
			return types.TextResult(InterruptedText, nil), true
		}
		return types.TextResult(err.Error(), nil), true
	}
	result, err := tool.Execute(ctx, tc.ID, tc.Arguments)
	if err != nil {
		// Aborted mid-execution: the tool returns the cancelled context
		// (bash keeps partial output + status, others return the raw ctx
		// error). Show the model interruption text instead - bash-style
		// tools keep their partial output with only the status swapped.
		if ctx.Err() != nil || isAbortText(err.Error()) {
			return types.TextResult(interruptedTextForError(err.Error()), nil), true
		}
		return types.TextResult(err.Error(), nil), true
	}
	if result == nil {
		result = types.TextResult("", nil)
	}
	return result, false
}

// failTruncatedToolCalls rejects every tool call from a length-truncated
// message. Ported from pi failToolCallsFromTruncatedMessage.
func (l *Loop) failTruncatedToolCalls(ctx context.Context, toolCalls []types.ContentBlock) ([]types.Message, bool, error) {
	var results []types.Message
	for _, tc := range toolCalls {
		// A cancelled run must not strand the batch: every call still gets
		// its interrupted result below so persisted history stays paired.
		if err := l.emit(ctx, types.AgentEvent{
			Type:       types.EventToolExecutionStart,
			ToolCallID: tc.ID,
			ToolName:   tc.Name,
			Args:       tc.Arguments,
		}); err != nil && !runWasAborted(ctx) {
			return results, false, err
		}
		result := types.TextResult(fmt.Sprintf(
			"Tool call %q was not executed: the response hit the output token limit, so its arguments "+
				"may be truncated. Re-issue the tool call with complete arguments.", tc.Name), nil)
		if err := l.emit(ctx, types.AgentEvent{
			Type:       types.EventToolExecutionEnd,
			ToolCallID: tc.ID,
			ToolName:   tc.Name,
			Result:     result,
			IsError:    true,
		}); err != nil && !runWasAborted(ctx) {
			return results, false, err
		}
		msg := l.toolResultMessage(tc, result, true)
		if err := l.emitMessageLocked(ctx, &msg); err != nil {
			return results, false, err
		}
		results = append(results, msg)
	}
	return results, false, nil
}

// toolResultMessage builds a toolResult Message. Ported from pi
// createToolResultMessage.
func (l *Loop) toolResultMessage(tc types.ContentBlock, result *types.ToolResult, isError bool) types.Message {
	content := result.Content
	if content == nil {
		content = []types.ContentBlock{}
	}
	return types.Message{
		Role:       types.RoleToolResult,
		ToolCallID: tc.ID,
		ToolName:   tc.Name,
		Content:    content,
		Details:    result.Details,
		IsError:    isError,
		Timestamp:  time.Now().UnixMilli(),
	}
}

// providerTools converts the registry into provider-facing tool definitions.
func (l *Loop) providerTools() []llm.Tool {
	if l.cfg.Registry == nil {
		return nil
	}
	var out []llm.Tool
	for _, t := range l.cfg.Registry.All() {
		out = append(out, llm.Tool{
			Name:        t.Name(),
			Description: t.Description(),
			Parameters:  t.Parameters(),
		})
	}
	return out
}

func (l *Loop) steering() []types.Message {
	if l.cfg.Queue == nil {
		return nil
	}
	return l.cfg.Queue.Steering()
}

func (l *Loop) hasReadyCompletions() bool {
	_, ready := l.schedState()
	return ready > 0
}

func (l *Loop) schedState() (running, ready int) {
	if l.sched == nil {
		return 0, 0
	}
	return l.sched.state()
}

// drainTimeout bounds the final delivery of background completions. The drain
// has to outlive a cancelled run context, but it must not be able to wedge the
// run goroutine forever when an event consumer has gone away: the sinks block
// on an unbounded channel send, so a missing consumer would otherwise hang the
// run long after the work it was waiting on finished.
const drainTimeout = 5 * time.Second

// drainCompletions closes the scheduler and delivers every report it still
// holds. close() cancels and joins the workers, so done is final by the time
// the drain starts: no report can be lost, and none can be delivered twice.
// Calling it more than once is safe — the scheduler close is idempotent and the
// second drain finds done empty.
//
// Every caller must run it before emitting EventAgentEnd: agent_end is
// terminal, so a report delivered after it would arrive out of order and would
// be missing from agent_end's Messages snapshot.
//
// The drain uses a non-cancellable, time-bounded context. The run context is
// normally already dead here, and both the TUI runner and the server session
// drop events on a cancelled context, so WithoutCancel is what makes the
// reports reach history at all; the timeout restores the bound that dropping
// cancellation would otherwise remove. A sink failure can no longer be reported
// to the caller, so reports that cannot be delivered stay lost.
func (l *Loop) drainCompletions(ctx context.Context, produced *[]types.Message) {
	if l.sched == nil {
		return
	}
	l.sched.close()
	drainCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), drainTimeout)
	defer cancel()
	_ = l.injectCompletions(drainCtx, produced)
}

// injectCompletions commits each ready completion: message_start/end are
// emitted first and the message is appended and marked delivered only after
// both succeed. A sink failure is terminal for the run.
//
// A report its own task suppresses is dropped instead of emitted, but is still
// marked delivered: the task is over either way, and leaving it queued would
// keep the scheduler pinned at its task limit for the rest of the run.
func (l *Loop) injectCompletions(ctx context.Context, produced *[]types.Message) error {
	if l.sched == nil {
		return nil
	}
	for _, c := range l.sched.ready() {
		if c.task.Suppress != nil && c.task.Suppress(c.msg) {
			l.sched.delivered()
			continue
		}
		msg := c.msg
		if err := l.emit(ctx, types.AgentEvent{Type: types.EventMessageStart, Message: &msg}); err != nil {
			return err
		}
		if err := l.emit(ctx, types.AgentEvent{Type: types.EventMessageEnd, Message: &msg}); err != nil {
			return err
		}
		l.messages = append(l.messages, msg)
		*produced = append(*produced, msg)
		l.sched.delivered()
	}
	return nil
}

// waitIdle blocks until a background completion, queued input, or
// cancellation. Wakes are hints; callers re-poll. Non-wakeable queues are
// polled on a slow ticker.
func (l *Loop) waitIdle(ctx context.Context) error {
	var queueWake <-chan struct{}
	var poll <-chan time.Time
	if wq, ok := l.cfg.Queue.(WakeableMessageQueue); ok && wq != nil {
		queueWake = wq.Wake()
	} else if l.cfg.Queue != nil {
		t := time.NewTicker(250 * time.Millisecond)
		defer t.Stop()
		poll = t.C
	}
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-l.sched.wake():
	case <-queueWake:
	case <-poll:
	}
	return nil
}

func (l *Loop) followUp() []types.Message {
	if l.cfg.Queue == nil {
		return nil
	}
	return l.cfg.Queue.FollowUp()
}

// maybeCompact checks whether the conversation is nearing the context window
// and, if so, runs auto-compaction: older history is summarized by the same
// provider/model (with a dedicated summarization prompt, no tools) and
// replaced by [summary message] + [recent messages]. Ported from pi's
// compaction trigger in agent-loop.ts.
//
// On success, l.messages is replaced in place and a compaction_end event is
// emitted (carrying the summary message and the cut point). On failure, the
// history is left untouched and no compaction_end is emitted — the run
// continues with the full history. Compaction is skipped silently when there
// is nothing safe to summarize.
func (l *Loop) maybeCompact(ctx context.Context) error {
	_, err := l.compact(ctx, false)
	return err
}

// Compact forcibly summarizes older conversation history. Unlike automatic
// compaction, it skips the context-window threshold but still requires a safe
// compaction boundary.
func (l *Loop) Compact(ctx context.Context) (bool, error) {
	return l.compact(ctx, true)
}

func (l *Loop) compact(ctx context.Context, force bool) (bool, error) {
	s := l.cfg.CompactionSettings
	if l.cfg.Provider == nil {
		if force {
			return false, fmt.Errorf("compaction requires an LLM provider")
		}
		return false, nil
	}
	if !force && !s.Enabled {
		return false, nil
	}

	est := compaction.EstimateContextTokens(l.messages)
	if !force && !compaction.ShouldCompact(est.Tokens, compaction.ContextWindow, s) {
		return false, nil
	}

	prep, ok := compaction.PrepareCompaction(l.messages, s)
	if !ok {
		return false, nil // nothing safe to summarize
	}

	if err := l.emit(ctx, types.AgentEvent{
		Type:       types.EventCompactionStart,
		Compaction: &types.CompactionInfo{TokensBefore: est.Tokens},
	}); err != nil {
		return false, err
	}

	result, err := compaction.Compact(ctx, l.cfg.Provider, l.cfg.Model, prep)
	if err != nil {
		// Compaction failed: leave history untouched and continue. The next
		// provider request may overflow, but we prefer that over corrupting
		// the conversation with a partial/missing summary.
		if force {
			return false, err
		}
		return false, nil
	}

	summaryMsg := compaction.BuildSummaryMessage(result.Summary, time.Now().UnixMilli())

	// Replace history: [summary] + [kept messages].
	l.messages = append([]types.Message{summaryMsg}, l.messages[result.FirstKeptIndex:]...)

	if err := l.emit(ctx, types.AgentEvent{
		Type:    types.EventCompactionEnd,
		Message: &summaryMsg,
		Compaction: &types.CompactionInfo{
			Summary:        result.Summary,
			FirstKeptIndex: result.FirstKeptIndex,
			TokensBefore:   result.TokensBefore,
			TokensAfter:    result.TokensAfter,
			ReadFiles:      result.Details.ReadFiles,
			ModifiedFiles:  result.Details.ModifiedFiles,
		},
	}); err != nil {
		return false, err
	}

	return true, nil
}
