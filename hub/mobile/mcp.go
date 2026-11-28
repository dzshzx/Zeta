package mobile

// 聊天页对话的 MCP 服务器面板（docs/ios.md「核心桥」的 chat.mcp_*）：只对这个对话的 Claude Code 进程生效，不改配置文件。
// 转给 hub/chat 的同名请求（核心的 conv.mcp_*，见 docs/core.md「对话」），结果原样交给界面；要连远程服务器、等登录后重连，
// 所以在调用方线程上等，最多 chat.MCPTimeout。出错的文字核心已按语言写好（带原文），界面照原样显示。

import (
	"context"

	"github.com/dzshzx/Zeta/hub/chat"
)

type mcpParams struct {
	Name        string `json:"name"`
	Enabled     bool   `json:"enabled"`
	CallbackURL string `json:"callback_url"`
}

func init() {
	mcpRoute("chat.mcp_status", func(ctx context.Context, conv *chat.Conversation, _ mcpParams) (any, error) {
		return conv.MCPStatus(ctx)
	})
	mcpRoute("chat.mcp_toggle", func(ctx context.Context, conv *chat.Conversation, p mcpParams) (any, error) {
		return conv.MCPToggle(ctx, p.Name, p.Enabled)
	})
	mcpRoute("chat.mcp_reconnect", func(ctx context.Context, conv *chat.Conversation, p mcpParams) (any, error) {
		return conv.MCPReconnect(ctx, p.Name)
	})
	mcpRoute("chat.mcp_logout", func(ctx context.Context, conv *chat.Conversation, p mcpParams) (any, error) {
		return conv.MCPLogout(ctx, p.Name)
	})
	mcpRoute("chat.mcp_login", func(ctx context.Context, conv *chat.Conversation, p mcpParams) (any, error) {
		return conv.MCPLogin(ctx, p.Name)
	})
	mcpRoute("chat.mcp_login_callback", func(ctx context.Context, conv *chat.Conversation, p mcpParams) (any, error) {
		return conv.MCPLoginCallback(ctx, p.Name, p.CallbackURL)
	})
}

// mcpRoute 登记一个对聊天页对话做的 MCP 请求：在调用方线程上等，最多 chat.MCPTimeout。
func mcpRoute(name string, f func(ctx context.Context, conv *chat.Conversation, p mcpParams) (any, error)) {
	blocking(name, func(c *Core, p mcpParams) (any, error) {
		conv, err := c.chatConv()
		if err != nil {
			return nil, err
		}
		ctx, cancel := context.WithTimeout(context.Background(), chat.MCPTimeout)
		defer cancel()
		return f(ctx, conv, p)
	})
}
