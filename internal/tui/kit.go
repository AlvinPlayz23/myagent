package tui

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/charmbracelet/x/ansi"
)

// uiEnvVar selects the shell for the interactive TUI. Since the S5 cutover the
// retained kit shell is the default: unset and every value except the exact
// escape hatch "legacy" select it. MYAGENT_UI=legacy keeps the pre-cutover
// frame renderer byte for byte for one release.
const uiEnvVar = "MYAGENT_UI"

// UIKitEnabled reports whether the retained kit shell should run. It is true by
// default; only the exact value "legacy" opts out. "kit" remains accepted as a
// no-op alias so existing launch scripts keep working.
func UIKitEnabled() bool { return os.Getenv(uiEnvVar) != "legacy" }

// KitBlock is one visible transcript run: either a real block (cached through
// transcript.renderBlock) or a folded read summary. The kit never copies the
// block cache or its invalidation rules.
type KitBlock interface {
	// Render returns the run's authoritative cached paint at width.
	Render(width int) string
	// Rev is the transcript revision that produced the paint.
	Rev() int
}

// KitBlockKind is the optional run metadata extension. The shell uses it to
// attach hover treatment to tool cards without making Kind a required method
// on KitBlock (fake/test blocks keep the two-method contract).
type KitBlockKind interface {
	KitKind() string
}

// KitBlockClicker is the optional click extension for block runs that own an
// interaction, such as a thinking header toggling its own expansion. When it
// consumes a click the shell skips starting a text selection.
type KitBlockClicker interface {
	KitClick(row, col int) bool
}

// KitTab is one chip in the session rail. The app shell hides the rail until
// two tabs exist (§4), so an empty slice keeps the S3 geometry.
type KitTab struct {
	ID     string
	Title  string
	Busy   bool
	Unread bool
}

// KitStat is one sidebar metadata row. Alert paints the value in the error
// feedback role.
type KitStat struct {
	Label string
	Value string
	Alert bool
}

// KitTodoStatus mirrors the four-state todo grammar without importing kit.
type KitTodoStatus uint8

const (
	KitTodoPending KitTodoStatus = iota
	KitTodoActive
	KitTodoDone
	KitTodoCancelled
)

// KitTodo is one todo row supplied by the host.
type KitTodo struct {
	Text   string
	Status KitTodoStatus
}

// KitFooter is the composer status row state (§3.0.D: left spinner/cwd, right
// file-context chip).
type KitFooter struct {
	Busy        bool
	Cwd         string
	File        string
	FilePending bool
	Hint        string
}

// KitNoticeSeverity selects the toast tint for a status line.
type KitNoticeSeverity uint8

const (
	KitNoticeInfo KitNoticeSeverity = iota
	KitNoticeSuccess
	KitNoticeWarning
	KitNoticeError
)

// KitNotice is the one status line promoted to a toast. An empty Text clears
// the emitter so an identical message can show again later.
type KitNotice struct {
	Text     string
	Severity KitNoticeSeverity
}

// KitPickerMode selects the dialog body the shell should build. Select keeps
// the S4 fuzzy DialogSelect; the other modes render host-authoritative list,
// input, or confirm bodies whose keys all round-trip through KitKey.
type KitPickerMode uint8

const (
	// KitPickerSelect is the zero value so the S4 models/commands projection
	// keeps its existing shell path without an explicit assignment.
	KitPickerSelect KitPickerMode = iota
	KitPickerList
	KitPickerInput
	KitPickerConfirm
	// KitPickerSlider is a horizontal scale over the Items (the effort panel).
	// SelectedID carries the stop index; the shell paints it with kit.Slider.
	KitPickerSlider
)

// KitPickerItem is one dialog-select/list row bridged from an existing picker.
type KitPickerItem struct {
	ID     string
	Title  string
	Desc   string
	Group  string
	Footer string
	// Header marks a non-selectable grouping row (History, etc.).
	Header bool
}

// KitPickerState is the neutral projection of a legacy panel. The shell owns
// no panel logic; accept/cancel run the legacy paths.
type KitPickerState struct {
	Kind        string
	Mode        KitPickerMode
	Title       string
	Placeholder string
	Query       string
	SelectedID  string
	Items       []KitPickerItem
	// Body is the confirm-mode message.
	Body string
	// Input is the already-rendered input line (masked by the legacy widget
	// when Masked is true).
	Input  string
	Masked bool
	// Hint is the muted secondary line/instruction.
	Hint string
	// Inline marks a panel the shell should paint inline above the composer
	// (the typed "/" command menu) instead of as a modal dialog (ctrl+p).
	Inline bool
	// Footer labels. Empty values fall back to cancel/confirm/enter.
	ConfirmLabel string
	ConfirmKey   string
	CancelLabel  string
}

// KitDockRow is one composer-adjacent dock row (image attachments, queued
// follow-ups). The dock is passive: rows are painted, not clicked.
type KitDockRow struct {
	Label string
	Text  string
	Hint  string
}

// KitDock is the bottom-stack projection above the composer (§3.0.D).
type KitDock struct {
	Rows []KitDockRow
}

// KitDockHost is an optional host extension so existing KitHost implementations
// and their goldens stay source-compatible.
type KitDockHost interface {
	KitDock() KitDock
}

// KitHost is the narrow model-side surface the kit shell consumes. It keeps
// internal/ui/app free of unexported tui state while reusing the existing
// transcript, composer, and selection implementations.
type KitHost interface {
	KitShowWelcome() bool
	KitWelcome(width, height int) string
	KitBlocks() []KitBlock
	KitTranscriptRev() int

	KitComposer(width int) string
	KitComposerHeight() int
	KitComposerEmpty() bool
	KitComposerRev() int
	KitKey(ev tea.KeyPressMsg) tea.Cmd

	KitMouseClick(row, col int, mod tea.KeyMod) tea.Cmd
	KitMouseMotion(row, col int, button tea.MouseButton) tea.Cmd
	KitMouseRelease(row, col int) tea.Cmd
	// Composer-local selection: the shell reports block-relative cells;
	// the model maps them onto the typed prompt (composer_selection.go).
	KitComposerMouseClick(row, col int) tea.Cmd
	KitComposerMouseMotion(row, col int) tea.Cmd
	KitComposerMouseRelease(row, col int) tea.Cmd
	KitOverlay(content string, startRow int) string

	// KitSetSize publishes the transcript content width and viewport height.
	// A width change invalidates the transcript through its existing path.
	KitSetSize(contentWidth, viewportHeight int)

	// S4 chrome surface.
	KitTabs() ([]KitTab, string)
	KitSelectTab(id string) tea.Cmd
	KitSidebar() (string, []KitStat)
	KitTodos() []KitTodo
	KitFooter() KitFooter
	KitNotice() KitNotice

	// S4 picker bridge. KitPicker reports the active legacy picker (models or
	// commands); accept/cancel reuse the same close/apply paths as the keys.
	KitPicker() (KitPickerState, bool)
	KitPickerAccept(id string) tea.Cmd
	KitPickerCancel() tea.Cmd
}

// KitUI is the app-shell surface the model drives. The implementation lives in
// internal/ui/app because kit imports tui for its theme aliases; tui cannot
// import kit without a cycle.
type KitUI interface {
	Render(width, height int) string
	Key(ev tea.KeyPressMsg) bool
	Mouse(ev tea.MouseMsg) bool
	Resize(width, height int)
	Sync()
	ComposeCount() int
	TakeCmd() tea.Cmd
}

// KitUI factory registration. The app package registers New in init; main
// blank-imports it so the production binary always has the default kit shell.
// SetKitUIFactory(nil) is the test-only way to force the legacy fallback.
type kitUIFactoryFunc func(KitHost) KitUI

var kitFactory kitUIFactoryFunc

// SetKitUIFactory installs the shell constructor. Passing nil disables kit
// activation even when the environment selects it (tests and minimal hosts),
// which falls back to the legacy renderer.
func SetKitUIFactory(f func(KitHost) KitUI) { kitFactory = f }

// initKit activates the retained shell unless MYAGENT_UI=legacy or no factory
// is registered. The legacy View path stays untouched when m.kit is nil.
func (m *model) initKit() {
	if !UIKitEnabled() || kitFactory == nil {
		return
	}
	m.kit = kitFactory(m)
}

// KitAdvanceAnimations lets the shell drive the pending-tool spinner from its
// existing frame clock. It is a no-op with motion disabled or no pending tools,
// so idle frames still compose nothing.
func (m *model) KitAdvanceAnimations(d time.Duration) {
	if m.transcript == nil {
		return
	}
	m.transcript.advanceAnimations(d)
}

// KitTranscriptRev reports the transcript mutation revision. Sync uses it to
// mark the shell dirty exactly once per event batch.
func (m *model) KitTranscriptRev() int {
	if m.agents.mode == agentModeDetail && m.agents.viewTr != nil {
		return m.agents.viewTr.rev*1000 + m.agents.viewEpoch
	}
	return m.transcript.rev
}

// KitShowWelcome reports the transient empty-session state.
func (m *model) KitShowWelcome() bool {
	if m.agents.mode == agentModeDetail {
		return false
	}
	return m.showWelcome()
}

// KitComposerPlace reports where the composer sits on the empty-session screen.
// The shell reads it through an optional interface, so hosts that predate the
// setting keep the centred default.
func (m *model) KitComposerPlace() string {
	return string(normalizeComposerPlace(string(m.composerPlace)))
}

// KitWelcomeRev lets the retained shell repaint animation frames without
// pretending the transcript changed.
func (m *model) KitWelcomeRev() int {
	for i, choice := range welcomeChoices {
		if choice.style == m.welcomeStyle {
			return i*welcomeFrameCount + m.welcomeFrame
		}
	}
	return 0
}

// KitWelcomeHeight preserves full-height alternate startup styles.
func (m *model) KitWelcomeHeight(available int) int {
	if m.welcomeStyle == welcomeDefault {
		return min(8, max(0, available))
	}
	return max(0, available)
}

// KitWelcome renders the welcome surface at the transcript content width and
// height. The existing welcome layout reads model.width; the temporary swap
// keeps one implementation for both shells.
func (m *model) KitWelcome(width, height int) string {
	if m.welcomeStyle == welcomeDefault {
		return m.renderHomeWordmark(width, height)
	}
	oldWidth := m.width
	oldViewport := m.kitViewportH
	if width > 0 {
		m.width = width
	}
	m.kitViewportH = max(0, height)
	out := m.renderWelcome()
	m.width = oldWidth
	m.kitViewportH = oldViewport
	return out
}

// KitBlocks mirrors transcript.render's visible block sequence, including
// grouped tool runs and hidden thinking blocks. In agent detail mode the
// viewed child's transcript (viewTr) replaces the main one; the main
// transcript is untouched so Esc returns to an intact conversation.
func (m *model) KitBlocks() []KitBlock {
	t := m.transcript
	if m.agents.mode == agentModeDetail && m.agents.viewTr != nil {
		t = m.agents.viewTr
	}
	out := make([]KitBlock, 0, len(t.blocks))
	for i := 0; i < len(t.blocks); i++ {
		b := t.blocks[i]
		if b.kind == blockThinking && !t.showThinking {
			continue
		}
		if group := t.groupAt(i); group != nil {
			out = append(out, &kitGroupRun{t: t, group: group})
			i = group.end
			continue
		}
		out = append(out, &kitBlockRun{t: t, b: b})
	}
	return out
}

type kitBlockRun struct {
	t *transcript
	b *block
}

func (r *kitBlockRun) Render(width int) string { return r.t.renderBlock(r.b, width) }
func (r *kitBlockRun) Rev() int                { return r.t.rev }

// KitClick toggles a thinking block when its header row is clicked. Other
// blocks and body rows leave the click to the text-selection machinery.
func (r *kitBlockRun) KitClick(row, col int) bool {
	if r.b.kind != blockThinking || row != 0 || col < 0 {
		return false
	}
	r.t.toggleThinkingBlock(r.b)
	return true
}

// KitKind names the block for optional shell chrome (tool hover, thinking).
func (r *kitBlockRun) KitKind() string {
	switch r.b.kind {
	case blockUser:
		return "user"
	case blockAssistant:
		return "assistant"
	case blockTool:
		return "tool"
	case blockError:
		return "error"
	case blockNotice:
		return "notice"
	case blockThinking:
		return "thinking"
	default:
		return "block"
	}
}

type kitGroupRun struct {
	t     *transcript
	group *toolGroup
}

func (r *kitGroupRun) Render(width int) string { return r.t.renderToolGroup(r.group, width) }
func (r *kitGroupRun) Rev() int                { return r.t.rev }

// KitKind marks a grouped tool run as tools for the hover treatment.
func (r *kitGroupRun) KitKind() string { return "tool" }

// KitComposer renders the existing textarea chrome at the shell width.
func (m *model) KitComposer(width int) string { return m.renderComposerAt(width) }

// KitSetComposerWidth runs before measuring height so wrapped input fits this frame.
func (m *model) KitSetComposerWidth(width int) {
	m.kitComposerW = width
	padding := 2
	if width < 44 {
		padding = 1
	}
	inner := width
	if m.promptStyle != promptRuled {
		inner -= 1 + 2*padding
	}
	if m.input.Width() != max(1, inner) {
		m.input.SetWidth(max(1, inner))
	}
}

// KitComposerHeight is the current composer block height.
func (m *model) KitComposerHeight() int { return m.composerHeight() }

// KitComposerEmpty reports whether the prompt is empty (Home/End scrolling is
// only active then, matching the legacy binding).
func (m *model) KitComposerEmpty() bool { return m.input.Value() == "" }

// KitComposerRev reports composer/content revision for the kit shell's dirty
// tracking. Idle ticks do not bump it; key and paste events do, as does any
// change to the state the composer chrome paints (model, effort, profile,
// prompt style, theme) — see Update.
func (m *model) KitComposerRev() int { return m.kitComposerRev }

// composerSignature concatenates the model state that the composer's label row
// and chrome depend on. Update compares it across each message batch so a model
// switch (or effort/profile/style change) repaints the composer immediately
// instead of waiting for the next keystroke to bump kitComposerRev. Values are
// newline-separated so adjacent fields cannot alias.
func (m *model) composerSignature() string {
	return strings.Join([]string{
		m.modelID,
		m.effortLabel(),
		m.activeProfile,
		string(m.promptStyle),
		m.themeName,
	}, "\n")
}

// KitKey feeds a key through the legacy onKey path and returns its command.
func (m *model) KitKey(ev tea.KeyPressMsg) tea.Cmd {
	m.kitComposerRev++
	_, cmd := m.onKey(ev)
	return cmd
}

// KitSetSize records the kit transcript geometry. Width invalidation stays on
// the transcript's existing invalidate path.
func (m *model) KitSetSize(contentWidth, viewportHeight int) {
	widthChanged := contentWidth > 0 && contentWidth != m.kitWidth
	m.kitWidth = contentWidth
	m.kitHeight = max(0, viewportHeight)
	if widthChanged {
		m.transcript.invalidate()
	}
}

// KitTabs exposes the session rail. myagent has no multi-session store yet, so
// the rail stays hidden until such a source exists (§4 "hidden until multiple
// sessions"); the kit widget and shell wiring are exercised in tests.
func (m *model) KitTabs() ([]KitTab, string) { return nil, "" }

// KitSelectTab is a no-op until the model owns more than one open session.
func (m *model) KitSelectTab(string) tea.Cmd { return nil }

// KitSidebar projects the footer's usage data into the right-hand rail.
func (m *model) KitSidebar() (string, []KitStat) {
	if m.KitShowWelcome() || m.hideUsage {
		return "", nil
	}
	rows := []KitStat{
		{Label: "model", Value: m.modelID},
		{Label: "effort", Value: m.effortLabel()},
		{Label: "tokens", Value: "↑" + compact(m.usage.Input) + " ↓" + compact(m.usage.Output)},
		{Label: "cache", Value: "R" + compact(m.usage.CacheRead) + " W" + compact(m.usage.CacheWrite)},
		{Label: "cost", Value: fmt.Sprintf("$%.4f", m.usage.Cost.Total)},
	}
	if window := m.contextWindow(); window > 0 && m.lastInput > 0 {
		pct := min(100, m.lastInput*100/window)
		rows = append(rows, KitStat{
			Label: "context",
			Value: fmt.Sprintf("%d%%", pct),
			Alert: pct >= 70,
		})
	}
	return "Usage", rows
}

// KitTodos returns nil: myagent has no todo event source yet. The TodoBlock
// widget and shell wiring are covered by tests and light up when one lands.
func (m *model) KitTodos() []KitTodo { return nil }

// KitFooter reports the composer status row: busy state, cwd, and the active
// file-context chip (the mention being picked, else the first mention).
func (m *model) KitFooter() KitFooter {
	f := KitFooter{Busy: m.working, Cwd: m.cwd, Hint: "ctrl+p commands · $ skills"}
	if m.KitShowWelcome() {
		f.Cwd = ""
	}
	if m.files.active {
		if path, ok := m.files.selected(); ok {
			f.File, f.FilePending = path, true
		}
	}
	if f.File == "" {
		// Only real files become the context chip; pasted code can contain
		// "@param"-style fragments that are not mentions at all.
		for _, mention := range mentionedPaths(m.input.Value()) {
			if _, err := os.Lstat(filepath.Join(m.cwd, filepath.FromSlash(mention))); err == nil {
				f.File = mention
				break
			}
		}
	}
	return f
}

// KitNotice promotes the current status line to a toast. Severity is inferred
// from the existing status vocabulary; the host stays free of kit types.
func (m *model) KitNotice() KitNotice {
	text := strings.TrimSpace(m.statusMsg)
	if text == "" {
		return KitNotice{}
	}
	lower := strings.ToLower(text)
	severity := KitNoticeInfo
	switch {
	case strings.Contains(lower, "could not"), strings.Contains(lower, "unable"),
		strings.Contains(lower, "failed"), strings.Contains(lower, "error"):
		severity = KitNoticeError
	case strings.Contains(lower, "cancel"), strings.Contains(lower, "aborting"):
		severity = KitNoticeWarning
	case strings.Contains(lower, "copied"), strings.Contains(lower, "saved"),
		strings.Contains(lower, "configured"), strings.Contains(lower, "set to"),
		strings.Contains(lower, "started"), strings.Contains(lower, "resumed"),
		strings.Contains(lower, "exported"), strings.Contains(lower, "renamed"):
		severity = KitNoticeSuccess
	}
	return KitNotice{Text: text, Severity: severity}
}

// KitMouseClick starts a transcript selection at (row, col). The shell's block
// widgets translate their absolute bounds into content coordinates. It mirrors
// legacy onMouseClick: multi-click state resets on a fresh press, and
// Ctrl+click opens assistant-block URLs without starting a selection. A press
// that lands in the composer never reaches here (KitComposerMouseClick).
func (m *model) KitMouseClick(row, col int, mod tea.KeyMod) tea.Cmd {
	if m.showWelcome() {
		_, cmd := m.onWelcomeClick(row)
		return cmd
	}
	m.keepSelection = false
	m.clearComposerSelection()
	m.kitComposerRev++
	if mod&tea.ModCtrl != 0 {
		m.ctrlClickURLAt(textPoint{row: row, col: col}, m.kitWidth)
		return nil
	}
	m.trackClick(row)
	point := textPoint{row: row, col: col}
	m.selection = &textSelection{anchor: point, current: point}
	return nil
}

// KitMouseMotion extends an active drag selection.
func (m *model) KitMouseMotion(row, col int, button tea.MouseButton) tea.Cmd {
	if button != tea.MouseLeft || m.selection == nil {
		return nil
	}
	point := textPoint{row: row, col: col}
	m.selection.current = point
	m.selection.dragged = point != m.selection.anchor
	return nil
}

// KitMouseRelease copies the rendered selection through the existing helpers,
// then applies legacy multi-click parity: double-click expands to a word,
// triple-click to a paragraph, and the highlight persists until the next press.
func (m *model) KitMouseRelease(row, col int) tea.Cmd {
	if m.selection == nil {
		return nil
	}
	point := textPoint{row: row, col: col}
	m.selection.current = point
	m.selection.dragged = m.selection.dragged || point != m.selection.anchor
	width := m.kitWidth
	if width <= 0 {
		width = m.width
	}
	content := m.transcript.render(width)
	selection := *m.selection
	if !selection.dragged {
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
	// slice, never the rendered card chrome (bubble_selection.go).
	if text, ok := m.bubbleSelectedText(width, selection); ok {
		text = strings.TrimRight(text, "\n")
		if text == "" {
			m.selection = nil
			return nil
		}
		if err := m.clipboardWrite(text); err != nil {
			m.statusMsg = "Could not copy selection: " + err.Error()
			m.selection = nil
			return nil
		}
		if m.clickCount >= 2 {
			m.keepSelection = true
			m.selection = &selection
			return m.pushToast(fmt.Sprintf("Copied %d characters (selection kept).", len([]rune(text))))
		}
		m.selection = nil
		return m.pushToast(fmt.Sprintf("Copied %d characters.", len([]rune(text))))
	}
	text := selectedRenderedText(content, selection)
	if text == "" {
		m.selection = nil
		return nil
	}
	if err := m.clipboardWrite(text); err != nil {
		m.statusMsg = "Could not copy selection: " + err.Error()
		m.selection = nil
		return nil
	}
	if !selection.dragged {
		m.selection = nil
		return nil
	}
	if m.clickCount >= 2 {
		m.keepSelection = true
		m.selection = &selection
		return m.pushToast(fmt.Sprintf("Copied %d characters (selection kept).", len([]rune(text))))
	}
	m.selection = nil
	return m.pushToast(fmt.Sprintf("Copied %d characters.", len([]rune(text))))
}

// KitOverlay clips the active selection to one block's local rows and applies
// selection.go's renderer without disturbing cells outside the range.
func (m *model) KitOverlay(content string, startRow int) string {
	if m.selection == nil || !m.selection.dragged {
		return content
	}
	start, end := normalizeSelection(*m.selection)
	lines := strings.Count(content, "\n") + 1
	if end.row < startRow || start.row >= startRow+lines {
		return content
	}
	local := textSelection{dragged: true}
	if start.row < startRow {
		local.anchor = textPoint{row: 0, col: 0}
	} else {
		local.anchor = textPoint{row: start.row - startRow, col: start.col}
	}
	const maxCol = int(^uint(0) >> 1)
	if end.row >= startRow+lines {
		local.current = textPoint{row: lines - 1, col: maxCol}
	} else {
		local.current = textPoint{row: end.row - startRow, col: end.col}
	}
	// Bubble-local selections highlight only message characters, never
	// the rail/padding chrome (bubble_selection.go).
	if blockRow := startRow; blockRow >= 0 {
		width := m.kitWidth
		if width <= 0 {
			width = m.width
		}
		// Rebuild a content-global selection for the painter: anchor is
		// already global in *m.selection; paint in block-local rows by
		// offsetting content rows to global ones.
		if painted := m.paintBubbleSelectionGlobal(content, width, startRow, *m.selection); painted != content {
			return painted
		}
	}
	return renderTextSelection(content, &local, m.th.selection)
}

// kitComposerWidth is the block width the kit shell renders the composer
// at (the prompt column). Mouse cells arrive block-relative, so the model
// needs the same width to map them onto the typed prompt.
func (m *model) kitComposerWidth() int {
	if w := m.kitComposerW; w > 0 {
		return w
	}
	return max(1, m.input.Width())
}

// KitComposerMouseClick starts a composer-local selection at block cell
// (row, col). The shell reports the press; the model owns the prompt.
func (m *model) KitComposerMouseClick(row, col int) tea.Cmd {
	m.composerPress(row, col, m.kitComposerWidth())
	m.kitComposerRev++
	return nil
}

// KitComposerMouseMotion extends the composer drag. A motion with no
// active composer selection is ignored so transcript drags are untouched.
func (m *model) KitComposerMouseMotion(row, col int) tea.Cmd {
	if m.composerDrag(row, col, m.kitComposerWidth()) {
		m.kitComposerRev++
	}
	return nil
}

// KitComposerMouseRelease copies the covered slice of the typed prompt
// (never transcript text), then paints the kept multi-click highlight.
func (m *model) KitComposerMouseRelease(row, col int) tea.Cmd {
	cmd := m.composerRelease(row, col, m.kitComposerWidth())
	m.kitComposerRev++
	return cmd
}

// renderComposerAt is the width-aware composer render shared by the legacy
// viewport path and the kit shell.
func (m *model) renderComposerAt(width int) string {
	if width <= 0 {
		return ""
	}
	if m.promptStyle != promptRuled {
		t := m.th.tokens
		padding := 2
		if width < 44 {
			padding = 1
		}
		surface := m.th.composerSurface
		accent := m.th.composerAccent
		muted := m.th.composerMuted
		contentW := max(0, width-1)
		innerW := max(0, contentW-2*padding)
		row := func(text string) string {
			return accent.Render("┃") + surface.Width(contentW).Render(strings.Repeat(" ", min(padding, contentW))+ansi.Truncate(text, innerW, ""))
		}
		lines := []string{row("")}
		for _, line := range strings.Split(m.input.View(), "\n") {
			lines = append(lines, row(line))
		}
		// The label row carries the active profile (when one is enabled), the
		// model, and any non-default effort. The static "Build" chip that used
		// to lead this row was removed; an enabled profile takes its place.
		label := ""
		if profile := strings.TrimSpace(m.activeProfile); profile != "" {
			label = accent.Background(t.Background.Raised.Base.Color()).Render(profile) + surface.Render("  ")
		}
		label += muted.Background(t.Background.Raised.Base.Color()).Render(m.modelID)
		if effort := m.effortLabel(); effort != "" && effort != "default" {
			label += surface.Render("  ") + muted.Background(t.Background.Raised.Base.Color()).Render(effort)
		}
		lines = append(lines, row(""), row(label))
		cap := accent.Render("╹") + m.th.composerFill.Render(strings.Repeat("▀", contentW))
		lines = append(lines, cap)
		return m.paintComposerSelection(strings.Join(lines, "\n"), width)
	}

	rule := m.th.composerRule.Render(strings.Repeat("─", max(1, width)))
	return m.paintComposerSelection(rule+"\n"+m.input.View()+"\n"+rule, width)
}

// strippedLines is used by kit tests that need the plain content height.
func strippedLines(s string) int {
	if s == "" {
		return 0
	}
	return strings.Count(ansi.Strip(s), "\n") + 1
}
