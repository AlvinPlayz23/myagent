package kit

import (
	"image/color"

	"github.com/AlvinPlayz23/myagent/internal/tui"
)

// PointerLook selects the pointer-alpha overlay strength for transcript hover.
type PointerLook uint8

const (
	// PointerHover is the 0.08 text-over-background overlay.
	PointerHover PointerLook = iota
	// PointerPressed is the 0.14 overlay.
	PointerPressed
)

const (
	pointerHoverAlpha   = 0.08
	pointerPressedAlpha = 0.14
)

// PointerBackground returns the hover/pressed background for transcript rows:
// the terminal background mixed toward the text color by 0.08 (hover) or 0.14
// (pressed). It is a flat alpha overlay, not a theme surface token, and is used
// only on the transcript; sidebar/dock/picker chrome keeps its existing hover
// treatment.
func PointerBackground(look PointerLook) color.Color {
	t := DefaultTheme()
	alpha := pointerHoverAlpha
	if look == PointerPressed {
		alpha = pointerPressedAlpha
	}
	return tui.Mix(t.Background.Base.Color(), t.Text.Base.Color(), alpha)
}

// PointerBackgroundToken wraps PointerBackground as a Token so Hoverable and
// other kit widgets can consume it like any other theme role.
func PointerBackgroundToken(look PointerLook) tui.Token {
	return tui.NewFixedToken(PointerBackground(look))
}
