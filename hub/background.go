package hub

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"slices"
	"time"

	"github.com/dzshzx/Zeta/client/hostlink"
	"github.com/dzshzx/Zeta/helper/coreapi"
	"github.com/dzshzx/Zeta/helper/prompt"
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
	AllowAll   bool            `json:"allow_all,omitempty"`
	Rules      json.RawMessage `json:"rules,omitempty"`
	Unattended *Unattended     `json:"unattended,omitempty"`
	Phone      *bool           `json:"phone,omitempty"`
	MCPConfig  json.RawMessage `json:"mcp_config,omitempty"`
	// Images 是随 Text 一起发出的图（数字助理带的截图）。
	Images []coreapi.Image `json:"images,omitempty"`
}

// BackgroundSession 表示由中枢在后台追踪的活跃对话（不影响界面当前正在看的 Hub.Chat()）。
type BackgroundSession struct {
	ConvID        string
	Backend       string
	Session       hostlink.Session
	Conv          *chat.Conversation
	Unattended    *Unattended
	closeWhenIdle bool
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

	x, _ := h.Host(spec.Backend)
	listed := h.listed(spec.Backend, spec.SessionID)
	// 按会话号打开、又说不出是哪种工具时留空，由核心按会话记录认；没有会话号的（新开的，或按 key 接回、核心不看工具名的）
	// 用设备默认的工具
	harness := cmp.Or(spec.Harness, listed.Harness)
	if harness == "" && spec.SessionID == "" {
		harness = h.DefaultHarness(spec.Backend)
	}
	cwd := cmp.Or(spec.Cwd, listed.Cwd, x.DefaultCwd, x.Home)
	file := cmp.Or(spec.File, listed.File)
	title := cmp.Or(spec.Title, listed.Title)

	h.openConv(openRequest{
		foreground: false,
		backend:    spec.Backend,
		session: hostlink.Session{
			Backend: spec.Backend,
			ID:      spec.SessionID,
			File:    file,
			Cwd:     cwd,
			Title:   title,
			Harness: harness,
		},
		key:        spec.Key,
		keyOnly:    spec.SessionID == "" && spec.Key != "",
		phone:      spec.Phone,
		mcpConfig:  spec.MCPConfig,
		unattended: spec.Unattended,
		done: func(conv *chat.Conversation, convID string, err error) {
			if err != nil {
				finish("", err)
				return
			}
			if bg := h.bg[convID]; bg != nil {
				bg.closeWhenIdle = false
			}
			h.sendOnConv(conv, convID, spec, finish)
		},
	})
}

func (h *Hub) sendOnConv(conv *chat.Conversation, convID string, spec BackgroundOpenSpec, done func(string, error)) {
	if spec.Model == "" && spec.Effort == "" && spec.Hint == "" && spec.Text == "" && len(spec.Images) == 0 {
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
	if spec.Text == "" && len(spec.Images) == 0 {
		return nil
	}
	return conv.Send(ctx, coreapi.Outgoing{
		Text:     spec.Text,
		Images:   spec.Images,
		Mode:     spec.Mode,
		AllowAll: spec.AllowAll,
		Rules:    spec.Rules,
	})
}

// findConvStrict 只按非空 convID 在全部活跃对话中查找；convID 为空时不回退到当前聊天窗格。主线程上调用。
func (h *Hub) findConvStrict(convID string) (conv *chat.Conversation, backend string, ok bool) {
	if convID == "" {
		return nil, "", false
	}
	return h.FindConv(convID)
}

// RunOnConv 对编号为 convID 的活跃对话做 op（只按编号找，找不到或为空时报未打开，不碰聊天窗格），完成后在主线程上把错误交给 done。主线程上调用。
func (h *Hub) RunOnConv(convID string, op func(context.Context, *chat.Conversation) error, done func(error)) {
	h.onConvByID(convID, op, done)
}

// onConvByID 按非空 convID 查找活跃对话并执行 op；找不到或为空时返回 MobileChatNotOpen，绝不回退到聊天窗格。主线程上调用。
func (h *Hub) onConvByID(convID string, op func(context.Context, *chat.Conversation) error, done func(error)) {
	if convID == "" {
		if done != nil {
			done(locales.Err(locales.MobileChatNotOpen))
		}
		return
	}
	h.onConv(convID, op, done)
}

// BackgroundSend 向编号为 convID 的活跃对话发送消息（可携带 mode、allowAll、rules、unattended），不切换当前对话。主线程上调用。
func (h *Hub) BackgroundSend(convID, text, mode string, allowAll bool, rules json.RawMessage, u *Unattended, done func(error)) {
	conv, backend, ok := h.findConvStrict(convID)
	if !ok {
		if done != nil {
			done(locales.Err(locales.MobileChatNotOpen))
		}
		return
	}
	if bg := h.bg[convID]; bg != nil {
		bg.closeWhenIdle = false
		if u != nil {
			bg.setUnattended(u)
		}
	}
	if u != nil {
		h.trackConv(backend, conv, u)
	}
	h.runTimed(chat.OpenTimeout, func(ctx context.Context) error {
		return conv.Send(ctx, coreapi.Outgoing{Text: text, Mode: mode, AllowAll: allowAll, Rules: rules})
	}, done)
}

// setUnattended 换上 u 的副本；u 为 nil 时保持原样。
func (bg *BackgroundSession) setUnattended(u *Unattended) {
	if u != nil {
		bg.Unattended = cloneUnattended(u)
	}
}

// BackgroundStop 打断编号为 convID 的活跃对话正在进行的轮次（conv.interrupt）。主线程上调用。
func (h *Hub) BackgroundStop(convID string, done func(error)) {
	h.onConvByID(convID, func(ctx context.Context, conv *chat.Conversation) error { return conv.Interrupt(ctx) }, done)
}

// BackgroundLeave 放开并关闭编号为 convID 的活跃对话（conv.close）；开启 trackRunning 且对话仍在进行时，
// 参照 leaveChat/parkChat 保留在后台并维持原对象与原编号，等对话变为空闲后自动关闭回收。
// convID 为空或没开着时只清理记录与在途后台打开，绝不为关它去打开或碰聊天窗格。主线程上调用。
func (h *Hub) BackgroundLeave(convID string, done func(error)) {
	h.backgroundLeave(convID, false, done)
}

// BackgroundClose 强制关闭编号为 convID 的活跃对话（用于显式结束或删除会话），即使开启 trackRunning 且对话仍在进行也立即关闭。主线程上调用。
func (h *Hub) BackgroundClose(convID string, done func(error)) {
	h.backgroundLeave(convID, true, done)
}

func (h *Hub) backgroundLeave(convID string, force bool, done func(error)) {
	if done == nil {
		done = func(error) {}
	}
	if convID == "" {
		done(nil)
		return
	}
	conv, _, ok := h.findConvStrict(convID)
	if !ok {
		delete(h.bg, convID) // 还在打开、没有对话的那种
		h.cancelBackgroundOpening(convID)
		done(nil)
		return
	}
	if h.chat != nil && h.chat.Conv == conv {
		if force {
			h.CloseChat()
		} else {
			h.leaveChat()
			if bg := h.bg[convID]; bg != nil && bg.Conv == conv {
				bg.closeWhenIdle = true
			}
		}
		done(nil)
		return
	}
	if !force && h.trackRunning && isConvActive(conv) {
		if bg := h.bg[convID]; bg != nil {
			bg.closeWhenIdle = true
		}
		done(nil)
		return
	}
	delete(h.bg, convID)
	h.closeConv(conv, done)
}

// BackgroundReplyPrompt 回应编号为 convID 的活跃对话的待确认请求（conv.answer）。主线程上调用。
func (h *Hub) BackgroundReplyPrompt(convID, requestID string, r prompt.Reply, done func(error)) {
	h.onConvByID(convID, func(ctx context.Context, conv *chat.Conversation) error {
		return conv.Answer(ctx, requestID, r)
	}, done)
}

// MCPReply 回送活跃对话的手机工具调用结果（conv.mcp_reply）；convID 为空时指向聊天窗格里的当前对话，
// 非空时严格按 convID 匹配。主线程上调用。
func (h *Hub) MCPReply(convID, requestID string, response json.RawMessage, done func(error)) {
	op := func(ctx context.Context, conv *chat.Conversation) error {
		return conv.MCPReply(ctx, requestID, response)
	}
	h.onConv(convID, op, done)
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
	h.cancelBackgroundOpeningsForBackend(id)
}

// openRunningFromActivity 按核心推来的忙闲在后台接回尚未打开的进行中会话（判重和未命名暂缓统一在 openConv）。
func (h *Hub) openRunningFromActivity(id string, sessions map[string]hostlink.Activity) {
	if !h.trackRunning || !h.Usable(id) {
		return
	}
	x, _ := h.Host(id)
	for sid, a := range sessions {
		if sid == "" || !inProgress(a) {
			continue
		}
		listed := h.listed(id, sid)
		h.openConv(openRequest{
			foreground: false,
			backend:    id,
			session: hostlink.Session{
				Backend: id,
				ID:      sid,
				File:    listed.File,
				Cwd:     cmp.Or(listed.Cwd, x.DefaultCwd, x.Home),
				Title:   listed.Title,
				// 列表里没有时留空，由核心按会话记录认
				Harness: listed.Harness,
			},
			fromActivity: true,
		})
	}
}
