package tui

import (
	"fmt"
	"regexp"
	"strings"
	"time"
)

// toolRenderer is the per-tool presentation contract for transcript tool
// blocks. Each built-in tool supplies its own success glyph, header, metadata
// and result body; unknown/plugin tools fall back to genericTool. The renderer
// returns opaque, already-styled strings so transcript's (width, expand) block
// cache stays valid without any changes to its invalidation rules.
type toolRenderer struct {
	icon   string // success glyph; pending/failed always use │ and ✗
	header func(*block) (name, target string)
	meta   func(*transcript, *block) string
	body   func(*transcript, *block, int) string
}

var genericTool = toolRenderer{
	icon:   "✓",
	header: toolHeaderParts,
	meta:   func(t *transcript, b *block) string { return t.toolMetaLine(b) },
	body:   genericToolBody,
}

var readTool = toolRenderer{
	icon:   "→",
	header: toolHeaderParts,
	meta: func(t *transcript, b *block) string {
		var extra []string
		for _, key := range []string{"offset", "limit"} {
			if v, ok := b.toolArgs[key]; ok && v != nil {
				extra = append(extra, key+"="+fmt.Sprint(v))
			}
		}
		return t.toolMetaWith(b, extra)
	},
	// File contents are long; a short head preview keeps reads scannable.
	body: func(t *transcript, b *block, width int) string {
		return previewToolBody(t, b, width, 4, false)
	},
}

var writeTool = toolRenderer{
	icon:   "←",
	header: toolHeaderParts,
	meta:   diffMeta(true),
	body:   genericToolBody,
}

var editTool = toolRenderer{
	icon:   "←",
	header: toolHeaderParts,
	meta:   diffMeta(false),
	body:   genericToolBody,
}

var bashTool = toolRenderer{
	icon: "$",
	header: func(b *block) (name, target string) {
		cmd := toolArg(b.toolArgs, "command")
		if cmd == "" {
			cmd = toolArg(b.toolArgs, "cmd")
		}
		// Pending and failed rows keep the explicit prompt; on success the
		// glyph itself is the prompt, so the command is not prefixed twice.
		if !b.toolDone || b.toolErr {
			return "$", firstLine(cmd)
		}
		return "", firstLine(cmd)
	},
	meta: func(t *transcript, b *block) string { return t.toolMetaLine(b) },
	body: bashToolBody,
}

var webSearchTool = toolRenderer{
	icon:   "⌕",
	header: toolHeaderParts,
	meta: func(t *transcript, b *block) string {
		return t.toolMetaWith(b, []string{fmt.Sprintf("%d results", len(webSearchHits(b.toolOutput)))})
	},
	body: webSearchBody,
}

var subagentTool = toolRenderer{
	icon:   "◆",
	header: toolHeaderParts,
	meta: func(t *transcript, b *block) string {
		var extra []string
		if agent := toolArg(b.toolArgs, "agent"); agent != "" {
			extra = append(extra, "agent="+agent)
		}
		return t.toolMetaWith(b, extra)
	},
	body: subagentBody,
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

// toolMotionFrames gives each built-in tool its own running animation. The
// first frame is a visual cousin of its static glyph so the icon keeps its
// meaning while it moves. Unknown tools keep the braille cycle.
func toolMotionFrames(name string) []string {
	switch name {
	case "read":
		return []string{"→", "⇢", "⟶", "⇢"}
	case "write", "edit":
		return []string{"←", "⇠", "⟵", "⇠"}
	case "bash":
		return []string{"›", "»", "›", "»"}
	case "websearch":
		return []string{"⌕", "◔", "⌕", "◑"}
	case "subagent":
		return []string{"◆", "◇", "◆", "◇"}
	default:
		return toolAnimFrames
	}
}

// renderToolGroup renders a contiguous run of tool calls as one summary. The
// header carries the spinner while any member is running and lists the tool
// kinds instead of a count; ├/└ rows reuse each tool renderer's wording.
func (t *transcript) renderToolGroup(group *toolGroup, width int) string {
	type entry struct {
		count   int
		first   *block
		pending bool
	}
	counts := map[string]*entry{}
	var order []string
	var total time.Duration
	timed := true
	running := false
	for i := group.start; i <= group.end; i++ {
		b := t.blocks[i]
		item, ok := counts[b.toolName]
		if !ok {
			item = &entry{first: b}
			counts[b.toolName] = item
			order = append(order, b.toolName)
		}
		item.count++
		if !b.toolDone {
			item.pending = true
			running = true
		}
		if b.toolTimed && b.toolDone {
			total += b.toolDur
		} else {
			timed = false
		}
	}

	var sb strings.Builder
	sb.WriteString("   ")
	if running {
		sb.WriteString(t.th.toolPending.Render(t.animationGlyph() + " "))
	}
	names := make([]string, 0, len(order))
	for _, name := range order {
		label := toolGlyph(name) + " " + name
		if counts[name].count > 1 {
			label += fmt.Sprintf(" ×%d", counts[name].count)
		}
		names = append(names, label)
	}
	var meta []string
	if timed && total > 0 {
		meta = append(meta, formatToolDuration(total))
	}
	meta = append(meta, "ctrl+o to expand")
	header := strings.Join(names, " · ") + " · " + strings.Join(meta, " · ")
	wrapped := strings.Split(wrapPlain(header, max(1, width-toolContentIndent-2)), "\n")
	sb.WriteString(t.th.muted.Render(wrapped[0]))
	for i := 1; i < len(wrapped); i++ {
		sb.WriteByte('\n')
		sb.WriteString(t.th.muted.Render(indentLines(wrapped[i], toolContentIndent+2)))
	}

	for i, name := range order {
		leader := "├"
		if i == len(order)-1 {
			leader = "└"
		}
		glyph := toolGlyph(name)
		if counts[name].pending && t.animations {
			glyph = t.animationGlyphFor(name)
		}
		label := glyph + " " + groupSubrowLabel(counts[name].first, counts[name].count)
		sb.WriteByte('\n')
		sb.WriteString(t.th.muted.Render(indentLines(wrapPlain(leader+" "+label, max(1, width-toolContentIndent)), toolContentIndent)))
	}
	return sb.String()
}

// groupSubrowLabel summarizes one tool kind in a group: reads collapse to a
// file count, repeats to a ×N suffix, and a single bash call keeps its prompt
// wording ("ran bash <cmd>").
func groupSubrowLabel(b *block, count int) string {
	if b.toolName == "read" {
		return fmt.Sprintf("read %d files", count)
	}
	name, target := toolRendererFor(b.toolName).header(b)
	if name == "" {
		name = b.toolName
	}
	if b.toolName == "bash" {
		if count > 1 {
			return fmt.Sprintf("ran bash ×%d", count)
		}
		if target != "" {
			return "ran bash " + target
		}
		return "ran bash"
	}
	if count > 1 {
		return fmt.Sprintf("%s ×%d", name, count)
	}
	if target != "" {
		return name + " " + target
	}
	return name
}

// genericToolBody keeps the shared contract: a proposal diff after a
// successful edit/write, otherwise a head preview of the tool output.
func genericToolBody(t *transcript, b *block, width int) string {
	if len(b.toolDiff) > 0 && b.toolDone && !b.toolErr {
		return "\n" + indentLines(t.renderDiff(b.toolDiff, width-toolContentIndent), toolContentIndent)
	}
	return previewToolBody(t, b, width, 8, false)
}

// previewToolBody renders a width-wrapped output preview. Shell results are
// tailed (the useful line is usually last); other tools show the head. The
// collapsed hint and ctrl+o expansion mirror the generic renderer exactly.
func previewToolBody(t *transcript, b *block, width, limit int, tail bool) string {
	body := strings.TrimRight(b.toolOutput, "\n")
	if body == "" {
		return ""
	}
	body = wrapPlain(body, max(1, width-toolContentIndent))
	lines := strings.Split(body, "\n")

	var shown []string
	hint := ""
	switch {
	case !t.expanded && len(lines) > limit:
		hidden := len(lines) - limit
		if tail {
			shown = lines[len(lines)-limit:]
			hint = fmt.Sprintf("… (%d earlier lines, ctrl+o to expand)", hidden)
		} else {
			shown = lines[:limit]
			hint = fmt.Sprintf("… (%d more lines, ctrl+o to expand)", hidden)
		}
	case t.expanded && len(lines) > limit:
		shown = lines
		hint = "(ctrl+o to collapse)"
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
	return previewToolBody(t, &view, width, 8, true)
}

// diffMeta adds change counts to the shared metadata row. Writes are new-file
// previews; edits also surface the number of requested replacements.
func diffMeta(newFile bool) func(*transcript, *block) string {
	return func(t *transcript, b *block) string {
		var extra []string
		if !newFile {
			if edits, ok := b.toolArgs["edits"].([]any); ok && len(edits) > 0 {
				extra = append(extra, fmt.Sprintf("%d edits", len(edits)))
			}
		}
		if b.toolDone && !b.toolErr && len(b.toolDiff) > 0 {
			added, removed := diffCounts(b.toolDiff)
			switch {
			case added > 0 && removed > 0:
				extra = append(extra, fmt.Sprintf("+%d -%d", added, removed))
			case added > 0:
				extra = append(extra, fmt.Sprintf("+%d", added))
			case removed > 0:
				extra = append(extra, fmt.Sprintf("-%d", removed))
			}
		}
		return t.toolMetaWith(b, extra)
	}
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
	if !t.expanded && len(hits) > previewHits {
		shown = hits[:previewHits]
		hint = fmt.Sprintf("… (%d more results, ctrl+o to expand)", len(hits)-previewHits)
	} else if t.expanded && len(hits) > previewHits {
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
	return previewToolBody(t, b, width, 8, false)
}
