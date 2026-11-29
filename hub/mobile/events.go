package mobile

import (
	"encoding/json"

	"github.com/dzshzx/Zeta/helper/prompt"
	"github.com/dzshzx/Zeta/hub"
	"github.com/egoist/mygo/i18n"
)

// Event 是核心向外推送的强类型实时对话事件（对应 Config.Event，iOS 传 nil 不受影响）。
// Type 取值见 hub.Event* 常量：turnEnding、turnFinished、pendingChanged、
// conv.mcp、conv.reply、conv.phone_cancel、conv_rekey、conv_closed、phone_cleanup。
type Event struct {
	Type       string          `json:"type"`
	ConvID     string          `json:"conv_id"`
	Backend    string          `json:"backend"`
	SessionID  string          `json:"session_id,omitempty"`
	Key        string          `json:"key,omitempty"`
	FromKey    string          `json:"from_key,omitempty"`
	ToKey      string          `json:"to_key,omitempty"`
	Title      string          `json:"title,omitempty"`
	Stopped    bool            `json:"stopped,omitempty"`
	Outcome    string          `json:"outcome,omitempty"`
	Text       string          `json:"text,omitempty"`
	Answer     string          `json:"answer,omitempty"`
	Busy       bool            `json:"busy,omitempty"`
	Prompts    []prompt.Prompt `json:"prompts,omitempty"`
	Unattended *hub.Unattended `json:"unattended,omitempty"`
	Payload    json.RawMessage `json:"payload,omitempty"`
	Reason     string          `json:"reason,omitempty"`
}

// SetEventHandler 设置接收结构化事件的回调；传 nil 关闭事件监听。
func (c *Core) SetEventHandler(fn func(Event)) {
	c.eventMu.Lock()
	c.onEvent = fn
	c.eventMu.Unlock()
	c.Do(func() {
		if fn != nil {
			c.hub.OnConvEvent(c.emitEvent)
		} else {
			c.hub.OnConvEvent(nil)
		}
	})
}

func (c *Core) emitEvent(ev hub.ConvEvent) {
	c.eventMu.RLock()
	fn := c.onEvent
	c.eventMu.RUnlock()
	if fn == nil {
		return
	}
	out := Event{
		Type:       ev.Type,
		ConvID:     ev.ConvID,
		Backend:    ev.Backend,
		SessionID:  ev.SessionID,
		Key:        ev.Key,
		FromKey:    ev.FromKey,
		ToKey:      ev.ToKey,
		Title:      ev.Title,
		Stopped:    ev.Stopped,
		Outcome:    ev.Outcome,
		Text:       ev.Text,
		Answer:     ev.Answer,
		Busy:       ev.Busy,
		Unattended: ev.Unattended,
		Payload:    ev.Payload,
		Reason:     ev.Reason,
	}
	if ev.Prompts != nil {
		out.Prompts = promptsSaid(ev.Prompts, i18n.Locale())
	}
	runSafe("mobile.event", func() { fn(out) })
}
