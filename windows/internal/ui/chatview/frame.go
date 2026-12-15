package chatview

import (
	"github.com/dzshzx/Zeta/hub/chat/items"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func chatColumn() ui.Element {
	return ui.Column().Style(s.Width(s.Fill), s.MaxWidth(ContentWidth), s.AlignSelf(s.Center))
}

func (ch *Chat) row(row, rows int) {
	if row == 0 {
		ch.header()
	}
	ch.item(row)
	if row == rows-1 && ch.Footer != nil {
		ch.Footer()
	}
}

// header 是第一条上面的部分：Header，再是「更早的记录」。它们画在第一条所在的那一行里，不单占一行：列表按看得见的第一行记位置，
// 「更早的记录」要是单占一行，翻到最顶上时就是它，接上的一页会把正看着的那条往下推走。
func (ch *Chat) header() {
	if ch.Header != nil {
		ch.Header()
	}
	if ch.Earlier.shown() {
		ch.earlierRow()
	}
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
