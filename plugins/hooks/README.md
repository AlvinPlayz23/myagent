# Example hooks

Working hooks for the JSON hook system documented in [`../PLUGINS.md`](../PLUGINS.md#hooks-intercept-and-observe-the-agent).
Every script is Python 3 stdlib-only: it reads one JSON payload on stdin and
(except for observe-only scripts) prints one JSON answer on stdout.

| Script | Event | What it demonstrates |
| ------ | ----- | -------------------- |
| `protect_env.py` | `tool.before` | **Deny** with a reason; checks `rendered` as well as args; fails closed. |
| `block_dangerous.py` | `tool.before` | **Deny** shell commands by regex; narrow, readable rules. |
| `workspace_guard.py` | `tool.before` | Path policy using the payload's `cwd`. |
| `cap_read_lines.py` | `tool.before` | **Args rewrite** (`{"args": {...}}`); later hooks see the new args. |
| `autoformat.py` | `tool.after` | **Result rewrite** (`{"text": ...}`); runs a formatter, keeps the original result and appends a summary. |
| `event_log.py` | `session.*`, `prompt.submit` | **Observe-only**; appends payloads to a JSONL file. |
| `notify_done.py` | `session.end` | Observe-only; appends a summary to `MYAGENT_HOOK_NOTIFY_LOG` (default `~/.myagent/notifications.log`). |
| `selftest.py` | — | Feeds sample payloads to all scripts and checks their answers. |

## Install

```bash
mkdir -p ~/.myagent/hooks
cp plugins/hooks/*.py ~/.myagent/hooks/

# merge the "hooks" array from plugins/hooks-all.json into one of:
#   ~/.myagent/plugins.json      (global)
#   ./.myagent/plugins.json      (project-local, wins on name collision)

myagent plugin validate
myagent plugin list
myagent plugin hook-test protect-env --tool read
```

The config snippets use `$HOME` (sh-style). That works with the default shell
on Unix and with the Git Bash fallback on Windows. If you force
`MYAGENT_SHELL=cmd.exe`, replace `$HOME/.myagent/hooks` with
`%USERPROFILE%\.myagent\hooks` in the hook commands.

## Test them locally

```bash
python plugins/hooks/selftest.py
```

No build, no agent run, no network. Each case asserts the exact decision a
hook should return for a sample payload.

## Writing your own

1. Read `json.load(sys.stdin)`. It always has `event`, `hook`, `cwd`,
   `sessionId`, `profile` and `agent` (`"main"` or `"subagent"`). `tool.*`
   events also have `tool`, `toolCallId`, `args`, and `rendered` for plugin
   shell tools. Subagent runs add `taskId` and `parentSessionId`.
2. Print one JSON object as the **last** line of stdout (earlier lines may be
   logs). For observe-only events print nothing at all. Successful stderr is
   discarded, so use a log file, webhook, or desktop notification for output
   you want to keep (see `notify_done.py`).
3. For `tool.before`: `{"decision":"deny","reason":"..."}` blocks;
   `{"args":{...}}` replaces all tool args, while `{"argsPatch":{...}}`
   shallow-merges (a `null` value deletes a key). Rewrites are cumulative:
   each later hook sees the args the earlier hooks produced, so prefer
   `argsPatch` for one-field changes. A rewritten args object is checked
   against the tool's schema before it runs.
4. For `tool.after`: `{"text":"..."}` replaces the result the model sees;
   `{"isError":true}` turns a success into an error. These also chain: the next
   hook receives the rewritten text and `isError` value.
5. Exit `0`. A non-zero exit is a denial for `tool.before` and a warning on
   every other event, so scripts should handle errors themselves and decide
   deliberately whether to fail open or closed, then configure `"onError"` to
   match.

## Things worth knowing

- Hooks wrap **outside** profile `bashDeny`: an args rewrite is still checked
  against the deny list before execution.
- A `tools` filter costs nothing for other tools. Use it — each matching hook
  is a shell spawn (~31 ms with `cmd.exe`, ~83 ms with Git Bash).
- `MYAGENT_HOOK_DEPTH` is set inside hook processes. A `myagent` you start from
  a hook will not re-enter hooks.
- `session.*` hooks fire for subagent runs too. Their payloads carry
  `agent: "subagent"`, `taskId` and `parentSessionId`, so you can tell a child
  prompt from a user prompt.
- Set `MYAGENT_HOOK_AUDIT=path` to log every invocation as JSONL (event, hook,
  tool, duration, exit code, decision). Arguments are not logged.
