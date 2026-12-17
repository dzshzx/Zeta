package widget

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

var chevronTransition = &ui.Transition{Pose: true}

// FoldChevron 随折叠状态旋转箭头，收起时朝右，展开时朝下。
func FoldChevron(open func() bool, size float32) ui.Element {
	return rotatingChevron(IconForward, open, size, 90)
}

// VerticalChevron 随展开状态纵向旋转箭头，收起时朝下，展开时朝上。
func VerticalChevron(open func() bool, size float32) ui.Element {
	return rotatingChevron(IconChevronDown, open, size, 180)
}

func rotatingChevron(icon *ui.SVG, open func() bool, size, openDeg float32) ui.Element {
	return ui.Icon(icon).Style(s.Width(size), s.Height(size), s.TextColor(Of().Tertiary), s.NoShrink(true),
		s.Rotate(func() float32 {
			if open != nil && open() {
				return openDeg
			}
			return 0
		}), ui.Animate(chevronTransition),
	)
}
