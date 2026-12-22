package app

import (
	"fmt"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/AlvinPlayz23/myagent/internal/ui/kit"
)

func TestZZDebugWheel(t *testing.T) {
	host := &fakeHost{blocks: manyBlocks(10), composerH: 2}
	s := newTestShell(host)
	s.Render(80, 24)
	start := s.scroll.ScrollTop()
	fmt.Printf("start=%d items=%d contentH=%d viewport=%d\n", start, len(s.scroll.Items), s.scroll.ContentHeight(), s.scroll.ViewportHeight())
	ev := tea.MouseWheelMsg{X: 4, Y: 2, Button: tea.MouseWheelUp}
	fmt.Printf("root.HandleMouse=%v\n", s.root.HandleMouse(ev, kit.Rect{}))
	fmt.Printf("after root HandleMouse scrollTop=%d\n", s.scroll.ScrollTop())
	fmt.Printf("s.Mouse=%v\n", s.Mouse(ev))
	fmt.Printf("after s.Mouse scrollTop=%d\n", s.scroll.ScrollTop())
}
