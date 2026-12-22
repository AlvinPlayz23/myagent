package app

import (
	"fmt"
	"testing"

	"github.com/AlvinPlayz23/myagent/internal/tui"
	"github.com/charmbracelet/x/ansi"
)

// Probe frames using the test suite's own fakeHost so geometry matches goldens.
func probeFrame(label string, setup func(*fakeHost), w, h int) {
	host := &fakeHost{}
	if setup != nil {
		setup(host)
	}
	s := newShell(host)
	s.Resize(w, h)
	frame := ansi.Strip(s.Render(w, h))
	fmt.Printf("\n===== %s %dx%d =====\n%s\n", label, w, h, frame)
}

func TestZZProbeFrame(t *testing.T) {
	probeFrame("transcript", func(h *fakeHost) {
		h.blocks = []*fakeBlock{
			{lines: []string{"  you › hello there"}, kind: "user"},
			{lines: []string{"  assistant › ready to go"}, kind: "assistant"},
			{lines: []string{"  read GOTUI.md", "  section 3.0.D"}, kind: "tool"},
		}
		h.composer = "> draft prompt"
		h.composerH = 2
		h.footer = tui.KitFooter{Cwd: "~/src/myagent"}
	}, 100, 30)

	probeFrame("welcome", func(h *fakeHost) {
		h.welcome = true
		h.welcomeText = "  MYAGENT\n  kit shell"
		h.composer = "> ask anything"
		h.composerH = 2
	}, 80, 24)

	probeFrame("chrome", func(h *fakeHost) {
		h.blocks = []*fakeBlock{
			{lines: []string{"hello world"}, kind: "user"},
			{lines: []string{"working on it"}, kind: "assistant"},
		}
		h.composer = "> draft"
		h.composerH = 1
		h.tabs = []tui.KitTab{{ID: "a", Title: "fix-tabs", Busy: true}, {ID: "b", Title: "other"}}
		h.activeTab = "a"
		h.barTitle = "Usage"
		h.barRows = []tui.KitStat{{Label: "Tokens", Value: "12.4k"}, {Label: "Cost", Value: "$0.03"}}
		h.todos = []tui.KitTodo{{Text: "wire chrome", Status: tui.KitTodoDone}, {Text: "ship", Status: tui.KitTodoActive}}
		h.footer = tui.KitFooter{Cwd: "~/src/myagent", File: "shell.go"}
	}, 120, 34)
}
