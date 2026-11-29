package hub

import (
	"cmp"
	"context"
	"encoding/json"
	"log"
	"slices"
	"strings"

	"github.com/dzshzx/Zeta/helper/prompt"
	"github.com/dzshzx/Zeta/hub/chat"
	"github.com/egoist/mygo/i18n"
)

// 结构化对话事件种类（面向 Android 等需要监听全部活跃对话与手机工具事件的宿主）。
const (
	EventTurnEnding     = "turnEnding"
	EventTurnFinished   = "turnFinished"
	EventPendingChanged = "pendingChanged"
	EventPhoneMCP       = "conv.mcp"
	EventPhoneReply     = "conv.reply"
	EventPhoneCancel    = "conv.phone_cancel"
	EventConvRekey      = "conv_rekey"
	EventConvClosed     = "conv_closed"
	EventPhoneCleanup   = "phone_cleanup"
)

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
	Answer     string          `json:"answer,omitempty"`
	Busy       bool            `json:"busy,omitempty"`
	Prompts    []prompt.Prompt `json:"prompts,omitempty"`
	Unattended *Unattended     `json:"unattended,omitempty"`
	Payload    json.RawMessage `json:"payload,omitempty"`
	Reason     string          `json:"reason,omitempty"`
}

// convMeta 追踪每个活跃 *chat.Conversation 的稳定 ID、来源标记以及上次观测到的身份与待确认请求列表。
type convMeta struct {
	convID      string
	backend     string
	unattended  *Unattended
	lastIdent   string
	lastPrompts []string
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

// PhoneConfig 返回当前新开对话默认的手机工具配置副本。
func (h *Hub) PhoneConfig() chat.OpenOptions {
	return chat.OpenOptions{
		Phone:     h.phoneCfg.Phone,
		MCPConfig: slices.Clone(h.phoneCfg.MCPConfig),
	}
}

// SetPhoneConfig 更新默认的手机工具与 MCP 配置，并动态下发到当前所有已打开的活跃对话。主线程上调用。
func (h *Hub) SetPhoneConfig(opts chat.OpenOptions) {
	h.phoneCfg = chat.OpenOptions{
		Phone:     opts.Phone,
		MCPConfig: slices.Clone(opts.MCPConfig),
	}
	var targets []*chat.Conversation
	if h.chat != nil && h.chat.Conv != nil {
		targets = append(targets, h.chat.Conv)
	}
	for _, bg := range h.bg {
		if bg.Conv != nil && !slices.Contains(targets, bg.Conv) {
			targets = append(targets, bg.Conv)
		}
	}
	for _, conv := range targets {
		c := conv
		o := h.PhoneConfig()
		h.run(func() {
			ctx, cancel := context.WithTimeout(context.Background(), closeTimeout)
			defer cancel()
			if err := c.SetPhone(ctx, o); err != nil {
				log.Printf("zeta: 更新对话手机工具配置失败：%v", err)
			}
		})
	}
}

// ConvID 返回设备 backend 上对话 conv 在中枢内全局唯一的稳定标识；conv 为 nil 时返回空串。
func (h *Hub) ConvID(backend string, conv *chat.Conversation) string {
	if conv == nil {
		return ""
	}
	return convIDOf(backend, conv.Name())
}

func convIDOf(backend, name string) string {
	if name == "" {
		return ""
	}
	return backend + "/" + name
}

func cloneUnattended(u *Unattended) *Unattended {
	if u == nil {
		return nil
	}
	cp := *u
	return &cp
}

func (h *Hub) trackConv(backend string, conv *chat.Conversation, u *Unattended) *convMeta {
	if conv == nil {
		return nil
	}
	h.metaMu.Lock()
	defer h.metaMu.Unlock()
	m := h.convs[conv]
	if m == nil {
		st := conv.State()
		m = &convMeta{
			convID:      convIDOf(backend, conv.Name()),
			backend:     backend,
			lastIdent:   cmp.Or(conv.Session(), st.Key),
			lastPrompts: promptSignature(st.Prompts),
		}
		h.convs[conv] = m
	}
	if u != nil {
		m.unattended = cloneUnattended(u)
	}
	return m
}

func (h *Hub) metaSnapshot(backend string, conv *chat.Conversation) (convID string, u *Unattended) {
	if conv == nil {
		return "", nil
	}
	h.metaMu.Lock()
	defer h.metaMu.Unlock()
	m := h.convs[conv]
	if m == nil {
		st := conv.State()
		m = &convMeta{
			convID:      convIDOf(backend, conv.Name()),
			backend:     backend,
			lastIdent:   cmp.Or(conv.Session(), st.Key),
			lastPrompts: promptSignature(st.Prompts),
		}
		h.convs[conv] = m
	}
	return m.convID, cloneUnattended(m.unattended)
}

func (h *Hub) emitConvEvent(ev ConvEvent) {
	if h.onConvEvent == nil {
		return
	}
	runSafe("hub.onConvEvent", func() { h.onConvEvent(ev) })
}

// wireClientEvents 把一台设备 chat.Client 的推送与生命周期钩子接到 Hub 事件流。
func (h *Hub) wireClientEvents(backend string, cl *chat.Client) {
	cl.SetEvents(chat.Events{
		OnPhone: func(conv *chat.Conversation, kind string, raw json.RawMessage) {
			if !h.hasEventHandler.Load() {
				return
			}
			h.post(func() { h.handlePhoneEvent(backend, conv, kind, raw) })
		},
		OnState: func(conv *chat.Conversation, prev, next chat.State) {
			h.post(func() { h.handleStateEvent(backend, conv, prev, next) })
		},
		OnTurnFinish: func(conv *chat.Conversation, turn chat.Turn, answer string, clearBusy func()) {
			if !h.hasEventHandler.Load() {
				clearBusy()
				return
			}
			h.post(func() { h.handleTurnFinish(backend, conv, turn, answer, clearBusy) })
		},
		OnClose: func(conv *chat.Conversation, key, session string) {
			h.post(func() { h.emitConvClosed(backend, conv, key, session, "closed") })
		},
	})
}

func (h *Hub) handlePhoneEvent(backend string, conv *chat.Conversation, kind string, raw json.RawMessage) {
	convID, u := h.metaSnapshot(backend, conv)
	st := conv.State()
	h.emitConvEvent(ConvEvent{
		Type:       kind,
		ConvID:     convID,
		Backend:    backend,
		SessionID:  conv.Session(),
		Key:        st.Key,
		Title:      h.convTitle(backend, conv, st),
		Unattended: u,
		Payload:    raw,
	})
}

func (h *Hub) handleStateEvent(backend string, conv *chat.Conversation, prev, next chat.State) {
	h.metaMu.Lock()
	m := h.convs[conv]
	if m == nil {
		m = &convMeta{
			convID:      convIDOf(backend, conv.Name()),
			backend:     backend,
			lastIdent:   cmp.Or(prev.Session, prev.Key),
			lastPrompts: promptSignature(prev.Prompts),
		}
		h.convs[conv] = m
	}
	convID := m.convID
	u := cloneUnattended(m.unattended)

	// 1. 检测会话改号（rekey）：临时 key -> 真实 session_id，或 /clear 切换 session_id
	newIdent := cmp.Or(next.Session, next.Key)
	var rekeyFrom, rekeyTo string
	if newIdent != "" {
		switch {
		case prev.Session == "" && next.Session != "":
			rekeyFrom = cmp.Or(m.lastIdent, prev.Key, conv.Name())
			rekeyTo = next.Session
		case m.lastIdent != "" && m.lastIdent != newIdent:
			rekeyFrom = m.lastIdent
			rekeyTo = newIdent
		}
		m.lastIdent = newIdent
	}

	// 2. 检测待用户确认的 prompts 列表变化
	nextSig := promptSignature(next.Prompts)
	promptsChanged := !slices.Equal(m.lastPrompts, nextSig)
	if promptsChanged {
		m.lastPrompts = nextSig
	}
	h.metaMu.Unlock()

	// 同步后台会话元信息
	if bg := h.bg[convID]; bg != nil {
		if next.Session != "" {
			bg.Session.ID = next.Session
		}
		if next.Title != "" {
			bg.Session.Title = next.Title
		}
		if next.Cwd != "" {
			bg.Session.Cwd = next.Cwd
		}
		if next.Harness != "" {
			bg.Session.Harness = next.Harness
		}
	}

	rekeyed := rekeyFrom != "" && rekeyTo != "" && rekeyFrom != rekeyTo
	if !rekeyed && !promptsChanged {
		return
	}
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
		list := slices.Clone(next.Prompts)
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

func (h *Hub) handleTurnFinish(backend string, conv *chat.Conversation, turn chat.Turn, answer string, clearBusy func()) {
	convID, u := h.metaSnapshot(backend, conv)
	st := conv.State()
	sid := cmp.Or(st.Session, conv.Session())
	title := h.convTitle(backend, conv, st)
	stopped := turn.Outcome == chat.OutcomeStopped
	text := turn.Said(i18n.Locale())
	if answer == "" {
		answer = conv.LastAnswer()
	}

	// 1. 先在 busy 仍为 true 时发出 turnEnding
	h.emitConvEvent(ConvEvent{
		Type:       EventTurnEnding,
		ConvID:     convID,
		Backend:    backend,
		SessionID:  sid,
		Key:        st.Key,
		Title:      title,
		Stopped:    stopped,
		Outcome:    turn.Outcome,
		Text:       text,
		Answer:     answer,
		Busy:       conv.Busy(),
		Unattended: u,
	})

	// 2. 清 busy（从 true 变为 false）
	clearBusy()

	// 3. 紧随清 busy 之后发出 turnFinished
	h.emitConvEvent(ConvEvent{
		Type:       EventTurnFinished,
		ConvID:     convID,
		Backend:    backend,
		SessionID:  sid,
		Key:        st.Key,
		Title:      title,
		Stopped:    stopped,
		Outcome:    turn.Outcome,
		Text:       text,
		Answer:     answer,
		Busy:       conv.Busy(),
		Unattended: u,
	})
}

// handleConvClosed 由主线程主动关闭路径调用，抢占关闭事件资格后发事件（避免随后后台 conv.Close 重复发）。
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
	h.metaMu.Lock()
	m := h.convs[conv]
	convID := convIDOf(backend, conv.Name())
	var u *Unattended
	var lastIdent string
	if m != nil {
		convID = m.convID
		u = cloneUnattended(m.unattended)
		lastIdent = m.lastIdent
		delete(h.convs, conv)
	}
	h.metaMu.Unlock()

	delete(h.bg, convID)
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
}

func (h *Hub) convTitle(backend string, conv *chat.Conversation, st chat.State) string {
	if t := strings.TrimSpace(st.Title); t != "" {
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
