package plugin

import (
	"context"
	"os"
	"testing"

	"github.com/AlvinPlayz23/myagent/internal/tools"
)

func BenchmarkHookDispatchShellEcho(b *testing.B) {
	d := NewDispatcher([]HookDef{{Name: "bench", Event: HookToolBefore, Command: "echo {}", TimeoutMs: 5000}}, HookEnv{Cwd: "."})
	reg := WrapHooks(tools.NewRegistry(&fakeTool{name: "read"}), d)
	tool := reg.Get("read")
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if _, err := tool.Execute(context.Background(), "c", nil); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkHookDispatch(b *testing.B) {
	exe, err := os.Executable()
	if err != nil {
		b.Fatal(err)
	}
	cmd := tools.QuoteArg(exe) + " -test.run=TestHookHelperProcess hook-helper " + tools.QuoteArg("allow")
	d := NewDispatcher([]HookDef{{Name: "bench", Event: HookToolBefore, Command: cmd, TimeoutMs: 5000}}, HookEnv{Cwd: "."})
	reg := WrapHooks(tools.NewRegistry(&fakeTool{name: "read"}), d)
	tool := reg.Get("read")
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if _, err := tool.Execute(context.Background(), "c", nil); err != nil {
			b.Fatal(err)
		}
	}
}
