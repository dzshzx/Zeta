package chatpage

import (
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/dzshzx/Zeta/windows/internal/ui/widget"
	"github.com/egoist/mygo/ui/richtext"
	"golang.org/x/net/html"
)

// 浏览器和办公软件常把选区同时放成 HTML、纯文本和一张预览图。
// 仅复制图片时使用系统提供的位图，不下载网页里的图片，也不把隐藏文字带入草稿。
func readDraftHTML(markup, plain string) (richtext.Text, bool) {
	empty := strings.TrimSpace(plain) == ""
	if markup == "" || len(markup) > maxClipboardHTML {
		return richtext.Text{}, empty
	}
	root, err := html.Parse(strings.NewReader(markup))
	if err != nil {
		return richtext.Text{}, empty
	}
	var media, table bool
	var clean func(*html.Node)
	clean = func(parent *html.Node) {
		for n := parent.FirstChild; n != nil; {
			next := n.NextSibling
			if n.Type == html.ElementNode {
				switch {
				case hiddenNode(n):
					parent.RemoveChild(n)
				case n.Data == "img" || n.Data == "svg" || n.Data == "video" || n.Data == "canvas":
					media = true
					parent.RemoveChild(n)
				default:
					table = table || n.Data == "table"
					clean(n)
				}
			}
			n = next
		}
	}
	clean(root)
	var b strings.Builder
	if err := html.Render(&b, root); err != nil {
		return richtext.Text{}, empty
	}
	t := richtext.ParseHTML(b.String())
	if t.Len() == 0 || strings.TrimSpace(t.String()) == "" {
		return richtext.Text{}, media || empty
	}
	// 从电子表格复制时，制表符比 HTML 的空白更可靠。带合并单元格等不规则选区保留原文。
	if table && !empty {
		// 长表格会在输入框里折叠，无需再逐格排版。
		if widget.LongText(plain) {
			return richtext.Text{}, false
		}
		if cells := clipboardTable(plain); cells.Len() > 0 {
			return cells, false
		}
		return mixedClipboardTable(t, plain), false
	}
	// 仅给语法上色的网页不能替换编辑器提供的空白和缩进。
	if !empty && !hasDraftFormatting(t) {
		return richtext.Text{}, false
	}
	return clipboardSpacing(t, plain), false
}

// 只有两种格式的文字逐词一致时，才把 HTML 合并的空白换回原来的空格、制表符与换行。
// 直接使用 HTML 的正文能保留列表与链接，也不会从不同的纯文本版本带入隐藏文字。
func clipboardSpacing(t richtext.Text, plain string) richtext.Text {
	if plain == "" || widget.LongText(plain) {
		return t
	}
	shown, raw := t.String(), pasteLines(plain)
	if shown == raw {
		return t
	}
	words := strings.Fields(shown)
	if !slices.Equal(words, strings.Fields(raw)) {
		return t
	}
	at := 0
	for i := 0; i <= len(words); i++ {
		gap, want, word := shown, raw, ""
		if i < len(words) {
			word = words[i]
			gap, shown, _ = strings.Cut(shown, word)
			want, raw, _ = strings.Cut(raw, word)
		}
		if gap != want {
			var attrs richtext.Attributes
			if gap != "" {
				attrs = t.AttributesAt(at)
			}
			t = t.ReplaceString(at, at+utf8.RuneCountInString(gap), want, attrs)
		}
		at += utf8.RuneCountInString(want) + utf8.RuneCountInString(word)
	}
	return t
}

func hiddenNode(n *html.Node) bool {
	switch n.Data {
	case "script", "style", "title", "template", "noscript", "iframe", "object":
		return true
	}
	for i, attr := range n.Attr {
		switch attr.Key {
		case "hidden":
			return true
		case "aria-hidden":
			if strings.EqualFold(attr.Val, "true") {
				return true
			}
		case "style":
			for decl := range strings.SplitSeq(strings.ToLower(attr.Val), ";") {
				k, v, _ := strings.Cut(decl, ":")
				k, v = strings.TrimSpace(k), strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(v), "!important"))
				if k == "display" && v == "none" || k == "visibility" && v == "hidden" || k == "opacity" && v == "0" {
					return true
				}
			}
		case "href":
			if !webAddress(attr.Val) {
				n.Attr[i].Val = ""
			}
		}
	}
	return false
}

func hasDraftFormatting(t richtext.Text) bool {
	for _, p := range t.Paragraphs() {
		if p.Style.Heading != 0 || p.Style.Quote || p.Style.CodeBlock || p.Style.List != richtext.NoList {
			return true
		}
		for _, r := range p.Runs {
			a := r.Attributes
			if formattedRun(a) {
				return true
			}
		}
	}
	return false
}

// 只把同时带有表格标记、且各行列数一致的单元格选区排成表格，代码中的制表符不触发转换。
func clipboardTable(plain string) richtext.Text {
	lines := strings.Split(strings.TrimSuffix(pasteLines(plain), "\n"), "\n")
	columns := tableColumns(lines)
	if columns == "" {
		return richtext.Text{}
	}
	rows := make([]richtext.Paragraph, len(lines))
	for i, line := range lines {
		rows[i].Runs = []richtext.Run{{Text: line}}
	}
	markTable(rows, columns)
	return richtext.TextOf(rows...)
}

func tableColumns(lines []string) string {
	if len(lines) < 2 {
		return ""
	}
	n := strings.Count(lines[0], "\t")
	if n == 0 {
		return ""
	}
	for _, line := range lines[1:] {
		if strings.Count(line, "\t") != n {
			return ""
		}
	}
	return strings.Repeat("-", n+1)
}

func markTable(rows []richtext.Paragraph, columns string) {
	for i := range rows {
		rows[i].Style = richtext.ParagraphStyle{Columns: columns, Row: richtext.BodyRow}
	}
	rows[0].Style.Row = richtext.HeaderRow
}

// 表格前后还有正文时，先用纯文本还原 HTML 合并的制表符，再只标记列数一致的连续行。
func mixedClipboardTable(t richtext.Text, plain string) richtext.Text {
	raw := pasteLines(plain)
	if !strings.Contains(raw, "\t") {
		return richtext.Text{}
	}
	t = clipboardSpacing(t, raw)
	if t.String() != raw {
		return richtext.Text{}
	}
	var paragraphs []richtext.Paragraph
	for _, p := range t.Paragraphs() {
		paragraphs = append(paragraphs, p)
	}
	lines := strings.Split(raw, "\n")
	found := false
	for i := 0; i < len(lines); {
		if paragraphs[i].Style.CodeBlock || !strings.Contains(lines[i], "\t") {
			i++
			continue
		}
		start := i
		for i < len(lines) && !paragraphs[i].Style.CodeBlock && strings.Contains(lines[i], "\t") {
			i++
		}
		if columns := tableColumns(lines[start:i]); columns != "" {
			markTable(paragraphs[start:i], columns)
			found = true
		}
	}
	if !found {
		return richtext.Text{}
	}
	return richtext.TextOf(paragraphs...)
}

// 支持表格的目标应用读取 HTML。编辑器和终端读取由制表符分隔的原文。
func tableHTML(text string) string {
	var out strings.Builder
	out.WriteString("<table>")
	for line := range strings.SplitSeq(text, "\n") {
		out.WriteString("<tr>")
		for cell := range strings.SplitSeq(line, "\t") {
			out.WriteString("<td>")
			out.WriteString(html.EscapeString(cell))
			out.WriteString("</td>")
		}
		out.WriteString("</tr>")
	}
	out.WriteString("</table>")
	return out.String()
}

// mygo 的默认 HTML 把表格导出为普通段落，浏览器会把列之间的制表符合并成一个空格。
func mixedTableHTML(t richtext.Text) string {
	var out strings.Builder
	var group []richtext.Paragraph
	flush := func() {
		if len(group) == 0 {
			return
		}
		part := richtext.TextOf(group...)
		if group[0].Style.Row != richtext.NoRow {
			out.WriteString(tableHTML(part.String()))
		} else {
			out.WriteString(strings.TrimPrefix(part.HTML(), `<meta charset="utf-8">`))
		}
		group = group[:0]
	}
	out.WriteString(`<meta charset="utf-8">`)
	for _, p := range t.Paragraphs() {
		if len(group) > 0 && (p.Style.Row == richtext.HeaderRow || (p.Style.Row == richtext.NoRow) != (group[0].Style.Row == richtext.NoRow)) {
			flush()
		}
		group = append(group, p)
	}
	flush()
	return out.String()
}
