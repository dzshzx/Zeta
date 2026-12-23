package widget

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// DesktopBarHeight 与系统按钮的高度一致。主窗口的菜单栏占据这一行，浮层按窗口实际预留的按钮区域避让。
const DesktopBarHeight = 35

// TitleBarHeight 是对话和各页面自己的顶栏高度。
const TitleBarHeight = 46

// ButtonsGap 是顶栏上的东西离系统按钮至少多远。
const ButtonsGap = 12

// EndInset 是顶栏右边至少空多宽：pad，系统按钮占着右上角时让出按钮再空 ButtonsGap。
func EndInset(pad float32) float32 {
	c := ui.Current()
	if r := c.TitleBar().Get().Right; r > 0 {
		return max(pad, r+ButtonsGap)
	}
	return pad
}

// TitleRow 是全宽页面（如宽屏双栏看板、全宽代码/归档预览）的顶栏，空白处可拖动窗口。
func TitleRow() ui.Element {
	return ui.Row().Style(s.Height(TitleBarHeight), s.Padding(0, 20), s.Gap(10), s.Align(s.Center), s.NoShrink(true)).
		DragWindow()
}

// PageTitleRow 是单栏居中页面的顶栏：外层铺满全宽保持可拖动，内层与 PageColumn 同宽（PageWidth）并左右留 16 DIP，
// 与下方 Card 卡片左右边缘严格齐平。
func PageTitleRow(children func()) {
	ui.Column().Style(s.Width(s.Fill), s.Height(TitleBarHeight), s.NoShrink(true)).DragWindow().Children(func() {
		ui.Row().Style(s.Width(s.Fill), s.MaxWidth(PageWidth), s.Height(TitleBarHeight), s.AlignSelf(s.Center), s.Padding(0, 16), s.Gap(10), s.Align(s.Center)).
			Children(children)
	})
}
