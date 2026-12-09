package tui

import (
	"os/exec"
	"runtime"

	"github.com/charmbracelet/x/ansi"
	"github.com/clipperhouse/displaywidth"

	"github.com/AlvinPlayz23/myagent/internal/tui/urldetect"
)

// urlAtDisplayColumn returns the URL covering the given display column on a
// (possibly ANSI-styled) line, or "" if none.
func urlAtDisplayColumn(line string, col int) string {
	if col < 0 {
		return ""
	}

	plain := ansi.Strip(line)
	for _, loc := range urldetect.Pattern().FindAllStringIndex(plain, -1) {
		raw := plain[loc[0]:loc[1]]
		url, lead := urldetect.Trim(raw)
		if url == "" {
			continue
		}
		startCol := displaywidth.String(plain[:loc[0]+lead])
		endCol := startCol + displaywidth.String(url)
		if col >= startCol && col < endCol {
			return url
		}
	}
	return ""
}

// openURLCmd opens a URL in the default browser; a var so tests can stub it.
var openURLCmd = func(url string) *exec.Cmd {
	switch runtime.GOOS {
	case "darwin":
		return exec.Command("open", url)
	case "windows":
		return exec.Command("rundll32", "url.dll,FileProtocolHandler", url)
	default:
		return exec.Command("xdg-open", url)
	}
}

func openURL(url string) error {
	cmd := openURLCmd(url)
	if cmd == nil {
		return nil
	}
	return cmd.Start()
}

// ctrlClickURL handles a Ctrl+click on the transcript: if the clicked cell
// lies on a bare URL inside an assistant block, the URL is opened in the
// default browser. Assistant-only by design — user, tool, and notice blocks
// never open. It reports whether the click was consumed.
func (m *model) ctrlClickURL(point textPoint) bool {
	return m.ctrlClickURLAt(point, m.width)
}

// ctrlClickURLAt is the width-aware form used by the kit shell, whose
// transcript content width excludes the scrollbar column.
func (m *model) ctrlClickURLAt(point textPoint, width int) bool {
	b, line, ok := m.transcript.blockLineAt(point.row, width)
	if !ok || b.kind != blockAssistant {
		return false
	}
	url := urlAtDisplayColumn(line, point.col)
	if url == "" {
		return false
	}
	if err := openURL(url); err != nil {
		m.statusMsg = "Could not open URL: " + err.Error()
	} else {
		m.statusMsg = "Opened " + url
	}
	return true
}
