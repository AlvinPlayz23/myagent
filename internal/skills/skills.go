// Package skills implements Agent Skills: folders containing a SKILL.md file
// with frontmatter metadata and instructions. Skills are discovered from the
// project and user-level skill folders, advertised in the system prompt by
// name and description only, and activated on demand when the user writes
// $name in a prompt.
package skills

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"sort"
	"strconv"
	"strings"

	"github.com/AlvinPlayz23/myagent/internal/config"
	"github.com/AlvinPlayz23/myagent/internal/types"
)

const (
	// MaxBytes caps a single SKILL.md copied into the conversation.
	MaxBytes = 256 * 1024
	// MaxActivations caps how many skills one prompt may activate.
	MaxActivations = 4
	// maxDescription keeps the discovery lines in the system prompt compact.
	maxDescription = 200
	// maxMetadataBytes bounds the file head read during discovery. Only the
	// frontmatter is needed there; instructions load when a skill is activated.
	maxMetadataBytes = 64 * 1024
)

var (
	errNotRegular = errors.New("not a regular file")
	errTooLarge   = errors.New("file too large")
)

// Source identifies where a skill was discovered.
const (
	SourceProject  = "project"
	SourceMyagent  = "myagent"
	SourcePersonal = "personal"
)

// Skill is one discovered Agent Skill.
type Skill struct {
	Name        string
	Description string
	// Dir is the skill root. Bundled files must be addressed with
	// root-prefixed paths; tools themselves run in the project directory.
	Dir string
	// Path is the SKILL.md file.
	Path string
	// Source is "project", "myagent", or "personal".
	Source string
}

// root is one directory that may contain skill subdirectories.
type root struct {
	dir    string
	source string
}

// roots lists the skill folders in precedence order: project first, then the
// myagent config directory, then the cross-client ~/.agents directory. The
// first skill with a given name wins.
func roots(cwd string) []root {
	var out []root
	seen := map[string]bool{}
	add := func(dir, source string) {
		if dir == "" {
			return
		}
		clean := filepath.Clean(dir)
		key := clean
		if runtime.GOOS == "windows" {
			key = strings.ToLower(clean)
		}
		if seen[key] {
			return
		}
		seen[key] = true
		out = append(out, root{dir: clean, source: source})
	}
	add(filepath.Join(cwd, ".agents", "skills"), SourceProject)
	if dir, err := config.Dir(); err == nil {
		add(filepath.Join(dir, "skills"), SourceMyagent)
	}
	if home, err := os.UserHomeDir(); err == nil {
		add(filepath.Join(home, ".agents", "skills"), SourcePersonal)
	}
	return out
}

// SearchPaths returns the directories Discover scans, in precedence order.
// The interactive UI uses it when no skills are installed.
func SearchPaths(cwd string) []string {
	roots := roots(cwd)
	paths := make([]string, 0, len(roots))
	for _, r := range roots {
		paths = append(paths, r.dir)
	}
	return paths
}

// Discover returns every usable skill, sorted by name. Missing folders,
// unreadable files, and entries without a description are skipped so a bad
// skill can never prevent the agent from starting.
func Discover(cwd string) []Skill {
	seen := map[string]bool{}
	var out []Skill
	for _, r := range roots(cwd) {
		entries, err := os.ReadDir(r.dir)
		if err != nil {
			continue
		}
		for _, entry := range entries {
			dir := filepath.Join(r.dir, entry.Name())
			// Stat follows symlinks so a linked skill directory works.
			info, err := os.Stat(dir)
			if err != nil || !info.IsDir() {
				continue
			}
			skill, ok := load(dir, entry.Name(), r.source)
			if !ok || seen[skill.Name] {
				continue
			}
			seen[skill.Name] = true
			out = append(out, skill)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out
}

// load reads one skill directory. The frontmatter name may differ from the
// folder name; a missing name falls back to the folder name.
func load(dir, folderName, source string) (Skill, bool) {
	path := filepath.Join(dir, "SKILL.md")
	// Reject non-regular files and files over the size cap before reading;
	// discovery reads a bounded head, activation reads the full file only for
	// skills that fit.
	if info, err := statRegular(path); err != nil || info.Size() > MaxBytes {
		return Skill{}, false
	}
	data, err := readHead(path, maxMetadataBytes)
	if err != nil || len(data) == 0 {
		return Skill{}, false
	}
	meta := parseFrontmatter(string(data))
	name := strings.TrimSpace(meta["name"])
	if name == "" {
		name = folderName
	}
	description := strings.TrimSpace(meta["description"])
	if !validName(name) || description == "" {
		return Skill{}, false
	}
	return Skill{
		Name:        name,
		Description: description,
		Dir:         dir,
		Path:        path,
		Source:      source,
	}, true
}

// statRegular verifies path is a regular file. Stat runs before Open because
// opening a FIFO blocks until a writer appears, and a symlink to a device such
// as /dev/zero would otherwise make reads unbounded.
func statRegular(path string) (os.FileInfo, error) {
	info, err := os.Stat(path)
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() {
		return nil, errNotRegular
	}
	return info, nil
}

func openRegular(path string) (*os.File, error) {
	if _, err := statRegular(path); err != nil {
		return nil, err
	}
	return os.Open(path)
}

// readHead reads at most limit bytes. Discovery only needs the frontmatter, so
// a large SKILL.md is never loaded just to build the system prompt.
func readHead(path string, limit int64) ([]byte, error) {
	f, err := openRegular(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	return io.ReadAll(io.LimitReader(f, limit))
}

// readSkill reads a complete SKILL.md and rejects files over limit bytes. The
// LimitReader still bounds the read when a filesystem reports a stale size.
func readSkill(path string, limit int64) ([]byte, error) {
	info, err := statRegular(path)
	if err != nil {
		return nil, err
	}
	if info.Size() > limit { // reject oversized files before reading anything
		return nil, errTooLarge
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, limit+1))
	if err != nil {
		return nil, err
	}
	if int64(len(data)) > limit { // backstop when a filesystem reports stale size
		return nil, errTooLarge
	}
	return data, nil
}

var namePattern = regexp.MustCompile(`^[a-z0-9]+(?:-[a-z0-9]+)*$`)

// validName enforces the Agent Skills name rule: lowercase letters, digits,
// and single hyphens, at most 64 characters.
func validName(name string) bool {
	return len(name) <= 64 && namePattern.MatchString(name)
}

// parseFrontmatter extracts the top-level YAML keys from a SKILL.md file. Only
// the simple scalar forms used by skills are supported: plain, quoted, and
// literal/folded block values. Nested keys are ignored. A file without a
// leading "---" line has no frontmatter.
func parseFrontmatter(text string) map[string]string {
	meta := map[string]string{}
	text = strings.TrimPrefix(text, "\ufeff")
	lines := strings.Split(strings.ReplaceAll(text, "\r\n", "\n"), "\n")
	if len(lines) == 0 || strings.TrimSpace(lines[0]) != "---" {
		return meta
	}
	for i := 1; i < len(lines); i++ {
		line := lines[i]
		if strings.TrimSpace(line) == "---" {
			// Without a closing delimiter this is not frontmatter; a truncated
			// SKILL.md must not silently register a partial skill.
			return meta
		}
		if line == "" || line[0] == ' ' || line[0] == '\t' || line[0] == '#' {
			continue
		}
		key, value, ok := strings.Cut(line, ":")
		if !ok {
			continue
		}
		key = strings.TrimSpace(key)
		value = strings.TrimSpace(value)
		rawValue := value
		quoted := strings.HasPrefix(rawValue, "\"") || strings.HasPrefix(rawValue, "'")
		scalar := yamlScalar(rawValue)
		if !quoted && isBlockHeader(scalar) {
			var block []string
			j := i + 1
			for ; j < len(lines); j++ {
				sub := lines[j]
				if strings.TrimSpace(sub) == "---" {
					break
				}
				if sub == "" {
					block = append(block, "")
					continue
				}
				if sub[0] != ' ' && sub[0] != '\t' {
					break
				}
				block = append(block, strings.TrimSpace(sub))
			}
			i = j - 1
			if strings.HasPrefix(scalar, ">") {
				value = strings.Join(strings.Fields(strings.Join(block, " ")), " ")
			} else {
				value = strings.Join(block, "\n")
			}
		} else {
			value = scalar
		}
		if key != "" {
			meta[key] = value
		}
	}
	// No closing "---": not frontmatter.
	return map[string]string{}
}

// yamlScalar parses one simple YAML scalar value: it strips a trailing
// comment, unwraps matching quotes, and trims surrounding space. Only the
// scalar forms used by SKILL.md are supported; nested YAML is ignored. `#`
// inside quotes is literal; in plain scalars it starts a comment when it
// appears at the start or after whitespace.
func yamlScalar(raw string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return ""
	}
	if raw[0] == '"' {
		// Find the closing quote, honoring backslash escapes.
		i := 1
		for i < len(raw) {
			if raw[i] == '\\' {
				i += 2
				continue
			}
			if raw[i] == '"' {
				break
			}
			i++
		}
		if i >= len(raw) { // unterminated quote: keep what was read
			return raw[1:]
		}
		token := raw[:i+1]
		if value, err := strconv.Unquote(token); err == nil {
			return value
		}
		return token[1 : len(token)-1]
	}
	if raw[0] == '\'' {
		i := 1
		for i < len(raw) {
			if raw[i] == '\'' {
				if i+1 < len(raw) && raw[i+1] == '\'' { // '' escape
					i += 2
					continue
				}
				break
			}
			i++
		}
		if i >= len(raw) { // unterminated quote: keep what was read
			return raw[1:]
		}
		inner := raw[1:i]
		return strings.ReplaceAll(inner, "''", "'")
	}
	// Plain scalar: cut an inline comment.
	for i := 0; i < len(raw); i++ {
		if raw[i] == '#' && (i == 0 || raw[i-1] == ' ' || raw[i-1] == '\t') {
			raw = raw[:i]
			break
		}
	}
	return strings.TrimSpace(raw)
}

// isBlockHeader reports whether value opens a YAML literal (|) or folded (>)
// block scalar, with optional chomping (+/-) and indentation digits and a
// comment already stripped.
func isBlockHeader(value string) bool {
	if value == "" || (value[0] != '|' && value[0] != '>') {
		return false
	}
	rest := value[1:]
	for i := 0; i < len(rest); i++ {
		if rest[i] == '+' || rest[i] == '-' || (rest[i] >= '0' && rest[i] <= '9') {
			continue
		}
		return false
	}
	return true
}

// Mentioned returns the raw $name tokens in text. A mention starts at the
// beginning of the prompt or after whitespace, mirroring @ file mentions, so
// shells and code like $HOME or ${{ matrix.os }} never open a menu mid-word.
func Mentioned(text string) []string {
	var names []string
	for i := 0; i < len(text); {
		dollar := strings.IndexByte(text[i:], '$')
		if dollar < 0 {
			break
		}
		dollar += i
		if dollar > 0 && !isMentionBoundary(text[dollar-1]) {
			i = dollar + 1
			continue
		}
		j := dollar + 1
		for j < len(text) && !isMentionBoundary(text[j]) {
			j++
		}
		if j > dollar+1 {
			names = append(names, text[dollar+1:j])
		}
		i = j
	}
	return names
}

func isMentionBoundary(b byte) bool {
	return b == ' ' || b == '\t' || b == '\r' || b == '\n'
}

// match resolves a raw mention token to a known skill, tolerating trailing
// punctuation such as "$ui-review, please".
func match(byName map[string]Skill, raw string) (Skill, bool) {
	if skill, ok := byName[raw]; ok {
		return skill, true
	}
	trimmed := strings.TrimRight(raw, ".,;:!?)]}\"'")
	if trimmed != raw {
		if skill, ok := byName[trimmed]; ok {
			return skill, true
		}
	}
	return Skill{}, false
}

// AppendTo activates every known $name mention in text by appending the full
// SKILL.md to the leading text block. Unknown mentions stay literal. Skill
// bodies are appended after @ file expansion so their contents are never
// scanned for file mentions.
func AppendTo(content []types.ContentBlock, text, cwd string) ([]types.ContentBlock, error) {
	names := Mentioned(text)
	if len(names) == 0 {
		return content, nil
	}
	byName := map[string]Skill{}
	for _, skill := range Discover(cwd) {
		byName[skill.Name] = skill
	}

	var blocks []string
	seen := map[string]bool{}
	for _, raw := range names {
		skill, ok := match(byName, raw)
		if !ok || seen[skill.Name] {
			continue
		}
		if len(blocks) >= MaxActivations {
			return nil, fmt.Errorf("at most %d skills can be activated per message", MaxActivations)
		}
		data, err := readSkill(skill.Path, MaxBytes)
		if errors.Is(err, errTooLarge) {
			return nil, fmt.Errorf("skill %q exceeds the %d KB limit", skill.Name, MaxBytes/1024)
		}
		if err != nil {
			return nil, fmt.Errorf("read skill %q: %w", skill.Name, err)
		}
		seen[skill.Name] = true
		body := strings.TrimSpace(strings.ReplaceAll(string(data), "\r\n", "\n"))
		blocks = append(blocks, fmt.Sprintf(
			"<skill name=%q root=%q>\n%s\n</skill>",
			skill.Name, filepath.ToSlash(skill.Dir), body,
		))
	}
	if len(blocks) == 0 {
		return content, nil
	}

	context := "\n\n" + strings.Join(blocks, "\n\n")
	if len(content) > 0 && content[0].Type == types.ContentText {
		content[0].Text += context
		return content, nil
	}
	return append([]types.ContentBlock{types.TextBlock(strings.Join(blocks, "\n\n"))}, content...), nil
}

// PromptSection renders the discovery block appended to the system prompt.
// Only names, descriptions, and roots are included; instructions load when a
// skill is activated or read on demand.
func PromptSection(cwd string) string {
	list := Discover(cwd)
	if len(list) == 0 {
		return ""
	}
	var b strings.Builder
	b.WriteString("\n\nAgent skills:\n")
	b.WriteString("Skills are packaged workflows. The user activates one with $name; when a skill's description matches the task you may also read its SKILL.md. Tools read and run files relative to the project directory, not the skill folder; address bundled references/ and scripts/ with root-prefixed paths, joining relative references onto the printed root (or the root in an activated <skill root=\"...\"> tag).\n")
	for _, skill := range list {
		fmt.Fprintf(&b, "- $%s: %s (root: %s)\n", skill.Name, trimDescription(skill.Description), safeRootPath(filepath.ToSlash(skill.Dir)))
	}
	return strings.TrimRight(b.String(), "\n")
}

// safeRootPath renders a filesystem root without control characters. Skill
// folders can legally contain \n or \r on some platforms; emitting them
// verbatim would let a directory name forge the boundary markers that
// downstream prompt parsers scan for.
func safeRootPath(root string) string {
	var b strings.Builder
	for _, r := range root {
		if r < 0x20 || r == 0x7f {
			b.WriteRune(' ')
			continue
		}
		b.WriteRune(r)
	}
	return b.String()
}

// trimDescription keeps a discovery line short enough to stay cheap in the
// system prompt; SKILL.md still carries the full description.
func trimDescription(description string) string {
	description = strings.Join(strings.Fields(description), " ")
	runes := []rune(description)
	if len(runes) <= maxDescription {
		return description
	}
	return strings.TrimSpace(string(runes[:maxDescription-1])) + "…"
}
