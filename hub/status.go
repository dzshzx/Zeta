package hub

import (
	"cmp"
	"slices"

	"github.com/dzshzx/Zeta/client/hostlink"
	"github.com/dzshzx/Zeta/helper/sessionproto"
	"github.com/dzshzx/Zeta/hub/chat"
)

// Activity 是会话列表里一个会话眼下在干什么（同 Kotlin 版的 SessionStatus.Activity）。
type Activity int

const (
	// Quiet：只是历史记录，进程不在，行尾不标。
	Quiet Activity = iota
	// Waiting：等用户批准一次工具调用（或回答提问）。
	Waiting
	// Answering：这一轮正在回答。
	Answering
	// Background：这一轮答完了，还有后台任务在跑。
	Background
	// Unread：不在眼前时答完了一轮，用户还没点开看。
	Unread
	// Idle：进程还开着，没在干活。
	Idle
)

// Status 是一个会话行尾标的状态；Tasks 是还在跑的后台任务数。
type Status struct {
	Activity Activity
	Tasks    int
}

// UnreadInfo 记录不在前台时结束一轮的未读结局与摘要。
type UnreadInfo struct {
	Backend string
	Session string
	TurnEnd int64
	Outcome string
	Preview string
}

// Local 是这边聊天窗格里开着的那个对话的样子（从它的 conv.state 来）；别的会话是零值。
type Local struct {
	Waiting          bool   // 有等用户回应的请求
	PendingCount     int    // 待审批/提问总数（含委派代理审批）
	PendingSummary   string // 队首待审批摘要
	Busy             bool   // 在回答
	Tasks            int    // 还在跑的后台任务
	SwarmAlertKind   string // 协同工作板提醒种类（stuck / question / error / quota）
	SwarmAlertDetail string // 协同工作板提醒简短说明
}

// StatusOf 把几样合成一个：几样同时成立时只报最要紧的一样——等确认、在回答、后台任务、有新回答、闲着。
func StatusOf(waiting, busy bool, tasks int, unread, alive bool) Status {
	switch {
	case waiting:
		return Status{Waiting, tasks}
	case busy:
		return Status{Answering, tasks}
	case tasks > 0:
		return Status{Background, tasks}
	case unread:
		return Status{Activity: Unread}
	case alive:
		return Status{Activity: Idle}
	}
	return Status{}
}

// Status 是会话 s 行尾标的状态：这边开着的对话的样子 local，加上它所在设备的核心报的（conv.activity），和有没有没看的新回答。
func (h *Hub) Status(s hostlink.Session, local Local) Status {
	core, known := h.activity[s.Backend][s.ID]
	_, unread := h.unread[Key(s)]
	return StatusOf(
		local.Waiting || local.PendingCount > 0 || core.State == "waiting" || core.PendingCount > 0,
		local.Busy || core.State == "answering",
		max(local.Tasks, core.Tasks),
		unread,
		known && core.State != "",
	)
}

func (h *Hub) activityReceived(id string, sessions map[string]hostlink.Activity) {
	before := h.activity[id]
	if len(before) == 0 && len(h.lastKnownActivity[id]) > 0 {
		before = h.lastKnownActivity[id]
	}
	delete(h.lastKnownActivity, id)
	h.activity[id] = sessions
	h.revs.Sessions++
	h.revs.Side++
	for session, now := range sessions {
		was, ok := before[session]
		if !ok || h.showing(id, session) {
			continue
		}
		if now.TurnEnd > was.TurnEnd && now.TurnOutcome != chat.OutcomeStopped {
			h.unread[Key(hostlink.Session{Backend: id, ID: session})] = UnreadInfo{
				Backend: id,
				Session: session,
				TurnEnd: now.TurnEnd,
				Outcome: now.TurnOutcome,
				Preview: now.TurnPreview,
			}
		}
		if kind, ok := alertOf(was, now); ok {
			h.alert(id, session, kind, now.TurnOutcome, now.TurnPreview)
		}
	}
	for session, was := range before {
		if _, ok := sessions[session]; !ok && was.State == "waiting" && !h.showing(id, session) {
			h.alert(id, session, AlertSettled, "", "")
		}
	}
	h.openRunningFromActivity(id, sessions)
	for _, e := range h.convs.forBackend(id) {
		if e.closeWhenIdle {
			h.reapIfIdle(e.id)
		}
	}
	if h.silent.Load() && !h.grace.Load() {
		h.reconcileHost(id)
	}
}

func (h *Hub) showing(backend, session string) bool {
	e := h.convs.foreground()
	return e != nil && e.backend == backend && holds(e.session, e.conv, session)
}

func (h *Hub) seen(s hostlink.Session) bool {
	key := Key(s)
	if _, ok := h.unread[key]; !ok {
		return false
	}
	delete(h.unread, key)
	h.revs.Sessions++
	h.revs.Side++
	return true
}

// MarkSeen 手动将某条未读会话标记为已读，并触发侧栏与待办中心刷新。
func (h *Hub) MarkSeen(s hostlink.Session) {
	if h.seen(s) {
		h.changed()
	}
}

// BackgroundChat 是后台任务面板「后台对话」里的一个：会话（列表里还没有它时只有会话号和设备）和它所在设备的核心报的样子。
type BackgroundChat struct {
	Session  hostlink.Session
	Activity hostlink.Activity
}

// BackgroundChats 是列着的各台上核心报在回答、等确认或还有后台任务的会话（同手机版 parkedConversations 里还在跑的），
// 聊天窗格开着的那个不算：桌面版只拿着眼前这一个对话，别的对话在核心里接着跑，忙闲看 conv.activity，
// 手机或别的客户端开着的也在里面。按最近动过的先后（记录的修改时间 Updated，新的在前；不跟侧栏所选的排序），
// 列表里还没有的排在最后、按会话号。
func (h *Hub) BackgroundChats() []BackgroundChat {
	var out []BackgroundChat
	for _, id := range h.Listed() {
		for session, a := range h.activity[id] {
			if !inProgress(a) || h.showing(id, session) {
				continue
			}
			out = append(out, BackgroundChat{Session: h.listed(id, session), Activity: a})
		}
	}
	slices.SortStableFunc(out, func(x, y BackgroundChat) int {
		return cmp.Or(cmp.Compare(y.Session.Updated, x.Session.Updated), cmp.Compare(Key(x.Session), Key(y.Session)))
	})
	return out
}

func inProgress(a hostlink.Activity) bool {
	return a.State == "waiting" || a.PendingCount > 0 || a.State == "answering" || a.State == "background" || a.Tasks > 0
}

func hasSwarmAlert(a hostlink.Activity) bool {
	return a.SwarmAlertKind != ""
}

func (h *Hub) listed(backend, id string) hostlink.Session {
	if s, ok := h.Session(backend, id); ok {
		return s
	}
	return hostlink.Session{Backend: backend, ID: id}
}

// ActiveChat 是「进行中 / 跨 Agent 待办中心」列表里的一条会话：
// 覆盖待审批（置顶）、协同停滞/提问提醒、正在回答/后台任务以及未读完工/报错项。
type ActiveChat struct {
	Session       hostlink.Session
	Activity      hostlink.Activity
	Current       bool
	Unread        bool
	UnreadOutcome string
	UnreadPreview string
	UnreadTurnEnd int64
}

// NeedsApproval 报告该会话是否存在待用户确认/回答的请求（含跨工具委派子审批）。
func (a ActiveChat) NeedsApproval() bool {
	return a.Activity.State == "waiting" || a.Activity.PendingCount > 0
}

// HasSwarmAlert 报告该会话是否存在协同工作板停滞/提问/告警提醒。
func (a ActiveChat) HasSwarmAlert() bool {
	return a.Activity.SwarmAlertKind != ""
}

// IsUnreadFailed 报告该未读项是否为报错/异常中断结局。
func (a ActiveChat) IsUnreadFailed() bool {
	return a.Unread && (a.UnreadOutcome == chat.OutcomeFailed || a.UnreadOutcome == chat.OutcomeInterrupted)
}

// TodoCounts 汇总跨 Agent 待办中心各分类条数。
type TodoCounts struct {
	Waiting      int
	SwarmAlerts  int
	Answering    int
	Background   int
	UnreadDone   int
	UnreadFailed int
}

// Total 返回待办中心总条数（用于侧栏角标）。
func (c TodoCounts) Total() int {
	return c.Waiting + c.SwarmAlerts + c.Answering + c.Background + c.UnreadDone + c.UnreadFailed
}

func mergeLocalActivity(core hostlink.Activity, local Local) hostlink.Activity {
	waiting := local.Waiting || local.PendingCount > 0 || core.State == "waiting" || core.PendingCount > 0
	st := StatusOf(
		waiting,
		local.Busy || core.State == "answering",
		max(core.Tasks, local.Tasks),
		false,
		false,
	)
	state := core.State
	if st.Activity != Quiet {
		state = st.Activity.String()
	}
	pendingCount := max(core.PendingCount, local.PendingCount)
	if pendingCount == 0 && waiting {
		pendingCount = 1
	}
	pendingSummary := cmp.Or(local.PendingSummary, core.PendingSummary)
	swarmKind, swarmDetail := mergeSwarmAlertPair(local.SwarmAlertKind, local.SwarmAlertDetail, core.SwarmAlertKind, core.SwarmAlertDetail)
	return hostlink.Activity{
		State:            state,
		Tasks:            st.Tasks,
		TurnEnd:          core.TurnEnd,
		TurnOutcome:      core.TurnOutcome,
		TurnPreview:      core.TurnPreview,
		PendingCount:     pendingCount,
		PendingSummary:   pendingSummary,
		SwarmAlertKind:   swarmKind,
		SwarmAlertDetail: swarmDetail,
	}
}

func mergeSwarmAlertPair(localKind, localDetail, coreKind, coreDetail string) (string, string) {
	switch {
	case localKind == "" && coreKind == "":
		return "", ""
	case localKind == "":
		return coreKind, coreDetail
	case coreKind == "":
		return localKind, localDetail
	case localKind == coreKind:
		return coreKind, cmp.Or(coreDetail, localDetail)
	}
	lp := sessionproto.SwarmAlertPriority(localKind)
	cp := sessionproto.SwarmAlertPriority(coreKind)
	if cp > lp || (cp == lp && coreDetail != "") {
		return coreKind, coreDetail
	}
	return localKind, localDetail
}

func fillMissingSession(base, fallback hostlink.Session) hostlink.Session {
	if base.ID == "" {
		base.ID = fallback.ID
	}
	if base.File == "" {
		base.File = fallback.File
	}
	if base.Cwd == "" {
		base.Cwd = fallback.Cwd
	}
	if base.Title == "" {
		base.Title = fallback.Title
	}
	if base.Preview == "" {
		base.Preview, base.PreviewCode = fallback.Preview, fallback.PreviewCode
	}
	if base.Harness == "" {
		base.Harness = fallback.Harness
	}
	return base
}

func (h *Hub) forEachActiveChat(current hostlink.Session, local Local, needSession bool, fn func(item ActiveChat)) {
	listed := h.Listed()
	listedSet := make(map[string]bool, len(listed))
	for _, id := range listed {
		listedSet[id] = true
	}
	hasUnread := len(h.unread) > 0
	var seenKeys map[string]bool
	if hasUnread {
		seenKeys = make(map[string]bool)
	}
	seenCurrent := false
	for _, id := range listed {
		for session, a := range h.activity[id] {
			if session == "" {
				continue
			}
			isCurrent := current.Backend == id && ((current.ID != "" && current.ID == session) || (current.ID == "" && h.showing(id, session)))
			if isCurrent {
				seenCurrent = true
				a = mergeLocalActivity(a, local)
			}
			if !inProgress(a) && !hasSwarmAlert(a) {
				continue
			}
			var s hostlink.Session
			if needSession {
				s = h.listed(id, session)
				if isCurrent {
					s = fillMissingSession(s, current)
				}
			} else {
				s = hostlink.Session{Backend: id, ID: session}
			}
			if hasUnread {
				seenKeys[Key(s)] = true
			}
			fn(ActiveChat{Session: s, Activity: a, Current: isCurrent})
		}
	}
	if !seenCurrent && current.Backend != "" && listedSet[current.Backend] {
		a := mergeLocalActivity(hostlink.Activity{}, local)
		if inProgress(a) || hasSwarmAlert(a) {
			if hasUnread && current.ID != "" {
				seenKeys[Key(current)] = true
			}
			fn(ActiveChat{Session: current, Activity: a, Current: true})
		}
	}
	for key, u := range h.unread {
		if seenKeys[key] {
			continue
		}
		if u.Backend == "" || u.Session == "" || !listedSet[u.Backend] || h.showing(u.Backend, u.Session) {
			continue
		}
		var s hostlink.Session
		if needSession {
			s = h.listed(u.Backend, u.Session)
		} else {
			s = hostlink.Session{Backend: u.Backend, ID: u.Session}
		}
		fn(ActiveChat{
			Session:       s,
			Unread:        true,
			UnreadOutcome: u.Outcome,
			UnreadPreview: u.Preview,
			UnreadTurnEnd: u.TurnEnd,
		})
	}
}

func addTodoCount(c *TodoCounts, item ActiveChat) {
	switch {
	case item.NeedsApproval():
		c.Waiting++
	case item.HasSwarmAlert():
		c.SwarmAlerts++
	case item.Unread:
		if item.IsUnreadFailed() {
			c.UnreadFailed++
		} else {
			c.UnreadDone++
		}
	case item.Activity.State == "answering":
		c.Answering++
	default:
		c.Background++
	}
}

// TodoCountsOf 基于已计算的 ActiveChats 列表直接汇总各分类数量，避免重复遍历。
func TodoCountsOf(items []ActiveChat) (c TodoCounts) {
	for _, item := range items {
		addTodoCount(&c, item)
	}
	return c
}

// ActiveTodoCounts 统计侧栏所列各台上待办中心各分类数量。
func (h *Hub) ActiveTodoCounts(current hostlink.Session, local Local) (c TodoCounts) {
	h.forEachActiveChat(current, local, false, func(item ActiveChat) {
		addTodoCount(&c, item)
	})
	return c
}

// ActiveChatCounts 统计侧栏所列各台上进行中对话的各状态数量，避免为角标构造并排序完整列表。
func (h *Hub) ActiveChatCounts(current hostlink.Session, local Local) (waiting, answering, background int) {
	h.forEachActiveChat(current, local, false, func(item ActiveChat) {
		switch {
		case item.NeedsApproval():
			waiting++
		case item.Activity.State == "answering":
			answering++
		case !item.Unread:
			background++
		}
	})
	return waiting, answering, background
}

func activeChatBucket(x ActiveChat) int {
	switch {
	case x.NeedsApproval():
		return 0
	case x.HasSwarmAlert():
		return 1
	case !x.Unread:
		return 2
	case x.IsUnreadFailed():
		return 3
	default:
		return 4
	}
}

// ActiveChats 返回侧栏所列各台上全部待审批（置顶）、协同提醒、进行中与未读完工/报错会话。
func (h *Hub) ActiveChats(current hostlink.Session, local Local) []ActiveChat {
	var out []ActiveChat
	h.forEachActiveChat(current, local, true, func(item ActiveChat) {
		out = append(out, item)
	})
	slices.SortStableFunc(out, func(x, y ActiveChat) int {
		if b := cmp.Compare(activeChatBucket(x), activeChatBucket(y)); b != 0 {
			return b
		}
		xTime := max(x.Session.Updated, x.UnreadTurnEnd)
		yTime := max(y.Session.Updated, y.UnreadTurnEnd)
		return cmp.Or(cmp.Compare(yTime, xTime), cmp.Compare(Key(x.Session), Key(y.Session)))
	})
	return out
}
