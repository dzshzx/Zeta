package transcript

import (
	"encoding/json"
	"testing"
)

// 同时开着的两个工具，参数先到的是后开的那个：各归各的卡片。
func TestToolInputGoesToItsOwnCard(t *testing.T) {
	r := New("t-")
	stream := func(raw string) {
		t.Helper()
		var e StreamEvent
		if err := json.Unmarshal([]byte(raw), &e); err != nil {
			t.Fatal(err)
		}
		r.ApplyStream(e, 1)
	}
	final := func(msg, id, name, input string) {
		r.ApplyAssistant(Message{ID: msg, Content: Content{Blocks: []Block{{Type: "tool_use", ID: id, Name: name, Input: json.RawMessage(input)}}}}, false)
	}
	stream(`{"type":"message_start","message":{"id":"m1"}}`)
	stream(`{"type":"content_block_start","index":0,"content_block":{"type":"tool_use","id":"a","name":"web_search"}}`)
	stream(`{"type":"content_block_start","index":1,"content_block":{"type":"tool_use","id":"b","name":"exec_command"}}`)
	final("m1", "b", "exec_command", `{"command":"ls"}`)
	final("m2", "a", "web_search", `{"query":"猫"}`) // 中间换过消息编号
	for id, want := range map[string]string{"a": `web_search {"query":"猫"}`, "b": `exec_command {"command":"ls"}`} {
		s := r.tools[id].step
		in, _ := json.Marshal(s.Input)
		if got := s.Name + " " + string(in); got != want {
			t.Errorf("卡片 %s = %s，应为 %s", id, got, want)
		}
	}
}
