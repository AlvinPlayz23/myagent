package tui

import (
	"fmt"
	"os"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
)

func TestZZDumpKitStrings(t *testing.T) {
	m := newPanelModel()
	m.Update(tea.WindowSizeMsg{Width: 100, Height: 30})
	tr := m.transcript
	tr.setAnimations(false)

	// Home strings the kit shell would paint
	fmt.Fprintln(os.Stderr, "=== KitWelcome(75,8) ===")
	fmt.Fprintln(os.Stderr, ansi.Strip(m.KitWelcome(75, 8)))
	fmt.Fprintln(os.Stderr, "=== KitComposer(75) ===")
	fmt.Fprintln(os.Stderr, ansi.Strip(m.KitComposer(75)))
	fmt.Fprintln(os.Stderr, "=== KitFooter ===")
	fmt.Fprintf(os.Stderr, "%+v\n", m.KitFooter())
	fmt.Fprintln(os.Stderr, "=== KitTodo ===")
	fmt.Fprintf(os.Stderr, "%+v\n", m.KitTodos())
	fmt.Fprintln(os.Stderr, "=== Sidebar ===")
	title, rows := m.KitSidebar()
	fmt.Fprintf(os.Stderr, "%q %+v\n", title, rows)
}
