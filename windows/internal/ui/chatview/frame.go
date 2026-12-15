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

// ViewWithEmptyState 让页头始终留在首行，第一条记录到达时只替换等待提示。
func (ch *Chat) ViewWithEmptyState(empty func()) {
	ch.view(empty).Style(s.Grow(1), s.MinHeight(0))
}

// ScrollToHeader 定位到指令开头，尚无消息时也能使用。
func (ch *Chat) ScrollToHeader() {
	if ch.list != nil {
		ch.list.ScrollTo(0, s.Start)
	}
}

func (ch *Chat) row(row, rows int) {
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
