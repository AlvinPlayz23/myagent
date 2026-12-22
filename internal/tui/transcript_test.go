package tui

import (
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/x/ansi"

	"github.com/AlvinPlayz23/myagent/internal/subagent"
	"github.com/AlvinPlayz23/myagent/internal/types"
)

func TestStreamHoldDeadlineDoesNotSlideWithDeltas(t *testing.T) {
	tr := newTranscript(newTheme(), newMDRenderer())
	tr.beginAssistant()
	tr.appendAssistantDelta("a")
	tr.render(80) // prime the cache; this clears the first hold
	tr.appendAssistantDelta("b")
	b := tr.blocks[tr.streamingIdx]
	first := b.streamHoldUntil
	time.Sleep(2 * time.Millisecond)
	tr.appendAssistantDelta("c")
	if !b.streamHoldUntil.Equal(first) {
		t.Fatalf("delta pushed stream hold deadline: %v -> %v", first, b.streamHoldUntil)
	}
	if tr.streamHoldDue(time.Now()) {
		t.Fatal("hold should still be active before its deadline")
	}

	// Expire the hold: the block renders the accumulated text and clears the
	// hold so the next delta (or ticker) starts a new window.
	b.streamHoldUntil = time.Now().Add(-time.Millisecond)
	if !tr.streamHoldDue(time.Now()) {
		t.Fatal("expired hold should request a redraw")
	}
	tr.render(80)
	if b.streamHold {
		t.Fatal("rendering an expired hold must clear it")
	}
	if !strings.Contains(b.cached, "abc") {
		t.Fatalf("held cache was not refreshed: %q", b.cached)
	}
}

func TestProposalDiffForWrite(t *testing.T) {
	diff := proposalDiff("write", map[string]any{
		"path":    "internal/tui/new.go",
		"content": "package tui\n\nfunc newFile() {}\n",
	})
	got := plainDiff(diff)
	want := "--- /dev/null\n+++ b/internal/tui/new.go\n@@\n+package tui\n+\n+func newFile() {}\n+"
	if got != want {
		t.Fatalf("proposal diff = %q, want %q", got, want)
	}
}

func TestProposalDiffForEdit(t *testing.T) {
	diff := proposalDiff("edit", map[string]any{
		"path":  "file.go",
		"edits": []any{map[string]any{"oldText": "old\nline", "newText": "new\nline"}},
	})
	got := plainDiff(diff)
	want := "--- a/file.go\n+++ b/file.go\n-old\n-line\n+new\n+line"
	if got != want {
		t.Fatalf("proposal diff = %q, want %q", got, want)
	}
}

func TestRenderDiffUsesTextColoring(t *testing.T) {
	tr := newTranscript(newTheme(), newMDRenderer())
	diff := []diffLine{
		{text: "--- a/file.go"},
		{text: "+++ b/file.go"},
		{prefix: '-', text: "old"},
		{prefix: '+', text: "new"},
	}
	const width = 20
	out := tr.renderDiff(diff, width)

	// Changed rows are text-colored only (foreground, no background fills).
	if strings.Contains(out, "48;") {
		t.Fatalf("diff rows should not carry background fills: %q", out)
	}
	// The - and + rows must each carry a distinct foreground color, and those
	// colors must differ from each other and from the header rows, so a theme
	// change cannot silently collapse add/remove/context into one color.
	colorOf := func(line string) string {
		idx := strings.Index(out, line)
		if idx < 0 {
			t.Fatalf("line %q not found in %q", line, out)
		}
		seg := out[:idx]
		start := strings.LastIndex(seg, "\x1b[")
		end := strings.Index(seg[start:], "m")
		return seg[start : start+end+1]
	}
	addColor, removeColor, metaColor := colorOf("+new"), colorOf("-old"), colorOf("--- a/file.go")
	if addColor == removeColor || addColor == metaColor || removeColor == metaColor {
		t.Fatalf("diff rows need distinct add/remove/context colors, got add=%q remove=%q meta=%q in %q", addColor, removeColor, metaColor, out)
	}

	plain := ansi.Strip(out)
	lines := strings.Split(plain, "\n")
	if len(lines) != len(diff) {
		t.Fatalf("rendered %d lines, want %d:\n%q", len(lines), len(diff), plain)
	}
	for i, line := range lines {
		want := "  " + diff[i].text
		if diff[i].prefix != 0 {
			want = "  " + string(diff[i].prefix) + diff[i].text
		}
		if line != want {
			t.Errorf("line %d = %q, want %q", i, line, want)
		}
	}
}

func TestRenderDiffCollapsesChangedLines(t *testing.T) {
	tr := newTranscript(newTheme(), newMDRenderer())
	tr.startTool("call", "write", map[string]any{
		"path":    "large.go",
		"content": strings.Repeat("line\n", diffPreviewLines+3),
	})
	tr.endTool("call", types.TextResult("Successfully wrote file", nil), false)

	collapsed := tr.renderTool(tr.blocks[0], 80)
	if !strings.Contains(collapsed, "more changed lines, ctrl+o to expand") {
		t.Fatalf("collapsed diff has no expansion hint: %q", collapsed)
	}
	tr.toggleExpand()
	expanded := tr.renderTool(tr.blocks[0], 80)
	if !strings.Contains(expanded, "(ctrl+o to collapse)") {
		t.Fatalf("expanded diff has no collapse hint: %q", expanded)
	}
}

func TestFailedEditShowsErrorInsteadOfProposalDiff(t *testing.T) {
	tr := newTranscript(newTheme(), newMDRenderer())
	tr.startTool("call", "edit", map[string]any{
		"path":  "file.go",
		"edits": []any{map[string]any{"oldText": "old", "newText": "new"}},
	})
	tr.endTool("call", types.TextResult("oldText not found", nil), true)

	got := tr.renderTool(tr.blocks[0], 80)
	if strings.Contains(got, "--- a/file.go") || strings.Contains(got, "+new") {
		t.Fatalf("failed edit rendered a proposal diff: %q", got)
	}
	if !strings.Contains(got, "oldText not found") {
		t.Fatalf("failed edit did not render its error: %q", got)
	}
}

func TestToolHeaderParts(t *testing.T) {
	tr := newTranscript(newTheme(), newMDRenderer())
	cases := []struct {
		name       string
		args       map[string]any
		wantVerb   string
		wantName   string
		wantTarget string
	}{
		{"read", map[string]any{"path": "a.go"}, "Read", "", "a.go"},
		{"read", map[string]any{"file_path": "b.go"}, "Read", "", "b.go"},
		{"edit", map[string]any{"path": "c.go"}, "Edit", "", "c.go"},
		{"write", map[string]any{"path": "d.go"}, "Write", "", "d.go"},
		{"bash", map[string]any{"command": "go build ./..."}, "Ran", "a command", "$ go build ./..."},
		{"bash", map[string]any{"command": "one\ntwo"}, "Ran", "a command", "$ one …"},
		{"websearch", map[string]any{"query": "latest go release"}, "Search", "", "latest go release"},
		{"grep", nil, "Search", "", ""},
	}
	for _, tc := range cases {
		verb, name, target := tr.toolHeaderParts(&block{kind: blockTool, toolName: tc.name, toolArgs: tc.args})
		if verb != tc.wantVerb || name != tc.wantName || target != tc.wantTarget {
			t.Errorf("toolHeaderParts(%q) = (%q, %q, %q), want (%q, %q, %q)", tc.name, verb, name, target, tc.wantVerb, tc.wantName, tc.wantTarget)
		}
	}
}

func TestRenderSubagentShowsTruncatedModel(t *testing.T) {
	tr := newTranscript(newTheme(), newMDRenderer())
	tr.startTool("call", "subagent", map[string]any{"prompt": "do the thing"})
	long := "provider-with-a-very-long-model-identifier-v1234567890"
	tr.endTool("call", types.TextResult("done", subagent.Details{Model: long}), false)

	plain := ansi.Strip(tr.renderTool(tr.blocks[0], 100))
	if !strings.Contains(plain, truncateDots(long, 32)) || strings.Contains(plain, long) {
		t.Fatalf("model not shown truncated: %q", plain)
	}
	if !strings.Contains(plain, "...") {
		t.Fatalf("missing ellipsis: %q", plain)
	}
}

func TestRenderToolShowsMarkerAndMetadata(t *testing.T) {
	tr := newTranscript(newTheme(), newMDRenderer())
	tr.startTool("call", "read", map[string]any{"path": "main.go"})
	b := tr.blocks[0]
	b.toolDur = 1500 * time.Millisecond
	b.toolTimed = true
	tr.endTool("call", types.TextResult("line one\nline two", nil), false)

	plain := ansi.Strip(tr.renderTool(b, 80))
	if !strings.Contains(plain, "● Read main.go · 2 lines") {
		t.Fatalf("missing dot/verb tool row with chip: %q", plain)
	}
	lines := strings.Split(plain, "\n")
	if len(lines) < 2 || !strings.Contains(lines[1], "line one") {
		t.Fatalf("outcome preview missing: %q", plain)
	}
}

func TestRenderToolPendingHasNoMetadata(t *testing.T) {
	tr := newTranscript(newTheme(), newMDRenderer())
	tr.setAnimations(false)
	tr.startTool("call", "bash", map[string]any{"command": "go test ./..."})
	plain := ansi.Strip(tr.renderTool(tr.blocks[0], 80))
	if strings.Contains(plain, "└") {
		t.Fatalf("pending tool rendered metadata: %q", plain)
	}
	if !strings.Contains(plain, toolAnimFrames[0]+" Ran a command · $ go test ./...") {
		t.Fatalf("pending tool missing header: %q", plain)
	}
}

func TestFoldReadsCollapsesConsecutiveReads(t *testing.T) {
	tr := newTranscript(newTheme(), newMDRenderer())
	for _, path := range []string{"a.go", "b.go", "c.go"} {
		id := "call-" + path
		tr.startTool(id, "read", map[string]any{"path": path})
		tr.blocks[len(tr.blocks)-1].toolTimed = false
		tr.endTool(id, types.TextResult("contents", nil), false)
	}

	out := ansi.Strip(tr.render(80))
	if !strings.Contains(out, "● Read 3 files") {
		t.Fatalf("reads were not grouped: %q", out)
	}
	if strings.Contains(out, "reading 3 files") {
		t.Fatalf("single-kind group repeated its title as a subrow: %q", out)
	}

	// ctrl+o restores the individual read blocks.
	tr.toggleExpand()
	expanded := ansi.Strip(tr.render(80))
	if strings.Contains(expanded, "Read 3 files") {
		t.Fatalf("expanded view kept the group: %q", expanded)
	}
	for _, path := range []string{"a.go", "b.go", "c.go"} {
		if !strings.Contains(expanded, "● Read "+path) {
			t.Fatalf("expanded view missing individual read %q: %q", path, expanded)
		}
	}
}

func TestGroupIncludesPendingButSkipsDuplicateRuns(t *testing.T) {
	tr := newTranscript(newTheme(), newMDRenderer())
	// A pending read joins the run so the group header can spin.
	tr.startTool("p1", "read", map[string]any{"path": "a.go"})
	tr.startTool("p2", "read", map[string]any{"path": "b.go"})
	tr.endTool("p2", types.TextResult("x", nil), false)
	if group := tr.groupAt(0); group == nil || group.end != 1 {
		t.Fatalf("pending read did not join the group: %+v", group)
	}

	// Consecutive duplicate paths also group in the kimi density model.
	tr2 := newTranscript(newTheme(), newMDRenderer())
	for _, id := range []string{"d1", "d2"} {
		tr2.startTool(id, "read", map[string]any{"path": "same.go"})
		tr2.endTool(id, types.TextResult("x", nil), false)
	}
	if group := tr2.groupAt(0); group == nil || group.end != 1 {
		t.Fatalf("duplicate-path reads did not group: %+v", group)
	}
}

func TestFormatToolDuration(t *testing.T) {
	if got := formatToolDuration(350 * time.Millisecond); got != "350ms" {
		t.Errorf("350ms = %q, want 350ms", got)
	}
	if got := formatToolDuration(1500 * time.Millisecond); got != "1.5s" {
		t.Errorf("1.5s = %q, want 1.5s", got)
	}
	if got := formatToolDuration(25 * time.Second); got != "25s" {
		t.Errorf("25s = %q, want 25s", got)
	}
	if got := formatToolDuration(90 * time.Second); got != "1m30s" {
		t.Errorf("90s = %q, want 1m30s", got)
	}
}

func TestFormatByteCount(t *testing.T) {
	if got := formatByteCount(512); got != "512 B" {
		t.Errorf("512 = %q, want 512 B", got)
	}
	if got := formatByteCount(2048); got != "2.0 KB" {
		t.Errorf("2048 = %q, want 2.0 KB", got)
	}
}

func TestWrapPlainBreaksLongWords(t *testing.T) {
	blob := strings.Repeat("k", 100)
	out := wrapPlain(blob, 30)
	for _, line := range strings.Split(out, "\n") {
		if len([]rune(line)) > 30 {
			t.Fatalf("line exceeds width: %q", line)
		}
	}
	// Multiline input keeps its breaks and its words; nothing is lost.
	out = wrapPlain("aaa bbb\ncccc dddd", 5)
	if !strings.Contains(out, "aaa") || !strings.Contains(out, "dddd") {
		t.Fatalf("wrap dropped content: %q", out)
	}
	// Short text is untouched.
	if got := wrapPlain("hello", 80); got != "hello" {
		t.Fatalf("short text changed: %q", got)
	}
}

func TestLongSingleLineBlocksWrapToWidth(t *testing.T) {
	blob := strings.Repeat("ksdn", 60) // 240 unbroken runes
	tr := newTranscript(newTheme(), newMDRenderer())
	const width = 40

	tr.beginThinking()
	tr.appendThinkingDelta(blob)
	tr.endThinking()
	for i, line := range strings.Split(ansi.Strip(tr.render(width)), "\n") {
		if len([]rune(line)) > width {
			t.Fatalf("thinking line %d exceeds width: %q", i, line)
		}
	}

	tr.addUser(blob)
	for i, line := range strings.Split(ansi.Strip(tr.render(width)), "\n") {
		if len([]rune(line)) > width {
			t.Fatalf("user message line %d exceeds width: %q", i, line)
		}
	}

	tr.addErrorText(blob)
	tr.addNotice(blob)
	tr.startTool("c1", "read", map[string]any{"path": "f.go"})
	tr.blocks[len(tr.blocks)-1].toolTimed = false
	tr.endTool("c1", types.TextResult(blob, nil), false)
	for i, line := range strings.Split(ansi.Strip(tr.render(width)), "\n") {
		if len([]rune(line)) > width {
			t.Fatalf("transcript line %d exceeds width: %q", i, line)
		}
	}
}

func TestMessageComponentsUseKimiLayout(t *testing.T) {
	tr := newTranscript(newTheme(), newMDRenderer())
	tr.setAnimations(false)
	tr.addUser("user message")
	user := ansi.Strip(tr.renderBlock(tr.blocks[0], 40))
	if !strings.HasPrefix(user, "❯ user message") {
		t.Fatalf("user message missing flat ❯ marker: %q", user)
	}

	tr.beginAssistant()
	tr.appendAssistantDelta("assistant message")
	tr.endAssistant()
	assistant := ansi.Strip(tr.renderBlock(tr.blocks[len(tr.blocks)-1], 40))
	if !strings.HasPrefix(assistant, "  assistant message") {
		t.Fatalf("assistant markdown missing two-cell indent: %q", assistant)
	}
	if strings.Contains(assistant, "●") {
		t.Fatalf("assistant markdown must not carry a bullet dot: %q", assistant)
	}

	tr.startTool("call", "read", map[string]any{"path": "main.go"})
	tool := ansi.Strip(tr.renderBlock(tr.blocks[len(tr.blocks)-1], 40))
	if !strings.Contains(tool, toolAnimFrames[0]+" Read main.go") {
		t.Fatalf("pending tool missing status marker: %q", tool)
	}

	tr.beginThinking()
	tr.appendThinkingDelta("reasoning")
	thinking := ansi.Strip(tr.renderBlock(tr.blocks[len(tr.blocks)-1], 40))
	if !strings.Contains(thinking, "● Thinking") || !strings.Contains(thinking, "  reasoning") {
		t.Fatalf("thinking block missing header + dim body: %q", thinking)
	}
}

// TestAssistantContentAlignsWithComposer pins the alignment that makes the
// transcript read as left-aligned: paragraphs and bullets sit on the
// composer's prompt marker, bullet bodies on its input text, and ordered
// bodies one cell further for the enumeration marker.
func TestAssistantContentAlignsWithComposer(t *testing.T) {
	m := newPanelModel()
	const width = 76
	m.onResize(width, 24)
	m.transcript.beginAssistant()
	m.transcript.appendAssistantDelta("assistant paragraph\n\n- list body\n\n1. ordered body")
	block := ansi.Strip(m.transcript.renderBlock(m.transcript.blocks[0], width))
	column := func(text string) int {
		for _, line := range strings.Split(block, "\n") {
			if idx := strings.Index(line, text); idx >= 0 {
				return ansi.StringWidth(line[:idx])
			}
		}
		t.Fatalf("missing %q in assistant block:\n%s", text, block)
		return -1
	}

	m.input.SetValue("prompt")
	var composerLine string
	for _, line := range strings.Split(ansi.Strip(m.renderComposerAt(width)), "\n") {
		if strings.Contains(line, "prompt") {
			composerLine = line
			break
		}
	}
	if composerLine == "" {
		t.Fatal("prompt missing from composer")
	}
	composerCol := ansi.StringWidth(composerLine[:strings.Index(composerLine, "prompt")])

	if got := column("assistant paragraph"); got != 2 {
		t.Fatalf("assistant paragraph column = %d, want 2", got)
	}
	if got := column("•"); got != 2 {
		t.Fatalf("assistant bullet column = %d, want 2", got)
	}
	if got := column("list body"); got != composerCol {
		t.Fatalf("assistant bullet body column = %d, composer input column = %d", got, composerCol)
	}
	if got := column("ordered body"); got != composerCol+1 {
		t.Fatalf("assistant ordered body column = %d, want composer input column+1 = %d", got, composerCol+1)
	}
}

func TestRetryNoticeExpandsWithToggle(t *testing.T) {
	tr := newTranscript(newTheme(), newMDRenderer())
	tr.addRetryNotice("∼ Provider error, retrying… (attempt 2/10)", "429: rate limited")

	collapsed := ansi.Strip(tr.renderBlock(tr.blocks[0], 80))
	if !strings.Contains(collapsed, "attempt 2/10") {
		t.Fatalf("collapsed retry missing header: %q", collapsed)
	}
	if strings.Contains(collapsed, "rate limited") {
		t.Fatalf("collapsed retry leaked detail: %q", collapsed)
	}
	if !strings.Contains(collapsed, "ctrl+o to expand") {
		t.Fatalf("collapsed retry missing expand hint: %q", collapsed)
	}

	tr.toggleExpand()
	expanded := ansi.Strip(tr.renderBlock(tr.blocks[0], 80))
	if !strings.Contains(expanded, "rate limited") {
		t.Fatalf("expanded retry missing detail: %q", expanded)
	}
	if !strings.Contains(expanded, "(ctrl+o to collapse)") {
		t.Fatalf("expanded retry missing collapse hint: %q", expanded)
	}
}

func TestPlainNoticeHasNoExpandHint(t *testing.T) {
	tr := newTranscript(newTheme(), newMDRenderer())
	tr.addNotice("∼ Context compacted: 10 → 5 tokens (kept recent history).")

	got := ansi.Strip(tr.renderBlock(tr.blocks[0], 80))
	if strings.Contains(got, "ctrl+o") {
		t.Fatalf("plain notice should not mention ctrl+o: %q", got)
	}
	tr.toggleExpand()
	got = ansi.Strip(tr.renderBlock(tr.blocks[0], 80))
	if strings.Contains(got, "ctrl+o") {
		t.Fatalf("plain notice should not mention ctrl+o after expand: %q", got)
	}
}

func plainDiff(lines []diffLine) string {
	var out []string
	for _, line := range lines {
		text := line.text
		if line.prefix != 0 {
			text = string(line.prefix) + text
		}
		out = append(out, text)
	}
	return strings.Join(out, "\n")
}
