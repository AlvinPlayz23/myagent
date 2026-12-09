package plugin

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/AlvinPlayz23/myagent/internal/agent"
	"github.com/AlvinPlayz23/myagent/internal/tools"
	"github.com/AlvinPlayz23/myagent/internal/types"
)

// hookDepthEnv marks a process started by a hook. A myagent launched from a
// hook inherits it and disables its own hooks, so hook → myagent → hook cannot
// recurse.
const hookDepthEnv = "MYAGENT_HOOK_DEPTH"

// maxHookWarnings bounds the retained warning list; hooks fire per tool call,
// so an unhelpfully chatty hook must not grow memory without bound.
const maxHookWarnings = 64

// maxHookWarnKeys bounds the dedupe map. Hook messages include names and short
// errors, so the distinct set is small; the cap protects against a hook that
// embeds attacker-controlled text in every failure message.
const maxHookWarnKeys = 256

// maxHookText bounds hook-supplied result text. Deny/failure reasons use the
// much smaller maxHookReason; a rewritten tool result may legitimately be a
// few paragraphs, but never unbounded.
const maxHookText = 4000

// hookDispatchBudget bounds the total time one Dispatch may spend spawning
// hooks. Per-hook timeouts alone let N slow hooks multiply the latency of a
// single tool call (N * timeoutMs); this caps the whole chain.
const hookDispatchBudget = 10 * time.Second

// slowHookThreshold is where a single invocation is called out as slow. It is
// above the measured Windows shell-spawn cost (~31-83 ms) and well below any
// timeout, so only genuinely slow hooks are reported.
const slowHookThreshold = 250 * time.Millisecond

// HookEnv is the per-session context stamped into every hook payload.
type HookEnv struct {
	Cwd       string
	SessionID string
	Profile   string
	Model     string
	Provider  string
}

// Outcome is what a hook chain decided for one dispatch.
type Outcome struct {
	// Denied stops the operation (tool.before only).
	Denied bool
	// Hook is the hook that denied, for error messages.
	Hook string
	// Reason explains the denial.
	Reason string
	// Args, when non-nil, replaces the tool arguments.
	Args map[string]any
	// ArgsHook names the hook that produced Args, for validation errors.
	ArgsHook string
	// Text, when non-nil, replaces the tool result text.
	Text *string
	// IsError, when true, forces the result to be treated as an error.
	IsError bool
	// ErrorHook names the hook that forced IsError, for error messages.
	ErrorHook string
}

// hookResponse is the JSON object a hook may print on stdout.
type hookResponse struct {
	Decision  string         `json:"decision"`
	Reason    string         `json:"reason"`
	Args      map[string]any `json:"args"`
	ArgsPatch map[string]any `json:"argsPatch"`
	Text      *string        `json:"text"`
	IsError   *bool          `json:"isError"`
}

// RenderArgs turns a tool's arguments into the shell command it would execute.
// The bool is false when the tool cannot render (or rendering fails), which
// removes the stale "rendered" field from the next hook's payload.
type RenderArgs func(map[string]any) (string, bool)

// chainState carries the cumulative result of the hooks dispatched so far.
// Dispatch rebuilds the payload for each hook from the caller's original map
// plus this state, so a hook never mutates the map its caller owns and hook N+1
// sees hook N's rewrite.
type chainState struct {
	args    map[string]any // tool.before: args after the hooks so far
	hasText bool           // tool.after: a hook replaced the result text
	text    string         // tool.after: latest rewritten result text
	isError bool           // tool.after: latest isError value
}

// body builds the payload for the next hook in the chain.
func (s *chainState) body(event string, payload map[string]any, render RenderArgs) map[string]any {
	body := clonePayload(payload)
	switch event {
	case HookToolBefore:
		if s.args != nil {
			body["args"] = s.args
			// The rendered command is derived from args, so a chained rewrite
			// must rebuild it: a later guard has to check the command that will
			// actually run, not the original one.
			if render != nil {
				if rendered, ok := render(s.args); ok {
					body["rendered"] = rendered
				} else {
					delete(body, "rendered")
				}
			}
		}
	case HookToolAfter:
		body["isError"] = s.isError
		if s.hasText {
			// Replace the whole content with one text block, preserving the
			// result's other fields (details, terminate) exactly like the final
			// rewrite in hookTool does.
			result, _ := body["result"].(map[string]any)
			next := make(map[string]any, len(result)+1)
			for k, v := range result {
				next[k] = v
			}
			next["content"] = []types.ContentBlock{types.TextBlock(s.text)}
			body["result"] = next
		}
	}
	return body
}

// mergeArgsPatch shallow-merges patch into base. A nil value deletes the key,
// so a hook can remove an argument as well as set one. base is never mutated.
func mergeArgsPatch(base, patch map[string]any) map[string]any {
	out := make(map[string]any, len(base)+len(patch))
	for k, v := range base {
		out[k] = v
	}
	for k, v := range patch {
		if v == nil {
			delete(out, k)
			continue
		}
		out[k] = v
	}
	return out
}

// clonePayload copies a payload map so per-hook bodies can differ without
// touching the caller's map (and so a hook cannot mutate the shared base fields
// for the next event).
func clonePayload(base map[string]any) map[string]any {
	out := make(map[string]any, len(base)+4)
	for k, v := range base {
		out[k] = v
	}
	return out
}

// Dispatcher runs the hook chain for one session. It is safe for concurrent
// use: tool calls may execute in parallel, and the TUI updates the profile /
// session id while a run is in flight.
type Dispatcher struct {
	hooks []HookDef
	has   map[string]bool

	mu  sync.RWMutex
	env HookEnv

	warnMu   sync.Mutex
	warnings []string
	warnSeen map[string]int
	warnCap  bool
	warnFn   func(string)
}

// NewDispatcher builds a dispatcher for the given hooks. It returns nil when
// there is nothing to run, so callers can treat "no hooks" as zero overhead.
func NewDispatcher(hooks []HookDef, env HookEnv) *Dispatcher {
	has := map[string]bool{}
	for _, h := range hooks {
		if h.IsEnabled() {
			has[h.Event] = true
		}
	}
	if len(has) == 0 {
		return nil
	}
	return &Dispatcher{hooks: hooks, has: has, env: env}
}

// Hooks returns the configured hooks.
func (d *Dispatcher) Hooks() []HookDef {
	if d == nil {
		return nil
	}
	return d.hooks
}

// HasEvent reports whether any enabled hook subscribes to event.
func (d *Dispatcher) HasEvent(event string) bool {
	if d == nil {
		return false
	}
	return d.has[event]
}

// Env returns the current session context.
func (d *Dispatcher) Env() HookEnv {
	if d == nil {
		return HookEnv{}
	}
	d.mu.RLock()
	defer d.mu.RUnlock()
	return d.env
}

// SetProfile updates the profile reported to hooks (TUI /profile, serve
// SetProfile).
func (d *Dispatcher) SetProfile(name string) {
	if d == nil {
		return
	}
	d.mu.Lock()
	d.env.Profile = name
	d.mu.Unlock()
}

// SetSessionID updates the session id reported to hooks. Interactive sessions
// are created lazily on the first prompt, after the dispatcher exists.
func (d *Dispatcher) SetSessionID(id string) {
	if d == nil {
		return
	}
	d.mu.Lock()
	d.env.SessionID = id
	d.mu.Unlock()
}

// SetModel updates the provider/model reported to hooks.
func (d *Dispatcher) SetModel(provider, model string) {
	if d == nil {
		return
	}
	d.mu.Lock()
	d.env.Provider = provider
	d.env.Model = model
	d.mu.Unlock()
}

// SetCwd updates the working directory reported to hooks.
func (d *Dispatcher) SetCwd(cwd string) {
	if d == nil {
		return
	}
	d.mu.Lock()
	d.env.Cwd = cwd
	d.mu.Unlock()
}

// OnWarning installs a callback for runtime hook failures. It must be safe to
// call from the agent goroutine.
func (d *Dispatcher) OnWarning(fn func(string)) {
	if d == nil {
		return
	}
	d.warnMu.Lock()
	d.warnFn = fn
	d.warnMu.Unlock()
}

// Warnings returns the retained runtime warnings (most recent last).
func (d *Dispatcher) Warnings() []string {
	if d == nil {
		return nil
	}
	d.warnMu.Lock()
	defer d.warnMu.Unlock()
	return append([]string(nil), d.warnings...)
}

// warn records a runtime hook failure and forwards it to the callback.
//
// Repeated identical messages are counted once: hooks run on every tool call,
// so a systematically broken hook must not fill the buffer with the same text
// and hide every other problem. Once the retained list is full, a single
// "further warnings suppressed" entry is appended instead.
func (d *Dispatcher) warn(msg string) {
	if d == nil || strings.TrimSpace(msg) == "" {
		return
	}
	d.warnMu.Lock()
	if d.warnSeen == nil {
		d.warnSeen = map[string]int{}
	}
	if n, ok := d.warnSeen[msg]; ok {
		d.warnSeen[msg] = n + 1
		d.warnMu.Unlock()
		return
	}
	if len(d.warnSeen) >= maxHookWarnKeys {
		// Unknown message after the dedupe cap: retain it, but do not let the
		// key set grow without bound.
		if !d.warnCap {
			d.warnCap = true
			d.warnings = append(d.warnings, "hook warnings: further distinct messages suppressed")
		}
		d.warnMu.Unlock()
		return
	}
	d.warnSeen[msg] = 1
	added := false
	if len(d.warnings) < maxHookWarnings {
		d.warnings = append(d.warnings, msg)
		added = true
	} else if !d.warnCap {
		d.warnCap = true
		d.warnings = append(d.warnings, "hook warnings: further distinct messages suppressed")
	}
	fn := d.warnFn
	d.warnMu.Unlock()
	if added && fn != nil {
		fn(msg)
	}
}

// Dispatch runs every matching hook for event in configuration order and
// returns the combined decision. The chain stops at the first denial.
//
// Hook failures never propagate: a timeout, crash or malformed stdout becomes
// a warning, or a denial when the hook opted into fail-closed with
// "onError": "deny" (tool.before only).
func (d *Dispatcher) Dispatch(ctx context.Context, event string, payload map[string]any) Outcome {
	return d.dispatch(ctx, event, payload, nil)
}

// DispatchBefore runs only tool.before hooks, with render used to refresh the
// payload's "rendered" command after each args rewrite. Tools that can render a
// command (plugin.ShellTool) use it so later guards see the command that will
// actually execute.
func (d *Dispatcher) DispatchBefore(ctx context.Context, payload map[string]any, render RenderArgs) Outcome {
	return d.dispatch(ctx, HookToolBefore, payload, render)
}

func (d *Dispatcher) dispatch(ctx context.Context, event string, payload map[string]any, render RenderArgs) Outcome {
	var out Outcome
	if d == nil || !d.HasEvent(event) || hookDepthActive() {
		return out
	}
	tool, _ := payload["tool"].(string)
	state := chainState{}
	if event == HookToolAfter {
		// Seed the chain from the caller's payload: the first hook must see the
		// tool's real isError, later hooks see the previous hook's value.
		state.isError, _ = payload["isError"].(bool)
	}
	budgetStart := time.Now()
	for _, h := range d.hooks {
		if h.Event != event || !h.IsEnabled() || !h.MatchesTool(tool) {
			continue
		}
		remaining := hookDispatchBudget - time.Since(budgetStart)
		if remaining <= 0 {
			d.warn(fmt.Sprintf("hook chain exceeded %s budget for %s; remaining hooks skipped", hookDispatchBudget, event))
			break
		}
		timeout := ApplyTimeout(h.TimeoutMs)
		if timeout > remaining {
			timeout = remaining
		}
		started := time.Now()
		resp, ok, warn := d.run(ctx, h, event, state.body(event, payload, render), timeout)
		elapsed := time.Since(started)
		if warn != "" {
			d.warn(warn)
		}
		if ok && elapsed > slowHookThreshold {
			d.warn(fmt.Sprintf("hook %q: slow invocation (%dms) for %s", h.Name, elapsed.Milliseconds(), event))
		}
		if !ok {
			// Protocol/runtime failure: fail-open unless the hook asked for
			// fail-closed, and only tool.before can block anything.
			if event == HookToolBefore && h.OnError == "deny" {
				reason := warn
				if reason == "" {
					reason = "hook failed"
				}
				out.Denied, out.Hook, out.Reason = true, h.Name, reason
				return out
			}
			continue
		}
		switch event {
		case HookToolBefore:
			switch resp.Decision {
			case "", "allow":
			case "deny", "block":
				reason := truncateReason(resp.Reason)
				if reason == "" {
					reason = "denied by hook"
				}
				out.Denied, out.Hook, out.Reason = true, h.Name, reason
				return out
			default:
				d.warn(fmt.Sprintf("hook %q: unknown decision %q ignored", h.Name, resp.Decision))
			}
			if resp.Text != nil {
				d.warn(fmt.Sprintf("hook %q: %q is ignored for %s", h.Name, "text", event))
			}
			if resp.IsError != nil {
				d.warn(fmt.Sprintf("hook %q: %q is ignored for %s", h.Name, "isError", event))
			}
			if resp.Args != nil {
				state.args = resp.Args
			}
			if len(resp.ArgsPatch) > 0 {
				base := state.args
				if base == nil {
					base, _ = payload["args"].(map[string]any)
				}
				state.args = mergeArgsPatch(base, resp.ArgsPatch)
			}
			if state.args != nil {
				out.Args = state.args
				out.ArgsHook = h.Name
			}
		case HookToolAfter:
			if resp.Decision != "" {
				d.warn(fmt.Sprintf("hook %q: decision is ignored for %s", h.Name, event))
			}
			if resp.Args != nil {
				d.warn(fmt.Sprintf("hook %q: %q is ignored for %s", h.Name, "args", event))
			}
			if len(resp.ArgsPatch) > 0 {
				d.warn(fmt.Sprintf("hook %q: %q is ignored for %s", h.Name, "argsPatch", event))
			}
			if resp.Text != nil {
				bounded := boundedString(resp.Text)
				out.Text = bounded
				state.text, state.hasText = *bounded, true
			}
			if resp.IsError != nil {
				state.isError = *resp.IsError
				out.IsError = *resp.IsError
				if *resp.IsError {
					out.ErrorHook = h.Name
				}
			}
		default:
			ignored := make([]string, 0, 5)
			if resp.Decision != "" {
				ignored = append(ignored, "decision")
			}
			if resp.Args != nil {
				ignored = append(ignored, "args")
			}
			if len(resp.ArgsPatch) > 0 {
				ignored = append(ignored, "argsPatch")
			}
			if resp.Text != nil {
				ignored = append(ignored, "text")
			}
			if resp.IsError != nil {
				ignored = append(ignored, "isError")
			}
			if len(ignored) > 0 {
				d.warn(fmt.Sprintf("hook %q: %s ignored for %s", h.Name, strings.Join(ignored, ", "), event))
			}
		}
	}
	return out
}

// run executes one hook and parses its response. ok=false means the hook could
// not produce a usable answer (start failure, timeout, abort, bad JSON, or a
// non-zero exit on an event that cannot deny); the returned string is the
// warning text for that case.
func (d *Dispatcher) run(ctx context.Context, h HookDef, event string, payload map[string]any, timeout time.Duration) (resp hookResponse, ok bool, warn string) {
	started := time.Now()
	exitCode := 0
	defer func() {
		tool, _ := payload["tool"].(string)
		decision := "allow"
		if !ok {
			decision = "error"
		} else if resp.Decision != "" {
			decision = resp.Decision
		}
		auditHook(event, h.Name, tool, time.Since(started), exitCode, decision, warn)
	}()

	body := make(map[string]any, len(payload)+2)
	for k, v := range payload {
		body[k] = v
	}
	body["event"] = event
	body["hook"] = h.Name
	stdin, err := json.Marshal(body)
	if err != nil {
		return hookResponse{}, false, fmt.Sprintf("hook %q: encode payload: %v", h.Name, err)
	}

	env := d.Env()
	res, err := tools.RunCaptured(ctx, h.Command, tools.CaptureOptions{
		Cwd:     env.Cwd,
		Stdin:   append(stdin, '\n'),
		Timeout: timeout,
		Env:     childEnv(env, event, h.Name),
	})
	if err != nil {
		return hookResponse{}, false, fmt.Sprintf("hook %q: %v", h.Name, err)
	}
	exitCode = res.ExitCode
	if res.Aborted {
		return hookResponse{}, false, fmt.Sprintf("hook %q: cancelled", h.Name)
	}
	if res.TimedOut {
		return hookResponse{}, false, fmt.Sprintf("hook %q: timed out after %dms", h.Name, timeout.Milliseconds())
	}
	if res.ExitCode != 0 {
		// A non-zero exit is the shell-friendly way to deny, but only
		// tool.before can block anything. Everywhere else it is a failure:
		// report the exit code and stderr instead of fabricating a decision
		// that Dispatch would then discard.
		reason := strings.TrimSpace(res.Stderr)
		if reason == "" {
			reason = strings.TrimSpace(res.Stdout)
		}
		reason = truncateReason(reason)
		if reason == "" {
			reason = fmt.Sprintf("exited with code %d", res.ExitCode)
		}
		if event != HookToolBefore {
			return hookResponse{}, false, fmt.Sprintf("hook %q: exited %d: %s", h.Name, res.ExitCode, reason)
		}
		return hookResponse{Decision: "deny", Reason: reason}, true, ""
	}

	line := lastJSONLine(res.Stdout)
	if line == "" {
		return hookResponse{}, true, ""
	}
	if err := json.Unmarshal([]byte(line), &resp); err != nil {
		return hookResponse{}, false, fmt.Sprintf("hook %q: stdout is not a JSON object: %v", h.Name, err)
	}
	return resp, true, ""
}

// auditHook appends one JSONL record per hook invocation when
// MYAGENT_HOOK_AUDIT is set. It deliberately does not log arguments: they can
// contain file contents and API keys. Failures are swallowed: an unwritable
// audit path must never break a run.
var hookAuditMu sync.Mutex

func auditHook(event, hook, tool string, dur time.Duration, exitCode int, decision, warn string) {
	path := strings.TrimSpace(os.Getenv("MYAGENT_HOOK_AUDIT"))
	if path == "" {
		return
	}
	rec := map[string]any{
		"ts":         time.Now().UTC().Format(time.RFC3339Nano),
		"event":      event,
		"hook":       hook,
		"durationMs": dur.Milliseconds(),
		"exitCode":   exitCode,
		"decision":   decision,
	}
	if tool != "" {
		rec["tool"] = tool
	}
	if warn != "" {
		rec["error"] = truncateReason(warn)
	}
	line, err := json.Marshal(rec)
	if err != nil {
		return
	}
	hookAuditMu.Lock()
	defer hookAuditMu.Unlock()
	f, err := os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
	if err != nil {
		return
	}
	defer f.Close()
	_, _ = f.Write(append(line, '\n'))
}

// childEnv builds the extra environment for a hook process.
func childEnv(env HookEnv, event, hookName string) []string {
	out := []string{
		hookDepthEnv + "=1",
		"MYAGENT_HOOK_EVENT=" + event,
		"MYAGENT_HOOK_NAME=" + hookName,
	}
	if env.SessionID != "" {
		out = append(out, "MYAGENT_SESSION_ID="+env.SessionID)
	}
	if env.Cwd != "" {
		out = append(out, "MYAGENT_CWD="+env.Cwd)
	}
	if env.Profile != "" {
		out = append(out, "MYAGENT_PROFILE="+env.Profile)
	}
	return out
}

// hookDepthActive reports whether this process was itself started by a hook.
func hookDepthActive() bool {
	return strings.TrimSpace(os.Getenv(hookDepthEnv)) != ""
}

// lastJSONLine returns the last non-empty line of s, so a hook may log freely
// before printing its JSON response.
func lastJSONLine(s string) string {
	lines := strings.Split(s, "\n")
	for i := len(lines) - 1; i >= 0; i-- {
		if line := strings.TrimSpace(lines[i]); line != "" {
			return line
		}
	}
	return ""
}

// truncateReason bounds hook-supplied reason text to maxHookReason bytes.
func truncateReason(s string) string { return truncateUTF8(s, maxHookReason) }

// truncateText bounds hook-supplied result text to maxHookText bytes.
func truncateText(s string) string { return truncateUTF8(s, maxHookText) }

// boundedString returns a truncated copy of s, preserving nil.
func boundedString(s *string) *string {
	if s == nil {
		return nil
	}
	t := truncateText(*s)
	return &t
}

// truncateUTF8 trims s and cuts it to at most limit bytes on a rune boundary,
// appending "..." when it was shortened.
func truncateUTF8(s string, limit int) string {
	s = strings.TrimSpace(s)
	if len(s) <= limit {
		return s
	}
	cut := limit
	for cut > 0 && !utf8Start(s[cut]) {
		cut--
	}
	return s[:cut] + "..."
}

// utf8Start reports whether b is not a UTF-8 continuation byte.
func utf8Start(b byte) bool { return b&0xC0 != 0x80 }

// compile-time assertion that the dispatcher satisfies the agent contract.
var _ agent.EventHook = (*Dispatcher)(nil)
