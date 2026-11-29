// Package setup implements myagent's interactive provider manager.
package setup

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"os"
	"sort"
	"strings"
	"time"

	"charm.land/bubbles/v2/textinput"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"github.com/AlvinPlayz23/myagent/internal/auth"
	"github.com/AlvinPlayz23/myagent/internal/config"
	"github.com/AlvinPlayz23/myagent/internal/llm"
	modelcatalog "github.com/AlvinPlayz23/myagent/internal/models"
)

type screen int

const (
	screenHome screen = iota
	screenList
	screenEditor
	screenModelPicker
	screenDelete
	screenBuiltinList
	screenBuiltinKey
	screenBuiltinModel
)

type field struct {
	label string
	help  string
	input textinput.Model
}

type modelsDiscoveredMsg struct {
	models []string
	err    error
}

// wizardModel manages the named OpenAI-compatible providers stored in
// config.json. It is also the first-run setup flow when no providers exist.
type wizardModel struct {
	ctx     context.Context
	cfg     *config.Config
	catalog *modelcatalog.Catalog
	auth    *auth.Store

	screen    screen
	providers []string
	selected  int
	editing   string
	fields    []*field
	current   int

	modelSearch textinput.Model
	models      []string
	modelIndex  int
	discovering bool

	builtinProviders []modelcatalog.Provider
	builtinSearch    textinput.Model
	builtinSelected  int
	builtinKey       textinput.Model
	builtinFor       modelcatalog.Provider
	builtinModels    []modelcatalog.Model
	builtinModelSel  int
	homeSelected     int

	width, height   int
	ready           bool
	err             string
	loadErr         bool
	requiresDefault bool
	done            bool
	quit            bool
	result          *config.Config
}

func RunWizard(ctx context.Context) (*config.Config, error) {
	if !isInteractive() {
		return nil, ErrNoTty
	}

	m := newWizardModel()
	m.ctx = ctx
	p := tea.NewProgram(m, tea.WithContext(ctx))
	out, err := p.Run()
	if err != nil {
		return nil, err
	}
	m, ok := out.(*wizardModel)
	if !ok {
		return nil, fmt.Errorf("setup: unexpected model type %T", out)
	}
	if m.result == nil {
		return nil, ErrCancelled
	}
	return m.result, nil
}

func newWizardModel() *wizardModel {
	cfg, err := config.Load()
	if cfg == nil {
		cfg = &config.Config{}
	}
	// A fresh config (or one that predates schema versions) gets the current
	// shape up front. Load migrates existing files and leaves explicit choices,
	// such as "websearch": false, untouched.
	if cfg.ConfigVersion == 0 {
		cfg.ConfigVersion = config.CurrentConfigVersion
		cfg.WebSearch = &config.WebSearchConfig{}
	}
	ctx := context.Background()
	m := &wizardModel{cfg: cfg, ctx: ctx}
	if dir, dirErr := config.Dir(); dirErr == nil {
		m.auth, _ = auth.Load(dir)
		if m.auth == nil {
			m.auth = &auth.Store{Providers: make(map[string]auth.Credentials)}
		}
		m.catalog = modelcatalog.New(dir)
		if loadErr := m.catalog.Load(); loadErr != nil {
			m.err = "Could not read model catalog: " + loadErr.Error()
		}
	}
	m.modelSearch = textinput.New()
	m.modelSearch.Placeholder = "Filter models or type a model ID"
	m.modelSearch.CharLimit = 0
	m.builtinSearch = textinput.New()
	m.builtinSearch.Placeholder = "Filter providers by name"
	m.builtinSearch.CharLimit = 0
	if err != nil {
		m.err = "Could not read existing config: " + err.Error()
		m.loadErr = true
		return m
	}
	m.builtinKey = textinput.New()
	m.builtinKey.CharLimit = 0
	m.builtinKey.EchoMode = textinput.EchoPassword
	m.builtinKey.EchoCharacter = '*'
	m.refreshProviders()
	provider, _, validDefault := m.defaultRef()
	_, providerExists := m.cfg.Providers[provider]
	if !providerExists {
		_, providerExists = m.auth.Get(provider)
	}
	m.requiresDefault = !validDefault || !providerExists
	return m
}

func (m *wizardModel) Init() tea.Cmd { return nil }

func (m *wizardModel) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width, m.height, m.ready = msg.Width, msg.Height, true
		m.resizeInputs()
		return m, nil
	case modelsDiscoveredMsg:
		m.discovering = false
		if msg.err != nil {
			m.err = msg.err.Error()
			return m, nil
		}
		m.models = mergeModels(msg.models, m.fields[3].input.Value())
		if m.catalog != nil && m.editing != "" && len(m.fields) > 3 {
			if err := m.catalog.SetCustomModels(m.editing, m.editing, m.models); err != nil {
				m.err = "Discovered models are available for this edit, but the custom model cache could not be updated: " + err.Error()
			}
		}
		m.modelIndex = 0
		return m, nil
	case tea.KeyPressMsg:
		return m.onKey(msg)
	case tea.PasteMsg:
		if m.screen == screenBuiltinList {
			var cmd tea.Cmd
			m.builtinSearch, cmd = m.builtinSearch.Update(msg)
			m.clampBuiltinIndex()
			return m, cmd
		}
		if m.screen == screenBuiltinKey {
			var cmd tea.Cmd
			m.builtinKey, cmd = m.builtinKey.Update(msg)
			return m, cmd
		}
		if m.screen == screenEditor && len(m.fields) > 0 {
			var cmd tea.Cmd
			m.fields[m.current].input, cmd = m.fields[m.current].input.Update(msg)
			return m, cmd
		}
	}
	if m.screen == screenModelPicker && !m.discovering {
		var cmd tea.Cmd
		m.modelSearch, cmd = m.modelSearch.Update(msg)
		m.clampModelIndex()
		return m, cmd
	}
	if m.screen == screenBuiltinList {
		var cmd tea.Cmd
		m.builtinSearch, cmd = m.builtinSearch.Update(msg)
		m.clampBuiltinIndex()
		return m, cmd
	}
	if m.screen != screenEditor || m.done || m.quit || len(m.fields) == 0 {
		return m, nil
	}
	var cmd tea.Cmd
	m.fields[m.current].input, cmd = m.fields[m.current].input.Update(msg)
	return m, cmd
}

func (m *wizardModel) onKey(k tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	if m.done || m.quit {
		return m, nil
	}
	if m.loadErr {
		if k.Keystroke() == "ctrl+c" || k.Keystroke() == "q" || k.Keystroke() == "esc" {
			m.quit = true
			return m, tea.Quit
		}
		return m, nil
	}
	switch m.screen {
	case screenHome:
		return m.onHomeKey(k)
	case screenList:
		return m.onListKey(k)
	case screenDelete:
		return m.onDeleteKey(k)
	case screenModelPicker:
		return m.onModelPickerKey(k)
	case screenBuiltinList:
		return m.onBuiltinListKey(k)
	case screenBuiltinKey:
		return m.onBuiltinKey(k)
	case screenBuiltinModel:
		return m.onBuiltinModelKey(k)
	default:
		return m.onEditorKey(k)
	}
}

func (m *wizardModel) onHomeKey(k tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	switch k.Keystroke() {
	case "up", "k":
		m.homeSelected = 0
	case "down", "j":
		m.homeSelected = 1
	case "1":
		m.homeSelected = 0
		return m.openHomeSelection()
	case "2":
		m.homeSelected = 1
		return m.openHomeSelection()
	case "enter":
		return m.openHomeSelection()
	case "q", "esc", "ctrl+c":
		m.result, m.quit = m.cfg, true
		return m, tea.Quit
	}
	return m, nil
}

func (m *wizardModel) openHomeSelection() (tea.Model, tea.Cmd) {
	if m.homeSelected == 0 {
		m.screen = screenList
		if len(m.providers) == 0 {
			m.openEditor("")
		}
		return m, nil
	}
	return m, m.openBuiltinProviders()
}

func (m *wizardModel) openBuiltinProviders() tea.Cmd {
	if m.catalog == nil {
		m.err = "Model catalog is unavailable."
		return nil
	}
	m.builtinProviders = m.catalog.Providers()
	m.builtinSelected = 0
	if len(m.builtinProviders) == 0 {
		m.err = "No compatible providers are available in the catalog yet."
		return nil
	}
	m.builtinSearch.SetValue("")
	m.screen, m.err = screenBuiltinList, ""
	return m.builtinSearch.Focus()
}

func (m *wizardModel) onBuiltinListKey(k tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	providers := m.filteredBuiltinProviders()
	switch k.Keystroke() {
	case "ctrl+c":
		m.result, m.quit = m.cfg, true
		return m, tea.Quit
	case "up":
		if m.builtinSelected > 0 {
			m.builtinSelected--
		}
		return m, nil
	case "down":
		if m.builtinSelected < len(providers)-1 {
			m.builtinSelected++
		}
		return m, nil
	case "pgup":
		m.builtinSelected = max(0, m.builtinSelected-10)
		return m, nil
	case "pgdown":
		m.builtinSelected = min(max(0, len(providers)-1), m.builtinSelected+10)
		return m, nil
	case "enter":
		if len(providers) == 0 {
			m.err = "No providers match the search."
			return m, nil
		}
		m.builtinFor = providers[m.builtinSelected]
		if _, custom := m.cfg.Providers[m.builtinFor.ID]; custom {
			m.err = fmt.Sprintf("%s is managed as a custom provider. Delete or rename it under Custom providers to use the built-in configuration.", m.builtinFor.Name)
			return m, nil
		}
		credentials, _ := m.auth.Get(m.builtinFor.ID)
		m.builtinKey.SetValue(credentials.APIKey)
		m.builtinKey.Placeholder = "API key for " + m.builtinFor.Name
		m.builtinSearch.Blur()
		m.screen, m.err = screenBuiltinKey, ""
		return m, m.builtinKey.Focus()
	case "esc":
		m.builtinSearch.Blur()
		m.screen, m.err = screenHome, ""
		return m, nil
	}
	var cmd tea.Cmd
	m.builtinSearch, cmd = m.builtinSearch.Update(k)
	m.clampBuiltinIndex()
	return m, cmd
}

// filteredBuiltinProviders narrows the catalog list to the search query,
// matching either the display name or the provider ID.
func (m *wizardModel) filteredBuiltinProviders() []modelcatalog.Provider {
	query := strings.ToLower(strings.TrimSpace(m.builtinSearch.Value()))
	if query == "" {
		return m.builtinProviders
	}
	out := make([]modelcatalog.Provider, 0, len(m.builtinProviders))
	for _, provider := range m.builtinProviders {
		if strings.Contains(strings.ToLower(provider.Name), query) || strings.Contains(strings.ToLower(provider.ID), query) {
			out = append(out, provider)
		}
	}
	return out
}

func (m *wizardModel) clampBuiltinIndex() {
	providers := m.filteredBuiltinProviders()
	if len(providers) == 0 {
		m.builtinSelected = 0
	} else if m.builtinSelected >= len(providers) {
		m.builtinSelected = len(providers) - 1
	}
}

func (m *wizardModel) onBuiltinKey(k tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	switch k.Keystroke() {
	case "esc":
		m.builtinKey.Blur()
		m.screen, m.err = screenBuiltinList, ""
		return m, m.builtinSearch.Focus()
	case "enter":
		key := strings.TrimSpace(m.builtinKey.Value())
		if key == "" {
			m.err = "An API key is required."
			return m, nil
		}
		existing, _ := m.auth.Get(m.builtinFor.ID)
		baseURL := existing.BaseURL
		if baseURL == "" {
			baseURL = m.builtinFor.BaseURL
		}
		if baseURL == "" {
			if preset, ok := config.Preset(m.builtinFor.ID); ok {
				baseURL = preset.BaseURL
			}
		}
		if baseURL == "" {
			m.err = "Provider has no compatible endpoint metadata."
			return m, nil
		}
		if err := m.auth.Set(m.builtinFor.ID, auth.Credentials{APIKey: key, BaseURL: baseURL}); err != nil {
			m.err = "Failed to write auth store: " + err.Error()
			return m, nil
		}
		if m.requiresDefault {
			m.openBuiltinModels()
		} else {
			m.screen, m.err = screenBuiltinList, ""
			m.result = m.cfg
			m.builtinKey.Blur()
			return m, m.builtinSearch.Focus()
		}
	}
	var cmd tea.Cmd
	m.builtinKey, cmd = m.builtinKey.Update(k)
	return m, cmd
}

func (m *wizardModel) openBuiltinModels() {
	if m.catalog == nil {
		m.err = "Model catalog is unavailable."
		return
	}
	builtin := make(map[string]struct{}, len(m.builtinProviders))
	for _, provider := range m.builtinProviders {
		if _, configured := m.auth.Get(provider.ID); configured {
			builtin[provider.ID] = struct{}{}
		}
	}
	m.builtinModels = m.catalog.Models(builtin)
	m.builtinModelSel = 0
	if len(m.builtinModels) == 0 {
		m.err = "No catalog models are available for configured providers."
		return
	}
	m.screen, m.err = screenBuiltinModel, ""
}

func (m *wizardModel) onBuiltinModelKey(k tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	switch k.Keystroke() {
	case "up", "k":
		if m.builtinModelSel > 0 {
			m.builtinModelSel--
		}
	case "down", "j":
		if m.builtinModelSel < len(m.builtinModels)-1 {
			m.builtinModelSel++
		}
	case "enter":
		model := m.builtinModels[m.builtinModelSel]
		if err := m.updateConfig(func(cfg *config.Config) error {
			cfg.DefaultModel = model.Ref()
			return nil
		}); err != nil {
			m.err = "Failed to write config: " + err.Error()
			return m, nil
		}
		m.result = m.cfg
		if m.requiresDefault {
			m.done = true
			return m, tea.Quit
		}
		m.screen = screenHome
	case "esc":
		m.screen = screenBuiltinList
		return m, m.builtinSearch.Focus()
	}
	return m, nil
}

func (m *wizardModel) onListKey(k tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	switch k.Keystroke() {
	case "ctrl+c", "q", "esc":
		m.result = m.cfg
		m.quit = true
		return m, tea.Quit
	case "up", "k":
		if m.selected > 0 {
			m.selected--
		}
	case "down", "j":
		if m.selected < len(m.providers)-1 {
			m.selected++
		}
	case "a":
		m.openEditor("")
	case "e":
		m.openEditor(m.selectedProvider())
	case "enter":
		m.makeDefault(m.selectedProvider())
	case "d":
		if name := m.selectedProvider(); name != "" {
			if m.isDefault(name) {
				m.err = "Select another provider as default before deleting this one."
			} else {
				m.screen = screenDelete
				m.err = ""
			}
		}
	}
	return m, nil
}

func (m *wizardModel) onDeleteKey(k tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	switch k.Keystroke() {
	case "y":
		name := m.selectedProvider()
		if err := m.updateConfig(func(cfg *config.Config) error {
			defaultName, _, _ := strings.Cut(cfg.DefaultModel, "/")
			if defaultName == name {
				return fmt.Errorf("select another provider as default before deleting this one")
			}
			delete(cfg.Providers, name)
			return nil
		}); err != nil {
			m.err = "Failed to write config: " + err.Error()
			m.screen = screenList
			return m, nil
		}
		if m.catalog != nil {
			if err := m.catalog.RemoveCustomProvider(name); err != nil {
				m.err = "Provider deleted, but the custom model cache could not be updated: " + err.Error()
			}
		}
		m.refreshProviders()
		m.screen = screenList
		m.result = m.cfg
	case "n", "esc", "ctrl+c":
		m.screen = screenList
	}
	return m, nil
}

func (m *wizardModel) onEditorKey(k tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	switch k.Keystroke() {
	case "ctrl+c":
		m.quit = true
		return m, tea.Quit
	case "ctrl+d":
		return m.startDiscovery()
	case "esc":
		if len(m.providers) == 0 {
			m.quit = true
			return m, tea.Quit
		}
		m.screen = screenList
		m.err = ""
		return m, nil
	case "enter", "tab", "ctrl+n":
		return m.nextField(1)
	case "shift+tab", "ctrl+p":
		return m.nextField(-1)
	}
	var cmd tea.Cmd
	m.fields[m.current].input, cmd = m.fields[m.current].input.Update(k)
	return m, cmd
}

func (m *wizardModel) startDiscovery() (tea.Model, tea.Cmd) {
	baseURL := strings.TrimSpace(m.fields[2].input.Value())
	apiKey := strings.TrimSpace(m.fields[1].input.Value())
	if baseURL == "" {
		m.err = "Enter a base URL before discovering models."
		return m, nil
	}
	m.screen = screenModelPicker
	m.discovering = true
	m.err = ""
	m.models = mergeModels(nil, m.fields[3].input.Value())
	m.modelIndex = 0
	m.modelSearch.SetValue("")
	_ = m.modelSearch.Focus()
	ctx := m.ctx
	if ctx == nil {
		ctx = context.Background()
	}
	return m, func() tea.Msg {
		client := &http.Client{Timeout: 15 * time.Second}
		models, err := llm.ListOpenAIModels(ctx, client, apiKey, baseURL)
		return modelsDiscoveredMsg{models: models, err: err}
	}
}

func (m *wizardModel) onModelPickerKey(k tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	switch k.Keystroke() {
	case "ctrl+c":
		m.quit = true
		return m, tea.Quit
	case "esc":
		m.screen = screenEditor
		m.err = ""
		m.modelSearch.Blur()
		return m, m.fields[m.current].input.Focus()
	case "ctrl+r":
		if m.discovering {
			return m, nil
		}
		return m.startDiscovery()
	case "up":
		if m.modelIndex > 0 {
			m.modelIndex--
		}
		return m, nil
	case "down":
		if m.modelIndex < len(m.filteredModels())-1 {
			m.modelIndex++
		}
		return m, nil
	case "ctrl+a":
		model := strings.TrimSpace(m.modelSearch.Value())
		if model == "" {
			m.err = "Type a model ID before adding it."
			return m, nil
		}
		m.models = mergeModels(m.models, model)
		m.err = ""
		m.modelIndex = 0
		return m, nil
	case "enter":
		models := m.filteredModels()
		if len(models) == 0 {
			m.err = "No model selected. Type an ID and press Ctrl+A to add it."
			return m, nil
		}
		m.fields[3].input.SetValue(models[m.modelIndex])
		m.screen = screenEditor
		m.current = 3
		m.err = ""
		m.modelSearch.Blur()
		return m, m.fields[3].input.Focus()
	}
	var cmd tea.Cmd
	m.modelSearch, cmd = m.modelSearch.Update(k)
	m.clampModelIndex()
	return m, cmd
}

func mergeModels(models []string, extra string) []string {
	seen := make(map[string]struct{}, len(models)+1)
	out := make([]string, 0, len(models)+1)
	for _, model := range append(append([]string(nil), models...), extra) {
		model = strings.TrimSpace(model)
		if model == "" {
			continue
		}
		if _, exists := seen[model]; exists {
			continue
		}
		seen[model] = struct{}{}
		out = append(out, model)
	}
	sort.Strings(out)
	return out
}

func (m *wizardModel) filteredModels() []string {
	query := strings.ToLower(strings.TrimSpace(m.modelSearch.Value()))
	if query == "" {
		return m.models
	}
	out := make([]string, 0, len(m.models))
	for _, model := range m.models {
		if strings.Contains(strings.ToLower(model), query) {
			out = append(out, model)
		}
	}
	return out
}

func (m *wizardModel) clampModelIndex() {
	models := m.filteredModels()
	if len(models) == 0 {
		m.modelIndex = 0
	} else if m.modelIndex >= len(models) {
		m.modelIndex = len(models) - 1
	}
}

func (m *wizardModel) nextField(dir int) (tea.Model, tea.Cmd) {
	m.err = ""
	next := m.current + dir
	if next >= len(m.fields) {
		return m.saveProvider()
	}
	if next < 0 {
		next = 0
	}
	m.fields[m.current].input.Blur()
	m.current = next
	return m, m.fields[next].input.Focus()
}

func (m *wizardModel) openEditor(name string) {
	m.screen, m.editing, m.current, m.err = screenEditor, name, 0, ""
	provider := config.ProviderConfig{Type: config.DefaultProviderType, BaseURL: config.DefaultBaseURL}
	model := config.DefaultModel
	if v := os.Getenv(config.EnvBaseURL); v != "" && name == "" {
		provider.BaseURL = v
	}
	if v := os.Getenv(config.EnvModel); v != "" && name == "" {
		model = v
	}
	if name != "" {
		provider = m.cfg.Providers[name]
		if provider.Model != "" {
			model = provider.Model
		} else if defaultName, defaultModel, ok := m.defaultRef(); ok && defaultName == name {
			model = defaultModel
		}
	} else {
		name = config.DefaultProviderName
		if _, exists := m.cfg.Providers[name]; exists {
			name = "provider"
		}
	}
	m.fields = []*field{
		m.newField(false, "Name", "A unique provider name used with --provider.", name),
		m.newField(true, "API key", "Optional for local endpoints such as Ollama.", provider.APIKey),
		m.newField(false, "Base URL", "OpenAI-compatible endpoint URL.", provider.BaseURL),
		m.newField(false, "Model", "Model id. Saving makes this provider the default.", model),
		m.newField(false, "Reasoning dialect", "Optional: auto, openai, openrouter, or deepseek.", provider.ReasoningDialect),
		m.newField(false, "Transport", "Optional: auto, chat-completions, or responses.", provider.Transport),
	}
	_ = m.fields[0].input.Focus()
	m.resizeInputs()
}

func (m *wizardModel) newField(masked bool, label, help, value string) *field {
	ti := textinput.New()
	ti.CharLimit = 0
	ti.SetValue(value)
	if masked {
		ti.EchoMode = textinput.EchoPassword
		ti.EchoCharacter = '*'
	}
	return &field{label: label, help: help, input: ti}
}

func (m *wizardModel) saveProvider() (tea.Model, tea.Cmd) {
	name := strings.TrimSpace(m.fields[0].input.Value())
	apiKey := strings.TrimSpace(m.fields[1].input.Value())
	baseURL := strings.TrimSpace(m.fields[2].input.Value())
	model := strings.TrimSpace(m.fields[3].input.Value())
	reasoningDialect := strings.TrimSpace(m.fields[4].input.Value())
	transportValue := strings.TrimSpace(m.fields[5].input.Value())
	if name == "" || strings.Contains(name, "/") || strings.ContainsAny(name, " \t\n") {
		m.err = "Name must be non-empty and cannot contain spaces or '/'."
		return m, nil
	}
	if baseURL == "" || model == "" {
		m.err = "Base URL and model are required."
		return m, nil
	}
	if _, err := llm.ParseReasoningDialect(reasoningDialect); err != nil {
		m.err = err.Error()
		return m, nil
	}
	transport, err := llm.ParseTransport(transportValue)
	if err != nil {
		m.err = err.Error()
		return m, nil
	}
	if err := m.updateConfig(func(cfg *config.Config) error {
		if cfg.Providers == nil {
			cfg.Providers = make(map[string]config.ProviderConfig)
		}
		if m.editing != "" && m.editing != name {
			if _, exists := cfg.Providers[name]; exists {
				return fmt.Errorf("Provider %q already exists.", name)
			}
			delete(cfg.Providers, m.editing)
		}
		cfg.Providers[name] = config.ProviderConfig{Type: config.DefaultProviderType, APIKey: apiKey, BaseURL: baseURL, Model: model, ReasoningDialect: reasoningDialect, Transport: string(transport)}
		cfg.DefaultModel = name + "/" + model
		return nil
	}); err != nil {
		m.err = "Failed to write config: " + err.Error()
		return m, nil
	}
	if _, _, err := m.cfg.Resolve("", "", ""); err != nil {
		m.err = "Config saved but is invalid: " + err.Error()
		return m, nil
	}
	if m.catalog != nil {
		if m.editing != "" && m.editing != name {
			if err := m.catalog.RemoveCustomProvider(m.editing); err != nil {
				m.err = "Provider saved, but the custom model cache could not be updated: " + err.Error()
			}
		}
		if err := m.catalog.SetCustomModels(name, name, append(m.models, model)); err != nil {
			m.err = "Provider saved, but the custom model cache could not be updated: " + err.Error()
		}
	}
	m.refreshProviders()
	m.selected = m.indexOf(name)
	m.result = m.cfg
	if len(m.providers) == 1 {
		m.done = true
		return m, tea.Quit
	}
	m.screen = screenList
	return m, nil
}

func (m *wizardModel) makeDefault(name string) {
	if name == "" {
		return
	}
	model := m.cfg.Providers[name].Model
	if model == "" {
		defaultName, defaultModel, ok := m.defaultRef()
		if ok && defaultName == name {
			model = defaultModel
		}
	}
	if model == "" {
		m.err = "Edit this provider to choose its model before making it default."
		return
	}
	if err := m.updateConfig(func(cfg *config.Config) error {
		cfg.DefaultModel = name + "/" + model
		return nil
	}); err != nil {
		m.err = "Failed to write config: " + err.Error()
		return
	}
	m.result = m.cfg
	m.err = ""
}

// updateConfig replaces the display snapshot only after the merged save succeeds.
func (m *wizardModel) updateConfig(fn func(*config.Config) error) error {
	var updated *config.Config
	if err := config.Update(func(cfg *config.Config) error {
		if err := fn(cfg); err != nil {
			return err
		}
		updated = cfg
		return nil
	}); err != nil {
		return err
	}
	m.cfg = updated
	return nil
}

func (m *wizardModel) refreshProviders() {
	m.providers = m.providers[:0]
	for name := range m.cfg.Providers {
		m.providers = append(m.providers, name)
	}
	sort.Strings(m.providers)
	if m.selected >= len(m.providers) {
		m.selected = max(0, len(m.providers)-1)
	}
}

func (m *wizardModel) selectedProvider() string {
	if m.selected < 0 || m.selected >= len(m.providers) {
		return ""
	}
	return m.providers[m.selected]
}

func (m *wizardModel) indexOf(name string) int {
	for i, provider := range m.providers {
		if provider == name {
			return i
		}
	}
	return 0
}

func (m *wizardModel) defaultRef() (string, string, bool) {
	provider, model, ok := strings.Cut(strings.TrimSpace(m.cfg.DefaultModel), "/")
	return provider, model, ok && provider != "" && model != ""
}

func (m *wizardModel) isDefault(name string) bool {
	provider, _, ok := m.defaultRef()
	return ok && provider == name
}

func (m *wizardModel) resizeInputs() {
	if !m.ready || m.width <= 0 {
		return
	}
	w := m.width - 12
	if w < 20 {
		w = 20
	}
	for _, f := range m.fields {
		f.input.SetWidth(w)
	}
	m.modelSearch.SetWidth(w)
	m.builtinSearch.SetWidth(w)
	m.builtinKey.SetWidth(w)
}

func (m *wizardModel) View() tea.View {
	if !m.ready {
		return tea.NewView("")
	}
	var sb strings.Builder
	sb.WriteString(titleStyle.Render("myagent providers"))
	sb.WriteString("\n\n")
	if m.screen == screenEditor {
		m.renderEditor(&sb)
	} else if m.screen == screenModelPicker {
		m.renderModelPicker(&sb)
	} else if m.screen == screenHome {
		m.renderHome(&sb)
	} else if m.screen == screenBuiltinList {
		m.renderBuiltinList(&sb)
	} else if m.screen == screenBuiltinKey {
		m.renderBuiltinKey(&sb)
	} else if m.screen == screenBuiltinModel {
		m.renderBuiltinModels(&sb)
	} else {
		m.renderList(&sb)
	}
	if m.err != "" {
		sb.WriteString("\n")
		sb.WriteString(errStyle.Render(m.err))
		sb.WriteString("\n")
	}
	return tea.NewView(sb.String())
}

func (m *wizardModel) renderHome(sb *strings.Builder) {
	sb.WriteString(mutedStyle.Render("Choose which providers to manage."))
	sb.WriteString("\n\n")
	customMarker := "  "
	builtinMarker := "  "
	if m.homeSelected == 0 {
		customMarker = "> "
	} else {
		builtinMarker = "> "
	}
	sb.WriteString(accentStyle.Render(customMarker + "1  Custom providers"))
	sb.WriteString("\n")
	sb.WriteString(mutedStyle.Render("   Add, edit, delete, and discover models for custom endpoints."))
	sb.WriteString("\n\n")
	sb.WriteString(accentStyle.Render(builtinMarker + "2  Built-in provider keys"))
	sb.WriteString("\n")
	sb.WriteString(mutedStyle.Render("   Configure catalog-backed providers such as OpenRouter and ZenMux."))
	sb.WriteString("\n\n")
	sb.WriteString(mutedStyle.Render("Use Up/Down and Enter, or press 1/2 directly. Press q to quit."))
}

func (m *wizardModel) renderBuiltinList(sb *strings.Builder) {
	sb.WriteString(mutedStyle.Render("Search built-in providers, then configure an API key. [x] means a saved key exists."))
	sb.WriteString("\n\n")
	sb.WriteString(labelStyle.Render("Search  "))
	sb.WriteString(m.builtinSearch.View())
	sb.WriteString("\n\n")
	providers := m.filteredBuiltinProviders()
	if len(providers) == 0 {
		sb.WriteString(mutedStyle.Render("  No providers match the search."))
		sb.WriteString("\n\n")
		sb.WriteString(mutedStyle.Render(fmt.Sprintf("Type to search | Esc back  0/%d", len(m.builtinProviders))))
		return
	}
	visible := max(3, min(12, m.height-11))
	start := max(0, m.builtinSelected-visible/2)
	end := min(len(providers), start+visible)
	if end-start < visible {
		start = max(0, end-visible)
	}
	for i := start; i < end; i++ {
		provider := providers[i]
		marker := "  "
		if i == m.builtinSelected {
			marker = accentStyle.Render(">")
		}
		mark := " "
		if _, custom := m.cfg.Providers[provider.ID]; custom {
			mark = mutedStyle.Render("managed as custom")
		} else if _, configured := m.auth.Get(provider.ID); configured {
			mark = accentStyle.Render("[x]")
		}
		sb.WriteString(fmt.Sprintf("%s %s %s\n", marker, mark, provider.Name))
	}
	sb.WriteString("\n")
	sb.WriteString(mutedStyle.Render(fmt.Sprintf("Type to search | Up/Down select | PgUp/PgDn jump | Enter configure/edit | Esc back  %d/%d", m.builtinSelected+1, len(providers))))
}

func (m *wizardModel) renderBuiltinKey(sb *strings.Builder) {
	action := "Configure"
	if _, configured := m.auth.Get(m.builtinFor.ID); configured {
		action = "Edit"
	}
	sb.WriteString(mutedStyle.Render(action + " API key for " + m.builtinFor.Name + "."))
	sb.WriteString("\n\n")
	sb.WriteString(labelStyle.Render("API key  "))
	sb.WriteString(m.builtinKey.View())
	sb.WriteString("\n\n")
	sb.WriteString(mutedStyle.Render("Enter save | Esc back"))
}

func (m *wizardModel) renderBuiltinModels(sb *strings.Builder) {
	sb.WriteString(mutedStyle.Render("Choose the default model for this setup."))
	sb.WriteString("\n\n")
	start := max(0, m.builtinModelSel-6)
	end := min(len(m.builtinModels), start+12)
	for i := start; i < end; i++ {
		marker := "  "
		if i == m.builtinModelSel {
			marker = accentStyle.Render(">")
		}
		sb.WriteString(fmt.Sprintf("%s %s\n", marker, m.builtinModels[i].Ref()))
	}
	sb.WriteString("\n")
	sb.WriteString(mutedStyle.Render("Up/Down select | Enter use as default | Esc back"))
}

func (m *wizardModel) renderList(sb *strings.Builder) {
	sb.WriteString(mutedStyle.Render("Choose the default provider, or manage saved OpenAI-compatible endpoints."))
	sb.WriteString("\n\n")
	for i, name := range m.providers {
		marker := "  "
		if i == m.selected {
			marker = accentStyle.Render(">")
		}
		defaultMark := " "
		if m.isDefault(name) {
			defaultMark = accentStyle.Render("*")
		}
		endpoint := m.cfg.Providers[name].BaseURL
		sb.WriteString(fmt.Sprintf("%s %s %-16s %s\n", marker, defaultMark, name, mutedStyle.Render(endpoint)))
	}
	if m.screen == screenDelete {
		sb.WriteString("\n")
		sb.WriteString(errStyle.Render(fmt.Sprintf("Delete %q? Press y to confirm, n or Esc to cancel.", m.selectedProvider())))
		sb.WriteString("\n")
	}
	sb.WriteString("\n")
	sb.WriteString(mutedStyle.Render("Enter default | a add | e edit | d delete | q quit"))
}

func (m *wizardModel) renderModelPicker(sb *strings.Builder) {
	sb.WriteString(mutedStyle.Render("Discover models from the provider, search them, or add an exact model ID."))
	sb.WriteString("\n\n")
	if m.discovering {
		sb.WriteString(accentStyle.Render("Discovering models..."))
		sb.WriteString("\n\n")
		sb.WriteString(mutedStyle.Render("Esc back | Ctrl+C quit"))
		return
	}
	sb.WriteString(labelStyle.Render("Search  "))
	sb.WriteString(m.modelSearch.View())
	sb.WriteString("\n\n")
	models := m.filteredModels()
	if len(models) == 0 {
		sb.WriteString(mutedStyle.Render("  No matching models. Ctrl+A adds the typed ID."))
		sb.WriteString("\n")
	} else {
		start := max(0, m.modelIndex-6)
		end := min(len(models), start+12)
		for i := start; i < end; i++ {
			marker := "  "
			if i == m.modelIndex {
				marker = accentStyle.Render(">")
			}
			sb.WriteString(fmt.Sprintf("%s %s\n", marker, models[i]))
		}
	}
	sb.WriteString("\n")
	sb.WriteString(mutedStyle.Render("Up/Down select | Enter use | Ctrl+A add typed ID | Ctrl+R retry | Esc back"))
}

func (m *wizardModel) renderEditor(sb *strings.Builder) {
	if m.editing == "" {
		sb.WriteString(mutedStyle.Render("Add a provider. The first saved provider is used immediately."))
	} else {
		sb.WriteString(mutedStyle.Render("Edit provider. Saving makes it the default provider."))
	}
	sb.WriteString("\n\n")
	for i, f := range m.fields {
		marker := "  "
		if i == m.current {
			marker = accentStyle.Render(">")
		}
		line := fmt.Sprintf("%s %-9s %s", marker, labelStyle.Render(f.label), f.input.View())
		if i == m.current {
			sb.WriteString(activeLine.Render(line))
		} else {
			sb.WriteString(mutedLine.Render(line))
		}
		sb.WriteString("\n")
	}
	sb.WriteString(helpStyle.Render("  " + m.fields[m.current].help))
	sb.WriteString("\n\n")
	sb.WriteString(mutedStyle.Render("Tab/Enter next | Shift+Tab prev | Ctrl+D discover models | Esc back | Ctrl+C quit"))
}

var (
	ErrCancelled = errors.New("setup cancelled")
	ErrNoTty     = errors.New("setup requires an interactive terminal (run `myagent` without -p to configure)")
)

var (
	titleStyle  = lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("39"))
	mutedStyle  = lipgloss.NewStyle().Foreground(lipgloss.Color("244"))
	accentStyle = lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("39"))
	labelStyle  = lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("255"))
	helpStyle   = lipgloss.NewStyle().Foreground(lipgloss.Color("244"))
	errStyle    = lipgloss.NewStyle().Foreground(lipgloss.Color("203"))
	activeLine  = lipgloss.NewStyle().Foreground(lipgloss.Color("255"))
	mutedLine   = lipgloss.NewStyle().Foreground(lipgloss.Color("244"))
)
