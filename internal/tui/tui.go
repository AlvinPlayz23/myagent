package tui

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/AlvinPlayz23/myagent/internal/agent"
	"github.com/AlvinPlayz23/myagent/internal/agent/compaction"
	"github.com/AlvinPlayz23/myagent/internal/auth"
	"github.com/AlvinPlayz23/myagent/internal/config"
	"github.com/AlvinPlayz23/myagent/internal/export"
	"github.com/AlvinPlayz23/myagent/internal/llm"
	modelcatalog "github.com/AlvinPlayz23/myagent/internal/models"
	"github.com/AlvinPlayz23/myagent/internal/session"
	"github.com/AlvinPlayz23/myagent/internal/sessionstate"
	"github.com/AlvinPlayz23/myagent/internal/subagent"
	"github.com/AlvinPlayz23/myagent/internal/terminal"
	"github.com/AlvinPlayz23/myagent/internal/titlegen"
	"github.com/AlvinPlayz23/myagent/internal/types"
)

// Run starts the interactive TUI. It drives the agent loop over the given
// config and prior history, persisting every produced message to sess as it
// completes. It returns the active session when the user quits, which may be a
// sessionToolsKey is the sessionstate key holding a session's /tools deny list.
const sessionToolsKey = "disabledTools"

// loadSessionTools reads the session-scoped deny list for a session, returning
// nil when the session is nil, has no stored list, or the store is unreadable.
// A store failure must not block startup: the global list still applies.
func loadSessionTools(store *sessionstate.File, sess *session.Session) []string {
	if store == nil || sess == nil {
		return nil
	}
	disabled, ok := store.GetStringSlice(sess.ID(), sessionToolsKey)
	if !ok {
		return nil
	}
	return disabled
}

// pruneSessionState drops stored entries whose session file no longer exists.
// Sessions are never deleted in this codebase, but a user may clear the
// sessions directory by hand, and without pruning the file would keep one
// entry per session ever started. Failures are ignored: pruning is an
// optimization, not a correctness requirement.
func pruneSessionState(store *sessionstate.File) {
	if store == nil {
		return
	}
	infos, err := session.List()
	if err != nil {
		return
	}
	live := make(map[string]bool, len(infos))
	for _, info := range infos {
		live[info.ID] = true
	}
	_, _ = store.Prune(live)
}

// session created through /new.
func Run(ctx context.Context, cfg agent.Config, persistedConfig *config.Config, authStore *auth.Store, catalog *modelcatalog.Catalog, sess *session.Session, history []types.Message, modelID, cwd string, pluginArgs ...any) (*session.Session, error) {
	queue := newMsgQueue()
	// Sync the conversation's session-affinity ID before the runner copies cfg.
	if sess != nil {
		cfg.Model.SessionID = sess.ID()
	}
	r := newRunner(cfg, queue, history)
	// Point the subagent tool (if registered) at the runner's live config so
	// children inherit the current model, effort and tools.
	if cfg.Registry != nil {
		if st, ok := cfg.Registry.Get(subagent.ToolName).(*subagent.Tool); ok {
			st.SetBase(func() agent.Config { return r.config() })
		}
	}

	th := newTheme()
	md := newMDRenderer()
	var m *model
	var resetForNewSession func()
	var rebindPluginSessionIDs func(string)
	m = newModel(ctx, r, queue, th, md, modelID, cwd, func() error {
		// /new clears the conversation now but deliberately writes no file:
		// the previous session stays resumable until a prompt is sent.
		m.sessionPending = true
		resetForNewSession()
		return nil
	})
	resetForNewSession = func() {
		// A brand-new session has no stored deny list of its own; only the
		// global one still applies.
		m.sessionDisabledTools = nil
		m.disabledTools = unionTools(m.globalDisabledTools, nil)
		r.reset()
		// /new resets to default unless --profile is pinned (§10.3).
		if m.defaultProfile != "" {
			_ = m.applyProfile(m.defaultProfile)
		} else if m.activeProfile != "" {
			_ = m.applyProfile("reset")
		} else {
			// No profile to re-apply: rebuild the registry so the previous
			// session's deny list does not linger in the live tools.
			base := m.baseRegistry.Without(m.disabledTools)
			r.setTools(base, agent.BuildSystemPrompt(base, m.cwd, m.disabledTools...))
		}
	}
	m.sessionPending = sess == nil
	m.sessionTitle = ""
	if sess != nil {
		m.sessionTitle = sess.Title()
	}
	m.hasSessionTitle = m.sessionTitle != "" && m.sessionTitle != "new"
	m.configurePersistedSettings(persistedConfig)

	// Session-scoped /tools state lives in session-state.json, keyed by
	// session ID. It is loaded on start and again on /resume, because each
	// session carries its own list.
	store := sessionstate.NewFile()
	pruneSessionState(store)
	m.sessionDisabledTools = loadSessionTools(store, sess)
	m.disabledTools = unionTools(m.globalDisabledTools, m.sessionDisabledTools)
	m.saveSessionTools = func(disabled []string) error {
		if sess == nil {
			return fmt.Errorf("no active session")
		}
		return store.Set(sess.ID(), sessionToolsKey, disabled, sess.Path())
	}
	rebindPluginSessionIDs = func(id string) {
		if m.baseRegistry == nil {
			return
		}
		for _, tool := range m.baseRegistry.All() {
			if setter, ok := tool.(interface{ SetSessionID(string) }); ok {
				setter.SetSessionID(id)
			}
		}
	}
	// ensureSession materializes the session on the first sent prompt. Until
	// then the TUI has no file on disk, so idling or quitting never leaves an
	// empty "(no messages)" session behind.
	m.ensureSession = func() error {
		if sess != nil && !m.sessionPending {
			return nil
		}
		newSess, err := session.Create(cwd)
		if err != nil {
			return err
		}
		if sess != nil {
			if err := sess.Close(); err != nil {
				_ = newSess.Close()
				return err
			}
		}
		sess = newSess
		m.sessionPending = false
		r.setSessionID(newSess.ID())
		// Plugin shell tools were registered before the session existed.
		rebindPluginSessionIDs(newSess.ID())
		m.sessionDisabledTools = loadSessionTools(store, newSess)
		m.disabledTools = unionTools(m.globalDisabledTools, m.sessionDisabledTools)
		return nil
	}
	m.syncComposerStyle()
	m.setTerminalTitle = terminal.SetTitle
	m.updateTerminalTitle()
	defer terminal.SetTitle("myagent")
	// Plugin bundle + pinned profile (variadic to keep existing callers
	// compiling; main.go passes bundle + profile name).
	m.pluginBundle, m.defaultProfile = extractPluginArgs(pluginArgs)
	m.baseRegistry = r.cfg.Registry
	m.basePrompt = r.cfg.SystemPrompt
	m.baseEffort = r.cfg.Effort
	m.refreshPluginCommands()
	pluginNotice := ""
	if m.pluginBundle != nil && !m.pluginBundle.Empty() && !m.pluginBundle.Disabled {
		pluginNotice = m.pluginBundle.Summary()
	}
	if m.defaultProfile != "" {
		if m.pluginBundle == nil || m.pluginBundle.Profile(m.defaultProfile) == nil {
			avail := ""
			if m.pluginBundle != nil {
				avail = strings.Join(m.pluginBundle.ProfileNames(), ", ")
			}
			m.statusMsg = fmt.Sprintf("unknown profile %q (available: %s)", m.defaultProfile, avail)
		} else if err := m.applyProfile(m.defaultProfile); err != nil {
			m.statusMsg = err.Error()
		}
	} else if len(m.disabledTools) > 0 {
		// Persisted /tools deny list with no pinned profile: hide the tools
		// before the first turn so the model never sees them.
		base := m.baseRegistry.Without(m.disabledTools)
		m.runner.setTools(base, agent.BuildSystemPrompt(base, m.cwd, m.disabledTools...))
	}
	if agent.HasRepositoryGuidance(cwd) {
		if m.statusMsg != "" {
			m.statusMsg += " · Loaded AGENTS.md"
		} else {
			m.statusMsg = "Loaded AGENTS.md"
		}
	}
	if pluginNotice != "" {
		if m.statusMsg != "" {
			m.statusMsg += " · " + pluginNotice
		} else {
			m.statusMsg = pluginNotice
		}
	}
	if m.pluginBundle != nil {
		for _, w := range m.pluginBundle.Warnings {
			if strings.TrimSpace(w) != "" {
				m.statusMsg += " [plugin warning: " + w + "]"
			}
		}
	}
	m.availableModels = func() []modelcatalog.Model {
		return availableModelCandidates(catalog, persistedConfig, authStore)
	}
	m.discoverModels = func(ctx context.Context, provider string) ([]string, error) {
		return discoverProviderModels(ctx, catalog, persistedConfig, authStore, provider)
	}
	m.availableProviders = func() []modelcatalog.Provider {
		if catalog == nil {
			return nil
		}
		return catalog.Providers()
	}
	m.providerConfigured = func(name string) bool {
		if persistedConfig == nil {
			return false
		}
		if authStore == nil {
			return false
		}
		_, ok := authStore.Get(name)
		return ok
	}
	m.providerIsCustom = func(name string) bool {
		if persistedConfig == nil {
			return false
		}
		_, ok := persistedConfig.Providers[name]
		return ok
	}
	m.providerAPIKey = func(name string) string {
		if persistedConfig == nil {
			return ""
		}
		if authStore == nil {
			return ""
		}
		credentials, _ := authStore.Get(name)
		return credentials.APIKey
	}
	m.configureProvider = func(provider modelcatalog.Provider, apiKey string) error {
		if persistedConfig == nil || authStore == nil {
			return fmt.Errorf("configuration is unavailable")
		}
		if _, custom := persistedConfig.Providers[provider.ID]; custom {
			return fmt.Errorf("provider %q is managed as a custom provider", provider.Name)
		}
		existing, _ := authStore.Get(provider.ID)
		baseURL := provider.BaseURL
		if baseURL == "" {
			if preset, ok := config.Preset(provider.ID); ok {
				baseURL = preset.BaseURL
			}
		}
		if baseURL == "" {
			return fmt.Errorf("provider %q has no compatible endpoint metadata; refresh the catalog and try again", provider.Name)
		}
		if existing.BaseURL != "" {
			baseURL = existing.BaseURL
		}
		return authStore.Set(provider.ID, auth.Credentials{APIKey: apiKey, BaseURL: baseURL})
	}
	m.selectModel = func(providerName, modelID string) (llm.Provider, llm.Model, error) {
		if persistedConfig == nil {
			return nil, llm.Model{}, fmt.Errorf("configuration is unavailable")
		}
		provider, model, err := persistedConfig.ResolveWithAuth(authStore, providerName, modelID, "")
		if err != nil {
			return nil, llm.Model{}, err
		}
		if catalog != nil {
			model = catalog.Enrich(model)
		}
		if err := config.Update(func(cfg *config.Config) error {
			cfg.DefaultModel = providerName + "/" + modelID
			return nil
		}); err != nil {
			return nil, llm.Model{}, err
		}
		return provider, model, nil
	}
	m.listSessions = func() ([]session.Info, error) {
		return session.List()
	}
	m.currentSessionID = func() string {
		if sess == nil {
			return ""
		}
		return sess.ID()
	}
	m.resumeSession = func(id string) ([]types.Message, error) {
		resumed, err := session.ResumeByID(id)
		if err != nil {
			return nil, err
		}
		if m.working {
			return nil, fmt.Errorf("Cancel the current run before resuming.")
		}
		if sess != nil {
			if err := sess.Close(); err != nil {
				_ = resumed.Close()
				return nil, err
			}
		}
		sess = resumed
		m.sessionPending = false
		r.setSessionID(resumed.ID())
		rebindPluginSessionIDs(resumed.ID())
		// The resumed session may carry its own /tools deny list.
		m.sessionDisabledTools = loadSessionTools(store, resumed)
		m.disabledTools = unionTools(m.globalDisabledTools, m.sessionDisabledTools)
		// /new and /resume reset to default unless --profile is pinned (§10.3).
		if m.defaultProfile != "" {
			_ = m.applyProfile(m.defaultProfile)
		} else {
			// The persisted /tools deny list still applies on top of the reset.
			base := m.baseRegistry.Without(m.disabledTools)
			prompt := agent.BuildSystemPrompt(base, m.cwd, m.disabledTools...)
			r.update(func(c *agent.Config) {
				c.Registry = base
				c.SystemPrompt = prompt
				c.Effort = m.baseEffort
			})
			m.activeProfile = ""
		}
		history := resumed.Messages()
		return history, nil
	}
	m.exportSession = func(format export.Format, name string, overwrite bool) (string, error) {
		return export.Write(sess, format, name, overwrite)
	}
	m.renameSession = func(title string) error {
		if sess == nil {
			return fmt.Errorf("no active session")
		}
		return sess.SetTitle(title)
	}

	r.generateTitle = func(parent context.Context, prompt string) (string, error) {
		if sess == nil || sess.Title() != "new" {
			return "", nil
		}
		titleCtx, cancel := context.WithTimeout(parent, 4*time.Second)
		defer cancel()
		cfg := r.config()
		title, err := titlegen.Generate(titleCtx, cfg.Provider, cfg.Model, prompt)
		if err != nil {
			return "", err
		}
		if err := sess.SetGeneratedTitle(title); err != nil {
			return "", err
		}
		return title, nil
	}

	// Seed the transcript with prior conversation so resumed sessions show
	// their history.
	seedTranscript(m.transcript, history)

	// Persist produced messages and compactions by intercepting every event
	// on the loop goroutine, before it reaches the UI. This keeps the session
	// file in sync with the loop's in-memory history so that compaction's
	// FirstKeptIndex maps correctly to session entry ids.
	r.onEvent = func(ev types.AgentEvent) error {
		if sess == nil {
			return nil
		}
		switch ev.Type {
		case types.EventMessageEnd:
			if ev.Message != nil {
				return sess.AppendMessage(*ev.Message)
			}
		case types.EventCompactionEnd:
			if ev.Compaction != nil && ev.Message != nil {
				return sess.ApplyCompaction(*ev.Compaction, *ev.Message)
			}
		}
		return nil
	}

	p := tea.NewProgram(m, tea.WithContext(ctx))
	_, err := p.Run()
	return sess, err
}

// discoverProviderModels queries the provider's own /v1/models endpoint so
// the picker can offer models that ship before the catalog knows about them.
// Results are memoized briefly and persisted as custom entries; failures are
// non-fatal because the catalog list remains usable on its own.
func discoverProviderModels(ctx context.Context, catalog *modelcatalog.Catalog, cfg *config.Config, authStore *auth.Store, provider string) ([]string, error) {
	provider = strings.TrimSpace(provider)
	if provider == "" {
		return nil, fmt.Errorf("no active provider")
	}
	if catalog != nil {
		if ids, ok := catalog.CachedDiscovery(provider, time.Now()); ok {
			return ids, nil
		}
	}
	baseURL, apiKey, err := config.ResolveProviderEndpoint(cfg, authStore, provider)
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	ids, err := llm.ListOpenAIModels(ctx, nil, apiKey, baseURL)
	if err != nil {
		return nil, err
	}
	if catalog != nil {
		catalog.RememberDiscovery(provider, ids, time.Now())
		// Best-effort persistence: discovered IDs should survive restarts,
		// but a cache write failure must not fail the discovery itself.
		_ = catalog.SetCustomModels(provider, provider, ids)
	}
	return ids, nil
}

func availableModelCandidates(catalog *modelcatalog.Catalog, cfg *config.Config, authStore *auth.Store) []modelcatalog.Model {
	if catalog == nil || cfg == nil {
		return nil
	}
	providers := make(map[string]struct{}, len(cfg.Providers))
	for name := range cfg.Providers {
		providers[name] = struct{}{}
	}
	if authStore != nil {
		for name := range authStore.Providers {
			providers[name] = struct{}{}
		}
	}

	models := catalog.Models(providers)
	seen := make(map[string]struct{}, len(models)+len(cfg.Providers))
	for _, model := range models {
		seen[model.Ref()] = struct{}{}
	}
	addCustom := func(provider, modelID string) {
		modelID = strings.TrimSpace(modelID)
		if modelID == "" {
			return
		}
		model := modelcatalog.Model{Provider: provider, ProviderName: provider, ID: modelID}
		if _, exists := seen[model.Ref()]; exists {
			return
		}
		seen[model.Ref()] = struct{}{}
		models = append(models, model)
	}
	for name, provider := range cfg.Providers {
		addCustom(name, provider.Model)
	}
	if provider, modelID, ok := strings.Cut(strings.TrimSpace(cfg.DefaultModel), "/"); ok {
		if _, custom := cfg.Providers[provider]; custom {
			addCustom(provider, modelID)
		}
	}
	sort.Slice(models, func(i, j int) bool { return models[i].Ref() < models[j].Ref() })
	return models
}

// seedTranscript renders prior history into the transcript on resume.
func seedTranscript(t *transcript, history []types.Message) {
	for _, msg := range history {
		switch msg.Role {
		case types.RoleUser:
			if msg.Source == types.SourceSubagentCompletion {
				t.addCompletionNotice(textOf(msg))
				continue
			}
			if compaction.IsSummaryMessage(msg) {
				t.addNotice("∼ " + textOf(msg))
				continue
			}
			t.addUser(textOf(msg))
		case types.RoleAssistant:
			// Walk content blocks so thinking and text interleave in their
			// original order rather than collapsing into one text block.
			var pending strings.Builder
			flushText := func() {
				if pending.Len() == 0 {
					return
				}
				t.beginAssistant()
				t.appendAssistantDelta(pending.String())
				t.endAssistant()
				pending.Reset()
			}
			for _, c := range msg.Content {
				switch c.Type {
				case types.ContentThinking:
					flushText()
					if strings.TrimSpace(c.Thinking) == "" {
						continue
					}
					t.beginThinking()
					t.appendThinkingDelta(c.Thinking)
					t.endThinking()
					// Resumed history has no timing: begin/end happen
					// microseconds apart, so drop the stamp and render a
					// plain "✻ Thought" header.
					if len(t.blocks) > 0 {
						if b := t.blocks[len(t.blocks)-1]; b.kind == blockThinking {
							b.thinkTimed = false
							b.cacheValid = false
						}
					}
				case types.ContentText:
					if c.Text == "" {
						continue
					}
					if pending.Len() > 0 {
						pending.WriteByte('\n')
					}
					pending.WriteString(c.Text)
				}
			}
			flushText()
			for _, tc := range msg.ToolCalls() {
				t.startTool(tc.ID, tc.Name, tc.Arguments)
				// Resumed history has no meaningful timing: start/end happen
				// microseconds apart, so drop the stamp and skip the duration
				// in the metadata line.
				if len(t.blocks) > 0 {
					if b := t.blocks[len(t.blocks)-1]; b.kind == blockTool {
						b.toolTimed = false
					}
				}
			}
		case types.RoleToolResult:
			t.endTool(msg.ToolCallID, &types.ToolResult{Content: msg.Content, Details: msg.Details}, msg.IsError)
		}
	}
}

func textOf(m types.Message) string {
	var parts []string
	for _, c := range m.Content {
		if c.Type == types.ContentText && c.Text != "" {
			parts = append(parts, c.Text)
		}
	}
	if len(parts) == 0 {
		return ""
	}
	out := parts[0]
	for _, p := range parts[1:] {
		out += "\n" + p
	}
	return out
}
