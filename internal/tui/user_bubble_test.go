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
	if idx < 80 || idx > 105 {
		t.Fatalf("short bubble column = %d, want right-of-centre with breathing room: %q", idx, line)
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

func TestNarrowTerminalKeepsClassicCard(t *testing.T) {
	out := renderUserBlock(t, userAlignRight, 80, "hello chat")
	line := strings.Split(out, "\n")[0]
	if !strings.Contains(line, "┃ hello chat") {
		t.Fatalf("narrow terminal lost the left card: %q", line)
	}
}

func TestLeftSettingKeepsClassicCardWhenWide(t *testing.T) {
	out := renderUserBlock(t, userAlignLeft, 120, "hello chat")
	line := strings.Split(out, "\n")[0]
	if !strings.Contains(line, "┃ hello chat") {
		t.Fatalf("left setting lost the classic card: %q", line)
	}
}

func TestNormalizeUserAlign(t *testing.T) {
	for _, value := range []string{"", "nonsense", "RIGHT"} {
		if got := normalizeUserAlign(value); got != userAlignRight {
			t.Errorf("normalizeUserAlign(%q) = %q, want right", value, got)
		}
	}
	if got := normalizeUserAlign("left"); got != userAlignLeft {
		t.Errorf("normalizeUserAlign(left) = %q", got)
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
		t.Fatalf("current user align choice = %d, want Right (0)", got)
	}
	m.customize.move(1)
	m.confirmCustomize()
	if m.userAlign != userAlignLeft || saved != userAlignLeft || m.transcript.userAlign != userAlignLeft {
		t.Fatalf("left not applied: model=%q saved=%q transcript=%q", m.userAlign, saved, m.transcript.userAlign)
	}
}

func TestUserAlignConfigDefaultsRightAndPersistsLeft(t *testing.T) {
	t.Setenv("MYAGENT_DIR", t.TempDir())
	snapshot := &config.Config{DefaultModel: "openai/model"}
	if err := config.Save(snapshot); err != nil {
		t.Fatal(err)
	}
	m := &model{}
	m.configurePersistedSettings(snapshot)
	if m.userAlign != userAlignRight {
		t.Fatalf("default user align = %q, want right", m.userAlign)
	}
	if err := m.saveUserAlign(userAlignLeft); err != nil {
		t.Fatal(err)
	}
	got, err := config.Load()
	if err != nil {
		t.Fatal(err)
	}
	if got.UserAlign != "left" || got.DefaultModel != "openai/model" {
		t.Fatalf("config after save = %+v", got)
	}
}
