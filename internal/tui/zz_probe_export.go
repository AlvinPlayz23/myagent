package tui

import (
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/AlvinPlayz23/myagent/internal/types"
)

// Temporary visual probe helpers (not part of the product API).

type Probe struct{ M *model }

func NewProbe() *Probe {
	m := newModel(nil, nil, nil, newTheme(), newMDRenderer(), "claude-sonnet-4-5", `C:\src\myagent`)
	m.cwd = `C:\src\myagent`
	return &Probe{M: m}
}

func (p *Probe) Resize(w, h int) {
	p.M.Update(tea.WindowSizeMsg{Width: w, Height: h})
}

func (p *Probe) Render() string {
	if p.M.kit != nil {
		p.M.kit.Sync()
	}
	return p.M.View().Content
}

func (p *Probe) Key(ev tea.KeyPressMsg) {
	p.M.Update(ev)
}

func (p *Probe) User(text string) {
	p.M.transcript.addUser(text)
}

func (p *Probe) Assistant(text string) {
	p.M.transcript.beginAssistant()
	p.M.transcript.appendAssistantDelta(text)
	p.M.transcript.endAssistant()
}

func (p *Probe) Thinking(text string) {
	p.M.transcript.beginThinking()
	p.M.transcript.appendThinkingDelta(text)
}

func (p *Probe) EndThinking() { p.M.transcript.endThinking() }

func (p *Probe) ToolStart(id, name string, args map[string]any) {
	p.M.transcript.startTool(id, name, args)
}

func (p *Probe) ToolEnd(id, name string, args map[string]any, output string, isErr bool, dur time.Duration) {
	p.M.transcript.startTool(id, name, args)
	b := p.M.transcript.findTool(id)
	b.toolTimed = true
	b.toolStart = time.Now().Add(-dur)
	p.M.transcript.endTool(id, types.TextResult(output, nil), isErr)
	if b.toolDur == 0 {
		b.toolDur = dur
	}
}

func (p *Probe) Working(on bool) {
	p.M.working = on
	if on {
		p.M.startedAt = time.Now().Add(-3200 * time.Millisecond)
	}
}

func (p *Probe) Status(s string) { p.M.statusMsg = s }

func (p *Probe) Done(dur time.Duration) {
	p.M.lastElapsed = dur
	p.M.lastDoneAt = time.Now()
}

func (p *Probe) Type(s string) {
	for _, r := range s {
		p.M.Update(tea.KeyPressMsg(tea.Key{Code: r, Text: string(r)}))
	}
}

func (p *Probe) Commands() []commandItem {
	return commandItems
}

func (p *Probe) Title(t string) { p.M.sessionTitle = t }

func (p *Probe) Notify(s string) { p.M.statusMsg = s }

func (p *Probe) Error(s string)       { p.M.transcript.addErrorText(s) }
func (p *Probe) Notice(s string)      { p.M.transcript.addNotice(s) }
func (p *Probe) RetryNotice(h, d string) { p.M.transcript.addRetryNotice(h, d) }

func (p *Probe) Expand() { p.M.transcript.toggleExpand() }

func (p *Probe) Queue(text string) {
	p.M.queuedFollowUps = append(p.M.queuedFollowUps, queuedMessage{display: text})
}

func (p *Probe) Run(s string) {
	_, _ = p.M.runCommand(s)
	p.M.updateLayout()
}

func (p *Probe) Effort() {
	p.M.effort.open("")
	p.M.updateLayout()
}
