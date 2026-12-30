package chatview

import (
	"slices"

	"github.com/dzshzx/Zeta/hub/chat/items"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// ReadingPosition 记住消息标识、这条消息已滑过的高度和长提问的展开状态。空值沿用跟底。
type ReadingPosition struct {
	ID       string
	offset   float32
	expanded bool
}

type readingState struct {
	rows     map[string]ui.Element
	resume   ReadingPosition
	resuming *ui.Signal[bool]
}

func (ch *Chat) setResume(pos ReadingPosition) {
	ch.reading.resume = pos
	if ch.reading.resuming != nil {
		ch.reading.resuming.Set(pos.ID != "")
	}
}

func (ch *Chat) noteRow(id string, col ui.Element) {
	ch.reading.rows[id] = col
	ui.OnCleanup(func() {
		if ch.reading.rows[id] == col {
			delete(ch.reading.rows, id)
		}
	})
}

// 取上内边距以下的第一行。定位到问题时，上一条末尾可能还在内边距里。
func (ch *Chat) readingRow() int {
	if ch.list == nil {
		return -1
	}
	first, last := ch.list.Visible()
	y := ch.viewportBounds().Y + listTop
	for i := max(first, 0); i <= last && i < len(ch.items); i++ {
		if b := ch.reading.rows[ch.items[i].ID].Bounds(); b.H > 0 && b.Y+b.H > y+.5 {
			return i
		}
	}
	return first
}

// Position 返回当前对话的阅读位置。仍在等历史时保留上次的位置。
func (ch *Chat) Position() ReadingPosition {
	if ch.reading.resume.ID != "" {
		return ch.reading.resume
	}
	if ch.AtEnd() {
		return ReadingPosition{}
	}
	i := ch.readingRow()
	if i < 0 || i >= len(ch.items) {
		return ReadingPosition{}
	}
	it := ch.items[i]
	pos := ReadingPosition{ID: it.ID, expanded: it.Kind == items.User && ch.isOpen("prompt:"+it.ID)}
	if b := ch.reading.rows[it.ID].Bounds(); b.H > 0 {
		pos.offset = max(0, ch.viewportBounds().Y+listTop-b.Y)
	}
	return pos
}

// Resume 在已载入的历史里定位。没有这条消息时跟随最新内容，不请求额外历史页。
func (ch *Chat) Resume(pos ReadingPosition) {
	ch.setResume(pos)
	ch.changed()
}

func (ch *Chat) resumeReading() {
	pos := ch.reading.resume
	list := ch.list
	if pos.ID == "" || ch.shownRows() == 0 || list == nil {
		return
	}
	i := slices.IndexFunc(ch.items[:ch.shownRows()], func(it items.Item) bool { return it.ID == pos.ID })
	if i < 0 {
		ch.setResume(ReadingPosition{})
		return
	}
	if pos.expanded && ch.items[i].Kind == items.User {
		ch.flag("prompt:"+pos.ID, false).Set(true)
	}
	list.ScrollTo(i, style.Start)
	// 待列表按新宽度排好版并刷新 AtEnd 后再解除 resuming；有段内偏移时一并滑到原文中段。
	aligned := false
	ui.OnFrame(func(ui.Frame) bool {
		if list != ch.list || ch.reading.resume != pos {
			return false
		}
		if !aligned {
			aligned = true
			return true
		}
		if pos.offset > 0 {
			b := ch.reading.rows[pos.ID].Bounds()
			if b.H > pos.offset+.5 && !ch.AtEnd() {
				list.ScrollBy(pos.offset)
			}
		}
		ch.setResume(ReadingPosition{})
		return false
	})
}
