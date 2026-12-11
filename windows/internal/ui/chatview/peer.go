package chatview

import (
	"strings"

	"github.com/dzshzx/Zeta/hub/chat/items"
	"github.com/dzshzx/Zeta/windows/internal/locales"
	"github.com/dzshzx/Zeta/windows/internal/ui/widget"
	"github.com/egoist/mygo/ui"
)

// peerLines：会话消息收着时露出正文的前几行。
const peerLines = 4

// peerMessage 画另一个 Claude Code 会话发来的消息（会话互通，核心给的 Peer 是发信会话的名字）：它和用户消息一样是
// Claude 要回应的输入，所以靠右；但不是用户亲手写的，不用用户的气泡，用步骤卡那样的细边框卡片：顶上一行图标和
// 「来自会话 名字」，下面是正文。正文长时默认收着、露出前几行，点顶上那行展开；对话内查找命中它时展开。右键复制正文。
func (ch *Chat) peerMessage(c *ui.Context, it items.Item) {
	k := widget.Of(c)
	long := peerLong(it.Text)
	open := ch.flag("peer:"+it.ID, false)
	ms, _ := ch.find.matchesIn(it.ID)
	expanded := *open || len(ms) > 0
	text := it.Text
	ui.Column(c).FillWidth().AlignItems(ui.End).Padding(16, 0, 6, 0).Children(func() {
		card := widget.Surface{Shape: widget.ShapeRow, Edge: k.Divider}.Paint(ui.Column(c)).MaxWidthPercent(bubbleWidthPercent).Clip()
		card.Children(func() {
			title := locales.ChatFromSession(it.Peer)
			if it.PeerHarness != "" && ch.HarnessShort != nil {
				if short := strings.TrimSpace(ch.HarnessShort(it.PeerHarness)); short != "" {
					title = locales.ChatFromSessionWithHarness(short, it.Peer)
				}
			}
			var head ui.Element
			if long {
				head = ui.ButtonBase(c).Label(title).Description(locales.ChatToggleFullText()).Cursor(ui.CursorPointer).FocusRingOffset(-2)
				head.OnClick(func() {
					*open = !*open
					ch.list.HoldPlace()
				})
			} else {
				head = ui.Row(c)
			}
			head.MinHeight(34).Padding(0, 14).Gap(8).AlignItems(ui.Center).Children(func() {
				ui.Icon(c, iconAgent).Size(15, 15).TextColor(k.Tertiary)
				ui.Text(c, title).FontSize(widget.SizeBodyM).TextColor(k.Secondary).SingleLine().Ellipsis("…").Shrink(1).Grow(1)
				if it.PeerSession != "" && ch.OpenConversation != nil {
					peerID := it.PeerSession
					ui.ButtonBase(c).Label(locales.ChatOpenPeerConversation()).Cursor(ui.CursorPointer).Padding(2, 6).OnClick(func() {
						ch.OpenConversation(peerID)
					}).Children(func() {
						ui.Text(c, locales.ChatOpenPeerConversation()).FontSize(widget.SizeBodyS).TextColor(k.PrimaryText).SingleLine()
					})
				}
				if long {
					widget.FoldChevron(c, expanded, 16)
				}
			})
			ui.Box(c).FillWidth().Padding(0, 14, 10, 14).Selectable().ContextMenu(func(m *ui.Menu) { widget.CopyItem(c, m, text) }).Children(func() {
				body := ch.bubbleText(c, it).FontSize(widget.SizeBodyL).LineHeight(1.44).TextColor(k.Text)
				if long && !expanded {
					body.MaxLines(peerLines).Ellipsis("…")
				}
			})
		})
	})
}

// peerLong：正文长得要收起来（行数多于 peerLines，或一大段字折行后也会超过）。
func peerLong(text string) bool {
	return strings.Count(text, "\n") >= peerLines || len([]rune(text)) > 60*peerLines
}
