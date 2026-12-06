package mobile

import (
	"slices"

	"github.com/dzshzx/Zeta/helper/prompt"
	"github.com/dzshzx/Zeta/hub/chat"
)

// 订阅的后台对话（bg.watch）：界面要看不在聊天窗格里的对话的实时内容时（Android 的数字助理面板、顶部胶囊）按对话编号订阅，
// state 与 state.delta 的 background 给每个订阅着、开着、又不在聊天窗格里的对话带一份 Chat，条目按对话各自交变化。
// 一个对话的条目同一时刻只从一处交：在聊天窗格里时归 chat，换进去或换出来后另一处从整份开始，两边不重也不漏。
// 没订阅的后台对话不进 background；不订阅的界面（iOS、桌面版）收到的和没有这一块时一样。

type bgWatchParams struct {
	// ConvIDs 是此刻要订阅的全部对话编号，整份替换上一次的；空的是都不订阅了。
	ConvIDs []string `json:"conv_ids"`
}

func init() {
	onLoop("bg.watch", func(c *Core, p bgWatchParams) (any, error) {
		c.bgWatch = slices.Compact(slices.Sorted(slices.Values(p.ConvIDs)))
		for id := range c.bgShown {
			if !slices.Contains(c.bgWatch, id) {
				delete(c.bgShown, id)
			}
		}
		c.hub.SetBackgroundWatching(len(c.bgWatch) > 0)
		return ok, nil
	})
}

// forgetShown 让下一次 state 把聊天窗格和订阅着的后台对话的条目都整份交出去（界面要整份对齐时）。
func (c *Core) forgetShown() {
	c.shown = nil
	c.bgShown = nil
}

// backgroundState 给订阅着、开着、不在聊天窗格里的对话各建一份 Chat，按对话编号排。在核心 goroutine 上调用。
func (c *Core) backgroundState(locale string) []Chat {
	if len(c.bgWatch) == 0 {
		return nil
	}
	var inChat *chat.Conversation
	if ch := c.hub.Conv(c.hub.ForegroundID()); ch != nil {
		inChat = ch.Conv
	}
	if c.bgShown == nil {
		c.bgShown = map[string]*chat.Conversation{}
	}
	var out []Chat
	for _, id := range c.bgWatch {
		ch := c.hub.Conv(id)
		if ch == nil || ch.Conv == nil || ch.Conv == inChat {
			delete(c.bgShown, id)
			continue
		}
		conv, backend := ch.Conv, ch.Backend
		var u chat.Update
		if c.bgShown[id] != conv {
			c.bgShown[id] = conv
			u = conv.TakeAll()
		} else {
			u = conv.Take()
		}
		bg := Chat{ConvID: id, Backend: backend, Session: conv.Session(), Device: c.hub.Name(backend), Off: c.hub.Off(backend),
			Prompts: []prompt.Prompt{}, Items: []chat.ItemsChange{}}
		c.fillConv(&bg, conv, u, locale)
		out = append(out, bg)
	}
	return out
}
