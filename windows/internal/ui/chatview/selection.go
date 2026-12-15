package chatview

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// SelectableContent 在拖选期间把长消息可见的那一段交给普通滚动容器。
// mygo 的文字选区在视口边缘会继续滚动普通容器。虚拟列表另有行偏移，
// 松开鼠标时将实际滚过的距离交还列表，用户可以从选区结束的位置继续阅读。
func (ch *Chat) SelectableContent(build func() ui.Element) {
	type clip struct{ top, height, full float32 }
	active := ui.NewSignal(clip{})
	frame := ui.Column()
	frame.Style(s.Height(func() s.Length {
		if size := active.Get(); size.full > 0 {
			return s.Px(size.full)
		}
		return s.Auto
	}))
	frame.Children(func() {
		port := build()
		port.Style(s.Dynamic(func() s.Attr {
			size := active.Get()
			if size.full == 0 {
				return s.Attr{}
			}
			return s.Of(s.Margin(size.top, 0, 0, 0), s.Height(size.height), s.Overflow(s.Scroll))
		}))
		var scroll *ui.ScrollState
		ui.Watch(port.Selecting, func(dragging, _ bool) {
			if dragging {
				box := frame.Bounds()
				shown := box.Intersect(ch.viewportBounds())
				if shown.H > 0 && shown.H < box.H {
					top := shown.Y - box.Y
					if scroll == nil {
						scroll = ui.NewScrollState()
						// 临时滚动区只负责拖选时翻页，避免在正文上再画一条滚动条。
						port.TrackScroll(scroll).Scrollbars(false)
					}
					active.Set(clip{top: top, height: shown.H, full: box.H})
					scroll.ScrollTo(0, top)
				}
			} else if size := active.Peek(); size.full > 0 {
				dy := scroll.Y() - size.top
				active.Set(clip{})
				scroll.ScrollTo(0, 0)
				if dy != 0 {
					ch.list.ScrollBy(dy)
				}
			}
		})
	})
}
