package core

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/AlvinPlayz23/myagent/internal/llm"
	"github.com/AlvinPlayz23/myagent/internal/plugin"
)

// TestHooksWiredIntoServeSessions asserts the serve path wraps every session
// registry exactly once and keeps the dispatcher attached to the session
// config, including across a profile switch.
func TestHooksWiredIntoServeSessions(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("MYAGENT_DIR", t.TempDir())
	writePlugins(t, dir, `{
	  "profiles": [{"name":"plan","description":"read-only","tools":["read","bash"]}],
	  "hooks": [
	    {"name":"guard","event":"tool.before","command":"echo {}"},
	    {"name":"done","event":"session.end","command":"echo {}"}
	  ]
	}`)

	provider := &scriptedProvider{reply: "ok"}
	ctx, cancel := context.WithCancel(context.Background())
	m := NewManager(ctx, Options{
		Resolve: func(string, string) (llm.Provider, llm.Model, error) {
			return provider, llm.Model{ID: "test-model", Provider: "test"}, nil
		},
		DefaultCwd: dir,
	})
	t.Cleanup(func() {
		cancel()
		m.Shutdown()
	})

	ss, err := m.Create("conn-1", CreateParams{Cwd: dir})
	if err != nil {
		t.Fatalf("Create: %v", err)
	}
	cfg := ss.Config()
	d, ok := cfg.Hooks.(*plugin.Dispatcher)
	if !ok || d == nil {
		t.Fatalf("session config has no hook dispatcher: %+v", cfg.Hooks)
	}
	if got := plugin.HookDepth(cfg.Registry.Get("bash")); got != 1 {
		t.Fatalf("hook depth = %d, want 1", got)
	}
	if d.Env().SessionID != ss.ID() {
		t.Fatalf("dispatcher session = %q, want %q", d.Env().SessionID, ss.ID())
	}

	if err := m.SetProfile("conn-1", ss.ID(), "plan"); err != nil {
		t.Fatalf("SetProfile: %v", err)
	}
	cfg = ss.Config()
	if got := plugin.HookDepth(cfg.Registry.Get("read")); got != 1 {
		t.Fatalf("hook depth after profile = %d, want 1", got)
	}
	if d.Env().Profile != "plan" {
		t.Fatalf("dispatcher profile = %q, want plan", d.Env().Profile)
	}

	if err := m.SetProfile("conn-1", ss.ID(), "reset"); err != nil {
		t.Fatalf("reset: %v", err)
	}
	if got := plugin.HookDepth(ss.Config().Registry.Get("bash")); got != 1 {
		t.Fatalf("hook depth after reset = %d, want 1", got)
	}
	if d.Env().Profile != "" {
		t.Fatalf("dispatcher profile = %q, want empty after reset", d.Env().Profile)
	}
}

// writePlugins installs a project-local plugins.json for cwd.
func writePlugins(t *testing.T, cwd, body string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Join(cwd, ".myagent"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(cwd, ".myagent", "plugins.json"), []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}
