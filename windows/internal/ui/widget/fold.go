package widget

import "github.com/egoist/mygo/ui"

// FoldChevron 画全应用统一朝向的折叠箭头：收起朝右（0°），展开朝下（90°）。
func FoldChevron(c *ui.Context, open bool, size float32) ui.Element {
	var progress float32
	if open {
		progress = 1
	}
	return FoldChevronProgress(c, progress, size)
}

// FoldChevronProgress 按展开进度 progress（0 收起到 1 展开）旋转折叠箭头（0°→90°）。
func FoldChevronProgress(c *ui.Context, progress, size float32) ui.Element {
	p := max(0, min(1, progress))
	return ui.Icon(c, IconForward).Size(size, size).TextColor(Of(c).Tertiary).Rotate(90 * p).Shrink(0)
}

// ExpandChevron 画原地展开/收起箭头（收起 ∨、展开 ∧），与仅用于跳转/定位的 >（IconForward）区分语义。
func ExpandChevron(c *ui.Context, open bool, size float32) ui.Element {
	ic := IconChevronDown
	if open {
		ic = IconChevronUp
	}
	return ui.Icon(c, ic).Size(size, size).TextColor(Of(c).Tertiary).Shrink(0)
}
