package tui

import (
	"strings"
	"testing"

	"github.com/AlvinPlayz23/myagent/internal/config"
	"github.com/charmbracelet/x/ansi"
)

func renderUserBlock(t *testing.T, align userAlign, width int, text string) string {
	t.Helper()
	tr := newTranscript(newTheme(), newMDRenderer())
	tr.setUserAlign(align)
	return ansi.Strip(tr.renderBlock(&block{kind: blockUser, text: text}, width))
}

func TestWideTerminalUsesRightAlignedBubble(t *testing.T) {
	out := renderUserBlock(t, userAlignRight, 120, "hello chat")
	line := strings.Split(out, "\n")[0]
	if !strings.Contains(line, "┃ hello chat") {
		t.Fatalf("left accent rail missing: %q", line)
	}
	idx := strings.Index(line, "hello chat")
	if idx < 55 {
		t.Fatalf("bubble text column = %d, want a right-side column: %q", idx, line)
	}
}

func TestShortMessagesGetSmallBubbles(t *testing.T) {
	out := renderUserBlock(t, userAlignRight, 120, "hi")
	line := strings.Split(out, "\n")[0]
	bubble := strings.TrimSpace(line)
	if got := len([]rune(bubble)); got > 16 {
		t.Fatalf("short bubble width = %d, want a compact bubble: %q", got, bubble)
	}
	idx := strings.Index(line, "hi")
	// Chat bubbles hug the right edge like a sent message; the whole bubble
	// (rail + padding + text) should end within a small gutter of the edge.
	if idx < 100 {
		t.Fatalf("short bubble column = %d, want right-aligned: %q", idx, line)
	}
	if width := len([]rune(line)); idx > width-chatBubbleRightGap {
		t.Fatalf("short bubble column = %d past the right gutter (%d): %q", idx, width-chatBubbleRightGap, line)
	}
}

func TestLongMessagesCapBubbleWidth(t *testing.T) {
	long := strings.Repeat("word ", 60)
	out := renderUserBlock(t, userAlignRight, 120, long)
	for _, line := range strings.Split(out, "\n") {
		if got := len([]rune(strings.TrimSpace(line))); got > chatBubbleMaxWidth+2 {
			t.Fatalf("bubble line width %d exceeds cap %d: %q", got, chatBubbleMaxWidth, line)
		}
	}
}

func TestNarrowTerminalUsesFlatLine(t *testing.T) {
	out := renderUserBlock(t, userAlignRight, 80, "hello chat")
	line := strings.Split(out, "\n")[0]
	if !strings.HasPrefix(line, "❯ hello chat") {
		t.Fatalf("narrow terminal did not use the flat user line: %q", line)
	}
}

func TestLineSettingUsesFlatLineWhenWide(t *testing.T) {
	out := renderUserBlock(t, userAlignLine, 120, "hello chat")
	line := strings.Split(out, "\n")[0]
	if !strings.HasPrefix(line, "❯ hello chat") {
		t.Fatalf("line setting did not use the flat user line: %q", line)
	}
	out = renderUserBlock(t, userAlignLeft, 120, "hello chat")
	line = strings.Split(out, "\n")[0]
	if !strings.HasPrefix(line, "❯ hello chat") {
		t.Fatalf("legacy left setting did not normalize to the flat line: %q", line)
	}
}

func TestRightBubbleSurfaceIsShaded(t *testing.T) {
	defer setDarkBackground(true)
	for _, dark := range []bool{true, false} {
		setDarkBackground(dark)
		th := newTheme()
		bubble := rgbaOf(th.userBlockRight.GetBackground())
		canvas := rgbaOf(th.tokens.Background.Base.Color())
		// Every channel is equal for these greys, so the red channel is the
		// distance. The old blend-toward-canvas left ~14 steps of 65535, which
		// was invisible on real terminals.
		delta := int(bubble[0]) - int(canvas[0])
		if delta < 0 {
			delta = -delta
		}
		if delta < 0x1800 {
			t.Fatalf("dark=%v bubble/canvas distance = %d, want a visibly shaded bubble", dark, delta)
		}
	}
}

func TestNormalizeUserAlign(t *testing.T) {
	for _, value := range []string{"", "nonsense", "left"} {
		if got := normalizeUserAlign(value); got != userAlignLine {
			t.Errorf("normalizeUserAlign(%q) = %q, want line", value, got)
		}
	}
	for _, value := range []string{"right", "RIGHT", "bubble"} {
		if got := normalizeUserAlign(value); got != userAlignRight {
			t.Errorf("normalizeUserAlign(%q) = %q, want right", value, got)
		}
	}
}

func TestUserAlignCustomizeAppliesAndPersists(t *testing.T) {
	t.Setenv("MYAGENT_DIR", t.TempDir())
	m := openCustomize(t, welcomeDefault, promptDefault)
	var saved userAlign
	m.saveUserAlign = func(align userAlign) error { saved = align; return nil }

	group := -1
	for i, entry := range customizeGroups {
		if entry.section == sectionUserMessages {
			group = i
		}
	}
	if group < 0 {
		t.Fatal("user messages group missing")
	}
	m.customize.sel = group
	m.confirmCustomize()
	if got := m.currentCustomizeChoice(group); got != 0 {
		t.Fatalf("current user align choice = %d, want Line (0)", got)
	}
	m.customize.move(1)
	m.confirmCustomize()
	if m.userAlign != userAlignRight || saved != userAlignRight || m.transcript.userAlign != userAlignRight {
		t.Fatalf("chat bubble not applied: model=%q saved=%q transcript=%q", m.userAlign, saved, m.transcript.userAlign)
	}
}

func TestUserAlignConfigDefaultsLineAndPersistsBubble(t *testing.T) {
	t.Setenv("MYAGENT_DIR", t.TempDir())
	snapshot := &config.Config{DefaultModel: "openai/model"}
	if err := config.Save(snapshot); err != nil {
		t.Fatal(err)
	}
	m := &model{}
	m.configurePersistedSettings(snapshot)
	if m.userAlign != userAlignLine {
		t.Fatalf("default user align = %q, want line", m.userAlign)
	}
	if err := m.saveUserAlign(userAlignRight); err != nil {
		t.Fatal(err)
	}
	got, err := config.Load()
	if err != nil {
		t.Fatal(err)
	}
	if got.UserAlign != "right" || got.DefaultModel != "openai/model" {
		t.Fatalf("config after save = %+v", got)
	}
}
