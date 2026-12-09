package tui

import (
	"strings"
)

// transcriptLayout caches the content-row layout of the transcript so mouse row
// lookups do not have to re-render every block.
//
// The layout mirrors transcript.render exactly: one blank row between blocks,
// hidden thinking blocks skipped, same interleaving of grouped tool runs. The
// line counts are derived from the widths the blocks already cached during that
// render, so building it is O(blocks) with no extra glyph measuring.
type transcriptLayout struct {
	valid bool

	// rev and width identify the render this layout was built for. Any content
	// mutation bumps rev; a resize changes width.
	rev   int
	width int

	// blocks[i] is the block whose rendered output starts at row offsets[i];
	// the row span is known from that block's cached line count. groups[i] is
	// non-nil when entry i paints a folded tool run instead of a single block.
	blocks []*block
	groups []*toolGroup
	// offsets has one entry per blocks plus a final total, so the row span of
	// entry i is offsets[i+1] - offsets[i] - (1 if a gap follows else 0).
	offsets []int
	// gaps records whether a blank separator row follows entry i.
	gaps []bool
	// total is the number of content rows the transcript occupies.
	total int
}

func (l *transcriptLayout) invalidate() { l.valid = false }

// blockLineAt returns the block and rendered line for a content row.
func (t *transcript) blockLineAt(row, width int) (*block, string, bool) {
	l := &t.layout
	if !l.valid || l.rev != t.rev || l.width != width {
		l.rebuild(t, width)
	}
	i := l.entryAt(row)
	if i < 0 {
		return nil, "", false
	}
	b := l.blocks[i]
	var rendered string
	if l.groups[i] != nil {
		// Grouped runs paint their own summary rows, not the block's.
		rendered = t.renderToolGroup(l.groups[i], width)
	} else {
		rendered = t.renderBlock(b, width)
	}
	line := row - l.offsets[i]
	// The cached line count can only differ from the fresh paint if the block
	// was still throttled when the layout was built; fall back to the real
	// split in that rare case rather than returning a wrong row.
	lines := strings.Split(rendered, "\n")
	if line < 0 || line >= len(lines) {
		return nil, "", false
	}
	return b, lines[line], true
}

// entryAt binary-searches the layout for the entry covering row, or -1 when the
// row is a separator or outside the transcript.
func (l *transcriptLayout) entryAt(row int) int {
	if row < 0 || row >= l.total || len(l.offsets) < 2 {
		return -1
	}
	// Find the last entry whose offset is <= row.
	hi := len(l.blocks) - 1
	lo := 0
	for lo < hi {
		mid := (lo + hi + 1) / 2
		if l.offsets[mid] <= row {
			lo = mid
		} else {
			hi = mid - 1
		}
	}
	if l.offsets[lo] > row {
		return -1
	}
	// Reject the separator row that follows entry lo.
	if l.gaps[lo] && row >= l.offsets[lo+1]-1 {
		return -1
	}
	return lo
}

// rebuild recomputes the layout from the blocks' cached line counts.
func (l *transcriptLayout) rebuild(t *transcript, width int) {
	l.valid = true
	l.rev = t.rev
	l.width = width
	l.blocks = l.blocks[:0]
	l.groups = l.groups[:0]
	l.offsets = l.offsets[:0]
	l.gaps = l.gaps[:0]

	// Mirrors transcript.render: grouped runs consume the blocks they cover.
	var visible []*block
	var groups []*toolGroup
	for i := 0; i < len(t.blocks); i++ {
		b := t.blocks[i]
		if b.kind == blockThinking && !t.showThinking {
			continue
		}
		if group := t.groupAt(i); group != nil {
			// A group paints as one entry owned by its first block, spanning the
			// blocks after it.
			visible = append(visible, b)
			groups = append(groups, group)
			i = group.end
			continue
		}
		visible = append(visible, b)
		groups = append(groups, nil)
	}

	row := 0
	for i, b := range visible {
		l.blocks = append(l.blocks, b)
		l.groups = append(l.groups, groups[i])
		l.offsets = append(l.offsets, row)
		gap := i < len(visible)-1
		l.gaps = append(l.gaps, gap)
		var h int
		if groups[i] != nil {
			// Grouped runs are not block-cached; measure the same paint the
			// renderer will produce.
			h = strings.Count(t.renderToolGroup(groups[i], width), "\n") + 1
		} else {
			h = lineCountCached(b, width)
		}
		row += h
		if gap {
			row++
		}
	}
	l.offsets = append(l.offsets, row)
	l.total = row
}

// lineCountCached is the rendered height of a block without splitting the paint
// again on every hover: it reads the cached paint the last render produced.
func lineCountCached(b *block, width int) int {
	if b.cacheValid && b.cacheWidth == width {
		return strings.Count(b.cached, "\n") + 1
	}
	return 1
}
