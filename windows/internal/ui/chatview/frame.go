package chatview

import (
	"github.com/dzshzx/Zeta/hub/chat/items"
	"github.com/dzshzx/Zeta/windows/internal/ui/widget"
	"github.com/egoist/mygo/ui"
)

// 列表里一行的样子：内容那一列（Width）、第一行上面的头部（Header 和「更早的记录」）、最后一行下面的 Footer、
// 条目连成卡片（Framed）。都不设时一行只是条目本身，不多分配闭包。

func (ch *Chat) column(c *ui.Context) ui.Element {
	width := ch.Width
	if width == 0 {
		width = ContentWidth
	}
	return ui.Column(c).FillWidth().MaxWidth(width).AlignSelf(ui.Center)
}

func (ch *Chat) row(c *ui.Context, row, rows int) {
	if row == 0 {
		ch.header(c)
	}
	if !ch.Framed {
		ch.item(c, row)
		if row == rows-1 && ch.Footer != nil {
			ch.Footer(c)
		}
		return
	}
	cardSegment(c, row == 0, row == rows-1).Children(func() {
		ch.item(c, row)
		if row == rows-1 && ch.Footer != nil {
			ch.Footer(c)
		}
	})
}

// header 是第一条上面的部分：Header，再是「更早的记录」。它们画在第一条所在的那一行里，不单占一行：列表按看得见的第一行记位置，
// 「更早的记录」要是单占一行，翻到最顶上时就是它，接上的一页会把正看着的那条往下推走。
func (ch *Chat) header(c *ui.Context) {
	if ch.Header != nil {
		ch.Header(c)
	}
	if ch.Earlier.shown() {
		ch.earlierRow(c)
	}
}

// surface 是条目底下的颜色：Framed 时是卡片的底色，否则是窗口的底色。
func (ch *Chat) surface(c *ui.Context) ui.Color {
	if ch.Framed {
		return widget.Of(c).Card
	}
	return widget.Of(c).Window
}

func cardSegment(c *ui.Context, first, last bool) ui.Element {
	k := widget.Of(c)
	var top, bottom float32
	if first {
		top = 14
	}
	if last {
		bottom = 14
	}
	return widget.CardSegment(ui.Column(c), k, k.Card, first, last).Padding(top, 24, bottom, 24)
}

func (ch *Chat) indexRounds() {
	ch.users = ch.users[:0]
	ch.turns.rows = ch.turns.rows[:0]
	clear(ch.rounds)
	for i, it := range ch.items {
		if it.Kind != items.User {
			continue
		}
		if it.RoundLast != "" {
			ch.rounds[it.RoundLast] = len(ch.users)
		}
		ch.users = append(ch.users, i)
		if it.Peer == "" {
			ch.turns.rows = append(ch.turns.rows, i)
		}
	}
}
