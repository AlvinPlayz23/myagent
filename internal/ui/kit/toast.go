package kit

import (
	"fmt"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/AlvinPlayz23/myagent/internal/tui"
)

// Toast geometry from GOTUI.md §3.0.D: top 1, right 2, width ≤ min(44, w−6).
// The surface is a single-line, content-fit notification strip with one cell
// of padding on each side and no rail or title card.
const (
	toastTopInset   = 1
	toastRightInset = 2
	toastMaxWidth   = 44
	// toastPadX is the horizontal padding on both sides of the strip.
	toastPadX = 1
	// toastMinWidth is the narrowest renderable surface: two pad cells, the
	// glyph gutter, and one content cell.
	toastMinWidth = 7
	// toastMinTextWidth keeps short notices from collapsing into a sliver.
	// Narrow bands still win: text is clamped to the available surface.
	toastMinTextWidth = 12
	// toastGlyphW is the width reserved for the variant glyph.
	toastGlyphW = 1
)

// ToastDuration is the default auto-dismiss timer (§3.0.D: 5000 ms).
const ToastDuration = 5 * time.Second

// ToastVariant tints the left rail and glyph. It maps 1:1 onto text.feedback
// roles, so the toast never invents a color of its own.
type ToastVariant uint8

const (
	ToastInfo ToastVariant = iota
	ToastSuccess
	ToastWarning
	ToastError
)

// ToastAction is the trailing "› label" affordance. A click anywhere on the
// toast dismisses it and runs the action, matching OpenCode's onMouseUp.
type ToastAction struct {
	Label string
	Run   func()
}

// Toast is one message plus its options. Duration 0 uses ToastDuration.
type Toast struct {
	Title    string
	Message  string
	Variant  ToastVariant
	Action   *ToastAction
	Duration time.Duration
}

// duration resolves the per-toast timer.
func (t Toast) duration() time.Duration {
	if t.Duration > 0 {
		return t.Duration
	}
	return ToastDuration
}

// ToastOpts configures a ToastHost.
type ToastOpts struct {
	ID string
	// MaxWidth caps the surface; 0 means the §3.0.D cap of 60.
	MaxWidth int
}

// ToastHost is the band-10 overlay host: one visible toast plus a FIFO queue,
// positioned top-right inside the band. It is deliberately passive about keys
// (register it with WithBandCapture(false)) so typing still reaches the
// composer while a toast is up.
//
// OpenTUI counterpart: a position:absolute box with borders. OpenCode
// counterpart: packages/tui/src/ui/toast.tsx (Surface + provider queue).
type ToastHost struct {
	WidgetBase

	// MaxWidth caps the surface width; the band-derived cap still applies.
	MaxWidth int
	// AnchorWidth bounds the toast column to a sub-rect of the band (for
	// example the main content column beside a sidebar). Zero uses the full
	// band. Right inset still applies inside the anchor.
	AnchorWidth int
	// Animations toggles the affordance emphasis (bold) on hover. It mirrors
	// config.animations; the toast has no motion of its own.
	Animations bool

	queue     []Toast
	current   *Toast
	remaining time.Duration
	paused    bool
	hover     bool

	layoutDirty bool
	cache       RenderCache
}

// NewToastHost builds an empty host. Show enqueues; the host hides itself by
// reporting an empty rect while the queue is empty.
func NewToastHost(opts ToastOpts) *ToastHost {
	return &ToastHost{
		WidgetBase: NewWidgetBase(opts.ID),
		MaxWidth:   opts.MaxWidth,
		Animations: true,
	}
}

// SetMaxWidth updates the surface cap. It marks the host for relayout because a
// width change is a geometry change; values above 60 are clamped by width.
func (t *ToastHost) SetMaxWidth(width int) {
	if t.MaxWidth == width {
		return
	}
	t.MaxWidth = width
	t.layoutDirty = true
	t.MarkDirty()
}

// SetAnchorWidth keeps the toast inside a sub-rect of its band (the main column
// beside the sidebar). Zero restores full-band placement. A width change is a
// geometry change, so it marks the host for relayout.
func (t *ToastHost) SetAnchorWidth(width int) {
	if t.AnchorWidth == width {
		return
	}
	t.AnchorWidth = width
	t.layoutDirty = true
	t.MarkDirty()
}

// SetAnimations toggles hover emphasis and drops the cached paint.
func (t *ToastHost) SetAnimations(on bool) {
	if t.Animations == on {
		return
	}
	t.Animations = on
	t.MarkDirty()
}

// Show enqueues a toast. When nothing is visible it becomes current and starts
// its timer immediately; otherwise it waits its turn. Show shadows
// WidgetBase.Show (which toggles visibility) by design: the OpenCode API name
// wins, and constructors already start visible.
func (t *ToastHost) Show(toast Toast) {
	t.WidgetBase.Show()
	if t.current == nil {
		t.activate(toast)
	} else {
		t.queue = append(t.queue, toast)
	}
	t.layoutDirty = true
	t.MarkDirty()
}

// activate promotes a toast to current and restarts the timer.
func (t *ToastHost) activate(toast Toast) {
	t.current = &toast
	t.remaining = toast.duration()
	t.hover = false
	t.paused = false
}

// Dismiss drops the visible toast and promotes the queue head. It reports
// whether anything was showing.
func (t *ToastHost) Dismiss() bool {
	if t.current == nil {
		return false
	}
	t.promote()
	return true
}

// promote advances the queue after a dismissal.
func (t *ToastHost) promote() {
	if len(t.queue) == 0 {
		t.current = nil
		t.remaining = 0
	} else {
		next := t.queue[0]
		t.queue = t.queue[1:]
		t.activate(next)
	}
	t.layoutDirty = true
	t.MarkDirty()
}

// Current returns the visible toast.
func (t *ToastHost) Current() (Toast, bool) {
	if t.current == nil {
		return Toast{}, false
	}
	return *t.current, true
}

// Pending is the "+N more" count: queued toasts behind the visible one.
func (t *ToastHost) Pending() int { return len(t.queue) }

// Len counts the visible toast plus everything queued.
func (t *ToastHost) Len() int {
	if t.current == nil {
		return len(t.queue)
	}
	return 1 + len(t.queue)
}

// Active reports whether a toast is showing; it is the natural gate for the
// TickDriver subscription.
func (t *ToastHost) Active() bool { return t.current != nil }

// Paused reports the hover pause state.
func (t *ToastHost) Paused() bool { return t.paused }

// SetPaused pauses or resumes the auto-dismiss timer idempotently.
// OpenCode: toast.pause()/resume() on mouse over/out.
func (t *ToastHost) SetPaused(paused bool) {
	if t.paused == paused {
		return
	}
	t.paused = paused
	t.MarkDirty()
}

// Advance consumes elapsed animation time. It reports whether the visible
// toast changed (a dismissal), so a tick loop can skip a repaint otherwise.
// OpenCode: the setTimeout behind ToastSurface, driven by the kit TickDriver.
func (t *ToastHost) Advance(d time.Duration) bool {
	if t.current == nil || t.paused || d <= 0 {
		return false
	}
	t.remaining -= d
	if t.remaining > 0 {
		return false
	}
	t.promote()
	return true
}

// Pointer syncs the hover state from an app-level mouse-motion event. Root only
// routes motion to the widget under the pointer, so the integration layer (or a
// test) feeds coordinates here to notice the pointer leaving the toast.
func (t *ToastHost) Pointer(x, y int) bool {
	inside := t.current != nil && t.Bounds().Contains(x, y)
	changed := false
	if t.hover != inside {
		t.hover = inside
		t.MarkDirty()
		changed = true
	}
	if inside != t.paused {
		t.SetPaused(inside)
		changed = true
	}
	return changed
}

// NeedsLayout reports a queue change: a promoted toast can change the surface
// height without a terminal resize, so Root must re-run the geometry pass.
func (t *ToastHost) NeedsLayout() bool { return t.layoutDirty }

// Layout places the content-fit surface top-right inside the anchor (or the
// full band when no anchor is set). Root hands the host the full band rect; the
// host owns its own placement.
// OpenTUI: position:absolute top={1} right={2} + maxWidth.
func (t *ToastHost) Layout(r Rect) {
	t.layoutDirty = false
	if t.current == nil || !t.Visible {
		t.SetBounds(Rect{X: r.X, Y: r.Y})
		return
	}
	bandW := r.W
	if t.AnchorWidth > 0 && t.AnchorWidth < bandW {
		bandW = t.AnchorWidth
	}
	w := t.width(bandW)
	if w < toastMinWidth {
		t.SetBounds(Rect{X: r.X, Y: r.Y})
		return
	}
	rows := t.rows(w)
	t.SetBounds(Rect{
		X: r.X + bandW - toastRightInset - w,
		Y: r.Y + toastTopInset,
		W: w,
		H: len(rows),
	})
}

// width resolves a content-fit width clamped to min(MaxWidth or 60, bandW−6).
// A short message gets a narrow surface; a long one wraps at the cap. It
// returns 0 when the band is too narrow for a renderable surface.
// OpenCode: maxWidth={Math.min(60, dimensions().width - 6)}.
func (t *ToastHost) width(bandW int) int {
	cap := t.MaxWidth
	if cap <= 0 {
		cap = toastMaxWidth
	}
	cap = min(cap, toastMaxWidth)
	avail := bandW - 6
	if avail < toastMinWidth {
		return 0
	}
	cap = min(cap, avail)
	textCap := max(1, cap-2*toastPadX)
	textW := max(t.naturalWidth(), toastMinTextWidth)
	textW = min(textW, textCap)
	w := textW + 2*toastPadX
	if w < toastMinWidth {
		return 0
	}
	return w
}

// bodyText joins the title and message onto the single toast line.
func (t *ToastHost) bodyText() string {
	if t.current == nil {
		return ""
	}
	clean := func(s string) string { return strings.Join(strings.Fields(s), " ") }
	title, msg := clean(t.current.Title), clean(t.current.Message)
	switch {
	case title != "" && msg != "":
		return title + " · " + msg
	case title != "":
		return title
	default:
		return msg
	}
}

// queueSuffix is the inline "+N more" counter.
func (t *ToastHost) queueSuffix() string {
	if n := len(t.queue); n > 0 {
		return fmt.Sprintf(" · +%d more", n)
	}
	return ""
}

// naturalWidth is the width the single line would like before truncation: the
// glyph gutter, title/message, queue counter, and action affordance.
func (t *ToastHost) naturalWidth() int {
	if t.current == nil {
		return 0
	}
	body := t.bodyText()
	width := 0
	if body != "" {
		width = toastGlyphW + 1 + ansi.StringWidth(body)
	}
	width += ansi.StringWidth(t.queueSuffix())
	if label := t.actionLabel(); label != "" {
		width += 2 + ansi.StringWidth(label)
	}
	return width
}

// textWidth is the usable content width inside the horizontal padding.
func (t *ToastHost) textWidth(surfaceW int) int {
	return max(1, surfaceW-2*toastPadX)
}

// toastRowKind selects the row style.
type toastRowKind uint8

const (
	toastRowText toastRowKind = iota
	toastRowTitle
	toastRowMuted
	toastRowAction
)

// toastRow is one painted content line inside the surface.
type toastRow struct {
	text string
	kind toastRowKind
}

// rows describes the single-line strip. The layout derives the host height
// from len(rows); it is always one row while a toast is visible.
func (t *ToastHost) rows(surfaceW int) []toastRow {
	if t.current == nil {
		return nil
	}
	return []toastRow{{text: t.bodyText(), kind: toastRowText}}
}

// wrapWords greedily wraps each explicit line to w cells. Long words overflow
// and are truncated at paint time.
func wrapWords(s string, w int) []string {
	if s == "" {
		return nil
	}
	if w <= 0 {
		return []string{s}
	}
	var out []string
	for _, para := range strings.Split(s, "\n") {
		line := ""
		for _, word := range strings.Fields(para) {
			switch {
			case line == "":
				line = word
			case ansi.StringWidth(line)+1+ansi.StringWidth(word) <= w:
				line += " " + word
			default:
				out = append(out, line)
				line = word
			}
		}
		out = append(out, line)
	}
	return out
}

// toastTint maps a variant to its feedback text role.
func toastTint(th Theme, v ToastVariant) tui.Token {
	switch v {
	case ToastSuccess:
		return th.Text.Feedback.Success.Base
	case ToastWarning:
		return th.Text.Feedback.Warning.Base
	case ToastError:
		return th.Text.Feedback.Error.Base
	default:
		return th.Text.Feedback.Info.Base
	}
}

// toastGlyph is the width-1 status mark on the first content row. It carries
// the variant independently of color, so the notice survives a monochrome
// terminal or a color-vision difference.
func toastGlyph(v ToastVariant) string {
	switch v {
	case ToastSuccess:
		return "✓"
	case ToastWarning:
		return "!"
	case ToastError:
		return "✗"
	default:
		return "◈"
	}
}

// actionLabel is the rendered affordance, including the space after ›.
func (t *ToastHost) actionLabel() string {
	if t.current == nil || t.current.Action == nil {
		return ""
	}
	return "› " + t.current.Action.Label
}

// actionFits reports whether the affordance can be painted beside the body.
// A click must not run an action the user cannot see.
func (t *ToastHost) actionFits(surfaceW int) bool {
	label := t.actionLabel()
	if label == "" {
		return false
	}
	bodyW := max(1, t.textWidth(surfaceW)-toastGlyphW-1)
	return ansi.StringWidth(label)+2 < bodyW
}

// Render paints the compact single-line raised strip: the semantic glyph, the
// title/message (truncated with an ellipsis), the muted queue counter, and the
// right-aligned "› action" affordance. No rail, no bold title card.
func (t *ToastHost) Render(w, h int) string {
	if !t.Visible || t.current == nil || w < toastMinWidth || h < 1 {
		return ""
	}
	return t.cache.Render(w, h, t.Rev(), func() string {
		th := DefaultTheme()
		tint := toastTint(th, t.current.Variant)
		bg := th.Background.Raised.Base
		cv := lipgloss.NewCanvas(w, h)
		fillRect(cv, 0, 0, w, h, bg)
		glyphStyle := lipgloss.NewStyle().
			Foreground(tint.Color()).
			Background(bg.Color())
		drawStyled(cv, toastPadX, 0, toastGlyphW, toastGlyph(t.current.Variant), glyphStyle)

		bodyX := toastPadX + toastGlyphW + 1
		bodyW := max(1, w-toastPadX-bodyX)
		action := t.actionLabel()
		actionW := 0
		if t.actionFits(w) {
			actionW = ansi.StringWidth(action)
			bodyW = max(1, bodyW-actionW-2)
		}
		bodyStyle := lipgloss.NewStyle().Foreground(th.Text.Base.Color())
		muted := lipgloss.NewStyle().Foreground(th.Text.Muted.Color())
		text := t.bodyText()
		if suffix := t.queueSuffix(); suffix != "" {
			suffixW := ansi.StringWidth(suffix)
			if suffixW >= bodyW {
				suffix, suffixW = "", 0
			}
			shown := ansi.Truncate(text, bodyW-suffixW, "…")
			drawStyled(cv, bodyX, 0, bodyW, shown, bodyStyle)
			drawStyled(cv, bodyX+ansi.StringWidth(shown), 0, suffixW, suffix, muted)
		} else {
			drawStyled(cv, bodyX, 0, bodyW, text, bodyStyle)
		}
		if actionW > 0 {
			style := muted
			if t.hover && t.Animations {
				style = lipgloss.NewStyle().Bold(true).
					Foreground(th.Text.Action.Primary.Color())
			}
			drawStyled(cv, w-toastPadX-actionW, 0, actionW, action, style)
		}
		return padCanvas(cv, w, h)
	})
}

// Mouse pauses the timer while hovering and runs the action on click.
// OpenTUI: onMouseOver/onMouseOut/onMouseUp on the toast box.
func (t *ToastHost) Mouse(ev tea.MouseMsg, r Rect) bool {
	if ev == nil || t.current == nil {
		return false
	}
	m := ev.Mouse()
	inside := r.Contains(m.X, m.Y)
	switch ev.(type) {
	case tea.MouseMotionMsg:
		if t.Pointer(m.X, m.Y) || inside {
			return true
		}
		return false
	case tea.MouseClickMsg:
		if !inside {
			return false
		}
		action := t.current.Action
		run := action != nil && action.Run != nil && t.actionFits(r.W)
		t.promote()
		if run {
			action.Run()
		}
		return true
	}
	return false
}

// Key is a no-op: a toast is a notification, never a keyboard target.
func (t *ToastHost) Key(tea.KeyPressMsg) bool { return false }

// FocusTarget is nil: toasts are not focus stops.
func (t *ToastHost) FocusTarget() *FocusTarget { return nil }
