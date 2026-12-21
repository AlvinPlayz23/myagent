// Package core implements the transport-agnostic session-manager for
// myagent's server mode. It wraps agent.Loop instances with per-run
// lifecycle, JSONL persistence, and an event channel, without knowing
// anything about WebSockets or JSON-RPC — transports (ws today, possibly ACP
// later) call the same Manager/ServerSession API.
package core

import (
	"context"
	"errors"
	"sync"
	"time"

	"github.com/AlvinPlayz23/myagent/internal/agent"
	"github.com/AlvinPlayz23/myagent/internal/llm"
	"github.com/AlvinPlayz23/myagent/internal/session"
	"github.com/AlvinPlayz23/myagent/internal/titlegen"
	"github.com/AlvinPlayz23/myagent/internal/tools"
	"github.com/AlvinPlayz23/myagent/internal/types"
)

// Sentinel errors mapped to JSON-RPC application codes by transports.
var (
	ErrBusy       = errors.New("session is busy with an active run")
	ErrNotRunning = errors.New("session has no active run")
	ErrNotFound   = errors.New("session not found")
	ErrNotOwner   = errors.New("session is owned by another connection")
	ErrClosed     = errors.New("session is closed")
)

// Event flows out of a ServerSession's Events() channel. Exactly one of
// AgentEvent (a streamed agent event) or Done (run completion, with Err set
// on failure) is populated.
type Event struct {
	SessionID  string
	AgentEvent *types.AgentEvent
	Done       bool
	Err        error
}

// eventBufferSize matches the TUI runner's generously-buffered event channel
// so streaming deltas rarely block the loop goroutine.
const eventBufferSize = 1024

// ServerSession wraps one persisted conversation and at most one active agent
// run. All exported methods are safe for concurrent use.
type ServerSession struct {
	id      string
	baseCtx context.Context // manager lifetime; cancels runs on shutdown

	mu        sync.Mutex
	sess      *session.Session
	history   []types.Message
	queue     *agent.Queue
	cfg       agent.Config
	modelID   string // "provider/model-id" for client display
	cwd       string
	running   bool
	cancelRun context.CancelFunc
	// activeProfile and disabledTools track the last-applied /profile and
	// /tools state so later changes can be re-composed (profile allowlist
	// first, disabled filter last).
	activeProfile string
	disabledTools []string
	owner         string // connection id; "" = unowned
	closed        bool

	events  chan Event
	closeCh chan struct{}
}

// newServerSession builds a session wrapper over an open session file.
func newServerSession(baseCtx context.Context, sess *session.Session, cfg agent.Config, modelID, cwd string) *ServerSession {
	queue := agent.NewQueue()
	cfg.Queue = queue
	return &ServerSession{
		id:      sess.ID(),
		baseCtx: baseCtx,
		sess:    sess,
		history: append([]types.Message(nil), sess.Messages()...),
		queue:   queue,
		cfg:     cfg,
		modelID: modelID,
		cwd:     cwd,
		events:  make(chan Event, eventBufferSize),
		closeCh: make(chan struct{}),
	}
}

// ID returns the session id.
func (s *ServerSession) ID() string { return s.id }

// Cwd returns the session's working directory.
func (s *ServerSession) Cwd() string { return s.cwd }

// ModelID returns the "provider/model-id" ref currently configured.
func (s *ServerSession) ModelID() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.modelID
}

// Model returns the current resolved model metadata.
func (s *ServerSession) Model() llm.Model {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.cfg.Model
}

// Config returns a snapshot of the session's agent config (used by the
// subagent tool to inherit the live model, effort and tools).
func (s *ServerSession) Config() agent.Config {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.cfg
}

// Effort returns the reasoning effort currently configured for the session.
func (s *ServerSession) Effort() llm.Effort {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.cfg.Effort
}

// Events returns the session's event stream. The channel is never closed;
// consumers should also select on a shutdown signal of their own.
func (s *ServerSession) Events() <-chan Event { return s.events }

// Messages returns a copy of the persisted conversation (kept in sync with
// the loop's history via per-message appends).
func (s *ServerSession) Messages() []types.Message {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]types.Message(nil), s.sess.Messages()...)
}

// ContextSnapshot returns the current model, effective config, and transcript
// from one session-lock interval.
func (s *ServerSession) ContextSnapshot() (string, agent.Config, []types.Message) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.modelID, s.cfg, append([]types.Message{}, s.sess.Messages()...)
}

// Running reports whether an agent run is in flight.
func (s *ServerSession) Running() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.running
}

// Prompt starts an agent run for the given user text. It returns immediately;
// progress streams through Events() and completion is signaled with a Done
// event. Returns ErrBusy if a run is already active.
func (s *ServerSession) Prompt(text string) error {
	return s.PromptContent([]types.ContentBlock{types.TextBlock(text)})
}

// PromptContent starts an agent run with text and/or image content.
func (s *ServerSession) PromptContent(content []types.ContentBlock) error {
	message := userMessageContent(content)
	titleText := messageText(message)
	if titleText == "" {
		titleText = "Image attachment"
	}
	return s.startRun(func(loop *agent.Loop, runCtx context.Context) error {
		_, err := loop.Run(runCtx, []types.Message{message})
		return err
	}, titleText)
}

// Compact starts a forced compaction run. Like Prompt it returns immediately;
// compaction_start/compaction_end events and a final Done event stream
// through Events(). Returns ErrBusy if a run is active.
func (s *ServerSession) Compact() error {
	return s.startRun(func(loop *agent.Loop, runCtx context.Context) error {
		compacted, err := loop.Compact(runCtx)
		if err != nil {
			return err
		}
		if !compacted {
			return errors.New("there is not enough conversation history to compact")
		}
		return nil
	})
}

// startRun spawns the run goroutine shared by Prompt and Compact, mirroring
// tui/runner.run: build a fresh Loop over the current history, stream events
// through the sink, and persist messages/compactions as they complete.
func (s *ServerSession) startRun(action func(*agent.Loop, context.Context) error, initialPrompt ...string) error {
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return ErrClosed
	}
	if s.running {
		s.mu.Unlock()
		return ErrBusy
	}
	runCtx, cancel := context.WithCancel(s.baseCtx)
	s.running = true
	s.cancelRun = cancel
	history := s.history
	cfg := s.cfg
	needsTitle := len(s.history) == 0 && s.sess.Title() == "new" && len(initialPrompt) == 1
	prompt := ""
	if needsTitle {
		prompt = initialPrompt[0]
	}
	s.mu.Unlock()

	go func() {
		defer cancel()
		if needsTitle {
			titleCtx, titleCancel := context.WithTimeout(runCtx, 4*time.Second)
			title, titleErr := titlegen.Generate(titleCtx, cfg.Provider, cfg.Model, prompt)
			titleCancel()
			if titleErr == nil {
				s.mu.Lock()
				_ = s.sess.SetGeneratedTitle(title)
				s.mu.Unlock()
			}
		}
		sink := func(sctx context.Context, ev types.AgentEvent) error {
			// Persist messages/compactions before forwarding, so the session
			// file stays in sync with the loop's in-memory history (same
			// ordering as printmode and the TUI runner).
			if err := s.persist(ev); err != nil {
				return err
			}
			evCopy := ev
			select {
			case s.events <- Event{SessionID: s.id, AgentEvent: &evCopy}:
				return nil
			default:
			}
			// Cancelled mid-delivery after persist succeeded: accepting the
			// event keeps session file and loop history in sync (see the TUI
			// runner). The loop stops itself on cancellation; a slow/absent
			// consumer sheds the frame instead of corrupting history.
			select {
			case s.events <- Event{SessionID: s.id, AgentEvent: &evCopy}:
				return nil
			case <-sctx.Done():
				return nil
			}
		}
		loop := agent.New(cfg, history, sink)
		err := action(loop, runCtx)

		s.mu.Lock()
		s.history = loop.Messages()
		s.running = false
		s.cancelRun = nil
		s.mu.Unlock()

		// Done event: always delivered (buffered channel), but never wedge the
		// goroutine if the consumer is gone.
		select {
		case s.events <- Event{SessionID: s.id, Done: true, Err: err}:
		case <-s.closeCh:
		case <-s.baseCtx.Done():
		}
	}()
	return nil
}

// persist applies session-file writes for a single agent event.
func (s *ServerSession) persist(ev types.AgentEvent) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	switch ev.Type {
	case types.EventMessageEnd:
		if ev.Message != nil {
			return s.sess.AppendMessage(*ev.Message)
		}
	case types.EventCompactionEnd:
		if ev.Compaction != nil && ev.Message != nil {
			return s.sess.ApplyCompaction(*ev.Compaction, *ev.Message)
		}
	}
	return nil
}

// Steer enqueues a mid-run steering message. Returns ErrNotRunning when no
// run is active so clients get explicit feedback instead of a silently
// deferred message.
func (s *ServerSession) Steer(text string) error {
	return s.SteerContent([]types.ContentBlock{types.TextBlock(text)})
}

// SteerContent enqueues a mid-run message containing text and/or images.
func (s *ServerSession) SteerContent(content []types.ContentBlock) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.running {
		return ErrNotRunning
	}
	s.queue.EnqueueSteering(userMessageContent(content))
	return nil
}

// FollowUp enqueues a message processed after the current run would stop.
// Returns ErrNotRunning when idle (clients should use Prompt instead).
func (s *ServerSession) FollowUp(text string) error {
	return s.FollowUpContent([]types.ContentBlock{types.TextBlock(text)})
}

// FollowUpContent enqueues a follow-up containing text and/or images.
func (s *ServerSession) FollowUpContent(content []types.ContentBlock) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.running {
		return ErrNotRunning
	}
	s.queue.EnqueueFollowUp(userMessageContent(content))
	return nil
}

// Abort cancels the active run's context. It is a no-op when idle. Queued
// steering/follow-up messages are discarded, mirroring the TUI's abort.
func (s *ServerSession) Abort() {
	s.mu.Lock()
	cancel := s.cancelRun
	s.mu.Unlock()
	if cancel != nil {
		cancel()
	}
	s.queue.DrainAll()
}

// SetModel switches the provider/model used for subsequent runs. Fails with
// ErrBusy while a run is active.
func (s *ServerSession) SetModel(provider llm.Provider, model llm.Model) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.running {
		return ErrBusy
	}
	s.cfg.Provider = provider
	// Preserve the session-affinity ID: freshly resolved models never carry one.
	if model.SessionID == "" {
		model.SessionID = s.cfg.Model.SessionID
	}
	s.cfg.Model = model
	if effort, err := llm.NormalizeEffort(model, s.cfg.Effort); err == nil {
		s.cfg.Effort = effort
	} else {
		s.cfg.Effort = ""
	}
	// Keep hook payloads honest: session.start reports model/provider, and a
	// switch must be visible to the next run.
	if d, ok := s.cfg.Hooks.(interface{ SetModel(string, string) }); ok {
		d.SetModel(model.Provider, model.ID)
	}
	s.modelID = model.Provider + "/" + model.ID
	return nil
}

// SetEffort changes the reasoning effort used for subsequent runs. The empty
// value clears the override and restores provider-default behavior.
func (s *ServerSession) SetEffort(effort llm.Effort) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.running {
		return ErrBusy
	}
	s.cfg.Effort = effort
	return nil
}

// SetTools swaps the tool registry and system prompt (profile switching).
// The effort is left unchanged. Fails with ErrBusy while a run is active.
func (s *ServerSession) SetTools(reg *tools.Registry, systemPrompt string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.running {
		return ErrBusy
	}
	s.cfg.Registry = reg
	s.cfg.SystemPrompt = systemPrompt
	return nil
}

// SetProfile atomically swaps the tool registry, system prompt, and effort
// (profile switching). A single lock hold guarantees a concurrent Prompt
// cannot observe a half-applied profile (new tools with old effort or vice
// versa). profile records the active profile ("" for reset) so a later
// SetDisabledTools can recompose the registry. Fails with ErrBusy while a run
// is active.
func (s *ServerSession) SetProfile(reg *tools.Registry, systemPrompt string, effort llm.Effort, profile string, disabled []string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.running {
		return ErrBusy
	}
	s.cfg.Registry = reg
	s.cfg.SystemPrompt = systemPrompt
	s.cfg.Effort = effort
	s.activeProfile = profile
	s.disabledTools = append([]string(nil), disabled...)
	return nil
}

// ActiveProfile returns the last-applied profile name ("" when none).
func (s *ServerSession) ActiveProfile() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.activeProfile
}

// DisabledTools returns a copy of the active /tools deny list.
func (s *ServerSession) DisabledTools() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]string(nil), s.disabledTools...)
}

// SetDisabledTools atomically swaps the registry, system prompt, and recorded
// deny list without touching the effort or active profile. Fails with ErrBusy
// while a run is active so the loop never sees a half-swapped registry.
func (s *ServerSession) SetDisabledTools(reg *tools.Registry, systemPrompt string, disabled []string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.running {
		return ErrBusy
	}
	s.cfg.Registry = reg
	s.cfg.SystemPrompt = systemPrompt
	s.disabledTools = append([]string(nil), disabled...)
	return nil
}

// SetTitle persists a user-assigned title. It may run while an agent turn is
// active; the session mutex serializes its append with event persistence.
func (s *ServerSession) SetTitle(title string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return ErrClosed
	}
	return s.sess.SetTitle(title)
}

// claim binds the session to connID. Fails with ErrNotOwner when a different
// live connection already owns it; unowned sessions are claimed on access.
func (s *ServerSession) claim(connID string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return ErrClosed
	}
	if s.owner != "" && s.owner != connID {
		return ErrNotOwner
	}
	s.owner = connID
	return nil
}

// release clears ownership if held by connID and aborts any active run — a
// disconnected client is no longer watching tool side effects, so stopping is
// the safe default. The session stays resumable (JSONL is durable).
func (s *ServerSession) release(connID string) {
	s.mu.Lock()
	if s.owner != connID {
		s.mu.Unlock()
		return
	}
	s.owner = ""
	cancel := s.cancelRun
	s.mu.Unlock()
	if cancel != nil {
		cancel()
	}
	s.queue.DrainAll()
}

// close aborts any run and closes the session file. Idempotent.
func (s *ServerSession) close() {
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return
	}
	s.closed = true
	cancel := s.cancelRun
	s.mu.Unlock()

	if cancel != nil {
		cancel()
	}
	close(s.closeCh)

	// Wait briefly for the run goroutine to finish so the file isn't closed
	// under an in-flight AppendMessage. The run observes ctx cancellation at
	// the next emit; persist() holds s.mu so appends never race the Close.
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		s.mu.Lock()
		running := s.running
		s.mu.Unlock()
		if !running {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}

	s.mu.Lock()
	_ = s.sess.Close()
	s.mu.Unlock()
}

// userMessage wraps text as a user Message.
func userMessage(text string) types.Message {
	return userMessageContent([]types.ContentBlock{types.TextBlock(text)})
}

func userMessageContent(content []types.ContentBlock) types.Message {
	return types.Message{
		Role:      types.RoleUser,
		Content:   append([]types.ContentBlock(nil), content...),
		Timestamp: time.Now().UnixMilli(),
	}
}

func messageText(message types.Message) string {
	for _, block := range message.Content {
		if block.Type == types.ContentText && block.Text != "" {
			return block.Text
		}
	}
	return ""
}
