package chatpage

import (
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/dzshzx/Zeta/windows/internal/ui/widget"
	"github.com/egoist/mygo/ui/richtext"
)

// 草稿也可能来自撤回、发送失败或以前保存的纯文本。只有能原样写回的 Markdown 才恢复格式。
func restoreDraftText(s string) richtext.Text {
	if len(s) < maxClipboardHTML && strings.ContainsAny(s, "#*`[>~-_") {
		t := parseDraftMarkdown(s)
		if promptText(t) == s {
			return t
		}
		if lines, ok := draftByLine(s); ok {
			return lines
		}
	}
	return richtext.NewText(s)
}

// 图片地址保留为可编辑的 Markdown，不下载图片，也不用编辑器的对象占位符替代它。
func parseDraftMarkdown(s string) richtext.Text {
	t := richtext.ParseMarkdown(s)
	if !strings.Contains(s, "![") {
		return t
	}
	delta := 0
	for at, r := range t.Runs(0, t.Len()) {
		if r.Attributes.Attachment == nil {
			continue
		}
		raw := richtext.TextOf(richtext.Paragraph{Runs: []richtext.Run{r}}).Markdown()
		n := utf8.RuneCountInString(r.Text)
		t = t.ReplaceString(at+delta, at+delta+n, raw, richtext.Attributes{})
		delta += utf8.RuneCountInString(raw) - n
	}
	return t
}

// 消息气泡与输入框采用同一份格式判断。可以无损还原的才排版，
// 路径、日志和需要逐字显示的例子仍按原文显示、查找和复制。
func formattedDraft(s string) richtext.Text {
	t := restoreDraftText(s)
	if t.String() == s {
		return richtext.Text{}
	}
	return t
}

func promptText(t richtext.Text) string {
	return draftText(t, false)
}

// 输入框的段落之间只有一个换行。代码块和表格成组导出，保证围栏和列连续。
// 其余段落只转换有样式的文字，保留相邻路径里的反斜杠、下划线和空行。
func draftText(t richtext.Text, copying bool) string {
	if t.Len() == 0 {
		return ""
	}
	var out strings.Builder
	var group []richtext.Paragraph
	var list draftList
	flush := func() {
		if len(group) > 0 {
			out.WriteString(richtext.TextOf(group...).Markdown())
			group = group[:0]
		}
	}
	for start, p := range t.Paragraphs() {
		st := p.Style
		if len(group) > 0 && !sameBlock(group[len(group)-1].Style, st) {
			flush()
		}
		if start != 0 && len(group) == 0 {
			out.WriteByte('\n')
		}
		for i, r := range p.Runs {
			a := r.Attributes
			if a.Attachment != nil {
				if pasted, ok := a.Attachment.Data.(string); ok {
					p.Runs[i] = richtext.Run{Text: pasted}
					continue
				}
			}
			if copying {
				a = richtext.Attributes{Link: a.Link}
			}
			if a.Link == r.Text || strings.HasPrefix(a.Link, pasteLinkPrefix) {
				a.Link = ""
			}
			p.Runs[i].Attributes = a
		}
		if st.List == richtext.NoList {
			list.numbers = list.numbers[:0]
		}
		if st.CodeBlock || st.Row != richtext.NoRow {
			group = append(group, p)
			continue
		}
		if !copying {
			if st.Quote {
				out.WriteString(strings.Repeat("> ", max(1, st.QuoteDepth)))
			}
			if st.Heading > 0 {
				out.WriteString(strings.Repeat("#", st.Heading) + " ")
			}
		}
		if st.List != richtext.NoList {
			list.writeMarker(&out, st)
		}
		writeRuns(&out, p.Runs)
	}
	flush()
	return out.String()
}

func sameBlock(a, b richtext.ParagraphStyle) bool {
	return a.CodeBlock && b.CodeBlock || a.Row != richtext.NoRow && b.Row != richtext.NoRow
}

// 只生成列表标记，项目正文沿用普通段落的写法。直接导出整个列表会转义文件路径。
type draftList struct{ numbers []int }

func (list *draftList) writeMarker(out *strings.Builder, s richtext.ParagraphStyle) {
	for len(list.numbers) <= s.Indent {
		list.numbers = append(list.numbers, 0)
	}
	list.numbers = list.numbers[:s.Indent+1]
	out.WriteString(strings.Repeat("    ", s.Indent))
	if s.List == richtext.Numbers {
		list.numbers[s.Indent]++
		out.WriteString(strconv.Itoa(list.numbers[s.Indent]) + ". ")
		return
	}
	list.numbers[s.Indent] = 0
	out.WriteString("- ")
	if s.List == richtext.Tasks {
		if s.Checked {
			out.WriteString("[x] ")
		} else {
			out.WriteString("[ ] ")
		}
	}
}

func writeRuns(out *strings.Builder, runs []richtext.Run) {
	for i := 0; i < len(runs); {
		if !formattedRun(runs[i].Attributes) {
			out.WriteString(runs[i].Text)
			i++
			continue
		}
		start := i
		for i < len(runs) && formattedRun(runs[i].Attributes) {
			i++
		}
		// 标点与相邻的字决定强调标记能否成立。只借两侧各一个字供 mygo 判断，
		// 避免整段导出时把相邻的路径和日志也转义。
		var left, right string
		if start > 0 {
			r, _ := utf8.DecodeLastRuneInString(runs[start-1].Text)
			left = wordBoundary(r)
		}
		if i < len(runs) {
			r, _ := utf8.DecodeRuneInString(runs[i].Text)
			right = wordBoundary(r)
		}
		part := runs[start:i:i]
		if left != "" {
			part = append([]richtext.Run{{Text: left}}, part...)
		}
		if right != "" {
			part = append(part, richtext.Run{Text: right})
		}
		md := richtext.TextOf(richtext.Paragraph{Runs: part}).Markdown()
		out.WriteString(strings.TrimSuffix(strings.TrimPrefix(md, left), right))
	}
}

func wordBoundary(r rune) string {
	if unicode.IsSpace(r) || unicode.IsPunct(r) || unicode.IsSymbol(r) {
		return ""
	}
	return string(r)
}

func formattedRun(a richtext.Attributes) bool {
	return a.Link != "" || a.Code || a.Weight >= widget.WeightMarkdownHeading || a.Italic || a.Strikethrough || a.Underline
}
