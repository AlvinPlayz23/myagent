package tui

import (
	"encoding/json"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/AlvinPlayz23/myagent/internal/subagent"
	"github.com/AlvinPlayz23/myagent/internal/tools"
)

// fakeAgentModel builds a model whose baseRegistry holds a real
// *subagent.Tool with live runs registered directly (no provider needed:
// these tests exercise the strip/picker/detail state machine, not the
// child loop — that is covered in internal/subagent).
func fakeAgentModel(t *testing.T, runs ...fakeRunSpec) (*model, *subagent.Tool) {
	t.Helper()
	st := subagent.New()
	reg := tools.NewRegistry(st)
	m := newModel(nil, nil, nil, newTheme(), newMDRenderer(), "model", "")
	m.baseRegistry = reg
	m.onResize(80, 24)
	for _, spec := range runs {
		st.RegisterRunForTest(spec.id, spec.prompt, spec.model)
	}
	return m, st
}

type fakeRunSpec struct {
	id     string
	prompt string
	model  string
}

func TestAgentsStripRendersRows(t *testing.T) {
	m, _ := fakeAgentModel(t,
		fakeRunSpec{id: "task-aaa", prompt: "fix the parser", model: "p/m1"},
		fakeRunSpec{id: "task-bbb", prompt: "write tests", model: "p/m2"},
	)
	if m.agentsStripHeight() <= 0 {
		t.Fatal("strip height = 0 with live runs")
	}
	out := m.renderAgentsStrip()
	if !strings.Contains(out, "task-aaa") || !strings.Contains(out, "fix the parser") {
		t.Fatalf("strip missing first run:\n%s", out)
	}
	if !strings.Contains(out, "task-bbb") {
		t.Fatalf("strip missing second run:\n%s", out)
	}
	// View wires the strip in above the composer.
	frame := m.View()
	if !strings.Contains(frame.Content, "task-aaa") {
		t.Fatalf("frame missing strip:\n%s", frame.Content)
	}
}

func TestAgentsPickerNavAbortAndEsc(t *testing.T) {
	m, st := fakeAgentModel(t,
		fakeRunSpec{id: "task-aaa", prompt: "one", model: "p/m1"},
		fakeRunSpec{id: "task-bbb", prompt: "two", model: "p/m2"},
	)
	m.openAgentsPicker()
	if m.agents.mode != agentModePicker {
		t.Fatal("picker did not open")
	}
	// Down moves selection; x aborts the selected run only. A key press
	// needs Code set — Text alone yields keystroke "\x00".
	m.onKey(tea.KeyPressMsg(tea.Key{Code: tea.KeyDown}))
	if m.agents.sel != 1 {
		t.Fatalf("sel = %d, want 1", m.agents.sel)
	}
	m.onKey(tea.KeyPressMsg(tea.Key{Text: "x", Code: 'x'}))
	snapA, _ := st.LiveSnapshot("task-aaa")
	snapB, _ := st.LiveSnapshot("task-bbb")
	if snapA.Aborting {
		t.Fatal("task-aaa aborted by x on task-bbb")
	}
	if !snapB.Aborting {
		t.Fatal("task-bbb not aborting after x")
	}
	// Esc collapses back to the passive strip.
	m.onKey(tea.KeyPressMsg(tea.Key{Code: tea.KeyEscape}))
	if m.agents.mode != agentModeStrip {
		t.Fatalf("mode = %v, want strip", m.agents.mode)
	}
}

func TestAgentsDetailPromptOnceForLongPrompt(t *testing.T) {
	m, st := fakeAgentModel(t, fakeRunSpec{id: "task-long", prompt: "unused", model: "p/m1"})
	longPrompt := strings.Repeat("pace the searches. ", 12) // ~228 runes: preview truncates at 120
	st.SeedTrajectoryForTest("task-long", []subagent.PublicMessage{
		{Role: "user", Text: longPrompt},
		{Role: "assistant", Text: "starting cycle 1"},
	})
	m.openAgentDetail("task-long")
	if m.agents.viewTr == nil {
		t.Fatal("no detail transcript")
	}
	users := 0
	for _, b := range m.agents.viewTr.blocks {
		if b.kind == blockUser {
			users++
			if len([]rune(b.text)) < len([]rune(longPrompt)) {
				t.Fatalf("user block = %d runes, want full prompt (%d)", len([]rune(b.text)), len([]rune(longPrompt)))
			}
		}
	}
	if users != 1 {
		t.Fatalf("user blocks = %d, want exactly 1", users)
	}
}

func TestAgentsDetailViewPreservesMainTranscript(t *testing.T) {
	m, st := fakeAgentModel(t, fakeRunSpec{id: "task-aaa", prompt: "fix it", model: "p/m1"})
	st.SeedTrajectoryForTest("task-aaa", []subagent.PublicMessage{
		{Role: "assistant", Text: "working on it", ToolCalls: []subagent.PublicToolCall{
			{ID: "c1", Name: "read", Arguments: json.RawMessage(`{"path":"main.go"}`)},
		}},
		{Role: "toolResult", ToolCallID: "c1", ToolName: "read", Text: "file contents"},
	})

	mainBefore := len(m.transcript.blocks)
	m.openAgentDetail("task-aaa")
	if m.agents.mode != agentModeDetail || m.agents.viewTr == nil {
		t.Fatal("detail did not open")
	}
	rendered := ansi.Strip(m.agents.viewTr.render(m.width))
	for _, want := range []string{"fix it", "working on it", "file contents"} {
		if !strings.Contains(rendered, want) {
			t.Fatalf("detail transcript missing %q:\n%s", want, rendered)
		}
	}
	if len(m.transcript.blocks) != mainBefore {
		t.Fatal("main transcript mutated while viewing a child")
	}
	// Esc returns with the main transcript intact.
	m.onKey(tea.KeyPressMsg(tea.Key{Code: tea.KeyEscape}))
	if m.agents.mode != agentModeStrip {
		t.Fatalf("mode after esc = %v, want strip", m.agents.mode)
	}
	if len(m.transcript.blocks) != mainBefore {
		t.Fatal("main transcript mutated after Esc")
	}
}

func TestAgentsKitProjections(t *testing.T) {
	m, _ := fakeAgentModel(t, fakeRunSpec{id: "task-aaa", prompt: "fix it", model: "p/m1"})
	dock := m.KitDock()
	if len(dock.Rows) != 1 || !strings.Contains(dock.Rows[0].Text, "fix it") {
		t.Fatalf("dock = %+v", dock.Rows)
	}
	m.openAgentsPicker()
	state, ok := m.KitPicker()
	if !ok || state.Kind != "agents" || len(state.Items) != 1 || state.Items[0].ID != "task-aaa" {
		t.Fatalf("kit picker = %+v ok=%v", state, ok)
	}
	if state.SelectedID != "task-aaa" {
		t.Fatalf("SelectedID = %q", state.SelectedID)
	}
	// Accept (enter key parity) opens detail; blocks swap to the child.
	m.KitPickerAccept("task-aaa")
	if m.agents.mode != agentModeDetail {
		t.Fatal("KitPickerAccept did not open detail")
	}
	if len(m.KitBlocks()) == 0 {
		t.Fatal("kit detail has no blocks")
	}
	m.KitPickerCancel()
	if m.agents.mode == agentModePicker {
		t.Fatal("cancel after detail should not reopen picker")
	}
}
