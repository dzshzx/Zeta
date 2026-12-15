package chatpage

import (
	"context"
	"slices"
	"strings"
	"time"

	"github.com/dzshzx/Zeta/hub/chat"
	clientlocales "github.com/dzshzx/Zeta/hub/locales"
	"github.com/dzshzx/Zeta/windows/internal/locales"
	"github.com/dzshzx/Zeta/windows/internal/ui/viewstate"
	"github.com/dzshzx/Zeta/windows/internal/ui/widget"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

type agentControlState struct {
	confirm, stopping bool
	stopIDs           []string
	single            bool
	// 在同一个会话里，@ 菜单与详情共用查询结果。查不到权限时不显示发送按钮。
	queries          map[string]*agentQuery
	version          uint64
	mention          slashMenu
	candidates       map[string]bool
	candidateRev     uint64
	candidateSession string
	focus            string
}

type agentQuery struct {
	conv    *chat.Conversation
	session string
	pending bool
	at      time.Time
	result  chat.SubagentControls
}

func (m agentPanel) byID(id string) (agentPanelRow, bool) {
	for _, rows := range [][]agentPanelRow{m.active, m.done} {
		for _, r := range rows {
			if id != "" && (r.id == id || r.taskID == id) {
				return r, true
			}
		}
	}
	return agentPanelRow{}, false
}

func (p *chatPane) agentControls(id string) chat.SubagentControls {
	q := p.agents.control.queries[id]
	if !p.state.CanQuerySubagents() || q == nil || q.conv != p.src.Conv || q.session != p.state.Session {
		return chat.SubagentControls{}
	}
	return q.result
}

// 仅在用户打开详情或开始选收件人时读能力。会话重新接入后，即使旧请求晚到也不能覆盖新线程。
func (a *Page) queryAgent(p *chatPane, id string) bool {
	if id == "" || p.src.Conv == nil || !p.state.CanQuerySubagents() {
		return false
	}
	s := &p.agents.control
	if s.queries == nil {
		s.queries = make(map[string]*agentQuery)
	}
	old := s.queries[id]
	q := &agentQuery{conv: p.src.Conv, session: p.state.Session, pending: true}
	if old != nil && old.conv == q.conv && old.session == q.session {
		if old.pending || a.now().Sub(old.at) < 30*time.Second {
			return false
		}
		q.result = old.result
	}
	s.queries[id] = q
	finish := func(result chat.SubagentControls) {
		if s.queries[id] != q {
			return
		}
		q.pending, q.result, q.at = false, result, a.now()
		s.version++
	}
	a.hub.RunOnConvThen(p.convID, func(ctx context.Context, c *chat.Conversation) func() {
		result, err := c.SubagentControls(ctx, id)
		if err != nil {
			result = chat.SubagentControls{}
		}
		return func() { finish(result) }
	}, func(error) { finish(chat.SubagentControls{}) })
	return true
}

func (a *Page) workspaceAgentDialogs(p *chatPane) {
	s := &p.agents.control
	ui.Show(viewstate.Bind(func() bool { return s.confirm }), func() {
		ids := slices.Clone(s.stopIDs)
		single := s.single
		names := make([]string, 0, len(ids))
		for _, id := range ids {
			name := id
			if r, ok := p.crews.agents.byID(id); ok {
				name = r.name
			} else if task, ok := p.state.AgentTask(id); ok {
				name = taskTitle(task)
			}
			names = append(names, name)
		}
		title := locales.WsAgentStopAllTitle()
		body := locales.WsAgentStopAllBody(len(ids)) + "\n\n" + strings.Join(names, "\n")
		if single {
			title, body = locales.TasksStopTitle(), strings.Join(names, "\n")
		}
		owner, session := p.src.Conv, p.state.Session
		widget.Alert(&s.confirm, title, body, widget.Action{Label: locales.CommonCancel()}, widget.Action{Label: locales.CommonStop(), Style: widget.Destructive, Run: func() {
			if s.stopping || p.src.Conv != owner || p.state.Session != session || len(ids) == 0 {
				return
			}
			s.stopping = true
			finish := func(err error) {
				s.stopping = false
				if err != nil {
					a.toast = clientlocales.ErrorText(err)
				}
			}
			a.hub.RunOnConvThen(p.convID, func(ctx context.Context, c *chat.Conversation) func() {
				var err error
				if single {
					err = c.StopSubagent(ctx, ids[0])
				} else {
					err = c.StopSubagents(ctx, ids)
				}
				return func() { finish(err) }
			}, func(error) { s.stopping = false })
		}})
	})
}

func (p *chatPane) confirmAgentStop(id string) {
	s := &p.agents.control
	if s.stopping || s.confirm {
		return
	}
	s.single = id != ""
	if s.single {
		s.stopIDs = []string{id}
	} else {
		s.stopIDs = p.state.StoppableSubagents()
	}
	s.confirm = len(s.stopIDs) > 0
}

func (a *Page) agentMessageField(p *chatPane, v *subagentView) {
	id := v.toolUseID
	ui.Show(viewstate.Bind(func() bool { return p.agentControls(id).CanSend || v.draft != "" || v.sending }), func() {
		ready := func() bool { return !v.sending && strings.TrimSpace(v.draft) != "" && p.agentControls(id).CanSend }
		submit := func() {
			if !ready() {
				return
			}
			text := v.draft
			v.sending = true
			finish := func(err error) {
				v.sending = false
				if err != nil {
					a.toast = clientlocales.ErrorText(err)
					return
				}
				if v.draft == text {
					v.draft = ""
				}
			}
			a.hub.RunOnConvThen(p.convID, func(ctx context.Context, c *chat.Conversation) func() {
				err := c.SendSubagent(ctx, id, text)
				return func() { finish(err) }
			}, func(error) { v.sending = false })
		}
		ui.Column().Style(style.Width(style.Fill), style.NoShrink(true), style.Gap(6), style.Padding(8, 16, 16, 16)).Children(func() {
			ui.Show(viewstate.Bind(func() bool { return !p.agentControls(id).CanSend }), func() { widget.Footnote(locales.WsAgentUnavailable()) })
			ui.Row().Style(style.Width(style.Fill), style.Align(style.End), style.Gap(8)).Children(func() {
				input := widget.TextArea(&v.draft, 1, 6).Placeholder(locales.WsAgentMessage()).OnSubmit(viewstate.Action(submit))
				input.OnTextKey(func(e ui.TextKey) bool {
					if e.Key != ui.KeyEnter || e.Mods != 0 {
						return false
					}
					submit()
					viewstate.Refresh()
					return true
				})
				input.Label(locales.WsAgentMessage()).Style(style.Grow(1), style.MinWidth(0))
				ui.Watch(viewstate.Changes(), func(_, _ uint64) {
					if p.agents.control.focus == id {
						p.agents.control.focus = ""
						input.Focus()
					}
				})
				chatBranch(ready, func() { widget.SendButton(locales.WsAgentSend(), ready()).OnClick(viewstate.Action(submit)) })
			})
		})
	})
}
