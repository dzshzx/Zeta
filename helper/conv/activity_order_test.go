package conv

import (
	"bytes"
	"encoding/json"
	"sync"
	"testing"
)

// 客户端收到回答的那一刻，对话表里这个会话已经是回答中：会话号和第一段回答攒在同一次推送里时也一样。
// sessions.delete 拿对话表判断「这一轮还在跑」（helper 的 activeSession），客户端看到回答就发删除，不能被当成闲着删掉。
func TestActivityIsKnownBeforeClientsSeeTheAnswer(t *testing.T) {
	h := newHarness(t)
	var mu sync.Mutex
	var seen []string
	push := h.m.send
	h.m.send = func(client int, msg any) {
		if b, _ := json.Marshal(msg); bytes.Contains(b, []byte(`"conv.items"`)) && bytes.Contains(b, []byte("hello")) {
			state := h.m.SessionActivity("s1").State
			mu.Lock()
			seen = append(seen, state)
			mu.Unlock()
		}
		push(client, msg)
	}
	h.call(1, "conv.open", map[string]any{"conv": "a", "cwd": "/w"})
	h.call(1, "conv.send", map[string]any{"conv": "a", "text": "你好"})
	c, l := h.conv(1, "a"), h.link(0)
	h.settle(c)
	// 会话号（init）和第一段回答一起到，同一次推出去
	h.feed(c, l, append([]string{initLine("s1")}, answerLines("m1", "hello")...)...)
	mu.Lock()
	defer mu.Unlock()
	if len(seen) == 0 {
		t.Fatal("客户端没收到回答")
	}
	for _, state := range seen {
		if state != "answering" {
			t.Fatalf("客户端收到回答时对话表里这个会话是「%s」，该是回答中", state)
		}
	}
}
