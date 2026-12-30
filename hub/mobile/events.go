package mobile

import (
	"github.com/dzshzx/Zeta/client/sshlink"
	"github.com/dzshzx/Zeta/hub"
	"github.com/egoist/mygo/i18n"
)

// Event 是核心向外推送的强类型实时对话事件（对应 Config.Event），即中枢的 hub.ConvEvent，
// 只是 Prompts 换成了按当前语言说好的文字，并携带与 Core.Seq 同一条线上的单调序号 Seq。Type 取值见 hub.Event* 常量：
// turnEnding、turnFinished、pendingChanged、sessionRead、phone.call、phone.reply_started、phone.cancel、phone.client_closed、conv_rekey、conv_closed、phone_cleanup。
type Event struct {
	Seq uint64 `json:"-"`
	hub.ConvEvent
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
	if ev.Prompts != nil {
		ev.Prompts = promptsSaid(ev.Prompts, i18n.Locale())
	}
	switch ev.Type {
	case hub.EventTurnEnding, hub.EventTurnFinished, hub.EventPendingChanged, hub.EventSessionRead, hub.EventConvClosed, hub.EventConvRekey:
		c.awayUrgent.Store(true)
	}
	seq := c.seq.Add(1)
	sshlink.RunSafe("mobile.event", func() { fn(Event{Seq: seq, ConvEvent: ev}) })
}
