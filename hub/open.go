package hub

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"log"

	"github.com/dzshzx/Zeta/client/hostlink"
	"github.com/dzshzx/Zeta/client/sshlink"
	"github.com/dzshzx/Zeta/helper/sessionproto"
	"github.com/dzshzx/Zeta/hub/chat"
	"github.com/dzshzx/Zeta/hub/locales"
)

// openRequest 是聊天窗格与后台共用的对话打开参数，统一经 openConv 查重、切焦点与分配稳定 convID。
type openRequest struct {
	foreground    bool
	keepAlive     bool
	closeWhenIdle bool
	backend       string
	session       hostlink.Session
	key           string
	keyOnly       bool
	checkCwd      bool
	phone         *bool
	mcpConfig     json.RawMessage
	unattended    *Unattended
	reuseConvID   string
	keepChat      bool
	fromActivity  bool
	done          func(conv *chat.Conversation, convID string, err error)
}

// isConvActive 报告对话此刻是否仍在进行（在回答、等确认或还有运行中的后台任务）。
func isConvActive(conv *chat.Conversation) bool {
	if conv == nil {
		return false
	}
	if conv.Busy() {
		return true
	}
	st := conv.State()
	return len(st.Prompts) > 0 || st.RunningTasks() > 0
}

// openConv 是中枢唯一的对话打开入口：在 convTable 单表内按对话身份（设备加会话号，没有会话号时加 key）统一判重。
// 已经开着或正在打开的直接复用或切焦点，不打开第二份，稳定 convID 保持不变。主线程上调用。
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
			if !req.keepChat {
				h.defocusCurrent()
			}
			h.setForeground(e.id)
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

	case convOpening:
		if req.foreground && h.convs.foregroundID != e.id {
			if !req.keepChat {
				h.defocusCurrent()
			}
			h.setForeground(e.id)
		}
		if req.done != nil {
			e.openWaiters = append(e.openWaiters, req.done)
		}
		return e.id, true

	default:
		// 仅在设备离线时命中前台失败占位
		if req.foreground {
			return e.id, true
		}
		notify(nil, "", errors.New(h.Unavailable(req.backend)))
		return "", true
	}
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
	if incoming.Harness != "" {
		out.Harness = sessionproto.NormalizeHarness(incoming.Harness)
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
	if sess.ID == "" || sess.Harness != "" {
		sess.Harness = sessionproto.NormalizeHarness(sess.Harness)
	}

	convID := req.reuseConvID
	if convID == "" {
		convID = h.convs.allocID(req.backend)
	}

	if x.Off {
		if req.foreground {
			e := &convEntry{
				id:      convID,
				backend: req.backend,
				session: sess,
				key:     req.key,
				status:  convFailed,
			}
			h.convs.add(e)
			h.setForeground(convID)
		}
		notify(nil, "", errors.New(h.Unavailable(req.backend)))
		if req.foreground {
			return convID
		}
		return ""
	}

	if !h.Usable(req.backend) {
		why := errors.New(h.Unavailable(req.backend))
		if req.foreground {
			e := &convEntry{
				id:      convID,
				backend: req.backend,
				session: sess,
				key:     req.key,
				status:  convFailed,
				problem: why,
			}
			h.convs.add(e)
			h.setForeground(convID)
		}
		notify(nil, "", why)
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
	e.setUnattended(req.unattended)
	e.lastIdent = cmp.Or(sess.ID, req.key, e.lastIdent)
	e.touchUrgent(h.convs)
	if req.done != nil {
		e.openWaiters = append(e.openWaiters, req.done)
	}
	if req.foreground {
		h.setForeground(convID)
	}

	h.launchOpenAttempt(e, x, req.phone, req.mcpConfig)
	return convID
}

func (h *Hub) launchOpenAttempt(e *convEntry, x sshlink.Host, phone *bool, mcpConfig json.RawMessage) {
	conn := h.chatConn(e.backend)
	att := &openAttempt{
		entry:    e,
		conn:     conn,
		phoneGen: h.phoneGen,
	}
	e.opening = att
	log.Printf("chat: open start conv=%s backend=%s session=%s key=%s foreground=%v keepAlive=%v",
		e.id, e.backend, e.session.ID, e.key, h.convs.foregroundID == e.id, e.keepAlive)

	opts := h.options(e.backend, e.session.Harness)
	if phone != nil {
		opts.Phone = *phone
	}
	mcpCfg := h.phoneCfg.MCPConfig
	if len(mcpConfig) > 0 {
		mcpCfg = mcpConfig
	}
	chatSpec := chat.Spec{
		Session:   e.session.ID,
		Key:       e.key,
		KeyOnly:   e.keyOnly,
		File:      e.session.File,
		Cwd:       e.session.Cwd,
		Title:     e.session.Title,
		Harness:   e.session.Harness,
		Options:   opts,
		Phone:     opts.Phone,
		MCPConfig: mcpCfg,
		BeforeOpen: func(conv *chat.Conversation) {
			att.conv.Store(conv)
			h.convs.bindConv(conv, e)
		},
	}
	checkCwd := e.checkCwd

	h.run(func() {
		var cwdProblem error
		if checkCwd {
			// 查不成（连不上等）时不拦：打开时会报连不上
			cwdProblem, _ = h.files.CheckDir(x, chatSpec.Cwd)
		}
		ctx, cancel := context.WithTimeout(context.Background(), chat.OpenTimeout)
		defer cancel()
		conv, err := conn.client.Open(ctx, chatSpec)
		h.post(func() {
			h.finishOpening(att, conv, cwdProblem, err)
		})
	})
}

func (h *Hub) finishOpening(att *openAttempt, conv *chat.Conversation, cwdProblem error, err error) {
	e := att.entry
	wasUnnamed := e.session.ID == ""
	done := func(outcome string) {
		log.Printf("chat: open done conv=%s backend=%s session=%s outcome=%s err=%v", e.id, e.backend, e.session.ID, outcome, err)
	}

	if att.abandoned || e.opening != att || h.convs.get(e.id) != e {
		done("abandoned")
		if conv != nil {
			h.convs.unbindConv(conv)
			h.closeConv(conv, nil)
		} else if created := att.conv.Load(); created != nil {
			h.convs.unbindConv(created)
		}
		h.closeIdleConnsIfAway()
		if wasUnnamed {
			h.retryPendingActivity(e.backend)
		}
		return
	}
	e.opening = nil

	if err != nil {
		done("failed")
		if created := att.conv.Load(); created != nil {
			h.convs.unbindConv(created)
		}
		h.finishFailedOpening(e, att.conn, cwdProblem, err)
		if wasUnnamed {
			h.retryPendingActivity(e.backend)
		}
		return
	}

	h.convs.bindConv(conv, e)
	e.conv = conv
	e.status = convReady
	e.cwdProblem = cwdProblem
	e.problem = nil
	e.key = cmp.Or(conv.Key(), e.key)
	e.touchUrgent(h.convs)

	// 若该对话既不在前台也不带 keepAlive，且也不是开启 trackRunning 后的进行中对话：静默释放。
	inForeground := h.convs.foregroundID == e.id
	if !inForeground {
		e.syncBackgroundState(conv.State())
	} else {
		h.notifyForegroundChange()
	}
	if !inForeground && !e.keepAlive && !(h.trackRunning && (isConvActive(conv) || h.activityInProgress(e.backend, e.session.ID))) && len(e.openWaiters) == 0 && len(e.readyWaiters) == 0 {
		done("dropped")
		h.convs.remove(e.id)
		h.convs.unbindConv(conv)
		h.closeConv(conv, nil)
		h.closeIdleConnsIfAway()
		if wasUnnamed {
			h.retryPendingActivity(e.backend)
		}
		return
	}

	if inForeground {
		done("foreground")
	} else {
		done("background")
	}

	// 将最新手机工具配置、away 状态与按实际 harness 刷新的 options 同步到刚就绪的对话，补齐打开途中变化的配置。
	openedHarness := sessionproto.NormalizeHarness(cmp.Or(conv.State().Harness, e.session.Harness))
	h.refreshOpenedOptions(e, conv, openedHarness)
	h.syncOpenedConvConfig(conv, att.phoneGen != h.phoneGen)

	notifyReadyWaiters(e, conv, nil)
	notifyOpenWaiters(e, conv, e.id, nil)
	if wasUnnamed {
		h.retryPendingActivity(e.backend)
	}
	h.reapIfIdle(e.id)
}

func (h *Hub) syncOpenedConvConfig(conv *chat.Conversation, phoneChanged bool) {
	if conv == nil {
		return
	}
	if phoneChanged {
		conv.SetDesiredPhone(h.PhoneConfig())
	}
	if !conv.SetDesiredAway(h.effectiveAway()) {
		return
	}
	h.run(func() {
		ctx, cancel := context.WithTimeout(context.Background(), closeTimeout)
		defer cancel()
		if err := conv.FlushOptions(ctx); err != nil {
			log.Printf("hub: sync opened conv config: %v", err)
		}
	})
}

func (h *Hub) refreshOpenedOptions(e *convEntry, conv *chat.Conversation, harness string) {
	if e.session.Harness != "" || harness == "" || harness == h.Harness(e.backend, "").Name {
		return
	}
	o := h.options(e.backend, harness)
	h.runTimed(chat.OpenTimeout, func(ctx context.Context) error { return conv.SetOptions(ctx, o) }, func(err error) {
		if err != nil {
			log.Printf("hub: failed to refresh opened options for conv %s: %v", e.id, err)
		}
	})
}

func (h *Hub) finishFailedOpening(e *convEntry, conn *chatConn, cwdProblem error, err error) {
	wrapped := locales.Wrap(err, locales.HubOpenFailed)
	h.dropDeadConn(e.backend, conn)

	inForeground := h.convs.foregroundID == e.id
	if inForeground && e.keyOnly && isConversationGone(err) {
		// 按 key 接回失败且核心确认对话已不存在：沿用同一 convID 回退为新对话重新打开
		e.key = ""
		e.keyOnly = false
		e.checkCwd = true
		e.status = convOpening
		x, ok := h.Host(e.backend)
		if ok && h.Usable(e.backend) {
			h.launchOpenAttempt(e, x, nil, nil)
			return
		}
	}

	notifyOpenWaiters(e, nil, "", wrapped)
	notifyReadyWaiters(e, nil, wrapped)

	if !inForeground {
		h.convs.remove(e.id)
		h.closeIdleConnsIfAway()
		return
	}
	e.status = convFailed
	e.problem = wrapped
	e.cwdProblem = cwdProblem
	e.touchUrgent(h.convs)
	h.closeIdleConnsIfAway()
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

// hasUnnamedPending 扫单表报告设备 backend 上是否存在尚不知道会话号的进行中或打开中对话：
// 此时核心推来带会话号的 conv.activity 可能指的就是它，必须暂缓按忙闲打开，避免重复开第二份。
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

// retryPendingActivity 在无会话号对话拿到会话号、停止活跃或结束打开后，按最近一份忙闲补查是否有其他进行中会话需要接回。
func (h *Hub) retryPendingActivity(backend string) {
	if !h.trackRunning || len(h.activity[backend]) == 0 || h.hasUnnamedPending(backend) {
		return
	}
	h.openRunningFromActivity(backend, h.activity[backend])
}

// abandonConnOpenings 在连接 c 关闭时作废其上的在途打开尝试，防止新连接上的重开误命中旧连接的在途请求。
// 被作废的条目由调用方接着处理（换连法后 reopenBackend 重开，断开设备前已先关掉）；没人接手的
// （例如同一条没连上过的连接上另一个对话打开失败、连接被丢掉）在本轮之后照常重开，不停在「打开中」。
func (h *Hub) abandonConnOpenings(c *chatConn) {
	var stranded []*convEntry
	for _, e := range h.convs.entries {
		if e.opening != nil && e.opening.conn == c {
			e.opening.abandoned = true
			e.opening = nil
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

// reopenBackend 扫单表在设备 id 更换连接后，统一重开该设备的全部活跃对话（前台与后台共用同一条路径），稳定 convID 保持不变。
func (h *Hub) reopenBackend(id string) {
	for _, e := range h.convs.forBackend(id) {
		h.reopenEntry(e)
	}
}

// reopenEntry 在新连接上重新打开条目 e：沿用原 convID、焦点、keepAlive、unattended 与在途等待者，
// 还没有会话号的按核心 key 接回。原连接已关闭，不再发 conv.close。
func (h *Hub) reopenEntry(e *convEntry) {
	if e == nil {
		return
	}
	wasForeground := h.convs.foregroundID == e.id
	s := e.session
	key := e.key
	if e.conv != nil {
		st := e.conv.State()
		if sid := cmp.Or(st.Session, e.conv.Session()); sid != "" {
			s.ID = sid
		}
		if st.Harness != "" {
			s.Harness = sessionproto.NormalizeHarness(st.Harness)
		}
		key = cmp.Or(e.conv.Key(), key)
		_, prevU := h.convs.unbindConv(e.conv)
		if prevU != nil {
			e.setUnattended(prevU)
		}
		e.conv = nil
	}
	if s.ID == "" || s.Harness != "" {
		s.Harness = sessionproto.NormalizeHarness(s.Harness)
	}
	if s.ID != "" {
		key = ""
	}
	if e.opening != nil {
		e.opening.abandoned = true
		e.opening = nil
	}
	if !h.Usable(e.backend) {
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
		return
	}
	e.session = s
	e.key = key
	e.keyOnly = !wasForeground && s.ID == "" && key != ""
	e.checkCwd = wasForeground && s.ID == "" && key == ""
	e.status = convOpening
	e.problem = nil
	e.cwdProblem = nil
	e.touchUrgent(h.convs)
	h.launchOpenAttempt(e, x, nil, nil)
}
