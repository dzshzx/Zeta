package conv

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/dzshzx/Zeta/helper/codexitem"
)

func TestAsyncQuestionRemoteAnswer(t *testing.T) {
	h := codexChat(t, "")
	c, l := h.startCodex()
	h.feed(c, l, `{"type":"user","subtype":"async_question_reply","uuid":"remote","message":{"role":"user","content":"> 下一步？\n\n先检查"}}`)
	if !slices.Contains(h.texts(1), "user:> 下一步？\n\n先检查") || len(l.lines("user")) != 1 {
		t.Fatal(h.texts(1))
	}
}

func TestAsyncQuestionDoesNotBlockOrInterrupt(t *testing.T) {
	h := codexChat(t, "")
	c, l := h.startCodex()
	const ask = `{"type":"control_request","request_id":"q1","request":{"subtype":"can_use_tool","tool_name":"AskUserQuestion","no_clarify":true,"async_question":true,"input":{"questions":[{"question":"选哪个？","answer_key":"key1","options":["甲","乙"]},{"question":"选哪个？","answer_key":"key2","options":["丙","丁"]}]}}}`
	h.feed(c, l, ask, ask, `{"type":"control_request","request_id":"r","request":{"subtype":"can_use_tool","tool_name":"Bash","input":{}}}`)
	ps := h.state(1, "prompts").([]any)
	if len(ps) != 2 || ps[0].(map[string]any)["request_id"] != "r" || ps[1].(map[string]any)["async_question"] != true {
		t.Fatal(ps)
	}
	h.call(1, "conv.answer", map[string]any{"conv": "a", "request_id": "r", "reply": map[string]any{"kind": "allow"}})
	h.call(1, "conv.send", map[string]any{"conv": "a", "text": "普通插话"})
	h.call(1, "conv.send", map[string]any{"conv": "a", "text": "下一轮", "busy_mode": "after_turn"})
	h.call(1, "conv.answer", map[string]any{"conv": "a", "request_id": "q1", "reply": map[string]any{"kind": "answer", "answers": map[string]string{"key1": "甲", "key2": " 自己写\n两行 "}}})
	lines := l.lines("user")
	if len(lines) != 3 || !strings.Contains(fmt.Sprint(lines[1]), "普通插话") {
		t.Fatal(lines)
	}
	last := lines[2]
	got := last["message"].(map[string]any)["content"].([]any)[0].(map[string]any)["text"]
	want := codexitem.EncodeReplies([]codexitem.QuestionReply{{ID: "key1", Question: "选哪个？", Answer: "甲"}, {ID: "key2", Question: "选哪个？", Answer: "自己写\n两行"}})
	if got != want {
		t.Fatalf("回答 %q，期望 %q", got, want)
	}
	h.feed(c, l, fmt.Sprintf(`{"type":"command_lifecycle","state":"started","command_uuid":"%s"}`, lines[1]["uuid"]), fmt.Sprintf(`{"type":"command_lifecycle","state":"started","command_uuid":"%s"}`, last["uuid"]))
	if !slices.Contains(h.texts(1), "user:> 选哪个？\n\n甲\n\n> 选哪个？\n\n自己写\n两行") {
		t.Fatal(h.texts(1))
	}
	if _, err := h.m.Request(1, "conv.answer", json.RawMessage(`{"conv":"a","request_id":"q1","reply":{"kind":"answer","answers":{"key1":"乙"}}}`)); err == nil {
		t.Fatal("重复回答被接受")
	}
	h.feed(c, l, strings.Replace(ask, "q1", "q2", 1))
	h.call(1, "conv.answer", map[string]any{"conv": "a", "request_id": "q2", "reply": map[string]any{"kind": "deny"}})
	h.settle(c)
	if len(l.lines("user")) != 3 || len(h.state(1, "prompts").([]any)) != 0 || h.state(1, "busy") != true {
		t.Fatal("跳过改变了本轮消息或状态")
	}
	h.feed(c, l, `{"type":"result","subtype":"success"}`)
	if len(l.lines("user")) != 4 || !strings.Contains(fmt.Sprint(l.lines("user")[3]), "下一轮") {
		t.Fatal(l.lines("user"))
	}
	if got := h.client(1).turns; len(got) == 0 || got[0]["outcome"] == "interrupted" {
		t.Fatal(got)
	}
}
