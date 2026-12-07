package ui

import (
	"github.com/dzshzx/Zeta/client/hostlink"
	"github.com/dzshzx/Zeta/hub"
	"github.com/dzshzx/Zeta/windows/internal/locales"
	"github.com/dzshzx/Zeta/windows/internal/ui/widget"
	"github.com/egoist/mygo/ui"
)

// 侧栏的全局手动排序拖动（docs/desktop.md「界面」，排法在 hub/order.go）：
// 列表固定分「置顶 / 对话」两组，按 Rank 降序（新会话默认在最上面），常态下用鼠标左键按住一行拖动改位置
// （mygo 的 Drag、Drop：移动几个像素才算拖，不拖就是单击；右键不拖）。拖到某一行上半或下半，那行的上沿或下沿就显示一条横线，
// 支持同组换位与跨组拖进置顶区/拖回对话区；还没有置顶会话时，把普通对话拖到「对话」标题行上即可置顶。

// movingRow 是拖动中的那一行（mygo 拖的值）。
type movingRow struct{ s hostlink.Session }

// dropLine 是拖动时一行上显示的插入横线：没有、在上沿、在下沿。
type dropLine int

const (
	noLine dropLine = iota
	lineAbove
	lineBelow
)

// groupTitle 是一组会话的小标题；普通列表的「对话」标题行同时作为跨组拖放接收区：
// 当还没有置顶会话时，把普通对话拖到该标题行松手可直接置顶；把置顶会话拖到该标题行松手可取消置顶并置于对话组首位。
func (a *App) groupTitle(c *ui.Context, kind hub.SessionGroupKind, title string, first, hasPinned, movable bool) {
	if !movable || kind != hub.GroupChats {
		sectionTitle(c, title, first)
		return
	}
	top := float32(16)
	if first {
		top = 6
	}
	header := ui.Box(c.Key("group:"+string(kind))).FillWidth().Padding(top, 20, 4, 20)
	line := a.chatsHeaderDrop(header, hasPinned)
	header.Children(func() {
		widget.SectionHeading(c, title)
		line.draw(c)
	})
}

func (a *App) chatsHeaderDrop(header ui.Element, hasPinned bool) dropLine {
	targetPinned := func(s hostlink.Session) (bool, bool) {
		if !a.hub.Pinned(s) {
			// 无置顶会话时，把普通会话拖到「对话」标题上直接置顶
			if !hasPinned {
				return true, true
			}
			return false, false
		}
		// 置顶会话拖到「对话」标题上取消置顶并排到对话组首位
		return false, true
	}
	if m, ok := ui.Drop[movingRow](header); ok {
		if dstPinned, allow := targetPinned(m.s); allow {
			a.hub.Move(m.s, nil, dstPinned, false, a.failed(locales.SessionMoveFailed()))
		}
		return noLine
	}
	m, ok := ui.DragOver[movingRow](header)
	if !ok {
		return noLine
	}
	dstPinned, allow := targetPinned(m.s)
	if !allow || !a.hub.CanMove(m.s, nil, dstPinned, false) {
		return noLine
	}
	if dstPinned {
		return lineAbove
	}
	return lineBelow
}

// canDrag：侧栏的会话行这时能拖动改位置——没在多选（搜索结果、归档里的行本来就不拖）。
func (a *App) canDrag() bool {
	return len(a.ops.selected) == 0
}

// movable 让会话 s 的这一行能拖、能接住拖来的行：落下时挪过去（hub.Move，支持同组与跨组），拖着经过时返回要显示的横线。
func (a *App) movable(row ui.Element, s hostlink.Session) dropLine {
	row.Drag(movingRow{s})
	if row.Dragging() {
		row.Opacity(0.4)
	}
	below := func() bool {
		_, y, _ := row.PointerPosition()
		return y >= row.LayoutBounds().H/2
	}
	targetPinned := a.hub.Pinned(s)
	if m, ok := ui.Drop[movingRow](row); ok {
		a.hub.Move(m.s, &s, targetPinned, below(), a.failed(locales.SessionMoveFailed()))
		return noLine
	}
	m, ok := ui.DragOver[movingRow](row)
	if !ok {
		return noLine
	}
	b := below()
	switch {
	case !a.hub.CanMove(m.s, &s, targetPinned, b):
		return noLine
	case b:
		return lineBelow
	}
	return lineAbove
}

// draw 在行里画插入横线：2 高、正文色，压在行的上沿或下沿（两行之间的空隙正中）。
func (l dropLine) draw(c *ui.Context) {
	if l == noLine {
		return
	}
	line := ui.Box(c).Absolute().Left(4).Right(4).Height(2).Radius(1).Background(widget.Of(c).Text)
	if l == lineAbove {
		line.Top(-1.5)
	} else {
		line.Bottom(-1.5)
	}
}
