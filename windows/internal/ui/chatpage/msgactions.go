package chatpage

import (
	"context"

	"github.com/dzshzx/Zeta/hub/chat/items"
	"github.com/dzshzx/Zeta/hub/settings"
	"github.com/dzshzx/Zeta/windows/internal/locales"
	"github.com/dzshzx/Zeta/windows/internal/ui/chatview"
	"github.com/dzshzx/Zeta/windows/internal/ui/viewstate"
	"github.com/dzshzx/Zeta/windows/internal/ui/widget"
	"github.com/egoist/mygo/ui"
)

// 聊天页的消息操作（同手机版 MessageActions.kt）：
//   - 用户消息右键：复制、收藏为常用指令。
//   - 一轮最后一段回答下面：复制、分支；最后一轮还在进行时不出现。
// 分支由中枢做（hub.Fork），聊天窗格换到新对话；失败时原因显示在输入栏上方。

func (a *Page) messageCallbacks(p *chatPane) {
	p.list.FormatPrompt = formattedDraft
	p.list.UserMenu = func(m *ui.Menu, user items.Item, later int) { a.userMenu(m, p, user, later) }
	p.list.Actions = func(user items.Item, later int) { a.roundActions(p, user, later) }
}

// userMenu 是用户消息右键菜单里「复制」后面的项：收藏为常用指令。
func (a *Page) userMenu(m *ui.Menu, _ *chatPane, it items.Item, _ int) {
	c := ui.Current()
	m.Item(locales.MessageSaveAsPrompt()).OnClick(viewstate.Action(func() {
		c.Toast(a.saveMessage(it.Text))
	}))
}

// saveMessage 把自己发过的一条消息收藏为常用指令（同手机版 PromptsUi.saveMessage）：直接存、放最前面，不弹编辑框；
// 同样的内容存过就不再存。返回要告诉用户的一句（弹个 toast）。
func (a *Page) saveMessage(text string) string {
	list := a.hub.Prompts()
	if settings.HasSamePrompt(list, text) {
		return locales.MessagePromptExists()
	}
	if why := settings.PromptProblem(list, "", text, ""); why != "" {
		return why
	}
	if err := a.hub.SetPrompts(settings.AddPrompt(list, newPromptID(), "", text)); err != nil {
		return locales.MessagePromptSaveFailed(err.Error())
	}
	return locales.MessagePromptSaved()
}

func (a *Page) roundActions(p *chatPane, user items.Item, later int) {
	type availability struct{ show, enabled bool }
	ui.DynamicOn(viewstate.Bind(func() availability {
		return availability{later != 0 || !p.state.Busy, p.connected && !p.state.Busy}
	}), func(state availability) {
		if !state.show {
			return
		}
		if user.Forkable {
			chatview.ActionButton(widget.IconBranch, locales.MessageFork(), state.enabled).OnClick(viewstate.Action(func() {
				p.failed = nil
				a.hub.Fork(context.Background(), p.convID, user.RoundLast, func(_ string, err error) {
					if err != nil {
						p.fail(err)
					}
				})
			}))
		}
	})
}
