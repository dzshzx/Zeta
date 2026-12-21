package chatpage

import (
	"github.com/dzshzx/Zeta/client/hostlink"
	"github.com/dzshzx/Zeta/hub"
	clientlocales "github.com/dzshzx/Zeta/hub/locales"
	"github.com/dzshzx/Zeta/windows/internal/locales"
	"github.com/dzshzx/Zeta/windows/internal/ui/viewstate"
	"github.com/dzshzx/Zeta/windows/internal/ui/widget"
	"github.com/egoist/mygo/i18n"
	"github.com/egoist/mygo/ui"
)

// 全局「进行中」对话入口与面板：列出侧栏所列设备上全部正在回答、待确认或仍有后台任务的对话（含当前对话），
// 切换主窗口所选对话时角标数与列表顺序保持恒定。单个对话内的子代理、工作流、协同工作板与后台命令在右侧摘要与工作区查看。

// OpenAllTasks 打开全局「进行中」对话面板。
func (a *Page) OpenAllTasks() {
	if p := a.pane; p != nil {
		a.closePages(p)
	}
	a.shell.ShowTasks(true)
}

func (a *Page) leaveAllTasks() { a.shell.ShowTasks(false) }

func (a *Page) currentActiveSource() (hostlink.Session, hub.Local) {
	c := a.hub.Conv(a.hub.ForegroundID())
	if c == nil {
		return hostlink.Session{}, hub.Local{}
	}
	if p := a.pane; p != nil && p.src != nil && p.src.ConvID == c.ConvID {
		return hub.MergeCurrentSession(c, &p.state), hub.LocalFromState(p.state)
	}
	if c.Conv != nil {
		st := c.Conv.State()
		return hub.MergeCurrentSession(c, &st), hub.LocalFromState(st)
	}
	return hub.MergeCurrentSession(c, nil), hub.Local{}
}

func (a *Page) activeChats() []hub.ActiveChat {
	current, local := a.currentActiveSource()
	return a.hub.ActiveChats(current, local)
}

// TasksEntry 是侧栏顶上的「进行中」入口：角标固定统计全部进行中的对话总数（含当前对话），悬停说明按状态拆分。
func (a *Page) TasksEntry() {
	type entry struct {
		waiting, answering, background int
		shown                          bool
	}
	ui.DynamicOn(viewstate.Bind(func() entry {
		current, local := a.currentActiveSource()
		waiting, answering, background := a.hub.ActiveChatCounts(current, local)
		return entry{waiting: waiting, answering: answering, background: background, shown: a.shell.TasksShown()}
	}), func(s entry) {
		total := s.waiting + s.answering + s.background
		widget.NavCount(widget.IconTimer, locales.ActiveChatsTitle(), total, activeChatsSummary(s.waiting, s.answering, s.background), s.shown).OnClick(viewstate.Action(a.OpenAllTasks))
	})
}

// TasksPanel 是全局「进行中」对话面板，只列出全部进行中的对话，点击当前对话直接返回聊天窗格。
func (a *Page) TasksPanel() {
	ui.Shortcut(0, ui.KeyEscape, viewstate.Action(a.leaveAllTasks))
	widget.Header(locales.ActiveChatsTitle(), a.leaveAllTasks)
	widget.Body("active-chats", func() {
		ui.DynamicOn(viewstate.Changes(), func(uint64) {
			a.activeChatsGroup()
		})
	})
}

func (a *Page) activeChatsGroup() {
	chats := a.activeChats()
	widget.Group(locales.ActiveChatsGroup(len(chats)), locales.ActiveChatsFooter(), func(l *widget.List) {
		if len(chats) == 0 {
			l.Row(widget.Row{Title: locales.ActiveChatsNone()})
		}
		for _, b := range chats {
			s := b.Session
			fallback := locales.SidebarUntitled()
			if s.ID == "" {
				fallback = clientlocales.ChatNewTitle()
			}
			title := hub.SessionTitle(s, i18n.Locale(), fallback)
			if b.Current {
				title = locales.TasksCurrentChat(title)
			}
			summary := Harness(a.hub, s.Backend, s.Harness).Names.Title + " · " + conversationState(b.Activity.State == "waiting", b.Activity.State == "answering", b.Activity.Tasks)
			if a.hub.AllHosts() {
				summary = locales.TasksDeviceAndState(a.hub.Name(s.Backend), summary)
			}
			key := hub.Key(s)
			if s.ID == "" {
				key = "current:" + s.Backend
			}
			current := b.Current
			target := s
			l.Row(widget.Row{Key: key, Title: title, Summary: summary, Arrow: true, OnClick: func() {
				if current {
					a.leaveAllTasks()
					return
				}
				a.shell.OpenSession(target)
			}})
		}
	})
}
