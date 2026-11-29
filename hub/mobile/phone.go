package mobile

import (
	"encoding/json"
	"fmt"

	"github.com/dzshzx/Zeta/hub"
	"github.com/dzshzx/Zeta/hub/chat"
)

type (
	phoneConfigParams struct {
		Phone     bool            `json:"phone"`
		MCPConfig json.RawMessage `json:"mcp_config"`
	}
	// mcpReplyParams 的对话：conv_id 找不到时按 backend、session_id、key 找（见 hub.ConvRef）；都没给时是聊天窗格里的
	mcpReplyParams struct {
		hub.ConvRef
		RequestID string          `json:"request_id"`
		Response  json.RawMessage `json:"response"`
	}
)

func init() {
	onLoop("phone.set_config", func(c *Core, p phoneConfigParams) (any, error) {
		c.hub.SetPhoneConfig(chat.OpenOptions{Phone: p.Phone, MCPConfig: p.MCPConfig})
		return ok, nil
	})
	blocking("conv.mcp_reply", func(c *Core, p mcpReplyParams) (any, error) {
		if p.RequestID == "" {
			return nil, fmt.Errorf("missing request_id")
		}
		return c.await(func(done func(error)) { c.hub.MCPReply(p.ConvRef, p.RequestID, p.Response, done) })
	})
}
