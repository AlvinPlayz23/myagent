package tui

import (
	"fmt"
	"testing"
	"os"
)

func TestZZProbeColors(t *testing.T) {
	for _, name := range []string{"default", "tokyonight", "catppuccin", "vesper", "kanagawa"} {
		SetThemeName(name)
		tok := CurrentThemeTokens()
		fmt.Fprintf(os.Stderr, "%-12s bg=%v panel=%v base=%v muted=%v accent=%v agent0=%v border=%v\n",
			name, tok.Background.Base, tok.Background.Raised.Base, tok.Text.Base, tok.Text.Muted, tok.Text.Action.Primary, tok.Agent(0), tok.Border.Base)
	}
	SetThemeName("default")
}
