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

// ScrollStrip 用于一排可点击的控件。只有横向溢出时才在控件下方留出滑轨的命中区。
func ScrollStrip() ui.Element {
	scroll := ui.NewScrollState()
	return ScrollRow().TrackScroll(scroll).Style(s.Width(s.Fill),
		s.When(func() bool { return scroll.MaxX() > 0 }, s.PaddingBottom(ScrollbarTrack)))
}

// ScrollHeightLimit 随窗口高度限制滚动区，窗口尚未测量时只用绝对上限。
func ScrollHeightLimit(maximum, fraction float32) s.Attr {
	c := ui.Current()
	return s.MaxHeight(func() s.Length {
		if h := c.Size().Get().Height; h > 0 {
			return s.Px(min(maximum, h*fraction))
		}
		return s.Px(maximum)
	})
}

// ScrollOutput 让输出的折行、滚动方向和视口键一起切换，避免沿用另一种排版的滚动位置。
func ScrollOutput(box ui.Element, text string, wrap bool, wrapKey, noWrapKey string, attrs ...s.Attr) {
	if wrap {
		box.Key(wrapKey)
	} else {
		box.Key(noWrapKey).Style(s.Overflow(s.ScrollBoth))
	}
	box.Selectable().Children(func() {
		OutputText(text).Style(s.NoWrap(!wrap)).Style(attrs...)
	})
}
