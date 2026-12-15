package widget

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// DesktopBarHeight 与系统按钮的高度一致。主窗口的菜单栏占据这一行，只有这里和全屏看图需要避让系统按钮。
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

// TitleRow 和各页的正文左右对齐，空白处可以拖动窗口。
func TitleRow() ui.Element {
	return ui.Row().Style(s.Height(TitleBarHeight), s.Padding(0, 40), s.Gap(10), s.Align(s.Center), s.NoShrink(true)).
		DragWindow()
}
