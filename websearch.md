# Web search tool — implementation notes

Date: 2026-11-22

## Goal

Add a `websearch` tool to the myagent agent, modeled on how OpenCode implements
its web search tool. Scope agreed with the user before implementation:

- **Provider:** Tavily only. It has an explicitly documented keyless mode and
  the simplest API (plain REST, no MCP handshake).
- **Credentials:** Keyless by default; optional `TAVILY_API_KEY` or config
  `apiKey` for higher limits.
- **Activation:** Off by default. A top-level `websearch` config block is the
  switch; setting the env var alone does **not** enable the tool.
- **Consent:** No first-use confirmation in v1. Users can hide the tool with
  `/tools` or a profile.

## What OpenCode does (research)

Found in the `opencode/` checkout in this repo:

| Area | File | Behavior |
| --- | --- | --- |
| Tool | `opencode/packages/core/src/tool/plugin/websearch.ts` | Name `websearch`, input `{query}`, output `{provider, results}`, `websearch` permission with query as resource, first-use allow/choose/disable form, markdown result formatting (`## [title](url)`, published date, content), friendly 401/429 errors. |
| Service | `opencode/packages/core/src/websearch.ts` | Provider registry, persisted selection (`websearch:provider`), `"random"` mode with per-session affinity, HTTP 429 cooldown (`Retry-After` or 60s) and retry with another provider. |
| Providers | `opencode/packages/core/src/plugin/websearch/` | Exa, Firecrawl, Parallel, Tavily, TinyFish. Tavily is REST; the others use MCP JSON-RPC over HTTP. Tavily and TinyFish support explicit keyless headers; Exa is called without a key when none is configured. |
| Config | `opencode/packages/schema/src/config/websearch.ts` | `websearch: { provider: "tavily" \| "random" }` or `websearch: false`, which removes the tool from model requests. |
| Docs | `opencode/services/www/src/docs/content/websearch.mdx` | Documents providers, env vars, selection, limits, permissions, disable. |

Key takeaway: the useful parts to port were the tool contract, result
formatting, keyless credentials, and error mapping. The provider registry,
selection prompt, and 429 failover require UI/permission infrastructure
myagent does not have, so they were left as follow-ups.

## Implementation

### New files

- **`internal/tools/websearch.go`**
  - `WebSearchTool` implements `tools.Tool` (`Name`, `Description`,
    `Parameters`, `Execute`).
  - `WebSearchOptions{Provider, APIKey, BaseURL, Client}` constructor with
    validation; unknown providers fail fast.
  - `WebSearchResult{URL, Title, Content, Published}` and
    `WebSearchDetails{Provider, Results}` (JSON-tagged for transcripts).
  - Tavily request: `POST https://api.tavily.com/search`, body
    `{"query":..., "search_depth":"basic", "chunks_per_source":3,
    "max_results":8}`, `Content-Type`/`Accept: application/json`,
    `User-Agent: myagent`.
  - Auth: `Authorization: Bearer <key>` when a key is present (config wins over
    env), otherwise `X-Tavily-Access-Mode: keyless`.
  - Bounds: 25s client timeout, 1MB response cap, 8 results, 2000-rune excerpt
    cap at a UTF-8-safe boundary.
  - Output: `## [title](url)` + optional `Published:` + excerpt, joined by two
    newlines; empty result set returns
    `"No search results found. Please try a different query."`.
  - Errors: missing query; 401 → "authentication failed"; 429 → "rate limited"
    with hint to set a key; other statuses → "request failed (HTTP n)";
    transport/JSON/size errors are wrapped with a `websearch:` prefix.
  - `Execute` checks `ctx.Err()` first and returns `"Operation aborted"` for a
    cancelled turn. The tool holds only immutable config, so one instance is
    safe to share across sessions.

- **`internal/tools/websearch_test.go`**
  - httptest-based coverage: keyless headers and request body, result
    formatting (including empty title → URL), config key precedence over env,
    env key fallback, empty results, 401/429/500 messages, query validation,
    cancellation, content/response caps, unknown provider rejection.

### Modified files

- **`internal/config/config.go`** — added `WebSearch *WebSearchConfig` and the
  config type (`provider`, `apiKey`). `nil` means disabled; `{}` enables keyless.
- **`main.go`** — after `tools.DefaultRegistry(cwd)`, builds and adds the tool
  when `cfg.WebSearch != nil`, before `agent.BuildSystemPrompt`.
- **`serve.go`** — builds the optional tool at startup and passes it to the
  server manager; invalid provider config fails startup.
- **`internal/server/core/manager.go`** — added `Options.WebSearch tools.Tool`
  and registered it in `newBase`, so TUI, print, server, profiles, `/tools`, and
  subagents all see it consistently.
- **`internal/agent/system_prompt.go`** — tool snippet, "searching the web"
  capability in the intro, and a guideline to cite result URLs. All are
  derived from the registry, so disabling the tool removes them.
- **`internal/tui/transcript.go`** — tool header shows the search query.
- **`internal/plugin/plugin.go`** — `websearch` added to `builtinTools`, so
  plugin shell tools cannot shadow it. Profiles can allowlist it normally.
- **`internal/tools/truncate.go`** — package comment updated.
- **Tests updated:** `internal/config/config_test.go` (round-trip, absent =
  nil), `internal/agent/system_prompt_test.go` (included/removed),
  `internal/tui/transcript_test.go` (header case),
  `internal/plugin/plugin_test.go` (reserved name rejection),
  `internal/server/core/core_test.go` (catalog includes the tool when enabled).
- **Docs:** `README.md` gained a "Web search (optional)" config section;
  `PLUGINS.md` lists `websearch` among reserved built-in names and profile
  allowlist entries.

## Configuration

Off (default, no config block):

```json
{ "providers": { ... }, "default_model": "..." }
```

On, keyless:

```json
{ "websearch": {} }
```

On, with credentials (config wins over env):

```json
{ "websearch": { "provider": "tavily", "apiKey": "tvly-..." } }
```

Or set `TAVILY_API_KEY` while still including the `websearch` block.

## Validation

- `gofmt -w` on all touched Go files.
- `go build ./...` — success.
- `go test ./...` — all packages pass.
- `go vet ./...` — clean.

One initial test failure occurred because the environment already had a real
`TAVILY_API_KEY`, so the "keyless" test took the keyed path. The test now calls
`t.Setenv("TAVILY_API_KEY", "")` to isolate it. That failure output included
the environment's key value; if this transcript is shared, rotate the key.

No live network requests were made during development or testing; all HTTP is
mocked with `httptest`.

## Not implemented (follow-ups)

- Other providers (Exa, Firecrawl, Parallel, TinyFish) and the MCP JSON-RPC
  helper they need.
- `provider: "random"` with per-session affinity and 429 cooldown/failover.
- First-use consent prompt (allow / choose provider / disable), equivalent to
  OpenCode's form + permission action.
- A dedicated `/websearch` command to toggle or configure the tool in-session.
  For now `/tools` and profiles handle visibility.
