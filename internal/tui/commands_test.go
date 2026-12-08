package tui

import (
	"context"
	"errors"
	"path/filepath"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/AlvinPlayz23/myagent/internal/agent"
	"github.com/AlvinPlayz23/myagent/internal/llm"
	modelcatalog "github.com/AlvinPlayz23/myagent/internal/models"
	"github.com/AlvinPlayz23/myagent/internal/session"
	"github.com/AlvinPlayz23/myagent/internal/types"
)

func TestParseSlashCommand(t *testing.T) {
	tests := []struct {
		input string
		kind  commandKind
		arg   string
		want  string
	}{
		{input: "/help", kind: commandHelp},
		{input: "/clear", kind: commandClear},
		{input: "/new", kind: commandNew},
		{input: "/compact", kind: commandCompact},
		{input: "/resume", kind: commandResume},
		{input: "/rename a better title", kind: commandRename, arg: "a better title"},
		{input: "/rename", want: "usage: /rename <title>"},
		{input: "/models", kind: commandModel},
		{input: "/models openrouter/openai/gpt-4.1", kind: commandModel, arg: "openrouter/openai/gpt-4.1"},
		{input: "/model", want: "unknown command: /model"},
		{input: "/effort", kind: commandEffort},
		{input: "/effort xhigh", kind: commandEffort, arg: "xhigh"},
		{input: "/providers", kind: commandProviders},
		{input: "/customize", kind: commandCustomize},
		{input: "/tools", kind: commandTools},
		{input: "/tools extra", want: "usage: /tools"},
		{input: "/init", kind: commandInit},
		{input: "/thinking", kind: commandThinking},
		{input: "/thinking on", kind: commandThinking, arg: "on"},
		{input: "/thinking off", kind: commandThinking, arg: "off"},
		{input: "/thinking banana", kind: commandThinking, arg: "banana"}, // rejected later by applyShowThinking
		{input: "/paste", kind: commandPaste},
		{input: "/unknown", want: "unknown command: /unknown"},
	}
	for _, tt := range tests {
		t.Run(tt.input, func(t *testing.T) {
			got, err := parseSlashCommand(tt.input)
			if tt.want != "" {
				if err == nil || !strings.Contains(err.Error(), tt.want) {
					t.Fatalf("error = %v, want %q", err, tt.want)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if got.kind != tt.kind || got.arg != tt.arg {
				t.Fatalf("command = %#v, want kind %d arg %q", got, tt.kind, tt.arg)
			}
		})
	}
}

func TestEffortCommandOpensOnCurrentValueAndAppliesSelection(t *testing.T) {
	q := newMsgQueue()
	r := newRunner(agent.Config{Effort: llm.EffortHigh}, q, nil)
	m := newModel(context.Background(), r, q, newTheme(), newMDRenderer(), "model", "")
	m.onResize(80, 24)

	m.runCommand("/effort")
	if !m.effort.active || m.effort.selected().effort != llm.EffortHigh {
		t.Fatalf("effort picker = active %v selected %q, want high", m.effort.active, m.effort.selected().effort)
	}
	m.effort.move(1)
	m.onKey(tea.KeyPressMsg(tea.Key{Code: tea.KeyEnter}))
	if m.effort.active || r.cfg.Effort != llm.EffortXHigh {
		t.Fatalf("applied effort = active %v value %q, want xhigh", m.effort.active, r.cfg.Effort)
	}
	if !strings.Contains(m.statusMsg, "xhigh") {
		t.Fatalf("status = %q, want xhigh", m.statusMsg)
	}
}

func TestEffortCommandDirectSetAndDefault(t *testing.T) {
	q := newMsgQueue()
	r := newRunner(agent.Config{}, q, nil)
	m := newModel(context.Background(), r, q, newTheme(), newMDRenderer(), "model", "")

	m.runCommand("/effort max")
	if r.cfg.Effort != llm.EffortMax || m.effort.active {
		t.Fatalf("direct effort = %q active %v, want max and closed", r.cfg.Effort, m.effort.active)
	}
	m.runCommand("/effort default")
	if r.cfg.Effort != "" {
		t.Fatalf("default effort = %q, want unspecified", r.cfg.Effort)
	}
	if !strings.Contains(m.statusMsg, "provider default") {
		t.Fatalf("status = %q, want provider default", m.statusMsg)
	}
}

// errTestEffortSave stubs a config.Save failure for the persistence tests.
var errTestEffortSave = errors.New("test save failure")

func TestEffortPersistsAsMyagentDefault(t *testing.T) {
	q := newMsgQueue()
	r := newRunner(agent.Config{}, q, nil)
	m := newModel(context.Background(), r, q, newTheme(), newMDRenderer(), "model", "")
	var saved llm.Effort
	saves := 0
	m.saveDefaultEffort = func(effort llm.Effort) error {
		saved = effort
		saves++
		return nil
	}

	m.runCommand("/effort high")
	if r.cfg.Effort != llm.EffortHigh {
		t.Fatalf("session effort = %q, want high", r.cfg.Effort)
	}
	if saves != 1 || saved != llm.EffortHigh {
		t.Fatalf("persisted effort = %q (%d saves), want high in 1 save", saved, saves)
	}
	if m.defaultEffort != llm.EffortHigh || m.baseEffort != llm.EffortHigh {
		t.Fatalf("default/base effort = %q/%q, want high/high", m.defaultEffort, m.baseEffort)
	}
	if !strings.Contains(m.statusMsg, "saved as myagent default") {
		t.Fatalf("status = %q, want persistence confirmation", m.statusMsg)
	}
}

func TestEffortDefaultClearsPersistedDefault(t *testing.T) {
	q := newMsgQueue()
	r := newRunner(agent.Config{Effort: llm.EffortHigh}, q, nil)
	m := newModel(context.Background(), r, q, newTheme(), newMDRenderer(), "model", "")
	m.defaultEffort = llm.EffortHigh
	m.baseEffort = llm.EffortHigh
	var saved llm.Effort = llm.EffortHigh
	m.saveDefaultEffort = func(effort llm.Effort) error {
		saved = effort
		return nil
	}

	m.runCommand("/effort default")
	if r.cfg.Effort != "" {
		t.Fatalf("session effort = %q, want unspecified", r.cfg.Effort)
	}
	if saved != "" {
		t.Fatalf("persisted effort = %q, want cleared", saved)
	}
	if m.defaultEffort != "" || m.baseEffort != "" {
		t.Fatalf("default/base effort = %q/%q, want cleared", m.defaultEffort, m.baseEffort)
	}
}

func TestEffortSaveFailureKeepsSessionEffort(t *testing.T) {
	q := newMsgQueue()
	r := newRunner(agent.Config{}, q, nil)
	m := newModel(context.Background(), r, q, newTheme(), newMDRenderer(), "model", "")
	m.saveDefaultEffort = func(llm.Effort) error { return errTestEffortSave }

	m.runCommand("/effort low")
	if r.cfg.Effort != llm.EffortLow {
		t.Fatalf("session effort = %q, want low despite save failure", r.cfg.Effort)
	}
	if m.defaultEffort != "" || m.baseEffort != "" {
		t.Fatalf("default/base effort = %q/%q, want untouched on save failure", m.defaultEffort, m.baseEffort)
	}
	if !strings.Contains(m.statusMsg, "Could not save default effort") {
		t.Fatalf("status = %q, want save error", m.statusMsg)
	}
}

func TestEffortCommandInvalidCancelAndBusy(t *testing.T) {
	q := newMsgQueue()
	r := newRunner(agent.Config{Effort: llm.EffortMedium}, q, nil)
	m := newModel(context.Background(), r, q, newTheme(), newMDRenderer(), "model", "")
	m.onResize(80, 24)

	m.runCommand("/effort extreme")
	if r.cfg.Effort != llm.EffortMedium || !strings.Contains(m.statusMsg, "invalid effort") {
		t.Fatalf("invalid effort changed value/status: %q %q", r.cfg.Effort, m.statusMsg)
	}
	m.runCommand("/effort")
	m.effort.move(1)
	m.onKey(tea.KeyPressMsg(tea.Key{Code: tea.KeyEscape}))
	if m.effort.active || r.cfg.Effort != llm.EffortMedium {
		t.Fatalf("cancel = active %v effort %q", m.effort.active, r.cfg.Effort)
	}
	m.working = true
	m.runCommand("/effort high")
	if r.cfg.Effort != llm.EffortMedium || !strings.Contains(m.statusMsg, "Cancel the current run") {
		t.Fatalf("busy effort/status = %q %q", r.cfg.Effort, m.statusMsg)
	}
}

func TestModelSwitchNormalizesEffortForNonReasoningModel(t *testing.T) {
	q := newMsgQueue()
	r := newRunner(agent.Config{Effort: llm.EffortHigh}, q, nil)
	m := newModel(context.Background(), r, q, newTheme(), newMDRenderer(), "old-model", "")

	nonReasoning := llm.Model{
		Provider:       "openrouter",
		ID:             "plain",
		ReasoningKnown: true,
		Reasoning:      false,
	}
	m.availableModels = func() []modelcatalog.Model {
		return []modelcatalog.Model{{Provider: "openrouter", ID: "plain"}}
	}
	m.selectModel = func(provider, id string) (llm.Provider, llm.Model, error) {
		return r.cfg.Provider, nonReasoning, nil
	}
	m.openModelPicker("openrouter/plain")

	_, ok := m.models.selected()
	if ok {
		t.Fatal("model picker remained open after exact match")
	}
	if m.modelID != "openrouter/plain" {
		t.Fatalf("model id = %q, want openrouter/plain", m.modelID)
	}
	if r.cfg.Effort != "" {
		t.Fatalf("effort after model switch = %q, want unspecified", r.cfg.Effort)
	}
}

func TestModelSwitchKeepsEffortForPermissiveModel(t *testing.T) {
	q := newMsgQueue()
	r := newRunner(agent.Config{Effort: llm.EffortHigh}, q, nil)
	m := newModel(context.Background(), r, q, newTheme(), newMDRenderer(), "old-model", "")

	m.availableModels = func() []modelcatalog.Model {
		return []modelcatalog.Model{{Provider: "local", ID: "unknown-model"}}
	}
	m.selectModel = func(provider, id string) (llm.Provider, llm.Model, error) {
		return r.cfg.Provider, llm.Model{Provider: provider, ID: id}, nil
	}
	m.openModelPicker("local/unknown-model")
	if r.cfg.Model.ID != "unknown-model" {
		t.Fatalf("model id = %q, want unknown-model", r.cfg.Model.ID)
	}
	if r.cfg.Effort != llm.EffortHigh {
		t.Fatalf("effort after permissive switch = %q, want high", r.cfg.Effort)
	}
}

func TestInitCommandStartsRunWithInitPrompt(t *testing.T) {
	q := newMsgQueue()
	r := newRunner(agent.Config{}, q, nil)
	m := newModel(context.Background(), r, q, newTheme(), newMDRenderer(), "model", "")
	m.onResize(80, 24)

	if _, cmd := m.runCommand("/init"); cmd == nil {
		t.Fatal("/init did not start a run")
	}
	if !m.working {
		t.Fatal("/init left the model idle")
	}
	// The model receives the full instruction, but the transcript shows the
	// command the user actually typed.
	if m.activePrompt == nil || !strings.Contains(m.activePrompt.Content[0].Text, "AGENTS.md") {
		t.Fatalf("active prompt = %#v, want the init prompt", m.activePrompt)
	}
	rendered := m.transcript.render(80)
	if !strings.Contains(rendered, "/init") {
		t.Fatalf("transcript does not echo the command: %q", rendered)
	}
	if strings.Contains(rendered, "Analyse this repository") {
		t.Fatalf("transcript leaked the full init prompt: %q", rendered)
	}
}

func TestRenameCommandPersistsActiveSessionTitle(t *testing.T) {
	q := newMsgQueue()
	r := newRunner(agent.Config{}, q, []types.Message{userMessage("prior")})
	m := newModel(context.Background(), r, q, newTheme(), newMDRenderer(), "model", "")
	var renamed string
	m.renameSession = func(title string) error { renamed = title; return nil }

	m.runCommand("/rename Better session title")
	if renamed != "Better session title" {
		t.Fatalf("renamed = %q", renamed)
	}
	if m.sessionTitle != "Better session title" || !m.hasSessionTitle {
		t.Fatalf("title state = %q/%v", m.sessionTitle, m.hasSessionTitle)
	}
	if len(r.history) != 1 {
		t.Fatalf("rename changed history length to %d", len(r.history))
	}
}

func TestCustomizeCommandSelectsAndSavesOrb(t *testing.T) {
	m := newModel(nil, nil, nil, newTheme(), newMDRenderer(), "model", "")
	m.onResize(80, 24)
	var saved welcomeStyle
	m.saveWelcomeStyle = func(style welcomeStyle) error {
		saved = style
		return nil
	}

	m.runCommand("/customize")
	if !m.customize.active || m.customize.level != 0 || m.customize.sel != 0 {
		t.Fatal("customize did not open on the option-group list")
	}
	m.confirmCustomize() // enter the Startup Style group (cursor -> Default)
	if m.customize.selected().welcome != welcomeDefault {
		t.Fatal("startup group did not open on the current default style")
	}
	m.customize.move(1) // -> Orb
	m.applyCustomizeSelection()
	if m.customize.level != 2 {
		t.Fatal("picking a startup style did not ask about composer placement")
	}
	m.applyCustomizeSelection() // confirm the placement, saving both answers

	if m.customize.active || m.welcomeStyle != welcomeOrb || saved != welcomeOrb {
		t.Fatalf("orb selection = active %v style %q saved %q", m.customize.active, m.welcomeStyle, saved)
	}
	if !strings.Contains(m.viewport.View(), "●") {
		t.Fatalf("selected orb is not visible in empty-session viewport: %q", m.viewport.View())
	}
}

func TestProvidersCommandEditsConfiguredProviderAndSavesNewKey(t *testing.T) {
	q := newMsgQueue()
	r := newRunner(agent.Config{}, q, nil)
	m := newModel(context.Background(), r, q, newTheme(), newMDRenderer(), "model", "")
	providers := []modelcatalog.Provider{
		{ID: "openrouter", Name: "OpenRouter", BaseURL: "https://openrouter.ai/api/v1"},
		{ID: "zenmux", Name: "ZenMux", BaseURL: "https://zenmux.ai/api/v1"},
	}
	m.availableProviders = func() []modelcatalog.Provider { return providers }
	m.providerConfigured = func(id string) bool { return id == "openrouter" }
	m.providerAPIKey = func(id string) string {
		if id == "openrouter" {
			return "old-key"
		}
		return ""
	}
	var savedProvider modelcatalog.Provider
	var savedKey string
	m.configureProvider = func(provider modelcatalog.Provider, key string) error {
		savedProvider, savedKey = provider, key
		return nil
	}

	m.runCommand("/providers")
	if !m.providers.active || len(m.providers.items) != 2 {
		t.Fatalf("provider picker = active %v items %d", m.providers.active, len(m.providers.items))
	}
	m.openProviderKeyEntry()
	if m.keyFor.ID != "openrouter" || m.keyInput.Value() != "old-key" {
		t.Fatal("configured provider should open an editor seeded with its stored key")
	}
	m.keyInput.SetValue("replacement-key")
	m.saveProviderKey()
	if savedProvider.ID != "openrouter" || savedKey != "replacement-key" {
		t.Fatalf("edited provider/key = %#v/%q", savedProvider, savedKey)
	}
	m.providers.move(1)
	m.openProviderKeyEntry()
	if m.keyFor.ID != "zenmux" {
		t.Fatalf("key entry provider = %q, want zenmux", m.keyFor.ID)
	}
	m.keyInput.SetValue("key-value")
	m.saveProviderKey()
	if savedProvider.ID != "zenmux" || savedKey != "key-value" {
		t.Fatalf("saved provider/key = %#v/%q", savedProvider, savedKey)
	}
	if m.keyFor.ID != "" || !m.providers.active {
		t.Fatal("picker should return after a successful key save")
	}
}

func TestProvidersCommandDoesNotEditCustomProviderCollision(t *testing.T) {
	q := newMsgQueue()
	r := newRunner(agent.Config{}, q, nil)
	m := newModel(context.Background(), r, q, newTheme(), newMDRenderer(), "model", "")
	_, _ = m.Update(tea.WindowSizeMsg{Width: 80, Height: 24})
	m.providers.open([]modelcatalog.Provider{{ID: "openrouter", Name: "OpenRouter", BaseURL: "https://openrouter.ai/api/v1"}})
	m.providerIsCustom = func(id string) bool { return id == "openrouter" }
	m.providerConfigured = func(string) bool { return false }
	m.providerAPIKey = func(string) string { return "" }

	_, cmd := m.openProviderKeyEntry()
	if cmd != nil {
		t.Fatal("custom collision should not focus the built-in key editor")
	}
	if m.keyFor.ID != "" || !m.providers.active {
		t.Fatal("custom collision opened the built-in key editor")
	}
	if !strings.Contains(m.statusMsg, "managed as a custom provider") {
		t.Fatalf("status = %q", m.statusMsg)
	}
	if !strings.Contains(m.renderProviderPicker(), "managed as custom") {
		t.Fatalf("collision is not marked in provider picker: %q", m.renderProviderPicker())
	}
}

func TestProviderKeyPasteStaysInMaskedInput(t *testing.T) {
	q := newMsgQueue()
	r := newRunner(agent.Config{}, q, nil)
	m := newModel(context.Background(), r, q, newTheme(), newMDRenderer(), "model", "")
	m.providers.open([]modelcatalog.Provider{{ID: "zenmux", Name: "ZenMux"}})
	m.providerConfigured = func(string) bool { return false }
	m.providerAPIKey = func(string) string { return "" }
	_, focus := m.openProviderKeyEntry()
	if focus != nil {
		_ = focus()
	}
	m.input.SetValue("keep this out of the composer")

	updated, _ := m.Update(tea.PasteMsg{Content: "pasted-api-key"})
	got := updated.(*model)
	if got.keyInput.Value() != "pasted-api-key" {
		t.Fatalf("key input = %q, want pasted API key", got.keyInput.Value())
	}
	if got.input.Value() != "keep this out of the composer" {
		t.Fatalf("composer changed to %q", got.input.Value())
	}
}

func TestCommandPickerFilteringAndSelection(t *testing.T) {
	p := newCommandPicker()
	p.sync("/")
	if !p.active || len(p.matched) != len(commandItems) {
		t.Fatalf("picker = active %v, matches %d; want all commands", p.active, len(p.matched))
	}
	p.sync("/cl")
	item, ok := p.selected()
	if !ok || item.name != "/clear" {
		t.Fatalf("selected = %#v, %v; want /clear", item, ok)
	}

	p.sync("/")
	p.move(1)
	item, _ = p.selected()
	if item.name != "/models" {
		t.Fatalf("selected after down = %q, want /models", item.name)
	}
	p.move(-1)
	item, _ = p.selected()
	if item.name != "/help" {
		t.Fatalf("selected after up = %q, want /help", item.name)
	}
}

func TestCommandPickerOpensEveryCommandWithoutDraft(t *testing.T) {
	p := newCommandPicker()
	p.openAll()
	if !p.active || len(p.matched) != len(commandItems) {
		t.Fatalf("picker = active %v, matches %d; want all commands", p.active, len(p.matched))
	}
	// Empty-composer syncs must not dismiss the ctrl+p palette.
	p.sync("")
	if !p.active {
		t.Fatal("pinned palette closed on an empty composer")
	}
	// Typing filters the pinned list; clearing the filter restores every
	// command instead of closing the ctrl+p palette.
	p.sync("/h")
	if item, ok := p.selected(); !ok || item.name != "/help" {
		t.Fatalf("selected = %#v, %v; want /help", item, ok)
	}
	p.sync("")
	if !p.active || len(p.matched) != len(commandItems) {
		t.Fatalf("cleared pinned filter = active %v, matches %d; want all commands", p.active, len(p.matched))
	}
}

func TestCommandPickerDismissesUntilInputChanges(t *testing.T) {
	p := newCommandPicker()
	p.sync("/h")
	p.dismiss("/h")
	p.sync("/h")
	if p.active {
		t.Fatal("picker reopened without an input change")
	}
	p.sync("/")
	if !p.active {
		t.Fatal("picker did not reopen after input changed")
	}
	p.sync("")
	if p.active {
		t.Fatal("picker remained active after slash was deleted")
	}
}

func TestCommandPickerAcceptsArgumentCommandWithoutSubmitting(t *testing.T) {
	q := newMsgQueue()
	r := newRunner(agent.Config{}, q, nil)
	m := newModel(context.Background(), r, q, newTheme(), newMDRenderer(), "model", "")
	m.input.SetValue("/m")
	m.picker.sync(m.input.Value())

	_, cmd := m.acceptCommandPicker(true)
	if cmd != nil {
		t.Fatal("argument command should not submit")
	}
	if got := m.input.Value(); got != "/models " {
		t.Fatalf("input = %q, want %q", got, "/models ")
	}
	if m.picker.active {
		t.Fatal("picker remained open after accepting a command")
	}
}

func TestThinkingCommandTogglesTranscriptVisibility(t *testing.T) {
	q := newMsgQueue()
	r := newRunner(agent.Config{}, q, nil)
	m := newModel(context.Background(), r, q, newTheme(), newMDRenderer(), "test-model", "")

	// Default is shown; /thinking off hides it.
	if !m.transcript.showThinking {
		t.Fatal("thinking should default to shown")
	}
	m.input.SetValue("/thinking off")
	m.submit(submitFollowUp)
	if m.transcript.showThinking {
		t.Fatal("/thinking off did not hide thinking")
	}

	// Bare /thinking toggles back on.
	m.input.SetValue("/thinking")
	m.submit(submitFollowUp)
	if !m.transcript.showThinking {
		t.Fatal("bare /thinking did not re-show thinking")
	}

	// The toggle is retroactive: blocks captured while hidden appear.
	tr := m.transcript
	tr.beginThinking()
	tr.appendThinkingDelta("captured while hidden")
	tr.endThinking()
	tr.setShowThinking(false)
	out := tr.render(80)
	if strings.Contains(out, "captured while hidden") {
		t.Fatal("thinking leaked while hidden")
	}
	m.input.SetValue("/thinking")
	m.submit(submitFollowUp)
	out = tr.render(80)
	if !strings.Contains(out, "captured while hidden") {
		t.Fatalf("thinking not revealed after toggle:\n%s", out)
	}

	// An invalid argument is rejected without changing state.
	m.input.SetValue("/thinking banana")
	m.submit(submitFollowUp)
	if !m.transcript.showThinking || m.statusMsg != "usage: /thinking [on|off]" {
		t.Fatalf("bad arg: show=%v statusMsg=%q", m.transcript.showThinking, m.statusMsg)
	}
}

func TestLocalCommandsDoNotBecomeMessages(t *testing.T) {
	q := newMsgQueue()
	r := newRunner(agent.Config{}, q, []types.Message{userMessage("prior")})
	m := newModel(context.Background(), r, q, newTheme(), newMDRenderer(), "old-model", "")

	m.availableModels = func() []modelcatalog.Model { return []modelcatalog.Model{{Provider: "local", ID: "new-model"}} }
	m.selectModel = func(provider, id string) (llm.Provider, llm.Model, error) {
		return r.cfg.Provider, llm.Model{Provider: provider, ID: id}, nil
	}
	m.input.SetValue("/models local/new-model")
	m.submit(submitFollowUp)
	if r.cfg.Model.ID != "new-model" || m.modelID != "local/new-model" {
		t.Fatalf("model ids = %q/%q, want local/new-model", r.cfg.Model.ID, m.modelID)
	}
	if len(r.history) != 1 {
		t.Fatalf("history length = %d, want unchanged history", len(r.history))
	}

	m.input.SetValue("/clear")
	m.submit(submitFollowUp)
	if len(m.transcript.blocks) != 0 {
		t.Fatalf("clear left %d transcript blocks", len(m.transcript.blocks))
	}
	if len(r.history) != 1 {
		t.Fatalf("clear changed history length to %d", len(r.history))
	}
}

func TestNewCommandResetsConversation(t *testing.T) {
	q := newMsgQueue()
	r := newRunner(agent.Config{}, q, []types.Message{userMessage("prior")})
	created := false
	m := newModel(context.Background(), r, q, newTheme(), newMDRenderer(), "model", "", func() error {
		created = true
		r.reset()
		return nil
	})
	m.transcript.addUser("prior")
	m.usage.Input = 10
	m.input.SetValue("/new")
	m.submit(submitFollowUp)

	if !created {
		t.Fatal("new-session callback was not called")
	}
	if len(r.history) != 0 || len(m.transcript.blocks) != 0 || m.usage.Input != 0 {
		t.Fatalf("/new did not reset conversation: history=%d blocks=%d input=%d", len(r.history), len(m.transcript.blocks), m.usage.Input)
	}
}

func TestResumeCommandSelectsAndLoadsSession(t *testing.T) {
	q := newMsgQueue()
	r := newRunner(agent.Config{}, q, []types.Message{userMessage("current")})
	m := newModel(context.Background(), r, q, newTheme(), newMDRenderer(), "model", "")
	info := session.Info{ID: "session-2", Modified: time.Now(), Preview: "resumed prompt"}
	m.listSessions = func() ([]session.Info, error) {
		return []session.Info{info}, nil
	}
	resumedHistory := []types.Message{userMessage("resumed prompt")}
	var resumedID string
	m.resumeSession = func(id string) ([]types.Message, error) {
		resumedID = id
		return resumedHistory, nil
	}

	m.runCommand("/resume")
	if !m.sessions.active || len(m.sessions.items) != 1 {
		t.Fatalf("session picker = active %v, items %d", m.sessions.active, len(m.sessions.items))
	}
	m.resumeSelectedSession()
	if resumedID != info.ID {
		t.Fatalf("resumed id = %q, want %q", resumedID, info.ID)
	}
	if m.sessions.active {
		t.Fatal("session picker remained open")
	}
	if len(r.history) != 1 || textOf(r.history[0]) != "resumed prompt" {
		t.Fatalf("runner history = %#v, want resumed history", r.history)
	}
	if len(m.transcript.blocks) != 1 || m.transcript.blocks[0].text != "resumed prompt" {
		t.Fatalf("transcript was not replaced with resumed history: %#v", m.transcript.blocks)
	}
}

// TestResumeCommandScopesToCwd checks that /resume lists this directory's
// sessions only, and that /resume all still reaches the rest of the store.
func TestResumeCommandScopesToCwd(t *testing.T) {
	q := newMsgQueue()
	r := newRunner(agent.Config{}, q, nil)
	here := filepath.Join(t.TempDir(), "proj")
	m := newModel(context.Background(), r, q, newTheme(), newMDRenderer(), "model", here)
	m.listSessions = func() ([]session.Info, error) {
		return []session.Info{
			{ID: "session-here", Cwd: here, Modified: time.Now(), Preview: "this project"},
			{ID: "session-elsewhere", Cwd: filepath.Join(t.TempDir(), "other"), Modified: time.Now(), Preview: "another project"},
		}, nil
	}
	m.resumeSession = func(string) ([]types.Message, error) { return nil, nil }

	m.runCommand("/resume")
	if !m.sessions.active || len(m.sessions.items) != 1 {
		t.Fatalf("session picker = active %v, items %d, want 1 item", m.sessions.active, len(m.sessions.items))
	}
	if m.sessions.items[0].ID != "session-here" {
		t.Fatalf("scoped picker offered %q, want session-here", m.sessions.items[0].ID)
	}
	if m.sessions.allDirs {
		t.Fatal("/resume reported the all-directories scope")
	}

	m.sessions.close()
	m.runCommand("/resume all")
	if !m.sessions.active || len(m.sessions.items) != 2 {
		t.Fatalf("after /resume all: active %v, items %d, want 2 items", m.sessions.active, len(m.sessions.items))
	}
	if !m.sessions.allDirs {
		t.Fatal("/resume all did not report the all-directories scope")
	}
}

// TestResumeCommandReportsEmptyDirectory keeps a scoped miss from looking like
// an empty store: the status names the directory and the escape hatch.
func TestResumeCommandReportsEmptyDirectory(t *testing.T) {
	q := newMsgQueue()
	r := newRunner(agent.Config{}, q, nil)
	here := filepath.Join(t.TempDir(), "proj")
	m := newModel(context.Background(), r, q, newTheme(), newMDRenderer(), "model", here)
	m.listSessions = func() ([]session.Info, error) {
		return []session.Info{{ID: "session-elsewhere", Cwd: t.TempDir(), Modified: time.Now()}}, nil
	}
	m.resumeSession = func(string) ([]types.Message, error) { return nil, nil }

	m.runCommand("/resume")
	if m.sessions.active {
		t.Fatal("picker opened with no sessions for this directory")
	}
	if !strings.Contains(m.statusMsg, "/resume all") {
		t.Fatalf("status = %q, want a pointer to /resume all", m.statusMsg)
	}
}
