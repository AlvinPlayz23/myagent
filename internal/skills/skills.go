// Package skills implements Agent Skills: folders containing a SKILL.md file
// with frontmatter metadata and instructions. Skills are discovered from the
// project and user-level skill folders, advertised in the system prompt by
// name and description only, and activated on demand when the user writes
// $name in a prompt.
package skills

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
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
	// Dir is the skill root. Relative paths inside SKILL.md resolve here.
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
		key := strings.ToLower(clean)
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
	data, err := os.ReadFile(path)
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
			break
		}
		if line == "" || line[0] == ' ' || line[0] == '\t' {
			continue
		}
		key, value, ok := strings.Cut(line, ":")
		if !ok {
			continue
		}
		key = strings.TrimSpace(key)
		value = strings.TrimSpace(value)
		switch {
		case value == "|", value == "|-", value == "|+",
			value == ">", value == ">-", value == ">+":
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
			if strings.HasPrefix(value, ">") {
				value = strings.Join(strings.Fields(strings.Join(block, " ")), " ")
			} else {
				value = strings.Join(block, "\n")
			}
		default:
			value = unquote(value)
		}
		if key != "" {
			meta[key] = value
		}
	}
	return meta
}

func unquote(value string) string {
	if len(value) >= 2 {
		first, last := value[0], value[len(value)-1]
		if (first == '"' && last == '"') || (first == '\'' && last == '\'') {
			return value[1 : len(value)-1]
		}
	}
	return value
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
		data, err := os.ReadFile(skill.Path)
		if err != nil {
			return nil, fmt.Errorf("read skill %q: %w", skill.Name, err)
		}
		if len(data) > MaxBytes {
			return nil, fmt.Errorf("skill %q exceeds the %d KB limit", skill.Name, MaxBytes/1024)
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
	b.WriteString("Skills are packaged workflows. The user activates one with $name; when a skill's description matches the task you may also read its SKILL.md. Relative paths inside a skill are relative to its root.\n")
	for _, skill := range list {
		fmt.Fprintf(&b, "- $%s: %s (root: %s)\n", skill.Name, trimDescription(skill.Description), filepath.ToSlash(skill.Dir))
	}
	return strings.TrimRight(b.String(), "\n")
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
