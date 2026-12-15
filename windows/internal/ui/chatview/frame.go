package chatview

import (
	"github.com/dzshzx/Zeta/hub/chat/items"
	"github.com/dzshzx/Zeta/windows/internal/ui/widget"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// 正文和输入卡片对齐。窄窗各留一份内边距，摘要按正文目标宽度计算让位距离。
const (
	ContentWidth      = 736
	ContentInset      = 12
	ContentFrameWidth = ContentWidth + 2*ContentInset
)

// PromptBubble 共用主对话和子代理任务的气泡外形，文本排版由各自的内容决定。
func PromptBubble(edge s.Color) ui.Element {
	return widget.Surface{Shape: widget.ShapeBubble, Fill: widget.Of().Bubble, Edge: edge}.Paint(ui.Column()).Style(s.MaxWidth(s.Percent(bubbleWidthPercent)), s.Padding(10.5, 16))
}

func chatColumn() ui.Element {
	return ui.Column().Style(s.Width(s.Fill), s.MaxWidth(ContentWidth), s.AlignSelf(s.Center))
}

func (ch *Chat) listPadding() s.Attr {
	return s.Padding(listTop+ch.Top, ContentInset, 24, ContentInset)
}

// ViewWithEmptyState 在首条消息到达前让页头与等待提示一起滚动。重新订阅时保留已有记录。
func (ch *Chat) ViewWithEmptyState(empty func()) {
	ui.Show(func() bool {
		ch.revision.Get()
		return len(ch.items) == 0
	}, func() {
		widget.ScrollPage().Style(ch.listPadding()).Children(func() {
			chatColumn().Children(func() {
				ch.header()
				empty()
			})
		})
	}, func() {
		ch.View().Style(s.Grow(1), s.MinHeight(0))
	})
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
