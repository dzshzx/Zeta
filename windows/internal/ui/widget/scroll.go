package widget

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

const (
	// ScrollbarTrack 是悬浮滑轨的命中宽度。内容额外退 4 DIP，避免文字紧贴滑块。
	ScrollbarTrack  = 8
	ScrollbarGutter = ScrollbarTrack + 4
)

// ScrollBounds 让滚动区贴住容器两侧，高度不足时先收缩滚动区。虚拟列表也用这一组约束。
// 左右留白放在内容上，避免把滑轨一起推到里面。
func ScrollBounds() s.Attr {
	return s.Of(s.Width(s.Fill), s.MinHeight(0), s.Shrink(1))
}

// ScrollBody 随内容收高，用在有固定标题、操作栏的弹窗和卡片里。
func ScrollBody() ui.Element {
	return ui.ScrollView().Style(ScrollBounds())
}

// ScrollPage 占满标题、工具栏等固定内容留下的空间。
func ScrollPage() ui.Element {
	return ScrollBody().Style(s.Grow(1))
}

// ScrollRow 仅沿水平方向滚动，宽度由所在容器决定。
func ScrollRow() ui.Element {
	return ui.ScrollView().Style(s.Direction(s.Horizontal), s.Overflow(s.ScrollX))
}
