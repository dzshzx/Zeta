package widget

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// FoldChevron 随折叠状态旋转箭头，收起时朝右，展开时朝下。
func FoldChevron(open func() bool, size float32) ui.Element {
	return ui.Icon(IconForward).Style(s.Width(size), s.Height(size), s.TextColor(Of().Tertiary), s.NoShrink(true),
		s.Rotate(func() float32 {
			if open() {
				return 90
			}
			return 0
		}), ui.Animate(&ui.Transition{Pose: true}),
	)
}
