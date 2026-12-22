package tui

// Welcome screen v2 (Go-native).
//
// Layout (top to bottom): a centered logo and menu, a responsive tip, and the
// working directory at the bottom edge.
//
// Two surfaces share this file:
//   - welcomeDefault: a two-tone block wordmark with one hint line (and, in the
//     legacy shell, the full text menu). No braille art, so it works on every
//     terminal.
//   - welcomeMyagent: the same centered hierarchy with a tiered myagent mark.
// The animated orb/banner/wave/rain/fill styles keep their old renderer.

import (
	"context"
	_ "embed"
	"os/exec"
	"runtime/debug"
	"strings"
	"sync"
	"time"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
)

//go:embed assets/logo07.txt
var myagentLogoFull string

//go:embed assets/logo05.txt
var myagentLogoSmall string

// Height at or above which the small logo is shown (below it, no logo).
const myagentSmallMinHeight = 22

// Height at or above which the full logo is shown.
const myagentFullMinHeight = 26

// myagentLogoTier picks the diamond-mark art by terminal height, stepping down
// while the stacked column would overflow.
type myagentLogoTier int

const (
	logoHidden myagentLogoTier = iota
	logoCompact
	logoFull
)

func myagentTierForHeight(h int) myagentLogoTier {
	if h < myagentSmallMinHeight {
		return logoHidden
	}
	if h < myagentFullMinHeight {
		return logoCompact
	}
	return logoFull
}

func (t myagentLogoTier) art() string {
	switch t {
	case logoFull:
		return myagentLogoFull
	case logoCompact:
		return myagentLogoSmall
	default:
		return ""
	}
}

func (t myagentLogoTier) stepDown() (myagentLogoTier, bool) {
	switch t {
	case logoFull:
		return logoCompact, true
	case logoCompact:
		return logoHidden, true
	default:
		return logoHidden, false
	}
}

// myagentArtLines splits embedded logo art into lines, normalizing the CRLF
// line endings the asset files ship with so stray \r never reaches the
// terminal (it would rewind the cursor mid-row and garble bordered layouts).
func myagentArtLines(art string) []string {
	if art == "" {
		return nil
	}
	return strings.Split(strings.Trim(strings.ReplaceAll(art, "\r\n", "\n"), "\n"), "\n")
}

func logoArtWidth(art string) int {
	w := 0
	for _, l := range myagentArtLines(art) {
		if n := lipgloss.Width(l); n > w {
			w = n
		}
	}
	return w
}

func logoArtRows(art string) int { return len(myagentArtLines(art)) }

// shimmerLogoLines colors the braille art with a bright band sweeping
// horizontally (same cadence as the banner: welcomeFrame/96). Only the color
// animates; the silhouette never changes, so layout is stable. Plain ASCII
// spaces stay unstyled; every art cell keeps its column.
func (m *model) shimmerLogoLines(art string) []string {
	lines := myagentArtLines(art)
	span := float64(logoArtWidth(art)) + 8
	head := span*float64(m.welcomeFrame)/welcomeFrameCount - 4
	rows := make([]string, 0, len(lines))
	for _, line := range lines {
		var sb strings.Builder
		x := 0
		for _, r := range line {
			if r == ' ' {
				sb.WriteRune(' ')
				x++
				continue
			}
			d := float64(x) - head
			if d < 0 {
				d = -d
			}
			switch {
			case d < 2:
				sb.WriteString(m.th.cmdPickerSel.Render(string(r)))
			case d < 5:
				sb.WriteString(m.th.textPrimary.Render(string(r)))
			default:
				sb.WriteString(m.th.muted.Render(string(r)))
			}
			x++
		}
		rows = append(rows, sb.String())
	}
	return rows
}

// renderMyagentLogo draws the myagent mark centered with a neutral shimmer.
// Every row is padded to the full art width before centering so the block
// stays aligned: centering each ragged line individually would shift narrow
// rows right and leave the widest row's edge sticking out (the stray pixel).
func (m *model) renderMyagentLogo(tier myagentLogoTier) string {
	art := tier.art()
	if art == "" || m.width < 24 {
		return ""
	}
	rows := m.shimmerLogoLines(art)
	logoW := logoArtWidth(art)
	for i, r := range rows {
		if w := lipgloss.Width(r); w < logoW {
			r += strings.Repeat(" ", logoW-w)
		}
		rows[i] = centerLine(r, m.width)
	}
	return strings.Join(rows, "\n")
}

// --- git branch (cached, best-effort) ---

var welcomeGitCache struct {
	sync.Mutex
	cwd      string
	branch   string
	at       time.Time
	inflight bool
}

// welcomeGitBranch returns the cached short branch for cwd, or "" outside a
// repo / before the first lookup lands. The render path never blocks on
// fork+exec: misses and stale entries refresh on a background goroutine
// (single-flighted) while the frame keeps the stale value or "".
func welcomeGitBranch(cwd string) string {
	welcomeGitCache.Lock()
	if welcomeGitCache.cwd == cwd {
		branch, fresh := welcomeGitCache.branch, time.Since(welcomeGitCache.at) < 5*time.Second
		if fresh || welcomeGitCache.inflight {
			welcomeGitCache.Unlock()
			return branch
		}
		welcomeGitCache.inflight = true
		welcomeGitCache.Unlock()
		go refreshGitBranch(cwd)
		return branch
	}
	if welcomeGitCache.inflight {
		welcomeGitCache.Unlock()
		return ""
	}
	welcomeGitCache.inflight = true
	welcomeGitCache.Unlock()
	go refreshGitBranch(cwd)
	return ""
}

// refreshGitBranch resolves the branch off-frame and publishes it. The
// timeout backstops hung git invocations; failures publish "" (not a repo).
func refreshGitBranch(cwd string) {
	branch := ""
	ctx, cancel := context.WithTimeout(context.Background(), 500*time.Millisecond)
	defer cancel()
	if out, err := exec.CommandContext(ctx, "git", "-C", cwd, "symbolic-ref", "--short", "HEAD").Output(); err == nil {
		branch = strings.TrimSpace(string(out))
	}
	welcomeGitCache.Lock()
	welcomeGitCache.cwd, welcomeGitCache.branch, welcomeGitCache.at, welcomeGitCache.inflight = cwd, branch, time.Now(), false
	welcomeGitCache.Unlock()
}

// --- location line (bottom-right, above the prompt box) ---

// locationText builds the `{branch} {cwd}` line: accent branch plus the
// home-collapsed working directory.
func (m *model) locationText() string {
	var sb strings.Builder
	if branch := welcomeGitBranch(m.cwd); branch != "" {
		sb.WriteString(m.th.accentUser.Render("⎇ " + branch))
		sb.WriteString(" ")
	}
	sb.WriteString(m.th.muted.Render(collapseHome(m.cwd)))
	return sb.String()
}

// renderWelcomeLocation right-aligns the location line on the bottom row of
// the welcome area, directly above the prompt box. Overlong paths truncate
// from the left (ANSI-aware) so the significant tail stays visible.
func (m *model) renderWelcomeLocation() string {
	line := m.locationText()
	if lipgloss.Width(line) > m.width && m.width > 1 {
		line = ansi.TruncateLeft(line, m.width, "…")
	}
	if w := lipgloss.Width(line); w < m.width {
		line = strings.Repeat(" ", m.width-w) + line
	}
	return line
}

// --- menu ---

// --- hint ---

// welcomeHintPlain returns the unstyled hint text: the disabled-tools notice
// when a deny list is in effect, otherwise the prompt hint narrowed to fit the
// terminal. Shared by every welcome style so the rain, hero box, and stacked
// layouts report the same thing.
func (m *model) welcomeHintPlain() string {
	names := unionTools(m.disabledTools, nil)
	if len(names) == 0 {
		if m.width < 34 {
			return "Type a prompt to begin"
		}
		if m.width < 44 {
			return "Type a prompt · /help for commands"
		}
		return "Type a prompt to begin · /help for commands"
	}
	// Sorted by unionTools so the line reads the same on every restart,
	// whatever order the toggles were applied in.
	scope := ""
	if len(m.sessionDisabledTools) > 0 {
		scope = " (session)"
	} else if len(m.globalDisabledTools) > 0 {
		scope = " (global)"
	}
	return "Disabled tools: " + strings.Join(names, ", ") + scope
}

// welcomeHint returns the styled, centered hint line. Truncates from the right
// so a long deny list cannot wrap and push the layout down a row.
func (m *model) welcomeHint() string {
	plain := m.welcomeHintPlain()
	if m.width > 1 && lipgloss.Width(plain) > m.width {
		plain = ansi.Truncate(plain, m.width, "…")
	}
	return centerLine(m.th.muted.Render(plain), m.width)
}

// welcomeMenuItems lists the `label … key` rows: action left (bold),
// key right (gray). Keys shown are all real (typed text or real binds).
// welcomeMenuActions runs parallel: the click/hover target per row.
var welcomeMenuItems = [][2]string{
	{"Start typing", "↵"},
	{"Commands & keys", "/help"},
	{"Resume a session", "/resume"},
	{"Switch model", "/models"},
	{"Quit", "ctrl+c"},
}

// welcomeMenuActions maps each menu row to its click behavior: focus the
// composer, submit a slash command, or request quit (via pending-confirm).
var welcomeMenuActions = []string{"focus", "/help", "/resume", "/models", "quit"}

// renderWelcomeMenu centers the menu block; block width fits the widest row
// with a 4-col gap, minimum 30. The hovered row gets the
// hover background (repainted via refreshViewport on hover flip).
func (m *model) renderWelcomeMenu() string {
	contentMin := 0
	for _, item := range welcomeMenuItems {
		if n := len([]rune(item[0])) + len([]rune(item[1])) + 4; n > contentMin {
			contentMin = n
		}
	}
	menuWidth := max(30, contentMin)
	if menuWidth > m.width-4 && m.width-4 > 10 {
		menuWidth = m.width - 4
	}
	var rows []string
	for i, item := range welcomeMenuItems {
		gap := menuWidth - len([]rune(item[0])) - len([]rune(item[1]))
		if gap < 2 {
			gap = 2
		}
		row := item[0] + strings.Repeat(" ", gap) + item[1]
		if m.hoverKind == hoverWelcome && m.hoverIdx == i {
			rows = append(rows, centerLine(m.th.rowHover.Render(row), m.width))
			continue
		}
		rows = append(rows, centerLine(
			m.th.textPrimary.Render(item[0])+
				strings.Repeat(" ", gap)+
				m.th.muted.Render(item[1]), m.width))
	}
	return strings.Join(rows, "\n")
}

// welcomeLayout accumulates content lines while recording the menu's
// [start, end) row range for click/hover hit-testing.
type welcomeLayout struct {
	lines        []string
	menuStart    int
	menuEnd      int
	menuRecorded bool
}

func (l *welcomeLayout) add(s string) {
	l.lines = append(l.lines, strings.Split(s, "\n")...)
}

func (l *welcomeLayout) blanks(n int) {
	for range n {
		l.lines = append(l.lines, "")
	}
}

func (l *welcomeLayout) addMenu(m *model) {
	l.menuStart = len(l.lines)
	l.add(m.renderWelcomeMenu())
	l.menuEnd = len(l.lines)
	l.menuRecorded = true
}

func (l *welcomeLayout) record(m *model) {
	if l.menuRecorded {
		m.welcomeMenu[0], m.welcomeMenu[1] = l.menuStart, l.menuEnd
	} else {
		m.welcomeMenu[0], m.welcomeMenu[1] = -1, -1
	}
}

// welcomeViewportHeight is the content budget for the welcome layout. The kit
// shell publishes its own viewport height through kitViewportH so the welcome
// shares one layout implementation without borrowing the legacy viewport.
func (m *model) welcomeViewportHeight() int {
	if m.kitViewportH > 0 {
		return m.kitViewportH
	}
	if h := m.viewport.Height(); h > 0 {
		return h
	}
	return max(10, m.height-10)
}

// --- stacked default layout (text title, no braille) ---

func (m *model) renderDefaultWelcome() string {
	if m.width < 24 {
		return centerLine(m.th.cmdPickerSel.Render("myagent"), m.width)
	}
	vh := m.welcomeViewportHeight()
	title := centerLine(m.th.cmdPickerSel.Render("myagent"), m.width)
	hint := m.welcomeHint()
	location := m.renderWelcomeLocation()

	// Measure the middle so centering weights toward the top (/3).
	menuRows := len(welcomeMenuItems)
	middleRows := 1 + 1 + menuRows + 1 + 1 // title, gap, menu, gap, hint
	topPad := (vh - 2 - middleRows) / 3
	if topPad < 0 {
		topPad = 0
	}
	var l welcomeLayout
	l.blanks(1) // top margin row (the location line moved to the bottom)
	l.blanks(topPad)
	l.add(title)
	l.blanks(1)
	l.addMenu(m)
	l.blanks(1)
	l.add(hint)
	// Fill so the location line sits at the bottom of the viewport.
	for len(l.lines) < vh-1 {
		l.lines = append(l.lines, "")
	}
	l.add(location)
	l.record(m)
	return strings.Join(l.lines, "\n")
}

// --- myagent layout (braille tiers + hero box when wide) ---

func (m *model) renderMyagentWelcome() string {
	if m.width < 24 {
		return centerLine(m.th.cmdPickerSel.Render("myagent"), m.width)
	}
	vh := m.welcomeViewportHeight()
	compact := vh < 14
	return m.renderMyagentStacked(vh, compact)
}

// renderMyagentStacked is the narrow fallback: tiered logo, title, menu, hint,
// and the location line at the bottom. The logo steps down while the column
// overflows.
func (m *model) renderMyagentStacked(vh int, compact bool) string {
	title := centerLine(m.th.cmdPickerSel.Render("myagent"), m.width)
	hint := m.welcomeHint()
	location := m.renderWelcomeLocation()

	tier := myagentTierForHeight(vh)
	if m.width < 44 && tier == logoFull {
		tier = logoCompact
	}
	if compact {
		tier = logoHidden
	}
	menuRows := len(welcomeMenuItems)
	// fixed rows besides the logo: margin + title + gaps + menu + gaps + hint + location
	fixed := 1 + 1 + 1 + menuRows + 1 + 1 + 1
	for tier != logoHidden {
		if fixed+logoArtRows(tier.art())+1 <= vh {
			break
		}
		next, ok := tier.stepDown()
		if !ok {
			break
		}
		tier = next
	}

	logo := m.renderMyagentLogo(tier)
	logoRows := 0
	if logo != "" {
		logoRows = strings.Count(logo, "\n") + 2 // art + trailing gap
	}
	topPad := (vh - 1 - (logoRows + 1 + 1 + menuRows + 1 + 1) - 1) / 3
	if topPad < 0 {
		topPad = 0
	}
	var l welcomeLayout
	l.blanks(1) // top margin row (the location line moved to the bottom)
	l.blanks(topPad)
	if logo != "" {
		l.add(logo)
		l.blanks(1)
	}
	l.add(title)
	l.blanks(1)
	l.addMenu(m)
	l.blanks(1)
	l.add(hint)
	for len(l.lines) < vh-1 {
		l.lines = append(l.lines, "")
	}
	l.add(location)
	l.record(m)
	return strings.Join(l.lines, "\n")
}

// homeWordmarkRows picks the widest mark the home region can show: the
// two-tone wordmark, the two-row block banner, or the plain name. It returns
// nil when the region is too small for any mark.
func (m *model) homeWordmarkRows(width, height int) []string {
	switch {
	case width >= homeMarkWidth() && height >= len(homeLogoLeft):
		rows := m.homeMarkRows()
		for i, line := range rows {
			rows[i] = centerLine(line, width)
		}
		return rows
	case width >= 31 && height >= 2:
		rows := make([]string, 0, len(bannerRows))
		for _, line := range bannerRows {
			rows = append(rows, centerLine(m.th.textPrimary.Render(line), width))
		}
		return rows
	case width >= len("myagent"):
		return []string{centerLine(m.th.textPrimary.Bold(true).Render("myagent"), width)}
	default:
		return nil
	}
}

// appVersion returns the build version for the welcome card.
func appVersion() string {
	if info, ok := debug.ReadBuildInfo(); ok && info.Main.Version != "" && info.Main.Version != "(devel)" {
		return info.Main.Version
	}
	return "dev"
}

// renderHomeWordmark renders the kimi-style framed welcome card: a rounded
// primary border, centered wordmark and hint, and left-aligned info rows
// (Directory, Session, Model, Version). The card is at most 75 cells wide
// and centered in the region.
func (m *model) renderHomeWordmark(width, height int) string {
	if width <= 0 || height <= 0 {
		return ""
	}
	primary := lipgloss.NewStyle().Foreground(m.th.tokens.Text.Action.Primary.Color())
	label := lipgloss.NewStyle().Bold(true).Foreground(m.th.tokens.Text.Muted.Color())
	session := "new"
	if m.currentSessionID != nil {
		if id := m.currentSessionID(); id != "" {
			session = id
		}
	}
	modelName := m.modelID
	if modelName == "" {
		modelName = "not set"
	}
	cwd := collapseHome(m.cwd)
	if cwd == "" {
		cwd = "."
	}

	if width < 24 {
		title := primary.Bold(true).Render(ansi.Truncate("Welcome to myagent!", width, "…"))
		hint := m.th.muted.Render(ansi.Truncate("Send /help for help information.", width, "…"))
		rows := []string{"", centerLine(title, width), centerLine(hint, width)}
		for len(rows) < height {
			rows = append(rows, "")
		}
		return strings.Join(rows[:min(len(rows), height)], "\n")
	}

	cardW := min(width, 75)
	innerW := max(1, cardW-4)
	inner := func(s string) string {
		s = ansi.Truncate(s, innerW, "…")
		if pad := innerW - ansi.StringWidth(s); pad > 0 {
			s += strings.Repeat(" ", pad)
		}
		return primary.Render("│") + "  " + s + primary.Render("│")
	}
	blank := primary.Render("│") + strings.Repeat(" ", cardW-2) + primary.Render("│")

	// Header: the wordmark mark, else a bold heading. Fits inside innerW.
	mark := m.homeWordmarkRows(innerW, 99)
	var content []string
	content = append(content, blank)
	if len(mark) > 0 {
		for _, row := range mark {
			content = append(content, inner(row))
		}
	} else {
		content = append(content, inner(centerLine(primary.Bold(true).Render("Welcome to myagent!"), innerW)))
	}
	hint := ansi.Truncate(m.welcomeHintPlain(), innerW, "…")
	if hint != "" {
		content = append(content, blank)
		content = append(content, inner(centerLine(m.th.muted.Render(hint), innerW)))
	}
	content = append(content, blank)
	info := [][2]string{
		{"Directory: ", cwd},
		{"Session:   ", session},
		{"Model:     ", modelName},
		{"Version:   ", appVersion()},
	}
	for _, kv := range info {
		content = append(content, inner(label.Render(kv[0])+kv[1]))
	}
	content = append(content, blank)

	lines := make([]string, 0, len(content)+2)
	lines = append(lines, primary.Render("╭"+strings.Repeat("─", cardW-2)+"╮"))
	lines = append(lines, content...)
	lines = append(lines, primary.Render("╰"+strings.Repeat("─", cardW-2)+"╯"))

	// Center the card horizontally in the region and place it in the top third
	// of the vertical space so the composer stays visually anchored below.
	x := max(0, (width-cardW)/2)
	left := strings.Repeat(" ", x)
	for i, line := range lines {
		lines[i] = left + line
	}
	if len(lines) > height {
		lines = lines[:height]
	}
	top := max(0, (height-len(lines))/3)
	out := make([]string, 0, height)
	out = append(out, make([]string, top)...)
	out = append(out, lines...)
	for len(out) < height {
		out = append(out, "")
	}
	return strings.Join(out[:min(height, len(out))], "\n")
}

// trimToHeight drops leading rows when the mark itself exceeds the region,
// keeping the bottom of the glyphs rather than letting the block overflow.
func trimToHeight(rows []string, height int) []string {
	if len(rows) > height {
		return rows[len(rows)-height:]
	}
	return rows
}

// homeLogoLeft and homeLogoRight are the two halves of the default startup
// mark, drawn in OpenCode's block idiom (opencode/packages/tui/src/logo.ts):
// three-row block letters on a shared baseline, with y and g hanging two rows
// below it, spelling the product name as a muted leading word beside a bright
// trailing word, so the mark reads as the name without a separate text title.
// The glyphs encode shading as punctuation; renderHomeLogoLine paints it:
//
//	_  space on the shadow fill     ^  half block on the shadow fill
//	~  half block in the shadow     ,  lower half block in the shadow
//
// The shade is 25% of each word's color mixed into the background, which fills
// the counters and baselines softly instead of leaving hard hollows. Rows are
// padded to a shared width by homeArtRows, so narrow rows never shift the block.
var (
	homeLogoLeft = []string{
		"█▀▄▀█ █__█",
		"█_█_█ █__█",
		"▀~▀~▀ ▀▀▀█",
		"      ▀▀▀▀",
	}
	homeLogoRight = []string{
		"█▀▀█ █▀▀█ █▀▀█ █▀▀▄ █  ",
		"█__█ █__█ █^^^ █__█ █▀",
		"▀▀▀▀ ▀▀▀█ ▀▀▀▀ ▀~~▀ ▀▀▀",
		"     ▀▀▀▀",
	}
)

// homeLogoWordGap is the gap between the muted and bright words.
const homeLogoWordGap = 2

// homeLogoShade is how much of the glyph color is mixed into the background for
// the soft fill inside the letters (OpenCode's tint(background, fg, 0.25)).
const homeLogoShade = 0.25

// homeMarkWidth is the full mark's width in terminal cells.
func homeMarkWidth() int {
	left, right := homeArtRows(homeLogoLeft), homeArtRows(homeLogoRight)
	return lipgloss.Width(left[0]) + homeLogoWordGap + lipgloss.Width(right[0])
}

// homeArtRows right-pads every row to the widest one. Centering rows of
// different widths individually would shift the narrow ones right and shear the
// block; a shared width keeps the stems aligned.
func homeArtRows(art []string) []string {
	w := 0
	for _, row := range art {
		if n := lipgloss.Width(row); n > w {
			w = n
		}
	}
	rows := make([]string, len(art))
	for i, row := range art {
		rows[i] = row + strings.Repeat(" ", w-lipgloss.Width(row))
	}
	return rows
}

// renderHomeLogoLine paints one art row with OpenCode's shadow legend. fg is the
// word's color, shadow its 25% fill; bold marks the bright trailing word.
func renderHomeLogoLine(line string, fg, shadow Token, bold bool) string {
	glyph := lipgloss.NewStyle().Foreground(fg.Color())
	fill := lipgloss.NewStyle().Foreground(fg.Color()).Background(shadow.Color())
	if bold {
		glyph = glyph.Bold(true)
		fill = fill.Bold(true)
	}
	shade := lipgloss.NewStyle().Foreground(shadow.Color())
	var sb strings.Builder
	for _, r := range line {
		switch r {
		case '_':
			sb.WriteString(fill.Render(" "))
		case '^':
			sb.WriteString(fill.Render("▀"))
		case '~':
			sb.WriteString(shade.Render("▀"))
		case ',':
			sb.WriteString(shade.Render("▄"))
		default:
			sb.WriteString(glyph.Render(string(r)))
		}
	}
	return sb.String()
}

// homeMarkRows paints the two-tone startup mark: muted "my" beside a bold
// "agent", each word carrying its own shadow shade derived from its color.
func (m *model) homeMarkRows() []string {
	tokens := m.th.tokens
	leftFg, rightFg := tokens.Text.Muted, tokens.Text.Base
	leftShadow := Tint(tokens.Background.Base, leftFg, homeLogoShade)
	rightShadow := Tint(tokens.Background.Base, rightFg, homeLogoShade)
	left, right := homeArtRows(homeLogoLeft), homeArtRows(homeLogoRight)
	gap := strings.Repeat(" ", homeLogoWordGap)
	rows := make([]string, len(left))
	for i := range left {
		rows[i] = renderHomeLogoLine(left[i], leftFg, leftShadow, false) +
			gap + renderHomeLogoLine(right[i], rightFg, rightShadow, true)
	}
	return rows
}
