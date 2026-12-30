package bridgeproto

import (
	"bytes"
	"encoding/json"
	"errors"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"
)

func intPtr(v int) *int       { return &v }
func strPtr(v string) *string { return &v }
func boolPtr(v bool) *bool    { return &v }

func TestRoundTripAllSevenAgyCapabilitiesZeroLoss(t *testing.T) {
	t.Run("cap1_dynamic_config_options_and_lossless_mode", func(t *testing.T) {
		body := ConfigOptionsUpdatedBody{
			ConfigOptions: []ConfigOption{
				{
					ID:           "model",
					Category:     "model",
					Name:         "Model",
					Description:  "Primary reasoning model",
					Type:         "select",
					CurrentValue: "gemini-pro-next",
					Options: []ConfigOptionChoice{
						{Value: "gemini-pro-next", Name: "Gemini Pro Next", Description: "Default", Group: "Pro"},
						{Value: "gemini-flash-next", Name: "Gemini Flash Next", Description: "Fast", Group: "Flash"},
					},
				},
				{
					ID:           "mode",
					Category:     "mode",
					CurrentValue: "accept-edits",
					Options: []ConfigOptionChoice{
						{Value: "default", Name: "Default"},
						{Value: "accept-edits", Name: "Accept Edits"},
						{Value: "plan", Name: "Plan"},
						{Value: "auto", Name: "Auto"},
						{Value: "custom-sandbox-v2", Name: "Custom Sandbox v2"},
					},
				},
				{
					ID:           "artifact_review_policy",
					Category:     "custom",
					Name:         "Artifact Review",
					CurrentValue: "request_review",
					Options: []ConfigOptionChoice{
						{Value: "always_proceed", Name: "Always Proceed"},
						{Value: "request_review", Name: "Request Review"},
					},
				},
			},
			Mode: &ModeState{
				Native:         "accept-edits",
				Canonical:      ACPModeToCanonical("accept-edits"),
				AllowAll:       true,
				AllowAllLocked: false,
			},
			CurrentModel:  "gemini-pro-next",
			CurrentEffort: "high",
			Models: []ModelOption{
				{
					Value:                 "gemini-pro-next",
					DisplayName:           "Gemini Pro Next",
					DefaultEffort:         "medium",
					SupportsEffort:        true,
					SupportedEffortLevels: []string{"low", "medium", "high", "max"},
				},
			},
		}

		raw, err := EncodeFrame(Header{Harness: HarnessAgy, SessionID: "sid-cap1", Seq: 1}, body)
		if err != nil {
			t.Fatalf("EncodeFrame: %v", err)
		}
		if !bytes.Contains(raw, []byte(`"bus_protocol":3`)) || !bytes.Contains(raw, []byte(`"harness":"agy"`)) {
			t.Fatalf("missing bus_protocol=3 or harness=agy: %s", raw)
		}
		hdr, err := ParseHeader(raw)
		if err != nil {
			t.Fatalf("ParseHeader: %v", err)
		}
		if hdr.Mode != "acceptEdits" || hdr.Kind != KindConfigOptionsUpdated {
			t.Fatalf("unexpected header: %+v", hdr)
		}

		f, decoded, err := Decode(raw)
		if err != nil {
			t.Fatalf("Decode: %v", err)
		}
		got, ok := decoded.(ConfigOptionsUpdatedBody)
		if !ok {
			t.Fatalf("unexpected body type %T", decoded)
		}
		if !reflect.DeepEqual(got, body) {
			t.Fatalf("round-trip mismatch:\ngot:  %+v\nwant: %+v", got, body)
		}
		if f.BusProtocol != ProtocolVersion || f.Harness != HarnessAgy {
			t.Fatalf("unexpected envelope header: %+v", f.Header)
		}

		// 验证无损双向模式映射（含未知原生模式透传）。
		if ACPModeToCanonical("accept-edits") != "acceptEdits" || CanonicalModeToACP("acceptEdits") != "accept-edits" {
			t.Fatal("accept-edits lossless mapping failed")
		}
		if ACPModeToCanonical("custom-sandbox-v2") != "custom-sandbox-v2" || CanonicalModeToACP("custom-sandbox-v2") != "custom-sandbox-v2" {
			t.Fatal("unknown native mode must pass through losslessly")
		}
		if CanonicalModeToACP("") != "default" {
			t.Fatal("empty canonical mode must map to default")
		}
	})

	t.Run("cap2_independent_thought_tokens_and_native_stop_reason", func(t *testing.T) {
		usageBody := UsageUpdateBody{
			ContextUsed:   42100,
			ContextWindow: 1000000,
			TurnUsage: &TokenUsage{
				InputTokens:           2220,
				OutputTokens:          1028,
				ThoughtTokens:         909,
				CacheReadTokens:       7038,
				CacheWriteTokens:      120,
				TotalTokens:           10286,
				OutputIncludesThought: true,
			},
			Model: "gemini-pro-next",
			Timing: &StepTiming{
				TTFTMs:       420,
				DurationMs:   2150,
				OutputTokens: 1028,
				TokensPerSec: 478.1,
			},
		}
		rawU, err := EncodeFrame(Header{Harness: HarnessAgy, SessionID: "sid-cap2", Seq: 2}, usageBody)
		if err != nil {
			t.Fatalf("EncodeFrame usage: %v", err)
		}
		_, decU, err := Decode(rawU)
		if err != nil {
			t.Fatalf("Decode usage: %v", err)
		}
		if !reflect.DeepEqual(decU, usageBody) {
			t.Fatalf("UsageUpdateBody mismatch:\ngot:  %+v\nwant: %+v", decU, usageBody)
		}

		resultBody := TurnResultBody{
			Outcome:    OutcomeMaxTokens,
			StopReason: StopReasonMaxTokens,
			IsError:    false,
			DurationMs: 4321,
			NumTurns:   3,
			Usage: &TokenUsage{
				InputTokens:           9329,
				OutputTokens:          512,
				ThoughtTokens:         380,
				CacheReadTokens:       4000,
				CacheWriteTokens:      50,
				TotalTokens:           13841,
				OutputIncludesThought: true,
			},
			ModelUsage: map[string]ModelUsageEntry{
				"gemini-pro-next": {
					InputTokens:           9329,
					OutputTokens:          512,
					ThoughtTokens:         380,
					CacheReadTokens:       4000,
					CacheWriteTokens:      50,
					ContextWindow:         1000000,
					MaxOutputTokens:       65536,
					CostUSD:               0.042,
					OutputIncludesThought: true,
				},
			},
			ForkMessageID:    "step-42",
			UserMessageUUIDs: []string{"u-100"},
		}
		rawR, err := EncodeFrame(Header{Harness: HarnessAgy, SessionID: "sid-cap2", Seq: 3}, resultBody)
		if err != nil {
			t.Fatalf("EncodeFrame result: %v", err)
		}
		hdr, err := ParseHeader(rawR)
		if err != nil {
			t.Fatalf("ParseHeader result: %v", err)
		}
		if !hdr.EndsTurn() || hdr.LifecycleState != OutcomeMaxTokens {
			t.Fatalf("unexpected TurnResult header: %+v", hdr)
		}
		_, decR, err := Decode(rawR)
		if err != nil {
			t.Fatalf("Decode result: %v", err)
		}
		if !reflect.DeepEqual(decR, resultBody) {
			t.Fatalf("TurnResultBody mismatch:\ngot:  %+v\nwant: %+v", decR, resultBody)
		}
	})

	t.Run("cap3_tool_terminal_locations_multi_diff_and_in_progress", func(t *testing.T) {
		updateBody := ToolUpdateBody{
			ToolCallID: "call-multi-1",
			Name:       "multi_edit_file",
			Title:      "Apply edits and run tests",
			Kind:       "edit",
			Status:     ToolInProgress,
			RawInput:   json.RawMessage(`{"files":["a.go","b.go"]}`),
			Locations: []ToolLocation{
				{Path: "pkg/a.go", Line: intPtr(14)},
				{Path: "pkg/b.go", Line: intPtr(88)},
				{Path: "pkg/new.go"},
			},
			Diffs: []ToolDiff{
				{
					Path:    "pkg/a.go",
					OldText: strPtr("old-a\n"),
					NewText: "new-a\n",
					Hunks: []PatchHunk{
						{OldStart: 1, OldLines: 1, NewStart: 1, NewLines: 1, Lines: []string{"-old-a", "+new-a"}},
					},
				},
				{
					Path:    "pkg/new.go",
					OldText: nil, // 新建文件
					NewText: "package pkg\n",
				},
			},
			Terminals: []ToolTerminalBlock{
				{
					TerminalID:  "term-1",
					Command:     "go test ./...",
					Cwd:         "/workspace/demo",
					Output:      "=== RUN TestOne\n",
					OutputDelta: "=== RUN TestOne\n",
					Running:     true,
				},
			},
			Content: []ToolContentBlock{
				{Type: "text", Text: "streaming progress"},
				{
					Type: "terminal",
					Terminal: &ToolTerminalBlock{
						TerminalID: "term-1",
						Output:     "=== RUN TestOne\n",
						Running:    true,
					},
				},
				{
					Type: "diff",
					Diff: &ToolDiff{
						Path:    "pkg/b.go",
						OldText: strPtr("x\n"),
						NewText: "y\n",
					},
				},
			},
		}

		raw, err := EncodeFrame(Header{Harness: HarnessAgy, SessionID: "sid-cap3", Seq: 4}, updateBody)
		if err != nil {
			t.Fatalf("EncodeFrame tool_update: %v", err)
		}
		_, dec, err := Decode(raw)
		if err != nil {
			t.Fatalf("Decode tool_update: %v", err)
		}
		got := dec.(ToolUpdateBody)
		if !reflect.DeepEqual(got, updateBody) {
			t.Fatalf("ToolUpdateBody mismatch:\ngot:  %+v\nwant: %+v", got, updateBody)
		}

		resBody := ToolResultBody{
			ToolCallID: "call-multi-1",
			Name:       "multi_edit_file",
			Status:     ToolCompleted,
			IsError:    false,
			ExitCode:   intPtr(0),
			Text:       "PASS",
			Locations:  updateBody.Locations,
			Diffs:      updateBody.Diffs,
			Terminals: []ToolTerminalBlock{
				{
					TerminalID: "term-1",
					Command:    "go test ./...",
					Output:     "PASS\nok\n",
					ExitCode:   intPtr(0),
					Running:    false,
				},
			},
		}
		rawRes, err := EncodeFrame(Header{Harness: HarnessAgy, SessionID: "sid-cap3", Seq: 5}, resBody)
		if err != nil {
			t.Fatalf("EncodeFrame tool_result: %v", err)
		}
		_, decRes, err := Decode(rawRes)
		if err != nil {
			t.Fatalf("Decode tool_result: %v", err)
		}
		if !reflect.DeepEqual(decRes, resBody) {
			t.Fatalf("ToolResultBody mismatch:\ngot:  %+v\nwant: %+v", decRes, resBody)
		}
	})

	t.Run("cap4_plan_priority_and_six_states", func(t *testing.T) {
		body := PlanUpdateBody{
			Explanation: "Wave 1 execution plan",
			Entries: []PlanEntry{
				{Key: "p0", Content: "Step pending", Status: PlanPending, Priority: PlanPriorityLow},
				{Key: "p1", Content: "Step active", ActiveForm: "Running active step", Status: PlanInProgress, Priority: PlanPriorityHigh},
				{Key: "p2", Content: "Step done", Status: PlanCompleted, Priority: PlanPriorityMedium},
				{Key: "p3", Content: "Step failed", Status: PlanFailed, Priority: PlanPriorityHigh},
				{Key: "p4", Content: "Step cancelled", Status: PlanCancelled, Priority: PlanPriorityMedium},
				{Key: "p5", Content: "Step skipped", Status: PlanSkipped, Priority: PlanPriorityLow},
			},
		}
		raw, err := EncodeFrame(Header{Harness: HarnessAgy, SessionID: "sid-cap4", Seq: 6}, body)
		if err != nil {
			t.Fatalf("EncodeFrame plan: %v", err)
		}
		_, dec, err := Decode(raw)
		if err != nil {
			t.Fatalf("Decode plan: %v", err)
		}
		if !reflect.DeepEqual(dec, body) {
			t.Fatalf("PlanUpdateBody mismatch:\ngot:  %+v\nwant: %+v", dec, body)
		}

		// 显式清空计划（非 nil 空切片）。
		emptyPlan := PlanUpdateBody{Entries: []PlanEntry{}}
		rawEmpty, err := EncodeFrame(Header{Harness: HarnessAgy, SessionID: "sid-cap4", Seq: 7}, emptyPlan)
		if err != nil {
			t.Fatalf("EncodeFrame empty plan: %v", err)
		}
		_, decEmpty, err := Decode(rawEmpty)
		if err != nil {
			t.Fatalf("Decode empty plan: %v", err)
		}
		gotEmpty := decEmpty.(PlanUpdateBody)
		if gotEmpty.Entries == nil || len(gotEmpty.Entries) != 0 {
			t.Fatalf("expected non-nil empty plan entries, got %#v", gotEmpty.Entries)
		}

		// 校验 NormalizePlanStatus 不折叠 6 态。
		cases := map[string]PlanStatus{
			"pending":     PlanPending,
			"in_progress": PlanInProgress,
			"in-progress": PlanInProgress,
			"done":        PlanCompleted,
			"completed":   PlanCompleted,
			"failed":      PlanFailed,
			"error":       PlanFailed,
			"cancelled":   PlanCancelled,
			"canceled":    PlanCancelled,
			"skipped":     PlanSkipped,
		}
		for in, want := range cases {
			if got := NormalizePlanStatus(in); got != want {
				t.Errorf("NormalizePlanStatus(%q) = %q, want %q", in, got, want)
			}
		}
	})

	t.Run("cap5_dynamic_multi_option_permission", func(t *testing.T) {
		reqBody := PermissionRequestBody{
			RequestID:      "agy-perm-1",
			ToolCallID:     "call-cmd-1",
			ToolName:       "run_command",
			Title:          "Run deployment dry-run",
			Kind:           "execute",
			Input:          json.RawMessage(`{"CommandLine":"echo dry-run"}`),
			Locations:      []ToolLocation{{Path: "deploy/run.sh", Line: intPtr(10)}},
			DecisionReason: "autoReview: command matches review policy",
			AgentID:        "11111111-1111-4111-8111-111111111111",
			AgentLabel:     "deployer",
			Options: []PermissionOption{
				{OptionID: "allow_once", Name: "Allow once", Kind: PermissionAllowOnce, Description: "Run this single command"},
				{OptionID: "allow_session", Name: "Allow for session", Kind: PermissionAllowAlways, Description: "Allow echo commands in this session"},
				{OptionID: "allow_prefix", Name: "Allow prefix permanently", Kind: PermissionAllowAlways},
				{OptionID: "reject_once", Name: "Reject", Kind: PermissionRejectOnce},
				{OptionID: "reject_always", Name: "Always deny", Kind: PermissionRejectAlways},
			},
			Meta: json.RawMessage(`{"antigravity":{"autoReview":{"decision":"escalate"}}}`),
		}
		rawReq, err := EncodeFrame(Header{Harness: HarnessAgy, SessionID: "sid-cap5", Seq: 8}, reqBody)
		if err != nil {
			t.Fatalf("EncodeFrame permission_request: %v", err)
		}
		hdr, err := ParseHeader(rawReq)
		if err != nil {
			t.Fatalf("ParseHeader permission_request: %v", err)
		}
		if !hdr.IsPromptRequest() || hdr.RequestID != "agy-perm-1" || hdr.ToolCallID != "call-cmd-1" || hdr.PromptAgentID != reqBody.AgentID {
			t.Fatalf("unexpected permission header: %+v", hdr)
		}
		_, decReq, err := Decode(rawReq)
		if err != nil {
			t.Fatalf("Decode permission_request: %v", err)
		}
		if !reflect.DeepEqual(decReq, reqBody) {
			t.Fatalf("PermissionRequestBody mismatch:\ngot:  %+v\nwant: %+v", decReq, reqBody)
		}

		respBody := PermissionResponseBody{
			RequestID:    "agy-perm-1",
			Outcome:      "selected",
			OptionID:     "allow_prefix",
			Behavior:     "allow",
			Scope:        "always",
			SetMode:      "accept-edits",
			UpdatedInput: json.RawMessage(`{"CommandLine":"echo dry-run --safe"}`),
		}
		rawResp, err := EncodeFrame(Header{Harness: HarnessAgy, SessionID: "sid-cap5", Seq: 9}, respBody)
		if err != nil {
			t.Fatalf("EncodeFrame permission_response: %v", err)
		}
		_, decResp, err := Decode(rawResp)
		if err != nil {
			t.Fatalf("Decode permission_response: %v", err)
		}
		if !reflect.DeepEqual(decResp, respBody) {
			t.Fatalf("PermissionResponseBody mismatch:\ngot:  %+v\nwant: %+v", decResp, respBody)
		}
	})

	t.Run("cap6_structured_json_schema_elicitation", func(t *testing.T) {
		schema := json.RawMessage(`{"type":"object","required":["env","confirm"],"properties":{"env":{"type":"string","enum":["staging","prod"],"title":"Target Environment"},"retries":{"type":"integer","minimum":1,"maximum":5},"confirm":{"type":"boolean","title":"Proceed?"}}}`)
		reqBody := ElicitationRequestBody{
			RequestID:       "agy-elicit-1",
			ServerName:      "deploy-mcp",
			Message:         "Configure deployment target",
			Mode:            "form",
			RequestedSchema: schema,
			AgentID:         "22222222-2222-4222-8222-222222222222",
			AgentLabel:      "ops-worker",
		}
		rawReq, err := EncodeFrame(Header{Harness: HarnessAgy, SessionID: "sid-cap6", Seq: 10}, reqBody)
		if err != nil {
			t.Fatalf("EncodeFrame elicitation_request: %v", err)
		}
		hdr, err := ParseHeader(rawReq)
		if err != nil {
			t.Fatalf("ParseHeader elicitation_request: %v", err)
		}
		if !hdr.IsPromptRequest() || hdr.MCPServer != "deploy-mcp" || hdr.RequestID != "agy-elicit-1" {
			t.Fatalf("unexpected elicitation header: %+v", hdr)
		}
		_, decReq, err := Decode(rawReq)
		if err != nil {
			t.Fatalf("Decode elicitation_request: %v", err)
		}
		if !reflect.DeepEqual(decReq, reqBody) {
			t.Fatalf("ElicitationRequestBody mismatch:\ngot:  %+v\nwant: %+v", decReq, reqBody)
		}

		respBody := ElicitationResponseBody{
			RequestID: "agy-elicit-1",
			Action:    "accept",
			Content:   json.RawMessage(`{"env":"staging","retries":3,"confirm":true}`),
		}
		rawResp, err := EncodeFrame(Header{Harness: HarnessAgy, SessionID: "sid-cap6", Seq: 11}, respBody)
		if err != nil {
			t.Fatalf("EncodeFrame elicitation_response: %v", err)
		}
		_, decResp, err := Decode(rawResp)
		if err != nil {
			t.Fatalf("Decode elicitation_response: %v", err)
		}
		if !reflect.DeepEqual(decResp, respBody) {
			t.Fatalf("ElicitationResponseBody mismatch:\ngot:  %+v\nwant: %+v", decResp, respBody)
		}

		compBody := ElicitationCompleteBody{RequestID: "agy-elicit-1", ServerName: "deploy-mcp"}
		rawComp, err := EncodeFrame(Header{Harness: HarnessAgy, SessionID: "sid-cap6", Seq: 12}, compBody)
		if err != nil {
			t.Fatalf("EncodeFrame elicitation_complete: %v", err)
		}
		compHdr, err := ParseHeader(rawComp)
		if err != nil {
			t.Fatalf("ParseHeader elicitation_complete: %v", err)
		}
		if compHdr.DropsPromptID() != "agy-elicit-1" {
			t.Fatalf("DropsPromptID = %q, want agy-elicit-1", compHdr.DropsPromptID())
		}
	})

	t.Run("cap7_subagent_and_background_task_control_plane", func(t *testing.T) {
		started := TaskStartedBody{
			TaskID:         "33333333-3333-4333-8333-333333333333",
			ToolUseID:      "call-sub-1",
			TaskType:       TaskTypeLocalAgent,
			Description:    "Audit helper packages",
			SubagentType:   "explore",
			IsBackgrounded: true,
			StartedAtMs:    1700000001000,
		}
		progress := TaskProgressBody{
			TaskID:      started.TaskID,
			Description: "explore · grep_search",
			Progress:    "Scanning files",
			ToolUses:    4,
			Status:      "running",
		}
		changed := BackgroundTasksChangedBody{
			Tasks: []BackgroundTaskSummary{
				{
					TaskID:       started.TaskID,
					TaskType:     TaskTypeLocalAgent,
					ToolUseID:    started.ToolUseID,
					Description:  started.Description,
					SubagentType: started.SubagentType,
					Status:       "running",
				},
			},
		}
		completed := TaskCompletedBody{
			TaskID:    started.TaskID,
			Status:    "completed",
			Summary:   "Found 0 issues",
			ExitCode:  intPtr(0),
			EndTimeMs: 1700000009000,
		}
		ctrlReq := ControlRequestBody{
			RequestID: "ctrl-sub-1",
			Action:    ControlSubagentControl,
			Subagent: &SubagentControlRequest{
				SessionID:  "sid-cap7",
				SubagentID: started.TaskID,
				ToolUseID:  started.ToolUseID,
				Operation:  SubagentOpSend,
				Text:       "Focus on bridgeproto",
			},
		}
		ctrlResPayload, err := MarshalControlResult(SubagentControls{
			CanSend:      true,
			CanStop:      true,
			CanKill:      true,
			Model:        "gemini-pro-next",
			Effort:       "high",
			Status:       "active",
			ActiveTurnID: "turn-9",
			Tasks:        changed.Tasks,
		})
		if err != nil {
			t.Fatalf("MarshalControlResult: %v", err)
		}
		ctrlResp := ControlResponseBody{
			RequestID: "ctrl-sub-1",
			OK:        true,
			Result:    ctrlResPayload,
		}

		for i, b := range []Body{started, progress, changed, completed, ctrlReq, ctrlResp} {
			raw, err := EncodeFrame(Header{Harness: HarnessAgy, SessionID: "sid-cap7", Seq: uint64(20 + i)}, b)
			if err != nil {
				t.Fatalf("EncodeFrame[%d] %T: %v", i, b, err)
			}
			hdr, err := ParseHeader(raw)
			if err != nil {
				t.Fatalf("ParseHeader[%d]: %v", i, err)
			}
			if _, ok := b.(BackgroundTasksChangedBody); ok {
				if hdr.TaskCount == nil || *hdr.TaskCount != 1 {
					t.Fatalf("expected header task_count=1, got %+v", hdr.TaskCount)
				}
			}
			_, dec, err := Decode(raw)
			if err != nil {
				t.Fatalf("Decode[%d]: %v", i, err)
			}
			if !reflect.DeepEqual(dec, b) {
				t.Fatalf("round-trip mismatch for %T:\ngot:  %+v\nwant: %+v", b, dec, b)
			}
		}

		var gotControls SubagentControls
		if err := DecodeControlResult(ctrlResp, &gotControls); err != nil {
			t.Fatalf("DecodeControlResult: %v", err)
		}
		if !gotControls.CanSend || !gotControls.CanStop || !gotControls.CanKill || gotControls.ActiveTurnID != "turn-9" {
			t.Fatalf("unexpected decoded SubagentControls: %+v", gotControls)
		}
	})
}

func TestRoundTripCodexAndAllRemainingFrameKinds(t *testing.T) {
	frames := []struct {
		hdr  Header
		body Body
	}{
		{
			Header{Harness: HarnessCodex, SessionID: "th-1"},
			UserPromptBody{
				CommandUUID: "cmd-1",
				Blocks: []ContentBlock{
					{Type: "text", Text: "Explain bridgeproto"},
					{Type: "image", MediaType: "image/png", Data: "iVBORw0KGgo="},
				},
				ShouldQuery: boolPtr(true),
			},
		},
		{
			Header{Harness: HarnessCodex, SessionID: "th-1"},
			BashCommandBody{CommandUUID: "bash-1", Command: "git status", Cwd: "/repo"},
		},
		{
			Header{Harness: HarnessCodex, SessionID: "th-1"},
			SessionInitBody{
				SessionID: "th-1",
				Model:     "gpt-5-codex",
				Effort:    "high",
				Mode: ModeState{
					Native:            "approval=on-request,sandbox=workspace-write",
					Canonical:         "approval=on-request,sandbox=workspace-write",
					ConfigPermissions: map[string]string{"approval": "on-request", "sandbox": "workspace-write"},
				},
				Capabilities: []string{"step_inject_non_cancellable_v1", "subagent_control_v1"},
				ServiceTier:  "priority",
			},
		},
		{
			Header{Harness: HarnessCodex, SessionID: "th-1"},
			StatusUpdateBody{Status: StatusCompacting},
		},
		{
			Header{Harness: HarnessCodex, SessionID: "th-1"},
			CommandLifecycleBody{CommandUUID: "cmd-1", State: LifecycleStarted},
		},
		{
			Header{Harness: HarnessCodex, SessionID: "th-1"},
			TurnBoundBody{TurnID: "turn-codex-1", CommandUUID: "cmd-1"},
		},
		{
			Header{Harness: HarnessCodex, SessionID: "th-1"},
			MessageStartBody{MessageID: "msg-1", Model: "gpt-5-codex", Role: "assistant"},
		},
		{
			Header{Harness: HarnessCodex, SessionID: "th-1"},
			ContentDeltaBody{MessageID: "msg-1", BlockIndex: 0, BlockKind: "thinking", Delta: "Let me check", Fold: true},
		},
		{
			Header{Harness: HarnessCodex, SessionID: "th-1"},
			ContentBlockStopBody{MessageID: "msg-1", BlockIndex: 0, BlockKind: "thinking", Text: "Let me check", Signature: "sig1", Fold: true},
		},
		{
			Header{Harness: HarnessCodex, SessionID: "th-1", ParentAgentID: "sub-thread-1"},
			AssistantMessageBody{
				MessageID: "msg-1",
				Model:     "gpt-5-codex",
				Blocks:    []ContentBlock{{Type: "text", Text: "Done"}},
				Usage:     &TokenUsage{InputTokens: 100, OutputTokens: 20, ThoughtTokens: 8},
			},
		},
		{
			Header{Harness: HarnessCodex, SessionID: "th-1"},
			UserReplayBody{Content: "<bash-stdout>ok</bash-stdout>", IsReplay: true},
		},
		{
			Header{Harness: HarnessCodex, SessionID: "th-1"},
			ToolCallBody{ToolCallID: "item-1", Name: "exec_command", Kind: "execute", Status: ToolPending, RawInput: json.RawMessage(`{"command":"ls"}`)},
		},
		{
			Header{Harness: HarnessCodex, SessionID: "th-1"},
			PromptCancelBody{RequestID: "codex-perm-1", Reason: CancelReasonNewMessage, AgentID: "sub-thread-1"},
		},
		{
			Header{Harness: HarnessCodex, SessionID: "th-1"},
			ConversationResetBody{NewSessionID: "th-2", PreviousSessionID: "th-1"},
		},
		{
			Header{Harness: HarnessCodex, SessionID: "th-2"},
			SessionTitleChangedBody{Title: "Bridge protocol design"},
		},
		{
			Header{Harness: HarnessCodex, SessionID: "th-2"},
			CommandsUpdatedBody{Commands: []SlashCommand{{Name: "review", Description: "Code review", Kind: "command"}}},
		},
		{
			Header{Harness: HarnessCodex, SessionID: "th-2"},
			CompactBoundaryBody{Trigger: "auto", PreTokens: 180000, PostTokens: 32000, Anchor: "cmp-1", HasSummary: true},
		},
		{
			Header{Harness: HarnessCodex, SessionID: "th-2"},
			NoticeBody{Level: "warning", Subtype: "model_fallback", OriginalModel: "gpt-5-codex", FallbackModel: "gpt-5-mini", Trigger: "capacity", Message: "rerouted"},
		},
		{
			Header{Harness: HarnessCodex, SessionID: "th-2"},
			RateLimitBody{
				Windows: []RateLimitWindow{{
					Kind:          "session",
					Group:         "session",
					LimitID:       "codex",
					WindowMinutes: 300,
					Step:          1,
					Used:          0.42,
					ResetsAt:      time.Date(2026, 12, 10, 8, 0, 0, 0, time.UTC),
					Severity:      "normal",
				}},
				Extra: &RateLimitExtra{
					Enabled:       true,
					BalanceMinor:  new(500.0),
					Currency:      "credits",
					DecimalPlaces: new(0),
				},
				Plan:         "ChatGPT Pro 200",
				Blocked:      new(true),
				BlockedUntil: time.Date(2026, 12, 10, 9, 0, 0, 0, time.UTC),
			},
		},
		{
			Header{Harness: HarnessCodex, SessionID: "th-2"},
			UsageUpdateBody{
				ContextUsed:   24000,
				ContextWindow: 256000,
				LastUsage:     &TokenUsage{InputTokens: 4000, OutputTokens: 300, ThoughtTokens: 120, CacheReadTokens: 20000},
				TotalUsage:    &TokenUsage{InputTokens: 12000, OutputTokens: 900, ThoughtTokens: 360, CacheReadTokens: 60000},
				Model:         "gpt-5-codex",
				ServiceTier:   "priority",
			},
		},
		{
			Header{Harness: HarnessCodex, SessionID: "th-2"},
			PermissionRequestBody{
				RequestID:      "codex-perm-2",
				ToolCallID:     "item-perm-2",
				ToolName:       "exec_command",
				RequestedPerms: json.RawMessage(`{"network":true}`),
			},
		},
		{
			Header{Harness: HarnessCodex, SessionID: "th-2"},
			PermissionResponseBody{
				RequestID:          "codex-perm-2",
				Outcome:            "selected",
				Behavior:           "allow",
				Scope:              "session",
				GrantedPermissions: json.RawMessage(`{"network":true}`),
			},
		},
		{
			Header{Harness: HarnessCodex, SessionID: "th-2"},
			ControlRequestBody{
				RequestID:   "ctrl-title-1",
				Action:      ControlGenerateSessionTitle,
				Description: "first turn",
				Persist:     true,
				ServiceTier: strPtr("priority"),
				EffortLevel: strPtr("high"),
			},
		},
	}

	for i, tc := range frames {
		tc.hdr.Seq = uint64(i + 1)
		raw, err := EncodeFrame(tc.hdr, tc.body)
		if err != nil {
			t.Fatalf("case %d (%T): EncodeFrame failed: %v", i, tc.body, err)
		}
		if bytes.ContainsRune(raw, '\n') {
			t.Fatalf("case %d (%T): NDJSON line must not contain embedded newline", i, tc.body)
		}
		f, dec, err := Decode(raw)
		if err != nil {
			t.Fatalf("case %d (%T): Decode failed: %v", i, tc.body, err)
		}
		if f.BusProtocol != ProtocolVersion || f.Harness != HarnessCodex {
			t.Fatalf("case %d: unexpected header %+v", i, f.Header)
		}
		if !reflect.DeepEqual(dec, tc.body) {
			t.Fatalf("case %d (%T): mismatch:\ngot:  %+v\nwant: %+v", i, tc.body, dec, tc.body)
		}
	}
}

func TestHeaderObserverAndContextNoteSemantics(t *testing.T) {
	// 普通 SessionInit 开启一轮；ContextNote SessionInit/TurnResult 不触发忙闲切换。
	initRaw, err := EncodeFrame(Header{Harness: HarnessAgy, SessionID: "s1"}, SessionInitBody{SessionID: "s1"})
	if err != nil {
		t.Fatal(err)
	}
	initHdr, err := ParseHeader(initRaw)
	if err != nil || !initHdr.StartsTurn() || initHdr.EndsTurn() {
		t.Fatalf("normal SessionInit should start turn: %+v err=%v", initHdr, err)
	}

	noteInitRaw, err := EncodeFrame(Header{Harness: HarnessAgy, SessionID: "s1"}, SessionInitBody{SessionID: "s1", ContextNote: true})
	if err != nil {
		t.Fatal(err)
	}
	noteInitHdr, err := ParseHeader(noteInitRaw)
	if err != nil || noteInitHdr.StartsTurn() || !noteInitHdr.ContextNote {
		t.Fatalf("context note init must not start turn: %+v err=%v", noteInitHdr, err)
	}

	noteResRaw, err := EncodeFrame(Header{Harness: HarnessAgy, SessionID: "s1"}, TurnResultBody{Outcome: OutcomeCompleted, ContextNote: true})
	if err != nil {
		t.Fatal(err)
	}
	noteResHdr, err := ParseHeader(noteResRaw)
	if err != nil || noteResHdr.EndsTurn() || !noteResHdr.ContextNote {
		t.Fatalf("context note result must not end turn: %+v err=%v", noteResHdr, err)
	}

	deltaRaw, err := EncodeFrame(Header{Harness: HarnessAgy, SessionID: "s1"}, ContentDeltaBody{BlockKind: "text", Delta: "hi"})
	if err != nil {
		t.Fatal(err)
	}
	deltaHdr, err := ParseHeader(deltaRaw)
	if err != nil || !deltaHdr.IsHighFrequencyDelta() {
		t.Fatalf("content_delta must be flagged high-frequency: %+v err=%v", deltaHdr, err)
	}

	resetRaw, err := EncodeFrame(Header{Harness: HarnessAgy, SessionID: "s1"}, ConversationResetBody{NewSessionID: "s2", PreviousSessionID: "s1"})
	if err != nil {
		t.Fatal(err)
	}
	resetHdr, err := ParseHeader(resetRaw)
	if err != nil || resetHdr.SessionID != "s2" {
		t.Fatalf("conversation_reset header should carry new session id s2, got %+v err=%v", resetHdr, err)
	}
}

func TestValidationAndErrorHandling(t *testing.T) {
	badLines := []struct {
		name string
		line string
		want error
	}{
		{"empty", "", ErrInvalidJSON},
		{"not_json", "hello", ErrInvalidJSON},
		{"json_array", "[]", ErrInvalidJSON},
		{"missing_protocol", `{"harness":"agy","kind":"turn_result","payload":{"outcome":"completed"}}`, ErrUnsupportedProtocol},
		{"v1_protocol", `{"bus_protocol":1,"harness":"agy","kind":"turn_result","payload":{"outcome":"completed"}}`, ErrUnsupportedProtocol},
		{"v2_protocol", `{"bus_protocol":2,"harness":"agy","kind":"turn_result","payload":{"outcome":"completed"}}`, ErrUnsupportedProtocol},
		{"future_protocol", `{"bus_protocol":4,"harness":"agy","kind":"turn_result","payload":{"outcome":"completed"}}`, ErrUnsupportedProtocol},
		{"missing_harness", `{"bus_protocol":3,"kind":"turn_result","payload":{"outcome":"completed"}}`, ErrMissingHarness},
		{"blank_harness", `{"bus_protocol":3,"harness":"   ","kind":"turn_result","payload":{"outcome":"completed"}}`, ErrMissingHarness},
		{"legacy_claude_harness", `{"bus_protocol":3,"harness":"claude","kind":"turn_result","payload":{"outcome":"completed"}}`, ErrInvalidHarness},
		{"missing_kind", `{"bus_protocol":3,"harness":"agy","payload":{}}`, ErrMissingKind},
		{"unknown_kind", `{"bus_protocol":3,"harness":"agy","kind":"future_event_v9","payload":{"foo":"bar"}}`, ErrUnknownFrameKind},
		{"missing_payload_object", `{"bus_protocol":3,"harness":"agy","kind":"turn_result"}`, ErrInvalidPayload},
		{"bad_payload_type", `{"bus_protocol":3,"harness":"agy","kind":"turn_result","payload":"oops"}`, ErrInvalidPayload},
		{"bad_field_type", `{"bus_protocol":3,"harness":"agy","kind":"turn_result","payload":{"duration_ms":"nan"}}`, ErrInvalidPayload},
	}
	for _, tc := range badLines {
		t.Run(tc.name, func(t *testing.T) {
			_, _, err := Decode([]byte(tc.line))
			if !errors.Is(err, tc.want) {
				t.Fatalf("Decode(%s) err = %v, want %v", tc.line, err, tc.want)
			}
		})
	}

	// 未知帧在 DecodeLenient 下保留 UnknownBody；在 strict Decode 下返回 UnknownKindError 同时返回已解析 Frame。
	unkLine := `{"bus_protocol":3,"harness":"agy","seq":99,"kind":"future_widget","payload":{"x":1}}`
	f, body, err := Decode([]byte(unkLine))
	if !errors.Is(err, ErrUnknownFrameKind) || body != nil || f.Seq != 99 || f.Kind != "future_widget" {
		t.Fatalf("strict Decode unknown kind got frame=%+v body=%v err=%v", f, body, err)
	}
	lf, lbody, lerr := DecodeLenient([]byte(unkLine))
	if lerr != nil {
		t.Fatalf("DecodeLenient failed: %v", lerr)
	}
	ub, ok := lbody.(UnknownBody)
	if !ok || ub.Kind != "future_widget" || string(ub.Raw) != `{"x":1}` || lf.Seq != 99 {
		t.Fatalf("unexpected lenient decode: frame=%+v body=%#v", lf, lbody)
	}

	// 构造错误检查：nil body、typed-nil body、kind 不匹配、非法 harness。
	if _, err := NewFrame(Header{Harness: HarnessAgy}, nil); !errors.Is(err, ErrNilBody) {
		t.Fatalf("expected ErrNilBody, got %v", err)
	}
	var typedNil *ToolCallBody
	if _, err := NewFrame(Header{Harness: HarnessAgy}, typedNil); !errors.Is(err, ErrNilBody) {
		t.Fatalf("expected ErrNilBody for typed-nil *ToolCallBody, got %v", err)
	}
	if _, err := NewFrame(Header{Harness: HarnessAgy, Kind: KindNotice}, TurnResultBody{Outcome: OutcomeCompleted}); !errors.Is(err, ErrKindMismatch) {
		t.Fatalf("expected ErrKindMismatch, got %v", err)
	}
	if _, err := NewStreamWriter(&bytes.Buffer{}, "", DirOut); !errors.Is(err, ErrMissingHarness) {
		t.Fatalf("expected ErrMissingHarness, got %v", err)
	}
}

func TestStreamWriterReplayAndCrashResume(t *testing.T) {
	var buf bytes.Buffer
	w, err := NewStreamWriter(&buf, HarnessAgy, DirOut)
	if err != nil {
		t.Fatalf("NewStreamWriter: %v", err)
	}
	fixed := time.UnixMilli(1700000123456)
	w.SetNow(func() time.Time { return fixed })

	// 写入 3 帧（含一条超过 128KB 的大 diff 帧，确保不触发 64KB scanner 上限）。
	bigDiff := strings.Repeat("line-of-big-diff-content\n", 6000) // ~150KB
	seq1, err := w.Write(Header{SessionID: "s-log"}, SessionInitBody{SessionID: "s-log", Model: "gemini-pro"})
	if err != nil || seq1 != 1 {
		t.Fatalf("write 1: seq=%d err=%v", seq1, err)
	}
	seq2, err := w.Write(Header{SessionID: "s-log"}, ToolResultBody{
		ToolCallID: "c-big",
		Status:     ToolCompleted,
		Diffs:      []ToolDiff{{Path: "big.txt", NewText: bigDiff}},
	})
	if err != nil || seq2 != 2 {
		t.Fatalf("write 2: seq=%d err=%v", seq2, err)
	}
	seq3, err := w.Write(Header{SessionID: "s-log"}, TurnResultBody{Outcome: OutcomeCompleted, StopReason: StopReasonEndTurn})
	if err != nil || seq3 != 3 {
		t.Fatalf("write 3: seq=%d err=%v", seq3, err)
	}

	// 追加一行模拟崩溃导致的半截尾行（无换行符）。
	corrupted := append(append([]byte(nil), buf.Bytes()...), []byte(`{"bus_protocol":3,"harness":"agy","seq":4,"kind":"content_delta","pay`)...)

	// 未开 RecoverTruncatedTail 时报错。
	if _, err := ReplayLog(bytes.NewReader(corrupted), ReplayOptions{}, nil); !errors.Is(err, ErrInvalidJSON) {
		t.Fatalf("expected ErrInvalidJSON without RecoverTruncatedTail, got %v", err)
	}

	// 开启 RecoverTruncatedTail 并从 AfterSeq=1 续接：应精确投递 seq=2 和 seq=3，且标记 TruncatedTail=true。
	var gotSeqs []uint64
	var gotBigLen int
	stats, err := ReplayLog(bytes.NewReader(corrupted), ReplayOptions{
		AfterSeq:             1,
		RecoverTruncatedTail: true,
	}, func(f Frame, body Body) error {
		gotSeqs = append(gotSeqs, f.Seq)
		if tr, ok := body.(ToolResultBody); ok && len(tr.Diffs) == 1 {
			gotBigLen = len(tr.Diffs[0].NewText)
		}
		return nil
	})
	if err != nil {
		t.Fatalf("ReplayLog recover: %v", err)
	}
	if !stats.TruncatedTail || stats.TotalLines != 3 || stats.Delivered != 2 || stats.LastSeq != 3 {
		t.Fatalf("unexpected stats: %+v", stats)
	}
	if !reflect.DeepEqual(gotSeqs, []uint64{2, 3}) || gotBigLen != len(bigDiff) {
		t.Fatalf("unexpected replay content: seqs=%v bigLen=%d want=%d", gotSeqs, gotBigLen, len(bigDiff))
	}

	// 验证按 SkipLines=2 续接（对齐 host.sock 的 from 行号语义）。
	var lineSeqs []uint64
	stats2, err := ReplayLog(bytes.NewReader(buf.Bytes()), ReplayOptions{SkipLines: 2}, func(f Frame, _ Body) error {
		lineSeqs = append(lineSeqs, f.Seq)
		return nil
	})
	if err != nil || stats2.Delivered != 1 || !reflect.DeepEqual(lineSeqs, []uint64{3}) {
		t.Fatalf("SkipLines replay mismatch: stats=%+v seqs=%v err=%v", stats2, lineSeqs, err)
	}
}

func TestStreamWriterConcurrentRace(t *testing.T) {
	var buf bytes.Buffer
	w, err := NewStreamWriter(&buf, HarnessAgy, DirOut)
	if err != nil {
		t.Fatal(err)
	}
	w.SetStartSeq(10)

	const workers = 8
	const perWorker = 25
	var wg sync.WaitGroup
	for g := range workers {
		wg.Add(1)
		go func(id int) {
			defer wg.Done()
			for i := range perWorker {
				_, writeErr := w.Write(Header{SessionID: "s-race"}, ContentDeltaBody{
					BlockIndex: id,
					BlockKind:  "text",
					Delta:      strings.Repeat("x", i+1),
				})
				if writeErr != nil {
					t.Errorf("Write failed: %v", writeErr)
				}
			}
		}(g)
	}
	wg.Wait()

	wantTotal := workers * perWorker
	if w.LastSeq() != uint64(10+wantTotal) {
		t.Fatalf("LastSeq = %d, want %d", w.LastSeq(), 10+wantTotal)
	}
	stats, err := ReplayLog(&buf, ReplayOptions{}, nil)
	if err != nil {
		t.Fatalf("ReplayLog concurrent output: %v", err)
	}
	if stats.TotalLines != wantTotal || stats.Delivered != wantTotal || stats.LastSeq != uint64(10+wantTotal) {
		t.Fatalf("unexpected concurrent replay stats: %+v", stats)
	}
}

func TestEncodeMarshalByteEquivalenceAndNoHTMLEscape(t *testing.T) {
	hdr := Header{
		Harness:     HarnessAgy,
		SessionID:   "s-eq",
		Seq:         7,
		TimestampMs: 1700000000123,
	}
	body := UserReplayBody{
		Content:  `<bash-stdout>a & b > c && d < e</bash-stdout>`,
		IsReplay: true,
	}

	encoded, err := EncodeFrame(hdr, body)
	if err != nil {
		t.Fatalf("EncodeFrame: %v", err)
	}
	if bytes.Contains(encoded, []byte(`\u003c`)) || bytes.Contains(encoded, []byte(`\u003e`)) || bytes.Contains(encoded, []byte(`\u0026`)) {
		t.Fatalf("EncodeFrame must not escape HTML chars: %s", encoded)
	}

	frame, err := NewFrame(hdr, body)
	if err != nil {
		t.Fatalf("NewFrame: %v", err)
	}
	marshaled, err := MarshalFrame(frame)
	if err != nil {
		t.Fatalf("MarshalFrame: %v", err)
	}
	if !bytes.Equal(encoded, marshaled) {
		t.Fatalf("EncodeFrame != MarshalFrame(NewFrame):\nencode:  %s\nmarshal: %s", encoded, marshaled)
	}

	// 与标准 json.Marshal 线协议 JSON 语义 100% 等价。
	legacyPayload, err := json.Marshal(body)
	if err != nil {
		t.Fatal(err)
	}
	var gotObj, wantObj map[string]any
	if err := json.Unmarshal(frame.Payload, &gotObj); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(legacyPayload, &wantObj); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(gotObj, wantObj) {
		t.Fatalf("payload semantic mismatch:\ngot:  %#v\nwant: %#v", gotObj, wantObj)
	}

	// MarshalFrame 对损坏的 RawMessage 仍 fail-closed。
	badFrame := frame
	badFrame.Payload = json.RawMessage(`{broken`)
	if _, err := MarshalFrame(badFrame); !errors.Is(err, ErrInvalidJSON) {
		t.Fatalf("MarshalFrame invalid payload err = %v, want ErrInvalidJSON", err)
	}

	// 无 payload 的合法 Frame 仍可正确序列化。
	emptyPayloadFrame := Frame{Header: Header{BusProtocol: ProtocolVersion, Harness: HarnessAgy, Kind: KindNotice}}
	emptyOut, err := MarshalFrame(emptyPayloadFrame)
	if err != nil {
		t.Fatalf("MarshalFrame empty payload: %v", err)
	}
	if bytes.Contains(emptyOut, []byte(`"payload"`)) {
		t.Fatalf("empty payload should be omitted: %s", emptyOut)
	}
}

func TestDecodeIsolatesReturnedPayloadFromInputBuffer(t *testing.T) {
	line := []byte(`{"bus_protocol":3,"harness":"agy","seq":42,"kind":"future_event","payload":{"msg":"hello"}}`)
	wantPayload := `{"msg":"hello"}`

	f, body, err := DecodeLenient(line)
	if err != nil {
		t.Fatalf("DecodeLenient: %v", err)
	}
	// 原地覆盖输入缓冲（模拟 bufio.Scanner 复用）。
	for i := range line {
		line[i] = 'X'
	}
	ub, ok := body.(UnknownBody)
	if !ok {
		t.Fatalf("expected UnknownBody, got %T", body)
	}
	if string(f.Payload) != wantPayload || string(ub.Raw) != wantPayload {
		t.Fatalf("returned payload corrupted after input overwrite: frame=%q body=%q", f.Payload, ub.Raw)
	}
	if bytes.Equal(f.Payload, ub.Raw) != true {
		t.Fatalf("expected frame payload and unknown raw to match")
	}

	// 已知帧解码也必须与输入缓冲解耦。
	knownLine := []byte(`{"bus_protocol":3,"harness":"agy","seq":43,"kind":"content_delta","payload":{"block_index":0,"block_kind":"text","delta":"abc"}}`)
	kf, kbody, err := Decode(knownLine)
	if err != nil {
		t.Fatalf("Decode: %v", err)
	}
	for i := range knownLine {
		knownLine[i] = 'Y'
	}
	if string(kf.Payload) != `{"block_index":0,"block_kind":"text","delta":"abc"}` {
		t.Fatalf("known frame payload corrupted: %q", kf.Payload)
	}
	if kbody.(ContentDeltaBody).Delta != "abc" {
		t.Fatalf("known frame body corrupted: %+v", kbody)
	}
}

func TestDecodeHeaderAndBody(t *testing.T) {
	// 按需跳过时既不解载荷也不克隆 Payload，哪怕 payload 损坏也仅返回已校验帧头。
	deltaLine := []byte(`{"bus_protocol":3,"harness":"agy","session_id":"s1","kind":"content_delta","payload":"not-an-object"}`)
	f, body, err := DecodeHeaderAndBody(deltaLine, func(k FrameKind) bool { return k == KindToolCall })
	if err != nil || body != nil || f.Kind != KindContentDelta || f.SessionID != "s1" || f.Payload != nil {
		t.Fatalf("skip path got f=%+v body=%T err=%v", f, body, err)
	}

	// 需要载荷时单遍解码且返回独立 Body（不克隆 Frame.Payload）。
	toolLine := []byte(`{"bus_protocol":3,"harness":"codex","session_id":"s2","kind":"tool_call","payload":{"tool_call_id":"tc1","name":"exec","raw_input":{"cmd":"ls"}}}`)
	tf, tbody, err := DecodeHeaderAndBody(toolLine, func(k FrameKind) bool { return k == KindToolCall })
	if err != nil {
		t.Fatalf("tool_call decode failed: %v", err)
	}
	if tf.Payload != nil {
		t.Fatalf("DecodeHeaderAndBody should not clone Frame.Payload, got %q", tf.Payload)
	}
	// 覆写输入缓冲后 Body 内 RawInput 仍保持完好。
	for i := range toolLine {
		toolLine[i] = 'Z'
	}
	tc, ok := tbody.(ToolCallBody)
	if !ok || tc.ToolCallID != "tc1" || string(tc.RawInput) != `{"cmd":"ls"}` {
		t.Fatalf("unexpected decoded ToolCallBody: %#v", tbody)
	}

	// 帧头合法但载荷损坏时仍保留帧头并返回错误。
	badPayload := []byte(`{"bus_protocol":3,"harness":"agy","session_id":"s3","kind":"turn_result","payload":"broken"}`)
	bf, bbody, err := DecodeHeaderAndBody(badPayload, func(FrameKind) bool { return true })
	if !errors.Is(err, ErrInvalidPayload) || bbody != nil || bf.Kind != KindTurnResult || bf.SessionID != "s3" {
		t.Fatalf("bad payload got f=%+v body=%T err=%v", bf, bbody, err)
	}

	// 帧头非法时返回零值 Frame 与错误。
	badHdr := []byte(`{"bus_protocol":1,"harness":"agy","kind":"turn_result","payload":{}}`)
	hf, hbody, err := DecodeHeaderAndBody(badHdr, func(FrameKind) bool { return true })
	if err == nil || hbody != nil || hf.Kind != "" {
		t.Fatalf("bad header got f=%+v body=%T err=%v", hf, hbody, err)
	}

	// payload 语法损坏时仍保留已校验帧头并返回 ErrInvalidJSON。
	syntaxBad := []byte(`{"bus_protocol":3,"harness":"agy","session_id":"s4","kind":"turn_result","payload":{broken}}`)
	sf, sbody, err := DecodeHeaderAndBody(syntaxBad, func(FrameKind) bool { return true })
	if !errors.Is(err, ErrInvalidJSON) || sbody != nil || sf.Kind != KindTurnResult || sf.SessionID != "s4" || sf.Harness != HarnessAgy {
		t.Fatalf("syntax-broken payload got f=%+v body=%T err=%v", sf, sbody, err)
	}

	// needsBody == nil 时仅返回已校验帧头，不解码载荷。
	nilFnLine := []byte(`{"bus_protocol":3,"harness":"codex","session_id":"s5","kind":"tool_call","payload":"ignored"}`)
	nf, nbody, err := DecodeHeaderAndBody(nilFnLine, nil)
	if err != nil || nbody != nil || nf.Kind != KindToolCall || nf.SessionID != "s5" {
		t.Fatalf("needsBody==nil got f=%+v body=%T err=%v", nf, nbody, err)
	}

	// 未知帧种：needsBody 返回 true 时返回已校验帧头与 ErrUnknownFrameKind。
	unkLine := []byte(`{"bus_protocol":3,"harness":"agy","session_id":"s6","kind":"future_event_x","payload":{"k":1}}`)
	uf, ubody, err := DecodeHeaderAndBody(unkLine, func(FrameKind) bool { return true })
	if !errors.Is(err, ErrUnknownFrameKind) || ubody != nil || uf.Kind != "future_event_x" || uf.SessionID != "s6" {
		t.Fatalf("unknown kind got f=%+v body=%T err=%v", uf, ubody, err)
	}

	// 空行返回零值 Frame 与 ErrInvalidJSON。
	ef, ebody, err := DecodeHeaderAndBody([]byte("   \n\t "), func(FrameKind) bool { return true })
	if !errors.Is(err, ErrInvalidJSON) || ebody != nil || ef.Kind != "" {
		t.Fatalf("empty line got f=%+v body=%T err=%v", ef, ebody, err)
	}
}

func TestPoolConcurrentEncodeDecodeRace(t *testing.T) {
	const workers = 16
	const iters = 100
	var wg sync.WaitGroup
	for g := range workers {
		wg.Add(1)
		go func(id int) {
			defer wg.Done()
			for i := range iters {
				delta := strings.Repeat("a", (i%16)+1)
				if i%10 == 0 {
					// 周期性触发超过池上限的大帧路径。
					delta = strings.Repeat("z", maxPooledFrameBufSize+128)
				}
				hdr := Header{Harness: HarnessAgy, SessionID: "s-pool", Seq: uint64(id*iters + i + 1)}
				body := ContentDeltaBody{BlockIndex: id, BlockKind: "text", Delta: delta}

				raw, err := EncodeFrame(hdr, body)
				if err != nil {
					t.Errorf("EncodeFrame: %v", err)
					return
				}
				f, err := NewFrame(hdr, body)
				if err != nil {
					t.Errorf("NewFrame: %v", err)
					return
				}
				raw2, err := MarshalFrame(f)
				if err != nil {
					t.Errorf("MarshalFrame: %v", err)
					return
				}
				if !bytes.Equal(raw, raw2) {
					t.Errorf("EncodeFrame != MarshalFrame(NewFrame)")
					return
				}
				_, dec, err := Decode(raw)
				if err != nil {
					t.Errorf("Decode: %v", err)
					return
				}
				if got := dec.(ContentDeltaBody); got.Delta != delta || got.BlockIndex != id {
					t.Errorf("decoded mismatch: got index=%d len=%d", got.BlockIndex, len(got.Delta))
					return
				}
				if _, _, err := DecodeLenient(raw); err != nil {
					t.Errorf("DecodeLenient: %v", err)
					return
				}
			}
		}(g)
	}
	wg.Wait()
}

func TestControlResponsePendingPromptsEmptySlicePreserved(t *testing.T) {
	emptyRaw, err := EncodeFrame(Header{Harness: HarnessAgy, SessionID: "s1"}, ControlResponseBody{
		RequestID:      "init-1",
		OK:             true,
		PendingPrompts: []json.RawMessage{},
	})
	if err != nil {
		t.Fatalf("EncodeFrame empty PendingPrompts: %v", err)
	}
	if !bytes.Contains(emptyRaw, []byte(`"pending_prompts":[]`)) {
		t.Fatalf("empty PendingPrompts slice must encode as []: %s", string(emptyRaw))
	}
	_, decEmpty, err := Decode(emptyRaw)
	if err != nil {
		t.Fatalf("Decode empty PendingPrompts: %v", err)
	}
	respEmpty := decEmpty.(ControlResponseBody)
	if respEmpty.PendingPrompts == nil || len(respEmpty.PendingPrompts) != 0 {
		t.Fatalf("decoded PendingPrompts = %#v, want non-nil empty slice", respEmpty.PendingPrompts)
	}

	nilRaw, err := EncodeFrame(Header{Harness: HarnessAgy, SessionID: "s1"}, ControlResponseBody{
		RequestID: "ctrl-1",
		OK:        true,
	})
	if err != nil {
		t.Fatalf("EncodeFrame nil PendingPrompts: %v", err)
	}
	if bytes.Contains(nilRaw, []byte(`"pending_prompts"`)) {
		t.Fatalf("nil PendingPrompts must be omitted: %s", string(nilRaw))
	}
	_, decNil, err := Decode(nilRaw)
	if err != nil {
		t.Fatalf("Decode nil PendingPrompts: %v", err)
	}
	if got := decNil.(ControlResponseBody).PendingPrompts; got != nil {
		t.Fatalf("decoded nil PendingPrompts = %#v, want nil", got)
	}
}

func TestNextSuggestionControlRoundTrip(t *testing.T) {
	req := ControlRequestBody{
		RequestID: "ns-1",
		Action:    ControlGenerateNextSuggestion,
		TurnID:    "turn-42",
	}
	rawReq, err := EncodeFrame(Header{Harness: HarnessCodex, SessionID: "th-1", Seq: 1}, req)
	if err != nil {
		t.Fatalf("EncodeFrame generate request: %v", err)
	}
	_, decReq, err := Decode(rawReq)
	if err != nil {
		t.Fatalf("Decode generate request: %v", err)
	}
	if !reflect.DeepEqual(decReq, req) {
		t.Fatalf("generate request mismatch:\ngot:  %+v\nwant: %+v", decReq, req)
	}

	cancelReq := ControlRequestBody{
		RequestID: "ns-2",
		Action:    ControlCancelNextSuggestion,
	}
	rawCancel, err := EncodeFrame(Header{Harness: HarnessCodex, SessionID: "th-1", Seq: 2}, cancelReq)
	if err != nil {
		t.Fatalf("EncodeFrame cancel request: %v", err)
	}
	_, decCancel, err := Decode(rawCancel)
	if err != nil {
		t.Fatalf("Decode cancel request: %v", err)
	}
	if !reflect.DeepEqual(decCancel, cancelReq) {
		t.Fatalf("cancel request mismatch:\ngot:  %+v\nwant: %+v", decCancel, cancelReq)
	}

	resPayload, err := MarshalControlResult(NextSuggestionResult{Suggestion: "Run go test"})
	if err != nil {
		t.Fatalf("MarshalControlResult: %v", err)
	}
	resp := ControlResponseBody{RequestID: "ns-1", OK: true, Result: resPayload}
	rawResp, err := EncodeFrame(Header{Harness: HarnessCodex, SessionID: "th-1", Seq: 3}, resp)
	if err != nil {
		t.Fatalf("EncodeFrame response: %v", err)
	}
	_, decResp, err := Decode(rawResp)
	if err != nil {
		t.Fatalf("Decode response: %v", err)
	}
	var gotRes NextSuggestionResult
	if err := DecodeControlResult(decResp.(ControlResponseBody), &gotRes); err != nil {
		t.Fatalf("DecodeControlResult: %v", err)
	}
	if gotRes.Suggestion != "Run go test" {
		t.Fatalf("got suggestion %q, want %q", gotRes.Suggestion, "Run go test")
	}
}

func BenchmarkEncodeFrame(b *testing.B) {
	hdr := Header{Harness: HarnessAgy, SessionID: "s-bench", Seq: 100}
	body := ContentDeltaBody{MessageID: "msg-1", BlockIndex: 0, BlockKind: "text", Delta: "streaming delta payload chunk <ok>"}
	b.ReportAllocs()
	for b.Loop() {
		if _, err := EncodeFrame(hdr, body); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkDecode(b *testing.B) {
	raw, err := EncodeFrame(
		Header{Harness: HarnessAgy, SessionID: "s-bench", Seq: 100},
		ContentDeltaBody{MessageID: "msg-1", BlockIndex: 0, BlockKind: "text", Delta: "streaming delta payload chunk <ok>"},
	)
	if err != nil {
		b.Fatal(err)
	}
	b.ReportAllocs()
	for b.Loop() {
		if _, _, err := Decode(raw); err != nil {
			b.Fatal(err)
		}
	}
}
