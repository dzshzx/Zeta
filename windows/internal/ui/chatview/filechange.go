package chatview

import (
	"fmt"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/dzshzx/Zeta/hub/chat/items"
	"github.com/dzshzx/Zeta/windows/internal/locales"
	"github.com/egoist/mygo/ui/editor"
)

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

// hunkRange 读出分隔条标题里的旧起始行、旧行数、新起始行、新行数。
func hunkRange(header string) (at [4]int, ok bool) {
	_, err := fmt.Sscanf(header, "@@ -%d,%d +%d,%d @@", &at[0], &at[1], &at[2], &at[3])
	return at, err == nil
}

// hasDiffLines 报告对比里是否已有可展示或可复制的改动行。
func hasDiffLines(d *items.Diff) bool {
	if d == nil || d.Deferred {
		return false
	}
	for _, h := range d.Hunks {
		if len(h.Lines) > 0 {
			return true
		}
	}
	return false
}

// diffCopyText 拼出不含行号与文件头的纯改动文本，便于一键复制到剪贴板。
func diffCopyText(d *items.Diff) string {
	if !hasDiffLines(d) {
		return ""
	}
	var b strings.Builder
	written := 0
	for _, h := range d.Hunks {
		if len(h.Lines) == 0 {
			continue
		}
		if written > 0 {
			b.WriteString("\n\n")
		}
		for i, l := range h.Lines {
			if i > 0 {
				b.WriteByte('\n')
			}
			switch l.Kind {
			case items.Added:
				b.WriteByte('+')
			case items.Removed:
				b.WriteByte('-')
			default:
				b.WriteByte(' ')
			}
			b.WriteString(l.Text)
		}
		written++
	}
	return b.String()
}

// hunkFirstLine 返回一段改动在文件里的起始行号：优先用新文件行号，纯删除 hunk 回退旧文件行号。
func hunkFirstLine(h items.Hunk) int {
	for _, l := range h.Lines {
		if l.New > 0 {
			return l.New
		}
	}
	for _, l := range h.Lines {
		if l.Old > 0 {
			return l.Old
		}
	}
	return 0
}

// hunkSectionIndex 从 mygo SetPatch 生成的 "@@ -a,b +c,d @@ <idx>" 分隔条标题里取回段下标。
func hunkSectionIndex(header string) (int, bool) {
	const marker = " @@ "
	pos := strings.LastIndex(header, marker)
	if pos < 0 {
		return 0, false
	}
	idx, err := strconv.Atoi(strings.TrimSpace(header[pos+len(marker):]))
	return idx, err == nil
}

// hunkSeparatorText 计算第 idx 段改动上方分隔条的文字：
// 首段带 firstOmitted 时显示预览省略行数；相邻两段经 items.HunkGapLines 计算真实省略行数（numbered 守卫 + 纯删除 hunk 回退 oldLine）；
// 其余带真实行号时显示起始行号（纯删除 hunk 回退旧行号），无真实行号时显示 "⋯"。
func hunkSeparatorText(shown []items.Hunk, idx int, numbered bool, firstOmitted int) string {
	if idx == 0 && firstOmitted > 0 {
		return locales.ChatOmittedLines(firstOmitted)
	}
	if idx > 0 && idx < len(shown) {
		if gap := items.HunkGapLines(shown[idx-1], shown[idx], numbered); gap > 0 {
			return locales.ChatUnchangedLines(gap)
		}
	}
	if !numbered {
		return "⋯"
	}
	if idx >= 0 && idx < len(shown) {
		if line := hunkFirstLine(shown[idx]); line > 0 {
			return locales.ChatHunkLine(line)
		}
	}
	return "⋯"
}
