package mobile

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

func mcpRoute(name string, f func(ctx context.Context, conv *chat.Conversation, p mcpParams) (any, error)) {
	convBlocking(name, chat.MCPTimeout, f)
}
