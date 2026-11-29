package plugin

import (
	"strings"
	"testing"
)

func TestShellToolSetSessionIDRebindsTemplate(t *testing.T) {
	tool := NewShellTool(ToolDef{
		Name:       "echo-session",
		Command:    "printf {{.sessionId}}",
		Parameters: map[string]any{"type": "object", "properties": map[string]any{}},
	}, "/work", "")
	if got, err := tool.Render(nil); err != nil || !strings.Contains(got, "''") {
		t.Fatalf("empty session render = %q, %v", got, err)
	}
	tool.SetSessionID("abc123")
	got, err := tool.Render(nil)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(got, "abc123") {
		t.Fatalf("SetSessionID did not rebind template: %q", got)
	}
}
