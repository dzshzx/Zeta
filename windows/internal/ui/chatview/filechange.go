package chatview

import (
	"fmt"
	"strings"
	"unicode/utf8"

	"github.com/dzshzx/Zeta/hub/chat/items"
	"github.com/dzshzx/Zeta/windows/internal/locales"
	"github.com/egoist/mygo/ui/editor"
)

func diffCounts(d *items.Diff) (added, removed, total int) {
	if d == nil {
		return 0, 0, 0
	}
	if len(d.Hunks) == 0 && (d.Deferred || d.Added > 0 || d.Removed > 0 || d.LineCount > 0) {
		return d.Added, d.Removed, d.LineCount
	}
	for _, h := range d.Hunks {
		for _, l := range h.Lines {
			switch l.Kind {
			case items.Added:
				added++
			case items.Removed:
				removed++
			}
		}
		total += len(h.Lines)
	}
	return added, removed, total
}

func diffLabel(d *items.Diff) string {
	switch {
	case d.Created:
		return locales.ChatNewFile()
	case d.Overwrite:
		return locales.ChatRewritten()
	case d.ReplaceAll:
		return locales.ChatReplaceAll()
	}
	return ""
}

func joinLines(lines []string) string {
	if len(lines) == 0 {
		return ""
	}
	return strings.Join(lines, "\n") + "\n"
}

func takeLines(hunks []items.Hunk, limit int) []items.Hunk {
	var out []items.Hunk
	for _, h := range hunks {
		if limit <= 0 {
			break
		}
		if len(h.Lines) > limit {
			h = items.Hunk{Lines: h.Lines[:limit]}
		}
		out = append(out, h)
		limit -= len(h.Lines)
	}
	return out
}

const maxLineRunes = 400

// toPatch 把各段对比写成 mygo 对比视图认的补丁：每段一个 hunk，行带 +、-、空格前缀。
func toPatch(hunks []items.Hunk) editor.FilePatch {
	return patchLines(hunks, displayLine)
}

// ReviewPatch 供工作区整页审查，保留聊天卡片为控制长度而省略的行尾。
func ReviewPatch(hunks []items.Hunk) editor.FilePatch {
	return patchLines(hunks, func(text string) string { return text })
}

func patchLines(hunks []items.Hunk, lineText func(string) string) editor.FilePatch {
	var p editor.FilePatch
	for _, h := range hunks {
		ph := editor.PatchHunk{}
		for _, l := range h.Lines {
			prefix := " "
			switch l.Kind {
			case items.Added:
				prefix = "+"
			case items.Removed:
				prefix = "-"
			}
			if l.Kind != items.Added {
				ph.OldLines++
				ph.OldStart = firstNumber(ph.OldStart, l.Old)
			}
			if l.Kind != items.Removed {
				ph.NewLines++
				ph.NewStart = firstNumber(ph.NewStart, l.New)
			}
			ph.Lines = append(ph.Lines, prefix+lineText(l.Text))
		}
		p.Hunks = append(p.Hunks, ph)
	}
	return p
}

func firstNumber(have, n int) int {
	if have > 0 {
		return have
	}
	return n
}

func displayLine(text string) string {
	text = strings.ReplaceAll(text, "\r", "")
	if utf8.RuneCountInString(text) > maxLineRunes {
		return string([]rune(text)[:maxLineRunes]) + " …"
	}
	return text
}

func hunkStart(header string) int {
	var oldStart, oldLines, newStart, newLines int
	if _, err := fmt.Sscanf(header, "@@ -%d,%d +%d,%d @@", &oldStart, &oldLines, &newStart, &newLines); err != nil {
		return 0
	}
	return newStart
}
