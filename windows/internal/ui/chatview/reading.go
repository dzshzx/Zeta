package chatview

import (
	"slices"

	"github.com/dzshzx/Zeta/hub/chat/items"
	"github.com/egoist/mygo/ui"
)

// ReadingPosition 记住消息标识、这条消息已滑过的高度和长提问的展开状态。空值沿用跟底，
// 切走时不必保留整段历史、图片或上一个页面的控件。
type ReadingPosition struct {
	ID       string
	offset   float32
	expanded bool
}

type readingState struct {
	row     int
	at      ReadingPosition
	resume  ReadingPosition
	aligned bool
	target  ui.Handle
	scroll  ui.ScrollState
}

// observeRow 以正文上内边距下面的第一行作为正在读的消息。ScrollTo(Start)
// 在它上面可能露出上一条末尾十几个像素，直接用 Visible 的第一行会选错问题。
func (ch *Chat) observeRow(c *ui.Context, row int, col ui.Element) {
	r := &ch.reading
	if r.resume.ID != "" && r.resume.ID == ch.items[row].ID {
		col.Bind(&r.target)
	}
	b := col.Bounds()
	y := ch.viewport.Y + listTop
	if b.H <= 0 || b.Y > y+.5 || b.Y+b.H <= y+.5 {
		return
	}
	id := ch.items[row].ID
	if r.row != row || r.at.ID != id {
		c.Invalidate()
	}
	r.row = row
	r.at = ReadingPosition{ID: id, offset: max(y-b.Y, 0)}
}

func (ch *Chat) readingRow() int {
	first, last := ch.list.Visible()
	r := &ch.reading
	if r.row >= first && r.row <= last && r.row < len(ch.items) && ch.items[r.row].ID == r.at.ID {
		return r.row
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
	pos := ReadingPosition{ID: it.ID}
	if ch.reading.at.ID == it.ID {
		pos.offset = ch.reading.at.offset
	}
	pos.expanded = it.Kind == items.User && ch.isOpen("prompt:"+it.ID)
	return pos
}

// Resume 在恢复的历史里定位，找不到时跟随最新内容，不请求额外历史页。
func (ch *Chat) Resume(pos ReadingPosition) { ch.reading.resume = pos; ch.reading.aligned = false }

func (ch *Chat) resumeReading(c *ui.Context, rows int) {
	r := &ch.reading
	pos := r.resume
	if pos.ID == "" || rows == 0 {
		return
	}
	if !r.aligned {
		i := slices.IndexFunc(ch.items[:rows], func(it items.Item) bool { return it.ID == pos.ID })
		if i < 0 {
			r.resume = ReadingPosition{}
			return
		}
		if pos.expanded && ch.items[i].Kind == items.User {
			*ch.flag("prompt:"+pos.ID, false) = true
		}
		ch.list.ScrollTo(i, ui.Start)
		r.aligned = true
		c.Invalidate()
		return
	}
	// 使用重新排版后的高度。消息缩短或窗口变宽后，旧偏移可能已经越过这条消息。
	if pos.offset > 0 && pos.offset < r.target.Bounds(c).H-.5 && !ch.AtEnd() {
		r.scroll.Y += pos.offset
	}
	r.resume = ReadingPosition{}
}
