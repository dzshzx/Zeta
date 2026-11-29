package mobile

import (
	"encoding/json"
	"fmt"

	"github.com/dzshzx/Zeta/hub/chat"
)

type (
	phoneConfigParams struct {
		Phone     bool            `json:"phone"`
		MCPConfig json.RawMessage `json:"mcp_config"`
	}
	mcpReplyParams struct {
		ConvID    string          `json:"conv_id"`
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
		done := make(chan error, 1)
		c.Do(func() {
			c.hub.MCPReply(p.ConvID, p.RequestID, p.Response, func(err error) {
				done <- err
			})
		})
		if err := <-done; err != nil {
			return nil, err
		}
		return ok, nil
	})
}
