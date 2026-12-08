package agent

import "context"

// HookMeta identifies the run that produced hook events. It travels on the
// run context so the plugin hook layer can stamp payloads without importing
// internal/plugin (which would be an import cycle) and without a shared
// mutable dispatcher (subagents may run concurrently with the parent).
type HookMeta struct {
	// Agent is "main" or "subagent". Empty is treated as "main".
	Agent string
	// TaskID is the subagent task id (sub_...); empty for main runs.
	TaskID string
	// ParentSessionID is the owning session id for a subagent run.
	ParentSessionID string
}

type hookMetaKey struct{}

// WithHookMeta returns a child context carrying m. The plugin hook layer reads
// it when it builds tool and session hook payloads.
func WithHookMeta(ctx context.Context, m HookMeta) context.Context {
	return context.WithValue(ctx, hookMetaKey{}, m)
}

// HookMetaFrom returns the hook metadata attached to ctx, if any.
func HookMetaFrom(ctx context.Context) (HookMeta, bool) {
	m, ok := ctx.Value(hookMetaKey{}).(HookMeta)
	return m, ok
}
