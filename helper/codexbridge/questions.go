package codexbridge

import (
	"encoding/json"
	"slices"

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
	b.registerAsyncQuestions(it.ID, it.Questions)
	return true
}

func (b *bridge) registerAsyncQuestions(id string, qs []codexitem.AsyncQuestion) {
	b.prompts.Register(b.ids.Next("codex-question-"), map[string]any{
		"subtype": "can_use_tool", "tool_name": "AskUserQuestion", "tool_use_id": id,
		"async_question": true, "no_clarify": true, "input": map[string]any{"questions": qs},
	}, pendingPrompt{kind: "async", async: qs, itemID: id}, b.EmitRaw)
}

// 另一端可能只答了一题。留下同组未答的题，保留原始编号。轮次结束时全部撤回。
func (b *bridge) clearAsyncQuestions(replies []codexitem.QuestionReply) bool {
	answered := func(q codexitem.AsyncQuestion) bool {
		return replies == nil || slices.ContainsFunc(replies, func(r codexitem.QuestionReply) bool { return r.ID == q.Key })
	}
	removed := b.prompts.TakeWhere(func(p pendingPrompt) bool {
		return p.kind == "async" && slices.ContainsFunc(p.async, answered)
	})
	for _, reg := range removed {
		b.EmitPromptCancel(reg.ReqID, "")
		if rest := slices.DeleteFunc(reg.Data.async, answered); len(rest) > 0 {
			b.registerAsyncQuestions(reg.Data.itemID, rest)
		}
	}
	return len(removed) > 0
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
