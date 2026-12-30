package chat

import (
	"cmp"
	"context"
	"encoding/json"
	"log"

	"github.com/dzshzx/Zeta/helper/coreapi"
	"github.com/dzshzx/Zeta/helper/locales"
	"github.com/dzshzx/Zeta/helper/sessionproto"
	"github.com/dzshzx/Zeta/helper/tasks"
	"github.com/dzshzx/Zeta/hub/chat/items"
)

// Subagent 是子代理查看页看着的一个子代理：conv.subagent 推送合并到现在的样子。
type Subagent struct {
	// Meta 是它记录旁边的说明，还没读到时为 nil。
	Meta *SubagentMeta `json:"meta"`
	// Outcome 是结局：completed、failed、stopped，还没结束时为空。
	Outcome string `json:"outcome"`
	// Error 是子代理执行失败的原因（源语言或原文），ErrorMsg 是面向界面的本地化种类码；区别于读记录失败的 Failure。
	Error    string       `json:"error,omitempty"`
	ErrorMsg *locales.Msg `json:"error_msg,omitempty"`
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
	// Harness 是子代理所属的工具（跨工具委派节点以执行树节点声明为准，否则跟随当前对话），仅在内存中供界面展示模型使用。
	Harness string `json:"-"`
	// AccessMode 是跨工具委派节点的访问模式（"read-only" | "write"），无则为空。
	AccessMode string `json:"access_mode,omitempty"`
	// Worktree 是跨工具可写委派节点关联的 Git worktree 状态。
	Worktree *sessionproto.AgentTreeWorktree `json:"worktree,omitempty"`
	// WorktreeLabel 是 Worktree 的单行本地化摘要。
	WorktreeLabel string `json:"worktreeLabel,omitempty"`
	// Items 是它的记录，和聊天条目同格式。每次推送换成新的切片，拿到的不会被后来的推送改掉；只读。
	Items []items.Item `json:"-"`
	// Rev 每收到一次推送加一：界面据此知道要不要换条目（ChangesSince）。
	Rev     int `json:"-"`
	changes []ItemsChange
}

const keptChanges = 64

// ErrorIn 返回子代理执行失败原因在界面语言 lang 下的展示文案；无种类码时原样返回 Error。
func (s Subagent) ErrorIn(lang string) string {
	if s.ErrorMsg == nil {
		return s.Error
	}
	return s.ErrorMsg.InOr(lang, s.Error)
}

// WorktreeLabelIn 返回关联 worktree 在界面语言 lang 下的单行摘要；无 worktree 时返回 WorktreeLabel 兜底值。
func (s Subagent) WorktreeLabelIn(lang string) string {
	if s.Worktree != nil {
		return FormatWorktreeLabel(s.Worktree, lang)
	}
	return s.WorktreeLabel
}

// In 返回失败原因与 worktree 摘要按语言 lang 说好并剥离内部 ErrorMsg 的一份（不改 s）。
func (s Subagent) In(lang string) Subagent {
	if s.ErrorMsg != nil {
		s.Error = s.ErrorIn(lang)
		s.ErrorMsg = nil
	}
	if s.Worktree != nil {
		s.WorktreeLabel = FormatWorktreeLabel(s.Worktree, lang)
	}
	return s
}

// ChangesSince 是从 rev 那一版到现在的条目变化，依次套上（Full 的整份换，别的 Splice）就是 Items；
// ok 为假时差得太多、已经没记着了，调用方整份换成 Items。
func (s Subagent) ChangesSince(rev int) (changes []ItemsChange, ok bool) {
	behind := s.Rev - rev
	if behind < 0 || behind > len(s.changes) {
		return nil, false
	}
	return s.changes[len(s.changes)-behind:], true
}

// SubagentMeta 是子代理记录旁边的说明（meta）。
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
	var meta SubagentMeta
	if s.Meta != nil {
		meta = *s.Meta
	}
	c.fillSubagentFromTask(toolUseID, &s, &meta)
	nodeHarness := c.fillSubagentFromAgentTree(toolUseID, &s, &meta)
	c.fillSubagentFromSwarm(toolUseID, &s, &meta)
	s.Harness = cmp.Or(nodeHarness, c.state.Harness)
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

func matchesSubagentID(id, toolUseID, agentID string) bool {
	return id == toolUseID || (agentID != "" && id == agentID)
}

// SubagentHarnesses 返回当前执行树与根节点摘要中显式声明了 Harness 的节点映射（nodeID -> harness），供列表批量渲染避免逐行加锁遍历。
func (c *Conversation) SubagentHarnesses() map[string]string {
	c.mu.Lock()
	defer c.mu.Unlock()
	var out map[string]string
	set := func(id, harness string) {
		if id == "" || harness == "" {
			return
		}
		if out == nil {
			out = make(map[string]string)
		}
		out[id] = harness
	}
	if c.state.AgentTree != nil {
		for _, r := range c.state.AgentTree.Roots {
			set(r.ID, r.Harness)
		}
	}
	if b, _ := watchedAs[AgentTreeBoard](c, AgentTreeTarget()); b != nil {
		for _, n := range b.Nodes {
			set(n.ID, n.Harness)
		}
	}
	return out
}

func (c *Conversation) fillSubagentFromAgentTree(toolUseID string, s *Subagent, meta *SubagentMeta) (nodeHarness string) {
	if b, _ := watchedAs[AgentTreeBoard](c, AgentTreeTarget()); b != nil {
		for _, n := range b.Nodes {
			if !matchesSubagentID(n.ID, toolUseID, meta.AgentID) {
				continue
			}
			meta.AgentID = cmp.Or(meta.AgentID, n.ID)
			if n.Delegated {
				meta.Description = cmp.Or(meta.Description, n.Label, n.Role)
			} else {
				meta.Description = cmp.Or(meta.Description, n.Role, n.Label)
			}
			meta.AgentType = cmp.Or(meta.AgentType, n.TypeName)
			meta.Model = cmp.Or(meta.Model, n.Model)
			meta.Effort = cmp.Or(meta.Effort, n.Effort)
			nodeHarness = n.Harness
			s.AccessMode = cmp.Or(s.AccessMode, n.AccessMode)
			if s.Worktree == nil && n.Worktree != nil {
				s.Worktree = n.Worktree.Clone()
			}
			s.WorktreeLabel = cmp.Or(s.WorktreeLabel, n.WorktreeLabel)
			if s.Error == "" && n.Failure != nil && n.Failure.Text != "" && (s.State == "" || s.State == sessionproto.SubagentFailed) {
				s.Error = n.Failure.Text
				s.ErrorMsg = n.Failure.Msg
			}
			break
		}
	}
	if c.state.AgentTree == nil {
		return nodeHarness
	}
	for _, r := range c.state.AgentTree.Roots {
		if !matchesSubagentID(r.ID, toolUseID, meta.AgentID) {
			continue
		}
		meta.AgentID = cmp.Or(meta.AgentID, r.ID)
		if r.Delegated {
			meta.Description = cmp.Or(meta.Description, r.Label, r.Role)
		} else {
			meta.Description = cmp.Or(meta.Description, r.Role, r.Label)
		}
		meta.AgentType = cmp.Or(meta.AgentType, r.TypeName)
		meta.Model = cmp.Or(meta.Model, r.Model)
		meta.Effort = cmp.Or(meta.Effort, r.Effort)
		nodeHarness = cmp.Or(nodeHarness, r.Harness)
		break
	}
	return nodeHarness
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
	kept := append(cur.changes, msg.ItemsChange)
	if msg.Full {
		kept = []ItemsChange{msg.ItemsChange}
	}
	next := msg.Subagent
	next.Items, next.Rev, next.changes = list, cur.Rev+1, kept[max(0, len(kept)-keptChanges):]
	c.watched[target] = &next
	c.revs.Subagent++
	return true
}
