package tui

import (
	"context"
	"errors"
	"fmt"
	"math"
	"strings"
	"time"
	"unicode/utf8"

	"charm.land/bubbles/v2/textarea"
	"charm.land/bubbles/v2/textinput"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/atotto/clipboard"
	"github.com/charmbracelet/x/ansi"

	"github.com/AlvinPlayz23/myagent/internal/export"
	"github.com/AlvinPlayz23/myagent/internal/images"
	"github.com/AlvinPlayz23/myagent/internal/llm"
	modelcatalog "github.com/AlvinPlayz23/myagent/internal/models"
	"github.com/AlvinPlayz23/myagent/internal/plugin"
	"github.com/AlvinPlayz23/myagent/internal/session"
	"github.com/AlvinPlayz23/myagent/internal/skills"
	"github.com/AlvinPlayz23/myagent/internal/tools"
	"github.com/AlvinPlayz23/myagent/internal/types"
)

// tickMsg drives the streaming-tail refresh + spinner animation.
type tickMsg struct{}

// clearStatusMsg clears a startup status after its configured lifetime.
type clearStatusMsg struct{ status string }

type submissionMode int

const (
	submitFollowUp submissionMode = iota
	submitSteering
)

type queuedMessage struct {
	display string
	message types.Message
}

// spinnerFrames is the working-state spinner (pi uses an animated Loader).
var spinnerFrames = []string{"⠋", "⠙", "⠹", "⠸", "⠼", "⠴", "⠦", "⠧", "⠇", "⠏"}

const (
	sessionPickerMaxVisible = 7
	promptHistoryLimit      = 100
)

type sessionPicker struct {
	items     []session.Info
	sel       int
	active    bool
	currentID string
	// allDirs records that the list spans every directory instead of just
	// the current one. It drives the panel copy and the per-row directory.
	allDirs bool
}

// open loads the rows and parks the cursor on the session in use. The list
// keeps its newest-first order: pinning the current session to the top read as
// two separate lists and buried the real chronology.
func (p *sessionPicker) open(items []session.Info, currentID string) {
	p.items = items
	p.currentID = currentID
	p.sel = 0
	if currentID != "" {
		for i, info := range p.items {
			if info.ID == currentID {
				p.sel = i
				break
			}
		}
	}
	p.active = len(items) > 0
}

// openScoped is open plus the scope flag that drives the panel copy.
func (p *sessionPicker) openScoped(items []session.Info, currentID string, allDirs bool) {
	p.allDirs = allDirs
	p.open(items, currentID)
}

func (p *sessionPicker) close() {
	p.items = nil
	p.sel = 0
	p.active = false
	p.currentID = ""
	p.allDirs = false
}

func (p *sessionPicker) move(delta int) {
	if !p.active || len(p.items) == 0 {
		return
	}
	p.sel = (p.sel + delta + len(p.items)) % len(p.items)
}

func (p *sessionPicker) selected() (session.Info, bool) {
	if !p.active || p.sel < 0 || p.sel >= len(p.items) {
		return session.Info{}, false
	}
	return p.items[p.sel], true
}

func (p *sessionPicker) height() int {
	if !p.active {
		return 0
	}
	// Heading + rule, then one line per session.
	return 2 + min(sessionPickerMaxVisible, len(p.items))
}

type welcomeStyle string

const (
	welcomeDefault welcomeStyle = "default"
	welcomeOrb     welcomeStyle = "orb"
	welcomeBanner  welcomeStyle = "banner"
	welcomeWave    welcomeStyle = "wave"
	welcomeRain    welcomeStyle = "rain"
	welcomeFill    welcomeStyle = "fill"
	welcomeMyagent welcomeStyle = "myagent"
)

type welcomeChoice struct {
	style       welcomeStyle
	label       string
	description string
}

var welcomeChoices = []welcomeChoice{
	{style: welcomeDefault, label: "Default", description: "two-tone block wordmark with a prompt hint"},
	{style: welcomeOrb, label: "Orb", description: "animated dotted orb"},
	{style: welcomeBanner, label: "Banner", description: "block letters with a shimmer sweep"},
	{style: welcomeWave, label: "Wave", description: "flowing ripple under the title"},
	{style: welcomeRain, label: "Rain", description: "full-screen falling rain — very experimental!"},
	{style: welcomeFill, label: "Fill", description: "block letters filling with liquid"},
	{style: welcomeMyagent, label: "Myagent", description: "chrome diamond mark with hero layout and menu"},
}

// composerPlace is where the composer sits on the empty-session screen. It is
// the second question asked after a startup style is picked.
type composerPlace string

const (
	composerPlaceCenter composerPlace = "center"
	composerPlaceBottom composerPlace = "bottom"
)

// normalizeComposerPlace always pins the composer to the bottom: it is
// universally positioned on every screen, including the empty-session screen.
func normalizeComposerPlace(string) composerPlace { return composerPlaceBottom }

type composerPlaceChoice struct {
	place       composerPlace
	label       string
	description string
}

var composerPlaceChoices = []composerPlaceChoice{
	{place: composerPlaceBottom, label: "Bottom", description: "composer pinned above the status line"},
}

// promptStyle selects the composer chrome drawn around the textarea.
type promptStyle string

const (
	promptDefault promptStyle = "default"
	promptRuled   promptStyle = "ruled"
	// promptBoxed is the kimi-code composer: a rounded frame on every line with
	// a > prompt symbol injected into the first content line.
	promptBoxed promptStyle = "boxed"
)

type promptChoice struct {
	style       promptStyle
	label       string
	description string
}

var promptChoices = []promptChoice{
	{style: promptBoxed, label: "Boxed", description: "(default) kimi-style rounded frame with a > prompt"},
	{style: promptRuled, label: "Ruled", description: "one line framed by a rule above and below"},
	{style: promptDefault, label: "Classic", description: "raised panel that grows with input"},
}

// toolDisplay is the model's saved tool density setting (compact / balanced /
// detailed), replacing the legacy Grouped/Separate pair.
type toolDisplay = toolDensity

func normalizeToolDisplay(value string) toolDensity { return normalizeToolDensity(value) }

// userAlign selects the kimi flat user line (default) or the right-aligned
// chat bubble availability option on wide terminals.
type userAlign string

const (
	userAlignLine  userAlign = "line"
	userAlignRight userAlign = "right"
	// userAlignLeft is kept as a legacy alias that normalizes to line.
	userAlignLeft userAlign = "left"
)

type userAlignChoice struct {
	value       userAlign
	label       string
	description string
}

var userAlignChoices = []userAlignChoice{
	{value: userAlignLine, label: "Line", description: "(default) flat ❯ prompt line"},
	{value: userAlignRight, label: "Chat bubble", description: "right-aligned user bubbles on wide terminals"},
}

func normalizeUserAlign(value string) userAlign {
	switch userAlign(strings.ToLower(strings.TrimSpace(value))) {
	case userAlignRight, "bubble", "chat bubble":
		return userAlignRight
	default:
		return userAlignLine
	}
}

type animationsChoice struct {
	on          bool
	label       string
	description string
}

var animationsChoices = []animationsChoice{
	{on: true, label: "On", description: "(default) animate pending tool calls"},
	{on: false, label: "Off", description: "keep the static pending marker"},
}

// defaultComposerHeight is the textarea's row count before the first resize
// fits the composer to the terminal and its prompt style.
const defaultComposerHeight = 6

// ruledPrompt is the marker drawn at the start of the composer's line.
const ruledPrompt = "› "

const (
	// composerChromeRows counts the rows around the textarea: the rules in the
	// ruled style, the rounded border in the boxed default. Both cost two.
	composerChromeRows = 2
	// The growing composer opens one line tall and grows with the text, up to
	// composerMaxRows, after which it scrolls internally.
	composerMinRows = 1
	composerMaxRows = 10
	// composerReserve is the transcript rows kept free when the terminal is
	// too short to give the composer its full growth range.
	composerReserve = 4
	// composerContentRows bounds the text the composer will accept. Setting it at
	// all is what makes MaxHeight cap only the visible rows instead of blocking
	// input, so it just has to exceed any realistic prompt.
	composerContentRows = 1000
)

func normalizePromptStyle(style string) promptStyle {
	for _, choice := range promptChoices {
		if choice.style == promptStyle(style) {
			return choice.style
		}
	}
	return promptBoxed
}

// customizeSection identifies which setting a /customize choice belongs to.
type customizeSection int

const (
	sectionStartup customizeSection = iota
	sectionComposer
	sectionTheme
	sectionToolDisplay
	sectionAnimations
	sectionLoader
	sectionUserMessages
	// sectionComposerPlace is the startup group's second question. It has no
	// top-level entry; the picker reaches it from a chosen startup style.
	sectionComposerPlace
)

// customizeGroup is one top-level entry of the /customize panel. Selecting it
// opens the choices that belong to the group.
type customizeGroup struct {
	section     customizeSection
	label       string
	description string
}

var customizeGroups = []customizeGroup{
	{section: sectionStartup, label: "Startup Style", description: "empty-session welcome"},
	{section: sectionComposer, label: "Composer (Prompt Box)", description: "where you type"},
	{section: sectionTheme, label: "Theme", description: "colors for the entire interface"},
	{section: sectionToolDisplay, label: "Tool Display", description: "compact, balanced or detailed tool calls"},
	{section: sectionAnimations, label: "Animations", description: "pending tool spinner"},
	{section: sectionLoader, label: "Working Loader", description: "spinner, shimmer or wave while busy"},
	{section: sectionUserMessages, label: "User Messages", description: "flat line or chat bubble"},
}

// customizeRow is one selectable choice within a group.
type customizeRow struct {
	section     customizeSection
	label       string
	description string
	welcome     welcomeStyle
	prompt      promptStyle
	themeName   string
	toolDisplay toolDensity
	animations  bool
	loader      loaderStyle
	userAlign   userAlign
	place       composerPlace
}

// customizeChoices returns the selectable choices belonging to a group.
func customizeChoices(section customizeSection) []customizeRow {
	if section == sectionLoader {
		rows := make([]customizeRow, 0, len(loaderChoices))
		for _, choice := range loaderChoices {
			rows = append(rows, customizeRow{
				section:     sectionLoader,
				label:       choice.label,
				description: choice.description,
				loader:      choice.style,
			})
		}
		return rows
	}
	if section == sectionUserMessages {
		rows := make([]customizeRow, 0, len(userAlignChoices))
		for _, choice := range userAlignChoices {
			rows = append(rows, customizeRow{
				section:     sectionUserMessages,
				label:       choice.label,
				description: choice.description,
				userAlign:   choice.value,
			})
		}
		return rows
	}
	if section == sectionAnimations {
		rows := make([]customizeRow, 0, len(animationsChoices))
		for _, choice := range animationsChoices {
			rows = append(rows, customizeRow{
				section:     sectionAnimations,
				label:       choice.label,
				description: choice.description,
				animations:  choice.on,
			})
		}
		return rows
	}
	if section == sectionToolDisplay {
		rows := make([]customizeRow, 0, len(toolDensityChoices))
		for _, choice := range toolDensityChoices {
			rows = append(rows, customizeRow{
				section:     sectionToolDisplay,
				label:       choice.label,
				description: choice.description,
				toolDisplay: choice.density,
			})
		}
		return rows
	}
	if section == sectionTheme {
		rows := make([]customizeRow, 0, len(themeChoices))
		for _, choice := range themeChoices {
			rows = append(rows, customizeRow{section: sectionTheme, label: choice.label, description: choice.description, themeName: choice.id})
		}
		return rows
	}
	if section == sectionComposerPlace {
		rows := make([]customizeRow, 0, len(composerPlaceChoices))
		for _, choice := range composerPlaceChoices {
			rows = append(rows, customizeRow{
				section:     sectionComposerPlace,
				label:       choice.label,
				description: choice.description,
				place:       choice.place,
			})
		}
		return rows
	}
	if section == sectionComposer {
		rows := make([]customizeRow, 0, len(promptChoices))
		for _, choice := range promptChoices {
			rows = append(rows, customizeRow{
				section:     sectionComposer,
				label:       choice.label,
				description: choice.description,
				prompt:      choice.style,
			})
		}
		return rows
	}
	rows := make([]customizeRow, 0, len(welcomeChoices))
	for _, choice := range welcomeChoices {
		rows = append(rows, customizeRow{
			section:     sectionStartup,
			label:       choice.label,
			description: choice.description,
			welcome:     choice.style,
		})
	}
	return rows
}

// customizePicker tracks the three-level /customize panel: level 0 lists the
// option groups, level 1 lists the choices within the opened group, and level 2
// is the startup group's follow-up question about composer placement.
type customizePicker struct {
	active bool
	level  int // 0 = option groups, 1 = a group's choices, 2 = composer placement
	group  int // index into customizeGroups while level >= 1
	sel    int // cursor within the active level
	// pendingWelcome holds the startup style chosen at level 1 while level 2
	// asks where the composer should sit; nothing is saved until both answers
	// are in.
	pendingWelcome welcomeStyle
	// previewing and previewTheme track a live, uncommitted theme applied
	// while the cursor moves over the theme choices; cancelling restores it.
	previewing   bool
	previewTheme string
}

// open shows the option groups with the cursor on the first one.
func (p *customizePicker) open() {
	p.active = true
	p.level = 0
	p.group = 0
	p.sel = 0
	p.pendingWelcome = ""
	p.previewing = false
	p.previewTheme = ""
}

// openGroup descends into the group at index g, positioning the cursor on the
// choice the group is currently set to.
func (p *customizePicker) openGroup(g int, current int) {
	if g < 0 || g >= len(customizeGroups) {
		return
	}
	p.level = 1
	p.group = g
	// current indexes this group's choices, not the group list; keep it in range
	// so sel is always valid for the level we just switched to.
	p.sel = min(max(current, 0), max(len(customizeChoices(customizeGroups[g].section))-1, 0))
}

// backToGroups returns from a group's choices to the option list, keeping the
// cursor on the group it came from.
func (p *customizePicker) backToGroups() {
	p.level = 0
	p.sel = p.group
}

func (p *customizePicker) close() { p.active = false }

// openComposerPlace stages style and switches to the second question: where the
// composer sits on the empty-session screen.
func (p *customizePicker) openComposerPlace(style welcomeStyle, current int) {
	p.pendingWelcome = style
	p.level = 2
	p.sel = min(max(current, 0), len(customizeChoices(sectionComposerPlace))-1)
}

// backFromComposerPlace returns to the startup style list with the cursor on
// the style that was about to be saved.
func (p *customizePicker) backFromComposerPlace() {
	style := p.pendingWelcome
	p.pendingWelcome = ""
	p.level = 1
	for i, row := range customizeChoices(sectionStartup) {
		if row.welcome == style {
			p.sel = i
			break
		}
	}
}

// choices returns the choices of the level being browsed, or nil at level 0.
func (p *customizePicker) choices() []customizeRow {
	if p.level == 2 {
		return customizeChoices(sectionComposerPlace)
	}
	if p.level == 0 || p.group < 0 || p.group >= len(customizeGroups) {
		return nil
	}
	return customizeChoices(customizeGroups[p.group].section)
}

// height reports how many selectable entries the current level holds.
func (p *customizePicker) height() int {
	if p.level == 0 {
		return len(customizeGroups)
	}
	return len(p.choices())
}

// move advances the cursor by delta entries, wrapping at either end.
func (p *customizePicker) move(delta int) {
	n := p.height()
	if delta == 0 || n == 0 {
		return
	}
	p.sel = ((p.sel+delta)%n + n) % n
}

func (p *customizePicker) selected() customizeRow {
	choices := p.choices()
	if p.sel < 0 || p.sel >= len(choices) {
		return customizeRow{}
	}
	return choices[p.sel]
}

func normalizeWelcomeStyle(style string) welcomeStyle {
	// Legacy alias: the "myagent" startup style was previously named "grok".
	// Persisted configs may still carry the old value.
	if style == "grok" {
		return welcomeMyagent
	}
	for _, choice := range welcomeChoices {
		if choice.style == welcomeStyle(style) {
			return choice.style
		}
	}
	return welcomeDefault
}

// animatedWelcome reports whether the style needs per-tick frame advancement.
func (s welcomeStyle) animated() bool { return s != welcomeDefault }

type exportPicker struct {
	active bool
	sel    int
}

type effortChoice struct {
	effort      llm.Effort
	label       string
	description string
}

var effortChoices = []effortChoice{
	{label: "Default", description: "use the provider default"},
	{effort: llm.EffortMinimal, label: "Minimal", description: "shortest reasoning pass"},
	{effort: llm.EffortLow, label: "Low", description: "fast, lightweight reasoning"},
	{effort: llm.EffortMedium, label: "Medium", description: "balanced reasoning"},
	{effort: llm.EffortHigh, label: "High", description: "deeper reasoning"},
	{effort: llm.EffortXHigh, label: "XHigh", description: "extended reasoning"},
	{effort: llm.EffortMax, label: "Max", description: "maximum reasoning"},
}

type effortPicker struct {
	active bool
	sel    int
}

func (p *effortPicker) open(current llm.Effort) {
	p.active = true
	p.sel = 0
	for i, choice := range effortChoices {
		if choice.effort == current {
			p.sel = i
			break
		}
	}
}

func (p *effortPicker) close() { p.active = false }

func (p *effortPicker) move(delta int) {
	p.sel = (p.sel + delta + len(effortChoices)) % len(effortChoices)
}

func (p *effortPicker) selected() effortChoice { return effortChoices[p.sel] }

func (p *exportPicker) open()          { p.active, p.sel = true, 0 }
func (p *exportPicker) close()         { p.active = false }
func (p *exportPicker) move(delta int) { p.sel = (p.sel + delta + 2) % 2 }
func (p *exportPicker) format() export.Format {
	if p.sel == 1 {
		return export.HTML
	}
	return export.Markdown
}

// modelsDiscoveredMsg carries the outcome of a background /v1/models lookup
// for the picker's active provider. models is informational: the picker
// refreshes itself from the catalog, which persists successful discoveries.
type modelsDiscoveredMsg struct {
	provider string
	models   []string
	err      error
}

// model is the bubbletea root model for the interactive TUI.
type model struct {
	ctx    context.Context
	cancel context.CancelFunc // aborts the in-flight run (esc)

	runner *runner
	queue  *msgQueue
	th     *theme
	md     *mdRenderer

	transcript *transcript
	viewport   streamViewport
	input      textarea.Model
	picker     commandPicker
	skills     skillPicker
	files      filePicker
	sessions   sessionPicker
	models     modelPicker
	effort     effortPicker
	providers  providerPicker
	customize  customizePicker
	tools      toolsPicker
	scope      scopePicker
	// agents is the subagent strip/picker/detail state (agents.go). It lives
	// beside the other pickers so panelHeight/renderPanel precedence reads
	// in one place.
	agents          agentsState
	exportPick      exportPicker
	exportName      textinput.Model
	exportFormat    export.Format
	exportOverwrite bool
	keyInput        textinput.Model
	keyFor          modelcatalog.Provider

	width, height int
	ready         bool

	// kit is non-nil unless MYAGENT_UI=legacy (the one-release escape hatch)
	// or the app shell factory is not registered. The legacy frame path stays
	// untouched when it is nil.
	kit            KitUI
	kitWidth       int
	kitHeight      int
	kitViewportH   int
	kitComposerRev int
	// kitComposerW is the width the shell renders the composer at (the
	// prompt column). Mouse cells arrive block-relative, so the model
	// needs the same width to map them onto the typed prompt. It is NOT
	// kitWidth: that is the narrower transcript content width, and using
	// it here wraps the prompt at the wrong width.
	kitComposerW int
	// hideUsage collapses the right-hand usage rail. The shell hides its
	// sidebar column when KitSidebar reports no rows.
	hideUsage bool

	// paintPending records that streamed text changed the transcript since the
	// last repaint. Deltas only set this; the ticker flushes it once per frame
	// so a token-per-event stream costs one compose per frame, not per token.
	paintPending bool

	working         bool // an agent Run is in progress
	abortRequested  bool // cancellation requested; runner is still unwinding
	queuedSteering  []types.Message
	queuedFollowUps []queuedMessage
	activePrompt    *types.Message
	spinnerFrame    int
	startedAt       time.Time
	statusMsg       string
	selection       *textSelection
	// composerSel is the composer-local selection in prompt-byte
	// coordinates (composer_selection.go). It never aliases selection:
	// a drag that starts in the composer copies only the typed prompt.
	composerSel        *composerSelection
	composerClickAt    time.Time
	composerClickAtOff int
	composerClickCount int
	clipboardWrite     func(string) error
	clipboardRead      func() (clipboardPayload, error)
	clipboardBusy      bool
	attachments        imageAttachments
	promptHistory      []string
	historyIndex       int // -1 means the composer is not browsing prompt history.
	welcomeStyle       welcomeStyle
	welcomeFrame       int
	composerPlace      composerPlace
	promptStyle        promptStyle
	composerFocused    bool

	modelID string
	cwd     string
	lastErr error

	sessionTitle     string
	hasSessionTitle  bool
	setTerminalTitle func(string)

	newSession func() error
	// ensureSession is called before a run starts. In the TUI it creates the
	// session file lazily on the first sent prompt.
	ensureSession func() error
	// sessionPending marks a /new (or a fresh TUI start) whose file has not
	// been written yet. /resume clears it.
	sessionPending     bool
	listSessions       func() ([]session.Info, error)
	currentSessionID   func() string
	resumeSession      func(string) ([]types.Message, error)
	renameSession      func(string) error
	availableModels    func() []modelcatalog.Model
	selectModel        func(string, string) (llm.Provider, llm.Model, error)
	availableProviders func() []modelcatalog.Provider
	// discoverModels live-queries the active provider's own /v1/models
	// endpoint. It returns an error when the provider is unreachable; the
	// catalog-backed list stays usable either way. The context lets an
	// in-flight lookup die with the session.
	discoverModels     func(context.Context, string) ([]string, error)
	discovering        string // provider currently being live-discovered, "" = idle
	providerConfigured func(string) bool
	providerIsCustom   func(string) bool
	providerAPIKey     func(string) string
	configureProvider  func(modelcatalog.Provider, string) error
	saveWelcomeStyle   func(welcomeStyle) error
	saveComposerPlace  func(composerPlace) error
	savePromptStyle    func(promptStyle) error
	saveTheme          func(string) error
	themeName          string
	saveToolDisplay    func(toolDensity) error
	toolDisplay        toolDensity
	saveAnimations     func(bool) error
	animations         bool
	saveLoader         func(loaderStyle) error
	loader             loaderStyle
	saveUserAlign      func(userAlign) error
	userAlign          userAlign
	saveDefaultEffort  func(llm.Effort) error
	defaultEffort      llm.Effort
	// disabledTools is the /tools deny list, applied on top of whatever
	// base or profile registry is active (a profile cannot re-enable a tool).
	disabledTools     []string
	saveDisabledTools func([]string) error
	// globalDisabledTools is the config.json deny list, kept separately from
	// disabledTools (the effective union) so the startup notice can label
	// which tools came from where.
	globalDisabledTools []string
	// sessionDisabledTools is the session-scoped deny list from
	// session-state.json; it applies to this conversation only.
	sessionDisabledTools []string
	// saveSessionTools persists a session-scoped deny list. Optional: when nil
	// the session scope is unavailable and the panel says so.
	saveSessionTools func([]string) error
	exportSession    func(export.Format, string, bool) (string, error)

	// Plugin system (PLUGINS.md): bundle loaded at startup, active profile,
	// pinned default profile, and the unfiltered base config for reset.
	pluginBundle    *plugin.Bundle
	activeProfile   string
	defaultProfile  string
	baseRegistry    *tools.Registry
	basePrompt      string
	baseEffort      llm.Effort
	pluginHelpExtra string
	// hookWarnCount tracks how many runtime hook warnings have been surfaced,
	// so each one is shown once in the status line.
	hookWarnCount int

	// usage accumulates across the session for the footer.
	usage types.Usage
	// lastInput is the provider-reported input-token count of the most recent
	// turn — the current context-window occupancy (kj's contextStatus). Zero
	// means no usage has been reported yet.
	lastInput int

	// Mouse interaction (hit.go): capture toggle, recorded hit layouts,
	// hover state, multi-click tracking, pending-confirm, toast queue.
	mouseCapture bool
	panelStartY  int // first view row of the inline panel slot
	panelEndY    int // first view row past the panel slot
	// Agent strip rows (legacy renderer): view-Y range + run index per row,
	// recorded by View so a click on a strip row opens that child's detail.
	stripStartY  int
	stripEndY    int
	stripRowRuns []int // run index per strip line (-1 = hint/footer row)
	// inlineRowItems maps inline panel lines to item indices (-1 = meta
	// row: headers, dividers, counts) relative to panelStartY.
	inlineRowItems []int
	// welcomeMenu is the [start, end) content-row range of the welcome
	// menu, recorded by the welcome renderers on every render.
	welcomeMenu  [2]int
	hoverKind    int
	hoverIdx     int
	hoverHint    string
	lastClickAt  time.Time
	lastClickRow int
	clickCount   int
	// Footer activity and rotating tip state.
	tipIdx      int
	tipAt       time.Time
	lastElapsed time.Duration
	lastDoneAt  time.Time
	// keepSelection preserves the highlight after a multi-click copy until
	// the next click, scroll, resize, or esc.
	keepSelection bool
	// composerStartY/composerEndY bound the legacy composer's view rows,
	// recorded by View so mouse drags map to the block that was painted.
	composerStartY int
	composerEndY   int
	pendingKey     string
	pendingLabel   string
	pendingStatus  string
	pendingUntil   time.Time
	toastQueue     []string
}

const (
	composerPlaceholder    = "Ask anything…"
	modelSearchPlaceholder = "Search models…"
)

// newModel constructs the root model.
func newModel(ctx context.Context, r *runner, q *msgQueue, th *theme, md *mdRenderer, modelID, cwd string, newSession ...func() error) *model {
	ta := textarea.New()
	ta.Placeholder = composerPlaceholder
	ta.ShowLineNumbers = false
	ta.SetHeight(defaultComposerHeight)
	ta.Focus()
	key := textinput.New()
	key.Placeholder = "Paste API key"
	key.CharLimit = 0
	key.EchoMode = textinput.EchoPassword
	exportName := textinput.New()
	exportName.Placeholder = "File name"

	var createSession func() error
	if len(newSession) > 0 {
		createSession = newSession[0]
	}
	m := &model{
		ctx:             ctx,
		runner:          r,
		queue:           q,
		th:              th,
		md:              md,
		transcript:      newTranscript(th, md),
		input:           ta,
		keyInput:        key,
		exportName:      exportName,
		picker:          newCommandPicker(),
		clipboardWrite:  clipboard.WriteAll,
		clipboardRead:   readNativeClipboard,
		historyIndex:    -1,
		welcomeStyle:    welcomeDefault,
		composerPlace:   composerPlaceBottom,
		promptStyle:     promptBoxed,
		composerFocused: true,
		toolDisplay:     toolDensityBalanced,
		animations:      true,
		loader:          loaderSpinner,
		userAlign:       userAlignLine,
		modelID:         modelID,
		cwd:             cwd,
		newSession:      createSession,
		mouseCapture:    true,
		hoverIdx:        -1,
		// The usage rail is optional chrome; start with it hidden and let
		// /usage bring it back when the session numbers matter.
		hideUsage: true,
	}
	m.initKit()
	// Fit the textarea to the initial prompt style so the bubble's default
	// "┃ " prompt never leaks before the first resize.
	m.syncComposerStyle()
	return m
}

func (m *model) updateTerminalTitle() {
	if m.setTerminalTitle == nil {
		return
	}
	title := "new"
	if m.hasSessionTitle {
		title = m.sessionTitle
	}
	m.setTerminalTitle("myagent - " + title)
}

// setSessionTitle records the first prompt as the session title. Future
// generated or user-editable titles should be applied here instead.
func (m *model) setSessionTitle(title string) {
	if m.hasSessionTitle {
		return
	}
	m.sessionTitle = title
	m.hasSessionTitle = true
	m.updateTerminalTitle()
}

// Init starts the event pump and the animation ticker, and asks the terminal
// for its background color so adaptive theme colors resolve correctly.
func (m *model) Init() tea.Cmd {
	cmds := []tea.Cmd{m.runner.waitForEvent(), tickCmd(), tea.RequestBackgroundColor}
	if m.statusMsg != "" {
		cmds = append(cmds, clearStatusCmd(m.statusMsg))
	}
	return tea.Batch(cmds...)
}

func tickCmd() tea.Cmd {
	return tea.Tick(100*time.Millisecond, func(time.Time) tea.Msg { return tickMsg{} })
}

func clearStatusCmd(status string) tea.Cmd {
	return tea.Tick(5*time.Second, func(time.Time) tea.Msg { return clearStatusMsg{status: status} })
}

// Update handles messages: key input, window resize, agent events, and ticks.
// In kit mode it also syncs the retained shell once per message batch so a
// streaming burst composes at most once.
func (m *model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	previous := m.input.Value()
	previousSig := m.composerSignature()
	model, cmd := m.update(msg)
	// Bump the composer revision whenever anything the composer paints changes,
	// not just the textarea text: a model switch, effort/profile change, or
	// restyle must repaint the composer immediately rather than waiting for the
	// next keystroke. The bump is unconditional because kitComposerRev is only
	// read by the kit shell (a no-op when it is nil).
	if m.input.Value() != previous || m.composerSignature() != previousSig {
		m.kitComposerRev++
	}
	if m.kit != nil {
		m.kit.Sync()
		if extra := m.kit.TakeCmd(); extra != nil {
			cmd = tea.Batch(cmd, extra)
		}
	}
	return model, cmd
}

func (m *model) update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.BackgroundColorMsg:
		// The terminal's reply to tea.RequestBackgroundColor (sent from Init).
		// Adaptive theme colors read this flag at render time, so the next
		// paint already uses the right light/dark variants. The markdown
		// renderer bakes colors into a cached glamour renderer, so it has to
		// be rebuilt (and the transcript re-rendered) for the new variant.
		if darkBackground.Load() != msg.IsDark() {
			setDarkBackground(msg.IsDark())
			m.md.reset()
			m.transcript.invalidate()
			m.refreshViewport()
		}
		return m, nil

	case tea.WindowSizeMsg:
		m.cancelSelection()
		return m.onResize(msg.Width, msg.Height)

	case tea.KeyPressMsg:
		if m.kit != nil && m.kit.Key(msg) {
			return m, nil
		}
		return m.onKey(msg)

	case tea.PasteMsg:
		// Paste messages do not pass through onKey. Route them explicitly so a
		// provider key never falls through to the main conversation composer.
		if m.keyFor.ID != "" {
			var cmd tea.Cmd
			m.keyInput, cmd = m.keyInput.Update(msg)
			return m, cmd
		}
		if m.models.active {
			previous := m.input.Value()
			var cmd tea.Cmd
			m.input, cmd = m.input.Update(msg)
			if m.input.Value() != previous {
				m.models.query = m.input.Value()
				m.models.filter()
			}
			m.updateLayout()
			return m, cmd
		}
		previous := m.input.Value()
		var cmd tea.Cmd
		m.input, cmd = m.input.Update(msg)
		if m.input.Value() != previous {
			m.historyIndex = -1
		}
		// Pasted text is content, not a picker query. Pasted code containing
		// "@param" or a line starting with "/*" must not open the mention or
		// command menus; only typed keys drive them (via onKey/syncPickers).
		m.skills.close()
		m.files.close()
		if m.picker.pinned {
			m.picker.sync(m.input.Value())
		} else {
			m.picker.close()
		}
		m.updateLayout()
		return m, cmd

	case clipboardResultMsg:
		m.clipboardBusy = false
		if msg.err != nil {
			m.statusMsg = "Could not read clipboard: " + msg.err.Error()
			return m, nil
		}
		if len(msg.payload.image) > 0 {
			if err := m.attachments.add(msg.payload.image); err != nil {
				m.statusMsg = "Could not attach clipboard image: " + err.Error()
				return m, nil
			}
			m.statusMsg = fmt.Sprintf("Attached clipboard image (%d/%d).", m.attachments.len(), images.MaxImages)
			m.updateLayout()
			return m, nil
		}
		if msg.payload.text != "" {
			m.input.InsertString(msg.payload.text)
			m.historyIndex = -1
			if m.models.active {
				m.models.query = m.input.Value()
				m.models.filter()
				m.updateLayout()
				return m, nil
			}
			// Pasted text is content, not a picker query; handle native
			// clipboard insertion like tea.PasteMsg. A pasted trailing $name
			// or @path must not reopen pickers, which would make Enter insert
			// a completion instead of sending.
			m.skills.close()
			m.files.close()
			if m.picker.pinned {
				m.picker.sync(m.input.Value())
			} else {
				m.picker.close()
			}
			m.updateLayout()
			return m, nil
		}
		m.statusMsg = "Clipboard does not contain text or an image."
		return m, nil

	case tea.MouseWheelMsg:
		if m.kit != nil {
			m.kit.Mouse(msg)
			return m, nil
		}
		return m.onMouseWheel(msg)

	case tea.MouseClickMsg:
		if m.kit != nil {
			m.kit.Mouse(msg)
			return m, nil
		}
		return m.onMouseClick(msg)

	case tea.MouseMotionMsg:
		if m.kit != nil {
			m.kit.Mouse(msg)
			return m, nil
		}
		return m.onMouseMotion(msg)

	case tea.MouseReleaseMsg:
		if m.kit != nil {
			m.kit.Mouse(msg)
			return m, nil
		}
		return m.onMouseRelease(msg)

	case modelsDiscoveredMsg:
		if m.discovering == msg.provider {
			m.discovering = ""
		}
		if msg.err != nil {
			// The catalog list stays usable, but if the picker is sitting on an
			// empty list the spinner just vanished — explain why instead.
			if m.models.active && len(m.models.matched) == 0 {
				m.statusMsg = fmt.Sprintf("Model discovery failed: %v", msg.err)
				return m, clearStatusCmd(m.statusMsg)
			}
			return m, nil
		}
		if len(msg.models) == 0 || m.availableModels == nil {
			return m, nil
		}
		// Diff the picker's stale items against a freshly built candidate
		// list, so the count describes models actually entering view rather
		// than a guess measured against an already-outdated snapshot.
		before := make(map[string]struct{}, len(m.models.items))
		for _, item := range m.models.items {
			before[item.Ref()] = struct{}{}
		}
		items := m.availableModels()
		added := 0
		for _, item := range items {
			if _, ok := before[item.Ref()]; !ok {
				added++
			}
		}
		if m.models.active {
			m.models.replace(items)
			m.updateLayout()
		}
		if added > 0 {
			plural := "s"
			if added == 1 {
				plural = ""
			}
			m.statusMsg = fmt.Sprintf("Discovered %d new model%s from %s.", added, plural, msg.provider)
		}
		return m, nil

	case agentEventMsg:
		if msg.generation != m.runner.generation {
			return m, m.runner.waitForEvent()
		}
		cmd := m.onAgentEvent(msg.ev)
		// Re-arm the pump to keep consuming events.
		return m, tea.Batch(cmd, m.runner.waitForEvent())

	case agentTitleMsg:
		if msg.generation != m.runner.generation || msg.title == "" {
			return m, m.runner.waitForEvent()
		}
		m.sessionTitle = msg.title
		m.hasSessionTitle = true
		m.updateTerminalTitle()
		return m, m.runner.waitForEvent()

	case eventChannelClosedMsg:
		return m, nil

	case agentDoneMsg:
		if msg.generation != m.runner.generation {
			return m, m.runner.waitForEvent()
		}
		wasAborted := m.abortRequested
		m.lastElapsed = time.Since(m.startedAt)
		m.lastDoneAt = time.Now()
		m.working = false
		m.abortRequested = false
		m.activePrompt = nil
		m.statusMsg = ""
		if errors.Is(msg.err, errNothingToCompact) {
			m.statusMsg = msg.err.Error()
		} else if msg.err != nil && m.ctx.Err() == nil && !wasAborted {
			m.lastErr = msg.err
			m.transcript.addErrorText("Error: " + msg.err.Error())
			m.refreshViewport()
		}
		if m.cancel != nil {
			m.cancel = nil
		}
		m.flushHookWarnings()
		return m, m.runner.waitForEvent()

	case tickMsg:
		refresh := false
		if m.working || m.discovering != "" {
			m.spinnerFrame = (m.spinnerFrame + 1) % len(spinnerFrames)
			// A live thinking block gets one walking rail cell per tick; completed
			// blocks keep their cache, so this is free once reasoning ends.
			m.transcript.advanceThinkingRail()
			refresh = true
		}
		if m.tickAgents() {
			refresh = true
		}
		// Rotate the footer tip every 10 seconds.
		if m.tipAt.IsZero() {
			m.tipAt = time.Now()
		} else if time.Since(m.tipAt) >= 10*time.Second {
			m.tipIdx = (m.tipIdx + 1) % len(footerTips)
			m.tipAt = time.Now()
			refresh = true
		}
		if m.showWelcome() && m.welcomeStyle.animated() {
			m.welcomeFrame = (m.welcomeFrame + 1) % welcomeFrameCount
			refresh = true
		}
		// Coalesced stream deltas paint here, at most once per frame. A held
		// streaming block whose window expired also needs a frame even when the
		// run looks idle (for example animations off, or a paused producer).
		if refresh || m.paintPending || m.transcript.streamHoldDue(time.Now()) {
			m.refreshViewport()
		}
		return m, tickCmd()

	case clearStatusMsg:
		if m.statusMsg == msg.status {
			m.statusMsg = ""
			return m, m.nextToast()
		}
		return m, nil

	case pendingTimeoutMsg:
		if m.pendingKey == msg.key {
			text := m.pendingStatus
			m.disarmPending()
			if m.statusMsg == text {
				m.statusMsg = ""
				return m, m.nextToast()
			}
		}
		return m, nil

	case pluginRunResultMsg:
		if msg.isErr {
			m.transcript.addErrorText(msg.text)
		} else {
			m.transcript.addNotice(msg.text)
		}
		m.refreshViewport()
		return m, nil
	}

	// Delegate other messages to the focused input.
	var cmd tea.Cmd
	m.input, cmd = m.input.Update(msg)
	return m, cmd
}

// onResize recomputes layout on a window-size change.
func (m *model) onResize(w, h int) (tea.Model, tea.Cmd) {
	m.clearComposerSelection()
	m.width, m.height = w, h
	// The ruled composer's growth budget derives from the terminal height, and
	// its wrap width from the terminal width, so refit it before sizing the
	// viewport around it.
	m.syncComposerStyle()
	vpHeight := m.viewportHeight()
	if !m.ready {
		m.viewport.reset(w, vpHeight)
		m.ready = true
	} else {
		m.viewport.SetWidth(w)
		m.viewport.SetHeight(vpHeight)
	}
	m.transcript.invalidate()
	if m.kit != nil {
		m.kit.Resize(w, h)
		m.kit.Sync()
		return m, nil
	}
	m.refreshViewport()
	return m, nil
}

// chromeHeight is the status row plus the two footer rows. The composer's own
// height varies with the prompt style, so it is added separately. The blocks in
// View are joined by newlines rather than separated by blank rows, so the
// separators cost no extra rows.
const chromeHeight = 3

// composerHeight includes the editable rows and the active prompt chrome.
func (m *model) composerHeight() int {
	switch m.promptStyle {
	case promptRuled, promptBoxed:
		return m.input.Height() + composerChromeRows
	default:
		return m.input.Height() + 4
	}
}

// fixedHeight is the part of the layout the transcript can never use. The
// command picker borrows rows from the transcript while always leaving it at
// least one row.
func (m *model) fixedHeight() int { return chromeHeight + m.composerHeight() }

func (m *model) viewportHeight() int {
	height := m.height - m.fixedHeight() - m.panelHeight() - m.queuedFollowUpHeight() - m.attachmentHeight() - m.agentsStripHeight()
	return max(1, height)
}

func (m *model) attachmentHeight() int {
	if m.attachments.len() == 0 {
		return 0
	}
	return 1
}

func (m *model) queuedFollowUpHeight() int {
	if len(m.queuedFollowUps) == 0 || m.width <= 0 {
		return 0
	}
	return strings.Count(m.renderQueuedFollowUps(), "\n") + 1
}

func (m *model) panelHeight() int {
	available := m.height - m.fixedHeight() - 1
	desired := m.picker.height()
	if m.skills.active {
		desired = m.skills.height()
	}
	if m.files.active {
		desired = m.files.height()
	}
	if m.sessions.active {
		desired = m.sessions.height()
	}
	if m.models.active {
		desired = m.models.height()
		if m.discovering != "" {
			desired++ // room for the live-discovery indicator line
		}
	}
	if m.effort.active {
		desired = len(effortChoices) + 1
	}
	if m.providers.active || m.keyFor.ID != "" {
		desired = min(10, max(2, len(m.providers.items)+1))
	}
	if m.exportPick.active || m.exportFormat != "" || m.exportOverwrite {
		desired = 3
	} else if m.customize.active {
		desired = m.customize.height() + 1
	} else if m.tools.active {
		desired = m.tools.height()
	}
	if m.scope.active {
		desired = m.scope.height()
	}
	if m.agents.mode == agentModePicker {
		desired = m.agentsPickerHeight()
	}
	return min(desired, max(0, available))
}

func (m *model) updateLayout() {
	if !m.ready {
		return
	}
	m.viewport.SetHeight(m.viewportHeight())
	m.refreshViewport()
}

// Keys: enter sends or queues a follow-up; ctrl+enter inserts a newline.
// ctrl+j is retained as a reliable newline alternative for terminals that do
// not encode Ctrl+Enter distinctly; alt+enter sends a steering message.
func (m *model) onKey(k tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	ks := k.Keystroke()
	// Keyboard takes the cursor back from the mouse: a stale hover highlight
	// next to the keyboard cursor reads as two cursors. Hover returns on the
	// next motion event.
	m.clearHover()
	if m.exportPick.active {
		switch ks {
		case "up":
			m.exportPick.move(-1)
		case "down":
			m.exportPick.move(1)
		case "enter":
			return m.confirmExportPick()
		case "esc":
			m.exportPick.close()
			m.statusMsg = "Export cancelled."
			m.updateLayout()
		}
		return m, nil
	}
	if m.exportOverwrite {
		switch ks {
		case "up", "down":
			m.exportOverwrite = false
			m.updateLayout()
		case "enter":
			return m.writeExport(true)
		case "esc":
			m.exportOverwrite = false
			m.exportFormat = ""
			m.statusMsg = "Export cancelled."
			m.updateLayout()
		}
		return m, nil
	}
	if m.exportFormat != "" {
		switch ks {
		case "esc":
			m.exportFormat = ""
			m.exportName.Reset()
			m.statusMsg = "Export cancelled."
			m.updateLayout()
			return m, nil
		case "enter":
			return m.writeExport(false)
		}
		var cmd tea.Cmd
		m.exportName, cmd = m.exportName.Update(k)
		return m, cmd
	}
	if m.sessions.active {
		switch ks {
		case "up":
			m.sessions.move(-1)
			return m, nil
		case "down":
			m.sessions.move(1)
			return m, nil
		case "enter":
			return m.resumeSelectedSession()
		case "esc":
			m.sessions.close()
			m.statusMsg = "Resume cancelled."
			m.updateLayout()
			return m, nil
		case "ctrl+c":
			// Preserve the global quit behavior below.
		default:
			return m, nil
		}
	}
	if m.models.active {
		switch ks {
		case "up":
			m.models.move(-1)
		case "down":
			m.models.move(1)
		case "enter":
			return m.selectPickedModel()
		case "esc":
			m.closeModelSearch()
			m.statusMsg = "Model selection cancelled."
			m.updateLayout()
		default:
			// The composer is the search field: let it handle text edits
			// (including backspace and cursor movement), then filter from its
			// value so the menu and the visible query never diverge.
			previous := m.input.Value()
			var cmd tea.Cmd
			m.input, cmd = m.input.Update(k)
			if m.input.Value() != previous {
				m.models.query = m.input.Value()
				m.models.filter()
				m.updateLayout()
			}
			return m, cmd
		}
		return m, nil
	}
	if m.effort.active {
		switch ks {
		case "up", "left":
			m.effort.move(-1)
		case "down", "right":
			m.effort.move(1)
		case "home":
			m.effort.sel = 0
		case "end":
			m.effort.sel = len(effortChoices) - 1
		case "enter":
			return m.applyEffort(m.effort.selected().effort)
		case "esc":
			m.effort.close()
			m.statusMsg = "Effort selection cancelled."
			m.updateLayout()
		}
		return m, nil
	}
	if m.customize.active {
		switch ks {
		case "up":
			m.moveCustomize(-1)
		case "down":
			m.moveCustomize(1)
		case "enter", "right":
			return m.confirmCustomize()
		case "left":
			if m.customize.level == 2 {
				m.customize.backFromComposerPlace()
			} else if m.customize.level == 1 {
				m.restoreCustomizePreview()
				m.customize.backToGroups()
			}
		case "esc":
			if m.customize.level == 2 {
				m.customize.backFromComposerPlace()
				m.statusMsg = "Choose a " + customizeGroups[m.customize.group].label + " option."
				m.updateLayout()
				return m, nil
			}
			if m.customize.level == 1 {
				m.restoreCustomizePreview()
				m.customize.backToGroups()
				return m, nil
			}
			m.restoreCustomizePreview()
			m.customize.close()
			m.statusMsg = "Customization cancelled."
			m.updateLayout()
		}
		return m, nil
	}
	if m.scope.active {
		switch ks {
		case "up":
			m.scope.move(-1)
		case "down":
			m.scope.move(1)
		case "enter":
			pending := m.scope.pending
			choice := m.scope.choice() // selected scope (session/global/exit)
			m.scope.close()
			m.applyToolTogglesScoped(pending, choice.scope)
		case "q":
			// Exit without saving: discard the staged list and close everything.
			m.scope.close()
			m.applyToolTogglesScoped(nil, scopeExit)
			m.updateLayout()
		case "esc":
			// Back out to the toggles with the staged deny list intact (q exits all).
			pending := m.scope.pending
			m.scope.close()
			m.tools.reopen(pending)
		}
		return m, nil
	}
	if m.tools.active {
		switch ks {
		case "up":
			m.tools.move(-1)
		case "down":
			m.tools.move(1)
		case "space", "enter":
			m.tools.toggle()
		case "esc":
			// Stage the deny list and ask where to save it.
			m.scope.open(m.tools.pending())
			m.tools.close()
			m.statusMsg = "Choose where to save the tool changes."
			m.updateLayout()
		}
		return m, nil
	}
	if m.agents.mode == agentModePicker {
		runs := m.liveRuns()
		switch ks {
		case "up":
			m.agents.move(-1, len(runs))
		case "down":
			m.agents.move(1, len(runs))
		case "enter":
			if len(runs) > 0 {
				m.agents.clampSel(len(runs))
				m.openAgentDetail(runs[m.agents.sel].TaskID)
			}
		case "x":
			m.abortAgentByIndex(m.agents.sel)
			m.agents.clampSel(len(m.liveRuns()))
		case "esc":
			m.closeAgentsPicker()
		case "ctrl+c":
			// Preserve global quit/abort below.
		default:
			return m, nil
		}
		if ks != "ctrl+c" {
			return m, nil
		}
	}
	if m.agents.mode == agentModeDetail {
		switch ks {
		case "esc":
			m.closeAgentDetail()
			return m, nil
		case "x":
			m.abortAgentByIndex(-1)
			return m, nil
		case "ctrl+o":
			if m.agents.viewTr != nil {
				m.agents.viewTr.toggleExpand()
			}
			m.refreshViewport()
			return m, nil
		case "pgup":
			m.viewport.ScrollUp(m.viewport.Height() / 2)
			return m, nil
		case "pgdown":
			m.viewport.ScrollDown(m.viewport.Height() / 2)
			return m, nil
		case "ctrl+g":
			if m.ready {
				m.viewport.GotoBottom()
			}
			return m, nil
		case "ctrl+c":
			// Preserve global quit/abort below.
		default:
			return m, nil
		}
	}
	if m.keyFor.ID != "" {
		switch ks {
		case "esc":
			m.keyInput.Reset()
			m.keyFor = modelcatalog.Provider{}
			m.providers.active = true
			m.statusMsg = "Provider edit cancelled."
			m.updateLayout()
			return m, nil
		case "enter":
			return m.saveProviderKey()
		}
		var cmd tea.Cmd
		m.keyInput, cmd = m.keyInput.Update(k)
		return m, cmd
	}
	if m.providers.active {
		switch ks {
		case "up":
			m.providers.move(-1)
		case "down":
			m.providers.move(1)
		case "enter":
			return m.openProviderKeyEntry()
		case "esc":
			m.providers.close()
			m.statusMsg = "Provider selection cancelled."
			m.updateLayout()
		}
		return m, nil
	}
	if m.skills.active {
		switch ks {
		case "up":
			m.skills.move(-1)
			return m, nil
		case "down":
			m.skills.move(1)
			return m, nil
		case "tab", "enter":
			return m.acceptSkillPicker()
		case "esc":
			m.skills.dismiss(m.input.Value())
			m.updateLayout()
			return m, nil
		}
	}
	if m.files.active {
		switch ks {
		case "up":
			m.files.move(-1)
			return m, nil
		case "down":
			m.files.move(1)
			return m, nil
		case "tab", "enter":
			return m.acceptFilePicker()
		case "esc":
			m.files.dismiss(m.input.Value())
			m.updateLayout()
			return m, nil
		}
	}
	if m.picker.active {
		switch ks {
		case "up", "ctrl+p":
			m.picker.move(-1)
			return m, nil
		case "down", "ctrl+n":
			m.picker.move(1)
			return m, nil
		case "tab":
			return m.acceptCommandPicker(false)
		case "enter":
			return m.acceptCommandPicker(true)
		case "esc":
			m.picker.dismiss(m.input.Value())
			m.updateLayout()
			return m, nil
		}
	}
	// Any key besides the armed one (or esc, which cancels it) disarms a
	// pending-confirm so stale arms never fire after the user moved on.
	if m.pendingKey != "" && ks != m.pendingKey && ks != "esc" {
		m.disarmPending()
	}
	switch ks {
	case "ctrl+c":
		// Abort a running turn if any; otherwise clear a draft and quit (via
		// confirm). Clearing first keeps a half-typed prompt from being thrown
		// away silently: the same press both reports and preserves the intent
		// to quit.
		if m.abortActiveRun() {
			return m, nil
		}
		if !m.pendingArmed("ctrl+c") && m.clearDraft() {
			return m, m.armPendingStatus("ctrl+c", "quit", "Cleared the prompt. Press ctrl+c again to quit.")
		}
		return m.requestQuit()

	case "ctrl+p":
		return m.openCommandPalette()

	case "ctrl+o":
		m.cancelSelection()
		m.transcript.toggleExpand()
		m.refreshViewport()
		return m, nil

	case "esc":
		// Esc yields to sticky UI first: persistent selections, hover, and
		// pending-confirms clear before the run aborts.
		if m.selection != nil || m.composerSel != nil || m.hoverKind != hoverNone || m.pendingKey != "" {
			m.cancelSelection()
			m.clearComposerSelection()
			m.kitComposerRev++
			m.clearHover()
			m.disarmPending()
			m.statusMsg = ""
			return m, nil
		}
		m.abortActiveRun()
		return m, nil

	case "ctrl+v", "alt+v":
		return m.startClipboardRead()

	case "backspace":
		if m.input.Value() == "" && m.attachments.removeLast() {
			m.statusMsg = "Removed the last image attachment."
			m.updateLayout()
			return m, nil
		}

	case "enter":
		return m.submit(submitFollowUp)

	case "ctrl+enter", "ctrl+j":
		// Ctrl+Enter is distinct in terminals with keyboard enhancements. Ctrl+J
		// is retained as the unambiguous fallback for terminals that do not
		// encode the modifier on Enter.
		m.input.InsertString("\n")
		m.historyIndex = -1
		m.syncPickers()
		m.updateLayout()
		return m, nil

	case "alt+enter":
		return m.submit(submitSteering)

	case "pgup":
		m.viewport.ScrollUp(m.viewport.Height() / 2)
		return m, nil
	case "pgdown":
		m.viewport.ScrollDown(m.viewport.Height() / 2)
		return m, nil
	case "ctrl+g":
		// Jump to the latest output even while typing (ctrl+g is bound to
		// nothing in the composer). Re-pinning resumes follow-mode via the
		// AtBottom check in refreshViewport.
		if m.ready {
			m.viewport.GotoBottom()
			return m, nil
		}
		return m, nil
	case "home", "end":
		// Empty prompt: Home always jumps to the top; End re-pins only when
		// not already at the bottom (so line-end editing still works there).
		if m.input.Value() == "" && m.ready {
			if ks == "home" {
				m.viewport.GotoTop()
				return m, nil
			}
			if !m.viewport.AtBottom() {
				m.viewport.GotoBottom()
				return m, nil
			}
		}
	case "up":
		if m.input.Value() == "" || m.historyIndex >= 0 {
			if m.navigatePromptHistory(-1) {
				return m, nil
			}
		}
	case "down":
		if m.historyIndex >= 0 && m.navigatePromptHistory(1) {
			return m, nil
		}
	}

	previous := m.input.Value()
	var cmd tea.Cmd
	m.input, cmd = m.input.Update(k)
	if m.input.Value() != previous {
		m.historyIndex = -1
	}
	m.syncPickers()
	m.updateLayout()
	return m, cmd
}

func (m *model) syncPickers() {
	m.picker.sync(m.input.Value())
	if m.picker.active {
		m.skills.close()
		m.files.close()
		return
	}
	m.skills.sync(m.input.Value(), m.cwd)
	if m.skills.active {
		m.files.close()
		return
	}
	m.files.sync(m.input.Value(), m.cwd)
}

func (m *model) acceptSkillPicker() (tea.Model, tea.Cmd) {
	skill, ok := m.skills.selected()
	if !ok {
		return m, nil
	}
	value := m.input.Value()
	value = value[:m.skills.start] + "$" + skill.Name + " " + value[m.skills.end:]
	m.input.SetValue(value)
	m.skills.dismiss(value)
	m.updateLayout()
	return m, nil
}

func (m *model) acceptFilePicker() (tea.Model, tea.Cmd) {
	path, ok := m.files.selected()
	if !ok {
		return m, nil
	}
	value := m.input.Value()
	value = value[:m.files.start] + "@" + path + value[m.files.end:]
	m.input.SetValue(value)
	m.files.dismiss(value)
	m.updateLayout()
	return m, nil
}

// openCommandPalette shows every command without requiring a typed "/". The
// draft is left untouched, and accept/cancel reuse the slash menu paths.
func (m *model) openCommandPalette() (tea.Model, tea.Cmd) {
	m.picker.openAll()
	m.skills.close()
	m.files.close()
	m.updateLayout()
	return m, nil
}

func (m *model) acceptCommandPicker(submit bool) (tea.Model, tea.Cmd) {
	item, ok := m.picker.selected()
	if !ok {
		return m, nil
	}
	value := item.name
	if item.requiresArg {
		value += " "
	}
	m.input.SetValue(value)
	m.picker.dismiss(value)
	m.updateLayout()
	if submit && !item.requiresArg {
		return m.submit(submitFollowUp)
	}
	return m, nil
}

func (m *model) resumeSelectedSession() (tea.Model, tea.Cmd) {
	info, ok := m.sessions.selected()
	if !ok || m.resumeSession == nil {
		return m, nil
	}
	if info.ID == m.sessions.currentID {
		m.sessions.close()
		m.statusMsg = "Continuing current session."
		m.updateLayout()
		return m, nil
	}
	history, err := m.resumeSession(info.ID)
	if err != nil {
		m.statusMsg = "Could not resume session: " + err.Error()
		return m, nil
	}
	m.runner.resume(history)
	m.sessionTitle = info.Title
	if m.sessionTitle == "" {
		m.sessionTitle = session.Title(history)
	}
	m.hasSessionTitle = m.sessionTitle != "new"
	m.updateTerminalTitle()
	m.sessions.close()
	m.transcript.clear()
	seedTranscript(m.transcript, history)
	m.usage = types.Usage{}
	m.lastInput = 0
	m.statusMsg = "Resumed session " + info.ID + "."
	m.updateLayout()
	return m, nil
}

// onMouseWheel routes by region: the transcript scrolls, picker slots move
// the selection, everything below the panel ignores the wheel.
func (m *model) onMouseWheel(mouse tea.MouseWheelMsg) (tea.Model, tea.Cmd) {
	if mouse.Y < 0 {
		return m, nil
	}
	switch m.routeViewY(mouse.Y) {
	case hitViewport:
		m.cancelSelection()
		var cmd tea.Cmd
		m.viewport, cmd = m.viewport.Update(mouse)
		return m, cmd
	case hitPanel:
		delta := 1
		if mouse.Button == tea.MouseWheelUp {
			delta = -1
		}
		if mouse.Button != tea.MouseWheelUp && mouse.Button != tea.MouseWheelDown {
			return m, nil
		}
		m.scrollPicker(delta)
		return m, nil
	default:
		return m, nil
	}
}

// scrollPicker moves the active picker's selection, shared by wheel-over-
// panel and (via onKey) keyboard handling stays untouched.
func (m *model) scrollPicker(delta int) {
	switch {
	case m.models.active:
		m.models.move(delta)
	case m.sessions.active:
		m.sessions.move(delta)
	case m.effort.active:
		m.effort.move(delta)
	case m.customize.active:
		m.moveCustomize(delta)
	case m.providers.active:
		m.providers.move(delta)
	case m.exportPick.active:
		m.exportPick.move(delta)
	case m.files.active:
		m.files.move(delta)
	case m.skills.active:
		m.skills.move(delta)
	case m.picker.active:
		m.picker.move(delta)
	case m.agents.mode == agentModePicker:
		m.agents.move(delta, len(m.liveRuns()))
	default:
		return
	}
	m.clearHover()
}

func (m *model) transcriptPoint(x, y int) (textPoint, bool) {
	if !m.ready || y < 0 || y >= m.viewport.Height() || x < 0 || x >= m.viewport.Width() {
		return textPoint{}, false
	}
	return textPoint{row: m.viewport.YOffset() + y, col: m.viewport.XOffset() + x}, true
}

func (m *model) onMouseClick(mouse tea.MouseClickMsg) (tea.Model, tea.Cmd) {
	if mouse.Button != tea.MouseLeft {
		return m, nil
	}
	// A fresh press clears sticky state: persistent selections, hover, and
	// pending-confirms all yield to the new gesture.
	m.keepSelection = false
	m.clearHover()
	// Ctrl+click opens bare URLs in assistant blocks. A Ctrl+click never
	// starts a text selection, whether or not it lands on a link.
	if mouse.Mouse().Mod&tea.ModCtrl != 0 {
		point, ok := m.transcriptPoint(mouse.X, mouse.Y)
		if !ok || m.showWelcome() {
			m.cancelSelection()
			return m, nil
		}
		if m.ctrlClickURL(point) {
			return m, clearStatusCmd(m.statusMsg)
		}
		return m, nil
	}
	switch m.routeViewY(mouse.Y) {
	case hitPanel:
		return m.onPanelClick(mouse.Y)
	case hitStrip:
		return m.onStripClick(mouse.Y)
	case hitBelow:
		// Presses inside the composer block start a prompt-local
		// selection; the footer rows stay display-only.
		if mouse.Y >= m.composerStartY && mouse.Y < m.composerEndY {
			m.composerPress(mouse.Y-m.composerStartY, mouse.X, m.width)
		}
		return m, nil
	}
	m.clearComposerSelection()
	point, ok := m.transcriptPoint(mouse.X, mouse.Y)
	if !ok {
		m.cancelSelection()
		return m, nil
	}
	if m.showWelcome() {
		return m.onWelcomeClick(point.row)
	}
	m.trackClick(point.row)
	m.selection = &textSelection{anchor: point, current: point}
	return m, nil
}

// onWelcomeClick dispatches a click on a welcome menu row (content coords).
func (m *model) onWelcomeClick(row int) (tea.Model, tea.Cmd) {
	idx := row - m.welcomeMenu[0]
	if idx < 0 || idx >= len(welcomeMenuActions) || m.welcomeMenu[1] <= m.welcomeMenu[0] {
		m.cancelSelection()
		return m, nil
	}
	switch welcomeMenuActions[idx] {
	case "focus":
		m.cancelSelection()
		return m, nil
	case "quit":
		return m.requestQuit()
	default:
		// Slash command rows type the command and submit, exactly as if
		// the user typed it and pressed enter.
		m.input.SetValue(welcomeMenuActions[idx])
		m.syncPickers()
		return m.submit(submitFollowUp)
	}
}

// onStripClick opens the clicked agent's detail view (strip row -> run).
// The hint footer row (-1) expands the strip into the picker list instead.
func (m *model) onStripClick(y int) (tea.Model, tea.Cmd) {
	idx := y - m.stripStartY
	if idx < 0 || idx >= len(m.stripRowRuns) {
		return m, nil
	}
	runs := m.liveRuns()
	ri := m.stripRowRuns[idx]
	if ri < 0 {
		m.openAgentsPicker()
		return m, nil
	}
	if ri < len(runs) {
		m.openAgentDetail(runs[ri].TaskID)
	}
	return m, nil
}

// onPanelClick previews on first click and confirms on second click of the
// selected row.
func (m *model) onPanelClick(y int) (tea.Model, tea.Cmd) {
	idx := y - m.panelStartY
	if idx < 0 || idx >= len(m.inlineRowItems) || m.inlineRowItems[idx] < 0 {
		return m, nil
	}
	return m.confirmInlineRow(m.inlineRowItems[idx])
}

// confirmInlineRow previews on first click, confirms when the row is already
// selected. Each arm mirrors its onKey enter behavior.
func (m *model) confirmInlineRow(item int) (tea.Model, tea.Cmd) {
	switch {
	case m.models.active:
		if m.models.sel == item {
			return m.selectPickedModel()
		}
		m.models.sel = item
		return m, nil
	case m.sessions.active:
		if m.sessions.sel == item {
			return m.resumeSelectedSession()
		}
		m.sessions.sel = item
		return m, nil
	case m.providers.active:
		if m.providers.sel == item {
			return m.openProviderKeyEntry()
		}
		m.providers.sel = item
		return m, nil
	case m.effort.active:
		if m.effort.sel == item {
			return m.applyEffort(m.effort.selected().effort)
		}
		m.effort.sel = item
		return m, nil
	case m.customize.active:
		if m.customize.sel == item {
			return m.confirmCustomize()
		}
		// The click index comes from the last painted row map, which belongs to
		// whichever level was on screen; clamp it to the level we are on now.
		if h := m.customize.height(); item >= 0 && item < h {
			m.customize.sel = item
		}
		return m, nil
	case m.tools.active:
		if m.tools.sel == item {
			m.tools.toggle()
			return m, nil
		}
		if item >= 0 && item < len(m.tools.names) {
			m.tools.sel = item
		}
		return m, nil
	case m.scope.active:
		if item < 0 || item >= len(scopeChoices) {
			return m, nil
		}
		if m.scope.sel == item {
			pending := m.scope.pending
			choice := scopeChoices[item]
			m.scope.close()
			m.applyToolTogglesScoped(pending, choice.scope)
			return m, nil
		}
		m.scope.sel = item
		return m, nil
	case m.exportPick.active:
		if m.exportPick.sel == item {
			return m.confirmExportPick()
		}
		m.exportPick.sel = item
		return m, nil
	case m.files.active:
		if m.files.sel == item {
			return m.acceptFilePicker()
		}
		m.files.sel = item
		return m, nil
	case m.skills.active:
		if m.skills.sel == item {
			return m.acceptSkillPicker()
		}
		m.skills.sel = item
		return m, nil
	case m.picker.active:
		if m.picker.sel == item {
			return m.acceptCommandPicker(true)
		}
		m.picker.sel = item
		return m, nil
	case m.agents.mode == agentModePicker:
		if m.agents.sel == item {
			runs := m.liveRuns()
			if item >= 0 && item < len(runs) {
				m.openAgentDetail(runs[item].TaskID)
			}
			return m, nil
		}
		m.agents.sel = item
		return m, nil
	default:
		return m, nil
	}
}

// confirmExportPick runs the export picker's enter behavior, shared by
// keyboard and second-click confirm.
func (m *model) confirmExportPick() (tea.Model, tea.Cmd) {
	m.exportFormat = m.exportPick.format()
	m.exportPick.close()
	m.exportName.SetValue(export.DefaultFilename(m.sessionTitle))
	m.exportName.Focus()
	m.statusMsg = "Enter a file name, then press enter to export."
	m.updateLayout()
	return m, nil
}

func (m *model) onMouseMotion(mouse tea.MouseMotionMsg) (tea.Model, tea.Cmd) {
	// Button-held motion extends whichever drag is active: a composer
	// drag copies only the typed prompt, a transcript drag (below).
	if mouse.Button == tea.MouseLeft {
		if m.composerSel != nil {
			row := mouse.Y - m.composerStartY
			if m.composerDrag(row, mouse.X, m.width) {
				// View repaints the composer block with the highlight.
			}
			return m, nil
		}
		if m.selection == nil {
			return m, nil
		}
		point, ok := m.transcriptPoint(mouse.X, mouse.Y)
		if !ok {
			return m, nil
		}
		m.selection.current = point
		m.selection.dragged = point != m.selection.anchor
		m.refreshViewport()
		return m, nil
	}
	m.updateHover(mouse.X, mouse.Y)
	return m, nil
}

func (m *model) onMouseRelease(mouse tea.MouseReleaseMsg) (tea.Model, tea.Cmd) {
	if m.composerSel != nil {
		if mouse.Button != tea.MouseLeft && mouse.Button != tea.MouseNone {
			return m, nil
		}
		cmd := m.composerRelease(mouse.Y-m.composerStartY, mouse.X, m.width)
		return m, cmd
	}
	if m.selection == nil || (mouse.Button != tea.MouseLeft && mouse.Button != tea.MouseNone) {
		return m, nil
	}
	if point, ok := m.transcriptPoint(mouse.X, mouse.Y); ok {
		m.selection.current = point
		m.selection.dragged = m.selection.dragged || point != m.selection.anchor
	}
	content := m.transcript.render(m.width)
	selection := *m.selection
	if !selection.dragged {
		// No drag: multi-click expands the press (word/paragraph) and the
		// highlight persists until the next click, scroll, or esc.
		lines := strings.Split(ansi.Strip(content), "\n")
		switch {
		case m.clickCount >= 3:
			selection.anchor, selection.current = expandParagraph(lines, selection.anchor.row)
			selection.dragged = true
		case m.clickCount == 2:
			selection.anchor, selection.current = expandWord(lines, selection.anchor.row, selection.anchor.col)
			selection.dragged = selection.current != selection.anchor
		}
	}
	// A selection wholly inside one user bubble copies the sent message
	// slice, never the rendered card chrome (bubble_selection.go),
	// matching the kit path.
	if text, ok := m.bubbleSelectedText(m.width, selection); ok {
		text = strings.TrimRight(text, "\n")
		if text == "" {
			m.cancelSelection()
			return m, nil
		}
		if err := m.clipboardWrite(text); err != nil {
			m.statusMsg = "Could not copy selection: " + err.Error()
			return m, nil
		}
		if m.clickCount >= 2 {
			m.keepSelection = true
			m.selection = &selection
			m.refreshViewport()
			return m, m.pushToast(fmt.Sprintf("Copied %d characters (selection kept).", len([]rune(text))))
		}
		m.cancelSelection()
		return m, m.pushToast(fmt.Sprintf("Copied %d characters.", len([]rune(text))))
	}
	text := selectedRenderedText(content, selection)
	if text == "" {
		m.cancelSelection()
		return m, nil
	}
	if err := m.clipboardWrite(text); err != nil {
		m.statusMsg = "Could not copy selection: " + err.Error()
		return m, nil
	}
	if !selection.dragged {
		m.cancelSelection()
		return m, nil
	}
	if m.clickCount >= 2 {
		// Multi-click copy keeps the highlight so the user sees what was
		// copied; the next press clears it.
		m.keepSelection = true
		m.selection = &selection
		m.refreshViewport()
		return m, m.pushToast(fmt.Sprintf("Copied %d characters (selection kept).", len([]rune(text))))
	}
	m.cancelSelection()
	return m, m.pushToast(fmt.Sprintf("Copied %d characters.", len([]rune(text))))
}

func (m *model) cancelSelection() {
	m.keepSelection = false
	if m.selection == nil {
		return
	}
	m.selection = nil
	m.refreshViewport()
}

// startClipboardRead begins an asynchronous native clipboard read, shared by
// the paste keybindings and the /paste fallback command. It is a no-op
// while a read is already in flight so rapid repeats never stack reads.
func (m *model) startClipboardRead() (tea.Model, tea.Cmd) {
	if m.clipboardBusy {
		return m, nil
	}
	m.clipboardBusy = true
	m.statusMsg = "Reading clipboard."
	return m, readClipboardCmd(m.clipboardRead)
}

// submit starts a run while idle. During a run, Enter queues a follow-up and
// Alt+Enter injects steering into the current work.
func (m *model) submit(mode submissionMode) (tea.Model, tea.Cmd) {
	text := strings.TrimSpace(m.input.Value())
	if text == "" && m.attachments.len() == 0 {
		// Empty Enter with a live agent strip expands the strip into the
		// navigable /agents list in the same slot — the "click through the
		// small list" gesture, keyboard edition. Typing stays untouched:
		// any non-empty draft submits normally.
		if m.agents.mode == agentModeStrip && len(m.liveRuns()) > 0 && m.input.Value() == "" {
			m.openAgentsPicker()
		}
		return m, nil
	}
	if m.clipboardBusy {
		m.statusMsg = "Wait for the clipboard image to finish loading."
		return m, nil
	}
	if m.abortRequested {
		m.statusMsg = "Wait for the current run to finish aborting."
		return m, nil
	}
	m.picker.close()
	m.skills.close()
	m.files.close()
	m.updateLayout()
	if isSlashCommandText(text) {
		m.input.Reset()
		m.historyIndex = -1
		// Resetting shrinks a grown composer, so the transcript reclaims its rows.
		m.updateLayout()
		return m.runCommand(text)
	}
	content, err := m.promptContent(text)
	if err != nil {
		m.statusMsg = err.Error()
		return m, nil
	}
	attachmentCount := m.attachments.len()
	content, err = m.attachments.appendTo(content)
	if err != nil {
		m.statusMsg = err.Error()
		return m, nil
	}
	display := text
	if attachmentCount > 0 {
		display = attachmentDisplay(text, attachmentCount)
	}
	m.addPromptHistory(text)
	m.input.Reset()
	m.attachments.clear()
	m.historyIndex = -1
	// Resetting shrinks a grown composer, so the transcript reclaims its rows.
	m.updateLayout()
	um := userMessageContent(content)

	if m.working {
		if mode == submitFollowUp {
			m.queue.EnqueueFollowUp(um)
			m.queuedFollowUps = append(m.queuedFollowUps, queuedMessage{display: display, message: um})
			// The "↳ next" line beside the composer reports queue state; no
			// status message needed.
		} else {
			m.queue.EnqueueSteering(um)
			m.queuedSteering = append(m.queuedSteering, um)
			m.statusMsg = fmt.Sprintf("Queued steering (%d pending)", m.queue.PendingCount())
		}
		// Steering is already active conversation input. Follow-ups remain beside
		// the composer until the loop begins processing them.
		if mode == submitSteering {
			m.transcript.addUser(display)
		}
		m.updateLayout()
		return m, nil
	}

	// Idle: show the user's prompt, then start a fresh run.
	return m.startRun(display, um)
}

// promptContent expands @ file mentions and then activates every known $skill
// mention. File expansion runs first so skill instructions are never scanned
// for @ paths of their own.
func (m *model) promptContent(text string) ([]types.ContentBlock, error) {
	content, err := expandPromptContent(text, m.cwd)
	if err != nil {
		return nil, err
	}
	return skills.AppendTo(content, text, m.cwd)
}

// startRun begins a fresh agent run while idle. display is echoed into the
// transcript, which lets a command send the model a longer prompt than the
// text the user actually typed. (The loop also emits message_start for this
// user message, but onAgentEvent skips RoleUser to avoid a duplicate.)
func (m *model) startRun(display string, um types.Message) (tea.Model, tea.Cmd) {
	// Only an actually sent prompt materializes a session file. A failure
	// here leaves the transcript untouched so the user can retry.
	if m.ensureSession != nil {
		if err := m.ensureSession(); err != nil {
			m.statusMsg = "Could not create session: " + err.Error()
			m.updateLayout()
			return m, nil
		}
	}
	m.transcript.addUser(display)
	m.refreshViewport()
	runCtx, cancel := context.WithCancel(m.ctx)
	m.cancel = cancel
	m.working = true
	m.abortRequested = false
	m.activePrompt = &um
	m.startedAt = time.Now()
	m.lastDoneAt = time.Time{}
	m.statusMsg = ""
	m.lastErr = nil
	return m, m.runner.start(runCtx, um)
}

// addPromptHistory stores recent submitted prompts for the current TUI session.
func (m *model) addPromptHistory(text string) {
	text = strings.TrimSpace(text)
	if text == "" || (len(m.promptHistory) > 0 && m.promptHistory[0] == text) {
		return
	}
	m.promptHistory = append([]string{text}, m.promptHistory...)
	if len(m.promptHistory) > promptHistoryLimit {
		m.promptHistory = m.promptHistory[:promptHistoryLimit]
	}
}

// navigatePromptHistory recalls older (-1) or newer (1) submitted prompts.
// It returns false when the requested direction has no history entry.
func (m *model) navigatePromptHistory(direction int) bool {
	if len(m.promptHistory) == 0 {
		return false
	}

	index := m.historyIndex - direction
	if index < -1 || index >= len(m.promptHistory) {
		return false
	}
	m.historyIndex = index
	if index == -1 {
		m.input.Reset()
	} else {
		m.input.SetValue(m.promptHistory[index])
	}
	m.syncPickers()
	m.updateLayout()
	return true
}

// isSlashCommandText reports whether text is a command the user typed rather
// than pasted content that merely begins with "/". Commands are a slash plus a
// word ("/help", "/models"). Paths ("/tmp/out.log"), C comments ("/* ... */",
// "// ..."), and a bare "/" are ordinary prompts and must not be swallowed by
// the command parser.
func isSlashCommandText(text string) bool {
	fields := strings.Fields(text)
	if len(fields) == 0 {
		return false
	}
	name := fields[0]
	if len(name) < 2 || name[0] != '/' {
		return false
	}
	for _, r := range name[1:] {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9',
			r == '-', r == '_', r == '.', r == ':':
		default:
			return false
		}
	}
	return true
}

func (m *model) runCommand(text string) (tea.Model, tea.Cmd) {
	cmd, err := parseSlashCommandWithPlugins(text, m.pluginBundle)
	if err != nil {
		m.statusMsg = err.Error()
		return m, nil
	}
	if m.working && cmd.kind != commandThinking && cmd.kind != commandUsage && cmd.kind != commandPaste && cmd.kind != commandAgents {
		m.statusMsg = "Cancel the current run before using slash commands."
		return m, nil
	}

	if mod, c, handled := m.dispatchPluginCommand(cmd); handled {
		return mod, c
	}

	switch cmd.kind {
	case commandHelp:
		m.transcript.addNotice(helpText + m.pluginHelpExtra)
		m.refreshViewport()
	case commandClear:
		m.runner.discardEvents()
		m.transcript.clear()
		m.statusMsg = "Transcript cleared; conversation context is retained."
		m.refreshViewport()
	case commandNew:
		if m.newSession == nil {
			m.statusMsg = "Unable to create a new session."
			return m, nil
		}
		if err := m.newSession(); err != nil {
			m.statusMsg = "Could not create a new session: " + err.Error()
			return m, nil
		}
		m.transcript.clear()
		m.usage = types.Usage{}
		m.lastInput = 0
		m.sessionTitle = ""
		m.hasSessionTitle = false
		m.updateTerminalTitle()
		m.statusMsg = "Started a new conversation."
		m.refreshViewport()
	case commandInit:
		return m.startRun("/init", userMessage(initPrompt))
	case commandThinking:
		return m.applyShowThinking(cmd.arg), nil
	case commandMouse:
		return m.applyMouseToggle(cmd.arg), nil
	case commandUsage:
		m.hideUsage = !m.hideUsage
		if m.hideUsage {
			m.statusMsg = "Usage sidebar hidden."
		} else {
			m.statusMsg = "Usage sidebar shown."
		}
	case commandPaste:
		return m.startClipboardRead()
	case commandModel:
		return m.openModelPicker(cmd.arg)
	case commandEffort:
		return m.openEffortPicker(cmd.arg)
	case commandProviders:
		return m.openProviderPicker()
	case commandCustomize:
		m.restoreCustomizePreview()
		m.customize.open()
		m.statusMsg = "Choose a customization group."
		m.updateLayout()
	case commandTools:
		m.openToolsPicker()
	case commandAgents:
		m.openAgentsPicker()
	case commandSkills:
		m.showSkills()
	case commandCompact:
		runCtx, cancel := context.WithCancel(m.ctx)
		m.cancel = cancel
		m.working = true
		m.abortRequested = false
		m.startedAt = time.Now()
		m.statusMsg = "Compacting context…"
		m.lastErr = nil
		return m, m.runner.compact(runCtx)
	case commandResume:
		if m.listSessions == nil || m.resumeSession == nil {
			m.statusMsg = "Unable to resume sessions."
			return m, nil
		}
		// /resume defaults to this directory: the sessions store is shared by
		// every project, and history from an unrelated cwd is almost never
		// what the user meant. /resume all is the escape hatch.
		allDirs := strings.EqualFold(strings.TrimSpace(cmd.arg), "all")
		infos, err := m.listSessions()
		if err != nil {
			m.statusMsg = "Could not list sessions: " + err.Error()
			return m, nil
		}
		if !allDirs {
			infos = session.FilterByCwd(infos, m.cwd)
		}
		if len(infos) == 0 {
			if allDirs || m.cwd == "" {
				m.statusMsg = "No sessions found."
			} else {
				m.statusMsg = "No sessions in " + collapseHome(m.cwd) + " yet. Run /resume all to browse every directory."
			}
			return m, nil
		}
		currentID := ""
		if m.currentSessionID != nil {
			currentID = m.currentSessionID()
		}
		m.sessions.openScoped(infos, currentID, allDirs)
		if allDirs {
			m.statusMsg = "Select a session to resume (all directories)."
		} else {
			m.statusMsg = "Select a session to resume."
		}
		m.updateLayout()
	case commandExport:
		if m.exportSession == nil {
			m.statusMsg = "Export is unavailable."
			return m, nil
		}
		m.exportPick.open()
		m.statusMsg = "Choose an export format."
		m.updateLayout()
	case commandRename:
		if m.renameSession == nil {
			m.statusMsg = "Unable to rename the current session."
			return m, nil
		}
		if err := m.renameSession(cmd.arg); err != nil {
			m.statusMsg = "Could not rename session: " + err.Error()
			return m, nil
		}
		m.sessionTitle = cmd.arg
		m.hasSessionTitle = true
		m.updateTerminalTitle()
		m.statusMsg = "Session renamed."
	}
	return m, nil
}

func (m *model) writeExport(overwrite bool) (tea.Model, tea.Cmd) {
	if m.exportSession == nil {
		return m, nil
	}
	path, err := m.exportSession(m.exportFormat, m.exportName.Value(), overwrite)
	if errors.Is(err, export.ErrFileExists) {
		m.exportOverwrite = true
		m.statusMsg = "File exists — enter overwrite, up/down return to name."
		m.updateLayout()
		return m, nil
	}
	if err != nil {
		m.statusMsg = "Could not export session: " + err.Error()
		return m, nil
	}
	m.exportFormat = ""
	m.exportOverwrite = false
	m.exportName.Reset()
	m.statusMsg = "Exported session to " + path
	m.updateLayout()
	return m, nil
}

// confirmCustomize handles enter at the active level: at the group list it
// opens the highlighted group, and inside a group it saves the highlighted
// setting.
func (m *model) confirmCustomize() (tea.Model, tea.Cmd) {
	if m.customize.level == 0 {
		// openGroup rewrites sel to the current choice's index, so the group
		// index has to be captured before descending.
		group := m.customize.sel
		if group < 0 || group >= len(customizeGroups) {
			m.customize.close()
			m.statusMsg = "Customization cancelled."
			m.updateLayout()
			return m, nil
		}
		m.customize.openGroup(group, m.currentCustomizeChoice(group))
		m.previewCustomizeTheme()
		m.statusMsg = "Choose a " + customizeGroups[group].label + " option."
		m.updateLayout()
		return m, nil
	}
	return m.applyCustomizeSelection()
}

// moveCustomize moves the /customize cursor and previews theme colors live, so
// each palette can be judged on the interface behind the open panel. Nothing is
// persisted until the choice is confirmed with enter.
func (m *model) moveCustomize(delta int) {
	m.customize.move(delta)
	m.previewCustomizeTheme()
}

// previewCustomizeTheme applies the highlighted theme without saving it. The
// theme active when previewing began is remembered so cancelling can restore it.
func (m *model) previewCustomizeTheme() {
	if m.customize.level != 1 || customizeGroups[m.customize.group].section != sectionTheme {
		m.restoreCustomizePreview()
		return
	}
	row := m.customize.selected()
	if row.section != sectionTheme {
		m.restoreCustomizePreview()
		return
	}
	if !m.customize.previewing {
		m.customize.previewing = true
		m.customize.previewTheme = m.themeName
	}
	if name := normalizeThemeName(row.themeName); name != m.themeName {
		m.setTheme(name)
	}
}

// restoreCustomizePreview undoes an uncommitted live theme preview.
func (m *model) restoreCustomizePreview() {
	if !m.customize.previewing {
		return
	}
	name := m.customize.previewTheme
	m.customize.previewing = false
	m.customize.previewTheme = ""
	if name != "" && normalizeThemeName(name) != m.themeName {
		m.setTheme(name)
	}
}

// currentCustomizeChoice reports the index of the choice a group is currently
// set to, so its submenu opens with the cursor on the active value.
func (m *model) currentCustomizeChoice(group int) int {
	if group < 0 || group >= len(customizeGroups) {
		return 0
	}
	choices := customizeChoices(customizeGroups[group].section)
	for i, row := range choices {
		if m.rowIsCurrent(row) {
			return i
		}
	}
	return 0
}

// applyCustomizeSelection saves whichever grouped setting the cursor sits on.
func (m *model) applyCustomizeSelection() (tea.Model, tea.Cmd) {
	if m.customize.sel < 0 || m.customize.sel >= len(m.customize.choices()) {
		return m, nil // no valid row under the cursor: save nothing
	}
	row := m.customize.selected()
	if m.customize.level == 2 {
		return m.applyStartupPlacement(row)
	}
	if m.customize.level != 1 {
		return m, nil
	}
	if row.section == sectionStartup {
		return m.beginComposerPlace(row)
	}
	if row.section == sectionTheme {
		return m.applyTheme(row)
	}
	if row.section == sectionComposer {
		return m.applyPromptStyle(row)
	}
	if row.section == sectionToolDisplay {
		return m.applyToolDisplay(row)
	}
	if row.section == sectionAnimations {
		return m.applyAnimations(row)
	}
	if row.section == sectionLoader {
		return m.applyLoader(row)
	}
	if row.section == sectionUserMessages {
		return m.applyUserAlign(row)
	}
	return m, nil
}

// beginComposerPlace stages the chosen startup style and asks the follow-up
// question. Neither answer is persisted until the placement is confirmed, so
// backing out of the second step leaves the config untouched.
func (m *model) beginComposerPlace(row customizeRow) (tea.Model, tea.Cmd) {
	m.customize.openComposerPlace(row.welcome, m.currentComposerPlace())
	m.statusMsg = "Startup style " + row.label + ": where should the composer sit?"
	m.updateLayout()
	return m, nil
}

// currentComposerPlace indexes the placement the composer currently uses, so
// the second step opens with its cursor on the active value.
func (m *model) currentComposerPlace() int {
	current := normalizeComposerPlace(string(m.composerPlace))
	for i, choice := range composerPlaceChoices {
		if choice.place == current {
			return i
		}
	}
	return 0
}

// applyUserAlign persists the chat-bubble choice and reflows cached user
// blocks immediately.
func (m *model) applyUserAlign(row customizeRow) (tea.Model, tea.Cmd) {
	if m.saveUserAlign != nil {
		if err := m.saveUserAlign(row.userAlign); err != nil {
			m.statusMsg = "Could not save customization: " + err.Error()
			return m, nil
		}
	}
	m.userAlign = row.userAlign
	m.transcript.setUserAlign(row.userAlign)
	m.customize.close()
	m.statusMsg = "User messages set to " + row.label + "."
	m.updateLayout()
	return m, nil
}

// applyAnimations persists the motion choice and applies it to the live
// transcript so pending rows switch between spinner and static marker at once.
func (m *model) applyAnimations(row customizeRow) (tea.Model, tea.Cmd) {
	if m.saveAnimations != nil {
		if err := m.saveAnimations(row.animations); err != nil {
			m.statusMsg = "Could not save customization: " + err.Error()
			return m, nil
		}
	}
	m.animations = row.animations
	m.transcript.setAnimations(row.animations)
	m.customize.close()
	label := "Off"
	if row.animations {
		label = "On"
	}
	m.statusMsg = "Animations set to " + label + "."
	m.updateLayout()
	return m, nil
}

// applyLoader persists the busy-animation choice; the footer reads the style
// on its next sync, so the change is visible immediately.
func (m *model) applyLoader(row customizeRow) (tea.Model, tea.Cmd) {
	if m.saveLoader != nil {
		if err := m.saveLoader(row.loader); err != nil {
			m.statusMsg = "Could not save customization: " + err.Error()
			return m, nil
		}
	}
	m.loader = row.loader
	m.customize.close()
	m.statusMsg = "Working loader set to " + row.label + "."
	m.updateLayout()
	return m, nil
}

// applyToolDisplay persists the transcript tool layout and applies it to the
// live transcript so the next render reflows without a restart.
func (m *model) applyToolDisplay(row customizeRow) (tea.Model, tea.Cmd) {
	if m.saveToolDisplay != nil {
		if err := m.saveToolDisplay(row.toolDisplay); err != nil {
			m.statusMsg = "Could not save customization: " + err.Error()
			return m, nil
		}
	}
	m.toolDisplay = row.toolDisplay
	m.transcript.setDensity(row.toolDisplay)
	m.customize.close()
	m.statusMsg = "Tool display set to " + row.label + "."
	m.updateLayout()
	return m, nil
}

func (m *model) applyTheme(row customizeRow) (tea.Model, tea.Cmd) {
	name := normalizeThemeName(row.themeName)
	if m.saveTheme != nil {
		if err := m.saveTheme(name); err != nil {
			m.restoreCustomizePreview()
			m.statusMsg = "Could not save customization: " + err.Error()
			return m, nil
		}
	}
	m.customize.previewing = false
	m.customize.previewTheme = ""
	m.setTheme(name)
	m.customize.close()
	m.statusMsg = "Theme set to " + row.label + "."
	m.updateLayout()
	return m, nil
}

// Keep the shared style pointers intact: transcript and model own the same theme.
func (m *model) setTheme(name string) {
	SetThemeName(name)
	m.themeName = CurrentThemeName()
	*m.th = *newTheme()
	m.md.reset()
	m.transcript.invalidate()
	m.kitComposerRev++
	m.syncComposerStyle()
}

// applyStartupPlacement saves both answers from the startup flow: the style
// staged at level 1 and the composer placement chosen at level 2.
func (m *model) applyStartupPlacement(row customizeRow) (tea.Model, tea.Cmd) {
	style := m.customize.pendingWelcome
	if style == "" {
		style = m.welcomeStyle
	}
	place := normalizeComposerPlace(string(row.place))
	if m.saveWelcomeStyle != nil {
		if err := m.saveWelcomeStyle(style); err != nil {
			m.statusMsg = "Could not save customization: " + err.Error()
			return m, nil
		}
	}
	if m.saveComposerPlace != nil {
		if err := m.saveComposerPlace(place); err != nil {
			m.statusMsg = "Could not save customization: " + err.Error()
			return m, nil
		}
	}
	m.welcomeStyle = style
	m.welcomeFrame = 0
	m.composerPlace = place
	m.customize.close()
	m.statusMsg = "Startup style set to " + welcomeStyleLabel(style) + ", composer " + strings.ToLower(row.label) + "."
	m.updateLayout()
	// The kit shell caches its band geometry; re-reserving it moves the
	// welcome group without waiting for the next terminal resize.
	if m.kit != nil && m.ready {
		m.kit.Resize(m.width, m.height)
	}
	return m, nil
}

func (m *model) applyPromptStyle(row customizeRow) (tea.Model, tea.Cmd) {
	if m.savePromptStyle != nil {
		if err := m.savePromptStyle(row.prompt); err != nil {
			m.statusMsg = "Could not save customization: " + err.Error()
			return m, nil
		}
	}
	m.promptStyle = row.prompt
	m.syncComposerStyle()
	m.customize.close()
	m.statusMsg = "Composer style set to " + row.label + "."
	m.updateLayout()
	return m, nil
}

// welcomeStyleLabel is the display name of a startup style, falling back to the
// raw id for styles no longer in the choice list.
func welcomeStyleLabel(style welcomeStyle) string {
	for _, choice := range welcomeChoices {
		if choice.style == style {
			return choice.label
		}
	}
	return string(style)
}

// syncComposerStyle fits the editable area inside the prompt surface.
func (m *model) syncComposerStyle() {
	m.input.Prompt = ""
	if m.promptStyle == promptRuled {
		m.input.Prompt = ruledPrompt
	}
	m.input.DynamicHeight = true
	m.input.MinHeight = composerMinRows
	m.input.MaxHeight = m.composerGrowthLimit()
	m.input.MaxContentHeight = composerContentRows
	styles := m.input.Styles()
	bg := m.th.tokens.Background.Raised.Base.Color()
	base := lipgloss.NewStyle().Foreground(m.th.tokens.Text.Base.Color())
	if m.promptStyle == promptDefault {
		base = base.Background(bg)
	}
	styles.Focused.Base, styles.Blurred.Base = base, base
	styles.Focused.Text, styles.Blurred.Text = base, base
	styles.Focused.CursorLine, styles.Blurred.CursorLine = base, base
	styles.Focused.Placeholder = base.Foreground(m.th.tokens.Text.Muted.Color())
	styles.Blurred.Placeholder = styles.Focused.Placeholder
	m.input.SetStyles(styles)
	m.KitSetComposerWidth(max(1, m.width))
}

// composerGrowthLimit is the tallest the textarea may render on this
// terminal, leaving room for its chrome (rules or box border), the
// surrounding chrome, and a few transcript rows.
func (m *model) composerGrowthLimit() int {
	if m.height <= 0 {
		return composerMaxRows
	}
	chrome := composerChromeRows
	if m.promptStyle == promptDefault {
		chrome = 4
	}
	budget := m.height - chromeHeight - chrome - composerReserve
	return max(composerMinRows, min(composerMaxRows, budget))
}

func (m *model) openProviderPicker() (tea.Model, tea.Cmd) {
	if m.availableProviders == nil || m.providerConfigured == nil || m.configureProvider == nil {
		m.statusMsg = "Provider configuration is unavailable."
		return m, nil
	}
	items := m.availableProviders()
	if len(items) == 0 {
		m.statusMsg = "No compatible providers are available in the catalog yet."
		return m, nil
	}
	m.providers.open(items)
	m.statusMsg = "Select a provider to add or replace its API key."
	m.updateLayout()
	return m, nil
}

func (m *model) openProviderKeyEntry() (tea.Model, tea.Cmd) {
	provider, ok := m.providers.selected()
	if !ok {
		return m, nil
	}
	if m.providerIsCustom != nil && m.providerIsCustom(provider.ID) {
		m.statusMsg = provider.Name + " is managed as a custom provider. Delete or rename it in `myagent auth` to use the built-in configuration."
		return m, nil
	}
	m.providers.active = false
	m.keyFor = provider
	m.keyInput.SetValue(m.providerAPIKey(provider.ID))
	m.keyInput.Placeholder = "API key for " + provider.Name
	cmd := m.keyInput.Focus()
	if m.providerConfigured(provider.ID) {
		m.statusMsg = "Replace the masked API key, then press enter to save."
	} else {
		m.statusMsg = "Enter API key, then press enter to save."
	}
	m.updateLayout()
	return m, cmd
}

func (m *model) saveProviderKey() (tea.Model, tea.Cmd) {
	key := strings.TrimSpace(m.keyInput.Value())
	if key == "" {
		m.statusMsg = "An API key is required."
		return m, nil
	}
	if err := m.configureProvider(m.keyFor, key); err != nil {
		m.statusMsg = "Could not save provider: " + err.Error()
		return m, nil
	}
	name := m.keyFor.Name
	m.keyInput.Reset()
	m.keyFor = modelcatalog.Provider{}
	m.providers.active = true
	m.statusMsg = name + " configured."
	m.updateLayout()
	return m, nil
}

// openModelSearch shows the attached model menu and turns the composer into
// its search field: the query is the editable composer text, with a matching
// placeholder and top-border label.
func (m *model) openModelSearch(items []modelcatalog.Model, query string) {
	m.models.open(items, query)
	m.input.Placeholder = modelSearchPlaceholder
	m.input.SetValue(query)
	m.kitComposerRev++
}

// closeModelSearch dismisses the attached model menu and restores the normal
// prompt placeholder and an empty composer.
func (m *model) closeModelSearch() {
	m.models.close()
	m.input.Reset()
	m.input.Placeholder = composerPlaceholder
	m.historyIndex = -1
	m.kitComposerRev++
}

func (m *model) openModelPicker(query string) (tea.Model, tea.Cmd) {
	if m.availableModels == nil || m.selectModel == nil {
		m.statusMsg = "Model selection is unavailable."
		return m, nil
	}
	items := m.availableModels()
	if len(items) == 0 && m.discoverModels != nil {
		// Nothing in the catalog for the configured providers (offline first
		// run, or an endpoint models.dev does not know). Open the picker
		// anyway and populate it from the provider's live /v1/models listing.
		if cmd := m.discoverActiveProviderModels(); cmd != nil {
			m.openModelSearch(items, query)
			m.statusMsg = "Catalog unavailable; discovering models from the provider…"
			m.updateLayout()
			return m, cmd
		}
	}
	if len(items) == 0 {
		m.statusMsg = "No catalog models are available for configured providers."
		return m, nil
	}
	for _, item := range items {
		if strings.EqualFold(item.Ref(), strings.TrimSpace(query)) {
			return m.applyModel(item)
		}
	}
	cmd := m.discoverActiveProviderModels()
	// The composer doubles as the filter field for the attached menu, the
	// same way it does for the typed "/" and "@" pickers.
	m.openModelSearch(items, query)
	m.statusMsg = "Search models, use up/down, enter selects, esc cancels."
	if m.kit != nil {
		m.statusMsg = ""
	}
	m.updateLayout()
	return m, cmd
}

// discoverActiveProviderModels live-refreshes the picker with the active
// provider's own /v1/models listing in the background. The catalog-backed
// list opens the picker immediately; discovered IDs merge in when the
// lookup returns. Failures are silent because the catalog remains usable.
func (m *model) discoverActiveProviderModels() tea.Cmd {
	if m.discoverModels == nil {
		return nil
	}
	provider, _, ok := strings.Cut(strings.TrimSpace(m.modelID), "/")
	provider = strings.TrimSpace(provider)
	if !ok || provider == "" || m.discovering == provider {
		return nil
	}
	m.discovering = provider
	target := provider
	return func() tea.Msg {
		ids, err := m.discoverModels(m.ctx, target)
		return modelsDiscoveredMsg{provider: target, models: ids, err: err}
	}
}

func (m *model) selectPickedModel() (tea.Model, tea.Cmd) {
	item, ok := m.models.selected()
	if !ok {
		return m, nil
	}
	return m.applyModel(item)
}

func (m *model) applyModel(item modelcatalog.Model) (tea.Model, tea.Cmd) {
	provider, selected, err := m.selectModel(item.Provider, item.ID)
	if err != nil {
		m.statusMsg = "Could not select model: " + err.Error()
		return m, nil
	}
	m.runner.setModel(provider, selected)
	if effort, err := llm.NormalizeEffort(selected, m.runner.cfg.Effort); err == nil {
		m.runner.setEffort(effort)
	} else {
		m.runner.setEffort("")
	}
	m.modelID = item.Ref()
	m.closeModelSearch()
	m.statusMsg = "Model set to " + item.Ref() + "."
	m.updateLayout()
	return m, nil
}

// openToolsPicker opens the /tools multi-select panel over the currently
// active registry. The base registry lists every tool a profile could use;
// the pending deny set starts from the persisted disabledTools.
func (m *model) openToolsPicker() {
	reg := m.baseRegistry
	if m.activeProfile != "" && m.pluginBundle != nil {
		if applied, err := plugin.Apply(m.pluginBundle, m.baseRegistry, m.basePrompt, m.cwd, m.activeProfile); err == nil && applied.Registry != nil {
			reg = applied.Registry
		}
	}
	m.tools.open(reg, m.disabledTools)
	m.statusMsg = "Toggle tools with space, then esc to save."
	m.updateLayout()
}

func (m *model) openEffortPicker(value string) (tea.Model, tea.Cmd) {
	value = strings.TrimSpace(value)
	if strings.EqualFold(value, "default") {
		return m.applyEffort("")
	}
	if value != "" {
		effort, err := llm.ParseEffort(value)
		if err != nil {
			m.statusMsg = err.Error()
			return m, nil
		}
		return m.applyEffort(effort)
	}
	m.effort.open(m.runner.cfg.Effort)
	m.statusMsg = "Choose reasoning effort — saved as the myagent default."
	m.updateLayout()
	return m, nil
}

// applyShowThinking flips (no arg) or sets ("on"/"off") the transcript's
// thinking visibility. It is a pure display toggle, so it is also allowed
// while a run is streaming.
func (m *model) applyShowThinking(arg string) tea.Model {
	var show bool
	switch strings.ToLower(strings.TrimSpace(arg)) {
	case "":
		show = !m.transcript.showThinking
	case "on", "true", "yes", "1":
		show = true
	case "off", "false", "no", "0":
		show = false
	default:
		m.statusMsg = "usage: /thinking [on|off]"
		return m
	}
	m.transcript.setShowThinking(show)
	if show {
		m.statusMsg = "Thinking shown."
	} else {
		m.statusMsg = "Thinking hidden."
	}
	m.refreshViewport()
	return m
}

// applyMouseToggle flips mouse reporting: on means clicks, wheel, drag
// selection, and hover; off restores native terminal selection (grok's
// ToggleMouseCapture). The View's MouseMode applies on the next frame.
func (m *model) applyMouseToggle(arg string) tea.Model {
	on := !m.mouseCapture
	switch strings.ToLower(strings.TrimSpace(arg)) {
	case "":
	case "on", "true", "yes", "1":
		on = true
	case "off", "false", "no", "0":
		on = false
	default:
		m.statusMsg = "usage: /mouse [on|off]"
		return m
	}
	m.mouseCapture = on
	m.clearHover()
	m.cancelSelection()
	if on {
		m.statusMsg = "Mouse reporting on: clicks, wheel, and hover."
	} else {
		m.statusMsg = "Mouse reporting off: native terminal selection."
	}
	return m
}

func (m *model) applyEffort(effort llm.Effort) (tea.Model, tea.Cmd) {
	effort, err := llm.NormalizeEffort(m.runner.cfg.Model, effort)
	if err != nil {
		m.statusMsg = err.Error()
		return m, nil
	}
	m.runner.setEffort(effort)
	m.effort.close()
	// Persist the choice as the myagent default so it survives restarts,
	// mirroring how /models persists DefaultModel. Selecting the provider
	// default clears the saved value.
	if m.saveDefaultEffort != nil {
		if err := m.saveDefaultEffort(effort); err != nil {
			m.statusMsg = "Could not save default effort: " + err.Error()
			m.updateLayout()
			return m, nil
		}
	}
	m.defaultEffort = effort
	m.baseEffort = effort
	if effort == "" {
		m.statusMsg = "Reasoning effort reset to provider default (saved as myagent default)."
	} else {
		m.statusMsg = "Reasoning effort set to " + string(effort) + " (saved as myagent default)."
	}
	m.updateLayout()
	return m, nil
}

// onAgentEvent updates the transcript from a single AgentEvent, mirroring pi's
// component reactions.
func (m *model) onAgentEvent(ev types.AgentEvent) tea.Cmd {
	switch ev.Type {
	case types.EventMessageStart:
		if ev.Message != nil {
			switch ev.Message.Role {
			case types.RoleUser:
				if ev.Message.Source != "" {
					// System-generated (e.g. subagent completion): never matches a
					// human prompt or queued input; rendered on message_end.
				} else if m.activePrompt != nil && sameUserMessage(*m.activePrompt, *ev.Message) {
					m.activePrompt = nil
				} else if i := messageIndex(m.queuedSteering, *ev.Message); i >= 0 {
					m.queuedSteering = append(m.queuedSteering[:i], m.queuedSteering[i+1:]...)
				} else if i := queuedMessageIndex(m.queuedFollowUps, *ev.Message); i >= 0 {
					queued := m.queuedFollowUps[i]
					m.queuedFollowUps = append(m.queuedFollowUps[:i], m.queuedFollowUps[i+1:]...)
					m.transcript.addUser(queued.display)
					m.statusMsg = ""
					m.updateLayout()
				}
			case types.RoleAssistant:
				m.transcript.beginAssistant()
			}
		}
	case types.EventMessageUpdate:
		ame := ev.AssistantMessageEvent
		if ame == nil || ame.Delta == "" {
			break
		}
		switch ame.Type {
		case "text_delta":
			m.transcript.appendAssistantDelta(ame.Delta)
		case "thinking_start":
			m.transcript.beginThinking()
		case "thinking_delta":
			m.transcript.appendThinkingDelta(ame.Delta)
		case "thinking_end":
			m.transcript.endThinking()
		}
	case types.EventMessageEnd:
		if ev.Message != nil {
			switch ev.Message.Role {
			case types.RoleUser:
				if ev.Message.Source == types.SourceSubagentCompletion {
					m.transcript.addCompletionNotice(textOf(*ev.Message))
				}
			case types.RoleAssistant:
				if ev.Message.Usage != nil {
					m.addUsage(*ev.Message.Usage)
				}
				if ev.Message.StopReason == types.StopAborted {
					m.transcript.addErrorText("Operation aborted")
				} else if ev.Message.StopReason == types.StopError && ev.Message.ErrorMessage != "" {
					m.transcript.addErrorText("Error: " + ev.Message.ErrorMessage)
				}
				m.transcript.endAssistant()
			}
		}
	case types.EventToolExecutionStart:
		m.transcript.startTool(ev.ToolCallID, ev.ToolName, ev.Args)
	case types.EventToolExecutionEnd:
		m.transcript.endTool(ev.ToolCallID, ev.Result, ev.IsError)
	case types.EventCompactionEnd:
		if ev.Compaction != nil {
			m.transcript.addNotice(fmt.Sprintf(
				"∼ Context compacted: %d → %d tokens (kept recent history).",
				ev.Compaction.TokensBefore, ev.Compaction.TokensAfter,
			))
		}
	case types.EventRetry:
		m.transcript.addRetryNotice(fmt.Sprintf(
			"∼ Provider error, retrying… (attempt %d/%d)",
			ev.Attempt, ev.MaxAttempts,
		), ev.RetryError)
	}
	// Streamed text and reasoning arrive as one event per token. Repainting on
	// each one costs a full transcript compose, so only the final flush of a
	// burst counts: deltas defer to the ticker (tickMsg) while every structural
	// event paints immediately.
	if ev.Type == types.EventMessageUpdate {
		m.markViewDirty()
		return nil
	}
	m.refreshViewport()
	return nil
}

func (m *model) addUsage(u types.Usage) {
	m.usage.Input += u.Input
	m.usage.Output += u.Output
	m.usage.CacheRead += u.CacheRead
	m.usage.CacheWrite += u.CacheWrite
	m.usage.Cost.Total += u.Cost.Total
	// The input count of the latest completed turn is the best estimate of
	// current context-window occupancy (provider-reported, not cumulative).
	if u.Input > 0 {
		m.lastInput = u.Input
	}
}

// refreshViewport re-renders the transcript into the viewport. It follows new
// output only when the user was already at the bottom (follow-mode), so
// scrolling up mid-run inspects history instead of being yanked back down.
// Press End to re-pin to latest.
//
// This is the expensive path (transcript compose + viewport content split), so
// streaming deltas deliberately do not call it: they mark the view dirty with
// markViewDirty and let the ticker flush once per frame. See paintPending.
func (m *model) refreshViewport() {
	if !m.ready {
		return
	}
	if m.kit != nil {
		m.kit.Sync()
		return
	}
	atBottom := m.viewport.AtBottom()
	var content string
	if m.agents.mode == agentModeDetail && m.agents.viewTr != nil {
		content = m.agents.viewTr.render(m.width)
		if header := m.agentDetailHeader(); header != "" {
			content = header + "\n" + content
		}
	} else {
		content = m.transcript.render(m.width)
		if m.showWelcome() {
			content = m.renderWelcome()
		} else if m.selection != nil {
			if painted := m.paintBubbleSelection(content, m.width, *m.selection); painted != content {
				content = painted
			} else {
				content = renderTextSelection(content, m.selection, m.th.selection)
			}
		}
	}
	m.viewport.SetContent(content)
	if m.selection == nil && atBottom {
		m.viewport.GotoBottom()
	}
	m.paintPending = false
}

// markViewDirty records that the view needs a repaint. Cheap and idempotent;
// streaming deltas use it so one frame is composed per tick instead of one per
// token.
func (m *model) markViewDirty() {
	if m.kit == nil && m.ready {
		m.paintPending = true
	}
}

// paintPending flushes a deferred streaming repaint. Without this the final
// delta of a stream could sit unrendered until the next unrelated event.
func (m *model) paintPendingView() {
	if m.paintPending {
		m.refreshViewport()
	}
}

func (m *model) showWelcome() bool {
	return !m.hasSessionTitle && len(m.transcript.blocks) == 0
}

// renderWelcome returns the transient empty-session content. It deliberately
// lives outside the transcript so it is never persisted as conversation
// history and disappears as soon as the first prompt gives the session a title.
func (m *model) renderWelcome() string {
	// V2 surfaces (welcome.go): stacked text layout for Default, braille
	// tiers + hero box for Myagent. Animated styles keep their old renderer.
	if m.welcomeStyle == welcomeMyagent {
		return m.renderMyagentWelcome()
	}
	if m.welcomeStyle == welcomeDefault {
		return m.renderDefaultWelcome()
	}
	title := centerLine(m.th.cmdPickerSel.Render("myagent"), m.width)
	if m.welcomeStyle == welcomeBanner && m.width >= bannerMinWidth {
		title = m.renderBanner()
	}
	if m.width < 24 {
		if m.welcomeStyle == welcomeOrb {
			return m.renderOrb(true) + "\n\n" + title
		}
		return title
	}

	subtitle := centerLine(m.th.muted.Render("Your terminal coding agent"), m.width)
	hint := m.welcomeHint()
	compact := m.welcomeViewportHeight() < 14

	switch m.welcomeStyle {
	case welcomeOrb:
		return m.renderOrb(compact) + "\n\n" + title + "\n" + subtitle + "\n\n" + hint
	case welcomeBanner:
		// The block letters already carry the wordmark; the subtitle would only
		// crowd them.
		return title + "\n\n" + hint
	case welcomeWave:
		return title + "\n" + subtitle + "\n\n" + m.renderWave() + "\n\n" + hint
	case welcomeRain:
		return m.renderRain(compact, title, subtitle)
	case welcomeFill:
		if m.width < wordmarkWidth+4 {
			break
		}
		// The filling letters are the wordmark; a text title would duplicate it.
		return m.renderFill() + "\n\n" + hint
	}
	return title + "\n" + subtitle + "\n\n" + hint
}

// welcomeFrameCount is the shared animation cycle length for every animated
// welcome style. 96 divides evenly by the orb's 32-frame period, so the orb
// keeps its original cadence while wave/rain/banner get a longer loop.
const welcomeFrameCount = 96

// bannerRows is a two-row half-block rendering of "myagent". Cells animate by
// color only; the silhouette never changes, so the layout cannot jitter.
var bannerRows = [2]string{
	"█▀▄▀█ █ █ ▄▀█ █▀▀ █▀▀ █▄ █ ▀█▀",
	"█ ▀ █ ▀█▀ █▀█ █▄█ ██▄ █ ▀█  █ ",
}

// bannerMinWidth is the terminal width below which the banner falls back to the
// plain centered title.
const bannerMinWidth = 34

// renderBanner draws the block-letter wordmark with a bright highlight band
// sweeping horizontally through it.
func (m *model) renderBanner() string {
	bannerWidth := len([]rune(bannerRows[0]))
	// Sweep travels the full width plus a lead-in/out so the band enters and
	// exits cleanly rather than popping at the edges.
	span := float64(bannerWidth) + 8
	head := span*float64(m.welcomeFrame)/welcomeFrameCount - 4

	rows := make([]string, 0, len(bannerRows))
	for _, row := range bannerRows {
		var sb strings.Builder
		for x, cell := range []rune(row) {
			if cell == ' ' {
				sb.WriteRune(' ')
				continue
			}
			switch distance := math.Abs(float64(x) - head); {
			case distance < 2:
				sb.WriteString(m.th.orbBright.Render(string(cell)))
			case distance < 5:
				sb.WriteString(m.th.orbMedium.Render(string(cell)))
			default:
				sb.WriteString(m.th.orbDim.Render(string(cell)))
			}
		}
		rows = append(rows, centerLine(sb.String(), m.width))
	}
	return strings.Join(rows, "\n")
}

// waveGlyphs ramps from an empty cell to a full one; the ripple picks a glyph
// per column from a scrolling sine so the crest appears to travel sideways.
var waveGlyphs = []rune{'▁', '▂', '▃', '▄', '▅', '▆', '▅', '▄', '▃', '▂'}

// renderWave draws a single scrolling sine ripple, brightest at its crests.
func (m *model) renderWave() string {
	width := min(max(m.width-8, 12), 48)
	phase := 2 * math.Pi * float64(m.welcomeFrame) / welcomeFrameCount

	var sb strings.Builder
	for x := range width {
		// Two summed sines keep the ripple from looking mechanically periodic.
		height := 0.6*math.Sin(float64(x)*0.35-phase*2) + 0.4*math.Sin(float64(x)*0.13-phase)
		glyph := waveGlyphs[int((height+1)/2*float64(len(waveGlyphs)-1)+0.5)]
		switch {
		case height > 0.55:
			sb.WriteString(m.th.orbBright.Render(string(glyph)))
		case height > -0.2:
			sb.WriteString(m.th.orbMedium.Render(string(glyph)))
		default:
			sb.WriteString(m.th.orbDim.Render(string(glyph)))
		}
	}
	return centerLine(sb.String(), m.width)
}

// Rain density knobs. Drops are scattered by a per-column hash, so these
// tune how heavy the field reads without touching layout, timing, or the
// text overlay. Lower rainColumnPct = more empty sky; longer periods = more
// vertical space between drops in a column.
const (
	// rainColumnPct is the share of columns that carry drops at all. The
	// rest stay empty, which is what keeps a wide terminal from looking
	// like a solid curtain.
	rainColumnPct = 62
	// rainPeriodBase/rainPeriodSpread bound each column's fall period in
	// rows (periods run base … base+spread-1).
	rainPeriodBase   = 13
	rainPeriodSpread = 9
)

// renderRain fills the whole viewport with falling rain, then seats the
// title, hint, and clickable menu ON the rain's own vertical grid — no
// separate flex container. Text rows replace rain cells in place. Drop
// positions come from a hash of the column, so the field is deterministic
// and stable across renders at the same frame.
func (m *model) renderRain(compact bool, centeredRows ...string) string {
	height := m.welcomeViewportHeight()
	if height < 7 {
		height = 7
	}
	m.recordRainMenu(compact, centeredRows)

	rows := make([]string, 0, height)
	for y := 0; y < height; y++ {
		rows = append(rows, m.rainRow(y, height, compact, centeredRows))
	}
	return strings.Join(rows, "\n")
}

// recordRainMenu anchors the menu to the rain grid and records its rows for
// mouse clicks. The menu slot opens below the title block; because the menu
// is clickable content (welcomeMenu range) it is always laid out in full,
// even when the viewport is short.
func (m *model) recordRainMenu(compact bool, centeredRows []string) {
	height := m.welcomeViewportHeight()
	if height < 7 {
		height = 7
	}
	titleRow := m.rainTitleRow(len(centeredRows), height, compact)
	menuStart := titleRow + len(centeredRows) + 1
	m.welcomeMenu = [2]int{menuStart, menuStart + len(welcomeMenuItems)}
}

// rainTitleRow picks the title block's first row: biased about a quarter
// down the viewport (like the default welcome's /3 weighting) so the rain
// has real sky above it, tightened when the viewport is short.
func (m *model) rainTitleRow(blockRows, height int, compact bool) int {
	if compact {
		return max(1, (height-blockRows-len(welcomeMenuItems)-5)/3)
	}
	row := height / 4
	if row+blockRows+1+len(welcomeMenuItems)+3 > height {
		row = max(1, height-blockRows-1-len(welcomeMenuItems)-3)
	}
	return row
}

// rainHint returns the width-appropriate hint text, mirroring renderWelcome.
func (m *model) rainHint() string {
	plain := m.welcomeHintPlain()
	if m.width > 1 && lipgloss.Width(plain) > m.width {
		plain = ansi.Truncate(plain, m.width, "…")
	}
	return plain
}

// rainRow renders one viewport row: a rain cell row spanning the full
// width, with the title block, clickable menu, and hint drawn OVER the
// rain — the drops keep falling behind the text instead of splitting the
// sky into separate fields above and below it.
func (m *model) rainRow(y, height int, compact bool, centeredRows []string) string {
	titleRow := m.rainTitleRow(len(centeredRows), height, compact)
	menuStart := titleRow + len(centeredRows) + 1
	hintRow := menuStart + len(welcomeMenuItems) + 1

	var sb strings.Builder
	for x := 0; x < m.width; x++ {
		// Thin the field: only a share of columns carry drops at all, so a
		// wide terminal reads as scattered rain instead of a solid curtain.
		if rainHash(x*31+5)%100 >= rainColumnPct {
			sb.WriteRune(' ')
			continue
		}
		cell := ' '
		var style lipgloss.Style
		// Each column runs its own drop on a column-specific period and
		// offset, so the field never falls in lockstep. Longer periods leave
		// more empty sky between drops. Drops fall one row per frame; the
		// head glows brighter than its fading tail.
		period := rainPeriodBase + rainHash(x)%rainPeriodSpread
		offset := rainHash(x*7+1) % period
		pos := (m.welcomeFrame + offset) % period
		switch {
		case pos == y%period:
			cell, style = '│', m.th.orbBright
		case pos == (y+1)%period:
			cell, style = '·', m.th.orbMedium
		}
		if cell == ' ' {
			sb.WriteRune(' ')
			continue
		}
		sb.WriteString(style.Render(string(cell)))
	}
	row := strings.TrimRight(sb.String(), " ")

	// Text slots replace the rain segment they cover, leaving the drops on
	// either side visible so the field reads as one continuous sky.
	if y >= titleRow && y < titleRow+len(centeredRows) {
		return overlayRainCell(row, centeredRows[y-titleRow], m.width)
	}
	if y >= menuStart && y < menuStart+len(welcomeMenuItems) {
		return overlayRainCell(row, m.rainMenuRow(y-menuStart), m.width)
	}
	if y == hintRow {
		return overlayRainCell(row, centerLine(m.th.muted.Render(m.rainHint()), m.width), m.width)
	}
	return row
}

// overlayRainCell draws a centered text row over a rain row: the text
// replaces the rain segment it covers while the drops on either side stay
// visible, so the field reads as one continuous sky behind the words. Both
// rows are ANSI-styled, so the merge works on plain cells: rain cells are
// spaces or drop glyphs, text cells are spaces or content. Text wins every
// non-space slot; styled rain wins only where the text row is blank.
func overlayRainCell(rainRow, textRow string, width int) string {
	rainCells := ansiCells(rainRow)
	textCells := ansiCells(textRow)
	out := make([]string, width)
	for x := 0; x < width; x++ {
		var rain, text string
		if x < len(rainCells) {
			rain = rainCells[x]
		}
		if x < len(textCells) {
			text = textCells[x]
		}
		if plainCell(text) != " " && plainCell(text) != "" {
			out[x] = text
			continue
		}
		if rain == "" {
			out[x] = " "
			continue
		}
		out[x] = rain
	}
	return strings.TrimRight(strings.Join(out, ""), " ")
}

// ansiCells splits a styled row into one styled string per terminal cell.
// ANSI escape sequences attach to the cell they precede; plain runes map
// one-to-one (rain glyphs and text are all single-cell runes).
func ansiCells(s string) []string {
	var cells []string
	var pending string
	for i := 0; i < len(s); {
		if s[i] == 0x1b && i+1 < len(s) && s[i+1] == '[' {
			j := i + 2
			for j < len(s) && s[j] != 'm' {
				j++
			}
			if j < len(s) {
				j++
			}
			pending += s[i:j]
			i = j
			continue
		}
		r, size := utf8.DecodeRuneInString(s[i:])
		cells = append(cells, pending+string(r))
		pending = ""
		i += size
	}
	if pending != "" {
		cells = append(cells, pending)
	}
	return cells
}

// plainCell strips ANSI escapes from one cell for the blank-vs-content test.
func plainCell(cell string) string {
	for {
		i := strings.Index(cell, "\x1b[")
		if i < 0 {
			return cell
		}
		j := strings.Index(cell[i:], "m")
		if j < 0 {
			return cell[:i]
		}
		cell = cell[:i] + cell[i+j+1:]
	}
}

// rainMenuRow renders one clickable menu row in the same `label … key`
// shape as renderWelcomeMenu, plus the hover background when hovered.
func (m *model) rainMenuRow(i int) string {
	item := welcomeMenuItems[i]
	menuWidth := 30
	if menuWidth > m.width-4 && m.width-4 > 10 {
		menuWidth = m.width - 4
	}
	gap := menuWidth - len([]rune(item[0])) - len([]rune(item[1]))
	if gap < 2 {
		gap = 2
	}
	row := item[0] + strings.Repeat(" ", gap) + item[1]
	if m.hoverKind == hoverWelcome && m.hoverIdx == i {
		return centerLine(m.th.rowHover.Render(row), m.width)
	}
	return centerLine(
		m.th.textPrimary.Render(item[0])+
			strings.Repeat(" ", gap)+
			m.th.muted.Render(item[1]), m.width)
}

// rainHash is a small deterministic integer hash used to scatter rain columns.
func rainHash(n int) int {
	n = (n ^ 61) ^ (n >> 16)
	n *= 9
	n ^= n >> 4
	n *= 0x27d4eb2d
	n ^= n >> 15
	if n < 0 {
		n = -n
	}
	return n
}

// wordmarkFont is a 5-row bitmap of the letters in "myagent". Letters are
// deliberately hollow rather than solid: dense blocks die immediately under
// Conway's rules, which would blow the wordmark apart before it is readable.
var wordmarkFont = [][]string{
	{"#   #", "## ##", "# # #", "#   #", "#   #"}, // m
	{"#   #", " # # ", "  #  ", "  #  ", "  #  "}, // y
	{" ## ", "#  #", "####", "#  #", "#  #"},      // a
	{" ###", "#   ", "# ##", "#  #", " ###"},      // g
	{"####", "#   ", "### ", "#   ", "####"},      // e
	{"#  #", "## #", "# ##", "#  #", "#  #"},      // n
	{"###", " # ", " # ", " # ", " # "},           // t
}

// wordmarkRows renders wordmarkFont into 5 equal-length rows, one column of
// blank space between letters. '#' marks a set pixel.
var wordmarkRows = func() []string {
	rows := make([]string, len(wordmarkFont[0]))
	for y := range rows {
		parts := make([]string, 0, len(wordmarkFont))
		for _, letter := range wordmarkFont {
			parts = append(parts, letter[y])
		}
		rows[y] = strings.Join(parts, " ")
	}
	return rows
}()

// wordmarkWidth is the rendered pixel width of wordmarkRows.
var wordmarkWidth = len(wordmarkRows[0])

// Terminal cells are roughly twice as tall as they are wide, so drawing one
// font pixel per column makes the letters look stretched and thin. Doubling the
// horizontal scale restores squarer, chunkier proportions; we fall back to
// single scale when the terminal is too narrow to fit the wide form.
const wordmarkScale = 2

// wordmarkScaleFor picks the largest horizontal scale that fits the width.
func wordmarkScaleFor(width int) int {
	if width >= wordmarkWidth*wordmarkScale+4 {
		return wordmarkScale
	}
	return 1
}

// Fill shades a letter pixel by how far it sits below the waterline: an unfilled
// pixel is a faint ghost, the waterline itself is a mid tone, and submerged
// pixels are solid. Only the shade changes, so the letterform always reads.
const (
	fillEmpty     = '░'
	fillWaterline = '▒'
	fillSubmerged = '█'
)

// renderFill draws the wordmark filling with a rising liquid whose surface
// ripples, then draining back down. Every letter pixel keeps its cell, so the
// silhouette — and therefore the layout — never changes.
func (m *model) renderFill() string {
	rowCount := len(wordmarkRows)
	// The level sweeps 0→1→0 across the cycle so it fills, then drains.
	progress := float64(m.welcomeFrame) / welcomeFrameCount
	level := 2 * progress
	if level > 1 {
		level = 2 - level
	}
	// Overshoot both ends so the letters rest fully empty and fully full for a
	// beat rather than only touching those states for a single frame.
	surface := float64(rowCount)*(1.25-1.5*level) - 0.5
	phase := 2 * math.Pi * float64(m.welcomeFrame) / 16
	scale := wordmarkScaleFor(m.width)

	rows := make([]string, 0, rowCount)
	for y, row := range wordmarkRows {
		var sb strings.Builder
		for x, cell := range row {
			if cell != '#' {
				sb.WriteString(strings.Repeat(" ", scale))
				continue
			}
			// A travelling sine ripples the waterline across the columns.
			waterline := surface + 0.45*math.Sin(float64(x)*0.45+phase)
			var glyph string
			var style lipgloss.Style
			switch depth := float64(y) - waterline; {
			case depth > 0.5:
				glyph, style = string(fillSubmerged), m.th.orbBright
			case depth > -0.5:
				glyph, style = string(fillWaterline), m.th.orbMedium
			default:
				glyph, style = string(fillEmpty), m.th.orbDim
			}
			sb.WriteString(style.Render(strings.Repeat(glyph, scale)))
		}
		rows = append(rows, centerLine(sb.String(), m.width))
	}
	return strings.Join(rows, "\n")
}

// renderOrb draws a fixed dotted sphere while a bright, slightly curved band
// moves across it. Keeping the silhouette stable avoids layout jitter.
func (m *model) renderOrb(compact bool) string {
	halfWidths := []int{2, 4, 6, 7, 7, 6, 4, 2}
	if compact {
		halfWidths = []int{1, 3, 4, 3, 1}
	}
	phase := 2 * math.Pi * float64(m.welcomeFrame%32) / 32
	travel := float64(halfWidths[len(halfWidths)/2] - 1)
	center := travel * math.Sin(phase)

	rows := make([]string, 0, len(halfWidths))
	for y, halfWidth := range halfWidths {
		wave := center + 0.7*math.Sin(float64(y)*0.8+phase)
		var row strings.Builder
		for x := -halfWidth; x <= halfWidth; x++ {
			distance := math.Abs(float64(x) - wave)
			switch {
			case distance < 1.25:
				row.WriteString(m.th.orbBright.Render("●"))
			case distance < 3.25:
				row.WriteString(m.th.orbMedium.Render("•"))
			default:
				row.WriteString(m.th.orbDim.Render("·"))
			}
		}
		rows = append(rows, centerLine(row.String(), m.width))
	}
	return strings.Join(rows, "\n")
}

// View composes the transcript viewport, status line, input, and footer.
// It records the inline panel's view-Y bounds on every frame so mouse
// clicks map to exactly what's drawn.
func (m *model) View() tea.View {
	if !m.ready {
		return tea.NewView("")
	}
	if m.kit != nil {
		v := tea.NewView(m.kit.Render(m.width, m.height))
		v.AltScreen = true
		if m.mouseCapture {
			v.MouseMode = tea.MouseModeAllMotion
		} else {
			v.MouseMode = tea.MouseModeNone
		}
		v.KeyboardEnhancements.ReportAllKeysAsEscapeCodes = true
		v.KeyboardEnhancements.ReportAssociatedText = true
		return v
	}
	var sb strings.Builder
	// Flush any repaint deferred by streamed deltas so the newest token is never
	// a frame behind. This is the only place the frame is composed, so at most
	// one deferred compose happens per frame.
	if m.paintPending {
		m.refreshViewport()
	}
	sb.WriteString(m.viewport.View())
	sb.WriteByte('\n')
	sb.WriteString(m.statusLine())
	sb.WriteByte('\n')
	y := m.viewport.Height() + 1 // status row consumed
	m.panelStartY, m.panelEndY = y, y
	if picker := m.renderPanel(); picker != "" {
		sb.WriteString(picker)
		sb.WriteByte('\n')
		m.panelEndY = y + strings.Count(picker, "\n") + 1
	}
	if queued := m.renderQueuedFollowUps(); queued != "" {
		sb.WriteString(queued)
		sb.WriteByte('\n')
		y += strings.Count(queued, "\n") + 1
	}
	if attachments := m.attachments.render(m.th, m.width); attachments != "" {
		sb.WriteString(attachments)
		sb.WriteByte('\n')
		y += strings.Count(attachments, "\n") + 1
	}
	// Agent strip: passive dock rows in the same above-composer stack.
	// Hidden while the picker (panel slot) or detail view owns the screen.
	m.stripStartY, m.stripEndY = -1, -1
	m.stripRowRuns = m.stripRowRuns[:0]
	if m.agents.mode == agentModeStrip {
		if strip := m.renderAgentsStrip(); strip != "" {
			sb.WriteString(strip)
			sb.WriteByte('\n')
			m.stripStartY = y
			m.stripEndY = y + strings.Count(strip, "\n") + 1
			y = m.stripEndY
		}
	}
	m.composerStartY = y
	composer := m.renderComposerAt(m.width)
	sb.WriteString(composer)
	m.composerEndY = y + strings.Count(composer, "\n") + 1
	sb.WriteByte('\n')
	sb.WriteString(m.footer())

	v := tea.NewView(sb.String())
	v.AltScreen = true
	// AllMotion feeds hover; /mouse (or a toggle) drops to None for native
	// terminal selection. Replies to mode changes apply on the next frame.
	if m.mouseCapture {
		v.MouseMode = tea.MouseModeAllMotion
	} else {
		v.MouseMode = tea.MouseModeNone
	}
	// Ask compatible terminals to encode modifiers on every key. Without this,
	// terminals that collapse Shift+Enter to Enter make the two actions
	// indistinguishable.
	v.KeyboardEnhancements.ReportAllKeysAsEscapeCodes = true
	v.KeyboardEnhancements.ReportAssociatedText = true
	return v
}

// renderComposer draws the textarea with the chrome its prompt style calls for:
// a rounded box for the default style, framing rules for the ruled style. The
// box border lights up with the accent color while the composer is focused.
// A composer-local selection highlight (composer_selection.go) is painted
// over the text rows; chrome rows are never highlighted.
func (m *model) renderComposer() string {
	return m.renderComposerAt(m.width)
}

func (m *model) renderQueuedFollowUps() string {
	if len(m.queuedFollowUps) == 0 {
		return ""
	}
	width := max(1, m.width)
	lines := make([]string, 0, len(m.queuedFollowUps))
	for i, queued := range m.queuedFollowUps {
		label := "next"
		if len(m.queuedFollowUps) > 1 {
			label = fmt.Sprintf("next %d/%d", i+1, len(m.queuedFollowUps))
		}
		chip := m.th.chip.Render(label)
		// One dim line per queued prompt: collapse newlines, truncate to fit.
		body := strings.Join(strings.Fields(queued.display), " ")
		bodyWidth := max(1, width-len([]rune(label))-6)
		if r := []rune(body); len(r) > bodyWidth {
			body = string(r[:bodyWidth-1]) + "…"
		}
		lines = append(lines, " "+chip+" "+m.th.muted.Render(body))
	}
	return strings.Join(lines, "\n")
}

func messageIndex(messages []types.Message, want types.Message) int {
	for i, message := range messages {
		if sameUserMessage(message, want) {
			return i
		}
	}
	return -1
}

func queuedMessageIndex(messages []queuedMessage, want types.Message) int {
	for i, message := range messages {
		if sameUserMessage(message.message, want) {
			return i
		}
	}
	return -1
}

func sameUserMessage(a, b types.Message) bool {
	return a.Role == b.Role && a.Timestamp == b.Timestamp && textOf(a) == textOf(b)
}

func (m *model) renderPanel() string {
	// inlineRowItems records one entry per emitted line for click mapping.
	m.inlineRowItems = m.inlineRowItems[:0]
	if m.exportPick.active {
		return m.renderExportPicker()
	}
	if m.exportOverwrite {
		return m.th.cmdPickerSel.MaxWidth(max(1, m.width)).Render("File exists — enter overwrite, ↑/↓ return to name, esc cancel")
	}
	if m.exportFormat != "" {
		return m.th.cmdPickerSel.MaxWidth(max(1, m.width)).Render("Export as " + export.Label(m.exportFormat) + " — " + m.exportName.View() + " · enter export, esc cancel")
	}
	if m.sessions.active {
		return m.renderSessionPicker()
	}
	if m.models.active {
		return m.renderModelPicker()
	}
	if m.effort.active {
		return m.renderEffortPicker()
	}
	if m.customize.active {
		return m.renderCustomizePicker()
	}
	if m.tools.active {
		return m.renderToolsPicker()
	}
	if m.scope.active {
		return m.renderScopePicker()
	}
	if m.agents.mode == agentModePicker {
		return m.renderAgentsPicker()
	}
	if m.keyFor.ID != "" {
		return m.renderProviderKeyEntry()
	}
	if m.providers.active {
		return m.renderProviderPicker()
	}
	if m.skills.active {
		return m.renderSkillPicker()
	}
	if m.files.active {
		return m.renderFilePicker()
	}
	count := m.panelHeight()
	if count == 0 {
		return ""
	}
	start, end := m.picker.visibleRange(count)
	var lines []string
	for i := start; i < end; i++ {
		item := m.picker.items[m.picker.matched[i]]
		marker := "  "
		style := m.th.cmdPickerItem
		if i == m.picker.sel {
			marker = "› "
			style = m.th.cmdPickerSel
		} else if m.hoverKind == hoverInline && m.hoverIdx == len(lines) {
			style = m.th.rowHover
		}
		line := fmt.Sprintf("%s%-18s %s", marker, item.usage, item.description)
		if len(m.picker.matched) > count && i == end-1 {
			line = padBetween(line, fmt.Sprintf("%d/%d", m.picker.sel+1, len(m.picker.matched)), m.width)
		}
		lines = append(lines, style.MaxWidth(max(1, m.width)).Render(line))
		m.inlineRowItems = append(m.inlineRowItems, i)
	}
	return strings.Join(lines, "\n")
}

func (m *model) renderExportPicker() string {
	lines := []string{m.th.cmdPickerSel.MaxWidth(max(1, m.width)).Render("Export session as — ↑/↓ select, enter continue, esc cancel")}
	m.inlineRowItems = append(m.inlineRowItems, -1)
	for i, format := range []export.Format{export.Markdown, export.HTML} {
		marker, style := "  ", m.th.cmdPickerItem
		if i == m.exportPick.sel {
			marker, style = "› ", m.th.cmdPickerSel
		} else if m.hoverKind == hoverInline && m.hoverIdx == len(lines) {
			style = m.th.rowHover
		}
		lines = append(lines, style.Render(marker+export.Label(format)))
		m.inlineRowItems = append(m.inlineRowItems, i)
	}
	return strings.Join(lines, "\n")
}

func (m *model) renderFilePicker() string {
	count := m.panelHeight()
	if count == 0 {
		return ""
	}
	start, end := m.files.visibleRange(count)
	lines := []string{m.th.cmdPickerSel.MaxWidth(max(1, m.width)).Render("Files — ↑/↓ select, enter or tab insert, esc cancel")}
	m.inlineRowItems = append(m.inlineRowItems, -1)
	count = min(count-1, end-start)
	if count <= 0 {
		return strings.Join(lines, "\n")
	}
	start, end = m.files.visibleRange(count)
	for i := start; i < end; i++ {
		path := m.files.items[m.files.matched[i]]
		marker, style := "  ", m.th.cmdPickerItem
		if i == m.files.sel {
			marker, style = "› ", m.th.cmdPickerSel
		} else if m.hoverKind == hoverInline && m.hoverIdx == len(lines) {
			style = m.th.rowHover
		}
		line := marker + path
		if len(m.files.matched) > count && i == end-1 {
			line = padBetween(line, fmt.Sprintf("%d/%d", m.files.sel+1, len(m.files.matched)), m.width)
		}
		lines = append(lines, style.MaxWidth(max(1, m.width)).Render(line))
		m.inlineRowItems = append(m.inlineRowItems, i)
	}
	return strings.Join(lines, "\n")
}

// renderSkillPicker draws the inline $ skill menu. Each row names the skill and
// shows enough of its description to choose without opening SKILL.md.
func (m *model) renderSkillPicker() string {
	rows := m.panelHeight()
	if rows == 0 {
		return ""
	}
	lines := []string{m.th.cmdPickerSel.MaxWidth(max(1, m.width)).Render("Skills — ↑/↓ select, enter or tab insert, esc cancel")}
	m.inlineRowItems = append(m.inlineRowItems, -1)
	rows = min(rows-1, len(m.skills.matched))
	if rows <= 0 {
		return strings.Join(lines, "\n")
	}
	start, end := m.skills.visibleRange(rows)
	for i := start; i < end; i++ {
		skill := m.skills.items[m.skills.matched[i]]
		marker, style := "  ", m.th.cmdPickerItem
		if i == m.skills.sel {
			marker, style = "› ", m.th.cmdPickerSel
		} else if m.hoverKind == hoverInline && m.hoverIdx == len(lines) {
			style = m.th.rowHover
		}
		line := marker + "$" + skill.Name
		if skill.Description != "" {
			line += "  " + strings.Join(strings.Fields(skill.Description), " ")
		}
		if len(m.skills.matched) > rows && i == end-1 {
			line = padBetween(line, fmt.Sprintf("%d/%d", m.skills.sel+1, len(m.skills.matched)), m.width)
		}
		lines = append(lines, style.MaxWidth(max(1, m.width)).Render(line))
		m.inlineRowItems = append(m.inlineRowItems, i)
	}
	return strings.Join(lines, "\n")
}

// renderCustomizePicker draws the two-level /customize panel. Level 0 lists the
// customization groups; enter opens one and shows its selections. The window
// scrolls so the cursor stays visible on short terminals.
func (m *model) renderCustomizePicker() string {
	height := m.panelHeight()
	if height == 0 {
		return ""
	}
	if m.customize.level == 0 {
		return m.renderCustomizeGroups(height)
	}
	return m.renderCustomizeChoices(height)
}

// renderCustomizeGroups lists the top-level customization groups.
func (m *model) renderCustomizeGroups(height int) string {
	title := "Customize — ↑/↓ select, enter open, esc cancel"
	lines := []string{m.th.cmdPickerSel.MaxWidth(max(1, m.width)).Render(title)}
	m.inlineRowItems = append(m.inlineRowItems, -1)
	count := min(height-1, len(customizeGroups))
	if count <= 0 {
		return strings.Join(lines, "\n")
	}
	start := max(0, m.customize.sel-count+1)
	if maxStart := len(customizeGroups) - count; start > maxStart {
		start = maxStart
	}
	for i := start; i < start+count; i++ {
		group := customizeGroups[i]
		marker, style := "  ", m.th.cmdPickerItem
		if i == m.customize.sel {
			marker, style = "> ", m.th.cmdPickerSel
		} else if m.hoverKind == hoverInline && m.hoverIdx == len(lines) {
			style = m.th.rowHover
		}
		line := fmt.Sprintf("  %s%-22s %s", marker, group.label, m.th.muted.Render(group.description))
		lines = append(lines, style.MaxWidth(max(1, m.width)).Render(line))
		m.inlineRowItems = append(m.inlineRowItems, i)
	}
	return strings.Join(lines, "\n")
}

// renderCustomizeChoices lists the selectable options of the opened group.
func (m *model) renderCustomizeChoices(height int) string {
	group := customizeGroups[m.customize.group]
	label := group.label
	if m.customize.level == 2 {
		label += " › Composer"
	}
	title := fmt.Sprintf("Customize › %s — ↑/↓ select, enter save, ←/esc back", label)
	lines := []string{m.th.cmdPickerSel.MaxWidth(max(1, m.width)).Render(title)}
	m.inlineRowItems = append(m.inlineRowItems, -1)
	choices := m.customize.choices()
	count := min(height-1, len(choices))
	if count <= 0 {
		return strings.Join(lines, "\n")
	}
	start := max(0, m.customize.sel-count+1)
	if maxStart := len(choices) - count; start > maxStart {
		start = maxStart
	}
	for i := start; i < start+count; i++ {
		row := choices[i]
		marker, style := "  ", m.th.cmdPickerItem
		if i == m.customize.sel {
			marker, style = "> ", m.th.cmdPickerSel
		} else if m.hoverKind == hoverInline && m.hoverIdx == len(lines) {
			style = m.th.rowHover
		}
		current := ""
		if m.rowIsCurrent(row) {
			current = "  (current)"
		}
		line := fmt.Sprintf("  %s%-10s %s%s", marker, row.label, row.description, current)
		lines = append(lines, style.MaxWidth(max(1, m.width)).Render(line))
		m.inlineRowItems = append(m.inlineRowItems, i)
	}
	return strings.Join(lines, "\n")
}

// rowIsCurrent reports whether a row holds the value its group is set to.
func (m *model) rowIsCurrent(row customizeRow) bool {
	if row.section == sectionTheme {
		// While previewing, "current" keeps marking the saved theme; the cursor
		// already shows which previewed palette is on screen.
		name := m.themeName
		if m.customize.previewing {
			name = m.customize.previewTheme
		}
		return normalizeThemeName(name) == row.themeName
	}
	if row.section == sectionComposer {
		return row.prompt == m.promptStyle
	}
	if row.section == sectionToolDisplay {
		return normalizeToolDisplay(string(m.toolDisplay)) == row.toolDisplay
	}
	if row.section == sectionAnimations {
		return row.animations == m.animations
	}
	if row.section == sectionLoader {
		return normalizeLoaderStyle(string(m.loader)) == row.loader
	}
	if row.section == sectionUserMessages {
		return normalizeUserAlign(string(m.userAlign)) == row.userAlign
	}
	if row.section == sectionComposerPlace {
		return normalizeComposerPlace(string(m.composerPlace)) == row.place
	}
	return row.welcome == m.welcomeStyle
}

// renderToolsPicker draws the /tools multi-select panel: one row per registered
// tool with a [x]/[ ] enabled marker. Space toggles the highlighted row; esc
// applies the pending deny list.
func (m *model) renderToolsPicker() string {
	height := m.panelHeight()
	if height == 0 {
		return ""
	}
	lines := []string{m.th.cmdPickerSel.MaxWidth(max(1, m.width)).Render(m.tools.disabledSummary())}
	m.inlineRowItems = append(m.inlineRowItems, -1)
	count := min(height-1, len(m.tools.names))
	if count <= 0 {
		return strings.Join(lines, "\n")
	}
	start := max(0, m.tools.sel-count+1)
	if maxStart := len(m.tools.names) - count; start > maxStart {
		start = maxStart
	}
	for i := start; i < start+count; i++ {
		name := m.tools.names[i]
		marker, style := "  ", m.th.cmdPickerItem
		if i == m.tools.sel {
			marker, style = "> ", m.th.cmdPickerSel
		} else if m.hoverKind == hoverInline && m.hoverIdx == len(lines) {
			style = m.th.rowHover
		}
		box := "[ ]"
		state := "disabled"
		if !m.tools.isDisabled(name) {
			box = "[x]"
			state = "enabled"
		}
		line := fmt.Sprintf("  %s%-4s %-14s %s", marker, box, name, m.th.muted.Render(state))
		lines = append(lines, style.MaxWidth(max(1, m.width)).Render(line))
		m.inlineRowItems = append(m.inlineRowItems, i)
	}
	return strings.Join(lines, "\n")
}

// renderScopePicker draws the chained scope panel: a title plus one row per
// choice. Session scope is unavailable when no saver was wired, so the row is
// shown disabled with the reason rather than silently failing on selection.
func (m *model) renderScopePicker() string {
	height := m.panelHeight()
	if height == 0 {
		return ""
	}
	lines := []string{m.th.cmdPickerSel.MaxWidth(max(1, m.width)).Render(m.scope.summary())}
	m.inlineRowItems = append(m.inlineRowItems, -1)
	count := min(height-1, len(scopeChoices))
	for i := 0; i < count; i++ {
		c := scopeChoices[i]
		marker, style := "  ", m.th.cmdPickerItem
		if i == m.scope.sel {
			marker, style = "> ", m.th.cmdPickerSel
		} else if m.hoverKind == hoverInline && m.hoverIdx == len(lines) {
			style = m.th.rowHover
		}
		desc := c.description
		if c.scope == scopeSession && m.saveSessionTools == nil {
			desc = "unavailable: no session store"
		}
		line := fmt.Sprintf("  %s%-22s %s", marker, c.label, m.th.muted.Render(desc))
		lines = append(lines, style.MaxWidth(max(1, m.width)).Render(line))
		m.inlineRowItems = append(m.inlineRowItems, i)
	}
	return strings.Join(lines, "\n")
}

// reopen reopens the tools picker from a staged deny list, used when the user
// backs out of the scope panel. Toggles that were staged are preserved.
func (p *toolsPicker) reopen(pending []string) {
	p.sel = 0
	p.disabled = make(map[string]bool, len(pending))
	for _, n := range pending {
		p.disabled[n] = true
	}
	p.active = true
}

func (m *model) renderEffortPicker() string {
	height := m.panelHeight()
	if height == 0 {
		return ""
	}
	lines := []string{m.th.cmdPickerSel.MaxWidth(max(1, m.width)).Render("Reasoning effort — ↑/↓ select, enter saves as myagent default, esc cancel")}
	m.inlineRowItems = append(m.inlineRowItems, -1)
	count := min(height-1, len(effortChoices))
	start := max(0, m.effort.sel-count+1)
	if maxStart := len(effortChoices) - count; start > maxStart {
		start = maxStart
	}
	current := m.runner.cfg.Effort
	def := m.defaultEffort
	// Fall back to the live config when the picker was constructed without
	// the persisted default wired (e.g. in tests).
	if m.saveDefaultEffort == nil {
		def = current
	}
	for i := start; i < start+count; i++ {
		choice := effortChoices[i]
		marker, style := "  ", m.th.cmdPickerItem
		if i == m.effort.sel {
			marker, style = "> ", m.th.cmdPickerSel
		} else if m.hoverKind == hoverInline && m.hoverIdx == len(lines) {
			style = m.th.rowHover
		}
		// A row can be the live effort, the saved myagent default, or
		// both at once (including the "Default" row when nothing is
		// saved and the provider default is live).
		isCurrent := choice.effort == current
		isDefault := choice.effort == def
		selected := ""
		switch {
		case isCurrent && isDefault:
			selected = "  (current) · myagent default"
		case isCurrent:
			selected = "  (current)"
		case isDefault:
			selected = "  (myagent default)"
		}
		line := fmt.Sprintf("%s%-9s %s%s", marker, choice.label, choice.description, selected)
		lines = append(lines, style.MaxWidth(max(1, m.width)).Render(line))
		m.inlineRowItems = append(m.inlineRowItems, i)
	}
	return strings.Join(lines, "\n")
}

// sessionPickerScope names the directory set the picker is showing.
func (m *model) sessionPickerScope() string {
	if m.sessions.allDirs {
		return "all directories"
	}
	if dir := strings.TrimSpace(m.cwd); dir != "" {
		return collapseHome(dir)
	}
	return "this directory"
}

// sessionPickerTitleShort is the kit panel header: the panel prints its own
// key hints, so this one only names the scope.
func (m *model) sessionPickerTitleShort() string {
	return fmt.Sprintf("Resume session (%s)", m.sessionPickerScope())
}

// sessionPickerRowTitle resolves a row's primary text: the user-assigned
// title, else the first prompt, else an explicit empty marker.
func (m *model) sessionPickerRowTitle(info session.Info) string {
	title := info.Title
	if title == "" {
		title = info.Preview
	}
	if title == "" {
		title = "(no messages)"
	}
	return title
}

// sessionPickerRowMeta lists the row's right-hand column from highest to
// lowest priority, as cumulative candidates: the caller picks the widest one
// that still leaves room for the title. Priority order is what survives on a
// narrow terminal — the current-session marker first, the directory last.
func (m *model) sessionPickerRowMeta(info session.Info) []string {
	var parts []string
	if info.ID != "" && info.ID == m.sessions.currentID {
		parts = append(parts, "● current")
	}
	if info.MessageCount > 0 {
		parts = append(parts, fmt.Sprintf("%d msg%s", info.MessageCount, pluralS(info.MessageCount)))
	}
	if m.sessions.allDirs && info.Cwd != "" {
		parts = append(parts, collapseHome(info.Cwd))
	}
	out := make([]string, 0, len(parts))
	for i := range parts {
		out = append(out, strings.Join(parts[:i+1], " · "))
	}
	return out
}

// sessionRowLine renders one picker row: cursor gutter, title, and a
// right-aligned muted meta column.
//
// The selected and hovered rows are painted with a single style so the
// highlight covers the whole line; unselected rows mix a muted meta with
// the base title color to keep the titles as the thing that reads first.
func (m *model) sessionRowLine(info session.Info, selected, hovered bool) string {
	width := max(1, m.width)
	gutter, style := "  ", m.th.cmdPickerItem
	switch {
	case selected:
		gutter, style = "› ", m.th.cmdPickerSel
	case hovered:
		style = m.th.rowHover
	}
	// Wear down the meta column rather than the title: an unreadable title
	// makes the picker useless, a missing message count does not.
	const minTitleWidth = 16
	meta := ""
	for _, candidate := range m.sessionPickerRowMeta(info) {
		if width-lipgloss.Width(gutter)-lipgloss.Width(candidate)-2 >= minTitleWidth {
			meta = candidate
		}
	}

	avail := width - lipgloss.Width(gutter)
	if meta != "" {
		avail -= lipgloss.Width(meta) + 2
	}
	title := ansi.Truncate(m.sessionPickerRowTitle(info), max(1, avail), "…")
	body := gutter + title
	if meta == "" {
		if selected || hovered {
			return style.MaxWidth(width).Render(body)
		}
		return gutter + m.th.cmdPickerItem.Render(title)
	}
	if selected || hovered {
		return style.MaxWidth(width).Render(padBetween(body, meta, width))
	}
	line := gutter + m.th.cmdPickerItem.Render(title)
	return padBetween(line, m.th.muted.Render(meta), width)
}

// sessionPickerHeading names the list and its scope, degrading on a narrow
// panel instead of truncating mid-word.
func (m *model) sessionPickerHeading(visible int) string {
	total := len(m.sessions.items)
	pos := fmt.Sprintf("%d session%s", total, pluralS(total))
	if visible > 0 && total > visible {
		pos = fmt.Sprintf("%d/%d", m.sessions.sel+1, total)
	}
	for _, candidate := range []string{
		"Resume · " + m.sessionPickerScope() + " · " + pos,
		"Resume · " + m.sessionPickerScope(),
		"Resume",
	} {
		if lipgloss.Width(candidate) <= max(1, m.width) {
			return candidate
		}
	}
	return "Resume"
}

// sessionPickerHeader paints the heading with the key hints flush right, or
// without them when the panel is too narrow to hold both.
func (m *model) sessionPickerHeader(visible int) string {
	width := max(1, m.width)
	heading := m.th.cmdPickerSel.Render(m.sessionPickerHeading(visible))
	for _, hint := range []string{"↑/↓ · enter · esc", "enter · esc"} {
		if width-lipgloss.Width(heading)-lipgloss.Width(hint) >= 2 {
			return padBetween(heading, m.th.muted.Render(hint), width)
		}
	}
	return heading
}

// renderSessionPicker draws one flat, newest-first list. Every session is a
// row — including the one in use, which is marked in the meta column instead
// of being split into its own section.
func (m *model) renderSessionPicker() string {
	height := m.panelHeight()
	if height == 0 {
		return ""
	}
	count := min(len(m.sessions.items), max(0, height-2))
	lines := []string{m.sessionPickerHeader(count)}
	m.inlineRowItems = append(m.inlineRowItems, -1)
	lines = append(lines, m.th.muted.MaxWidth(max(1, m.width)).Render(strings.Repeat("─", max(1, m.width))))
	m.inlineRowItems = append(m.inlineRowItems, -1)
	if count <= 0 {
		return strings.Join(lines, "\n")
	}
	start := max(0, min(m.sessions.sel-count+1, len(m.sessions.items)-count))
	for i := start; i < start+count; i++ {
		hovered := m.hoverKind == hoverInline && m.hoverIdx == len(lines)
		lines = append(lines, m.sessionRowLine(m.sessions.items[i], i == m.sessions.sel, hovered))
		m.inlineRowItems = append(m.inlineRowItems, i)
	}
	return strings.Join(lines, "\n")
}

func (m *model) renderModelPicker() string {
	height := m.panelHeight()
	if height == 0 {
		return ""
	}
	// While a background /v1/models lookup runs, reserve a line for its
	// animated indicator so the picker explains itself instead of looking
	// silently incomplete.
	extra := 0
	if m.discovering != "" {
		extra = 1
	}
	lines := []string{m.th.cmdPickerSel.MaxWidth(max(1, m.width)).Render("Model: " + m.models.query)}
	m.inlineRowItems = append(m.inlineRowItems, -1)
	count := max(0, min(height-1-extra, len(m.models.matched)))
	if count == 0 {
		if extra > 0 {
			return strings.Join(append(lines, m.discoveryLine()), "\n")
		}
		return strings.Join(append(lines, m.th.muted.Render("  No matching configured-provider models.")), "\n")
	}
	start := max(0, m.models.sel-count+1)
	if maxStart := len(m.models.matched) - count; start > maxStart {
		start = maxStart
	}
	for i := start; i < start+count; i++ {
		item := m.models.items[m.models.matched[i]]
		marker, style := "  ", m.th.cmdPickerItem
		if i == m.models.sel {
			marker, style = "› ", m.th.cmdPickerSel
		} else if m.hoverKind == hoverInline && m.hoverIdx == len(lines) {
			style = m.th.rowHover
		}
		limit := ""
		if item.ContextWindow > 0 {
			limit = fmt.Sprintf("  %dk", item.ContextWindow/1000)
		}
		lines = append(lines, style.MaxWidth(max(1, m.width)).Render(marker+item.Ref()+limit))
		m.inlineRowItems = append(m.inlineRowItems, i)
	}
	if extra > 0 {
		lines = append(lines, m.discoveryLine())
		m.inlineRowItems = append(m.inlineRowItems, -1)
	}
	return strings.Join(lines, "\n")
}

// discoveryLine renders the animated in-picker indicator for a running
// /v1/models lookup.
func (m *model) discoveryLine() string {
	frame := m.th.spinner.Render(spinnerFrames[m.spinnerFrame])
	return m.th.muted.Render(fmt.Sprintf("%s Checking %s for models…", frame, m.discovering))
}

func (m *model) renderProviderPicker() string {
	height := m.panelHeight()
	if height == 0 {
		return ""
	}
	lines := []string{m.th.cmdPickerSel.MaxWidth(max(1, m.width)).Render("Providers: [x] configured, enter edits key")}
	m.inlineRowItems = append(m.inlineRowItems, -1)
	count := min(height-1, len(m.providers.items))
	start := max(0, m.providers.sel-count+1)
	if maxStart := len(m.providers.items) - count; start > maxStart {
		start = maxStart
	}
	for i := start; i < start+count; i++ {
		item := m.providers.items[i]
		marker, style := "  ", m.th.cmdPickerItem
		if i == m.providers.sel {
			marker, style = "› ", m.th.cmdPickerSel
		} else if m.hoverKind == hoverInline && m.hoverIdx == len(lines) {
			style = m.th.rowHover
		}
		locked := ""
		if m.providerIsCustom != nil && m.providerIsCustom(item.ID) {
			locked = "  managed as custom"
		} else if m.providerConfigured(item.ID) {
			locked = "  [x]"
		}
		lines = append(lines, style.MaxWidth(max(1, m.width)).Render(marker+item.Name+locked))
		m.inlineRowItems = append(m.inlineRowItems, i)
	}
	return strings.Join(lines, "\n")
}

func (m *model) renderProviderKeyEntry() string {
	action := "Configure "
	if m.providerConfigured(m.keyFor.ID) {
		action = "Edit "
	}
	return m.th.cmdPickerSel.Render(action+m.keyFor.Name+"\n") + m.keyInput.View()
}

// statusLine shows the working spinner + elapsed time, or a transient status.
func (m *model) statusLine() string {
	if m.working {
		frame := m.th.spinner.Render(spinnerFrames[m.spinnerFrame])
		elapsed := time.Since(m.startedAt).Seconds()
		msg := "Working…"
		if m.statusMsg != "" {
			msg = m.statusMsg
		}
		tail := fmt.Sprintf("%s (%.1fs, esc to cancel)", msg, elapsed)
		return fmt.Sprintf("%s %s", frame, m.th.muted.Render(tail))
	}
	if m.statusMsg != "" {
		return m.th.muted.Render(m.statusMsg)
	}
	// Link hover hint lives here now that there is no shortcuts bar below
	// the composer: it shows only while a link is under the cursor.
	if m.hoverHint != "" {
		return m.th.accentUser.Render(truncateRunes(m.hoverHint, max(1, m.width)))
	}
	// Scrolled-up readers get a persistent way back down: ctrl+g re-pins
	// the viewport (see the onKey binding), so they never have to guess
	// the key or reach for End.
	if m.ready && !m.viewport.AtBottom() {
		return m.th.muted.Render("↑ scrolled up · ctrl+g for latest")
	}
	return ""
}

// footer renders the model line and the token/cost stats line.
// It shows "{model-id} • {effort}" so the active reasoning effort is
// visible at a glance; empty effort renders as "default". A kj-style
// context-window gauge ("ctx 42%") is appended when the active model's
// window is known and usage has been reported.
func (m *model) footer() string {
	label := m.modelID + " • " + m.effortLabel()
	if m.activeProfile != "" {
		label += " • profile:" + m.activeProfile
	}
	line1 := m.th.footerRight.Render(label)

	stats := fmt.Sprintf("↑%s ↓%s R%s W%s $%.4f",
		compact(m.usage.Input), compact(m.usage.Output),
		compact(m.usage.CacheRead), compact(m.usage.CacheWrite),
		m.usage.Cost.Total)
	if ctx := m.contextGauge(); ctx != "" {
		stats += "  " + ctx
	}
	line2 := m.th.footer.Render(stats)
	return line1 + "\n" + line2
}

// contextGauge renders the kj-style context-window usage indicator for the
// footer: "ctx N%" graded calm/warn/critical, with a /compact hint once usage
// crosses the warn line (kj's compaction threshold). It needs the provider-
// reported input tokens of the last completed turn (current occupancy, not
// the cumulative session total) and the model's context window from the
// catalog; without either it renders nothing so the footer never shows a
// misleading 0%.
func (m *model) contextGauge() string {
	window := m.contextWindow()
	if window <= 0 || m.lastInput <= 0 {
		return ""
	}
	pct := float64(m.lastInput) * 100 / float64(window)
	if pct > 100 {
		pct = 100
	}
	style := m.th.ctxOK
	switch {
	case pct >= 95:
		style = m.th.ctxCritical
	case pct >= 70:
		style = m.th.ctxWarn
	}
	label := fmt.Sprintf("%.0f%%", pct)
	if pct >= 70 {
		label += " — /compact"
	}
	return m.th.footer.Render("ctx ") + style.Render(label)
}

// contextWindow resolves the active model's context window from the catalog
// via the availableModels hook, returning 0 when unknown. m.modelID is the
// "provider/id" ref, so it compares against Model.Ref().
func (m *model) contextWindow() int {
	if m.availableModels == nil {
		return 0
	}
	for _, item := range m.availableModels() {
		if item.Ref() == m.modelID && item.ContextWindow > 0 {
			return item.ContextWindow
		}
	}
	return 0
}

// effortLabel renders the active reasoning effort for the footer.
// Empty (provider default) renders as "default".
func (m *model) effortLabel() string {
	if m.runner == nil || m.runner.cfg.Effort == "" {
		return "default"
	}
	return string(m.runner.cfg.Effort)
}

func userMessage(text string) types.Message {
	return userMessageContent([]types.ContentBlock{types.TextBlock(text)})
}

func userMessageContent(content []types.ContentBlock) types.Message {
	return types.Message{
		Role:      types.RoleUser,
		Content:   append([]types.ContentBlock(nil), content...),
		Timestamp: time.Now().UnixMilli(),
	}
}
