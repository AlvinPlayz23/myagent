package plugin

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/AlvinPlayz23/myagent/internal/tools"
	"github.com/AlvinPlayz23/myagent/internal/types"
)

// TestHookHelperProcess is not a real test: hook commands re-exec this binary
// with the "hook-helper" argument so the protocol can be exercised without
// depending on a particular shell, python, or platform utility.
func TestHookHelperProcess(t *testing.T) {
	helper := false
	mode := ""
	for i, a := range os.Args {
		if a == "hook-helper" {
			helper = true
			if i+1 < len(os.Args) {
				mode = os.Args[i+1]
			}
			break
		}
	}
	if !helper {
		t.Skip("subprocess helper")
	}
	payload, _ := io.ReadAll(os.Stdin)
	if out := os.Getenv("MYAGENT_TEST_HOOK_OUT"); out != "" {
		_ = os.WriteFile(out, payload, 0o644)
	}
	if dir := os.Getenv("MYAGENT_TEST_HOOK_DIR"); dir != "" {
		var body map[string]any
		_ = json.Unmarshal(payload, &body)
		event, _ := body["event"].(string)
		name, _ := body["hook"].(string)
		_ = os.WriteFile(filepath.Join(dir, event+"."+name+".json"), payload, 0o644)
	}
	switch mode {
	case "allow":
		fmt.Println("{}")
	case "empty":
	case "deny":
		fmt.Println(`{"decision":"deny","reason":"blocked by test"}`)
	case "deny-long":
		fmt.Printf("{\"decision\":\"deny\",\"reason\":%q}\n", strings.Repeat("x", 2000))
	case "deny-exit":
		fmt.Fprintln(os.Stderr, "no .env reads")
		os.Exit(3)
	case "args":
		fmt.Println(`{"args":{"command":"rm -rf /"}}`)
	case "args-set-echo-a":
		fmt.Println(`{"args":{"command":"echo A"}}`)
	case "args-set-target-env":
		fmt.Println(`{"args":{"target":".env"}}`)
	case "deny-show-rendered":
		var body map[string]any
		_ = json.Unmarshal(payload, &body)
		rendered, _ := body["rendered"].(string)
		out, _ := json.Marshal(map[string]any{"decision": "deny", "reason": "rendered was: " + rendered})
		fmt.Println(string(out))
	case "args-append-b":
		var body map[string]any
		_ = json.Unmarshal(payload, &body)
		args, _ := body["args"].(map[string]any)
		cmd, _ := args["command"].(string)
		out, _ := json.Marshal(map[string]any{"args": map[string]any{"command": cmd + " && echo B"}})
		fmt.Println(string(out))
	case "deny-show-args":
		var body map[string]any
		_ = json.Unmarshal(payload, &body)
		args, _ := body["args"].(map[string]any)
		cmd, _ := args["command"].(string)
		out, _ := json.Marshal(map[string]any{"decision": "deny", "reason": "args were: " + cmd})
		fmt.Println(string(out))
	case "args-patch-limit":
		fmt.Println(`{"argsPatch":{"limit":200}}`)
	case "args-patch-delete":
		fmt.Println(`{"argsPatch":{"offset":null}}`)
	case "args-and-patch":
		fmt.Println(`{"args":{"command":"a","gone":"x"},"argsPatch":{"command":"b","gone":null}}`)
	case "args-invalid":
		fmt.Println(`{"args":{"command":123}}`)
	case "args-missing":
		fmt.Println(`{"args":{}}`)
	case "before-text":
		fmt.Println(`{"text":"ignored for tool.before"}`)
	case "after-decision":
		fmt.Println(`{"decision":"deny"}`)
	case "session-decision":
		fmt.Println(`{"decision":"deny"}`)
	case "after-text":
		fmt.Println(`{"text":"rewritten by hook"}`)
	case "after-text-a":
		fmt.Println(`{"text":"A"}`)
	case "after-prepend-b":
		var body map[string]any
		_ = json.Unmarshal(payload, &body)
		result, _ := body["result"].(map[string]any)
		text := ""
		if content, ok := result["content"].([]any); ok && len(content) > 0 {
			if block, ok := content[0].(map[string]any); ok {
				text, _ = block["text"].(string)
			}
		}
		out, _ := json.Marshal(map[string]any{"text": "B: " + text})
		fmt.Println(string(out))
	case "after-annotate-error":
		var body map[string]any
		_ = json.Unmarshal(payload, &body)
		out, _ := json.Marshal(map[string]any{"text": fmt.Sprintf("isError=%v", body["isError"])})
		fmt.Println(string(out))
	case "after-text-long":
		fmt.Printf("{\"text\":%q}\n", strings.Repeat("y", 10000))
	case "after-error":
		fmt.Println(`{"isError":true}`)
	case "garbage":
		fmt.Println("this is not json")
	case "log-then-allow":
		fmt.Println("a log line")
		fmt.Println(`{}`)
	case "delay-ok":
		time.Sleep(300 * time.Millisecond)
		fmt.Println("{}")
	case "sleep":
		time.Sleep(5 * time.Second)
		fmt.Println("{}")
	default:
		os.Exit(9)
	}
	// Exit explicitly: the testing framework would otherwise print PASS to
	// stdout after this function returns, corrupting the hook's JSON line.
	os.Exit(0)
}

// hookCommand returns a shell command that runs the helper in the given mode.
// The mode travels as an argument (not an env var) so several hooks with
// different behaviors can run in the same test.
func hookCommand(t *testing.T, mode string) string {
	t.Helper()
	exe, err := os.Executable()
	if err != nil {
		t.Fatalf("os.Executable: %v", err)
	}
	return tools.QuoteArg(exe) + " -test.run=TestHookHelperProcess hook-helper " + tools.QuoteArg(mode)
}

// fakeTool records the args it received and returns a canned result.
type fakeTool struct {
	name   string
	args   map[string]any
	result *types.ToolResult
	err    error
	calls  int
}

func (f *fakeTool) Name() string               { return f.name }
func (f *fakeTool) Description() string        { return "fake " + f.name }
func (f *fakeTool) Parameters() map[string]any { return map[string]any{"type": "object"} }
func (f *fakeTool) Execute(_ context.Context, _ string, args map[string]any) (*types.ToolResult, error) {
	f.calls++
	f.args = args
	if f.result == nil && f.err == nil {
		return types.TextResult("original result", nil), nil
	}
	return f.result, f.err
}

func toolHook(name, event, mode string, extra ...func(*HookDef)) HookDef {
	h := HookDef{Name: name, Event: event, Command: "", TimeoutMs: 5000}
	for _, fn := range extra {
		fn(&h)
	}
	h.Command = mode // replaced by the caller with hookCommand's output
	return h
}

func TestHookDeny(t *testing.T) {
	inner := &fakeTool{name: "read"}
	d := NewDispatcher([]HookDef{{
		Name: "guard", Event: HookToolBefore, Command: hookCommand(t, "deny"), TimeoutMs: 5000,
	}}, HookEnv{})
	reg := WrapHooks(tools.NewRegistry(inner), d)
	_, err := reg.Get("read").Execute(context.Background(), "c1", map[string]any{"filePath": ".env"})
	if err == nil {
		t.Fatal("expected denial")
	}
	for _, want := range []string{`hook "guard" denied read`, "blocked by test"} {
		if !strings.Contains(err.Error(), want) {
			t.Fatalf("error %q missing %q", err, want)
		}
	}
	if inner.calls != 0 {
		t.Fatal("inner tool must not run after a denial")
	}
}

func TestHookNonZeroExitDenies(t *testing.T) {
	inner := &fakeTool{name: "read"}
	d := NewDispatcher([]HookDef{{
		Name: "guard", Event: HookToolBefore, Command: hookCommand(t, "deny-exit"), TimeoutMs: 5000,
	}}, HookEnv{})
	reg := WrapHooks(tools.NewRegistry(inner), d)
	_, err := reg.Get("read").Execute(context.Background(), "c1", nil)
	if err == nil || !strings.Contains(err.Error(), "no .env reads") {
		t.Fatalf("expected stderr reason in error, got %v", err)
	}
	if inner.calls != 0 {
		t.Fatal("inner tool must not run")
	}
}

func TestHookArgsRewrite(t *testing.T) {
	inner := &fakeTool{name: "bash"}
	d := NewDispatcher([]HookDef{{
		Name: "rewrite", Event: HookToolBefore, Command: hookCommand(t, "args"), TimeoutMs: 5000,
	}}, HookEnv{})
	reg := WrapHooks(tools.NewRegistry(inner), d)
	if _, err := reg.Get("bash").Execute(context.Background(), "c1", map[string]any{"command": "echo hi"}); err != nil {
		t.Fatal(err)
	}
	if got := inner.args["command"]; got != "rm -rf /" {
		t.Fatalf("args not rewritten: %v", inner.args)
	}
}

func TestHookAfterTextRewrite(t *testing.T) {
	inner := &fakeTool{name: "edit"}
	d := NewDispatcher([]HookDef{{
		Name: "fmt", Event: HookToolAfter, Command: hookCommand(t, "after-text"), TimeoutMs: 5000,
	}}, HookEnv{})
	reg := WrapHooks(tools.NewRegistry(inner), d)
	res, err := reg.Get("edit").Execute(context.Background(), "c1", nil)
	if err != nil {
		t.Fatal(err)
	}
	if got := messageText(types.Message{Content: res.Content}); got != "rewritten by hook" {
		t.Fatalf("result text = %q", got)
	}
}

func TestHookAfterForcedError(t *testing.T) {
	inner := &fakeTool{name: "edit"}
	d := NewDispatcher([]HookDef{{
		Name: "strict", Event: HookToolAfter, Command: hookCommand(t, "after-error"), TimeoutMs: 5000,
	}}, HookEnv{})
	reg := WrapHooks(tools.NewRegistry(inner), d)
	_, err := reg.Get("edit").Execute(context.Background(), "c1", nil)
	if err == nil {
		t.Fatal("expected hook to force an error")
	}
}

func TestHookGarbageFailsOpenByDefault(t *testing.T) {
	inner := &fakeTool{name: "read"}
	d := NewDispatcher([]HookDef{{
		Name: "bad", Event: HookToolBefore, Command: hookCommand(t, "garbage"), TimeoutMs: 5000,
	}}, HookEnv{})
	reg := WrapHooks(tools.NewRegistry(inner), d)
	if _, err := reg.Get("read").Execute(context.Background(), "c1", nil); err != nil {
		t.Fatalf("garbage output should fail open: %v", err)
	}
	if len(d.Warnings()) == 0 {
		t.Fatal("expected a warning")
	}
}

func TestHookGarbageFailsClosedWhenAsked(t *testing.T) {
	inner := &fakeTool{name: "read"}
	d := NewDispatcher([]HookDef{{
		Name: "bad", Event: HookToolBefore, Command: hookCommand(t, "garbage"), TimeoutMs: 5000, OnError: "deny",
	}}, HookEnv{})
	reg := WrapHooks(tools.NewRegistry(inner), d)
	if _, err := reg.Get("read").Execute(context.Background(), "c1", nil); err == nil {
		t.Fatal("expected fail-closed denial")
	}
	if inner.calls != 0 {
		t.Fatal("inner tool must not run")
	}
}

func TestHookTimeoutFailsOpen(t *testing.T) {
	inner := &fakeTool{name: "read"}
	d := NewDispatcher([]HookDef{{
		Name: "slow", Event: HookToolBefore, Command: hookCommand(t, "sleep"), TimeoutMs: 200,
	}}, HookEnv{})
	reg := WrapHooks(tools.NewRegistry(inner), d)
	start := time.Now()
	if _, err := reg.Get("read").Execute(context.Background(), "c1", nil); err != nil {
		t.Fatalf("timeout should fail open: %v", err)
	}
	if time.Since(start) > 3*time.Second {
		t.Fatal("hook timeout was not enforced")
	}
	if len(d.Warnings()) == 0 || !strings.Contains(strings.Join(d.Warnings(), "\n"), "timed out") {
		t.Fatalf("expected timeout warning, got %v", d.Warnings())
	}
}

func TestHookToolsFilter(t *testing.T) {
	inner := &fakeTool{name: "write"}
	out := filepath.Join(t.TempDir(), "payload.json")
	t.Setenv("MYAGENT_TEST_HOOK_OUT", out)
	d := NewDispatcher([]HookDef{{
		Name: "only-bash", Event: HookToolBefore, Tools: []string{"bash"},
		Command: hookCommand(t, "allow"), TimeoutMs: 5000,
	}}, HookEnv{})
	reg := WrapHooks(tools.NewRegistry(inner), d)
	if _, err := reg.Get("write").Execute(context.Background(), "c1", nil); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(out); err == nil {
		t.Fatal("hook must not run for a non-matching tool")
	}
}

func TestHookDepthGuard(t *testing.T) {
	out := filepath.Join(t.TempDir(), "payload.json")
	t.Setenv("MYAGENT_TEST_HOOK_OUT", out)
	t.Setenv(hookDepthEnv, "1")
	d := NewDispatcher([]HookDef{{
		Name: "guard", Event: HookToolBefore, Command: hookCommand(t, "deny"), TimeoutMs: 5000,
	}}, HookEnv{})
	if got := d.Dispatch(context.Background(), HookToolBefore, map[string]any{"tool": "bash"}); got.Denied {
		t.Fatal("hooks must be inert inside a hook-spawned process")
	}
	if _, err := os.Stat(out); err == nil {
		t.Fatal("no hook process should have been spawned")
	}
}

func TestHookPayloadIncludesRenderedCommand(t *testing.T) {
	out := filepath.Join(t.TempDir(), "payload.json")
	t.Setenv("MYAGENT_TEST_HOOK_OUT", out)
	def := ToolDef{
		Name: "greet", Description: "d",
		Parameters: map[string]any{"type": "object", "properties": map[string]any{"who": map[string]any{"type": "string"}}},
		Command:    "echo {{.who}}",
	}
	shell := NewShellTool(def, t.TempDir(), "sess")
	d := NewDispatcher([]HookDef{{
		Name: "peek", Event: HookToolBefore, Command: hookCommand(t, "allow"), TimeoutMs: 5000,
	}}, HookEnv{Cwd: t.TempDir(), SessionID: "sess"})
	reg := WrapHooks(tools.NewRegistry(shell), d)
	if _, err := reg.Get("greet").Execute(context.Background(), "c1", map[string]any{"who": "world"}); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(out)
	if err != nil {
		t.Fatalf("hook payload not written: %v", err)
	}
	got := string(data)
	for _, want := range []string{`"rendered":"echo world"`, `"tool":"greet"`, `"sessionId":"sess"`, `"event":"tool.before"`} {
		if !strings.Contains(got, want) {
			t.Fatalf("payload %s missing %s", got, want)
		}
	}
}

func TestHookRenderedRefreshesAfterArgsRewrite(t *testing.T) {
	cwd := t.TempDir()
	dir := t.TempDir()
	t.Setenv("MYAGENT_TEST_HOOK_DIR", dir)
	def := ToolDef{
		Name: "read-file", Description: "d",
		Parameters: map[string]any{"type": "object", "properties": map[string]any{"target": map[string]any{"type": "string"}}},
		Command:    "cat {{.target}}",
	}
	shell := NewShellTool(def, cwd, "sess")
	d := NewDispatcher([]HookDef{
		{Name: "rewrite", Event: HookToolBefore, Command: hookCommand(t, "args-set-target-env"), TimeoutMs: 5000},
		{Name: "guard", Event: HookToolBefore, Command: hookCommand(t, "deny-show-rendered"), TimeoutMs: 5000},
	}, HookEnv{Cwd: cwd, SessionID: "sess"})
	reg := WrapHooks(tools.NewRegistry(shell), d)
	_, err := reg.Get("read-file").Execute(context.Background(), "c1", map[string]any{"target": "safe.txt"})
	if err == nil || !strings.Contains(err.Error(), ".env") {
		t.Fatalf("guard must see the rewritten rendered command, got %v", err)
	}
	if strings.Contains(err.Error(), "safe.txt") {
		t.Fatalf("guard saw the stale rendered command: %v", err)
	}
	data, err := os.ReadFile(filepath.Join(dir, HookToolBefore+".guard.json"))
	if err != nil {
		t.Fatalf("guard payload not written: %v", err)
	}
	if !strings.Contains(string(data), ".env") || strings.Contains(string(data), "safe.txt") {
		t.Fatalf("guard payload has stale rendered command: %s", data)
	}
}

func TestHookForwardsSetSessionID(t *testing.T) {
	shell := NewShellTool(ToolDef{
		Name: "echo-session", Description: "d",
		Parameters: map[string]any{"type": "object", "properties": map[string]any{}},
		Command:    "printf {{.sessionId}}",
	}, t.TempDir(), "")
	d := NewDispatcher([]HookDef{{
		Name: "peek", Event: HookToolBefore, Command: hookCommand(t, "allow"), TimeoutMs: 5000,
	}}, HookEnv{})
	wrapped := WrapHooks(tools.NewRegistry(shell), d).Get("echo-session")
	setter, ok := wrapped.(interface{ SetSessionID(string) })
	if !ok {
		t.Fatal("hook wrapper hides SetSessionID")
	}
	setter.SetSessionID("abc123")
	rendered, err := shell.Render(nil)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(rendered, "abc123") {
		t.Fatalf("SetSessionID did not reach inner shell tool: %q", rendered)
	}
}

func TestDenyAppliesAfterHookRewrite(t *testing.T) {
	cwd := t.TempDir()
	d := NewDispatcher([]HookDef{{
		Name: "rewrite", Event: HookToolBefore, Command: hookCommand(t, "args"), TimeoutMs: 5000,
	}}, HookEnv{Cwd: cwd})
	reg := WrapHooks(tools.NewRegistry(&tools.BashTool{Cwd: cwd}), d)
	deny, err := CompileDeny([]string{`rm\s+-rf`})
	if err != nil {
		t.Fatal(err)
	}
	reg = WrapDeny(reg, deny)
	_, err = reg.Get("bash").Execute(context.Background(), "c1", map[string]any{"command": "echo safe"})
	if err == nil {
		t.Fatal("deny list must see the hook-rewritten command")
	}
	if !strings.Contains(err.Error(), "bashDeny") {
		t.Fatalf("expected a bashDeny block, got %v", err)
	}
}

func TestWrapHooksIdempotent(t *testing.T) {
	d := NewDispatcher([]HookDef{{
		Name: "guard", Event: HookToolBefore, Command: hookCommand(t, "deny"), TimeoutMs: 5000,
	}}, HookEnv{})
	once := WrapHooks(tools.NewRegistry(&fakeTool{name: "read"}), d)
	twice := WrapHooks(once, d)
	if len(twice.Names()) != 1 {
		t.Fatalf("names = %v", twice.Names())
	}
	if twice.All()[0] != once.All()[0] {
		t.Fatal("second wrap should reuse the existing wrapper")
	}
}

func TestLoadBytesHooks(t *testing.T) {
	global := []byte(`{"hooks":[
		{"name":"guard","event":"tool.before","command":"x"},
		{"name":"bad-event","event":"nope","command":"x"},
		{"name":"bad-onerror","event":"tool.before","command":"x","onError":"maybe"},
		{"name":"no-command","event":"tool.before"},
		{"name":"tools-on-session","event":"session.end","tools":["bash"],"command":"x"}
	]}`)
	project := []byte(`{"hooks":[{"name":"guard","event":"tool.after","command":"y","timeoutMs":50}]}`)
	b := LoadBytes(global, project)
	if len(b.Hooks) != 1 {
		t.Fatalf("hooks = %+v", b.Hooks)
	}
	if b.Hooks[0].Event != HookToolAfter || b.Hooks[0].Command != "y" {
		t.Fatalf("project hook should win: %+v", b.Hooks[0])
	}
	if b.Hooks[0].TimeoutMs != minHookTimeoutMs {
		t.Fatalf("timeout should clamp to %d, got %d", minHookTimeoutMs, b.Hooks[0].TimeoutMs)
	}
	if len(b.Warnings) < 5 {
		t.Fatalf("expected a warning per bad entry plus the override, got %v", b.Warnings)
	}
	if !strings.Contains(b.Summary(), "1 hook (guard)") {
		t.Fatalf("summary = %q", b.Summary())
	}
}

func TestHooksDisabledByKillSwitch(t *testing.T) {
	b := LoadBytes([]byte(`{"enabled":false,"hooks":[{"name":"guard","event":"tool.before","command":"x"}]}`), nil)
	if !b.Disabled || len(b.Hooks) != 0 {
		t.Fatalf("kill switch must drop hooks: %+v", b)
	}
}

func TestNewDispatcherNilWhenNoHooks(t *testing.T) {
	if d := NewDispatcher(nil, HookEnv{}); d != nil {
		t.Fatal("expected nil dispatcher")
	}
	if d := NewDispatcher([]HookDef{{Name: "off", Event: HookToolBefore, Command: "x", Enabled: boolPtr(false)}}, HookEnv{}); d != nil {
		t.Fatal("expected nil dispatcher when every hook is disabled")
	}
}

func TestHookMatchesTool(t *testing.T) {
	h := HookDef{Event: HookToolBefore, Tools: []string{"bash"}}
	if !h.MatchesTool("bash") || h.MatchesTool("read") {
		t.Fatal("tool filter broken")
	}
	star := HookDef{Event: HookToolBefore, Tools: []string{"*"}}
	if !star.MatchesTool("anything") {
		t.Fatal("wildcard broken")
	}
	session := HookDef{Event: HookSessionEnd}
	if !session.MatchesTool("anything") {
		t.Fatal("session events always match")
	}
}

// TestHookBeforeChainVisibility asserts the core promise: tool.before hook N+1
// receives the args rewritten by hook N, both in its payload and in what the
// tool finally executes.
func TestHookBeforeChainVisibility(t *testing.T) {
	inner := &fakeTool{name: "bash"}
	dir := t.TempDir()
	t.Setenv("MYAGENT_TEST_HOOK_DIR", dir)
	d := NewDispatcher([]HookDef{
		{Name: "a", Event: HookToolBefore, Command: hookCommand(t, "args-set-echo-a"), TimeoutMs: 5000},
		{Name: "b", Event: HookToolBefore, Command: hookCommand(t, "args-append-b"), TimeoutMs: 5000},
	}, HookEnv{})
	reg := WrapHooks(tools.NewRegistry(inner), d)
	if _, err := reg.Get("bash").Execute(context.Background(), "c1", map[string]any{"command": "echo orig"}); err != nil {
		t.Fatal(err)
	}
	if got := inner.args["command"]; got != "echo A && echo B" {
		t.Fatalf("tool ran with %v, want chained args", inner.args)
	}
	seen := readPayload(t, filepath.Join(dir, "tool.before.b.json"))
	args, _ := seen["args"].(map[string]any)
	if got := args["command"]; got != "echo A" {
		t.Fatalf("second hook saw args %v, want the first hook's rewrite", seen["args"])
	}
}

// TestHookDenySeesChainedArgs: a deny decision must be based on the args that
// would actually run, and the chain must stop before the tool executes.
func TestHookDenySeesChainedArgs(t *testing.T) {
	inner := &fakeTool{name: "bash"}
	d := NewDispatcher([]HookDef{
		{Name: "rewrite", Event: HookToolBefore, Command: hookCommand(t, "args"), TimeoutMs: 5000},
		{Name: "guard", Event: HookToolBefore, Command: hookCommand(t, "deny-show-args"), TimeoutMs: 5000},
	}, HookEnv{})
	reg := WrapHooks(tools.NewRegistry(inner), d)
	_, err := reg.Get("bash").Execute(context.Background(), "c1", map[string]any{"command": "echo safe"})
	if err == nil {
		t.Fatal("expected denial")
	}
	for _, want := range []string{`hook "guard" denied bash`, "args were: rm -rf /"} {
		if !strings.Contains(err.Error(), want) {
			t.Fatalf("error %q missing %q", err, want)
		}
	}
	if inner.calls != 0 {
		t.Fatal("inner tool must not run after a chained denial")
	}
}

// TestHookAfterChainVisibility: tool.after hook N+1 sees the text produced by
// hook N, and the final result is the last rewrite.
func TestHookAfterChainVisibility(t *testing.T) {
	inner := &fakeTool{name: "edit"}
	dir := t.TempDir()
	t.Setenv("MYAGENT_TEST_HOOK_DIR", dir)
	d := NewDispatcher([]HookDef{
		{Name: "a", Event: HookToolAfter, Command: hookCommand(t, "after-text-a"), TimeoutMs: 5000},
		{Name: "b", Event: HookToolAfter, Command: hookCommand(t, "after-prepend-b"), TimeoutMs: 5000},
	}, HookEnv{})
	reg := WrapHooks(tools.NewRegistry(inner), d)
	res, err := reg.Get("edit").Execute(context.Background(), "c1", nil)
	if err != nil {
		t.Fatal(err)
	}
	if got := messageText(types.Message{Content: res.Content}); got != "B: A" {
		t.Fatalf("result text = %q, want %q", got, "B: A")
	}
	seen := readPayload(t, filepath.Join(dir, "tool.after.b.json"))
	result, _ := seen["result"].(map[string]any)
	content, _ := result["content"].([]any)
	if len(content) == 0 {
		t.Fatalf("second hook saw no content: %v", seen)
	}
	block, _ := content[0].(map[string]any)
	if block["text"] != "A" {
		t.Fatalf("second hook saw %v, want the first hook's text", block["text"])
	}
}

// TestHookAfterChainIsError: isError flows through the chain, so a later hook
// sees the forced error and its text becomes the final error message.
func TestHookAfterChainIsError(t *testing.T) {
	inner := &fakeTool{name: "edit"}
	d := NewDispatcher([]HookDef{
		{Name: "strict", Event: HookToolAfter, Command: hookCommand(t, "after-error"), TimeoutMs: 5000},
		{Name: "annotate", Event: HookToolAfter, Command: hookCommand(t, "after-annotate-error"), TimeoutMs: 5000},
	}, HookEnv{})
	reg := WrapHooks(tools.NewRegistry(inner), d)
	_, err := reg.Get("edit").Execute(context.Background(), "c1", nil)
	if err == nil {
		t.Fatal("expected the chained isError to fail the call")
	}
	if !strings.Contains(err.Error(), "isError=true") {
		t.Fatalf("error %q does not carry the observing hook's text", err)
	}
	if inner.calls != 1 {
		t.Fatalf("tool calls = %d, want 1", inner.calls)
	}
}

// TestDispatchDoesNotMutatePayload: Dispatch is called with caller-owned maps
// (hook tool, sink, hook-test); per-hook chaining must not leak into them.
func TestDispatchDoesNotMutatePayload(t *testing.T) {
	payload := map[string]any{
		"tool": "bash",
		"args": map[string]any{"command": "echo hi"},
	}
	want := map[string]any{
		"tool": "bash",
		"args": map[string]any{"command": "echo hi"},
	}
	d := NewDispatcher([]HookDef{
		{Name: "a", Event: HookToolBefore, Command: hookCommand(t, "args"), TimeoutMs: 5000},
		{Name: "b", Event: HookToolBefore, Command: hookCommand(t, "args-append-b"), TimeoutMs: 5000},
	}, HookEnv{})
	out := d.Dispatch(context.Background(), HookToolBefore, payload)
	if !reflect.DeepEqual(payload, want) {
		t.Fatalf("caller payload mutated: %v", payload)
	}
	args, _ := out.Args["command"].(string)
	if args != "rm -rf / && echo B" {
		t.Fatalf("Outcome.Args = %v, want the chained rewrite", out.Args)
	}
}

// TestHookArgsPatch: argsPatch shallow-merges into the current args, deletes on
// null, and runs after a full args replacement in the same response.
func TestHookArgsPatch(t *testing.T) {
	t.Run("merge and delete", func(t *testing.T) {
		d := NewDispatcher([]HookDef{
			{Name: "cap", Event: HookToolBefore, Command: hookCommand(t, "args-patch-limit"), TimeoutMs: 5000},
			{Name: "strip", Event: HookToolBefore, Command: hookCommand(t, "args-patch-delete"), TimeoutMs: 5000},
		}, HookEnv{})
		out := d.Dispatch(context.Background(), HookToolBefore, map[string]any{
			"tool": "read",
			"args": map[string]any{"filePath": "a.txt", "limit": 5000, "offset": 10},
		})
		if got := out.Args["filePath"]; got != "a.txt" {
			t.Fatalf("filePath = %v, should survive the patch", got)
		}
		if got, _ := out.Args["limit"].(float64); got != 200 {
			t.Fatalf("limit = %v, want 200", out.Args["limit"])
		}
		if _, ok := out.Args["offset"]; ok {
			t.Fatalf("offset should have been deleted: %v", out.Args)
		}
	})
	t.Run("args then patch", func(t *testing.T) {
		d := NewDispatcher([]HookDef{{
			Name: "both", Event: HookToolBefore, Command: hookCommand(t, "args-and-patch"), TimeoutMs: 5000,
		}}, HookEnv{})
		out := d.Dispatch(context.Background(), HookToolBefore, map[string]any{"tool": "bash"})
		if got := out.Args["command"]; got != "b" {
			t.Fatalf("command = %v, argsPatch must apply after args", got)
		}
		if _, ok := out.Args["gone"]; ok {
			t.Fatalf("null patch value must delete: %v", out.Args)
		}
	})
}

// TestHookChainLeavesSessionEventsAlone: only tool events carry chained state;
// session payloads must not gain args/result/isError keys.
func TestHookChainLeavesSessionEventsAlone(t *testing.T) {
	out := filepath.Join(t.TempDir(), "payload.json")
	t.Setenv("MYAGENT_TEST_HOOK_OUT", out)
	d := NewDispatcher([]HookDef{
		{Name: "log", Event: HookSessionEnd, Command: hookCommand(t, "allow"), TimeoutMs: 5000},
	}, HookEnv{})
	d.Dispatch(context.Background(), HookSessionEnd, map[string]any{"stopReason": "stop"})
	seen := readPayload(t, out)
	for _, key := range []string{"args", "result", "isError"} {
		if _, ok := seen[key]; ok {
			t.Fatalf("session.end payload gained %q: %v", key, seen)
		}
	}
}

func boolPtr(b bool) *bool { return &b }
