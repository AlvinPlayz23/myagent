package tui

import (
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/x/ansi"

	"github.com/AlvinPlayz23/myagent/internal/types"
)

func newThinkingTestTranscript() *transcript {
	return newTranscript(newTheme(), newMDRenderer())
}

func TestThinkingBlockAccumulatesDeltas(t *testing.T) {
	tr := newThinkingTestTranscript()
	tr.beginAssistant()
	tr.beginThinking()
	tr.appendThinkingDelta("step one ")
	tr.appendThinkingDelta("and two")
	tr.endThinking()
	tr.appendAssistantDelta("final answer")
	tr.endAssistant()

	if len(tr.blocks) != 2 {
		t.Fatalf("block count = %d, want 2 (thinking + assistant)", len(tr.blocks))
	}
	if tr.blocks[0].kind != blockThinking || tr.blocks[0].text != "step one and two" {
		t.Fatalf("thinking block = %#v", tr.blocks[0])
	}
	if tr.blocks[1].kind != blockAssistant || tr.blocks[1].text != "final answer" {
		t.Fatalf("assistant block = %#v", tr.blocks[1])
	}
}

func TestBeginThinkingRemovesEmptyAssistantBlock(t *testing.T) {
	tr := newThinkingTestTranscript()
	tr.beginAssistant() // opened by message_start before thinking arrives
	tr.beginThinking()

	for _, b := range tr.blocks {
		if b.kind == blockAssistant {
			t.Fatalf("empty assistant block survived: %#v", b)
		}
	}
	if len(tr.blocks) != 1 || tr.blocks[0].kind != blockThinking {
		t.Fatalf("blocks = %#v, want a single thinking block", tr.blocks)
	}
}

func TestEndThinkingRemovesEmptyBlock(t *testing.T) {
	tr := newThinkingTestTranscript()
	tr.beginThinking()
	tr.endThinking() // no deltas ever arrived
	if len(tr.blocks) != 0 {
		t.Fatalf("empty thinking block not removed: %d blocks", len(tr.blocks))
	}
}

func TestThinkingHiddenByToggle(t *testing.T) {
	tr := newThinkingTestTranscript()
	tr.setShowThinking(false)
	tr.addUser("hello")
	tr.beginThinking()
	tr.appendThinkingDelta("secret reasoning")
	tr.endThinking()
	tr.beginAssistant()
	tr.appendAssistantDelta("visible answer")
	tr.endAssistant()

	out := tr.render(80)
	plain := ansi.Strip(out)
	if strings.Contains(plain, "secret reasoning") || strings.Contains(plain, "Thought") {
		t.Fatalf("rendered thinking while hidden:\n%s", out)
	}
	if !strings.Contains(plain, "visible answer") {
		t.Fatalf("answer missing from render:\n%s", out)
	}

	// Toggling back on reveals the accumulated text retroactively.
	tr.setShowThinking(true)
	out = tr.render(80)
	if !strings.Contains(ansi.Strip(out), "secret reasoning") {
		t.Fatalf("thinking not revealed after toggle:\n%s", out)
	}
}

func TestThinkingRenderStates(t *testing.T) {
	tr := newThinkingTestTranscript()

	// Streaming state shows the live header.
	tr.beginThinking()
	tr.appendThinkingDelta("musing")
	out := ansi.Strip(tr.render(80))
	if !strings.Contains(out, "   Thinking (reasoning..)") || !strings.Contains(out, "   ┊ musing") {
		t.Fatalf("streaming render = %q", out)
	}
	tr.endThinking()

	// Completed state flips the header.
	out = ansi.Strip(tr.render(80))
	if !strings.Contains(out, "   Thought") || !strings.Contains(out, "   ┊ musing") {
		t.Fatalf("completed render = %q", out)
	}

	// Long bodies collapse to the first line; ctrl+o expands them.
	long := strings.Repeat("line\n", 20) + "end"
	tr.beginThinking()
	tr.appendThinkingDelta(long)
	tr.endThinking()
	collapsed := tr.render(80)
	if strings.Contains(collapsed, "end") || !strings.Contains(collapsed, "click to expand") {
		t.Fatalf("collapsed render should preview only the first line:\n%s", collapsed)
	}
	tr.toggleExpand()
	expanded := tr.render(80)
	if !strings.Contains(expanded, "end") || !strings.Contains(expanded, "(ctrl+o to collapse)") {
		t.Fatalf("expanded render =\n%s", expanded)
	}
}

func TestThinkingElapsedRendersDuration(t *testing.T) {
	tr := newThinkingTestTranscript()
	tr.beginThinking()
	tr.appendThinkingDelta("musing")
	// Backdate the start so endThinking stamps a real duration through the
	// production path instead of a hand-set field.
	tr.blocks[len(tr.blocks)-1].thinkStart = time.Now().Add(-12 * time.Second)
	tr.endThinking()

	b := tr.blocks[0]
	if !b.thinkTimed || b.thinkDur < 11*time.Second || b.thinkDur > 15*time.Second {
		t.Fatalf("thinkTimed = %v, thinkDur = %v, want timed ~12s", b.thinkTimed, b.thinkDur)
	}
	plain := ansi.Strip(tr.render(80))
	if !strings.Contains(plain, "Thought") || !strings.Contains(plain, "12s") {
		t.Fatalf("completed header missing duration:\n%s", plain)
	}
}

func TestThinkingUntimedRendersPlainHeader(t *testing.T) {
	tr := newThinkingTestTranscript()
	tr.beginThinking()
	tr.appendThinkingDelta("musing")
	tr.endThinking()
	b := tr.blocks[0]
	b.thinkTimed = false
	b.cacheValid = false

	plain := ansi.Strip(tr.render(80))
	for line := range strings.Lines(plain) {
		if strings.Contains(line, "Thought") && strings.TrimSpace(line) != "Thought" {
			t.Fatalf("untimed header should be plain, got line %q", line)
		}
	}
}

func TestSeededThinkingRendersWithoutDuration(t *testing.T) {
	history := []types.Message{
		userMessage("prompt"),
		{
			Role: types.RoleAssistant,
			Content: []types.ContentBlock{
				{Type: types.ContentThinking, Thinking: "recalled context"},
				{Type: types.ContentText, Text: "answer"},
			},
			Timestamp: 1,
		},
	}
	tr := newThinkingTestTranscript()
	seedTranscript(tr, history)

	plain := ansi.Strip(tr.render(80))
	for line := range strings.Lines(plain) {
		if strings.Contains(line, "Thought") && strings.TrimSpace(line) != "Thought" {
			t.Fatalf("seeded header should be plain, got line %q", line)
		}
	}
}

func TestFormatThinkDur(t *testing.T) {
	cases := map[time.Duration]string{
		-2 * time.Second:       "1s",
		0:                      "1s",
		400 * time.Millisecond: "1s",
		12 * time.Second:       "12s",
		59 * time.Second:       "59s",
		90 * time.Second:       "1m30s",
		5 * time.Minute:        "5m0s",
	}
	for d, want := range cases {
		if got := formatThinkDur(d); got != want {
			t.Errorf("formatThinkDur(%v) = %q, want %q", d, got, want)
		}
	}
}
func TestEndAssistantFinalizesThinkingOnMidReasoningAbort(t *testing.T) {
	tr := newThinkingTestTranscript()
	tr.beginAssistant()
	tr.appendAssistantDelta("let me think")
	tr.endAssistant()
	tr.beginAssistant() // next turn opens; message_start arrives
	tr.beginThinking()
	tr.appendThinkingDelta("half-finished reasoning")

	// Response ends mid-reasoning (esc abort, provider error): no
	// thinking_end and no text delta ever arrive.
	tr.endAssistant()

	if len(tr.blocks) != 2 {
		t.Fatalf("block count = %d, want 2", len(tr.blocks))
	}
	if !tr.blocks[1].done {
		t.Fatal("thinking block left unfinished after endAssistant")
	}
	out := tr.render(80)
	if strings.Contains(out, "Thinking\u2026") {
		t.Fatalf("transcript still shows streaming header after end:\n%s", out)
	}
	if !strings.Contains(out, "Thought") || !strings.Contains(out, "half-finished reasoning") {
		t.Fatalf("completed thinking content missing:\n%s", out)
	}
}

func TestSeedTranscriptPreservesThinkingOrder(t *testing.T) {
	history := []types.Message{
		userMessage("prompt"),
		{
			Role: types.RoleAssistant,
			Content: []types.ContentBlock{
				{Type: types.ContentThinking, Thinking: "first thought"},
				{Type: types.ContentText, Text: "middle answer"},
				{Type: types.ContentThinking, Thinking: "second thought"},
				{Type: types.ContentText, Text: "closing text"},
			},
			Timestamp: 1,
		},
	}
	tr := newThinkingTestTranscript()
	seedTranscript(tr, history)

	var kinds []blockKind
	for _, b := range tr.blocks {
		kinds = append(kinds, b.kind)
	}
	want := []blockKind{blockUser, blockThinking, blockAssistant, blockThinking, blockAssistant}
	if len(kinds) != len(want) {
		t.Fatalf("kinds = %v, want %v", kinds, want)
	}
	for i := range want {
		if kinds[i] != want[i] {
			t.Fatalf("kinds = %v, want %v", kinds, want)
		}
	}
	if tr.blocks[1].text != "first thought" || tr.blocks[2].text != "middle answer" ||
		tr.blocks[3].text != "second thought" || tr.blocks[4].text != "closing text" {
		t.Fatalf("seeded text mismatch: %q %q %q %q",
			tr.blocks[1].text, tr.blocks[2].text, tr.blocks[3].text, tr.blocks[4].text)
	}

	// Seeded thinking is complete and renders with the Thought header.
	out := tr.render(80)
	if !strings.Contains(out, "Thought") {
		t.Fatalf("seeded thinking should be complete:\n%s", out)
	}
}

func TestThinkTokensEstimatesCharsPerToken(t *testing.T) {
	if got := thinkTokens(""); got != 0 {
		t.Fatalf("thinkTokens empty got %d want 0", got)
	}
	if got := thinkTokens("abcd"); got != 1 {
		t.Fatalf("thinkTokens 4 chars got %d want 1", got)
	}
	if got := thinkTokens("abcde"); got != 2 {
		t.Fatalf("thinkTokens 5 chars got %d want 2", got)
	}
}

func TestThinkingStreamingHeaderShowsTokens(t *testing.T) {
	tr := newThinkingTestTranscript()
	tr.beginThinking()
	plain := ansi.Strip(tr.render(80))
	if strings.Contains(plain, "tokens") || strings.Contains(plain, "token") {
		t.Fatal("empty streaming header should not show tokens")
	}
	if !strings.Contains(plain, "Thinking") {
		t.Fatal("empty streaming header missing Thinking")
	}
	tr.appendThinkingDelta("musing along, reasoning about the task at hand")
	plain = ansi.Strip(tr.render(80))
	if !strings.Contains(plain, "Thinking") || !strings.Contains(plain, "12 tokens") {
		t.Fatal("streaming header missing token count")
	}
}

func TestThinkingCompletedHeaderHidesTokens(t *testing.T) {
	tr := newThinkingTestTranscript()
	tr.beginThinking()
	tr.appendThinkingDelta("musing along, reasoning about the task at hand")
	tr.endThinking()
	plain := ansi.Strip(tr.render(80))
	if strings.Contains(plain, "tokens") || strings.Contains(plain, "(1 token)") {
		t.Fatal("completed header should not show tokens")
	}
	if !strings.Contains(plain, "Thought") {
		t.Fatal("completed header missing Thought")
	}
}

// TestThinkingRailHighlightWalksWhileStreaming: live reasoning shows its body
// so the rail highlight has rows to walk, one row at a time, without changing
// the text layout. Finished reasoning folds down and stops animating.
func TestThinkingRailHighlightWalksWhileStreaming(t *testing.T) {
	tr := newThinkingTestTranscript()
	tr.beginThinking()
	tr.appendThinkingDelta("alpha\nbeta\ngamma\ndelta\n")

	first := tr.render(80)
	if !strings.Contains(ansi.Strip(first), "┊ gamma") || !strings.Contains(ansi.Strip(first), "┊ delta") {
		t.Fatalf("live reasoning should show its whole body by default:\n%s", ansi.Strip(first))
	}
	tr.advanceThinkingRail()
	tr.advanceThinkingRail()
	second := tr.render(80)
	if first == second {
		t.Fatal("rail highlight did not move after two ticks")
	}
	if ansi.Strip(first) != ansi.Strip(second) {
		t.Fatalf("highlight changed the text layout:\n%q\nvs\n%q", ansi.Strip(first), ansi.Strip(second))
	}
	if !strings.Contains(ansi.Strip(second), "┊ gamma") {
		t.Fatalf("walking highlight dropped the reasoning body:\n%s", ansi.Strip(second))
	}

	tr.endThinking()
	tr.advanceThinkingRail()
	done := tr.render(80)
	if strings.Contains(ansi.Strip(done), "┊ gamma") || !strings.Contains(ansi.Strip(done), "click to expand") {
		t.Fatalf("completed reasoning should fold to its header:\n%s", ansi.Strip(done))
	}
	tr.advanceThinkingRail()
	if again := tr.render(80); again != done {
		t.Fatal("completed thinking still animates")
	}
}

// TestThinkingLiveWindowTailsFourLines: a long streaming body keeps only its
// newest four rows, so live reasoning scrolls through a fixed-height window.
func TestThinkingLiveWindowTailsFourLines(t *testing.T) {
	tr := newThinkingTestTranscript()
	tr.beginThinking()
	for _, word := range []string{"alpha", "bravo", "charlie", "delta", "echo", "foxtrot"} {
		tr.appendThinkingDelta(word + "\n")
	}
	plain := ansi.Strip(tr.render(80))
	for _, gone := range []string{"alpha", "bravo"} {
		if strings.Contains(plain, "┊ "+gone) {
			t.Fatalf("live window kept stale row %q:\n%s", gone, plain)
		}
	}
	for _, kept := range []string{"charlie", "delta", "echo", "foxtrot"} {
		if !strings.Contains(plain, "┊ "+kept) {
			t.Fatalf("live window dropped row %q:\n%s", kept, plain)
		}
	}
	rows := 0
	for _, line := range strings.Split(plain, "\n") {
		if strings.Contains(line, thoughtRail) {
			rows++
		}
	}
	if rows != liveThinkingLines {
		t.Fatalf("live rail rows = %d, want %d:\n%s", rows, liveThinkingLines, plain)
	}
}

// TestThinkingRailStaysConnectedThroughBlankRows: paragraph gaps inside the
// reasoning keep their rail cell so the column reads as one unbroken line.
func TestThinkingRailStaysConnectedThroughBlankRows(t *testing.T) {
	tr := newThinkingTestTranscript()
	tr.beginThinking()
	tr.appendThinkingDelta("one\n\ntwo\n")
	lines := strings.Split(strings.TrimRight(ansi.Strip(tr.render(80)), "\n"), "\n")
	body := lines[1:]
	if len(body) != 3 {
		t.Fatalf("want 3 body rows, got %d:\n%s", len(body), strings.Join(lines, "\n"))
	}
	for _, line := range body {
		if strings.Count(line, thoughtRail) != 1 {
			t.Fatalf("blank reasoning row broke the rail: %q\n%s", line, strings.Join(lines, "\n"))
		}
	}
	if body[1] != "   "+thoughtRail {
		t.Fatalf("gap row should carry only the rail: %q", body[1])
	}
	if !strings.HasSuffix(body[2], "two") {
		t.Fatalf("last reasoning row = %q", body[2])
	}
}

// TestThinkingHeaderClickCollapsesLiveBody: a click on a streaming Thought
// header folds the body away and keeps it folded as more deltas arrive.
func TestThinkingHeaderClickCollapsesLiveBody(t *testing.T) {
	tr := newThinkingTestTranscript()
	tr.beginThinking()
	tr.appendThinkingDelta("alpha\nbeta\n")
	tr.toggleThinkingBlock(tr.blocks[0])
	collapsed := ansi.Strip(tr.render(80))
	if strings.Contains(collapsed, "beta") || !strings.Contains(collapsed, "click to expand") {
		t.Fatalf("click should fold the live body:\n%s", collapsed)
	}
	tr.appendThinkingDelta("gamma\n")
	if again := ansi.Strip(tr.render(80)); strings.Contains(again, "gamma") {
		t.Fatalf("live body unfolded after new deltas:\n%s", again)
	}
	tr.toggleThinkingBlock(tr.blocks[0])
	if reopened := ansi.Strip(tr.render(80)); !strings.Contains(reopened, "gamma") {
		t.Fatalf("second click should reopen the live body:\n%s", reopened)
	}
}

func TestThinkingSingularToken(t *testing.T) {
	tr := newThinkingTestTranscript()
	tr.beginThinking()
	tr.appendThinkingDelta("hi")
	plain := ansi.Strip(tr.render(80))
	if !strings.Contains(plain, "Thinking") || !strings.Contains(plain, "1 token") {
		t.Fatal("want singular 1 token")
	}
}
