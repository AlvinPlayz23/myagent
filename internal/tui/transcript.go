package tui

import (
	"encoding/json"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"charm.land/lipgloss/v2"
	"github.com/AlvinPlayz23/myagent/internal/subagent"
	"github.com/AlvinPlayz23/myagent/internal/types"
	"github.com/muesli/reflow/wordwrap"
)

// blockKind discriminates a transcript block.
type blockKind int

// toolContentIndent is the three-cell message indent plus the two-cell tool
// icon column. Per-tool renderers share it so their bodies stay aligned with
// the header and with each other.
const toolContentIndent = 5

// toolAnimFrames and toolAnimInterval drive the pending-tool braille spinner.
// With animations disabled, pending rows keep the static │ marker instead.
const toolAnimInterval = 80 * time.Millisecond

// Chat-style user bubbles only appear on wide terminals. Below this width the
// classic full-width left card is always used, regardless of the setting.
const (
	chatBubbleMinWidth = 100
	chatBubbleMaxWidth = 76
)

var toolAnimFrames = []string{"⠋", "⠙", "⠹", "⠸", "⠼", "⠴", "⠦", "⠧", "⠇", "⠏"}

const (
	blockUser blockKind = iota
	blockAssistant
	blockTool
	blockError
	blockNotice
	blockThinking
)

// block is a single renderable unit in the transcript. Assistant blocks grow
// in place as streaming deltas arrive (pi's "re-render the whole growing
// markdown each delta"); tool blocks flip between a collapsed preview and full
// output on the global expand toggle.
type block struct {
	kind blockKind

	// assistant/user/error text (markdown for user/assistant, plain for error)
	text string

	// noticeDetail holds expandable extra info for notice blocks (e.g. the
	// underlying provider error for a retry notice). Empty means no expand.
	noticeDetail string

	// tool fields
	toolCallID string
	toolName   string
	toolArgs   map[string]any
	toolDiff   []diffLine // proposal diff for edit/write calls
	toolOutput string
	toolErr    bool
	toolDone   bool
	// toolModel is the model a subagent call runs on: the requested override
	// while pending, then the actual model from the result details.
	toolModel string
	// toolStart/toolDur feed the kj-style elapsed-time metadata shown after a
	// tool completes. toolTimed is false for resumed history, which has no
	// meaningful start stamp.
	toolStart time.Time
	toolDur   time.Duration
	toolTimed bool

	// thinking fields
	done      bool // streaming finished (thinking blocks)
	thinkOpen bool // per-block expansion toggled by clicking the Thought header
	// thinkUserSet records an explicit click, which overrides the default
	// policy: a live block stays open so its rail highlight has rows to walk,
	// and a finished one folds down to its header.
	thinkUserSet bool
	// thinkStart/thinkDur track elapsed reasoning time for the completed
	// "✻ Thought for Ns" header. thinkTimed is false when the duration is
	// unknown (e.g. resumed history), rendering a plain "✻ Thought".
	thinkStart time.Time
	thinkDur   time.Duration
	thinkTimed bool

	// cache
	cacheWidth  int
	cacheExpand bool
	cacheFrame  int // animation frame for pending rows; 0 for static blocks
	cached      string
	cacheValid  bool
}

// transcript is the ordered list of blocks plus render settings.
type transcript struct {
	th       *theme
	md       *mdRenderer
	blocks   []*block
	expanded bool // global collapse/expand for tool blocks (pi's ctrl+o)

	// groupTools folds consecutive completed tool calls into one summary row.
	// It is the "Grouped" /customize choice; "Separate" disables it (and the
	// legacy read-only fold) so each call keeps its own state row.
	groupTools bool

	// userAlign switches wide terminals to chat-style right bubbles. Narrow
	// terminals always keep the classic full-width left card.
	userAlign userAlign

	// animations gates the pending-tool braille spinner. Off keeps every
	// block static so an idle transcript composes nothing.
	animations bool
	animFrame  int
	animAccum  time.Duration

	// showThinking controls whether thinking blocks are rendered at all.
	// Thinking is still accumulated while hidden, so toggling it on reveals
	// everything captured so far.
	showThinking bool

	// streamingIdx points at the assistant block currently being streamed, or
	// -1 when none.
	streamingIdx int

	// railFrame is the streaming reasoning highlight's step counter. The model
	// tick advances it, and renderThinking takes it modulo the visible body rows
	// so one rail cell walks down the column while reasoning streams.
	railFrame int

	// rev increments on every content/visibility mutation. The kit shell uses
	// it to mark dirty once per event batch without touching the per-block
	// width/expand cache contract below.
	rev int
}

// touch records a mutation for the retained shell's dirty tracking.
func (t *transcript) touch() { t.rev++ }

func newTranscript(th *theme, md *mdRenderer) *transcript {
	return &transcript{th: th, md: md, streamingIdx: -1, showThinking: true, groupTools: true, animations: true, userAlign: userAlignRight}
}

// setGroupTools switches between grouped and separate tool display. A change
// invalidates every block so the retained kit shell reflows its block runs.
func (t *transcript) setGroupTools(group bool) {
	if t.groupTools == group {
		return
	}
	t.groupTools = group
	t.invalidate()
}

// setUserAlign switches between chat-style right bubbles and the classic
// left card, invalidating cached user blocks so the reflow is immediate.
func (t *transcript) setUserAlign(align userAlign) {
	if t.userAlign == align {
		return
	}
	t.userAlign = align
	t.invalidate()
}

// setAnimations toggles the pending-tool spinner. Turning motion off also
// clears the accumulated frame so the static fallback paints immediately.
func (t *transcript) setAnimations(on bool) {
	if t.animations == on {
		return
	}
	t.animations = on
	t.animFrame = 0
	t.animAccum = 0
	t.invalidate()
}

// advanceAnimations advances the spinner clock only while a tool is pending.
// A change bumps the transcript revision so the shell repaints, but the
// per-block cache key keeps completed blocks byte-identical.
func (t *transcript) advanceAnimations(d time.Duration) bool {
	if !t.animations || d <= 0 {
		return false
	}
	pending := false
	for _, b := range t.blocks {
		if b.kind == blockTool && !b.toolDone {
			pending = true
			break
		}
	}
	if !pending {
		return false
	}
	t.animAccum += d
	if t.animAccum < toolAnimInterval {
		return false
	}
	steps := int(t.animAccum / toolAnimInterval)
	t.animAccum %= toolAnimInterval
	t.animFrame = (t.animFrame + steps) % len(toolAnimFrames)
	t.touch()
	return true
}

// animationGlyph returns the current braille frame, used for mixed-tool groups
// where no single tool icon can represent the whole run.
func (t *transcript) animationGlyph() string {
	if !t.animations || len(toolAnimFrames) == 0 {
		return "│"
	}
	return toolAnimFrames[t.animFrame%len(toolAnimFrames)]
}

// animationGlyphFor returns the running glyph for one tool. With motion off it
// falls back to the static pending marker.
func (t *transcript) animationGlyphFor(name string) string {
	if !t.animations {
		return "│"
	}
	frames := toolMotionFrames(name)
	if len(frames) == 0 {
		return "│"
	}
	// Search sweeps are deliberately slower than the 80 ms tool clock: the
	// shared frame advances three ticks before the ⌕ glyph changes.
	ticks := 1
	if name == "websearch" {
		ticks = 3
	}
	return frames[(t.animFrame/ticks)%len(frames)]
}

// invalidate clears cached renders (e.g. on width change or expand toggle).
func (t *transcript) invalidate() {
	t.touch()
	for _, b := range t.blocks {
		b.cacheValid = false
	}
}

// clear removes displayed blocks without changing the underlying conversation.
func (t *transcript) clear() {
	t.touch()
	t.blocks = nil
	t.streamingIdx = -1
}

// setShowThinking flips thinking visibility and invalidates caches so the next
// render reflects the new state.
func (t *transcript) setShowThinking(show bool) {
	if t.showThinking == show {
		return
	}
	t.showThinking = show
	t.touch()
	for _, b := range t.blocks {
		b.cacheValid = false
	}
}

// toggleExpand flips the global tool expand state and invalidates tool,
// thinking, and expandable-notice caches.
func (t *transcript) toggleExpand() {
	t.expanded = !t.expanded
	t.touch()
	for _, b := range t.blocks {
		if b.kind == blockTool || b.kind == blockThinking || (b.kind == blockNotice && b.noticeDetail != "") {
			b.cacheValid = false
		}
	}
}

// addUser appends a user block.
func (t *transcript) addUser(text string) {
	t.touch()
	t.blocks = append(t.blocks, &block{kind: blockUser, text: text})
}

// beginAssistant starts a new (empty) streaming assistant block.
func (t *transcript) beginAssistant() {
	t.touch()
	t.blocks = append(t.blocks, &block{kind: blockAssistant})
	t.streamingIdx = len(t.blocks) - 1
}

// appendAssistantDelta appends streamed text to the active assistant block.
// A still-open thinking block is closed first: providers do not emit
// thinking_end at the reasoning-to-answer transition (the accumulator only
// sends thinking_end during its finalize pass), so the text delta itself is
// the signal that thinking finished.
func (t *transcript) appendAssistantDelta(delta string) {
	if t.streamingIdx < 0 || t.streamingIdx >= len(t.blocks) || t.blocks[t.streamingIdx].kind != blockAssistant {
		t.endThinking()
		t.beginAssistant()
	}
	b := t.blocks[t.streamingIdx]
	b.text += delta
	b.cacheValid = false
	t.touch()
}

// beginThinking starts a new (empty) streaming thinking block. An empty
// assistant block opened by message_start is removed first so it doesn't
// linger above the thinking block when reasoning precedes the reply text.
func (t *transcript) beginThinking() {
	t.touch()
	if t.streamingIdx >= 0 && t.streamingIdx == len(t.blocks)-1 {
		if b := t.blocks[t.streamingIdx]; b.kind == blockAssistant && strings.TrimSpace(b.text) == "" {
			t.blocks = t.blocks[:t.streamingIdx]
		}
	}
	t.railFrame = 0
	t.blocks = append(t.blocks, &block{kind: blockThinking, thinkStart: time.Now(), thinkTimed: true})
	t.streamingIdx = len(t.blocks) - 1
}

// appendThinkingDelta appends streamed reasoning to the active thinking block.
// The block is created on demand so deltas arriving without a start event
// still render.
func (t *transcript) appendThinkingDelta(delta string) {
	if t.streamingIdx < 0 || t.streamingIdx >= len(t.blocks) || t.blocks[t.streamingIdx].kind != blockThinking {
		t.beginThinking()
	}
	b := t.blocks[t.streamingIdx]
	b.text += delta
	b.cacheValid = false
	t.touch()
}

// endThinking finalizes the current thinking block, removing it if it never
// received text (mirrors endAssistant). A completed block collapses to its
// "✻ Thought" header until expanded.
func (t *transcript) endThinking() {
	t.touch()
	if t.streamingIdx >= 0 && t.streamingIdx < len(t.blocks) {
		b := t.blocks[t.streamingIdx]
		if b.kind == blockThinking {
			b.done = true
			if b.thinkTimed && !b.thinkStart.IsZero() {
				b.thinkDur = time.Since(b.thinkStart)
			}
			b.cacheValid = false
			if strings.TrimSpace(b.text) == "" {
				t.blocks = append(t.blocks[:t.streamingIdx], t.blocks[t.streamingIdx+1:]...)
			}
		}
	}
	t.streamingIdx = -1
}

// endAssistant finalizes the current assistant block. If it never received any
// text (a tool-only turn), it is removed to avoid an empty gap. An active
// thinking block is finalized too: a response can end mid-reasoning (abort,
// provider error) without a thinking_end event or any text delta, and leaving
// the block unfinished would render "✻ Thinking…" forever.
func (t *transcript) endAssistant() {
	t.touch()
	if t.streamingIdx >= 0 && t.streamingIdx < len(t.blocks) {
		b := t.blocks[t.streamingIdx]
		if b.kind == blockThinking {
			t.endThinking()
			return
		}
		if b.kind == blockAssistant && strings.TrimSpace(b.text) == "" {
			t.blocks = append(t.blocks[:t.streamingIdx], t.blocks[t.streamingIdx+1:]...)
		}
	}
	t.streamingIdx = -1
}

// addErrorText appends a standalone error line (e.g. aborted / stop reason).
func (t *transcript) addErrorText(text string) {
	t.touch()
	t.blocks = append(t.blocks, &block{kind: blockError, text: text})
}

// addNotice appends a muted system-notice block (e.g. compaction summary).
func (t *transcript) addNotice(text string) {
	t.touch()
	t.blocks = append(t.blocks, &block{kind: blockNotice, text: text})
}

// addCompletionNotice appends an expandable notice for a system-generated
// subagent completion. It is never rendered as human input.
func (t *transcript) addCompletionNotice(text string) {
	t.touch()
	headline := "◆ Subagent finished"
	for _, line := range strings.Split(text, "\n") {
		if strings.HasPrefix(line, "Subagent task ") {
			headline = "◆ " + strings.TrimSuffix(line, ".")
			break
		}
	}
	t.blocks = append(t.blocks, &block{kind: blockNotice, text: headline, noticeDetail: strings.TrimSpace(text)})
}

// addRetryNotice appends a retry notice whose underlying provider error is
// revealed with the global ctrl+o expand toggle.
func (t *transcript) addRetryNotice(text, detail string) {
	t.touch()
	t.blocks = append(t.blocks, &block{kind: blockNotice, text: text, noticeDetail: strings.TrimSpace(detail)})
}

// startTool appends a tool block in the pending state.
func (t *transcript) startTool(callID, name string, args map[string]any) {
	t.touch()
	t.blocks = append(t.blocks, &block{
		kind:       blockTool,
		toolCallID: callID,
		toolName:   name,
		toolArgs:   args,
		toolDiff:   proposalDiff(name, args),
		toolStart:  time.Now(),
		toolTimed:  true,
		toolModel:  subagentModelArg(name, args),
	})
}

// subagentModelArg returns the explicit model override of a subagent call.
func subagentModelArg(name string, args map[string]any) string {
	if name != subagent.ToolName {
		return ""
	}
	return strings.TrimSpace(toolArg(args, "model"))
}

// subagentModel extracts the model id from a subagent result's details. The
// background path returns subagent.AckDetails; the synchronous Execute path
// returns subagent.Details; resumed history carries either as a decoded map.
func subagentModel(details any) string {
	switch d := details.(type) {
	case subagent.Details:
		return d.Model
	case *subagent.Details:
		if d != nil {
			return d.Model
		}
	case subagent.AckDetails:
		return d.Model
	case *subagent.AckDetails:
		if d != nil {
			return d.Model
		}
	case map[string]any:
		s, _ := d["model"].(string)
		return s
	}
	return ""
}

// endTool records the result on the matching tool block.
func (t *transcript) endTool(callID string, result *types.ToolResult, isError bool) {
	b := t.findTool(callID)
	if b == nil {
		return
	}
	t.touch()
	b.toolDone = true
	b.toolErr = isError
	b.toolOutput = resultText(result)
	if b.toolName == subagent.ToolName && result != nil {
		if m := subagentModel(result.Details); m != "" {
			b.toolModel = m
		}
	}
	if b.toolTimed && !b.toolStart.IsZero() {
		b.toolDur = time.Since(b.toolStart)
	}
	b.cacheValid = false
}

func (t *transcript) findTool(callID string) *block {
	for i := len(t.blocks) - 1; i >= 0; i-- {
		if t.blocks[i].kind == blockTool && t.blocks[i].toolCallID == callID {
			return t.blocks[i]
		}
	}
	return nil
}

// render produces the full transcript content string wrapped at width. Blocks
// are separated by a blank line (pi's Spacer(1)). Thinking blocks are omitted
// entirely when thinking is hidden, so no stray separators remain. Runs of
// consecutive completed reads fold into one summary line (kj's folded reads).
func (t *transcript) render(width int) string {
	var sb strings.Builder
	for i := 0; i < len(t.blocks); i++ {
		b := t.blocks[i]
		if b.kind == blockThinking && !t.showThinking {
			continue
		}
		var out string
		// Grouping applies in the collapsed view only: ctrl+o restores the
		// individual tool blocks with their output previews. Reads of the same
		// path stay separate, as they did in the old read-only fold.
		if group := t.groupAt(i); group != nil {
			out = t.renderToolGroup(group, width)
			i = group.end
		} else {
			out = t.renderBlock(b, width)
		}
		if sb.Len() > 0 {
			sb.WriteByte('\n')
		}
		sb.WriteString(out)
		sb.WriteByte('\n')
	}
	return sb.String()
}

func (t *transcript) renderBlock(b *block, width int) string {
	// Only pending tool rows carry the animation frame in their cache key;
	// completed blocks stay cached across spinner ticks.
	frame := 0
	if t.animations && b.kind == blockTool && !b.toolDone {
		frame = t.animFrame
	}
	if b.cacheValid && b.cacheWidth == width && b.cacheExpand == t.expanded && b.cacheFrame == frame {
		return b.cached
	}
	var out string
	switch b.kind {
	case blockUser:
		// User messages are plain text, not markdown. Glamour emits ANSI style
		// resets which can override the userBlock background behind the text.
		// Keep the inner text cell stable for mouse selection.
		if t.userAlign == userAlignRight && width >= chatBubbleMinWidth {
			// A chat-app bubble: sized to its content, capped at ~2/3 of the
			// viewport, then pushed to the right edge.
			maxBubble := min(chatBubbleMaxWidth, min(width-6, max(24, (width*2)/3)))
			contentWidth := 0
			for _, line := range strings.Split(b.text, "\n") {
				if n := utf8.RuneCountInString(line); n > contentWidth {
					contentWidth = n
				}
			}
			cardW := min(maxBubble, max(10, contentWidth+3))
			body := strings.TrimRight(wrapPlain(b.text, max(1, cardW-3)), "\n")
			card := t.th.userBlockRight.Width(cardW).Render(body)
			// Leave breathing room on the right: the bubble sits right of
			// centre without hugging the terminal edge.
			gap := max(4, width/6)
			out = prefixLines(card, strings.Repeat(" ", max(0, width-gap-lipgloss.Width(card))))
			break
		}
		body := strings.TrimRight(wrapPlain(b.text, max(1, width-3)), "\n")
		card := t.th.userBlock.
			Border(lipgloss.Border{Left: "┃"}, false, false, false, true).
			Padding(0, 1).
			Width(max(1, width))
		out = card.Render(body)
	case blockAssistant:
		// Assistant-only clickable URLs: bare links get OSC 8 escapes here so
		// user, tool, and notice blocks never become clickable.
		out = makeURLsClickable(indentLines(strings.TrimRight(t.md.render(b.text, max(1, width-3)), "\n"), 3))
	case blockError:
		// Provider errors often arrive as one giant line; wrap them to the
		// viewport like every other plain-text block so they never run
		// off-screen.
		out = indentLines(t.th.errorText.Render(wrapPlain(b.text, max(1, width-3))), 3)
	case blockNotice:
		out = t.renderNotice(b, width)
	case blockTool:
		out = t.renderTool(b, width)
	case blockThinking:
		out = t.renderThinking(b, width)
	}
	b.cached = out
	b.cacheWidth = width
	b.cacheExpand = t.expanded
	b.cacheFrame = frame
	b.cacheValid = true
	return out
}

// renderNotice renders a muted system notice. Retry notices carry the
// underlying provider error, collapsed behind the global ctrl+o toggle.
// Both the headline and the detail are wrapped so long single-line
// provider errors never run off-screen.
func (t *transcript) renderNotice(b *block, width int) string {
	headline := indentLines(wrapPlain(b.text, max(1, width-3)), 3)
	if b.noticeDetail == "" {
		return t.th.muted.Render(headline)
	}
	if !t.expanded {
		return t.th.muted.Render(headline) + "\n" +
			t.th.muted.Render(indentLines(wrapPlain("… (ctrl+o to expand)", max(1, width-3)), 3))
	}
	detail := indentLines(wrapPlain(b.noticeDetail, max(1, width-3)), 3)
	return t.th.muted.Render(headline) + "\n" +
		t.th.muted.Render(detail) + "\n" +
		t.th.muted.Render(indentLines(wrapPlain("(ctrl+o to collapse)", max(1, width-3)), 3))
}

// renderTool renders a status row, dim completion metadata, and an optional
// preview or full output under the two-cell icon column.
func (t *transcript) renderTool(b *block, width int) string {
	view := toolRendererFor(b.toolName)
	statusStyle := t.th.toolPending
	status := "│"
	switch {
	case !b.toolDone:
		statusStyle = t.th.toolPending
		status = t.animationGlyphFor(b.toolName)
	case b.toolErr:
		statusStyle = t.th.toolError
		status = "✗"
	default:
		statusStyle = t.th.toolSuccess
		status = view.icon
	}

	var sb strings.Builder
	sb.WriteString("   ")
	sb.WriteString(statusStyle.Render(status + " "))
	name, target := view.header(b)
	sb.WriteString(t.th.textPrimary.Bold(true).Render(name))
	if target != "" {
		// Tools whose glyph is the prompt (bash) return an empty name; avoid
		// doubling the space between the glyph and the command in that case.
		if name != "" {
			sb.WriteByte(' ')
		}
		// Wrap long targets to the viewport; continuation lines are indented
		// under the target like the metadata and output bodies.
		avail := max(1, width-toolContentIndent-len([]rune(name))-1)
		if len([]rune(target)) > avail {
			wrapped := wrapPlain(target, avail)
			lines := strings.Split(wrapped, "\n")
			for i := range lines {
				lines[i] = t.th.muted.Render(lines[i])
				if i > 0 {
					lines[i] = strings.Repeat(" ", toolContentIndent+len([]rune(name))+1) + lines[i]
				}
			}
			sb.WriteString(strings.Join(lines, "\n"))
		} else {
			sb.WriteString(t.th.muted.Render(target))
		}
	}
	if meta := view.meta(t, b); meta != "" {
		sb.WriteByte('\n')
		sb.WriteString(t.th.muted.Render(indentLines("└ "+wrapPlain(meta, max(1, width-toolContentIndent-2)), toolContentIndent)))
	}
	// Each tool owns its body: reads preview the head, bash the tail, websearch
	// a compact hit list, and edit/write a proposal diff. Renderers return a
	// fully styled body (including its leading newline) or "" when there is no
	// result to show, so the block cache stays a single opaque string.
	sb.WriteString(view.body(t, b, width))
	return sb.String()
}

// indentLines places every nonempty rendered line inside the message column.
// It leaves blank lines empty so Markdown spacing does not gain trailing cells.
func indentLines(text string, width int) string {
	if text == "" || width <= 0 {
		return text
	}
	return prefixLines(text, strings.Repeat(" ", width))
}

func prefixLines(text, prefix string) string {
	if text == "" || prefix == "" {
		return text
	}
	lines := strings.Split(text, "\n")
	for i, line := range lines {
		if line != "" {
			lines[i] = prefix + line
		}
	}
	return strings.Join(lines, "\n")
}

// wrapPlain reflows plain (non-markdown) text to the viewport width so long
// lines wrap instead of running off-screen. Unlike markdown, which glamour
// reflows, thinking bodies, errors, notices, and tool output are raw strings.
// wordwrap breaks on whitespace but leaves unbroken runs (a 300-char token
// blob, minified JSON) intact, so overlong words are hard-split to width.
func wrapPlain(text string, width int) string {
	if width <= 0 {
		return text
	}
	wrapped := wordwrap.String(strings.TrimRight(text, "\n"), width)
	lines := strings.Split(wrapped, "\n")
	changed := false
	for i, line := range lines {
		if len([]rune(line)) > width {
			lines[i] = splitRunes(line, width)
			changed = true
		}
	}
	if !changed {
		return wrapped
	}
	return strings.Join(lines, "\n")
}

// splitRunes hard-splits an unbroken line into width-sized chunks.
func splitRunes(line string, width int) string {
	runes := []rune(line)
	var sb strings.Builder
	for len(runes) > width {
		sb.WriteString(string(runes[:width]))
		sb.WriteByte('\n')
		runes = runes[width:]
	}
	sb.WriteString(string(runes))
	return sb.String()
}

// toolMetaLine builds the dim "└ …" metadata shown under a completed tool
// header (kj's formatToolResultMetadata + withDuration): elapsed time, plus a
// result-size summary derived from the output.
func (t *transcript) toolMetaLine(b *block) string {
	return t.toolMetaWith(b, nil)
}

// toolMetaWith is toolMetaLine with tool-specific parts prepended. Per-tool
// renderers use it to surface facts only that tool knows (offsets, edit count,
// diff stats, result count) without rebuilding the shared metadata row.
func (t *transcript) toolMetaWith(b *block, extra []string) string {
	if !b.toolDone {
		return ""
	}
	if b.toolErr {
		return t.th.toolError.Render("error")
	}
	parts := append([]string(nil), extra...)
	if b.toolModel != "" {
		parts = append(parts, truncateDots(b.toolModel, 32))
	}
	if b.toolTimed && b.toolDur > 0 {
		parts = append(parts, formatToolDuration(b.toolDur))
	}
	if body := strings.TrimRight(b.toolOutput, "\n"); body != "" {
		lines := strings.Count(body, "\n") + 1
		if lines > 1 {
			parts = append(parts, fmt.Sprintf("%d lines", lines))
		}
		parts = append(parts, formatByteCount(len(body)))
	}
	if len(parts) == 0 {
		return ""
	}
	return t.th.muted.Render(strings.Join(parts, " · "))
}

// formatToolDuration renders an elapsed tool run kj-style: whole milliseconds
// under a second (avoids float-rounding artifacts like 0.35→"0.3s"), tenths
// of a second under ten seconds, whole seconds under a minute, and the Go
// "NmNs" form above.
func formatToolDuration(d time.Duration) string {
	if d < time.Millisecond {
		return "0ms"
	}
	switch {
	case d >= time.Minute:
		return fmt.Sprintf("%dm%ds", int(d/time.Minute), int((d%time.Minute)/time.Second))
	case d >= 10*time.Second:
		return fmt.Sprintf("%ds", int(d/time.Second))
	case d >= time.Second:
		return fmt.Sprintf("%.1fs", float64(d)/float64(time.Second))
	default:
		return fmt.Sprintf("%dms", d.Milliseconds())
	}
}

// formatByteCount renders a byte count kj-style: raw bytes under 1 KB,
// one-decimal KB/MB above.
func formatByteCount(n int) string {
	switch {
	case n < 1024:
		return fmt.Sprintf("%d B", n)
	case n < 1024*1024:
		return fmt.Sprintf("%.1f KB", float64(n)/1024)
	default:
		return fmt.Sprintf("%.1f MB", float64(n)/(1024*1024))
	}
}

// thinkTokens estimates reasoning tokens for the live thinking header using
// the same chars-per-token heuristic as context estimation (see
// internal/agent/compaction EstimateMessageTokens). It is display-only:
// providers do not report per-delta usage while streaming, so we approximate
// from the accumulated thinking text.
func thinkTokens(text string) int {
	n := utf8.RuneCountInString(text)
	if n == 0 {
		return 0
	}
	return (n + 3) / 4
}

// thoughtRail is a faint dotted column. Tool rows use │ (pending) and the
// per-tool glyphs, so reasoning never borrows the tool status vocabulary.
const thoughtRail = "┊"

// liveThinkingLines caps the streaming reasoning window. Reasoning can run for
// pages; live blocks scroll the newest rows through a fixed four-row window
// (the completed block keeps everything behind its expand hint).
const liveThinkingLines = 4

// renderThoughtLines paints wrapped reasoning text behind a dotted rail. The
// rail uses the faint token while the body stays muted, giving thinking a
// quiet texture instead of the solid border of a tool card.
func (t *transcript) renderThoughtLines(text string, width int) string {
	return t.renderThoughtLinesAt(text, width, -1)
}

// renderThoughtLinesAt is renderThoughtLines with the streaming highlight on
// row head (-1 for none). Only that one rail cell's color changes, so the walk
// never reflows the column or the wrapped body.
func (t *transcript) renderThoughtLinesAt(text string, width, head int) string {
	return t.renderThoughtRowLines(strings.Split(wrapPlain(text, max(1, width-5)), "\n"), head)
}

// renderThoughtRowLines paints already-wrapped reasoning rows behind the rail.
// A blank row keeps its rail cell, so paragraph gaps in the reasoning never cut
// the column into pieces — the rail always reads as one connected line.
func (t *transcript) renderThoughtRowLines(lines []string, head int) string {
	rail := t.th.thoughtRail.Render("   " + thoughtRail)
	railPad := t.th.thoughtRail.Render("   " + thoughtRail + " ")
	headRail := t.th.accent.Render("   " + thoughtRail)
	headPad := t.th.accent.Render("   " + thoughtRail + " ")
	out := make([]string, len(lines))
	for i, line := range lines {
		lit := i == head
		if line == "" {
			if lit {
				out[i] = headRail
			} else {
				out[i] = rail
			}
			continue
		}
		prefix := railPad
		if lit {
			prefix = headPad
		}
		out[i] = prefix + t.th.muted.Render(line)
	}
	return strings.Join(out, "\n")
}

// advanceThinkingRail steps the streaming reasoning highlight down one row.
// Only blocks that are still streaming are invalidated: completed reasoning
// keeps its cached render, so a finished transcript costs nothing per tick.
// The head moves every other tick so a row stays lit long enough to read.
func (t *transcript) advanceThinkingRail() {
	t.railFrame++
	if !t.showThinking {
		return
	}
	live := false
	for _, b := range t.blocks {
		if b.kind == blockThinking && !b.done {
			b.cacheValid = false
			live = true
		}
	}
	if live {
		t.touch()
	}
}

// thinkingOpen reports whether a block's body is shown. The global ctrl+o
// toggle wins, then an explicit click, then the default: live reasoning stays
// open (that is what makes the walking rail visible) and finished reasoning
// folds down to its header.
func (t *transcript) thinkingOpen(b *block) bool {
	if t.expanded {
		return true
	}
	if b.thinkUserSet {
		return b.thinkOpen
	}
	return !b.done
}

// toggleThinkingBlock flips a single thinking block open/closed from a click
// on its header row. The global ctrl+o toggle still expands every block.
func (t *transcript) toggleThinkingBlock(b *block) {
	if b == nil || b.kind != blockThinking {
		return
	}
	t.touch()
	b.thinkOpen = !t.thinkingOpen(b)
	b.thinkUserSet = true
	b.cacheValid = false
}

// renderThinking renders an accent-highlighted label only — no glyph, fill, or
// border — followed by a faint dotted reasoning rail. A streaming block tails
// its newest liveThinkingLines rows; a finished block shows its first line
// until clicked (or ctrl+o), which reveals the whole body.
func (t *transcript) renderThinking(b *block, width int) string {
	label := "Thought"
	var meta string
	if !b.done {
		label = "Thinking (reasoning..)"
		if n := thinkTokens(b.text); n > 0 {
			unit := "tokens"
			if n == 1 {
				unit = "token"
			}
			meta = fmt.Sprintf(" · %d %s", n, unit)
		}
	} else if b.thinkTimed {
		meta = " · " + formatThinkDur(b.thinkDur)
	}

	var sb strings.Builder
	sb.WriteString("   ")
	sb.WriteString(t.th.accent.Render(label))
	sb.WriteString(t.th.muted.Render(meta))

	body := strings.TrimRight(b.text, "\n")
	if body == "" {
		return sb.String()
	}
	lines := strings.Split(wrapPlain(body, max(1, width-5)), "\n")
	open := t.thinkingOpen(b)
	// The live highlight walks the rows the reader can actually see. A collapsed
	// block shows one body row, so the head parks there instead of flickering
	// between the preview and the "more lines" hint.
	head := -1
	shown := lines
	if !open && len(lines) > 1 {
		shown = lines[:1]
	} else if !b.done && !t.expanded && len(lines) > liveThinkingLines {
		// Streaming tails its newest rows: the window scrolls up as reasoning
		// arrives instead of pushing the rest of the transcript down a page.
		shown = lines[len(lines)-liveThinkingLines:]
	}
	if !b.done {
		head = (t.railFrame / 2) % max(1, len(shown))
	}
	sb.WriteByte('\n')
	sb.WriteString(t.renderThoughtRowLines(shown, head))
	if !open && len(lines) > 1 {
		sb.WriteByte('\n')
		sb.WriteString(t.renderThoughtLines(fmt.Sprintf("⋯ %d more lines, click to expand", len(lines)-1), width))
	} else if b.done && len(lines) > 1 {
		hint := "⋯ (click to collapse)"
		if t.expanded {
			hint = "⋯ (ctrl+o to collapse)"
		}
		sb.WriteByte('\n')
		sb.WriteString(t.renderThoughtLines(hint, width))
	}
	return sb.String()
}

// formatThinkDur renders an elapsed thinking duration for the completed
// header: whole seconds below a minute, Go duration form ("1m30s") above.
func formatThinkDur(d time.Duration) string {
	if d < 0 {
		d = 0
	}
	secs := int64(d.Round(time.Second).Seconds())
	if secs < 1 {
		secs = 1
	}
	if secs < 60 {
		return fmt.Sprintf("%ds", secs)
	}
	return (time.Duration(secs) * time.Second).String()
}

// diffLine is one display line in a proposal-style unified diff.
type diffLine struct {
	prefix byte
	text   string
}

const diffPreviewLines = 8

// proposalDiff turns edit/write tool arguments into a Git-style diff without
// reading the filesystem. A write is deliberately represented as a new file:
// it is a preview of the requested content, not a claim about prior contents.
func proposalDiff(name string, args map[string]any) []diffLine {
	path := toolArg(args, "path")
	if path == "" {
		path = toolArg(args, "file_path")
	}
	if path == "" {
		return nil
	}
	newPath := "b/" + strings.TrimPrefix(strings.ReplaceAll(path, "\\", "/"), "./")

	switch name {
	case "write":
		content, ok := args["content"].(string)
		if !ok {
			return nil
		}
		lines := []diffLine{{text: "--- /dev/null"}, {text: "+++ " + newPath}, {text: "@@"}}
		return append(lines, prefixedDiffLines('+', content)...)
	case "edit":
		rawEdits, ok := args["edits"].([]any)
		if !ok {
			return nil
		}
		lines := []diffLine{{text: "--- a/" + strings.TrimPrefix(strings.ReplaceAll(path, "\\", "/"), "./")}, {text: "+++ " + newPath}}
		for _, raw := range rawEdits {
			edit, ok := raw.(map[string]any)
			if !ok {
				continue
			}
			oldText, oldOK := edit["oldText"].(string)
			newText, newOK := edit["newText"].(string)
			if !oldOK || !newOK {
				continue
			}
			lines = append(lines, prefixedDiffLines('-', oldText)...)
			lines = append(lines, prefixedDiffLines('+', newText)...)
		}
		if len(lines) == 2 {
			return nil
		}
		return lines
	default:
		return nil
	}
}

func toolArg(args map[string]any, key string) string {
	if args == nil {
		return ""
	}
	s, _ := args[key].(string)
	return s
}

func prefixedDiffLines(prefix byte, text string) []diffLine {
	// strings.Split intentionally retains a final empty line: an added or
	// removed trailing newline is meaningful in this compact preview.
	parts := strings.Split(text, "\n")
	lines := make([]diffLine, len(parts))
	for i, part := range parts {
		lines[i] = diffLine{prefix: prefix, text: part}
	}
	return lines
}

// renderDiff applies Git-like line coloring and the transcript's global
// ctrl+o preview limit. File headers and hunk markers are always retained.
func (t *transcript) renderDiff(lines []diffLine, width int) string {
	_ = width // retained for call-site compatibility; diff rows are text-colored only.
	visible := lines
	hidden := 0
	if !t.expanded {
		changeCount := 0
		visible = make([]diffLine, 0, len(lines))
		for _, line := range lines {
			if line.prefix != 0 {
				if changeCount >= diffPreviewLines {
					hidden++
					continue
				}
				changeCount++
			}
			visible = append(visible, line)
		}
	}

	var sb strings.Builder
	for i, line := range visible {
		if i > 0 {
			sb.WriteByte('\n')
		}
		text := line.text
		if line.prefix != 0 {
			text = string(line.prefix) + text
		}
		// Diff rows sit two cells right so they line up under the metadata
		// line with the indented body text above.
		text = "  " + text
		switch {
		case line.prefix == '+':
			sb.WriteString(t.th.diffAdd.Render(text))
		case line.prefix == '-':
			sb.WriteString(t.th.diffRemove.Render(text))
		case strings.HasPrefix(line.text, "@@"):
			sb.WriteString(t.th.diffHunk.Render(text))
		default:
			sb.WriteString(t.th.diffMeta.Render(text))
		}
	}
	if hidden > 0 {
		sb.WriteByte('\n')
		sb.WriteString(t.th.muted.Render(fmt.Sprintf("… (%d more changed lines, ctrl+o to expand)", hidden)))
	} else if t.expanded && len(lines) > diffPreviewLines {
		sb.WriteByte('\n')
		sb.WriteString(t.th.muted.Render("(ctrl+o to collapse)"))
	}
	return sb.String()
}

// toolHeaderParts splits the one-line summary into a bold tool name and a
// dim target, echoing pi/kj's forms:
//
//	read path[:range]      → ("read", "path[:range]")
//	edit path              → ("edit", "path")
//	write path             → ("write", "path")
//	$ <cmd>                → ("$", "<cmd>")
//	<name> {json args}     → ("<name>", "{json args}")
func (t *transcript) toolHeaderParts(b *block) (name, target string) { return toolHeaderParts(b) }

func toolHeaderParts(b *block) (name, target string) {
	name = b.toolName
	arg := func(k string) string {
		if b.toolArgs == nil {
			return ""
		}
		if v, ok := b.toolArgs[k]; ok {
			if s, ok := v.(string); ok {
				return s
			}
		}
		return ""
	}
	pathArg := func() string {
		if p := arg("path"); p != "" {
			return p
		}
		return arg("file_path")
	}
	switch name {
	case "read", "edit", "write":
		return name, pathArg()
	case "bash":
		cmd := arg("command")
		if cmd == "" {
			cmd = arg("cmd")
		}
		return "$", firstLine(cmd)
	case "subagent":
		// The prompt is a full task brief; show only a truncated one-line
		// preview in the header.
		return name, truncateDots(strings.Join(strings.Fields(arg("prompt")), " "), 100)
	case "websearch":
		return name, truncateDots(strings.Join(strings.Fields(arg("query")), " "), 100)
	default:
		if len(b.toolArgs) == 0 {
			return name, ""
		}
		raw, _ := json.Marshal(b.toolArgs)
		return name, string(raw)
	}
}

// toolGroup is a run of consecutive non-failed tool calls that render as one
// summary row. A pending call may join a group so the header can carry its
// spinner; failed calls still break the run and keep their red row.
type toolGroup struct {
	start int
	end   int // inclusive index of the last block in the run
}

// groupAt returns the group starting at i, or nil. Repeated reads of one path
// break the run (polling and retries remain visible individually), matching the
// legacy read-fold rule. ctrl+o expands groups back into individual calls.
func (t *transcript) groupAt(i int) *toolGroup {
	if !t.groupTools || t.expanded || i < 0 || i >= len(t.blocks) {
		return nil
	}
	first := t.blocks[i]
	if first.kind != blockTool || first.toolErr {
		return nil
	}
	group := &toolGroup{start: i, end: i}
	seenPaths := map[string]struct{}{}
	if first.toolName == "read" {
		seenPaths[t.readPath(first)] = struct{}{}
	}
	for j := i + 1; j < len(t.blocks); j++ {
		b := t.blocks[j]
		if b.kind != blockTool || b.toolErr {
			break
		}
		if b.toolName == "read" {
			path := t.readPath(b)
			if _, duplicate := seenPaths[path]; duplicate {
				break
			}
			seenPaths[path] = struct{}{}
		}
		group.end = j
	}
	if group.end == group.start {
		return nil
	}
	return group
}

// readPath extracts the path argument of a read call.
func (t *transcript) readPath(b *block) string {
	if p := toolArg(b.toolArgs, "path"); p != "" {
		return p
	}
	return toolArg(b.toolArgs, "file_path")
}

// resultText flattens a ToolResult's content into text for display.
func resultText(r *types.ToolResult) string {
	if r == nil {
		return ""
	}
	var parts []string
	for _, c := range r.Content {
		switch c.Type {
		case types.ContentText:
			parts = append(parts, c.Text)
		case types.ContentImage:
			parts = append(parts, "[image]")
		}
	}
	return strings.Join(parts, "\n")
}

// truncateDots shortens s to at most n runes, ending in "..." when cut.
func truncateDots(s string, n int) string {
	r := []rune(s)
	if n <= 3 || len(r) <= n {
		return s
	}
	return string(r[:n-3]) + "..."
}

func firstLine(s string) string {
	if i := strings.IndexByte(s, '\n'); i >= 0 {
		return s[:i] + " …"
	}
	return s
}

func max(a, b int) int {
	if a > b {
		return a
	}
	return b
}
