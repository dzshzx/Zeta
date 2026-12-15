package chatview

import (
	"strings"

	"github.com/dzshzx/Zeta/hub/chat/items"
	"github.com/dzshzx/Zeta/windows/internal/locales"
	"github.com/dzshzx/Zeta/windows/internal/ui/widget"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

const peerLines = 4

// peerMessage 画另一个 Claude Code 会话发来的消息（会话互通，核心给的 Peer 是发信会话的名字）：它和用户消息一样是
// Claude 要回应的输入，所以靠右；但不是用户亲手写的，不用用户的气泡，用步骤卡那样的细边框卡片：顶上一行图标和
// 「来自会话 名字」，下面是正文。正文长时默认收着、露出前几行，点顶上那行展开；对话内查找命中它时展开。右键复制正文。
func (ch *Chat) peerMessage(it items.Item) {
	k := widget.Of()
	long := peerLong(it.Text)
	open := ch.flag("peer:"+it.ID, false)
	ms, _ := ch.find.matchesIn(it.ID)
	expanded := func() bool { return open.Get() || len(ms) > 0 }
	text := it.Text
	ui.Column().Style(s.Width(s.Fill), s.Align(s.End), s.Padding(16, 0, 6, 0)).Children(func() {
		card := widget.Surface{Shape: widget.ShapeRow, Edge: k.Divider}.Paint(ui.Column()).Style(s.MaxWidth(s.Percent(bubbleWidthPercent)), s.Overflow(s.Clip))
		card.Children(func() {
			title := locales.ChatFromSession(it.Peer)
			if it.PeerHarness != "" && ch.HarnessShort != nil {
				if short := strings.TrimSpace(ch.HarnessShort(it.PeerHarness)); short != "" {
					title = locales.ChatFromSessionWithHarness(short, it.Peer)
				}
			}
			var head ui.Element
			if long {
				head = ui.ButtonBase().Label(title).Description(locales.ChatToggleFullText()).Style(s.Cursor(s.CursorPointer)).FocusRingOffset(-2)
				head.OnClick(func() {
					open.Set(!open.Peek())
					ch.list.HoldPlace()
				})
			} else {
				head = ui.Row()
			}
			head.Style(s.MinHeight(34), s.Padding(0, 14), s.Gap(8), s.Align(s.Center)).Children(func() {
				ui.Icon(iconAgent).Style(s.Width(15), s.Height(15), s.TextColor(k.Tertiary))
				ui.Text(title).Style(s.FontSize(widget.SizeBodyM), s.TextColor(k.Secondary), s.SingleLine(true), s.Ellipsis("…"), s.Shrink(1), s.Grow(1))
				if it.PeerSession != "" && ch.OpenConversation != nil {
					peerID := it.PeerSession
					ui.ButtonBase().Label(locales.ChatOpenPeerConversation()).Style(s.Cursor(s.CursorPointer), s.Padding(2, 6)).OnClick(func() {
						ch.OpenConversation(peerID)
					}).Children(func() {
						ui.Text(locales.ChatOpenPeerConversation()).Style(s.FontSize(widget.SizeBodyS), s.TextColor(k.PrimaryText), s.SingleLine(true))
					})
				}
				if long {
					widget.FoldChevron(expanded, 16)
				}
			})
			ch.SelectableContent(func() ui.Element {
				return ui.Box().Style(s.Width(s.Fill), s.Padding(0, 14, 10, 14)).Selectable().ContextMenu(func(m *ui.Menu) { widget.CopyItem(m, text) }).Children(func() {
					body := ch.bubbleText(it).Style(s.FontSize(widget.SizeBodyL), s.LineHeight(1.44), s.TextColor(k.Text))
					if long {
						body.Style(s.When(func() bool { return !expanded() }, s.MaxLines(peerLines), s.Ellipsis("…")))
					}
				})
			})
		})
	})
}

func peerLong(text string) bool {
	return strings.Count(text, "\n") >= peerLines || len([]rune(text)) > 60*peerLines
}
