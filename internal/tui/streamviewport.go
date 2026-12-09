package tui

import (
	"strings"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
)

// mouseWheelScrollRows matches bubbles' viewport.MouseWheelDelta default so
// wheel scrolling keeps its current feel.
const mouseWheelScrollRows = 3

// streamViewport is the transcript scrollback.
//
// It replaces bubbles' viewport for one measured reason: viewport.SetContent
// re-measures every line with ansi.StringWidth on every call, and View()
// re-splits and re-measures the entire content each frame. On a long session
// that costs ~25ms of pure measuring per repaint (7k lines), several times the
// cost of composing the text column itself, and it grows with the transcript
// forever.
//
// The transcript never scrolls horizontally: every block is pre-wrapped to the
// frame width, so x-offset, gutters, soft-wrap and highlight ranges were all
// dormant. Keeping only the vertical path lets SetContent stay O(new content)
// and View() cost O(visible rows).
//
// Offsets, follow-the-tail and wheel scrolling keep bubbles' exact semantics,
// so the call sites in model.go are unchanged.
type streamViewport struct {
	width, height int
	yOffset       int
	content       string
	lines         []string
}

// reset sizes the viewport for a fresh model.
func (v *streamViewport) reset(w, h int) {
	*v = streamViewport{width: w, height: h}
}

// SetContent replaces the scrollback. Line endings are normalized by the
// transcript renderer, so a plain split is sufficient.
func (v *streamViewport) SetContent(content string) {
	// Idle frames hand back byte-identical content: skip the split entirely.
	if content == v.content {
		return
	}
	v.content = content
	v.lines = strings.Split(content, "\n")
	// A shorter transcript can leave the offset past the end (resize, fold,
	// compaction). Re-pin to the tail, as bubbles' SetContent does.
	if v.yOffset > v.maxYOffset() {
		v.GotoBottom()
	}
}

// View renders exactly the visible rows, padded to the frame. Only the rows on
// screen are measured, which is the whole point of this type.
func (v *streamViewport) View() string {
	if v.width <= 0 || v.height <= 0 {
		return ""
	}
	blank := strings.Repeat(" ", v.width)
	start := min(max(v.yOffset, 0), len(v.lines))
	end := min(start+v.height, len(v.lines))

	var sb strings.Builder
	sb.Grow(v.height * (v.width + 1))
	for i := 0; i < v.height; i++ {
		if i > 0 {
			sb.WriteByte('\n')
		}
		row := start + i
		if row >= end {
			sb.WriteString(blank)
			continue
		}
		sb.WriteString(fitViewportLine(v.lines[row], v.width, blank))
	}
	return sb.String()
}

// fitViewportLine clips a line to width and pads it out with spaces, matching
// what a fixed-width viewport frame renders.
func fitViewportLine(line string, width int, blank string) string {
	if line == "" {
		return blank
	}
	w := ansi.StringWidth(line)
	if w > width {
		line = ansi.Truncate(line, width, "")
		if w = ansi.StringWidth(line); w >= width {
			return line
		}
	}
	if w < width {
		return line + blank[:width-w]
	}
	return line
}

func (v *streamViewport) Width() int          { return v.width }
func (v *streamViewport) Height() int         { return v.height }
func (v *streamViewport) SetWidth(w int)      { v.width = w }
func (v *streamViewport) SetHeight(h int)     { v.height = h }
func (v *streamViewport) YOffset() int        { return v.yOffset }
func (v *streamViewport) XOffset() int        { return 0 }
func (v *streamViewport) AtTop() bool         { return v.yOffset <= 0 }
func (v *streamViewport) AtBottom() bool      { return v.yOffset >= v.maxYOffset() }
func (v *streamViewport) TotalLineCount() int { return len(v.lines) }

// maxYOffset is the scroll offset that puts the last line on the bottom row.
func (v *streamViewport) maxYOffset() int {
	return max(0, len(v.lines)-v.height)
}

// SetYOffset scrolls to n, clamped to the valid range.
func (v *streamViewport) SetYOffset(n int) {
	v.yOffset = min(max(n, 0), v.maxYOffset())
}

func (v *streamViewport) GotoBottom() { v.SetYOffset(v.maxYOffset()) }
func (v *streamViewport) GotoTop()    { v.SetYOffset(0) }

// ScrollDown moves the view down by n lines, stopping at the bottom.
func (v *streamViewport) ScrollDown(n int) {
	if v.AtBottom() || n == 0 || len(v.lines) == 0 {
		return
	}
	v.SetYOffset(v.yOffset + n)
}

// ScrollUp moves the view up by n lines, stopping at the top.
func (v *streamViewport) ScrollUp(n int) {
	if v.AtTop() || n == 0 || len(v.lines) == 0 {
		return
	}
	v.SetYOffset(v.yOffset - n)
}

// Update keeps the wheel-scroll half of the bubbles viewport contract. Shift
// and horizontal wheel events stay no-ops: the transcript never scrolls
// sideways.
func (v *streamViewport) Update(msg tea.Msg) (streamViewport, tea.Cmd) {
	if wheel, ok := msg.(tea.MouseWheelMsg); ok {
		switch wheel.Button {
		case tea.MouseWheelUp:
			v.ScrollUp(mouseWheelScrollRows)
		case tea.MouseWheelDown:
			v.ScrollDown(mouseWheelScrollRows)
		}
	}
	return *v, nil
}
