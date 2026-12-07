package conv

import (
	"encoding/json"
	"testing"
)

func TestParseDeniedPhoneRules(t *testing.T) {
	all, tools := ParseDeniedPhoneRules(nil)
	if all || len(tools) != 0 {
		t.Fatalf("nil rules: all=%v tools=%v", all, tools)
	}
	all, tools = ParseDeniedPhoneRules(json.RawMessage("null"))
	if all || len(tools) != 0 {
		t.Fatalf("null rules: all=%v tools=%v", all, tools)
	}

	raw := json.RawMessage(`{"deny":["mcp__zeta-phone-use__create_scheduled_task","mcp__zeta_phone_use__delete_scheduled_task","mcp__phone__run_scheduled_task","mcp(zeta-phone-use/update_scheduled_task)","Bash(rm:*)"],"allow":["mcp__zeta-phone-use__report_scheduled_run"]}`)
	all, tools = ParseDeniedPhoneRules(raw)
	if all {
		t.Fatal("expected partial deny, not DeniedAll")
	}
	for _, want := range []string{"create_scheduled_task", "delete_scheduled_task", "run_scheduled_task", "update_scheduled_task"} {
		if !tools[want] {
			t.Errorf("missing denied tool %s: %v", want, tools)
		}
	}
	if tools["report_scheduled_run"] || tools["screen"] {
		t.Errorf("unexpected denied tools: %v", tools)
	}

	all, _ = ParseDeniedPhoneRules(json.RawMessage(`{"deny":["mcp(zeta-phone-use/*)"]}`))
	if !all {
		t.Fatal("expected wildcard deny to set DeniedAll")
	}
}
