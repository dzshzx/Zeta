package chatview

import (
	"slices"
	"strings"

	"github.com/dzshzx/Zeta/windows/internal/locales"
	"github.com/dzshzx/Zeta/windows/internal/ui/viewstate"
	"github.com/dzshzx/Zeta/windows/internal/ui/widget"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/transfer"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/markdown"
)

// 共用 mygo 的选区导出，原生复制与引用都能取到公式和代码原文。正文仍交给拖选滚动容器。
func (ch *Chat) answerContent(build func() ui.Element) {
	ch.selectableContent(func() ui.Element {
		port := ui.Column().Style(s.Width(s.Fill)).Selectable().CopyData(markdown.CopyData)
		copyMD := func() { CopyMarkdown(markdown.CopyMarkdown(port.SelectedTexts())) }
		port.ContextMenu(func(m *ui.Menu) {
			m.EditItems()
			m.Item(locales.ComposerCopyMarkdown()).OnClick(copyMD)
		}).OnKey(func(k ui.KeyEvent) bool {
			if k.Mods == ui.Cmd|ui.Shift && k.Key == ui.KeyC {
				copyMD()
				return true
			}
			return false
		})
		var body ui.Element
		port.Children(func() { body = build() })
		ch.selectionAction(port, body)
		return port
	})
}

func selectedAnswer(parts []ui.SelectedText) string {
	// 单段普通文字只需切出所选范围，不必生成另外两种剪贴板格式。公式对象、链接图标及其连接符由 Markdown 视图还原。
	if len(parts) == 1 {
		p := parts[0]
		if p.End <= p.Start {
			return ""
		}
		start := runeOffset(p.Text, p.Start)
		end := start + runeOffset(p.Text[start:], p.End-p.Start)
		if text := p.Text[start:end]; !strings.ContainsAny(text, "\uFFFC\u2060") {
			return text
		}
	}
	// 空段落保留换行。局部选区里只有光标、没有选中文字的那一段不增加空行。
	if slices.ContainsFunc(parts, emptySelection) {
		parts = slices.DeleteFunc(slices.Clone(parts), emptySelection)
	}
	b, _ := markdown.CopyData(parts).Read(transfer.Text)
	return string(b)
}

func runeOffset(text string, n int) int {
	for i := range text {
		if n == 0 {
			return i
		}
		n--
	}
	return len(text)
}

func emptySelection(p ui.SelectedText) bool { return p.Start == p.End && p.Text != "" }

// 选完文字才显示追问入口。锚点跟着正文滚动，引用时读取最新选区，键盘扩选后也一样。
func (ch *Chat) selectionAction(port, body ui.Element) {
	type point struct{ x, y float32 }
	at := ui.NewSignal(point{})
	port.ObserveInput(func(ev ui.InputEvent) {
		if ev.Kind == ui.InputPointerUp && !ev.Canceled {
			// 松手时 port 可能只是临时视口。把指针位置换算到正文内，恢复全高后锚点不变。
			v, b := port.Bounds(), body.Bounds()
			at.Set(point{v.X + ev.X - b.X, v.Y + ev.Y - b.Y})
		}
	})
	k := widget.Of()
	label := locales.ChatQuoteAnswer()
	layout := ui.Current().ShapeText(label, s.Of(s.FontSize(widget.SizeBodyS), s.FontWeight(s.Weight(widget.WeightAction))), 0)
	const height = 36
	width := layout.Width + 54
	active := viewstate.Bind(func() bool { return ch.Quote != nil })
	hasSelection := ui.NewMemo(func() bool {
		return !port.Selecting() && len(port.SelectedTexts()) > 0
	})
	position := ui.NewMemo(func() point {
		if !active() || !port.FocusWithin() || !hasSelection.Get() || ch.list == nil {
			return point{}
		}
		ch.scroll.Y()
		ch.list.Size().Get()
		p := at.Get()
		v := ch.viewportBounds()
		b := body.Bounds()
		y := b.Y + p.y
		if y < v.Y || y > v.Y+v.H || v.H < 88 {
			return point{}
		}
		left := max(v.X+8, min(b.X+p.x-width/2, v.X+v.W-width-8))
		top := y - height - 18
		if top < v.Y+4 {
			top = y + 18
		}
		return point{left, top}
	})
	ui.Show(func() bool { return position.Get() != (point{}) }, func() {
		ui.Overlay(func() {
			btn := ui.ButtonBase().Style(s.Position(s.Absolute),
				s.Left(func() s.Length { return s.Px(position.Get().x) }),
				s.Top(func() s.Length { return s.Px(position.Get().y) }),
				s.Width(width), s.Height(height), s.Align(s.Center), s.Justify(s.Center), s.Gap(6)).
				Label(locales.ChatQuoteSelection()).KeepFocus().OnClick(viewstate.Action(func() {
				if ch.Quote != nil {
					if text := selectedAnswer(port.SelectedTexts()); strings.TrimSpace(text) != "" {
						ch.Quote(text)
					}
				}
			}))
			widget.Shadow(widget.Surface{Shape: widget.ShapePopup, Fill: k.Dialog, Edge: k.PopupEdge}.PaintInteractive(btn), k).Children(func() {
				ui.Icon(widget.IconAsk).Style(s.Width(16), s.Height(16), s.TextColor(k.Text))
				ui.Text(label).Style(s.FontSize(widget.SizeBodyS), s.FontWeight(s.Weight(widget.WeightAction)), s.TextColor(k.Text))
			})
		})
	})
}
