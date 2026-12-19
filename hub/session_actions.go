package hub

import (
	"cmp"
	"errors"
	"slices"

	"github.com/dzshzx/Zeta/client/hostlink"
	"github.com/dzshzx/Zeta/helper/sessionproto"
	"github.com/dzshzx/Zeta/hub/chat"
	"github.com/dzshzx/Zeta/hub/locales"
)

// ActionConfirm 是需要界面二次确认的操作提示（标题、说明、确认按钮文案），
// 由中枢按当前界面语言统一算出，两端直接展示，不再各自拼装文案。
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

func (h *Hub) sessionStopsWork(s hostlink.Session) bool {
	var (
		local    Local
		ownAlive bool
	)
	if e := h.convs.findByIdentity(s.Backend, s.ID, "", false); e != nil && e.conv != nil {
		st := e.conv.State()
		if st.EndNeedsConfirm() {
			return true
		}
		ownAlive = !st.Blocked && st.Process
		local = LocalFromState(st)
	}
	if s.External && !ownAlive {
		return true
	}
	switch h.Status(s, local).Activity {
	case Waiting, Answering, Background:
		return true
	}
	return false
}

func (h *Hub) occupantOfSession(s hostlink.Session) *sessionproto.Occupancy {
	if e := h.convs.findByIdentity(s.Backend, s.ID, "", false); e != nil && e.conv != nil {
		st := e.conv.State()
		if st.Blocked {
			if st.Occupant != nil {
				return st.Occupant
			}
		} else if st.Process {
			return nil
		}
	}
	if s.Shared {
		return &sessionproto.Occupancy{
			Shared:         true,
			SharedNoteCode: s.SharedNoteCode,
			SharedNote:     s.SharedNote,
			Harness:        s.Harness,
		}
	}
	return nil
}

// CanEndSession 报告侧栏/列表中的会话 s 当前是否可由 Zeta 结束：未结束且未被多会话共享服务占用。
// 优先采信已打开对话的实时占用状态，再回退到列表项透出的 s.Shared，与聊天页 State.CanEnd() 同口径。
func (h *Hub) CanEndSession(s hostlink.Session) bool {
	if s.ID == "" || s.Ended {
		return false
	}
	occ := h.occupantOfSession(s)
	return occ == nil || !occ.Shared
}

// splitSharedSessions 把运行中会话拆为可由 Zeta 结束的会话与共享服务占用的说明（取首个共享占用项）。
// 共享服务（agy 共享 server、Codex app-server）一个进程托管多个对话，Zeta 不能向其发信号。
func (h *Hub) splitSharedSessions(running []hostlink.Session) (endable []hostlink.Session, sharedOcc *sessionproto.Occupancy) {
	for _, s := range running {
		if occ := h.occupantOfSession(s); occ != nil && occ.Shared {
			if sharedOcc == nil {
				sharedOcc = occ
			}
			continue
		}
		endable = append(endable, s)
	}
	return endable, sharedOcc
}

func externalEndSummary(o *sessionproto.Occupancy, harnesses []sessionproto.HarnessInfo, locale string) string {
	if o != nil && o.Shared {
		return chat.SharedNote(*o, locale)
	}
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

// RequestEndSessions 按统一口径结束 list 中仍在运行且可由 Zeta 结束的会话：
// 跳过共享服务占用的会话；若全部被共享服务占用，不弹必败的结束确认，直接通过 failed 告知原因并返回 nil；
// 否则未确认且其中存在正在进行或普通外部占用会话时返回 ActionConfirm；已确认或空闲时调用 End 并返回 nil。
func (h *Hub) RequestEndSessions(list []hostlink.Session, confirmed bool, locale string, failed func(error)) *ActionConfirm {
	running := runningSessions(list)
	if len(running) == 0 {
		return nil
	}
	endable, sharedOcc := h.splitSharedSessions(running)
	if len(endable) == 0 {
		// len(running) > 0 时未进入 endable 的项必有 sharedOcc != nil
		if failed != nil {
			failed(errors.New(chat.SharedNote(*sharedOcc, locale)))
		}
		return nil
	}
	if !confirmed && slices.ContainsFunc(endable, h.sessionStopsWork) {
		msgs := locales.In(locale)
		title := msgs.SessionBatchEndTitle(len(endable))
		if len(endable) == 1 {
			title = msgs.SessionEndTitle()
		}
		return &ActionConfirm{
			Title:   title,
			Summary: h.sessionsEndSummary(endable, locale),
			Button:  msgs.SessionEndButton(),
		}
	}
	h.End(endable, failed)
	return nil
}

// RequestArchiveSessions 按统一口径归档或取消归档 list，并编排归档前的停进程逻辑：
// 归档时仅对可由 Zeta 结束的运行中会话（排除共享服务占用）判断是否弹出结束确认与调用 End；
// 若运行中会话全部被共享服务占用，不弹必败的结束确认、不向共享服务发结束请求，直接收口本地条目并写入归档状态。
// 取消归档直接执行，不弹窗不停进程。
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
	endable, _ := h.splitSharedSessions(running)
	if !confirmed && slices.ContainsFunc(endable, h.sessionStopsWork) {
		msgs := locales.In(locale)
		title := msgs.SessionBatchArchiveTitle(len(changing))
		if len(changing) == 1 {
			title = msgs.SessionArchiveRunningTitle()
		}
		return &ActionConfirm{
			Title:   title,
			Summary: h.sessionsEndSummary(endable, locale),
			Button:  msgs.SessionArchiveButton(),
		}
	}
	for _, s := range running {
		if e := h.convs.findByIdentity(s.Backend, s.ID, "", false); e != nil && !e.keepAlive {
			h.closeEntry(e, "archived", nil)
		}
	}
	if len(endable) > 0 {
		if endFailed == nil {
			endFailed = archiveFailed
		}
		h.End(endable, endFailed)
	}
	h.SetArchived(changing, true, archiveFailed)
	return nil
}
