package chat

import (
	"cmp"
	"context"
	"log"
	"maps"
	"slices"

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
func (c *Conversation) Watch(ctx context.Context, t Target, watch bool) error {
	c.mu.Lock()
	if _, ok := c.watched[t]; watch && !ok {
		c.watched[t] = nil
	} else if !watch {
		delete(c.watched, t)
	}
	shared := !watch && t.onAgentTree() && c.agentTreeWatchedLocked()
	c.mu.Unlock()
	if shared {
		return nil
	}
	err := c.do(func(v coreapi.Conv) error { return t.watch(ctx, v, watch) })
	if watch || !t.onAgentTree() {
		return err
	}
	// 停的请求可能落在另一页刚发的订阅后面，核心会连它一起停掉，补订一次。
	c.mu.Lock()
	reopened := c.agentTreeWatchedLocked()
	c.mu.Unlock()
	if reopened {
		return c.do(func(v coreapi.Conv) error { return t.watch(ctx, v, true) })
	}
	return err
}

func (c *Conversation) agentTreeWatchedLocked() bool {
	for t := range c.watched {
		if t.onAgentTree() {
			return true
		}
	}
	return false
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
	tree := false
	for _, t := range targets {
		if t.onAgentTree() {
			if tree {
				continue
			}
			tree = true
		}
		if err := t.watch(ctx, c.api, true); err != nil {
			log.Printf("chat: %s 重新看 %v 没成：%v", c.name, t, err)
		}
	}
}
