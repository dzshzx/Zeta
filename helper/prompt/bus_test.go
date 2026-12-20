package prompt

import (
	"encoding/json"
	"testing"

	"github.com/dzshzx/Zeta/helper/bridgeproto"
)

func TestParseAndRespondBusMultiOptionPermission(t *testing.T) {
	line12 := 12
	raw, err := bridgeproto.EncodeFrame(
		bridgeproto.Header{Harness: bridgeproto.HarnessAgy, SessionID: "s-perm"},
		bridgeproto.PermissionRequestBody{
			RequestID:      "agy-perm-1",
			ToolCallID:     "call-1",
			ToolName:       "run_command",
			Input:          json.RawMessage(`{"CommandLine":"echo hi"}`),
			Locations:      []bridgeproto.ToolLocation{{Path: "run.sh", Line: &line12}},
			DecisionReason: "autoReview: confirm",
			Options: []bridgeproto.PermissionOption{
				{OptionID: "allow_once", Name: "Allow once", Kind: bridgeproto.PermissionAllowOnce},
				{OptionID: "allow_prefix", Name: "Allow echo prefix", Kind: bridgeproto.PermissionAllowAlways},
				{OptionID: "reject_once", Name: "Reject", Kind: bridgeproto.PermissionRejectOnce},
			},
		},
	)
	if err != nil {
		t.Fatal(err)
	}
	p := Parse(raw)
	if p == nil {
		t.Fatal("Parse returned nil for bridgeproto PermissionRequestBody")
	}
	if p.Kind != KindPermission || p.RequestID != "agy-perm-1" || len(p.Options) != 3 || len(p.Locations) != 1 || *p.Locations[0].Line != 12 {
		t.Fatalf("unexpected parsed prompt: %+v", p)
	}
	cp := p.Clone()
	*cp.Locations[0].Line = 99
	if *p.Locations[0].Line != 12 {
		t.Fatal("Clone did not deep-copy Locations.Line")
	}

	resp, err := p.RespondBus(Reply{Kind: ReplySelectOption, OptionID: "allow_prefix"})
	if err != nil {
		t.Fatalf("RespondBus select_option: %v", err)
	}
	if resp.RequestID != "agy-perm-1" || resp.Outcome != "selected" || resp.OptionID != "allow_prefix" || resp.Scope != "always" || resp.Behavior != "allow" {
		t.Fatalf("unexpected RespondBus result: %+v", resp)
	}

	denyResp, err := p.RespondBus(Reply{Kind: ReplyDeny, Feedback: "use safe flag"})
	if err != nil {
		t.Fatalf("RespondBus deny: %v", err)
	}
	if denyResp.Outcome != "selected" || denyResp.OptionID != "reject_once" || denyResp.Behavior != "deny" {
		t.Fatalf("unexpected deny response: %+v", denyResp)
	}
}

func TestParseAndRespondBusStructuredElicitation(t *testing.T) {
	schema := json.RawMessage(`{"type":"object","required":["env"],"properties":{"env":{"type":"string","enum":["staging","prod"],"title":"Env"},"dryRun":{"type":"boolean","title":"Dry Run"}}}`)
	raw, err := bridgeproto.EncodeFrame(
		bridgeproto.Header{Harness: bridgeproto.HarnessAgy, SessionID: "s-elicit"},
		bridgeproto.ElicitationRequestBody{
			RequestID:       "agy-elicit-1",
			ServerName:      "deploy-mcp",
			Message:         "Configure deploy",
			Mode:            "form",
			RequestedSchema: schema,
		},
	)
	if err != nil {
		t.Fatal(err)
	}
	p := Parse(raw)
	if p == nil || p.Kind != KindElicitation || p.Server != "deploy-mcp" || len(p.Fields) != 2 || len(p.RequestedSchema) == 0 {
		t.Fatalf("unexpected elicitation prompt: %+v", p)
	}
	busResp, problems, err := p.ElicitBus(ElicitAccept, map[string][]string{"env": {"staging"}, "dryRun": {"true"}}, "en")
	if err != nil || len(problems) > 0 {
		t.Fatalf("ElicitBus failed: err=%v problems=%v", err, problems)
	}
	if busResp.RequestID != "agy-elicit-1" || busResp.Action != "accept" || len(busResp.Content) == 0 {
		t.Fatalf("unexpected ElicitBus response: %+v", busResp)
	}
}
