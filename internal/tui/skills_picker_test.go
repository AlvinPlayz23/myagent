package tui

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// tuiSkillEnv isolates the three discovery roots and returns a project cwd.
func tuiSkillEnv(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	t.Setenv("MYAGENT_DIR", filepath.Join(root, "config"))
	t.Setenv("HOME", filepath.Join(root, "home"))
	t.Setenv("USERPROFILE", filepath.Join(root, "home"))
	return filepath.Join(root, "project")
}

func writeTestSkill(t *testing.T, cwd, name, description, body string) {
	t.Helper()
	dir := filepath.Join(cwd, ".agents", "skills", name)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	contents := "---\nname: " + name + "\ndescription: " + description + "\n---\n" + body
	if err := os.WriteFile(filepath.Join(dir, "SKILL.md"), []byte(contents), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestActiveSkillMention(t *testing.T) {
	cases := []struct {
		text  string
		query string
		ok    bool
	}{
		{"", "", false},
		{"plain", "", false},
		{"use $", "", true},
		{"use $al", "al", true},
		{"line\n$al", "al", true},
		{"a$b", "", false},
		{"use $al now", "", false},
	}
	for _, tc := range cases {
		_, _, query, ok := activeSkillMention(tc.text)
		if ok != tc.ok || query != tc.query {
			t.Errorf("activeSkillMention(%q) = (%q, %v), want (%q, %v)", tc.text, query, ok, tc.query, tc.ok)
		}
	}
}

func TestSkillPickerOpensFiltersAndInserts(t *testing.T) {
	cwd := tuiSkillEnv(t)
	writeTestSkill(t, cwd, "alpha", "first skill", "alpha body")
	writeTestSkill(t, cwd, "beta", "second skill", "beta body")

	m := newPanelModel()
	m.cwd = cwd
	m.input.SetValue("use $")
	m.syncPickers()
	if !m.skills.active || len(m.skills.matched) != 2 {
		t.Fatalf("all skills = active %v, matched %d", m.skills.active, len(m.skills.matched))
	}

	m.input.SetValue("use $al")
	m.syncPickers()
	if !m.skills.active || len(m.skills.matched) != 1 {
		t.Fatalf("filtered = active %v, matched %d", m.skills.active, len(m.skills.matched))
	}
	if skill, ok := m.skills.selected(); !ok || skill.Name != "alpha" {
		t.Fatalf("selected = %+v, %v", skill, ok)
	}

	_, _ = m.acceptSkillPicker()
	if got := m.input.Value(); got != "use $alpha " {
		t.Fatalf("accepted input = %q, want %q", got, "use $alpha ")
	}
	if m.skills.active {
		t.Fatal("picker stayed active after insert")
	}

	// Descriptions participate in filtering.
	m.input.SetValue("$second")
	m.syncPickers()
	if skill, ok := m.skills.selected(); !ok || skill.Name != "beta" {
		t.Fatalf("description filter selected %+v, %v", skill, ok)
	}
}

func TestSkillPickerDismissStaysClosed(t *testing.T) {
	cwd := tuiSkillEnv(t)
	writeTestSkill(t, cwd, "alpha", "first skill", "alpha body")

	m := newPanelModel()
	m.cwd = cwd
	m.input.SetValue("$al")
	m.syncPickers()
	m.skills.dismiss(m.input.Value())
	if m.skills.active {
		t.Fatal("esc did not close the picker")
	}
	m.syncPickers()
	if m.skills.active {
		t.Fatal("dismissed picker reopened for the same text")
	}
}

func TestSkillPickerYieldsToFileMentions(t *testing.T) {
	cwd := tuiSkillEnv(t)
	writeTestSkill(t, cwd, "alpha", "first skill", "alpha body")

	m := newPanelModel()
	m.cwd = cwd
	// The trailing @fragment is the active mention, so $alpha is not picked up.
	m.input.SetValue("$alpha @fo")
	m.syncPickers()
	if m.skills.active {
		t.Fatal("skill picker opened while an @ mention was being typed")
	}
	m.input.SetValue("see @file $al")
	m.syncPickers()
	if !m.skills.active {
		t.Fatal("skill picker did not open for a trailing $ mention")
	}
}

func TestPromptContentActivatesMentionedSkills(t *testing.T) {
	cwd := tuiSkillEnv(t)
	writeTestSkill(t, cwd, "alpha", "first skill", "# Alpha instructions")
	writeTestSkill(t, cwd, "beta", "second skill", "# Beta instructions")

	m := newPanelModel()
	m.cwd = cwd
	content, err := m.promptContent("run $alpha and $beta")
	if err != nil {
		t.Fatalf("promptContent: %v", err)
	}
	if len(content) != 1 || content[0].Type != "text" {
		t.Fatalf("content = %+v", content)
	}
	text := content[0].Text
	if !strings.HasPrefix(text, "run $alpha and $beta") {
		t.Fatalf("visible prompt changed: %q", text)
	}
	for _, want := range []string{`<skill name="alpha"`, "# Alpha instructions", `<skill name="beta"`, "# Beta instructions"} {
		if !strings.Contains(text, want) {
			t.Errorf("prompt missing %q:\n%s", want, text)
		}
	}

	content, err = m.promptContent("echo $HOME")
	if err != nil {
		t.Fatal(err)
	}
	if content[0].Text != "echo $HOME" {
		t.Fatalf("unknown mention was expanded: %q", content[0].Text)
	}
}

func TestKitSkillPickerProjectsAndAccepts(t *testing.T) {
	cwd := tuiSkillEnv(t)
	writeTestSkill(t, cwd, "alpha", "first skill", "alpha body")

	m := newPanelModel()
	m.cwd = cwd
	m.input.SetValue("$al")
	m.syncPickers()

	state, ok := m.KitPicker()
	if !ok || state.Kind != "skills" {
		t.Fatalf("KitPicker = %+v, %v", state, ok)
	}
	if len(state.Items) != 1 || state.Items[0].Title != "$alpha" || state.Items[0].Desc != "first skill" {
		t.Fatalf("items = %+v", state.Items)
	}
	if state.SelectedID != "alpha" {
		t.Fatalf("selected id = %q", state.SelectedID)
	}
	m.KitPickerAccept("alpha")
	if got := m.input.Value(); got != "$alpha " {
		t.Fatalf("accept input = %q", got)
	}
}

func TestShowSkillsListsSources(t *testing.T) {
	cwd := tuiSkillEnv(t)
	writeTestSkill(t, cwd, "alpha", "first skill", "alpha body")

	m := newPanelModel()
	m.cwd = cwd
	m.showSkills()
	rendered := m.transcript.render(100)
	if !strings.Contains(rendered, "$alpha") || !strings.Contains(rendered, "first skill") {
		t.Fatalf("/skills output = %q", rendered)
	}
	if !strings.Contains(rendered, "[project]") {
		t.Fatalf("/skills output missing source: %q", rendered)
	}
}

func TestSkillPickerHeightIncludesHeading(t *testing.T) {
	cwd := tuiSkillEnv(t)
	writeTestSkill(t, cwd, "alpha", "first skill", "alpha body")

	m := newPanelModel()
	m.cwd = cwd
	m.width, m.height = 80, 24
	m.input.SetValue("$al")
	m.syncPickers()
	if !m.skills.active || len(m.skills.matched) != 1 {
		t.Fatalf("picker = active %v, matched %d", m.skills.active, len(m.skills.matched))
	}
	if got := m.skills.height(); got != 2 { // heading + one choice
		t.Fatalf("height = %d, want 2", got)
	}
	view := m.renderSkillPicker()
	if !strings.Contains(view, "Skills") {
		t.Fatalf("rendered picker missing heading: %q", view)
	}
	if !strings.Contains(view, "$alpha") {
		t.Fatalf("rendered picker missing the only match: %q", view)
	}
}

func TestSkillPickerRefreshesWhenReopened(t *testing.T) {
	cwd := tuiSkillEnv(t)
	writeTestSkill(t, cwd, "alpha", "first skill", "alpha body")

	m := newPanelModel()
	m.cwd = cwd
	m.input.SetValue("$")
	m.syncPickers()
	if len(m.skills.matched) != 1 {
		t.Fatalf("initial matched = %d", len(m.skills.matched))
	}
	m.skills.dismiss(m.input.Value()) // esc

	writeTestSkill(t, cwd, "beta", "second skill", "beta body")

	m.input.SetValue("hello") // close any mention; clears dismissed state
	m.syncPickers()
	m.input.SetValue("$")
	m.syncPickers()
	if len(m.skills.matched) != 2 {
		t.Fatalf("matched after reopening = %d, want 2", len(m.skills.matched))
	}
}

func TestSkillPickerKeepsCacheWhileTyping(t *testing.T) {
	cwd := tuiSkillEnv(t)
	writeTestSkill(t, cwd, "alpha", "first skill", "alpha body")

	m := newPanelModel()
	m.cwd = cwd
	m.input.SetValue("$")
	m.syncPickers()
	writeTestSkill(t, cwd, "beta", "second skill", "beta body")
	m.input.SetValue("$a")
	m.syncPickers()
	if len(m.skills.items) != 1 {
		t.Fatalf("items rescanned while typing: %d", len(m.skills.items))
	}
}

func TestClipboardPasteDoesNotOpenSkillPicker(t *testing.T) {
	cwd := tuiSkillEnv(t)
	writeTestSkill(t, cwd, "alpha", "first skill", "alpha body")

	m := newPanelModel()
	m.cwd = cwd
	m.input.SetValue("")
	m.Update(clipboardResultMsg{payload: clipboardPayload{text: "$alpha"}})
	if m.skills.active {
		t.Fatal("pasted $name opened the skill picker")
	}
	if m.files.active {
		t.Fatal("pasted text opened the file picker")
	}
	if got := m.input.Value(); got != "$alpha" {
		t.Fatalf("pasted input = %q", got)
	}
}
