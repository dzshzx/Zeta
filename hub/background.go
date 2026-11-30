package hub

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/dzshzx/Zeta/client/hostlink"
	"github.com/dzshzx/Zeta/helper/coreapi"
	"github.com/dzshzx/Zeta/helper/prompt"
	"github.com/dzshzx/Zeta/helper/sessionproto"
	"github.com/dzshzx/Zeta/hub/chat"
	"github.com/dzshzx/Zeta/hub/locales"
)

// BackgroundOpenSpec 是后台无界面打开/复用对话并发送消息的参数（定时任务、通知触发与 openRunning 共用）。
type BackgroundOpenSpec struct {
	Backend   string `json:"backend"`
	Cwd       string `json:"cwd,omitempty"`
	SessionID string `json:"session_id,omitempty"`
	// Key 是核心里还没有会话号的那个对话（conv.state 的 key）：SessionID 为空时只接回它，核心里没有了就出错。
	Key        string          `json:"key,omitempty"`
	File       string          `json:"file,omitempty"`
	Title      string          `json:"title,omitempty"`
	Harness    string          `json:"harness,omitempty"`
	Model      string          `json:"model,omitempty"`
	Effort     string          `json:"effort,omitempty"`
	Hint       string          `json:"hint,omitempty"`
	Text       string          `json:"text,omitempty"`
	Mode       string          `json:"mode,omitempty"`
	Rules      json.RawMessage `json:"rules,omitempty"`
	Unattended *Unattended     `json:"unattended,omitempty"`
	Phone      *bool           `json:"phone,omitempty"`
	MCPConfig  json.RawMessage `json:"mcp_config,omitempty"`
}

// BackgroundSession 表示由中枢在后台追踪的活跃对话（不影响界面当前正在看的 Hub.Chat()）。
type BackgroundSession struct {
	ConvID     string
	Backend    string
	Session    hostlink.Session
	Conv       *chat.Conversation
	Unattended *Unattended
}

// BackgroundSessions 返回当前所有在后台追踪的活跃对话列表（按 ConvID 排序）。主线程上调用。
func (h *Hub) BackgroundSessions() []*BackgroundSession {
	out := make([]*BackgroundSession, 0, len(h.bg))
	for _, bg := range h.bg {
		out = append(out, bg.clone())
	}
	slices.SortFunc(out, func(a, b *BackgroundSession) int { return cmp.Compare(a.ConvID, b.ConvID) })
	return out
}

// BackgroundSession 按 convID 查询一个后台活跃对话。主线程上调用。
func (h *Hub) BackgroundSession(convID string) (*BackgroundSession, bool) {
	bg, ok := h.bg[convID]
	if !ok {
		return nil, false
	}
	return bg.clone(), true
}

func (bg *BackgroundSession) clone() *BackgroundSession {
	cp := *bg
	cp.Unattended = cloneUnattended(bg.Unattended)
	return &cp
}

// FindConv 按 convID 在全部活跃对话（当前对话 + 后台对话）中查找对应的 *chat.Conversation。
// convID 为空时回退到当前聊天窗格的对话。主线程上调用。
func (h *Hub) FindConv(convID string) (conv *chat.Conversation, backend string, ok bool) {
	if convID == "" {
		if h.chat != nil && h.chat.Conv != nil {
			return h.chat.Conv, h.chat.Backend, true
		}
		return nil, "", false
	}
	if h.chat != nil && h.chat.Conv != nil && h.ConvID(h.chat.Backend, h.chat.Conv) == convID {
		return h.chat.Conv, h.chat.Backend, true
	}
	if bg := h.bg[convID]; bg != nil && bg.Conv != nil {
		return bg.Conv, bg.Backend, true
	}
	return nil, "", false
}

// findBackgroundBySession 查找设备 backend 上已打开的指定 sessionID 的后台对话。
func (h *Hub) findBackgroundBySession(backend, sessionID string) *BackgroundSession {
	if sessionID == "" {
		return nil
	}
	for _, bg := range h.bg {
		if bg.Backend == backend && holds(bg.Session, bg.Conv, sessionID) {
			return bg
		}
	}
	return nil
}

// holds：会话 s 与对话 conv 指的是会话号 id（conv 改号后以 conv 的为准）。
func holds(s hostlink.Session, conv *chat.Conversation, id string) bool {
	return s.ID == id || conv != nil && conv.Session() == id
}

// OpenBackground 在后台无界面打开/复用一个对话并可选发送消息，绝不切换界面当前正在看的 Hub.Chat()。
// 完成后在主线程上调用 done（可为 nil），传入 convID 与错误。主线程上调用。
func (h *Hub) OpenBackground(spec BackgroundOpenSpec, done func(convID string, err error)) {
	finish := func(convID string, err error) {
		if done != nil {
			done(convID, err)
		}
	}
	if why := h.Unavailable(spec.Backend); why != "" {
		finish("", errors.New(why))
		return
	}

	// 1. 若指定的 sessionID 已经开在当前聊天窗格或后台列表中，直接复用并可选发消息
	if spec.SessionID != "" {
		if h.chat != nil && h.chat.Conv != nil && h.showing(spec.Backend, spec.SessionID) {
			conv := h.chat.Conv
			convID := h.ConvID(spec.Backend, conv)
			h.trackConv(spec.Backend, conv, spec.Unattended)
			h.sendOnConv(conv, convID, spec, finish)
			return
		}
		if existing := h.findBackgroundBySession(spec.Backend, spec.SessionID); existing != nil && existing.Conv != nil {
			h.trackConv(spec.Backend, existing.Conv, spec.Unattended)
			existing.setUnattended(spec.Unattended)
			h.sendOnConv(existing.Conv, existing.ConvID, spec, finish)
			return
		}
	}

	x, _ := h.Host(spec.Backend)
	listed := h.listed(spec.Backend, spec.SessionID)
	harness := sessionproto.NormalizeHarness(cmp.Or(spec.Harness, listed.Harness, h.DefaultHarness(spec.Backend)))
	cwd := cmp.Or(spec.Cwd, listed.Cwd, x.DefaultCwd, x.Home)
	file := cmp.Or(spec.File, listed.File)
	title := cmp.Or(spec.Title, listed.Title)

	opts := h.options(spec.Backend, harness)
	if spec.Phone != nil {
		opts.Phone = *spec.Phone
	}
	mcpCfg := h.phoneCfg.MCPConfig
	if len(spec.MCPConfig) > 0 {
		mcpCfg = spec.MCPConfig
	}
	chatSpec := chat.Spec{
		Session:   spec.SessionID,
		Key:       spec.Key,
		KeyOnly:   spec.SessionID == "" && spec.Key != "",
		File:      file,
		Cwd:       cwd,
		Title:     title,
		Harness:   harness,
		Options:   opts,
		Phone:     opts.Phone,
		MCPConfig: mcpCfg,
	}
	conn := h.chatConn(spec.Backend)

	h.run(func() {
		ctx, cancel := context.WithTimeout(context.Background(), chat.OpenTimeout)
		defer cancel()
		conv, err := conn.client.Open(ctx, chatSpec)
		if err != nil {
			h.post(func() {
				h.dropDeadConn(spec.Backend, conn)
				finish("", locales.Wrap(err, locales.HubOpenFailed))
			})
			return
		}
		// 立即登记元数据（含 unattended），确保首条推送与 Send 之前已经就位
		m := h.trackConv(spec.Backend, conv, spec.Unattended)
		convID := m.convID

		sendErr := h.presetAndSend(ctx, conv, spec)
		h.post(func() {
			st := conv.State()
			sess := hostlink.Session{
				Backend: spec.Backend,
				ID:      cmp.Or(st.Session, spec.SessionID),
				File:    file,
				Cwd:     cmp.Or(st.Cwd, cwd),
				Title:   cmp.Or(st.Title, title),
				Harness: sessionproto.NormalizeHarness(cmp.Or(st.Harness, harness)),
			}
			h.bg[convID] = &BackgroundSession{
				ConvID:     convID,
				Backend:    spec.Backend,
				Session:    sess,
				Conv:       conv,
				Unattended: cloneUnattended(spec.Unattended),
			}
			finish(convID, sendErr)
		})
	})
}

func (h *Hub) sendOnConv(conv *chat.Conversation, convID string, spec BackgroundOpenSpec, done func(string, error)) {
	if spec.Model == "" && spec.Effort == "" && spec.Hint == "" && spec.Text == "" {
		done(convID, nil)
		return
	}
	h.runTimed(chat.OpenTimeout, func(ctx context.Context) error { return h.presetAndSend(ctx, conv, spec) },
		func(err error) { done(convID, err) })
}

// runTimed 在后台带 timeout 执行 op，完成后在主线程上把错误交给 done（可为 nil）。
func (h *Hub) runTimed(timeout time.Duration, op func(context.Context) error, done func(error)) {
	h.run(func() {
		ctx, cancel := context.WithTimeout(context.Background(), timeout)
		defer cancel()
		err := op(ctx)
		if done != nil {
			h.post(func() { done(err) })
		}
	})
}

// onConv 在活跃对话 convID 上带 chat.OpenTimeout 执行 op；找不到对话时直接以 MobileChatNotOpen 回 done（可为 nil）。主线程上调用。
func (h *Hub) onConv(convID string, op func(context.Context, *chat.Conversation) error, done func(error)) {
	conv, _, ok := h.FindConv(convID)
	if !ok {
		if done != nil {
			done(locales.Err(locales.MobileChatNotOpen))
		}
		return
	}
	h.runTimed(chat.OpenTimeout, func(ctx context.Context) error { return op(ctx, conv) }, done)
}

func (h *Hub) presetAndSend(ctx context.Context, conv *chat.Conversation, spec BackgroundOpenSpec) error {
	if spec.Model != "" || spec.Effort != "" || spec.Hint != "" {
		if err := conv.Preset(ctx, spec.Model, spec.Effort, spec.Hint); err != nil {
			return err
		}
	}
	if spec.Text == "" {
		return nil
	}
	return conv.Send(ctx, coreapi.Outgoing{
		Text:  spec.Text,
		Mode:  spec.Mode,
		Rules: spec.Rules,
	})
}

// ConvRef 指一个活跃对话：ConvID 是中枢交出去的编号；Backend、SessionID、Key 是它的设备、会话号和核心给的 key
// （conv.state 的 key，还没有会话号的对话靠它认）。编号为空或对不上时按会话号或 key 找。
type ConvRef struct {
	ConvID    string `json:"conv_id"`
	Backend   string `json:"backend,omitempty"`
	SessionID string `json:"session_id,omitempty"`
	Key       string `json:"key,omitempty"`
}

// lookupConv 在已开着的对话（聊天窗格和后台）里找 ref 指的那个，不打开。编号指到的对话和 ref 的会话号对不上时
// 不认这个编号，按会话号或 key 找。主线程上调用。
func (h *Hub) lookupConv(ref ConvRef) (conv *chat.Conversation, backend, convID string, ok bool) {
	if ref.ConvID != "" {
		conv, backend, ok := h.FindConv(ref.ConvID)
		if ok && (ref.SessionID == "" || conv.Session() == "" || conv.Session() == ref.SessionID) {
			return conv, backend, ref.ConvID, true
		}
	}
	if !ref.searchable() {
		return nil, "", "", false
	}
	if h.chat != nil && h.chat.Conv != nil && h.chat.Backend == ref.Backend && ref.matches(h.chat.Session, h.chat.Conv) {
		return h.chat.Conv, ref.Backend, h.ConvID(ref.Backend, h.chat.Conv), true
	}
	bg := h.findBackgroundByKey(ref.Backend, ref.Key)
	if ref.SessionID != "" {
		bg = h.findBackgroundBySession(ref.Backend, ref.SessionID)
	}
	if bg == nil || bg.Conv == nil {
		return nil, "", "", false
	}
	return bg.Conv, bg.Backend, bg.ConvID, true
}

// searchable：编号作废时还能按会话号或 key 去找。
func (ref ConvRef) searchable() bool {
	return ref.Backend != "" && (ref.SessionID != "" || ref.Key != "")
}

// matches：会话 s 上的对话 conv 是 ref 指的那个（有会话号时比会话号，没有时比 key）。
func (ref ConvRef) matches(s hostlink.Session, conv *chat.Conversation) bool {
	if ref.SessionID != "" {
		return holds(s, conv, ref.SessionID)
	}
	return conv.Key() == ref.Key
}

// resolveConv 找 ref 指的活跃对话，找到后在主线程上调用 then；已开着的里没有时在后台按会话号（没有会话号时按 key）接回它；
// 都不成时把出错交给 done（可为 nil）。主线程上调用。
func (h *Hub) resolveConv(ref ConvRef, then func(conv *chat.Conversation, backend, convID string), done func(error)) {
	if done == nil {
		done = func(error) {}
	}
	if conv, backend, convID, ok := h.lookupConv(ref); ok {
		then(conv, backend, convID)
		return
	}
	if !ref.searchable() {
		done(locales.Err(locales.MobileChatNotOpen))
		return
	}
	// 没有会话号时只按 key 接回核心里那一个（BackgroundOpenSpec.Key），它不在了就出错，不另开新对话
	h.OpenBackground(BackgroundOpenSpec{Backend: ref.Backend, SessionID: ref.SessionID, Key: ref.Key}, func(convID string, err error) {
		if err != nil {
			done(err)
			return
		}
		conv, backend, ok := h.FindConv(convID)
		if !ok {
			done(locales.Err(locales.MobileChatNotOpen))
			return
		}
		then(conv, backend, convID)
	})
}

// onConvRef 同 onConv，对话按 resolveConv 找。主线程上调用。
func (h *Hub) onConvRef(ref ConvRef, op func(context.Context, *chat.Conversation) error, done func(error)) {
	h.resolveConv(ref, func(conv *chat.Conversation, _, _ string) {
		h.runTimed(chat.OpenTimeout, func(ctx context.Context) error { return op(ctx, conv) }, done)
	}, done)
}

// BackgroundSend 向活跃对话 ref 发送消息（可携带 mode、rules、unattended），不切换当前对话。主线程上调用。
func (h *Hub) BackgroundSend(ref ConvRef, text, mode string, rules json.RawMessage, u *Unattended, done func(error)) {
	h.resolveConv(ref, func(conv *chat.Conversation, backend, convID string) {
		if u != nil {
			h.trackConv(backend, conv, u)
			if bg := h.bg[convID]; bg != nil {
				bg.setUnattended(u)
			}
		}
		h.runTimed(chat.OpenTimeout, func(ctx context.Context) error {
			return conv.Send(ctx, coreapi.Outgoing{Text: text, Mode: mode, Rules: rules})
		}, done)
	}, done)
}

// setUnattended 换上 u 的副本；u 为 nil 时保持原样。
func (bg *BackgroundSession) setUnattended(u *Unattended) {
	if u != nil {
		bg.Unattended = cloneUnattended(u)
	}
}

// BackgroundStop 打断活跃对话 ref 正在进行的轮次（conv.interrupt）。主线程上调用。
func (h *Hub) BackgroundStop(ref ConvRef, done func(error)) {
	h.onConvRef(ref, func(ctx context.Context, conv *chat.Conversation) error { return conv.Interrupt(ctx) }, done)
}

// BackgroundLeave 放开并关闭活跃对话 ref（conv.close）；指向的是聊天窗格里的对话时关掉它。编号对不上时
// 按会话号或 key 在已开着的里找，没开着的不为关它去打开。主线程上调用。
func (h *Hub) BackgroundLeave(ref ConvRef, done func(error)) {
	if done == nil {
		done = func(error) {}
	}
	conv, _, convID, ok := h.lookupConv(ref)
	if !ok {
		delete(h.bg, ref.ConvID) // 还在打开、没有对话的那种
		done(nil)
		return
	}
	if h.chat != nil && h.chat.Conv == conv {
		h.CloseChat()
		done(nil)
		return
	}
	delete(h.bg, convID)
	h.runTimed(closeTimeout, conv.Close, done)
}

// BackgroundReplyPrompt 回应活跃对话 ref 的待确认请求（conv.answer）。对话没开着时先在后台按会话号打开它：
// 核心接回托管进程时会把还没答的确认重新排上，这时答得上。主线程上调用。
func (h *Hub) BackgroundReplyPrompt(ref ConvRef, requestID string, r prompt.Reply, done func(error)) {
	h.onConvRef(ref, func(ctx context.Context, conv *chat.Conversation) error {
		return conv.Answer(ctx, requestID, r)
	}, done)
}

// MCPReply 回送活跃对话 ref 的手机工具调用结果（conv.mcp_reply）；ref 什么都没给时是聊天窗格里的对话。
// 编号对不上时按会话号或 key 找到那个对话回送：核心只把这次调用推一次，
// 不重发，Claude Code 在等这个应答。主线程上调用。
func (h *Hub) MCPReply(ref ConvRef, requestID string, response json.RawMessage, done func(error)) {
	op := func(ctx context.Context, conv *chat.Conversation) error {
		return conv.MCPReply(ctx, requestID, response)
	}
	if ref == (ConvRef{}) {
		h.onConv("", op, done)
		return
	}
	h.onConvRef(ref, op, done)
}

// closeBackgroundForBackend 关闭并清理设备 id 上的全部后台对话（删设备、断连、换 Debian 环境时调用）。
func (h *Hub) closeBackgroundForBackend(id, reason string) {
	var closing []*BackgroundSession
	for convID, bg := range h.bg {
		if bg.Backend == id {
			closing = append(closing, bg)
			delete(h.bg, convID)
		}
	}
	for _, bg := range closing {
		h.endConv(bg.Backend, bg.Conv, reason)
	}
	h.clearOpenedActivity(id)
}

func (h *Hub) clearOpenedActivity(id string) {
	prefix := Key(hostlink.Session{Backend: id})
	maps.DeleteFunc(h.openedFromActivity, func(k string, _ bool) bool { return strings.HasPrefix(k, prefix) })
}

// openRunningFromActivity 按核心推来的忙闲在后台接回尚未打开的进行中会话（类似 Kotlin ConversationHub.openRunning）。
func (h *Hub) openRunningFromActivity(id string, sessions map[string]hostlink.Activity) {
	if !h.trackRunning || !h.Usable(id) {
		return
	}
	if h.hasUnnamedBusyOn(id) {
		return
	}
	// 聊天窗格正按 key 接回一个对话（还不知道它的会话号）：这时接回会把同一个对话在后台另开一份，等它打开成再做
	if c := h.chat; c != nil && c.Backend == id && c.Opening && c.reattachKey != "" {
		return
	}
	for sid, a := range sessions {
		if sid == "" || !inProgress(a) {
			continue
		}
		key := Key(hostlink.Session{Backend: id, ID: sid})
		if h.openedFromActivity[key] || h.showing(id, sid) || h.findBackgroundBySession(id, sid) != nil {
			continue
		}
		h.openedFromActivity[key] = true
		h.OpenBackground(BackgroundOpenSpec{Backend: id, SessionID: sid}, nil)
	}
}

func (h *Hub) hasUnnamedBusyOn(id string) bool {
	if h.chat != nil && h.chat.Backend == id && h.chat.Conv != nil && h.chat.Conv.Session() == "" && h.chat.Conv.Busy() {
		return true
	}
	for _, bg := range h.bg {
		if bg.Backend == id && bg.Conv != nil && bg.Conv.Session() == "" && bg.Conv.Busy() {
			return true
		}
	}
	return false
}
