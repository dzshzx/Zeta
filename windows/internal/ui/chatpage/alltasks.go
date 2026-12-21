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

// TasksEntry 是侧栏顶上的「进行中」入口：角标固定统计全部待办与进行中对话总数（含待审批、协同提醒与未读完工/报错）。
func (a *Page) TasksEntry() {
	type entry struct {
		counts hub.TodoCounts
		shown  bool
	}
	ui.DynamicOn(viewstate.Bind(func() entry {
		current, local := a.currentActiveSource()
		return entry{counts: a.hub.ActiveTodoCounts(current, local), shown: a.shell.TasksShown()}
	}), func(s entry) {
		c := s.counts
		tip := activeTodoSummary(c.Waiting, c.SwarmAlerts, c.Answering, c.Background, c.UnreadFailed, c.UnreadDone)
		widget.NavCount(widget.IconTimer, locales.ActiveChatsTitle(), c.Total(), tip, s.shown).OnClick(viewstate.Action(a.OpenAllTasks))
	})
}

// TasksPanel 是全局「进行中」跨 Agent 待办中心，置顶展示待审批，随后列出协同提醒、进行中对话与未读完工/报错。
func (a *Page) TasksPanel() {
	ui.Shortcut(0, ui.KeyEscape, viewstate.Action(a.leaveAllTasks))
	widget.Header(locales.ActiveChatsTitle(), a.leaveAllTasks)
	widget.Body("active-chats", func() {
		ui.DynamicOn(viewstate.Changes(), func(uint64) {
			a.activeChatsGroup()
		})
	})
}

func (a *Page) activeChatTitle(b hub.ActiveChat) string {
	s := b.Session
	fallback := locales.SidebarUntitled()
	if s.ID == "" {
		fallback = clientlocales.ChatNewTitle()
	}
	title := hub.SessionTitle(s, i18n.Locale(), fallback)
	if b.Current {
		title = locales.TasksCurrentChat(title)
	}
	return title
}

func (a *Page) activeChatPrefix(s hostlink.Session, body string) string {
	summary := Harness(a.hub, s.Backend, s.Harness).Names.Title + " · " + body
	if a.hub.AllHosts() {
		summary = locales.TasksDeviceAndState(a.hub.Name(s.Backend), summary)
	}
	return summary
}

func (a *Page) activeChatKey(prefix string, s hostlink.Session) string {
	if s.ID == "" {
		return prefix + ":current:" + s.Backend
	}
	return prefix + ":" + hub.Key(s)
}

func (a *Page) activeChatsGroup() {
	chats := a.activeChats()
	if len(chats) == 0 {
		widget.Group(locales.ActiveChatsGroup(0), locales.ActiveChatsFooter(), func(l *widget.List) {
			l.Row(widget.Row{Title: locales.ActiveChatsNone()})
		})
		return
	}
	var pending, swarmAlerts, running, unread []hub.ActiveChat
	for _, b := range chats {
		switch {
		case b.NeedsApproval():
			pending = append(pending, b)
		case b.HasSwarmAlert():
			swarmAlerts = append(swarmAlerts, b)
		case b.Unread:
			unread = append(unread, b)
		default:
			running = append(running, b)
		}
	}
	type sectionKind int
	const (
		secPending sectionKind = iota
		secSwarm
		secRunning
		secUnread
	)
	type section struct {
		kind      sectionKind
		title     string
		keyPrefix string
		items     []hub.ActiveChat
	}
	var sections []section
	if len(pending) > 0 {
		sections = append(sections, section{secPending, locales.ActiveChatsPendingGroup(len(pending)), "pending", pending})
	}
	if len(swarmAlerts) > 0 {
		sections = append(sections, section{secSwarm, locales.ActiveChatsSwarmGroup(len(swarmAlerts)), "swarm", swarmAlerts})
	}
	if len(running) > 0 {
		sections = append(sections, section{secRunning, locales.ActiveChatsGroup(len(running)), "active", running})
	}
	if len(unread) > 0 {
		sections = append(sections, section{secUnread, locales.ActiveChatsUnreadGroup(len(unread)), "unread", unread})
	}

	for i, sec := range sections {
		footer := ""
		if i == len(sections)-1 {
			footer = locales.ActiveChatsFooter()
		}
		widget.Group(sec.title, footer, func(l *widget.List) {
			for _, b := range sec.items {
				s := b.Session
				target := s
				current := b.Current
				row := widget.Row{
					Key:   a.activeChatKey(sec.keyPrefix, s),
					Title: a.activeChatTitle(b),
				}
				var state string
				switch sec.kind {
				case secPending:
					state = conversationState(true, b.Activity.State == "answering", b.Activity.Tasks)
					if b.Activity.PendingSummary != "" {
						state += " · " + b.Activity.PendingSummary
					}
					row.Arrow = true
					row.OnClick = func() {
						if current {
							a.leaveAllTasks()
							return
						}
						a.shell.OpenSession(target)
					}
				case secSwarm:
					state = swarmAlertStateLabel(b.Activity.SwarmAlertKind)
					if b.Activity.SwarmAlertDetail != "" {
						state += " · " + b.Activity.SwarmAlertDetail
					}
					row.Arrow = true
					row.OnClick = func() {
						if current {
							a.leaveAllTasks()
							if a.pane != nil {
								a.openSwarm(a.pane)
							}
							return
						}
						a.shell.OpenSession(target)
					}
				case secRunning:
					state = conversationState(false, b.Activity.State == "answering", b.Activity.Tasks)
					row.Arrow = true
					row.OnClick = func() {
						if current {
							a.leaveAllTasks()
							return
						}
						a.shell.OpenSession(target)
					}
				case secUnread:
					state = locales.ActiveChatsUnreadDone()
					if b.IsUnreadFailed() {
						state = locales.ActiveChatsUnreadFailed()
					}
					if b.UnreadPreview != "" {
						state += " · " + clipRunes(b.UnreadPreview, 80)
					}
					row.End = func() {
						widget.FlatButton(widget.IconClose, locales.ActiveChatsMarkRead(), widget.FlatSM).OnClick(viewstate.Action(func() {
							a.hub.MarkSeen(target)
						}))
					}
					row.OnClick = func() {
						a.shell.OpenSession(target)
					}
				}
				row.Summary = a.activeChatPrefix(s, state)
				l.Row(row)
			}
		})
	}
}
