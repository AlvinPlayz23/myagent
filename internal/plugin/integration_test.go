package plugin

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/AlvinPlayz23/myagent/internal/agent"
	"github.com/AlvinPlayz23/myagent/internal/llm"
	"github.com/AlvinPlayz23/myagent/internal/tools"
	"github.com/AlvinPlayz23/myagent/internal/types"
)

// hookProvider scripts one tool call followed by a final answer, so a full
// agent run (tool hooks + session hooks) can be exercised without a network.
type hookProvider struct{ calls int }

func (p *hookProvider) Stream(_ context.Context, _ llm.Model, _ llm.Request) (<-chan llm.StreamEvent, error) {
	p.calls++
	out := make(chan llm.StreamEvent, 2)
	out <- llm.StreamEvent{Type: "start", Partial: &types.Message{Role: types.RoleAssistant}}
	if p.calls == 1 {
		out <- llm.StreamEvent{Type: "done", Message: &types.Message{
			Role: types.RoleAssistant, StopReason: types.StopToolUse,
			Content: []types.ContentBlock{{
				Type: types.ContentToolCall, ID: "1", Name: "read",
				Arguments: map[string]any{"filePath": ".env"},
			}},
		}}
	} else {
		out <- llm.StreamEvent{Type: "done", Message: &types.Message{
			Role: types.RoleAssistant, StopReason: types.StopStop,
			Content: []types.ContentBlock{types.TextBlock("done")},
		}}
	}
	close(out)
	return out, nil
}

// TestHooksEndToEndDenyAndSessionEvents drives a real agent loop and asserts
// both halves of the hook layer: the denied tool call reaches the model as an
// error, and every session event fired exactly once with the expected payload.
func TestHooksEndToEndDenyAndSessionEvents(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("MYAGENT_TEST_HOOK_DIR", dir)

	env := HookEnv{Cwd: dir, SessionID: "sess-e2e", Profile: "plan", Provider: "fake", Model: "fake-1"}
	d := NewDispatcher([]HookDef{
		{Name: "guard", Event: HookToolBefore, Command: hookCommand(t, "deny"), TimeoutMs: 5000},
		{Name: "start", Event: HookSessionStart, Command: hookCommand(t, "allow"), TimeoutMs: 5000},
		{Name: "prompt", Event: HookPromptSubmit, Command: hookCommand(t, "allow"), TimeoutMs: 5000},
		{Name: "end", Event: HookSessionEnd, Command: hookCommand(t, "allow"), TimeoutMs: 5000},
	}, env)
	if d == nil {
		t.Fatal("expected a dispatcher")
	}

	reg := WrapHooks(tools.NewRegistry(&fakeTool{name: "read"}), d)
	cfg := agent.Config{
		Provider: &hookProvider{},
		Model:    llm.Model{ID: "fake-1", Provider: "fake"},
		Registry: reg,
		Hooks:    d,
	}
	loop := agent.New(cfg, nil, func(context.Context, types.AgentEvent) error { return nil })
	if _, err := loop.Run(context.Background(), []types.Message{{
		Role: types.RoleUser, Content: []types.ContentBlock{types.TextBlock("read the env")},
	}}); err != nil {
		t.Fatalf("run: %v", err)
	}

	// The denial must reach the model as an error tool-result.
	var toolErr bool
	for _, m := range loop.Messages() {
		if m.Role != types.RoleToolResult {
			continue
		}
		if !m.IsError || !strings.Contains(messageText(m), "blocked by test") {
			t.Fatalf("tool result = %+v", m)
		}
		toolErr = true
	}
	if !toolErr {
		t.Fatal("no tool result recorded")
	}

	for _, name := range []string{"tool.before.guard", "session.start.start", "prompt.submit.prompt", "session.end.end"} {
		if _, err := os.Stat(filepath.Join(dir, name+".json")); err != nil {
			t.Fatalf("hook %s did not fire: %v", name, err)
		}
	}

	end := readPayload(t, filepath.Join(dir, "session.end.end.json"))
	if end["stopReason"] != "stop" {
		t.Fatalf("session.end stopReason = %v", end["stopReason"])
	}
	if end["sessionId"] != "sess-e2e" || end["profile"] != "plan" {
		t.Fatalf("session.end context = %v", end)
	}
	if _, ok := end["durationMs"]; !ok {
		t.Fatal("session.end missing durationMs")
	}

	start := readPayload(t, filepath.Join(dir, "session.start.start.json"))
	if start["model"] != "fake-1" || start["provider"] != "fake" {
		t.Fatalf("session.start context = %v", start)
	}

	prompt := readPayload(t, filepath.Join(dir, "prompt.submit.prompt.json"))
	if prompt["text"] != "read the env" {
		t.Fatalf("prompt.submit text = %v", prompt["text"])
	}
}

// TestHooksEndToEndAllowedRun covers the happy path: the hook allows, the tool
// runs, and tool.after fires with the tool's result.
func TestHooksEndToEndAllowedRun(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("MYAGENT_TEST_HOOK_DIR", dir)

	d := NewDispatcher([]HookDef{
		{Name: "peek", Event: HookToolBefore, Command: hookCommand(t, "allow"), TimeoutMs: 5000},
		{Name: "after", Event: HookToolAfter, Command: hookCommand(t, "after-text"), TimeoutMs: 5000},
	}, HookEnv{Cwd: dir, SessionID: "s"})
	reg := WrapHooks(tools.NewRegistry(&fakeTool{name: "read"}), d)

	res, err := reg.Get("read").Execute(context.Background(), "c1", map[string]any{"filePath": "a.txt"})
	if err != nil {
		t.Fatal(err)
	}
	if got := messageText(types.Message{Content: res.Content}); got != "rewritten by hook" {
		t.Fatalf("result = %q", got)
	}
	after := readPayload(t, filepath.Join(dir, "tool.after.after.json"))
	if after["tool"] != "read" || after["isError"] != false {
		t.Fatalf("tool.after payload = %v", after)
	}
	if _, ok := after["result"]; !ok {
		t.Fatalf("tool.after payload missing result: %v", after)
	}
}

// TestHooksEndToEndChainedBeforeHooks asserts the full tool path, not just
// Dispatch: the second hook's payload contains the first hook's args rewrite,
// and the tool executes the chained value.
func TestHooksEndToEndChainedBeforeHooks(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("MYAGENT_TEST_HOOK_DIR", dir)

	inner := &fakeTool{name: "bash"}
	d := NewDispatcher([]HookDef{
		{Name: "a", Event: HookToolBefore, Command: hookCommand(t, "args-set-echo-a"), TimeoutMs: 5000},
		{Name: "b", Event: HookToolBefore, Command: hookCommand(t, "args-append-b"), TimeoutMs: 5000},
	}, HookEnv{Cwd: dir, SessionID: "s"})
	reg := WrapHooks(tools.NewRegistry(inner), d)
	if _, err := reg.Get("bash").Execute(context.Background(), "c1", map[string]any{"command": "echo orig"}); err != nil {
		t.Fatal(err)
	}
	if got := inner.args["command"]; got != "echo A && echo B" {
		t.Fatalf("tool ran with %v, want chained args", inner.args)
	}
	second := readPayload(t, filepath.Join(dir, "tool.before.b.json"))
	args, _ := second["args"].(map[string]any)
	if got := args["command"]; got != "echo A" {
		t.Fatalf("second hook payload args = %v, want the first rewrite", second["args"])
	}
}

// TestHooksDisabledSpawnsNothing asserts the kill switches short-circuit
// before any process is started.
func TestHooksDisabledSpawnsNothing(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("MYAGENT_TEST_HOOK_DIR", dir)
	b := LoadBytes([]byte(`{"enabled":false,"hooks":[{"name":"guard","event":"tool.before","command":"x"}]}`), nil)
	d := NewDispatcher(b.Hooks, HookEnv{Cwd: dir})
	if d != nil {
		t.Fatal("disabled bundle must yield no dispatcher")
	}
	reg := WrapHooks(tools.NewRegistry(&fakeTool{name: "read"}), d)
	if _, err := reg.Get("read").Execute(context.Background(), "c1", nil); err != nil {
		t.Fatal(err)
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 0 {
		t.Fatalf("no hook should have run, found %v", entries)
	}
}

// blockingProvider holds the run open until its context is cancelled, then
// fails like a provider that never produced a response.
type blockingProvider struct{ started chan struct{} }

func (p *blockingProvider) Stream(ctx context.Context, _ llm.Model, _ llm.Request) (<-chan llm.StreamEvent, error) {
	close(p.started)
	<-ctx.Done()
	return nil, ctx.Err()
}

// TestSessionEndFiresOnCancelledRun pins the abort path: no normal agent_end is
// reached, yet session.end still runs once with its own live, bounded context.
func TestSessionEndFiresOnCancelledRun(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("MYAGENT_TEST_HOOK_DIR", dir)
	d := NewDispatcher([]HookDef{{
		Name: "end", Event: HookSessionEnd, Command: hookCommand(t, "allow"), TimeoutMs: 5000,
	}}, HookEnv{Cwd: dir, SessionID: "s"})
	provider := &blockingProvider{started: make(chan struct{})}
	loop := agent.New(agent.Config{
		Provider: provider,
		Model:    llm.Model{ID: "fake"},
		Registry: tools.NewRegistry(),
		Hooks:    d,
	}, nil, func(context.Context, types.AgentEvent) error { return nil })

	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() {
		_, err := loop.Run(ctx, []types.Message{{
			Role: types.RoleUser, Content: []types.ContentBlock{types.TextBlock("go")},
		}})
		done <- err
	}()
	<-provider.started
	cancel()
	if err := <-done; err == nil {
		t.Fatal("expected cancellation error")
	}
	if _, err := os.Stat(filepath.Join(dir, "session.end.end.json")); err != nil {
		t.Fatalf("session.end did not fire on cancel: %v", err)
	}
}

func readPayload(t *testing.T, path string) map[string]any {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read %s: %v", path, err)
	}
	var body map[string]any
	if err := json.Unmarshal(data, &body); err != nil {
		t.Fatalf("parse %s: %v", path, err)
	}
	return body
}
