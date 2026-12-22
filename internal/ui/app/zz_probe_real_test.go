package app

import (
	"fmt"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/AlvinPlayz23/myagent/internal/tui"
)

func zzStrip(s string) string {
	lines := strings.Split(ansi.Strip(s), "\n")
	for i, l := range lines {
		lines[i] = strings.TrimRight(l, " ")
	}
	return strings.Join(lines, "\n")
}

func TestZZProbeRealWelcome(t *testing.T) {
	p := tui.NewProbe()
	p.Resize(100, 30)
	fmt.Println("===== WELCOME 100x30 =====")
	fmt.Println(zzStrip(p.Render()))
	p.Resize(80, 24)
	fmt.Println("===== WELCOME 80x24 =====")
	fmt.Println(zzStrip(p.Render()))
}

func TestZZProbeRealSession(t *testing.T) {
	p := tui.NewProbe()
	p.Title("refactor session picker")
	p.User("refactor the session picker so the current row is just a row")
	p.Assistant("Here's the plan. I'll split the picker into a view model and a row renderer, then wire the click targets back to the selection state so the highlight stays honest at every width.\n\n- one\n- two\n\n```go\nfunc main() {}\n```")
	p.Thinking("Let me look at the current picker implementation first. The rows are rendered by a legacy function and I need to see how selection is tracked before changing anything.")
	p.EndThinking()
	p.ToolEnd("c1", "read", map[string]any{"path": "internal/tui/kit.go"}, "package tui\n\nfunc x() {}\nline\nline\nline", false, 300*time.Millisecond)
	p.ToolEnd("c2", "read", map[string]any{"path": "internal/tui/model.go"}, "line\nline", false, 120*time.Millisecond)
	p.ToolEnd("c3", "bash", map[string]any{"command": "go test ./internal/tui"}, "ok\nok\nok\nok\nok", false, 1400*time.Millisecond)
	p.ToolEnd("c4", "edit", map[string]any{"path": "internal/tui/tool_views.go", "old_string": "a", "new_string": "b"}, "edited", false, 90*time.Millisecond)
	p.Done(2100 * time.Millisecond)
	p.Resize(100, 32)
	fmt.Println("===== SESSION 100x32 =====")
	fmt.Println(zzStrip(p.Render()))
}

func TestZZProbeRealPickers(t *testing.T) {
	p := tui.NewProbe()
	p.Title("refactor session picker")
	p.Resize(100, 30)
	// ctrl+p modal palette
	p.Key(tea.KeyPressMsg(tea.Key{Code: 'p', Mod: tea.ModCtrl}))
	fmt.Println("===== CTRL+P COMMANDS 100x30 =====")
	fmt.Println(zzStrip(p.Render()))

	p2 := tui.NewProbe()
	p2.Title("refactor session picker")
	p2.Resize(100, 30)
	p2.Type("/customize")
	p2.Key(tea.KeyPressMsg(tea.Key{Code: tea.KeyEnter}))
	fmt.Println("===== CUSTOMIZE 100x30 =====")
	fmt.Println(zzStrip(p2.Render()))

	p3 := tui.NewProbe()
	p3.Title("refactor session picker")
	p3.Resize(100, 30)
	p3.Type("/models")
	p3.Key(tea.KeyPressMsg(tea.Key{Code: tea.KeyEnter}))
	fmt.Println("===== MODELS (empty) 100x30 =====")
	fmt.Println(zzStrip(p3.Render()))

	p4 := tui.NewProbe()
	p4.Title("refactor session picker")
	p4.Resize(100, 30)
	p4.Type("/export")
	p4.Key(tea.KeyPressMsg(tea.Key{Code: tea.KeyEnter}))
	fmt.Println("===== EXPORT FORMAT 100x30 =====")
	fmt.Println(zzStrip(p4.Render()))
}

func TestZZProbeRealChrome(t *testing.T) {
	p := tui.NewProbe()
	p.Title("refactor session picker")
	p.User("explain this repo")
	p.Assistant("Working on it.")
	p.Working(true)
	p.ToolStart("c1", "bash", map[string]any{"command": "go test ./..."})
	p.Type("/usage")
	p.Key(tea.KeyPressMsg(tea.Key{Code: tea.KeyEnter}))
	p.Resize(120, 32)
	fmt.Println("===== WORKING+USAGE 120x32 =====")
	fmt.Println(zzStrip(p.Render()))
	p.Resize(100, 30)
	fmt.Println("===== WORKING+USAGE 100x30 =====")
	fmt.Println(zzStrip(p.Render()))
}

func TestZZProbeRealMenu(t *testing.T) {
	p := tui.NewProbe()
	p.Resize(100, 30)
	p.Type("/")
	fmt.Println("===== SLASH MENU 100x30 =====")
	fmt.Println(zzStrip(p.Render()))
}

func TestZZProbeRealExpanded(t *testing.T) {
	p := tui.NewProbe()
	p.Title("expanded")
	p.User("show me everything")
	p.Thinking("First line of reasoning.\nSecond line of reasoning.\nThird line of reasoning.\nFourth line of reasoning.")
	p.EndThinking()
	p.ToolEnd("r1", "read", map[string]any{"path": "internal/tui/kit.go"}, "package tui\n\nfunc x() {}\nline\nline\nline", false, 300*time.Millisecond)
	p.ToolEnd("e1", "edit", map[string]any{"path": "internal/tui/kit.go", "edits": []any{map[string]any{"oldText": "old line\nsame", "newText": "new line\nsame"}}}, "edited", false, 400*time.Millisecond)
	p.ToolEnd("w1", "write", map[string]any{"path": "internal/tui/new.go", "content": "package tui\n\nfunc y() {}\n"}, "wrote", false, 200*time.Millisecond)
	p.ToolEnd("b1", "bash", map[string]any{"command": "git status --short"}, " M internal/tui/model.go\n?? temp.txt\n", false, 2*time.Second)
	p.ToolEnd("ws1", "websearch", map[string]any{"query": "go tui"}, "## [Go TUI](https://example.com/go-tui)\nAn excerpt about Go TUI libraries.\n## [Second](https://example.org/two)\nAnother excerpt.\n", false, 900*time.Millisecond)
	p.ToolEnd("s1", "subagent", map[string]any{"prompt": "audit the renderer", "description": "audit the renderer"}, "<task_result>Found two issues in the renderer.</task_result>", false, 4*time.Second)
	p.ToolEnd("x1", "bash", map[string]any{"command": "false"}, "command failed: exit status 1", true, 50*time.Millisecond)
	p.Expand()
	p.Resize(100, 50)
	fmt.Println("===== EXPANDED 100x50 =====")
	fmt.Println(zzStrip(p.Render()))
}

func TestZZProbeRealEffortAndDock(t *testing.T) {
	p := tui.NewProbe()
	p.Title("effort")
	p.User("hello")
	p.Resize(100, 30)
	p.Effort()
	fmt.Println("===== EFFORT SLIDER 100x30 =====")
	fmt.Println(zzStrip(p.Render()))

	p2 := tui.NewProbe()
	p2.Title("dock")
	p2.User("queued test")
	p2.Queue("follow up number one with a long text that might truncate somewhere near the end of the dock row")
	p2.Queue("second")
	p2.Status("Queued 2 follow-ups.")
	p2.Resize(100, 30)
	fmt.Println("===== DOCK 100x30 =====")
	fmt.Println(zzStrip(p2.Render()))

	p3 := tui.NewProbe()
	p3.Resize(60, 20)
	fmt.Println("===== WELCOME 60x20 =====")
	fmt.Println(zzStrip(p3.Render()))
	p3.Resize(80, 24)
	p3.Title("narrow")
	p3.User("narrow width session check with a fairly long prompt that should wrap across two lines nicely")
	p3.Assistant("Short answer.")
	p3.Resize(80, 24)
	fmt.Println("===== SESSION 80x24 =====")
	fmt.Println(zzStrip(p3.Render()))
}

func TestZZProbeRealTranscriptVariants(t *testing.T) {
	p := tui.NewProbe()
	p.Title("variants")
	p.User("do several things")
	p.Error("provider error: rate limited (429) — retry in 3s")
	p.Notice("Compacted 12 messages into a summary")
	p.RetryNotice("Retrying in 2s (attempt 2/5)", "upstream 503: service unavailable\nsecond line detail")
	p.ToolEnd("b1", "bash", map[string]any{"command": "git status --short"}, " M internal/tui/model.go\n?? temp.txt\n", false, 2*time.Second)
	p.ToolEnd("e1", "edit", map[string]any{"path": "internal/tui/kit.go", "old_string": "old line\nsame", "new_string": "new line\nsame"}, "", false, 400*time.Millisecond)
	p.ToolEnd("s1", "subagent", map[string]any{"prompt": "audit the renderer", "description": "audit the renderer"}, "Found two issues in the renderer.", false, 4*time.Second)
	p.Resize(100, 40)
	fmt.Println("===== VARIANTS 100x40 =====")
	fmt.Println(zzStrip(p.Render()))
}
