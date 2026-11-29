package tui

import (
	"strings"
	"testing"
)

func TestComposerModelIDUsesMutedForeground(t *testing.T) {
	m := newPanelModel()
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
	if !strings.Contains(style, "38;2;128;128;128") {
		t.Fatalf("model id is not muted: %q", style)
	}
}
