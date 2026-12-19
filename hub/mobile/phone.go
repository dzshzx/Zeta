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
		Backend  string                          `json:"backend"`
		DeviceID string                          `json:"device_id"`
		Device   string                          `json:"device"`
		Items    []coreapi.PhoneNotificationItem `json:"items"`
	}
)

func init() {
	onLoop("phone.set_config", func(c *Core, p phoneConfigParams) (any, error) {
		c.hub.SetPhoneProvider(hub.PhoneProviderConfig{
			Enabled:      p.Enabled,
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
		type syncReply struct {
			res coreapi.PhoneSyncNotificationsResult
			err error
		}
		ch := make(chan syncReply, 1)
		started := false
		panicked := c.wait(func() {
			started = true
			c.hub.PhoneSyncNotifications(p.Backend, coreapi.PhoneSyncNotificationsParams{
				DeviceID: p.DeviceID,
				Device:   p.Device,
				Items:    p.Items,
			}, func(res coreapi.PhoneSyncNotificationsResult, err error) {
				select {
				case ch <- syncReply{res: res, err: err}:
				default:
				}
			})
		}, false)
		if panicked != nil {
			return nil, fmt.Errorf("internal panic: %v", panicked)
		}
		if !started {
			return nil, errClosed
		}
		var out syncReply
		select {
		case out = <-ch:
		case <-c.loopDone:
			select {
			case out = <-ch:
			default:
				return nil, errClosed
			}
		}
		if out.err != nil {
			return nil, out.err
		}
		return out.res, nil
	})
}
