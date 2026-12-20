package codexbridge

import (
	"encoding/json"
	"slices"
	"testing"

	"github.com/dzshzx/Zeta/helper/bridgekit"
	"github.com/dzshzx/Zeta/helper/bridgeproto"
	"github.com/dzshzx/Zeta/helper/codexitem"
	"github.com/dzshzx/Zeta/helper/prompt"
)

func TestAsyncQuestionReplyIsOnlyText(t *testing.T) {
	b := bridge{skillByName: map[string]codexSkill{"reviewer": {Name: "reviewer", Path: "/skills/reviewer/SKILL.md"}}}
	reply := codexitem.EncodeReplies([]codexitem.QuestionReply{{ID: "q1", Question: "选择 $reviewer 吗？", Answer: "先不用"}})
	inputs, err := b.buildUserInputs([]bridgeproto.ContentBlock{{Type: "text", Text: reply}}, nil)
	if err != nil || len(inputs) != 1 || inputs[0]["text"] != reply {
		t.Fatalf("回答触发了技能：%v %v", inputs, err)
	}
}

func TestStaleAndRejectedAnswersNeverStartATurn(t *testing.T) {
	h := newTestHarness(t, RunOptions{})
	raw, _ := json.Marshal(codexitem.AsyncAnswer{UUID: "late", Replies: []codexitem.QuestionReply{{ID: "q", Answer: "甲"}}})
	h.b.RunOnLoop(func() {
		h.b.handlePermissionResponse(bridgeproto.PermissionResponseBody{RequestID: "gone", UpdatedInput: raw})
		st := &queuedSteer{q: queuedPrompt{PromptMeta: bridgekit.PromptMeta{UUID: "rejected"}, asyncAnswer: true}}
		turn := &turnState{pendingSteers: []*queuedSteer{st}}
		h.b.fallbackSteersFromLocked(turn, st)
		if h.b.queue.Len() != 0 {
			t.Error("拒绝的回答不应排到下一轮")
		}
	})
	for _, id := range []string{"late", "rejected"} {
		want := id
		h.waitBus(func(ev busEvent) bool {
			lc, ok := ev.Body.(bridgeproto.CommandLifecycleBody)
			return ok && lc.CommandUUID == want && lc.State == bridgeproto.LifecycleCancelled
		})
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
	h.sendUserText("u", "开始")
	wait := func(count int) *prompt.Prompt {
		ev := h.waitBus(func(ev busEvent) bool {
			if _, ok := ev.Body.(bridgeproto.PermissionRequestBody); !ok {
				return false
			}
			p := prompt.Parse(ev.Raw)
			return p != nil && len(p.Questions) == count
		})
		p := prompt.Parse(ev.Raw)
		if p == nil || !p.NoClarify || !p.AsyncQuestion || !p.AsksInput {
			t.Fatalf("unexpected parsed async prompt: %+v (raw=%s)", p, string(ev.Raw))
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
	ansRaw, _ := json.Marshal(answer)
	h.sendPermissionResp(bridgeproto.PermissionResponseBody{
		RequestID:    rest.RequestID,
		Outcome:      "selected",
		Behavior:     "allow",
		UpdatedInput: ansRaw,
	})
	h.waitBus(func(ev busEvent) bool {
		lc, ok := ev.Body.(bridgeproto.CommandLifecycleBody)
		return ok && lc.CommandUUID == "local" && lc.State == bridgeproto.LifecycleStarted
	})
	h.srv.notify("turn/completed", obj{"threadId": "thr-1", "turn": obj{"id": "t", "status": "completed"}})
	h.waitBus(func(ev busEvent) bool {
		_, ok := ev.Body.(bridgeproto.TurnResultBody)
		return ok
	})
	var asks, cancels, remote int
	events := h.outBuf.Events(t)
	for _, ev := range events {
		switch b := ev.Body.(type) {
		case bridgeproto.UserReplayBody:
			if b.IsReplay && ev.Frame.CommandUUID == "reply" {
				remote++
			}
		case bridgeproto.PermissionRequestBody:
			asks++
		case bridgeproto.PromptCancelBody:
			cancels++
		}
	}
	if got, want := boundTurns(events), []string{"started u", "u=t", "reply=t", "started local", "local=t"}; !slices.Equal(got, want) {
		t.Fatalf("轮次标识 = %v，要 %v", got, want)
	}
	if remote != 1 {
		t.Fatalf("远端回答应只显示一次，得到 %d 次", remote)
	}
	if asks != 2 || cancels != 1 {
		t.Fatalf("提问 %d 次，撤回 %d 次", asks, cancels)
	}
}
