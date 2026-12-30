package transcript

import (
	"encoding/json"
	"testing"

	"github.com/dzshzx/Zeta/helper/bridgeproto"
)

func TestToolInputGoesToItsOwnCard(t *testing.T) {
	r := New("t-")
	r.ApplyBusFrame(bridgeproto.Frame{}, bridgeproto.MessageStartBody{MessageID: "m1"}, 1)
	r.ApplyBusFrame(bridgeproto.Frame{}, bridgeproto.ToolCallBody{ToolCallID: "a", Name: "web_search"}, 1)
	r.ApplyBusFrame(bridgeproto.Frame{}, bridgeproto.ToolCallBody{ToolCallID: "b", Name: "exec_command"}, 1)
	final := func(msg, id, name, input string) {
		r.ApplyAssistant(Message{ID: msg, Content: Content{Blocks: []Block{{Type: "tool_use", ID: id, Name: name, Input: json.RawMessage(input)}}}}, false)
	}
	final("m1", "b", "exec_command", `{"command":"ls"}`)
	final("m2", "a", "web_search", `{"query":"猫"}`)
	for id, want := range map[string]string{"a": `web_search {"query":"猫"}`, "b": `exec_command {"command":"ls"}`} {
		s := r.tools[id].step
		in, _ := json.Marshal(s.Input)
		if got := s.Name + " " + string(in); got != want {
			t.Errorf("卡片 %s = %s，应为 %s", id, got, want)
		}
	}
}
