package conv

import (
	"bytes"
	"cmp"
	"encoding/json"
	"slices"

	"github.com/dzshzx/Zeta/helper/harnessdef"
	"github.com/dzshzx/Zeta/helper/sessionproto"
	"github.com/dzshzx/Zeta/helper/transcript"
)

// subagentSystem 是输出流里子代理开始（task_started）、结局（task_notification）用到的几项。
type subagentSystem struct {
	TaskType    string `json:"task_type"`
	ToolUseID   string `json:"tool_use_id"`
	TaskID      string `json:"task_id"`
	Status      string `json:"status"`
	Description string `json:"description"`
}

// agentResult 是主对话里 Agent 调用的结果上带着的子代理 id（前台的做完时、后台的一起来就有）。
type agentResult struct {
	ToolUseResult struct {
		AgentID string `json:"agentId"`
	} `json:"tool_use_result"`
}

// observeSubagents 跟着输出流里和子代理有关的事件：记下 Agent 调用和子代理 id 的对应、子代理的结局，
// 子代理内部的消息交给有人看着的那个子代理。e 是 line 解出来的。
func (c *Conversation) observeSubagents(e event, line []byte) {
	switch {
	case e.Type == "system" && (e.Subtype == "task_started" || e.Subtype == "task_notification"):
		var s subagentSystem
		if json.Unmarshal(line, &s) == nil && s.TaskID != "" {
			c.observeTask(e.Subtype, s)
		}
	case (e.Type == "assistant" || e.Type == "user") && e.Message != nil && e.ParentToolUseID != "":
		// 直接输入的命令的子代理挂在 forked-command-<命令名> 下，查看页认的是补出来的调用
		l := c.subagents.logs[cmp.Or(c.subagents.parents.get(e.ParentToolUseID), e.ParentToolUseID)]
		if l != nil && len(l.watchers) > 0 &&
			l.t.observeLive(subagentEvent{Type: e.Type, Timestamp: c.deps.now(), Message: *e.Message, ToolUseResult: e.ToolUseResult}) {
			c.publishSubagent(l)
			c.followSubagent(l)
		}
	case e.Type == "user" && e.Message != nil && bytes.Contains(line, []byte(`"agentId"`)):
		var r agentResult
		if json.Unmarshal(line, &r) != nil || r.ToolUseResult.AgentID == "" {
			return
		}
		for _, b := range e.Message.Content.Blocks {
			if b.ToolUseID != "" {
				c.subagents.ids.put(b.ToolUseID, r.ToolUseResult.AgentID)
				return
			}
		}
	}
}

// observeTask：子代理开始时记下 Agent 调用对应的子代理 id；报了结局时记下，有人看着的那个跟着更新。
func (c *Conversation) observeTask(subtype string, s subagentSystem) {
	if subtype == "task_started" {
		if s.TaskType != "local_agent" {
			return
		}
		toolUse := s.ToolUseID
		if toolUse == "" {
			// 用户直接输入的、在子代理里跑的斜杠命令：没有调用，补一个（见 transcript.ForkedCommandEvents）
			name, ok := transcript.ForkedCommandName(s.Description)
			if !ok {
				return
			}
			toolUse = transcript.ForkedCommandID(s.TaskID)
			c.r.ApplyAssistantAt(transcript.ForkedCommandCall(s.TaskID, name), false, c.deps.now())
			// 键只有命令名：这种命令在前台跑、占着这一轮，同名的下一次要等它结束，不会同时有两个
			c.subagents.parents.put(transcript.ForkedCommandParent(name), toolUse)
		}
		c.subagents.ids.put(toolUse, s.TaskID)
		// 做完的子代理被 SendMessage 续派时，Claude Code 对同一个任务再发一次 task_started：
		// 清掉上次结局并记入实时运行集（压过磁盘上还没刷新的旧 meta.Finished/Stopped），唤醒查看页接着拉记录
		c.subagents.ended.drop(s.TaskID)
		c.subagents.active.put(s.TaskID, "1")
		c.refreshSubagent(s.TaskID)
		// 发起它的不一定是 Agent 一类的工具（在子代理里跑的技能也报这个）：那一步现在才知道能点进去看
		if c.r.MarkSubagent(toolUse, s.TaskID) {
			c.changed()
		}
		return
	}
	if s.Status != "completed" && s.Status != "failed" && s.Status != "stopped" {
		return
	}
	c.subagents.active.drop(s.TaskID)
	c.subagents.ended.put(s.TaskID, s.Status)
	if s.Status != "stopped" && transcript.IsForkedCommand(c.subagents.ids.keyOf(s.TaskID)) {
		// 补出来的调用没有别的结果会来：结局到了就收尾，结果照在子代理里跑的技能那样带上子代理 id。
		// 用户停下的不补，这一轮结束时和别的调用一样标成已中断
		m, opts := transcript.ForkedCommandResult(s.TaskID, s.Status == "failed")
		opts.At = c.deps.now()
		c.r.ApplyUser(m, false, opts)
		c.changed()
	}
	c.refreshSubagent(s.TaskID)
}

// refreshSubagent：子代理 id 的结局变了，有人看着的那个重新算在不在跑、接着读记录。
func (c *Conversation) refreshSubagent(id string) {
	for _, l := range c.subagents.logs {
		if len(l.watchers) > 0 && c.subagents.agentID(l) == id {
			c.publishSubagent(l)
			c.followSubagent(l)
		}
	}
}

// subagentsProcessEnded：进程没了，有人看着的子代理都不再算在跑。
func (c *Conversation) subagentsProcessEnded() {
	c.subagents.active = recent{}
	for _, l := range c.subagents.logs {
		if len(l.watchers) > 0 {
			c.publishSubagent(l)
		}
	}
}

// agentCall 是发起子代理的 Agent 调用的参数里查看页用得着的几项。
type agentCall struct {
	Description string `json:"description"`
	AgentType   string `json:"subagent_type"`
	Prompt      string `json:"prompt"`
	Model       string `json:"model"`  // 指定的模型（可能是 sonnet 这样的别名），没指定时空着
	Effort      string `json:"effort"` // 指定的思考强度
	// agy invoke_subagent 首字母大写参数兼容
	AgyRole   string `json:"Role"`
	AgyType   string `json:"TypeName"`
	AgyPrompt string `json:"Prompt"`
	AgyModel  string `json:"Model"`
}

func (a *agentCall) normalize() {
	a.Description = cmp.Or(a.Description, a.AgyRole)
	a.AgentType = cmp.Or(a.AgentType, a.AgyType)
	a.Prompt = cmp.Or(a.Prompt, a.AgyPrompt)
	if a.Model == "" && a.AgyModel != "" && a.AgyModel != "inherit" {
		a.Model = a.AgyModel
	}
}

// fillSubagentStatus 填上 status 的 meta：记录旁的 meta 读到了就用它，其中空着的说明、类型、模型、思考强度用发起它的
// Agent 调用的参数（或 swarm 名册）补上；还没读到时先整份用调用参数或名册填，查看页一打开就有概要。
// 记录里有了回答时，模型和思考强度换成回答实际用的。
func (c *Conversation) fillSubagentStatus(l *subagentLog, status *subagentStatus) {
	if l.swarmMember {
		c.fillSwarmSubagentStatus(l, status)
		return
	}
	call := c.agentCallOf(l)
	if l.t.meta != nil {
		meta := *l.t.meta
		if call != nil {
			meta.Description = cmp.Or(meta.Description, call.Description)
			meta.AgentType = cmp.Or(meta.AgentType, call.AgentType)
			meta.Model = cmp.Or(meta.Model, call.Model)
			meta.Effort = cmp.Or(meta.Effort, call.Effort)
		}
		if l.t.model != "" {
			meta.Model, meta.Effort = l.t.model, cmp.Or(l.t.effort, meta.Effort)
		}
		status.Meta = &meta
		return
	}
	if call == nil {
		return
	}
	status.Meta = &subagentMeta{AgentType: call.AgentType, Description: call.Description, Model: call.Model,
		Effort: call.Effort}
	if status.Prompt == "" {
		status.Prompt = call.Prompt
	}
}

// fillSwarmSubagentStatus 同 fillSubagentStatus，给 swarm 成员页：说明、类型以名册为准，指令用消息板上交给它的那一帖
// （没有交办帖的成员，比如协调者，仍用记录里的第一条输入）。
func (c *Conversation) fillSwarmSubagentStatus(l *subagentLog, status *subagentStatus) {
	status.Prompt = cmp.Or(l.swarm.prompt, status.Prompt)
	sm := l.swarm.meta
	if l.t.meta == nil && sm == nil {
		return
	}
	var meta subagentMeta
	if l.t.meta != nil {
		meta = *l.t.meta
		if sm != nil {
			meta.AgentID = cmp.Or(meta.AgentID, sm.AgentID)
			meta.Description = cmp.Or(sm.Description, meta.Description)
			meta.AgentType = cmp.Or(sm.AgentType, meta.AgentType)
			meta.Model = cmp.Or(meta.Model, sm.Model)
			if sm.Stopped && !meta.Finished {
				meta.Stopped = true
			}
		}
	} else {
		meta = *sm
	}
	if l.t.model != "" {
		meta.Model, meta.Effort = l.t.model, cmp.Or(l.t.effort, meta.Effort)
	}
	status.Meta = &meta
}

// agentCallOf 是列表里发起子代理 l 的那次调用的参数（参数收齐以后就不变，找到一次就记下）；
// 主对话找不到时继续在已打开的子代理记录里查（覆盖 /boost 这类多层嵌套子代理）；都不在时为 nil。
func (c *Conversation) agentCallOf(l *subagentLog) *agentCall {
	if l.call != nil {
		return l.call
	}
	if call := findAgentCallInItems(c.r.Items, l.toolUseID); call != nil {
		l.call = call
		return call
	}
	for _, other := range c.subagents.logs {
		if other == l {
			continue
		}
		if raw := other.t.findToolInput(l.toolUseID); len(raw) > 0 {
			if call := decodeAgentCall(raw); call != nil {
				l.call = call
				return call
			}
		}
	}
	return nil
}

func findAgentCallInItems(items []*transcript.Item, toolUseID string) *agentCall {
	for _, it := range slices.Backward(items) {
		for _, s := range it.Steps {
			if s.ID != toolUseID || s.Kind != transcript.StepTool || s.Input == nil {
				continue
			}
			return decodeAgentCall(s.Input)
		}
	}
	return nil
}

func decodeAgentCall(raw json.RawMessage) *agentCall {
	var call agentCall
	if json.Unmarshal(raw, &call) != nil {
		return nil
	}
	call.normalize()
	return &call
}

// skillOutcome 是技能那一步 toolUseID 起的子代理的结局：completed、failed，还没有结果、中断了时为空。在子代理里跑的技能（模型调的
// Skill，和核心给直接输入的命令补的那一步）占着那一步直到子代理答完才有结果，Claude Code 又不往这种子代理的 meta.json
// 写 finished：载入历史后没有输出流的 task_notification，结局只看得出那一步的结果。
func skillOutcome(items []*transcript.Item, toolUseID string) string {
	for _, it := range slices.Backward(items) {
		for _, s := range it.Steps {
			if s.ID != toolUseID || s.Kind != transcript.StepTool {
				continue
			}
			if t, _ := harnessdef.ToolNamed(s.Name); t.Kind != harnessdef.ToolSkill {
				return ""
			}
			switch s.Status {
			case transcript.ToolSuccess:
				return sessionproto.SubagentCompleted
			case transcript.ToolFailed:
				// 带 ResultCode 的是核心自己写的「已中断」，没等到它的结局
				if s.ResultCode == "" {
					return sessionproto.SubagentFailed
				}
			}
			return ""
		}
	}
	return ""
}
