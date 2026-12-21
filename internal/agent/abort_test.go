package agent

import (
	"errors"
	"context"
	"sync"
	"testing"
	"time"

	"github.com/AlvinPlayz23/myagent/internal/llm"
	"github.com/AlvinPlayz23/myagent/internal/tools"
	"github.com/AlvinPlayz23/myagent/internal/types"
)

type abortTestTool struct {
	name    string
	started chan struct{}
	calls   int
	mu      sync.Mutex
}

func (t *abortTestTool) Name() string               { return t.name }
func (t *abortTestTool) Description() string        { return "test" }
func (t *abortTestTool) Parameters() map[string]any { return map[string]any{"type": "object"} }
func (t *abortTestTool) callCount() int             { t.mu.Lock(); defer t.mu.Unlock(); return t.calls }
func (t *abortTestTool) Execute(ctx context.Context, _ string, _ map[string]any) (*types.ToolResult, error) {
	t.mu.Lock()
	t.calls++
	t.mu.Unlock()
	if t.started != nil {
		close(t.started)
	}
	<-ctx.Done()
	return nil, ctx.Err()
}

type toolCallProvider struct {
	mu       sync.Mutex
	requests int
}

func (p *toolCallProvider) Stream(_ context.Context, _ llm.Model, _ llm.Request) (<-chan llm.StreamEvent, error) {
	p.mu.Lock()
	p.requests++
	p.mu.Unlock()
	out := make(chan llm.StreamEvent, 2)
	out <- llm.StreamEvent{Type: "start", Partial: &types.Message{Role: types.RoleAssistant}}
	out <- llm.StreamEvent{Type: "done", Message: &types.Message{
		Role: types.RoleAssistant, StopReason: types.StopToolUse,
		Content: []types.ContentBlock{
			{Type: types.ContentToolCall, ID: "1", Name: "first", Arguments: map[string]any{}},
			{Type: types.ContentToolCall, ID: "2", Name: "second", Arguments: map[string]any{}},
		},
	}}
	close(out)
	return out, nil
}

func (p *toolCallProvider) requestCount() int { p.mu.Lock(); defer p.mu.Unlock(); return p.requests }

type successfulTestTool struct{ name string }

func (t *successfulTestTool) Name() string               { return t.name }
func (t *successfulTestTool) Description() string        { return "test" }
func (t *successfulTestTool) Parameters() map[string]any { return map[string]any{"type": "object"} }
func (t *successfulTestTool) Execute(context.Context, string, map[string]any) (*types.ToolResult, error) {
	return types.TextResult("done", nil), nil
}

func TestAbortDuringToolDoesNotRunLaterToolsOrRequestAgain(t *testing.T) {
	provider := &toolCallProvider{}
	first := &abortTestTool{name: "first", started: make(chan struct{})}
	second := &abortTestTool{name: "second"}
	loop := New(Config{
		Provider: provider,
		Model:    llm.Model{ID: "test"},
		Registry: tools.NewRegistry(first, second),
	}, nil, func(context.Context, types.AgentEvent) error { return nil })

	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() {
		_, err := loop.Run(ctx, []types.Message{{Role: types.RoleUser, Content: []types.ContentBlock{types.TextBlock("go")}}})
		done <- err
	}()

	select {
	case <-first.started:
		cancel()
	case <-time.After(2 * time.Second):
		t.Fatal("first tool did not start")
	}
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("run did not stop after cancellation")
	}
	if got := first.callCount(); got != 1 {
		t.Fatalf("first tool calls = %d, want 1", got)
	}
	if got := second.callCount(); got != 0 {
		t.Fatalf("second tool calls = %d, want 0", got)
	}
	if got := provider.requestCount(); got != 1 {
		t.Fatalf("provider requests = %d, want 1", got)
	}

	// Preserve structurally valid context: each assistant tool call has a result,
	// but cancellation did not cause another model turn.
	msgs := loop.Messages()
	var results int
	for _, m := range msgs {
		if m.Role == types.RoleToolResult {
			results++
		}
	}
	if results != 2 {
		t.Fatalf("tool results in history = %d, want 2", results)
	}
}

func TestToolResultPersistenceFailureStopsBeforeHistoryMutation(t *testing.T) {
	provider := &toolCallProvider{}
	want := context.DeadlineExceeded
	loop := New(Config{
		Provider: provider,
		Model:    llm.Model{ID: "test"},
		Registry: tools.NewRegistry(&successfulTestTool{name: "first"}, &successfulTestTool{name: "second"}),
	}, nil, func(_ context.Context, ev types.AgentEvent) error {
		if ev.Type == types.EventMessageEnd && ev.Message != nil && ev.Message.Role == types.RoleToolResult {
			return want
		}
		return nil
	})

	_, err := loop.Run(context.Background(), []types.Message{{
		Role:    types.RoleUser,
		Content: []types.ContentBlock{types.TextBlock("go")},
	}})
	if err != want {
		t.Fatalf("Run error = %v, want %v", err, want)
	}
	if got := provider.requestCount(); got != 1 {
		t.Fatalf("provider requests = %d, want 1", got)
	}

	// The assistant tool-call message was successfully emitted before tool
	// execution, but the failed tool result was not admitted to loop history.
	for _, msg := range loop.Messages() {
		if msg.Role == types.RoleToolResult {
			t.Fatalf("history contains a tool result after its persistence failed: %#v", msg)
		}
	}
}

func TestToolResultPersistenceFailurePreservesPriorResults(t *testing.T) {
	provider := &toolCallProvider{}
	want := context.DeadlineExceeded
	toolResultEnds := 0
	loop := New(Config{
		Provider: provider,
		Model:    llm.Model{ID: "test"},
		Registry: tools.NewRegistry(&successfulTestTool{name: "first"}, &successfulTestTool{name: "second"}),
	}, nil, func(_ context.Context, ev types.AgentEvent) error {
		if ev.Type == types.EventMessageEnd && ev.Message != nil && ev.Message.Role == types.RoleToolResult {
			toolResultEnds++
			if toolResultEnds == 2 {
				return want
			}
		}
		return nil
	})

	produced, err := loop.Run(context.Background(), []types.Message{{
		Role:    types.RoleUser,
		Content: []types.ContentBlock{types.TextBlock("go")},
	}})
	if err != want {
		t.Fatalf("Run error = %v, want %v", err, want)
	}
	if got := provider.requestCount(); got != 1 {
		t.Fatalf("provider requests = %d, want 1", got)
	}

	assertSingleToolResult := func(name string, messages []types.Message) {
		t.Helper()
		var results []types.Message
		for _, msg := range messages {
			if msg.Role == types.RoleToolResult {
				results = append(results, msg)
			}
		}
		if len(results) != 1 {
			t.Fatalf("tool results in %s = %d, want 1", name, len(results))
		}
		if results[0].ToolCallID != "1" {
			t.Fatalf("tool result in %s has call ID %q, want %q", name, results[0].ToolCallID, "1")
		}
	}
	assertSingleToolResult("history", loop.Messages())
	assertSingleToolResult("produced messages", produced)
}

// --- Regression tests: abort / emit-race history healing ---

// cancelRaceSink mimics the TUI runner / server session sinks: it REJECTS any
// emit attempted on a cancelled context (ctx.Err check first), and records
// every message_end it accepts. It also fires cancel on the first matching
// event, reproducing the race where esc lands exactly while a
// pairing-critical message is being persisted.
type cancelRaceSink struct {
	mu        sync.Mutex
	recorded  []types.Message // accepted message_end messages, in order
	cancel    context.CancelFunc
	cancelOn  func(types.AgentEvent) bool
	cancelled bool
}

func (s *cancelRaceSink) sink(ctx context.Context, ev types.AgentEvent) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	s.mu.Lock()
	if s.cancelOn != nil && !s.cancelled && s.cancelOn(ev) {
		s.cancelled = true
		s.mu.Unlock()
		s.cancel()
		return ctx.Err()
	}
	if ev.Type == types.EventMessageEnd && ev.Message != nil {
		s.recorded = append(s.recorded, *ev.Message)
	}
	s.mu.Unlock()
	return nil
}

func (s *cancelRaceSink) messages() []types.Message {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]types.Message(nil), s.recorded...)
}

func toolResultPairing(msgs []types.Message) (calls, results map[string]int) {
	calls = map[string]int{}
	results = map[string]int{}
	for _, m := range msgs {
		if m.Role == types.RoleAssistant {
			for _, c := range m.ToolCalls() {
				calls[c.ID]++
			}
		}
		if m.Role == types.RoleToolResult {
			results[m.ToolCallID]++
		}
	}
	return calls, results
}

func assertPaired(t *testing.T, name string, msgs []types.Message) {
	t.Helper()
	calls, results := toolResultPairing(msgs)
	for id, n := range calls {
		if results[id] != n {
			t.Fatalf("%s: call %q appears %d times but has %d result(s); msgs=%#v", name, id, n, results[id], msgs)
		}
	}
	for id, n := range results {
		if calls[id] != n {
			t.Fatalf("%s: result %q appears %d times but has %d call(s); msgs=%#v", name, id, n, calls[id], msgs)
		}
	}
}

// TestAbortDuringToolResultEmitKeepsHistoryPaired is the headline regression:
// esc lands while the first tool result is being persisted. The sink rejects
// the cancelled emit; the loop must retry on an uncancellable context so the
// result still lands in history (and, in the real sinks, stays in sync with
// the session file) instead of leaving an orphan or a dangling call.
func TestAbortDuringToolResultEmitKeepsHistoryPaired(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	sink := &cancelRaceSink{
		cancel: cancel,
		cancelOn: func(ev types.AgentEvent) bool {
			return ev.Type == types.EventMessageEnd && ev.Message != nil && ev.Message.Role == types.RoleToolResult
		},
	}
	loop := New(Config{
		Provider: &toolCallProvider{},
		Model:    llm.Model{ID: "test"},
		Registry: tools.NewRegistry(&successfulTestTool{name: "first"}, &successfulTestTool{name: "second"}),
	}, nil, sink.sink)

	_, err := loop.Run(ctx, []types.Message{{Role: types.RoleUser, Content: []types.ContentBlock{types.TextBlock("go")}}})
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("Run error = %v, want context.Canceled", err)
	}
	assertPaired(t, "loop history", loop.Messages())
	assertPaired(t, "persisted messages", sink.messages())
}

// TestAbortDuringAssistantEmitKeepsHistoryPaired covers the mirror race: esc
// lands as the assistant tool-call turn itself is being persisted. The
// assistant message must still enter history with paired results, never a
// dangling call.
func TestAbortDuringAssistantEmitKeepsHistoryPaired(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	sink := &cancelRaceSink{
		cancel: cancel,
		cancelOn: func(ev types.AgentEvent) bool {
			return ev.Type == types.EventMessageEnd && ev.Message != nil &&
				ev.Message.Role == types.RoleAssistant && len(ev.Message.ToolCalls()) > 0
		},
	}
	loop := New(Config{
		Provider: &toolCallProvider{},
		Model:    llm.Model{ID: "test"},
		Registry: tools.NewRegistry(&successfulTestTool{name: "first"}, &successfulTestTool{name: "second"}),
	}, nil, sink.sink)

	_, err := loop.Run(ctx, []types.Message{{Role: types.RoleUser, Content: []types.ContentBlock{types.TextBlock("go")}}})
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("Run error = %v, want context.Canceled", err)
	}
	assertPaired(t, "loop history", loop.Messages())
	assertPaired(t, "persisted messages", sink.messages())
}

// TestRunHealsOrphanAndTruncatedBatch seeds a history exactly like the
// corrupted session behind "No function call found for function call output
// with call_id 'call_01a…'": an orphan result whose call was never persisted,
// followed by a batch truncated after its first result. The next Run must
// drop the orphan and synthesize the missing result BEFORE its first
// provider request, so the request it sends is structurally valid.
func TestRunHealsOrphanAndTruncatedBatch(t *testing.T) {
	seen := &captureRequestsProvider{}
	history := []types.Message{
		{Role: types.RoleUser, Content: []types.ContentBlock{types.TextBlock("go")}},
		{Role: types.RoleAssistant, Content: []types.ContentBlock{
			{Type: types.ContentToolCall, ID: "call_a", Name: "first", Arguments: map[string]any{}},
		}},
		{Role: types.RoleToolResult, ToolCallID: "call_ghost", ToolName: "first",
			Content: []types.ContentBlock{types.TextBlock("orphan output")}},
		{Role: types.RoleToolResult, ToolCallID: "call_a", ToolName: "first",
			Content: []types.ContentBlock{types.TextBlock("done")}},
		{Role: types.RoleAssistant, Content: []types.ContentBlock{
			{Type: types.ContentToolCall, ID: "call_b", Name: "first", Arguments: map[string]any{}},
			{Type: types.ContentToolCall, ID: "call_c", Name: "second", Arguments: map[string]any{}},
		}},
		{Role: types.RoleToolResult, ToolCallID: "call_b", ToolName: "first",
			Content: []types.ContentBlock{types.TextBlock("done")}},
	}
	loop := New(Config{
		Provider: seen,
		Model:    llm.Model{ID: "test"},
		Registry: tools.NewRegistry(&successfulTestTool{name: "first"}, &successfulTestTool{name: "second"}),
	}, history, func(context.Context, types.AgentEvent) error { return nil })

	if _, err := loop.Run(context.Background(), []types.Message{{Role: types.RoleUser, Content: []types.ContentBlock{types.TextBlock("again")}}}); err != nil {
		t.Fatalf("Run error = %v", err)
	}
	assertPaired(t, "loop history", loop.Messages())

	req := seen.firstRequest(t)
	assertPaired(t, "first request messages", req)
	for _, m := range req {
		if m.Role == types.RoleToolResult && m.ToolCallID == "call_ghost" {
			t.Fatalf("orphan result survived into the provider request: %#v", req)
		}
	}
}

// captureRequestsProvider records a deep copy of every request's messages and
// answers each with a plain stop (no tool calls).
type captureRequestsProvider struct {
	mu       sync.Mutex
	requests [][]types.Message
}

func (p *captureRequestsProvider) Stream(_ context.Context, _ llm.Model, req llm.Request) (<-chan llm.StreamEvent, error) {
	p.mu.Lock()
	cp := make([]types.Message, len(req.Messages))
	copy(cp, req.Messages)
	p.requests = append(p.requests, cp)
	p.mu.Unlock()
	out := make(chan llm.StreamEvent, 2)
	out <- llm.StreamEvent{Type: "start", Partial: &types.Message{Role: types.RoleAssistant}}
	out <- llm.StreamEvent{Type: "done", Message: &types.Message{
		Role: types.RoleAssistant, StopReason: types.StopStop,
		Content: []types.ContentBlock{types.TextBlock("ok")},
	}}
	close(out)
	return out, nil
}

func (p *captureRequestsProvider) firstRequest(t *testing.T) []types.Message {
	t.Helper()
	p.mu.Lock()
	defer p.mu.Unlock()
	if len(p.requests) == 0 {
		t.Fatal("provider received no requests")
	}
	return p.requests[0]
}

// emptyIDProvider always answers with a tool call that has no ID, like a
// gateway that never sends call_id/id.
type emptyIDProvider struct{ calls int }

func (p *emptyIDProvider) Stream(_ context.Context, _ llm.Model, _ llm.Request) (<-chan llm.StreamEvent, error) {
	p.calls++
	out := make(chan llm.StreamEvent, 2)
	out <- llm.StreamEvent{Type: "start", Partial: &types.Message{Role: types.RoleAssistant}}
	if p.calls == 1 {
		out <- llm.StreamEvent{Type: "done", Message: &types.Message{
			Role: types.RoleAssistant, StopReason: types.StopToolUse,
			Content: []types.ContentBlock{
				{Type: types.ContentToolCall, Name: "first", Arguments: map[string]any{}},
			},
		}}
	} else {
		out <- llm.StreamEvent{Type: "done", Message: &types.Message{
			Role: types.RoleAssistant, StopReason: types.StopStop,
			Content: []types.ContentBlock{types.TextBlock("ok")},
		}}
	}
	close(out)
	return out, nil
}

// TestEmptyToolCallIDIsMintedBeforePersist pins the minting order: the ID must
// exist BEFORE message_end is emitted, because the sinks persist inside that
// emit. A minted-after-persist ID would strand the session file's assistant
// message with an empty call_id while history and results carry the minted
// one — the same orphan, one layer down.
func TestEmptyToolCallIDIsMintedBeforePersist(t *testing.T) {
	var persisted []types.Message
	loop := New(Config{
		Provider: &emptyIDProvider{},
		Model:    llm.Model{ID: "test"},
		Registry: tools.NewRegistry(&successfulTestTool{name: "first"}),
	}, nil, func(_ context.Context, ev types.AgentEvent) error {
		if ev.Type == types.EventMessageEnd && ev.Message != nil {
			persisted = append(persisted, *ev.Message)
		}
		return nil
	})

	if _, err := loop.Run(context.Background(), []types.Message{{Role: types.RoleUser, Content: []types.ContentBlock{types.TextBlock("go")}}}); err != nil {
		t.Fatalf("Run error = %v", err)
	}
	assertPaired(t, "persisted messages", persisted)
	assertPaired(t, "loop history", loop.Messages())
	for _, m := range persisted {
		for _, c := range m.ToolCalls() {
			if c.ID == "" {
				t.Fatalf("persisted tool call has empty ID: %#v", m)
			}
		}
	}
}
