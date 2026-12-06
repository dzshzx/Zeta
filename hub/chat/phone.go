package chat

import (
	"bytes"
	"context"
	"encoding/json"
	"slices"
	"strings"

	"github.com/dzshzx/Zeta/helper/coreapi"
	"github.com/dzshzx/Zeta/hub/chat/items"
)

// OpenOptions 是打开或运行期更新对话时与手机工具相关的选项。
type OpenOptions struct {
	Phone     bool            `json:"phone,omitempty"`
	MCPConfig json.RawMessage `json:"mcp_config,omitempty"`
}

// Events 是 Client 上所有对话的结构化生命周期与手机工具事件回调。
// 回调在收推送或操作的 goroutine 上同步触发，不得阻塞。
type Events struct {
	// OnPhone 收到 conv.mcp、conv.reply、conv.phone_cancel 时触发，raw 为原始 JSON 行副本。
	OnPhone func(conv *Conversation, kind string, raw json.RawMessage)
	// OnState 在 conv.state 合并完成后触发，携带前后两份 State 快照。
	OnState func(conv *Conversation, prev, next State)
	// OnTurnFinish 在收到 conv.turn(finished) 时触发，此时 conv.Busy() 仍为 true。
	// 调用方应先触发 turnEnding，再调用 clearBusy() 将 busy 置为 false，最后触发 turnFinished。
	// 未设置时由 Conversation 同步清除 busy。
	OnTurnFinish func(conv *Conversation, turn Turn, answer string, clearBusy func())
	// OnClose 在对话关闭（Close）时触发，携带关闭前的核心 key 与 session。
	OnClose func(conv *Conversation, key, session string)
}

// normalizeMCPConfig 把 json.RawMessage 形态的 mcp_config 规范化为传给 coreapi.Options.MCPConfig 的字符串：
// 支持 JSON 字符串（先去引号）或 JSON 对象（压缩后转文本）；空值与 null 返回空串。
func normalizeMCPConfig(raw json.RawMessage) string {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
		return ""
	}
	if trimmed[0] == '"' {
		var s string
		if err := json.Unmarshal(trimmed, &s); err == nil {
			return strings.TrimSpace(s)
		}
	}
	var compact bytes.Buffer
	if err := json.Compact(&compact, trimmed); err == nil {
		return compact.String()
	}
	return string(trimmed)
}

// MergeOptions 把手机工具开关与 MCP 配置合并到 coreapi.Options 中（供 conv.open 与 conv.options 共用）。
func MergeOptions(base coreapi.Options, opts OpenOptions) coreapi.Options {
	if opts.Phone {
		base.Phone = true
	}
	if cfg := normalizeMCPConfig(opts.MCPConfig); cfg != "" {
		base.MCPConfig = cfg
	}
	return base
}

// SetPhone 在运行期动态开关或更新该对话的手机工具与 MCP 配置：先更新本地 spec（供断线重连时沿用），
// 再经 conv.options 下发给核心。
func (c *Conversation) SetPhone(ctx context.Context, opts OpenOptions) error {
	c.mu.Lock()
	c.spec.Phone = opts.Phone
	c.spec.MCPConfig = slices.Clone(opts.MCPConfig)
	o := c.spec.Options
	o.Phone = opts.Phone
	o.MCPConfig = normalizeMCPConfig(opts.MCPConfig)
	c.spec.Options = o
	c.mu.Unlock()
	return c.do(func(v coreapi.Conv) error { return v.SetOptions(ctx, o) })
}

// SetAway 通知核心该对话的持有者当前是否不在前台观看（经 conv.options 下发，重连时沿用）。值未变化时跳过发送。
func (c *Conversation) SetAway(ctx context.Context, away bool) error {
	c.mu.Lock()
	if c.spec.Options.Away == away {
		c.mu.Unlock()
		return nil
	}
	o := MergeOptions(c.spec.Options, OpenOptions{Phone: c.spec.Phone, MCPConfig: c.spec.MCPConfig})
	o.Away = away
	c.spec.Options.Away = away
	c.mu.Unlock()
	return c.do(func(v coreapi.Conv) error { return v.SetOptions(ctx, o) })
}

// MCPReply 回送手机工具的执行结果或错误（对应 conv.mcp 的 request_id）。
func (c *Conversation) MCPReply(ctx context.Context, requestID string, response json.RawMessage) error {
	if len(bytes.TrimSpace(response)) == 0 {
		response = json.RawMessage(`{}`)
	}
	return c.do(func(v coreapi.Conv) error { return v.MCPReply(ctx, requestID, response) })
}

// Preset 给该对话预设模型、思考强度与追加系统提示词（conv.preset，定时任务/通知触发用）。
func (c *Conversation) Preset(ctx context.Context, model, effort, hint string) error {
	return c.do(func(v coreapi.Conv) error { return v.Preset(ctx, model, effort, hint) })
}

// Busy 报告该对话此刻是否仍处于回答轮次中（包含 conv.state.busy 与尚未完成 turnFinished 收尾的轮次）。
func (c *Conversation) Busy() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.state.Busy || c.turnRunning
}

// LastAnswer 返回当前条目中最后一条助手回答的文本，没有时为空。
func (c *Conversation) LastAnswer() string {
	c.mu.Lock()
	defer c.mu.Unlock()
	return lastAnswerText(c.items)
}

func lastAnswerText(list []items.Item) string {
	for i := len(list) - 1; i >= 0; i-- {
		if list[i].Kind == items.Answer {
			return list[i].Text
		}
	}
	return ""
}
