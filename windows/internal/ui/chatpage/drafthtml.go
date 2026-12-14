package chatpage

import (
	"strings"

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
		if widget.LongText(plain) {
			return richtext.Text{}, false
		} // 长表格会在输入框里折叠，无需再逐格排版。
		return clipboardTable(plain), false
	}
	// 仅给语法上色的网页不能替换编辑器提供的空白和缩进。
	if !empty && !hasDraftFormatting(t) {
		return richtext.Text{}, false
	}
	return t, false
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
	n := strings.Count(lines[0], "\t")
	if n == 0 || len(lines) < 2 {
		return richtext.Text{}
	}
	columns := strings.Repeat("-", n+1)
	rows := make([]richtext.Paragraph, len(lines))
	for i, line := range lines {
		if strings.Count(line, "\t") != n {
			return richtext.Text{}
		}
		rows[i] = richtext.Paragraph{Style: richtext.ParagraphStyle{Columns: columns, Row: richtext.BodyRow}, Runs: []richtext.Run{{Text: line}}}
	}
	rows[0].Style.Row = richtext.HeaderRow
	return richtext.TextOf(rows...)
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
