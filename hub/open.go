package hub

import (
	"cmp"
	"context"
	"errors"
	"log"
	"time"

	"github.com/dzshzx/Zeta/client/hostlink"
	"github.com/dzshzx/Zeta/client/sshlink"
	"github.com/dzshzx/Zeta/helper/coreapi"
	"github.com/dzshzx/Zeta/helper/sessionproto"
	"github.com/dzshzx/Zeta/hub/chat"
	"github.com/dzshzx/Zeta/hub/locales"
)

type openRequest struct {
	foreground    bool
	keepAlive     bool
	closeWhenIdle bool
	backend       string
	session       hostlink.Session
	key           string
	keyOnly       bool
	checkCwd      bool
	unattended    *Unattended
	reuseConvID   string
	keepChat      bool
	fromActivity  bool
	done          func(conv *chat.Conversation, convID string, err error)
}

func isConvActive(conv *chat.Conversation) bool {
	if conv == nil {
		return false
	}
	if conv.Busy() || conv.ReconnectingBusy() {
		return true
	}
	st := conv.State()
	return len(st.Prompts) > 0 || len(st.DelegatedPrompts) > 0 || st.ActiveBackgroundCount() > 0
}

func (h *Hub) openConv(req openRequest) string {
	notify := func(conv *chat.Conversation, convID string, err error) {
		if req.done != nil {
			req.done(conv, convID, err)
		}
	}

	if req.session.ID != "" || req.key != "" {
		if id, reused := h.reuseExisting(req, notify); reused {
			return id
		}
	}

	if req.fromActivity && h.hasUnnamedPending(req.backend) {
		return ""
	}

	return h.startOpen(req, notify)
}

func (h *Hub) reuseExisting(req openRequest, notify func(*chat.Conversation, string, error)) (string, bool) {
	e := h.convs.findByIdentity(req.backend, req.session.ID, req.key, h.Off(req.backend))
	if e == nil {
		return "", false
	}
	if req.keepAlive {
		e.keepAlive = true
		e.closeWhenIdle = false
		e.fromActivity = false
	}
	if req.foreground {
		e.closeWhenIdle = false
		e.fromActivity = false
	}
	if req.unattended != nil {
		e.setUnattended(req.unattended)
	}
	e.session = mergeSession(e.session, req.session)
	if req.key != "" && e.key == "" {
		e.key = req.key
	}

	switch e.status {
	case convReady:
		wasBg := h.convs.foregroundID != e.id
		if req.foreground && wasBg {
			h.focusEntry(e.id, req.keepChat)
		}
		if e.conv != nil {
			if !req.foreground || wasBg {
				e.syncBackgroundState(e.conv.State())
			} else {
				e.key = cmp.Or(e.conv.Key(), e.key)
			}
		}
		notify(e.conv, e.id, nil)
		return e.id, true

	case convOpening, convParked:
		if req.foreground && h.convs.foregroundID != e.id {
			h.focusEntry(e.id, req.keepChat)
		}
		if req.done != nil {
			e.openWaiters = append(e.openWaiters, req.done)
		}
		if e.status == convParked {
			h.reopenEntry(e)
		}
		return e.id, true

	default:
		if req.foreground {
			return e.id, true
		}
		notify(nil, "", errors.New(h.Unavailable(req.backend)))
		return "", true
	}
}

func (h *Hub) focusEntry(convID string, keepChat bool) {
	if !keepChat {
		h.defocusCurrent()
	}
	h.setForeground(convID)
}

func mergeSession(base, incoming hostlink.Session) hostlink.Session {
	out := base
	if incoming.Backend != "" {
		out.Backend = incoming.Backend
	}
	if incoming.ID != "" {
		out.ID = incoming.ID
	}
	if incoming.File != "" {
		out.File = incoming.File
	}
	if incoming.Cwd != "" {
		out.Cwd = incoming.Cwd
	}
	if incoming.Title != "" {
		out.Title = incoming.Title
	}
	if incoming.Preview != "" {
		out.Preview, out.PreviewCode = incoming.Preview, incoming.PreviewCode
	}
	if parsed, err := sessionproto.ParseHarness(incoming.Harness); err == nil {
		out.Harness = parsed
	}
	if incoming.Archived && (base.ID == "" || base.ID == incoming.ID) {
		out.Archived = true
	}
	return out
}

func (h *Hub) startOpen(req openRequest, notify func(*chat.Conversation, string, error)) string {
	x, ok := h.Host(req.backend)
	if !ok {
		notify(nil, "", errors.New(h.Unavailable(req.backend)))
		return ""
	}
	if req.foreground && !req.keepChat {
		h.defocusCurrent()
	}

	sess := req.session
	sess.Backend = req.backend
	if sess.ID == "" && sess.Harness == "" {
		sess.Harness = h.DefaultHarness(req.backend)
	} else if parsed, err := sessionproto.ParseHarness(sess.Harness); err == nil {
		sess.Harness = parsed
	}

	convID := req.reuseConvID
	if convID == "" {
		convID = h.convs.allocID(req.backend)
	}

	if x.Off {
		offErr := errors.New(h.Unavailable(req.backend))
		if req.foreground {
			e := &convEntry{
				id:      convID,
				backend: req.backend,
				session: sess,
				key:     req.key,
				status:  convFailed,
				problem: offErr,
			}
			h.convs.add(e)
			h.setForeground(convID)
		}
		notify(nil, "", offErr)
		if req.foreground {
			return convID
		}
		return ""
	}

	e := h.convs.get(convID)
	if e == nil {
		e = &convEntry{
			id:      convID,
			backend: req.backend,
		}
		h.convs.add(e)
	}
	e.session = sess
	e.key = req.key
	e.keyOnly = req.keyOnly
	e.checkCwd = req.checkCwd
	e.status = convOpening
	e.conv = nil
	e.problem = nil
	e.cwdProblem = nil
	e.handoff = Handoff{}
	e.keepAlive = e.keepAlive || req.keepAlive
	e.closeWhenIdle = req.closeWhenIdle
	e.fromActivity = req.fromActivity
	e.reopeningActive = false
	e.setUnattended(req.unattended)
	e.lastIdent = cmp.Or(sess.ID, req.key, e.lastIdent)
	e.touchUrgent(h.convs)
	if req.done != nil {
		e.openWaiters = append(e.openWaiters, req.done)
	}
	if req.foreground {
		h.setForeground(convID)
	}

	h.launchOpenAttempt(e, x)
	return convID
}

func (h *Hub) launchOpenAttempt(e *convEntry, x sshlink.Host) {
	conn := h.chatConn(e.backend)
	slot := ""
	if h.convs.foregroundID == e.id && !e.keepAlive {
		slot = "fg"
	}
	ctx, cancel := context.WithTimeout(context.Background(), chat.OpenTimeout)
	att := &openAttempt{
		entry:  e,
		conn:   conn,
		slot:   slot,
		cancel: cancel,
	}
	e.opening = att
	log.Printf("chat info: open start conv=%s backend=%s session=%s key=%s foreground=%v slot=%s keepAlive=%v",
		e.id, e.backend, e.session.ID, e.key, h.convs.foregroundID == e.id, slot, e.keepAlive)

	opts := h.options(e.backend, e.session.Harness)
	var seed *chat.Snapshot
	if e.session.ID != "" {
		if snap, ok := h.snapshotCache().Get(e.backend, e.session.ID); ok {
			seed = &snap
		}
	}
	chatSpec := chat.Spec{
		Session: e.session.ID,
		Key:     e.key,
		KeyOnly: e.keyOnly,
		File:    e.session.File,
		Cwd:     e.session.Cwd,
		Title:   e.session.Title,
		Preview: e.session.Preview,
		Harness: e.session.Harness,
		Options: opts,
		Seed:    seed,
		Slot:    slot,
		BeforeOpen: func(conv *chat.Conversation) {
			att.conv.Store(conv)
			h.convs.bindConv(conv, e)
		},
	}
	prepared := conn.client.Prepare(chatSpec)
	if seed != nil {
		e.conv = prepared
	}
	checkCwd := e.checkCwd

	h.run(func() {
		defer cancel()
		var cwdProblem error
		if checkCwd {
			cwdProblem, _ = h.files.CheckDir(x, chatSpec.Cwd)
		}
		if ctx.Err() != nil {
			h.post(func() {
				h.finishOpening(att, nil, cwdProblem, ctx.Err())
			})
			return
		}
		conn.triggerPhoneProviderSync(h, 10*time.Second)
		var conv *chat.Conversation
		err := conn.client.Attach(ctx, prepared)
		if err == nil {
			conv = prepared
		}
		h.post(func() {
			h.finishOpening(att, conv, cwdProblem, err)
		})
	})
}

func (h *Hub) abandonOpenAttempt(att *openAttempt, sendClose bool) {
	if att == nil {
		return
	}
	att.abandoned = true
	if att.cancel != nil {
		att.cancel()
	}
	created := att.conv.Load()
	if created == nil {
		return
	}
	att.conn.client.Forget(created)
	if sendClose && att.closeSent.CompareAndSwap(false, true) {
		name := created.Name()
		conn := att.conn
		h.run(func() {
			ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
			defer cancel()
			_ = coreapi.New(conn).Conv(name).Close(ctx)
		})
	}
}

func (h *Hub) finishOpening(att *openAttempt, conv *chat.Conversation, cwdProblem error, err error) {
	e := att.entry
	wasUnnamed := e.session.ID == ""
	done := func(outcome string) {
		prefix := "chat info"
		if outcome == "failed" {
			prefix = "chat"
		}
		log.Printf("%s: open done conv=%s backend=%s session=%s outcome=%s err=%v", prefix, e.id, e.backend, e.session.ID, outcome, err)
	}

	if att.abandoned || e.opening != att || h.convs.get(e.id) != e {
		done("abandoned")
		if conv != nil {
			if e.conv == conv {
				e.conv = nil
			}
			h.convs.unbindConv(conv)
			if att.closeSent.CompareAndSwap(false, true) {
				h.closeConv(conv, nil)
			} else {
				att.conn.client.Forget(conv)
			}
		} else if created := att.conv.Load(); created != nil {
			att.conn.client.Forget(created)
			if e.conv == created {
				e.conv = nil
			}
			h.convs.unbindConv(created)
		}
		h.reconcileAllHosts()
		if wasUnnamed {
			h.retryPendingActivity(e.backend)
		}
		return
	}
	e.opening = nil

	if err != nil {
		done("failed")
		if created := att.conv.Load(); created != nil {
			att.conn.client.Forget(created)
			if e.conv == created {
				e.conv = nil
			}
			h.convs.unbindConv(created)
		}
		h.finishFailedOpening(e, att.conn, cwdProblem, err)
		e.reopeningActive = false
		if wasUnnamed {
			h.retryPendingActivity(e.backend)
		}
		return
	}

	h.convs.bindConv(conv, e)
	e.conv = conv
	e.status = convReady
	e.reopeningActive = false
	e.cwdProblem = cwdProblem
	e.problem = nil
	e.key = cmp.Or(conv.Key(), e.key)
	e.touchUrgent(h.convs)

	inForeground := h.convs.foregroundID == e.id
	if !inForeground {
		e.syncBackgroundState(conv.State())
	} else {
		if wasUnnamed && e.syncNewSessionID(conv.State()) {
			e.touchMeta()
		}
		h.notifyForegroundChange()
	}
	if !inForeground && !e.keepAlive && !(h.trackRunning && (isConvActive(conv) || h.activityInProgress(e.backend, e.session.ID))) && len(e.openWaiters) == 0 && len(e.readyWaiters) == 0 {
		done("dropped")
		h.convs.remove(e.id)
		h.convs.unbindConv(conv)
		h.closeConv(conv, nil)
		h.reconcileAllHosts()
		if wasUnnamed {
			h.retryPendingActivity(e.backend)
		}
		return
	}

	if inForeground {
		done("foreground")
		h.maybeAutoMarkRead()
	} else {
		done("background")
	}

	h.syncOneConvAway(conv)

	notifyReadyWaiters(e, conv, nil)
	notifyOpenWaiters(e, conv, e.id, nil)
	if wasUnnamed {
		h.retryPendingActivity(e.backend)
	}
	h.reapIfIdle(e.id)
	if inForeground && h.effectiveAway() {
		h.scheduleAwayParkForeground()
	}
}

func (h *Hub) finishFailedOpening(e *convEntry, conn *chatConn, cwdProblem error, err error) {
	if e.conv != nil {
		h.convs.unbindConv(e.conv)
		conn.client.Forget(e.conv)
		e.conv = nil
	}
	wrapped := locales.Wrap(err, locales.HubOpenFailed)
	h.dropDeadConn(e.backend, conn)

	inForeground := h.convs.foregroundID == e.id
	if inForeground && e.keyOnly && isConversationGone(err) {
		e.key = ""
		e.keyOnly = false
		e.checkCwd = true
		e.status = convOpening
		x, ok := h.Host(e.backend)
		if ok && h.Usable(e.backend) {
			h.launchOpenAttempt(e, x)
			return
		}
	}

	notifyOpenWaiters(e, nil, "", wrapped)
	notifyReadyWaiters(e, nil, wrapped)

	if !inForeground {
		h.convs.remove(e.id)
		h.reconcileAllHosts()
		return
	}
	e.status = convFailed
	e.problem = wrapped
	e.cwdProblem = cwdProblem
	e.touchUrgent(h.convs)
	h.reconcileAllHosts()
}

func (h *Hub) activityInProgress(backend, sid string) bool {
	if sid == "" {
		return false
	}
	return inProgress(h.activity[backend][sid])
}

func isConversationGone(err error) bool {
	var coded interface{ Code() string }
	return errors.As(err, &coded) && coded.Code() == "conversation_gone"
}

func (h *Hub) hasUnnamedPending(backend string) bool {
	for _, e := range h.convs.entries {
		if e.backend != backend {
			continue
		}
		if e.status == convOpening && e.sessionID() == "" {
			return true
		}
		if e.conv != nil && e.conv.Session() == "" && isConvActive(e.conv) {
			return true
		}
	}
	return false
}

func (h *Hub) retryPendingActivity(backend string) {
	if !h.trackRunning || len(h.activity[backend]) == 0 || h.hasUnnamedPending(backend) {
		return
	}
	h.openRunningFromActivity(backend, h.activity[backend])
}

func (h *Hub) abandonConnOpenings(c *chatConn) {
	var stranded []*convEntry
	for _, e := range h.convs.entries {
		if e.opening != nil && e.opening.conn == c {
			att := e.opening
			e.opening = nil
			h.convs.unbindConv(att.conv.Load())
			h.abandonOpenAttempt(att, false)
			stranded = append(stranded, e)
		}
	}
	if len(stranded) == 0 {
		return
	}
	h.post(func() {
		for _, e := range stranded {
			if h.convs.get(e.id) == e && e.status == convOpening && e.opening == nil {
				h.reopenEntry(e)
			}
		}
	})
}

func (h *Hub) reopenBackend(id string) {
	for _, e := range h.convs.forBackend(id) {
		h.reopenEntry(e)
	}
}

func (h *Hub) reopenEntry(e *convEntry) {
	if e == nil || h.closed {
		return
	}
	wasForeground := h.convs.foregroundID == e.id
	prevStatus := e.status
	prevConv := e.conv
	wasActive := e.isActive()
	s := e.session
	key := e.key
	if e.conv != nil {
		st := e.conv.State()
		if sid := cmp.Or(st.Session, e.conv.Session()); sid != "" {
			s.ID = sid
		}
		if parsed, err := sessionproto.ParseHarness(st.Harness); err == nil {
			s.Harness = parsed
		}
		key = cmp.Or(e.conv.Key(), key)
		_, prevU := h.convs.unbindConv(e.conv)
		if prevU != nil {
			e.setUnattended(prevU)
		}
		e.conv = nil
	}
	if prevStatus == convOpening && prevConv != nil && (e.opening == nil || e.opening.conv.Load() != prevConv) {
		h.closeConv(prevConv, nil)
	}
	if s.ID == "" && s.Harness == "" {
		s.Harness = h.DefaultHarness(e.backend)
	} else if parsed, err := sessionproto.ParseHarness(s.Harness); err == nil {
		s.Harness = parsed
	}
	if s.ID != "" {
		key = ""
	}
	if e.opening != nil {
		att := e.opening
		e.opening = nil
		h.convs.unbindConv(att.conv.Load())
		h.abandonOpenAttempt(att, true)
	}
	if !h.Usable(e.backend) {
		e.reopeningActive = false
		why := errors.New(h.Unavailable(e.backend))
		if wasForeground {
			e.session = s
			e.key = key
			e.status = convFailed
			e.problem = why
			e.touchUrgent(h.convs)
			notifyOpenWaiters(e, nil, "", why)
			notifyReadyWaiters(e, nil, why)
		} else {
			h.closeEntry(e, "host_disconnected", nil)
		}
		return
	}

	x, ok := h.Host(e.backend)
	if !ok {
		e.reopeningActive = false
		return
	}
	e.reopeningActive = wasActive
	e.session = s
	e.key = key
	e.keyOnly = !wasForeground && s.ID == "" && key != ""
	e.checkCwd = wasForeground && s.ID == "" && key == ""
	e.status = convOpening
	e.problem = nil
	e.cwdProblem = nil
	e.touchUrgent(h.convs)
	h.launchOpenAttempt(e, x)
}
