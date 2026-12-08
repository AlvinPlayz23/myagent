package tui

import (
	"context"
	"fmt"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/AlvinPlayz23/myagent/internal/agent"
	"github.com/AlvinPlayz23/myagent/internal/llm"
	"github.com/AlvinPlayz23/myagent/internal/plugin"
	"github.com/AlvinPlayz23/myagent/internal/tools"
	"github.com/AlvinPlayz23/myagent/internal/types"
)

// extractPluginArgs pulls (*plugin.Bundle, profileName) out of Run's variadic
// tail. main.go passes (bundle, profileFlag).
func extractPluginArgs(args []any) (*plugin.Bundle, string) {
	var b *plugin.Bundle
	var profile string
	for _, a := range args {
		switch v := a.(type) {
		case *plugin.Bundle:
			b = v
		case string:
			profile = v
		}
	}
	return b, profile
}

// refreshPluginCommands rebuilds the command picker items and help text from
// built-ins + plugin bundle commands (+ /profile when profiles exist,
// + /plan sugar when a profile literally named "plan" exists).
func (m *model) refreshPluginCommands() {
	items := append([]commandItem(nil), commandItems...)
	if m.pluginBundle != nil && !m.pluginBundle.Disabled {
		for _, c := range m.pluginBundle.Commands {
			kind := commandPluginPrompt
			usage := c.Name + " [<args>]"
			if strings.TrimSpace(c.Run) != "" {
				kind = commandPluginRun
			}
			items = append(items, commandItem{
				name:        c.Name,
				usage:       usage,
				description: c.Description,
				kind:        kind,
			})
		}
		if len(m.pluginBundle.Profiles) > 0 {
			items = append(items, commandItem{
				name:        "/profile",
				usage:       "/profile [name|reset]",
				description: "Toggle plugin profile (tool allowlist + instructions)",
				kind:        commandProfile,
				requiresArg: true,
			})
			if m.pluginBundle.Profile("plan") != nil {
				items = append(items, commandItem{
					name:        "/plan",
					usage:       "/plan [on|off]",
					description: "Toggle plan profile (sugar for /profile plan|reset)",
					kind:        commandProfile,
				})
			}
		}
	}
	m.picker.items = items
	m.pluginHelpExtra = buildPluginHelpExtra(items)
}

// dispatchPluginCommand handles plugin prompt/run commands and profile
// switching. Returns handled=true when the command was a plugin command.
func (m *model) dispatchPluginCommand(cmd slashCommand) (tea.Model, tea.Cmd, bool) {
	switch cmd.kind {
	case commandPluginPrompt:
		if m.pluginBundle == nil {
			return m, nil, true
		}
		def := m.pluginBundle.Command(cmd.name)
		if def == nil {
			m.statusMsg = "unknown command: " + cmd.name + " (try /help)"
			return m, nil, true
		}
		rendered, err := plugin.RenderCommand(def.Prompt, cmd.arg, m.cwd, false)
		if err != nil {
			m.statusMsg = "plugin " + def.Name + ": " + err.Error()
			return m, nil, true
		}
		mod, cmd2 := m.startRun(cmd.name+" "+cmd.arg, userMessage(rendered))
		return mod, cmd2, true
	case commandPluginRun:
		if m.pluginBundle == nil {
			return m, nil, true
		}
		def := m.pluginBundle.Command(cmd.name)
		if def == nil {
			m.statusMsg = "unknown command: " + cmd.name + " (try /help)"
			return m, nil, true
		}
		return m, m.runPluginRun(def, cmd.arg), true
	case commandProfile:
		if cmd.name == "/plan" {
			arg := strings.ToLower(strings.TrimSpace(cmd.arg))
			switch arg {
			case "":
				// Bare /plan is a toggle: entering it again leaves plan mode.
				// The toggle lives here, not in applyProfile, because applyProfile
				// is also used to re-apply the active profile after tool changes.
				name := "plan"
				if m.activeProfile == name {
					name = "reset"
				}
				if err := m.applyProfile(name); err != nil {
					m.statusMsg = err.Error()
				}
			case "on", "plan":
				if err := m.applyProfile("plan"); err != nil {
					m.statusMsg = err.Error()
				}
			case "off", "reset":
				if err := m.applyProfile("reset"); err != nil {
					m.statusMsg = err.Error()
				}
			default:
				m.statusMsg = "usage: /plan [on|off]"
			}
			return m, nil, true
		}
		arg := strings.TrimSpace(cmd.arg)
		if arg == "" {
			// Bare /profile: list available profiles.
			if m.pluginBundle == nil || len(m.pluginBundle.Profiles) == 0 {
				m.statusMsg = "no profiles available"
				return m, nil, true
			}
			names := m.pluginBundle.ProfileNames()
			cur := m.activeProfile
			if cur == "" {
				cur = "(none)"
			}
			m.transcript.addNotice("Profiles (active: " + cur + "):\n  " + strings.Join(names, "\n  "))
			m.refreshViewport()
			return m, nil, true
		}
		// Re-entering the active profile toggles it off, matching /plan.
		if arg == m.activeProfile {
			arg = "reset"
		}
		if err := m.applyProfile(arg); err != nil {
			m.statusMsg = err.Error()
		}
		return m, nil, true
	}
	return m, nil, false
}

// applyProfile activates (or resets with "" / "reset") a plugin profile.
// It filters the registry, rebuilds the system prompt, applies effort, and
// wraps bash with bashDeny. Refuses while a run is active.
//
// It is intentionally not a toggle: applyToolTogglesScoped re-applies the
// current profile after tool changes, so toggle semantics belong to the command
// dispatch in dispatchPluginCommand.
func (m *model) applyProfile(name string) error {
	if m.working {
		return fmt.Errorf("Cancel the current run before switching profiles.")
	}
	if name == "" || name == "reset" {
		base := m.baseRegistry.Without(m.disabledTools)
		m.runner.setTools(base, agent.BuildSystemPrompt(base, m.cwd, m.disabledTools...))
		m.runner.setEffort(m.baseEffort)
		m.activeProfile = ""
		if d := m.runner.hooks(); d != nil {
			d.SetProfile("")
		}
		m.statusMsg = "Profile reset."
		m.refreshViewport()
		return nil
	}
	if m.pluginBundle == nil {
		return fmt.Errorf("no profiles available")
	}
	applied, err := plugin.Apply(m.pluginBundle, m.baseRegistry, m.basePrompt, m.cwd, name, m.disabledTools...)
	if err != nil {
		return err
	}
	m.runner.setTools(applied.Registry, applied.SystemPrompt)
	if applied.Effort != "" {
		if eff, nerr := llm.NormalizeEffort(m.runner.cfg.Model, applied.Effort); nerr == nil {
			m.runner.setEffort(eff)
		} else {
			// Unsupported effort for this model: fall back to the provider
			// default, mirroring applyModel/SetModel. Never apply the raw
			// value past per-model validation.
			m.runner.setEffort("")
		}
	}
	m.activeProfile = name
	if d := m.runner.hooks(); d != nil {
		d.SetProfile(name)
	}
	m.statusMsg = "Profile: " + name
	m.refreshViewport()
	return nil
}

// pluginRunResultMsg carries the outcome of an async `run` command back to
// the Update loop so long-running shell commands never block the UI.
type pluginRunResultMsg struct {
	text  string
	isErr bool
}

// runPluginRun executes a `run` command template locally with timeout. The
// shell execution runs as a tea.Cmd so the TUI stays responsive (spinner,
// esc/abort of agent runs); the result renders as a transcript block when it
// completes. Template/deny failures are reported synchronously with a nil Cmd.
func (m *model) runPluginRun(def *plugin.CommandDef, rawArg string) tea.Cmd {
	rendered, err := plugin.RenderCommand(def.Run, rawArg, m.cwd, false)
	if err != nil {
		m.statusMsg = "plugin " + def.Name + ": " + err.Error()
		return nil
	}
	if deny := m.activeDeny(); deny != nil {
		if err := deny(rendered); err != nil {
			m.transcript.addErrorText("Error: " + err.Error())
			m.refreshViewport()
			return nil
		}
	}
	timeoutMs := def.TimeoutMs
	if timeoutMs <= 0 {
		timeoutMs = 30000
	}
	ctx, cancel := context.WithTimeout(m.ctx, time.Duration(timeoutMs)*time.Millisecond)
	cwd := m.cwd
	return func() tea.Msg {
		defer cancel()
		inner := &tools.BashTool{Cwd: cwd}
		res, err := inner.Execute(ctx, "", map[string]any{
			"command": rendered,
			"timeout": float64(timeoutMs) / 1000.0,
		})
		if err != nil {
			return pluginRunResultMsg{text: "Error: " + err.Error(), isErr: true}
		}
		text := ""
		if res != nil && len(res.Content) > 0 {
			for _, b := range res.Content {
				if b.Type == types.ContentText {
					text += b.Text
				}
			}
		}
		if strings.TrimSpace(text) == "" {
			text = "(no output)"
		}
		return pluginRunResultMsg{text: text}
	}
}

// flushHookWarnings surfaces runtime hook failures (timeouts, crashes, bad
// stdout) that the dispatcher recorded during the run. In the TUI stderr is
// the alternate screen, so the status line is the only safe place for them.
func (m *model) flushHookWarnings() {
	d := m.runner.hooks()
	if d == nil {
		return
	}
	warnings := d.Warnings()
	if len(warnings) <= m.hookWarnCount {
		return
	}
	m.hookWarnCount = len(warnings)
	m.statusMsg = "hook warning: " + warnings[len(warnings)-1]
}

// activeDeny returns the compiled deny check for the active profile, if any.
func (m *model) activeDeny() func(string) error {
	if m.activeProfile == "" || m.pluginBundle == nil {
		return nil
	}
	def := m.pluginBundle.Profile(m.activeProfile)
	if def == nil || len(def.BashDeny) == 0 {
		return nil
	}
	deny, err := plugin.CompileDeny(def.BashDeny)
	if err != nil {
		return nil
	}
	return deny
}

func buildPluginHelpExtra(items []commandItem) string {
	var b strings.Builder
	for _, item := range items {
		if item.kind != commandPluginPrompt && item.kind != commandPluginRun && item.kind != commandProfile {
			continue
		}
		fmt.Fprintf(&b, "  %-21s %s\n", item.usage, item.description)
	}
	return b.String()
}

// applyToolToggles publishes the /tools deny list globally: it rebuilds the
// effective registry (profile allowlist first, disabled filter last), persists
// the choice to config.json, and swaps the runner's registry + system prompt.
func (m *model) applyToolToggles(pending []string) {
	m.applyToolTogglesScoped(pending, scopeGlobal)
}

// applyToolTogglesScoped publishes a staged deny list to the chosen scope. The
// pending list is the full set the user toggled; it is written to that scope
// only, leaving the other scope's list untouched. The effective deny list is
// the union of both, so a tool disabled globally stays disabled even if this
// session's list omits it.
//
// Callers must refuse while a run is active. An empty list re-enables every
// tool in the chosen scope.
func (m *model) applyToolTogglesScoped(pending []string, scope toolScope) {
	if m.working {
		m.statusMsg = "Cancel the current run before changing tools."
		return
	}
	if scope == scopeExit {
		// Discard the staged list: write nothing and change nothing.
		m.statusMsg = "Tool changes discarded."
		return
	}
	previousGlobal := m.globalDisabledTools
	previousSession := m.sessionDisabledTools
	previousEffective := m.disabledTools

	if scope == scopeSession {
		if m.saveSessionTools == nil {
			m.statusMsg = "Session-scoped tools are unavailable."
			return
		}
		if err := m.saveSessionTools(pending); err != nil {
			m.statusMsg = "Could not save tools for this session: " + err.Error()
			return
		}
		m.sessionDisabledTools = append([]string(nil), pending...)
	} else {
		if m.saveDisabledTools != nil {
			if err := m.saveDisabledTools(pending); err != nil {
				m.statusMsg = "Could not save tools: " + err.Error()
				return
			}
		}
		m.globalDisabledTools = append([]string(nil), pending...)
	}

	// Union of both scopes: a tool disabled in either stays disabled.
	m.disabledTools = unionTools(m.globalDisabledTools, m.sessionDisabledTools)

	if m.activeProfile != "" {
		// Re-apply the profile so its instructions and effort survive the
		// change; applyProfile routes the disabled list through plugin.Apply.
		if err := m.applyProfile(m.activeProfile); err != nil {
			// Roll every scope back so memory matches what is still on disk.
			m.globalDisabledTools = previousGlobal
			m.sessionDisabledTools = previousSession
			m.disabledTools = previousEffective
			if scope == scopeSession && m.saveSessionTools != nil {
				_ = m.saveSessionTools(previousSession)
			} else if m.saveDisabledTools != nil {
				_ = m.saveDisabledTools(previousGlobal)
			}
			m.statusMsg = err.Error()
			return
		}
	} else {
		base := m.baseRegistry.Without(m.disabledTools)
		m.runner.setTools(base, agent.BuildSystemPrompt(base, m.cwd, m.disabledTools...))
	}
	switch {
	case len(m.disabledTools) == 0:
		m.statusMsg = "All tools enabled."
	case scope == scopeSession:
		m.statusMsg = fmt.Sprintf("Tools updated for this session: %d disabled.", len(m.disabledTools))
	default:
		m.statusMsg = fmt.Sprintf("Tools updated globally: %d disabled.", len(m.disabledTools))
	}
	m.refreshViewport()
}
