package subagent

import (
	"testing"

	"github.com/AlvinPlayz23/myagent/internal/types"
)

func mustLive(t *testing.T, tool *Tool, id, prompt string) *liveRun {
	t.Helper()
	r := newLiveRun(id, prompt, "p/m", "high")
	tool.registerLive(r)
	return r
}

func TestLiveRegistryLifecycle(t *testing.T) {
	tool := New()
	mustLive(t, tool, "task-a", "first prompt")
	mustLive(t, tool, "task-b", "second prompt")

	runs := tool.LiveRuns()
	if len(runs) != 2 || runs[0].TaskID != "task-a" || runs[1].TaskID != "task-b" {
		t.Fatalf("runs = %+v", runs)
	}
	if runs[0].Prompt != "first prompt" || runs[0].Model != "p/m" || runs[0].Effort != "high" {
		t.Fatalf("summary = %+v", runs[0])
	}
	if _, ok := tool.LiveSnapshot("missing"); ok {
		t.Fatal("snapshot for missing id succeeded")
	}
	if tool.AbortRun("missing") {
		t.Fatal("abort for missing id succeeded")
	}
	// Aborting one run must not touch the other.
	if !tool.AbortRun("task-a") {
		t.Fatal("abort task-a failed")
	}
	snap, _ := tool.LiveSnapshot("task-a")
	if !snap.Aborting {
		t.Fatal("task-a not marked aborting")
	}
	snapB, _ := tool.LiveSnapshot("task-b")
	if snapB.Aborting {
		t.Fatal("task-b aborted by task-a's abort")
	}
	// Prune removes only its own run.
	tool.pruneLive("task-a")
	if got := tool.LiveRuns(); len(got) != 1 || got[0].TaskID != "task-b" {
		t.Fatalf("after prune = %+v", got)
	}
}

func TestLiveRecordPublicTrajectory(t *testing.T) {
	r := newLiveRun("t1", "do the thing", "p/m", "")

	r.record(types.AgentEvent{Type: types.EventTurnStart})
	r.record(types.AgentEvent{Type: types.EventToolExecutionStart, ToolName: "read", ToolCallID: "c1", Args: map[string]any{"path": "main.go"}})
	if got := r.snapshot().CurrentTool; got == "" {
		t.Fatal("CurrentTool empty while tool executing")
	}
	r.record(types.AgentEvent{Type: types.EventToolExecutionEnd, ToolName: "read", ToolCallID: "c1", Result: types.TextResult("file contents", nil)})
	r.record(types.AgentEvent{Type: types.EventMessageEnd, Message: &types.Message{
		Role:    types.RoleAssistant,
		Content: []types.ContentBlock{types.TextBlock("all done")},
	}})

	snap := r.snapshot()
	if snap.Turns != 1 || snap.ToolCalls != 1 || snap.ToolUsage["read"] != 1 {
		t.Fatalf("counts = turns %d tools %d usage %v", snap.Turns, snap.ToolCalls, snap.ToolUsage)
	}
	if snap.FinalText != "all done" || snap.CurrentTool != "" {
		t.Fatalf("final=%q current=%q", snap.FinalText, snap.CurrentTool)
	}
	if len(snap.Trajectory) == 0 {
		t.Fatal("empty trajectory")
	}
	for _, pm := range snap.Trajectory {
		if pm.Role == "thinking" {
			t.Fatalf("thinking leaked into public trajectory: %+v", pm)
		}
	}
	r.finish(StatusCompleted, "")
	if snap2 := r.snapshot(); snap2.Status != StatusCompleted {
		t.Fatalf("status = %q", snap2.Status)
	}
	// Events after finish are ignored.
	r.record(types.AgentEvent{Type: types.EventTurnStart})
	if r.snapshot().Turns != 1 {
		t.Fatal("record after finish mutated state")
	}
}

func TestLiveAbortSetsCancel(t *testing.T) {
	r := newLiveRun("t1", "x", "m", "")
	cancelled := make(chan struct{}, 1)
	r.setCancel(func() { cancelled <- struct{}{} })
	if !r.abort() {
		t.Fatal("first abort = false")
	}
	select {
	case <-cancelled:
	default:
		t.Fatal("cancel func was not invoked")
	}
	// Idempotent: a second abort still reports true without panicking.
	if !r.abort() {
		t.Fatal("second abort = false (want idempotent true)")
	}
	// Abort before cancel is installed fires on install.
	r2 := newLiveRun("t2", "x", "m", "")
	r2.abort()
	fired := false
	r2.setCancel(func() { fired = true })
	if !fired {
		t.Fatal("pending abort did not fire when cancel installed")
	}
}
