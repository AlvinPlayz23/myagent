package tui

import (
	"fmt"
	"path/filepath"
	"strings"

	"github.com/AlvinPlayz23/myagent/internal/plugin"
	"github.com/AlvinPlayz23/myagent/internal/skills"
)

type commandKind int

const (
	commandHelp commandKind = iota
	commandClear
	commandNew
	commandCompact
	commandModel
	commandEffort
	commandProviders
	commandCustomize
	commandResume
	commandRename
	commandExport
	commandInit
	commandThinking
	commandPluginPrompt
	commandPluginRun
	commandProfile
	commandMouse
	commandPaste
	commandTools
	commandUsage
	commandSkills
	commandAgents
)

type slashCommand struct {
	kind commandKind
	arg  string
	name string
}

type commandItem struct {
	name        string
	label       string
	usage       string
	description string
	kind        commandKind
	requiresArg bool
	// hidden keeps an entry out of /help while still parsing and
	// appearing in the command picker suggestions.
	hidden bool
}

var commandItems = []commandItem{
	{name: "/help", label: "Help & shortcuts", usage: "/help", description: "Show available commands and keybindings", kind: commandHelp},
	{name: "/models", label: "Choose model", usage: "/models [provider/model-id]", description: "Choose a model and provider; live-discovered models included", kind: commandModel, requiresArg: true},
	{name: "/effort", label: "Reasoning effort", usage: "/effort [level]", description: "Choose reasoning effort (saved as myagent default)", kind: commandEffort, requiresArg: true},
	{name: "/providers", label: "Manage providers", usage: "/providers", description: "Add compatible provider API keys", kind: commandProviders},
	{name: "/customize", label: "Customize myagent", usage: "/customize", description: "Customize the startup style and composer", kind: commandCustomize},
	{name: "/compact", label: "Compact conversation", usage: "/compact", description: "Summarize older conversation context now", kind: commandCompact},
	{name: "/clear", label: "Clear transcript", usage: "/clear", description: "Clear the visible transcript", kind: commandClear},
	{name: "/new", label: "New conversation", usage: "/new", description: "Start a new persisted conversation", kind: commandNew},
	{name: "/resume", label: "Resume conversation", usage: "/resume [all]", description: "Resume a persisted session from this directory (all = every directory)", kind: commandResume},
	{name: "/rename", label: "Rename conversation", usage: "/rename <title>", description: "Rename the current session", kind: commandRename, requiresArg: true},
	{name: "/export", label: "Export conversation", usage: "/export", description: "Export this session as Markdown or HTML", kind: commandExport},
	{name: "/init", label: "Initialize workspace", usage: "/init", description: "Analyse this repo and write an AGENTS.md", kind: commandInit},
	{name: "/thinking", label: "Toggle reasoning", usage: "/thinking [on|off]", description: "Show or hide the model's thinking in the transcript", kind: commandThinking},
	{name: "/tools", label: "Manage tools", usage: "/tools", description: "Enable or disable tools for the model", kind: commandTools},
	{name: "/skills", label: "List skills", usage: "/skills", description: "List discovered skills and where they load from", kind: commandSkills},
	{name: "/agents", label: "Running agents", usage: "/agents", description: "View or abort running subagents", kind: commandAgents},
	{name: "/usage", label: "Toggle usage sidebar", usage: "/usage", description: "Show or hide the usage sidebar", kind: commandUsage},
	{name: "/mouse", label: "Toggle mouse capture", usage: "/mouse [on|off]", description: "Toggle mouse clicks and hover (off restores native selection)", kind: commandMouse},
	{name: "/paste", label: "Paste attachment", usage: "/paste", description: "Attach the clipboard image (works when ctrl+v is intercepted)", kind: commandPaste},
}

const commandPickerMaxVisible = 5

type commandPicker struct {
	items         []commandItem
	matched       []int
	sel           int
	prefix        string
	active        bool
	dismissedText string
	// pinned keeps the list open while the composer stays empty. ctrl+p uses
	// it so the palette does not need a typed "/" to stay visible.
	pinned bool
}

func newCommandPicker() commandPicker {
	return commandPicker{items: commandItems}
}

// openAll shows every command with an empty composer. It backs the ctrl+p
// shortcut; sync() remains the path for a typed "/" so the list keeps
// following the draft.
func (p *commandPicker) openAll() {
	p.dismissedText = ""
	p.prefix = "/"
	p.matched = p.matched[:0]
	for i, item := range p.items {
		if strings.HasPrefix(strings.ToLower(item.name), p.prefix) {
			p.matched = append(p.matched, i)
		}
	}
	p.sel = 0
	p.active = len(p.matched) > 0
	p.pinned = p.active
}

// sync updates the picker from the textarea value. It is active only while
// editing a command name; arguments and multiline input are left to textarea.
func (p *commandPicker) sync(text string) {
	trimmed := strings.TrimLeft(text, " \t")
	if p.pinned {
		// A ctrl+p palette keeps an empty composer open and accepts filter
		// text without a leading "/" ("mo" matches /models).
		switch {
		case strings.TrimSpace(text) == "":
			// Clearing the filter restores the full ctrl+p list instead of
			// leaving the previous matches (or an empty menu) on screen.
			p.openAll()
			return
		case text == p.dismissedText:
			p.close()
			return
		case strings.ContainsAny(trimmed, " \t\r\n"):
			p.dismissedText = ""
			p.close()
			return
		}
	} else {
		if text == p.dismissedText {
			p.close()
			return
		}
		if strings.ContainsAny(trimmed, " \t\r\n") || !strings.HasPrefix(trimmed, "/") {
			p.dismissedText = ""
			p.close()
			return
		}
	}
	p.dismissedText = ""

	p.prefix = strings.ToLower(trimmed)
	p.matched = p.matched[:0]
	needle := strings.TrimPrefix(p.prefix, "/")
	for i, item := range p.items {
		name := strings.TrimPrefix(strings.ToLower(item.name), "/")
		if strings.HasPrefix(name, needle) {
			p.matched = append(p.matched, i)
		}
	}
	if len(p.matched) == 0 {
		p.close()
		return
	}
	p.active = true
	if p.sel >= len(p.matched) {
		p.sel = len(p.matched) - 1
	}
}

func (p *commandPicker) close() {
	p.active = false
	p.matched = p.matched[:0]
	p.sel = 0
	p.prefix = ""
	p.pinned = false
}

func (p *commandPicker) dismiss(text string) {
	p.dismissedText = text
	p.close()
}

func (p *commandPicker) move(delta int) {
	if !p.active || len(p.matched) == 0 {
		return
	}
	p.sel = (p.sel + delta + len(p.matched)) % len(p.matched)
}

func (p *commandPicker) selected() (commandItem, bool) {
	if !p.active || p.sel < 0 || p.sel >= len(p.matched) {
		return commandItem{}, false
	}
	return p.items[p.matched[p.sel]], true
}

func (p *commandPicker) height() int {
	if !p.active {
		return 0
	}
	return min(commandPickerMaxVisible, len(p.matched))
}

func (p *commandPicker) visibleRange(count int) (int, int) {
	count = min(count, p.height())
	start := p.sel - count + 1
	if start < 0 {
		start = 0
	}
	if maxStart := len(p.matched) - count; start > maxStart {
		start = maxStart
	}
	return start, start + count
}

// parseSlashCommand parses commands handled by the interactive UI. Local
// commands never become conversation messages or reach the model.
func parseSlashCommand(text string) (slashCommand, error) {
	return parseSlashCommandWithPlugins(text, nil)
}

func parseSlashCommandWithPlugins(text string, bundle *plugin.Bundle) (slashCommand, error) {
	fields := strings.Fields(text)
	if len(fields) == 0 || !strings.HasPrefix(fields[0], "/") {
		return slashCommand{}, fmt.Errorf("not a slash command")
	}

	name := fields[0]
	arg := strings.TrimSpace(strings.TrimPrefix(text, name))
	for _, item := range commandItems {
		if item.name != name {
			continue
		}
		optionalArg := item.kind == commandModel || item.kind == commandEffort || item.kind == commandThinking || item.kind == commandMouse || item.kind == commandResume
		if (item.requiresArg && arg == "" && !optionalArg) || (!item.requiresArg && arg != "" && !optionalArg) {
			return slashCommand{}, fmt.Errorf("usage: %s", item.usage)
		}
		return slashCommand{kind: item.kind, arg: arg, name: name}, nil
	}
	if bundle != nil && !bundle.Disabled {
		if def := bundle.Command(name); def != nil {
			kind := commandPluginPrompt
			if strings.TrimSpace(def.Run) != "" {
				kind = commandPluginRun
			}
			return slashCommand{kind: kind, arg: arg, name: name}, nil
		}
		if name == "/profile" && len(bundle.Profiles) > 0 {
			return slashCommand{kind: commandProfile, arg: arg, name: name}, nil
		}
		if name == "/plan" && bundle.Profile("plan") != nil {
			return slashCommand{kind: commandProfile, arg: arg, name: name}, nil
		}
	}
	return slashCommand{}, fmt.Errorf("unknown command: %s (try /help)", name)
}

// initPrompt drives /init. It is sent to the model as a normal user turn, so
// the agent explores the repository with its own tools and writes the file
// itself rather than the TUI emitting a fixed template.
const initPrompt = `Analyse this repository and create an AGENTS.md file at its root.

AGENTS.md is read automatically at the start of every future run in this
directory, so it should capture what an agent cannot cheaply rediscover each
time. (A global file at ~/.myagent/AGENTS.md also applies to every run; keep his file focused on this repository.) Work in this order:

1. Explore before writing. Read the README, the build/package manifests, the
   CI configuration, and enough of the source tree to understand how the code
   is actually laid out. Prefer verifying a command over assuming it.
2. If an AGENTS.md already exists, treat it as the base: correct anything now
   wrong, fill in gaps, and preserve instructions that are still accurate. Do
   not silently discard existing guidance.
3. Also fold in any rules already written down for other agents — for example
   .cursorrules, .cursor/rules/, .github/copilot-instructions.md, or CLAUDE.md.

Cover, where they apply:

- The exact build, test, lint, and run commands, including how to run a single
  test, and any prerequisite setup.
- The architecture: the handful of things worth knowing up front that reading
  one file would not reveal.
- Project-specific conventions that differ from the language's defaults.
- Gotchas: platform quirks, required environment variables, slow or flaky
  steps, and anything that has a non-obvious workaround.

Keep it concise and factual — aim for something a new contributor could act on
immediately, not a restatement of the README. Omit sections that do not apply
rather than padding them. When you are done, tell me what you wrote and what
you were unsure about.`

var helpText = buildHelpText()

// showSkills lists every discovered skill with its source and path, or the
// folders searched when none are installed.
func (m *model) showSkills() {
	list := skills.Discover(m.cwd)
	if len(list) == 0 {
		m.transcript.addNotice("No skills found. Add .agents/skills/<name>/SKILL.md to this project, or install one in: " + strings.Join(skills.SearchPaths(m.cwd), ", "))
		m.refreshViewport()
		return
	}
	var b strings.Builder
	b.WriteString("Skills (type $name to activate):\n")
	for _, skill := range list {
		fmt.Fprintf(&b, "  $%-22s [%s]\n", skill.Name, skill.Source)
		fmt.Fprintf(&b, "      %s\n", strings.Join(strings.Fields(skill.Description), " "))
		fmt.Fprintf(&b, "      %s\n", filepath.ToSlash(skill.Path))
	}
	m.transcript.addNotice(strings.TrimRight(b.String(), "\n"))
	m.refreshViewport()
}

func buildHelpText(extra ...string) string {
	var b strings.Builder
	b.WriteString("Commands:\n")
	for _, item := range commandItems {
		if item.hidden {
			continue
		}
		fmt.Fprintf(&b, "  %-21s %s\n", item.usage, item.description)
	}
	for _, e := range extra {
		b.WriteString(e)
	}
	b.WriteString("\nKeys: enter send/queue follow-up, ctrl+v or alt+v paste, /paste fallback, ctrl+enter newline, alt+enter steer, esc cancel, ctrl+p command menu, ctrl+o expand details, ctrl+c clear draft then quit")
	b.WriteString("\nSkills: type $ to pick a skill, or $name to activate one (for example $ui-review)")
	b.WriteString("\nImages: press ctrl+v or alt+v (or run /paste) for a clipboard image, or mention a png, jpeg, gif, or webp file with @path")
	return b.String()
}
