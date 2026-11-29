package tui

import (
	"fmt"
	"strings"
	"testing"

	"github.com/AlvinPlayz23/myagent/internal/types"
	"github.com/charmbracelet/x/ansi"
)

func renderToolView(t *testing.T, name string, args map[string]any, output string) string {
	t.Helper()
	tr := newTranscript(newTheme(), newMDRenderer())
	tr.startTool("call-"+name, name, args)
	tr.blocks[len(tr.blocks)-1].toolTimed = false
	tr.endTool("call-"+name, types.TextResult(output, nil), false)
	return ansi.Strip(tr.renderTool(tr.blocks[0], 80))
}

func TestToolViewsUseDistinctSuccessGlyphs(t *testing.T) {
	cases := map[string]string{
		"read":      "→",
		"write":     "←",
		"edit":      "←",
		"bash":      "$",
		"websearch": "⌕",
		"subagent":  "◆",
		"plugin":    "✓",
	}
	for name, glyph := range cases {
		got := renderToolView(t, name, nil, "ok")
		if !strings.HasPrefix(got, "   "+glyph+" ") {
			t.Errorf("%s success row = %q, want glyph %q", name, strings.SplitN(got, "\n", 2)[0], glyph)
		}
	}
}

func TestPendingAndFailedKeepStatusGlyphs(t *testing.T) {
	tr := newTranscript(newTheme(), newMDRenderer())
	tr.setAnimations(false)
	tr.startTool("c1", "read", map[string]any{"path": "a.go"})
	if got := ansi.Strip(tr.renderTool(tr.blocks[0], 80)); !strings.HasPrefix(got, "   │ read a.go") {
		t.Fatalf("pending read = %q", got)
	}
	tr.endTool("c1", types.TextResult("nope", nil), true)
	if got := ansi.Strip(tr.renderTool(tr.blocks[0], 80)); !strings.HasPrefix(got, "   ✗ read a.go") {
		t.Fatalf("failed read = %q", got)
	}
}

func TestBashPromptAppearsInEveryState(t *testing.T) {
	tr := newTranscript(newTheme(), newMDRenderer())
	tr.setAnimations(false)
	tr.startTool("c1", "bash", map[string]any{"command": "go test ./..."})
	if got := ansi.Strip(tr.renderTool(tr.blocks[0], 80)); !strings.HasPrefix(got, "   │ $ go test ./...") {
		t.Fatalf("pending bash = %q", got)
	}
	tr.endTool("c1", types.TextResult("ok", nil), false)
	if got := ansi.Strip(tr.renderTool(tr.blocks[0], 80)); !strings.HasPrefix(got, "   $ go test ./...") {
		t.Fatalf("completed bash = %q", got)
	}
	tr.blocks[0].toolErr = true
	tr.blocks[0].cacheValid = false
	if got := ansi.Strip(tr.renderTool(tr.blocks[0], 80)); !strings.HasPrefix(got, "   ✗ $ go test ./...") {
		t.Fatalf("failed bash = %q", got)
	}
}

func TestReadMetadataIncludesRangeArgs(t *testing.T) {
	got := renderToolView(t, "read", map[string]any{
		"path": "a.go", "offset": float64(12), "limit": float64(30),
	}, "one\ntwo")
	if !strings.Contains(got, "offset=12 · limit=30 · 2 lines") {
		t.Fatalf("read metadata missing range: %q", got)
	}
}

func TestReadPreviewCapsAtFourLines(t *testing.T) {
	output := "1\n2\n3\n4\n5\n6\n7\n8"
	got := renderToolView(t, "read", map[string]any{"path": "a.go"}, output)
	if !strings.Contains(got, "more lines, ctrl+o to expand") {
		t.Fatalf("read preview has no hint: %q", got)
	}
	if strings.Contains(got, "\n     5\n") {
		t.Fatalf("read preview leaked line 5: %q", got)
	}
	if !strings.Contains(got, "     4") {
		t.Fatalf("read preview missing line 4: %q", got)
	}
}

func TestBashDropsEchoAndTailsOutput(t *testing.T) {
	output := "go test ./...\nold line\nnear end\nlast line"
	got := renderToolView(t, "bash", map[string]any{"command": "go test ./..."}, output)
	lines := strings.Split(got, "\n")
	if len(lines) != 5 || lines[1] != "     └ 4 lines · 41 B" {
		t.Fatalf("bash body kept the echoed command: %q", got)
	}
	for i, want := range []string{"     old line", "     near end", "     last line"} {
		// lipgloss pads styled lines to the widest line in the block.
		if got := strings.TrimRight(lines[2+i], " "); got != want {
			t.Fatalf("bash body line %d = %q, want %q", i, got, want)
		}
	}
}

func TestBashTailsLongOutputWithEarlierHint(t *testing.T) {
	output := strings.Join([]string{
		"go build ./...", "a", "b", "c", "d", "e", "f", "g", "h", "i", "j",
	}, "\n")
	got := renderToolView(t, "bash", map[string]any{"command": "go build ./..."}, output)
	if !strings.Contains(got, "earlier lines, ctrl+o to expand") {
		t.Fatalf("bash tail hint missing: %q", got)
	}
	if strings.Contains(got, "     a\n") {
		t.Fatalf("bash preview kept the head: %q", got)
	}
}

func TestEditMetadataCountsEditsAndDiff(t *testing.T) {
	tr := newTranscript(newTheme(), newMDRenderer())
	tr.startTool("c1", "edit", map[string]any{
		"path": "a.go",
		"edits": []any{
			map[string]any{"oldText": "old", "newText": "new"},
			map[string]any{"oldText": "gone", "newText": ""},
		},
	})
	tr.blocks[0].toolTimed = false
	tr.endTool("c1", types.TextResult("ok", nil), false)
	got := ansi.Strip(tr.renderTool(tr.blocks[0], 80))
	if !strings.Contains(got, "2 edits · +2 -2") {
		t.Fatalf("edit metadata missing counts: %q", got)
	}
}

func TestWriteMetadataCountsAddedLines(t *testing.T) {
	tr := newTranscript(newTheme(), newMDRenderer())
	tr.startTool("c1", "write", map[string]any{"path": "a.go", "content": "one\ntwo\n"})
	tr.blocks[0].toolTimed = false
	tr.endTool("c1", types.TextResult("ok", nil), false)
	got := ansi.Strip(tr.renderTool(tr.blocks[0], 80))
	if !strings.Contains(got, "     └ +3") {
		t.Fatalf("write metadata missing additions: %q", got)
	}
}

func TestWebSearchRendersClickableHits(t *testing.T) {
	output := "## [Go release](https://go.dev/doc)\n\nGo notes\n\n" +
		"## [Other](https://example.com/x)\n\nOther notes"
	tr := newTranscript(newTheme(), newMDRenderer())
	tr.startTool("c1", "websearch", map[string]any{"query": "go release"})
	tr.blocks[0].toolTimed = false
	tr.endTool("c1", types.TextResult(output, nil), false)
	rendered := tr.renderTool(tr.blocks[0], 80)
	plain := ansi.Strip(rendered)
	if !strings.Contains(plain, "   ⌕ websearch go release") {
		t.Fatalf("websearch header = %q", plain)
	}
	if !strings.Contains(plain, "     └ 2 results") {
		t.Fatalf("websearch result count missing: %q", plain)
	}
	for _, want := range []string{"› Go release", "https://go.dev/doc", "› Other", "https://example.com/x"} {
		if !strings.Contains(plain, want) {
			t.Fatalf("websearch body missing %q: %q", want, plain)
		}
	}
	if !strings.HasPrefix(ansi.Strip(rendered), "   ⌕ websearch") {
		t.Fatalf("websearch glyph missing: %q", plain)
	}
	if !strings.Contains(rendered, osc8Open+"https://go.dev/doc"+osc8ST) {
		t.Fatalf("websearch URL is not clickable: %q", rendered)
	}
	if strings.Contains(plain, "## [") {
		t.Fatalf("websearch leaked markdown: %q", plain)
	}
}

func TestWebSearchCollapsesExtraHits(t *testing.T) {
	var parts []string
	for i := 1; i <= 6; i++ {
		parts = append(parts, fmt.Sprintf("## [Hit %d](https://example.com/%d)", i, i))
	}
	got := renderToolView(t, "websearch", map[string]any{"query": "q"}, strings.Join(parts, "\n\n"))
	if !strings.Contains(got, "2 more results, ctrl+o to expand") {
		t.Fatalf("websearch has no expansion hint: %q", got)
	}
	if strings.Contains(got, "› Hit 5") {
		t.Fatalf("websearch showed hidden hit: %q", got)
	}
}

func TestSubagentUnwrapsTaskResult(t *testing.T) {
	output := "task_id: abc\n<task_result>\nFinished the work.\n</task_result>"
	got := renderToolView(t, "subagent", map[string]any{
		"prompt": "do the thing", "agent": "build",
	}, output)
	if strings.Contains(got, "task_result") || strings.Contains(got, "task_id") {
		t.Fatalf("subagent leaked transport framing: %q", got)
	}
	if !strings.Contains(got, "Finished the work.") {
		t.Fatalf("subagent result missing: %q", got)
	}
	if !strings.Contains(got, "agent=build") {
		t.Fatalf("subagent agent metadata missing: %q", got)
	}
}

func TestPendingToolFramesAndStaticFallback(t *testing.T) {
	tr := newTranscript(newTheme(), newMDRenderer())
	tr.startTool("c1", "bash", map[string]any{"command": "sleep 1"})
	frames := toolMotionFrames("bash")
	first := ansi.Strip(tr.renderTool(tr.blocks[0], 80))
	if !strings.HasPrefix(first, "   "+frames[0]+" $ sleep 1") {
		t.Fatalf("first bash frame = %q", first)
	}
	if !tr.advanceAnimations(toolAnimInterval) {
		t.Fatal("spinner did not advance")
	}
	second := ansi.Strip(tr.renderTool(tr.blocks[0], 80))
	if !strings.HasPrefix(second, "   "+frames[1]+" $ sleep 1") {
		t.Fatalf("second bash frame = %q", second)
	}
	tr.setAnimations(false)
	static := ansi.Strip(tr.renderTool(tr.blocks[0], 80))
	if !strings.HasPrefix(static, "   │ $ sleep 1") {
		t.Fatalf("static fallback = %q", static)
	}
	if tr.advanceAnimations(toolAnimInterval) {
		t.Fatal("ticking with animations off should be inert")
	}
}

func TestWebSearchMotionRunsSlowerThanTheSharedClock(t *testing.T) {
	tr := newTranscript(newTheme(), newMDRenderer())
	tr.startTool("c1", "websearch", map[string]any{"query": "go release"})
	frames := toolMotionFrames("websearch")
	first := ansi.Strip(tr.renderTool(tr.blocks[0], 80))
	if !strings.HasPrefix(first, "   "+frames[0]+" websearch") {
		t.Fatalf("first websearch frame = %q", first)
	}
	for i := 0; i < 2; i++ {
		tr.advanceAnimations(toolAnimInterval)
	}
	if got := ansi.Strip(tr.renderTool(tr.blocks[0], 80)); !strings.HasPrefix(got, "   "+frames[0]+" websearch") {
		t.Fatalf("websearch advanced before three ticks: %q", got)
	}
	tr.advanceAnimations(toolAnimInterval)
	if got := ansi.Strip(tr.renderTool(tr.blocks[0], 80)); !strings.HasPrefix(got, "   "+frames[1]+" websearch") {
		t.Fatalf("websearch did not advance on the third tick: %q", got)
	}
}

func TestToolMotionFramesAreDistinctPerTool(t *testing.T) {
	want := map[string]string{
		"read":      "→",
		"write":     "←",
		"edit":      "←",
		"bash":      "›",
		"websearch": "⌕",
		"subagent":  "◆",
	}
	for name, first := range want {
		frames := toolMotionFrames(name)
		if len(frames) < 2 || frames[0] != first || frames[1] == frames[0] {
			t.Errorf("motion frames for %s = %v, want first %q and a different next frame", name, frames, first)
		}
	}
	if got := toolMotionFrames("plugin"); len(got) != len(toolAnimFrames) {
		t.Errorf("unknown tool frames = %v, want the braille cycle", got)
	}
}

func TestAnimationsIdleTranscriptDoesNotTick(t *testing.T) {
	tr := newTranscript(newTheme(), newMDRenderer())
	addDoneTool(tr, "r", "read", map[string]any{"path": "a.go"}, "x", false)
	rev := tr.rev
	if tr.advanceAnimations(toolAnimInterval) || tr.rev != rev {
		t.Fatal("idle transcript advanced the spinner")
	}
	if got := tr.renderBlock(tr.blocks[0], 80); got == "" {
		t.Fatal("completed block did not render")
	}
	if tr.blocks[0].cacheFrame != 0 {
		t.Fatalf("completed block cache frame = %d, want 0", tr.blocks[0].cacheFrame)
	}
}

func TestCompletedBlockCacheSurvivesSpinnerTick(t *testing.T) {
	tr := newTranscript(newTheme(), newMDRenderer())
	addDoneTool(tr, "r", "read", map[string]any{"path": "a.go"}, "x", false)
	tr.startTool("pending", "bash", map[string]any{"command": "sleep 1"})
	done := tr.renderBlock(tr.blocks[0], 80)
	tr.advanceAnimations(toolAnimInterval)
	if got := tr.renderBlock(tr.blocks[0], 80); got != done {
		t.Fatalf("completed block repainted on spinner tick:\n%s\n%s", done, got)
	}
}

func TestThinkingUsesTextHighlightAndClickHints(t *testing.T) {
	tr := newTranscript(newTheme(), newMDRenderer())
	tr.beginThinking()
	for i := 0; i < 10; i++ {
		tr.appendThinkingDelta(fmt.Sprintf("reasoning line %d\n", i))
	}
	tr.endThinking()

	rendered := tr.renderThinking(tr.blocks[0], 80)
	plain := ansi.Strip(rendered)
	if !strings.Contains(plain, "   Thought") {
		t.Fatalf("thinking pill missing: %q", plain)
	}
	for _, symbol := range []string{"✻", "+ ", "− "} {
		if strings.Contains(plain, symbol) {
			t.Fatalf("thinking kept extra symbol %q: %q", symbol, plain)
		}
	}
	if strings.Contains(rendered, "\x1b[3;") {
		t.Fatalf("thinking header should not be italic: %q", rendered)
	}
	if !strings.Contains(plain, "   ┊ reasoning line 0") {
		t.Fatalf("first reasoning line missing: %q", plain)
	}
	if strings.Contains(plain, "reasoning line 9") {
		t.Fatalf("collapsed thinking showed the tail: %q", plain)
	}
	if !strings.Contains(plain, "⋯ 9 more lines, click to expand") {
		t.Fatalf("collapsed hint missing: %q", plain)
	}
	if strings.Contains(plain, "   │ ") {
		t.Fatalf("thinking borrowed the tool rail: %q", plain)
	}
	if strings.Contains(rendered, "48;") {
		t.Fatalf("thinking header has a background fill: %q", rendered)
	}
}

func TestThinkingHeaderClickTogglesOnlyThatBlock(t *testing.T) {
	tr := newTranscript(newTheme(), newMDRenderer())
	tr.beginThinking()
	for i := 0; i < 8; i++ {
		tr.appendThinkingDelta(fmt.Sprintf("reasoning %d\n", i))
	}
	tr.endThinking()
	b := tr.blocks[0]
	run := &kitBlockRun{t: tr, b: b}

	if plain := ansi.Strip(run.Render(80)); !strings.Contains(plain, "reasoning 0") || strings.Contains(plain, "reasoning 7") {
		t.Fatalf("collapsed thinking before click: %q", plain)
	}
	if !run.KitClick(0, 3) {
		t.Fatal("click on the Thought header was not consumed")
	}
	if plain := ansi.Strip(run.Render(80)); !strings.Contains(plain, "reasoning 7") || !strings.Contains(plain, "click to collapse") {
		t.Fatalf("click did not expand thinking: %q", plain)
	}
	if run.KitClick(1, 3) {
		t.Fatal("click on a body row should fall through to selection")
	}
	if plain := ansi.Strip(run.Render(80)); !strings.Contains(plain, "reasoning 7") {
		t.Fatalf("body click should not collapse thinking: %q", plain)
	}
	if !run.KitClick(0, 3) {
		t.Fatal("second header click was not consumed")
	}
	if plain := ansi.Strip(run.Render(80)); strings.Contains(plain, "reasoning 7") {
		t.Fatalf("second header click did not collapse: %q", plain)
	}
	if tr.rev < 2 {
		t.Fatalf("clicks did not mark the transcript dirty: rev=%d", tr.rev)
	}
}

func TestPluginToolFallsBackToGenericRenderer(t *testing.T) {
	got := renderToolView(t, "myplugin", map[string]any{"key": "value"}, "ok")
	if !strings.HasPrefix(got, "   ✓ myplugin ") || !strings.Contains(got, `"key":"value"`) {
		t.Fatalf("plugin tool did not use generic rendering: %q", got)
	}
}

func TestToolBodiesWrapToWidth(t *testing.T) {
	tr := newTranscript(newTheme(), newMDRenderer())
	const width = 40
	blob := strings.Repeat("k", 200)
	for _, name := range []string{"read", "bash", "websearch", "subagent", "plugin"} {
		tr.startTool("c-"+name, name, nil)
		tr.blocks[len(tr.blocks)-1].toolTimed = false
		tr.endTool("c-"+name, types.TextResult(blob, nil), false)
		for _, line := range strings.Split(ansi.Strip(tr.renderBlock(tr.blocks[len(tr.blocks)-1], width)), "\n") {
			if ansi.StringWidth(line) > width {
				t.Fatalf("%s line exceeds width %d: %q", name, width, line)
			}
		}
	}
}
