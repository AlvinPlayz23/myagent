package tui

import (
	"testing"

	tea "charm.land/bubbletea/v2"
)

// A drag in the composer must copy only the typed prompt slice, never
// transcript text, and must not start a transcript selection.
func TestComposerDragCopiesPromptOnly(t *testing.T) {
	m := newModel(nil, nil, nil, newTheme(), newMDRenderer(), "model", "")
	m.onResize(80, 24)
	m.input.SetValue("hello world goodbye")
	var copied string
	m.clipboardWrite = func(text string) error { copied = text; return nil }

	// Boxed frame at width 80: border col 0, gap col 1, '>' col 2, gap col 3,
	// so text starts at column 4 on block row 1 (below the top border).
	m.composerPress(1, 4, 80)  // before 'h'
	m.composerDrag(1, 15, 80)  // after "hello world"
	m.composerRelease(1, 15, 80)
	if copied != "hello world" {
		t.Fatalf("copied = %q, want %q", copied, "hello world")
	}
	if m.selection != nil {
		t.Fatal("composer drag started a transcript selection")
	}
}

// Double-click in the composer selects the word under the press.
func TestComposerDoubleClickSelectsWord(t *testing.T) {
	m := newModel(nil, nil, nil, newTheme(), newMDRenderer(), "model", "")
	m.onResize(80, 24)
	m.input.SetValue("hello world")
	var copied string
	m.clipboardWrite = func(text string) error { copied = text; return nil }

	for range 2 {
		m.composerPress(1, 10, 80) // inside "world"
		m.composerRelease(1, 10, 80)
	}
	if copied != "world" {
		t.Fatalf("copied = %q, want world", copied)
	}
	if m.composerSel == nil || !m.composerSel.kept {
		t.Fatal("word selection was not kept")
	}
}

// Legacy path: a press recorded via View's composer bounds routes to the
// prompt selection.
func TestLegacyComposerPressRoutesToPrompt(t *testing.T) {
	m := newModel(nil, nil, nil, newTheme(), newMDRenderer(), "model", "")
	m.onResize(80, 24)
	m.input.SetValue("hello world")
	var copied string
	m.clipboardWrite = func(text string) error { copied = text; return nil }
	_ = m.View() // records composerStartY/EndY

	row := m.composerStartY + 1 // first content row below the top border
	m.onMouseClick(tea.MouseClickMsg{X: 4, Y: row, Button: tea.MouseLeft})
	m.onMouseMotion(tea.MouseMotionMsg{X: 15, Y: row, Button: tea.MouseLeft})
	m.onMouseRelease(tea.MouseReleaseMsg{X: 15, Y: row, Button: tea.MouseLeft})
	if copied != "hello world" {
		t.Fatalf("copied = %q, want %q", copied, "hello world")
	}
	if m.selection != nil {
		t.Fatal("legacy composer drag started a transcript selection")
	}
}
