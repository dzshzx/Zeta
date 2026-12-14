package chatpage

import (
	"strings"

	"github.com/egoist/mygo/ui/richtext"
)

// 引用作为一个可撤销的编辑插入。保留原有的文字和附件，即使草稿里有选区也不覆盖。
// 引用各行都是独立段落，光标落在它后面的普通段落，接着打字不会继续引用。
func (p *chatPane) quoteReply(text string) {
	text = strings.Trim(strings.ReplaceAll(text, "\r\n", "\n"), "\r\n")
	if strings.TrimSpace(text) == "" {
		return
	}
	if p.find.open {
		p.closeFind()
	}
	p.syncDraft()
	d := &p.input.doc
	t := d.Text()
	_, at := selected(d)
	start, end := t.ParagraphRange(at)
	// 光标在表格或围栏代码中时，接在整组后面，避免把原来的块拆成两半。
	if st := t.ParagraphStyleAt(at); st.CodeBlock || st.Row != richtext.NoRow {
		for end < t.Len() && sameBlock(st, t.ParagraphStyleAt(end+1)) {
			_, end = t.ParagraphRange(end + 1)
		}
		at = end
	}
	var paragraphs []richtext.Paragraph
	if at > start {
		paragraphs = append(paragraphs, richtext.Paragraph{})
	}
	for line := range strings.SplitSeq(text, "\n") {
		paragraphs = append(paragraphs, quoteParagraph(line))
	}
	paragraphs = append(paragraphs, richtext.Paragraph{})
	suffix := at < end
	if suffix {
		paragraphs = append(paragraphs, richtext.Paragraph{})
	}
	block := richtext.TextOf(paragraphs...)
	next := at + block.Len()
	if suffix {
		next--
	}
	d.Edit(func(e *richtext.Edit) {
		e.Replace(at, at, block)
		e.FormatParagraphs(next, next, func(style *richtext.ParagraphStyle) { *style = richtext.ParagraphStyle{} })
		e.Select(next, next)
	})
	d.SetTypingAttributes(richtext.Attributes{})
	p.syncDraft()
	p.caret.restore()
}

func quoteParagraph(text string) richtext.Paragraph {
	return richtext.Paragraph{Style: richtext.ParagraphStyle{Quote: true, QuoteDepth: 1}, Runs: []richtext.Run{{Text: text}}}
}

// 编辑器逐段存储换行。标准 Markdown 允许紧接着的正文延续上一行引用，
// 恢复 Zeta 的草稿时则要让追问从新行开始，保留引用和粘贴内容原本的空行。
func draftByLine(s string) (richtext.Text, bool) {
	if !strings.HasPrefix(s, "> ") && !strings.Contains(s, "\n> ") && !strings.Contains(s, "\n\n") {
		return richtext.Text{}, false
	}
	if strings.Contains(s, "```") || strings.Contains(s, "~~~") {
		return richtext.Text{}, false
	}
	var paragraphs []richtext.Paragraph
	for line := range strings.SplitSeq(s, "\n") {
		if body, ok := strings.CutPrefix(line, "> "); ok {
			paragraphs = append(paragraphs, quoteParagraph(body))
			continue
		}
		if strings.ContainsAny(line, "#*`[~_-") {
			t := parseDraftMarkdown(line)
			if t.ParagraphCount() == 1 && promptText(t) == line {
				for _, p := range t.Paragraphs() {
					paragraphs = append(paragraphs, p)
				}
				continue
			}
		}
		paragraphs = append(paragraphs, richtext.Paragraph{Runs: []richtext.Run{{Text: line}}})
	}
	t := richtext.TextOf(paragraphs...)
	return t, promptText(t) == s
}
