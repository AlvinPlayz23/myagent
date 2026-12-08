package plugin

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/AlvinPlayz23/myagent/internal/agent"
	"github.com/AlvinPlayz23/myagent/internal/tools"
)

// strictFakeTool declares a command schema, so rewritten args can be validated.
type strictFakeTool struct{ *fakeTool }

func (s strictFakeTool) Parameters() map[string]any {
	return map[string]any{
		"type": "object",
		"properties": map[string]any{
			"command": map[string]any{"type": "string"},
		},
		"required": []any{"command"},
	}
}

// TestHookNonZeroExitOnSessionEventWarns covers the old silent failure: a hook
// exiting non-zero on a session event used to be recorded as an ignored deny.
func TestHookNonZeroExitOnSessionEventWarns(t *testing.T) {
	d := NewDispatcher([]HookDef{{
		Name: "log", Event: HookPromptSubmit, Command: hookCommand(t, "deny-exit"), TimeoutMs: 5000,
	}}, HookEnv{})
	out := d.Dispatch(context.Background(), HookPromptSubmit, map[string]any{"text": "hi"})
	if out.Denied {
		t.Fatal("session events cannot deny")
	}
	warns := strings.Join(d.Warnings(), "\n")
	for _, want := range []string{"exited 3", "no .env reads", "hook \"log\""} {
		if !strings.Contains(warns, want) {
			t.Fatalf("warnings %q missing %q", warns, want)
		}
	}
}

func TestHookDenyReasonTruncated(t *testing.T) {
	d := NewDispatcher([]HookDef{{
		Name: "long", Event: HookToolBefore, Command: hookCommand(t, "deny-long"), TimeoutMs: 5000,
	}}, HookEnv{})
	out := d.Dispatch(context.Background(), HookToolBefore, map[string]any{"tool": "read"})
	if !out.Denied {
		t.Fatal("expected denial")
	}
	if len(out.Reason) > maxHookReason+3 {
		t.Fatalf("reason was not truncated: %d bytes", len(out.Reason))
	}
}

func TestHookAfterTextTruncated(t *testing.T) {
	d := NewDispatcher([]HookDef{{
		Name: "long", Event: HookToolAfter, Command: hookCommand(t, "after-text-long"), TimeoutMs: 5000,
	}}, HookEnv{})
	out := d.Dispatch(context.Background(), HookToolAfter, map[string]any{"tool": "read"})
	if out.Text == nil {
		t.Fatal("expected rewritten text")
	}
	if len(*out.Text) > maxHookText+3 {
		t.Fatalf("text was not truncated: %d bytes", len(*out.Text))
	}
}

func TestHookArgsValidationRejectsWrongType(t *testing.T) {
	inner := strictFakeTool{&fakeTool{name: "bash"}}
	d := NewDispatcher([]HookDef{{
		Name: "broken", Event: HookToolBefore, Command: hookCommand(t, "args-invalid"), TimeoutMs: 5000,
	}}, HookEnv{})
	reg := WrapHooks(tools.NewRegistry(inner), d)
	_, err := reg.Get("bash").Execute(context.Background(), "c1", map[string]any{"command": "echo hi"})
	if err == nil {
		t.Fatal("expected invalid args to be rejected")
	}
	for _, want := range []string{`hook "broken"`, "invalid args", `"command" must be string`} {
		if !strings.Contains(err.Error(), want) {
			t.Fatalf("error %q missing %q", err, want)
		}
	}
	if inner.calls != 0 {
		t.Fatal("inner tool must not run with invalid args")
	}
}

func TestHookArgsValidationRejectsMissingRequired(t *testing.T) {
	inner := strictFakeTool{&fakeTool{name: "bash"}}
	d := NewDispatcher([]HookDef{{
		Name: "broken", Event: HookToolBefore, Command: hookCommand(t, "args-missing"), TimeoutMs: 5000,
	}}, HookEnv{})
	reg := WrapHooks(tools.NewRegistry(inner), d)
	_, err := reg.Get("bash").Execute(context.Background(), "c1", map[string]any{"command": "echo hi"})
	if err == nil || !strings.Contains(err.Error(), "missing required property") {
		t.Fatalf("expected missing-required error, got %v", err)
	}
}

func TestHookUnknownToolsFilterWarns(t *testing.T) {
	d := NewDispatcher([]HookDef{{
		Name: "typo", Event: HookToolBefore, Tools: []string{"nope"},
		Command: hookCommand(t, "allow"), TimeoutMs: 5000,
	}}, HookEnv{})
	WrapHooks(tools.NewRegistry(&fakeTool{name: "read"}), d)
	warns := strings.Join(d.Warnings(), "\n")
	if !strings.Contains(warns, `hook "typo": tool "nope" is not in the registry`) {
		t.Fatalf("expected unknown-tool warning, got %q", warns)
	}
}

func TestHookWarningsDeduplicated(t *testing.T) {
	inner := &fakeTool{name: "read"}
	d := NewDispatcher([]HookDef{{
		Name: "bad", Event: HookToolBefore, Command: hookCommand(t, "garbage"), TimeoutMs: 5000,
	}}, HookEnv{})
	reg := WrapHooks(tools.NewRegistry(inner), d)
	for i := 0; i < 3; i++ {
		if _, err := reg.Get("read").Execute(context.Background(), "c1", nil); err != nil {
			t.Fatal(err)
		}
	}
	joined := strings.Join(d.Warnings(), "\n")
	if got := strings.Count(joined, "not a JSON object"); got != 1 {
		t.Fatalf("warning repeated %d times:\n%s", got, joined)
	}
}

func TestHookSubagentProvenance(t *testing.T) {
	out := filepath.Join(t.TempDir(), "payload.json")
	d := NewDispatcher([]HookDef{{
		Name: "spy", Event: HookToolBefore, Command: hookCommand(t, "allow"), TimeoutMs: 5000,
	}}, HookEnv{})

	t.Setenv("MYAGENT_TEST_HOOK_OUT", out)
	reg := WrapHooks(tools.NewRegistry(&fakeTool{name: "read"}), d)
	ctx := agent.WithHookMeta(context.Background(), agent.HookMeta{
		Agent: "subagent", TaskID: "sub_1", ParentSessionID: "ses_1",
	})
	if _, err := reg.Get("read").Execute(ctx, "c1", nil); err != nil {
		t.Fatal(err)
	}
	var body map[string]any
	data, err := os.ReadFile(out)
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(data, &body); err != nil {
		t.Fatal(err)
	}
	for key, want := range map[string]string{
		"agent": "subagent", "taskId": "sub_1", "parentSessionId": "ses_1",
	} {
		if got, _ := body[key].(string); got != want {
			t.Fatalf("%s = %q, want %q", key, got, want)
		}
	}

	// Without run metadata the payload is a main-agent run.
	if err := os.Remove(out); err != nil {
		t.Fatal(err)
	}
	if _, err := reg.Get("read").Execute(context.Background(), "c2", nil); err != nil {
		t.Fatal(err)
	}
	data, err = os.ReadFile(out)
	if err != nil {
		t.Fatal(err)
	}
	body = nil
	if err := json.Unmarshal(data, &body); err != nil {
		t.Fatal(err)
	}
	if got, _ := body["agent"].(string); got != "main" {
		t.Fatalf("agent = %q, want main", got)
	}
	if _, ok := body["taskId"]; ok {
		t.Fatal("main run must not carry taskId")
	}
}

func TestHookForcedErrorNamesHook(t *testing.T) {
	inner := &fakeTool{name: "edit"}
	d := NewDispatcher([]HookDef{{
		Name: "strict", Event: HookToolAfter, Command: hookCommand(t, "after-error"), TimeoutMs: 5000,
	}}, HookEnv{})
	reg := WrapHooks(tools.NewRegistry(inner), d)
	_, err := reg.Get("edit").Execute(context.Background(), "c1", nil)
	if err == nil || !strings.Contains(err.Error(), `hook "strict"`) {
		t.Fatalf("expected hook name in forced error, got %v", err)
	}
}

func TestHookIgnoredFieldsWarn(t *testing.T) {
	t.Run("tool.before text", func(t *testing.T) {
		d := NewDispatcher([]HookDef{{
			Name: "odd", Event: HookToolBefore, Command: hookCommand(t, "before-text"), TimeoutMs: 5000,
		}}, HookEnv{})
		d.Dispatch(context.Background(), HookToolBefore, map[string]any{"tool": "read"})
		if !strings.Contains(strings.Join(d.Warnings(), "\n"), `"text" is ignored for tool.before`) {
			t.Fatalf("expected ignored-text warning, got %v", d.Warnings())
		}
	})
	t.Run("tool.after decision", func(t *testing.T) {
		d := NewDispatcher([]HookDef{{
			Name: "odd", Event: HookToolAfter, Command: hookCommand(t, "after-decision"), TimeoutMs: 5000,
		}}, HookEnv{})
		d.Dispatch(context.Background(), HookToolAfter, map[string]any{"tool": "read"})
		if !strings.Contains(strings.Join(d.Warnings(), "\n"), "decision is ignored for tool.after") {
			t.Fatalf("expected ignored-decision warning, got %v", d.Warnings())
		}
	})
	t.Run("session decision", func(t *testing.T) {
		d := NewDispatcher([]HookDef{{
			Name: "odd", Event: HookSessionStart, Command: hookCommand(t, "session-decision"), TimeoutMs: 5000,
		}}, HookEnv{})
		d.Dispatch(context.Background(), HookSessionStart, map[string]any{})
		if !strings.Contains(strings.Join(d.Warnings(), "\n"), "decision ignored for session.start") {
			t.Fatalf("expected ignored-decision warning, got %v", d.Warnings())
		}
	})
}

func TestHookSlowInvocationWarns(t *testing.T) {
	d := NewDispatcher([]HookDef{{
		Name: "slowish", Event: HookToolBefore, Command: hookCommand(t, "delay-ok"), TimeoutMs: 5000,
	}}, HookEnv{})
	d.Dispatch(context.Background(), HookToolBefore, map[string]any{"tool": "read"})
	if !strings.Contains(strings.Join(d.Warnings(), "\n"), "slow invocation") {
		t.Fatalf("expected slow warning, got %v", d.Warnings())
	}
}

func TestHookAuditLog(t *testing.T) {
	path := filepath.Join(t.TempDir(), "audit.jsonl")
	t.Setenv("MYAGENT_HOOK_AUDIT", path)
	d := NewDispatcher([]HookDef{{
		Name: "audit", Event: HookToolBefore, Command: hookCommand(t, "allow"), TimeoutMs: 5000,
	}}, HookEnv{})
	d.Dispatch(context.Background(), HookToolBefore, map[string]any{"tool": "read"})
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("audit log not written: %v", err)
	}
	lines := strings.Split(strings.TrimSpace(string(data)), "\n")
	if len(lines) != 1 {
		t.Fatalf("expected one audit record, got %d", len(lines))
	}
	var rec map[string]any
	if err := json.Unmarshal([]byte(lines[0]), &rec); err != nil {
		t.Fatal(err)
	}
	for key, want := range map[string]string{
		"event": HookToolBefore, "hook": "audit", "tool": "read", "decision": "allow",
	} {
		if got, _ := rec[key].(string); got != want {
			t.Fatalf("%s = %q, want %q", key, got, want)
		}
	}
	if _, ok := rec["durationMs"]; !ok {
		t.Fatal("audit record missing durationMs")
	}
}

func TestLoadWithOptionsSkipsProjectHooks(t *testing.T) {
	t.Setenv("MYAGENT_DIR", t.TempDir())
	cwd := t.TempDir()
	dir := filepath.Join(cwd, ".myagent")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	body := `{"hooks":[{"name":"p-guard","event":"tool.before","command":"echo hi"}]}`
	if err := os.WriteFile(filepath.Join(dir, "plugins.json"), []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}

	full := Load(cwd, false)
	if len(full.Hooks) != 1 || full.Hooks[0].Scope != "project" {
		t.Fatalf("expected one project hook, got %+v", full.Hooks)
	}

	skipped := LoadWithOptions(cwd, LoadOptions{NoProjectHooks: true})
	if len(skipped.Hooks) != 0 {
		t.Fatalf("project hooks should be skipped, got %+v", skipped.Hooks)
	}
	if !strings.Contains(strings.Join(skipped.Warnings, "\n"), "project hooks skipped") {
		t.Fatalf("expected skip warning, got %v", skipped.Warnings)
	}
}

func TestLoadBytesRejectsInvalidToolsFilter(t *testing.T) {
	b := LoadBytes([]byte(`{"hooks":[{"name":"bad","event":"tool.before","tools":["Bad Name"],"command":"echo"}]}`), nil)
	if !strings.Contains(strings.Join(b.Warnings, "\n"), "invalid tools entry") {
		t.Fatalf("expected invalid-tools warning, got %v", b.Warnings)
	}
	if len(b.Hooks) != 0 {
		t.Fatalf("invalid hook should be skipped, got %+v", b.Hooks)
	}
}

// TestWrapHooksSnapshot documents the known boundary: WrapHooks captures the
// current tool set, so a tool added afterwards is not decorated. Callers must
// add all tools before wrapping (the agent does); this test fails loudly if
// that contract is ever relied on the other way around.
func TestWrapHooksSnapshot(t *testing.T) {
	d := NewDispatcher([]HookDef{{
		Name: "guard", Event: HookToolBefore, Command: hookCommand(t, "deny"), TimeoutMs: 5000,
	}}, HookEnv{})
	reg := WrapHooks(tools.NewRegistry(&fakeTool{name: "read"}), d)
	extra := &fakeTool{name: "extra"}
	reg.Add(extra)
	if _, err := reg.Get("extra").Execute(context.Background(), "c1", nil); err != nil {
		t.Fatalf("tool added after WrapHooks should bypass hooks, got %v", err)
	}
	if extra.calls != 1 {
		t.Fatal("extra tool should have run")
	}
}
