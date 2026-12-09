package agent

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/AlvinPlayz23/myagent/internal/tools"
)

// TestBuildSystemPromptListsSkillsByMetadata pins the discovery stage: the
// prompt names each skill with its description and root, but never copies the
// SKILL.md instructions.
func TestBuildSystemPromptListsSkillsByMetadata(t *testing.T) {
	root := t.TempDir()
	t.Setenv("MYAGENT_DIR", filepath.Join(root, "config"))
	t.Setenv("HOME", filepath.Join(root, "home"))
	t.Setenv("USERPROFILE", filepath.Join(root, "home"))
	cwd := filepath.Join(root, "project")
	skillDir := filepath.Join(cwd, ".agents", "skills", "ui-review")
	if err := os.MkdirAll(skillDir, 0o755); err != nil {
		t.Fatal(err)
	}
	skill := "---\nname: ui-review\ndescription: reviews screens\n---\nSECRET INSTRUCTIONS"
	if err := os.WriteFile(filepath.Join(skillDir, "SKILL.md"), []byte(skill), 0o644); err != nil {
		t.Fatal(err)
	}

	prompt := BuildSystemPrompt(tools.NewRegistry(), cwd)
	if !strings.Contains(prompt, "Agent skills:") {
		t.Fatalf("prompt has no skills section:\n%s", prompt)
	}
	if !strings.Contains(prompt, "- $ui-review: reviews screens") {
		t.Errorf("prompt missing skill metadata:\n%s", prompt)
	}
	if !strings.Contains(prompt, filepath.ToSlash(skillDir)) {
		t.Errorf("prompt missing skill root:\n%s", prompt)
	}
	if strings.Contains(prompt, "SECRET INSTRUCTIONS") {
		t.Errorf("prompt leaked the skill body:\n%s", prompt)
	}
	if !strings.Contains(prompt, cwdMarker) {
		t.Errorf("cwd marker missing from prompt")
	}
}

// TestBuildSystemPromptOmitsSkillsSectionWhenEmpty keeps the prompt byte-for-
// byte stable for projects without skills.
func TestBuildSystemPromptOmitsSkillsSectionWhenEmpty(t *testing.T) {
	root := t.TempDir()
	t.Setenv("MYAGENT_DIR", filepath.Join(root, "config"))
	t.Setenv("HOME", filepath.Join(root, "home"))
	t.Setenv("USERPROFILE", filepath.Join(root, "home"))

	prompt := BuildSystemPrompt(tools.NewRegistry(), filepath.Join(root, "project"))
	if strings.Contains(prompt, "Agent skills:") {
		t.Fatalf("prompt has a skills section with no skills installed:\n%s", prompt)
	}
}
