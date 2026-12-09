# Hooks / Events — Task List

Spec: `tasks/plan-hooks.md`. **Status: implemented and green (Windows).**

Status legend: `[ ]` todo · `[~]` in progress · `[x]` done

### Implementation notes (deviations from the spec)

- **Hook wrapping happens at the base registry** (`main.go` for print/TUI,
  `Manager.baseRegistry` for serve), not inside `plugin.Apply`. `WrapDeny` now
  pushes the deny check *inside* a hook wrapper, so the deny list still sees
  hook-rewritten args no matter which order the two are applied in. `WrapHooks`
  is idempotent, so re-wrapping at a boundary cannot double-dispatch.
- **Session events use `agent.Config.Hooks`** (`agent.EventHook` interface)
  instead of wrapping each frontend's sink: the loop decorates the sink once, so
  print, TUI, serve and subagents all get session hooks with no per-frontend
  wiring and no import cycle.
- **Hook failures are warnings, not errors** (`Dispatcher.OnWarning`): stderr in
  print/serve, the TUI status line via `flushHookWarnings`.
- Task 11 is covered by a loop-level end-to-end test (`internal/plugin/integration_test.go`),
  a TUI profile/warning test, and a serve test — not by a separate print-mode test.

---

## Task 1: Hook schema, validation, and merge

**Description:** Add the `hooks` block to `plugins.json`. Define `HookEvent` constants,
`HookDef`, `File.Hooks`, `Bundle.Hooks`, a `mergeHooks` mirroring `mergeTools` (global
then project, project wins by name, first duplicate in a file wins with a warning), and
`validateHook` enforcing the field table in `tasks/plan-hooks.md`. Clamp `timeoutMs` to
100–30000 (default 5000). Unknown `event` values and unknown `onError` values are
entry-level warnings, not fatal. Hooks must be excluded when `--no-plugins` or
`enabled:false` is in effect.

**Acceptance criteria:**
- [x] `plugin.File` decodes `hooks`; unknown top-level keys still ignored
- [x] Invalid hook (bad name, missing command, bad event, bad onError, bad timeout type) is skipped with a scoped warning (`global hook "x" skipped: ...`)
- [x] Valid hooks survive alongside invalid ones in the same file
- [x] Project hook overrides global hook of the same name with a warning
- [x] `Bundle.Summary()` includes `N hooks (a, b)`
- [x] `Bundle.Hooks` is empty when disabled

**Verification:**
- [x] `go test ./internal/plugin/...`
- [x] `go build ./...`
- [x] Manual: `myagent plugin validate` on a file with one good and one bad hook prints `valid:`/`warning:` as specified

**Dependencies:** None
**Files likely touched:** `internal/plugin/plugin.go`, `internal/plugin/plugin_test.go`
**Scope:** S

---

## Task 2: Exported captured-process runner with timeout + tree kill

**Description:** Add `tools.RunCaptured(ctx, command string, stdin []byte, timeout time.Duration) (stdout, stderr []byte, exitCode int, err error)` that resolves the shell via the existing `shellConfig()`, runs the command, feeds stdin, captures bounded stdout/stderr, kills the whole process tree on timeout/cancel (reusing `prepareProcessGroup`/`attachProcessGroup` from `bash_unix.go`/`bash_windows.go`), and never leaves orphaned descendants. No shell quoting of the command (the hook command is a literal shell string).

**Acceptance criteria:**
- [x] Feeds stdin, returns raw stdout (no truncation noise), stderr, and exit code separately
- [x] Timeout and `ctx` cancel both kill the process tree and return a distinguishable error
- [x] Output is capped (reuse existing byte caps) with an explicit truncation flag
- [x] Windows: no console window flashes (inherits `HideWindow`/`CREATE_NO_WINDOW`)
- [x] `bash` tool behavior is unchanged (no regression in `bash_test.go`)

**Verification:**
- [x] `go test ./internal/tools/...`
- [x] `go test ./internal/tools -run Bash`
- [x] `go vet ./...`

**Dependencies:** None
**Files likely touched:** `internal/tools/bash.go`, `internal/tools/bash_unix.go`, `internal/tools/bash_windows.go`, `internal/tools/run_test.go`
**Scope:** M

---

## Task 3: Hook protocol encode/decode and decision semantics

**Description:** In `internal/plugin/hook.go`, implement `HookEnv`, `Dispatcher` and `runHook`: build the stdin payload, invoke the command through `tools.RunCaptured`, parse stdout (last non-empty line, JSON object only), and apply the result. Encode the semantics table: exit≠0 → deny (tool.before only); empty stdout → allow; `{"decision":"deny","reason":...}` → deny; `{"args":{...}}` → replace; malformed stdout → `onError` policy; timeout → `onError` policy. Non-deny failures produce a warning string, never an error out of the dispatcher.

**Acceptance criteria:**
- [x] Table tests cover: empty stdout, `{}`, deny with/without reason, args replacement, non-zero exit, malformed JSON with `onError:allow` and `onError:deny`, timeout
- [x] stderr is captured into the deny reason (first 500 chars) for exit≠0
- [x] `MYAGENT_HOOK_DEPTH` is set on the child; dispatch is a no-op when it is already set
- [x] Hook command is never shell-interpolated with payload data
- [x] Panics/timeouts never propagate as Go errors from `Dispatch`

**Verification:**
- [x] `go test ./internal/plugin/...`
- [x] Tests use the `TestHelperProcess` pattern (re-exec the test binary) so they are shell- and platform-independent

**Dependencies:** Task 1 (types), Task 2 (runner)
**Files likely touched:** `internal/plugin/hook.go`, `internal/plugin/hook_test.go`
**Scope:** M

---

## Checkpoint A (after Tasks 1–3)
- [x] `go build ./...` clean
- [x] `go vet ./...` clean
- [x] `go test ./internal/plugin/... ./internal/tools/...` green
- [x] Bad hook in a real `plugins.json` warns instead of crashing startup
- [x] Human review before Phase 2

---

## Task 4: `WrapHooks` decorator — `tool.before` deny and args rewrite

**Description:** Add `internal/plugin/hooktool.go` with `WrapHooks(reg *tools.Registry, hooks []HookDef, env HookEnv) *tools.Registry` and a `hookTool` wrapper. For matching `tool.before` hooks (in order, filtered by `tools`), build the payload (including `rendered` when the inner tool implements a `RenderedCommand` interface — `ShellTool.Render`), dispatch, apply `args` replacement cumulatively, and stop at the first deny. A deny returns a Go error (the loop converts it to an error tool-result, matching `denyBashTool`).

**Acceptance criteria:**
- [x] Non-matching tools are untouched (`tools` filter respected, `"*"` matches all)
- [x] Deny surfaces as a tool error whose text contains the hook name and reason
- [x] Args rewrite is visible to the inner tool (assert via a fake tool)
- [x] Multiple hooks chain: each sees the previous hook's args; first deny wins
- [x] `WrapHooks` returns the input registry unchanged when there are no hooks
- [x] `ShellTool` payload includes the rendered command

**Verification:**
- [x] `go test ./internal/plugin/... -run Hook`
- [x] `go build ./...`

**Dependencies:** Tasks 1–3
**Files likely touched:** `internal/plugin/hooktool.go`, `internal/plugin/hooktool_test.go`, `internal/plugin/tool.go` (expose render hook)
**Scope:** M

---

## Task 5: `tool.after` result rewrite

**Description:** In the same wrapper, dispatch `tool.after` hooks after the inner tool returns, with `result`, `isError` and `durationMs` in the payload. Support `{"text":"..."}` (replace content with one text block, preserving `Details`/`Terminate`) and `{"isError":true}` (force the error path). After-hooks never deny and never change control flow.

**Acceptance criteria:**
- [x] `{"text":...}` replaces content; `Details` and `Terminate` are preserved
- [x] `{"isError":true}` flips the result to an error without losing the text
- [x] A hook error/timeout after execution does not turn a successful tool call into a failure
- [x] `durationMs` reflects the inner tool call only

**Verification:**
- [x] `go test ./internal/plugin/... -run HookAfter`
- [x] `go test ./internal/agent/...`

**Dependencies:** Task 4
**Files likely touched:** `internal/plugin/hooktool.go`, `internal/plugin/hooktool_test.go`
**Scope:** S

---

## Task 6: Wire hooks into Apply, main.go, and the serve manager

**Description:** Apply hook wrapping **after** profile/deny resolution everywhere. `plugin.Apply` gains the hook step (outermost), and the no-profile paths in `main.go` (~226–300) and `internal/server/core/manager.go` (~204–270) call `plugin.ApplyHooks` explicitly. Build one `HookEnv` per session (cwd, session id, profile, model, provider). Ensure the TUI's runtime `/profile` switch (which calls `plugin.Apply`) keeps hooks active and that `baseRegistry` stays hook-free (so hooks are not applied twice).

**Acceptance criteria:**
- [x] Wrapper order is `HookTool → denyBashTool → BashTool`; a regression test proves a hook that rewrites `command` cannot bypass `bashDeny`
- [x] Hooks apply with no profile, with `--profile`, after a TUI `/profile` switch, and in `serve` per-session registries
- [x] Hooks are not double-wrapped (assert wrapper count / no duplicate dispatch)
- [x] `--no-plugins` yields zero hook dispatches
- [x] `MYAGENT_SESSION_ID`/`MYAGENT_CWD` match the session actually executing

**Verification:**
- [x] `go test ./internal/plugin/... ./internal/server/core/... ./internal/agent/...`
- [x] `go build ./...`
- [x] Manual print-mode: `myagent -p "read .env"` denied by a test hook

**Dependencies:** Tasks 4–5
**Files likely touched:** `internal/plugin/profile.go`, `main.go`, `internal/server/core/manager.go`, `internal/plugin/*_test.go`
**Scope:** M

---

## Task 7: CLI surface for hooks

**Description:** Extend `plugin_cli.go`: `plugin list` prints a `hooks:` block (name, event, tools, command); `plugin validate` counts hook warnings (already generic); add `myagent plugin hook-test <name-or-event>` that builds a sample payload and runs the hook once, printing the raw result — the debugging affordance that makes hooks usable without running the agent.

**Acceptance criteria:**
- [x] `plugin list` shows hooks with event + tool filter
- [x] `plugin validate` fails (non-zero) when any hook warning exists
- [x] `plugin hook-test tool.before --tool bash` runs the hook and prints stdout/exit code/parsed decision
- [x] Unknown hook name/event prints the available list, exit 1

**Verification:**
- [x] `go test ./... -run PluginCLI` (if such tests exist; otherwise manual)
- [x] Manual: `myagent plugin list`, `myagent plugin validate`, `myagent plugin hook-test`

**Dependencies:** Tasks 1–3
**Files likely touched:** `plugin_cli.go`, `internal/plugin/hook.go`
**Scope:** S

---

## Checkpoint B (after Tasks 4–7)
- [x] Print mode end-to-end deny works and the model sees the reason
- [x] `bashDeny` cannot be bypassed by hook args rewriting
- [x] TUI `/profile` switch keeps hooks active; no duplicate dispatch
- [x] `serve` per-session registry has hooks
- [x] Overhead measured and documented: ~31 ms (cmd.exe) / ~83 ms (Git Bash) per
      hook invocation on Windows — above the original ≤ 50 ms target with Git
      Bash, so `PLUGINS.md` documents the `tools` filter as the mitigation
      (batching / a hook daemon remain the follow-up)
- [x] Human review before Phase 3

---

## Task 8: `HookSink` — session.start, prompt.submit, session.end

**Description:** Add `internal/plugin/hooksink.go` with `HookSink(inner agent.EventSink, hooks []HookDef, env HookEnv) agent.EventSink`, mapping `agent_start` → `session.start`, `agent_end` → `session.end` (with `stopReason`, `error`, counts, duration), and user-role `message_start` → `prompt.submit`. Wrap the per-run sink at each frontend's construction site: `internal/printmode/printmode.go`, `internal/tui/runner.go`, `internal/server/core/session.go`/`manager.go`. Every event is forwarded to `inner` unchanged; hook failures never break the stream.

**Acceptance criteria:**
- [x] Each event fires exactly once per occurrence (no double dispatch on TUI re-runs)
- [x] `session.end` fires for normal, error, and aborted runs with the right `stopReason`
- [x] Steering/follow-up prompts also produce `prompt.submit` (documented behavior)
- [x] A hook failure or timeout in a session event never aborts the run and never blocks the UI beyond `timeoutMs`
- [x] All events still reach the UI transcript unchanged and in order

**Verification:**
- [x] `go test ./internal/plugin/... ./internal/agent/... ./internal/printmode/...`
- [x] Manual: notification hook fires once on TUI session end

**Dependencies:** Tasks 1–3, 6
**Files likely touched:** `internal/plugin/hooksink.go`, `internal/printmode/printmode.go`, `internal/tui/runner.go`, `internal/server/core/session.go`, `internal/server/core/manager.go`
**Scope:** M

---

## Task 9: Hardening and observability

**Description:** Recursion guard end-to-end (`MYAGENT_HOOK_DEPTH`), startup summary/warnings for hooks, runtime failure reporting (`hook warning: ...` to stderr in print/serve; a dim status line in the TUI), and a documented trust note (hooks run with the user's full privileges, same as `bash`). Ensure `enabled:false` and `--no-plugins` short-circuit before any process spawn.

**Acceptance criteria:**
- [x] A hook that runs `myagent -p ...` does not re-enter hooks (test with the depth env var)
- [x] Startup prints `N hooks (...)` plus one warning per skipped hook
- [x] Runtime hook failures are visible in TUI (status line) and print/serve (stderr)
- [x] No process is spawned when plugins/hooks are disabled

**Verification:**
- [x] `go test ./internal/plugin/... ./internal/tui/...`
- [x] Manual: TUI with a failing hook shows a warning and the run continues

**Dependencies:** Tasks 4–8
**Files likely touched:** `internal/plugin/hook.go`, `internal/plugin/plugin.go`, `internal/tui/*.go`, `main.go`, `serve.go`
**Scope:** M

---

## Task 10: Documentation and example

**Description:** Add a `## Hooks` section to `PLUGINS.md` (event table, schema, protocol, ordering, security, debugging, limits) and a `plugins/hooks-example.json` with two working hooks: `protect-env` (`tool.before` deny) and `notify-done` (`session.end`). Update the `PLUGINS.md` "What you can make" table with a fourth row (Hook) and the FAQ ("why did my tool call get denied?").

**Acceptance criteria:**
- [x] `PLUGINS.md` documents all five events, all fields, exit-code/`onError` semantics, and the deny-ordering guarantee
- [x] Example file passes `myagent plugin validate`
- [x] Docs explicitly state: no async hooks, no per-profile hooks, no `ask` decision in v1

**Verification:**
- [x] `myagent plugin validate plugins/hooks-example.json`
- [x] Read-through: every documented behavior has a passing test or manual check

**Dependencies:** Tasks 4–9
**Files likely touched:** `PLUGINS.md`, `plugins/hooks-example.json`
**Scope:** S

---

## Task 11: Cross-frontend integration tests

**Description:** End-to-end tests (fake provider, no network) that drive each frontend with a real `plugins.json` in a temp `MYAGENT_DIR`: print mode (deny + args rewrite + after-rewrite), TUI runner (one dispatch per event, hooks survive `/profile` switch), and `serve` manager (per-session hooks). Assert on the JSON payloads the hooks received (written to a temp file by the helper process).

**Acceptance criteria:**
- [x] All three frontends covered with payload assertions (not just "hook ran")
- [x] Profile switch case covered
- [ ] Tests are hermetic: no network, no user config, temp dirs only, pass on Windows and Unix (verified on Windows only so far)

**Verification:**
- [x] `go test ./...`
- [x] `go test ./... -count=1` twice to catch ordering flakiness

**Dependencies:** Tasks 4–10
**Files likely touched:** `internal/plugin/integration_test.go`, `internal/printmode/*_test.go`, `internal/tui/*_test.go`, `internal/server/core/*_test.go`
**Scope:** M

---

## Checkpoint C (final)
- [x] All five events verified once-per-occurrence
- [x] `--no-plugins` / `enabled:false` verified to spawn nothing
- [x] `go build ./...`, `go vet ./...`, `go test ./...` green
- [x] Manual smoke: TUI, `-p`, `serve`
- [x] `PLUGINS.md` matches implemented behavior
- [x] Human sign-off
