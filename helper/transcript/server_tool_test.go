package transcript

import (
	"encoding/json"
	"testing"
)

func TestServerToolUseAndResult(t *testing.T) {
	r := New("st-")
	idx0, idx1 := 0, 1
	r.ApplyStream(StreamEvent{Type: "message_start", Message: &Message{ID: "m1"}}, 100)
	r.ApplyStream(StreamEvent{
		Type:         "content_block_start",
		Index:        &idx0,
		ContentBlock: &Block{Type: "server_tool_use", ID: "srv_1", Name: "advisor"},
	}, 100)
	r.ApplyStream(StreamEvent{
		Type:         "content_block_start",
		Index:        &idx1,
		ContentBlock: &Block{Type: "server_tool_use", ID: "srv_2", Name: "web_search"},
	}, 110)

	var msg Message
	raw := `{
		"id": "m1",
		"content": [
			{"type":"server_tool_use","id":"srv_1","name":"advisor","input":{"query":"check"}},
			{"type":"advisor_tool_result","tool_use_id":"srv_1","content":{"type":"advisor_result","text":"looks solid"}},
			{"type":"server_tool_use","id":"srv_2","name":"web_search","input":{"query":"docs"}},
			{"type":"web_search_tool_result","tool_use_id":"srv_2","content":{"type":"web_search_tool_result_error","error_code":"unavailable"}}
		]
	}`
	if err := json.Unmarshal([]byte(raw), &msg); err != nil {
		t.Fatal(err)
	}
	r.ApplyAssistantAt(msg, false, 250)
	r.FinishTurn(false)

	if len(r.Items) != 1 || r.Items[0].Kind != KindWork || len(r.Items[0].Steps) != 2 {
		t.Fatalf("unexpected items: %+v", r.Items)
	}
	s0, s1 := r.Items[0].Steps[0], r.Items[0].Steps[1]
	if s0.ID != "srv_1" || s0.Name != "advisor" || s0.Status != ToolSuccess || s0.Result != "looks solid" || s0.EndedAt != 250 {
		t.Errorf("step 0 = %+v", s0)
	}
	if s1.ID != "srv_2" || s1.Name != "web_search" || s1.Status != ToolFailed || s1.Result != "unavailable" {
		t.Errorf("step 1 = %+v", s1)
	}
}

func TestContentFlattenToolReferenceAndWebResults(t *testing.T) {
	var c Content
	raw := `[
		{"type":"tool_reference","tool_name":"mcp__demo__fetch"},
		{"type":"text","text":"loaded"},
		{"type":"web_search_result","title":"Example","url":"https://example.com"}
	]`
	if err := json.Unmarshal([]byte(raw), &c); err != nil {
		t.Fatal(err)
	}
	want := "mcp__demo__fetch\nloaded\nExample (https://example.com)"
	if got := c.Flatten(); got != want {
		t.Errorf("Flatten() = %q, want %q", got, want)
	}
}
