package chatview

import (
	"slices"
	"strings"

	"github.com/dzshzx/Zeta/windows/internal/locales"
	"github.com/dzshzx/Zeta/windows/internal/ui/widget"
	"github.com/egoist/mygo/ui"
)

type selectionKey struct{}

type selectionAction struct {
	x, y  float32
	parts []ui.SelectedText
	text  string
	used  bool
}

// 保留原生 Markdown 的 Ctrl+C 和右键菜单。手指或鼠标松开后把入口放在选区旁边，
// 坐标相对回答保存，滚动时随原文移动，不改变行高，也不跟着指针跑。
func (ch *Chat) selectionAction(c *ui.Context, md ui.Element) {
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
		}
		s.parts = parts
		s.text = selectedAnswer(parts)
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

func selectedAnswer(parts []ui.SelectedText) string {
	var text strings.Builder
	for _, part := range parts {
		if part.End <= part.Start {
			continue
		}
		if text.Len() > 0 {
			text.WriteByte('\n')
		}
		start := runeOffset(part.Text, part.Start)
		end := start + runeOffset(part.Text[start:], part.End-part.Start)
		text.WriteString(part.Text[start:end])
	}
	return strings.Trim(text.String(), "\r\n")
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
