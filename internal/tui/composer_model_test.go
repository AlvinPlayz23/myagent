package tui

import (
	"context"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/AlvinPlayz23/myagent/internal/agent"
	"github.com/AlvinPlayz23/myagent/internal/llm"
	modelcatalog "github.com/AlvinPlayz23/myagent/internal/models"
)

func TestComposerModelIDUsesMutedForeground(t *testing.T) {
	m := newPanelModel()
	m.promptStyle = promptDefault
	m.syncComposerStyle()
	m.modelID = "openai/gpt-5"
	out := m.renderComposerAt(80)
	idx := strings.Index(out, m.modelID)
	if idx < 0 {
		t.Fatalf("model id missing from composer:\n%s", out)
	}
	start := strings.LastIndex(out[:idx], "\x1b[")
	if start < 0 {
		t.Fatalf("model id has no style prefix: %q", out)
	}
	style := out[start:idx]
	if !strings.Contains(style, "38;2;136;136;136") {
		t.Fatalf("model id is not muted: %q", style)
	}
}

// TestComposerRepaintsOnModelSwitch guards against a stale composer after
// switching models from the welcome/home screen. The retained kit shell caches
// the composer string and only re-reads it when KitComposerRev changes; that
// counter used to advance only on key/paste, so the model label kept showing
// the previous model until the user typed. The revision must track the painted
// model state, and a switch run through the real Update loop must repaint.
func TestComposerRepaintsOnModelSwitch(t *testing.T) {
	q := newMsgQueue()
	r := newRunner(agent.Config{}, q, nil)
	m := newModel(context.Background(), r, q, newTheme(), newMDRenderer(), "openai/gpt-2", "")
	m.availableModels = func() []modelcatalog.Model {
		return []modelcatalog.Model{
			{Provider: "openai", ID: "gpt-2"},
			{Provider: "openai", ID: "gpt-1"},
		}
	}
	m.selectModel = func(provider, id string) (llm.Provider, llm.Model, error) {
		return r.cfg.Provider, llm.Model{Provider: provider, ID: id}, nil
	}

	before := m.KitComposerRev()
	m.input.SetValue("/models openai/gpt-1")
	m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})

	if m.modelID != "openai/gpt-1" {
		t.Fatalf("modelID = %q, want openai/gpt-1", m.modelID)
	}
	if got := m.KitComposerRev(); got == before {
		t.Fatalf("composer revision did not change on model switch (stuck at %d)", got)
	}
	// The model label lives on the classic raised panel; the boxed default
	// carries it in the footer instead.
	m.promptStyle = promptDefault
	m.syncComposerStyle()
	out := m.renderComposerAt(80)
	if !strings.Contains(out, "openai/gpt-1") {
		t.Fatalf("composer still shows the previous model after switch:\n%s", out)
	}
	if strings.Contains(out, "openai/gpt-2") {
		t.Fatalf("composer still shows the stale model id:\n%s", out)
	}
}
