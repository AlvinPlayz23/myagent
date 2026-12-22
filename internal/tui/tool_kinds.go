package tui

import (
	"fmt"
	"strings"
	"time"
)

// toolDensity is the kimi-style tool display model. It replaces the old
// Grouped/Separate pair: compact folds groups to one header line, balanced
// adds one subrow per tool kind, and detailed shows every call as its own row.
type toolDensity string

const (
	toolDensityCompact  toolDensity = "compact"
	toolDensityBalanced toolDensity = "balanced"
	toolDensityDetailed toolDensity = "detailed"
)

type toolDensityChoice struct {
	density     toolDensity
	label       string
	description string
}

var toolDensityChoices = []toolDensityChoice{
	{density: toolDensityCompact, label: "Compact", description: "fold consecutive tool calls to one summary line"},
	{density: toolDensityBalanced, label: "Balanced", description: "(default) summarize tool calls with one subrow per kind"},
	{density: toolDensityDetailed, label: "Detailed", description: "show every tool call with its own state row"},
}

func normalizeToolDensity(value string) toolDensity {
	if d := migrateToolDensity(value); d != "" {
		return d
	}
	return toolDensityBalanced
}

// migrateToolDensity maps saved legacy values onto the density model:
// grouped → balanced, separate → detailed.
func migrateToolDensity(value string) toolDensity {
	switch strings.ToLower(strings.TrimSpace(value)) {
	case "compact":
		return toolDensityCompact
	case "balanced", "grouped":
		return toolDensityBalanced
	case "detailed", "separate":
		return toolDensityDetailed
	}
	return ""
}

// toolKind is one row of the kimi verb table: it supplies present/past title
// fragments and the subrow noun for a bucket of tool kinds.
type toolKind struct {
	key         string
	present     string
	past        string
	nounSing    string
	nounPlural  string
	countsPaths bool
	category    string
	subject     bool // row names the subject (target) rather than a count
}

const (
	kindRead      = "read"
	kindSearch    = "search"
	kindFetch     = "fetch"
	kindWebSearch = "webSearch"
	kindSkill     = "skill"
	kindTodo      = "todo"
	kindCommand   = "command"
	kindEdit      = "edit"
	kindTask      = "task"
	kindMCP       = "mcp"
	kindOther     = "other"
)

// toolKinds is the kimi-code TOOL_KINDS table, mapped onto myagent's tool
// names. Order decides title fragment order only when counts tie.
var toolKinds = []toolKind{
	{key: kindRead, present: "reading", past: "read", nounSing: "file", nounPlural: "files", countsPaths: true, category: "reading files", subject: true},
	{key: kindSearch, present: "searching", past: "searched", nounSing: "pattern", nounPlural: "patterns", category: "searching patterns", subject: true},
	{key: kindFetch, present: "fetching", past: "fetched", nounSing: "page", nounPlural: "pages", category: "fetching pages", subject: true},
	{key: kindWebSearch, present: "running", past: "ran", nounSing: "web search", nounPlural: "web searches", category: "running web searches", subject: true},
	{key: kindSkill, present: "loading", past: "loaded", nounSing: "skill", nounPlural: "skills", category: "loading skills", subject: true},
	{key: kindTodo, present: "updating todos", past: "updated todos", category: "updating todos", subject: true},
	{key: kindCommand, present: "running", past: "ran", nounSing: "command", nounPlural: "commands", category: "running commands", subject: true},
	{key: kindEdit, present: "editing", past: "edited", nounSing: "file", nounPlural: "files", countsPaths: true, category: "editing files", subject: true},
	{key: kindTask, present: "calling", past: "called", nounSing: "agent", nounPlural: "agents", category: "calling agents", subject: true},
	{key: kindMCP, present: "calling", past: "called", nounSing: "time", nounPlural: "times", category: "calling", subject: true},
	{key: kindOther, present: "using", past: "used", nounSing: "tool", nounPlural: "tools", category: "using tools"},
}

func toolKindFor(name string) toolKind {
	key := strings.ToLower(strings.TrimSpace(name))
	switch {
	case key == "read", key == "read_file":
		key = kindRead
	case key == "grep", key == "glob", key == "search", key == "find":
		key = kindSearch
	case key == "fetch", key == "webfetch", key == "web_fetch", key == "open_url":
		key = kindFetch
	case key == "websearch", key == "web_search":
		key = kindWebSearch
	case key == "skill", key == "skills":
		key = kindSkill
	case key == "todo", key == "todos", key == "todowrite":
		key = kindTodo
	case key == "bash", key == "shell", key == "command":
		key = kindCommand
	case key == "edit", key == "write", key == "multiedit", key == "patch":
		key = kindEdit
	case key == "subagent", key == "task", key == "agent":
		key = kindTask
	}
	if strings.HasPrefix(key, "mcp") {
		key = kindMCP
	}
	for _, k := range toolKinds {
		if k.key == key {
			return k
		}
	}
	return toolKinds[len(toolKinds)-1]
}

// pluralize formats "N noun" with the correct singular/plural form.
func pluralize(n int, singular, plural string) string {
	if n == 1 {
		return fmt.Sprintf("%d %s", n, singular)
	}
	return fmt.Sprintf("%d %s", n, plural)
}

// groupBucket aggregates one tool kind inside a group summary.
type groupBucket struct {
	kind    toolKind
	count   int
	paths   map[string]struct{}
	first   *block
	last    *block
	pending bool
}

// toolGroupSummary is the derived title and buckets for a group run.
type toolGroupSummary struct {
	title   string
	total   time.Duration
	timed   bool
	running bool
	live    *block
	buckets []*groupBucket
}

// summarizeGroup derives the summary title ("Read 3 files, ran 2 commands")
// and per-kind buckets for a contiguous run of tool calls.
func (t *transcript) summarizeGroup(group *toolGroup) toolGroupSummary {
	byKey := map[string]*groupBucket{}
	var buckets []*groupBucket
	total := time.Duration(0)
	timed := true
	for i := group.start; i <= group.end; i++ {
		b := t.blocks[i]
		k := toolKindFor(b.toolName)
		bucket := byKey[k.key]
		if bucket == nil {
			bucket = &groupBucket{kind: k, paths: map[string]struct{}{}, first: b}
			byKey[k.key] = bucket
			buckets = append(buckets, bucket)
		}
		bucket.count++
		bucket.last = b
		if path := t.toolSubject(b); path != "" {
			bucket.paths[path] = struct{}{}
		}
		if !b.toolDone {
			bucket.pending = true
		}
		if b.toolTimed && b.toolDone {
			total += b.toolDur
		} else if b.toolDone {
			timed = false
		}
	}
	sum := toolGroupSummary{total: total, timed: timed, buckets: buckets}
	// Derive title fragments in bucket order. The first fragment is
	// capitalized, the rest stay lowercase after the comma, per the kimi
	// "Read 3 files, ran 2 commands" grammar.
	var fragments []string
	for _, bucket := range buckets {
		text := bucketTitle(bucket)
		if text == "" {
			continue
		}
		if len(fragments) == 0 {
			text = capitalizeFirst(text)
		}
		fragments = append(fragments, text)
	}
	sum.title = strings.Join(fragments, ", ")
	for i := 0; i < len(t.blocks); i++ {
		if i < group.start || i > group.end {
			continue
		}
		if b := t.blocks[i]; !b.toolDone {
			sum.running = true
			sum.live = b
		}
	}
	if timed && total > 0 {
		sum.title += " · " + formatToolDuration(total)
	}
	return sum
}

func bucketTitle(bucket *groupBucket) string {
	k := bucket.kind
	count := bucket.count
	if k.nounSing == "" {
		return k.past
	}
	if k.countsPaths && len(bucket.paths) > 0 {
		count = len(bucket.paths)
	}
	return k.past + " " + pluralize(count, k.nounSing, k.nounPlural)
}

// bucketLabel is the present-tense subrow label: "reading kit.go",
// "reading 3 files", or "running 2 commands".
func bucketLabel(bucket *groupBucket) string {
	k := bucket.kind
	count := bucket.count
	if k.countsPaths && len(bucket.paths) > 0 {
		count = len(bucket.paths)
	}
	if k.nounSing == "" {
		return k.present
	}
	if len(bucket.paths) == 1 && count == 1 {
		for p := range bucket.paths {
			return k.present + " " + p
		}
	}
	return k.present + " " + pluralize(count, k.nounSing, k.nounPlural)
}

func capitalizeFirst(s string) string {
	if s == "" {
		return s
	}
	r := []rune(s)
	if r[0] >= 'a' && r[0] <= 'z' {
		r[0] = r[0] - 'a' + 'A'
	}
	return string(r)
}

// toolSubject returns the row's subject text (key argument) for grouping and
// subrow labels.
func (t *transcript) toolSubject(b *block) string {
	_, _, target := toolHeaderParts(b)
	return target
}
