package chatpage

import (
	"github.com/dzshzx/Zeta/hub/chat"
	clientlocales "github.com/dzshzx/Zeta/hub/locales"
	"github.com/dzshzx/Zeta/windows/internal/ui/widget"
	"github.com/egoist/mygo/ui"
)

// handoffCard 是会话正在别处运行时换掉输入栏的说明卡：照中枢按核心推来的那边的样子（conv.state 的 occupant）算好的文案展示，
// 闲着时一键接过来。接过来、或那边自己退出以后核心解开 blocked，卡片收起。
func (a *Page) handoffCard(c *ui.Context, p *chatPane) {
	ho := p.src.Handoff
	card := chat.BuildHandoffCard(p.state.Occupant, ho.Handing, clientlocales.ErrorText(ho.Problem), a.hub.Harnesses(p.src.Backend), c.Locale())
	widget.Panel(c, card.Title, card.Summary, 200, func() {}, func() {
		widget.DialogButton(c, card.Button, widget.Recommend).Disabled(!card.Enabled).OnClick(func() { a.hub.HandOver(p.convID) })
	})
}
