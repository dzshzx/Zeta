package hub

import (
	"github.com/dzshzx/Zeta/client/hostlink"
	"github.com/dzshzx/Zeta/hub/chat"
)

// Alert 是聊天窗格没开着的一个会话要提醒用户的事（Kind）。
// 聊天窗格开着的那个由界面照它自己的推送（conv.turn、conv.state 的 prompts）提醒，不经这里。
type Alert struct {
	// Session 是侧栏列表里的那个会话；列表里还没有时只有 Backend 和 ID。
	Session hostlink.Session
	Kind    AlertKind
	// Outcome 与 Preview 在 AlertFinished 时携带核心报来的本轮结局和纯文本回复开头。
	Outcome string
	Preview string
}

// AlertKind 是提醒的哪一种。
type AlertKind int

const (
	// AlertFinished：答完了一轮。
	AlertFinished AlertKind = iota
	// AlertWaiting：开始等用户批准或回答。
	AlertWaiting
	// AlertSettled：不再等用户回应了（在别处答了、被撤回、对话结束），界面据此撤掉等回应的通知。
	AlertSettled
	// AlertRead：此前未读的会话已变为已读，界面据此撤掉已完成的系统通知（不影响待审批通知）。
	AlertRead
)

// OnAlert 设收提醒的函数（界面据此发、撤系统通知），在主线程上调用；nil 是不收。
func (h *Hub) OnAlert(fn func(Alert)) { h.alerted = fn }

func alertOf(was, now hostlink.Activity) (AlertKind, bool) {
	switch {
	case now.State == "waiting" && was.State != "waiting":
		return AlertWaiting, true
	case now.TurnEnd > was.TurnEnd && now.TurnOutcome != chat.OutcomeStopped:
		return AlertFinished, true
	case was.State == "waiting" && now.State != "waiting":
		return AlertSettled, true
	}
	return 0, false
}

func (h *Hub) alert(backend, id string, kind AlertKind, outcome, preview string) {
	if h.alerted == nil {
		return
	}
	a := Alert{Session: h.listed(backend, id), Kind: kind}
	if kind == AlertFinished {
		a.Outcome, a.Preview = outcome, preview
	}
	h.alerted(a)
}
