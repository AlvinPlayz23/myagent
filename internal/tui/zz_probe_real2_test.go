package tui

import (
	"fmt"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
)

func resizeTo(m *model, w, h int) {
	m.Update(tea.WindowSizeMsg{Width: w, Height: h})
}

func TestZZProbeResized(t *testing.T) {
	m := newPanelModel()
	resizeTo(m, 100, 30)
	tr := m.transcript
	tr.setAnimations(false)

	fmt.Println("===== HOME (empty, resized) =====")
	fmt.Println(ansi.Strip(m.View().Content))
	fmt.Println("===== SESSION =====")
	tr.addUser("refactor the session picker so the current row is just a row")
	tr.beginAssistant()
	tr.appendAssistantDelta("Here's the plan: split the picker into a view model and a row renderer, then wire click targets back to selection state.")
	tr.endAssistant()
	resizeTo(m, 100, 30)
	fmt.Println(ansi.Strip(m.View().Content))
	fmt.Printf("\ncomposerH=%d inputH=%d vp=%d fixed=%d\n", m.composerHeight(), m.input.Height(), m.viewportHeight(), m.fixedHeight())
}
