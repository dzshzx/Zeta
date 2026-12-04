package widget

import "github.com/egoist/mygo/ui"

// FoldChevron 画全应用统一朝向的折叠箭头：收起朝右（>），展开朝下（∨）。
func FoldChevron(c *ui.Context, open bool, size float32) ui.Element {
	icon := IconForward
	if open {
		icon = IconChevronDown
	}
	return ui.Icon(c, icon).Size(size, size).TextColor(Of(c).Secondary).Shrink(0)
}
