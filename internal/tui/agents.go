package tui

import (
	"encoding/json"
	"fmt"
	"strings"

	"github.com/AlvinPlayz23/myagent/internal/subagent"
	"github.com/AlvinPlayz23/myagent/internal/types"
)

// --- agent strip / picker / detail view -------------------------------------
//
// Three layers over the live subagent registry (see internal/subagent/live.go):
//
//  1. Dock strip: one passive row per running agent in the same above-composer
//     stack as image attachments and queued follow-ups (renderAgentsStrip in
//     legacy; KitDock rows in kit mode). Never takes keyboard focus.
//  2. Picker list (`/agents`): replaces the strip in the same panel slot with
//     a navigable list. ↑/↓ move, Enter views, x aborts, Esc collapses back
//     to the strip. In kit mode it projects to a KitPickerList dialog.
//  3. Detail view: Enter (or clicking a strip row / picker row) swaps the
//     main transcript area for that child's public transcript, rendered with
//     the same transcript machinery. Esc returns; x aborts; ctrl+o expands.
//
// The main transcript is never touched while viewing a child.

// agentViewMode distinguishes the three layers the user can be in.
type agentViewMode int

const (
	agentModeStrip  agentViewMode = iota // passive dock rows only
	agentModePicker                      // expanded navigable list above composer
	agentModeDetail                      // full public transcript of one child
)

// agentsState is the model-side state for the agent strip/picker/view.
type agentsState struct {
	mode agentViewMode
	sel  int // selected index into the sorted live runs (picker + strip focus)

	// Detail view: which child is open, and its private transcript.
	viewID    string
	viewTr    *transcript
	viewRev   int64 // last RunInfo.Rev synced into viewTr
	viewEpoch int   // bumped when entering/leaving detail so kit rev tracking stays sane
}

// subagentTool returns the registered subagent tool, or nil when the active
// registry has none (disabled via /tools, print mode, tests). Resolved lazily
// on every call because the registry is swapped by profiles/tool toggles.
func (m *model) subagentTool() *subagent.Tool {
	// Prefer the runner's live registry (profile swaps, /tools toggles);
	// fall back to baseRegistry when there's no runner (tests, startup).
	if m.baseRegistry != nil {
		if st, _ := m.baseRegistry.Get(subagent.ToolName).(*subagent.Tool); st != nil {
			if m.runner == nil || m.runner.config().Registry == nil {
				return st
			}
		}
	}
	if m.runner == nil {
		return nil
	}
	reg := m.runner.config().Registry
	if reg == nil {
		reg = m.baseRegistry
	}
	if reg == nil {
		return nil
	}
	st, _ := reg.Get(subagent.ToolName).(*subagent.Tool)
	return st
}

// liveRuns returns the current registry snapshot, oldest first.
func (m *model) liveRuns() []subagent.RunInfo {
	st := m.subagentTool()
	if st == nil {
		return nil
	}
	return st.LiveRuns()
}

// clampSel keeps the selection in range after runs appear/prune.
func (a *agentsState) clampSel(n int) {
	if n == 0 {
		a.sel = 0
		return
	}
	if a.sel >= n {
		a.sel = n - 1
	}
	if a.sel < 0 {
		a.sel = 0
	}
}

func (a *agentsState) move(delta, n int) {
	if n == 0 {
		return
	}
	a.sel = ((a.sel+delta)%n + n) % n
}

func runGlyph(info subagent.RunInfo) string {
	switch {
	case info.Status != "":
		switch info.Status {
		case subagent.StatusCompleted:
			return toolDotGlyph
		case subagent.StatusCancelled:
			return "■"
		default:
			// Failed/timed-out agents reuse the completed dot; callers paint
			// it red via styledRunGlyph so state reads as colour, not a ✗.
			return toolDotGlyph
		}
	case info.Aborting:
		return "■"
	default:
		return "◐"
	}
}

// styledRunGlyph renders runGlyph coloured by state for the strip/picker:
// success green when completed, the same dot in error red when
// failed/timed-out, otherwise the bare glyph (running spinner / aborting
// square are already unambiguous).
func (m *model) styledRunGlyph(info subagent.RunInfo) string {
	switch info.Status {
	case subagent.StatusCompleted:
		return m.th.toolSuccess.Render(runGlyph(info))
	case "", subagent.StatusCancelled:
		return runGlyph(info)
	default:
		return m.th.toolError.Render(runGlyph(info))
	}
}

// agentsPickerHeight is the expanded list height: title + at most 5 rows.
func (m *model) agentsPickerHeight() int {
	n := len(m.liveRuns())
	if n == 0 {
		return 2
	}
	return 1 + min(5, n)
}

// agentRowText renders the one-line strip/picker text for a run.
func agentRowText(info subagent.RunInfo) string {
	elapsed := formatToolDuration(info.Elapsed)
	tools := info.ToolCalls
	meta := fmt.Sprintf("%s · %d tools", elapsed, tools)
	if info.Aborting {
		meta += " · aborting…"
	} else if info.Status != "" {
		meta += " · " + info.Status
		if info.Error != "" {
			meta += ": " + info.Error
		}
	}
	act := info.Activity
	if act == "" {
		act = info.Prompt
	}
	if act != "" {
		return fmt.Sprintf("%s %s  %s", meta, shortID(info.TaskID), act)
	}
	return fmt.Sprintf("%s %s", meta, shortID(info.TaskID))
}

func shortID(id string) string {
	if len(id) > 12 {
		return id[:12] + "…"
	}
	return id
}

// renderAgentsStrip draws the passive dock rows (legacy renderer). Rows
// mirror renderQueuedFollowUps: a chip label plus dim mono-spaced text.
// Clicking a row (via the recorded stripRowRuns map) opens that child's
// detail view — the strip is passive for keys but not for the mouse.
func (m *model) renderAgentsStrip() string {
	runs := m.liveRuns()
	if len(runs) == 0 || m.agents.mode == agentModeDetail {
		return ""
	}
	width := max(1, m.width)
	lines := make([]string, 0, len(runs))
	rows := m.stripRowRuns[:0]
	for i, info := range runs {
		glyph := m.styledRunGlyph(info)
		if info.Status == "" && !info.Aborting {
			glyph = toolAnimFrames[m.spinnerFrame%len(toolAnimFrames)]
		}
		chip := m.th.chip.Render(shortID(info.TaskID))
		body := agentRowText(info)
		// Budget: chip + glyph + spaces.
		bodyWidth := max(1, width-lipglossWidthPlain(chip)-8)
		if r := []rune(body); len(r) > bodyWidth {
			body = string(r[:bodyWidth-1]) + "…"
		}
		line := " " + chip + " " + glyph + " " + m.th.muted.Render(body)
		lines = append(lines, line)
		rows = append(rows, i)
	}
	if len(runs) > 1 {
		lines = append(lines, " "+m.th.muted.Render("/agents — ↑/↓ · enter view · x abort"))
		rows = append(rows, -1)
	}
	m.stripRowRuns = rows
	return strings.Join(lines, "\n")
}

func lipglossWidthPlain(s string) int {
	// chip text is short ASCII; lipgloss width includes ANSI escapes, so
	// strip them via the same helper the renderer uses elsewhere.
	w := 0
	inEsc := false
	for _, r := range s {
		if r == '\x1b' {
			inEsc = true
			continue
		}
		if inEsc {
			if r == 'm' {
				inEsc = false
			}
			continue
		}
		w++
	}
	return w
}

// agentsStripHeight mirrors queuedFollowUpHeight for layout accounting.
func (m *model) agentsStripHeight() int {
	if m.agents.mode != agentModeStrip {
		return 0
	}
	runs := m.liveRuns()
	if len(runs) == 0 || m.width <= 0 {
		return 0
	}
	return strings.Count(m.renderAgentsStrip(), "\n") + 1
}

// --- picker (expanded list in the panel slot) -------------------------------

func (m *model) openAgentsPicker() {
	runs := m.liveRuns()
	if len(runs) == 0 {
		m.statusMsg = "No subagents running."
		m.updateLayout()
		return
	}
	m.agents.mode = agentModePicker
	m.agents.clampSel(len(runs))
	m.statusMsg = "↑/↓ select agent · enter view · x abort · esc close"
	m.updateLayout()
}

func (m *model) closeAgentsPicker() {
	m.agents.mode = agentModeStrip
	m.statusMsg = ""
	m.updateLayout()
}

// abortSelectedAgent aborts the picker/detail-selected run (or the run at
// index idx when idx >= 0).
func (m *model) abortAgentByIndex(idx int) {
	st := m.subagentTool()
	if st == nil {
		return
	}
	runs := st.LiveRuns()
	if idx < 0 || idx >= len(runs) {
		if m.agents.viewID != "" {
			idx = indexOfRun(runs, m.agents.viewID)
		} else {
			idx = m.agents.sel
		}
	}
	if idx < 0 || idx >= len(runs) {
		return
	}
	info := runs[idx]
	if !st.AbortRun(info.TaskID) {
		m.statusMsg = "Agent already finished."
		return
	}
	m.statusMsg = fmt.Sprintf("Aborting %s…", shortID(info.TaskID))
}

func indexOfRun(runs []subagent.RunInfo, id string) int {
	for i, r := range runs {
		if r.TaskID == id {
			return i
		}
	}
	return -1
}

// renderAgentsPicker draws the expanded list (legacy panel slot). Height
// comes from panelHeight(); rows beyond the budget scroll with the cursor.
func (m *model) renderAgentsPicker() string {
	height := m.panelHeight()
	if height == 0 {
		return ""
	}
	runs := m.liveRuns()
	lines := []string{m.th.cmdPickerSel.MaxWidth(max(1, m.width)).Render(
		fmt.Sprintf("Agents running (%d) — ↑/↓ select, enter view, x abort, esc close", len(runs)))}
	m.inlineRowItems = append(m.inlineRowItems, -1)
	if len(runs) == 0 {
		lines = append(lines, m.th.muted.Render("  No subagents running."))
		return strings.Join(lines, "\n")
	}
	m.agents.clampSel(len(runs))
	count := min(height-1, len(runs))
	if count <= 0 {
		return strings.Join(lines, "\n")
	}
	start := max(0, m.agents.sel-count+1)
	if maxStart := len(runs) - count; start > maxStart {
		start = maxStart
	}
	for i := start; i < start+count; i++ {
		info := runs[i]
		marker, style := "  ", m.th.cmdPickerItem
		if i == m.agents.sel {
			marker, style = "› ", m.th.cmdPickerSel
		} else if m.hoverKind == hoverInline && m.hoverIdx == len(lines) {
			style = m.th.rowHover
		}
		line := fmt.Sprintf("%s%s %s  %s", marker, m.styledRunGlyph(info), m.th.accent.Render(shortID(info.TaskID)), m.th.muted.Render(agentRowText(info)))
		if len(runs) > count && i == start+count-1 {
			line = padBetween(line, fmt.Sprintf("%d/%d", m.agents.sel+1, len(runs)), m.width)
		}
		lines = append(lines, style.MaxWidth(max(1, m.width)).Render(line))
		m.inlineRowItems = append(m.inlineRowItems, i)
	}
	return strings.Join(lines, "\n")
}

// --- detail view ------------------------------------------------------------

// openAgentDetail swaps the viewport to one child's public transcript.
func (m *model) openAgentDetail(id string) {
	st := m.subagentTool()
	if st == nil {
		return
	}
	info, ok := st.LiveSnapshot(id)
	if !ok {
		m.statusMsg = "Agent already finished."
		return
	}
	if m.agents.viewTr == nil {
		m.agents.viewTr = newTranscript(m.th, m.md)
		m.agents.viewTr.showThinking = false
		m.agents.viewTr.expanded = m.transcript.expanded
		m.agents.viewTr.groupTools = m.transcript.groupTools
		m.agents.viewTr.animations = m.transcript.animations
		m.agents.viewTr.userAlign = m.transcript.userAlign
	} else {
		m.agents.viewTr.clear()
	}
	m.agents.mode = agentModeDetail
	m.agents.viewID = id
	m.agents.viewEpoch++
	m.agents.viewRev = -1
	m.syncAgentDetail(info, true)
	m.updateLayout()
	m.refreshViewport()
}

func (m *model) closeAgentDetail() {
	m.agents.mode = agentModeStrip
	m.agents.viewID = ""
	m.agents.viewEpoch++
	m.agents.viewRev = -1
	m.updateLayout()
	m.refreshViewport()
}

// syncAgentDetail re-seeds the detail transcript from a fresh snapshot when
// the run's revision advanced. Full vocabulary: user prompt, assistant text
// (streaming tail), tool calls with results, compaction notes. Public view
// only — PublicMessage carries no thinking by construction.
func (m *model) syncAgentDetail(info subagent.RunInfo, force bool) {
	a := &m.agents
	if a.viewTr == nil || a.viewID != info.TaskID {
		return
	}
	if !force && info.Rev == a.viewRev && a.viewTr.rev > 0 {
		return
	}
	a.viewRev = info.Rev
	t := a.viewTr
	t.clear()
	// Header notice carries identity; the blocks below carry the work.
	header := fmt.Sprintf("◆ %s · %s · %s · turn %d · %d tools",
		shortID(info.TaskID), info.Model, formatToolDuration(info.Elapsed), info.Turns, info.ToolCalls)
	if info.Effort != "" {
		header += " · effort " + info.Effort
	}
	if info.Status != "" {
		header += " · " + info.Status
		if info.Error != "" {
			header += ": " + info.Error
		}
	} else if info.Aborting {
		header += " · aborting…"
	}
	t.addNotice(header)
	// The delegated prompt arrives twice over the wire: once as the bounded
	// RunInfo preview below, and once as the child's first user trajectory
	// entry (the loop emits EventMessageEnd for the initial prompt). Seed
	// the user block from the trajectory copy — full, but already capped
	// by publicMessage — and fall back to the preview only when that entry
	// hasn't landed yet. Comparing the two never matches for long prompts
	// (preview truncates at 120 runes), which is how the prompt used to
	// render twice: truncated preview, then full text.
	promptText := ""
	promptInTrajectory := false
	for _, pm := range info.Trajectory {
		if pm.Role == "user" && pm.Text != "" {
			promptText = pm.Text
			break
		}
	}
	if promptText == "" {
		// No trajectory entry yet: the loop below renders user entries
		// normally (there are none), so nothing is skipped.
		promptText = info.Prompt
	} else {
		// Trajectory has the real prompt: the loop skips its first user
		// entry (consumed here) but keeps any later user messages.
		promptInTrajectory = true
	}
	if promptText != "" {
		t.addUser(promptText)
	}
	for _, pm := range info.Trajectory {
		switch pm.Role {
		case "user":
			if pm.Text == "" {
				continue
			}
			if promptInTrajectory {
				promptInTrajectory = false
				continue
			}
			t.addUser(pm.Text)
		case "assistant":
			if pm.Text != "" {
				t.beginAssistant()
				t.appendAssistantDelta(pm.Text)
				t.endAssistant()
			}
			for _, call := range pm.ToolCalls {
				t.startTool(call.ID, call.Name, decodeArgs(call.Arguments))
				t.blocks[len(t.blocks)-1].toolTimed = false
			}
		case "toolResult":
			args := map[string]any{}
			// Tool output text is the result message body.
			t.endTool(pm.ToolCallID, types.TextResult(pm.Text, nil), pm.IsError)
			_ = args
		case "compaction":
			t.addNotice("∼ " + pm.Note)
		case "note":
			t.addNotice(pm.Note)
		}
	}
	// Unmatched tool results (assistant entry carried the call, result entry
	// follows in a later PublicMessage) are handled above by ordering:
	// trajectory alternates assistant(toolCalls) -> toolResult(...). Tool
	// calls whose result has not arrived stay pending (spinner) — correct.
	if info.Streaming != "" {
		t.beginAssistant()
		t.appendAssistantDelta(info.Streaming)
	}
	if info.Status != "" && info.FinalText != "" {
		// Final answer preview in the header area is covered by the last
		// assistant trajectory entry; nothing extra to append.
	}
	t.invalidate()
}

func decodeArgs(raw json.RawMessage) map[string]any {
	if len(raw) == 0 {
		return map[string]any{}
	}
	var m map[string]any
	if err := json.Unmarshal(raw, &m); err != nil || m == nil {
		return map[string]any{}
	}
	return m
}

// tickAgents refreshes strip/picker/detail from live snapshots. Called from
// the 100ms tick so elapsed times and streaming tails stay live without new
// plumbing through the runner events channel. Returns true when the view
// should repaint.
func (m *model) tickAgents() bool {
	st := m.subagentTool()
	if st == nil {
		return false
	}
	runs := st.LiveRuns()
	if m.agents.mode == agentModeDetail && m.agents.viewID != "" {
		info, ok := st.LiveSnapshot(m.agents.viewID)
		if !ok {
			// Pruned on completion: leave the detail view as-is (frozen
			// snapshot) — Esc returns to the main conversation. The
			// strip has already lost the row.
			return false
		}
		if info.Rev != m.agents.viewRev {
			m.syncAgentDetail(info, false)
			return true
		}
		// Elapsed still ticks.
		return true
	}
	return len(runs) > 0
}

// agentDetailHeader is the legacy-mode banner above a viewed child.
func (m *model) agentDetailHeader() string {
	if m.agents.mode != agentModeDetail || m.agents.viewID == "" {
		return ""
	}
	st := m.subagentTool()
	info := subagent.RunInfo{TaskID: m.agents.viewID}
	if st != nil {
		if snap, ok := st.LiveSnapshot(m.agents.viewID); ok {
			info = snap
		}
	}
	return m.th.cmdPickerSel.MaxWidth(max(1, m.width)).Render(fmt.Sprintf(
		"◆ Viewing %s (%s) — esc back · x abort · ctrl+o expand · pgup/pgdn scroll",
		shortID(info.TaskID), info.Model))
}
