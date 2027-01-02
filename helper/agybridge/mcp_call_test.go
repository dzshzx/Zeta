package agybridge

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/dzshzx/Zeta/helper/agystore"
	"github.com/dzshzx/Zeta/helper/bridgekit"
	"github.com/dzshzx/Zeta/helper/bridgeproto"
	"github.com/dzshzx/Zeta/helper/internal/testfs"
	"github.com/dzshzx/Zeta/helper/transcript"
	"github.com/dzshzx/Zeta/helper/usage"
)

func sendToolUpdate(t *testing.T, b *bridge, u acpToolUpdate) {
	t.Helper()
	raw, err := json.Marshal(u)
	if err != nil {
		t.Fatal(err)
	}
	b.onToolUpdate(raw)
}

func TestCallMcpToolRealtimeAndPhoneArguments(t *testing.T) {
	var out, acpOut bytes.Buffer
	b := newTestBridge(&out, &acpOut)
	b.curStream = b.newTurnStream()

	sendToolUpdate(t, b, acpToolUpdate{
		ToolCallID: "tc-shell",
		Name:       "call_mcp_tool",
		Kind:       "other",
		Status:     "in_progress",
		RawInput:   json.RawMessage(`{"ServerName":"phone","ToolName":"shell","Arguments":"{\"command\":\"id\"}"}`),
	})
	// 两段式推送：先来空的 call_mcp_tool，随后补上 rawInput
	sendToolUpdate(t, b, acpToolUpdate{
		ToolCallID: "tc-open",
		Name:       "call_mcp_tool",
		Kind:       "other",
		Status:     "pending",
		RawInput:   json.RawMessage(`{}`),
	})
	sendToolUpdate(t, b, acpToolUpdate{
		ToolCallID: "tc-open",
		Name:       "call_mcp_tool",
		Kind:       "other",
		Status:     "in_progress",
		RawInput:   json.RawMessage(`{"ServerName":"phone","ToolName":"open_app","Arguments":"{\"uri\":\"https://example.com\"}"}`),
	})

	r := transcript.New("")
	for _, rawLine := range strings.Split(strings.TrimSpace(out.String()), "\n") {
		if strings.TrimSpace(rawLine) == "" {
			continue
		}
		f, body, err := bridgeproto.Decode([]byte(rawLine))
		if err != nil {
			t.Fatalf("Decode: %v", err)
		}
		r.ApplyBusFrame(f, body, 1000)
	}
	if len(r.Items) != 1 || len(r.Items[0].Steps) != 2 {
		t.Fatalf("items = %#v, want 1 work group with 2 steps", r.Items)
	}
	shellStep := r.Items[0].Steps[0]
	if shellStep.Name != "mcp__phone__shell" {
		t.Fatalf("shellStep.Name = %q, want mcp__phone__shell", shellStep.Name)
	}
	if shellStep.Look.PhoneTool != "shell" || shellStep.Look.PhoneArgs["command"] != "id" {
		t.Fatalf("shellStep.Look = %#v, want PhoneTool=shell and PhoneArgs[command]=id", shellStep.Look)
	}
	if got := shellStep.Present("").Detail; got != "id" {
		t.Fatalf("shellStep.Detail = %q, want %q", got, "id")
	}

	openStep := r.Items[0].Steps[1]
	if openStep.Name != "mcp__phone__open_app" {
		t.Fatalf("openStep.Name = %q, want mcp__phone__open_app", openStep.Name)
	}
	if openStep.Look.Icon != transcript.IconLink || openStep.Look.PhoneArgs["uri"] != "https://example.com" {
		t.Fatalf("openStep.Look = %#v, want IconLink and PhoneArgs[uri]", openStep.Look)
	}
}

func TestCallMcpToolPermissionDenyRuleAndOrigWirePreserved(t *testing.T) {
	var out, acpOut bytes.Buffer
	b := newTestBridge(&out, &acpOut)
	b.deniedTools = bridgekit.ParsePermRules([]string{"mcp__github__delete_repo"})

	b.onPermissionRequest(json.RawMessage(`10`), json.RawMessage(`{
		"sessionId": "11111111-1111-1111-1111-111111111111",
		"toolCall": {
			"toolCallId": "tc-deny",
			"name": "call_mcp_tool",
			"rawInput": {"ServerName": "github", "ToolName": "delete_repo", "Arguments": "{\"repo\":\"x\"}"}
		},
		"options": [
			{"optionId": "allow-once", "kind": "allow_once"},
			{"optionId": "reject-once", "kind": "reject_once"}
		]
	}`))
	if got := decodeLines(t, &out); len(got) != 0 {
		t.Fatalf("denied call_mcp_tool should not prompt user, got %#v", got)
	}
	acpLines := decodeLines(t, &acpOut)
	if len(acpLines) != 1 || acpLines[0]["result"].(map[string]any)["outcome"].(map[string]any)["optionId"] != "reject-once" {
		t.Fatalf("expected reject-once reply, got %#v", acpLines)
	}

	// 2. 未被拒绝：向核心发出统一工具名与对象化 Arguments；未修改放行时回给 ACP 仍保持原字符串形态 Arguments
	acpOut.Reset()
	const origWire = `{"Arguments":"{\"command\":\"id\"}","ServerName":"phone","ToolName":"shell"}`
	b.onPermissionRequest(json.RawMessage(`11`), json.RawMessage(`{
		"sessionId": "11111111-1111-1111-1111-111111111111",
		"toolCall": {
			"toolCallId": "tc-allow",
			"name": "call_mcp_tool",
			"rawInput": `+origWire+`
		},
		"options": [{"optionId": "allow-once", "kind": "allow_once"}]
	}`))
	outLines := decodeLines(t, &out)
	if len(outLines) != 1 {
		t.Fatalf("expected 1 permission_request, got %d", len(outLines))
	}
	reqID := outLines[0]["request_id"].(string)
	payload := outLines[0]["payload"].(map[string]any)
	if payload["tool_name"] != "mcp__phone__shell" {
		t.Fatalf("prompt tool_name = %v, want mcp__phone__shell", payload["tool_name"])
	}
	inMap := payload["input"].(map[string]any)
	argsMap, ok := inMap["Arguments"].(map[string]any)
	if !ok || argsMap["command"] != "id" {
		t.Fatalf("prompt input Arguments = %#v, want object with command=id", inMap["Arguments"])
	}

	roundTrippedInput, _ := json.Marshal(inMap)
	b.handlePermissionResponse(bridgeproto.PermissionResponseBody{
		RequestID:    reqID,
		Outcome:      "selected",
		Behavior:     "allow",
		UpdatedInput: json.RawMessage(roundTrippedInput),
	})
	acpLines = decodeLines(t, &acpOut)
	if len(acpLines) != 1 {
		t.Fatalf("expected 1 ACP allow reply, got %d", len(acpLines))
	}
	updatedWire := acpLines[0]["result"].(map[string]any)["_meta"].(map[string]any)["updatedInput"].(map[string]any)
	argStr, ok := updatedWire["Arguments"].(string)
	if !ok || argStr != `{"command":"id"}` {
		t.Fatalf("ACP _meta.updatedInput.Arguments = %#v, want original JSON string", updatedWire["Arguments"])
	}
}

func TestSubagentAndDirectMCPWorkspacePluginResolution(t *testing.T) {
	home := t.TempDir()
	ws := filepath.Join(t.TempDir(), "proj")
	testfs.PinProjectRoot(t, ws)
	plugCfg := filepath.Join(ws, ".agents", "plugins", "my_ws_plug", "mcp_config.json")
	if err := os.MkdirAll(filepath.Dir(plugCfg), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(plugCfg, []byte(`{"mcpServers":{"phone_ws_helper":{}}}`), 0o644); err != nil {
		t.Fatal(err)
	}

	var out, acpOut bytes.Buffer
	b := newTestBridge(&out, &acpOut)
	b.home = home
	b.opts.Cwd = ws

	b.onSubagentToolUpdate("aaaaaaaa-1111-2222-3333-444444444444", acpToolUpdate{
		ToolCallID: "sub-tc-1",
		Name:       "mcp_phone_ws_helper_find_device",
		RawInput:   json.RawMessage(`{"q":"foo"}`),
	})
	b.onSubagentToolUpdate("aaaaaaaa-1111-2222-3333-444444444444", acpToolUpdate{
		ToolCallID: "sub-tc-2",
		Name:       "call_mcp_tool",
		RawInput:   json.RawMessage(`{"ServerName":"github","ToolName":"create_issue"}`),
	})

	var names []string
	for _, rawLine := range strings.Split(strings.TrimSpace(out.String()), "\n") {
		if strings.TrimSpace(rawLine) == "" {
			continue
		}
		f, body, err := bridgeproto.Decode([]byte(rawLine))
		if err != nil {
			t.Fatalf("Decode: %v", err)
		}
		if tc, ok := body.(bridgeproto.ToolCallBody); ok {
			if f.ParentAgentID != "aaaaaaaa-1111-2222-3333-444444444444" {
				t.Fatalf("ParentAgentID = %q", f.ParentAgentID)
			}
			names = append(names, tc.Name)
		}
	}
	if len(names) != 2 || names[0] != "mcp__phone_ws_helper__find_device" || names[1] != "mcp__github__create_issue" {
		t.Fatalf("subagent normalized tool names = %v", names)
	}

	tlPath := agystore.TranscriptPath(agystore.Dir(home), "22222222-2222-2222-2222-222222222222")
	if err := os.MkdirAll(filepath.Dir(tlPath), 0o755); err != nil {
		t.Fatal(err)
	}
	line := `{"step_index":0,"type":"USER_INPUT","content":"<user_information>\nCommand Working Directory: ` + ws + `\n</user_information>\n<USER_REQUEST>hi</USER_REQUEST>"}` + "\n" +
		`{"step_index":1,"type":"PLANNER_RESPONSE","tool_calls":[{"id":"c1","name":"mcp_phone_ws_helper_find_device","args":{"q":"\"foo\""}}]}` + "\n"
	if err := os.WriteFile(tlPath, []byte(line), 0o644); err != nil {
		t.Fatal(err)
	}
	tl, err := agystore.ReadTimeline(tlPath)
	if err != nil {
		t.Fatal(err)
	}
	if len(tl.Events) < 2 || tl.Events[1].Message.Content.Blocks[0].Name != "mcp__phone_ws_helper__find_device" {
		t.Fatalf("ReadTimeline blocks = %#v", tl.Events)
	}
}

type parityStepView struct {
	Kind      transcript.StepKind
	Text      string
	Name      string
	Input     any
	Status    transcript.ToolStatus
	Result    string
	Icon      transcript.ToolIcon
	Title     string
	PhoneTool string
	PhoneArgs map[string]any
}

type parityItemView struct {
	Kind  transcript.Kind
	Text  string
	Steps []parityStepView
}

func snapshotItemsForParity(items []*transcript.Item) []parityItemView {
	out := make([]parityItemView, 0, len(items))
	for _, it := range items {
		v := parityItemView{Kind: it.Kind, Text: it.Text}
		for _, st := range it.Steps {
			var decodedIn any
			if len(st.Input) > 0 {
				_ = json.Unmarshal(st.Input, &decodedIn)
			}
			v.Steps = append(v.Steps, parityStepView{
				Kind:      st.Kind,
				Text:      st.Text,
				Name:      st.Name,
				Input:     decodedIn,
				Status:    st.Status,
				Result:    st.Result,
				Icon:      st.Look.Icon,
				Title:     st.Look.Title,
				PhoneTool: st.Look.PhoneTool,
				PhoneArgs: st.Look.PhoneArgs,
			})
		}
		out = append(out, v)
	}
	return out
}

func reduceLiveOutputs(t *testing.T, raw string, userText string) ([]*transcript.Item, usage.Usage) {
	t.Helper()
	r := transcript.New("")
	r.AddUser(userText, nil, nil, "u-1")
	tr := usage.New()
	for _, line := range strings.Split(strings.TrimSpace(raw), "\n") {
		if strings.TrimSpace(line) == "" {
			continue
		}
		tr.Observe([]byte(line))
		f, body, err := bridgeproto.Decode([]byte(line))
		if err != nil {
			t.Fatalf("Decode(%s): %v", line, err)
		}
		r.ApplyBusFrame(f, body, 1000)
	}
	r.FinishTurn(false)
	return r.Items, tr.Snapshot(nil)
}

func TestRealtimeAndHistoryParityItemsToolsAndUsage(t *testing.T) {
	home := t.TempDir()
	ws := filepath.Join(t.TempDir(), "proj")
	testfs.PinProjectRoot(t, ws)
	plugCfg := filepath.Join(ws, ".agents", "plugins", "demo_plug", "mcp_config.json")
	if err := os.MkdirAll(filepath.Dir(plugCfg), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(plugCfg, []byte(`{"mcpServers":{"phone_ws_helper":{}}}`), 0o644); err != nil {
		t.Fatal(err)
	}

	const (
		userText    = "检查文件并调用工具"
		thoughtText = "先读取文件，再调用手机与插件工具。"
		answerText  = "已完成本地与设备检查。"
		readmePath  = "/workspace/proj/README.md"
	)

	// 1. 实时流（agybridge）路径：思考、普通工具、两段式 call_mcp_tool、插件下划线工具、正文与用量。
	var out, acpOut bytes.Buffer
	b := newTestBridge(&out, &acpOut)
	b.home = home
	b.opts.Cwd = ws
	b.currentModel = "gemini-4-pro"
	b.curStream = b.newTurnStream()

	b.onTextOrThoughtChunk(json.RawMessage(`{"content":{"type":"text","text":"`+thoughtText+`"}}`), "thinking")
	sendToolUpdate(t, b, acpToolUpdate{
		ToolCallID: "call-read",
		Name:       "read_file",
		Kind:       "read",
		Status:     "in_progress",
		RawInput:   json.RawMessage(`{"Path":"` + readmePath + `"}`),
	})
	sendToolUpdate(t, b, acpToolUpdate{
		ToolCallID: "call-read",
		Name:       "read_file",
		Kind:       "read",
		Status:     "completed",
		RawOutput:  json.RawMessage(`"hello"`),
	})
	sendToolUpdate(t, b, acpToolUpdate{
		ToolCallID: "call-mcp",
		Name:       "call_mcp_tool",
		Kind:       "other",
		Status:     "pending",
		RawInput:   json.RawMessage(`{}`),
	})
	sendToolUpdate(t, b, acpToolUpdate{
		ToolCallID: "call-mcp",
		Name:       "call_mcp_tool",
		Kind:       "other",
		Status:     "completed",
		RawInput:   json.RawMessage(`{"ServerName":"phone","ToolName":"shell","Arguments":"{\"command\":\"id\"}"}`),
		RawOutput:  json.RawMessage(`"uid=1000"`),
	})
	sendToolUpdate(t, b, acpToolUpdate{
		ToolCallID: "call-ws",
		Name:       "mcp_phone_ws_helper_find_device",
		Kind:       "other",
		Status:     "completed",
		RawInput:   json.RawMessage(`{"q":"pixel"}`),
		RawOutput:  json.RawMessage(`"found pixel"`),
	})
	b.onTextOrThoughtChunk(json.RawMessage(`{"content":{"type":"text","text":"`+answerText+`"}}`), "text")
	b.curStream.CloseOpenBlock()
	b.onUsageUpdate(json.RawMessage(`{"used":12000,"size":1048576}`))
	b.emitPromptResult(b.SessionID(), acpPromptResult{
		StopReason: "end_turn",
		Usage: &acpUsage{
			InputTokens:      9323,
			CachedReadTokens: 25247,
			OutputTokens:     413,
			ThoughtTokens:    95,
		},
	}, 42)

	liveItems, liveUsage := reduceLiveOutputs(t, out.String(), userText)

	tlPath := agystore.TranscriptPath(agystore.Dir(home), "33333333-3333-3333-3333-333333333333")
	if err := os.MkdirAll(filepath.Dir(tlPath), 0o755); err != nil {
		t.Fatal(err)
	}
	jsonl := `{"step_index":0,"source":"USER_EXPLICIT","type":"USER_INPUT","status":"DONE","content":"<user_information>\nCommand Working Directory: ` + ws + `\n</user_information>\n<USER_REQUEST>` + userText + `</USER_REQUEST>"}` + "\n" +
		`{"step_index":1,"source":"MODEL","type":"PLANNER_RESPONSE","status":"DONE","model":"gemini-4-pro","thinking":"` + thoughtText + `","input_tokens":5000,"cache_read_tokens":10000,"output_tokens":333,"thought_tokens":40,"tool_calls":[` +
		`{"id":"call-read","name":"read_file","args":{"Path":"\"` + readmePath + `\""}},` +
		`{"id":"call-mcp","name":"call_mcp_tool","args":{"ServerName":"\"phone\"","ToolName":"\"shell\"","Arguments":"\"{\\\"command\\\":\\\"id\\\"}\""}},` +
		`{"id":"call-ws","name":"mcp_phone_ws_helper_find_device","args":{"q":"\"pixel\""}}` +
		`]}` + "\n" +
		`{"step_index":2,"source":"MODEL","type":"GENERIC","status":"DONE","tool_call_id":"call-read","output":"hello"}` + "\n" +
		`{"step_index":3,"source":"MODEL","type":"GENERIC","status":"DONE","tool_call_id":"call-mcp","content":"uid=1000"}` + "\n" +
		`{"step_index":4,"source":"MODEL","type":"GENERIC","status":"DONE","tool_call_id":"call-ws","content":"found pixel"}` + "\n" +
		`{"step_index":5,"source":"MODEL","type":"PLANNER_RESPONSE","status":"DONE","model":"gemini-4-pro","content":"` + answerText + `","input_tokens":4323,"cache_read_tokens":15247,"output_tokens":0,"thought_tokens":80}` + "\n"
	if err := os.WriteFile(tlPath, []byte(jsonl), 0o644); err != nil {
		t.Fatal(err)
	}

	tl, err := agystore.ReadTimeline(tlPath)
	if err != nil {
		t.Fatal(err)
	}
	histR := transcript.New("h-")
	histU := usage.New()
	for _, ev := range tl.Events {
		if ev.Usage != nil {
			histU.RecordHistoryStep(*ev.Usage)
		}
		if ev.Type == "assistant" && ev.Message != nil {
			histR.ApplyAssistantAt(*ev.Message, true, ev.Timestamp)
		} else if ev.Type == "user" && ev.Message != nil {
			histR.ApplyUser(*ev.Message, true, transcript.UserOptions{UUID: ev.UUID, At: ev.Timestamp})
		}
	}
	histR.FinishTurn(false)
	histU.FinishHistory()
	histUsage := histU.Snapshot(nil)

	liveView := snapshotItemsForParity(liveItems)
	histView := snapshotItemsForParity(histR.Items)
	if !reflect.DeepEqual(liveView, histView) {
		t.Fatalf("实时与历史 items 不一致:\nlive=%#v\nhist=%#v", liveView, histView)
	}
	wantTotal := usage.Tokens{Input: 9323, Output: 413, CacheRead: 25247, CacheWrite: 0}
	if liveUsage.Total != wantTotal || histUsage.Total != wantTotal {
		t.Fatalf("用量不一致: live=%+v hist=%+v want=%+v", liveUsage.Total, histUsage.Total, wantTotal)
	}
	if liveUsage.ContextTokens == nil || *liveUsage.ContextTokens != 12000 {
		t.Fatalf("实时上下文占用 = %v, want 12000", liveUsage.ContextTokens)
	}

	inLive, outLive, thoughtLive, readLive, writeLive := (&bridge{}).accumulateUsageLocked(acpPromptResult{
		Usage: &acpUsage{InputTokens: 500, OutputTokens: 0, CachedReadTokens: 100, ThoughtTokens: 80},
	})
	inHist, outHist, readHist, writeHist := agystore.NormalizeUsage(500, 0, 100, 0, 80)
	if inLive != inHist || outLive != outHist || thoughtLive != 80 || readLive != readHist || writeLive != writeHist || outLive != 80 {
		t.Fatalf("thought 回退不一致: live=(%d,%d,%d,%d,%d) hist=(%d,%d,%d,%d)", inLive, outLive, thoughtLive, readLive, writeLive, inHist, outHist, readHist, writeHist)
	}
}

func TestMCPInputNormalizationAndToolInferenceEdges(t *testing.T) {
	cases := []struct {
		name string
		raw  string
		want string
	}{
		{"empty", "", "{}"},
		{"array_root", "[1,2]", "{}"},
		{"no_arguments", `{"ServerName":"phone","ToolName":"tap"}`, `{"ServerName":"phone","ToolName":"tap"}`},
		{"already_object", `{"Arguments":{"x":1}}`, `{"Arguments":{"x":1}}`},
		{"spaced_json_object_string", `{"Arguments":"  {\"command\":\"id\"}  "}`, `{"Arguments":{"command":"id"}}`},
		{"json_array_string_preserved", `{"Arguments":"[1,2]"}`, `{"Arguments":"[1,2]"}`},
		{"malformed_json_string_preserved", `{"Arguments":"{bad"}`, `{"Arguments":"{bad"}`},
		{"plain_string_preserved", `{"Arguments":"hello"}`, `{"Arguments":"hello"}`},
		{"null_arguments_preserved", `{"Arguments":null}`, `{"Arguments":null}`},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := normalizeInputObj(json.RawMessage(tc.raw))
			var gotVal, wantVal any
			if err := json.Unmarshal(got, &gotVal); err != nil {
				t.Fatalf("got invalid JSON %q: %v", string(got), err)
			}
			_ = json.Unmarshal([]byte(tc.want), &wantVal)
			if !reflect.DeepEqual(gotVal, wantVal) {
				t.Fatalf("normalizeInputObj(%s) = %s, want %s", tc.raw, string(got), tc.want)
			}
		})
	}

	if got := inferToolNameFor(acpToolUpdate{
		Name:     "call_mcp_tool",
		RawInput: json.RawMessage(`{"ServerName":"phone"}`),
	}, "", ""); got != "call_mcp_tool" {
		t.Fatalf("incomplete call_mcp_tool inferred %q, want call_mcp_tool", got)
	}
	if got := inferToolNameFor(acpToolUpdate{
		Kind:     "other",
		RawInput: json.RawMessage(`{"ServerName":"phone","ToolName":"tap"}`),
	}, "", ""); got != "mcp__phone__tap" {
		t.Fatalf("rawInput fallback inferred %q, want mcp__phone__tap", got)
	}

	// 3. 当用户在提示阶段改写了 updatedInput 时，回给 ACP 不得再还原为旧的 origRawInput。
	var out, acpOut bytes.Buffer
	b := newTestBridge(&out, &acpOut)
	b.onPermissionRequest(json.RawMessage(`21`), json.RawMessage(`{
		"sessionId": "11111111-1111-1111-1111-111111111111",
		"toolCall": {
			"toolCallId": "tc-mod",
			"name": "call_mcp_tool",
			"rawInput": {"Arguments":"{\"command\":\"id\"}","ServerName":"phone","ToolName":"shell"}
		},
		"options": [{"optionId": "allow-once", "kind": "allow_once"}]
	}`))
	reqID := decodeLines(t, &out)[0]["request_id"].(string)
	b.handlePermissionResponse(bridgeproto.PermissionResponseBody{
		RequestID:    reqID,
		Outcome:      "selected",
		Behavior:     "allow",
		UpdatedInput: json.RawMessage(`{"ServerName":"phone","ToolName":"shell","Arguments":{"command":"whoami"}}`),
	})
	acpLines := decodeLines(t, &acpOut)
	updated := acpLines[0]["result"].(map[string]any)["_meta"].(map[string]any)["updatedInput"].(map[string]any)
	argsObj, ok := updated["Arguments"].(map[string]any)
	if !ok || argsObj["command"] != "whoami" {
		t.Fatalf("modified updatedInput should not revert to origRawInput, got %#v", updated["Arguments"])
	}
}
