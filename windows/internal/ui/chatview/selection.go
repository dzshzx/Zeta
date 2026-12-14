package chatview

import (
	"slices"
	"strings"

	"github.com/dzshzx/Zeta/windows/internal/locales"
	"github.com/dzshzx/Zeta/windows/internal/ui/widget"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/markdown"
	"github.com/egoist/mygo/ui/markdown/parser"
)

type selectionKey struct{}

type selectionAction struct {
	x, y  float32
	parts []ui.SelectedText
	text  string
	used  bool
	block int
}

type formulaSelection struct {
	doc   *parser.Document
	block int
}

// 两个段落即使公式不同，也可能显示为同一串文字和占位符。复用排版所用的文档，
// 在含公式的段落内记下松开鼠标的位置，定位层不接收点击，也不占排版空间。
func (ch *Chat) answerMarkdown(c *ui.Context, source string, streaming bool) ui.Element {
	render := markdown.View
	if streaming {
		render = markdown.Stream
	}
	if ch.Quote == nil {
		return render(c, source, &ch.answer)
	}
	var m formulaSelection
	if strings.Contains(source, `\(`) || strings.Contains(source, "$$") {
		// Options 包含图片缓存和锁，只在构建这条回答时观察公式段落。
		block := ch.answer.Block
		defer func() { ch.answer.Block = block }()
		ch.answer.Block = func(c *ui.Context, d *parser.Document, i int) bool {
			m.doc = d
			if slices.ContainsFunc(d.Inlines(i), func(n parser.Inline) bool { return n.Kind == parser.Math }) {
				box := ui.Box(c.Key("formula-bounds")).Absolute().Left(0).Top(0).Right(0).Bottom(0).IgnoreInput(true)
				if _, _, over := box.PointerPosition(); over {
					m.block = i
				}
			}
			return block(c, d, i)
		}
	}
	md := render(c, source, &ch.answer)
	ch.selectionAction(c, md, m)
	return md
}

// 保留原生 Markdown 的 Ctrl+C 和右键菜单。手指或鼠标松开后把入口放在选区旁边，
// 坐标相对回答保存，滚动时随原文移动，不改变行高，也不跟着指针跑。
func (ch *Chat) selectionAction(c *ui.Context, md ui.Element, math formulaSelection) {
	s := ui.Local(md, selectionKey{}, func() selectionAction { return selectionAction{} })
	if !md.FocusWithin() || md.Selecting() {
		*s = selectionAction{}
		return
	}
	parts := md.SelectedTexts()
	if len(parts) == 0 {
		*s = selectionAction{}
		return
	}
	if !slices.Equal(s.parts, parts) {
		// Shift 加方向键或全选会改变范围，锚点仍留在松开鼠标的位置。
		if len(s.parts) == 0 {
			s.x, s.y, _ = md.PointerPosition()
			s.block = math.block
		}
		s.parts = parts
		s.text = selectedAnswer(parts, math.doc, s.block)
		s.used = false
	}
	if s.used || s.text == "" {
		return
	}
	k := widget.Of(c)
	v := ch.viewport
	b := md.Bounds()
	y := b.Y + s.y
	if y < v.Y || y > v.Y+v.H || v.H < 88 {
		return
	}
	label := locales.ChatQuoteAnswer()
	w, _ := c.MeasureText(0, ui.Span{Text: label, Size: widget.SizeBodyS, Weight: widget.WeightAction})
	const height = 36
	width := w + 54
	left := max(v.X+8, min(b.X+s.x-width/2, v.X+v.W-width-8))
	top := y - height - 18
	if top < v.Y+4 {
		top = y + 18
	}
	ui.Overlay(c, func() {
		btn := ui.ButtonBase(c.Key("quote-selection")).Absolute().Left(left).Top(top).
			Height(height).Width(width).AlignItems(ui.Center).Justify(ui.Center).Gap(6).
			Label(locales.ChatQuoteSelection()).KeepFocus().OnClick(func() {
			s.used = true
			ch.Quote(s.text)
		})
		widget.Shadow(widget.Surface{Shape: widget.ShapePopup, Fill: k.Dialog, Edge: k.PopupEdge}.PaintInteractive(c, btn), k)
		btn.Children(func() {
			ui.Icon(c, widget.IconAsk).Size(16, 16).TextColor(k.Text)
			ui.Text(c, label).FontSize(widget.SizeBodyS).FontWeight(widget.WeightAction).TextColor(k.Text).SingleLine()
		})
	})
}

func selectedAnswer(parts []ui.SelectedText, doc *parser.Document, block int) string {
	var text strings.Builder
	next := 1
	if len(parts) == 1 && block > 0 {
		next = block
	}
	wrote := false
	for _, part := range parts {
		if part.End <= part.Start && part.Text != "" {
			continue
		}
		if wrote {
			text.WriteByte('\n')
		}
		start := runeOffset(part.Text, part.Start)
		end := start + runeOffset(part.Text[start:], part.End-part.Start)
		sel := part.Text[start:end]
		if doc != nil && strings.Contains(sel, "\ufffc") {
			sel, next = selectedMath(doc, next, part.Text, start, end)
		}
		text.WriteString(sel)
		wrote = true
	}
	return text.String()
}

// 行内公式在选区中只占一个字符。按完整段落定位原文，只替换实际选中的公式。
// 使用显示时同一份 Markdown（含公式分隔符），不借用或覆盖系统剪贴板。
func selectedMath(doc *parser.Document, from int, shown string, start, end int) (string, int) {
	for i := from; i < doc.Len(); i++ {
		in := doc.Inlines(i)
		if !slices.ContainsFunc(in, func(n parser.Inline) bool { return n.Kind == parser.Math }) {
			continue
		}
		var plain, quoted strings.Builder
		for _, n := range in {
			var s string
			switch n.Kind {
			case parser.Text, parser.Code, parser.Mention, parser.Reference:
				s = n.Text
			case parser.SoftBreak:
				s = " "
			case parser.LineBreak:
				s = "\n"
			case parser.Math:
				at := plain.Len()
				plain.WriteString("\ufffc")
				if at >= start && at < end {
					quoted.WriteString(doc.Source()[n.Start:n.End])
				}
				continue
			default:
				continue
			}
			at := plain.Len()
			plain.WriteString(s)
			if at < end && plain.Len() > start {
				quoted.WriteString(s[max(0, start-at):min(len(s), end-at)])
			}
		}
		if plain.String() == shown {
			return quoted.String(), i + 1
		}
	}
	return shown[start:end], from
}

// 选区以码位计，找到边界即可复制，短选区不必展开整段文本。
func runeOffset(text string, n int) int {
	for i := range text {
		if n == 0 {
			return i
		}
		n--
	}
	return len(text)
}
