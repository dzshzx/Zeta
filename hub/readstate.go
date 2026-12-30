package hub

import (
	"context"
	"strings"

	"github.com/dzshzx/Zeta/client/hostlink"
	"github.com/dzshzx/Zeta/helper/sessionproto"
	"github.com/dzshzx/Zeta/hub/chat"
)

// SetWindowFocused 更新桌面窗口焦点状态，与 SetAway/SetPresence 完全独立（失焦绝不退订 WatchSessions）。
// 从失焦切回聚焦时尝试自动标记当前前台会话已读。主线程上调用。
func (h *Hub) SetWindowFocused(focused bool) {
	was := h.windowFocused
	h.windowFocused = focused
	if focused && !was {
		h.maybeAutoMarkRead()
	}
}

// SetReadingAtBottom 更新当前前台对话列表是否处于底部（可读到最新回合）。
// 从上翻状态滚动回底部时尝试自动标记当前前台会话已读。主线程上调用。
func (h *Hub) SetReadingAtBottom(atBottom bool) {
	was := h.readingAtBottom
	h.readingAtBottom = atBottom
	if atBottom && !was {
		h.maybeAutoMarkRead()
	}
}

func (h *Hub) isUserPresent() bool {
	return h.windowFocused && !h.effectiveAway() && !h.silent.Load()
}

func (h *Hub) unreadEntry(backend, session string) (hostlink.ReadStateEntry, bool) {
	if backend == "" || session == "" {
		return hostlink.ReadStateEntry{}, false
	}
	bySession := h.readState[backend]
	if bySession == nil {
		return hostlink.ReadStateEntry{}, false
	}
	e, ok := bySession[session]
	if !ok || e.TurnEnd <= 0 {
		return hostlink.ReadStateEntry{}, false
	}
	if s, found := h.Session(backend, session); found && s.Archived {
		return hostlink.ReadStateEntry{}, false
	}
	seen := max(e.SeenAt, h.pendingRead[Key(hostlink.Session{Backend: backend, ID: session})])
	if e.TurnEnd <= seen {
		return hostlink.ReadStateEntry{}, false
	}
	e.SeenAt = seen
	return e, true
}

func (h *Hub) snapshotUnread(backend string) map[string]bool {
	out := map[string]bool{}
	for sid := range h.readState[backend] {
		if _, unread := h.unreadEntry(backend, sid); unread {
			out[sid] = true
		}
	}
	return out
}

func (h *Hub) readStateReceived(backend string, u hostlink.ReadStateUpdate) {
	priorUnread := h.snapshotUnread(backend)
	if u.Full {
		next := make(map[string]hostlink.ReadStateEntry, len(u.Entries))
		for sid, e := range u.Entries {
			if sid == "" || e.Empty() {
				continue
			}
			next[sid] = e
		}
		h.readState[backend] = next
		prefix := backend + "/"
		for key, pending := range h.pendingRead {
			sid, ok := strings.CutPrefix(key, prefix)
			if !ok {
				continue
			}
			entry, exists := next[sid]
			if !exists || entry.TurnEnd == 0 || entry.SeenAt >= pending {
				delete(h.pendingRead, key)
				continue
			}
			h.sendPendingRead(backend, sid)
		}
		for key := range h.lastAlertedTurnEnd {
			sid, ok := strings.CutPrefix(key, prefix)
			if !ok {
				continue
			}
			if _, exists := next[sid]; !exists {
				delete(h.lastAlertedTurnEnd, key)
			}
		}
		for sid := range priorUnread {
			if _, stillUnread := h.unreadEntry(backend, sid); !stillUnread {
				h.emitSessionRead(backend, sid)
			}
		}
		// 全量快照仅同步未读角标与待办中心，绝不补发历史积压的 AlertFinished 弹窗。
	} else {
		bySession := h.readState[backend]
		if bySession == nil && len(u.Entries) > 0 {
			bySession = map[string]hostlink.ReadStateEntry{}
			h.readState[backend] = bySession
		}
		for _, sid := range u.Remove {
			if sid == "" {
				continue
			}
			key := Key(hostlink.Session{Backend: backend, ID: sid})
			delete(bySession, sid)
			delete(h.pendingRead, key)
			delete(h.lastAlertedTurnEnd, key)
			if priorUnread[sid] {
				h.emitSessionRead(backend, sid)
			}
		}
		for sid, next := range u.Entries {
			if sid == "" {
				continue
			}
			key := Key(hostlink.Session{Backend: backend, ID: sid})
			prev := bySession[sid]
			if next.Empty() {
				delete(bySession, sid)
				delete(h.pendingRead, key)
				delete(h.lastAlertedTurnEnd, key)
				if priorUnread[sid] {
					h.emitSessionRead(backend, sid)
				}
				continue
			}
			bySession[sid] = next
			if pending := h.pendingRead[key]; pending > 0 && (next.TurnEnd == 0 || next.SeenAt >= pending) {
				delete(h.pendingRead, key)
			}
			_, nowUnread := h.unreadEntry(backend, sid)
			if priorUnread[sid] && !nowUnread {
				h.emitSessionRead(backend, sid)
			} else if nowUnread && next.TurnEnd > prev.TurnEnd {
				h.maybeAlertFinished(backend, sid, next.TurnEnd, next.TurnOutcome, next.TurnPreview)
			}
		}
	}
	h.revs.Sessions++
	h.revs.Side++
	h.changed()
	h.maybeAutoMarkRead()
}

func (h *Hub) maybeAlertFinished(backend, sid string, turnEnd int64, outcome, preview string) {
	if backend == "" || sid == "" || outcome == chat.OutcomeStopped {
		return
	}
	if s, ok := h.Session(backend, sid); ok && s.Archived {
		return
	}
	if h.showing(backend, sid) {
		if e := h.convs.foreground(); e != nil && e.conv != nil {
			return
		}
		if h.isUserPresent() && h.readingAtBottom {
			return
		}
	}
	key := Key(hostlink.Session{Backend: backend, ID: sid})
	if turnEnd > 0 {
		if e, ok := h.readState[backend][sid]; ok && e.TurnEnd >= turnEnd && e.SeenAt >= turnEnd {
			return
		}
		if h.pendingRead[key] >= turnEnd {
			return
		}
		if turnEnd <= h.lastAlertedTurnEnd[key] {
			return
		}
		h.lastAlertedTurnEnd[key] = turnEnd
	}
	h.alert(backend, sid, AlertFinished, outcome, preview)
}

func (h *Hub) maybeAutoMarkRead() {
	if h.closed || !h.isUserPresent() || !h.readingAtBottom {
		return
	}
	e := h.convs.foreground()
	if e == nil || e.status != convReady || e.conv == nil || !e.conv.ReadyForRead() {
		return
	}
	sid := e.sessionID()
	if sid == "" {
		return
	}
	entry, unread := h.unreadEntry(e.backend, sid)
	if !unread {
		return
	}
	observed := e.conv.ObservedTurnEnd()
	if observed <= 0 {
		return
	}
	upTo := min(entry.TurnEnd, observed)
	h.markReadUpTo(hostlink.Session{Backend: e.backend, ID: sid}, upTo)
}

// MarkSeen 手动将某条未读会话标记为已读（推进至当前已知 TurnEnd），并同步远端核心、侧栏与待办中心。
func (h *Hub) MarkSeen(s hostlink.Session) {
	entry, unread := h.unreadEntry(s.Backend, s.ID)
	if !unread {
		return
	}
	h.markReadUpTo(s, entry.TurnEnd)
}

func (h *Hub) markReadUpTo(s hostlink.Session, upTo int64) {
	if h.closed || s.Backend == "" || s.ID == "" || upTo <= 0 {
		return
	}
	entry, wasUnread := h.unreadEntry(s.Backend, s.ID)
	if !wasUnread {
		return
	}
	if upTo > entry.TurnEnd {
		upTo = entry.TurnEnd
	}
	if upTo <= entry.SeenAt {
		return
	}
	key := Key(s)
	h.pendingRead[key] = max(h.pendingRead[key], upTo)
	if _, stillUnread := h.unreadEntry(s.Backend, s.ID); !stillUnread {
		h.emitSessionRead(s.Backend, s.ID)
	}
	h.revs.Sessions++
	h.revs.Side++
	h.changed()
	h.sendPendingRead(s.Backend, s.ID)
}

func (h *Hub) flushPendingReads(backend string) {
	prefix := backend + "/"
	for key := range h.pendingRead {
		if sid, ok := strings.CutPrefix(key, prefix); ok {
			h.sendPendingRead(backend, sid)
		}
	}
}

func (h *Hub) sendPendingRead(backend, sid string) {
	if h.closed || h.Off(backend) {
		return
	}
	key := Key(hostlink.Session{Backend: backend, ID: sid})
	want := h.pendingRead[key]
	if want <= 0 {
		return
	}
	if cur, ok := h.readState[backend][sid]; ok && cur.TurnEnd > 0 && cur.SeenAt >= want {
		delete(h.pendingRead, key)
		return
	}
	if _, busy := h.readInFlight[key]; busy {
		return
	}
	r := h.Remote(backend)
	if r == nil {
		return
	}
	h.readInFlight[key] = want
	h.run(func() {
		ctx, cancel := context.WithTimeout(context.Background(), closeTimeout)
		defer cancel()
		resp, err := r.Core.MarkSessionRead(ctx, sid, want)
		h.post(func() {
			h.finishMarkRead(backend, sid, key, want, resp, err)
		})
	})
}

func (h *Hub) finishMarkRead(backend, sid, key string, want int64, resp sessionproto.ReadStateEntry, err error) {
	delete(h.readInFlight, key)
	if h.closed || h.hostIndex(backend) < 0 {
		return
	}
	if err != nil {
		// 离线或暂时失败：保留 pendingRead，待下次 readstate.update(full=true) 或 greeted 重试。
		return
	}
	bySession := h.readState[backend]
	cur, exists := bySession[sid]
	if !exists || resp.Empty() {
		delete(h.pendingRead, key)
		return
	}
	_, wasUnread := h.unreadEntry(backend, sid)
	prevSeen := cur.SeenAt
	if resp.TurnEnd > cur.TurnEnd {
		cur.TurnEnd = resp.TurnEnd
		cur.TurnOutcome = resp.TurnOutcome
		cur.TurnPreview = resp.TurnPreview
	}
	if resp.SeenAt > cur.SeenAt {
		cur.SeenAt = resp.SeenAt
	}
	if cur.TurnEnd > 0 && cur.SeenAt >= cur.TurnEnd {
		cur.TurnPreview = ""
	}
	bySession[sid] = cur
	if pending := h.pendingRead[key]; pending > 0 {
		if cur.SeenAt >= pending || pending <= want {
			delete(h.pendingRead, key)
		} else {
			h.sendPendingRead(backend, sid)
		}
	}
	if cur.SeenAt != prevSeen {
		if _, nowUnread := h.unreadEntry(backend, sid); wasUnread && !nowUnread {
			h.emitSessionRead(backend, sid)
		}
		h.revs.Sessions++
		h.revs.Side++
		h.changed()
	}
}

func (h *Hub) clearHostReadState(id string) {
	delete(h.readState, id)
	prefix := id + "/"
	for key := range h.pendingRead {
		if strings.HasPrefix(key, prefix) {
			delete(h.pendingRead, key)
		}
	}
	for key := range h.readInFlight {
		if strings.HasPrefix(key, prefix) {
			delete(h.readInFlight, key)
		}
	}
	for key := range h.lastAlertedTurnEnd {
		if strings.HasPrefix(key, prefix) {
			delete(h.lastAlertedTurnEnd, key)
		}
	}
}

func (h *Hub) emitSessionRead(backend, session string) {
	h.alert(backend, session, AlertRead, "", "")
	if h.hasEventHandler.Load() {
		h.emitConvEvent(ConvEvent{
			Type:      EventSessionRead,
			Backend:   backend,
			SessionID: session,
		})
	}
}
