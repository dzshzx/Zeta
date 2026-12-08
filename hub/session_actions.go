package hub

import (
	"cmp"
	"slices"

	"github.com/dzshzx/Zeta/client/hostlink"
	"github.com/dzshzx/Zeta/helper/sessionproto"
	"github.com/dzshzx/Zeta/hub/chat"
	"github.com/dzshzx/Zeta/hub/locales"
)

// ActionConfirm 是需要界面二次确认的操作提示（标题、说明、确认按钮文案），
// 由中枢按当前界面语言统一算出，三端直接展示，不再各自拼装文案。
type ActionConfirm struct {
	Title   string `json:"title"`
	Summary string `json:"summary"`
	Button  string `json:"button"`
}

func runningSessions(list []hostlink.Session) []hostlink.Session {
	return slices.DeleteFunc(slices.Clone(list), func(s hostlink.Session) bool {
		return s.Ended || s.ID == ""
	})
}

// sessionStopsWork 报告结束 s 是否会中断正在进行的工作或在别处运行的进程。
func (h *Hub) sessionStopsWork(s hostlink.Session) bool {
	if s.External {
		return true
	}
	var local Local
	if e := h.convs.findByIdentity(s.Backend, s.ID, "", false); e != nil && e.conv != nil {
		st := e.conv.State()
		if st.EndNeedsConfirm() {
			return true
		}
		local = LocalFromState(st)
	}
	switch h.Status(s, local).Activity {
	case Waiting, Answering, Background:
		return true
	}
	return false
}

func (h *Hub) occupantOfSession(s hostlink.Session) *sessionproto.Occupancy {
	if e := h.convs.findByIdentity(s.Backend, s.ID, "", false); e != nil && e.conv != nil {
		if st := e.conv.State(); st.Blocked {
			return st.Occupant
		}
	}
	return nil
}

func externalEndSummary(o *sessionproto.Occupancy, harnesses []sessionproto.HarnessInfo, locale string) string {
	msgs := locales.In(locale)
	place := msgs.HandoffPlaceElsewhere()
	if o != nil {
		place = cmp.Or(chat.OccupantPlace(*o, harnesses, locale), place)
	}
	return locales.SpaceWide(msgs.HandoffEndExternal(place))
}

func (h *Hub) sessionsEndSummary(running []hostlink.Session, locale string) string {
	msgs := locales.In(locale)
	switch {
	case len(running) > 1:
		return msgs.SessionEndBusyManySummary()
	case len(running) == 1 && running[0].External:
		return externalEndSummary(h.occupantOfSession(running[0]), h.Harnesses(running[0].Backend), locale)
	default:
		return msgs.SessionEndBusySummary()
	}
}

// planEndChat 判定对话 convID（空则解析为前台对话）是否可结束以及是否需要二次确认；
// 不可结束时 canEnd 为假，可结束且空闲时 canEnd 为真、confirm 为 nil，需要确认时返回带本地化文案的 ActionConfirm。
func (h *Hub) planEndChat(convID, locale string) (canEnd bool, confirm *ActionConfirm) {
	e := h.convs.resolve(convID)
	if e == nil || e.conv == nil {
		return false, nil
	}
	st := e.conv.State()
	if !st.CanEnd() {
		return false, nil
	}
	if !st.EndNeedsConfirm() {
		return true, nil
	}
	msgs := locales.In(locale)
	summary := msgs.SessionEndBusySummary()
	if st.Blocked {
		summary = externalEndSummary(st.Occupant, h.Harnesses(e.backend), locale)
	}
	return true, &ActionConfirm{
		Title:   msgs.SessionEndTitle(),
		Summary: summary,
		Button:  msgs.SessionEndButton(),
	}
}

// RequestEndChat 按统一口径结束对话 convID（空则解析为前台对话）：
// 未确认且正在进行或被外部占用时返回 ActionConfirm，不结束进程也不调用 done；
// 已确认或本端空闲时经 EndChat 结束进程并回调 done；无可结束进程时立即以 nil 回调 done。
func (h *Hub) RequestEndChat(convID string, confirmed bool, locale string, done func(error)) *ActionConfirm {
	canEnd, confirm := h.planEndChat(convID, locale)
	if !canEnd {
		if done != nil {
			done(nil)
		}
		return nil
	}
	if !confirmed && confirm != nil {
		return confirm
	}
	h.EndChat(convID, done)
	return nil
}

// TryExitChat 判断输入文本与附件数是否为纯 /exit 或 /quit 命令；命中时按与聊天页菜单一致的口径分发结束或返回二次确认，
// 未命中时返回 handled=false。
func (h *Hub) TryExitChat(convID, text string, attachments int, locale string, done func(error)) (handled bool, confirm *ActionConfirm) {
	if !sessionproto.IsExitCommand(text, attachments) {
		return false, nil
	}
	return true, h.RequestEndChat(convID, false, locale, done)
}

// RequestEndSessions 按统一口径结束 list 中仍在运行的会话：
// 未确认且其中存在正在进行或外部占用会话时返回 ActionConfirm；否则立即调用 End 并返回 nil。
func (h *Hub) RequestEndSessions(list []hostlink.Session, confirmed bool, locale string, failed func(error)) *ActionConfirm {
	running := runningSessions(list)
	if len(running) == 0 {
		return nil
	}
	if !confirmed && slices.ContainsFunc(running, h.sessionStopsWork) {
		msgs := locales.In(locale)
		title := msgs.SessionBatchEndTitle(len(running))
		if len(running) == 1 {
			title = msgs.SessionEndTitle()
		}
		return &ActionConfirm{
			Title:   title,
			Summary: h.sessionsEndSummary(running, locale),
			Button:  msgs.SessionEndButton(),
		}
	}
	h.End(running, failed)
	return nil
}

// RequestArchiveSessions 按统一口径归档或取消归档 list，并编排归档前的停进程逻辑：
// 归档时若未确认且运行中会话包含进行中或外部占用项，返回 ActionConfirm 且不做任何变更；
// 否则对仍在运行的会话先收口已打开的普通对话并结束进程，再写入归档状态。取消归档直接执行，不弹窗不停进程。
func (h *Hub) RequestArchiveSessions(list []hostlink.Session, archived, confirmed bool, locale string, endFailed, archiveFailed func(error)) *ActionConfirm {
	changing := slices.DeleteFunc(slices.Clone(list), func(s hostlink.Session) bool {
		return s.Archived == archived || s.ID == ""
	})
	if len(changing) == 0 {
		return nil
	}
	if !archived {
		h.SetArchived(changing, false, archiveFailed)
		return nil
	}
	running := runningSessions(changing)
	if !confirmed && slices.ContainsFunc(running, h.sessionStopsWork) {
		msgs := locales.In(locale)
		title := msgs.SessionBatchArchiveTitle(len(changing))
		if len(changing) == 1 {
			title = msgs.SessionArchiveRunningTitle()
		}
		return &ActionConfirm{
			Title:   title,
			Summary: h.sessionsEndSummary(running, locale),
			Button:  msgs.SessionArchiveButton(),
		}
	}
	if len(running) > 0 {
		if endFailed == nil {
			endFailed = archiveFailed
		}
		for _, s := range running {
			if e := h.convs.findByIdentity(s.Backend, s.ID, "", false); e != nil && !e.keepAlive {
				h.closeEntry(e, "archived", nil)
			}
		}
		h.End(running, endFailed)
	}
	h.SetArchived(changing, true, archiveFailed)
	return nil
}
