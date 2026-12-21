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
	lastSection := 0
	if len(unread) > 0 {
		lastSection = 4
	} else if len(running) > 0 {
		lastSection = 3
	} else if len(swarmAlerts) > 0 {
		lastSection = 2
	} else if len(pending) > 0 {
		lastSection = 1
	}
	footerFor := func(sec int) string {
		if sec == lastSection {
			return locales.ActiveChatsFooter()
		}
		return ""
	}
	if len(pending) > 0 {
		widget.Group(locales.ActiveChatsPendingGroup(len(pending)), footerFor(1), func(l *widget.List) {
			for _, b := range pending {
				s := b.Session
				state := conversationState(true, b.Activity.State == "answering", b.Activity.Tasks)
				if b.Activity.PendingSummary != "" {
					state += " · " + b.Activity.PendingSummary
				}
				current := b.Current
				target := s
				l.Row(widget.Row{
					Key:     a.activeChatKey("pending", s),
					Title:   a.activeChatTitle(b),
					Summary: a.activeChatPrefix(s, state),
					Arrow:   true,
					OnClick: func() {
						if current {
							a.leaveAllTasks()
							return
						}
						a.shell.OpenSession(target)
					},
				})
			}
		})
	}
	if len(swarmAlerts) > 0 {
		widget.Group(locales.ActiveChatsSwarmGroup(len(swarmAlerts)), footerFor(2), func(l *widget.List) {
			for _, b := range swarmAlerts {
				s := b.Session
				state := swarmAlertStateLabel(b.Activity.SwarmAlertKind)
				if b.Activity.SwarmAlertDetail != "" {
					state += " · " + b.Activity.SwarmAlertDetail
				}
				current := b.Current
				target := s
				l.Row(widget.Row{
					Key:     a.activeChatKey("swarm", s),
					Title:   a.activeChatTitle(b),
					Summary: a.activeChatPrefix(s, state),
					Arrow:   true,
					OnClick: func() {
						if current {
							a.leaveAllTasks()
							if a.pane != nil {
								a.openSwarm(a.pane)
							}
							return
						}
						a.shell.OpenSession(target)
					},
				})
			}
		})
	}
	if len(running) > 0 {
		widget.Group(locales.ActiveChatsGroup(len(running)), footerFor(3), func(l *widget.List) {
			for _, b := range running {
				s := b.Session
				state := conversationState(false, b.Activity.State == "answering", b.Activity.Tasks)
				current := b.Current
				target := s
				l.Row(widget.Row{
					Key:     a.activeChatKey("active", s),
					Title:   a.activeChatTitle(b),
					Summary: a.activeChatPrefix(s, state),
					Arrow:   true,
					OnClick: func() {
						if current {
							a.leaveAllTasks()
							return
						}
						a.shell.OpenSession(target)
					},
				})
			}
		})
	}
	if len(unread) > 0 {
		widget.Group(locales.ActiveChatsUnreadGroup(len(unread)), footerFor(4), func(l *widget.List) {
			for _, b := range unread {
				s := b.Session
				state := locales.ActiveChatsUnreadDone()
				if b.IsUnreadFailed() {
					state = locales.ActiveChatsUnreadFailed()
				}
				if b.UnreadPreview != "" {
					state += " · " + clipRunes(b.UnreadPreview, 80)
				}
				target := s
				l.Row(widget.Row{
					Key:     a.activeChatKey("unread", s),
					Title:   a.activeChatTitle(b),
					Summary: a.activeChatPrefix(s, state),
					End: func() {
						widget.FlatButton(widget.IconClose, locales.ActiveChatsMarkRead(), widget.FlatSM).OnClick(viewstate.Action(func() {
							a.hub.MarkSeen(target)
						}))
					},
					OnClick: func() {
						a.shell.OpenSession(target)
					},
				})
			}
		})
	}
}
