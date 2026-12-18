package sessionproto

import (
	"iter"
	"strings"

	"github.com/egoist/mygo/ui/markdown/parser"
)

type markdownTarget struct {
	parser.Inline
	label string
}

// markdownTargets 按原文位置遍历真正的链接和图片。解析器已处理引用定义、转义和代码范围。
// 图片说明内部的链接不单独操作，避免和整张图片的替换范围重叠。
func markdownTargets(text string) iter.Seq[markdownTarget] {
	return func(yield func(markdownTarget) bool) {
		doc := parser.Parse(text)
		for block := range doc.Len() {
			nodes := doc.Inlines(block)
			linkEnd := 0
			for i := 0; i < len(nodes); i++ {
				n := nodes[i]
				if n.Kind != parser.Link && n.Kind != parser.Image {
					continue
				}
				t := markdownTarget{Inline: n}
				if n.Kind == parser.Link {
					// 标签内的自动链接与外层范围重叠，只处理外层。图片仍需单独拆出。
					if i < linkEnd {
						continue
					}
					linkEnd = n.Next
					if !n.Auto {
						t.label = markdownBracketLabel(text, n, nodes[i+1:n.Next], 1)
					}
				} else {
					if i < linkEnd {
						t.label = imageLinkLabel(nodes[i+1 : n.Next])
					}
					i = n.Next - 1
				}
				if !yield(t) {
					return
				}
			}
		}
	}
}

// markdownRewriteTargets 按原文位置遍历需要链接改写的顶层内联节点：
//   - parser.Link（外层链接）
//   - parser.Image（不在链接内的图片/本地音视频）
//   - parser.Code（不在链接/图片内的行内反引号）
//   - parser.Text（不在链接/图片/代码内的纯文本片段，用于识别正文带 :行号 的裸路径）
func markdownRewriteTargets(text string) iter.Seq[markdownTarget] {
	return func(yield func(markdownTarget) bool) {
		doc := parser.Parse(text)
		for block := range doc.Len() {
			nodes := doc.Inlines(block)
			skipUntil := 0
			for i := 0; i < len(nodes); i++ {
				if i < skipUntil {
					continue
				}
				n := nodes[i]
				switch n.Kind {
				case parser.Link:
					skipUntil = n.Next
					t := markdownTarget{Inline: n}
					if !n.Auto {
						t.label = markdownBracketLabel(text, n, nodes[i+1:n.Next], 1)
					}
					if !yield(t) {
						return
					}
				case parser.Image:
					skipUntil = n.Next
					t := markdownTarget{Inline: n, label: markdownBracketLabel(text, n, nodes[i+1:n.Next], 2)}
					if !yield(t) {
						return
					}
				case parser.Code, parser.Text:
					if !yield(markdownTarget{Inline: n}) {
						return
					}
				}
			}
		}
	}
}

// markdownLinkTargets 仅遍历不在其他链接或图片内部的顶层 parser.Link 节点，
// 供仅关心会话链接提取/改写的场景跳过无关的 Text/Code/Image 节点收集。
func markdownLinkTargets(text string, needLabel bool) iter.Seq[markdownTarget] {
	return func(yield func(markdownTarget) bool) {
		doc := parser.Parse(text)
		for block := range doc.Len() {
			nodes := doc.Inlines(block)
			skipUntil := 0
			for i := 0; i < len(nodes); i++ {
				if i < skipUntil {
					continue
				}
				n := nodes[i]
				switch n.Kind {
				case parser.Link:
					skipUntil = n.Next
					t := markdownTarget{Inline: n}
					if needLabel && !n.Auto {
						t.label = markdownBracketLabel(text, n, nodes[i+1:n.Next], 1)
					}
					if !yield(t) {
						return
					}
				case parser.Image:
					skipUntil = n.Next
				}
			}
		}
	}
}

// markdownBracketLabel 提取链接 [label](...)（offset=1）或图片 ![alt](...)（offset=2）方括号内未经转义的原始切片。
// 标签可能含其他方括号或样式，最后一个子节点的末尾才是标签的结束位置。
func markdownBracketLabel(text string, n parser.Inline, children []parser.Inline, offset int) string {
	start := n.Start + offset
	end := start
	for _, child := range children {
		end = max(end, child.End)
	}
	if start > end || end >= n.End || end >= len(text) || text[end] != ']' {
		return ""
	}
	return text[start:end]
}

// 拆图后把说明作为外层链接的文字，避免说明中的链接和图片变成新的可点击目标。
func imageLinkLabel(children []parser.Inline) string {
	var b strings.Builder
	for _, n := range children {
		switch n.Kind {
		case parser.SoftBreak, parser.LineBreak:
			b.WriteByte(' ')
		case parser.Text, parser.Code, parser.Math, parser.Mention, parser.Reference:
			b.WriteString(n.Text)
		}
	}
	return labelEscaper.Replace(b.String())
}

var labelEscaper = strings.NewReplacer(
	"\\", "\\\\", "[", "\\[", "]", "\\]", "*", "\\*", "_", "\\_", "`", "\\`", "<", "&lt;", ">", "&gt;", "&", "&amp;",
)
