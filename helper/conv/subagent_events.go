package conv

import (
	"cmp"
	"encoding/json"
	"slices"

	"github.com/dzshzx/Zeta/helper/bridgeproto"
	"github.com/dzshzx/Zeta/helper/harnessdef"
	"github.com/dzshzx/Zeta/helper/sessionproto"
	"github.com/dzshzx/Zeta/helper/transcript"
)

// subagentSystem 是输出流里子代理开始（task_started）、结局（task_completed）用到的几项。
type subagentSystem struct {
	TaskType    string `json:"task_type"`
	ToolUseID   string `json:"tool_use_id"`
	TaskID      string `json:"task_id"`
	Status      string `json:"status"`
	Description string `json:"description"`
	Summary     string `json:"summary"`
}

func (s *subagentObserver) observeBus(f bridgeproto.Frame, body bridgeproto.Body) {
	switch b := body.(type) {
	case bridgeproto.TaskStartedBody:
		if b.TaskID != "" {
			s.observeTask("task_started", subagentSystem{
				TaskType:    string(b.TaskType),
				ToolUseID:   b.ToolUseID,
				TaskID:      b.TaskID,
				Description: b.Description,
			})
		}
	case bridgeproto.TaskCompletedBody:
		if b.TaskID != "" {
			status := b.Status
			if status == "killed" {
				status = "stopped"
			}
			s.observeTask("task_notification", subagentSystem{
				TaskID:  b.TaskID,
				Status:  status,
				Summary: b.Summary,
			})
		}
	case bridgeproto.ToolUpdateBody:
		if b.SubagentID != "" && b.ToolCallID != "" {
			s.bindCallToAgent(b.ToolCallID, b.SubagentID)
		}
		if f.ParentAgentID != "" {
			s.observeBusSubagentToolUpdate(f.ParentAgentID, b.ToolCallID, b.Name, b.RawInput)
		}
	case bridgeproto.ToolResultBody:
		if b.SubagentID != "" && b.ToolCallID != "" {
			s.bindCallToAgent(b.ToolCallID, b.SubagentID)
		}
		if f.ParentAgentID != "" {
			l := s.resolveLog(cmp.Or(s.parents.get(f.ParentAgentID), f.ParentAgentID))
			if l != nil && len(l.watchers) > 0 {
				var content transcript.Content
				if len(b.Content) > 0 {
					for _, cb := range b.Content {
						switch cb.Type {
						case "text":
							if cb.Text != "" {
								content.Blocks = append(content.Blocks, transcript.Block{Type: "text", Text: cb.Text})
							}
						case "image":
							blk := transcript.Block{Type: "image", Ref: cb.Ref}
							blk.Source.Data = cb.Data
							content.Blocks = append(content.Blocks, blk)
						}
					}
				}
				if len(content.Blocks) == 0 {
					content.Text = b.Text
				}
				msg := transcript.Message{
					Content: transcript.Content{Blocks: []transcript.Block{{
						Type:      "tool_result",
						ToolUseID: b.ToolCallID,
						IsError:   b.IsError || b.Status == bridgeproto.ToolFailed,
						Content:   content,
					}}},
				}
				if l.t.observeLive(SubagentEvent{Type: "user", Timestamp: s.now(), watchStart: l.watchStart, Message: msg}) {
					s.publish(l)
					s.follow(l)
				}
			}
		}
	case bridgeproto.ToolCallBody:
		if f.ParentAgentID != "" {
			s.observeBusSubagentTool(f.ParentAgentID, b.ToolCallID, b.Name, b.RawInput)
		}
	case bridgeproto.AssistantMessageBody:
		if f.ParentAgentID != "" {
			l := s.resolveLog(cmp.Or(s.parents.get(f.ParentAgentID), f.ParentAgentID))
			if l != nil && len(l.watchers) > 0 {
				blocks := make([]transcript.Block, 0, len(b.Blocks))
				for _, cb := range b.Blocks {
					blocks = append(blocks, transcript.Block{
						Type:     cb.Type,
						Text:     cb.Text,
						Thinking: cb.Thinking,
						Fold:     cb.Fold,
						ID:       cb.ToolID,
						Name:     cb.ToolName,
						Input:    cb.Input,
					})
				}
				msg := transcript.Message{ID: b.MessageID, Model: b.Model, Content: transcript.Content{Blocks: blocks}}
				if l.t.observeLive(SubagentEvent{Type: "assistant", Timestamp: s.now(), watchStart: l.watchStart, Message: msg}) {
					s.publish(l)
					s.follow(l)
				}
			}
		}
	}
}

func (s *subagentObserver) observeBusSubagentToolUpdate(parentID, callID, name string, input json.RawMessage) {
	if callID == "" {
		return
	}
	l := s.resolveLog(cmp.Or(s.parents.get(parentID), parentID))
	if l == nil || len(l.watchers) == 0 {
		return
	}
	if found, changed := l.t.updateLiveToolUse(callID, name, input); found {
		if changed {
			s.publish(l)
			s.follow(l)
		}
		return
	}
	s.observeBusSubagentTool(parentID, callID, name, input)
}

func (s *subagentObserver) observeBusSubagentTool(parentID, callID, name string, input json.RawMessage) {
	if callID == "" {
		return
	}
	l := s.resolveLog(cmp.Or(s.parents.get(parentID), parentID))
	if l == nil || len(l.watchers) == 0 {
		return
	}
	msg := transcript.Message{
		Content: transcript.Content{Blocks: []transcript.Block{{
			Type:  "tool_use",
			ID:    callID,
			Name:  cmp.Or(name, "tool"),
			Input: input,
		}}},
	}
	if l.t.observeLive(SubagentEvent{Type: "assistant", Timestamp: s.now(), watchStart: l.watchStart, Message: msg}) {
		s.publish(l)
		s.follow(l)
	}
}

func (s *subagentObserver) now() int64 {
	if s.host.now != nil {
		return s.host.now()
	}
	return 0
}

// observeTask：子代理开始时记下 Agent 调用对应的子代理 id；报了结局时记下，有人看着的那个跟着更新。
func (s *subagentObserver) observeTask(subtype string, sys subagentSystem) {
	if subtype == "task_started" {
		if sys.TaskType != "local_agent" {
			return
		}
		toolUse := sys.ToolUseID
		if toolUse == "" {
			// 用户直接输入的、在子代理里跑的斜杠命令：没有调用，补一个（见 transcript.ForkedCommandCall）
			name, ok := transcript.ForkedCommandName(sys.Description)
			if !ok {
				return
			}
			toolUse = transcript.ForkedCommandID(sys.TaskID)
			if s.host.onForkedCommand != nil {
				s.host.onForkedCommand(sys.TaskID, name, s.now())
			}
			// 键只有命令名：这种命令在前台跑、占着这一轮，同名的下一次要等它结束，不会同时有两个
			s.parents.put(transcript.ForkedCommandParent(name), toolUse)
		}
		s.bindCallToAgent(toolUse, sys.TaskID)
		// 做完的子代理被 SendMessage 续派时，Claude Code 对同一个任务再发一次 task_started：
		// 清掉上次结局、失败摘要并记入实时运行集（压过磁盘上还没刷新的旧 meta.Finished/Stopped），唤醒查看页接着拉记录
		s.clearEnded(sys.TaskID)
		s.active.put(sys.TaskID, "1")
		s.refreshByAgentID(sys.TaskID)
		// 发起它的不一定是 Agent 一类的工具（在子代理里跑的技能也报这个）：那一步现在才知道能点进去看
		if s.host.onMarkSubagent != nil {
			s.host.onMarkSubagent(toolUse, sys.TaskID)
		}
		return
	}
	if sys.Status != "completed" && sys.Status != "failed" && sys.Status != "stopped" {
		return
	}
	s.active.drop(sys.TaskID)
	s.recordEnded(sys.TaskID, sys.Status, sys.Summary)
	if sys.Status != "stopped" && transcript.IsForkedCommand(s.ids.keyOf(sys.TaskID)) {
		// 补出来的调用没有别的结果会来：结局到了就收尾，结果照在子代理里跑的技能那样带上子代理 id。
		// 用户停下的不补，这一轮结束时和别的调用一样标成已中断
		if s.host.onForkedFinished != nil {
			s.host.onForkedFinished(sys.TaskID, sys.Status == "failed", s.now())
		}
	}
	s.refreshByAgentID(sys.TaskID)
}

func (s *subagentObserver) bindCallToAgent(callID, agentID string) {
	if callID == "" || agentID == "" {
		return
	}
	s.ids.put(callID, agentID)
	if l := s.logs[callID]; l != nil {
		if l.callID == "" {
			l.callID = callID
		}
		if merged := s.promoteToCanonical(l, agentID); merged != l && len(merged.watchers) > 0 {
			s.publish(merged)
			s.follow(merged)
		}
	}
}

func (s *subagentObserver) refreshByAgentID(id string) {
	for _, l := range s.logs {
		if len(l.watchers) > 0 && s.agentID(l) == id {
			s.publish(l)
			s.follow(l)
		}
	}
}

func (s *subagentObserver) processEnded() {
	s.active = recent{}
	for _, l := range s.logs {
		if len(l.watchers) > 0 {
			s.publish(l)
		}
	}
}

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

// fillStatus 填上 status 的 meta：记录旁的 meta 读到了就用它，其中空着的说明、类型、模型、思考强度用发起它的
// Agent 调用的参数（或 swarm 名册）补上；还没读到时先整份用调用参数或名册填，查看页一打开就有概要。
// 记录里有了回答时，模型和思考强度换成回答实际用的。
func (s *subagentObserver) fillStatus(l *subagentLog, status *subagentStatus) {
	if l.swarmMember {
		fillSwarmSubagentStatus(l, status)
		return
	}
	call := s.agentCallOf(l)
	tn := l.treeNode
	var delegated delegatedSubagentTarget
	var hasDelegated bool
	if isDelegatedLog(l) && s.host.lookupDelegated != nil {
		delegated, hasDelegated = s.host.lookupDelegated(cmp.Or(l.callID, l.key))
	}
	if l.t.meta == nil && call == nil && tn == nil && !hasDelegated {
		return
	}
	var meta SubagentMeta
	if l.t.meta != nil {
		meta = *l.t.meta
	}
	if call != nil {
		meta.Description = cmp.Or(meta.Description, call.Description)
		meta.AgentType = cmp.Or(meta.AgentType, call.AgentType)
		meta.Model = cmp.Or(meta.Model, call.Model)
		meta.Effort = cmp.Or(meta.Effort, call.Effort)
		if l.t.meta == nil && status.Prompt == "" {
			status.Prompt = call.Prompt
		}
	}
	if hasDelegated {
		if status.Prompt == "" {
			status.Prompt = delegated.prompt
		}
		meta.AgentID = cmp.Or(meta.AgentID, delegated.meta.AgentID)
		meta.Description = cmp.Or(meta.Description, delegated.meta.Description)
		meta.AgentType = cmp.Or(meta.AgentType, delegated.meta.AgentType)
		meta.Model = cmp.Or(meta.Model, delegated.meta.Model)
	}
	if tn != nil {
		meta.AgentID = cmp.Or(meta.AgentID, tn.ID)
		if tn.Delegated {
			meta.Description = cmp.Or(meta.Description, tn.Label, tn.Role)
		} else {
			meta.Description = cmp.Or(meta.Description, tn.Role, tn.Label)
		}
		meta.AgentType = cmp.Or(meta.AgentType, tn.TypeName)
		meta.Model = cmp.Or(meta.Model, tn.Model)
		meta.Effort = cmp.Or(meta.Effort, tn.Effort)
	}
	if l.t.meta != nil && l.t.model != "" {
		meta.Model, meta.Effort = l.t.model, cmp.Or(l.t.effort, meta.Effort)
	}
	status.Meta = &meta
}

func fillSwarmSubagentStatus(l *subagentLog, status *subagentStatus) {
	status.Prompt = cmp.Or(l.swarm.prompt, status.Prompt)
	sm := l.swarm.meta
	if l.t.meta == nil && sm == nil {
		return
	}
	var meta SubagentMeta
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
func (s *subagentObserver) agentCallOf(l *subagentLog) *agentCall {
	if l.call != nil {
		return l.call
	}
	callID := cmp.Or(l.callID, l.key)
	if s.host.mainItems != nil {
		if call := findAgentCallInItems(s.host.mainItems(), callID); call != nil {
			l.call = call
			return call
		}
	}
	for _, other := range s.logs {
		if other == l {
			continue
		}
		if raw := other.t.findToolInput(callID); len(raw) > 0 {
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
				// 带 ResultCode 的是核心自己写的「已中断」「已跳过」：没等到它的结局，或根本没执行
				if s.ResultCode == "" {
					return sessionproto.SubagentFailed
				}
			}
			return ""
		}
	}
	return ""
}
