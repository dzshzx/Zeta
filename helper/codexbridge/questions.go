package codexbridge

import (
	"encoding/json"
	"slices"

	"github.com/dzshzx/Zeta/helper/bridgekit"
	"github.com/dzshzx/Zeta/helper/codexitem"
)

func (b *bridge) showAsyncQuestions(raw json.RawMessage, it codexitem.Item) bool {
	var env struct {
		TurnID string `json:"turnId"`
	}
	t := b.activeTurn
	if json.Unmarshal(raw, &env) != nil || !t.matches(env.TurnID) || t.interrupted || t.asyncItems[it.ID] {
		return false
	}
	if t.asyncItems == nil {
		t.asyncItems = make(map[string]bool)
	}
	t.asyncItems[it.ID] = true
	b.registerAsyncQuestions(b.ids.Next("codex-question-"), it.ID, it.Questions)
	return true
}

func (b *bridge) registerAsyncQuestions(reqID, id string, qs []codexitem.AsyncQuestion) {
	b.prompts.Register(reqID, map[string]any{
		"subtype": "can_use_tool", "tool_name": "AskUserQuestion", "tool_use_id": id,
		"async_question": true, "no_clarify": true, "input": map[string]any{"questions": qs},
	}, pendingPrompt{kind: "async", async: qs, itemID: id}, b.EmitRaw)
}

// 另一端可能只答了一题。留下同组未答的题，保留原始编号。轮次结束时全部撤回。
func (b *bridge) clearAsyncQuestions(replies []codexitem.QuestionReply) bool {
	answered := func(q codexitem.AsyncQuestion) bool {
		return replies == nil || slices.ContainsFunc(replies, func(r codexitem.QuestionReply) bool { return r.ID == q.Key })
	}
	changed := false
	for _, reg := range b.prompts.Pending() {
		p := reg.Data
		if p.kind != "async" || !slices.ContainsFunc(p.async, answered) {
			continue
		}
		changed = true
		if rest := slices.DeleteFunc(slices.Clone(p.async), answered); len(rest) > 0 {
			b.registerAsyncQuestions(reg.ReqID, p.itemID, rest)
		} else {
			b.prompts.Take(reg.ReqID)
			b.EmitPromptCancel(reg.ReqID, "")
		}
	}
	return changed
}

func (b *bridge) cancelAnswer(uuid string) {
	b.Emit(map[string]any{"type": "command_lifecycle", "command_uuid": uuid, "state": "cancelled"})
}

// 应答必须命中仍在本轮等待的题号，不能像普通插话那样回退到下一轮。
func (b *bridge) steerAnswer(questions []codexitem.AsyncQuestion, raw json.RawMessage) {
	var a codexitem.AsyncAnswer
	if json.Unmarshal(raw, &a) != nil || a.UUID == "" {
		return
	}
	if len(a.Replies) == 0 || !b.canSteerActiveTurnLocked() {
		b.cancelAnswer(a.UUID)
		return
	}
	for _, reply := range a.Replies {
		if !slices.ContainsFunc(questions, func(q codexitem.AsyncQuestion) bool { return q.Key == reply.ID }) {
			b.cancelAnswer(a.UUID)
			return
		}
	}
	text := codexitem.EncodeReplies(a.Replies)
	q := queuedPrompt{PromptMeta: bridgekit.PromptMeta{UUID: a.UUID}, text: text, blocks: []bridgekit.InboundBlock{{Kind: "text", Text: text}}, asyncAnswer: true}
	t := b.activeTurn
	t.pendingSteers = append(t.pendingSteers, &queuedSteer{q: q})
	b.pumpSteersLocked(t)
}

// 本端提交时已先撤下问题。这里还能匹配到的回答来自其他客户端，不能消费本端排队的插话。
func (b *bridge) remoteAnswer(ts *turnStream, it codexitem.Item) bool {
	if len(it.Replies) == 0 || !b.clearAsyncQuestions(it.Replies) {
		return false
	}
	ts.CloseOpenBlock()
	ts.AdvanceMsg()
	b.Emit(map[string]any{"type": "user", "subtype": "async_question_reply", "uuid": it.ID, "message": map[string]any{"role": "user", "content": it.Text}})
	return true
}
