package subagent

import (
	"context"
	"strings"
	"sync"
	"time"

	"github.com/AlvinPlayz23/myagent/internal/types"
)

// RunInfo is the live, UI-facing summary of one in-flight (or just-finished)
// subagent run. It is the row the TUI dock strip, /agents picker and detail
// view all render from. All fields are plain values copied out under the
// registry lock, so callers never touch shared child state. The trajectory
// is the bounded public view (same allowlist as TaskReport: no thinking, no
// signatures, tool args capped) — never the child's full messages.
type RunInfo struct {
	TaskID      string
	Prompt      string // one-line preview of the delegated prompt
	Model       string // "provider/model" when provider is set, else model id
	Effort      string
	StartedAt   time.Time
	Elapsed     time.Duration
	Status      string // StatusCompleted/Failed/TimedOut/Cancelled, "" while running
	Error       string
	Turns       int
	ToolCalls   int
	ToolUsage   map[string]int
	CurrentTool string // "name: target" of the tool executing now, "" when idle
	Activity    string // one-line preview: current tool, else latest output
	Trajectory  []PublicMessage
	Streaming   string // in-flight assistant text (bounded), "" when not streaming
	FinalText   string // last completed assistant text (bounded)
	Aborting    bool
	Rev         int64 // bumped on every mutation; detail view diffs cheaply
}

// liveRun is the mutable record behind one RunInfo. Its own mutex serialises
// the child's event observer (runLoop goroutine) against TUI snapshot/cancel
// calls, which arrive from the bubbletea goroutine.
type liveRun struct {
	mu sync.Mutex

	id        string
	prompt    string // full prompt (preview derived at snapshot time)
	model     string
	effort    string
	startedAt time.Time

	status     string
	errText    string
	turns      int
	toolCallsN int
	toolUsage  map[string]int
	// Current executing tool ("name", "name: target") for the Activity line.
	currentTool string
	// Latest completed assistant or tool-result text, for the Activity line
	// when no tool is executing.
	lastText   string
	trajectory []PublicMessage
	trajBytes  int
	streaming  string
	aborting   bool
	cancel     context.CancelFunc
	rev        int64
}

func newLiveRun(id, prompt, model, effort string) *liveRun {
	return &liveRun{
		id:        id,
		prompt:    prompt,
		model:     model,
		effort:    effort,
		startedAt: time.Now(),
		toolUsage: map[string]int{},
	}
}

// setCancel installs the per-task cancel func exactly once (first Run wins).
// PrepareBackground creates the run synchronously; Run (on the scheduler
// goroutine) installs the cancel before any abort can legally race ahead —
// abort before that simply marks Aborting and the cancel fires on install.
func (r *liveRun) setCancel(fn context.CancelFunc) {
	r.mu.Lock()
	already := r.cancel != nil
	r.cancel = fn
	pending := r.aborting && r.status == ""
	r.mu.Unlock()
	if pending && !already && fn != nil {
		fn()
	}
}

// abort fires the per-task cancel. It reports whether the run is (or is now)
// aborting / already finished. Idempotent.
func (r *liveRun) abort() bool {
	r.mu.Lock()
	if r.status != "" {
		r.mu.Unlock()
		return true
	}
	if r.aborting {
		r.mu.Unlock()
		return true
	}
	r.aborting = true
	fn := r.cancel
	r.rev++
	r.mu.Unlock()
	if fn != nil {
		fn()
	}
	return true
}

// record folds one child AgentEvent into the live record. It mirrors what
// runPrepared's trajectory captures, plus the live-only signals the strip
// needs: current tool, streaming text, turn count.
func (r *liveRun) record(ev types.AgentEvent) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.status != "" {
		return
	}
	switch ev.Type {
	case types.EventTurnStart:
		r.turns++
	case types.EventToolExecutionStart:
		r.toolCallsN++
		r.currentTool = toolActivity(ev.ToolName, ev.Args)
		if ev.ToolName != "" {
			r.toolUsage[ev.ToolName]++
		}
	case types.EventToolExecutionEnd:
		r.currentTool = ""
		if ev.Result != nil {
			if txt := toolResultPreview(ev.Result); txt != "" {
				r.lastText = txt
			}
		}
	case types.EventMessageUpdate:
		if ev.AssistantMessageEvent != nil && ev.AssistantMessageEvent.Type == "text_delta" {
			r.streaming += ev.AssistantMessageEvent.Delta
			if len(r.streaming) > maxTrajectoryText {
				r.streaming = truncateUTF8(r.streaming, maxTrajectoryText)
			}
		}
		// thinking is deliberately not surfaced (public view).
	case types.EventMessageEnd:
		if ev.Message != nil {
			r.addLocked(publicMessage(*ev.Message))
			r.streaming = ""
			if txt := messagePreview(*ev.Message); txt != "" {
				r.lastText = txt
			}
		}
	case types.EventCompactionEnd:
		if ev.Compaction != nil {
			r.addLocked(PublicMessage{Role: "compaction", Note: "context compacted"})
		}
	}
	r.rev++
}

// addLocked appends to the bounded live trajectory (same budgets as the
// persisted report). Caller holds mu.
func (r *liveRun) addLocked(m PublicMessage) {
	m.Note = truncateUTF8(m.Note, maxTrajectoryText)
	size := len(m.Text) + len(m.Note)
	for _, c := range m.ToolCalls {
		size += len(c.Arguments) + len(c.Name)
	}
	if len(r.trajectory) >= maxTrajectoryEntries || r.trajBytes+size > maxTrajectoryBytes {
		return
	}
	r.trajBytes += size
	r.trajectory = append(r.trajectory, m)
}

// finish stamps the terminal status so a snapshot taken during delivery
// still renders. Events after finish are ignored by record.
func (r *liveRun) finish(status, errText string) {
	r.mu.Lock()
	if r.status == "" {
		r.status = status
		r.errText = errText
		r.currentTool = ""
		r.streaming = ""
		r.rev++
	}
	r.mu.Unlock()
}

func (r *liveRun) snapshot() RunInfo {
	r.mu.Lock()
	defer r.mu.Unlock()
	traj := make([]PublicMessage, len(r.trajectory))
	for i, m := range r.trajectory {
		traj[i] = m
		if m.ToolCalls != nil {
			calls := make([]PublicToolCall, len(m.ToolCalls))
			copy(calls, m.ToolCalls)
			traj[i].ToolCalls = calls
		}
	}
	usage := make(map[string]int, len(r.toolUsage))
	for k, v := range r.toolUsage {
		usage[k] = v
	}
	activity := r.currentTool
	if activity == "" {
		activity = firstLinePreview(r.lastText, 80)
	}
	if activity == "" && r.streaming != "" {
		activity = firstLinePreview(r.streaming, 80)
	}
	if activity == "" {
		activity = firstLinePreview(r.prompt, 80)
	}
	return RunInfo{
		TaskID:      r.id,
		Prompt:      firstLinePreview(r.prompt, 120),
		Model:       r.model,
		Effort:      r.effort,
		StartedAt:   r.startedAt,
		Elapsed:     time.Since(r.startedAt),
		Status:      r.status,
		Error:       r.errText,
		Turns:       r.turns,
		ToolCalls:   r.toolCallsN,
		ToolUsage:   usage,
		CurrentTool: r.currentTool,
		Activity:    activity,
		Trajectory:  traj,
		Streaming:   truncateUTF8(r.streaming, maxTrajectoryText),
		FinalText:   truncateUTF8(r.lastText, maxTrajectoryText),
		Aborting:    r.aborting,
		Rev:         r.rev,
	}
}

func messagePreview(m types.Message) string {
	var b strings.Builder
	for _, c := range m.Content {
		if c.Type == types.ContentText && c.Text != "" {
			if b.Len() > 0 {
				b.WriteByte('\n')
			}
			b.WriteString(c.Text)
		}
	}
	return b.String()
}

func toolResultPreview(res *types.ToolResult) string {
	var b strings.Builder
	for _, c := range res.Content {
		if c.Type == types.ContentText && c.Text != "" {
			if b.Len() > 0 {
				b.WriteByte('\n')
			}
			b.WriteString(c.Text)
		}
	}
	return b.String()
}

// toolActivity renders "bash: go test ./..." style targets for the strip.
func toolActivity(name string, args map[string]any) string {
	if name == "" {
		return ""
	}
	target := ""
	for _, key := range []string{"command", "path", "file", "pattern", "query", "url"} {
		if v, ok := args[key].(string); ok && strings.TrimSpace(v) != "" {
			target = strings.TrimSpace(v)
			break
		}
	}
	if target == "" {
		return name
	}
	return name + ": " + firstLinePreview(target, 60)
}

func firstLinePreview(s string, n int) string {
	s = strings.TrimSpace(strings.Join(strings.Fields(s), " "))
	if s == "" {
		return ""
	}
	r := []rune(s)
	if len(r) > n && n > 1 {
		return string(r[:n-1]) + "…"
	}
	return s
}
