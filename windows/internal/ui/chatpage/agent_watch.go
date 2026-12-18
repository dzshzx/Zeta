package chatpage

import (
	"context"

	"github.com/dzshzx/Zeta/hub/chat"
)

// 同一窗口的调用 ID 和树节点 ID 可能对应核心里的同一份代理记录。
// 每条会话一次只提交一组变更。等待回包期间只改目标，完成后再对齐到最新页面。
type agentFeed struct {
	owner   *chat.Conversation
	desired *subagentView
	active  string
	pending bool
}

func (p *chatPane) visibleAgent() *subagentView {
	// 任务页栈里的子代理暂时接替工作区，返回时恢复下面一层。
	for i := len(p.pages.stack) - 1; i >= 0; i-- {
		if v := p.pages.stack[i].agent; v != nil {
			return v
		}
	}
	if p.ws.visible() {
		return p.ws.current().top().agent
	}
	return nil
}

func (a *Page) syncAgentWatch(p *chatPane) {
	id := p.convID
	feed := a.agentFeeds[id]
	v := p.visibleAgent()
	if feed != nil && feed.owner != p.src.Conv {
		// 重新连接可能还用原会话号。旧连接的回包不可推进新连接的订阅。
		delete(a.agentFeeds, id)
		feed = nil
	}
	if feed == nil {
		if v == nil || p.src.Conv == nil || p.src.Opening {
			return
		}
		if a.agentFeeds == nil {
			a.agentFeeds = make(map[string]*agentFeed)
		}
		feed = &agentFeed{owner: p.src.Conv}
		a.agentFeeds[id] = feed
	}
	if v != nil && v != feed.desired {
		v.rev = 0
		v.failed = ""
	}
	feed.desired = v
	a.applyAgentWatch(id, feed)
}

func (a *Page) retryAgentWatch(p *chatPane, v *subagentView) {
	if p == nil || v == nil {
		return
	}
	v.failed = ""
	if feed := a.agentFeeds[p.convID]; feed != nil && feed.owner == p.src.Conv && feed.desired == v {
		if !feed.pending {
			feed.active = ""
			a.applyAgentWatch(p.convID, feed)
		}
		return
	}
	a.syncAgentWatch(p)
}

func (a *Page) applyAgentWatch(id string, feed *agentFeed) {
	if feed.pending {
		return
	}
	next := ""
	if v := feed.desired; v != nil {
		next = v.toolUseID
	}
	old := feed.active
	if old == next {
		if next == "" {
			delete(a.agentFeeds, id)
		}
		return
	}
	feed.pending = true
	finish := func(err error) {
		if a.agentFeeds[id] != feed {
			return
		}
		feed.pending = false
		feed.active = next
		if err != nil && feed.desired != nil && feed.desired.toolUseID == next {
			feed.desired.failed = err.Error()
		}
		a.applyAgentWatch(id, feed)
	}
	a.hub.RunOnConvThen(id, func(ctx context.Context, c *chat.Conversation) func() {
		if c != feed.owner {
			return func() { finish(nil) }
		}
		if old != "" {
			_ = c.Watch(ctx, chat.SubagentTarget(old), false)
		}
		var err error
		if next != "" {
			err = c.Watch(ctx, chat.SubagentTarget(next), true)
		}
		return func() { finish(err) }
	}, finish)
}
