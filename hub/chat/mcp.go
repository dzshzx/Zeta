package chat

import (
	"context"
	"time"

	"github.com/dzshzx/Zeta/helper/coreapi"
)

// MCPTimeout 是 MCP 管理请求最多等多久：核心自己最多等 Claude Code 2 分钟（重连、登录后换令牌再重连要连远程服务器），
// 这里多留一点。
const MCPTimeout = 2*time.Minute + 10*time.Second

// MCPStatus 是这个对话的 Claude Code 进程连着的 MCP 服务器（conv.mcp_status）；还没起进程时核心起一个。
func (c *Conversation) MCPStatus(ctx context.Context) (coreapi.MCPStatus, error) {
	return mcpDo(c, func(v coreapi.Conv) (coreapi.MCPStatus, error) { return v.MCPStatus(ctx) })
}

// MCPToggle 开或关服务器 name，只对这个对话的进程生效（conv.mcp_toggle），返回之后的状态。
func (c *Conversation) MCPToggle(ctx context.Context, name string, enabled bool) (coreapi.MCPStatus, error) {
	return mcpDo(c, func(v coreapi.Conv) (coreapi.MCPStatus, error) { return v.MCPToggle(ctx, name, enabled) })
}

// MCPReconnect 重连服务器 name（conv.mcp_reconnect），返回之后的状态。
func (c *Conversation) MCPReconnect(ctx context.Context, name string) (coreapi.MCPStatus, error) {
	return mcpDo(c, func(v coreapi.Conv) (coreapi.MCPStatus, error) { return v.MCPReconnect(ctx, name) })
}

// MCPLogout 清掉服务器 name 的登录（conv.mcp_logout），返回之后的状态。
func (c *Conversation) MCPLogout(ctx context.Context, name string) (coreapi.MCPStatus, error) {
	return mcpDo(c, func(v coreapi.Conv) (coreapi.MCPStatus, error) { return v.MCPLogout(ctx, name) })
}

// MCPLogin 开始登录服务器 name（conv.mcp_login），见 coreapi.MCPLogin。
func (c *Conversation) MCPLogin(ctx context.Context, name string) (coreapi.MCPLogin, error) {
	return mcpDo(c, func(v coreapi.Conv) (coreapi.MCPLogin, error) { return v.MCPLogin(ctx, name) })
}

// MCPLoginCallback 交回登录后浏览器最后跳到的网址（conv.mcp_login_callback），成了返回重连后的状态。
func (c *Conversation) MCPLoginCallback(ctx context.Context, name, callbackURL string) (coreapi.MCPStatus, error) {
	return mcpDo(c, func(v coreapi.Conv) (coreapi.MCPStatus, error) { return v.MCPLoginCallback(ctx, name, callbackURL) })
}

func mcpDo[T any](c *Conversation, f func(coreapi.Conv) (T, error)) (T, error) {
	var out T
	err := c.do(func(v coreapi.Conv) error {
		var e error
		out, e = f(v)
		return e
	})
	return out, err
}
