package chatpage

import (
	"strings"

	"github.com/egoist/mygo/ui/richtext"
)

// 只有逐字打完的三个反引号才切换代码块。粘贴、恢复草稿和撤销都保留原来的围栏。
func typedFence(d *richtext.Document, before, after string) bool {
	const fence = "```"
	if len(after) != len(before)+1 || !strings.Contains(after, fence) {
		return false
	}
	a, b := d.Selection()
	t := d.Text()
	if a != b || b < 3 {
		return false
	}
	start, end := t.ParagraphRange(b)
	st := t.ParagraphStyleAt(b)
	if b != end || b-start < 3 || st.CodeBlock && b-start != 3 || st.List != richtext.NoList || st.Heading > 0 || st.Quote || st.Row != richtext.NoRow || t.Slice(b-3, b).String() != fence {
		return false
	}
	d.Edit(func(e *richtext.Edit) {
		at := b - 3
		sep := ""
		if start != at {
			sep = "\n"
		}
		e.ReplaceString(at, b, sep, richtext.Attributes{})
		at += len(sep)
		e.FormatParagraphs(at, at, func(s *richtext.ParagraphStyle) { *s = richtext.ParagraphStyle{CodeBlock: !st.CodeBlock} })
		e.Select(at, at)
	})
	return true
}

// 一段连续的代码在原生编辑器里是多行同样式的段落。
func selectedCode(d *richtext.Document) (from, to int, ok bool) {
	a, b := selected(d)
	t := d.Text()
	if !t.ParagraphStyleAt(a).CodeBlock {
		return 0, 0, false
	}
	from, to = t.ParagraphRange(a)
	for from > 0 && t.ParagraphStyleAt(from-1).CodeBlock {
		from, _ = t.ParagraphRange(from - 1)
	}
	for to < t.Len() && t.ParagraphStyleAt(to+1).CodeBlock {
		_, to = t.ParagraphRange(to + 1)
	}
	return from, to, b <= to
}

// 在代码块里第一次全选只选代码，再按一次才选整个草稿。
func selectDraftCode(d *richtext.Document) bool {
	from, to, ok := selectedCode(d)
	if !ok {
		return false
	}
	if a, b := selected(d); a == from && b == to {
		return false
	}
	d.SetSelection(from, to)
	return true
}

func exitDraftCode(d *richtext.Document) bool {
	_, end, ok := selectedCode(d)
	if !ok {
		return false
	}
	d.Edit(func(e *richtext.Edit) {
		e.ReplaceString(end, end, "\n", richtext.Attributes{})
		e.FormatParagraphs(end+1, end+1, func(s *richtext.ParagraphStyle) { *s = richtext.ParagraphStyle{} })
		e.Select(end+1, end+1)
	})
	return true
}
