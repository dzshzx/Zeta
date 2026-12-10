package chat

import "github.com/dzshzx/Zeta/helper/coreapi"

// turnRoots 记着本轮开始那一刻已有的执行树根节点，用来判断「本轮派出过子代理」：本轮进行中出现了不在这个集合里的根节点即是。
// 只在亲眼看到忙碌由假变真时记；整份状态一来就在忙（中途接入、断线重连）时说不出本轮之前有哪些，记为未知，按没派出过算。
type turnRoots struct {
	known bool
	ids   map[string]bool
}

// trackTurnRootsLocked 在状态或轮次变化后调用（持 c.mu）：prevBusy 是变化前是否忙碌，fromFull 表示这次变化来自整份状态。
func (c *Conversation) trackTurnRootsLocked(prevBusy, fromFull bool) {
	busy := c.state.Busy || c.turnRunning
	switch {
	case !busy:
		c.turnRoots = turnRoots{}
	case prevBusy:
	case fromFull:
		c.turnRoots = turnRoots{}
	default:
		c.turnRoots = turnRoots{known: true, ids: rootIDSet(c.state.AgentTree)}
	}
}

// dispatchedThisTurnLocked 数本轮进行中出现的、本轮开始时没有的非 /swarm 根节点（持 c.mu）；不知道基线时为 0。
func (c *Conversation) dispatchedThisTurnLocked() int {
	if !c.turnRoots.known {
		return 0
	}
	n := 0
	for _, r := range NonSwarmAgentTreeRoots(c.state.AgentTree, c.state.Swarm) {
		if r.ID != "" && !c.turnRoots.ids[r.ID] {
			n++
		}
	}
	return n
}

func rootIDSet(s *coreapi.AgentTreeState) map[string]bool {
	if s == nil || len(s.Roots) == 0 {
		return nil
	}
	out := make(map[string]bool, len(s.Roots))
	for _, r := range s.Roots {
		if r.ID != "" {
			out[r.ID] = true
		}
	}
	return out
}

// Background 是此刻的「后台与多代理」状态投影（同一把锁内按本轮基线算）。
func (c *Conversation) Background() BackgroundStatus {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.backgroundLocked()
}

func (c *Conversation) backgroundLocked() BackgroundStatus {
	busy := c.state.Busy || c.turnRunning
	dispatched := 0
	if busy {
		dispatched = c.dispatchedThisTurnLocked()
	}
	return c.state.BackgroundStatus(busy, dispatched)
}
