package widget

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// NavItem 是侧栏里的一行入口（新对话、设置、设置里的分类）：34 高、8 的圆角，图标 18（可以没有）、字 14，
// 右边是快捷键提示（可以空，12 淡色）。selected 时是选中的底色，悬停、按下时淡淡一层。返回这一行，点了做什么由调用方 OnClick。
func NavItem(icon *ui.SVG, label, hint string, selected bool) ui.Element {
	return NavItemTip(icon, label, hint, selected, 0)
}

// NavItemTip 同 NavItem，额外抬高快捷键提示气泡 extraGap DIP，避免位于底栏顶部内缩处时气泡压住分隔线。
func NavItemTip(icon *ui.SVG, label, hint string, selected bool, extraGap float32) ui.Element {
	row := navRow(icon, label, selected, func() {
		if hint != "" {
			ui.Text(hint).Style(s.FontSize(SizeBodyXS), s.TextColor(Of().Tertiary), s.SingleLine(true), s.NoShrink(true))
		}
	})
	if hint != "" {
		Tooltip(row, label+" ("+hint+")", extraGap)
	}
	return row
}

func navRow(icon *ui.SVG, label string, selected bool, end func()) ui.Element {
	k := Of()
	row := ui.ButtonBase().Label(label).Style(s.Width(s.Fill), s.Height(ControlLG), s.Padding(0, 10), s.Gap(10), s.Align(s.Center), s.NoShrink(true))
	if selected {
		row.Style(s.Cursor(s.CursorPointer), s.Disabled(s.Cursor(s.CursorDefault)))
		Surface{Shape: ShapeControl, Fill: k.Selected, Edge: k.Divider}.Paint(row)
	} else {
		Surface{Shape: ShapeControl}.PaintSidebarInteractive(row)
	}
	row.Children(func() {
		if icon != nil {
			ui.Icon(icon).Style(s.Width(18), s.Height(18), s.TextColor(k.Text), s.NoShrink(true))
		}
		t := ui.Text(label).Style(s.FontSize(SizeBodyM), s.TextColor(k.Text), s.SingleLine(true), s.Ellipsis("…"), s.Grow(1), s.MinWidth(0))
		if selected {
			t.Style(s.FontWeight(s.Weight(WeightSelected)))
		}
		if end != nil {
			end()
		}
	})
	return row
}

// SidebarAction 让按钮与菜单触发器共用左栏项目行的高度和图文起点。
func SidebarAction(button ui.Element, icon *ui.SVG, label string) ui.Element {
	k := Of()
	button.Label(label).Style(s.Width(s.Fill), s.Height(31), s.NoShrink(true), s.Padding(0, 8), s.Gap(7), s.Align(s.Center))
	Surface{Shape: ShapeRow}.PaintSidebarInteractive(button).Children(func() {
		ui.Icon(icon).Style(s.Width(17), s.Height(17), s.TextColor(k.Secondary), s.NoShrink(true))
		ui.Text(label).Style(s.FontSize(SizeBodyM), s.TextColor(k.Secondary), s.SingleLine(true), s.MinWidth(0), s.Grow(1), s.Ellipsis("…"))
	})
	return button
}
