package tui

import (
	"strings"
	"unicode/utf8"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/muesli/reflow/wordwrap"
)

// User-bubble text selection.
//
// A sent user message renders as a card/bubble: a "┃" rail, one space of
// padding, the message word-wrapped to the card width, and (for right
// chat bubbles) leading spaces that hug it to the right edge. Selecting
// the rendered card used to copy all of that chrome — rail glyph, padding,
// alignment spaces, and soft-wrap breaks — instead of the message that
// was actually sent.
//
// This file maps a transcript selection that lies entirely inside one
// user block back onto byte offsets in the block's original text
// (block.text). Copying then returns exactly the sent slice. The
// highlight is repainted from those offsets so it covers only message
// characters, never the rail or padding. Selections that span blocks, or
// touch anything other than a user block, keep the rendered-text path.

type userBubbleRange struct {
	lo, hi int // byte range [lo, hi) in block.text
}

// bubbleDisplayLine is one rendered row of a user bubble: the byte range
// of the original text it paints, plus the rendered column where the
// text starts. A soft wrap break drops one space of the source, so
// consecutive rows are not byte-contiguous; a hard split is contiguous.
type bubbleDisplayLine struct {
	lo, hi int
	col0   int
}

// userBubbleLines replays the blockUser render in transcript.go at the
// given width and returns its display lines in original-text byte
// coordinates. It must stay in lockstep with renderBlock's blockUser
// case: same wrap width, same TrimRight, same card geometry.
func (t *transcript) userBubbleLines(b *block, width int) ([]bubbleDisplayLine, bool) {
	if b == nil || b.kind != blockUser {
		return nil, false
	}
	var wrapW, col0 int
	if t.userAlign == userAlignRight && width >= chatBubbleMinWidth {
		maxBubble := min(chatBubbleMaxWidth, min(width-6, max(24, (width*2)/3)))
		contentWidth := 0
		for _, line := range strings.Split(b.text, "\n") {
			if n := utf8.RuneCountInString(line); n > contentWidth {
				contentWidth = n
			}
		}
		cardW := min(maxBubble, max(10, contentWidth+3))
		wrapW = max(1, cardW-3)
		// prefixLines offset + rail + left padding.
		col0 = max(0, width-chatBubbleRightGap-cardW) + 2
	} else {
		wrapW = max(1, width-toolContentIndent)
		col0 = toolContentIndent // 2-cell marker width
	}
	src := strings.TrimRight(b.text, "\n")
	rows := replayWrapPlain(src, wrapW)
	if len(rows) == 0 {
		return nil, false
	}
	srcRunes := []rune(src)
	out := make([]bubbleDisplayLine, 0, len(rows))
	for _, r := range rows {
		out = append(out, bubbleDisplayLine{
			lo:   runeByteOffset(srcRunes, r.start),
			hi:   runeByteOffset(srcRunes, r.end),
			col0: col0,
		})
	}
	return out, true
}

type wrapRow struct {
	start int // rune index in src
	end   int // rune index in src, exclusive (row's last painted rune + 1)
}

// replayWrapPlain reproduces wrapPlain(src, width) rows while tracking
// each row's [start,end) in src runes. wordwrap.String breaks only at
// spaces (dropping the breaking space) or after '-', and wrapPlain then
// hard-splits any line still longer than width. Explicit newlines in
// src survive as row breaks.
//
// Rows are matched against src by walking a cursor: after a row, the
// next row either starts immediately (hard split — no glyph consumed),
// one rune later (the dropped soft-break space), or after a '-' that
// was painted as the previous row's last rune. The walk is unambiguous
// because rendered rows are exact substrings of src joined by at most
// one consumed space (or newline) at each break.
func replayWrapPlain(src string, width int) []wrapRow {
	if width <= 0 {
		return []wrapRow{{start: 0, end: len([]rune(src))}}
	}
	wrapped := wordwrap.String(src, width)
	var texts []string
	for _, line := range strings.Split(wrapped, "\n") {
		if len([]rune(line)) > width {
			texts = append(texts, splitRunesLines(line, width)...)
		} else {
			texts = append(texts, line)
		}
	}
	srcRunes := []rune(src)
	rows := make([]wrapRow, 0, len(texts))
	pos := 0 // rune cursor in src
	for _, text := range texts {
		runes := []rune(text)
		// Align the row at or just past pos. The only glyphs skipped
		// between rows are one space (soft break) or one newline
		// (explicit break); hard splits skip nothing.
		start := matchRowStart(srcRunes, runes, pos)
		rows = append(rows, wrapRow{start: start, end: start + len(runes)})
		pos = start + len(runes)
	}
	return rows
}

// matchRowStart finds where runes begins in src at or after pos,
// allowing one skipped space or newline before it. It returns the
// earliest match; an empty row matches at pos.
func matchRowStart(src, runes []rune, pos int) int {
	if len(runes) == 0 {
		return pos
	}
	for _, skip := range []int{0, 1} {
		at := pos + skip
		if at > len(src) {
			break
		}
		if skip == 1 && (at-1 < 0 || (src[at-1] != ' ' && src[at-1] != '\n')) {
			continue
		}
		if runesEqual(src[at:mini(at+len(runes), len(src))], runes) {
			return at
		}
	}
	// Fallback: nearest prefix match (should not happen for faithful
	// replays); keep the cursor monotone.
	return min(pos, len(src))
}

func runesEqual(a, b []rune) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func mini(a, b int) int {
	if a < b {
		return a
	}
	return b
}

func splitRunesLines(line string, width int) []string {
	runes := []rune(line)
	var out []string
	for len(runes) > width {
		out = append(out, string(runes[:width]))
		runes = runes[width:]
	}
	out = append(out, string(runes))
	return out
}

// bubbleOffsetAt maps a transcript cell inside a user bubble to the byte
// boundary in the original text at that cell. Cells on the rail/padding
// map to the row's lo; cells past the text map to hi. Rows outside the
// bubble clamp to the nearest bubble edge.
func (t *transcript) bubbleOffsetAt(b *block, width, localRow, col int) (int, bool) {
	lines, ok := t.userBubbleLines(b, width)
	if !ok || len(lines) == 0 {
		return 0, false
	}
	if localRow < 0 {
		localRow = 0
	}
	if localRow >= len(lines) {
		return lines[len(lines)-1].hi, true
	}
	dl := lines[localRow]
	cell := col - dl.col0
	if cell < 0 {
		return dl.lo, true
	}
	bound, pos := dl.lo, 0
	for _, r := range b.text[dl.lo:dl.hi] {
		w := ansi.StringWidth(string(r))
		if w <= 0 {
			w = 1
		}
		if cell < pos+w {
			if (cell-pos)*2 < w {
				return bound, true
			}
			return bound + len(string(r)), true
		}
		pos += w
		bound += len(string(r))
	}
	return dl.hi, true
}

// bubbleEndBoundary extends an inclusive selection-end boundary by one
// rune so "the cell under the pointer" copies its character, mirroring
// the transcript selection's inclusive end cell.
func bubbleEndBoundary(text string, c int) int {
	if c >= len(text) {
		return c
	}
	_, size := utf8.DecodeRuneInString(text[c:])
	if size <= 0 {
		return c
	}
	return c + size
}

// bubbleRangeForSelection returns the original-text byte range a
// transcript selection covers when it lies entirely inside one user
// bubble. ok is false for selections spanning blocks or landing outside
// user bubbles; those keep the rendered-text copy path.
func (m *model) bubbleRangeForSelection(width int, sel textSelection) (int, int, bool) {
	if width <= 0 || !sel.dragged {
		return 0, 0, false
	}
	t := m.activeTranscript()
	start, end := normalizeSelection(sel)
	bStart, _, okStart := t.blockLineAt(start.row, width)
	bEnd, _, okEnd := t.blockLineAt(end.row, width)
	if !okStart || !okEnd || bStart != bEnd || bStart.kind != blockUser {
		return 0, 0, false
	}
	blockRow := t.blockStartRow(bStart, width)
	if blockRow < 0 {
		return 0, 0, false
	}
	a, okA := t.bubbleOffsetAt(bStart, width, start.row-blockRow, start.col)
	c, okC := t.bubbleOffsetAt(bStart, width, end.row-blockRow, end.col)
	if !okA || !okC {
		return 0, 0, false
	}
	c = bubbleEndBoundary(bStart.text, c)
	// Keep the end inside this bubble's text rows: extending past the
	// block's last painted byte would swallow the dropped soft-break
	// space of the final row, which is not part of the message tail.
	lo2, hi2 := normalizeByteRange(a, c)
	return lo2, hi2, hi2 > lo2
}

// blockStartRow returns the first content row of block b at width, or -1
// when the block is not laid out (hidden thinking, grouped away).
func (t *transcript) blockStartRow(b *block, width int) int {
	l := &t.layout
	if !l.valid || l.rev != t.rev || l.width != width {
		l.rebuild(t, width)
	}
	for i, blk := range l.blocks {
		if blk == b && l.groups[i] == nil {
			return l.offsets[i]
		}
	}
	return -1
}

// activeTranscript is the transcript the model is showing (agent detail
// view swaps in the child's transcript).
func (m *model) activeTranscript() *transcript {
	if m.agents.mode == agentModeDetail && m.agents.viewTr != nil {
		return m.agents.viewTr
	}
	return m.transcript
}

// bubbleSelectedText is the slice of the original message the selection
// covers. ok reports whether the selection is bubble-local.
func (m *model) bubbleSelectedText(width int, sel textSelection) (string, bool) {
	lo, hi, ok := m.bubbleRangeForSelection(width, sel)
	if !ok {
		return "", false
	}
	start, _ := normalizeSelection(sel)
	b, _, _ := m.activeTranscript().blockLineAt(start.row, width)
	if b == nil {
		return "", false
	}
	lo = max(0, min(lo, len(b.text)))
	hi = max(lo, min(hi, len(b.text)))
	return b.text[lo:hi], true
}

// paintBubbleSelectionGlobal paints a bubble-local selection onto one
// block's rendered rows (block-local coordinates). KitOverlay calls it
// per block widget: content holds only this block's rows, and startRow
// is the block's first content row. Returns content unchanged when the
// selection is not wholly inside this user bubble.
func (m *model) paintBubbleSelectionGlobal(content string, width, startRow int, sel textSelection) string {
	if width <= 0 || !sel.dragged {
		return content
	}
	t := m.activeTranscript()
	start, end := normalizeSelection(sel)
	bStart, _, okStart := t.blockLineAt(start.row, width)
	bEnd, _, okEnd := t.blockLineAt(end.row, width)
	if !okStart || !okEnd || bStart != bEnd || bStart.kind != blockUser {
		return content
	}
	if t.blockStartRow(bStart, width) != startRow {
		return content
	}
	lines, ok := t.userBubbleLines(bStart, width)
	if !ok || len(lines) == 0 {
		return content
	}
	out := strings.Split(content, "\n")
	for local := start.row - startRow; local <= end.row-startRow; local++ {
		if local < 0 || local >= len(lines) || local >= len(out) {
			continue
		}
		dl := lines[local]
		row := out[local]
		plainW := ansi.StringWidth(ansi.Strip(row))
		textW := ansi.StringWidth(bStart.text[dl.lo:dl.hi])
		from, to := dl.col0, dl.col0+textW
		if local == start.row-startRow {
			from = max(dl.col0, start.col)
		}
		if local == end.row-startRow {
			to = min(dl.col0+textW, end.col+1)
		}
		if to > from && from >= 0 && to <= plainW {
			out[local] = lipgloss.StyleRanges(row, lipgloss.NewRange(from, to, m.th.selection))
		}
	}
	return strings.Join(out, "\n")
}

// paintBubbleSelection repaints a bubble-local selection so only message
// characters are highlighted. It mirrors renderTextSelection's math but
// clamps each row to the bubble's text columns. Returns content
// unchanged when the selection is not bubble-local.
func (m *model) paintBubbleSelection(content string, width int, sel textSelection) string {
	if width <= 0 || !sel.dragged {
		return content
	}
	t := m.activeTranscript()
	start, end := normalizeSelection(sel)
	bStart, _, okStart := t.blockLineAt(start.row, width)
	bEnd, _, okEnd := t.blockLineAt(end.row, width)
	if !okStart || !okEnd || bStart != bEnd || bStart.kind != blockUser {
		return content
	}
	lines, ok := t.userBubbleLines(bStart, width)
	if !ok || len(lines) == 0 {
		return content
	}
	blockRow := t.blockStartRow(bStart, width)
	if blockRow < 0 {
		return content
	}
	out := strings.Split(content, "\n")
	for local := start.row - blockRow; local <= end.row-blockRow; local++ {
		rowIdx := local + blockRow
		if local < 0 || local >= len(lines) || rowIdx < 0 || rowIdx >= len(out) {
			continue
		}
		dl := lines[local]
		row := out[rowIdx]
		plainW := ansi.StringWidth(ansi.Strip(row))
		textW := ansi.StringWidth(bStart.text[dl.lo:dl.hi])
		from, to := dl.col0, dl.col0+textW
		if local == start.row-blockRow {
			from = max(dl.col0, start.col)
		}
		if local == end.row-blockRow {
			to = min(dl.col0+textW, end.col+1)
		}
		if to > from && from >= 0 && to <= plainW {
			out[rowIdx] = lipgloss.StyleRanges(row, lipgloss.NewRange(from, to, m.th.selection))
		}
	}
	return strings.Join(out, "\n")
}
