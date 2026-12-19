package codexbridge

import (
	"encoding/json"
	"slices"
	"testing"

	"github.com/dzshzx/Zeta/helper/bridgekit"
	"github.com/dzshzx/Zeta/helper/codexitem"
	"github.com/dzshzx/Zeta/helper/prompt"
)

func TestAsyncQuestionReplyIsOnlyText(t *testing.T) {
	b := bridge{skillByName: map[string]codexSkill{"reviewer": {Name: "reviewer", Path: "/skills/reviewer/SKILL.md"}}}
	reply := codexitem.EncodeReplies([]codexitem.QuestionReply{{ID: "q1", Question: "选择 $reviewer 吗？", Answer: "先不用"}})
	inputs, err := b.buildUserInputs([]bridgekit.InboundBlock{{Kind: "text", Text: reply}}, nil)
	if err != nil || len(inputs) != 1 || inputs[0]["text"] != reply {
		t.Fatalf("回答触发了技能：%v %v", inputs, err)
	}
}

func TestStaleAndRejectedAnswersNeverStartATurn(t *testing.T) {
	h := newTestHarness(t, RunOptions{})
	raw, _ := json.Marshal(codexitem.AsyncAnswer{UUID: "late", Replies: []codexitem.QuestionReply{{ID: "q", Answer: "甲"}}})
	h.b.RunOnLoop(func() {
		h.b.handlePromptResponse("gone", raw)
		st := &queuedSteer{q: queuedPrompt{PromptMeta: bridgekit.PromptMeta{UUID: "rejected"}, asyncAnswer: true}}
		turn := &turnState{pendingSteers: []*queuedSteer{st}}
		h.b.fallbackSteersFromLocked(turn, st)
		if h.b.queue.Len() != 0 {
			t.Error("拒绝的回答不应排到下一轮")
		}
	})
	for _, id := range []string{"late", "rejected"} {
		h.waitEvent(func(m map[string]any) bool { return m["command_uuid"] == id && m["state"] == "cancelled" })
	}
}

func TestAsyncQuestionsSyncAndReplay(t *testing.T) {
	h := newTestHarness(t, RunOptions{})
	type obj = map[string]any
	h.srv.on("turn/start", func(id, params json.RawMessage) {
		h.srv.reply(id, obj{"turn": obj{"id": "t", "status": "inProgress"}})
		h.srv.notify("turn/started", obj{"threadId": "thr-1", "turn": obj{"id": "t"}})
		h.srv.notify("item/started", obj{"turnId": "t", "item": obj{"type": "userMessage", "id": "start"}})
		question := obj{"type": "agentMessage", "id": "call", "delivery": "async", "text": "选哪个？", "questions": []obj{{"title": "选哪个？", "options": []string{"甲", "乙"}}, {"title": "选哪个？"}}}
		for _, tid := range []string{"old", "t", "t"} {
			h.srv.notify("item/completed", obj{"threadId": "thr-1", "turnId": tid, "item": question})
		}
	})
	h.sendInbound(obj{"type": "user", "uuid": "u", "message": obj{"content": []obj{{"type": "text", "text": "开始"}}}})
	wait := func(count int) *prompt.Prompt {
		m := h.waitEvent(func(m obj) bool {
			if m["type"] != "control_request" {
				return false
			}
			line, _ := json.Marshal(m)
			p := prompt.Parse(line)
			return p != nil && len(p.Questions) == count
		})
		line, _ := json.Marshal(m)
		p := prompt.Parse(line)
		if p == nil || !p.NoClarify || !p.AsyncQuestion || !p.AsksInput {
			t.Fatal(m)
		}
		return p
	}
	p := wait(2)
	if len(p.Questions) != 2 || len(p.Questions[0].Options) != 2 || p.Questions[0].AnswerKey != `["request_user_input_async","call",0]` {
		t.Fatal(p)
	}
	reply := codexitem.EncodeReplies([]codexitem.QuestionReply{{ID: p.Questions[0].AnswerKey, Question: "选哪个？", Answer: "甲"}})
	for _, method := range []string{"item/started", "item/completed"} {
		h.srv.notify(method, obj{"threadId": "thr-1", "turnId": "t", "item": obj{"type": "userMessage", "id": "reply", "content": []obj{{"type": "text", "text": reply}}}})
	}
	rest := wait(1)
	if rest.RequestID != p.RequestID || len(rest.Questions) != 1 || rest.Questions[0].AnswerKey != `["request_user_input_async","call",1]` {
		t.Fatal(rest)
	}
	answer := codexitem.AsyncAnswer{UUID: "local", Replies: []codexitem.QuestionReply{{ID: rest.Questions[0].AnswerKey, Question: "选哪个？", Answer: "乙"}}}
	h.srv.on("turn/steer", func(id, params json.RawMessage) {
		var got struct {
			ExpectedTurnID string `json:"expectedTurnId"`
			Input          []struct {
				Text string `json:"text"`
			} `json:"input"`
		}
		if json.Unmarshal(params, &got) != nil || got.ExpectedTurnID != "t" || len(got.Input) != 1 || got.Input[0].Text != codexitem.EncodeReplies(answer.Replies) {
			t.Error("插话轮次或回答错误")
		}
		h.srv.reply(id, obj{})
		h.srv.notify("item/started", obj{"threadId": "thr-1", "turnId": "t", "item": obj{"type": "userMessage", "id": "localItem"}})
	})
	h.sendInbound(obj{"type": "control_response", "response": obj{"subtype": "success", "request_id": rest.RequestID, "response": answer}})
	h.waitEvent(func(m obj) bool { return m["command_uuid"] == "local" && m["state"] == "started" })
	h.srv.notify("turn/completed", obj{"threadId": "thr-1", "turn": obj{"id": "t", "status": "completed"}})
	h.waitEvent(func(m obj) bool { return m["type"] == "result" })
	var asks, cancels, remote int
	for _, e := range h.outBuf.Lines() {
		switch e["type"] {
		case "user":
			if e["subtype"] == "async_question_reply" {
				remote++
			}
		case "control_request":
			asks++
		case "control_cancel_request":
			cancels++
		}
	}
	if got, want := boundTurns(h.outBuf.Lines()), []string{"started u", "u=t", "reply=t", "started local", "local=t"}; !slices.Equal(got, want) {
		t.Fatalf("轮次标识 = %v，要 %v", got, want)
	}
	if remote != 1 {
		t.Fatalf("远端回答应只显示一次，得到 %d 次", remote)
	}
	if asks != 2 || cancels != 1 {
		t.Fatalf("提问 %d 次，撤回 %d 次", asks, cancels)
	}
}
