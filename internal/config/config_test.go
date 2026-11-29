package config

import (
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/AlvinPlayz23/myagent/internal/auth"
	"github.com/AlvinPlayz23/myagent/internal/llm"
)

func useTempDir(t *testing.T) {
	t.Helper()
	t.Setenv("MYAGENT_DIR", t.TempDir())
	t.Setenv(EnvAPIKey, "")
	t.Setenv(EnvBaseURL, "")
	t.Setenv(EnvModel, "")
}

func configPath(t *testing.T) string {
	t.Helper()
	p, err := Path()
	if err != nil {
		t.Fatalf("Path: %v", err)
	}
	return p
}

func writeFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatalf("MkdirAll: %v", err)
	}
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatalf("WriteFile: %v", err)
	}
}

func testConfig() *Config {
	return &Config{
		Providers: map[string]ProviderConfig{
			"openai": {Type: DefaultProviderType, APIKey: "sk-openai", BaseURL: DefaultBaseURL},
			"local":  {Type: DefaultProviderType, APIKey: "local-key", BaseURL: "http://localhost:11434/v1"},
		},
		DefaultModel:  "openai/gpt-4o",
		WelcomeStyle:  "orb",
		ConfigVersion: CurrentConfigVersion,
	}
}

func TestNeedsSetup(t *testing.T) {
	useTempDir(t)
	needs, err := NeedsSetup()
	if err != nil || !needs {
		t.Fatalf("NeedsSetup missing = %v, %v; want true, nil", needs, err)
	}
	writeFile(t, configPath(t), "  \n")
	needs, err = NeedsSetup()
	if err != nil || !needs {
		t.Fatalf("NeedsSetup blank = %v, %v; want true, nil", needs, err)
	}
	writeFile(t, configPath(t), `{"providers":{}}`)
	needs, err = NeedsSetup()
	if err != nil || needs {
		t.Fatalf("NeedsSetup non-empty = %v, %v; want false, nil", needs, err)
	}
}

func TestSaveLoadRoundTrip(t *testing.T) {
	useTempDir(t)
	want := testConfig()
	want.DisabledTools = []string{"bash", "write"}
	if err := Save(want); err != nil {
		t.Fatalf("Save: %v", err)
	}
	info, err := os.Stat(configPath(t))
	if err != nil {
		t.Fatalf("Stat: %v", err)
	}
	if runtime.GOOS != "windows" && info.Mode().Perm() != 0o600 {
		t.Fatalf("permissions = %o, want 600", info.Mode().Perm())
	}
	data, err := os.ReadFile(configPath(t))
	if err != nil {
		t.Fatalf("ReadFile: %v", err)
	}
	var got Config
	if err := json.Unmarshal(data, &got); err != nil {
		t.Fatalf("Unmarshal: %v", err)
	}
	if got.DefaultModel != want.DefaultModel || got.WelcomeStyle != want.WelcomeStyle || len(got.Providers) != 2 || got.Providers["local"].BaseURL != "http://localhost:11434/v1" {
		t.Fatalf("round-trip mismatch: %+v", got)
	}
	if len(got.DisabledTools) != 2 || got.DisabledTools[0] != "bash" || got.DisabledTools[1] != "write" {
		t.Fatalf("DisabledTools round-trip = %v, want [bash write]", got.DisabledTools)
	}
	if !strings.HasSuffix(string(data), "\n") {
		t.Fatal("saved file should end with newline")
	}
}

func TestWebSearchConfigRoundTrip(t *testing.T) {
	useTempDir(t)
	cfg := testConfig()
	if err := Save(cfg); err != nil {
		t.Fatalf("Save: %v", err)
	}
	got, err := Load()
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if got.WebSearch != nil {
		t.Fatalf("absent websearch = %+v, want nil", got.WebSearch)
	}

	cfg.WebSearch = &WebSearchConfig{Provider: "tavily", APIKey: "tvly-test"}
	if err := Save(cfg); err != nil {
		t.Fatalf("Save: %v", err)
	}
	got, err = Load()
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if got.WebSearch == nil || got.WebSearch.Provider != "tavily" || got.WebSearch.APIKey != "tvly-test" {
		t.Fatalf("websearch round-trip = %+v", got.WebSearch)
	}
}

func TestWebSearchConfigDisableValues(t *testing.T) {
	useTempDir(t)
	cases := []struct {
		name    string
		value   string
		enabled bool
	}{
		{name: "false", value: "false", enabled: false},
		{name: "null", value: "null", enabled: false},
		{name: "empty object", value: "{}", enabled: true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			writeFile(t, configPath(t), `{"websearch":`+tc.value+`}`)
			cfg, err := Load()
			if err != nil {
				t.Fatalf("Load: %v", err)
			}
			if got := cfg.WebSearch != nil; got != tc.enabled {
				t.Fatalf("WebSearch = %+v, enabled = %v; want enabled %v", cfg.WebSearch, got, tc.enabled)
			}
		})
	}
}

func TestLoadMigratesOldConfig(t *testing.T) {
	useTempDir(t)
	path := configPath(t)
	writeFile(t, path, `{"providers":{},"default_model":"openai/x"}`)

	cfg, err := Load()
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if cfg.ConfigVersion != CurrentConfigVersion {
		t.Fatalf("ConfigVersion = %d, want %d", cfg.ConfigVersion, CurrentConfigVersion)
	}
	if cfg.WebSearch == nil {
		t.Fatal("migration should add an enabled websearch block")
	}

	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("ReadFile: %v", err)
	}
	var raw map[string]json.RawMessage
	if err := json.Unmarshal(data, &raw); err != nil {
		t.Fatalf("Unmarshal saved config: %v", err)
	}
	if got := string(raw["websearch"]); got != "{}" {
		t.Fatalf("saved websearch = %s, want {}", got)
	}
	if got := string(raw["config_version"]); got != "1" {
		t.Fatalf("saved config_version = %s, want 1", got)
	}
}

func TestLoadMigrationRespectsExplicitDisable(t *testing.T) {
	useTempDir(t)
	path := configPath(t)
	writeFile(t, path, `{"websearch":false}`)

	cfg, err := Load()
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if cfg.WebSearch != nil {
		t.Fatalf("explicit false was overridden: %+v", cfg.WebSearch)
	}
	if cfg.ConfigVersion != CurrentConfigVersion {
		t.Fatalf("ConfigVersion = %d, want %d", cfg.ConfigVersion, CurrentConfigVersion)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("ReadFile: %v", err)
	}
	var raw map[string]json.RawMessage
	if err := json.Unmarshal(data, &raw); err != nil {
		t.Fatalf("Unmarshal saved config: %v", err)
	}
	if got := string(raw["websearch"]); got != "false" {
		t.Fatalf("saved websearch = %s, want false", got)
	}
}

func TestLoadCurrentConfigNotRewritten(t *testing.T) {
	useTempDir(t)
	path := configPath(t)
	const body = `{"config_version":1,"websearch":false}`
	writeFile(t, path, body)

	cfg, err := Load()
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if cfg.ConfigVersion != CurrentConfigVersion || cfg.WebSearch != nil {
		t.Fatalf("loaded = %+v", cfg)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("ReadFile: %v", err)
	}
	if string(data) != body {
		t.Fatalf("current config was rewritten:\n%s", data)
	}
}

func TestLoadRejectsInvalidConfigVersion(t *testing.T) {
	useTempDir(t)
	writeFile(t, configPath(t), `{"config_version":"one"}`)
	if _, err := Load(); err == nil || !strings.Contains(err.Error(), "config_version") {
		t.Fatalf("Load error = %v, want config_version error", err)
	}
}

func TestResolveDefaultAndOverrides(t *testing.T) {
	useTempDir(t)
	cfg := testConfig()
	provider, model, err := cfg.Resolve("", "", "")
	if err != nil {
		t.Fatalf("Resolve: %v", err)
	}
	if provider == nil || model.ID != "gpt-4o" || model.Provider != "openai" || model.BaseURL != DefaultBaseURL {
		t.Fatalf("default resolution = %#v", model)
	}
	_, model, err = cfg.Resolve("local", "qwen3", "http://127.0.0.1:8080/v1")
	if err != nil {
		t.Fatalf("Resolve override: %v", err)
	}
	if model.ID != "qwen3" || model.Provider != "local" || model.BaseURL != "http://127.0.0.1:8080/v1" {
		t.Fatalf("override resolution = %#v", model)
	}
}

func TestResolveAppliesEnvironmentToDefaultProvider(t *testing.T) {
	useTempDir(t)
	t.Setenv(EnvAPIKey, "sk-env")
	t.Setenv(EnvBaseURL, "https://env.example/v1")
	t.Setenv(EnvModel, "gpt-env")
	_, model, err := testConfig().Resolve("", "", "")
	if err != nil {
		t.Fatalf("Resolve: %v", err)
	}
	if model.ID != "gpt-env" || model.BaseURL != "https://env.example/v1" {
		t.Fatalf("environment resolution = %#v", model)
	}
}

func TestResolveAllowsSlashInModelID(t *testing.T) {
	useTempDir(t)
	cfg := &Config{Providers: map[string]ProviderConfig{
		"local": {Type: DefaultProviderType, BaseURL: "http://localhost:11434/v1"},
	}, DefaultModel: "local/meta-llama/Llama-3.1-8B-Instruct"}
	_, model, err := cfg.Resolve("", "", "")
	if err != nil {
		t.Fatalf("Resolve: %v", err)
	}
	if got, want := model.ID, "meta-llama/Llama-3.1-8B-Instruct"; got != want {
		t.Fatalf("model ID = %q, want %q", got, want)
	}
}

func TestResolveReasoningDialect(t *testing.T) {
	useTempDir(t)
	cfg := &Config{
		Providers: map[string]ProviderConfig{
			"gateway": {Type: DefaultProviderType, APIKey: "key", BaseURL: "https://gateway.example/v1", ReasoningDialect: "openrouter"},
		},
		DefaultModel: "gateway/model",
	}
	_, model, err := cfg.Resolve("", "", "")
	if err != nil {
		t.Fatal(err)
	}
	if model.ReasoningDialect != llm.ReasoningDialectOpenRouter {
		t.Fatalf("ReasoningDialect = %q, want openrouter", model.ReasoningDialect)
	}
	cfg.Providers["gateway"] = ProviderConfig{Type: DefaultProviderType, APIKey: "key", BaseURL: "https://gateway.example/v1", ReasoningDialect: "all"}
	if _, _, err := cfg.Resolve("", "", ""); err == nil || !strings.Contains(err.Error(), "invalid reasoning dialect") {
		t.Fatalf("invalid dialect error = %v", err)
	}
}

func TestResolveTransport(t *testing.T) {
	useTempDir(t)
	cfg := &Config{
		Providers: map[string]ProviderConfig{
			"gateway": {Type: DefaultProviderType, APIKey: "key", BaseURL: "https://gateway.example/v1", Transport: "responses"},
		},
		DefaultModel: "gateway/model",
	}
	_, model, err := cfg.Resolve("", "", "")
	if err != nil {
		t.Fatal(err)
	}
	if model.Transport != llm.TransportResponses {
		t.Fatalf("Transport = %q, want responses", model.Transport)
	}
	// Empty transport resolves to auto.
	cfg.Providers["gateway"] = ProviderConfig{Type: DefaultProviderType, APIKey: "key", BaseURL: "https://gateway.example/v1"}
	_, model, err = cfg.Resolve("", "", "")
	if err != nil {
		t.Fatal(err)
	}
	if model.Transport != llm.TransportAuto {
		t.Fatalf("Transport = %q, want auto", model.Transport)
	}
	cfg.Providers["gateway"] = ProviderConfig{Type: DefaultProviderType, APIKey: "key", BaseURL: "https://gateway.example/v1", Transport: "carrier-pigeon"}
	if _, _, err := cfg.Resolve("", "", ""); err == nil || !strings.Contains(err.Error(), "invalid transport") {
		t.Fatalf("invalid transport error = %v", err)
	}
}

func TestResolveRejectsInvalidConfiguration(t *testing.T) {
	useTempDir(t)
	for _, cfg := range []*Config{
		{DefaultModel: "gpt-4o"},
		{Providers: map[string]ProviderConfig{}, DefaultModel: "missing/model"},
		{Providers: map[string]ProviderConfig{"p": {Type: "anthropic", APIKey: "x", BaseURL: "https://x"}}, DefaultModel: "p/model"},
		{Providers: map[string]ProviderConfig{"p": {Type: DefaultProviderType, APIKey: "x"}}, DefaultModel: "p/model"},
	} {
		if _, _, err := cfg.Resolve("", "", ""); err == nil {
			t.Fatalf("Resolve(%+v) succeeded; want error", cfg)
		}
	}
}

func TestResolveWithBuiltinAuth(t *testing.T) {
	useTempDir(t)
	store := &auth.Store{Providers: map[string]auth.Credentials{"openrouter": {APIKey: "key", BaseURL: "https://openrouter.ai/api/v1"}}}
	cfg := &Config{Providers: map[string]ProviderConfig{}, DefaultModel: "openrouter/openai/gpt-4.1"}
	provider, model, err := cfg.ResolveWithAuth(store, "", "", "")
	if err != nil {
		t.Fatal(err)
	}
	if provider == nil || model.Provider != "openrouter" || model.ID != "openai/gpt-4.1" {
		t.Fatalf("resolved model = %#v", model)
	}
}

func TestResolveUsesSelectedProvidersPreferredModel(t *testing.T) {
	useTempDir(t)
	cfg := &Config{
		DefaultModel: "openai/gpt-default",
		Providers: map[string]ProviderConfig{
			"openai": {Type: DefaultProviderType, APIKey: "key", BaseURL: DefaultBaseURL},
			"local":  {Type: DefaultProviderType, BaseURL: "http://localhost:8000/v1", Model: "local-model"},
		},
	}
	_, model, err := cfg.Resolve("local", "", "")
	if err != nil {
		t.Fatal(err)
	}
	if model.ID != "local-model" {
		t.Fatalf("model = %q, want local-model", model.ID)
	}
}

func TestThemeRoundTripAndBackwardCompatibility(t *testing.T) {
	useTempDir(t)
	writeFile(t, configPath(t), `{"default_model":"local/old","providers":{}}`)
	old, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if old.Theme != "" {
		t.Fatalf("old config theme = %q", old.Theme)
	}
	old.Theme = "tokyo-mocha"
	if err := Save(old); err != nil {
		t.Fatal(err)
	}
	got, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if got.Theme != "tokyo-mocha" || got.DefaultModel != "local/old" {
		t.Fatalf("theme roundtrip = %+v", got)
	}
}
