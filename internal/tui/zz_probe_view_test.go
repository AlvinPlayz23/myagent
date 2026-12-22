package tui

import (
	"fmt"
	"testing"
)

func TestZZProbeFullView(t *testing.T) {
	m := newPanelModel()
	m.width, m.height = 100, 28
	m.ready = true
	tr := m.transcript
	tr.setAnimations(false)
	fmt.Println("===== HOME (empty) =====")
	fmt.Println(m.View().Content)
	fmt.Println("===== SESSION =====")
	tr.addUser("hi")
	tr.beginAssistant()
	tr.appendAssistantDelta("Hello! I'm your coding agent. I can read files, run commands and edit code.")
	tr.endAssistant()
	fmt.Print(m.View().Content)
}
