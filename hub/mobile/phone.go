package mobile

import (
	"encoding/json"
	"fmt"

	"github.com/dzshzx/Zeta/hub"
)

type (
	phoneConfigParams struct {
		Enabled      *bool             `json:"enabled"`
		Phone        bool              `json:"phone"`
		Tools        []json.RawMessage `json:"tools"`
		Instructions string            `json:"instructions"`
		Device       string            `json:"device"`
	}
	phoneReplyParams struct {
		Backend   string          `json:"backend"`
		RequestID string          `json:"request_id"`
		Response  json.RawMessage `json:"response"`
	}
)

func init() {
	onLoop("phone.set_config", func(c *Core, p phoneConfigParams) (any, error) {
		enabled := p.Phone
		if p.Enabled != nil {
			enabled = *p.Enabled
		}
		c.hub.SetPhoneProvider(hub.PhoneProviderConfig{
			Enabled:      enabled,
			Tools:        p.Tools,
			Instructions: p.Instructions,
			Device:       p.Device,
		})
		return ok, nil
	})
	blocking("phone.reply", func(c *Core, p phoneReplyParams) (any, error) {
		if p.Backend == "" {
			return nil, fmt.Errorf("missing backend")
		}
		if p.RequestID == "" {
			return nil, fmt.Errorf("missing request_id")
		}
		return c.await(func(done func(error)) { c.hub.PhoneReply(p.Backend, p.RequestID, p.Response, done) })
	})
}
