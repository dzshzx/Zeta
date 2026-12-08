package widget

import "github.com/egoist/mygo/ui"

// NavItem 是侧栏里的一行入口（新对话、设置、设置里的分类）：34 高、8 的圆角，图标 18（可以没有）、字 14，
// 右边是快捷键提示（可以空，12 淡色）。selected 时是选中的底色，悬停、按下时淡淡一层。返回这一行，点了做什么由调用方 OnClick。
func NavItem(c *ui.Context, icon *ui.SVG, label, hint string, selected bool) ui.Element {
	return NavItemTip(c, icon, label, hint, selected, 0)
}

// NavItemTip 同 NavItem，额外抬高快捷键提示气泡 extraGap DIP，避免位于底栏顶部内缩处时气泡压住分隔线。
func NavItemTip(c *ui.Context, icon *ui.SVG, label, hint string, selected bool, extraGap float32) ui.Element {
	row := navRow(c, icon, label, selected, func() {
		if hint != "" {
			ui.Text(c, hint).FontSize(SizeBodyXS).TextColor(Of(c).Tertiary).SingleLine().Shrink(0)
		}
	})
	if hint != "" {
		tip := label + " (" + hint + ")"
		if extraGap > 0 {
			Tooltip(c, row, tip, extraGap)
		} else {
			row.Tooltip(tip)
		}
	}
	return row
}

func navRow(c *ui.Context, icon *ui.SVG, label string, selected bool, end func()) ui.Element {
	k := Of(c)
	row := ui.ButtonBase(c).Label(label).FillWidth().Height(ControlLG).Padding(0, 10).Gap(10).AlignItems(ui.Center).
		Shrink(0)
	if !row.IsDisabled() {
		row.Cursor(ui.CursorPointer)
	}
	var fill ui.Color
	switch {
	case selected:
		fill = k.Selected
	case !row.IsDisabled() && row.Pressed():
		fill = k.Press
	case !row.IsDisabled() && row.Hovered():
		fill = k.Hover
	}
	Surface{Shape: ShapeControl, Fill: fill}.Paint(row)
	row.Children(func() {
		if icon != nil {
			ui.Icon(c, icon).Size(18, 18).TextColor(k.Text).Shrink(0)
		}
		weight := 0
		if selected {
			weight = Medium
		}
		ui.Text(c, label).FontSize(SizeBodyM).FontWeight(weight).TextColor(k.Text).SingleLine().Ellipsis("…").Grow(1).MinWidth(0)
		if end != nil {
			end()
		}
	})
	return row
}
