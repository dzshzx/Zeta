package conv

import (
	"encoding/json"
	"slices"
	"strings"

	"github.com/dzshzx/Zeta/helper/bridgeproto"
	"github.com/dzshzx/Zeta/helper/codexitem"
	"github.com/dzshzx/Zeta/helper/locales"
	"github.com/dzshzx/Zeta/helper/prompt"
	"github.com/dzshzx/Zeta/helper/sessionproto"
	"github.com/dzshzx/Zeta/helper/transcript"
)

// 同步审批和异步提问各自按到达顺序排在 c.prompts 里，客户端一次展示第一个。
// 主对话和后台子代理可能同时各有一个在等。

func (c *Conversation) enqueuePrompt(p *prompt.Prompt) {
	for i, q := range c.prompts {
		if q.RequestID == p.RequestID {
			// Codex 在另一端答了部分题时用原请求号推送剩余问题。
			if p.AsyncQuestion && q.AsyncQuestion && len(p.Questions) < len(q.Questions) {
				c.prompts[i] = p
				c.changedUrgent()
				c.syncDelegatedPrompts()
			}
			return
		}
	}
	c.observeDelegatedPromptProgress(p)
	if p.AgentID != "" && p.AgentLabel == "" {
		p.AgentLabel, p.AgentLabelCode = c.subagentLabel(p.AgentID)
	}
	if p.IsPlan && p.RenderedPlan == "" && len(p.Input) > 0 {
		var in struct {
			Plan string `json:"plan"`
		}
		if json.Unmarshal(p.Input, &in) == nil && in.Plan != "" {
			if rewritten := sessionproto.RewriteFileLinks(in.Plan, c.cwd, c.deps.Store.Home); rewritten != in.Plan {
				p.RenderedPlan = rewritten
			}
		}
	}
	// 同步请求会阻塞工具，始终排在可以稍后回答的问题之前。
	at := len(c.prompts)
	if !p.AsyncQuestion {
		for at > 0 && c.prompts[at-1].AsyncQuestion {
			at--
		}
	}
	c.prompts = slices.Insert(c.prompts, at, p)
	c.clearNextSuggestion()
	c.changedUrgent()
	c.syncDelegatedPrompts()
}

// subagentLabel 是后台子代理 agentID 在确认框上的叫法：发起它的 Agent 调用写的说明（code 为空），找不到时是「后台子代理」
// （源语言，code 是它的种类码）。
// can_use_tool 的 agent_id 和 task_started 的 task_id、Agent 结果里的 agentId 是同一个值（子代理自己的 id），
// 经 subagents.ids（Agent 调用 → 子代理 id）找回 Agent 调用，再在列表里找那一步的参数。
func (c *Conversation) subagentLabel(agentID string) (label, code string) {
	if use := c.subagents.ids.keyOf(agentID); use != "" {
		for _, it := range slices.Backward(c.r.Items) {
			for _, s := range it.Steps {
				if s.Kind != transcript.StepTool || s.ID != use {
					continue
				}
				var input struct {
					Description string `json:"description"`
					Role        string `json:"Role"`
				}
				if json.Unmarshal(s.Input, &input) == nil {
					if label := strings.TrimSpace(input.Description); label != "" {
						return label, ""
					}
					if role := strings.TrimSpace(input.Role); role != "" {
						return role, ""
					}
				}
			}
		}
	}
	if label := c.tasks.WorkflowAgentLabel(agentID); label != "" {
		return label, ""
	}
	fallback := locales.M("promptBackgroundSubagent")
	return fallback.String(), fallback.Key
}

// leanPrompts 生成仅用于 options.lean_steps 推送的精简请求副本（不修改 c.prompts）：
// 直连手机工具保留紧凑 Input 供客户端拼标题，其余工具确认将 Input 置空，由客户端按需经 conv.tool_detail 取。
func leanPrompts(src []*prompt.Prompt) []*prompt.Prompt {
	if len(src) == 0 {
		return src
	}
	out := make([]*prompt.Prompt, len(src))
	for i, p := range src {
		out[i] = p
		if p == nil || p.Kind != prompt.KindPermission {
			continue
		}
		look := p.Look
		if input, changed := transcript.LeanToolPayload(&look, p.Input); changed {
			cp := *p
			cp.Look, cp.Input = look, input
			out[i] = &cp
		}
	}
	return out
}

// CancelReasonNewMessage 是 control_cancel_request 的 reason：Antigravity 的协调者自己醒来输出时用户发了新消息，桥撤回当时挂着的确认。
const CancelReasonNewMessage = "new_message"

func (c *Conversation) dropPrompt(requestID string) bool {
	n := len(c.prompts)
	c.prompts = slices.DeleteFunc(c.prompts, func(p *prompt.Prompt) bool { return p.RequestID == requestID })
	if len(c.prompts) == n {
		return false
	}
	c.afterPromptsDropped()
	return true
}

func (c *Conversation) afterPromptsDropped() {
	c.changedUrgent()
	c.syncDelegatedPrompts()
	if len(c.prompts) == 0 {
		c.scheduleDrainQueuedPeers()
	}
}

func (c *Conversation) syncDelegatedPrompts() {
	if c.delegatedTaskID == "" || c.mgr == nil {
		return
	}
	round, gen := c.currentDelegatedRound()
	c.mgr.syncChildPromptsToParent(c, c.delegatedTaskID, round, gen, c.delegatedParentSession, slices.Clone(c.prompts))
}

func matchPromptToolID(agentID, toolUseID, resultID string) bool {
	if toolUseID == "" || resultID == "" {
		return false
	}
	if toolUseID == resultID {
		return true
	}
	if agentID == "" {
		return false
	}
	prefix := agentID + ":"
	return strings.TrimPrefix(toolUseID, prefix) == strings.TrimPrefix(resultID, prefix)
}

// dropAnsweredPrompts：别的客户端（或别的版本的核心）答了的确认。CLI 不通知没答的这边，这边看到那次工具调用有了结果
// （同意后跑完、拒绝后的说明）就把确认收起。子代理发起的确认，结果在子代理那一行里，所以按所属作用域隔离收起。
func (c *Conversation) dropAnsweredPrompts(parentAgentID string, toolResultIDs []string) {
	if len(toolResultIDs) == 0 {
		return
	}
	n := len(c.prompts)
	c.prompts = slices.DeleteFunc(c.prompts, func(p *prompt.Prompt) bool {
		return p.Kind == prompt.KindPermission && p.AgentID == parentAgentID && slices.ContainsFunc(toolResultIDs, func(id string) bool {
			return matchPromptToolID(parentAgentID, p.ToolUseID, id)
		})
	})
	if len(c.prompts) != n {
		c.afterPromptsDropped()
	}
}

// dropMainPrompts：一轮结束（result）时收起主对话未答的待确认请求，保留后台子代理（AgentID 非空）与跨对话入站扣留（KindPeerHold）的确认。
func (c *Conversation) dropMainPrompts() {
	n := len(c.prompts)
	c.prompts = slices.DeleteFunc(c.prompts, func(p *prompt.Prompt) bool {
		return p.AgentID == "" && p.Kind != prompt.KindPeerHold
	})
	if len(c.prompts) != n {
		c.afterPromptsDropped()
	}
}

var errNoPrompt = locales.Err("errNoPrompt")

func (c *Conversation) findPrompt(requestID string, kind prompt.Kind) *prompt.Prompt {
	i := slices.IndexFunc(c.prompts, func(p *prompt.Prompt) bool { return p.RequestID == requestID && p.Kind == kind })
	if i < 0 {
		return nil
	}
	return c.prompts[i]
}

func (c *Conversation) answer(requestID string, reply prompt.Reply) error {
	if p := c.findPrompt(requestID, prompt.KindPeerHold); p != nil {
		return c.answerPeerHold(p, reply)
	}
	p := c.findPrompt(requestID, prompt.KindPermission)
	if p == nil {
		return errNoPrompt
	}
	if p.AsyncQuestion {
		return c.answerAsync(p, reply)
	}
	resp, err := p.RespondBus(reply)
	if err != nil {
		return err
	}
	// 不写理由的拒绝（含动态多选项 reject_once/reject_always）和终端里按 Esc 一样叫停这一轮：结局算已停止，不算出错
	if p.StopsTurn(reply) && p.AgentID == "" {
		c.interruptRequested = true
	}
	c.respondBus(requestID, resp)
	return nil
}

func (c *Conversation) answerAsync(p *prompt.Prompt, r prompt.Reply) error {
	if r.Kind == prompt.ReplyDeny {
		c.respondBus(p.RequestID, bridgeproto.PermissionResponseBody{
			RequestID: p.RequestID,
			Outcome:   "cancelled",
			Behavior:  "deny",
		})
		return nil
	}
	if r.Kind != prompt.ReplyAnswer || !c.busy || c.proc == nil || c.interruptRequested {
		return errNoPrompt
	}
	var answers []codexitem.QuestionReply
	for _, q := range p.Questions {
		if answer := strings.TrimSpace(r.Answers[q.AnswerKey]); q.AnswerKey != "" && answer != "" {
			answers = append(answers, codexitem.QuestionReply{ID: q.AnswerKey, Question: q.Question, Answer: answer})
		}
	}
	if len(answers) == 0 {
		return errNoPrompt
	}
	m := c.stageOutgoing(&outgoing{
		uuid: newUUID(), text: codexitem.DisplayReplies(answers),
		asyncAnswer: true, phase: handed, waitMode: sessionproto.BusySendAfterStep,
	})
	// 保持已投递的消息在前，等本轮结束才发的消息仍由下一轮接走。
	if i := slices.IndexFunc(c.queued, func(q *outgoing) bool { return q.phase == held }); i >= 0 && i < len(c.queued)-1 {
		copy(c.queued[i+1:], c.queued[i:len(c.queued)-1])
		c.queued[i] = m
	}
	rawAns, _ := json.Marshal(codexitem.AsyncAnswer{UUID: m.uuid, Replies: answers})
	c.respondBus(p.RequestID, bridgeproto.PermissionResponseBody{
		RequestID:    p.RequestID,
		Outcome:      "selected",
		Behavior:     "allow",
		UpdatedInput: rawAns,
	})
	return nil
}

// elicit 回应一次结构化表单或 URL 征询（能力 6）。
func (c *Conversation) elicit(client int, requestID string, action prompt.ElicitAction, values map[string][]string) (map[string]string, error) {
	p := c.findPrompt(requestID, prompt.KindElicitation)
	if p == nil {
		return nil, errNoPrompt
	}
	resp, problems, err := p.ElicitBus(action, values, c.deps.Coord.langOf(client))
	if err != nil || len(problems) > 0 {
		return problems, err
	}
	c.respondBus(requestID, resp)
	return nil, nil
}

// respondBus 将权限/征询应答以 bridgeproto v2 帧交回桥接进程，并收起这个请求。
func (c *Conversation) respondBus(requestID string, body bridgeproto.Body) {
	c.dropPrompt(requestID)
	if c.proc != nil {
		_ = c.proc.link.Send(encodeBusIn(c.harness, body))
	}
}

// dismissPrompts：停止时把在等的工具确认按 Esc 拒绝、MCP 表单取消；跨对话入站扣留（KindPeerHold）不受本轮打断影响，继续保留待用户决定。
func (c *Conversation) dismissPrompts() {
	for _, p := range slices.Clone(c.prompts) {
		// 有独立子线程控制的进程里，主轮被打断也不能替用户答掉子线程的请求。
		if p.AgentID != "" && c.proc != nil && c.proc.subagentControl {
			continue
		}
		switch p.Kind {
		case prompt.KindPermission:
			_ = c.answer(p.RequestID, prompt.Reply{Kind: prompt.ReplyDeny})
		case prompt.KindElicitation:
			_, _ = c.elicit(0, p.RequestID, prompt.ElicitCancel, nil)
		case prompt.KindPeerHold:
			// 跨对话入站扣留独立于当前回合，不随打断/插话自动拒绝
		}
	}
}
