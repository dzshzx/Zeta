package hub

import (
	"context"

	"github.com/dzshzx/Zeta/helper/sessionproto"
	"github.com/dzshzx/Zeta/hub/locales"
)

// Handoff 是对话的会话正被 Zeta 之外的进程（终端里的 Claude Code）占着时，「别处运行」卡片上「接管」背后的状态
// （同 Kotlin 版的 SessionHandoff）。那边闲不闲由核心盯着，推在 conv.state 的 occupant 里；那边自己退出时核心自动解开
// blocked。这里只管用户点了「接管」：sessions.handoff 把会话接过来，交出来了核心解开 blocked、推来 conv.state，卡片跟着收起。
type Handoff struct {
	// Handing：正在接过来。
	Handing bool
	// Problem 是上次没接过来的原因（显示时用 locales.ErrorText 说），再接时清掉。
	Problem error
}

// HandOver 把编号为 convID（空则解析为 ForegroundID）的会话从别处接过来（用户点了「接管」）：
// 那边闲着或在等确认时让它像 /exit 那样退出，正忙时不动。主线程上调用。
func (h *Hub) HandOver(convID string) {
	e := h.convs.resolve(convID)
	if e == nil {
		return
	}
	session := e.sessionID()
	if session == "" || e.handoff.Handing {
		return
	}
	ho := &e.handoff
	ho.Handing, ho.Problem = true, nil
	e.touchUrgent(h.convs)
	core := h.sessionsCall(e.backend)
	h.background(sessionsTimeout, func(ctx context.Context) func() {
		r, err := core.HandOffSession(ctx, session)
		return func() {
			ho.Handing = false
			switch {
			case err != nil:
				ho.Problem = locales.Wrap(err, locales.HandoffFailed)
			case !r.Handed && r.Status != nil && *r.Status == sessionproto.StatusStuck:
				ho.Problem = errHandoffStuck
			}
			e.touchUrgent(h.convs)
		}
	})
}

// errHandoffStuck 是那边卡住了、没有退出，接不过来。
var errHandoffStuck = locales.Err(locales.HandoffStuck)
