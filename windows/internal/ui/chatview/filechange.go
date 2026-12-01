package chatview

import (
	"fmt"
	"strings"
	"unicode/utf8"

	"github.com/dzshzx/Zeta/hub/chat/items"
	"github.com/dzshzx/Zeta/windows/internal/locales"
	"github.com/egoist/mygo/ui/editor"
)

// patchCounts 是改动 p 增、删的行数和对比的总行数。
func patchCounts(p *items.Patch) (added, removed, total int) {
	for _, h := range p.Hunks {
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

// patchLabel 是改动 p 的改动方式的说明；普通的改动没有。
func patchLabel(p *items.Patch) string {
	switch {
	case p.Created:
		return locales.ChatNewFile()
	case p.Overwrite:
		return locales.ChatRewritten()
	case p.ReplaceAll:
		return locales.ChatReplaceAll()
	}
	return ""
}

// joinLines 把各行连起来，每行都带换行：对比视图按行比较时最后一行不会因为有没有换行而算作改了。
func joinLines(lines []string) string {
	if len(lines) == 0 {
		return ""
	}
	return strings.Join(lines, "\n") + "\n"
}

// takeLines 从头取最多 limit 行，最后一段可能只取一部分。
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

// maxLineRunes：一行太长时只画前面这些字。
const maxLineRunes = 400

// toPatch 把各段对比写成 mygo 对比视图认的补丁：每段一个 hunk，行带 +、-、空格前缀。
func toPatch(hunks []items.Hunk) editor.FilePatch {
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
			ph.Lines = append(ph.Lines, prefix+displayLine(l.Text))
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

// displayLine 去掉回车，太长的截断：免得一行排成几行、和行号对不上，也免得一行几万字的压缩文件拖慢排版。
func displayLine(text string) string {
	text = strings.ReplaceAll(text, "\r", "")
	if utf8.RuneCountInString(text) > maxLineRunes {
		return string([]rune(text)[:maxLineRunes]) + " …"
	}
	return text
}

// hunkStart 从对比视图给的分隔条标题（"@@ -12,7 +12,8 @@"）里读出新文件里的起始行。
func hunkStart(header string) int {
	var oldStart, oldLines, newStart, newLines int
	if _, err := fmt.Sscanf(header, "@@ -%d,%d +%d,%d @@", &oldStart, &oldLines, &newStart, &newLines); err != nil {
		return 0
	}
	return newStart
}
