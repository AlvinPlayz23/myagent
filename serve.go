package main

import (
	"context"
	"flag"
	"fmt"
	"net"
	"os"
	"os/signal"
	"strings"
	"syscall"

	"github.com/AlvinPlayz23/myagent/internal/agent/compaction"
	"github.com/AlvinPlayz23/myagent/internal/auth"
	"github.com/AlvinPlayz23/myagent/internal/config"
	"github.com/AlvinPlayz23/myagent/internal/llm"
	modelcatalog "github.com/AlvinPlayz23/myagent/internal/models"
	"github.com/AlvinPlayz23/myagent/internal/plugin"
	"github.com/AlvinPlayz23/myagent/internal/server/core"
	"github.com/AlvinPlayz23/myagent/internal/server/ws"
	"github.com/AlvinPlayz23/myagent/internal/tools"
)

// serveVersion is reported to clients in the server.hello notification.
const serveVersion = "0.1.0"

// runServe implements the `myagent serve` subcommand: a WebSocket JSON-RPC
// server hosting multiple concurrent agent sessions for external clients
// (desktop apps, scripts).
func runServe(argv []string) error {
	fs := flag.NewFlagSet("myagent serve", flag.ContinueOnError)
	var (
		host           string
		port           int
		token          string
		providerFlag   string
		modelFlag      string
		baseURLFlag    string
		effortFlag     string
		profileFlag    string
		noPlugins      bool
		noProjectHooks bool
	)
	fs.StringVar(&host, "host", "127.0.0.1", "listen address")
	fs.IntVar(&port, "port", 8765, "listen port")
	fs.StringVar(&token, "token", "", "shared bearer token (auto-generated when empty)")
	fs.StringVar(&providerFlag, "provider", "", "default provider for new sessions")
	fs.StringVar(&modelFlag, "model", "", "default model id for new sessions")
	fs.StringVar(&baseURLFlag, "base-url", "", "provider base URL (overrides configured endpoint)")
	fs.StringVar(&effortFlag, "effort", "", "default reasoning effort: "+llm.EffortList())
	fs.StringVar(&profileFlag, "profile", "", "default plugin profile for new sessions")
	fs.BoolVar(&noPlugins, "no-plugins", false, "disable all plugins")
	fs.BoolVar(&noProjectHooks, "no-project-hooks", false, "ignore hooks declared in ./.myagent/plugins.json")
	if err := fs.Parse(argv); err != nil {
		return err
	}
	effort, err := llm.ParseEffort(effortFlag)
	if err != nil {
		return err
	}
	fromFlag := effort != ""

	// Serve mode is non-interactive: refuse to run without provider setup,
	// same policy as print mode.
	needsSetup, err := config.NeedsSetup()
	if err != nil {
		return err
	}
	if needsSetup {
		return fmt.Errorf("no provider configured: run `myagent` once to complete setup or create $MYAGENT_DIR/config.json")
	}
	cfg, err := config.Load()
	if err != nil {
		return err
	}
	// --effort wins; otherwise use the persisted myagent default from /effort.
	if !fromFlag && strings.TrimSpace(cfg.DefaultEffort) != "" {
		effort, err = llm.ParseEffort(cfg.DefaultEffort)
		if err != nil {
			return fmt.Errorf("default_effort: %w", err)
		}
	}
	dir, err := config.Dir()
	if err != nil {
		return err
	}
	authStore, err := auth.Load(dir)
	if err != nil {
		return fmt.Errorf("load auth store: %w", err)
	}
	// Validate the default resolution now so misconfiguration fails at
	// startup, not on the first session.create.
	if _, _, err := cfg.ResolveWithAuth(authStore, providerFlag, modelFlag, baseURLFlag); err != nil {
		return err
	}
	providerSettings := newProviderService(cfg, authStore, modelcatalog.New(dir))
	if err := providerSettings.catalog.Load(); err != nil {
		return fmt.Errorf("load models catalog: %w", err)
	}

	cwd, err := os.Getwd()
	if err != nil {
		return err
	}

	// Refuse to expose the agent beyond loopback without an explicit token:
	// the server executes tools with the local user's privileges.
	loopback := false
	if ip := net.ParseIP(host); ip != nil && ip.IsLoopback() {
		loopback = true
	} else if host == "localhost" {
		loopback = true
	}
	if !loopback && token == "" {
		return fmt.Errorf("binding to non-loopback %q requires an explicit --token", host)
	}
	if token == "" {
		token = ws.NewToken()
		fmt.Printf("token: %s\n", token)
	}

	bundle0 := plugin.LoadWithOptions(cwd, plugin.LoadOptions{NoPlugins: noPlugins, NoProjectHooks: noProjectHooks})
	projectHooks := 0
	for _, h := range bundle0.Hooks {
		if h.Scope == "project" {
			projectHooks++
		}
	}
	if projectHooks > 0 {
		fmt.Printf("plugin warning: %d project hook(s) from %s will run (use --no-project-hooks to skip)\n", projectHooks, plugin.ProjectPath(cwd))
	}
	if bundle0.Summary() != "Loaded plugins: none" {
		fmt.Println(bundle0.Summary())
	}
	for _, w := range bundle0.Warnings {
		fmt.Fprintln(os.Stderr, "plugin warning: "+w)
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	var webSearch tools.Tool
	if cfg.WebSearch != nil {
		built, err := tools.NewWebSearchTool(tools.WebSearchOptions{
			Provider: cfg.WebSearch.Provider,
			APIKey:   cfg.WebSearch.APIKey,
		})
		if err != nil {
			return err
		}
		webSearch = built
	}

	manager := core.NewManager(ctx, core.Options{
		Resolve: func(providerName, modelID string) (llm.Provider, llm.Model, error) {
			// Per-session overrides fall back to the serve-level flags, then
			// to the configured default_model.
			if providerName == "" {
				providerName = providerFlag
			}
			if modelID == "" {
				modelID = modelFlag
			}
			return providerSettings.Resolve(providerName, modelID, baseURLFlag)
		},
		DefaultCwd:           cwd,
		CompactionSettings:   compaction.DefaultSettings,
		DefaultEffort:        effort,
		NoPlugins:            noPlugins,
		NoProjectHooks:       noProjectHooks,
		DefaultProfile:       profileFlag,
		DefaultDisabledTools: cfg.DisabledTools,
		WebSearch:            webSearch,
		// Persist /tools choices to config.json so a deny list set from a
		// client survives a restart without overwriting other settings.
		SaveDisabledTools: func(disabled []string) error {
			return config.Update(func(current *config.Config) error {
				current.DisabledTools = append([]string(nil), disabled...)
				return nil
			})
		},
	})
	defer manager.Shutdown()

	addr := fmt.Sprintf("%s:%d", host, port)
	return ws.Serve(ctx, manager, ws.Options{
		Addr:      addr,
		Token:     token,
		Version:   serveVersion,
		Providers: providerSettings,
		OnListen: func(addr net.Addr) {
			fmt.Printf("connect: ws://%s/ws?token=%s\n", addr, token)
		},
	})
}
