package tui

import (
	"fmt"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/mattn/go-runewidth"
	"github.com/rivo/uniseg"
)

// Composer-local text selection.
//
// The composer used to have no mouse selection of its own: the legacy path
// routed composer rows to hitBelow (focus only) and the kit shell swallowed
// the press, so a drag that started in the composer fell through to the
// transcript selection machinery and copied rendered terminal text instead
// of the prompt being typed. This file gives the composer its own selection
// in prompt-byte coordinates (offsets into input.Value()), independent of
// the transcript's cell coordinates. A drag that starts in the composer
// copies only the typed prompt; transcript selection is unchanged.

type composerSelection struct {
	// anchor and current are byte offsets (boundaries) into the prompt.
	// The covered range is [min, max) — unlike the transcript selection,
	// whose end cell is inclusive.
	anchor  int
	current int
	dragged bool
	// kept marks a multi-click selection whose highlight persists after the
	// release until the next press, mirroring the transcript behavior.
	kept bool
}

func normalizeByteRange(a, b int) (int, int) {
	if a < b {
		return a, b
	}
	return b, a
}

// composerGeometry describes where the editable prompt text sits inside the
// rendered composer block: firstRow is the block row of the first textarea
// row, col0 the block column of the first text cell.
type composerGeometry struct {
	firstRow int
	col0     int
}

// composerGeomFor returns the geometry of the composer as rendered at the
// given block width. Legacy renders at the terminal width; the kit shell
// renders at the prompt column width.
func (m *model) composerGeomFor(blockWidth int) composerGeometry {
	if m.promptStyle == promptBoxed {
		// One top border row; the first content row is "│ > " before the text.
		return composerGeometry{firstRow: 1, col0: 4}
	}
	if m.promptStyle == promptRuled {
		return composerGeometry{firstRow: 1, col0: ansi.StringWidth(ruledPrompt)}
	}
	padding := 2
	if blockWidth < 44 {
		padding = 1
	}
	// One accent column, then the padded surface.
	return composerGeometry{firstRow: 1, col0: 1 + padding}
}

// composerTextWidth is the textarea's wrap width at the given block width,
// mirroring KitSetComposerWidth: the default style reserves the accent
// column and both paddings; the ruled style reserves only the prompt.
func (m *model) composerTextWidth(blockWidth int) int {
	if m.promptStyle == promptBoxed {
		return max(1, blockWidth-8)
	}
	if m.promptStyle == promptRuled {
		return max(1, blockWidth-ansi.StringWidth(ruledPrompt))
	}
	padding := 2
	if blockWidth < 44 {
		padding = 1
	}
	return max(1, blockWidth-1-2*padding)
}

type composerDisplayLine struct {
	lo, hi int // byte range [lo, hi) in the prompt value
}

// composerDisplayLines maps every visible rendered textarea row to the
// prompt byte range it paints. A row is one soft-wrapped segment of one
// logical line. Segments keep their trailing spaces exactly as the
// textarea's wrap produces them; the final segment of a logical line
// carries one synthetic trailing space (the wrap's end-of-line marker),
// trimmed from its byte end. The visible window follows the textarea
// viewport: rows [ScrollYOffset, ScrollYOffset+Height).
func (m *model) composerDisplayLines(value string, blockWidth int) []composerDisplayLine {
	textW := m.composerTextWidth(blockWidth)
	logical := strings.Split(value, "\n")
	out := make([]composerDisplayLine, 0, len(logical))
	base := 0 // byte offset of the current logical line in value
	for _, line := range logical {
		runes := []rune(line)
		segs := wrapPromptLine(runes, textW)
		for si, seg := range segs {
			end := seg.end
			if si == len(segs)-1 {
				end-- // drop the synthetic end-of-line space
			}
			lo := base + runeByteOffset(runes, seg.start)
			hi := base + runeByteOffset(runes, end)
			out = append(out, composerDisplayLine{lo: lo, hi: max(lo, hi)})
		}
		base += len(line) + 1 // + newline; the last line's +1 is never read
	}
	off := m.input.ScrollYOffset()
	if off < 0 {
		off = 0
	}
	if off > len(out) {
		off = len(out)
	}
	out = out[off:]
	if h := m.input.Height(); h > 0 && len(out) > h {
		out = out[:h]
	}
	return out
}

// wrapSeg is one soft-wrapped segment as rune indices into its logical
// line. end is exclusive and, for the last segment of a line, includes the
// synthetic trailing space the textarea's wrap appends.
type wrapSeg struct {
	start, end int
	width      int // display width of the segment's runes
}

func (s *wrapSeg) appendRunes(rs []rune) {
	s.end += len(rs)
	s.width += widthOf(rs)
}

// appendSpaces mirrors the textarea wrap, which counts whitespace runes
// and paints that many plain spaces.
func (s *wrapSeg) appendSpaces(n int) {
	s.end += n
	s.width += n
}

// wrapPromptLine replays bubbles/v2 textarea's wrap() word-wrap over one
// logical line, returning its soft-wrapped segments in order.
func wrapPromptLine(runes []rune, width int) []wrapSeg {
	if width <= 0 {
		width = 1
	}
	var (
		segs   []wrapSeg
		seg    wrapSeg
		word   []rune
		spaces int
	)
	for _, r := range runes {
		if unicode.IsSpace(r) {
			spaces++
		} else {
			word = append(word, r)
		}
		if spaces > 0 {
			if seg.width+widthOf(word)+spaces > width {
				segs = append(segs, seg)
				seg = wrapSeg{start: seg.end}
				seg.appendRunes(word)
				seg.appendSpaces(spaces)
			} else {
				seg.appendRunes(word)
				seg.appendSpaces(spaces)
			}
			word, spaces = nil, 0
		} else {
			lastCharLen := runewidth.RuneWidth(word[len(word)-1])
			if widthOf(word)+lastCharLen > width {
				if seg.width > 0 {
					segs = append(segs, seg)
					seg = wrapSeg{start: seg.end}
				}
				seg.appendRunes(word)
				word = nil
			}
		}
	}
	if seg.width+widthOf(word)+spaces >= width {
		segs = append(segs, seg)
		seg = wrapSeg{start: seg.end}
		seg.appendRunes(word)
		seg.appendSpaces(spaces + 1)
		segs = append(segs, seg)
	} else {
		seg.appendRunes(word)
		seg.appendSpaces(spaces + 1)
		segs = append(segs, seg)
	}
	return segs
}

func widthOf(rs []rune) int { return uniseg.StringWidth(string(rs)) }

// runeByteOffset converts a rune index within line to a byte offset.
func runeByteOffset(line []rune, idx int) int {
	if idx <= 0 {
		return 0
	}
	if idx > len(line) {
		idx = len(line)
	}
	return len(string(line[:idx]))
}

// byteToRuneIdx converts a byte offset in s to the index of the rune
// holding it (clamped to [0, rune count]).
func byteToRuneIdx(s string, off int) int {
	if off <= 0 {
		return 0
	}
	if off >= len(s) {
		return len([]rune(s))
	}
	n, i := 0, 0
	for i < len(s) {
		_, size := utf8.DecodeRuneInString(s[i:])
		if i+size > off {
			break
		}
		i += size
		n++
	}
	return n
}

// composerOffsetAt maps a composer-block cell (row, col relative to the
// block's top-left) to the prompt byte boundary at that cell. A cell in
// the left half of a wide rune maps to its start, in the right half to
// its end. Rows outside the text rows clamp to the nearest text row, so
// drags that leave the text keep extending to the prompt edges.
func (m *model) composerOffsetAt(row, col, blockWidth int) int {
	value := m.input.Value()
	if value == "" {
		return 0
	}
	geom := m.composerGeomFor(blockWidth)
	lines := m.composerDisplayLines(value, blockWidth)
	if len(lines) == 0 {
		return 0
	}
	displayRow := row - geom.firstRow
	if displayRow < 0 {
		displayRow = 0
	}
	if displayRow >= len(lines) {
		return lines[len(lines)-1].hi
	}
	line := lines[displayRow]
	cell := col - geom.col0
	if cell < 0 {
		return line.lo
	}
	bound, pos := line.lo, 0
	for _, r := range value[line.lo:line.hi] {
		w := runewidth.RuneWidth(r)
		if w <= 0 {
			w = 1
		}
		if cell < pos+w {
			if (cell-pos)*2 < w {
				return bound
			}
			return bound + utf8.RuneLen(r)
		}
		pos += w
		bound += utf8.RuneLen(r)
	}
	return line.hi
}

// trackComposerClick advances the composer multi-click counter (double =
// word, triple = paragraph), mirroring the transcript's trackClick but
// keyed on prompt byte offsets so composer presses never disturb
// transcript multi-click state.
func (m *model) trackComposerClick(offset int) {
	now := time.Now()
	near := offset - m.composerClickAtOff
	if near < 0 {
		near = -near
	}
	if now.Sub(m.composerClickAt) < multiClickTimeout && near <= 1 {
		m.composerClickCount++
	} else {
		m.composerClickCount = 1
	}
	m.composerClickAt = now
	m.composerClickAtOff = offset
}

// composerWordRange grows offset to its word boundaries in the prompt,
// using the transcript's word rules (identifiers, paths, URLs as one
// unit). The returned end is exclusive.
func composerWordRange(value string, offset int) (int, int, bool) {
	runes := []rune(value)
	ri := byteToRuneIdx(value, offset)
	if ri >= len(runes) {
		ri = len(runes) - 1
	}
	if ri < 0 || !isWordRune(runes[ri]) {
		return 0, 0, false
	}
	start, end := ri, ri
	for start > 0 && isWordRune(runes[start-1]) {
		start--
	}
	for end+1 < len(runes) && isWordRune(runes[end+1]) {
		end++
	}
	return runeByteOffset(runes, start), runeByteOffset(runes, end+1), true
}

// composerParagraphRange grows offset to its blank-line-delimited
// paragraph. The returned end is exclusive.
func composerParagraphRange(value string, offset int) (int, int, bool) {
	lines := strings.Split(value, "\n")
	ri := byteToRuneIdx(value, offset)
	row, cum := len(lines)-1, 0
	for i, line := range lines {
		n := len([]rune(line))
		if ri <= cum+n {
			row = i
			break
		}
		cum += n + 1
	}
	if strings.TrimSpace(lines[row]) == "" {
		return 0, 0, false
	}
	start, end := row, row
	for start > 0 && strings.TrimSpace(lines[start-1]) != "" {
		start--
	}
	for end+1 < len(lines) && strings.TrimSpace(lines[end+1]) != "" {
		end++
	}
	lo := 0
	for i := 0; i < start; i++ {
		lo += len(lines[i]) + 1
	}
	hi := lo
	for i := start; i <= end; i++ {
		hi += len(lines[i])
		if i < end {
			hi++ // newline
		}
	}
	return lo, hi, true
}

// composerSelectedText is the prompt slice the selection covers.
func composerSelectedText(value string, sel composerSelection) string {
	lo, hi := normalizeByteRange(sel.anchor, sel.current)
	lo = max(0, min(lo, len(value)))
	hi = max(lo, min(hi, len(value)))
	return value[lo:hi]
}

// composerSelectionPaint returns the prompt byte range to highlight, or
// ok=false when there is nothing to paint. The end is exclusive, matching
// the selection's own convention.
func (m *model) composerSelectionPaint() (int, int, bool) {
	sel := m.composerSel
	if sel == nil || !sel.dragged {
		return 0, 0, false
	}
	lo, hi := normalizeByteRange(sel.anchor, sel.current)
	return lo, hi, hi > lo
}

// paintComposerSelection overlays the composer selection style on the
// rendered composer block's text rows without disturbing other cells.
// Chrome rows (blank top, label, bottom cap) are never highlighted.
func (m *model) paintComposerSelection(content string, blockWidth int) string {
	lo, hi, ok := m.composerSelectionPaint()
	if !ok {
		return content
	}
	value := m.input.Value()
	geom := m.composerGeomFor(blockWidth)
	display := m.composerDisplayLines(value, blockWidth)
	lines := strings.Split(content, "\n")
	for i, dl := range display {
		row := geom.firstRow + i
		if row < 0 || row >= len(lines) {
			continue
		}
		start := max(lo, dl.lo)
		end := min(hi, dl.hi)
		if end <= start {
			continue
		}
		from := geom.col0 + ansi.StringWidth(value[dl.lo:start])
		to := geom.col0 + ansi.StringWidth(value[dl.lo:end])
		if to > from && to <= ansi.StringWidth(ansi.Strip(lines[row])) {
			lines[row] = lipgloss.StyleRanges(lines[row], lipgloss.NewRange(from, to, m.th.selection))
		}
	}
	return strings.Join(lines, "\n")
}

// cancelComposerSelection drops an in-flight composer selection. Kept
// multi-click highlights survive until the next press, mirroring the
// transcript's keepSelection contract.
func (m *model) cancelComposerSelection() {
	if m.composerSel != nil && !m.composerSel.kept {
		m.composerSel = nil
	}
}

// clearComposerSelection drops every composer selection state, kept or not.
func (m *model) clearComposerSelection() { m.composerSel = nil }

// composerPress starts (or restarts) a composer selection at the given
// block cell. A composer press never starts a transcript selection.
func (m *model) composerPress(row, col, blockWidth int) {
	m.clearComposerSelection()
	m.selection = nil
	m.keepSelection = false
	off := m.composerOffsetAt(row, col, blockWidth)
	m.trackComposerClick(off)
	m.composerSel = &composerSelection{anchor: off, current: off}
}

// composerDrag extends the active composer selection to the given block
// cell. It reports whether a selection is active.
func (m *model) composerDrag(row, col, blockWidth int) bool {
	if m.composerSel == nil {
		return false
	}
	off := m.composerOffsetAt(row, col, blockWidth)
	m.composerSel.current = off
	m.composerSel.dragged = off != m.composerSel.anchor
	return true
}

// composerRelease finishes the active composer selection at the given
// block cell: a drag copies the covered prompt slice; a bare press
// expands per the multi-click count (word, then paragraph). It returns
// the copy toast command, or nil when nothing was copied. Callers bump
// the composer revision / repaint around it so the highlight tracks.
func (m *model) composerRelease(row, col, blockWidth int) tea.Cmd {
	if m.composerSel == nil {
		return nil
	}
	off := m.composerOffsetAt(row, col, blockWidth)
	sel := *m.composerSel
	sel.current = off
	sel.dragged = sel.dragged || off != sel.anchor
	value := m.input.Value()
	// No drag: multi-click expands the press (word/paragraph) and the
	// highlight persists until the next press.
	if !sel.dragged {
		switch {
		case m.composerClickCount >= 3:
			if lo, hi, ok := composerParagraphRange(value, sel.anchor); ok {
				sel.anchor, sel.current, sel.dragged = lo, hi, true
			}
		case m.composerClickCount == 2:
			if lo, hi, ok := composerWordRange(value, sel.anchor); ok {
				sel.anchor, sel.current, sel.dragged = lo, hi, true
			}
		}
	}
	text := composerSelectedText(value, sel)
	if text == "" {
		m.composerSel = nil
		return nil
	}
	if err := m.clipboardWrite(text); err != nil {
		m.statusMsg = "Could not copy selection: " + err.Error()
		m.composerSel = nil
		return nil
	}
	if !sel.dragged {
		m.composerSel = nil
		return nil
	}
	if m.composerClickCount >= 2 {
		sel.kept = true
		m.composerSel = &sel
		return m.pushToast(fmt.Sprintf("Copied %d characters (selection kept).", len([]rune(text))))
	}
	m.composerSel = nil
	return m.pushToast(fmt.Sprintf("Copied %d characters.", len([]rune(text))))
}
