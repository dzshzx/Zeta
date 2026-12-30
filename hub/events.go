package hub

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"

	"github.com/dzshzx/Zeta/client/hostlink"
	"github.com/dzshzx/Zeta/client/sshlink"
	"github.com/dzshzx/Zeta/helper/coreapi"
	"github.com/dzshzx/Zeta/helper/prompt"
	"github.com/dzshzx/Zeta/hub/chat"
	"github.com/egoist/mygo/i18n"
)

// 结构化对话与主机级手机工具事件种类（面向 Android 等需要监听全部活跃对话与手机工具事件的宿主）。
const (
	EventTurnEnding         = "turnEnding"
	EventTurnFinished       = "turnFinished"
	EventPendingChanged     = "pendingChanged"
	EventPhoneCall          = "phone.call"
	EventPhoneReplyStarted  = "phone.reply_started"
	EventPhoneCancel        = "phone.cancel"
	EventPhoneClientClosed  = "phone.client_closed"
	EventPhoneProviderReady = "phone.provider_ready"
	EventConvRekey          = "conv_rekey"
	EventConvClosed         = "conv_closed"
	EventPhoneCleanup       = "phone_cleanup"
	EventSessionRead        = "sessionRead"
)

func isHostPhonePush(t string) bool {
	switch t {
	case EventPhoneCall, EventPhoneReplyStarted, EventPhoneCancel, EventPhoneClientClosed:
		return true
	}
	return false
}

// PhoneProviderConfig 是手机提供端向每台已连接主机核心登记的快照（phone.register / phone.unregister）。
type PhoneProviderConfig struct {
	Enabled      bool              `json:"enabled"`
	KeepAlive    bool              `json:"keep_alive,omitempty"`
	Tools        []json.RawMessage `json:"tools,omitempty"`
	Instructions string            `json:"instructions,omitempty"`
	Device       string            `json:"device,omitempty"`
	DeviceID     string            `json:"device_id,omitempty"`
}

// Unattended 标识一次后台无界面运行（定时任务或通知触发）的运行元数据。
type Unattended struct {
	RunID        string `json:"run_id,omitempty"`
	Name         string `json:"name,omitempty"`
	Source       string `json:"source,omitempty"`
	OnlyOnChange bool   `json:"only_on_change,omitempty"`
}

// ConvEvent 是活跃对话（当前对话、后台对话、openRunning 接回对话、无界面定时/通知对话）发出的强类型结构化事件。
type ConvEvent struct {
	Type       string          `json:"type"`
	ConvID     string          `json:"conv_id"`
	Backend    string          `json:"backend"`
	SessionID  string          `json:"session_id,omitempty"`
	Key        string          `json:"key,omitempty"`
	FromKey    string          `json:"from_key,omitempty"`
	ToKey      string          `json:"to_key,omitempty"`
	Title      string          `json:"title,omitempty"`
	Stopped    bool            `json:"stopped,omitempty"`
	Outcome    string          `json:"outcome,omitempty"`
	Text       string          `json:"text,omitempty"`
	Preview    string          `json:"preview,omitempty"`
	Answer     string          `json:"answer,omitempty"`
	Busy       bool            `json:"busy,omitempty"`
	Prompts    []prompt.Prompt `json:"prompts,omitempty"`
	Unattended *Unattended     `json:"unattended,omitempty"`
	Payload    json.RawMessage `json:"payload,omitempty"`
	Reason     string          `json:"reason,omitempty"`
}

// OnConvEvent 设置接收全部活跃对话结构化事件的回调（主线程上调用）；传 nil 关闭监听。
func (h *Hub) OnConvEvent(fn func(ConvEvent)) {
	h.onConvEvent = fn
	h.hasEventHandler.Store(fn != nil)
}

// SetTrackRunning 开关按核心忙闲（conv.activity）自动在后台接回正在进行的会话；默认关闭（仅 Android 启用）。
func (h *Hub) SetTrackRunning(on bool) {
	h.trackRunning = on
}

// PhoneProvider 返回当前手机工具提供端配置快照的深拷贝。可在任意 goroutine 调用。
func (h *Hub) PhoneProvider() PhoneProviderConfig {
	_, cfg := h.phoneSnapshot()
	return cfg
}

// phoneSnapshot 在同一把读锁下原子快照手机工具提供端的代次与配置深拷贝。
func (h *Hub) phoneSnapshot() (uint64, PhoneProviderConfig) {
	h.phoneMu.RLock()
	gen := h.phoneGen
	cfg := h.phoneProvider
	tools := make([]json.RawMessage, len(cfg.Tools))
	for i, t := range cfg.Tools {
		tools[i] = slices.Clone(t)
	}
	h.phoneMu.RUnlock()
	cfg.Tools = tools
	return gen, cfg
}

func (h *Hub) phoneKeepAliveEnabled() bool {
	h.phoneMu.RLock()
	on := h.phoneProvider.KeepAlive
	h.phoneMu.RUnlock()
	return on
}

func phoneRegEqual(a, b PhoneProviderConfig) bool {
	if a.Enabled != b.Enabled ||
		a.Instructions != b.Instructions ||
		a.Device != b.Device ||
		a.DeviceID != b.DeviceID ||
		len(a.Tools) != len(b.Tools) {
		return false
	}
	for i := range a.Tools {
		if !bytes.Equal(a.Tools[i], b.Tools[i]) {
			return false
		}
	}
	return true
}

func (h *Hub) ensurePhoneKeepAliveConns() {
	if !h.phoneKeepAliveEnabled() {
		return
	}
	for _, x := range h.hosts {
		if !x.Off {
			h.chatConn(x.ID)
		}
	}
}

// SetPhoneProvider 更新手机提供端开关与工具清单快照，并同步到当前所有已连接的设备核心。主线程上调用。
func (h *Hub) SetPhoneProvider(cfg PhoneProviderConfig) {
	tools := make([]json.RawMessage, len(cfg.Tools))
	for i, t := range cfg.Tools {
		tools[i] = slices.Clone(t)
	}
	cfg.Tools = tools
	cfg.KeepAlive = cfg.Enabled && cfg.KeepAlive
	h.phoneMu.Lock()
	prev := h.phoneProvider
	h.phoneProvider = cfg
	changed := !phoneRegEqual(prev, cfg)
	if changed {
		h.phoneGen++
	}
	h.phoneMu.Unlock()

	if changed {
		for _, c := range h.conns {
			conn := c
			h.run(func() {
				conn.syncPhoneProvider(context.Background(), h, closeTimeout)
			})
		}
	}
	if cfg.KeepAlive {
		h.ensurePhoneKeepAliveConns()
	} else if prev.KeepAlive {
		h.reconcileAllHosts()
	}
}

// PhoneReply 回送主机级 phone.call 的执行结果给对应设备核心，并在在途调用归零后复查退后台收连接。主线程上调用。
func (h *Hub) PhoneReply(backend, requestID string, response json.RawMessage, done func(error)) {
	finish := func(err error) {
		if done != nil {
			done(err)
		}
	}
	if requestID == "" {
		finish(errors.New("missing request_id"))
		return
	}
	c := h.conns[backend]
	if c == nil {
		finish(errors.New("host not connected"))
		return
	}
	if len(strings.TrimSpace(string(response))) == 0 {
		response = json.RawMessage(`{}`)
	}
	h.run(func() {
		ctx, cancel := context.WithTimeout(context.Background(), closeTimeout)
		defer cancel()
		err := coreapi.New(c).PhoneReply(ctx, requestID, response)
		c.decPhoneInFlight()
		h.post(func() {
			finish(err)
			h.reconcileHost(backend)
		})
	})
}

// PhoneSyncNotifications 将手机端的一批完整通知同步到对应已连接设备核心，不增加 phoneInFlight，不阻断核心闲置退出。主线程上调用。
func (h *Hub) PhoneSyncNotifications(backend string, p coreapi.PhoneSyncNotificationsParams, done func(coreapi.PhoneSyncNotificationsResult, error)) {
	finish := func(res coreapi.PhoneSyncNotificationsResult, err error) {
		if done != nil {
			done(res, err)
		}
	}
	c := h.conns[backend]
	if c == nil {
		finish(coreapi.PhoneSyncNotificationsResult{}, errors.New("host not connected"))
		return
	}
	h.run(func() {
		ctx, cancel := context.WithTimeout(context.Background(), closeTimeout)
		defer cancel()
		res, err := coreapi.New(c).PhoneSyncNotifications(ctx, p)
		h.post(func() {
			finish(res, err)
		})
	})
}

// ConvID 返回设备 backend 上对话 conv 的稳定标识（未登记时补登）；conv 为 nil 时返回空串。
// 标识形如「设备/序号」，在这个中枢里只发一次：对话的名字（chat.Client 里的 w1、w2）在连接重建后会从头再来，
// 拿它当标识时客户端手里的旧编号会指到另一个对话上。
func (h *Hub) ConvID(backend string, conv *chat.Conversation) string {
	if conv == nil {
		return ""
	}
	st := conv.State()
	return h.convs.ensureTracked(backend, conv, cmp.Or(conv.Session(), st.Key), st.EffectivePrompts()).id
}

func cloneUnattended(u *Unattended) *Unattended {
	if u == nil {
		return nil
	}
	cp := *u
	return &cp
}

func (h *Hub) metaSnapshot(backend string, conv *chat.Conversation) (convID string, u *Unattended) {
	if conv == nil {
		return "", nil
	}
	st := conv.State()
	e := h.convs.ensureTracked(backend, conv, cmp.Or(conv.Session(), st.Key), st.EffectivePrompts())
	return e.id, cloneUnattended(e.unattended)
}

func (h *Hub) emitConvEvent(ev ConvEvent) {
	if h.onConvEvent == nil {
		return
	}
	sshlink.RunSafe("hub.onConvEvent", func() { h.onConvEvent(ev) })
}

func (h *Hub) wireClientEvents(backend string, cl *chat.Client) {
	cl.SetEvents(chat.Events{
		OnState: func(conv *chat.Conversation, prev, next chat.State) {
			h.post(func() { h.handleStateEvent(backend, conv, prev, next) })
		},
		OnReadReady: func(conv *chat.Conversation) {
			h.post(h.maybeAutoMarkRead)
		},
		OnTurnFinish: func(conv *chat.Conversation, turn chat.Turn, answer string, clearBusy func()) {
			if !h.hasEventHandler.Load() {
				clearBusy()
				if turn.Phase == chat.TurnFinished && turn.TurnEnd > 0 {
					h.post(h.maybeAutoMarkRead)
				}
				return
			}
			h.post(func() { h.handleTurnFinish(backend, conv, turn, answer, clearBusy) })
		},
		OnClose: func(conv *chat.Conversation, key, session string) {
			h.post(func() { h.emitConvClosed(backend, conv, key, session, "closed") })
		},
	})
}

func (h *Hub) handleHostPhonePush(backend string, c *chatConn, kind string, raw []byte) {
	var head struct {
		Conv      string `json:"conv"`
		ConvKey   string `json:"conv_key"`
		SessionID string `json:"session_id"`
	}
	_ = json.Unmarshal(raw, &head)

	var conv *chat.Conversation
	if head.Conv != "" && c != nil {
		conv = c.client.ConversationByName(head.Conv)
	}
	if conv == nil {
		conv = h.findTrackedConv(backend, head.SessionID, head.ConvKey)
	}

	ev := ConvEvent{
		Type:      kind,
		Backend:   backend,
		SessionID: head.SessionID,
		Key:       head.ConvKey,
		Payload:   json.RawMessage(raw),
	}
	if conv != nil {
		convID, u := h.metaSnapshot(backend, conv)
		st := conv.State()
		ev.ConvID = convID
		ev.SessionID = cmp.Or(conv.Session(), head.SessionID)
		ev.Key = cmp.Or(st.Key, head.ConvKey)
		ev.Title = h.convTitle(backend, conv, st)
		ev.Unattended = u
	} else if e := h.findParkedEntry(backend, head.SessionID, head.ConvKey); e != nil {
		ev.ConvID = e.id
		ev.SessionID = cmp.Or(e.session.ID, head.SessionID)
		ev.Key = cmp.Or(e.key, head.ConvKey)
		ev.Title = e.session.Label()
		ev.Unattended = cloneUnattended(e.unattended)
	}
	h.emitConvEvent(ev)
}

func (h *Hub) findParkedEntry(backend, sessionID, convKey string) *convEntry {
	if sessionID == "" && convKey == "" {
		return nil
	}
	for _, e := range h.convs.entries {
		if e.backend != backend || e.status != convParked {
			continue
		}
		if (sessionID != "" && e.session.ID == sessionID) || (convKey != "" && e.key == convKey) {
			return e
		}
	}
	return nil
}

func (h *Hub) findTrackedConv(backend, sessionID, convKey string) *chat.Conversation {
	if sessionID == "" && convKey == "" {
		return nil
	}
	for _, e := range h.convs.entries {
		if e.backend != backend {
			continue
		}
		conv := e.activeOrPendingConv()
		if conv == nil {
			continue
		}
		if sessionID != "" && (conv.Session() == sessionID || e.session.ID == sessionID) {
			return conv
		}
		if convKey != "" && (conv.State().Key == convKey || e.key == convKey) {
			return conv
		}
	}
	return nil
}

func isSharedBlocked(st chat.State) bool {
	return st.Blocked && st.Occupant != nil && st.Occupant.Shared
}

func (h *Hub) syncForegroundState(e *convEntry, prev, next chat.State) {
	changed := false
	if next.Key != "" && e.key != next.Key {
		e.key = next.Key
		changed = true
	}
	if e.syncNewSessionID(next) {
		changed = true
	}
	if changed {
		e.touchMeta()
	}
	if prev.Session != next.Session || ((next.Session != "" || e.session.ID != "") && LocalFromState(prev) != LocalFromState(next)) {
		h.revs.Sessions++
	}
	if prev.Session != next.Session {
		h.notifyForegroundChange()
	}
}

func (h *Hub) handleStateEvent(backend string, conv *chat.Conversation, prev, next chat.State) {
	e := h.convs.ensureTracked(backend, conv, cmp.Or(prev.Session, prev.Key), prev.EffectivePrompts())
	convID := e.id
	u := cloneUnattended(e.unattended)

	newIdent := cmp.Or(next.Session, next.Key)
	var rekeyFrom, rekeyTo string
	if newIdent != "" {
		switch {
		case prev.Session == "" && next.Session != "":
			rekeyFrom = cmp.Or(e.lastIdent, prev.Key, conv.Name())
			rekeyTo = next.Session
		case e.lastIdent != "" && e.lastIdent != newIdent:
			rekeyFrom = e.lastIdent
			rekeyTo = newIdent
		}
		e.lastIdent = newIdent
	}

	effPrompts := next.EffectivePrompts()
	nextSig := promptSignature(effPrompts)
	promptsChanged := !slices.Equal(e.lastPrompts, nextSig)
	if promptsChanged {
		e.lastPrompts = nextSig
	}

	if prev.Session != "" && next.Session != "" && prev.Session != next.Session && e.session.ID != next.Session {
		e.session = MergeCurrentSession(&Chat{Backend: backend}, &next)
		e.touchMeta()
	}
	if e.id != h.convs.foregroundID {
		e.syncBackgroundState(next)
	} else {
		h.syncForegroundState(e, prev, next)
	}
	if sid := cmp.Or(next.Session, e.session.ID); sid != "" {
		sharedChanged := isSharedBlocked(prev) != isSharedBlocked(next)
		ownedChanged := (!prev.Blocked && prev.Process) != (!next.Blocked && next.Process)
		if sharedChanged || (ownedChanged && func() bool { s, ok := h.Session(backend, sid); return ok && s.Shared }()) {
			h.revs.Sessions++
		}
	}

	gainedSession := prev.Session == "" && next.Session != ""
	unnamedStopped := conv.Session() == "" && !isConvActive(conv) && (prev.Busy || len(prev.Prompts) > 0 || prev.ActiveBackgroundCount() > 0)

	rekeyed := rekeyFrom != "" && rekeyTo != "" && rekeyFrom != rekeyTo
	if rekeyed || promptsChanged {
		title := h.convTitle(backend, conv, next)
		if rekeyed {
			h.emitConvEvent(ConvEvent{
				Type:       EventConvRekey,
				ConvID:     convID,
				Backend:    backend,
				SessionID:  next.Session,
				Key:        next.Key,
				FromKey:    rekeyFrom,
				ToKey:      rekeyTo,
				Title:      title,
				Unattended: u,
			})
		}
		if promptsChanged {
			list := slices.Clone(effPrompts)
			if list == nil {
				list = []prompt.Prompt{}
			}
			h.emitConvEvent(ConvEvent{
				Type:       EventPendingChanged,
				ConvID:     convID,
				Backend:    backend,
				SessionID:  cmp.Or(next.Session, conv.Session()),
				Key:        next.Key,
				Title:      title,
				Prompts:    list,
				Unattended: u,
			})
		}
	}
	if gainedSession || unnamedStopped {
		h.retryPendingActivity(backend)
	}
	if e.id == h.convs.foregroundID {
		h.maybeAutoMarkRead()
	}
	h.reapIfIdle(convID)
	if h.silent.Load() && !h.grace.Load() {
		h.reconcileHost(backend)
	} else if convID == h.convs.foregroundID && h.effectiveAway() {
		h.scheduleAwayParkForeground()
	}
}

func (h *Hub) reapIfIdle(convID string) {
	if convID == "" || convID == h.convs.foregroundID {
		return
	}
	e := h.convs.get(convID)
	if e == nil || e.keepAlive || !e.closeWhenIdle {
		return
	}
	if e.conv != nil && isConvActive(e.conv) {
		return
	}
	if e.conv == nil && e.status != convParked {
		return
	}
	if e.fromActivity && h.trackRunning && h.activityInProgress(e.backend, e.sessionID()) {
		return
	}
	h.convs.remove(convID)
	if e.conv != nil {
		h.closeConv(e.conv, nil)
	}
}

func (h *Hub) handleTurnFinish(backend string, conv *chat.Conversation, turn chat.Turn, answer string, clearBusy func()) {
	convID, u := h.metaSnapshot(backend, conv)
	st := conv.State()
	sid := cmp.Or(st.Session, conv.Session())
	title := h.convTitle(backend, conv, st)
	stopped := turn.Outcome == chat.OutcomeStopped
	text := turn.Said(i18n.Locale())

	ev := ConvEvent{
		Type:       EventTurnEnding,
		ConvID:     convID,
		Backend:    backend,
		SessionID:  sid,
		Key:        st.Key,
		Title:      title,
		Stopped:    stopped,
		Outcome:    turn.Outcome,
		Text:       text,
		Preview:    turn.Preview,
		Answer:     answer,
		Busy:       conv.Busy(),
		Unattended: u,
	}
	h.emitConvEvent(ev)

	clearBusy()
	if convID == h.convs.foregroundID && sid != "" {
		h.revs.Sessions++
	}

	ev.Type = EventTurnFinished
	ev.Busy = conv.Busy()
	if !stopped && turn.TurnEnd > 0 && sid != "" {
		key := Key(hostlink.Session{Backend: backend, ID: sid})
		h.localFinishedTurnEnd[key] = max(h.localFinishedTurnEnd[key], turn.TurnEnd)
	}
	h.emitConvEvent(ev)

	h.maybeAutoMarkRead()
	if conv.Session() == "" && !isConvActive(conv) {
		h.retryPendingActivity(backend)
	}
	h.reapIfIdle(convID)
	if h.silent.Load() && !h.grace.Load() {
		h.reconcileHost(backend)
	} else if convID == h.convs.foregroundID && h.effectiveAway() {
		h.scheduleAwayParkForeground()
	}
}

func (h *Hub) handleConvClosed(backend string, conv *chat.Conversation, key, session, reason string) {
	if conv == nil || !conv.ClaimCloseNotify() {
		return
	}
	h.emitConvClosed(backend, conv, key, session, reason)
}

func (h *Hub) emitConvClosed(backend string, conv *chat.Conversation, key, session, reason string) {
	if conv == nil {
		return
	}
	convID, u, lastIdent := h.convs.takeClosedMeta(conv)

	if e := h.convs.get(convID); e != nil && e.conv == conv && convID != h.convs.foregroundID {
		h.convs.remove(convID)
	}
	sid := cmp.Or(session, conv.Session())
	k := cmp.Or(key, lastIdent)
	base := ConvEvent{
		ConvID:     convID,
		Backend:    backend,
		SessionID:  sid,
		Key:        k,
		Unattended: u,
		Reason:     reason,
	}
	closedEv := base
	closedEv.Type = EventConvClosed
	h.emitConvEvent(closedEv)

	cleanupEv := base
	cleanupEv.Type = EventPhoneCleanup
	h.emitConvEvent(cleanupEv)

	if sid == "" {
		h.retryPendingActivity(backend)
	}
}

func (h *Hub) convTitle(backend string, conv *chat.Conversation, st chat.State) string {
	if t := strings.TrimSpace(st.DisplayTitle()); t != "" {
		return t
	}
	if sid := cmp.Or(st.Session, conv.Session()); sid != "" {
		if s := h.listed(backend, sid); s.Title != "" {
			return s.Title
		}
	}
	return ""
}

func promptSignature(list []prompt.Prompt) []string {
	if len(list) == 0 {
		return nil
	}
	sig := make([]string, len(list))
	for i, p := range list {
		sig[i] = p.RequestID + ":" + string(p.Kind) + ":" + p.ToolName
	}
	return sig
}
