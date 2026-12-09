package tui

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"charm.land/lipgloss/v2"
)

// compact formats a token count like pi's footer: 1234 -> "1.2k",
// 3000000 -> "3.0M".
func compact(n int) string {
	switch {
	case n >= 1_000_000:
		return fmt.Sprintf("%.1fM", float64(n)/1_000_000)
	case n >= 1_000:
		return fmt.Sprintf("%.1fk", float64(n)/1_000)
	default:
		return fmt.Sprintf("%d", n)
	}
}

// collapseHome replaces the user's home directory prefix with "~".
func collapseHome(p string) string {
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		return p
	}
	if p == home {
		return "~"
	}
	if strings.HasPrefix(p, home+string(filepath.Separator)) {
		return "~" + p[len(home):]
	}
	return p
}

// padBetween places left and right on one line, space-padded so right is
// flush against width. If the two would overlap, they are joined by a single
// space. Visible width is measured with lipgloss.Width (ANSI-aware).
func padBetween(left, right string, width int) string {
	lw := lipgloss.Width(left)
	rw := lipgloss.Width(right)
	gap := width - lw - rw
	if gap < 1 {
		gap = 1
	}
	return left + strings.Repeat(" ", gap) + right
}

// pluralS is the empty suffix for one and "s" for everything else, so labels
// read "1 session" and "6 sessions".
func pluralS(n int) string {
	if n == 1 {
		return ""
	}
	return "s"
}

// centerLine horizontally centers styled terminal text without counting ANSI
// escape sequences as visible cells.
func centerLine(text string, width int) string {
	padding := (width - lipgloss.Width(text)) / 2
	if padding <= 0 {
		return text
	}
	return strings.Repeat(" ", padding) + text
}
