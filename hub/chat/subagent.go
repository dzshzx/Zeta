package chat

import (
	"cmp"
	"context"
	"encoding/json"
	"log"

	"github.com/dzshzx/Zeta/helper/coreapi"
	"github.com/dzshzx/Zeta/helper/sessionproto"
	"github.com/dzshzx/Zeta/helper/tasks"
	"github.com/dzshzx/Zeta/hub/chat/items"
)

// Subagent 是子代理查看页看着的一个子代理：conv.subagent 推送合并到现在的样子（字段见 docs/core.md「对话」）。
type Subagent struct {
	// Meta 是它记录旁边的说明，还没读到时为 nil。
	Meta *SubagentMeta `json:"meta"`
	// Outcome 是结局：completed、failed、stopped，还没结束时为空。
	Outcome string `json:"outcome"`
	// Error 是子代理执行失败的原因，区别于读记录失败的 Failure。
	Error string `json:"error,omitempty"`
	// State 是核心给的查看页状态（sessionproto 的 Subagent*），还没推来时为空。
	State string `json:"state"`
	// SwarmStatus 是协同工作板成员在看板上的状态（working、waiting、killed），界面照看板的说法显示（SwarmStatusText）；
	// 不是成员时为空。
	SwarmStatus string `json:"swarm_status,omitempty"`
	// Prompt 是交给它的任务。
	Prompt   string `json:"prompt"`
	ToolUses int    `json:"tool_uses"`
	Running  bool   `json:"running"`
	// Loaded：读过它的记录；Missing：记录文件还没有；Failure 是读失败的原因。
	Loaded  bool   `json:"loaded"`
	Missing bool   `json:"missing"`
	Failure string `json:"failure"`
	File    string `json:"file"`
	// Skipped 是只留最近一段时前面略去的条数。
	Skipped int `json:"skipped"`
	// Items 是它的记录，和聊天条目同格式。每次推送换成新的切片，拿到的不会被后来的推送改掉；只读。
	Items []items.Item `json:"-"`
	// Rev 每收到一次推送加一：界面据此知道要不要换条目（ChangesSince）。
	Rev int `json:"-"`
	// changes 是最近几次推送带来的条目变化，最后一项把条目带到 Rev 这一版；整份推来时从它重记。
	changes []ItemsChange
}

// keptChanges 是 Subagent 最多记着最近几次的条目变化。
const keptChanges = 64

// ChangesSince 是从 rev 那一版到现在的条目变化，依次套上（Full 的整份换，别的 Splice）就是 Items；
// ok 为假时差得太多、已经没记着了，调用方整份换成 Items。
func (s Subagent) ChangesSince(rev int) (changes []ItemsChange, ok bool) {
	behind := s.Rev - rev
	if behind < 0 || behind > len(s.changes) {
		return nil, false
	}
	return s.changes[len(s.changes)-behind:], true
}

// SubagentMeta 是子代理记录旁边的说明（Claude Code 写的 meta）。
type SubagentMeta struct {
	AgentID     string `json:"agent_id"`
	AgentType   string `json:"agent_type"`
	Description string `json:"description"`
	Model       string `json:"model"`
	// Effort 是思考强度（low、medium 这些）：Model、Effort 是记录里最近一次回答实际用的，还没有回答时是派它时指定的。
	Effort string `json:"effort"`
	// Finished：做完了；Stopped：被停下了；Failed：失败结束。
	Finished   bool  `json:"finished"`
	Stopped    bool  `json:"stopped"`
	Failed     bool  `json:"failed,omitempty"`
	Background *bool `json:"background"`
}

// Subagent 是看着的子代理（SubagentTarget）此刻的样子，还没推来时条目以外只有下面垫上的几项；没在看着时 ok 为假。
// 说明、类型和交给它的任务空着时（核心的第一份还没推到）用后台任务清单、执行树或协同工作板名册里它那一项的垫上，查看页一打开就有概要。
func (c *Conversation) Subagent(toolUseID string) (s Subagent, ok bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	p, ok := watchedAs[Subagent](c, SubagentTarget(toolUseID))
	if p != nil {
		s = *p
	}
	var meta SubagentMeta // 另起一份，不改记着的那份
	if s.Meta != nil {
		meta = *s.Meta
	}
	c.fillSubagentFromTask(toolUseID, &s, &meta)
	c.fillSubagentFromAgentTree(toolUseID, &s, &meta)
	c.fillSubagentFromSwarm(toolUseID, &s, &meta)
	if meta != (SubagentMeta{}) {
		s.Meta = &meta
	}
	return s, ok
}

func (c *Conversation) fillSubagentFromTask(toolUseID string, s *Subagent, meta *SubagentMeta) {
	t, listed := c.state.AgentTask(toolUseID)
	if !listed {
		return
	}
	meta.Description = cmp.Or(meta.Description, t.Description)
	meta.AgentType = cmp.Or(meta.AgentType, t.AgentType)
	s.Prompt = cmp.Or(s.Prompt, t.Command)
	if s.Error != "" {
		return
	}
	if t.Error != "" {
		s.Error = t.Error
	} else if t.State == tasks.StateFailed && t.Summary != "" {
		s.Error = t.Summary
	}
}

func (c *Conversation) fillSubagentFromAgentTree(toolUseID string, s *Subagent, meta *SubagentMeta) {
	if b, _ := watchedAs[AgentTreeBoard](c, AgentTreeTarget()); b != nil {
		for _, n := range b.Nodes {
			if n.ID != toolUseID {
				continue
			}
			meta.AgentID = cmp.Or(meta.AgentID, n.ID)
			meta.Description = cmp.Or(meta.Description, n.Role, n.Label)
			meta.AgentType = cmp.Or(meta.AgentType, n.TypeName)
			meta.Model = cmp.Or(meta.Model, n.Model)
			if s.Error == "" && n.Failure != nil && n.Failure.Text != "" && (s.State == "" || s.State == sessionproto.SubagentFailed) {
				s.Error = n.Failure.Text
			}
			break
		}
	}
	if c.state.AgentTree == nil {
		return
	}
	for _, r := range c.state.AgentTree.Roots {
		if r.ID != toolUseID {
			continue
		}
		meta.AgentID = cmp.Or(meta.AgentID, r.ID)
		meta.Description = cmp.Or(meta.Description, r.Role, r.Label)
		meta.AgentType = cmp.Or(meta.AgentType, r.TypeName)
		break
	}
}

func (c *Conversation) fillSubagentFromSwarm(toolUseID string, s *Subagent, meta *SubagentMeta) {
	if b, _ := watchedAs[SwarmBoard](c, SwarmTarget()); b != nil {
		for _, m := range b.Members {
			if m.ConversationID != toolUseID {
				continue
			}
			meta.AgentID = cmp.Or(meta.AgentID, m.ConversationID)
			meta.Description = cmp.Or(meta.Description, m.Name, m.Role)
			meta.Model = cmp.Or(meta.Model, m.Model)
			if s.Error == "" && m.Failure != nil && m.Failure.Text != "" {
				s.Error = m.Failure.Text
			}
			break
		}
	}
	if c.state.Swarm == nil {
		return
	}
	for _, m := range c.state.Swarm.Members {
		if m.ConversationID != toolUseID {
			continue
		}
		meta.AgentID = cmp.Or(meta.AgentID, m.ConversationID)
		meta.Description = cmp.Or(meta.Description, m.Name, m.Role)
		meta.Model = cmp.Or(meta.Model, m.Model)
		break
	}
}

// applySubagent 合并一条 conv.subagent 推送，有变化时返回 true。没在看着的子代理的推送不要。
func (c *Conversation) applySubagent(line []byte) bool {
	var msg struct {
		ToolUseID string `json:"tool_use_id"`
		ItemsChange
		Subagent
	}
	if err := json.Unmarshal(line, &msg); err != nil {
		log.Printf("chat: %s 的 conv.subagent 解不开：%v", c.name, err)
		return false
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	target := SubagentTarget(msg.ToolUseID)
	cur, ok := watchedAs[Subagent](c, target)
	if !ok {
		return false
	}
	if cur == nil {
		cur = &Subagent{}
	}
	list := msg.ItemsChange.Items
	if !msg.Full {
		next, err := items.Splice(cur.Items, msg.At, msg.Remove, list)
		if err != nil {
			// 和核心那份对不上了（不该发生）：再看一次，核心从整份推起
			log.Printf("chat: %s 的子代理 %s：%v，重新看", c.name, msg.ToolUseID, err)
			go func() {
				ctx, cancel := context.WithTimeout(context.Background(), OpenTimeout)
				defer cancel()
				_ = c.do(func(v coreapi.Conv) error { return target.watch(ctx, v, true) })
			}()
			return false
		}
		list = next
	}
	// 记下这次的变化，好让界面照着改它那份（拿到的旧切片不受影响：只往后加、从前面截）
	kept := append(cur.changes, msg.ItemsChange)
	if msg.Full {
		kept = []ItemsChange{msg.ItemsChange}
	}
	next := msg.Subagent
	next.Items, next.Rev, next.changes = list, cur.Rev+1, kept[max(0, len(kept)-keptChanges):]
	c.watched[target] = &next
	c.revs.Watched++
	return true
}
