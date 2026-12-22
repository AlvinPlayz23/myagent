package tui

import (
	"fmt"
	"regexp"
	"strings"
	"time"
)

// toolRenderer is the per-tool presentation contract for transcript tool
// blocks. header returns the kimi header contract {verb, name, target}; chip
// returns the dim result summary shown after the argument ("120 lines",
// "+12 -3", "3 results"); body returns the outcome preview rows. Renderers
// return opaque, already-styled strings so transcript's (width, expand) block
// cache stays valid without any changes to its invalidation rules.
type toolRenderer struct {
	icon     string // kept for compatibility; state glyphs live in renderTool
	keepTail bool   // paths truncate from the head, commands from the tail
	header   func(*block) (verb, name, target string)
	chip     func(*transcript, *block) string
	body     func(*transcript, *block, int) string
}

var genericTool = toolRenderer{
	icon:     toolDotGlyph,
	header:   toolHeaderParts,
	chip:     genericToolChip,
	body:     genericToolBody,
}

var readTool = toolRenderer{
	icon:     toolDotGlyph,
	keepTail: true,
	header:   toolHeaderParts,
	chip:     readToolChip,
	// File contents are long; a short head preview keeps reads scannable.
	body: func(t *transcript, b *block, width int) string {
		return previewToolBody(t, b, width, RESULT_PREVIEW_LINES, false)
	},
}

var writeTool = toolRenderer{
	icon:     toolDotGlyph,
	keepTail: true,
	header:   toolHeaderParts,
	chip:     writeToolChip,
	body:     genericToolBody,
}

var editTool = toolRenderer{
	icon:     toolDotGlyph,
	keepTail: true,
	header:   toolHeaderParts,
	chip:     editToolChip,
	body:     genericToolBody,
}

var bashTool = toolRenderer{
	icon:   toolDotGlyph,
	header: toolHeaderParts,
	chip:   bashToolChip,
	body:   bashToolBody,
}

var webSearchTool = toolRenderer{
	icon:   toolDotGlyph,
	header: toolHeaderParts,
	chip:   webSearchToolChip,
	body:   webSearchBody,
}

var subagentTool = toolRenderer{
	icon:   toolDotGlyph,
	header: toolHeaderParts,
	chip:   subagentToolChip,
	body:   subagentBody,
}

// toolRendererFor resolves the view for a tool name. Plugin and future tools
// get the generic renderer without needing a registry entry.
func toolRendererFor(name string) toolRenderer {
	switch name {
	case "read":
		return readTool
	case "write":
		return writeTool
	case "edit":
		return editTool
	case "bash":
		return bashTool
	case "websearch":
		return webSearchTool
	case "subagent":
		return subagentTool
	default:
		return genericTool
	}
}

// toolGlyph is the canonical success glyph of a tool, shared by standalone
// headers and grouped subrows.
func toolGlyph(name string) string { return toolRendererFor(name).icon }

// renderToolGroup renders a contiguous run of tool calls as one summary row in
// the kimi grammar: "● Read 3 files, ran 2 commands · 1.4s". Balanced density
// adds one indented subrow per tool kind; expanded groups list every member row
// with its own detail. A live tail row shows what is running now plus elapsed
// time. The marker carries the group outcome: green on success, red on any
// error, and the spinner while running.
func (t *transcript) renderToolGroup(group *toolGroup, width int) string {
	sum := t.summarizeGroup(group)
	expanded := t.expandedGroups[t.blocks[group.start]]
	failed := false
	for i := group.start; i <= group.end && i < len(t.blocks); i++ {
		if t.blocks[i].toolErr {
			failed = true
			break
		}
	}

	var sb strings.Builder
	marker := t.th.toolSuccess.Render(STATUS_BULLET)
	switch {
	case sum.running:
		marker = t.th.muted.Render(t.animationGlyph() + " ")
	case failed:
		marker = t.th.toolError.Render(FAILURE_MARK)
	}
	wrapped := strings.Split(wrapPlain(sum.title, max(1, width-toolContentIndent-2)), "\n")
	sb.WriteString(marker)
	sb.WriteString(t.th.textPrimary.Render(wrapped[0]))
	for i := 1; i < len(wrapped); i++ {
		sb.WriteByte('\n')
		sb.WriteString(t.th.textPrimary.Render(MESSAGE_INDENT + wrapped[i]))
	}

	// One quiet indent column under the bullet; no tree connectors.
	rowWidth := max(1, width-toolContentIndent-2)
	if expanded {
		for i := group.start; i <= group.end; i++ {
			sb.WriteByte('\n')
			sb.WriteString(t.th.muted.Render(MESSAGE_INDENT + truncateFlex(t.memberRowLabel(t.blocks[i]), rowWidth, true)))
		}
		sb.WriteByte('\n')
		sb.WriteString(t.th.muted.Render(MESSAGE_INDENT + "Show less"))
		return sb.String()
	}

	// Kind subrows only earn their row when the group mixes kinds; a
	// single-kind group is already fully described by its title. A pending
	// kind is left to the live tail, which carries its elapsed time.
	if t.density == toolDensityBalanced {
		var rows []*groupBucket
		for _, bucket := range sum.buckets {
			if sum.live != nil && bucket.pending {
				continue
			}
			rows = append(rows, bucket)
		}
		if len(rows) > 1 {
			for _, bucket := range rows {
				sb.WriteByte('\n')
				sb.WriteString(t.th.muted.Render(MESSAGE_INDENT + truncateFlex(bucketLabel(bucket), rowWidth, true)))
			}
		}
	}

	// Live tail row: what is running now plus elapsed time.
	if sum.live != nil {
		tail := t.memberRowLabel(sum.live)
		if sum.live.toolTimed && !sum.live.toolStart.IsZero() {
			tail += " · " + formatToolDuration(toolElapsed(sum.live))
		}
		sb.WriteByte('\n')
		sb.WriteString(t.th.muted.Render(MESSAGE_INDENT + truncateFlex(tail, rowWidth, false)))
	}
	return sb.String()
}

// toolElapsed reports a pending tool's run time, or its recorded duration.
func toolElapsed(b *block) time.Duration {
	if b.toolDone {
		return b.toolDur
	}
	if b.toolTimed && !b.toolStart.IsZero() {
		return time.Since(b.toolStart)
	}
	return 0
}

// memberRowLabel is the present-tense row for one member in an expanded group
// or live tail: "reading kit.go · 3s".
func (t *transcript) memberRowLabel(b *block) string {
	kind := toolKindFor(b.toolName)
	subject := t.toolSubject(b)
	label := kind.present
	if subject != "" {
		label += " " + subject
	} else if kind.nounSing != "" {
		label += " " + pluralize(1, kind.nounSing, kind.nounPlural)
	}
	if b.toolDone && b.toolTimed && b.toolDur > 0 {
		label += " · " + formatToolDuration(b.toolDur)
	}
	return truncateFlex(label, 80, false)
}

// groupSubrowLabel summarizes one tool kind in a group: present-tense verb plus
// the subject or a count.
func groupSubrowLabel(b *block, count int) string {
	kind := toolKindFor(b.toolName)
	bucket := &groupBucket{kind: kind, count: count, paths: map[string]struct{}{}}
	if subject := toolSubjectOf(b); subject != "" {
		bucket.paths[subject] = struct{}{}
	}
	if count > 1 {
		bucket.paths = map[string]struct{}{}
	}
	return bucketLabel(bucket)
}

func toolSubjectOf(b *block) string {
	_, _, target := toolHeaderParts(b)
	return target
}

// --- result chips ---

func nonEmptyLineCount(s string) int {
	if s == "" {
		return 0
	}
	n := 0
	for _, line := range strings.Split(strings.TrimRight(s, "\n"), "\n") {
		if strings.TrimSpace(line) != "" {
			n++
		}
	}
	return n
}

func withDuration(chip string, b *block) string {
	if !b.toolDone || !b.toolTimed || b.toolDur <= 0 {
		return chip
	}
	dur := formatToolDuration(b.toolDur)
	if chip == "" {
		return dur
	}
	return chip + " · " + dur
}

func genericToolChip(t *transcript, b *block) string {
	if b.toolErr {
		return "error"
	}
	if !b.toolDone {
		return ""
	}
	body := strings.TrimRight(b.toolOutput, "\n")
	chip := ""
	if body != "" {
		chip = formatByteCount(len(body))
	}
	return withDuration(chip, b)
}

func readToolChip(t *transcript, b *block) string {
	if b.toolErr {
		return "error"
	}
	if !b.toolDone {
		return ""
	}
	chip := ""
	if n := nonEmptyLineCount(b.toolOutput); n > 0 {
		chip = pluralize(n, "line", "lines")
	}
	return withDuration(chip, b)
}

func writeToolChip(t *transcript, b *block) string {
	if b.toolErr {
		return "error"
	}
	if !b.toolDone {
		return ""
	}
	content := toolArg(b.toolArgs, "content")
	normalized := strings.TrimSuffix(content, "\n")
	lines := 0
	if normalized != "" {
		lines = strings.Count(normalized, "\n") + 1
	}
	return withDuration(pluralize(lines, "line", "lines"), b)
}

func editToolChip(t *transcript, b *block) string {
	if b.toolErr {
		return "error"
	}
	if !b.toolDone {
		return ""
	}
	chip := ""
	if len(b.toolDiff) > 0 {
		added, removed := diffCounts(b.toolDiff)
		var parts []string
		if added > 0 {
			parts = append(parts, fmt.Sprintf("+%d", added))
		}
		if removed > 0 {
			parts = append(parts, fmt.Sprintf("-%d", removed))
		}
		chip = strings.Join(parts, " ")
	}
	return withDuration(chip, b)
}

func bashToolChip(t *transcript, b *block) string {
	if b.toolErr {
		return "error"
	}
	if !b.toolDone {
		return ""
	}
	lines := nonEmptyLineCount(b.toolOutput)
	chip := ""
	if hidden := lines - OUTCOME_MAX_LINES; hidden > 0 {
		chip = pluralize(hidden, "more line", "more lines")
	}
	return withDuration(chip, b)
}

func webSearchToolChip(t *transcript, b *block) string {
	if b.toolErr {
		return "error"
	}
	if !b.toolDone {
		return ""
	}
	hits := len(webSearchHits(b.toolOutput))
	chip := "no results"
	if hits > 0 {
		chip = pluralize(hits, "result", "results")
	}
	return withDuration(chip, b)
}

func subagentToolChip(t *transcript, b *block) string {
	if b.toolErr {
		return "error"
	}
	if !b.toolDone {
		return ""
	}
	chip := ""
	if b.toolModel != "" {
		chip = truncateDots(b.toolModel, 32)
	}
	return withDuration(chip, b)
}

// genericToolBody keeps the shared contract: a proposal diff after a
// successful edit/write, otherwise a head preview of the tool output.
func genericToolBody(t *transcript, b *block, width int) string {
	if len(b.toolDiff) > 0 && b.toolDone && !b.toolErr {
		return "\n" + t.renderDiff(b.toolDiff, width-toolContentIndent)
	}
	return previewToolBody(t, b, width, RESULT_PREVIEW_LINES, false)
}

// previewToolBody renders a width-wrapped outcome preview capped at limit
// rows. Shell results are tailed (the useful line is usually last); other
// tools show the head. A click or ctrl+o reveals the full output.
func previewToolBody(t *transcript, b *block, width, limit int, tail bool) string {
	body := strings.TrimRight(b.toolOutput, "\n")
	if body == "" {
		return ""
	}
	body = wrapPlain(body, max(1, width-toolContentIndent))
	lines := strings.Split(body, "\n")
	open := t.expanded || b.toolOpen

	var shown []string
	hint := ""
	switch {
	case !open && len(lines) > limit:
		hidden := len(lines) - limit
		noun := "lines"
		if hidden == 1 {
			noun = "line"
		}
		if tail {
			shown = lines[len(lines)-limit:]
			hint = fmt.Sprintf("… (%d earlier %s, ctrl+o to expand)", hidden, noun)
		} else {
			shown = lines[:limit]
			hint = fmt.Sprintf("… (%d more %s, ctrl+o to expand)", hidden, noun)
		}
	case open && len(lines) > limit:
		shown = lines
		if t.expanded {
			hint = "(ctrl+o to collapse)"
		} else {
			hint = "(click to collapse)"
		}
	default:
		shown = lines
	}

	var sb strings.Builder
	sb.WriteByte('\n')
	sb.WriteString(t.th.muted.Render(indentLines(strings.Join(shown, "\n"), toolContentIndent)))
	if hint != "" {
		sb.WriteByte('\n')
		sb.WriteString(t.th.muted.Render(indentLines(wrapPlain(hint, max(1, width-toolContentIndent)), toolContentIndent)))
	}
	return sb.String()
}

// bashToolBody drops the echoed command line from shell output, then shows the
// tail so the final status or error is visible without expanding.
func bashToolBody(t *transcript, b *block, width int) string {
	view := *b
	cmd := strings.TrimSpace(toolArg(b.toolArgs, "command"))
	if cmd == "" {
		cmd = strings.TrimSpace(toolArg(b.toolArgs, "cmd"))
	}
	if cmd != "" {
		lines := strings.SplitN(strings.TrimLeft(view.toolOutput, "\n"), "\n", 2)
		if len(lines) == 2 {
			first := strings.TrimSpace(lines[0])
			if first == cmd || first == "$ "+cmd {
				view.toolOutput = strings.TrimLeft(lines[1], "\n")
			}
		}
	}
	return previewToolBody(t, &view, width, RESULT_PREVIEW_LINES, true)
}

func diffCounts(lines []diffLine) (added, removed int) {
	for _, line := range lines {
		switch line.prefix {
		case '+':
			added++
		case '-':
			removed++
		}
	}
	return added, removed
}

// webSearchHit is one compact result row parsed from the tool's markdown
// output ("## [title](url)" plus the first excerpt line).
type webSearchHit struct {
	title   string
	url     string
	excerpt string
}

var webSearchHeading = regexp.MustCompile(`^## \[([^\]]*)\]\(([^)]+)\)\s*$`)

func webSearchHits(output string) []webSearchHit {
	lines := strings.Split(output, "\n")
	var hits []webSearchHit
	for i, line := range lines {
		match := webSearchHeading.FindStringSubmatch(strings.TrimSpace(line))
		if match == nil {
			continue
		}
		hit := webSearchHit{title: match[1], url: match[2]}
		for _, next := range lines[i+1:] {
			trimmed := strings.TrimSpace(next)
			if trimmed == "" || strings.HasPrefix(trimmed, "Published:") || strings.HasPrefix(trimmed, "## ") {
				continue
			}
			hit.excerpt = trimmed
			break
		}
		hits = append(hits, hit)
	}
	return hits
}

// webSearchBody renders hits as clickable title/URL rows instead of the raw
// markdown blob. Expanding reveals every hit; the first excerpt line is kept
// as a one-line hint under each URL.
func webSearchBody(t *transcript, b *block, width int) string {
	hits := webSearchHits(b.toolOutput)
	if len(hits) == 0 {
		return genericToolBody(t, b, width)
	}
	const previewHits = 4
	shown := hits
	hint := ""
	open := t.expanded || b.toolOpen
	if !open && len(hits) > previewHits {
		shown = hits[:previewHits]
		hint = fmt.Sprintf("… (%d more results, ctrl+o to expand)", len(hits)-previewHits)
	} else if open && len(hits) > previewHits {
		hint = "(ctrl+o to collapse)"
	}

	avail := max(1, width-toolContentIndent)
	var body strings.Builder
	for i, hit := range shown {
		if i > 0 {
			body.WriteByte('\n')
		}
		body.WriteString("› " + truncateDots(hit.title, avail))
		body.WriteByte('\n')
		body.WriteString(wrapPlain(hit.url, avail))
		if hit.excerpt != "" {
			body.WriteByte('\n')
			body.WriteString(wrapPlain(truncateDots(hit.excerpt, avail), avail))
		}
	}
	if hint != "" {
		body.WriteByte('\n')
		body.WriteString(wrapPlain(hint, avail))
	}
	return makeURLsClickable("\n" + t.th.muted.Render(indentLines(body.String(), toolContentIndent)))
}

// subagentBody unwraps the model-facing task_result envelope so the transcript
// shows the agent's answer rather than its transport framing.
func subagentBody(t *transcript, b *block, width int) string {
	const openTag, closeTag = "<task_result>", "</task_result>"
	if start := strings.Index(b.toolOutput, openTag); start >= 0 {
		rest := b.toolOutput[start+len(openTag):]
		if end := strings.Index(rest, closeTag); end >= 0 {
			if inner := strings.TrimSpace(rest[:end]); inner != "" {
				view := *b
				view.toolOutput = inner
				b = &view
			}
		}
	}
	return previewToolBody(t, b, width, RESULT_PREVIEW_LINES, false)
}
