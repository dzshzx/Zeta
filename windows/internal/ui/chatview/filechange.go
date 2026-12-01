package chatview

import (
	"fmt"
	"strings"
	"unicode/utf8"

	"github.com/dzshzx/Zeta/hub/chat/items"
	"github.com/dzshzx/Zeta/windows/internal/locales"
	"github.com/egoist/mygo/ui/editor"
)

// changeKind 是一次改文件的方式。
type changeKind int

const (
	editChange      changeKind = iota // 改了其中几处
	createChange                      // 新建（或还不知道是不是新建的 Write）
	overwriteChange                   // 整份重写已有的文件
)

// fileChange 是一次改文件的工具调用改了什么。
type fileChange struct {
	path  string
	kind  changeKind
	hunks []items.Hunk
	// numbered：行号是文件里的真实行号；核心只按新旧字符串对比出来的不知道在第几行，不显示行号。
	numbered bool
	// truncated：核心截断过过长的参数，对比只到截断处。
	truncated bool
	// replaceAll：文件里所有相同的片段都换了。
	replaceAll bool
}

// counts 是增、删的行数和对比的总行数。
func (f *fileChange) counts() (added, removed, total int) {
	for _, h := range f.hunks {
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

// label 是改动方式的说明；普通的改动没有。
func (f *fileChange) label() string {
	switch {
	case f.kind == createChange:
		return locales.ChatNewFile()
	case f.kind == overwriteChange:
		return locales.ChatRewritten()
	case f.replaceAll:
		return locales.ChatReplaceAll()
	}
	return ""
}

// changeOf 是一步改文件的工具调用画成什么：照核心下发的改动（items.Step 的 Patch）画，核心按工具名和参数算好，
// 这里不认工具名。不是改文件的一步、没改成的（核心不给 Patch，照普通步骤显示报错）返回 nil。
func changeOf(s items.Step) *fileChange {
	p := s.Patch
	if p == nil {
		return nil
	}
	kind := editChange
	switch {
	case p.Created:
		kind = createChange
	case p.Overwrite:
		kind = overwriteChange
	}
	return &fileChange{path: p.Path, kind: kind, hunks: p.Hunks, numbered: p.Numbered, truncated: p.Truncated, replaceAll: p.ReplaceAll}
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
