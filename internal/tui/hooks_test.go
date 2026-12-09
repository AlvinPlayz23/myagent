package tui

import (
	"context"
	"testing"

	"github.com/AlvinPlayz23/myagent/internal/agent"
	"github.com/AlvinPlayz23/myagent/internal/plugin"
	"github.com/AlvinPlayz23/myagent/internal/tools"
)

// TestHooksSurviveProfileSwitch asserts the hook chain is applied exactly once
// and stays applied when the TUI re-applies a profile or resets it, and that
// the dispatcher's profile (reported to hooks) follows the switch.
func TestHooksSurviveProfileSwitch(t *testing.T) {
	q := newMsgQueue()
	d := plugin.NewDispatcher([]plugin.HookDef{{
		Name: "noop", Event: plugin.HookToolBefore, Command: "true", TimeoutMs: 1000,
	}}, plugin.HookEnv{Cwd: "/tmp"})
	if d == nil {
		t.Fatal("expected a dispatcher")
	}

	base := tools.DefaultRegistry("/tmp")
	base = plugin.WrapHooks(base, d)
	r := newRunner(agent.Config{Registry: base, Hooks: d}, q, nil)
	m := newModel(context.Background(), r, q, newTheme(), newMDRenderer(), "model", "/tmp")
	m.pluginBundle = testBundle()
	m.baseRegistry = base
	m.basePrompt = "base"
	m.baseEffort = r.cfg.Effort

	if got := plugin.HookDepth(r.cfg.Registry.Get("bash")); got != 1 {
		t.Fatalf("initial hook depth = %d, want 1", got)
	}

	if err := m.applyProfile("plan"); err != nil {
		t.Fatalf("applyProfile: %v", err)
	}
	if got := plugin.HookDepth(r.cfg.Registry.Get("bash")); got != 1 {
		t.Fatalf("hook depth after profile = %d, want 1", got)
	}
	if got := d.Env().Profile; got != "plan" {
		t.Fatalf("dispatcher profile = %q, want plan", got)
	}

	if err := m.applyProfile(""); err != nil {
		t.Fatalf("reset: %v", err)
	}
	if got := plugin.HookDepth(r.cfg.Registry.Get("bash")); got != 1 {
		t.Fatalf("hook depth after reset = %d, want 1", got)
	}
	if got := d.Env().Profile; got != "" {
		t.Fatalf("dispatcher profile = %q, want empty after reset", got)
	}
}

// TestHookWarningsSurfacedInStatus checks that a runtime hook failure reaches
// the status line instead of stderr (which is the alternate screen in the TUI).
func TestHookWarningsSurfacedInStatus(t *testing.T) {
	q := newMsgQueue()
	d := plugin.NewDispatcher([]plugin.HookDef{{
		// Non-JSON stdout: the dispatcher records a warning and fails open.
		Name: "broken", Event: plugin.HookToolBefore, Command: "echo notjson", TimeoutMs: 1000,
	}}, plugin.HookEnv{})
	reg := plugin.WrapHooks(tools.DefaultRegistry("/tmp"), d)
	r := newRunner(agent.Config{Registry: reg, Hooks: d}, q, nil)
	m := newModel(context.Background(), r, q, newTheme(), newMDRenderer(), "model", "/tmp")
	m.baseRegistry = r.cfg.Registry
	m.basePrompt = "base"

	if _, err := r.cfg.Registry.Get("read").Execute(context.Background(), "c1", map[string]any{"filePath": "x"}); err == nil {
		// The read may fail for its own reasons; the hook failure is what matters.
		t.Log("read executed without error")
	}
	m.flushHookWarnings()
	if m.statusMsg == "" {
		t.Fatal("expected a hook warning in the status line")
	}
}
