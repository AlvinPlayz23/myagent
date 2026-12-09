package tui

import (
	"strings"

	"github.com/AlvinPlayz23/myagent/internal/skills"
)

const skillPickerMaxVisible = 5

// skillPicker is the inline $ mention menu. It mirrors filePicker: it opens
// for an unfinished $name immediately before the cursor, filters by name or
// description, and inserts $name on accept without submitting the prompt.
type skillPicker struct {
	items         []skills.Skill
	matched       []int
	sel           int
	start, end    int // byte offsets of the $query in the textarea value
	active        bool
	dismissedText string
	loadedFor     string
	loaded        bool
}

// sync refreshes the picker from the composer text. Discovery is cached per
// working directory so typing does not rescan the skill folders per keystroke.
func (p *skillPicker) sync(text, cwd string) {
	start, end, query, ok := activeSkillMention(text)
	if !ok || text == p.dismissedText {
		if !ok {
			p.dismissedText = ""
		}
		p.close()
		return
	}
	if !p.loaded || p.loadedFor != cwd {
		p.items = skills.Discover(cwd)
		p.loaded = true
		p.loadedFor = cwd
	}
	p.dismissedText = ""
	p.start, p.end = start, end
	p.matched = p.matched[:0]
	needle := strings.ToLower(query)
	for i, skill := range p.items {
		if needle == "" ||
			strings.Contains(strings.ToLower(skill.Name), needle) ||
			strings.Contains(strings.ToLower(skill.Description), needle) {
			p.matched = append(p.matched, i)
		}
	}
	p.active = len(p.matched) > 0
	if p.sel >= len(p.matched) {
		p.sel = 0
	}
}

func (p *skillPicker) close() {
	p.active = false
	p.matched = p.matched[:0]
	p.sel = 0
}

func (p *skillPicker) dismiss(text string) {
	p.dismissedText = text
	p.close()
}

func (p *skillPicker) move(delta int) {
	if p.active && len(p.matched) > 0 {
		p.sel = (p.sel + delta + len(p.matched)) % len(p.matched)
	}
}

func (p *skillPicker) selected() (skills.Skill, bool) {
	if !p.active || p.sel < 0 || p.sel >= len(p.matched) {
		return skills.Skill{}, false
	}
	return p.items[p.matched[p.sel]], true
}

func (p *skillPicker) height() int {
	if !p.active {
		return 0
	}
	return min(skillPickerMaxVisible, len(p.matched))
}

func (p *skillPicker) visibleRange(count int) (int, int) {
	count = min(count, p.height())
	start := max(0, p.sel-count+1)
	if maxStart := len(p.matched) - count; start > maxStart {
		start = maxStart
	}
	return start, start + count
}

// activeSkillMention identifies an unfinished $name at the end of text. Like
// @ mentions, a skill mention begins at whitespace or the beginning of the
// prompt so pasted code and shell variables do not open the menu mid-word.
func activeSkillMention(text string) (start, end int, query string, ok bool) {
	dollar := strings.LastIndex(text, "$")
	if dollar < 0 || (dollar > 0 && !isMentionBoundary(text[dollar-1])) {
		return 0, 0, "", false
	}
	fragment := text[dollar+1:]
	if strings.ContainsAny(fragment, "\r\n\t ") {
		return 0, 0, "", false
	}
	return dollar, len(text), fragment, true
}
