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

func TestRespondBusFailClosedAndRejectSemantics(t *testing.T) {
	p := &Prompt{
		Kind:      KindPermission,
		RequestID: "req-fc-1",
		Input:     json.RawMessage(`{"CommandLine":"rm -rf /tmp/x"}`),
		Options: []bridgeproto.PermissionOption{
			{OptionID: "allow_once", Name: "Allow once", Kind: bridgeproto.PermissionAllowOnce},
			{OptionID: "allow_always", Name: "Allow always", Kind: bridgeproto.PermissionAllowAlways},
			{OptionID: "reject_once", Name: "Reject once", Kind: bridgeproto.PermissionRejectOnce},
			{OptionID: "conflict", Name: "A", Kind: bridgeproto.PermissionAllowOnce},
			{OptionID: "conflict", Name: "B", Kind: bridgeproto.PermissionRejectOnce},
		},
	}

	// 1. ReplySelectOption 未知或冲突 option_id 必须 fail-closed 报错，不得默认 allow。
	for _, id := range []string{"unknown_id", "conflict"} {
		if _, err := p.RespondBus(Reply{Kind: ReplySelectOption, OptionID: id}); err == nil {
			t.Fatalf("ReplySelectOption(%q) must fail closed", id)
		}
	}

	// 2. ReplySelectOption 选中拒绝选项必须清空 UpdatedInput，并按 ReplyDeny 口径写 Message / Interrupt。
	rejNoFb, err := p.RespondBus(Reply{Kind: ReplySelectOption, OptionID: "reject_once"})
	if err != nil {
		t.Fatalf("select reject_once without feedback: %v", err)
	}
	if rejNoFb.Behavior != "deny" || rejNoFb.OptionID != "reject_once" || rejNoFb.UpdatedInput != nil || !rejNoFb.Interrupt || rejNoFb.Message != RejectNoFeedback {
		t.Fatalf("unexpected reject_once (no feedback) response: %+v", rejNoFb)
	}

	rejWithFb, err := p.RespondBus(Reply{Kind: ReplySelectOption, OptionID: "reject_once", Feedback: "  use ls instead  "})
	if err != nil {
		t.Fatalf("select reject_once with feedback: %v", err)
	}
	if rejWithFb.Behavior != "deny" || rejWithFb.OptionID != "reject_once" || rejWithFb.UpdatedInput != nil || rejWithFb.Interrupt || rejWithFb.Message != RejectWithFeedback+"use ls instead" {
		t.Fatalf("unexpected reject_once (with feedback) response: %+v", rejWithFb)
	}

	// 3. ReplyDeny / ReplyClarify 严禁发出指向 allow_once / allow_always / 未知 / 冲突 的 OptionID。
	for _, kind := range []ReplyKind{ReplyDeny, ReplyClarify} {
		for _, optID := range []string{"allow_once", "allow_always", "unknown_id", "conflict"} {
			if _, err := p.RespondBus(Reply{Kind: kind, OptionID: optID}); err == nil {
				t.Fatalf("%s with non-reject option_id %q must fail", kind, optID)
			}
		}
	}
	// ReplyDeny 指定合法 reject_once 应正常编码。
	okDeny, err := p.RespondBus(Reply{Kind: ReplyDeny, OptionID: "reject_once"})
	if err != nil || okDeny.Outcome != "selected" || okDeny.OptionID != "reject_once" || okDeny.Behavior != "deny" || !okDeny.Interrupt || okDeny.Message != RejectNoFeedback {
		t.Fatalf("unexpected valid deny response: resp=%+v err=%v", okDeny, err)
	}
	// p.Options 为空时 ReplyDeny / ReplyClarify 携带任意 OptionID 也必须拒绝。
	emptyOpts := &Prompt{Kind: KindPermission, RequestID: "req-empty"}
	for _, kind := range []ReplyKind{ReplyDeny, ReplyClarify} {
		if _, err := emptyOpts.RespondBus(Reply{Kind: kind, OptionID: "allow_once"}); err == nil {
			t.Fatalf("%s with option_id on empty options must fail", kind)
		}
	}
}

func TestRespondBusAllowOptionValidation(t *testing.T) {
	p := &Prompt{
		Kind:      KindPermission,
		RequestID: "req-allow-1",
		Input:     json.RawMessage(`{"CommandLine":"echo ok"}`),
		Options: []bridgeproto.PermissionOption{
			{OptionID: "allow_once", Name: "Allow once", Kind: bridgeproto.PermissionAllowOnce},
			{OptionID: "allow_always", Name: "Allow always", Kind: bridgeproto.PermissionAllowAlways},
			{OptionID: "reject_once", Name: "Reject once", Kind: bridgeproto.PermissionRejectOnce},
			{OptionID: "reject_always", Name: "Reject always", Kind: bridgeproto.PermissionRejectAlways},
			{OptionID: "conflict", Name: "A", Kind: bridgeproto.PermissionAllowOnce},
			{OptionID: "conflict", Name: "B", Kind: bridgeproto.PermissionRejectOnce},
		},
	}

	cases := []struct {
		name  string
		reply Reply
		want  string
	}{
		{name: "allow_trimmed_once", reply: Reply{Kind: ReplyAllow, OptionID: "  allow_once  "}, want: "allow_once"},
		{name: "allow_trimmed_always", reply: Reply{Kind: ReplyAllow, OptionID: "  allow_always  "}, want: "allow_always"},
		{name: "allow_always_trimmed", reply: Reply{Kind: ReplyAllowAlways, OptionID: "  allow_always  "}, want: "allow_always"},
		{name: "approve_plan_trimmed", reply: Reply{Kind: ReplyApprovePlan, Mode: "acceptEdits", OptionID: "  allow_always  "}, want: "allow_always"},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			resp, err := p.RespondBus(tc.reply)
			if err != nil {
				t.Fatalf("expected valid allow reply, got err=%v", err)
			}
			if resp.Behavior != "allow" || resp.Outcome != "selected" || resp.OptionID != tc.want {
				t.Fatalf("unexpected response: %+v", resp)
			}
		})
	}

	invalidReplies := []Reply{
		{Kind: ReplyAllow},
		{Kind: ReplyAllowAlways},
		{Kind: ReplyApprovePlan, Mode: "acceptEdits"},
	}
	for _, base := range invalidReplies {
		for _, optID := range []string{"unknown_id", "conflict", "reject_once", "reject_always", "  reject_once  "} {
			r := base
			r.OptionID = optID
			if _, err := p.RespondBus(r); err == nil {
				t.Fatalf("%s with option_id %q must fail closed", r.Kind, optID)
			}
		}
	}

	// p.Options 为空时允许透传裁剪后的自定义 OptionID。
	emptyOpts := &Prompt{Kind: KindPermission, RequestID: "req-allow-empty"}
	for _, base := range invalidReplies {
		r := base
		r.OptionID = "  custom_allow  "
		resp, err := emptyOpts.RespondBus(r)
		if err != nil {
			t.Fatalf("%s with empty options should pass through, got err=%v", r.Kind, err)
		}
		if resp.OptionID != "custom_allow" {
			t.Fatalf("%s expected trimmed option_id %q, got %q", r.Kind, "custom_allow", resp.OptionID)
		}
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

func TestOptionKindByIDTrimAndConflict(t *testing.T) {
	var nilPrompt *Prompt
	if k, ok := nilPrompt.OptionKindByID("opt-a"); ok || k != "" {
		t.Fatalf("nil prompt should miss, got (%q, %v)", k, ok)
	}

	p := &Prompt{
		Options: []bridgeproto.PermissionOption{
			{OptionID: "  opt-allow  ", Kind: bridgeproto.PermissionAllowOnce},
			{OptionID: "opt-dup-same", Kind: bridgeproto.PermissionRejectOnce},
			{OptionID: " opt-dup-same ", Kind: bridgeproto.PermissionRejectOnce},
			{OptionID: "opt-conflict", Kind: bridgeproto.PermissionAllowOnce},
			{OptionID: " opt-conflict ", Kind: bridgeproto.PermissionRejectOnce},
		},
	}

	if k, ok := p.OptionKindByID("  "); ok || k != "" {
		t.Fatalf("blank optionID should miss, got (%q, %v)", k, ok)
	}
	if k, ok := p.OptionKindByID("opt-allow"); !ok || k != bridgeproto.PermissionAllowOnce {
		t.Fatalf("trimmed optionID lookup failed: (%q, %v)", k, ok)
	}
	if k, ok := p.SelectedOptionKind(Reply{Kind: ReplySelectOption, OptionID: " opt-allow "}); !ok || k != bridgeproto.PermissionAllowOnce {
		t.Fatalf("SelectedOptionKind should reuse OptionKindByID: (%q, %v)", k, ok)
	}
	if k, ok := p.OptionKindByID("opt-dup-same"); !ok || k != bridgeproto.PermissionRejectOnce {
		t.Fatalf("duplicate optionID with same kind should succeed: (%q, %v)", k, ok)
	}
	if k, ok := p.OptionKindByID("opt-conflict"); ok || k != "" {
		t.Fatalf("duplicate optionID with conflicting kinds must fail closed: (%q, %v)", k, ok)
	}
	if k, ok := p.SelectedOptionKind(Reply{Kind: ReplyAllow, OptionID: "opt-allow"}); ok || k != "" {
		t.Fatalf("SelectedOptionKind must still require ReplySelectOption: (%q, %v)", k, ok)
	}
}
