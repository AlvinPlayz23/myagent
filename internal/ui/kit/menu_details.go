package kit

import (
	"strings"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
)

// MenuDetailsHeight is the compact help block under a list: up to two muted
// lines with no divider rule.
const MenuDetailsHeight = 2

// RenderMenuDetails keeps only the highlighted item's help below the list.
func RenderMenuDetails(description string, w, h int) string {
	if w <= 0 || h <= 0 {
		return ""
	}
	if description == "" {
		return fitBlock("", w, h)
	}
	th := DefaultTheme()
	lines := strings.Split(ansi.Wrap(description, w, ""), "\n")
	if len(lines) > h {
		lines = lines[:h]
		if len(lines) > 0 {
			lines[len(lines)-1] = ansi.Truncate(lines[len(lines)-1], max(0, w-1), "") + "…"
		}
	}
	help := lipgloss.NewStyle().Foreground(th.Text.Muted.Color()).Render(strings.Join(lines, "\n"))
	return fitBlock(help, w, h)
}
