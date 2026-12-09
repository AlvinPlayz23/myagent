package plugin

import (
	"context"
	"fmt"
	"math"
	"strings"
	"time"

	"github.com/AlvinPlayz23/myagent/internal/agent"
	"github.com/AlvinPlayz23/myagent/internal/tools"
	"github.com/AlvinPlayz23/myagent/internal/types"
)

// RenderedCommand is implemented by tools that can render their shell command
// from args without executing it (plugin.ShellTool). Hooks receive the rendered
// command in their payload, so a deny rule can match the real command line
// instead of guessing at template + arguments.
type RenderedCommand interface {
	Render(args map[string]any) (string, error)
}

// hookTool decorates a tool with the tool.before / tool.after hook chain.
type hookTool struct {
	inner     tools.Tool
	d         *Dispatcher
	hasBefore bool
	hasAfter  bool
}

// WrapHooks returns a registry whose tools run the hook chain. It is
// idempotent: a tool already wrapped for the same dispatcher is left alone, so
// callers can wrap at every registry-composition boundary without risking
// double dispatch. Returns reg unchanged when no tool hooks are configured.
//
// The returned registry is a snapshot: tools added to it afterwards are not
// wrapped. Add every tool before calling WrapHooks (all current call sites do
// this); treat the result as the final registry.
func WrapHooks(reg *tools.Registry, d *Dispatcher) *tools.Registry {
	if reg == nil || d == nil {
		return reg
	}
	if !d.HasEvent(HookToolBefore) && !d.HasEvent(HookToolAfter) {
		return reg
	}
	d.warnUnknownHookTools(reg)
	out := make([]tools.Tool, 0, len(reg.All()))
	for _, t := range reg.All() {
		out = append(out, wrapHookTool(t, d))
	}
	return tools.NewRegistry(out...)
}

// warnUnknownHookTools reports tools filters that cannot match anything in this
// registry (usually a typo). The entry is kept: a profile or a later plugin may
// add the tool.
func (d *Dispatcher) warnUnknownHookTools(reg *tools.Registry) {
	known := map[string]bool{}
	for _, name := range reg.Names() {
		known[name] = true
	}
	for _, h := range d.hooks {
		if !h.IsEnabled() || !strings.HasPrefix(h.Event, "tool.") {
			continue
		}
		for _, name := range h.Tools {
			if name == "*" || known[name] {
				continue
			}
			d.warn(fmt.Sprintf("hook %q: tool %q is not in the registry", h.Name, name))
		}
	}
}

// wrapHookTool wraps one tool unless it is already wrapped for d.
func wrapHookTool(t tools.Tool, d *Dispatcher) tools.Tool {
	if h, ok := t.(*hookTool); ok && h.d == d {
		return t
	}
	return &hookTool{
		inner:     t,
		d:         d,
		hasBefore: d.HasEvent(HookToolBefore),
		hasAfter:  d.HasEvent(HookToolAfter),
	}
}

func (t *hookTool) Name() string               { return t.inner.Name() }
func (t *hookTool) Description() string        { return t.inner.Description() }
func (t *hookTool) Parameters() map[string]any { return t.inner.Parameters() }

// HookDepth reports how many hook wrappers a tool carries (0 when the hook
// layer is off). It exists so callers and tests can assert that wrapping
// happened exactly once across profile switches and /tools changes.
func HookDepth(t tools.Tool) int {
	depth := 0
	for {
		h, ok := t.(*hookTool)
		if !ok {
			return depth
		}
		depth++
		t = h.inner
	}
}

// withInner rebuilds the wrapper around a new inner tool, preserving the
// dispatcher and event flags. Used by WrapDeny to install a deny check inside
// the hook wrapper so a hook cannot rewrite args past a profile deny list.
func (t *hookTool) withInner(inner tools.Tool) tools.Tool {
	cp := *t
	cp.inner = inner
	return &cp
}

// payload builds the shared tool-hook payload, stamped with the session
// context so a hook can log or branch on it without extra configuration. The
// agent/taskId fields identify subagent runs, which share the parent's
// dispatcher (see agent.HookMeta).
func (t *hookTool) payload(ctx context.Context, name, toolCallID string, args map[string]any) map[string]any {
	env := t.d.Env()
	payload := map[string]any{
		"tool":       name,
		"toolCallId": toolCallID,
		"args":       args,
		"cwd":        env.Cwd,
		"sessionId":  env.SessionID,
		"profile":    env.Profile,
		"agent":      "main",
	}
	if meta, ok := agent.HookMetaFrom(ctx); ok {
		if meta.Agent != "" {
			payload["agent"] = meta.Agent
		}
		if meta.TaskID != "" {
			payload["taskId"] = meta.TaskID
		}
		if meta.ParentSessionID != "" {
			payload["parentSessionId"] = meta.ParentSessionID
		}
	}
	return payload
}

// SetSessionID forwards to the inner tool so a plugin shell tool keeps the live
// {{.sessionId}} value even when it is wrapped by the hook layer. The TUI calls
// this when the first session is created or another one is resumed.
func (t *hookTool) SetSessionID(id string) {
	if setter, ok := t.inner.(interface{ SetSessionID(string) }); ok {
		setter.SetSessionID(id)
	}
}

// renderedFor returns the shell command the inner tool would run for args.
func (t *hookTool) renderedFor(args map[string]any) (string, bool) {
	r, ok := t.inner.(RenderedCommand)
	if !ok {
		return "", false
	}
	rendered, err := r.Render(args)
	if err != nil {
		return "", false
	}
	return rendered, true
}

func (t *hookTool) Execute(ctx context.Context, toolCallID string, args map[string]any) (*types.ToolResult, error) {
	name := t.inner.Name()

	if t.hasBefore {
		payload := t.payload(ctx, name, toolCallID, args)
		if rendered, ok := t.renderedFor(args); ok {
			payload["rendered"] = rendered
		}
		out := t.d.DispatchBefore(ctx, payload, t.renderedFor)
		if out.Denied {
			return nil, fmt.Errorf("hook %q denied %s: %s", out.Hook, name, out.Reason)
		}
		if out.Args != nil {
			if err := validateHookArgs(t.inner.Parameters(), out.Args); err != nil {
				hook := out.ArgsHook
				if hook == "" {
					hook = "hook chain"
				}
				return nil, fmt.Errorf("hook %q produced invalid args for %s: %v", hook, name, err)
			}
			args = out.Args
		}
	}

	started := time.Now()
	result, err := t.inner.Execute(ctx, toolCallID, args)
	duration := time.Since(started)

	if !t.hasAfter {
		return result, err
	}

	payload := t.payload(ctx, name, toolCallID, args)
	payload["durationMs"] = duration.Milliseconds()
	if err != nil {
		payload["error"] = err.Error()
		payload["isError"] = true
	} else {
		payload["isError"] = false
		if result != nil {
			payload["result"] = map[string]any{
				"content":   result.Content,
				"details":   result.Details,
				"terminate": result.Terminate,
			}
		}
	}

	out := t.d.Dispatch(ctx, HookToolAfter, payload)

	if out.Text != nil {
		if err != nil {
			// Rewrite the failure text; the error path stays an error.
			return nil, fmt.Errorf("%s", *out.Text)
		}
		if result == nil {
			result = &types.ToolResult{}
		}
		// Replace the content but keep Details and Terminate: they carry the
		// tool's own bookkeeping (truncation info, loop control).
		result.Content = []types.ContentBlock{types.TextBlock(*out.Text)}
	}

	if out.IsError && err == nil {
		text := ""
		if out.Text != nil {
			text = *out.Text
		} else if result != nil {
			text = messageText(types.Message{Content: result.Content})
		}
		if text == "" {
			text = "result marked as error by hook"
		}
		if out.ErrorHook != "" {
			return nil, fmt.Errorf("hook %q: %s", out.ErrorHook, text)
		}
		return nil, fmt.Errorf("%s", text)
	}

	if result == nil {
		result = types.TextResult("", nil)
	}
	return result, err
}

// validateHookArgs checks rewritten args against the tool's declared schema.
// It implements the small JSON-Schema subset tools actually use: object type,
// required names and primitive property types. Unknown properties are allowed
// (tools validate their own extras), and a schema without properties accepts
// anything, so this only catches rewrites that are clearly malformed.
func validateHookArgs(schema map[string]any, args map[string]any) error {
	if len(schema) == 0 || args == nil {
		return nil
	}
	if t, _ := schema["type"].(string); t != "" && t != "object" {
		return nil
	}
	props, _ := schema["properties"].(map[string]any)
	for _, name := range requiredNames(schema["required"]) {
		if _, ok := args[name]; !ok {
			return fmt.Errorf("missing required property %q", name)
		}
	}
	for name, value := range args {
		raw, ok := props[name]
		if !ok {
			continue
		}
		prop, ok := raw.(map[string]any)
		if !ok {
			continue
		}
		want, _ := prop["type"].(string)
		if want != "" && !matchesJSONType(value, want) {
			return fmt.Errorf("property %q must be %s", name, want)
		}
	}
	return nil
}

// requiredNames normalizes a JSON-decoded required list.
func requiredNames(v any) []string {
	switch r := v.(type) {
	case []string:
		return r
	case []any:
		out := make([]string, 0, len(r))
		for _, e := range r {
			if s, ok := e.(string); ok {
				out = append(out, s)
			}
		}
		return out
	}
	return nil
}

// matchesJSONType reports whether a decoded JSON value fits a schema type.
func matchesJSONType(v any, want string) bool {
	switch want {
	case "string":
		_, ok := v.(string)
		return ok
	case "boolean":
		_, ok := v.(bool)
		return ok
	case "number":
		switch v.(type) {
		case float64, float32, int, int32, int64:
			return true
		}
		return false
	case "integer":
		switch n := v.(type) {
		case float64:
			return n == math.Trunc(n)
		case int, int32, int64:
			return true
		}
		return false
	case "array":
		_, ok := v.([]any)
		return ok
	case "object":
		_, ok := v.(map[string]any)
		return ok
	case "null":
		return v == nil
	}
	return true
}
