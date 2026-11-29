package tui

import (
	"errors"
	"strings"
	"testing"

	"github.com/AlvinPlayz23/myagent/internal/types"
)

func TestStartRunEnsuresSessionBeforeEchoingPrompt(t *testing.T) {
	m := newPanelModel()
	calls := 0
	m.ensureSession = func() error {
		calls++
		return errors.New("disk unavailable")
	}
	before := len(m.transcript.blocks)
	m.startRun("hello", types.Message{Role: types.RoleUser})
	if calls != 1 {
		t.Fatalf("ensureSession called %d times, want 1", calls)
	}
	if len(m.transcript.blocks) != before {
		t.Fatal("prompt was echoed before the session was created")
	}
	if !strings.Contains(m.statusMsg, "disk unavailable") || m.working {
		t.Fatalf("status=%q working=%v after failed session creation", m.statusMsg, m.working)
	}
}

func TestNewCommandMarksSessionPendingWithoutFile(t *testing.T) {
	m := newPanelModel()
	m.newSession = func() error {
		m.sessionPending = true
		return nil
	}
	m.transcript.addUser("old prompt")
	m.runCommand("/new")
	if !m.sessionPending {
		t.Fatal("/new did not leave a pending session")
	}
	if len(m.transcript.blocks) != 0 {
		t.Fatalf("/new kept %d transcript blocks", len(m.transcript.blocks))
	}
}

func TestSessionPendingStartsFalseForResumedModel(t *testing.T) {
	m := newPanelModel()
	if m.sessionPending {
		t.Fatal("a model with an existing session should not be pending")
	}
}
