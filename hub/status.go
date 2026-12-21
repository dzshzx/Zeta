package hub

import (
	"cmp"
	"slices"

	"github.com/dzshzx/Zeta/client/hostlink"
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

// Local 是这边聊天窗格里开着的那个对话的样子（从它的 conv.state 来）；别的会话是零值。
type Local struct {
	Waiting bool // 有等用户回应的请求
	Busy    bool // 在回答
	Tasks   int  // 还在跑的后台任务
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
	return StatusOf(
		local.Waiting || core.State == "waiting",
		local.Busy || core.State == "answering",
		max(local.Tasks, core.Tasks),
		h.unread[Key(s)],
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
			h.unread[Key(hostlink.Session{Backend: id, ID: session})] = true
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

func (h *Hub) seen(s hostlink.Session) {
	key := Key(s)
	if h.unread[key] {
		delete(h.unread, key)
		h.revs.Sessions++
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
	return a.State == "waiting" || a.State == "answering" || a.State == "background" || a.Tasks > 0
}

func (h *Hub) listed(backend, id string) hostlink.Session {
	if s, ok := h.Session(backend, id); ok {
		return s
	}
	return hostlink.Session{Backend: backend, ID: id}
}

// ActiveChat 是「进行中」列表里的一条会话：会话（列表里还没有它时只有会话号和设备）、
// 核心与当前前台窗格合成后的运行态，以及是否正是聊天窗格当前看着的对话。
type ActiveChat struct {
	Session  hostlink.Session
	Activity hostlink.Activity
	Current  bool
}

func mergeLocalActivity(core hostlink.Activity, local Local) hostlink.Activity {
	st := StatusOf(
		local.Waiting || core.State == "waiting",
		local.Busy || core.State == "answering",
		max(core.Tasks, local.Tasks),
		false,
		false,
	)
	state := core.State
	if st.Activity != Quiet {
		state = st.Activity.String()
	}
	return hostlink.Activity{
		State:       state,
		Tasks:       st.Tasks,
		TurnEnd:     core.TurnEnd,
		TurnOutcome: core.TurnOutcome,
		TurnPreview: core.TurnPreview,
	}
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

func (h *Hub) forEachActiveChat(current hostlink.Session, local Local, fn func(backend, session string, a hostlink.Activity, isCurrent bool)) {
	listed := h.Listed()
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
			if !inProgress(a) {
				continue
			}
			fn(id, session, a, isCurrent)
		}
	}
	if !seenCurrent && current.Backend != "" && slices.Contains(listed, current.Backend) {
		a := mergeLocalActivity(hostlink.Activity{}, local)
		if inProgress(a) {
			fn(current.Backend, current.ID, a, true)
		}
	}
}

// ActiveChatCounts 统计侧栏所列各台上进行中对话的各状态数量，避免为角标构造并排序完整列表。
func (h *Hub) ActiveChatCounts(current hostlink.Session, local Local) (waiting, answering, background int) {
	h.forEachActiveChat(current, local, func(_, _ string, a hostlink.Activity, _ bool) {
		switch a.State {
		case "waiting":
			waiting++
		case "answering":
			answering++
		default:
			background++
		}
	})
	return waiting, answering, background
}

// ActiveChats 返回侧栏所列各台上全部正在回答、等确认或仍有后台任务的会话（含当前前台对话与尚未分配会话号的新对话）。
// 排序只按 Updated 与会话键，不随当前前台对话变化。
func (h *Hub) ActiveChats(current hostlink.Session, local Local) []ActiveChat {
	var out []ActiveChat
	h.forEachActiveChat(current, local, func(backend, session string, a hostlink.Activity, isCurrent bool) {
		var s hostlink.Session
		if session != "" {
			s = h.listed(backend, session)
			if isCurrent {
				s = fillMissingSession(s, current)
			}
		} else {
			s = current
		}
		out = append(out, ActiveChat{Session: s, Activity: a, Current: isCurrent})
	})
	slices.SortStableFunc(out, func(x, y ActiveChat) int {
		return cmp.Or(cmp.Compare(y.Session.Updated, x.Session.Updated), cmp.Compare(Key(x.Session), Key(y.Session)))
	})
	return out
}
