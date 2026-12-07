package agybridge

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/dzshzx/Zeta/helper/agystore"
	"github.com/dzshzx/Zeta/helper/transcript"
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

	lines := decodeLines(t, &out)
	r := transcript.New("")
	for _, ev := range lines {
		switch ev["type"] {
		case "stream_event":
			rawEv, err := json.Marshal(ev["event"])
			if err != nil {
				t.Fatal(err)
			}
			var se transcript.StreamEvent
			if err := json.Unmarshal(rawEv, &se); err != nil {
				t.Fatal(err)
			}
			r.ApplyStream(se, 1000)
		case "assistant":
			rawMsg, err := json.Marshal(ev["message"])
			if err != nil {
				t.Fatal(err)
			}
			var msg transcript.Message
			if err := json.Unmarshal(rawMsg, &msg); err != nil {
				t.Fatal(err)
			}
			r.ApplyAssistant(msg, false)
		}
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
	b.deniedTools = parsePermRules([]string{"mcp__github__delete_repo"})

	// 1. 被 mcp__<srv>__<tool> 规则拒绝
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
		t.Fatalf("expected 1 permission control_request, got %d", len(outLines))
	}
	reqID := outLines[0]["request_id"].(string)
	req := outLines[0]["request"].(map[string]any)
	if req["tool_name"] != "mcp__phone__shell" {
		t.Fatalf("prompt tool_name = %v, want mcp__phone__shell", req["tool_name"])
	}
	inMap := req["input"].(map[string]any)
	argsMap, ok := inMap["Arguments"].(map[string]any)
	if !ok || argsMap["command"] != "id" {
		t.Fatalf("prompt input Arguments = %#v, want object with command=id", inMap["Arguments"])
	}

	// 核心经 Prompt.Respond 回传对象化后的 updatedInput，桥应还原最初字符串线型
	roundTrippedInput, _ := json.Marshal(inMap)
	respJSON, _ := json.Marshal(map[string]any{
		"behavior":     "allow",
		"updatedInput": json.RawMessage(roundTrippedInput),
	})
	b.handlePromptResponse(reqID, respJSON)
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
	if err := os.MkdirAll(filepath.Join(ws, ".git"), 0o755); err != nil {
		t.Fatal(err)
	}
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

	lines := decodeLines(t, &out)
	var names []string
	for _, ev := range lines {
		msg, _ := ev["message"].(map[string]any)
		for _, blk := range msg["content"].([]any) {
			m := blk.(map[string]any)
			if m["type"] == "tool_use" {
				names = append(names, m["name"].(string))
			}
		}
	}
	if len(names) != 2 || names[0] != "mcp__phone_ws_helper__find_device" || names[1] != "mcp__github__create_issue" {
		t.Fatalf("subagent normalized tool names = %v", names)
	}

	// 对照历史 ReadTimeline：同一工作区插件下划线服务器名切分一致
	tlPath := filepath.Join(agystore.Dir(home), "brain", "22222222-2222-2222-2222-222222222222", ".system_generated", "logs", "transcript.jsonl")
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
