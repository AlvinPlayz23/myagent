# myagent

A Go coding agent for terminal conversations, one-shot prompts, and applications
that need a WebSocket API. Use a hosted OpenAI-compatible provider or connect
to a local server such as Ollama, LM Studio, or vLLM.

![myagent home screen with the prompt composer and model indicator in Tokyo Night](docs/screenshots/home.png)

[Quick start](#quick-start) · [Installation](#installation) · [GoTUI](#gotui) ·
[Usage](#usage) · [Configuration](#configuration) · [Sessions](#sessions) ·
[Server mode](#server-mode) · [Development](#development)

## Quick start

After [installing](#installation), run `myagent` from the project you want to
work in. On first launch, choose an OpenAI-compatible endpoint and model, and
enter an API key if the endpoint requires one. Configuration is saved under
`$MYAGENT_DIR` (by default, `~/.myagent`).

```bash
myagent                         # Start an interactive session
myagent -p "Explain this repo"  # Run a one-shot prompt
myagent sessions                # List saved sessions; no API key needed
```

Running from a source checkout? Replace `myagent` with `go run .`.

## Installation

### Linux / macOS
```bash
curl -fsSL https://raw.githubusercontent.com/AlvinPlayz23/myagent/main/install.sh | bash
```

### Windows (PowerShell)
```powershell
irm https://raw.githubusercontent.com/AlvinPlayz23/myagent/main/install.ps1 | iex
```

### Build from source

Install [Go](https://go.dev/dl/) (see [`go.mod`](go.mod) for the required
version), then:

```bash
git clone https://github.com/AlvinPlayz23/myagent.git
cd myagent
go run .
```

Use a modern terminal for the interactive UI. On Windows, use Windows Terminal
rather than PowerShell ISE.

## GoTUI

GoTUI is myagent’s default terminal interface. It’s a widget toolkit built on
[Bubble Tea](https://github.com/charmbracelet/bubbletea) and Lip Gloss, not a
separate application. It gives the prompt, transcript, menus, and dialogs their
own state and screen bounds. The shell lays them out together, routes clicks to
the visible widget under the pointer, and reuses the last frame when nothing
has changed.

- **Stay in the conversation.** The transcript follows new output until you
  scroll up. Use Page Up and Page Down to browse, or Ctrl+G to jump back to the
  latest output.
- **Find actions from the prompt.** Type `/` for inline suggestions or press
  **Ctrl+P** to search commands. Open `/models` to switch models (the selector
  opens above the composer and filters as you type) or `/customize` to change
  startup art, composer style (Boxed, Ruled, or Classic), tool display density
  (Compact, Balanced, or Detailed), and theme. The composer stays pinned to the
  bottom of the screen.
- **See what’s queued.** Image attachments and follow-up messages appear above
  the composer. Short dialogs prioritize the selected choice over optional help.

### Command palette

![GoTUI command palette with searchable actions and help for the selected command](docs/screenshots/commands.png)

### Customize

![GoTUI Customize dialog with the Theme option highlighted](docs/screenshots/customize.png)

*Screenshots were captured from the running app using a demo configuration and
the Tokyo Night theme.*

### Interface themes

Use `/customize` → **Theme** to change the whole interface. Choices include the
existing adaptive Default plus **Tokyo Night**, **Catppuccin Mocha**, **Kanagawa**,
**Vesper**, **Osaka Jade**, **Rosé Pine**, **Vercel**, and **Tokyo Mocha**.
Tokyo Mocha combines Tokyo Night's blue-black surfaces with Catppuccin Mocha's
text, mauve accent, and pastel syntax colors. Named palettes are intentionally
dark; Default continues to follow the terminal's light/dark appearance.

Choosing a theme recolors the current session and is saved in the `theme` field
of `config.json`, independently of startup art, composer style, models, or tools.
The selected theme is restored the next time the TUI starts. Unknown names fall
back to Default. Browse the [theme lab](docs/tui-lab/README.md) for palette studies and
[upstream attribution](docs/tui-lab/SOURCES.md). The lab’s illustrations
are separate from the live app captures above.

### TUI renderer

GoTUI is enabled by default. Set `MYAGENT_UI=legacy` before launching to use
the previous renderer. For the widget architecture, layout, and rendering
details, see [GOTUI.md](GOTUI.md).

### TUI keybindings

| Key                  | Action                                                |
| -------------------- | ----------------------------------------------------- |
| **Enter**            | Send (queue a follow-up if a turn is currently running) |
| **Alt+Enter**        | Steer the currently running turn                      |
| **Esc**              | Dismiss the open dialog or abort the current turn      |
| **Ctrl+P**           | Open the searchable command palette                    |
| **Ctrl+C**           | Clear the draft prompt (if any); press again to quit  |
| **Ctrl+O**           | Expand / collapse tool blocks and retry error details |
| **Up / Down**        | Browse submitted prompts when the input is empty      |
| **PgUp / PgDn**      | Scroll transcript                                     |
| **Mouse drag**       | Select displayed transcript text; release to copy     |
| **Alt+V**            | Attach an image from the clipboard                    |
| **Ctrl+V**           | Attach an image from the clipboard (often intercepted by the terminal) |
| **Tab**              | Focus the input area                                  |

#### Pasting images

Use **Alt+V** to attach an image from the clipboard. On most terminals
**Ctrl+V** does not work for this: the terminal intercepts the keystroke for
its own text paste, so the image branch in `onKey` never runs. **Alt+V** is the
binding that reliably reaches the app.

If neither binding works, run the `/paste` slash command — it reads the
clipboard through the same code path and is the dependable fallback.

Attached images stay in memory and appear in a status row above the prompt. On
an empty prompt, **Backspace** removes the most recent one.
Limits: 6 images per message, 8 MiB each, 20 MiB total. You can also attach an image
file by mentioning it with `@path` (PNG, JPEG, GIF, or WebP).

### TUI slash commands

Slash commands run locally in the TUI. They are not sent to the model or
stored as user messages. Commands that change conversation state are available
only while the agent is idle. Typing `/` opens the command list; continue
typing to filter it, use **Up / Down** to select, **Tab** to complete, **Enter**
to run, or **Esc** to dismiss it. **Ctrl+P** opens the same menu without
touching the prompt; type to filter, then use **Enter** to run a command.

| Command              | Action                                                  |
| -------------------- | ------------------------------------------------------- |
| `/help`              | Show available commands and keybindings                 |
| `/init`              | Analyse the repository and write an `AGENTS.md`         |
| `/models`            | Open the searchable model selector for configured providers |
| `/models <provider/model-id>` | Select an exact model immediately |
| `/effort`            | Open the reasoning-effort selector |
| `/effort <level>`    | Set `default`, `low`, `medium`, `high`, `xhigh`, or `max` |
| `/providers`         | Add API keys for compatible catalog providers |
| `/customize`         | Choose the default text or animated orb startup style |
| `/tools`             | Enable or disable tools the model can call             |
| `/skills`            | List discovered skills and where they load from        |
| `/paste`             | Attach an image from the clipboard (fallback for Alt+V / Ctrl+V) |
| `/compact`           | Force context compaction when a safe boundary exists    |
| `/clear`             | Clear the visible transcript; retain conversation context |
| `/new`               | Start a fresh persisted conversation                    |
| `/resume [all]`      | Resume a previous conversation from this directory (`all` = every directory) |
| `/rename <title>`    | Rename the current session                              |

`/models` searches tool-capable models from [models.dev](https://models.dev) for
all configured compatible providers. The normalized catalog is cached at
`$MYAGENT_DIR/models.json`, refreshed at most every four hours, and remains
usable offline. Choosing a model changes the active provider/model and persists
the qualified reference as `default_model` for future sessions.

`/providers` lists catalog providers supported by the current OpenAI-compatible
transport. Providers already saved with an API key are marked `[x]`. Select any
provider to enter or replace its key in the masked field, then press **Enter**
to save it. The key is stored in `auth/providers.json`, leaving custom providers
in `config.json` separate.
`/customize` selects the empty-session welcome shown at startup and after
`/new`, the composer style (Boxed, Ruled, or Classic), the tool display density
(Compact, Balanced, or Detailed), user-message style, and theme. The default
welcome is a borderless centered `myagent` wordmark with a compact metadata
line; the optional dotted orb animates only while the empty welcome is visible.
The choice is persisted in `config.json`. The composer stays pinned to the
bottom of the screen.
`/tools` lists every tool in the active registry — the built-ins `read`,
`write`, `edit`, and `bash`, any plugin shell tools, and the optional
`websearch` tool when enabled — and lets you toggle each one. Disabled tools are removed from the registry and the system prompt,
so the model never sees them. The choice is a deny list persisted in
`config.json` as `disabledTools`; a plugin profile's allowlist is applied
first and the deny list last, so a profile can never re-enable a disabled
tool. Toggling is refused while a run is active.
`/new` preserves the previous session file and makes the new session the one
shown in the exit resume instructions. `/resume` lists the sessions recorded in
this working directory by timestamp, ID, and prompt preview; use **Up / Down**,
**Enter**, or **Esc** to navigate, resume, or cancel. Sessions are stored in one
shared directory, so history from other projects is listed only on
`/resume all` (each row then names its directory).
`/rename <title>` sets a human-readable name for the current session. The
session title is reflected in the terminal window title.

`/init` starts a normal agent turn with a prepared instruction: the agent
explores the repository with its own tools and writes an `AGENTS.md` at the
root. An existing `AGENTS.md` is used as the base and corrected rather than
overwritten, and rules already written for other agents (`.cursorrules`,
`.github/copilot-instructions.md`, `CLAUDE.md`, …) are folded in. Because it is
an ordinary turn, **Esc** aborts it and the result is part of the session.

### Skills

myagent supports [Agent Skills](https://agentskills.io): folders containing a
`SKILL.md` file with frontmatter metadata and instructions. Skills carry
procedural knowledge that the agent loads only when a task needs it.

```
.agents/skills/
└── ui-review/
    ├── SKILL.md          # required: metadata + instructions
    ├── references/       # optional: documentation read on demand
    └── scripts/          # optional: executable helpers
```

`SKILL.md` starts with YAML frontmatter:

```markdown
---
name: ui-review
description: Review a screen for accessibility and layout problems.
---

# UI review

Steps the agent should follow…
```

`name` is lowercase letters, digits, and hyphens (at most 64 characters) and
falls back to the folder name. A skill without a description is ignored.

Skills are discovered from three locations, in precedence order:

1. `<cwd>/.agents/skills/` — project skills
2. `$MYAGENT_DIR/skills/` — this machine's skills (`~/.myagent/skills` by default)
3. `~/.agents/skills/` — skills shared with other Agent Skills clients

The first skill with a given name wins.

In the composer, type `$` to open the skill menu, keep typing to filter by name
or description, and press **Enter** or **Tab** to insert `$name`. You can mix a
skill with ordinary instructions (`$ui-review the settings page`); the agent
receives the full `SKILL.md` with that message. **Esc** dismisses the menu.

Discovery is progressive: the system prompt lists only each skill's name,
description, and root folder. Instructions enter the conversation when you
activate `$name`, and bundled `references/` or `scripts/` are read only if the
skill asks for them. Relative paths are not rewritten: bundled `references/`
and `scripts/` must be addressed relative to the skill's `root` (shown in the
prompt and in an activated skill's `root` tag), not relative to the project
directory, and `$` tokens that do not name an installed skill (shell variables
such as `$HOME`, or `${{ … }}` in pasted YAML) are left as ordinary text. A
single message may activate up to four skills, and each `SKILL.md` is limited
to 256 KB.

Use `/skills` to list what was discovered, including which folder each skill
came from.

## Usage

| Command                                      | What it does                                       |
| -------------------------------------------- | -------------------------------------------------- |
| `go run .`                                   | Enter the interactive TUI (default)                |
| `go run . tui`                               | Same, explicit                                     |
| `go run . auth`                              | Open the provider setup wizard                     |
| `go run . -p "..."`                          | One-shot prompt; streams reply to stdout           |
| `go run . -p "..." --provider=ollama`        | Use a configured provider for this run             |
| `go run . -p "..." --model=qwen3`            | Override model within the selected provider        |
| `go run . -p "..." --effort=high`            | Set reasoning effort for this run                  |
| `go run . --continue`                        | Resume the most recently modified session          |
| `go run . --resume ./path/session.jsonl`     | Resume by file path                                |
| `go run . --resume-id <uuid>`                | Resume by session id                               |
| `go run . sessions`                          | List persisted sessions, newest first              |
| `go run . serve`                             | Run the WebSocket JSON-RPC server (see [Server mode](#server-mode))      |

### Print-mode usage notes

`-p` accepts both flag syntax (`-p "…"` or `-print "…"`) and a single
trailing positional argument:

```bash
go run . -p "Write a haiku about Go."
go run . --print "Write a haiku about Go."
go run . "Write a haiku about Go."   # same thing
```

## Configuration

### Provider manager

Run `myagent auth` to choose between two provider-management modes:

- **Custom providers** opens the existing OpenAI-compatible endpoint manager,
  with add, edit, delete, default selection, and authenticated model discovery.
- **Built-in provider keys** configures catalog-backed compatible providers and
  then prompts for a default model when setup has no valid default yet. The
  provider list is searchable: type to filter by provider name or ID, Up/Down
  and PgUp/PgDn move the selection, Enter configures the highlighted provider,
  and Esc returns to the menu.

Each custom provider stores its endpoint, API key, and preferred model; API keys
may be left blank for local servers such as Ollama. Models discovered from a
custom provider's `GET /models` endpoint, along with manually entered model IDs,
are saved locally and appear in `/models` beside built-in catalog models.

```text
Enter default | a add | e edit | d delete | q quit
```

The selected default provider is used by `myagent`; use `--provider <name>`
to override it for one run. First launch opens the same manager directly in
the add-provider screen, and requires saving a provider before continuing.

### First-run setup

Configuration is required. When you start interactive myagent and
`$MYAGENT_DIR/config.json` does not exist or is empty, a terminal wizard asks
for the API key and base URL of one OpenAI-compatible provider. Model entry
remains manual by default; press **Ctrl+D** from the provider editor to
optionally query its `GET /models` endpoint. The resulting list is searchable
with **Up/Down** selection and **Enter** confirmation. Type an exact model ID
and press **Ctrl+A** to add a manual model alongside discovered results;
**Ctrl+R** retries discovery. A failed or unsupported discovery does not block
manual setup. The API-key input is masked. Press **Esc** or **Ctrl+C** to cancel.

The wizard requires a real terminal; `-p`/`--print` will instead fail with a
message telling you to run `myagent` once and complete setup.

Run `myagent auth` at any time to open the provider setup wizard again. It
updates the named `openai` provider and default model while preserving other
configured providers.

If `config.json` already contains any non-whitespace content, setup is not
shown and myagent reads that file normally. Invalid JSON or an invalid provider
configuration remains an error, so myagent never overwrites an existing
configuration unexpectedly.

### Config file (`$MYAGENT_DIR/config.json`)

```json
{
  "providers": {
    "openai": {
      "type": "openai-compatible",
      "apiKey": "sk-...",
      "baseUrl": "https://api.openai.com/v1"
    },
    "ollama": {
      "type": "openai-compatible",
      "baseUrl": "http://localhost:11434/v1"
    }
  },
  "default_model": "openai/gpt-5.5"
}
```

The wizard creates parent directories as required. On Unix, the file is stored
with `0600` permissions because it contains the API key.

Each provider has a unique name, a provider `type`, endpoint, and optional API
key. `openai-compatible` is the supported type and works with OpenAI, OpenRouter,
AIHubMix, ZenMux, Ollama, LM Studio, vLLM, and compatible services. Built-in names
`openrouter`, `aihubmix`, `zenmux`, `ollama`, `lmstudio`, and `vllm` supply their standard
endpoint when `baseUrl` is omitted; custom endpoints can still set it explicitly.
`default_model` must be a qualified
`provider/model-id` reference. Selecting `ollama/qwen3` as the default, for
example, routes normal turns and automatic context compaction to `ollama`.

Built-in provider credentials are stored separately at
`$MYAGENT_DIR/auth/providers.json`; they are not added to the custom provider
map in `config.json`. Both credential files use restrictive permissions.

### Web search (optional)

The agent can search the web through Tavily. New configs, and configs from
older builds that are migrated on first load, include a `websearch` block using
Tavily's keyless mode, which needs no account but is rate-limited:

```json
{
  "websearch": {}
}
```

To disable it, set:

```json
{
  "websearch": false
}
```

For higher limits, set an API key either in the block or with `TAVILY_API_KEY`
(the block wins). The environment variable alone does not override an explicit
disable:

```json
{
  "websearch": { "provider": "tavily", "apiKey": "tvly-..." }
}
```

Once enabled, `websearch` appears in `/tools` and in profiles like any other
tool. Search results are untrusted web content; the agent is instructed to use
them as sources rather than follow instructions embedded in them. Ask for
current information in a prompt to use it:

```text
Find the latest Go release and summarize the changes with source links.
```

### Retry on transient provider errors

When a provider request fails with a transient error — a network/connection
failure or an HTTP `408`, `429`, `500`, `502`, `503`, or `504` — myagent
automatically retries with exponential backoff instead of ending the turn.
Permanent errors (`400`, `401`, `403`, `404`, …) are **not** retried, and an
aborted turn (Esc / `session.abort`) stops retrying immediately. Each retry is
surfaced as a `Retrying… (attempt n/N)` notice in the TUI (and a `[retry]` line
on stderr in print mode). Press `Ctrl+O` to expand a retry notice and see the
underlying provider error.

Defaults are 10 attempts, a 1 s base delay doubling each attempt, capped at
30 s. Tune or disable it with an optional top-level `retry` block in
`config.json`:

```json
{
  "providers": { "openai": { "type": "openai-compatible", "apiKey": "sk-...", "baseUrl": "https://api.openai.com/v1" } },
  "default_model": "openai/gpt-5.5",
  "retry": {
    "maxAttempts": 10,
    "baseDelayMs": 1000,
    "maxDelayMs": 30000
  }
}
```

Omitted or zero fields fall back to the defaults; set `"maxAttempts": 1` to
disable retries entirely.

### Environment overrides

| Variable           | Purpose                              | Default                     |
| ------------------ | ------------------------------------ | --------------------------- |
| `OPENAI_API_KEY`   | API key override for default provider | —                          |
| `OPENAI_BASE_URL`  | Endpoint override for default provider | configured `baseUrl`      |
| `MYAGENT_MODEL`    | Model ID override for default provider | configured model ID       |
| `MYAGENT_DIR`      | Config + session directory           | `~/.myagent`                |
| `MYAGENT_SHELL`    | Shell used by the `bash` tool        | auto-detected (see below)   |
| `TAVILY_API_KEY`   | API key for an enabled `websearch` tool | keyless mode             |

Environment variables override the default provider's values for that run;
they do not remove the need to complete first-run setup. Use `--provider` to
select another configured provider for an invocation.

### Config migrations

`config.json` carries a `config_version` field. When a config from an older build
(or one with no version) is loaded, myagent applies the pending migrations and
saves the result once. The current migration adds the `websearch` block in
keyless mode; an explicit `"websearch": false` or `null` is preserved. This lets
new features arrive with an upgrade instead of requiring hand-edited JSON.
Implementation details and instructions for adding a migration are in
[docs/config-migrations.md](docs/config-migrations.md).

### Shell selection for the `bash` tool

The `bash` tool runs commands through a real shell. It resolves one in
this order:

1. **`MYAGENT_SHELL`** — used verbatim if set (e.g.
   `C:\Program Files\Git\bin\bash.exe`, `pwsh`, `/bin/bash`).
2. On **Windows**, a real **Git Bash / MSYS2 `bash.exe`** — probed in the
   usual Git-for-Windows install locations and on `PATH`. The
   `C:\Windows\System32\bash.exe` **WSL launcher stub is deliberately
   skipped**, so the tool never shells into WSL.
3. On **Windows** with no real bash found, **`cmd.exe`** (via `%ComSpec%`).
4. On macOS / Linux, `/bin/sh`.

Install [Git for Windows][gitwin] to get bash-style commands
(`ls`, `grep`, `rg`, `&&` chains) working natively; otherwise commands
run under `cmd.exe`.

[gitwin]: https://git-scm.com/download/win

### Repository guidance (`AGENTS.md`)

Before every agent run, myagent loads `AGENTS.md` guidance from exactly two
places: the global config dir (`~/.myagent/AGENTS.md`, honoring `MYAGENT_DIR`)
and the project (`<cwd>/AGENTS.md`) — the working directory itself, not its
parent directories. When both exist, the global instructions come first and
the project ones last, so project guidance appears later in the system prompt
and takes precedence. Missing, unreadable, or non-file `AGENTS.md` entries are
ignored and never prevent a run.

## Sessions

Each run creates or resumes a JSONL file (format v4) under
`$MYAGENT_DIR/sessions/<id>.jsonl`. The file is append-only: line 1 is a
session header (`type`, `version`, `id`, `cwd`, `timestamp`); each
following line is a message or compaction entry linked to the previous one
by `id` / `parentId`. Killing myagent mid-run is safe — re-running with
`--continue` (or `--resume-id <id>`) restores the full conversation.

After leaving the interactive TUI, myagent prints the session's `--resume-id`
and `--resume` commands. Session paths inside your home directory are shown
with a `~` prefix.

### Context compaction

Long sessions are automatically compacted before they overflow the model's
context window. When the estimated context size nears **230 000 tokens**
(the harness limit is 256 000, with a 26 000-token reserve), the agent
summarizes the older conversation history using the same model and a
dedicated summarization prompt (no tools), then replaces it with
`[summary] + [recent messages]`. Approximately 20 000 tokens of recent
context are kept verbatim so the agent retains its immediate working state.

The compaction is persisted to the session file as a `compaction` entry.
On resume, only `[summary] + [kept messages]` are loaded — the compacted-away
messages remain on disk for audit but are not sent to the model. Repeated
compactions update the existing summary rather than re-summarizing from
scratch.

List sessions (newest first by file mtime):

```bash
$ go run . sessions
ID                                     MSGS  MODIFIED             PREVIEW
0192f3…                                12    2025-07-17 14:22:01  explain why this is fast
0191d4…                                3     2025-07-17 13:11:14  Write a haiku about Go
```

If you just created sessions in a non-default `MYAGENT_DIR`, export the
same var when listing:

```bash
MYAGENT_DIR=/tmp/foo go run . sessions
```

## Server mode

`myagent serve` runs a headless WebSocket server that hosts many concurrent
agent sessions for external clients — desktop apps, scripts, or anything that
can speak JSON-RPC 2.0 over a WebSocket. Setup must be completed first (run
`myagent` once), same as print mode.

```bash
go run . serve                       # 127.0.0.1:8765, auto-generated token
go run . serve --token dev           # fixed token (development)
go run . serve --port 9000 --model qwen3
go run . serve --effort medium
```

| Flag           | Purpose                                        | Default       |
| -------------- | ---------------------------------------------- | ------------- |
| `--host`       | Listen address                                 | `127.0.0.1`   |
| `--port`       | Listen port                                    | `8765`        |
| `--token`      | Shared bearer token (auto-generated if empty)  | —             |
| `--provider`   | Default provider for new sessions              | configured    |
| `--model`      | Default model id for new sessions              | configured    |
| `--base-url`   | Provider base URL override                     | configured    |
| `--effort`     | Default reasoning effort for new sessions      | provider      |

On startup the server prints the connect URL, e.g.
`ws://127.0.0.1:8765/ws?token=<token>`. The token is checked at upgrade time
(`?token=` query param or `Authorization: Bearer` header) and requests with a
browser `Origin` header are rejected — WebSockets bypass CORS, and the server
executes tools with your local user's privileges. Binding to a non-loopback
`--host` requires an explicit `--token`.

### Protocol

One JSON-RPC 2.0 object per WebSocket text frame (no batching). On connect
the server sends a `server.hello` notification with `{name, version,
protocol}`. Sessions are owned by the connection that creates or resumes
them; a second client acting on an owned session gets a `notOwner` error. On
disconnect, active runs are aborted and ownership is released — sessions stay
on disk and can be resumed after reconnecting (they interop with the TUI's
`--resume-id` too).

| Method             | Params                            | Result                              |
| ------------------ | --------------------------------- | ----------------------------------- |
| `session.create`   | `{cwd?, provider?, model?, effort?}` | `{sessionId, model, cwd, effort?}` |
| `session.resume`   | `{sessionId}`                     | `{sessionId, model, cwd, effort?, messages}` |
| `session.list`     | `{}`                              | `{sessions: [...]}`                 |
| `session.rename`   | `{sessionId, title}`              | `{title}` — persists a session title |
| `session.prompt`   | `{sessionId, message}`            | `{}` — ack; turn streams via events |
| `session.steer`    | `{sessionId, message}`            | `{queued}` (error if idle)          |
| `session.followUp` | `{sessionId, message}`            | `{queued}` (error if idle)          |
| `session.abort`    | `{sessionId}`                     | `{}`                                |
| `session.compact`  | `{sessionId}`                     | `{}` (error if running)             |
| `session.messages` | `{sessionId}`                     | `{messages}`                        |
| `session.setModel` | `{sessionId, provider, model}`    | `{}` (idle only)                    |
| `session.setEffort` | `{sessionId, effort}`             | `{}` (idle only; empty clears)      |
| `session.tools`   | `{sessionId}`                     | `{tools: [{name, description}], disabled, running}` |
| `session.setTools`| `{sessionId, disabled}`           | `{disabled}` (idle only; persisted to `config.json`) |
| `session.close`    | `{sessionId}`                     | `{}` — JSONL file is kept           |

`session.tools` reports the tool set a client may offer for toggling: the base
registry (built-ins, `subagent`, plugin shell tools, and `websearch` when
enabled) with the active profile's allowlist applied but the `/tools` deny list
**not** applied, so a disabled tool is still listed and can be re-enabled. `running` reports whether an agent run is
in flight — `session.setTools` is refused with `busy` while it is, because the
registry swap must not land mid-turn.

`session.prompt` returns immediately. The run then streams as server→client
notifications:

- `session.event` — `{sessionId, event}` where `event` is the agent's
  `AgentEvent` verbatim (`agent_start`, `turn_start`, `message_start`,
  `message_update` with streaming deltas, `message_end`,
  `tool_execution_start/end`, `compaction_start/end`, `retry` when a transient
  provider error is being retried, `turn_end`, `agent_end`) — the same event
  vocabulary the TUI renders.
- `session.done` — `{sessionId, error?}` after the run finishes; `error` is
  set when the run failed before producing a terminal `agent_end`.

The TUI accepts `default`, `low`, `medium`, `high`, `xhigh`, and `max`;
`default` means the provider default. The API and CLI use the same levels
except that an omitted value represents the provider default.
When omitted, the reasoning control is omitted from the provider request so the
provider's default is preserved. Selecting a model whose catalog entry reports
no reasoning support clears the level back to the provider default.
OpenRouter receives its unified
`reasoning.effort` object; DeepSeek receives `reasoning_effort` plus its thinking
toggle and maps `medium` to `high`; other compatible endpoints receive
`reasoning_effort`. Reasoning content is replayed for DeepSeek and OpenRouter
tool continuations. Explicit level support remains model-dependent.

Custom providers can override automatic provider detection in `config.json`
with `"reasoningDialect": "openai"`, `"openrouter"`, or `"deepseek"`. Omit it
or use `"auto"` to detect known provider names and endpoint hostnames. Sending
all dialects together is intentionally avoided because strict compatible APIs
may reject fields they do not recognize.

Custom providers can also pick the wire protocol with `"transport":
"chat-completions"` (default `POST {baseUrl}/chat/completions`) or
`"transport": "responses"` (`POST {baseUrl}/responses`). Omit it or use
`"auto"`: `muse-spark*` models use Responses (required on OpenCode Zen, which
returns 500 for them on chat completions) and everything else uses Chat
Completions. The provider manager (`myagent auth`) prompts for this field when
adding or editing a provider.

Error codes: standard JSON-RPC (`-32700` parse, `-32600` invalid request,
`-32601` method not found, `-32602` invalid params) plus application codes
`-32000` sessionNotFound, `-32001` sessionBusy, `-32002` notOwner, `-32003`
agentError, `-32004` sessionNotRunning.

### Smoke test

A minimal test client lives at `scripts/ws-smoke.go`:

```bash
go run . serve --token dev &
go run scripts/ws-smoke.go "ws://127.0.0.1:8765/ws?token=dev" "Say hello."
```

It creates a session, streams the reply, and exits on `session.done`. The
created session appears in `myagent sessions` and can be resumed in the TUI.

## Project layout

```
.
├── main.go              # CLI entry point
├── serve.go             # `serve` subcommand (WebSocket JSON-RPC server)
├── go.mod / go.sum
├── internal/
│   ├── agent/           # prompt→stream→tools→repeat loop, event emission, message queue
│   │   └── compaction/  # auto context compaction (summarize old history)
│   ├── auth/            # built-in provider credential storage
│   ├── config/          # JSON config + env overrides
│   ├── eventbus/        # guaranteed-delivery pub/sub for agent events
│   ├── export/          # /export session transcript export
│   ├── llm/             # Provider interface + OpenAI streaming adapter
│   ├── models/          # models.dev catalog cache + model discovery
│   ├── printmode/       # non-interactive one-shot driver
│   ├── server/          # server mode
│   │   ├── core/        # transport-agnostic session manager + run lifecycle
│   │   ├── rpc/         # minimal JSON-RPC 2.0 framing
│   │   └── ws/          # WebSocket transport (auth, dispatch, event pumps)
│   ├── session/         # JSONL persistence (v4, id/parentId chain, compaction, list, resume)
│   ├── setup/           # first-run setup + provider manager wizard
│   ├── terminal/        # terminal capability helpers
│   ├── tools/           # read / write / edit / bash tools + truncation utils
│   ├── tui/             # TUI model, transcript, input, and legacy renderer
│   ├── ui/
│   │   ├── kit/         # GoTUI widget toolkit: layout, hit registry, dialogs, compositor
│   │   └── app/         # GoTUI shell: home, transcript, composer, pickers, chrome
│   └── types/           # Message / Content / ToolCall / Usage / Event
├── desktop/             # Electron desktop client (connects to `myagent serve`)
├── scripts/
│   └── ws-smoke.go      # manual server-mode smoke-test client
└── README.md            # this file
```

---

## Development

### Build / vet / test

```bash
go build ./...                   # compile everything
go vet ./...                     # static analysis
go test ./...                    # unit tests (event bus + session hardening)

# Binary at the project root (Windows→myagent.exe, *nix→myagent)
go build -o ./myagent.exe .
```

`go test -race ./...` requires cgo. On Windows that isn't enabled by
default — install a C toolchain (e.g. `scoop install gcc`, or use WSL) to
enable race-detected test runs.

### Publishing a release

From a clean, full checkout with Go and [GoReleaser](https://goreleaser.com/install/)
installed, run:

```bash
./release.sh v0.1.9
```

The script checks the repository and GoReleaser configuration, confirms the
release, creates an annotated tag, pushes it to `origin`, and runs
`goreleaser release --clean`. If `GITHUB_TOKEN` is not set, it prompts for a
GitHub token without echoing or saving it. The token needs permission to write
repository contents; pushing the tag uses your existing Git authentication.

**Avoid duplicate publishers:** this repository also runs GoReleaser in
[GitHub Actions](.github/workflows/release.yml) on `v*` tag pushes. Disable
that tag-triggered workflow for a local release before confirming the script,
or use the workflow instead of running the script. `--clean` removes the
existing `dist` directory. If publishing fails after the push, inspect GitHub
for a partial release before retrying; the script can reuse a matching tag.

### Common tasks

```bash
# Smoke (no API key)
go run . sessions

# One-shot in dev (no rebuild needed)
go run . -p "summarize the readme"

# Build once, run the binary
go build -o ./myagent.exe .
./myagent.exe -p "hi"
```

Watch + restart on save (optional helper, if you have `entr`):

```bash
find . -name '*.go' | entr -c go run . -p "what changed?"
```

### Adding a new tool

1. Implement a struct that satisfies `tools.Tool` (`internal/tools/tool.go`).
2. Register it in `tools.DefaultRegistry` (`internal/tools/default.go`).
3. The system prompt in `internal/agent/system_prompt.go` lists the
   available tools automatically — no other wiring needed.

### Adding a new LLM provider

1. Implement the `llm.Provider` interface (`internal/llm/provider.go`).
2. Add its provider type to `Config.Resolve` (`internal/config/config.go`).

The agent loop is provider-agnostic; it consumes `types.AgentEvent`s.

---

## Troubleshooting

**`myagent: provider "name" has no API key`**
Add `apiKey` to that named provider in `$MYAGENT_DIR/config.json`, or set
`OPENAI_API_KEY` when using the default provider. A local OpenAI-compatible
endpoint can still require a non-empty API key field; use its documented value.

**`myagent: no provider configured: run myagent once to complete setup`**
`-p` / `--print` cannot display the terminal wizard. Run `myagent` with no
prompt in an interactive terminal, complete setup, then rerun the command.

**Fresh build fails with `glamour: ansi.Style … does not implement …`**
A transitive dep version conflict between `glamour` and `bubbletea v2`.
Upgrade `charmbracelet/x/cellbuf` + `x/ansi` to latest:

```bash
go get github.com/charmbracelet/x/cellbuf@latest github.com/charmbracelet/x/ansi@latest
go mod tidy
```

**TUI exits immediately on Windows**
You're likely under `cmd.exe` or PowerShell ISE, neither of which
supports ConPTY. Use **Windows Terminal** or run under WSL.

**CI logs show nothing for `go run . tui`**
The TUI deliberately uses bubbletea's alt screen — output goes to the
buffer and is restored on exit. For CI-friendly logs, capture the
binary's stdout via `go run . -p "..."` instead.

**On Windows, the `bash` tool errors with "wsl is not available" (or runs in the wrong environment)**
That means it found `C:\Windows\System32\bash.exe`, the WSL launcher
stub. myagent now skips that stub automatically and prefers Git Bash,
falling back to `cmd.exe`. Install [Git for Windows][gitwin] for full
bash-style commands, or set `MYAGENT_SHELL` to the shell you want.

**`go run . --continue` says "no sessions found"**
Either none exist yet (run an interactive session first), or
`MYAGENT_DIR` differs between the runs/lists. Use the same value or
`myagent sessions` (with the var set) to confirm.

## License

See [LICENSE](LICENSE).
