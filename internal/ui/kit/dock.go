package kit

import (
	"strings"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
)

// DockOpts configures the queued-prompt dock.
type DockOpts struct {
	ID string
}

// DockRow is one dock entry: a label chip, the row text, and an optional
// right-aligned hint.
type DockRow struct {
	Label string
	Text  string
	Hint  string
}

// Dock is the passive band that sits above the composer (kimi-code queue
// pane): a muted ─ divider, one `  ❯ ` row per entry, and a dim foot hint.
// Rows are painted, never clicked.
type Dock struct {
	WidgetBase

	Rows []DockRow

	cache RenderCache
}

// NewDock builds an empty dock. An empty dock has zero height and paints
// nothing.
func NewDock(opts DockOpts) *Dock {
	return &Dock{WidgetBase: NewWidgetBase(opts.ID)}
}

// SetRows replaces the dock contents idempotently.
func (d *Dock) SetRows(rows []DockRow) {
	if dockRowsEqual(d.Rows, rows) {
		return
	}
	d.Rows = append(d.Rows[:0], rows...)
	d.MarkDirty()
}

// Any reports whether the dock has rows to paint.
func (d *Dock) Any() bool { return len(d.Rows) > 0 }

// Height returns the row count the shell should reserve: top divider, one row
// per entry, and the foot hint row.
func (d *Dock) Height() int {
	if len(d.Rows) == 0 {
		return 0
	}
	return len(d.Rows) + 2
}

// Layout records the assigned band.
func (d *Dock) Layout(r Rect) { d.SetBounds(r) }

// Render paints the divider, one row per dock entry, and the foot hint,
// clipped to the assigned cell block.
func (d *Dock) Render(w, h int) string {
	if !d.Visible || w <= 0 || h <= 0 || len(d.Rows) == 0 {
		return ""
	}
	return d.cache.Render(w, h, d.Rev(), func() string {
		th := DefaultTheme()
		lines := make([]string, 0, h)
		lines = append(lines, lipgloss.NewStyle().Foreground(th.Border.Base.Color()).
			Render(strings.Repeat("─", w)))
		for i := 0; i < h-2 && i < len(d.Rows); i++ {
			lines = append(lines, d.renderRow(d.Rows[i], w))
		}
		for len(lines) < h-1 {
			lines = append(lines, "")
		}
		foot := ""
		for i := len(d.Rows) - 1; i >= 0; i-- {
			if hint := strings.TrimSpace(d.Rows[i].Hint); hint != "" {
				foot = hint
				break
			}
		}
		if foot == "" && len(d.Rows) > 0 {
			foot = "↑ to edit · will send after current task"
		}
		if h >= 2 && foot != "" {
			lines = append(lines, lipgloss.NewStyle().Foreground(th.Text.Muted.Color()).
				Render("  "+ansi.Truncate(foot, max(1, w-2), "…")))
		}
		return fitBlock(strings.Join(lines[:min(len(lines), h)], "\n"), w, h)
	})
}

// renderRow paints one entry as `  ❯ label  text` with a muted right hint.
func (d *Dock) renderRow(row DockRow, w int) string {
	th := DefaultTheme()
	cv := lipgloss.NewCanvas(w, 1)
	accent := lipgloss.NewStyle().Foreground(th.Text.Action.Primary.Color())
	putGlyph(cv, 0, 0, " ", th.Text.Base.Color())
	drawStyled(cv, 1, 0, 1, " ", accent)
	drawStyled(cv, 2, 0, 1, "❯", accent)
	x := 4
	if label := strings.TrimSpace(row.Label); label != "" {
		chip := label + " · "
		cw := ansi.StringWidth(chip)
		if x+cw < w {
			drawStyled(cv, x, 0, cw, chip,
				lipgloss.NewStyle().Foreground(th.Text.Muted.Color()))
			x += cw
		}
	}
	right := w - 1
	if hint := strings.TrimSpace(row.Hint); hint != "" {
		hw := ansi.StringWidth(hint)
		if hw > 0 && right-hw > x+1 {
			drawStyled(cv, right-hw, 0, hw, hint,
				lipgloss.NewStyle().Foreground(th.Text.Muted.Color()))
			right -= hw + 2
		}
	}
	if text := strings.TrimSpace(row.Text); text != "" && right > x {
		drawStyled(cv, x, 0, right-x, ansi.Truncate(text, right-x, "…"),
			lipgloss.NewStyle().Foreground(th.Text.Base.Color()))
	}
	return padCanvas(cv, w, 1)
}

// dockRowsEqual compares two dock row slices.
func dockRowsEqual(a, b []DockRow) bool {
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

// Key is a no-op: dock rows are passive.
func (d *Dock) Key(tea.KeyPressMsg) bool { return false }

// Mouse is a no-op: dock rows are passive.
func (d *Dock) Mouse(tea.MouseMsg, Rect) bool { return false }

// FocusTarget is nil: the dock is not focusable.
func (d *Dock) FocusTarget() *FocusTarget { return nil }
