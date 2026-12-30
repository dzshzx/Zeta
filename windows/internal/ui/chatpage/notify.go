package chatpage

import (
	"cmp"
	"slices"
	"strings"

	"github.com/dzshzx/Zeta/client/hostlink"
	"github.com/dzshzx/Zeta/helper/prompt"
	"github.com/dzshzx/Zeta/hub"
	"github.com/dzshzx/Zeta/hub/chat"
	"github.com/dzshzx/Zeta/windows/internal/locales"
	"github.com/egoist/mygo/i18n"
)

// 系统通知：窗口不在前台时，对话答完了一轮或停下来等你回应就发一条（同手机版的完成提醒和确认提醒）。聊天窗格开着的对话
// 照它自己的推送（conv.turn、新来的等回应的请求）发，别的会话照各台核心报的忙闲（hub 的 Alert）发。窗口在前台时不发：
// 开着的对话就在眼前，别的会话侧栏行尾有标记。每个会话一个通知编号，同一个会话后一条换掉前一条；点通知本体回到窗口、打开那个会话。
// 等回应的那条在请求处理掉以后撤掉（这边或别处答了、被撤回、对话结束），窗口在不在前台都撤。
// 普通工具权限审批（promptKindTool）在支持的 Windows WinRT Toast 上附带「允许」「拒绝」快捷按钮，点击后在后台校验请求号并直接
// 应答（不强拉主窗口抢焦点）；计划审批、提问、表单和跨对话扣留与手机版一致不放快捷按钮，点击通知本体回到窗口查看确认卡片。
// 若系统不支持 WinRT Toast，底层自动降级为 mygo 托盘气泡。

// 快捷通知按钮的标准动作标识。
const (
	NotifyActionApprove = "approve"
	NotifyActionDeny    = "deny"
)

// NotifyAction 是系统通知上的一个快捷按钮；点击后于主线程静默执行 OnClick，不强拉主窗口到前台。
type NotifyAction struct {
	ID      string
	Label   string
	OnClick func()
}

// Note 是一条系统通知。ID 相同的后一条换掉前一条；Open 是点了通知本体、窗口回到前台以后在主线程上做的事，可以为 nil。
// Actions 是可选的快捷操作按钮；不支持按钮的系统环境会忽略它们。
type Note struct {
	ID, Title, Body string
	RequestID       string
	Actions         []NotifyAction
	Open            func()
}

func noteID(backend, session string) string {
	if session == "" {
		return "zeta-new"
	}
	return "zeta-" + backend + "/" + session
}

// Alert 是 hub 报来的、聊天窗格没开着的会话的提醒。答完了一轮也说明等的请求处理掉了：不发通知时（窗口在前台）撤掉等回应的那条，
// 发了就是换掉它。完成通知优先展示核心报来的本轮回复开头，没有时按结局短语或通用文案兜底。
func (a *Page) Alert(x hub.Alert) {
	s := x.Session
	id := noteID(s.Backend, s.ID)
	switch {
	case x.Kind == hub.AlertSettled:
		a.withdrawWaiting(id)
	case x.Kind == hub.AlertRead:
		a.withdrawFinished(id)
	case a.shell.Window().Foreground():
		if x.Kind == hub.AlertFinished {
			a.withdrawWaiting(id)
		}
	case x.Kind == hub.AlertWaiting:
		a.notify(Note{ID: id, Title: RowTitle(s), Body: locales.NotifyWaiting(), Open: func() { a.openListed(s) }}, true)
	default:
		body := finishedBody(x.Preview, x.Outcome, locales.NotifyFinished())
		a.notify(Note{ID: id, Title: RowTitle(s), Body: body, Open: func() { a.openListed(s) }}, false)
	}
}

// paneAlerts 是聊天窗格开着的对话的提醒：turns 里结束的一轮（用户手动叫停的不提醒），和新来的等回应的请求（每个请求只提醒一次）；
// 提醒过的请求不在等着的里面了（这边或别处答了、被撤回、对话结束），撤掉它的通知。
func (a *Page) paneAlerts(p *chatPane, turns []chat.Turn) {
	eff := p.state.EffectivePrompts()
	if p.alertNote != "" && !slices.ContainsFunc(eff, func(pr prompt.Prompt) bool { return pr.RequestID == p.alerted }) {
		a.withdrawWaiting(p.alertNote)
		p.alertNote = ""
	}
	backend := p.src.Backend
	sid := cmp.Or(p.src.Session.ID, p.state.Session)
	var bodies []string
	for _, t := range turns {
		if t.Phase != chat.TurnFinished || t.Outcome == chat.OutcomeStopped {
			continue
		}
		if sid != "" && t.TurnEnd > 0 && a.hub.IsTurnRead(backend, sid, t.TurnEnd) {
			continue
		}
		fallback := t.Said(i18n.Locale())
		if reason := strings.TrimSpace(t.StopReason); reason != "" && !strings.EqualFold(reason, "end_turn") {
			fallback = stopReasonLabel(reason)
		}
		bodies = append(bodies, finishedBody(t.Preview, t.Outcome, fallback))
	}
	waiting := false
	var waitingPrompt *prompt.Prompt
	if len(eff) > 0 {
		if pr := eff[0]; pr.RequestID != p.alerted {
			p.alerted = pr.RequestID
			bodies = append(bodies, waitingText(pr))
			waiting = true
			waitingPrompt = &pr
		}
	}
	if len(bodies) == 0 || a.shell.Window().Foreground() {
		return
	}
	s := hostlink.Session{Backend: backend, ID: sid, Cwd: p.src.Session.Cwd}
	open := func() { a.openListed(s) }
	if s.ID == "" {
		open = nil // 还没发过消息的新对话：只回到窗口
	}
	id := noteID(s.Backend, s.ID)
	note := Note{
		ID:    id,
		Title: a.chatTitle(p),
		Body:  bodies[len(bodies)-1],
		Open:  open,
	}
	if waiting && waitingPrompt != nil {
		note.RequestID = waitingPrompt.RequestID
		note.Actions = a.noteActions(p, id, *waitingPrompt)
	}
	a.notify(note, waiting)
	p.alertNote = ""
	if waiting {
		p.alertNote = id
	}
}

// noteActions 仅为普通工具权限审批（promptKindTool）提供「允许」「拒绝」快捷按钮。
// 计划审批、提问、表单、跨对话扣留与跨工具委派子会话代理审批均需审阅完整内容，与手机版 AlertNotice 一致，点通知回窗口处理。
func (a *Page) noteActions(p *chatPane, id string, pr prompt.Prompt) []NotifyAction {
	if pr.RequestID == "" || pr.IsDelegated() || promptKindOf(pr) != promptKindTool {
		return nil
	}
	reqID := pr.RequestID
	allowReply := prompt.Reply{Kind: prompt.ReplyAllow}
	denyReply := prompt.Reply{Kind: prompt.ReplyDeny}
	if len(pr.Options) > 0 {
		for _, want := range []string{"allow_once", "allow_always"} {
			for _, o := range pr.Options {
				if string(o.Kind) == want && o.OptionID != "" {
					allowReply = prompt.Reply{Kind: prompt.ReplySelectOption, OptionID: o.OptionID}
					break
				}
			}
			if allowReply.OptionID != "" {
				break
			}
		}
		for _, want := range []string{"reject_once", "reject_always"} {
			for _, o := range pr.Options {
				if string(o.Kind) == want && o.OptionID != "" {
					denyReply = prompt.Reply{Kind: prompt.ReplySelectOption, OptionID: o.OptionID}
					break
				}
			}
			if denyReply.OptionID != "" {
				break
			}
		}
	}
	return []NotifyAction{
		{
			ID:    NotifyActionApprove,
			Label: locales.PromptAllow(),
			OnClick: func() {
				a.quickAnswer(p, id, reqID, allowReply)
			},
		},
		{
			ID:    NotifyActionDeny,
			Label: locales.PromptDeny(),
			OnClick: func() {
				a.quickAnswer(p, id, reqID, denyReply)
			},
		},
	}
}

// quickAnswer 在主线程处理通知快捷按钮点击：必须核对当前窗格与挂起请求号仍是 requestID、仍为工具权限审批且未在发送中，
// 防止过时通知错批或重复提交；通过后立即撤回通知并沿现有安全回复路径应答。
func (a *Page) quickAnswer(p *chatPane, id, requestID string, reply prompt.Reply) {
	if p == nil || a.pane != p || requestID == "" {
		a.withdrawWaiting(id)
		return
	}
	if len(p.state.Prompts) == 0 {
		a.withdrawWaiting(id)
		return
	}
	pr := p.state.Prompts[0]
	if pr.RequestID != requestID || pr.IsDelegated() || promptKindOf(pr) != promptKindTool {
		return
	}
	f := p.formFor(pr)
	f.sync(pr)
	if f.sending {
		return
	}
	a.withdrawWaiting(id)
	if p.alertNote == id {
		p.alertNote = ""
	}
	a.answer(p, pr, reply)
}

func finishedBody(preview, outcome, fallback string) string {
	if s := strings.TrimSpace(preview); s != "" {
		return s
	}
	if s := chat.OutcomeSaid(outcome, i18n.Locale()); s != "" {
		return s
	}
	return fallback
}

type noteKind uint8

const (
	noteNone noteKind = iota
	noteWaiting
	noteFinished
)

func (a *Page) notify(n Note, waiting bool) {
	a.shell.Window().Notify(n)
	if a.activeNotes == nil {
		a.activeNotes = map[string]noteKind{}
	}
	if waiting {
		a.activeNotes[n.ID] = noteWaiting
	} else {
		a.activeNotes[n.ID] = noteFinished
	}
}

func (a *Page) withdrawKind(id string, want noteKind) {
	if a.activeNotes[id] == want {
		delete(a.activeNotes, id)
		a.shell.Window().Withdraw(id)
	}
}

func (a *Page) withdrawWaiting(id string)  { a.withdrawKind(id, noteWaiting) }
func (a *Page) withdrawFinished(id string) { a.withdrawKind(id, noteFinished) }

func (a *Page) openListed(s hostlink.Session) {
	for _, x := range a.hub.Sessions() {
		if x.Backend == s.Backend && x.ID == s.ID {
			s = x
			break
		}
	}
	a.shell.OpenSession(s)
}

func waitingText(pr prompt.Prompt) string {
	switch {
	case pr.Kind == prompt.KindPeerHold:
		return pr.NoticeIn(i18n.Locale())
	case pr.Kind == prompt.KindElicitation && pr.URL != "":
		return locales.NotifyElicitationUrl(pr.Server)
	case pr.Kind == prompt.KindElicitation:
		return locales.NotifyElicitation(pr.Server)
	case len(pr.Questions) == 1 && strings.TrimSpace(pr.Questions[0].Question) != "":
		return locales.NotifyQuestion(strings.TrimSpace(pr.Questions[0].Question))
	case len(pr.Questions) > 0:
		return locales.NotifyQuestions()
	case pr.IsPlan:
		return locales.NotifyPlan()
	}
	return locales.NotifyApprove(pr.TitleIn(i18n.Locale()))
}
