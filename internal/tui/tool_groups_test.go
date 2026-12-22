package tui

import (
	"strings"
	"testing"
	"time"

	"github.com/AlvinPlayz23/myagent/internal/config"
	"github.com/AlvinPlayz23/myagent/internal/types"
	"github.com/charmbracelet/x/ansi"
)

func addDoneTool(tr *transcript, id, name string, args map[string]any, output string, failed bool) {
	tr.startTool(id, name, args)
	tr.blocks[len(tr.blocks)-1].toolTimed = false
	tr.endTool(id, types.TextResult(output, nil), failed)
}

func TestGroupAtFormats(t *testing.T) {
	tr := newTranscript(newTheme(), newMDRenderer())
	if tr.groupAt(0) != nil {
		t.Fatal("single tool was grouped")
	}
	addDoneTool(tr, "r1", "read", map[string]any{"path": "a.go"}, "x", false)
	if tr.groupAt(0) != nil {
		t.Fatal("single completed tool was grouped")
	}
	addDoneTool(tr, "r2", "read", map[string]any{"path": "b.go"}, "x", false)
	g := tr.groupAt(0)
	if g == nil || g.start != 0 || g.end != 1 {
		t.Fatalf("group = %+v, want blocks 0..1", g)
	}
	if tr.groupAt(1) != nil {
		t.Fatal("group started at the second tool")
	}
}

func TestGroupAtIncludesPendingButStopsAtFailed(t *testing.T) {
	tr := newTranscript(newTheme(), newMDRenderer())
	addDoneTool(tr, "r1", "read", map[string]any{"path": "a.go"}, "x", false)
	tr.startTool("pending", "bash", map[string]any{"command": "go test"})
	if g := tr.groupAt(0); g == nil || g.end != 1 {
		t.Fatalf("pending tool did not join the group: %+v", g)
	}

	tr2 := newTranscript(newTheme(), newMDRenderer())
	addDoneTool(tr2, "r1", "read", map[string]any{"path": "a.go"}, "x", false)
	addDoneTool(tr2, "bad", "bash", map[string]any{"command": "false"}, "boom", true)
	if tr2.groupAt(0) != nil {
		t.Fatal("group crossed a failed tool")
	}

	tr3 := newTranscript(newTheme(), newMDRenderer())
	addDoneTool(tr3, "r1", "read", map[string]any{"path": "a.go"}, "x", false)
	addDoneTool(tr3, "r2", "read", map[string]any{"path": "a.go"}, "x", false)
	if g := tr3.groupAt(0); g == nil || g.end != 1 {
		t.Fatalf("consecutive duplicate reads should still group: %+v", g)
	}
}

func TestGroupAtStopsAtNonToolBlocks(t *testing.T) {
	tr := newTranscript(newTheme(), newMDRenderer())
	addDoneTool(tr, "r1", "read", map[string]any{"path": "a.go"}, "x", false)
	addDoneTool(tr, "r2", "read", map[string]any{"path": "b.go"}, "x", false)
	tr.addNotice("∼ context compacted")
	addDoneTool(tr, "r3", "read", map[string]any{"path": "c.go"}, "x", false)
	addDoneTool(tr, "r4", "read", map[string]any{"path": "d.go"}, "x", false)
	g := tr.groupAt(0)
	if g == nil || g.end != 1 {
		t.Fatalf("group crossed a notice: %+v", g)
	}
	if next := tr.groupAt(3); next == nil || next.start != 3 || next.end != 4 {
		t.Fatalf("group after notice = %+v, want blocks 3..4", next)
	}
}

func TestToolGroupHeaderAndSubrows(t *testing.T) {
	tr := newTranscript(newTheme(), newMDRenderer())
	for _, name := range []string{"a.go", "b.go", "c.go"} {
		addDoneTool(tr, "r"+name, "read", map[string]any{"path": name}, "x", false)
	}
	addDoneTool(tr, "b1", "bash", map[string]any{"command": "go build ./..."}, "ok", false)
	addDoneTool(tr, "b2", "bash", map[string]any{"command": "go vet ./..."}, "ok", false)
	addDoneTool(tr, "w", "websearch", map[string]any{"query": "go release"}, "no hits", false)

	out := ansi.Strip(tr.render(80))
	for _, want := range []string{
		"● Read 3 files, ran 2 commands, ran 1 web search",
		"├ reading 3 files",
		"├ running 2 commands",
		"└ running go release",
	} {
		if !strings.Contains(out, want) {
			t.Fatalf("group output missing %q: %q", want, out)
		}
	}
	if strings.Contains(out, "go build ./...") {
		t.Fatalf("group leaked individual tool headers: %q", out)
	}
}

func TestToolGroupShowsDuration(t *testing.T) {
	tr := newTranscript(newTheme(), newMDRenderer())
	for _, id := range []string{"a", "b"} {
		addDoneTool(tr, id, "read", map[string]any{"path": id + ".go"}, "x", false)
		tr.blocks[len(tr.blocks)-1].toolTimed = true
		tr.blocks[len(tr.blocks)-1].toolDur = 750 * time.Millisecond
	}
	out := ansi.Strip(tr.render(80))
	if !strings.Contains(out, "● Read 2 files · 1.5s") {
		t.Fatalf("group duration missing: %q", out)
	}
}

func TestPendingJoinsGroupButFailedStaysSeparate(t *testing.T) {
	tr := newTranscript(newTheme(), newMDRenderer())
	tr.setAnimations(false)
	addDoneTool(tr, "r1", "read", map[string]any{"path": "a.go"}, "x", false)
	addDoneTool(tr, "r2", "read", map[string]any{"path": "b.go"}, "x", false)
	tr.startTool("pending", "bash", map[string]any{"command": "go test ./..."})
	addDoneTool(tr, "bad", "bash", map[string]any{"command": "false"}, "boom", true)
	addDoneTool(tr, "r3", "read", map[string]any{"path": "c.go"}, "x", false)
	addDoneTool(tr, "r4", "read", map[string]any{"path": "d.go"}, "x", false)

	out := ansi.Strip(tr.render(80))
	for _, want := range []string{
		toolAnimFrames[0] + " Read 2 files, ran 1 command",
		"└ running $ go test ./...",
		"✗ Ran a command · $ false · error",
		"boom",
		"● Read 2 files",
	} {
		if !strings.Contains(out, want) {
			t.Fatalf("missing %q in:\n%s", want, out)
		}
	}
}

func TestGroupHeaderSpinsWhilePendingThenSettles(t *testing.T) {
	tr := newTranscript(newTheme(), newMDRenderer())
	addDoneTool(tr, "r", "read", map[string]any{"path": "a.go"}, "x", false)
	tr.startTool("running", "bash", map[string]any{"command": "go test ./..."})

	first := ansi.Strip(tr.render(80))
	if !strings.Contains(first, toolAnimFrames[0]+" Read 1 file, ran 1 command") {
		t.Fatalf("running group header missing spinner: %q", first)
	}
	if !strings.Contains(first, "└ running $ go test ./...") {
		t.Fatalf("live tail missing running subject: %q", first)
	}
	tr.advanceAnimations(toolAnimInterval)
	second := ansi.Strip(tr.render(80))
	if !strings.Contains(second, toolAnimFrames[1]+" Read 1 file, ran 1 command") {
		t.Fatalf("group spinner did not advance: %q", second)
	}
	tr.endTool("running", types.TextResult("ok", nil), false)
	done := ansi.Strip(tr.render(80))
	if !strings.Contains(done, "● Read 1 file, ran 1 command") {
		t.Fatalf("completed group header did not settle: %q", done)
	}
	if strings.Contains(done, toolAnimFrames[0]) {
		t.Fatalf("completed group kept a spinner: %q", done)
	}
}

func TestDetailedDensityDisablesGroups(t *testing.T) {
	tr := newTranscript(newTheme(), newMDRenderer())
	for _, name := range []string{"a.go", "b.go"} {
		addDoneTool(tr, name, "read", map[string]any{"path": name}, "x", false)
	}
	tr.setDensity(toolDensityDetailed)
	out := ansi.Strip(tr.render(80))
	if strings.Contains(out, "reading 2 files") || strings.Contains(out, "Read 2 files") {
		t.Fatalf("detailed density still grouped: %q", out)
	}
	if !strings.Contains(out, "● Read a.go") || !strings.Contains(out, "● Read b.go") {
		t.Fatalf("detailed density lost individual calls: %q", out)
	}
	if tr.groupAt(0) != nil {
		t.Fatal("groupAt ignored detailed density")
	}
}

func TestToolGroupWrapsToWidth(t *testing.T) {
	tr := newTranscript(newTheme(), newMDRenderer())
	long := strings.Repeat("very-long-path/", 5) + "file.go"
	addDoneTool(tr, "r1", "read", map[string]any{"path": "a.go"}, "x", false)
	addDoneTool(tr, "r2", "websearch", map[string]any{"query": long}, "no hits", false)
	const width = 40
	for _, line := range strings.Split(ansi.Strip(tr.render(width)), "\n") {
		if ansi.StringWidth(line) > width {
			t.Fatalf("group line exceeds width %d: %q", width, line)
		}
	}
}

func TestKitBlocksMirrorGroupedRender(t *testing.T) {
	m := newPanelModel()
	for _, name := range []string{"a.go", "b.go"} {
		addDoneTool(m.transcript, name, "read", map[string]any{"path": name}, "x", false)
	}
	runs := m.KitBlocks()
	if len(runs) != 1 {
		t.Fatalf("grouped KitBlocks = %d runs, want 1", len(runs))
	}
	kind, ok := runs[0].(KitBlockKind)
	if !ok || kind.KitKind() != "tool" {
		t.Fatalf("group run missing tool kind: %T", runs[0])
	}
	want := ansi.Strip(m.transcript.renderToolGroup(m.transcript.groupAt(0), 80))
	if plain := ansi.Strip(runs[0].Render(80)); plain != want {
		t.Fatalf("group run render = %q, want %q", plain, want)
	}

	m.transcript.setDensity(toolDensityDetailed)
	if runs = m.KitBlocks(); len(runs) != 2 {
		t.Fatalf("detailed KitBlocks = %d runs, want 2", len(runs))
	}
}

func TestNormalizeToolDisplay(t *testing.T) {
	for _, value := range []string{"", "nonsense", "BALANCED"} {
		if got := normalizeToolDisplay(value); got != toolDensityBalanced {
			t.Errorf("normalizeToolDisplay(%q) = %q, want balanced", value, got)
		}
	}
	cases := map[string]toolDensity{
		"compact":  toolDensityCompact,
		"grouped":  toolDensityBalanced,
		"separate": toolDensityDetailed,
		"detailed": toolDensityDetailed,
	}
	for value, want := range cases {
		if got := normalizeToolDisplay(value); got != want {
			t.Errorf("normalizeToolDisplay(%q) = %q, want %q", value, got, want)
		}
	}
}

func TestToolDisplayCustomizeAppliesAndPersists(t *testing.T) {
	t.Setenv("MYAGENT_DIR", t.TempDir())
	m := openCustomize(t, welcomeDefault, promptDefault)
	var saved toolDisplay
	m.saveToolDisplay = func(value toolDisplay) error { saved = value; return nil }

	group := -1
	for i, entry := range customizeGroups {
		if entry.section == sectionToolDisplay {
			group = i
		}
	}
	if group < 0 {
		t.Fatal("tool display group missing")
	}
	m.customize.sel = group
	m.confirmCustomize()
	if got := m.currentCustomizeChoice(group); got != 1 {
		t.Fatalf("current tool display choice = %d, want balanced (1)", got)
	}
	m.customize.move(1)
	m.confirmCustomize()
	if m.toolDisplay != toolDensityDetailed || saved != toolDensityDetailed || m.transcript.density != toolDensityDetailed {
		t.Fatalf("detailed not applied: %q saved=%q density=%q", m.toolDisplay, saved, m.transcript.density)
	}
	if m.customize.active {
		t.Fatal("customize panel stayed open after saving")
	}
}

func TestAnimationsCustomizeAppliesAndPersists(t *testing.T) {
	t.Setenv("MYAGENT_DIR", t.TempDir())
	m := openCustomize(t, welcomeDefault, promptDefault)
	var saved bool
	m.saveAnimations = func(on bool) error { saved = on; return nil }

	group := -1
	for i, entry := range customizeGroups {
		if entry.section == sectionAnimations {
			group = i
		}
	}
	if group < 0 {
		t.Fatal("animations group missing")
	}
	m.customize.sel = group
	m.confirmCustomize()
	if got := m.currentCustomizeChoice(group); got != 0 {
		t.Fatalf("current animations choice = %d, want On (0)", got)
	}
	m.customize.move(1)
	m.confirmCustomize()
	if m.animations || saved || m.transcript.animations {
		t.Fatalf("animations not disabled: model=%v saved=%v transcript=%v", m.animations, saved, m.transcript.animations)
	}
}

func TestAnimationsConfigDefaultsOnAndPersistsOff(t *testing.T) {
	t.Setenv("MYAGENT_DIR", t.TempDir())
	snapshot := &config.Config{DefaultModel: "openai/model", Theme: "default"}
	if err := config.Save(snapshot); err != nil {
		t.Fatal(err)
	}
	m := &model{}
	m.configurePersistedSettings(snapshot)
	if !m.animations {
		t.Fatal("unset animations should default to on")
	}
	if err := m.saveAnimations(false); err != nil {
		t.Fatal(err)
	}
	got, err := config.Load()
	if err != nil {
		t.Fatal(err)
	}
	if got.Animations == nil || *got.Animations {
		t.Fatalf("animations=false not persisted: %+v", got)
	}
	if got.DefaultModel != "openai/model" {
		t.Fatalf("animations save clobbered model: %q", got.DefaultModel)
	}
}

func TestToolDisplayConfigCallbackDoesNotClobberOtherSettings(t *testing.T) {
	t.Setenv("MYAGENT_DIR", t.TempDir())
	snapshot := &config.Config{DefaultModel: "openai/model", Theme: "tokyonight"}
	if err := config.Save(snapshot); err != nil {
		t.Fatal(err)
	}
	m := &model{}
	m.configurePersistedSettings(snapshot)
	if m.toolDisplay != toolDensityBalanced {
		t.Fatalf("default tool display = %q, want balanced", m.toolDisplay)
	}
	if err := m.saveToolDisplay(toolDensityDetailed); err != nil {
		t.Fatal(err)
	}
	got, err := config.Load()
	if err != nil {
		t.Fatal(err)
	}
	if got.ToolDisplay != "detailed" || got.Theme != "tokyonight" || got.DefaultModel != "openai/model" {
		t.Fatalf("config after save = %+v", got)
	}
}
