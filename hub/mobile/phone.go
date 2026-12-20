package mobile

import (
	"encoding/json"
	"fmt"

	"github.com/dzshzx/Zeta/helper/coreapi"
	"github.com/dzshzx/Zeta/hub"
)

type (
	phoneConfigParams struct {
		Enabled      bool              `json:"enabled"`
		KeepAlive    bool              `json:"keep_alive"`
		Tools        []json.RawMessage `json:"tools"`
		Instructions string            `json:"instructions"`
		Device       string            `json:"device"`
		DeviceID     string            `json:"device_id"`
	}
	phoneReplyParams struct {
		Backend   string          `json:"backend"`
		RequestID string          `json:"request_id"`
		Response  json.RawMessage `json:"response"`
	}
	phoneSyncNotificationsParams struct {
		Backend   string                          `json:"backend"`
		DeviceID  string                          `json:"device_id"`
		Device    string                          `json:"device"`
		ArchiveID string                          `json:"archive_id"`
		Items     []coreapi.PhoneNotificationItem `json:"items"`
	}
)

func init() {
	onLoop("phone.set_config", func(c *Core, p phoneConfigParams) (any, error) {
		c.hub.SetPhoneProvider(hub.PhoneProviderConfig{
			Enabled:      p.Enabled,
			KeepAlive:    p.KeepAlive,
			Tools:        p.Tools,
			Instructions: p.Instructions,
			Device:       p.Device,
			DeviceID:     p.DeviceID,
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
	blocking("phone.sync_notifications", func(c *Core, p phoneSyncNotificationsParams) (any, error) {
		if p.Backend == "" {
			return nil, fmt.Errorf("missing backend")
		}
		return awaitValue(c, func(done func(coreapi.PhoneSyncNotificationsResult, error)) {
			c.hub.PhoneSyncNotifications(p.Backend, coreapi.PhoneSyncNotificationsParams{
				DeviceID:  p.DeviceID,
				Device:    p.Device,
				ArchiveID: p.ArchiveID,
				Items:     p.Items,
			}, done)
		})
	})
}
