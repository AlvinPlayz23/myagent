// Package config loads myagent configuration from JSON with environment
// overrides. Configuration lives at ~/.myagent/config.json.
package config

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/AlvinPlayz23/myagent/internal/auth"
	"github.com/AlvinPlayz23/myagent/internal/filelock"
	"github.com/AlvinPlayz23/myagent/internal/llm"
)

// Env var names. OPENAI_* are temporary overrides for a selected provider;
// MYAGENT_MODEL overrides its model ID.
const (
	EnvAPIKey  = "OPENAI_API_KEY"
	EnvBaseURL = "OPENAI_BASE_URL"
	EnvModel   = "MYAGENT_MODEL"
)

// ProviderPreset supplies the routing details for built-in compatible
// providers. A configured baseUrl always wins, so custom endpoints remain
// possible without adding a preset.
type ProviderPreset struct {
	Name    string
	BaseURL string
}

var providerPresets = map[string]ProviderPreset{
	"openai":     {Name: "OpenAI", BaseURL: DefaultBaseURL},
	"openrouter": {Name: "OpenRouter", BaseURL: "https://openrouter.ai/api/v1"},
	"aihubmix":   {Name: "AIHubMix", BaseURL: "https://aihubmix.com/v1"},
	"zenmux":     {Name: "ZenMux", BaseURL: "https://zenmux.ai/api/v1"},
	"ollama":     {Name: "Ollama", BaseURL: "http://localhost:11434/v1"},
	"lmstudio":   {Name: "LM Studio", BaseURL: "http://localhost:1234/v1"},
	"vllm":       {Name: "vLLM", BaseURL: "http://localhost:8000/v1"},
}

// Preset returns the built-in routing details for name, if it has any.
func Preset(name string) (ProviderPreset, bool) {
	preset, ok := providerPresets[name]
	return preset, ok
}

const (
	DefaultProviderName = "openai"
	DefaultProviderType = "openai-compatible"
	DefaultBaseURL      = "https://api.openai.com/v1"
	DefaultModel        = "gpt-5.6-luna"
)

// ProviderConfig describes one named endpoint. Only openai-compatible is
// currently supported; it covers OpenAI, Ollama, LM Studio, vLLM, and similar
// chat-completions endpoints.
type ProviderConfig struct {
	Type             string `json:"type"`
	APIKey           string `json:"apiKey,omitempty"`
	BaseURL          string `json:"baseUrl"`
	Model            string `json:"model,omitempty"`
	ReasoningDialect string `json:"reasoningDialect,omitempty"`
	Transport        string `json:"transport,omitempty"`
}

// Config is the persisted configuration. DefaultModel must use
// "provider-name/model-id" so model selection remains unambiguous.
// DefaultEffort persists the /effort selection across restarts; empty means
// use the provider default.
type Config struct {
	Providers     map[string]ProviderConfig `json:"providers"`
	DefaultModel  string                    `json:"default_model"`
	DefaultEffort string                    `json:"default_effort,omitempty"`
	// ConfigVersion is the config schema version. It is written by this build
	// and lets Load migrate configs created by older builds.
	ConfigVersion int          `json:"config_version"`
	Retry         *RetryConfig `json:"retry,omitempty"`
	WelcomeStyle  string       `json:"welcomeStyle,omitempty"`
	// ComposerPlace is where the composer sits on the empty-session screen:
	// "center" rides with the startup art, "bottom" pins it above the status
	// line. Empty/unknown means centered.
	ComposerPlace string `json:"composerPlace,omitempty"`
	PromptStyle   string `json:"promptStyle,omitempty"`
	Theme         string `json:"theme,omitempty"`
	// ToolDisplay selects how consecutive tool calls appear in the transcript.
	// Empty (or any unknown value) means grouped; "separate" shows every call.
	ToolDisplay string `json:"toolDisplay,omitempty"`
	// Animations gates the pending-tool spinner. Nil means enabled; an explicit
	// false keeps it off (and is written back instead of dropped).
	Animations *bool `json:"animations,omitempty"`
	// UserAlign selects right-aligned chat bubbles ("right") or the classic
	// full-width left card ("left"). Empty/unknown means right.
	UserAlign string `json:"userAlign,omitempty"`
	// LoaderStyle selects the busy animation on the TUI activity line:
	// "spinner" (default), "shimmer" or "wave".
	LoaderStyle string `json:"loaderStyle,omitempty"`
	// DisabledTools lists tool names hidden from the model. Unknown names are
	// ignored; new tools default to enabled, so this stays a deny list.
	DisabledTools []string `json:"disabledTools,omitempty"`
	// WebSearch enables the optional web search tool. A nil value or JSON false
	// keeps the tool disabled; an empty object enables keyless Tavily.
	WebSearch *WebSearchConfig `json:"websearch,omitempty"`
	// webSearchExplicitlyDisabled records an explicit false/null so Save writes
	// the key back instead of dropping it as an omitted pointer.
	webSearchExplicitlyDisabled bool
}

// UnmarshalJSON accepts both the object form and the boolean shorthand
// "websearch": false. False or null disables the optional tool; an empty object
// (or true) enables it with keyless Tavily.
func (c *Config) UnmarshalJSON(data []byte) error {
	type configAlias Config
	aux := &struct {
		*configAlias
		WebSearch json.RawMessage `json:"websearch"`
	}{configAlias: (*configAlias)(c)}
	if err := json.Unmarshal(data, aux); err != nil {
		return err
	}

	c.webSearchExplicitlyDisabled = false
	if len(aux.WebSearch) > 0 {
		switch strings.TrimSpace(string(aux.WebSearch)) {
		case "false", "null":
			c.webSearchExplicitlyDisabled = true
		}
	}
	c.WebSearch = nil
	if len(aux.WebSearch) == 0 {
		return nil
	}
	var enabled bool
	if err := json.Unmarshal(aux.WebSearch, &enabled); err == nil {
		if enabled {
			c.WebSearch = &WebSearchConfig{}
		}
		return nil
	}
	var webSearch *WebSearchConfig
	if err := json.Unmarshal(aux.WebSearch, &webSearch); err != nil {
		return fmt.Errorf("websearch: %w", err)
	}
	c.WebSearch = webSearch
	return nil
}

// MarshalJSON preserves an explicit "websearch": false/null instead of
// dropping the key when the tool is disabled.
func (c Config) MarshalJSON() ([]byte, error) {
	type configAlias Config
	aux := struct {
		configAlias
		WebSearch json.RawMessage `json:"websearch,omitempty"`
	}{configAlias: configAlias(c)}
	if c.webSearchExplicitlyDisabled {
		aux.WebSearch = json.RawMessage(`false`)
	} else if c.WebSearch != nil {
		value, err := json.Marshal(c.WebSearch)
		if err != nil {
			return nil, err
		}
		aux.WebSearch = value
	}
	return json.Marshal(aux)
}

// AnimationsEnabled reports whether TUI motion is on. Unset means on, so
// existing configs keep their current behavior.
func (c *Config) AnimationsEnabled() bool {
	return c == nil || c.Animations == nil || *c.Animations
}

// WebSearchConfig configures the optional web search tool. Provider defaults
// to "tavily"; APIKey falls back to TAVILY_API_KEY. With neither an API key
// nor the environment variable, Tavily's keyless mode is used.
type WebSearchConfig struct {
	Provider string `json:"provider,omitempty"`
	APIKey   string `json:"apiKey,omitempty"`
}

// RetryConfig tunes automatic retries of transient provider failures. Omitted
// or zero fields fall back to DefaultRetry values. Retries are disabled by
// setting MaxAttempts to 1.
type RetryConfig struct {
	MaxAttempts int `json:"maxAttempts,omitempty"`
	BaseDelayMs int `json:"baseDelayMs,omitempty"`
	MaxDelayMs  int `json:"maxDelayMs,omitempty"`
}

// retryPolicy builds the llm.RetryPolicy for this config, applying defaults for
// any unset field. A negative MaxAttempts is treated as unset.
func (c *Config) retryPolicy() llm.RetryPolicy {
	def := llm.DefaultRetryPolicy()
	p := def
	if c != nil && c.Retry != nil {
		if c.Retry.MaxAttempts > 0 {
			p.MaxAttempts = c.Retry.MaxAttempts
		}
		if c.Retry.BaseDelayMs > 0 {
			p.BaseDelay = time.Duration(c.Retry.BaseDelayMs) * time.Millisecond
		}
		if c.Retry.MaxDelayMs > 0 {
			p.MaxDelay = time.Duration(c.Retry.MaxDelayMs) * time.Millisecond
		}
	}
	return p
}

// Dir returns the myagent config/data directory (~/.myagent), honoring
// MYAGENT_DIR if set.
func Dir() (string, error) {
	if d := os.Getenv("MYAGENT_DIR"); d != "" {
		return d, nil
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(home, ".myagent"), nil
}

// Path returns the path to config.json within Dir().
func Path() (string, error) {
	dir, err := Dir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "config.json"), nil
}

// Load reads config.json, applying and persisting any pending schema migrations.
// A missing file is not an error; first-run setup determines whether a usable
// configuration must be created.
func Load() (*Config, error) {
	return load(true)
}

// load reads config.json. persistMigration is false for Update, where a failed
// callback must leave the file untouched; a successful Update saves the
// migrated config along with its own mutation.
func load(persistMigration bool) (*Config, error) {
	cfg := &Config{}
	path, err := Path()
	if err != nil {
		return nil, err
	}
	data, err := os.ReadFile(path)
	switch {
	case err == nil:
		migrated, changed, err := migrateConfig(data)
		if err != nil {
			return nil, err
		}
		if err := json.Unmarshal(migrated, cfg); err != nil {
			return nil, err
		}
		if changed && persistMigration {
			// Persist the migrated shape so the migration runs only once.
			if err := Save(cfg); err != nil {
				return nil, err
			}
		}
	case errors.Is(err, fs.ErrNotExist):
		// no file
	default:
		return nil, err
	}
	return cfg, nil
}

// Update reloads config.json and applies only the caller's mutation before
// saving it. Unlike Save, it preserves unrelated changes made since a caller
// loaded its own snapshot. A callback error leaves the file unchanged.
// The complete operation holds a cross-process lock; callbacks must not call
// Update recursively. Lock acquisition is bounded by filelock.DefaultTimeout.
func Update(fn func(*Config) error) (err error) {
	if fn == nil {
		return errors.New("config: update callback is nil")
	}
	path, err := Path()
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	lock, err := filelock.Acquire(path)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, lock.Close()) }()
	cfg, err := load(false)
	if err != nil {
		return err
	}
	if err := fn(cfg); err != nil {
		return err
	}
	return Save(cfg)
}

// Resolve selects a configured provider and model. providerName, modelID, and
// baseURL override the corresponding configured values when non-empty.
func (c *Config) Resolve(providerName, modelID, baseURL string) (llm.Provider, llm.Model, error) {
	return c.ResolveWithAuth(nil, providerName, modelID, baseURL)
}

// ResolveWithAuth resolves custom providers from config.json and built-in
// providers from the separate auth store.
func (c *Config) ResolveWithAuth(authStore *auth.Store, providerName, modelID, baseURL string) (llm.Provider, llm.Model, error) {
	if c == nil {
		return nil, llm.Model{}, errors.New("config is nil")
	}
	defaultProvider, defaultModel, err := splitModelRef(c.DefaultModel)
	if err != nil {
		return nil, llm.Model{}, fmt.Errorf("default_model: %w", err)
	}
	if providerName == "" {
		providerName = defaultProvider
	}
	if modelID == "" {
		modelID = defaultModel
		if providerName != defaultProvider {
			if selected, exists := c.Providers[providerName]; exists && selected.Model != "" {
				modelID = selected.Model
			}
		}
		if v := os.Getenv(EnvModel); v != "" {
			modelID = v
		}
	}

	providerCfg, ok := c.Providers[providerName]
	if !ok && authStore != nil {
		if credentials, configured := authStore.Get(providerName); configured {
			providerCfg = ProviderConfig{Type: DefaultProviderType, APIKey: credentials.APIKey, BaseURL: credentials.BaseURL}
			ok = true
		}
	}
	if !ok {
		return nil, llm.Model{}, fmt.Errorf("provider %q is not configured", providerName)
	}
	if providerCfg.Type != DefaultProviderType {
		return nil, llm.Model{}, fmt.Errorf("provider %q has unsupported type %q", providerName, providerCfg.Type)
	}
	if baseURL != "" {
		providerCfg.BaseURL = baseURL
	} else if v := os.Getenv(EnvBaseURL); v != "" && providerName == defaultProvider {
		providerCfg.BaseURL = v
	}
	if providerCfg.BaseURL == "" && providerName != DefaultProviderName {
		if preset, ok := Preset(providerName); ok {
			providerCfg.BaseURL = preset.BaseURL
		}
	}
	if providerCfg.BaseURL == "" {
		return nil, llm.Model{}, fmt.Errorf("provider %q has no baseUrl", providerName)
	}
	if v := os.Getenv(EnvAPIKey); v != "" && providerName == defaultProvider {
		providerCfg.APIKey = v
	}
	base := llm.NewOpenAIProvider(providerCfg.APIKey)
	reasoningDialect, err := llm.ParseReasoningDialect(providerCfg.ReasoningDialect)
	if err != nil {
		return nil, llm.Model{}, fmt.Errorf("provider %q: %w", providerName, err)
	}
	transport, err := llm.ParseTransport(providerCfg.Transport)
	if err != nil {
		return nil, llm.Model{}, fmt.Errorf("provider %q: %w", providerName, err)
	}
	return llm.NewRetryProvider(base, c.retryPolicy()), llm.Model{
		ID:               modelID,
		Provider:         providerName,
		BaseURL:          providerCfg.BaseURL,
		ReasoningDialect: reasoningDialect,
		Transport:        transport,
	}, nil
}

func splitModelRef(ref string) (string, string, error) {
	provider, model, found := strings.Cut(strings.TrimSpace(ref), "/")
	if !found || provider == "" || model == "" {
		return "", "", fmt.Errorf("must be provider/model-id")
	}
	return provider, model, nil
}

// Exists reports whether a config.json file is present at Path() and is
// non-empty (i.e. contains at least one non-whitespace byte).
func Exists() (bool, error) {
	path, err := Path()
	if err != nil {
		return false, err
	}
	data, err := os.ReadFile(path)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return false, nil
		}
		return false, err
	}
	return strings.TrimSpace(string(data)) != "", nil
}

// NeedsSetup reports whether the interactive setup wizard should run.
func NeedsSetup() (bool, error) {
	exists, err := Exists()
	if err != nil {
		return false, err
	}
	return !exists, nil
}

// Save writes cfg to config.json under Dir(), creating the directory if
// needed. The file is atomically replaced and stored with 0600 permissions.
// It replaces the entire snapshot; use Update for live setting changes.
func Save(cfg *Config) error {
	// A config constructed in code has no schema version; stamp the current one
	// so Load does not mistake it for a legacy file needing migration.
	if cfg != nil && cfg.ConfigVersion == 0 {
		cfg.ConfigVersion = CurrentConfigVersion
	}
	dir, err := Dir()
	if err != nil {
		return err
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	path, err := Path()
	if err != nil {
		return err
	}
	data, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return err
	}
	data = append(data, '\n')
	tmp, err := os.CreateTemp(dir, ".config-*.json.tmp")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	defer func() {
		_ = tmp.Close()
		_ = os.Remove(tmpName)
	}()
	if err := tmp.Chmod(0o600); err != nil {
		return err
	}
	if _, err := tmp.Write(data); err != nil {
		return err
	}
	if err := tmp.Sync(); err != nil {
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Rename(tmpName, path); err != nil {
		return err
	}
	return os.Chmod(path, 0o600)
}
