package core

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/AlvinPlayz23/myagent/internal/agent"
	"github.com/AlvinPlayz23/myagent/internal/config"
	"github.com/AlvinPlayz23/myagent/internal/llm"
	"github.com/AlvinPlayz23/myagent/internal/session"
	"github.com/AlvinPlayz23/myagent/internal/tools"
	"github.com/AlvinPlayz23/myagent/internal/types"
)

// scriptedProvider is a fake llm.Provider that replies with canned text. If
// block is non-nil, Stream waits on it (after emitting "start") until closed
// or ctx is canceled, allowing tests to hold a run open.
type scriptedProvider struct {
	mu       sync.Mutex
	requests []llm.Request
	reply    string
	block    chan struct{}
}

func (p *scriptedProvider) Stream(ctx context.Context, model llm.Model, req llm.Request) (<-chan llm.StreamEvent, error) {
	p.mu.Lock()
	p.requests = append(p.requests, req)
	block := p.block
	reply := p.reply
	p.mu.Unlock()

	out := make(chan llm.StreamEvent, 4)
	go func() {
		defer close(out)
		out <- llm.StreamEvent{Type: "start", Partial: &types.Message{Role: types.RoleAssistant}}
		if block != nil {
			select {
			case <-block:
			case <-ctx.Done():
				out <- llm.StreamEvent{Type: "error", Error: &types.Message{
					Role:         types.RoleAssistant,
					StopReason:   types.StopAborted,
					ErrorMessage: "aborted",
				}}
				return
			}
		}
		out <- llm.StreamEvent{Type: "text_delta", Delta: reply}
		out <- llm.StreamEvent{Type: "done", Message: &types.Message{
			Role:       types.RoleAssistant,
			Content:    []types.ContentBlock{types.TextBlock(reply)},
			StopReason: types.StopStop,
		}}
	}()
	return out, nil
}

func (p *scriptedProvider) numRequests() int {
	p.mu.Lock()
	defer p.mu.Unlock()
	return len(p.requests)
}

func (p *scriptedProvider) request(i int) llm.Request {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.requests[i]
}

// newTestManager builds a Manager over a temp MYAGENT_DIR with the given
// provider.
func newTestManager(t *testing.T, provider llm.Provider) (*Manager, context.CancelFunc) {
	t.Helper()
	t.Setenv("MYAGENT_DIR", t.TempDir())
	ctx, cancel := context.WithCancel(context.Background())
	m := NewManager(ctx, Options{
		Resolve: func(providerName, modelID string) (llm.Provider, llm.Model, error) {
			if modelID == "" {
				modelID = "test-model"
			}
			return provider, llm.Model{ID: modelID, Provider: "test", BaseURL: "http://unused"}, nil
		},
		DefaultCwd: t.TempDir(),
	})
	t.Cleanup(func() {
		cancel()
		m.Shutdown()
	})
	return m, cancel
}

// drainUntilDone collects events until a Done event arrives or the timeout
// elapses.
func drainUntilDone(t *testing.T, ss *ServerSession) ([]types.AgentEvent, error) {
	t.Helper()
	var events []types.AgentEvent
	timeout := time.After(5 * time.Second)
	for {
		select {
		case ev := <-ss.Events():
			if ev.Done {
				return events, ev.Err
			}
			if ev.AgentEvent != nil {
				events = append(events, *ev.AgentEvent)
			}
		case <-timeout:
			t.Fatal("timed out waiting for Done event")
		}
	}
}

func eventTypes(events []types.AgentEvent) []types.AgentEventType {
	var out []types.AgentEventType
	for _, ev := range events {
		out = append(out, ev.Type)
	}
	return out
}

func TestPromptStreamsEventsAndPersists(t *testing.T) {
	provider := &scriptedProvider{reply: "hello there"}
	m, _ := newTestManager(t, provider)

	ss, err := m.Create("conn1", CreateParams{})
	if err != nil {
		t.Fatal(err)
	}
	if err := ss.Prompt("hi"); err != nil {
		t.Fatal(err)
	}
	events, runErr := drainUntilDone(t, ss)
	if runErr != nil {
		t.Fatalf("run error: %v", runErr)
	}

	// Expect ordered lifecycle: agent_start, turn_start, prompt message pair,
	// then assistant stream, then agent_end.
	typesSeen := eventTypes(events)
	if typesSeen[0] != types.EventAgentStart {
		t.Errorf("first event = %v, want agent_start", typesSeen[0])
	}
	last := typesSeen[len(typesSeen)-1]
	if last != types.EventAgentEnd {
		t.Errorf("last event = %v, want agent_end", last)
	}

	// Persistence: reopen the JSONL and check user + assistant messages.
	reopened, err := session.ResumeByID(ss.ID())
	if err != nil {
		t.Fatal(err)
	}
	defer reopened.Close()
	msgs := reopened.Messages()
	if len(msgs) != 2 {
		t.Fatalf("persisted %d messages, want 2", len(msgs))
	}
	if msgs[0].Role != types.RoleUser || msgs[1].Role != types.RoleAssistant {
		t.Errorf("roles = %v/%v, want user/assistant", msgs[0].Role, msgs[1].Role)
	}
	if got := msgs[1].Content[0].Text; got != "hello there" {
		t.Errorf("assistant text = %q, want %q", got, "hello there")
	}
}

func TestPromptWhileRunningReturnsBusy(t *testing.T) {
	provider := &scriptedProvider{reply: "ok", block: make(chan struct{})}
	m, _ := newTestManager(t, provider)

	ss, err := m.Create("conn1", CreateParams{})
	if err != nil {
		t.Fatal(err)
	}
	if err := ss.Prompt("first"); err != nil {
		t.Fatal(err)
	}
	waitRunning(t, ss)

	if err := ss.Prompt("second"); !errors.Is(err, ErrBusy) {
		t.Errorf("second Prompt error = %v, want ErrBusy", err)
	}
	if err := ss.Compact(); !errors.Is(err, ErrBusy) {
		t.Errorf("Compact error = %v, want ErrBusy", err)
	}
	close(provider.block)
	if _, err := drainUntilDone(t, ss); err != nil {
		t.Fatalf("run error: %v", err)
	}
}

func TestAbortCancelsRun(t *testing.T) {
	provider := &scriptedProvider{reply: "ok", block: make(chan struct{})}
	m, _ := newTestManager(t, provider)

	ss, err := m.Create("conn1", CreateParams{})
	if err != nil {
		t.Fatal(err)
	}
	if err := ss.Prompt("hi"); err != nil {
		t.Fatal(err)
	}
	waitRequests(t, provider, 1) // provider mid-stream, blocked
	ss.Abort()

	// The run always terminates with a Done event; the abort surfaces either
	// as an aborted assistant message or as a context-canceled run error
	// (depending on which emit observes cancellation first — same semantics
	// as the TUI runner).
	_, runErr := drainUntilDone(t, ss)
	if runErr != nil && !errors.Is(runErr, context.Canceled) {
		t.Errorf("run error = %v, want nil or context.Canceled", runErr)
	}
	if ss.Running() {
		t.Error("session still running after abort completion")
	}
}

func TestSteerRequiresActiveRun(t *testing.T) {
	provider := &scriptedProvider{reply: "ok", block: make(chan struct{})}
	m, _ := newTestManager(t, provider)

	ss, err := m.Create("conn1", CreateParams{})
	if err != nil {
		t.Fatal(err)
	}
	if err := ss.Steer("nope"); !errors.Is(err, ErrNotRunning) {
		t.Errorf("Steer while idle = %v, want ErrNotRunning", err)
	}
	if err := ss.FollowUp("nope"); !errors.Is(err, ErrNotRunning) {
		t.Errorf("FollowUp while idle = %v, want ErrNotRunning", err)
	}

	if err := ss.Prompt("hi"); err != nil {
		t.Fatal(err)
	}
	// Wait until the provider is mid-stream so the steering message cannot be
	// drained into the first turn's initial poll.
	waitRequests(t, provider, 1)
	if err := ss.Steer("also do this"); err != nil {
		t.Errorf("Steer while running = %v, want nil", err)
	}
	close(provider.block)
	if _, err := drainUntilDone(t, ss); err != nil {
		t.Fatalf("run error: %v", err)
	}
	// The steering message was injected: the provider saw a second request
	// containing it.
	if provider.numRequests() < 2 {
		t.Errorf("provider requests = %d, want >= 2 (steering injects a turn)", provider.numRequests())
	}
}

func TestOwnershipAndRelease(t *testing.T) {
	provider := &scriptedProvider{reply: "ok"}
	m, _ := newTestManager(t, provider)

	ss, err := m.Create("conn1", CreateParams{})
	if err != nil {
		t.Fatal(err)
	}

	// Another connection cannot act on the owned session.
	if _, err := m.Get("conn2", ss.ID()); !errors.Is(err, ErrNotOwner) {
		t.Errorf("Get from conn2 = %v, want ErrNotOwner", err)
	}

	// After release (disconnect), conn2 can claim it via Resume.
	m.ReleaseOwner("conn1")
	got, err := m.Resume("conn2", ss.ID())
	if err != nil {
		t.Fatalf("Resume from conn2 after release: %v", err)
	}
	if got != ss {
		t.Error("Resume returned a different live session instance")
	}
}

func TestReleaseAbortsActiveRun(t *testing.T) {
	provider := &scriptedProvider{reply: "ok", block: make(chan struct{})}
	m, _ := newTestManager(t, provider)

	ss, err := m.Create("conn1", CreateParams{})
	if err != nil {
		t.Fatal(err)
	}
	if err := ss.Prompt("hi"); err != nil {
		t.Fatal(err)
	}
	waitRequests(t, provider, 1)
	m.ReleaseOwner("conn1")
	if _, err := drainUntilDone(t, ss); err != nil && !errors.Is(err, context.Canceled) {
		t.Fatalf("run error after release = %v, want nil or context.Canceled", err)
	}
	if ss.Running() {
		t.Error("run still active after ReleaseOwner")
	}
}

func TestResumeFromDiskRoundTrip(t *testing.T) {
	provider := &scriptedProvider{reply: "persisted reply"}
	m, _ := newTestManager(t, provider)

	ss, err := m.Create("conn1", CreateParams{})
	if err != nil {
		t.Fatal(err)
	}
	if err := ss.Prompt("remember me"); err != nil {
		t.Fatal(err)
	}
	if _, err := drainUntilDone(t, ss); err != nil {
		t.Fatal(err)
	}
	id := ss.ID()
	if err := m.Close("conn1", id); err != nil {
		t.Fatal(err)
	}

	// Resume re-opens from disk with full history.
	resumed, err := m.Resume("conn2", id)
	if err != nil {
		t.Fatal(err)
	}
	msgs := resumed.Messages()
	if len(msgs) != 2 {
		t.Fatalf("resumed %d messages, want 2", len(msgs))
	}
	if !strings.Contains(msgs[0].Content[0].Text, "remember me") {
		t.Errorf("resumed first message = %q, want prompt text", msgs[0].Content[0].Text)
	}

	// Continue the conversation on the resumed session.
	if err := resumed.Prompt("and again"); err != nil {
		t.Fatal(err)
	}
	if _, err := drainUntilDone(t, resumed); err != nil {
		t.Fatal(err)
	}
	if got := len(resumed.Messages()); got != 4 {
		t.Errorf("messages after second turn = %d, want 4", got)
	}
}

func TestResumeUnknownSession(t *testing.T) {
	provider := &scriptedProvider{reply: "ok"}
	m, _ := newTestManager(t, provider)
	if _, err := m.Resume("conn1", "no-such-id"); !errors.Is(err, ErrNotFound) {
		t.Errorf("Resume unknown = %v, want ErrNotFound", err)
	}
}

func TestConcurrentSessions(t *testing.T) {
	provider := &scriptedProvider{reply: "parallel"}
	m, _ := newTestManager(t, provider)

	var wg sync.WaitGroup
	for i := 0; i < 4; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			connID := "conn" + string(rune('a'+i))
			ss, err := m.Create(connID, CreateParams{})
			if err != nil {
				t.Error(err)
				return
			}
			if err := ss.Prompt("hi"); err != nil {
				t.Error(err)
				return
			}
			if _, err := drainUntilDone(t, ss); err != nil {
				t.Error(err)
			}
		}(i)
	}
	wg.Wait()
}

func TestSetModelBusyGuard(t *testing.T) {
	provider := &scriptedProvider{reply: "ok", block: make(chan struct{})}
	m, _ := newTestManager(t, provider)

	ss, err := m.Create("conn1", CreateParams{})
	if err != nil {
		t.Fatal(err)
	}
	if err := ss.Prompt("hi"); err != nil {
		t.Fatal(err)
	}
	waitRunning(t, ss)
	if err := m.SetModel("conn1", ss.ID(), "test", "other-model"); !errors.Is(err, ErrBusy) {
		t.Errorf("SetModel while running = %v, want ErrBusy", err)
	}
	close(provider.block)
	if _, err := drainUntilDone(t, ss); err != nil {
		t.Fatal(err)
	}
	if err := m.SetModel("conn1", ss.ID(), "test", "other-model"); err != nil {
		t.Errorf("SetModel while idle = %v, want nil", err)
	}
	if got := ss.ModelID(); got != "test/other-model" {
		t.Errorf("ModelID = %q, want test/other-model", got)
	}
}

// modelHook records the SetModel calls a ServerSession forwards to its hook
// dispatcher (session.start payloads must not keep reporting a stale model).
type modelHook struct {
	provider string
	model    string
}

func (m *modelHook) SetModel(provider, model string) {
	m.provider, m.model = provider, model
}

func (m *modelHook) WrapSink(inner agent.EventSink) agent.EventSink { return inner }

func TestSetModelUpdatesHooks(t *testing.T) {
	provider := &scriptedProvider{reply: "ok"}
	m, _ := newTestManager(t, provider)
	ss, err := m.Create("conn1", CreateParams{})
	if err != nil {
		t.Fatal(err)
	}
	hook := &modelHook{}
	ss.mu.Lock()
	ss.cfg.Hooks = hook
	ss.mu.Unlock()
	if err := ss.SetModel(provider, llm.Model{Provider: "other", ID: "other-model"}); err != nil {
		t.Fatal(err)
	}
	if hook.provider != "other" || hook.model != "other-model" {
		t.Fatalf("hook model = %s/%s, want other/other-model", hook.provider, hook.model)
	}
}

func TestSessionEffortDefaultOverrideAndUpdate(t *testing.T) {
	provider := &scriptedProvider{reply: "ok"}
	t.Setenv("MYAGENT_DIR", t.TempDir())
	ctx, cancel := context.WithCancel(context.Background())
	manager := NewManager(ctx, Options{
		Resolve: func(providerName, modelID string) (llm.Provider, llm.Model, error) {
			return provider, llm.Model{ID: "test-model", Provider: "test"}, nil
		},
		DefaultCwd:    t.TempDir(),
		DefaultEffort: llm.EffortMedium,
	})
	t.Cleanup(func() { cancel(); manager.Shutdown() })

	defaultSession, err := manager.Create("conn1", CreateParams{})
	if err != nil {
		t.Fatal(err)
	}
	if got := defaultSession.Effort(); got != llm.EffortMedium {
		t.Fatalf("default effort = %q, want medium", got)
	}
	overridden, err := manager.Create("conn2", CreateParams{Effort: llm.EffortMax})
	if err != nil {
		t.Fatal(err)
	}
	if got := overridden.Effort(); got != llm.EffortMax {
		t.Fatalf("override effort = %q, want max", got)
	}
	if err := manager.SetEffort("conn2", overridden.ID(), llm.EffortLow); err != nil {
		t.Fatal(err)
	}
	if err := overridden.Prompt("hi"); err != nil {
		t.Fatal(err)
	}
	if _, err := drainUntilDone(t, overridden); err != nil {
		t.Fatal(err)
	}
	if got := provider.request(provider.numRequests() - 1).Effort; got != llm.EffortLow {
		t.Errorf("request effort = %q, want low", got)
	}
}

func TestCreateRejectsInvalidEffortBeforePersistingSession(t *testing.T) {
	t.Setenv("MYAGENT_DIR", t.TempDir())
	ctx, cancel := context.WithCancel(context.Background())
	manager := NewManager(ctx, Options{
		Resolve: func(providerName, modelID string) (llm.Provider, llm.Model, error) {
			return nil, llm.Model{ID: "plain", Provider: "test", ReasoningKnown: true}, nil
		},
		DefaultCwd: t.TempDir(),
	})
	t.Cleanup(func() { cancel(); manager.Shutdown() })

	if _, err := manager.Create("conn1", CreateParams{Effort: llm.EffortHigh}); err == nil {
		t.Fatal("Create accepted reasoning effort for a known non-reasoning model")
	}
	infos, err := session.List()
	if err != nil {
		t.Fatal(err)
	}
	if len(infos) != 0 {
		t.Fatalf("persisted sessions after rejected create = %d, want 0", len(infos))
	}
}

func TestSetEffortBusyGuard(t *testing.T) {
	provider := &scriptedProvider{reply: "ok", block: make(chan struct{})}
	m, _ := newTestManager(t, provider)
	ss, err := m.Create("conn1", CreateParams{})
	if err != nil {
		t.Fatal(err)
	}
	if err := ss.Prompt("hi"); err != nil {
		t.Fatal(err)
	}
	waitRunning(t, ss)
	if err := m.SetEffort("conn1", ss.ID(), llm.EffortHigh); !errors.Is(err, ErrBusy) {
		t.Errorf("SetEffort while running = %v, want ErrBusy", err)
	}
	close(provider.block)
	if _, err := drainUntilDone(t, ss); err != nil {
		t.Fatal(err)
	}
}

func TestManagerShutdownCancelsRuns(t *testing.T) {
	provider := &scriptedProvider{reply: "ok", block: make(chan struct{})}
	m, cancel := newTestManager(t, provider)

	ss, err := m.Create("conn1", CreateParams{})
	if err != nil {
		t.Fatal(err)
	}
	if err := ss.Prompt("hi"); err != nil {
		t.Fatal(err)
	}
	waitRunning(t, ss)
	cancel()
	m.Shutdown()

	deadline := time.After(5 * time.Second)
	for ss.Running() {
		select {
		case <-deadline:
			t.Fatal("run did not stop after shutdown")
		case <-time.After(10 * time.Millisecond):
		}
	}
	if err := ss.Prompt("again"); !errors.Is(err, ErrClosed) {
		t.Errorf("Prompt after shutdown = %v, want ErrClosed", err)
	}
}

// waitRunning polls until the session reports an active run.
func waitRunning(t *testing.T, ss *ServerSession) {
	t.Helper()
	deadline := time.After(5 * time.Second)
	for !ss.Running() {
		select {
		case <-deadline:
			t.Fatal("run never started")
		case <-time.After(5 * time.Millisecond):
		}
	}
}

// waitRequests polls until the provider has served at least n Stream calls,
// i.e. the run has actually reached the provider (not just started).
func waitRequests(t *testing.T, p *scriptedProvider, n int) {
	t.Helper()
	deadline := time.After(5 * time.Second)
	for p.numRequests() < n {
		select {
		case <-deadline:
			t.Fatalf("provider never reached %d requests", n)
		case <-time.After(5 * time.Millisecond):
		}
	}
}

func TestSetDisabledToolsFiltersRegistry(t *testing.T) {
	provider := &scriptedProvider{reply: "ok"}
	m, _ := newTestManager(t, provider)

	ss, err := m.Create("conn1", CreateParams{})
	if err != nil {
		t.Fatal(err)
	}
	if got := ss.DisabledTools(); len(got) != 0 {
		t.Fatalf("initial disabled tools = %v, want empty", got)
	}
	if err := m.SetDisabledTools("conn1", ss.ID(), []string{"bash", "write"}); err != nil {
		t.Fatalf("SetDisabledTools: %v", err)
	}
	if got, want := ss.DisabledTools(), []string{"bash", "write"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("DisabledTools = %v, want %v", got, want)
	}
	want := []string{"read", "edit", "subagent"}
	if got := ss.cfg.Registry.Names(); !reflect.DeepEqual(got, want) {
		t.Fatalf("registry = %v, want %v", got, want)
	}
	if strings.Contains(ss.cfg.SystemPrompt, "- bash:") {
		t.Fatalf("prompt still advertises bash:\n%s", ss.cfg.SystemPrompt)
	}

	// Clearing the deny list restores every tool.
	if err := m.SetDisabledTools("conn1", ss.ID(), nil); err != nil {
		t.Fatalf("SetDisabledTools clear: %v", err)
	}
	if got := len(ss.cfg.Registry.Names()); got != 5 {
		t.Fatalf("registry after clear has %d tools, want 5", got)
	}
}

func TestSetDisabledToolsBusyGuard(t *testing.T) {
	provider := &scriptedProvider{reply: "ok", block: make(chan struct{})}
	m, _ := newTestManager(t, provider)

	ss, err := m.Create("conn1", CreateParams{})
	if err != nil {
		t.Fatal(err)
	}
	if err := ss.Prompt("hi"); err != nil {
		t.Fatal(err)
	}
	waitRunning(t, ss)
	if err := m.SetDisabledTools("conn1", ss.ID(), []string{"bash"}); !errors.Is(err, ErrBusy) {
		t.Errorf("SetDisabledTools while running = %v, want ErrBusy", err)
	}
	close(provider.block)
	if _, err := drainUntilDone(t, ss); err != nil {
		t.Fatal(err)
	}
	if got := ss.DisabledTools(); len(got) != 0 {
		t.Errorf("disabled tools changed despite ErrBusy: %v", got)
	}
}

// catalogNames flattens a ToolCatalog result to names, which is what a client
// renders as rows.
func catalogNames(infos []ToolInfo) []string {
	out := make([]string, 0, len(infos))
	for _, info := range infos {
		out = append(out, info.Name)
	}
	return out
}

func TestToolCatalogListsRegistryTools(t *testing.T) {
	provider := &scriptedProvider{reply: "ok"}
	m, _ := newTestManager(t, provider)

	ss, err := m.Create("conn1", CreateParams{})
	if err != nil {
		t.Fatal(err)
	}
	available, disabled, running, err := m.ToolCatalog("conn1", ss.ID())
	if err != nil {
		t.Fatalf("ToolCatalog: %v", err)
	}
	// Registry order, not sorted: read/write/edit/bash then subagent.
	if got, want := catalogNames(available), []string{"read", "write", "edit", "bash", "subagent"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("catalog = %v, want %v", got, want)
	}
	if len(disabled) != 0 {
		t.Errorf("initial disabled = %v, want empty", disabled)
	}
	if running {
		t.Error("running = true on an idle session")
	}
	// Descriptions come from the tools themselves, so a client never has to
	// hardcode what a tool does.
	for _, info := range available {
		if strings.TrimSpace(info.Description) == "" {
			t.Errorf("tool %q has no description", info.Name)
		}
	}
}

func TestToolCatalogIncludesWebSearchWhenConfigured(t *testing.T) {
	t.Setenv("MYAGENT_DIR", t.TempDir())
	provider := &scriptedProvider{reply: "ok"}
	webSearch, err := tools.NewWebSearchTool(tools.WebSearchOptions{})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	m := NewManager(ctx, Options{
		Resolve: func(providerName, modelID string) (llm.Provider, llm.Model, error) {
			return provider, llm.Model{ID: "test-model", Provider: "test"}, nil
		},
		DefaultCwd: t.TempDir(),
		WebSearch:  webSearch,
	})
	defer m.Shutdown()

	ss, err := m.Create("conn1", CreateParams{})
	if err != nil {
		t.Fatal(err)
	}
	available, _, _, err := m.ToolCatalog("conn1", ss.ID())
	if err != nil {
		t.Fatalf("ToolCatalog: %v", err)
	}
	want := []string{"read", "write", "edit", "bash", "websearch", "subagent"}
	if got := catalogNames(available); !reflect.DeepEqual(got, want) {
		t.Fatalf("catalog = %v, want %v", got, want)
	}
}

// A disabled tool must still be OFFERED so the client can re-enable it; only
// the deny list changes, never the row set.
func TestToolCatalogKeepsDisabledToolsOffered(t *testing.T) {
	provider := &scriptedProvider{reply: "ok"}
	m, _ := newTestManager(t, provider)

	ss, err := m.Create("conn1", CreateParams{})
	if err != nil {
		t.Fatal(err)
	}
	if err := m.SetDisabledTools("conn1", ss.ID(), []string{"bash"}); err != nil {
		t.Fatalf("SetDisabledTools: %v", err)
	}
	available, disabled, _, err := m.ToolCatalog("conn1", ss.ID())
	if err != nil {
		t.Fatalf("ToolCatalog: %v", err)
	}
	if got, want := catalogNames(available), []string{"read", "write", "edit", "bash", "subagent"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("catalog after disabling bash = %v, want %v", got, want)
	}
	if got, want := disabled, []string{"bash"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("disabled = %v, want %v", got, want)
	}
}

// newProfiledManager builds a Manager whose DefaultCwd carries a plugins.json
// declaring one profile with a restricted tool allowlist.
func newProfiledManager(t *testing.T, provider llm.Provider, profileName string, allow []string) *Manager {
	t.Helper()
	t.Setenv("MYAGENT_DIR", t.TempDir())
	cwd := t.TempDir()
	if err := os.MkdirAll(filepath.Join(cwd, ".myagent"), 0o755); err != nil {
		t.Fatal(err)
	}
	allowJSON, err := json.Marshal(allow)
	if err != nil {
		t.Fatal(err)
	}
	// description is required by plugin.validateProfile; without it the profile
	// is skipped with a warning rather than failing the load.
	body := `{"profiles":[{"name":"` + profileName +
		`","description":"test profile","tools":` + string(allowJSON) + `}]}`
	if err := os.WriteFile(filepath.Join(cwd, ".myagent", "plugins.json"), []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	m := NewManager(ctx, Options{
		Resolve: func(providerName, modelID string) (llm.Provider, llm.Model, error) {
			if modelID == "" {
				modelID = "test-model"
			}
			return provider, llm.Model{ID: modelID, Provider: "test", BaseURL: "http://unused"}, nil
		},
		DefaultCwd: cwd,
	})
	t.Cleanup(func() {
		cancel()
		m.Shutdown()
	})
	return m
}

// A tool the active profile excludes is not toggleable, so the catalog must
// omit it — offering it would let the client stage a name that can never take
// effect.
//
// Activation goes through Manager.SetProfile rather than CreateParams.Profile
// because wrap() applies a create-time profile to the registry without
// recording it as the session's active profile (see
// TestToolCatalogCreateTimeProfileIsNotRecorded).
func TestToolCatalogExcludesProfileFilteredTools(t *testing.T) {
	provider := &scriptedProvider{reply: "ok"}
	m := newProfiledManager(t, provider, "readonly", []string{"read", "edit"})

	ss, err := m.Create("conn1", CreateParams{})
	if err != nil {
		t.Fatal(err)
	}
	if err := m.SetProfile("conn1", ss.ID(), "readonly"); err != nil {
		t.Fatalf("SetProfile: %v", err)
	}
	if got := ss.ActiveProfile(); got != "readonly" {
		t.Fatalf("active profile = %q, want readonly", got)
	}
	available, _, _, err := m.ToolCatalog("conn1", ss.ID())
	if err != nil {
		t.Fatalf("ToolCatalog: %v", err)
	}
	if got, want := catalogNames(available), []string{"read", "edit"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("catalog under profile = %v, want %v", got, want)
	}
}

// wrap() applies a create-time profile to the session's registry but never
// records it, so ActiveProfile() reads "". The registry is genuinely filtered —
// only the record is missing.
//
// This is a pre-existing gap, not something ToolCatalog introduces, but it is
// what a /tools client observes: the catalog cannot tell that the session is
// running under a profile. Pinned here so the day wrap() starts recording the
// profile, this test fails and the catalog's behavior is re-examined
// deliberately rather than by accident.
func TestToolCatalogCreateTimeProfileIsNotRecorded(t *testing.T) {
	provider := &scriptedProvider{reply: "ok"}
	m := newProfiledManager(t, provider, "readonly", []string{"read", "edit"})

	ss, err := m.Create("conn1", CreateParams{Profile: "readonly"})
	if err != nil {
		t.Fatal(err)
	}
	// The session's own registry IS filtered...
	if got, want := ss.Config().Registry.Names(), []string{"read", "edit"}; !reflect.DeepEqual(got, want) {
		t.Errorf("session registry = %v, want %v", got, want)
	}
	// ...but the profile is not recorded as active.
	if got := ss.ActiveProfile(); got != "" {
		t.Errorf("active profile = %q, want empty (see test doc)", got)
	}
	// So the catalog offers the unfiltered base set for such a session.
	available, _, _, err := m.ToolCatalog("conn1", ss.ID())
	if err != nil {
		t.Fatalf("ToolCatalog: %v", err)
	}
	if got, want := catalogNames(available), []string{"read", "write", "edit", "bash", "subagent"}; !reflect.DeepEqual(got, want) {
		t.Errorf("catalog for create-time profile = %v, want %v", got, want)
	}
}

// An unknown profile name must not break the catalog: the client would
// otherwise be unable to show the picker at all. The base registry is offered
// instead. (SetDisabledTools still errors here, since silently dropping the
// profile would rewrite the session's system prompt.)
func TestToolCatalogToleratesUnknownProfile(t *testing.T) {
	provider := &scriptedProvider{reply: "ok"}
	m := newProfiledManager(t, provider, "readonly", []string{"read", "edit"})

	ss, err := m.Create("conn1", CreateParams{})
	if err != nil {
		t.Fatal(err)
	}
	// Force a stale profile the way an edited plugins.json would.
	if err := ss.SetProfile(nil, "", "", "deleted", nil); err != nil {
		t.Fatalf("SetProfile: %v", err)
	}
	available, _, _, err := m.ToolCatalog("conn1", ss.ID())
	if err != nil {
		t.Fatalf("ToolCatalog with unknown profile: %v", err)
	}
	if got, want := catalogNames(available), []string{"read", "write", "edit", "bash", "subagent"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("catalog with unknown profile = %v, want %v", got, want)
	}
}

func TestToolCatalogOwnershipAndBusy(t *testing.T) {
	provider := &scriptedProvider{reply: "ok", block: make(chan struct{})}
	m, _ := newTestManager(t, provider)

	ss, err := m.Create("conn1", CreateParams{})
	if err != nil {
		t.Fatal(err)
	}
	// Another connection does not own the session.
	if _, _, _, err := m.ToolCatalog("conn2", ss.ID()); !errors.Is(err, ErrNotOwner) {
		t.Errorf("ToolCatalog from a foreign connection = %v, want ErrNotOwner", err)
	}
	if err := ss.Prompt("hi"); err != nil {
		t.Fatal(err)
	}
	waitRunning(t, ss)
	// Reading is allowed mid-run — only saving is refused — but `running` must
	// report true so a client can disable its Save button up front.
	_, _, running, err := m.ToolCatalog("conn1", ss.ID())
	if err != nil {
		t.Fatalf("ToolCatalog while running: %v", err)
	}
	if !running {
		t.Error("running = false while a run is in flight")
	}
	close(provider.block)
	if _, err := drainUntilDone(t, ss); err != nil {
		t.Fatal(err)
	}
}

// newTestManagerWithSaver builds a Manager whose SaveDisabledTools hook records
// every persisted deny list, mirroring the server's config.json wiring.
func newTestManagerWithSaver(t *testing.T, provider llm.Provider) (*Manager, *[][]string, func(error)) {
	t.Helper()
	t.Setenv("MYAGENT_DIR", t.TempDir())
	ctx, cancel := context.WithCancel(context.Background())
	saved := &[][]string{}
	var saveErr error
	save := func(disabled []string) error {
		if saveErr != nil {
			return saveErr
		}
		*saved = append(*saved, append([]string(nil), disabled...))
		return nil
	}
	m := NewManager(ctx, Options{
		Resolve: func(providerName, modelID string) (llm.Provider, llm.Model, error) {
			if modelID == "" {
				modelID = "test-model"
			}
			return provider, llm.Model{ID: modelID, Provider: "test", BaseURL: "http://unused"}, nil
		},
		DefaultCwd:        t.TempDir(),
		SaveDisabledTools: save,
	})
	t.Cleanup(func() {
		cancel()
		m.Shutdown()
	})
	return m, saved, func(err error) { saveErr = err }
}

func TestSetDisabledToolsPersistsToConfig(t *testing.T) {
	t.Setenv("MYAGENT_DIR", t.TempDir())
	provider := &scriptedProvider{reply: "ok"}
	m, saved, _ := newTestManagerWithSaver(t, provider)

	ss, err := m.Create("conn1", CreateParams{})
	if err != nil {
		t.Fatal(err)
	}
	if err := m.SetDisabledTools("conn1", ss.ID(), []string{"bash"}); err != nil {
		t.Fatalf("SetDisabledTools: %v", err)
	}
	if len(*saved) != 1 {
		t.Fatalf("save calls = %d, want 1", len(*saved))
	}
	if want := []string{"bash"}; !reflect.DeepEqual((*saved)[0], want) {
		t.Fatalf("persisted = %v, want %v", (*saved)[0], want)
	}
}

func TestSetDisabledToolsSaveErrorLeavesSessionUntouched(t *testing.T) {
	provider := &scriptedProvider{reply: "ok"}
	m, saved, setErr := newTestManagerWithSaver(t, provider)
	setErr(errors.New("disk full"))

	ss, err := m.Create("conn1", CreateParams{})
	if err != nil {
		t.Fatal(err)
	}
	if err := m.SetDisabledTools("conn1", ss.ID(), []string{"bash"}); err == nil {
		t.Fatal("SetDisabledTools = nil, want save error")
	}
	if got := ss.DisabledTools(); len(got) != 0 {
		t.Errorf("session disabled tools = %v, want unchanged after save failure", got)
	}
	if got := ss.cfg.Registry.Names(); !reflect.DeepEqual(got, []string{"read", "write", "edit", "bash", "subagent"}) {
		t.Errorf("registry = %v, want all 4 tools after save failure", got)
	}
	if len(*saved) != 0 {
		t.Errorf("saver recorded %v, want nothing", *saved)
	}
}

func TestSetDisabledToolsUpdatesNewSessionDefault(t *testing.T) {
	provider := &scriptedProvider{reply: "ok"}
	m, _, _ := newTestManagerWithSaver(t, provider)

	ss, err := m.Create("conn1", CreateParams{})
	if err != nil {
		t.Fatal(err)
	}
	if err := m.SetDisabledTools("conn1", ss.ID(), []string{"bash", "write"}); err != nil {
		t.Fatalf("SetDisabledTools: %v", err)
	}
	// A session created after the change inherits it, so the boot-time list
	// does not resurrect the tools the user just turned off.
	ss2, err := m.Create("conn1", CreateParams{})
	if err != nil {
		t.Fatal(err)
	}
	if got, want := ss2.cfg.Registry.Names(), []string{"read", "edit", "subagent"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("new session registry = %v, want %v", got, want)
	}
}

// TestSetDisabledToolsPersistsConfigJSON exercises the real config.Save wiring
// (as serve.go installs it) and confirms the deny list is readable from
// config.json on the next load.
func TestSetDisabledToolsPersistsConfigJSON(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("MYAGENT_DIR", dir)
	provider := &scriptedProvider{reply: "ok"}
	ctx, cancel := context.WithCancel(context.Background())
	m := NewManager(ctx, Options{
		Resolve: func(providerName, modelID string) (llm.Provider, llm.Model, error) {
			return provider, llm.Model{ID: "test-model", Provider: "test", BaseURL: "http://unused"}, nil
		},
		DefaultCwd: t.TempDir(),
		SaveDisabledTools: func(disabled []string) error {
			return config.Update(func(current *config.Config) error {
				current.DisabledTools = append([]string(nil), disabled...)
				return nil
			})
		},
	})
	defer func() {
		cancel()
		m.Shutdown()
	}()

	ss, err := m.Create("conn1", CreateParams{})
	if err != nil {
		t.Fatal(err)
	}
	if err := config.Update(func(cfg *config.Config) error {
		cfg.WelcomeStyle = "rain"
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if err := m.SetDisabledTools("conn1", ss.ID(), []string{"bash", "edit"}); err != nil {
		t.Fatalf("SetDisabledTools: %v", err)
	}
	reloaded, err := config.Load()
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"bash", "edit"}; !reflect.DeepEqual(reloaded.DisabledTools, want) {
		t.Fatalf("config.json disabledTools = %v, want %v", reloaded.DisabledTools, want)
	}
	if reloaded.WelcomeStyle != "rain" {
		t.Fatal("tools save lost an external welcome style update")
	}
}

// subagentProvider drives a parent that launches one background subagent. The
// child (request without the subagent tool) blocks on childGate.
type subagentProvider struct {
	mu         sync.Mutex
	parentReqs int
	childReqs  int
	childGate  chan struct{}
}

func (p *subagentProvider) Stream(ctx context.Context, _ llm.Model, req llm.Request) (<-chan llm.StreamEvent, error) {
	isParent := false
	for _, tl := range req.Tools {
		if tl.Name == "subagent" {
			isParent = true
		}
	}
	p.mu.Lock()
	var msg types.Message
	if isParent {
		switch p.parentReqs {
		case 0:
			msg = types.Message{StopReason: types.StopToolUse, Content: []types.ContentBlock{
				{Type: types.ContentToolCall, ID: "call-1", Name: "subagent", Arguments: map[string]any{"prompt": "investigate"}}}}
		case 1:
			msg = types.Message{StopReason: types.StopStop, Content: []types.ContentBlock{types.TextBlock("launched")}}
		default:
			msg = types.Message{StopReason: types.StopStop, Content: []types.ContentBlock{types.TextBlock("all done")}}
		}
		p.parentReqs++
	} else {
		p.childReqs++
		msg = types.Message{StopReason: types.StopStop, Content: []types.ContentBlock{types.TextBlock("child result")}}
	}
	p.mu.Unlock()
	msg.Role = types.RoleAssistant
	out := make(chan llm.StreamEvent, 1)
	go func() {
		defer close(out)
		if !isParent {
			select {
			case <-p.childGate:
			case <-ctx.Done():
				return
			}
		}
		out <- llm.StreamEvent{Type: "done", Message: &msg}
	}()
	return out, nil
}

func TestBackgroundSubagentCompletionResumesRun(t *testing.T) {
	provider := &subagentProvider{childGate: make(chan struct{})}
	m, _ := newTestManager(t, provider)
	ss, err := m.Create("conn1", CreateParams{})
	if err != nil {
		t.Fatal(err)
	}
	if err := ss.Prompt("go"); err != nil {
		t.Fatal(err)
	}

	// The parent finishes its own turn while the child is still blocked; the
	// run must stay active (idle) instead of emitting Done.
	deadline := time.After(5 * time.Second)
	for {
		provider.mu.Lock()
		n := provider.parentReqs
		provider.mu.Unlock()
		if n >= 2 {
			break
		}
		select {
		case <-deadline:
			t.Fatal("parent never finished its first turn")
		case <-time.After(5 * time.Millisecond):
		}
	}
	time.Sleep(100 * time.Millisecond)
	if !ss.Running() {
		t.Fatal("run ended while a background subagent was still running")
	}
	close(provider.childGate)

	events, runErr := drainUntilDone(t, ss)
	if runErr != nil {
		t.Fatalf("run error: %v", runErr)
	}
	var completions int
	for _, ev := range events {
		if ev.Type == types.EventMessageEnd && ev.Message != nil &&
			ev.Message.Source == types.SourceSubagentCompletion {
			completions++
			if ev.Message.Role != types.RoleUser || !strings.Contains(ev.Message.Content[0].Text, "child result") {
				t.Errorf("bad completion message: %+v", ev.Message)
			}
		}
	}
	if completions != 1 {
		t.Fatalf("completion events = %d, want 1", completions)
	}
	if provider.parentReqs != 3 {
		t.Errorf("parent requests = %d, want 3 (launch, ack, resume)", provider.parentReqs)
	}
	if last := eventTypes(events); last[len(last)-1] != types.EventAgentEnd {
		t.Errorf("last event = %v, want agent_end", last[len(last)-1])
	}
}
