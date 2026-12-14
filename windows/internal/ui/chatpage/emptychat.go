package chatpage

import (
	"github.com/dzshzx/Zeta/windows/internal/locales"
	"github.com/dzshzx/Zeta/windows/internal/ui/viewstate"
	"github.com/dzshzx/Zeta/windows/internal/ui/widget"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// 新对话的空白页：聊天区中间一行「有什么可以帮你？」。工作目录在顶栏第二行换（chatHeader），
// 侧栏列着全部设备时，新对话的设备切换放在输入栏底部（newChatHostButton）；仅当前设备已断开或打不开时，
// 在错误提示下方保留切换按钮（newChatHost）。只列一台时设备在侧栏的设备切换里换。

func emptyChat(p *chatPane) bool {
	return newChat(p) && len(p.list.Items()) == 0 && p.state.Earlier == 0 && !p.state.Busy
}

const emptyTitleSize = 28

func (a *Page) emptyState(_ *chatPane) {
	k := widget.Of()
	ui.Column().Style(s.Grow(1), s.Align(s.Center), s.Justify(s.Center), s.Gap(4), s.Padding(32)).Children(func() {
		ui.Text(locales.EmptyChatTitle()).Style(s.FontSize(emptyTitleSize), s.FontWeight(s.Weight(widget.WeightPageTitle)), s.TextColor(k.Text))
	})
}

// newChatHost 是新对话开在哪台设备的切换按钮（用于这台已断开、打不开时的说明下面）：只在侧栏列着全部设备、
// 有不止一台、窗格里是还没发消息的新对话时有。选另一台就在那台的默认工作目录重开新对话，侧栏照旧列全部（hub.NewChatOn）。
func (a *Page) newChatHost(p *chatPane) {
	a.newChatHostMenu(p, false)
}

func (a *Page) newChatHostButton(p *chatPane) {
	a.newChatHostMenu(p, true)
}

func (a *Page) newChatHostMenu(p *chatPane, toolbar bool) {
	h := a.hub
	ui.Show(viewstate.Bind(func() bool { return h.AllHosts() && h.HostCount() >= 2 && newChat(p) }), func() {
		chatBranch(func() uint64 { return h.StateRevs().Devices }, func() {
			at := p.src.Backend
			mb := widget.MenuButton(func(t ui.Element) {
				if toolbar {
					widget.BarIcon(t, widget.IconServer, locales.EmptyChatHostLabel(h.Name(at)))
					return
				}
				widget.Pill(t, widget.IconServer, h.Name(at))
				t.Tooltip(locales.EmptyChatHostTip()).Label(locales.EmptyChatHostLabel(h.Name(at)))
			}, func(m *widget.Menu) {
				for _, x := range h.Hosts() {
					name := x.Name()
					if off := OffLabel(x); off != "" {
						name += " · " + off
					}
					m.Choice(name, x.ID == at).OnClick(viewstate.Action(func() {
						if x.ID != at {
							h.NewChatOn(x.ID)
						}
					}))
				}
			}).Key("newhost")
			if !toolbar {
				mb.Style(s.Margin(12, 0, 0, 0))
			}
		})
	})
}
