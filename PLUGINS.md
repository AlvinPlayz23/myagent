# myagent Plugins Guide

No Go, no compiling. You edit one JSON file (`plugins.json`) plus scripts you already have (Python, shell, `gh`, etc.), and `myagent` turns each entry into something usable at startup: a new tool for the model, a new slash command for you, or a named mode (profile).

Works the same in the TUI, `myagent -p "..."`, and `myagent serve`.

> `SKILL.md` skills are a separate system and aren't covered here.

## What you can make

| Kind | What it is | Example |
| ---- | ---------- | ------- |
| **Tool** | A new tool the model can call, backed by a shell command | `joke` → runs `python scripts/joke.py --topic ...` |
| **Command** | A new TUI slash command, either `prompt` (ask the model) or `run` (run locally) | `/poem` → asks for a poem, `/log` → runs `git log` |
| **Profile** | A named mode: tool allowlist + extra instructions + optional `effort`/`model` override | `plan` → read-only planning mode |
| **Hook** | A shell command that fires on an agent event and can allow / deny / modify it | `protect-env` → blocks reads of `.env` |

Minimal file — this gives you all three:

```json
{
  "enabled": true,
  "tools": [
    {
      "name": "joke",
      "description": "Tell a joke about a topic",
      "parameters": {
        "type": "object",
        "properties": { "topic": { "type": "string" } },
        "required": ["topic"]
      },
      "command": "python C:/scripts/joke.py --topic {{.topic}}"
    }
  ],
  "commands": [
    { "name": "/poem", "description": "Write a poem about <args>", "prompt": "Write a short poem about {{$args}}." },
    { "name": "/log", "description": "Show recent git log", "run": "git log --oneline -10" }
  ],
  "profiles": [
    {
      "name": "plan",
      "description": "Read-only planning mode",
      "tools": ["read", "bash"],
      "bashDeny": ["rm\\s+-rf", "git\\s+push"],
      "instructions": "You are in PLAN MODE. Explore and propose a plan. Do NOT edit/write files.",
      "effort": "medium"
    }
  ]
}
```

Result: the model gains a `joke` tool, the TUI gains `/poem` and `/log` (in the picker and `/help`), and `/profile plan` (or `/plan`) enters planning mode.

## 5-minute quickstart

1. Create your global file (pick one):

   ```bash
   # Windows (PowerShell)
   notepad $HOME\.myagent\plugins.json

   # macOS / Linux
   ${EDITOR:-nano} ~/.myagent/plugins.json
   ```

   Or project-local (this repo only):

   ```bash
   mkdir -p .myagent
   # copy the combined example:
   cp plugins/plugins.json .myagent/plugins.json
   ```

   See `plugins/` in this repo for ready-to-copy files: `plugins.json` (both examples combined), `plan-mode.json` (just the profile), `test.json` (just a `/test` command).

2. Paste the minimal file above (or one of the examples).

3. Verify it:

   ```bash
   myagent plugin validate ~/.myagent/plugins.json
   myagent plugin list
   ```

4. Start `myagent`. You should see something like:

   ```text
   Loaded plugins: 1 tool (joke), 2 commands (/poem, /log), 1 profile (plan)
   ```

   If something was skipped, you'll also see `warning: ...` lines — valid entries still load. Fix and re-validate.

## Where `plugins.json` lives

| File | Purpose |
| ---- | ------- |
| `~/.myagent/plugins.json` | Global — applies everywhere. `~/.myagent` is the same folder as `config.json`. |
| `./.myagent/plugins.json` | Project-local — optional, applies in that folder. Wins on name collision. |

Rules:

- Missing file = fine, not an error. Empty file or `{}` = no plugins.
- Unknown top-level fields are ignored (so old files keep working).
- **Duplicates within one file:** first entry wins, rest are skipped with a warning.
- **Same `name` in both files:** the project entry wins, with a warning.
- **Invalid entries never crash startup** — they're skipped with a warning, the rest still load.

### Turning plugins off

Any of these disables everything:

- `"enabled": false` at the top of *either* file (kill-switch — the project file can't re-enable a global `false`, and vice versa).
- `myagent --no-plugins` (TUI, `-p`, and `serve` all accept it).
- `myagent --no-project-hooks` (TUI, `-p`, and `serve`): project tools, commands and profiles still load, but hooks declared in `./.myagent/plugins.json` are ignored. Use it when opening a checkout you don't trust; `myagent plugin list` marks project hooks with `[project]`.

## Tools: give the model new abilities

A tool is a shell command template. The model fills in the arguments, `myagent` renders the command, runs it, and returns stdout/stderr to the model.

```json
{
  "name": "joke",
  "description": "Tell a joke about a topic",
  "parameters": {
    "type": "object",
    "properties": { "topic": { "type": "string" } },
    "required": ["topic"]
  },
  "command": "python C:/scripts/joke.py --topic {{.topic}}",
  "timeoutMs": 15000
}
```

| Field | Required | Rules |
| ----- | -------- | ----- |
| `name` | yes | Lowercase letters, digits, `-`. Must start with a letter/digit, max 32 chars. Can't be `read`, `write`, `edit`, `bash`, or `websearch`. |
| `description` | yes | Plain text. Shown to the model and in help. |
| `parameters` | yes | JSON Schema object, `type: "object"`. Stick to `string` / `number` / `boolean` properties for now. |
| `command` | yes | Shell string. Use `{{.argName}}` for args (see below). Non-empty. |
| `timeoutMs` | no | Kill after N ms. Default `30000`, clamped to `1000`–`120000`. |

Tips:

- **Don't quote arguments yourself.** `{{.topic}}` is shell-quoted for you (Windows `cmd.exe` vs Unix `sh` handled automatically). Just write `--topic {{.topic}}`. `{{.cwd}}` and `{{.sessionId}}` are quoted the same way — never wrap placeholders in extra quotes.
- **Copy-paste debuggable.** Args go only through `{{...}}` substitution (stdin isn't used), so you can copy the rendered command from logs and run it yourself.
- **Shell:** same as the `bash` tool — `MYAGENT_SHELL` if set, else Git Bash → `cmd.exe` on Windows, `/bin/sh` elsewhere.
- **Timeouts / cancel:** a timeout kills the process; `Esc` (TUI) cancels it. Non-zero exit, timeout, or cancel shows up to the model as a failed tool call.
- **Big output:** capped at ~50KB / 2000 lines (same as `bash`). The full output is saved to a temp file when truncated — check the tool details for the path.

## Commands: your own slash commands

Pick **exactly one** of `prompt` or `run`:

```json
{ "name": "/poem", "description": "Write a poem about <args>", "prompt": "Write a short poem about {{$args}}. Cwd is {{.cwd}}." },
{ "name": "/log", "description": "Show recent git log", "run": "git log --oneline -10" }
```

| Field | Required | Rules |
| ----- | -------- | ----- |
| `name` | yes | Must start with `/`, then the same charset as tools, max 32 chars *including* the `/` (e.g. `/poem`, `/log`). Can't collide with built-ins: `/help`, `/models`, `/effort`, `/providers`, `/customize`, `/compact`, `/clear`, `/new`, `/resume`, `/rename`, `/export`, `/init`, `/thinking`. |
| `description` | yes | Shown in `/help` and the command picker. |
| `prompt` | either | Sent to the model as a normal user message. Can use all tools, including your plugin tools. |
| `run` | either | Run locally, stdout shown as a local transcript block (never sent to the model). Non-zero exit shows as a red/error block. |
| `timeoutMs` | no | Same default/clamp as tools. |

- `prompt` behaves like typing the rendered text yourself (same path as `/init`).
- `run` behaves like a quick local shortcut — good for `git log`, `git status`, test runners, etc.

## Template variables

| Variable | In tools | In commands | Meaning |
| -------- | -------- | ----------- | ------- |
| `{{.argName}}` | ✅ | — | Value of that tool argument, e.g. `{{.topic}}`. Must be a declared `parameters.properties` key (plus `cwd` / `sessionId`, see below). Auto-quoted. |
| `{{$args}}` | — | ✅ | Raw text after the slash command. `/poem the sea` → `the sea`. |
| `{{.cwd}}` | ✅ | ✅ | Session working directory. |
| `{{.sessionId}}` | ✅ | — | Session id, useful for logging. |

Referencing anything else (e.g. `{{.missing}}` that isn't a declared parameter) fails validation and that tool/command is skipped with a warning.

## Profiles: named modes (e.g. `plan`)

A profile filters which tools the model sees, appends extra instructions to the system prompt, and can override `effort` (`provider`/`model` are currently ignored with a warning). The classic example is a read-only planning mode:

```json
{
  "name": "plan",
  "description": "Read-only planning mode",
  "tools": ["read", "bash"],
  "bashDeny": ["rm\\s+-rf", "git\\s+push"],
  "instructions": "You are in PLAN MODE. Explore and propose a plan. Do NOT edit/write files. End with a step list.",
  "effort": "medium"
}
```

| Field | Required | Rules |
| ----- | -------- | ----- |
| `name` | yes | Same charset/length as tools. `plan` is just a convention, not special — but naming one `plan` enables the `/plan` shortcut below. |
| `description` | yes | Shown in the `/profile` picker. |
| `tools` | no | Allowlist of built-ins (`read`, `write`, `edit`, `bash`, and `websearch` when enabled) plus your plugin tool names. Omitted = all tools. Unknown names are skipped with a warning; the profile is kept. |
| `bashDeny` | no | Up to 20 regexes, each ≤ 200 chars, must compile. Checked against `bash` and plugin-tool commands *before* exec — a match blocks with an error, without running anything. |
| `instructions` | no | Appended to the system prompt under a `Mode instructions:` heading. Max 4000 chars. |
| `provider` | no | Currently ignored (warning at startup); profile keeps tools/instructions/effort. |
| `model` | no | Currently ignored (warning at startup); profile keeps tools/instructions/effort. |
| `effort` | no | One of `minimal`, `low`, `medium`, `high`, `xhigh`, `max`. Empty = provider default. Anything else → profile skipped. |

How enforcement works: excluded tools are *removed* — if the model tries one, it gets `Tool not found`. `bashDeny` is a pre-exec regex block on the rendered command.

### Using profiles

TUI:

- `/profile plan` — toggle: activate, or leave if `plan` is already active. `/profile reset` — leave explicitly. Bare `/profile` — list profiles (shows the active one).
- If you have a profile literally named `plan`, you also get `/plan` (toggle), `/plan on` (activate), `/plan off` (leave).
- The kit composer label shows the active profile, e.g. `plan  local/gpt-6-luna`; the legacy footer shows `model • effort • profile:plan`.
- Switching is per-session. `/new` and `/resume` reset to no profile unless you pinned one at startup. You can't switch mid-run — cancel first.
- Unknown name → error listing what's available, no crash.

CLI / server:

```bash
myagent -p "summarise this repo" --profile plan
myagent serve --profile plan
```

Unknown `--profile` fails fast at startup with `unknown profile "x" (available: ...)`. In the TUI the same mistake shows as a status message and continues with no profile.

The active profile is in-memory (+ the `--profile` flag). It isn't written into the session file.

## Hooks: intercept and observe the agent

Tools and commands are *additive*: they add things. Hooks are the opposite — they
run at lifecycle points and can **block** or **rewrite** what the agent is about
to do. A hook is a shell command: it receives one JSON object on stdin and may
print one JSON object on stdout.

```json
{
  "hooks": [
    {
      "name": "protect-env",
      "event": "tool.before",
      "tools": ["read", "bash"],
      "command": "python ~/.myagent/hooks/protect_env.py",
      "timeoutMs": 3000,
      "onError": "deny"
    },
    {
      "name": "notify-done",
      "event": "session.end",
      "command": "~/.myagent/hooks/notify.sh"
    }
  ]
}
```

### Events

| Event | Fires | Can change anything? |
| ----- | ----- | -------------------- |
| `tool.before` | before a tool executes, after args are decoded | **Yes** — deny the call or replace its args |
| `tool.after` | after a tool returns (success or error) | **Yes** — replace the result text, force an error |
| `session.start` | an agent run begins | No — observe only |
| `prompt.submit` | a user-role message is about to be sent | No — observe only |
| `session.end` | an agent run finishes | No — observe only |

### Fields

| Field | Required | Rules |
| ----- | -------- | ----- |
| `name` | yes | `^[a-z0-9][a-z0-9-]*$`, max 32 chars, unique per file |
| `event` | yes | one of the five events above |
| `command` | yes | Shell string. **Not** a template — the payload arrives on stdin |
| `tools` | no | `tool.*` events only: exact tool names or `"*"`. Omitted = all tools |
| `timeoutMs` | no | Default `5000`, clamped to `100`–`30000` |
| `onError` | no | `"allow"` (default) or `"deny"` — what a timeout, crash or unparsable stdout means |
| `description` | no | Shown by `myagent plugin list` |
| `enabled` | no | Default `true` |

### Protocol

stdin is one JSON object, then EOF. It always contains `event`, `hook`, `cwd`,
`sessionId`, `profile` and `agent` (`"main"` or `"subagent"`), plus:

- `tool.before` / `tool.after`: `tool`, `toolCallId`, `args`, and `rendered`
  (the shell command a plugin tool will actually run). `tool.after` adds
  `result` / `error`, `isError` and `durationMs`.
- `session.start`: `model`, `provider`.
- `prompt.submit`: `text`, `source`.
- `session.end`: `stopReason`, `error`, `toolCalls`, `durationMs`.

Subagent runs share the parent's dispatcher, so they additionally carry
`taskId` (the `sub_...` id) and `parentSessionId`. A `prompt.submit` with
`agent: "subagent"` is the child's prompt, not a user message.

stdout may be empty (allow) or one JSON object. Only the **last non-empty
line** is parsed, so a hook may log freely before printing its answer.

| stdout | `tool.before` | `tool.after` |
| ------ | ------------- | ------------ |
| *(empty)* or `{}` | allow | keep result |
| `{"decision":"deny","reason":"..."}` | block; reason goes to the model | — |
| `{"args":{...}}` | replace the tool arguments | — |
| `{"argsPatch":{...}}` | shallow-merge into the arguments; `null` deletes a key | — |
| `{"text":"..."}` | — | replace the result text (or the error text) |
| `{"isError":true}` | — | treat a success as an error |

Exit codes: `0` = normal. **Non-zero means deny** for `tool.before` (the
reason is the hook's stderr, or stdout when stderr is empty). On every other
event a non-zero exit is a hook failure: it is reported as a warning with the
exit code and stderr, and the event proceeds (fail-open). Use
`"onError": "deny"` on a `tool.before` hook to block when the hook itself
cannot run.

Environment given to each hook: `MYAGENT_SESSION_ID`, `MYAGENT_CWD`,
`MYAGENT_PROFILE`, `MYAGENT_HOOK_EVENT`, `MYAGENT_HOOK_NAME`, and
`MYAGENT_HOOK_DEPTH`. The last one is a recursion guard: a `myagent` started
from inside a hook sees it and skips its own hooks.

### Ordering and safety

- Hooks run in file order (global first, then project) and the chain **stops at
  the first deny**; later hooks do not run and a `tool.before` deny prevents the
  tool from executing.
- Rewrites are **cumulative**. Each `tool.before` hook receives
  `payload["args"]` after all earlier hooks' rewrites, and each `tool.after`
  hook receives the `result.content` / `isError` produced by the earlier hooks.
  The `Outcome` returned to the caller holds the final values.
- `{"args":{...}}` replaces the whole args object. To change one field without
  copying the rest, use `{"argsPatch":{...}}`: it shallow-merges into the
  current args, and a `null` value deletes that key. If a response contains
  both, `args` is applied first, then `argsPatch`.
- A `tool.after` text rewrite replaces the result content with a single text
  block and preserves the result's `details` / `terminate`. An `isError`
  rewrite is visible to later hooks and decides whether the call ends as an
  error.
- A rewritten `args` object is validated against the tool's `parameters`
  (required names and primitive property types); a clearly malformed rewrite
  fails the tool call with the hook's name instead of reaching the tool.
- `session.*` and `prompt.submit` payloads are observe-only: chaining state is
  never injected into them.
- One chain is capped at 10 seconds total, even if several hooks each have a
  large `timeoutMs`: remaining hooks are skipped with a warning. A single hook
  slower than 250 ms is reported as a slow invocation.
- Repeated identical warnings are collapsed (and the retained list is bounded),
so one broken hook cannot crowd out every other message.
- Tool hooks wrap *outside* a profile's `bashDeny`, so a hook that rewrites
`command` can never smuggle a denied command past the deny list.
- Hook failures never abort a run. Use `"onError": "deny"` on security hooks if
a broken hook should block instead of allow.
- `--no-plugins` and `"enabled": false` disable hooks too, and no hook process is
spawned at all. `--no-project-hooks` disables only project-local hooks.

### Debugging

```bash
myagent plugin list                        # hooks, event, tool filter, [global]/[project]
myagent plugin validate                    # one warning per bad hook
myagent plugin hook-test protect-env --tool read
myagent plugin hook-test tool.before --tool bash --args '{"command":"rm -rf /"}'
myagent plugin hook-test tool.after --result-file result.txt --repeat 5 --json
```

`hook-test` builds a sample payload, runs the matching hook(s) and prints the
parsed decision — no agent run needed. `--args` replaces the `args` object,
`--payload FILE` replays a captured payload, `--result-file` supplies the
`tool.after` result text, `--repeat N` reports total duration over N runs, and
`--json` prints a machine-readable result. If a hook is slow or broken at
runtime you get a `hook warning: ...` line (stderr in print/serve mode, the
status line in the TUI).

Set `MYAGENT_HOOK_AUDIT=/path/audit.jsonl` to append one JSONL record per hook
invocation (`event`, `hook`, `tool`, `durationMs`, `exitCode`, `decision`,
`error`). It is off by default and never logs arguments, which may contain file
contents or API keys.

Ready-to-copy examples live in `plugins/hooks/`: deny rules, an args rewrite, a
result rewrite, a JSONL event logger, a formatter hook, and a self-test. See
`plugins/hooks/README.md`; `plugins/hooks-all.json` wires all nine of them into
a single `hooks` array.

### Limits (v1)

Hooks are synchronous (no fire-and-forget), one process per invocation, and
declared globally or per project — not per profile. `tool.before` cannot ask for
interactive confirmation yet; it can only allow or deny. Subagent runs dispatch
session events too: their payloads carry `agent: "subagent"`, `taskId` and
`parentSessionId`, so a logger can tell a child prompt from a user prompt.

**Cost.** Each invocation is a shell spawn. Measured on Windows: ~31 ms with
`cmd.exe`, ~83 ms with Git Bash (the default when Git Bash is installed); Unix
shells were not measured. That is *per matching tool call*, so:

- prefer a `tools` filter over a hook that matches every tool;
- `session.*` hooks cost nothing per tool call;
- set `MYAGENT_SHELL` to `cmd.exe` if you run hook-heavy `tool.before` chains on
  Windows and your hooks are plain batch commands.

## Checking what's loaded

```bash
myagent plugin list              # merged global + project for the current dir
myagent plugin validate          # validate the merged files for the current dir
myagent plugin validate PATH     # validate one file
```

- `validate` prints `valid: Loaded plugins: ...` or lists `warning: ...` lines.
- Startup also prints the summary (`Loaded plugins: 1 tool (joke), 2 commands (/poem, /log), 1 profile (plan)`) plus one `warning:` per skipped entry.

## Validation cheat sheet

If your entry doesn't show up, check this first — it's almost always one of these:

- File isn't valid JSON.
- `name` has uppercase, underscores, spaces, or is over 32 chars (`/log` counts the `/`).
- Tool `name` is `read` / `write` / `edit` / `bash` / `websearch`; command `name` is a built-in like `/help`.
- Tool `parameters` is missing or `type` isn't `"object"`.
- `command` / `prompt` / `run` is empty, or both `prompt` and `run` are set (or neither).
- Template references something undeclared: tools allow declared params + `{{.cwd}}` + `{{.sessionId}}`; commands allow `{{$args}}` + `{{.cwd}}`.
- Profile `effort` typo (must be exactly `minimal`, `low`, `medium`, `high`, `xhigh`, `max`), bad regex in `bashDeny`, or `instructions` over 4000 chars.
- Hook `event` isn't one of `tool.before`, `tool.after`, `session.start`, `prompt.submit`, `session.end`; `onError` isn't `allow`/`deny`; `tools` is set on a session event; `command` is empty.
- `timeoutMs` outside `1000`–`120000` (tools/commands) or `100`–`30000` (hooks) is clamped, not rejected.

## Security: plugins run as you

Same privilege as the `bash` tool — full trust, no sandbox in v1:

- Only local files are read; nothing is downloaded.
- **Review `plugins.json` before installing**, especially project-local files someone else put in a repo. Project hooks run automatically on the first matching tool call; open an untrusted checkout with `--no-project-hooks` (or `--no-plugins`) and `plugin list` marks them `[project]`.
- Set `MYAGENT_HOOK_AUDIT=path` to log every hook invocation (name, event, tool, duration, exit code, decision). Arguments are deliberately not logged.
- Hooks run as you, with your environment, and see the full payload (which can include file contents and API keys in tool args). Treat a hook like any other script you run.
- The startup summary tells you what got loaded — if a profile or hook appeared you didn't expect, investigate before continuing.

## Full working file

Copy-paste starter (`~/.myagent/plugins.json` for global, `./.myagent/plugins.json` for project-local):

```json
{
  "enabled": true,
  "tools": [
    {
      "name": "joke",
      "description": "Tell a joke about a topic",
      "parameters": {
        "type": "object",
        "properties": { "topic": { "type": "string" } },
        "required": ["topic"]
      },
      "command": "python C:/scripts/joke.py --topic {{.topic}}",
      "timeoutMs": 15000
    }
  ],
  "commands": [
    { "name": "/poem", "description": "Write a poem about <args>", "prompt": "Write a short poem about {{$args}}." },
    { "name": "/log", "description": "Show recent git log", "run": "git log --oneline -10" }
  ],
  "profiles": [
    {
      "name": "plan",
      "description": "Read-only planning mode",
      "tools": ["read", "bash"],
      "bashDeny": ["rm\\s+-rf", "git\\s+push"],
      "instructions": "You are in PLAN MODE. Explore and propose a plan. Do NOT edit/write files.",
      "effort": "medium"
    }
  ]
}
```

More in `plugins/`: combined example, plan-mode-only, and `/test`-only variants.

## FAQ

**Command or tool?**
If *you* invoke it with `/...`, it's a command. If the *model* should invoke it during a run, it's a tool.

**`prompt` or `run`?**
`prompt` when the model needs to see it (draft, explain, rewrite). `run` when you just want local output without bothering the model (logs, status, quick scripts).

**Why is my entry skipped?**
Run `myagent plugin validate` — it tells you exactly which entry and why. Warnings also print at startup.

**Why does the model say "Tool not found"?**
A profile is active and that tool isn't in its `tools` allowlist, or a `bashDeny` pattern blocked the rendered command. Reset with `/profile reset` and retry.

**Why did my tool call get denied?**
A hook denied it. The tool error names the hook, and `myagent plugin list` shows
what is loaded. Test the hook directly with `myagent plugin hook-test <name>`.

**Project vs global — which wins?**
Project. Same `name` in `./.myagent/plugins.json` replaces the global one (with a warning). Use this to override a global tool per-repo.

**Do I need to restart after editing?**
Yes — files are read once at startup. (Hot-reload is future work.)

**Can I share plugins?**
Yes — send the JSON + scripts. The other person reviews them, drops the JSON into one of the two paths, and runs `plugin validate`. No marketplace in v1.
