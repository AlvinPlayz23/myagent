package kit

import (
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
)

// FooterHeight is the two-line status footer height.
const FooterHeight = 2

// LoaderStyle selects the busy animation drawn beside the activity label on
// footer line 2.
type LoaderStyle uint8

const (
	// LoaderWave is the traveling dot comet (the kit footer's zero value).
	LoaderWave LoaderStyle = iota
	// LoaderSpinner is a braille spinner followed by the activity text.
	LoaderSpinner
	// LoaderShimmer sweeps a bright band across the activity text.
	LoaderShimmer
)

// ParseLoaderStyle maps a persisted name onto a loader, defaulting to the
// spinner so an unknown or empty value still animates.
func ParseLoaderStyle(name string) LoaderStyle {
	switch name {
	case "shimmer":
		return LoaderShimmer
	case "wave":
		return LoaderWave
	default:
		return LoaderSpinner
	}
}

// footerSpinnerFrames is the braille spinner used by LoaderSpinner.
var footerSpinnerFrames = []string{"⠋", "⠙", "⠹", "⠸", "⠼", "⠴", "⠦", "⠧", "⠇", "⠏"}

const (
	footerSpinnerInterval = 80 * time.Millisecond
	footerShimmerInterval = 90 * time.Millisecond
)

// ComposerFooterOpts configures the composer status rows.
type ComposerFooterOpts struct {
	ID string
	// Animations toggles the loading animation; false holds the still glyph.
	Animations bool
}

// ComposerFooter is the two-line status block below the textarea. Line 1
// carries ` · `-joined metadata on the left (bold primary profile, model, a
// muted non-default effort, cwd, git, primary file) and the muted context
// usage right-aligned. Line 2 carries the loader and busy/hint label, or the
// rotating muted tip when idle with no hint.
type ComposerFooter struct {
	WidgetBase

	Busy        bool
	Model       string
	Effort      string
	Profile     string
	Cwd         string
	Git         string
	Context     string
	Hint        string
	Tip         string
	File        string
	FilePending bool
	Loader      LoaderStyle

	wave          *LoadingWave
	animations    bool
	loaderElapsed time.Duration
	loaderFrame   int
	cache         RenderCache
}

// NewComposerFooter builds the rows with the traveling loading comet.
func NewComposerFooter(opts ComposerFooterOpts) *ComposerFooter {
	f := &ComposerFooter{
		WidgetBase: NewWidgetBase(opts.ID),
		wave:       NewLoadingWave(),
		animations: opts.Animations,
	}
	f.wave.SetAnimations(opts.Animations)
	return f
}

// SetState keeps the legacy setter form: busy, cwd, file, pending, hint.
func (f *ComposerFooter) SetState(busy bool, cwd, file string, pending bool, hint string) {
	f.Busy, f.Cwd, f.File, f.FilePending, f.Hint = busy, cwd, file, pending, hint
	f.MarkDirty()
}

// SetFooter replaces every footer field idempotently.
func (f *ComposerFooter) SetFooter(other ComposerFooter) {
	if f.Busy == other.Busy && f.Model == other.Model && f.Effort == other.Effort &&
		f.Profile == other.Profile && f.Cwd == other.Cwd && f.Git == other.Git &&
		f.Context == other.Context && f.Hint == other.Hint && f.Tip == other.Tip &&
		f.File == other.File && f.FilePending == other.FilePending && f.Loader == other.Loader {
		return
	}
	if f.Loader != other.Loader {
		f.loaderElapsed = 0
		f.loaderFrame = 0
	}
	f.Busy, f.Model, f.Effort, f.Profile = other.Busy, other.Model, other.Effort, other.Profile
	f.Cwd, f.Git, f.Context, f.Hint = other.Cwd, other.Git, other.Context, other.Hint
	f.Tip, f.File, f.FilePending = other.Tip, other.File, other.FilePending
	f.Loader = other.Loader
	f.MarkDirty()
}

// SetAnimations toggles the loading motion.
func (f *ComposerFooter) SetAnimations(on bool) {
	f.animations = on
	if f.wave != nil {
		f.wave.SetAnimations(on)
	}
	f.MarkDirty()
}

// Advance drives the loader clock from the app tick. A painted change bumps the
// footer revision so its render cache notices the child-only mutation.
func (f *ComposerFooter) Advance(d time.Duration) bool {
	if !f.Busy {
		return false
	}
	if f.Loader == LoaderWave {
		if f.wave == nil {
			return false
		}
		changed := f.wave.Advance(d)
		if changed {
			f.MarkDirty()
		}
		return changed
	}
	if !f.animations || d <= 0 {
		return false
	}
	f.loaderElapsed += d
	period := footerSpinnerInterval
	if f.Loader == LoaderShimmer {
		period = footerShimmerInterval
	}
	frame := int(f.loaderElapsed / period)
	if frame == f.loaderFrame {
		return false
	}
	f.loaderFrame = frame
	f.MarkDirty()
	return true
}

// Any reports whether the rows have anything to paint. The shell hides the
// rows (and reclaims their cells) when this is false.
func (f *ComposerFooter) Any() bool {
	return f.Busy || f.Model != "" || f.Cwd != "" || f.Git != "" || f.Context != "" ||
		f.Hint != "" || f.Tip != "" || f.File != "" || f.Profile != ""
}

// Layout records the assigned rows.
func (f *ComposerFooter) Layout(r Rect) { f.SetBounds(r) }

// Render paints the footer rows exactly w by h.
func (f *ComposerFooter) Render(w, h int) string {
	if !f.Visible || w <= 0 || h <= 0 {
		return ""
	}
	return f.cache.Render(w, h, subtreeRev(f), func() string {
		th := DefaultTheme()
		cv := lipgloss.NewCanvas(w, h)

		// ---- line 1: metadata slots left, context usage right ----
		type slot struct {
			text  string
			style lipgloss.Style
		}
		muted := lipgloss.NewStyle().Foreground(th.Text.Muted.Color())
		sep := muted.Render(" · ")
		var slots []slot
		if p := strings.TrimSpace(f.Profile); p != "" {
			slots = append(slots, slot{text: p,
				style: lipgloss.NewStyle().Bold(true).Foreground(th.Text.Action.Primary.Color())})
		}
		if f.Model != "" {
			slots = append(slots, slot{text: f.Model,
				style: lipgloss.NewStyle().Foreground(th.Text.Base.Color())})
		}
		if effort := strings.TrimSpace(f.Effort); effort != "" && effort != "default" {
			slots = append(slots, slot{text: effort, style: muted})
		}
		if f.Cwd != "" {
			slots = append(slots, slot{text: f.Cwd, style: muted})
		}
		if f.Git != "" {
			slots = append(slots, slot{text: f.Git, style: muted})
		}
		if f.File != "" {
			style := lipgloss.NewStyle().Foreground(th.Text.Action.Primary.Color())
			if f.FilePending {
				style = lipgloss.NewStyle().Bold(true).Foreground(th.Text.Action.Primary.Color())
			}
			slots = append(slots, slot{text: f.File, style: style})
		}
		left := ""
		for i, s := range slots {
			if i > 0 {
				left += sep
			}
			left += s.style.Render(s.text)
		}
		leftW := ansi.StringWidth(left)
		context := strings.TrimSpace(f.Context)
		contextW := ansi.StringWidth(context)
		line1 := ""
		switch {
		case contextW > 0 && contextW+2 < w:
			avail := w - contextW - 2
			if leftW > avail {
				left = ansi.Truncate(left, avail, "…")
				leftW = ansi.StringWidth(left)
			}
			line1 = left + strings.Repeat(" ", max(1, w-leftW-contextW)) +
				muted.Render(context)
		case leftW <= w:
			line1 = left
		default:
			line1 = ansi.Truncate(left, w, "…")
		}
		drawCells(cv, line1, 0, 0, w, 1)

		// ---- line 2: loader + hint/activity, else rotating tip ----
		x := 0
		switch {
		case f.Busy && f.Loader == LoaderWave && f.wave != nil:
			waveW := min(f.wave.Width(), w)
			f.wave.Layout(Rect{X: 0, Y: 1, W: waveW, H: 1})
			drawWidget(cv, f.wave, Rect{X: 0, Y: 1, W: waveW, H: 1}, Rect{})
			x = waveW + 1
		case f.Busy && f.Loader == LoaderSpinner:
			glyph := "⋯"
			if f.animations {
				glyph = footerSpinnerFrames[f.loaderFrame%len(footerSpinnerFrames)]
			}
			drawStyled(cv, 0, 1, 1, glyph,
				lipgloss.NewStyle().Foreground(th.Text.Action.Primary.Color()))
			x = 2
		}
		hint := strings.TrimSpace(f.Hint)
		if hint == "" && !f.Busy {
			hint = strings.TrimSpace(f.Tip)
		}
		hintW := max(0, w-x)
		if hintW > 0 && hint != "" {
			shown := ansi.Truncate(hint, hintW, "…")
			switch {
			case f.Busy && f.Loader == LoaderShimmer && f.animations:
				drawShimmer(cv, x, 1, hintW, shown, f.loaderFrame, th)
			default:
				style := muted
				if f.Busy {
					style = lipgloss.NewStyle().Bold(true).Foreground(th.Text.Action.Primary.Color())
				}
				drawStyled(cv, x, 1, hintW, shown, style)
			}
		}
		return padCanvas(cv, w, h)
	})
}

// drawShimmer sweeps a bright band across the activity text: every cell mixes
// the muted base toward the primary peak by its distance from the moving head.
func drawShimmer(cv *lipgloss.Canvas, x, y, w int, text string, frame int, th Theme) {
	if w <= 0 {
		return
	}
	base := th.Text.Muted.Color()
	peak := th.Text.Action.Primary.Color()
	const band = 6
	head := frame % (w + band*2)
	cell := 0
	for _, r := range text {
		rw := ansi.StringWidth(string(r))
		if rw == 0 {
			continue
		}
		if cell >= w {
			break
		}
		dist := cell + band - head
		if dist < 0 {
			dist = -dist
		}
		level := 1 - float64(dist)/band
		if level < 0 {
			level = 0
		}
		putGlyph(cv, x+cell, y, string(r), blendToward(base, peak, level))
		cell += rw
	}
}

// Key is a no-op: footer affordances are click targets owned by the shell.
func (f *ComposerFooter) Key(tea.KeyPressMsg) bool { return false }

// Mouse is a no-op; the shell maps a click to composer focus.
func (f *ComposerFooter) Mouse(tea.MouseMsg, Rect) bool { return false }

// FocusTarget is nil.
func (f *ComposerFooter) FocusTarget() *FocusTarget { return nil }
