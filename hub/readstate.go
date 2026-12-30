package hub

import (
	"context"
	"strings"
	"time"

	"github.com/dzshzx/Zeta/client/hostlink"
	"github.com/dzshzx/Zeta/helper/sessionproto"
	"github.com/dzshzx/Zeta/hub/chat"
)

// SetWindowFocused 更新窗口焦点状态，与 SetAway/SetPresence 完全独立（失焦绝不退订 WatchSessions）。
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

func mergeReadStateEntry(a, b hostlink.ReadStateEntry) hostlink.ReadStateEntry {
	out := a
	if b.TurnEnd > out.TurnEnd {
		out.TurnEnd = b.TurnEnd
		out.TurnOutcome = b.TurnOutcome
		out.TurnPreview = b.TurnPreview
	} else if b.TurnEnd == out.TurnEnd {
		if out.TurnOutcome == "" {
			out.TurnOutcome = b.TurnOutcome
		}
		if out.TurnPreview == "" {
			out.TurnPreview = b.TurnPreview
		}
	}
	if b.SeenAt > out.SeenAt {
		out.SeenAt = b.SeenAt
	}
	if out.TurnEnd > 0 && out.SeenAt >= out.TurnEnd {
		out.TurnPreview = ""
	}
	return out
}

// IsTurnRead 报告指定会话的 turnEnd 回合是否已被本端或远端确认已读（含乐观 pendingRead 水位）。主线程上调用。
func (h *Hub) IsTurnRead(backend, session string, turnEnd int64) bool {
	if backend == "" || session == "" || turnEnd <= 0 {
		return false
	}
	key := Key(hostlink.Session{Backend: backend, ID: session})
	seen := max(h.readState[backend][session].SeenAt, h.pendingRead[key])
	return seen >= turnEnd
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
		prev := h.readState[backend]
		next := make(map[string]hostlink.ReadStateEntry, len(u.Entries))
		for sid, e := range u.Entries {
			if sid == "" || e.Empty() {
				continue
			}
			// 重连全量快照可能晚于 chatConn 的 finishMarkRead 到达；对仍存在的会话做单调格合并，避免已确认的 SeenAt/TurnEnd 短暂回退。
			if old, ok := prev[sid]; ok {
				e = mergeReadStateEntry(old, e)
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
				h.clearReadRetry(key)
				continue
			}
			h.clearReadRetry(key)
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
		for key, finTurnEnd := range h.localFinishedTurnEnd {
			sid, ok := strings.CutPrefix(key, prefix)
			if !ok {
				continue
			}
			entry, exists := next[sid]
			if !exists || entry.TurnEnd == 0 || entry.SeenAt >= finTurnEnd {
				delete(h.localFinishedTurnEnd, key)
				h.emitSessionRead(backend, sid)
			}
		}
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
			h.clearReadRetry(key)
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
			merged := mergeReadStateEntry(prev, next)
			bySession[sid] = merged
			if pending := h.pendingRead[key]; pending > 0 && (merged.TurnEnd == 0 || merged.SeenAt >= pending) {
				delete(h.pendingRead, key)
				h.clearReadRetry(key)
			}
			_, nowUnread := h.unreadEntry(backend, sid)
			if priorUnread[sid] && !nowUnread {
				h.emitSessionRead(backend, sid)
			} else if nowUnread && merged.TurnEnd > prev.TurnEnd {
				h.maybeAlertFinished(backend, sid, merged.TurnEnd, merged.TurnOutcome, merged.TurnPreview)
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
	observed := e.conv.ObservedTurnEnd()
	if observed <= 0 {
		return
	}
	key := Key(hostlink.Session{Backend: e.backend, ID: sid})
	entry := h.readState[e.backend][sid]
	knownSeen := max(entry.SeenAt, h.pendingRead[key])
	var upTo int64
	if h.watches[e.backend] == nil {
		upTo = observed
	} else {
		unreadEntry, unread := h.unreadEntry(e.backend, sid)
		if !unread {
			return
		}
		upTo = min(unreadEntry.TurnEnd, observed)
	}
	if upTo <= knownSeen {
		return
	}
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
	key := Key(s)
	watched := h.watches[s.Backend] != nil
	entry, wasUnread := h.unreadEntry(s.Backend, s.ID)
	if watched {
		if !wasUnread {
			return
		}
		if upTo > entry.TurnEnd {
			upTo = entry.TurnEnd
		}
		if upTo <= entry.SeenAt {
			return
		}
	} else {
		if cur, found := h.Session(s.Backend, s.ID); found && cur.Archived {
			return
		}
		knownSeen := max(h.readState[s.Backend][s.ID].SeenAt, h.pendingRead[key])
		if upTo <= knownSeen {
			return
		}
	}
	h.pendingRead[key] = max(h.pendingRead[key], upTo)
	if wasUnread {
		if _, stillUnread := h.unreadEntry(s.Backend, s.ID); !stillUnread {
			h.emitSessionRead(s.Backend, s.ID)
		}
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
			h.clearReadRetry(key)
			h.sendPendingRead(backend, sid)
		}
	}
}

func (h *Hub) stopReadRetryTimer(key string) {
	h.readRetryMu.Lock()
	timer := h.readRetryTimers[key]
	delete(h.readRetryTimers, key)
	h.readRetryMu.Unlock()
	if timer != nil {
		timer.Stop()
	}
}

func (h *Hub) clearReadRetry(key string) {
	h.stopReadRetryTimer(key)
	delete(h.readRetryAttempt, key)
}

func (h *Hub) stopAllReadRetryTimers() {
	h.readRetryMu.Lock()
	timers := make([]*time.Timer, 0, len(h.readRetryTimers))
	for key, timer := range h.readRetryTimers {
		delete(h.readRetryTimers, key)
		if timer != nil {
			timers = append(timers, timer)
		}
	}
	h.readRetryMu.Unlock()
	for _, timer := range timers {
		timer.Stop()
	}
}

func (h *Hub) scheduleReadRetry(backend, sid, key string) {
	if h.closed || h.Off(backend) || h.pendingRead[key] <= 0 {
		return
	}
	attempt := h.readRetryAttempt[key] + 1
	h.readRetryAttempt[key] = attempt
	delay := h.retryDelay(attempt)

	h.readRetryMu.Lock()
	if old := h.readRetryTimers[key]; old != nil {
		old.Stop()
	}
	var timer *time.Timer
	timer = time.AfterFunc(delay, func() {
		h.readRetryMu.Lock()
		if h.readRetryTimers[key] != timer {
			h.readRetryMu.Unlock()
			return
		}
		delete(h.readRetryTimers, key)
		h.readRetryMu.Unlock()
		h.post(func() {
			if h.closed {
				return
			}
			h.sendPendingRead(backend, sid)
		})
	})
	h.readRetryTimers[key] = timer
	h.readRetryMu.Unlock()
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
		h.clearReadRetry(key)
		return
	}
	if _, busy := h.readInFlight[key]; busy {
		h.readNeedsResend[key] = true
		return
	}
	r := h.Remote(backend)
	if r == nil {
		return
	}
	h.stopReadRetryTimer(key)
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
	resend := h.readNeedsResend[key]
	delete(h.readNeedsResend, key)
	if h.closed || h.hostIndex(backend) < 0 {
		return
	}
	if err != nil {
		if resend {
			h.clearReadRetry(key)
			h.sendPendingRead(backend, sid)
		} else {
			h.scheduleReadRetry(backend, sid, key)
		}
		return
	}
	h.clearReadRetry(key)
	watched := h.watches[backend] != nil
	bySession := h.readState[backend]
	cur, exists := bySession[sid]
	if resp.Empty() || (!exists && watched) {
		delete(h.pendingRead, key)
		return
	}
	if !exists {
		if bySession == nil {
			bySession = map[string]hostlink.ReadStateEntry{}
			h.readState[backend] = bySession
		}
	}
	_, wasUnread := h.unreadEntry(backend, sid)
	prevTurnEnd := cur.TurnEnd
	prevSeen := cur.SeenAt
	cur = mergeReadStateEntry(cur, hostlink.ReadStateEntry(resp))
	bySession[sid] = cur
	if pending := h.pendingRead[key]; pending > 0 {
		if cur.SeenAt >= pending || pending <= want {
			delete(h.pendingRead, key)
		} else {
			h.sendPendingRead(backend, sid)
		}
	}
	if cur.TurnEnd != prevTurnEnd || cur.SeenAt != prevSeen {
		_, nowUnread := h.unreadEntry(backend, sid)
		if watched && cur.TurnEnd > prevTurnEnd && nowUnread {
			h.maybeAlertFinished(backend, sid, cur.TurnEnd, cur.TurnOutcome, cur.TurnPreview)
		}
		if wasUnread && !nowUnread {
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
	for key := range h.readNeedsResend {
		if strings.HasPrefix(key, prefix) {
			delete(h.readNeedsResend, key)
		}
	}
	for key := range h.readRetryAttempt {
		if strings.HasPrefix(key, prefix) {
			delete(h.readRetryAttempt, key)
		}
	}
	h.readRetryMu.Lock()
	var timers []*time.Timer
	for key, timer := range h.readRetryTimers {
		if strings.HasPrefix(key, prefix) {
			delete(h.readRetryTimers, key)
			if timer != nil {
				timers = append(timers, timer)
			}
		}
	}
	h.readRetryMu.Unlock()
	for _, timer := range timers {
		timer.Stop()
	}
	for key := range h.lastAlertedTurnEnd {
		if strings.HasPrefix(key, prefix) {
			delete(h.lastAlertedTurnEnd, key)
		}
	}
	for key := range h.localFinishedTurnEnd {
		if strings.HasPrefix(key, prefix) {
			delete(h.localFinishedTurnEnd, key)
		}
	}
}

func (h *Hub) emitSessionRead(backend, session string) {
	delete(h.localFinishedTurnEnd, Key(hostlink.Session{Backend: backend, ID: session}))
	h.alert(backend, session, AlertRead, "", "")
	if h.hasEventHandler.Load() {
		h.emitConvEvent(ConvEvent{
			Type:      EventSessionRead,
			Backend:   backend,
			SessionID: session,
		})
	}
}
