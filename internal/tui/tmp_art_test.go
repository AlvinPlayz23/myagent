package tui

import (
	"fmt"
	"testing"

	"github.com/charmbracelet/x/ansi"
)

func TestTmpPrintHomeArt(t *testing.T) {
	m := newModel(nil, nil, nil, newTheme(), newMDRenderer(), "model", "")
	fmt.Println(ansi.Strip(m.KitWelcome(80, 8)))
}
