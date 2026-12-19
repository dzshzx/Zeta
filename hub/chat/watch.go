package chat

import (
	"cmp"
	"context"
	"log"
	"maps"
	"slices"
	"sync"

	"github.com/dzshzx/Zeta/helper/coreapi"
)

// Target 是能看着的一样东西：子代理（ID 是发起它的 Agent 调用或规范节点 ID）、后台任务（ID 是任务）、一次工作流（ID 是运行）、协同工作板看板或执行树看板（ID 为空）。
type Target struct {
	kind targetKind
	ID   string
}

type targetKind int

const (
	watchSubagent targetKind = iota
	watchOutput
	watchSwarm
	watchAgentTree
	watchWorkflow
)

// SubagentTarget 是 Agent 调用 toolUseID（或执行树节点 ID）发起的子代理，看着时用 Subagent 取它的记录。
func SubagentTarget(toolUseID string) Target { return Target{watchSubagent, toolUseID} }

// OutputTarget 是后台任务 task 的输出，看着时用 TaskOutput 取。
func OutputTarget(task string) Target { return Target{watchOutput, task} }

// SwarmTarget 是当前对话的协同工作板看板，看着时用 SwarmBoard 取合并后的状态。
func SwarmTarget() Target { return Target{kind: watchSwarm} }

// AgentTreeTarget 是当前对话的多代理执行树看板，看着时用 AgentTreeBoard 取投影后的状态。
func AgentTreeTarget() Target { return Target{kind: watchAgentTree} }

// WorkflowTarget 是工作流 run 的页面，看着时用 WorkflowBoard 取它派出的子代理。
func WorkflowTarget(run string) Target { return Target{watchWorkflow, run} }

// onAgentTree 报告 t 靠核心的执行树推送（conv.agent_tree）更新：核心对一个客户端只推一路，这些目标合用它。
func (t Target) onAgentTree() bool { return t.kind == watchAgentTree || t.kind == watchWorkflow }

// streamKey 返回 t 对应的逻辑流键：合用执行树推送的目标归入同一键，其余各目标自成一流。
func (t Target) streamKey() Target {
	if t.onAgentTree() {
		return Target{kind: watchAgentTree}
	}
	return t
}

// watchStream 维护单个逻辑流的串行锁与最近一次成功下发状态。
// 锁序固定为流锁在 c.mu 之外，RPC 期间绝不持有 c.mu。
type watchStream struct {
	mu          sync.Mutex
	refs        int
	seq         uint64
	wantPushSeq uint64
	sentKnown   bool
	sentOn      bool
	sentSeq     uint64
}

func (c *Conversation) acquireWatchStreamLocked(key Target) *watchStream {
	s := c.watchStreams[key]
	if s == nil {
		s = &watchStream{}
		c.watchStreams[key] = s
	}
	s.refs++
	return s
}

func (c *Conversation) releaseWatchStream(key Target, s *watchStream) {
	c.mu.Lock()
	s.refs--
	if s.refs == 0 && c.watchStreams[key] == s && (c.closed || !c.streamWatchedLocked(key)) {
		delete(c.watchStreams, key)
	}
	c.mu.Unlock()
}

func (c *Conversation) resetWatchStreamsLocked() {
	c.watchEpoch++
	for _, s := range c.watchStreams {
		s.sentKnown = false
		s.sentSeq = 0
	}
}

func (t Target) watch(ctx context.Context, v coreapi.Conv, watch bool) error {
	switch t.kind {
	case watchSubagent:
		return v.WatchSubagent(ctx, t.ID, watch)
	case watchOutput:
		return v.WatchTaskOutput(ctx, t.ID, watch)
	case watchSwarm:
		return v.WatchSwarm(ctx, watch)
	case watchAgentTree, watchWorkflow:
		return v.WatchAgentTree(ctx, watch)
	}
	return nil
}

// Watch 开始（watch 为真）或停止看着 t。
// 同一逻辑流的订阅与退订按流锁串行，并始终以 c.watched 的最新意图下发给核心。
func (c *Conversation) Watch(ctx context.Context, t Target, watch bool) error {
	key := t.streamKey()
	c.mu.Lock()
	if c.closed {
		c.mu.Unlock()
		return errNotConnected
	}
	if _, ok := c.watched[t]; watch && !ok {
		c.watched[t] = nil
	} else if !watch {
		delete(c.watched, t)
	}
	s := c.acquireWatchStreamLocked(key)
	s.seq++
	if watch {
		s.wantPushSeq = s.seq
	}
	c.mu.Unlock()
	defer c.releaseWatchStream(key, s)

	return c.flushWatchStream(ctx, t, key, s, false)
}

func (c *Conversation) syncWatchedStream(ctx context.Context, t Target, forcePush bool) error {
	key := t.streamKey()
	c.mu.Lock()
	if !c.streamWatchedLocked(key) {
		c.mu.Unlock()
		return nil
	}
	s := c.acquireWatchStreamLocked(key)
	if forcePush {
		s.seq++
		s.wantPushSeq = s.seq
	}
	c.mu.Unlock()
	defer c.releaseWatchStream(key, s)

	return c.flushWatchStream(ctx, t, key, s, true)
}

func (c *Conversation) flushWatchStream(ctx context.Context, t Target, key Target, s *watchStream, onlyIfWatched bool) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	c.mu.Lock()
	want := c.streamWatchedLocked(key)
	if onlyIfWatched && !want {
		c.mu.Unlock()
		return nil
	}
	snapSeq := s.seq
	wantPushSeq := s.wantPushSeq
	epoch := c.watchEpoch
	var needSend bool
	if want {
		needSend = !s.sentKnown || !s.sentOn || wantPushSeq > s.sentSeq
	} else {
		// sentKnown == false 时发一次退订，为此前可能失败或超时的 watch=true 兜底。
		needSend = !s.sentKnown || s.sentOn
	}
	c.mu.Unlock()

	if !needSend {
		return nil
	}
	if err := c.do(func(v coreapi.Conv) error { return t.watch(ctx, v, want) }); err != nil {
		c.mu.Lock()
		if c.watchEpoch == epoch {
			s.sentKnown = false
		}
		c.mu.Unlock()
		return err
	}
	c.mu.Lock()
	if c.watchEpoch == epoch {
		s.sentKnown = true
		s.sentOn = want
		s.sentSeq = snapSeq
	}
	c.mu.Unlock()
	return nil
}

func (c *Conversation) streamWatchedLocked(key Target) bool {
	if key.onAgentTree() {
		for t := range c.watched {
			if t.onAgentTree() {
				return true
			}
		}
		return false
	}
	_, ok := c.watched[key]
	return ok
}

func watchedAs[T any](c *Conversation, t Target) (v *T, ok bool) {
	got, ok := c.watched[t]
	v, _ = got.(*T)
	return v, ok
}

func (c *Conversation) rewatch(ctx context.Context) {
	c.mu.Lock()
	targets := slices.SortedFunc(maps.Keys(c.watched), func(a, b Target) int {
		return cmp.Or(cmp.Compare(a.kind, b.kind), cmp.Compare(a.ID, b.ID))
	})
	c.mu.Unlock()
	seen := map[Target]bool{}
	for _, t := range targets {
		key := t.streamKey()
		if seen[key] {
			continue
		}
		seen[key] = true
		if err := c.syncWatchedStream(ctx, t, false); err != nil {
			log.Printf("chat: %s 重新看 %v 没成：%v", c.name, t, err)
		}
	}
}
