package tui

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/AlvinPlayz23/myagent/internal/agent"
	"github.com/AlvinPlayz23/myagent/internal/session"
)

func TestZZPreviewSessionPicker(t *testing.T) {
	q := newMsgQueue()
	r := newRunner(agent.Config{}, q, nil)
	m := newModel(context.Background(), r, q, newTheme(), newMDRenderer(), "model", "C:/Users/bijim/myagent")
	m.width, m.height = 96, 30
	now := time.Now()
	items := []session.Info{
		{ID: "s1", Title: "", Preview: "refactor the session picker so the current row is just a row", Modified: now.Add(-2 * time.Minute), MessageCount: 42, Cwd: "C:/Users/bijim/myagent"},
		{ID: "s2", Title: "Add cwd scoping to /resume", Modified: now.Add(-3 * time.Hour), MessageCount: 12, Cwd: "C:/Users/bijim/myagent"},
		{ID: "s3", Title: "Fix the flaky resume test", Modified: now.Add(-30 * time.Hour), MessageCount: 4, Cwd: "C:/Users/bijim/myagent"},
		{ID: "s4", Title: "", Preview: "", Modified: now.AddDate(0, 0, -40), Cwd: "C:/Users/bijim/myagent"},
		{ID: "s5", Title: "Old project thing", Modified: now.AddDate(-1, 0, -3), MessageCount: 300, Cwd: "C:/Users/bijim/other"},
	}
	m.sessions.openScoped(items, "s1", true)
	m.sessions.sel = 1
	for _, w := range []int{96, 60, 34} {
		m.width = w
		fmt.Printf("\n--- width %d ---\n%s\n", w, m.renderSessionPicker())
	}
	m.sessions.openScoped(items[:4], "s2", false)
	m.sessions.sel = 0
	m.width = 96
	fmt.Printf("\n--- scoped, sel 0 ---\n%s\n", m.renderSessionPicker())
	m.width = 96
	m.sessions.openScoped(items[:2], "not-here", false)
	fmt.Printf("\n--- no current ---\n%s\n", m.renderSessionPicker())
}
