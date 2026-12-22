package app

import (
	"fmt"
	"image/color"
	"os"
	"path/filepath"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	uv "github.com/charmbracelet/ultraviolet"
	"github.com/charmbracelet/x/ansi"

	"github.com/AlvinPlayz23/myagent/internal/tui"
	"github.com/AlvinPlayz23/myagent/internal/ui/kit"
)

func bgHex(c color.Color) string {
	if c == nil {
		return ""
	}
	r, g, b, _ := c.RGBA()
	return fmt.Sprintf("#%02X%02X%02X", r>>8, g>>8, b>>8)
}

// TestCommandMenuUsesComposerSurface pins the attached completion menu to the
// minimal look: a borderless raised popover sharing the composer width, the →
// pointer with bold primary title, and descriptions column-aligned.
func TestCommandMenuUsesComposerSurface(t *testing.T) {
	host := pickerHost()
	host.picker = tui.KitPickerState{
		Kind:       "commands",
		Inline:     true,
		SelectedID: "/models",
		Items: []tui.KitPickerItem{
			{ID: "/help", Title: "/help", Desc: "Help & shortcuts"},
			{ID: "/models", Title: "/models", Desc: "Switch model"},
		},
	}
	s := newTestShell(host)
	s.Sync()
	raw := s.Render(80, 24)
	if !s.menuOpen || s.menuR.Empty() {
		t.Fatal("command menu did not open")
	}
	if s.menuR.H != 2 {
		t.Fatalf("menu height = %d, want 2 borderless rows", s.menuR.H)
	}

	cv := lipgloss.NewCanvas(80, 24)
	uv.NewStyledString(raw).Draw(cv, uv.Rect(0, 0, 80, 24))
	th := kit.DefaultTheme()
	wantSurface := bgHex(th.Background.Raised.Base.Color())
	for y := s.menuR.Y; y < s.menuR.Y+s.menuR.H; y++ {
		for x := s.menuR.X; x < s.menuR.X+s.menuR.W; x++ {
			cell := cv.CellAt(x, y)
			if cell == nil {
				t.Fatalf("menu cell %d,%d missing", x, y)
			}
			if got := bgHex(cell.Style.Bg); got != wantSurface {
				t.Fatalf("menu cell %d,%d bg = %q, want %q", x, y, got, wantSurface)
			}
			if cell.Content == "╭" || cell.Content == "│" {
				t.Fatalf("menu cell %d,%d still paints a border: %q", x, y, cell.Content)
			}
		}
	}
	plain := ansi.Strip(raw)
	if !strings.Contains(plain, "→ /models") {
		t.Fatal("selected row is missing the completion → pointer")
	}
	// Descriptions share one column across rows.
	descCol := func(needle string) int {
		for _, line := range strings.Split(plain, "\n") {
			if i := strings.Index(line, needle); i >= 0 {
				return ansi.StringWidth(line[:i])
			}
		}
		return -1
	}
	helpCol, modelCol := descCol("Help & shortcuts"), descCol("Switch model")
	if helpCol < 0 || modelCol < 0 || helpCol != modelCol {
		t.Fatalf("descriptions are not column-aligned: help=%d model=%d\n%s", helpCol, modelCol, plain)
	}
}

// TestModelMenuClickChoosesRow pins the inline model menu's mouse contract:
// clicking any row sends its id to the host instead of only repainting the
// local list.
func TestModelMenuClickChoosesRow(t *testing.T) {
	host := pickerHost()
	host.picker.Mode = tui.KitPickerList
	host.picker.Inline = true
	s := newTestShell(host)
	s.Sync()
	s.Render(80, 24)
	if !s.menuOpen || s.menuR.H < 3 {
		t.Fatalf("menu = open %v rect %+v", s.menuOpen, s.menuR)
	}
	if !s.Mouse(tea.MouseClickMsg{X: s.menuR.X + 4, Y: s.menuR.Y + 2, Button: tea.MouseLeft}) {
		t.Fatal("menu row click was not handled")
	}
	if host.accepted != "q/c" {
		t.Fatalf("accepted = %q, want clicked row q/c", host.accepted)
	}
}

// TestModelMenuKeepsEmptySearchVisible pins the no-match state: the attached
// menu stays one row tall and shows "No results found" instead of vanishing.
func TestModelMenuKeepsEmptySearchVisible(t *testing.T) {
	host := pickerHost()
	host.picker.Mode = tui.KitPickerList
	host.picker.Inline = true
	host.picker.SelectedID = ""
	host.picker.Items = []tui.KitPickerItem{{Title: "No results found", Header: true}}
	s := newTestShell(host)
	s.Sync()
	frame := ansi.Strip(s.Render(80, 24))
	if !s.menuOpen || s.menuR.H != 1 {
		t.Fatalf("empty menu = open %v rect %+v, want one visible row", s.menuOpen, s.menuR)
	}
	if !strings.Contains(frame, "No results found") {
		t.Fatalf("empty menu frame missing message:\n%s", frame)
	}
}

func TestPickerPaletteFrames(t *testing.T) {
	for _, kind := range []string{"models", "commands"} {
		for _, size := range [][2]int{{120, 40}, {80, 24}, {40, 18}} {
			t.Run(fmt.Sprintf("%s_%dx%d", kind, size[0], size[1]), func(t *testing.T) {
				host := pickerHost()
				if kind == "commands" {
					host.picker = tui.KitPickerState{Kind: "commands", Title: "Commands", Placeholder: "Search commands…", Query: "/", Items: []tui.KitPickerItem{
						{ID: "/models", Title: "/models", Desc: "Switch model", Group: "Suggested"},
						{ID: "/new", Title: "/new", Desc: "Start a conversation", Group: "Session"},
						{ID: "/tools", Title: "/tools", Desc: "Choose enabled tools", Group: "Tools & interface"},
					}}
				} else {
					// /models is a composer-attached menu, not a modal palette.
					host.picker.Mode = tui.KitPickerList
					host.picker.Inline = true
					host.picker.Placeholder = "Search models…"
					host.picker.Items[1].Footer = "✓ current · 200k"
				}
				s := newTestShell(host)
				s.Sync()
				raw := s.Render(size[0], size[1])
				assertFrame(t, raw, size[0], size[1])
				if kind == "commands" {
					if !s.pickerOpen || !s.dialogs.Modal() {
						t.Fatal("ctrl+p command palette did not open a modal")
					}
				} else if !s.menuOpen || s.pickerOpen || s.dialogs.Modal() {
					t.Fatalf("models = menu %v picker %v modal %v; want inline menu",
						s.menuOpen, s.pickerOpen, s.dialogs.Modal())
				}
				plain := trimLines(ansi.Strip(raw))
				if kind == "commands" {
					for _, want := range []string{"Commands", "/models", "Switch model"} {
						if !strings.Contains(plain, want) {
							t.Errorf("command palette missing %q:\n%s", want, plain)
						}
					}
				} else {
					for _, want := range []string{"alpha", "→ beta", "✓ current"} {
						if !strings.Contains(plain, want) {
							t.Errorf("inline model menu missing %q:\n%s", want, plain)
						}
					}
					if strings.Contains(plain, "results") {
						t.Errorf("inline model menu painted the dialog result count:\n%s", plain)
					}
				}
				path := filepath.Join("testdata", fmt.Sprintf("picker_%s_%dx%d.txt", kind, size[0], size[1]))
				if os.Getenv("UPDATE_GOLDENS") == "1" {
					if err := os.WriteFile(path, []byte(plain+"\n"), 0644); err != nil {
						t.Fatal(err)
					}
				}
				want, err := os.ReadFile(path)
				if err != nil {
					t.Fatal(err)
				}
				if plain != strings.TrimSuffix(string(want), "\n") {
					t.Fatalf("palette golden mismatch:\n%s", plain)
				}
			})
		}
	}
}

// TestWelcomeCommandMenuOverlaysWithoutMovingComposer pins the home-screen
// slash menu to an overlay: opening it paints over the startup art and leaves
// the centered composer exactly where it was.
func TestWelcomeCommandMenuOverlaysWithoutMovingComposer(t *testing.T) {
	host := &fakeHost{
		welcome:     true,
		welcomeText: "myagent\n───────\nkit shell",
		composer:    "/",
		composerH:   2,
	}
	s := newTestShell(host)
	s.Render(80, 24)
	closedComposer := s.composerR
	closedScroll := kit.WidgetBounds(s.scroll)

	host.picker = tui.KitPickerState{
		Kind:   "commands",
		Inline: true,
		Query:  "/",
		Items: []tui.KitPickerItem{
			{ID: "/help", Title: "/help", Desc: "Help & shortcuts"},
			{ID: "/models", Title: "/models", Desc: "Switch model"},
		},
	}
	host.pickerActive = true
	s.Sync()
	frame := ansi.Strip(s.Render(80, 24))

	if !s.menuOpen || s.menuR.Empty() {
		t.Fatal("command menu did not open")
	}
	if s.composerR != closedComposer {
		t.Fatalf("composer rect = %+v, want unchanged %+v", s.composerR, closedComposer)
	}
	if got := kit.WidgetBounds(s.scroll); got != closedScroll {
		t.Fatalf("welcome art rect = %+v, want unchanged %+v", got, closedScroll)
	}
	if s.menuR.Y+s.menuR.H != s.composerR.Y {
		t.Fatalf("menu bottom = %d, want composer top %d", s.menuR.Y+s.menuR.H, s.composerR.Y)
	}
	if s.menuR.Y >= closedScroll.Y+closedScroll.H || s.menuR.Y+s.menuR.H <= closedScroll.Y {
		t.Fatalf("menu rect %+v does not overlay the welcome art %+v", s.menuR, closedScroll)
	}
	for _, want := range []string{"/help", "/models"} {
		if !strings.Contains(frame, want) {
			t.Errorf("welcome menu missing %q:\n%s", want, frame)
		}
	}
}

func TestCommandMenuStartsInlineWithoutDialog(t *testing.T) {
	host := pickerHost()
	host.picker = tui.KitPickerState{Kind: "commands", Inline: true, Title: "Commands", Placeholder: "Search commands…", Query: "/", Items: []tui.KitPickerItem{{ID: "/models", Title: "/models"}}}
	s := newTestShell(host)
	s.Sync()
	if s.pickerOpen || s.dialogs.Modal() || !s.menuOpen {
		t.Fatalf("commands = picker %v modal %v menu %v; want inline menu", s.pickerOpen, s.dialogs.Modal(), s.menuOpen)
	}
	// First render applies the queued composer focus; without it the shell has
	// no focused key target and cannot forward Esc.
	s.Render(80, 24)
	if !s.Key(tea.KeyPressMsg{Code: tea.KeyEsc}) {
		t.Fatal("Esc not forwarded to the command menu host")
	}
	if len(host.keys) == 0 || host.keys[len(host.keys)-1] != "esc" {
		t.Fatalf("forwarded keys = %v, want trailing esc", host.keys)
	}
}

// Composer pickers (@ files, $ skills, /effort) attach above the composer
// instead of opening a modal dialog.
func TestComposerPickersAttachToComposer(t *testing.T) {
	cases := []struct {
		name  string
		state tui.KitPickerState
	}{
		{"files", tui.KitPickerState{Kind: "files", Mode: tui.KitPickerList, Inline: true,
			SelectedID: "main.go", Items: []tui.KitPickerItem{{ID: "main.go", Title: "main.go"}}}},
		{"skills", tui.KitPickerState{Kind: "skills", Mode: tui.KitPickerList, Inline: true,
			SelectedID: "review", Items: []tui.KitPickerItem{{ID: "review", Title: "$review", Desc: "review the diff"}}}},
		{"models", tui.KitPickerState{Kind: "models", Mode: tui.KitPickerList, Inline: true,
			SelectedID: "local/sonnet", Items: []tui.KitPickerItem{
				{ID: "local/sonnet", Title: "Sonnet · local/sonnet", Desc: "local/sonnet", Group: "Local", Footer: "← current · 200k"},
				{ID: "local/opus", Title: "Opus · local/opus", Desc: "local/opus", Group: "Local"},
			}}},
		{"effort", tui.KitPickerState{Kind: "effort", Mode: tui.KitPickerSlider, Inline: true,
			Title: "Reasoning effort", SelectedID: "2",
			Items: []tui.KitPickerItem{
				{ID: "0", Title: "Low", Desc: "fast"},
				{ID: "1", Title: "Medium", Desc: "balanced"},
				{ID: "2", Title: "High", Desc: "deeper reasoning"},
			}}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			host := pickerHost()
			host.picker = tc.state
			s := newTestShell(host)
			s.Sync()
			raw := s.Render(80, 24)
			if s.pickerOpen || s.panelOpen || s.dialogs.Modal() {
				t.Fatalf("picker opened as a modal: picker=%v panel=%v modal=%v",
					s.pickerOpen, s.panelOpen, s.dialogs.Modal())
			}
			if !s.menuOpen || s.menuR.Empty() {
				t.Fatal("inline picker did not attach above the composer")
			}
			if s.menuR.Y+s.menuR.H > s.composerR.Y {
				t.Fatalf("menu rect %+v overlaps composer %+v", s.menuR, s.composerR)
			}
			assertFrame(t, raw, 80, 24)
			if s.menuR.W != s.composerR.W {
				t.Fatalf("menu width = %d, want composer width %d", s.menuR.W, s.composerR.W)
			}
			plain := ansi.Strip(raw)
			lines := strings.Split(plain, "\n")
			for y := s.menuR.Y; y < s.menuR.Y+s.menuR.H && y < len(lines); y++ {
				row := []rune(lines[y])
				if s.menuR.X+s.menuR.W > len(row) {
					continue
				}
				seg := string(row[s.menuR.X : s.menuR.X+s.menuR.W])
				if strings.ContainsAny(seg, "╭╮╰╯") {
					t.Fatalf("attached picker still paints a border: %q", seg)
				}
			}
		})
	}
}
