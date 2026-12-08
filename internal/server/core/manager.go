package core

import (
	"context"
	"fmt"
	"os"
	"sync"

	"github.com/AlvinPlayz23/myagent/internal/agent"
	"github.com/AlvinPlayz23/myagent/internal/agent/compaction"
	"github.com/AlvinPlayz23/myagent/internal/llm"
	"github.com/AlvinPlayz23/myagent/internal/plugin"
	"github.com/AlvinPlayz23/myagent/internal/session"
	"github.com/AlvinPlayz23/myagent/internal/subagent"
	"github.com/AlvinPlayz23/myagent/internal/tools"
	"strings"
)

// ResolveFunc resolves a (provider, model) pair — either may be empty for the
// configured default — into a ready llm.Provider/Model. Wired to
// config.ResolveWithAuth in serve mode; replaceable in tests.
type ResolveFunc func(providerName, modelID string) (llm.Provider, llm.Model, error)

// Options configures a Manager.
type Options struct {
	// Resolve maps provider/model names to live provider instances. Required.
	Resolve ResolveFunc
	// DefaultCwd is used for sessions created without an explicit cwd.
	DefaultCwd string
	// CompactionSettings for all sessions; zero value disables auto-compaction.
	CompactionSettings compaction.Settings
	// DefaultEffort is used for sessions created without an explicit effort.
	DefaultEffort llm.Effort
	// NoPlugins disables plugins.json loading.
	NoPlugins bool
	// NoProjectHooks ignores project-local hooks (see plugin.LoadOptions).
	NoProjectHooks bool
	// DefaultProfile pins a profile for every session (fail-fast unknown).
	DefaultProfile string
	// DefaultDisabledTools lists tool names hidden from the model for every
	// session (the /tools deny list). Applied after any profile allowlist.
	DefaultDisabledTools []string
	// SaveDisabledTools persists a new /tools deny list so it survives a
	// restart. Optional: when nil the deny list stays in memory only (tests,
	// embedders). Called before the session is mutated, so a save failure
	// leaves the running session untouched.
	SaveDisabledTools func(disabled []string) error
	// WebSearch is the optional web search tool added to every session. Nil
	// disables it. The instance is shared, so it must be safe for concurrent
	// use; WebSearchTool is.
	WebSearch tools.Tool
}

// Manager owns the set of live server sessions. All methods are safe for
// concurrent use by multiple transport connections.
type Manager struct {
	ctx  context.Context
	opts Options

	mu       sync.Mutex
	sessions map[string]*ServerSession
	// cfgMu guards currentDisabled and serializes read-modify-write of the
	// persisted config around SaveDisabledTools, so two concurrent connections
	// cannot lose one another's write. Held only for the save and for reading
	// the current deny list; never across a session lock.
	cfgMu           sync.Mutex
	currentDisabled []string

	// hookMu guards hookDispatchers. One dispatcher is shared per session so a
	// profile switch or /tools change mutates the same instance the session's
	// config points at (a new dispatcher would leave cfg.Hooks stale).
	hookMu          sync.Mutex
	hookDispatchers map[string]*plugin.Dispatcher
}

// NewManager builds a Manager. ctx bounds every run; cancel it on server
// shutdown, then call Shutdown to close session files.
func NewManager(ctx context.Context, opts Options) *Manager {
	return &Manager{
		ctx:             ctx,
		opts:            opts,
		sessions:        map[string]*ServerSession{},
		currentDisabled: append([]string(nil), opts.DefaultDisabledTools...),
	}
}

// defaultDisabledTools returns the deny list new sessions should start with:
// the boot-time value, refreshed whenever a client persists a new one.
func (m *Manager) defaultDisabledTools() []string {
	m.cfgMu.Lock()
	defer m.cfgMu.Unlock()
	return append([]string(nil), m.currentDisabled...)
}

// CreateParams are the options for Create.
type CreateParams struct {
	Cwd      string
	Provider string
	Model    string
	Effort   llm.Effort
	Profile  string
}

// Create starts a fresh persisted session owned by connID.
func (m *Manager) Create(connID string, p CreateParams) (*ServerSession, error) {
	cwd := p.Cwd
	if cwd == "" {
		cwd = m.opts.DefaultCwd
	}
	provider, model, err := m.opts.Resolve(p.Provider, p.Model)
	if err != nil {
		return nil, err
	}
	effort := p.Effort
	if effort == "" {
		effort = m.opts.DefaultEffort
	}
	effort, err = llm.NormalizeEffort(model, effort)
	if err != nil {
		return nil, err
	}
	prof := p.Profile
	if prof == "" {
		prof = m.opts.DefaultProfile
	}
	if prof != "" {
		b := plugin.LoadWithOptions(cwd, plugin.LoadOptions{NoPlugins: m.opts.NoPlugins, NoProjectHooks: m.opts.NoProjectHooks})
		if b.Profile(prof) == nil {
			return nil, fmt.Errorf("unknown profile %q (available: %s)", prof, strings.Join(b.ProfileNames(), ", "))
		}
	}
	sess, err := session.Create(cwd)
	if err != nil {
		return nil, err
	}
	ss, err := m.wrap(sess, provider, model, cwd, effort, p.Profile)
	if err != nil {
		_ = sess.Close()
		return nil, err
	}
	if err := ss.claim(connID); err != nil { // cannot fail on a fresh session
		ss.close()
		return nil, err
	}
	m.mu.Lock()
	m.sessions[ss.ID()] = ss
	m.mu.Unlock()
	return ss, nil
}

// Resume returns the live session with the given id, or opens it from disk.
// The session is claimed for connID; a session owned by another live
// connection returns ErrNotOwner.
func (m *Manager) Resume(connID, sessionID string) (*ServerSession, error) {
	m.mu.Lock()
	if ss, ok := m.sessions[sessionID]; ok {
		m.mu.Unlock()
		if err := ss.claim(connID); err != nil {
			return nil, err
		}
		return ss, nil
	}
	m.mu.Unlock()

	sess, err := session.ResumeByID(sessionID)
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrNotFound, err)
	}
	provider, model, rerr := m.opts.Resolve("", "")
	if rerr != nil {
		_ = sess.Close()
		return nil, rerr
	}
	effort, rerr := llm.NormalizeEffort(model, m.opts.DefaultEffort)
	if rerr != nil {
		_ = sess.Close()
		return nil, rerr
	}
	cwd := sess.Cwd()
	if cwd == "" {
		cwd = m.opts.DefaultCwd
	}
	ss, err := m.wrap(sess, provider, model, cwd, effort)
	if err != nil {
		_ = sess.Close()
		return nil, err
	}

	m.mu.Lock()
	// Another connection may have opened the same session concurrently; keep
	// the first registration and discard ours.
	if existing, ok := m.sessions[sessionID]; ok {
		m.mu.Unlock()
		ss.close()
		if err := existing.claim(connID); err != nil {
			return nil, err
		}
		return existing, nil
	}
	m.sessions[sessionID] = ss
	m.mu.Unlock()

	if err := ss.claim(connID); err != nil {
		return nil, err
	}
	return ss, nil
}

// newBase builds the unfiltered core registry (built-ins + subagent). cfg
// supplies the owning session's live config to the subagent tool. Callers that
// need the full model-visible set use baseRegistry, which also merges plugin
// shell tools.
func (m *Manager) newBase(cwd string, cfg func() agent.Config) *tools.Registry {
	reg := tools.DefaultRegistry(cwd)
	if m.opts.WebSearch != nil {
		reg.Add(m.opts.WebSearch)
	}
	reg.Add(subagent.New(
		subagent.WithCwd(cwd),
		subagent.WithBase(cfg),
		subagent.WithResolve(subagent.ResolveFunc(m.opts.Resolve)),
	))
	return reg
}

// baseRegistry builds the unfiltered registry a session's tool set is derived
// from: the core tools plus one ShellTool per plugin-provided tool. sessionID
// binds plugin shell tools to the owning session and is "" for a session that
// has no id yet. The loaded bundle is returned alongside it so callers that
// then apply a profile do not pay for a second Load.
//
// Every registry-recomposing path (session wrap, SetDisabledTools, SetProfile,
// ToolCatalog) starts here so a new tool source cannot be added to one path
// and silently missed by the others.
func (m *Manager) baseRegistry(cwd, sessionID string, cfg func() agent.Config) (*tools.Registry, *plugin.Bundle, *plugin.Dispatcher) {
	bundle := plugin.LoadWithOptions(cwd, plugin.LoadOptions{NoPlugins: m.opts.NoPlugins, NoProjectHooks: m.opts.NoProjectHooks})
	reg := m.newBase(cwd, cfg)
	for _, st := range plugin.ShellTools(bundle.Tools, cwd, sessionID) {
		reg.Add(st)
	}
	d := m.dispatcherFor(cwd, sessionID, bundle.Hooks)
	return plugin.WrapHooks(reg, d), bundle, d
}

// dispatcherFor returns the session's shared hook dispatcher, creating it on
// first use. A nil return means no hooks are configured.
func (m *Manager) dispatcherFor(cwd, sessionID string, hooks []plugin.HookDef) *plugin.Dispatcher {
	m.hookMu.Lock()
	defer m.hookMu.Unlock()
	key := sessionID
	if key == "" {
		key = "\x00pending"
	}
	if d, ok := m.hookDispatchers[key]; ok {
		d.SetCwd(cwd)
		return d
	}
	d := plugin.NewDispatcher(hooks, plugin.HookEnv{Cwd: cwd, SessionID: sessionID})
	if d == nil {
		return nil
	}
	// serve owns stderr, so runtime hook failures are logged there.
	d.OnWarning(func(msg string) { fmt.Fprintln(os.Stderr, "hook warning: "+msg) })
	if m.hookDispatchers == nil {
		m.hookDispatchers = map[string]*plugin.Dispatcher{}
	}
	m.hookDispatchers[key] = d
	return d
}

// wrap builds the ServerSession over an open session file. An Apply failure
// (unknown profile, bad deny regex, invalid effort) is returned so callers
// fail fast instead of silently starting the session without the profile.
func (m *Manager) wrap(sess *session.Session, provider llm.Provider, model llm.Model, cwd string, effort llm.Effort, profile ...string) (*ServerSession, error) {
	var ss *ServerSession
	sessID := ""
	if sess != nil {
		sessID = sess.ID()
	}
	registry, bundle, dispatcher := m.baseRegistry(cwd, sessID, func() agent.Config { return ss.Config() })
	basePrompt := agent.BuildSystemPrompt(registry, cwd)
	systemPrompt := basePrompt
	// Snapshot the deny list under cfgMu: a concurrent client may be saving a
	// new one, and this session should start from a consistent value.
	defaultDisabled := m.defaultDisabledTools()
	want := m.opts.DefaultProfile
	if len(profile) > 0 && profile[0] != "" {
		want = profile[0]
	}
	if want != "" {
		applied, err := plugin.Apply(bundle, registry, basePrompt, cwd, want, defaultDisabled...)
		if err != nil {
			return nil, err
		}
		if applied.Registry != nil {
			registry = applied.Registry
			systemPrompt = applied.SystemPrompt
		}
		if applied.Effort != "" {
			effort = applied.Effort
		}
	} else if len(defaultDisabled) > 0 {
		registry = registry.Without(defaultDisabled)
		systemPrompt = agent.BuildSystemPrompt(registry, cwd, defaultDisabled...)
	}
	if sess != nil {
		model.SessionID = sess.ID()
	}
	cfg := agent.Config{
		Provider:           provider,
		Model:              model,
		Registry:           registry,
		SystemPrompt:       systemPrompt,
		CompactionSettings: m.opts.CompactionSettings,
		Effort:             effort,
		Hooks:              dispatcher,
	}
	if dispatcher != nil {
		dispatcher.SetModel(model.Provider, model.ID)
		dispatcher.SetProfile(want)
	}
	ss = newServerSession(m.ctx, sess, cfg, model.Provider+"/"+model.ID, cwd)
	return ss, nil
}

// SetEffort applies a reasoning effort to subsequent runs on an owned session.
func (m *Manager) SetEffort(connID, sessionID string, effort llm.Effort) error {
	ss, err := m.Get(connID, sessionID)
	if err != nil {
		return err
	}
	effort, err = llm.NormalizeEffort(ss.Model(), effort)
	if err != nil {
		return err
	}
	return ss.SetEffort(effort)
}

// SetDisabledTools applies the /tools deny list to an owned session: the base
// registry (built-ins + plugin shell tools) minus the named tools, with the
// active profile's instructions preserved. It is rejected while a run is
// active (ErrBusy) so an in-flight turn never observes a half-swapped registry.
//
// The choice is persisted through Options.SaveDisabledTools *before* the session
// is mutated, so a failed write leaves the running session untouched and is
// reported to the caller. On success the value new sessions inherit is
// refreshed, so sessions created later start from the user's current choice.
func (m *Manager) SetDisabledTools(connID, sessionID string, disabled []string) error {
	ss, err := m.Get(connID, sessionID)
	if err != nil {
		return err
	}
	if ss.Running() {
		return ErrBusy
	}
	base, bundle, _ := m.baseRegistry(ss.Cwd(), ss.ID(), ss.Config)
	profile := ss.ActiveProfile()
	reg, prompt := base, agent.BuildSystemPrompt(base, ss.Cwd())
	if profile == "" {
		reg = base.Without(disabled)
		prompt = agent.BuildSystemPrompt(reg, ss.Cwd(), disabled...)
	} else {
		applied, aerr := plugin.Apply(bundle, base, agent.BuildSystemPrompt(base, ss.Cwd()), ss.Cwd(), profile, disabled...)
		if aerr != nil {
			return aerr
		}
		reg, prompt = applied.Registry, applied.SystemPrompt
	}
	if err := m.persistDisabledTools(disabled); err != nil {
		return err
	}
	return ss.SetDisabledTools(reg, prompt, disabled)
}

// ToolInfo describes one tool a client may enable or disable. Description is
// the model's own tool description, passed through verbatim so a client never
// has to hardcode a tool's purpose (or invent one for a plugin tool).
type ToolInfo struct {
	Name        string `json:"name"`
	Description string `json:"description"`
}

// ToolCatalog reports the tools a client should offer for toggling, plus the
// session's current deny list and whether a run is in flight.
//
// The offered set is the base registry with the active profile's allowlist
// applied but the deny list NOT applied, mirroring what the TUI's /tools picker
// shows: a tool the profile excluded is not toggleable here (the profile decides
// it), while a tool that is merely disabled still appears so it can be
// re-enabled. Registry order is preserved.
//
// An unknown profile name (plugins changed since the session started) is not an
// error: the base registry is offered instead, because refusing to describe the
// tool set would leave the client unable to show the picker at all. It is still
// an error for SetDisabledTools, where silently dropping a profile would change
// the session's system prompt.
func (m *Manager) ToolCatalog(connID, sessionID string) (available []ToolInfo, disabled []string, running bool, err error) {
	ss, err := m.Get(connID, sessionID)
	if err != nil {
		return nil, nil, false, err
	}
	base, bundle, _ := m.baseRegistry(ss.Cwd(), ss.ID(), ss.Config)
	if profile := ss.ActiveProfile(); profile != "" {
		if def := bundle.Profile(profile); def != nil {
			base = plugin.FilteredRegistry(base, def.Tools)
		}
	}
	available = make([]ToolInfo, 0, len(base.Names()))
	for _, t := range base.All() {
		available = append(available, ToolInfo{Name: t.Name(), Description: t.Description()})
	}
	return available, ss.DisabledTools(), ss.Running(), nil
}

// persistDisabledTools writes the deny list through Options.SaveDisabledTools,
// serializing concurrent callers so no update is lost, and refreshes the value
// new sessions inherit.
func (m *Manager) persistDisabledTools(disabled []string) error {
	if m.opts.SaveDisabledTools == nil {
		return nil
	}
	m.cfgMu.Lock()
	defer m.cfgMu.Unlock()
	if err := m.opts.SaveDisabledTools(append([]string(nil), disabled...)); err != nil {
		return err
	}
	m.currentDisabled = append([]string(nil), disabled...)
	return nil
}

// SetProfile applies a plugin profile (or resets with "" / "reset") on an
// owned session: filtered registry + rebuilt prompt + effort override.
// The switch is atomic (single ServerSession lock hold) so a concurrent
// Prompt cannot observe a half-applied profile. Reset also restores the
// manager's default effort; an effort the current model does not support
// falls back to the provider default ("") like SetModel does.
func (m *Manager) SetProfile(connID, sessionID, profile string) error {
	ss, err := m.Get(connID, sessionID)
	if err != nil {
		return err
	}
	if profile == "" || profile == "reset" {
		base, _, d := m.baseRegistry(ss.Cwd(), ss.ID(), ss.Config)
		base = base.Without(ss.DisabledTools())
		if d != nil {
			d.SetProfile("")
		}
		effort, nerr := llm.NormalizeEffort(ss.Model(), m.opts.DefaultEffort)
		if nerr != nil {
			effort = ""
		}
		return ss.SetProfile(base, agent.BuildSystemPrompt(base, ss.Cwd(), ss.DisabledTools()...), effort, "", ss.DisabledTools())
	}
	base, bundle, d := m.baseRegistry(ss.Cwd(), ss.ID(), ss.Config)
	applied, err := plugin.Apply(bundle, base, agent.BuildSystemPrompt(base, ss.Cwd()), ss.Cwd(), profile, ss.DisabledTools()...)
	if err != nil {
		return err
	}
	if d != nil {
		d.SetProfile(profile)
	}
	effort := ss.Effort()
	if applied.Effort != "" {
		var nerr error
		effort, nerr = llm.NormalizeEffort(ss.Model(), applied.Effort)
		if nerr != nil {
			effort = ""
		}
	}
	return ss.SetProfile(applied.Registry, applied.SystemPrompt, effort, profile, ss.DisabledTools())
}

// Get returns the live session with the given id if connID may act on it.
func (m *Manager) Get(connID, sessionID string) (*ServerSession, error) {
	m.mu.Lock()
	ss, ok := m.sessions[sessionID]
	m.mu.Unlock()
	if !ok {
		return nil, ErrNotFound
	}
	if err := ss.claim(connID); err != nil {
		return nil, err
	}
	return ss, nil
}

// SetModel resolves and applies a model switch on an owned session.
func (m *Manager) SetModel(connID, sessionID, providerName, modelID string) error {
	ss, err := m.Get(connID, sessionID)
	if err != nil {
		return err
	}
	provider, model, err := m.opts.Resolve(providerName, modelID)
	if err != nil {
		return err
	}
	return ss.SetModel(provider, model)
}

// Rename persists a title for an owned session.
func (m *Manager) Rename(connID, sessionID, title string) error {
	ss, err := m.Get(connID, sessionID)
	if err != nil {
		return err
	}
	return ss.SetTitle(title)
}

// Close removes the session from the manager and closes its file. The JSONL
// file remains on disk and can be resumed later.
func (m *Manager) Close(connID, sessionID string) error {
	ss, err := m.Get(connID, sessionID)
	if err != nil {
		return err
	}
	m.mu.Lock()
	delete(m.sessions, sessionID)
	m.mu.Unlock()
	ss.close()
	return nil
}

// List returns metadata for all persisted sessions, newest first.
func (m *Manager) List() ([]session.Info, error) { return session.List() }

// ReleaseOwner is called when a transport connection closes: every session
// owned by connID has its active run aborted and its ownership cleared, but
// stays registered so the client can Resume after reconnecting.
func (m *Manager) ReleaseOwner(connID string) {
	m.mu.Lock()
	owned := make([]*ServerSession, 0, len(m.sessions))
	for _, ss := range m.sessions {
		owned = append(owned, ss)
	}
	m.mu.Unlock()
	for _, ss := range owned {
		ss.release(connID)
	}
}

// Shutdown aborts all runs and closes every session file. Call after
// canceling the manager context.
func (m *Manager) Shutdown() {
	m.mu.Lock()
	all := make([]*ServerSession, 0, len(m.sessions))
	for _, ss := range m.sessions {
		all = append(all, ss)
	}
	m.sessions = map[string]*ServerSession{}
	m.mu.Unlock()
	for _, ss := range all {
		ss.close()
	}
}
