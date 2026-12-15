package chat

import (
	"context"
	"errors"

	"github.com/dzshzx/Zeta/helper/coreapi"
	"github.com/dzshzx/Zeta/helper/sessionproto"
	"github.com/dzshzx/Zeta/helper/tasks"
)

type SubagentControls = sessionproto.SubagentControls

func (s State) CanQuerySubagents() bool {
	return s.Process && !s.Blocked && !s.LoadingHistory && !s.Rewinding && s.AgentControl == sessionproto.SubagentControlThread
}

// SubagentCandidates 供选择收件人时逐一核对权限；有记录不代表能直接输入。
func (s State) SubagentCandidates() []string {
	if !s.CanQuerySubagents() {
		return nil
	}
	return s.agentIDs(false)
}

// StoppableSubagents 只给出当前对话正在运行、可单独停止的普通子代理。工作流、协同成员和后台命令不参与。
func (s State) StoppableSubagents() []string {
	if !s.Process || s.Blocked || s.LoadingHistory || s.Rewinding ||
		(s.AgentControl != sessionproto.SubagentControlThread && s.AgentControl != sessionproto.SubagentControlTask) {
		return nil
	}
	return s.agentIDs(true)
}

func (s State) agentIDs(stopping bool) []string {
	var ids []string
	seen := map[string]bool{}
	add := func(id string) {
		if id != "" && id != s.Session && !seen[id] {
			seen[id] = true
			ids = append(ids, id)
		}
	}
	for _, r := range NonSwarmAgentTreeRoots(s.AgentTree, s.Swarm) {
		if !stopping {
			add(r.ID)
			continue
		}
		t, listed := s.AgentTask(r.ID)
		if !AgentTreeRootOngoing(r, s.Process) || listed && t.Stopping {
			continue
		}
		if s.CanQuerySubagents() {
			add(r.ID)
		} else if listed && t.Running() {
			add(t.ID)
		}
	}
	for _, t := range s.ExtraTasks() {
		if t.Kind == tasks.KindAgent && (!stopping || t.Running() && !t.Stopping) {
			add(t.ID)
		}
	}
	return ids
}

func (c *Conversation) SubagentControls(ctx context.Context, id string) (SubagentControls, error) {
	return doValue(c, func(v coreapi.Conv) (SubagentControls, error) { return v.ControlSubagent(ctx, id, "query", "") })
}

func (c *Conversation) SendSubagent(ctx context.Context, id, text string) error {
	return c.do(func(v coreapi.Conv) error { _, err := v.ControlSubagent(ctx, id, "send", text); return err })
}

func (c *Conversation) StopSubagent(ctx context.Context, id string) error {
	return c.do(func(v coreapi.Conv) error { _, err := v.ControlSubagent(ctx, id, "stop", ""); return err })
}

// StopSubagents 只处理用户确认的名单。权限和状态由核心在每次操作前再核对。
func (c *Conversation) StopSubagents(ctx context.Context, ids []string) error {
	var failures []error
	seen := map[string]bool{}
	for _, id := range ids {
		if seen[id] {
			continue
		}
		seen[id] = true
		if err := ctx.Err(); err != nil {
			failures = append(failures, err)
			break
		}
		if err := c.StopSubagent(ctx, id); err != nil {
			failures = append(failures, err)
		}
	}
	return errors.Join(failures...)
}
