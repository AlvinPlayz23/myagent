# Plan: Port the kimi-code TUI look into the myagent Go TUI

Status: in progress · Scope: `internal/tui`, `internal/ui/app`, `internal/ui/kit`,
goldens, `GOTUI.md` · Reference: `kimi-code/` (MoonshotAI kimi-code, read-only
design reference)

## Goal

Make the myagent terminal UI read like the kimi-code CLI: one flat, dim,
gutter-inset transcript; a framed composer with a `>` prompt; one-line tool
rows that fold into summarized groups; a two-line status footer; and a
spinner activity line. Same information myagent already produces, different
presentation.

This is a **design port, not a code port**. kimi-code's TUI is TypeScript on
its own `@moonshot-ai/pi-tui` DOM engine; myagent's is Go on Bubble Tea +
lipgloss with a retained "kit" shell. We copy idioms, glyphs, spacing and the
interaction model, never the code, the brand, the mascot or the name.

## Resolved decisions

1. **Tool display setting**: replace "Grouped/Separate" with kimi's density
   model (compact / balanced / detailed). Saved values migrate:
   `grouped` → `balanced`, `separate` → `detailed`.
2. **User message bubble**: keep the right-aligned chat bubble as a
   `/customize` option ("User Messages: Chat bubble | Line").
3. **Hover**: the pointer-alpha overlay applies to the transcript only;
   sidebar/dock/picker chrome keeps its existing hover treatment.
4. **Markers**: adopt kimi's markers, including `❯ ` for user messages.

## Where things live today

| Concern | myagent (Go) | kimi-code (reference, TS) |
|---|---|---|
| Shell / frame | `internal/ui/app/shell.go`, `internal/ui/kit/*` | `apps/kimi-code/src/tui/components/chrome/gutter-container.ts`, `dock-section.ts` |
| Transcript blocks | `internal/tui/transcript.go` | `.../components/messages/transcript-container.ts`, `transcript-group.ts`, `agent-group.ts` |
| Tool rendering | `internal/tui/tool_views.go` | `.../components/messages/tool-call.ts` + `tool-renderers/*` |
| Thinking | `internal/tui/transcript.go` (`renderThinking`) | `.../components/messages/thinking.ts` |
| Composer | `internal/tui/kit.go` (`renderComposerAt`), `model.go` (`composerHeight`) | `.../components/editor/custom-editor.ts` (`wrapWithSideBorders`), `editor-frame.ts`, `completion-menu.ts` |
| Footer | `internal/ui/kit/footer.go` + `KitFooter()` in `kit.go` | `.../components/chrome/footer.ts` |
| Theme | `internal/tui/theme.go`, `token.go`, `theme_registry.go` | `.../theme/colors.ts`, `theme.ts` |
| Grouping logic | `groupAt` / `renderToolGroup` | `.../utils/group-view.ts`, `transcript-projection.ts`, `transcript-items.ts` |
| Welcome | `internal/tui/welcome.go` | `.../components/chrome/welcome.ts` |
| Pickers/dialogs | `internal/ui/app/picker.go`, `internal/tui/kitpanels.go` | `.../components/dialogs/*`, `panes/*` |
| Constants | scattered | `.../constant/symbols.ts`, `rendering.ts` |
| Docs | `GOTUI.md` | `docs/en/*` |

## What we adopt (the read of kimi-code's UI)

### 1. Ink and colour
- Flat, mostly monochrome. Text tiers do the work: text `#E0E0E0`,
  textStrong, textDim `#888`, textMuted. No card fills, no raised surfaces in
  the transcript.
- One cool primary `#4FA8FF`, one teal accent `#5BC0BE`, amber `roleUser
  #FFCB6B`, purple `shellMode #BD93F9`, green/amber/red only for state.
- Hover is an **alpha overlay of text over the terminal background**
  (0.08 hover, 0.14 pressed), not a theme surface token. Transcript only.
- Light/dark are two full palettes, not adaptive mixes of one.

### 2. Gutter and rhythm
- One global `CHROME_GUTTER = 1` left + right inset for every component.
- Messages carry a 2-cell indent after their marker.
- Every block is preceded by exactly one blank row (`paddingTop = 1`), no
  trailing gap after the last block.
- Markers: `❯ ` user, `● ` assistant/tool status, `  ` continuation.

### 3. User message
`❯ ` in bold amber + the prompt in bold amber, plain wrapped text, no bubble,
no background. Images become thumbnails capped at 40 cols × 12 rows. A
sticky copy of the last user message pins at the top while scrolled.
The chat bubble stays available as a `/customize` option.

### 4. Assistant message
`● ` bullet + markdown at indent 2. While streaming the markdown renders in
a "transient" theme variant. Content is trimmed and cached by width.

### 5. Thinking
- Live: `● Thinking` + a title sweep animation.
- Done: `● Thought for 4s`.
- Body dim, folded to `THINKING_PREVIEW_LINES = 2` with a fold hint; clicking
  the header expands; `ctrl+o` expands all.

### 6. Tool call row
One header line, then an optional 3-line outcome preview, then an expand hint:

```
● Read  internal/tui/kit.go · 120 lines
  … (118 more lines, ctrl+o to expand)
```

- Bullet colour = state: dim while running, green done, red error, `✗` on
  failure, `⊘` aborted.
- Verb + noun + `(key argument)`; the key argument is the flex segment that
  truncates with `…` (keep tail for paths, head for commands).
- Result chip after the argument: `+12 -3`, `2.1 KB`, `3 matches across 2
  files`, `no matches`, duration.
- Bash is special: `Ran a command · $ go test ./...`, and the body tails
  output (useful line is last).
- Hover highlights the header row; click toggles the body.

### 7. Tool groups
Consecutive calls collapse into one summary item:

```
● Read 3 files, ran 2 commands · 1.4s
  └ reading kit.go · 3s
```

- Title grammar is a verb table (`reading files`, `searching patterns`,
  `editing files`, `running commands`, `loading skills`, `updating todos`,
  `calling <mcp server>`, …) with present/past tense by state.
- A live tail row shows what is running now plus elapsed time.
- Expanded groups list each member as a row with its own detail; `Show less`
  collapses. Density setting: compact / balanced / detailed.

### 8. Footer (two lines)
```
plan  model-name  thinking: high   ~/src/myagent  git:(main)     tip text…
hint or warning text                    context: 42% (84.1K/200K)
```
- Left slots: mode badges, model, tasks, environment, cwd, git.
- Right: rotating tips (weighted rotation, 10s).
- Line 2: transient hint left, context usage right.

### 9. Activity / working line
Spinner (`🌑…` moon or braille) + `Working for 12s` + ` · Tip: …`; idle shows
`Worked for 12s · done 3:04 PM`. While retrying: the retry detail.

### 10. Composer
- Rounded frame drawn around *every* line:
  `╭────────╮ / │ text   │ / ╰────────╯`; focus brightens the border.
- `> ` prompt symbol injected into the first content line (bash mode: `!`
  and a `! shell mode` label in the top border).
- Autocomplete (`/commands`, `@files`) floats directly above the frame.
- Queued prompts sit above with a `─` divider and a hint row
  (`↑ to edit · ctrl-s to steer`).
- Paste placeholders `[paste #1 +120 lines]`, inline skill tokens highlighted.

### 11. Welcome
Framed info card: `╭─…─╮` with Directory / Session / Model / Version rows,
plus the wordmark. Not the current free-floating logo + menu.

### 12. Pickers/dialogs
Rounded border, `❯` pointer, bold title, dim description, `← current` on the
active row, grouped headers, keyboard hints at the bottom.

## Mapping table (reference → myagent)

| kimi-code | myagent target | Action |
|---|---|---|
| `constant/symbols.ts`, `rendering.ts` | new `internal/tui/style_consts.go` (or extend existing consts in `transcript.go`) | adopt values |
| `theme/colors.ts` palette | `internal/tui/theme.go` + `token.go` | add `roleUser`, `shellMode`, pointer alpha helper |
| `gutter-container.ts` | `internal/ui/app/shell.go` measure/inset | already have `inset()`, align to 1 |
| `transcript-group.ts` title/tail | `renderToolGroup` in `tool_views.go` | rewrite grammar |
| `group-view.ts` `TOOL_KINDS` | new `internal/tui/tool_kinds.go` | port the verb table |
| `tool-call.ts` header | `renderTool` in `transcript.go` + `toolRenderer` in `tool_views.go` | restyle |
| `tool-renderers/chip.ts` | `groupSubrowLabel`/`toolMetaLine` | add chip summarizers |
| `tool-renderers/outcome.ts` | `previewToolBody` | align to 3-line outcome rows |
| `thinking.ts` | `renderThinking` | restyle header + fold |
| `user-message.ts` | `renderBlock` blockUser | restyle |
| `assistant-message.ts` | `renderBlock` blockAssistant | restyle |
| `sticky-user-message.ts` | new sticky row above `ScrollBox` | add |
| `footer.ts` | `internal/ui/kit/footer.go` | restyle to two lines |
| `activity-pane.ts` | status line (legacy) + footer busy state | add working line |
| `custom-editor.ts` | `renderComposerAt` in `kit.go` | reframe |
| `welcome.ts` | `welcome.go` | framed card |
| `dock-section.ts` | `internal/ui/kit/dock.go` | divider + hints |
| `panes/queue-pane.ts` | queued follow-up renderer in `model.go` | restyle |
| `theme/hover-color.ts` | `internal/ui/kit/hoverable.go` | pointer-alpha hover (transcript) |
| `markdown/markdown.ts` | `markdown.go` | token-driven theme fixes |

## Phases

### Phase 0 — Reference lock and harness
- Keep `kimi-code/` untracked/ignored as a reference.
- Extend the golden width matrix where cheap: 80×24 and 120×40 already exist;
  add light-theme coverage where the theme system allows it.
- Record target frames in this plan / `GOTUI.md` so review does not need the
  reference running.

### Phase 1 — Theme and tokens
Files: `internal/tui/theme.go`, `token.go`, `internal/ui/kit/theme.go`,
`internal/ui/kit/hoverable.go`.
- Add `roleUser` and `shellMode` semantic colours (adapted from the kimi
  palette, keeping myagent's anchors where they already match).
- Add `kit.PointerBackground(look)` = mix(terminal bg, text, 0.08/0.14) for
  transcript hover.
- Tests: token resolution light/dark, hover mix.

### Phase 2 — Gutter and vertical rhythm
Files: `internal/tui/transcript.go` (`render`), `internal/tui/layout.go`
(offsets must mirror render), `internal/ui/app/shell.go` (`measure`,
`contentWidth`, `inset`).
- One blank separator row between blocks, one global gutter, message indent 2.
- Update `layout.go` gap accounting and mouse row mapping in lockstep.
- Tests: offset checks, `transcript_test.go` expectations.

### Phase 3 — User / assistant / thinking
Files: `internal/tui/transcript.go`, `markdown.go`, `bubble_selection.go`.
- User: `❯` marker, bold roleUser, no card (bubble stays an option).
- Assistant: `●` bullet + indent-2 markdown, transient theme while streaming.
- Thinking: `● Thinking` / `● Thought for Ns`, dim body, 2-line fold, header
  click, hover look.
- Tests: `thinking_test.go`, `transcript_test.go`, `user_bubble_test.go`,
  selection geometry.

### Phase 4 — Tool rows
Files: `internal/tui/tool_views.go`, `transcript.go` (`renderTool`),
`internal/tui/kit.go` (`KitClick` for tool headers), `internal/ui/app/shell.go`.
- Header contract becomes `{verb, name, target, chip}`.
- Add chip summarizers per tool (lines, diff stat, bytes, matches, duration).
- Body: 3-line outcome preview, tail for bash, expand hint, full output when
  expanded.
- Hover paints the header row; click toggles expansion.
- Tests: `tool_views_test.go`, `tool_groups_test.go`, `s4_test.go`.

### Phase 5 — Group grammar and live tail
Files: new `internal/tui/tool_kinds.go`, `tool_views.go`
(`renderToolGroup`), `transcript.go` (`groupAt`), `model.go` (density setting),
`config.go`
- Port the verb/category table; title = capitalized fragments joined with
  `, ` (`Read 3 files, ran 2 commands · 1.4s`).
- Live tail row: running bucket verb + subject + elapsed, thinking text,
  `Waiting for response`, `Preparing X`.
- Density setting replaces Grouped/Separate; migrate saved values.
- Tests: grammar table tests; update `tool_groups_test.go`.

### Phase 6 — Composer
Files: `internal/tui/kit.go` (`renderComposerAt`, `KitSetComposerWidth`),
`model.go` (`composerHeight`, `fixedHeight`), `composer_selection.go`
(`composerGeomFor`), `file_mentions.go`, `commands.go`.
- Rounded frame on every line; width budget
  `1 border + 1 pad + text + 1 pad + 1 border`.
- Inject `> ` on the first content line (bash `!` + border label).
- Move the model/effort label out of the composer into the footer.
- Autocomplete above the frame; queued messages above that.
- Tests: `composer_model_test.go`, `composer_selection_test.go`,
  `kit_test.go`, `file_mentions_test.go`.

### Phase 7 — Footer, activity line, sidebar
Files: `internal/ui/kit/footer.go`, `internal/tui/kit.go` (`KitFooter`,
`KitSidebar`), `internal/ui/app/shell.go` (measure).
- Two-line footer with left slots and right tips; context string on line 2.
- Activity line: spinner + `Working for Ns` + tip; `Worked for Ns · done
  h:mm` when idle.
- Usage sidebar stays optional but gets flat rows.
- Tests: `s4_test.go`, footer unit tests.

### Phase 8 — Welcome
Files: `internal/tui/welcome.go`, `internal/ui/app/shell.go` (welcome band).
- Framed info card + wordmark + menu rows, centered, max 75 cells.
- Animated welcome styles stay as alternates.

### Phase 9 — Pickers, dialogs, dock
Files: `internal/ui/app/picker.go`, `internal/ui/kit/dialog.go`,
`internal/ui/kit/dock.go`, `internal/tui/kitpanels.go`.
- Rounded dialog border, `❯` pointer, bold title, dim description,
  `← current`, group headers, bottom key hints.
- Dock: `─` divider + hint row for queued prompts.

### Phase 10 — Polish, perf, docs
- Re-run goldens with `UPDATE_GOLDENS=1`, review each frame by eye.
- Benchmark `internal/ui/app/bench_test.go` at 200×60 streaming.
- Update `GOTUI.md` and `README.md`.

## Risks and mitigations

| Risk | Mitigation |
|---|---|
| Golden churn across every frame | Phase by phase; regenerate and eyeball each golden |
| Layout/hit-test drift | `layout.go` offsets and `render` change in the same commit |
| Composer geometry vs selection | `composerGeomFor`/`composerTextWidth`/`composerHeight` as one unit |
| Wide glyph markers break width math | `displaywidth`/`ansi.StringWidth` everywhere |
| Windows console quirks | Keep braille/moon fallbacks, run tests on Windows |
| Streaming cost | Keep `streamHoldWindow`; stay inside the block cache |

## Non-goals
- No kimi branding, mascot, name, product copy, auth, providers or SDK.
- No port of `pi-tui`; the kit shell stays.
- No removal of myagent features: subagent strip/detail, sessions, profiles,
  skills, web search, themes.
- No change to the agent loop, tool behaviour or the session format.
