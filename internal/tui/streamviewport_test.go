package tui

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/AlvinPlayz23/myagent/internal/types"
)

// P1: the transcript viewport must never re-measure the whole scrollback on a
// repaint, and must render exactly the visible rows at the requested size.
func TestStreamViewportRendersOnlyVisibleRows(t *testing.T) {
	var v streamViewport
	v.reset(10, 3)
	v.SetContent("a\nb\nc\nd\ne")

	if got, want := v.View(), "a         \nb         \nc         "; got != want {
		t.Fatalf("top view = %q, want %q", got, want)
	}

	v.GotoBottom()
	if got, want := v.View(), "c         \nd         \ne         "; got != want {
		t.Fatalf("bottom view = %q, want %q", got, want)
	}

	if !v.AtBottom() || v.AtTop() {
		t.Fatalf("AtBottom=%v AtTop=%v at tail", v.AtBottom(), v.AtTop())
	}
}

// Short content pads out to the viewport height so the frame keeps its size.
func TestStreamViewportPadsShortContent(t *testing.T) {
	var v streamViewport
	v.reset(4, 4)
	v.SetContent("hi")
	if got, want := v.View(), "hi  \n    \n    \n    "; got != want {
		t.Fatalf("view = %q, want %q", got, want)
	}
}

// Lines wider than the viewport are clipped to the frame width.
func TestStreamViewportTruncatesWideLines(t *testing.T) {
	var v streamViewport
	v.reset(5, 1)
	v.SetContent("abcdefghij")
	got := v.View()
	if w := ansi.StringWidth(got); w != 5 {
		t.Fatalf("view width = %d, want 5 (view = %q)", w, got)
	}
	if !strings.HasPrefix(ansi.Strip(got), "abcde") {
		t.Fatalf("view = %q, want the first five cells", ansi.Strip(got))
	}
}

// Setting identical content is a no-op: that is what keeps idle frames cheap.
func TestStreamViewportSetContentIsIdempotent(t *testing.T) {
	var v streamViewport
	v.reset(10, 2)
	v.SetContent("a\nb\nc")
	v.GotoBottom()
	offset := v.YOffset()
	lines := v.lines

	v.SetContent("a\nb\nc")
	if v.YOffset() != offset {
		t.Fatalf("offset = %d, want %d", v.YOffset(), offset)
	}
	if &v.lines[0] != &lines[0] {
		t.Fatal("identical content rebuilt the line slice")
	}
}

// A shrinking transcript (compaction, fold, resize) must not leave the offset
// stranded past the end.
func TestStreamViewportClampsOnShrink(t *testing.T) {
	var v streamViewport
	v.reset(10, 2)
	v.SetContent("a\nb\nc\nd\ne\nf")
	v.GotoBottom()
	v.SetContent("a")
	if !v.AtBottom() || v.YOffset() != 0 {
		t.Fatalf("offset = %d after shrink, want 0", v.YOffset())
	}
}

func TestStreamViewportWheelScrolls(t *testing.T) {
	var v streamViewport
	v.reset(10, 2)
	v.SetContent("a\nb\nc\nd\ne\nf")

	v, _ = v.Update(tea.MouseWheelMsg{Button: tea.MouseWheelDown})
	if v.YOffset() != mouseWheelScrollRows {
		t.Fatalf("offset after wheel down = %d, want %d", v.YOffset(), mouseWheelScrollRows)
	}
	v, _ = v.Update(tea.MouseWheelMsg{Button: tea.MouseWheelUp})
	if v.YOffset() != 0 {
		t.Fatalf("offset after wheel up = %d, want 0", v.YOffset())
	}
}

// P2: streamed deltas must not compose a frame each. They defer to the ticker,
// which flushes exactly once.
func TestStreamDeltasCoalesceIntoOneRepaint(t *testing.T) {
	m := newModel(nil, nil, nil, newTheme(), newMDRenderer(), "model", "")
	m.onResize(80, 24)
	m.hasSessionTitle = true
	m.working = true
	m.transcript.addUser("hello")
	m.refreshViewport()
	before := m.viewport.content
	m.paintPending = false

	for _, text := range []string{"a", "b", "c", "d", "e"} {
		m.onAgentEvent(types.AgentEvent{
			Type:                  types.EventMessageUpdate,
			AssistantMessageEvent: &types.AssistantMessageEvent{Type: "text_delta", Delta: text},
		})
		if !m.paintPending {
			t.Fatal("delta did not mark the view dirty")
		}
		// No per-delta compose: the painted frame is still the pre-burst one.
		if m.viewport.content != before {
			t.Fatal("a streamed delta repainted the viewport")
		}
	}

	// The deferred text must be on screen before the tick, so a stream that
	// stops mid-frame never shows stale output.
	if !strings.Contains(ansi.Strip(m.View().Content), "hello") {
		t.Fatal("view lost previously painted content")
	}
	if m.paintPending {
		t.Fatal("View did not flush the deferred repaint")
	}
	// Every delta landed in the transcript.
	got := m.transcript.render(m.width)
	for _, want := range []string{"a", "b", "c", "d", "e"} {
		if !strings.Contains(got, want) {
			t.Fatalf("transcript missing delta %q", want)
		}
	}
}

// Structural events must still paint immediately: a stalled stream or a tool
// row cannot wait for the ticker.
func TestStructuralEventsPaintImmediately(t *testing.T) {
	m := newModel(nil, nil, nil, newTheme(), newMDRenderer(), "model", "")
	m.onResize(80, 24)
	m.hasSessionTitle = true
	m.refreshViewport()

	m.onAgentEvent(types.AgentEvent{Type: types.EventToolExecutionStart, ToolCallID: "1", ToolName: "bash"})
	if m.paintPending {
		t.Fatal("tool start deferred its paint; structural events must paint now")
	}
	if !strings.Contains(ansi.Strip(m.viewport.View()), "Ran") {
		t.Fatalf("tool row not painted: %q", ansi.Strip(m.viewport.View()))
	}
}

// An idle ticker must not compose frames when nothing changed.
func TestIdleTickDoesNotRepaint(t *testing.T) {
	m := newModel(nil, nil, nil, newTheme(), newMDRenderer(), "model", "")
	m.onResize(80, 24)
	m.hasSessionTitle = true
	m.transcript.addUser("settled")
	m.refreshViewport()

	before := m.viewport.content
	m.update(tickMsg{})
	if m.viewport.content != before {
		t.Fatal("idle tick repainted the transcript")
	}
}
