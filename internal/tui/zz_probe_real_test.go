package tui

import (
	"fmt"
	"testing"

	"github.com/charmbracelet/x/ansi"

	"github.com/AlvinPlayz23/myagent/internal/types"
)

func TestZZProbeRealBlocks(t *testing.T) {
	m := newPanelModel()
	m.width, m.height = 100, 30
	tr := m.transcript
	tr.setShowThinking(true)
	tr.setAnimations(false)
	tr.addUser("refactor the session picker so the current row is just a row")
	tr.beginAssistant()
	tr.appendAssistantDelta("Here's the plan. I'll split the picker into a view model and a row renderer, then wire the click targets back to the selection state so the highlight stays honest at every width.\n\n- one\n- two\n\n```go\nfunc main() {}\n```")
	tr.endAssistant()
	tr.startTool("c1", "read", map[string]any{"path": "GOTUI.md"})
	tr.endTool("c1", &types.ToolResult{}, false)
	// 	note: c1 ends empty; inject output through a fresh block below
	tr.startTool("c2", "bash", map[string]any{"command": "go test ./..."})
	tr.endTool("c2", &types.ToolResult{}, false)
	tr.addCompletionNotice("done in 1.2s")
	tr.addErrorText("request failed: 429 rate limited")

	w := 96
	fmt.Println("======= BLOCK RENDERS =======")
	for _, b := range tr.blocks {
		fmt.Printf("--- kind %d ---\n%s\n", b.kind, ansi.Strip(tr.renderBlock(b, w)))
	}

	fmt.Println("======= WELCOME =======")
	m2 := newPanelModel()
	m2.width, m2.height = 100, 30
	fmt.Println(ansi.Strip(m2.KitWelcome(96, 12)))

	fmt.Println("======= COMPOSER =======")
	m3 := newPanelModel()
	m3.width = 80
	fmt.Println(ansi.Strip(m3.renderComposerAt(80)))
	fmt.Println("--- composer with text ---")
	m3.input.SetValue("explain the tool grouping heuristic")
	fmt.Println(ansi.Strip(m3.renderComposerAt(80)))
}
