package app

import (
	"strconv"
	"strings"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/AlvinPlayz23/myagent/internal/tui"
	"github.com/AlvinPlayz23/myagent/internal/ui/kit"
)

// maxCommandMenuRows caps the composer-attached menu rows, matching
// kimi-code's COMPLETION_MENU_ROWS.
const maxCommandMenuRows = 8

// commandMenu is the composer-attached picker (kimi-code completion-menu):
// a borderless raised popover that floats directly above the composer and
// shares its width, with one cell of horizontal pad. It paints the typed "/"
// command menu, the /models selector, and the @ file, $ skill, and /effort
// pickers. Keys stay on the legacy onKey path through the focused composer;
// the shell only paints rows and forwards clicks/selection.
type commandMenu struct {
	kit.WidgetBase

	shell  *Shell
	list   *kit.List
	slider *kit.Slider
	mode   tui.KitPickerMode
	title  string
	desc   string
}

func newCommandMenu(s *Shell) *commandMenu {
	m := &commandMenu{
		WidgetBase: kit.NewWidgetBase("kit.commands"),
		shell:      s,
		list: kit.NewList(kit.ListOpts{
			ID:         "kit.commands.rows",
			Pointer:    "→",
			Completion: true,
		}),
		slider: kit.NewSlider(kit.SliderOpts{ID: "kit.commands.slider"}),
	}
	m.list.OnChoose = func(row kit.ListRow) bool {
		s.emit(s.host.KitPickerAccept(row.ID))
		return true
	}
	return m
}

// Layout assigns the body inside a 1-cell horizontal pad.
func (m *commandMenu) Layout(r kit.Rect) {
	m.SetBounds(r)
	inner := kit.Rect{X: r.X + 1, Y: r.Y, W: max(1, r.W-2), H: max(1, r.H)}
	if m.mode == tui.KitPickerSlider {
		m.slider.Layout(kit.Rect{X: inner.X, Y: inner.Y + 1, W: inner.W, H: min(2, max(0, inner.H-1))})
		return
	}
	m.list.Layout(inner)
}

// Render paints the raised surface and the active body (completion rows or the
// effort slider) with no frame.
func (m *commandMenu) Render(w, h int) string {
	if w < 2 || h < 1 {
		return ""
	}
	th := kit.DefaultTheme()
	innerW, innerH := max(1, w-2), max(1, h)

	var body string
	if m.mode == tui.KitPickerSlider {
		body = m.renderSliderInner(innerW, innerH)
	} else {
		body = m.list.Render(innerW, innerH)
	}
	painted := kit.PaintBlock(body, innerW, innerH, th.Background.Raised.Base)
	rows := strings.Split(painted, "\n")

	pad := lipgloss.NewStyle().Background(th.Background.Raised.Base.Color()).Render(" ")
	lines := make([]string, 0, h)
	for i := 0; i < innerH; i++ {
		row := ""
		if i < len(rows) {
			row = rows[i]
		}
		if n := innerW - ansi.StringWidth(row); n > 0 {
			row += strings.Repeat(" ", n)
		}
		row = ansi.Truncate(row, innerW, "")
		lines = append(lines, pad+row+pad)
	}
	return fitBlock(strings.Join(lines, "\n"), w, h)
}

// renderSliderInner paints the effort picker body: title, slider control, and
// the selected stop's description.
func (m *commandMenu) renderSliderInner(w, h int) string {
	th := kit.DefaultTheme()
	var lines []string
	if h > 0 {
		title := lipgloss.NewStyle().Bold(true).Foreground(th.Text.Base.Color()).
			Render(ansi.Truncate(m.title, w, "…"))
		lines = append(lines, title)
	}
	if h > 2 {
		lines = append(lines, strings.Split(m.slider.Render(w, min(2, h-1)), "\n")...)
	}
	for len(lines) < h-1 {
		lines = append(lines, "")
	}
	if h > 1 && m.desc != "" {
		desc := lipgloss.NewStyle().Foreground(th.Text.Muted.Color()).
			Render(ansi.Truncate(m.desc, w, "…"))
		lines = append(lines, desc)
	} else if h > 1 {
		lines = append(lines, "")
	}
	return fitBlock(strings.Join(lines, "\n"), w, h)
}

// Mouse forwards row clicks and slider clicks to the host picker.
func (m *commandMenu) Mouse(ev tea.MouseMsg, _ kit.Rect) bool {
	if m.mode == tui.KitPickerSlider {
		click, ok := ev.(tea.MouseClickMsg)
		if !ok || click.Button != tea.MouseLeft {
			return false
		}
		track := m.slider.Bounds()
		if !track.Contains(click.X, click.Y) {
			return false
		}
		id := strconv.Itoa(m.slider.IndexAtX(click.X - track.X))
		m.shell.emit(m.shell.host.KitPickerAccept(id))
		return true
	}
	return m.list.Mouse(ev, m.list.Bounds())
}

// Key is a no-op: the composer owns every key while the menu is open.
func (m *commandMenu) Key(tea.KeyPressMsg) bool { return false }

// FocusTarget is nil: the composer keeps focus.
func (m *commandMenu) FocusTarget() *kit.FocusTarget { return nil }

// Children exposes the row list for hit registration.
func (m *commandMenu) Children() []kit.Widget { return []kit.Widget{m.list} }

// syncCommandMenu mirrors the host-filtered inline picker onto the attached
// menu, switching between completion rows and the effort slider.
func (s *Shell) syncCommandMenu(state tui.KitPickerState) {
	sig := pickerSignature(state)
	if s.menuOpen && sig == s.menuSig {
		return
	}
	s.menu.mode = state.Mode
	s.menu.title = state.Title
	s.menu.desc = ""
	switch state.Mode {
	case tui.KitPickerSlider:
		stops := make([]string, len(state.Items))
		for i, item := range state.Items {
			stops[i] = item.Title
		}
		value, err := strconv.Atoi(state.SelectedID)
		if err != nil {
			value = 0
		}
		s.menu.slider.SetState(stops, value)
		if value >= 0 && value < len(state.Items) {
			s.menu.desc = state.Items[value].Desc
			if s.menu.desc == "" {
				s.menu.desc = state.Items[value].Title
			}
		}
		s.menuRows = 4 // title + 2-row slider + description
	default:
		rows := make([]kit.ListRow, 0, len(state.Items))
		for _, item := range state.Items {
			rows = append(rows, kit.ListRow{
				ID:     item.ID,
				Title:  item.Title,
				Desc:   item.Desc,
				Footer: item.Footer,
				Header: item.Header,
			})
		}
		// A model row is a direct choice: a click goes through KitPickerAccept,
		// which still selects first when the host cursor is on another row.
		s.menu.list.Palette = state.Kind == "models"
		s.menu.list.SetRows(rows)
		if state.SelectedID != "" {
			for i, row := range rows {
				if row.ID != state.SelectedID {
					continue
				}
				s.menu.list.Selected = i
				break
			}
		}
		s.menu.list.MarkDirty()
		s.menuRows = len(rows)
	}
	s.menu.MarkDirty()
	s.menuSig = sig
	if !s.menuOpen {
		s.menuOpen = true
		s.menu.Show()
	}
	// Row count changes resize the band; selection changes only repaint.
	s.layoutDirty = true
}

// closeCommandMenu hides the band and reclaims its rows.
func (s *Shell) closeCommandMenu() {
	if !s.menuOpen {
		return
	}
	s.menuOpen = false
	s.menuRows = 0
	s.menuSig = ""
	s.menu.Hide()
	s.layoutDirty = true
}
