package widget

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// Tooltip 在 anchor 上方显示与 mygo 默认风格一致的提示气泡；extraGap > 0 时额外让出这么多 DIP，
// 避免位于卡片、浮条或底栏顶部内缩区域的按钮在悬停时气泡底边压住容器上边框（翻转到底部时同样生效）。
// 气泡的摆放和上下翻转由框架计算。
func Tooltip(anchor ui.Element, text string, extraGap float32) {
	if text == "" {
		return
	}
	anchor.Tooltip(text)
	if extraGap > 0 {
		t := ui.Untrack(ui.Current().Theme)
		anchor.TooltipPlacement(ui.Placement{Side: ui.SideTop, Align: s.Center, Offset: extraGap + t.Space(1.5)})
		ui.TooltipBase(anchor, text, func(tip ui.Element) {
			t := ui.Untrack(ui.Current().Theme)
			fill, ink := t.Inverse, t.InverseText
			if !fill.IsSet() {
				fill = t.Text
			}
			if !ink.IsSet() {
				ink = t.Background
			}
			TooltipShadow(Surface{Shape: ShapeCompact, Fill: fill}.Paint(tip), Of()).Style(
				s.MaxWidth(t.Space(80)), s.Padding(t.Space(1.25), t.Space(2)),
				s.TextColor(ink), s.FontSize(t.FontSize-1),
			).Children(func() { ui.Text(text) })
		})
	}
}
