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

// maxCommandMenuRows caps the composer-attached menu: 8 body rows plus the
// rounded top and bottom borders, matching kimi-code's COMPLETION_MENU_ROWS.
const maxCommandMenuRows = 10

// commandMenu is the composer-attached picker (kimi-code completion-menu):
// a rounded-border panel that floats directly above the composer, matching
// its width. It paints the typed "/" command menu plus the @ file, $ skill,
// and /effort pickers. Keys stay on the legacy onKey path through the focused
// composer; the shell only paints rows and forwards clicks/selection.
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

// Layout reserves the rounded border (1 cell each side) and a 1-cell inner
// pad around the body.
func (m *commandMenu) Layout(r kit.Rect) {
	m.SetBounds(r)
	inner := kit.Rect{X: r.X + 2, Y: r.Y + 1, W: max(1, r.W-4), H: max(1, r.H-2)}
	if m.mode == tui.KitPickerSlider {
		m.slider.Layout(kit.Rect{X: inner.X, Y: inner.Y + 1, W: inner.W, H: min(2, inner.H)})
		return
	}
	m.list.Layout(inner)
}

// Render paints the rounded primary border, raised surface, and the active
// body (completion rows or the effort slider).
func (m *commandMenu) Render(w, h int) string {
	if w < 4 || h < 3 {
		return ""
	}
	th := kit.DefaultTheme()
	border := lipgloss.NewStyle().Foreground(th.Border.Base.Focused())
	innerW, innerH := max(1, w-4), max(1, h-2)

	var body string
	if m.mode == tui.KitPickerSlider {
		body = m.renderSliderInner(innerW, innerH)
	} else {
		body = m.list.Render(innerW, innerH)
	}
	painted := kit.PaintBlock(body, innerW, innerH, th.Background.Raised.Base)
	rows := strings.Split(painted, "\n")

	dash := strings.Repeat("─", w-2)
	lines := make([]string, 0, h)
	lines = append(lines, border.Render("╭"+dash+"╮"))
	for i := 0; i < innerH; i++ {
		row := ""
		if i < len(rows) {
			row = rows[i]
		}
		if pad := innerW - ansi.StringWidth(row); pad > 0 {
			row += strings.Repeat(" ", pad)
		}
		row = ansi.Truncate(row, innerW, "")
		// Paint the surface behind the inner pad too so the menu stays opaque.
		pad := lipgloss.NewStyle().Background(th.Background.Raised.Base.Color()).Render(" ")
		lines = append(lines, border.Render("│")+pad+row+pad+border.Render("│"))
	}
	lines = append(lines, border.Render("╰"+dash+"╯"))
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
		lines = append(lines, strings.Split(m.slider.Render(w, 2), "\n")...)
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
		s.menuRows = 2 + 1 + 2 + 1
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
		s.menuRows = len(rows) + 2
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
