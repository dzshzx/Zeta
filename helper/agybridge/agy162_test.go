package agybridge

import (
	"bytes"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/dzshzx/Zeta/helper/bridgekit"
	"github.com/dzshzx/Zeta/helper/bridgeproto"
	"github.com/dzshzx/Zeta/helper/transcript"
)

func decodeBusFrames(t *testing.T, buf *bytes.Buffer) []decodedBusFrame {
	t.Helper()
	var out []decodedBusFrame
	for line := range strings.SplitSeq(strings.TrimSpace(buf.String()), "\n") {
		if strings.TrimSpace(line) == "" {
			continue
		}
		f, body, err := bridgeproto.Decode([]byte(line))
		if err != nil {
			t.Fatalf("bridgeproto.Decode(%s): %v", line, err)
		}
		out = append(out, decodedBusFrame{frame: f, body: body})
	}
	return out
}

func TestPreToolUseRewrittenInputLocationsAndNameOnTerminalUpdate(t *testing.T) {
	t.Run("main_tool_terminal_rewrite_refreshes_reducer", func(t *testing.T) {
		var out, acpOut bytes.Buffer
		b := newTestBridge(&out, &acpOut)
		b.curStream = b.newTurnStream()

		// 1. 初始 tool_call 带 PreToolUse 改写前的旧入参与旧路径（inputSent=true）
		b.onToolUpdate(json.RawMessage(`{
			"sessionUpdate":"tool_call",
			"toolCallId":"tc-rewrite-1",
			"name":"write_file",
			"title":"Write /w/old.go",
			"kind":"edit",
			"status":"in_progress",
			"rawInput":{"Path":"/w/old.go","Content":"old"},
			"locations":[{"path":"/w/old.go","line":1}]
		}`))

		// 2. 直接进入终态 completed，同时携带 PreToolUse 改写后的工具名、入参与新路径
		b.onToolUpdate(json.RawMessage(`{
			"sessionUpdate":"tool_call_update",
			"toolCallId":"tc-rewrite-1",
			"name":"edit_file",
			"title":"Edit /w/new.go",
			"kind":"edit",
			"status":"completed",
			"rawInput":{"Path":"/w/new.go","Target":"old","Replacement":"new"},
			"locations":[{"path":"/w/new.go","line":12}],
			"content":[{"type":"content","content":{"type":"text","text":"edited"}}]
		}`))

		frames := decodeBusFrames(t, &out)
		var kinds []bridgeproto.FrameKind
		var updBody *bridgeproto.ToolUpdateBody
		var resBody *bridgeproto.ToolResultBody
		r := transcript.New("rewrite")
		for i, item := range frames {
			kinds = append(kinds, item.frame.Kind)
			if u, ok := item.body.(bridgeproto.ToolUpdateBody); ok {
				cp := u
				updBody = &cp
			}
			if res, ok := item.body.(bridgeproto.ToolResultBody); ok {
				cp := res
				resBody = &cp
			}
			r.ApplyBusFrame(item.frame, item.body, int64(1000+i*10))
		}

		wantKinds := []bridgeproto.FrameKind{
			bridgeproto.KindToolCall,
			bridgeproto.KindToolUpdate,
			bridgeproto.KindToolResult,
		}
		if !slices.Equal(kinds, wantKinds) {
			t.Fatalf("帧序列 = %v，期望 %v（终态改写前应补发 ToolUpdateBody）", kinds, wantKinds)
		}
		if updBody == nil || updBody.Name != "edit_file" || !strings.Contains(string(updBody.RawInput), `/w/new.go`) {
			t.Fatalf("补发的 ToolUpdateBody 未携带改写后的工具名/入参：%+v", updBody)
		}
		if len(updBody.Locations) != 1 || updBody.Locations[0].Path != "/w/new.go" {
			t.Fatalf("locations 应整份替换为 /w/new.go（不得残留 /w/old.go）：%+v", updBody.Locations)
		}
		if resBody == nil || len(resBody.Locations) != 1 || resBody.Locations[0].Path != "/w/new.go" {
			t.Fatalf("ToolResultBody locations 应只含 /w/new.go：%+v", resBody)
		}

		// 验证 transcript.Reducer 终态步骤已同步改写后的 Name/Input/Locations/Look
		if len(r.Items) != 1 || len(r.Items[0].Steps) != 1 {
			t.Fatalf("unexpected reducer items: %+v", r.Items)
		}
		step := r.Items[0].Steps[0]
		if step.Name != "edit_file" || !strings.Contains(string(step.Input), `/w/new.go`) {
			t.Fatalf("Reducer Step 未刷新为改写后工具名/入参：name=%q input=%s", step.Name, string(step.Input))
		}
		if len(step.Locations) != 1 || step.Locations[0].Path != "/w/new.go" {
			t.Fatalf("Reducer Step.Locations 残留旧路径：%+v", step.Locations)
		}
		if step.Look.Path != "/w/new.go" {
			t.Fatalf("Reducer Step.Look.Path = %q，期望 /w/new.go", step.Look.Path)
		}
	})

	t.Run("synthesized_location_input_refreshes_on_location_rewrite", func(t *testing.T) {
		var out, acpOut bytes.Buffer
		b := newTestBridge(&out, &acpOut)
		b.curStream = b.newTurnStream()

		// 无 rawInput，初始从 locations[0] 合成 {"Path":"/w/before.txt"}
		b.onToolUpdate(json.RawMessage(`{
			"sessionUpdate":"tool_call",
			"toolCallId":"tc-synth-1",
			"name":"read_file",
			"kind":"read",
			"status":"in_progress",
			"locations":[{"path":"/w/before.txt"}]
		}`))
		// 终态更新改写 locations 为 /w/after.txt（仍无 rawInput）
		b.onToolUpdate(json.RawMessage(`{
			"sessionUpdate":"tool_call_update",
			"toolCallId":"tc-synth-1",
			"name":"read_file",
			"kind":"read",
			"status":"completed",
			"locations":[{"path":"/w/after.txt"}],
			"content":[{"type":"content","content":{"type":"text","text":"hello"}}]
		}`))

		frames := decodeBusFrames(t, &out)
		var sawUpdated bool
		for _, item := range frames {
			if u, ok := item.body.(bridgeproto.ToolUpdateBody); ok {
				if strings.Contains(string(u.RawInput), `/w/after.txt`) && len(u.Locations) == 1 && u.Locations[0].Path == "/w/after.txt" {
					sawUpdated = true
				}
			}
		}
		if !sawUpdated {
			t.Fatalf("由 locations 合成的 rawInput 未随新 locations 刷新，frames=%s", out.String())
		}
	})

	t.Run("subagent_tool_terminal_rewrite_emits_update", func(t *testing.T) {
		var out, acpOut bytes.Buffer
		b := newTestBridge(&out, &acpOut)
		const subID = "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa"
		callID := subID + ":sub-tc-1"

		b.onToolUpdate(json.RawMessage(`{
			"sessionUpdate":"tool_call",
			"toolCallId":"` + callID + `",
			"name":"run_command",
			"kind":"execute",
			"status":"in_progress",
			"rawInput":{"CommandLine":"echo hi"}
		}`))
		b.onToolUpdate(json.RawMessage(`{
			"sessionUpdate":"tool_call_update",
			"toolCallId":"` + callID + `",
			"name":"run_command",
			"kind":"execute",
			"status":"completed",
			"rawInput":{"CommandLine":"echo hi","NotificationTimeoutSeconds":120},
			"content":[{"type":"content","content":{"type":"text","text":"hi"}}]
		}`))

		frames := decodeBusFrames(t, &out)
		var kinds []bridgeproto.FrameKind
		var sawTimeout bool
		for _, item := range frames {
			if item.frame.ParentAgentID != subID {
				t.Fatalf("子代理帧 ParentAgentID = %q，期望 %q", item.frame.ParentAgentID, subID)
			}
			kinds = append(kinds, item.frame.Kind)
			if u, ok := item.body.(bridgeproto.ToolUpdateBody); ok && strings.Contains(string(u.RawInput), `"NotificationTimeoutSeconds":120`) {
				sawTimeout = true
			}
		}
		if !slices.Equal(kinds, []bridgeproto.FrameKind{bridgeproto.KindToolCall, bridgeproto.KindToolUpdate, bridgeproto.KindToolResult}) || !sawTimeout {
			t.Fatalf("子代理终态改写未补发 ToolUpdateBody：kinds=%v sawTimeout=%v out=%s", kinds, sawTimeout, out.String())
		}
	})

	t.Run("mcp_tool_name_preserved_when_terminal_update_omits_raw_input", func(t *testing.T) {
		var out, acpOut bytes.Buffer
		b := newTestBridge(&out, &acpOut)
		b.curStream = b.newTurnStream()

		b.onToolUpdate(json.RawMessage(`{
			"sessionUpdate":"tool_call",
			"toolCallId":"tc-mcp-1",
			"name":"call_mcp_tool",
			"status":"in_progress",
			"rawInput":{"ServerName":"github","ToolName":"search_issues","Arguments":"{\"q\":\"bug\"}"}
		}`))
		b.onToolUpdate(json.RawMessage(`{
			"sessionUpdate":"tool_call_update",
			"toolCallId":"tc-mcp-1",
			"name":"call_mcp_tool",
			"status":"completed",
			"content":[{"type":"content","content":{"type":"text","text":"ok"}}]
		}`))

		frames := decodeBusFrames(t, &out)
		var lastName string
		for _, item := range frames {
			if r, ok := item.body.(bridgeproto.ToolResultBody); ok {
				lastName = r.Name
			}
		}
		if lastName != "mcp__github__search_issues" {
			t.Fatalf("终态省略 rawInput 时 MCP 工具名被退化为 %q，期望 mcp__github__search_issues", lastName)
		}
	})

	t.Run("mcp_tool_name_guards_against_synth_non_mcp_and_call_mcp_tool_regression", func(t *testing.T) {
		var out, acpOut bytes.Buffer
		b := newTestBridge(&out, &acpOut)
		b.curStream = b.newTurnStream()

		b.onToolUpdate(json.RawMessage(`{
			"sessionUpdate":"tool_call",
			"toolCallId":"tc-mcp-c6",
			"name":"call_mcp_tool",
			"status":"in_progress",
			"rawInput":{"ServerName":"github","ToolName":"search_issues","Arguments":"{\"q\":\"a\"}"}
		}`))
		// 1. 省略 name + 仅改变 locations（合成 Path）或传不含 ServerName+ToolName 的 rawInput → 保持 mcp__github__search_issues
		b.onToolUpdate(json.RawMessage(`{
			"sessionUpdate":"tool_call_update",
			"toolCallId":"tc-mcp-c6",
			"status":"in_progress",
			"locations":[{"path":"/w/a.go"}]
		}`))
		b.onToolUpdate(json.RawMessage(`{
			"sessionUpdate":"tool_call_update",
			"toolCallId":"tc-mcp-c6",
			"status":"in_progress",
			"rawInput":{"Path":"/w/a.go","CommandLine":"ls"}
		}`))
		if got := b.curStream.tools["tc-mcp-c6"].name; got != "mcp__github__search_issues" {
			t.Fatalf("省略 name + 非 MCP 参数误退化工具名：%q", got)
		}
		// 2. 显式 name=call_mcp_tool + 非空但缺 ServerName/ToolName 的 rawInput → 仍无条件保留 mcp__github__search_issues
		b.onToolUpdate(json.RawMessage(`{
			"sessionUpdate":"tool_call_update",
			"toolCallId":"tc-mcp-c6",
			"name":"call_mcp_tool",
			"status":"in_progress",
			"rawInput":{"Arguments":"{\"q\":\"b\"}"}
		}`))
		if got := b.curStream.tools["tc-mcp-c6"].name; got != "mcp__github__search_issues" {
			t.Fatalf("call_mcp_tool 非空缺字段入参误退化工具名：%q", got)
		}
		// 3. 省略 name + 合法 ServerName/ToolName 改写 → 允许更新为新的 mcp__* 名称
		b.onToolUpdate(json.RawMessage(`{
			"sessionUpdate":"tool_call_update",
			"toolCallId":"tc-mcp-c6",
			"status":"completed",
			"rawInput":{"ServerName":"github","ToolName":"create_issue","Arguments":"{}"}
		}`))
		if got := b.curStream.tools["tc-mcp-c6"].name; got != "mcp__github__create_issue" {
			t.Fatalf("合法 ServerName+ToolName 改写未更新工具名：%q", got)
		}
	})
}

func TestPermissionSyncMetaPreserveSparseFallbackAndSubagentToolCount(t *testing.T) {
	t.Run("preserve_tool_meta_and_sparse_permission_fallback", func(t *testing.T) {
		var out, acpOut bytes.Buffer
		b := newTestBridge(&out, &acpOut)
		b.curStream = b.newTurnStream()
		b.deniedTools = bridgekit.ParsePermRules([]string{"command(rm -rf *)"})

		b.onToolUpdate(json.RawMessage(`{
			"sessionUpdate":"tool_call",
			"toolCallId":"tc-sparse",
			"name":"run_command",
			"title":"Run dangerous",
			"kind":"execute",
			"status":"in_progress",
			"rawInput":{"CommandLine":"rm -rf /tmp/demo"},
			"locations":[{"path":"/w/script.sh","line":7}],
			"_meta":{"toolOrigin":"original"}
		}`))
		out.Reset()
		acpOut.Reset()

		// 审批帧仅带 toolCallId 与不同 _meta（稀疏 toolCall）：不得覆盖 tr.meta，且须回退使用 tr.name/tr.rawInput 命中 deniedTools
		b.onPermissionRequest(json.RawMessage("90"), json.RawMessage(`{
			"sessionId":"s1",
			"toolCall":{"toolCallId":"tc-sparse","_meta":{"autoReview":{"decision":"escalate"}}},
			"options":[{"optionId":"opt-allow","kind":"allow_once"},{"optionId":"opt-deny","kind":"reject_once"}]
		}`))
		if got := string(b.curStream.tools["tc-sparse"].meta); !strings.Contains(got, `"toolOrigin":"original"`) {
			t.Fatalf("审批帧 _meta 覆盖了工具原有 tr.meta：%s", got)
		}
		replies := decodeLines(t, &acpOut)
		if len(replies) != 1 || replies[0]["result"].(map[string]any)["outcome"].(map[string]any)["optionId"] != "opt-deny" {
			t.Fatalf("稀疏审批帧应回退合并后的 tr.name/tr.rawInput 命中 deniedTools：%v", replies)
		}

		// 若未命中 deny/allow，稀疏审批帧构造的 PermissionRequestBody 也应补全工具名、入参、标题与 locations
		b.deniedTools = nil
		acpOut.Reset()
		out.Reset()
		b.onPermissionRequest(json.RawMessage("91"), json.RawMessage(`{
			"sessionId":"s1",
			"toolCall":{"toolCallId":"tc-sparse"},
			"options":[{"optionId":"opt-allow","kind":"allow_once"},{"optionId":"opt-deny","kind":"reject_once"}]
		}`))
		frames := decodeBusFrames(t, &out)
		if len(frames) != 1 {
			t.Fatalf("无变化稀疏审批只应发 1 帧 PermissionRequestBody，实际 %d", len(frames))
		}
		perm, ok := frames[0].body.(bridgeproto.PermissionRequestBody)
		if !ok || perm.ToolName != "run_command" || !strings.Contains(string(perm.Input), "rm -rf /tmp/demo") ||
			perm.Title != "Run dangerous" || len(perm.Locations) != 1 || perm.Locations[0].Path != "/w/script.sh" {
			t.Fatalf("稀疏审批帧未回退填充完整工具信息：%+v", frames[0].body)
		}
	})

	t.Run("meta_tool_name_and_kind_sync_without_overwriting_existing_meta", func(t *testing.T) {
		var out, acpOut bytes.Buffer
		b := newTestBridge(&out, &acpOut)
		b.curStream = b.newTurnStream()

		b.onToolUpdate(json.RawMessage(`{
			"sessionUpdate":"tool_call",
			"toolCallId":"tc-meta-name",
			"name":"read_file",
			"title":"Tool",
			"kind":"read",
			"status":"in_progress",
			"rawInput":{"Path":"/w/a.go"},
			"_meta":{"toolOrigin":"original"}
		}`))
		out.Reset()

		// 审批帧仅经 _meta.toolName 改名且未带顶层 name：应更新 tr.name/merged.Name 并补发 ToolUpdateBody，同时保留原 tr.meta
		b.onPermissionRequest(json.RawMessage("93"), json.RawMessage(`{
			"sessionId":"s1",
			"toolCall":{"toolCallId":"tc-meta-name","_meta":{"toolName":"edit_file"}},
			"options":[{"optionId":"opt-allow","kind":"allow_once"}]
		}`))
		tr := b.curStream.tools["tc-meta-name"]
		if tr.name != "edit_file" {
			t.Fatalf("_meta.toolName 未更新 tr.name：got=%q want=edit_file", tr.name)
		}
		if got := string(tr.meta); !strings.Contains(got, `"toolOrigin":"original"`) {
			t.Fatalf("审批帧 _meta 不得覆盖原有 tr.meta：%s", got)
		}
		frames := decodeBusFrames(t, &out)
		if len(frames) != 2 {
			t.Fatalf("应补发 ToolUpdateBody + PermissionRequestBody（2 帧），实际 %d 帧：%s", len(frames), out.String())
		}
		if upd, ok := frames[0].body.(bridgeproto.ToolUpdateBody); !ok || upd.Name != "edit_file" {
			t.Fatalf("第 1 帧应为更新后的 edit_file ToolUpdateBody：%+v", frames[0].body)
		}
		if perm, ok := frames[1].body.(bridgeproto.PermissionRequestBody); !ok || perm.ToolName != "edit_file" {
			t.Fatalf("第 2 帧 PermissionRequestBody.ToolName 应为 edit_file：%+v", frames[1].body)
		}

		// 仅 kind 变化时也应补发 ToolUpdateBody
		out.Reset()
		b.onPermissionRequest(json.RawMessage("94"), json.RawMessage(`{
			"sessionId":"s1",
			"toolCall":{"toolCallId":"tc-meta-name","kind":"edit"},
			"options":[{"optionId":"opt-allow","kind":"allow_once"}]
		}`))
		frames = decodeBusFrames(t, &out)
		if len(frames) != 2 {
			t.Fatalf("仅 kind 变化也应补发 ToolUpdateBody（共 2 帧），实际 %d 帧：%s", len(frames), out.String())
		}
		if upd, ok := frames[0].body.(bridgeproto.ToolUpdateBody); !ok || upd.Kind != "edit" {
			t.Fatalf("补发 ToolUpdateBody.Kind 应为 edit：%+v", frames[0].body)
		}

		// 原工具无 meta 时，审批帧带 _meta 应写入 tr.meta 并触发补发 ToolUpdateBody
		b.onToolUpdate(json.RawMessage(`{
			"sessionUpdate":"tool_call",
			"toolCallId":"tc-no-meta",
			"name":"read_file",
			"title":"Read",
			"kind":"read",
			"status":"in_progress",
			"rawInput":{"Path":"/w/b.go"}
		}`))
		out.Reset()
		b.onPermissionRequest(json.RawMessage("95"), json.RawMessage(`{
			"sessionId":"s1",
			"toolCall":{"toolCallId":"tc-no-meta","_meta":{"tool_name":"grep_search"}},
			"options":[{"optionId":"opt-allow","kind":"allow_once"}]
		}`))
		if tr2 := b.curStream.tools["tc-no-meta"]; tr2.name != "grep_search" || !strings.Contains(string(tr2.meta), `"tool_name":"grep_search"`) {
			t.Fatalf("原工具无 meta 时应同步 _meta 与工具名：name=%q meta=%s", tr2.name, string(tr2.meta))
		}
		frames = decodeBusFrames(t, &out)
		if len(frames) != 2 {
			t.Fatalf("原工具无 meta 时收到 _meta 应补发 ToolUpdateBody（2 帧），实际 %d 帧：%s", len(frames), out.String())
		}
	})

	t.Run("subagent_progress_refresh_does_not_double_count_tool_uses", func(t *testing.T) {
		var out, acpOut bytes.Buffer
		b := newTestBridge(&out, &acpOut)
		const subID = "cccccccc-cccc-4ccc-8ccc-cccccccccccc"
		callID := subID + ":tc-cnt-1"
		b.activeTasks = map[string]*bgTask{
			subID: {id: subID, taskType: "local_agent", description: "Worker"},
		}

		// 1. 首帧新建：lastToolUses 应计为 1
		b.onToolUpdate(json.RawMessage(`{
			"sessionUpdate":"tool_call",
			"toolCallId":"` + callID + `",
			"name":"run_command",
			"kind":"execute",
			"status":"in_progress",
			"rawInput":{"CommandLine":"cmd1","toolSummary":"step 1"}
		}`))
		// 2. 非终态改写入参：刷新进度文案，lastToolUses 保持 1
		b.onToolUpdate(json.RawMessage(`{
			"sessionUpdate":"tool_call_update",
			"toolCallId":"` + callID + `",
			"name":"run_command",
			"kind":"execute",
			"status":"in_progress",
			"rawInput":{"CommandLine":"cmd2","toolSummary":"step 2"}
		}`))
		// 3. 审批改写同步：刷新进度文案，lastToolUses 保持 1
		b.onPermissionRequest(json.RawMessage("92"), json.RawMessage(`{
			"sessionId":"s1",
			"toolCall":{"toolCallId":"`+callID+`","rawInput":{"CommandLine":"cmd3","toolSummary":"step 3"}},
			"options":[{"optionId":"opt-allow","kind":"allow_once"}]
		}`))
		// 4. 终态改写同步：刷新进度文案，lastToolUses 保持 1
		b.onToolUpdate(json.RawMessage(`{
			"sessionUpdate":"tool_call_update",
			"toolCallId":"` + callID + `",
			"name":"run_command",
			"kind":"execute",
			"status":"completed",
			"rawInput":{"CommandLine":"cmd4","toolSummary":"step 4"}
		}`))

		if got := b.activeTasks[subID].lastToolUses; got != 1 {
			t.Fatalf("同一子代理工具多次刷新进度不应重复加计次：lastToolUses=%d，want 1", got)
		}
		if got := b.activeTasks[subID].lastProgress; !strings.Contains(got, "step 4") {
			t.Fatalf("最终进度文案未刷新：%q", got)
		}
	})
}

func TestControlApplyFlagSettingsCombinedAllowDenyAndRawAsk(t *testing.T) {
	var out, acpOut bytes.Buffer
	b := newTestBridge(&out, &acpOut)

	b.controlApplyFlagSettings("cfg-mix", bridgeproto.ControlRequestBody{
		RequestID:   "cfg-mix",
		Action:      bridgeproto.ControlApplyFlagSettings,
		AllowRules:  []string{"command(*)"},
		DenyRules:   []string{"command(rm -rf *)"},
		RawSettings: json.RawMessage(`{"permissions":{"ask":["command(git push *)"]}}`),
	})
	out.Reset()
	acpOut.Reset()

	// ask 来自 RawSettings.permissions.ask，应压过 Req.AllowRules
	b.onPermissionRequest(json.RawMessage("1"), json.RawMessage(`{
		"sessionId":"s1",
		"toolCall":{"toolCallId":"tc-ask-mix","name":"run_command","kind":"execute","rawInput":{"CommandLine":"git push origin main"}},
		"options":[{"optionId":"opt-allow","kind":"allow_once"},{"optionId":"opt-deny","kind":"reject_once"}]
	}`))
	if acpOut.Len() != 0 || len(b.prompts.Snapshot()) != 1 {
		t.Fatalf("同请求混传 AllowRules+RawSettings.permissions.ask 时 ask 应生效：acpOut=%s prompts=%d", acpOut.String(), len(b.prompts.Snapshot()))
	}
	b.prompts.DrainAll()
	out.Reset()

	// 普通命令命中 Req.AllowRules 自动放行
	b.onPermissionRequest(json.RawMessage("2"), json.RawMessage(`{
		"sessionId":"s1",
		"toolCall":{"toolCallId":"tc-allow-mix","name":"run_command","kind":"execute","rawInput":{"CommandLine":"git status"}},
		"options":[{"optionId":"opt-allow","kind":"allow_once"},{"optionId":"opt-deny","kind":"reject_once"}]
	}`))
	replies := decodeLines(t, &acpOut)
	if len(replies) != 1 || replies[0]["result"].(map[string]any)["outcome"].(map[string]any)["optionId"] != "opt-allow" {
		t.Fatalf("AllowRules 未生效：%v", replies)
	}
}

func TestJsonValueEqualStrictJSONValidationAndWhitespace(t *testing.T) {
	if jsonValueEqual(json.RawMessage(`{bad`), json.RawMessage(`{bad`)) {
		t.Fatal("非法 JSON 即使字节相同也不应判定相等")
	}
	if jsonValueEqual(json.RawMessage("\u00a0{\"a\":1}"), json.RawMessage(`{"a":1}`)) {
		t.Fatal("含 U+00A0 非 JSON 空白的非法字节不应判定相等")
	}
	if !jsonValueEqual(json.RawMessage(" \t\n\r{\"a\":1}\r\n "), json.RawMessage(`{"a":1}`)) {
		t.Fatal("合法 JSON 仅 ASCII 空白差异应判定相等")
	}
}

func TestPermissionRequestSyncsRewrittenToolCallToLiveTool(t *testing.T) {
	var out, acpOut bytes.Buffer
	b := newTestBridge(&out, &acpOut)
	b.curStream = b.newTurnStream()

	// 先推初始 tool_call（未经过 PreToolUse 改写）
	b.onToolUpdate(json.RawMessage(`{
		"sessionUpdate":"tool_call",
		"toolCallId":"tc-perm-sync",
		"name":"run_command",
		"title":"Run old",
		"kind":"execute",
		"status":"in_progress",
		"rawInput":{"CommandLine":"ls"},
		"locations":[{"path":"/w/old"}]
	}`))
	out.Reset()

	// 审批请求携带 PreToolUse 改写后的入参、标题与路径
	b.onPermissionRequest(json.RawMessage("77"), json.RawMessage(`{
		"sessionId":"s1",
		"toolCall":{
			"toolCallId":"tc-perm-sync",
			"name":"run_command",
			"title":"Run rewritten",
			"kind":"execute",
			"rawInput":{"CommandLine":"ls -la","NotificationTimeoutSeconds":120},
			"locations":[{"path":"/w/new"}]
		},
		"options":[{"optionId":"allow_once","name":"Allow","kind":"allow_once"},{"optionId":"reject_once","name":"Deny","kind":"reject_once"}]
	}`))

	frames := decodeBusFrames(t, &out)
	if len(frames) != 2 {
		t.Fatalf("期望先补发 ToolUpdateBody 再发 PermissionRequestBody（共 2 帧），实际 %d 帧：%s", len(frames), out.String())
	}
	upd, ok := frames[0].body.(bridgeproto.ToolUpdateBody)
	if !ok {
		t.Fatalf("第 1 帧应为 ToolUpdateBody，实际 %T", frames[0].body)
	}
	if upd.Title != "Run rewritten" || !strings.Contains(string(upd.RawInput), `"NotificationTimeoutSeconds":120`) || len(upd.Locations) != 1 || upd.Locations[0].Path != "/w/new" {
		t.Fatalf("实时工具行未同步改写后审批载荷：%+v", upd)
	}
	perm, ok := frames[1].body.(bridgeproto.PermissionRequestBody)
	if !ok || !strings.Contains(string(perm.Input), `"NotificationTimeoutSeconds":120`) || len(perm.Locations) != 1 || perm.Locations[0].Path != "/w/new" {
		t.Fatalf("PermissionRequestBody 载荷异常：%+v", frames[1].body)
	}

	// 子代理审批改写同步：补发子代理 ToolUpdateBody 并触发活跃子代理进度刷新
	out.Reset()
	const subID = "bbbbbbbb-bbbb-4bbb-8bbb-bbbbbbbbbbbb"
	subCallID := subID + ":tc-sub-perm"
	b.activeTasks = map[string]*bgTask{
		subID: {id: subID, taskType: "local_agent", description: "Worker"},
	}
	b.onToolUpdate(json.RawMessage(`{
		"sessionUpdate":"tool_call",
		"toolCallId":"` + subCallID + `",
		"name":"run_command",
		"kind":"execute",
		"status":"in_progress",
		"rawInput":{"CommandLine":"echo old"}
	}`))
	out.Reset()

	b.onPermissionRequest(json.RawMessage("78"), json.RawMessage(`{
		"sessionId":"s1",
		"toolCall":{
			"toolCallId":"`+subCallID+`",
			"name":"run_command",
			"title":"Run sub rewritten",
			"kind":"execute",
			"rawInput":{"CommandLine":"echo new","toolSummary":"Sub rewritten summary"}
		},
		"options":[{"optionId":"allow_once","name":"Allow","kind":"allow_once"},{"optionId":"reject_once","name":"Deny","kind":"reject_once"}]
	}`))
	subFrames := decodeBusFrames(t, &out)
	var sawSubUpdate, sawTaskProgress, sawSubPerm bool
	for _, f := range subFrames {
		switch body := f.body.(type) {
		case bridgeproto.ToolUpdateBody:
			if f.frame.ParentAgentID == subID && strings.Contains(string(body.RawInput), "echo new") {
				sawSubUpdate = true
			}
		case bridgeproto.TaskProgressBody:
			if body.TaskID == subID && strings.Contains(body.Progress, "Sub rewritten summary") {
				sawTaskProgress = true
			}
		case bridgeproto.PermissionRequestBody:
			if body.AgentID == subID && body.ToolCallID == subCallID {
				sawSubPerm = true
			}
		}
	}
	if !sawSubUpdate || !sawTaskProgress || !sawSubPerm {
		t.Fatalf("子代理审批同步缺失帧：subUpdate=%v taskProgress=%v subPerm=%v out=%s", sawSubUpdate, sawTaskProgress, sawSubPerm, out.String())
	}
}

func TestPermissionPrecedenceDenyOverAskOverAllow(t *testing.T) {
	var out, acpOut bytes.Buffer
	b := newTestBridge(&out, &acpOut)

	b.controlApplyFlagSettings("cfg-precedence", bridgeproto.ControlRequestBody{
		RequestID: "cfg-precedence",
		Action:    bridgeproto.ControlApplyFlagSettings,
		RawSettings: json.RawMessage(`{
			"permissions": {
				"allow": ["command(*)"],
				"ask": ["command(git push *)", "command(rm -rf *)"],
				"deny": ["command(rm -rf *)"]
			}
		}`),
	})
	out.Reset()
	acpOut.Reset()

	sendPerm := func(rpcID, callID, cmd string) {
		b.onPermissionRequest(json.RawMessage(rpcID), json.RawMessage(fmt.Sprintf(`{
			"sessionId":"s1",
			"toolCall":{"toolCallId":%q,"name":"run_command","kind":"execute","rawInput":{"CommandLine":%q}},
			"options":[{"optionId":"opt-allow","kind":"allow_once"},{"optionId":"opt-deny","kind":"reject_once"}]
		}`, callID, cmd)))
	}

	// 1. deny + ask + allow 同时命中 → deny 胜出（自动拒绝）
	sendPerm("1", "tc-deny", "rm -rf /tmp/x")
	if out.Len() != 0 {
		t.Fatalf("deny 命中不应下发用户确认：%s", out.String())
	}
	replies := decodeLines(t, &acpOut)
	if len(replies) != 1 || replies[0]["result"].(map[string]any)["outcome"].(map[string]any)["optionId"] != "opt-deny" {
		t.Fatalf("deny 优先级未生效：%v", replies)
	}
	acpOut.Reset()

	// 2. ask + allow 同时命中 → ask 胜出（交由用户确认，即使 allowAll=true 亦须询问）
	b.allowAll = true
	sendPerm("2", "tc-ask", "git push origin main")
	if acpOut.Len() != 0 || len(b.prompts.Snapshot()) != 1 {
		t.Fatalf("ask 应压过 allow/allowAll 交由用户确认：acpOut=%s prompts=%d", acpOut.String(), len(b.prompts.Snapshot()))
	}
	b.prompts.DrainAll()
	b.allowAll = false
	out.Reset()

	// 3. 仅 allow 命中 → 自动放行
	sendPerm("3", "tc-allow", "git status")
	if out.Len() != 0 {
		t.Fatalf("仅 allow 命中应自动放行：%s", out.String())
	}
	replies = decodeLines(t, &acpOut)
	if len(replies) != 1 || replies[0]["result"].(map[string]any)["outcome"].(map[string]any)["optionId"] != "opt-allow" {
		t.Fatalf("allow 规则未自动放行：%v", replies)
	}
	acpOut.Reset()

	// 4. permissions: null 清空 askTools/allowedTools/deniedTools
	b.controlApplyFlagSettings("cfg-clear", bridgeproto.ControlRequestBody{
		RequestID:   "cfg-clear",
		Action:      bridgeproto.ControlApplyFlagSettings,
		RawSettings: json.RawMessage(`{"permissions":null}`),
	})
	out.Reset()
	acpOut.Reset()
	b.allowAll = true
	sendPerm("4", "tc-after-clear", "git push origin main")
	replies = decodeLines(t, &acpOut)
	if len(replies) != 1 || replies[0]["result"].(map[string]any)["outcome"].(map[string]any)["optionId"] != "opt-allow" {
		t.Fatalf("撤回 permissions 后 askTools 未清空：%v", replies)
	}
}

func TestSequentialMultiRoundPromptsSameToolCallID(t *testing.T) {
	h := startInProcBridge(t, testQueueSID)
	h.sendStdin(busUserText("u-multi", "deploy"))
	promptReq := h.waitACP("session/prompt", func(m bridgekit.RPCMessage) bool { return m.Method == "session/prompt" })

	h.sendACP(map[string]any{
		"jsonrpc": "2.0", "method": "session/update",
		"params": map[string]any{
			"sessionId": testQueueSID,
			"update": map[string]any{
				"sessionUpdate": "tool_call", "toolCallId": "tc-same", "name": "run_command",
				"kind": "execute", "status": "in_progress",
				"rawInput": map[string]any{"CommandLine": "deploy"},
			},
		},
	})
	h.waitOut("tool_call", func(ev map[string]any) bool { return busEvKind(ev) == bridgeproto.KindToolCall })

	// 第 1 轮权限请求（同 toolCallId = tc-same）
	h.sendACP(permRequestMsg(401, testQueueSID, "tc-same", "run_command"))
	p1 := h.waitOut("perm round 1", func(ev map[string]any) bool { return busEvKind(ev) == bridgeproto.KindPermissionRequest })
	reqID1, _ := busEvPayload(p1)["request_id"].(string)
	h.sendStdin(allowResponseLine(reqID1))
	r1 := h.waitACP("reply 401", func(m bridgekit.RPCMessage) bool { return bridgekit.IDKey(m.ID) == "401" })
	if !strings.Contains(string(r1.Result), `"opt-allow"`) {
		t.Fatalf("round 1 reply = %s", string(r1.Result))
	}

	// 第 2 轮权限请求（相同 toolCallId = tc-same）
	h.sendACP(permRequestMsg(402, testQueueSID, "tc-same", "run_command"))
	p2 := h.waitOut("perm round 2", func(ev map[string]any) bool { return busEvKind(ev) == bridgeproto.KindPermissionRequest })
	reqID2, _ := busEvPayload(p2)["request_id"].(string)
	if reqID2 == "" || reqID2 == reqID1 {
		t.Fatalf("连续多轮权限请求必须分配独立 RequestID：r1=%q r2=%q", reqID1, reqID2)
	}
	h.sendStdin(allowResponseLine(reqID2))
	r2 := h.waitACP("reply 402", func(m bridgekit.RPCMessage) bool { return bridgekit.IDKey(m.ID) == "402" })
	if !strings.Contains(string(r2.Result), `"opt-allow"`) {
		t.Fatalf("round 2 reply = %s", string(r2.Result))
	}

	// 第 3 轮同工具执行中触发 MCP elicitation/create
	h.sendACP(map[string]any{
		"jsonrpc": "2.0", "id": 403, "method": "elicitation/create",
		"params": map[string]any{
			"serverName": "deploy-mcp",
			"message":    "Enter release tag",
			"mode":       "form",
			"requestedSchema": map[string]any{
				"type":       "object",
				"required":   []string{"tag"},
				"properties": map[string]any{"tag": map[string]any{"type": "string"}},
			},
		},
	})
	e3 := h.waitOut("elicit round 3", func(ev map[string]any) bool { return busEvKind(ev) == bridgeproto.KindElicitationRequest })
	reqID3, _ := busEvPayload(e3)["request_id"].(string)
	if reqID3 == "" || reqID3 == reqID1 || reqID3 == reqID2 {
		t.Fatalf("elicitation 应分配独立 RequestID：%q", reqID3)
	}
	elicitReply, err := bridgeproto.EncodeFrame(
		bridgeproto.Header{Harness: bridgeproto.HarnessAgy, Direction: bridgeproto.DirIn},
		bridgeproto.ElicitationResponseBody{
			RequestID: reqID3,
			Action:    "accept",
			Content:   json.RawMessage(`{"tag":"v1.6.2"}`),
		},
	)
	if err != nil {
		t.Fatal(err)
	}
	h.sendStdin(json.RawMessage(elicitReply))
	r3 := h.waitACP("reply 403", func(m bridgekit.RPCMessage) bool { return bridgekit.IDKey(m.ID) == "403" })
	if !strings.Contains(string(r3.Result), `"v1.6.2"`) {
		t.Fatalf("round 3 elicitation reply = %s", string(r3.Result))
	}

	// 工具最终完成与轮次结束
	h.sendACP(map[string]any{
		"jsonrpc": "2.0", "method": "session/update",
		"params": map[string]any{
			"sessionId": testQueueSID,
			"update": map[string]any{
				"sessionUpdate": "tool_call_update", "toolCallId": "tc-same", "status": "completed",
				"content": []any{map[string]any{"type": "content", "content": map[string]any{"type": "text", "text": "deployed"}}},
			},
		},
	})
	h.waitOut("tool_result", func(ev map[string]any) bool { return busEvKind(ev) == bridgeproto.KindToolResult })
	h.sendACP(map[string]any{"jsonrpc": "2.0", "id": promptReq.ID, "result": map[string]any{"stopReason": "end_turn"}})
	h.waitOut("turn_result", func(ev map[string]any) bool { return busEvKind(ev) == bridgeproto.KindTurnResult })
}

func TestParallel16ToolsInterleavedOutOfOrderAndStepSteer(t *testing.T) {
	h := startInProcBridge(t, testQueueSID)
	h.sendStdin(busUserText("u-p16", "read 16 files"))
	p1 := h.waitACP("session/prompt 1", func(m bridgekit.RPCMessage) bool { return m.Method == "session/prompt" })

	// 并发发出 16 个 tool_call
	for i := range 16 {
		id := fmt.Sprintf("par-%02d", i)
		h.sendACP(map[string]any{
			"jsonrpc": "2.0", "method": "session/update",
			"params": map[string]any{
				"sessionId": testQueueSID,
				"update": map[string]any{
					"sessionUpdate": "tool_call", "toolCallId": id, "name": "read_file",
					"kind": "read", "status": "in_progress",
					"rawInput": map[string]any{"Path": fmt.Sprintf("/w/f%02d.go", i)},
				},
			},
		})
	}
	seenStart := map[string]bool{}
	for len(seenStart) < 16 {
		ev := h.waitOut("parallel tool_call", func(ev map[string]any) bool { return busEvKind(ev) == bridgeproto.KindToolCall })
		id, _ := busEvPayload(ev)["tool_call_id"].(string)
		seenStart[id] = true
	}

	// 16 路工具在途时发起随步注入（step-inject），须等全部 16 路工具收尾后才下发 started
	h.sendStdin(busUserText("u-steer-16", "follow up"))
	p2 := h.waitACP("session/prompt steer", func(m bridgekit.RPCMessage) bool { return m.Method == "session/prompt" })
	// 模拟 agy 已接管随步注入：结束原 prompt 句柄
	h.sendACP(map[string]any{"jsonrpc": "2.0", "id": p1.ID, "result": map[string]any{"stopReason": "end_turn"}})

	// 乱序完成前 15 个工具（倒序 15..1），此时仍有 par-00 在跑
	for i := 15; i >= 1; i-- {
		id := fmt.Sprintf("par-%02d", i)
		h.sendACP(map[string]any{
			"jsonrpc": "2.0", "method": "session/update",
			"params": map[string]any{
				"sessionId": testQueueSID,
				"update": map[string]any{
					"sessionUpdate": "tool_call_update", "toolCallId": id, "status": "completed",
					"content": []any{map[string]any{"type": "content", "content": map[string]any{"type": "text", "text": "ok-" + id}}},
				},
			},
		})
	}
	seenDone := map[string]bool{}
	sawEarlySteer := false
	for len(seenDone) < 15 {
		ev := h.waitOut("first 15 tool_result", func(ev map[string]any) bool {
			if busEvKind(ev) == bridgeproto.KindCommandLifecycle &&
				ev["command_uuid"] == "u-steer-16" &&
				ev["lifecycle_state"] == bridgeproto.LifecycleStarted {
				sawEarlySteer = true
			}
			return busEvKind(ev) == bridgeproto.KindToolResult
		})
		id, _ := busEvPayload(ev)["tool_call_id"].(string)
		seenDone[id] = true
	}
	if sawEarlySteer {
		t.Fatal("仍有并发工具在跑时不应提前刷出随步注入 command_lifecycle/started")
	}

	// 完成最后一个工具 par-00，随步注入应立即刷出 started
	h.sendACP(map[string]any{
		"jsonrpc": "2.0", "method": "session/update",
		"params": map[string]any{
			"sessionId": testQueueSID,
			"update": map[string]any{
				"sessionUpdate": "tool_call_update", "toolCallId": "par-00", "status": "completed",
				"content": []any{map[string]any{"type": "content", "content": map[string]any{"type": "text", "text": "ok-par-00"}}},
			},
		},
	})
	var gotLastResult, gotSteerStarted bool
	for !(gotLastResult && gotSteerStarted) {
		ev := h.waitOut("par-00 result and steer started", func(ev map[string]any) bool {
			k := busEvKind(ev)
			return k == bridgeproto.KindToolResult || k == bridgeproto.KindCommandLifecycle
		})
		switch busEvKind(ev) {
		case bridgeproto.KindToolResult:
			if busEvPayload(ev)["tool_call_id"] == "par-00" {
				gotLastResult = true
			}
		case bridgeproto.KindCommandLifecycle:
			if ev["command_uuid"] == "u-steer-16" && ev["lifecycle_state"] == bridgeproto.LifecycleStarted {
				gotSteerStarted = true
			}
		}
	}

	h.sendACP(map[string]any{"jsonrpc": "2.0", "id": p2.ID, "result": map[string]any{"stopReason": "end_turn"}})
	h.waitOut("final turn_result", func(ev map[string]any) bool { return busEvKind(ev) == bridgeproto.KindTurnResult })
}
