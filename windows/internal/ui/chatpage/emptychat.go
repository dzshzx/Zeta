package chatpage

import (
	"github.com/dzshzx/Zeta/windows/internal/locales"
	"github.com/dzshzx/Zeta/windows/internal/ui/widget"
	"github.com/egoist/mygo/ui"
)

// 新对话的空白页：聊天区中间一行「有什么可以帮你？」。工作目录在顶栏第二行换（chatHeader），
// 侧栏列着全部设备时，新对话的设备切换放在输入栏底部（newChatHostButton）；仅当前设备已断开或打不开时，
// 在错误提示下方保留切换按钮（newChatHost）。只列一台时设备在侧栏的设备切换里换。

// emptyChat：窗格里是还没有任何条目（也没有更早的记录可载入）、也没在回答的新对话。
func emptyChat(p *chatPane) bool {
	return newChat(p) && len(p.list.Items()) == 0 && p.state.Earlier == 0 && !p.state.Busy
}

// emptyTitleSize 是空白页标题的字号（ChatGPT 客户端新对话的标题是 28）。
const emptyTitleSize = 28

// emptyState 画新对话的空白页。对话起不来（工作目录进不去）时原因在输入栏上方。
func (a *Page) emptyState(c *ui.Context, _ *chatPane) {
	k := widget.Of(c)
	ui.Column(c).Grow(1).Center().AlignItems(ui.Center).Gap(4).Padding(32).Children(func() {
		ui.Text(c, locales.EmptyChatTitle()).FontSize(emptyTitleSize).FontWeight(widget.Medium).TextColor(k.Text)
	})
}

// newChatHost 是新对话开在哪台设备的切换按钮（用于这台已断开、打不开时的说明下面）：只在侧栏列着全部设备、
// 有不止一台、窗格里是还没发消息的新对话时有。选另一台就在那台的默认工作目录重开新对话，侧栏照旧列全部（hub.NewChatOn）。
func (a *Page) newChatHost(c *ui.Context, p *chatPane) {
	a.newChatHostMenu(c, p, false)
}

// newChatHostButton 是输入栏底栏的新对话设备切换：和底栏别的按钮一样只画图标（同手机版侧栏设备切换里远程主机的 ZetaIcons.Server），
// 设备名写在悬停提示和读屏名字里。
func (a *Page) newChatHostButton(c *ui.Context, p *chatPane) {
	a.newChatHostMenu(c, p, true)
}

func (a *Page) newChatHostMenu(c *ui.Context, p *chatPane, toolbar bool) {
	h := a.hub
	if !h.AllHosts() || len(h.Hosts()) < 2 || !newChat(p) {
		return
	}
	at := p.src.Backend
	mb := widget.MenuButton(c.Key("newhost"), func(t ui.Element) {
		if toolbar {
			widget.BarIcon(c, t, widget.IconServer, locales.EmptyChatHostLabel(h.Name(at)))
			return
		}
		widget.Pill(c, t, widget.IconServer, h.Name(at))
		t.Tooltip(locales.EmptyChatHostTip()).Label(locales.EmptyChatHostLabel(h.Name(at)))
	}, func(m *widget.Menu) {
		for _, x := range h.Hosts() {
			name := x.Name()
			if off := OffLabel(x); off != "" {
				name += " · " + off
			}
			if m.Choice(name, x.ID == at) && x.ID != at {
				h.NewChatOn(x.ID)
			}
		}
	})
	if !toolbar {
		mb.Margin(12, 0, 0, 0)
	}
}
