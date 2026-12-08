package widget

import "github.com/egoist/mygo/ui"

// Tooltip 在 anchor 上方显示与 mygo 默认风格一致的提示气泡；extraGap > 0 时额外让出这么多 DIP，
// 避免位于卡片、浮条或底栏顶部内缩区域的按钮在悬停时气泡底边压住容器上边框（翻转到底部时同样生效）。
// extraGap > 0 时同步绑定当前 anchor（须先完成 Key 设置，且仅用于未另设 Description 的控件）。
func Tooltip(c *ui.Context, anchor ui.Element, text string, extraGap float32) {
	if text == "" {
		return
	}
	if extraGap <= 0 {
		anchor.Tooltip(text)
		return
	}
	anchor.Description(text)
	ui.TooltipBase(c, anchor, func(tip ui.Element) {
		t := c.Theme()
		fill, ink := t.Inverse, t.InverseText
		if fill == ui.Transparent {
			fill = t.Text
		}
		if ink == ui.Transparent {
			ink = t.Background
		}
		Surface{Shape: ShapeCompact, Fill: fill}.Paint(tip).MaxWidth(t.Space(80)).Padding(t.Space(1.25), t.Space(2)).
			TextColor(ink).FontSize(t.FontSize-1).
			Shadow(0, 2, 8, 0, ui.RGBA(0, 0, 0, 0.2)).
			AttachTo(anchor, ui.AnchorTop, ui.AnchorBottom).Margin(0, 0, extraGap+t.Space(1.5), 0).
			Children(func() { ui.Text(c, text) })
	})
}
