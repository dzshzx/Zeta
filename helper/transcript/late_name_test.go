package transcript

import (
	"encoding/json"
	"testing"
)

func TestLateStepNameUpdate(t *testing.T) {
	r := New("p")
	r.ApplyAssistant(Message{
		ID: "m1",
		Content: Content{Blocks: []Block{
			{Type: "tool_use", ID: "t1", Name: "tool"},
		}},
	}, false)
	r.ApplyAssistant(Message{
		ID: "m1",
		Content: Content{Blocks: []Block{
			{Type: "tool_use", ID: "t1", Name: "run_command", Input: json.RawMessage(`{"CommandLine":"ls"}`)},
		}},
	}, false)

	if len(r.Items) != 1 || len(r.Items[0].Steps) != 1 {
		t.Fatalf("unexpected items: %+v", r.Items)
	}
	step := r.Items[0].Steps[0]
	if step.Name != "run_command" {
		t.Errorf("step.Name = %q, want run_command", step.Name)
	}
}
