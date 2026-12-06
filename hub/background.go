package hub

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"time"

	"github.com/dzshzx/Zeta/client/hostlink"
	"github.com/dzshzx/Zeta/helper/coreapi"
	"github.com/dzshzx/Zeta/hub/chat"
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

// holds：会话 s 与对话 conv 指的是会话号 id（conv 改号后以 conv 的为准）。
func holds(s hostlink.Session, conv *chat.Conversation, id string) bool {
	return s.ID == id || conv != nil && conv.Session() == id
}

// OpenBackground 在后台无界面打开/复用一个对话并可选发送消息，置 keepAlive = true，绝不切换当前前台焦点。
// 返回分配或复用的稳定 convID；完成后在主线程上调用 done（可为 nil），传入 convID 与错误。主线程上调用。
func (h *Hub) OpenBackground(spec BackgroundOpenSpec, done func(convID string, err error)) string {
	finish := func(convID string, err error) {
		if done != nil {
			done(convID, err)
		}
	}
	if why := h.Unavailable(spec.Backend); why != "" {
		finish("", errors.New(why))
		return ""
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

	return h.openConv(openRequest{
		foreground: false,
		keepAlive:  true,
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
			if e := h.convs.get(convID); e != nil {
				e.keepAlive = true
				e.closeWhenIdle = false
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

// MCPReply 回送活跃对话的手机工具调用结果（conv.mcp_reply）；convID 为空时解析为 ForegroundID，
// 非空时严格按 convID 寻址并等待就绪。主线程上调用。
func (h *Hub) MCPReply(convID, requestID string, response json.RawMessage, done func(error)) {
	if convID == "" {
		convID = h.ForegroundID()
	}
	h.RunOnConv(context.Background(), convID, func(ctx context.Context, conv *chat.Conversation) error {
		return conv.MCPReply(ctx, requestID, response)
	}, done)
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
