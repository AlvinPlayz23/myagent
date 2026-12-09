# Implementation Plan: Hooks / Events for the myagent Plugin System

**Status: IMPLEMENTED.** Task list and deviations: `tasks/todo-hooks.md`.
Open questions were resolved with the spec defaults (prompt.submit observe-only,
no per-profile hooks, no `ask` decision, `hooks`/`event` naming, session.end
fires for aborted runs).

## Overview

The current plugin system (`internal/plugin/`, documented in `PLUGINS.md`) is purely
*additive*: tools, slash commands and profiles can be added, but nothing can observe or
change what the agent does. This plan adds a **hook layer**: shell-command hooks that
fire at defined lifecycle points, receive JSON on stdin, and answer with JSON on stdout
that can **allow / deny / modify** the operation in flight.

Deliberately kept in the same philosophy as the rest of the plugin system: JSON config,
shell commands, no embedded JS runtime, no new dependencies, same behavior in the TUI,
`myagent -p`, and `myagent serve`.

## Goals

1. Intercept and control **tool execution** (`tool.before`, `tool.after`): deny a call,
   rewrite its arguments, rewrite its result.
2. Observe **session lifecycle** (`session.start`, `prompt.submit`, `session.end`).
3. Config lives in the existing `plugins.json` files (global + project, project wins).
4. Fail-safe: a broken hook never crashes a run; only an explicit deny stops anything.
5. Works identically in all three frontends, including inside subagent tool calls.
6. Validated like the rest of the plugin system: `myagent plugin validate` lists hook
   problems as warnings, startup prints them.

## Non-goals (v1)

- Async / fire-and-forget hooks (all hooks are synchronous, bounded by `timeoutMs`).
- `decision: "ask"` (needs an interactive permission UI across TUI + print + serve).
- Hooks declared per-profile (e.g. a stricter hook set in `plan` mode).
- Hooks on slash commands (`command.executed`), file events, LSP events.
- Hot reload, MCP, in-process JS/TS plugins, marketplace, hook streaming output.

## Event surface (v1)

| Event | Fires | Payload (stdin JSON) | stdout effect |
|---|---|---|---|
| `tool.before` | before a tool executes, after args are decoded | `event, tool, toolCallId, args, rendered?, cwd, sessionId, profile` | `{"decision":"deny","reason"}` blocks; `{"args":{...}}` replaces args |
| `tool.after` | after a tool returns (success or error) | above + `result:{content,isError,terminate}`, `durationMs` | `{"text":"..."}` replaces result content; `{"isError":true}` forces error |
| `session.start` | agent run begins (after `agent_start`) | `event, cwd, sessionId, profile, model, provider` | ignored |
| `prompt.submit` | a user-role message is about to be sent | `event, text, cwd, sessionId, profile` | ignored (observe-only) |
| `session.end` | agent run finishes | `event, stopReason, error, toolCalls, durationMs, ...` | ignored |

`rendered` is included when the target tool implements `Render(args) (string, error)` —
today that is `plugin.ShellTool`, so a deny hook can regex the *rendered* shell command
instead of guessing at template + args.

## Config schema

Added to `plugin.File`, so it lives in `~/.myagent/plugins.json` and
`./.myagent/plugins.json`:

```json
{
  "hooks": [
    {
      "name": "protect-env",
      "description": "Block reads of .env files",
      "event": "tool.before",
      "tools": ["read", "bash"],
      "command": "python ~/.myagent/hooks/protect_env.py",
      "timeoutMs": 3000,
      "onError": "deny",
      "enabled": true
    },
    {
      "name": "fmt-after-edit",
      "event": "tool.after",
      "tools": ["edit", "write"],
      "command": "~/.myagent/hooks/gofmt.sh",
      "timeoutMs": 10000
    }
  ]
}
```

| Field | Required | Rules |
|---|---|---|
| `name` | yes | `^[a-z0-9][a-z0-9-]*$`, ≤ 32 chars, unique per file |
| `description` | no | Shown by `myagent plugin list` |
| `event` | yes | one of the five events above |
| `tools` | no | `tool.*` only. Exact tool names or `"*"`. Omitted = all tools. Names not in the registry at startup → warning, entry kept |
| `command` | yes | Shell string. Placeholders are **not** templated (the payload is JSON on stdin) |
| `timeoutMs` | no | default `5000`, clamped `100`–`30000` |
| `onError` | no | `"allow"` (default) or `"deny"`. Applies to timeout / crash / unparseable stdout |
| `enabled` | no | default `true` |

Ordering: hooks run in file order (global first, then project); the chain **stops at the
first deny**. `args` replacements are cumulative — each hook sees the previous hook's
output. `--no-plugins` disables hooks along with everything else; `"enabled": false` at
the top of either file stays the kill switch.

## Protocol

- **stdin**: one JSON object, then EOF. Never a template render — hooks are not shell
  templates, so nothing is interpolated into the command line.
- **stdout**: empty, or one JSON object (last non-empty line). Anything else is a
  protocol error → `onError`.
- **exit code**: `0` = normal; non-zero = **deny** for `tool.before`, log-only for every
  other event. stderr becomes the deny reason (first 500 chars).
- **Environment** (for hooks that prefer env over JSON): `MYAGENT_SESSION_ID`,
  `MYAGENT_CWD`, `MYAGENT_HOOK_EVENT`, `MYAGENT_HOOK_DEPTH`.
- **Recursion guard**: `MYAGENT_HOOK_DEPTH` is set on every hook process; a `myagent`
  started inside a hook sees it and skips its own hooks. Prevents hook → myagent → hook
  loops.
- **Shell**: same resolution as the `bash` tool (`MYAGENT_SHELL` → Git Bash → `cmd.exe`
  on Windows, `/bin/sh` elsewhere), so hooks behave like everything else.

## Architecture decisions

1. **Process per invocation, not a daemon.** Matches `ShellTool`; no protocol
   negotiation, no lifecycle to manage. Cost is one shell spawn per event — measured
   budget ≤ 50 ms per tool call with one hook on Windows, which is noise next to a model
   round-trip. Hooks can still be batched later by allowing `"event": [...]`.
2. **Tool hooks are a registry decorator**, not a change inside `Loop.runTool`.
   `plugin.WrapHooks(reg, hooks, env)` wraps every `tools.Tool`, so it covers built-ins,
   `ShellTool`, `websearch`, `subagent` (which reuses the parent registry) without the
   loop knowing anything. It also reuses the existing wrapper pattern from
   `plugin.WrapDeny`.
3. **Hooks wrap *outside* `bashDeny`.** Order (outermost → innermost):
   `HookTool → denyBashTool → BashTool`. This is a security requirement: a hook that
   rewrites `args.command` must not be able to slip past the profile deny list.
   Consequence: hook wrapping must be applied **after** `plugin.Apply` (which is where
   deny is installed), which is why `plugin.Apply` itself gains the hook step.
4. **Session events are dispatched by wrapping the `EventSink`**, not by importing the
   plugin package into `internal/agent` (would create an import cycle:
   `plugin` → `agent`). `plugin.HookSink(inner, hooks, env) agent.EventSink` maps
   `agent_start` → `session.start`, `agent_end` → `session.end`, and user-role
   `message_start` → `prompt.submit`, then forwards every event unchanged.
5. **Fail-open by default, explicit fail-closed available.** A hook that times out or
   prints garbage must not brick the agent; `onError: "deny"` opts into fail-closed for
   security hooks. Non-zero exit is always a deny on `tool.before`.
6. **No new dependencies.** Process control reuses the existing process-group code
   (`prepareProcessGroup` / `attachProcessGroup` in `bash_unix.go` / `bash_windows.go`)
   via a small exported helper, so timeouts kill the whole descendant tree exactly like
   `bash` does.
7. **Same validation surface.** `plugin.Load` validates and warns; `plugin validate`
   reports; startup prints. No new command needed beyond an optional `plugin hook-test`
   for debugging.

## Wiring map

| Concern | File | Change |
|---|---|---|
| Schema + validation + merge | `internal/plugin/plugin.go` | `HookDef`, `File.Hooks`, `Bundle.Hooks`, `mergeHooks`, `validateHook`, `HookEvent` consts |
| Process runner + protocol | `internal/plugin/hook.go` (new) | `HookEnv`, `Dispatcher`, `runHook`, stdin/stdout JSON, timeout, recursion guard |
| Registry decorator | `internal/plugin/hooktool.go` (new) | `WrapHooks`, `hookTool` (before/after), `RenderedCommand` interface |
| Sink decorator | `internal/plugin/hooksink.go` (new) | `HookSink` mapping `types.AgentEvent` → hook events |
| Profile path | `internal/plugin/profile.go` | `Apply` wraps hooks after `WrapDeny`/`Without` |
| Print + TUI entry | `main.go` (~226–300) | wrap no-profile registry; wrap sink for print mode; pass hooks to `tui.Run` |
| TUI runtime | `internal/tui/runner.go` (~95–145) | wrap the per-run sink |
| Serve | `internal/server/core/manager.go` (~204–270) | wrap per-session registry + sink |
| Process helper | `internal/tools/bash.go` (+ `_unix`/`_windows`) | export `RunCaptured(ctx, cmdline, stdin, timeout)` reusing process groups |
| Docs | `PLUGINS.md`, `plugins/hooks-example.json` | new "Hooks" section, example file |
| CLI | `plugin_cli.go` | `plugin list` prints hooks; optional `plugin hook-test <event>` |

## Task list

Full tasks, acceptance criteria and verification live in `tasks/todo-hooks.md` (the repo
has no external tracker). Order below is the dependency order.

### Phase 1 — Foundation
- Task 1: Hook schema, validation, merge, warnings (S)
- Task 2: Exported captured-process runner with timeout + tree kill (M)
- Task 3: Hook protocol encode/decode + decision semantics (S)

### Checkpoint A (after 1–3)
- [ ] `go build ./...` and `go vet ./...` clean
- [ ] `go test ./internal/plugin/... ./internal/tools/...` green
- [ ] A hand-written `plugins.json` with a bad hook yields a `warning:` line, not a crash
- [ ] Review with human

### Phase 2 — Tool hooks (the valuable half)
- Task 4: `WrapHooks` decorator + `tool.before` deny/modify (M)
- Task 5: `tool.after` result rewrite (S)
- Task 6: Wire into `plugin.Apply`, `main.go`, `manager.go` with correct deny ordering (M)
- Task 7: CLI surface: `plugin list`, `validate`, `hook-test` (S)

### Checkpoint B (after 4–7)
- [ ] Print-mode end-to-end: hook denies `read .env`; model sees the denial reason
- [ ] Profile `bashDeny` still blocks after a hook rewrites `args.command`
- [ ] TUI `/profile` switch keeps hooks active
- [ ] `serve` session gets hooks on its per-session registry
- [ ] Overhead measured: ≤ 50 ms added per tool call with one `tool.before` hook
- [ ] Review with human

### Phase 3 — Session events, docs, hardening
- Task 8: `HookSink` + wiring in print/TUI/serve (M)
- Task 9: Recursion guard, env vars, warning/status surfacing (M)
- Task 10: Docs (`PLUGINS.md`), `plugins/hooks-example.json` (S)
- Task 11: Cross-frontend integration tests (M)

### Checkpoint C (final)
- [ ] All five events fire once per occurrence (no double-dispatch in TUI re-runs)
- [ ] Hooks disabled by `--no-plugins` and by `"enabled": false`
- [ ] `go test ./...` green; manual TUI + `serve` smoke test
- [ ] `PLUGINS.md` matches implemented behavior exactly

## Risks and mitigations

| Risk | Impact | Mitigation |
|---|---|---|
| Hook spawn latency on Windows (~30–80 ms/call) | Med | `tools` filters, one-process-per-event design, measured budget in Checkpoint B, batching as a later extension |
| Hook ordering vs `bashDeny` allows a bypass | High | Fixed wrapper order (`HookTool` outermost) + explicit regression test in Task 6 |
| A hook's stdout is not JSON (script prints logs) | Med | Only the last non-empty line is parsed; `onError` policy; stderr is for logs, documented |
| Recursive `myagent` invocation from a hook | High | `MYAGENT_HOOK_DEPTH` guard + test |
| TUI re-runs wrap the sink twice → duplicate events | Med | Wrap once per run, at sink construction; test asserts exactly one dispatch |
| Hooks see secrets (args contain API keys) | Low | Documented; hooks run as the user, same trust as `bash` |
| Blocking a run on a hung hook | Med | Hard `timeoutMs` clamp (≤ 30 s) with process-tree kill |

## Open questions

1. Should `prompt.submit` be able to **rewrite** the prompt (`{"text": "..."}`)? Powerful
   but silently surprising. Default in this spec: observe-only.
2. Should hooks be declarable per-profile (stricter set in `plan` mode)? Deferred.
3. Do we want `decision: "ask"` (interactive confirmation) in a later version? It needs
   a permission channel in `serve`/print mode.
4. Naming: keep `hooks` as the JSON key and `event` as the per-hook selector, or rename
   to `events` with a single `event` name? Current spec keeps `hooks` + `event`.
5. Should `session.end` fire for aborted runs too (this spec says yes, with
   `stopReason: "aborted"`)? Confirm.
