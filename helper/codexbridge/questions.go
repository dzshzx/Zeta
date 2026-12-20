package codexbridge

import (
	"encoding/json"
	"slices"

	"github.com/dzshzx/Zeta/helper/bridgekit"
	"github.com/dzshzx/Zeta/helper/bridgeproto"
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
	inRaw, _ := json.Marshal(map[string]any{"questions": qs})
	metaRaw, _ := json.Marshal(map[string]any{"async_question": true})
	body := bridgeproto.PermissionRequestBody{
		RequestID:  reqID,
		ToolCallID: id,
		ToolName:   "AskUserQuestion",
		NoClarify:  true,
		Input:      inRaw,
		Meta:       metaRaw,
	}
	wire := b.encodeBusFrame(bridgeproto.Header{}, body)
	b.prompts.Register(reqID, wire, pendingPrompt{kind: "async", async: qs, itemID: id})
	b.emitBus(bridgeproto.Header{}, body)
}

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
			b.emitPromptCancel(reg.ReqID, "", p.agentID)
		}
	}
	return changed
}

func (b *bridge) cancelAnswer(uuid string) {
	b.emitCommandLifecycle(uuid, bridgeproto.LifecycleCancelled)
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
	q := queuedPrompt{PromptMeta: bridgekit.PromptMeta{UUID: a.UUID}, text: text, blocks: []bridgeproto.ContentBlock{{Type: "text", Text: text}}, asyncAnswer: true}
	t := b.activeTurn
	t.pendingSteers = append(t.pendingSteers, &queuedSteer{q: q})
	b.pumpSteersLocked(t)
}

func (b *bridge) remoteAnswer(ts *turnStream, it codexitem.Item) bool {
	if len(it.Replies) == 0 || !b.clearAsyncQuestions(it.Replies) {
		return false
	}
	ts.CloseOpenBlock()
	ts.AdvanceMsg()
	b.emitBus(bridgeproto.Header{CommandUUID: it.ID}, bridgeproto.UserReplayBody{
		Content:  it.Text,
		IsReplay: true,
	})
	if t := b.activeTurn; t != nil {
		b.emitTurnBound(it.ID, t.turnID)
	}
	return true
}
