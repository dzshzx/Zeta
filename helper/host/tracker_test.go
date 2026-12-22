package host

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"

	"github.com/dzshzx/Zeta/helper/bridgeproto"
)

func mustBusLine(t *testing.T, harness string, hdr bridgeproto.Header, body bridgeproto.Body) []byte {
	t.Helper()
	hdr.Harness = harness
	hdr.Direction = bridgeproto.DirOut
	b, err := bridgeproto.EncodeFrame(hdr, body)
	if err != nil {
		t.Fatalf("EncodeFrame: %v", err)
	}
	return b
}

func TestTrackerReplacesPendingQuestions(t *testing.T) {
	tr := NewTracker("s")
	frame := func(id, question string) []byte {
		return mustBusLine(t, bridgeproto.HarnessAgy, bridgeproto.Header{}, bridgeproto.PermissionRequestBody{
			RequestID: id,
			ToolName:  "AskUserQuestion",
			Input:     json.RawMessage(`{"questions":[{"question":"` + question + `"}]}`),
		})
	}
	tr.Observe(frame("q1", "原题"))
	second := frame("q2", "第二组")
	tr.Observe(second)
	first := frame("q1", "剩余题")
	tr.Observe(first)
	snap := tr.Snapshot("k", Meta{Harness: bridgeproto.HarnessAgy}, 0)
	if snap.BusProtocol != bridgeproto.ProtocolVersion {
		t.Fatalf("BusProtocol = %d, want %d", snap.BusProtocol, bridgeproto.ProtocolVersion)
	}
	got := snap.Pending
	if len(got) != 2 || string(got[0]) != string(first) || string(got[1]) != string(second) {
		t.Fatal("重连快照没有原位更新问题")
	}
}

func TestTrackerRejectsLegacyV8StreamJSON(t *testing.T) {
	tr := NewTracker("")
	legacyLines := []string{
		`{"type":"system","subtype":"init","session_id":"legacy-s1","permissionMode":"acceptEdits"}`,
		`{"type":"control_request","request_id":"req-legacy","request":{"subtype":"can_use_tool","tool_use_id":"tu-1"}}`,
		`{"type":"system","subtype":"background_tasks_changed","tasks":[{"task_id":"t-1"}]}`,
		`{"type":"conversation_reset","new_conversation_id":"legacy-s2"}`,
	}
	for _, line := range legacyLines {
		if tr.Observe([]byte(line)) {
			t.Fatalf("legacy v8 行不应触发会话变更: %s", line)
		}
	}
	snap := tr.Snapshot("k", Meta{Harness: bridgeproto.HarnessAgy}, 0)
	if snap.Busy || snap.Meta.Session != "" || snap.Mode != "" || len(snap.Pending) != 0 || snap.Tasks != 0 {
		t.Fatalf("v9 Tracker 绝不能解析旧版 v8 stream-json: %+v", snap)
	}
	if snap.Lines != len(legacyLines) {
		t.Fatalf("物理行计数应仍推进: got %d want %d", snap.Lines, len(legacyLines))
	}
}

func TestTrackerTracksCodexTaskToolsViaHarnessdef(t *testing.T) {
	tr := NewTracker("")
	lines := [][]byte{
		mustBusLine(t, bridgeproto.HarnessCodex, bridgeproto.Header{SessionID: "codex-s1"}, bridgeproto.SessionInitBody{
			Mode: bridgeproto.ModeState{Canonical: "acceptEdits"},
		}),
		mustBusLine(t, bridgeproto.HarnessCodex, bridgeproto.Header{TimestampMs: 1765008000000}, bridgeproto.ToolCallBody{
			ToolCallID: "call_exec", Name: "exec_command", RawInput: json.RawMessage(`{"cmd":"go test ./..."}`),
		}),
		mustBusLine(t, bridgeproto.HarnessCodex, bridgeproto.Header{TimestampMs: 1765008000000}, bridgeproto.ToolCallBody{
			ToolCallID: "call_shell", Name: "shell", RawInput: json.RawMessage(`{"command":"make build"}`),
		}),
		mustBusLine(t, bridgeproto.HarnessCodex, bridgeproto.Header{TimestampMs: 1765008000000}, bridgeproto.ToolCallBody{
			ToolCallID: "call_agent", Name: "spawn_agent", RawInput: json.RawMessage(`{"prompt":"review diff"}`),
		}),
		mustBusLine(t, bridgeproto.HarnessCodex, bridgeproto.Header{TimestampMs: 1765008000000}, bridgeproto.ToolCallBody{
			ToolCallID: "call_patch", Name: "apply_patch", RawInput: json.RawMessage(`{"path":"a.go"}`),
		}),
		mustBusLine(t, bridgeproto.HarnessCodex, bridgeproto.Header{}, bridgeproto.TaskStartedBody{
			TaskID: "t_exec", ToolUseID: "call_exec", TaskType: bridgeproto.TaskTypeLocalBash,
		}),
		mustBusLine(t, bridgeproto.HarnessCodex, bridgeproto.Header{}, bridgeproto.TaskStartedBody{
			TaskID: "t_shell", ToolUseID: "call_shell", TaskType: bridgeproto.TaskTypeLocalBash,
		}),
		mustBusLine(t, bridgeproto.HarnessCodex, bridgeproto.Header{}, bridgeproto.TaskStartedBody{
			TaskID: "t_agent", ToolUseID: "call_agent", TaskType: bridgeproto.TaskTypeLocalAgent,
		}),
		mustBusLine(t, bridgeproto.HarnessCodex, bridgeproto.Header{}, bridgeproto.TaskStartedBody{
			TaskID: "t_patch", ToolUseID: "call_patch", TaskType: "other",
		}),
		mustBusLine(t, bridgeproto.HarnessCodex, bridgeproto.Header{}, bridgeproto.BackgroundTasksChangedBody{
			Tasks: []bridgeproto.BackgroundTaskSummary{
				{TaskID: "t_exec", TaskType: bridgeproto.TaskTypeLocalBash},
				{TaskID: "t_shell", TaskType: bridgeproto.TaskTypeLocalBash},
				{TaskID: "t_agent", TaskType: bridgeproto.TaskTypeLocalAgent},
				{TaskID: "t_patch", TaskType: "other"},
			},
		}),
	}
	for _, line := range lines {
		tr.Observe(line)
	}

	snap := tr.Snapshot("k-codex", Meta{Harness: bridgeproto.HarnessCodex}, 0)
	if snap.Meta.Session != "codex-s1" || snap.Mode != "acceptEdits" || !snap.Busy || snap.Tasks != 4 {
		t.Fatalf("snap = %+v", snap)
	}

	gotTools := map[string]string{}
	for _, raw := range snap.TaskEvents {
		var ev struct {
			Kind     bridgeproto.FrameKind `json:"kind"`
			TaskID   string                `json:"task_id"`
			ZetaTool *struct {
				Name string `json:"name"`
			} `json:"zeta_tool"`
		}
		if json.Unmarshal(raw, &ev) == nil && ev.Kind == bridgeproto.KindTaskStarted && ev.ZetaTool != nil {
			gotTools[ev.TaskID] = ev.ZetaTool.Name
		}
	}
	wantTools := map[string]string{
		"t_exec":  "exec_command",
		"t_shell": "shell",
		"t_agent": "spawn_agent",
	}
	for id, want := range wantTools {
		if gotTools[id] != want {
			t.Errorf("task %s zeta_tool = %q, want %q (all=%v)", id, gotTools[id], want, gotTools)
		}
	}
	if _, leaked := gotTools["t_patch"]; leaked {
		t.Errorf("非后台任务工具 apply_patch 不应写入 zeta_tool：%v", gotTools)
	}
}

func TestLifecycleFramesSessionResetStateAndElicitation(t *testing.T) {
	tr := NewTracker("s0")
	if tr.Observe(mustBusLine(t, bridgeproto.HarnessAgy, bridgeproto.Header{}, bridgeproto.ContentDeltaBody{
		BlockKind: "text", Delta: "delta",
	})) {
		t.Fatal("content_delta 不应改变会话号")
	}
	if tr.Lines() != 1 || tr.Active() {
		t.Fatalf("content_delta 后状态异常：lines=%d active=%v", tr.Lines(), tr.Active())
	}

	tr.Observe(mustBusLine(t, bridgeproto.HarnessAgy, bridgeproto.Header{}, bridgeproto.StatusUpdateBody{
		Status: bridgeproto.StatusRunning,
	}))
	if !tr.Active() {
		t.Fatal("status_update running 应置为忙")
	}

	tr.Observe(mustBusLine(t, bridgeproto.HarnessAgy, bridgeproto.Header{}, bridgeproto.ElicitationRequestBody{
		RequestID: "e1", ServerName: "srv", Mode: "url",
	}))
	if len(tr.Snapshot("k", Meta{Harness: bridgeproto.HarnessAgy}, 0).Pending) != 1 {
		t.Fatal("应记录待确认 elicitation")
	}
	tr.Observe(mustBusLine(t, bridgeproto.HarnessAgy, bridgeproto.Header{}, bridgeproto.ElicitationCompleteBody{
		RequestID: "e1", ServerName: "srv",
	}))
	if len(tr.Snapshot("k", Meta{Harness: bridgeproto.HarnessAgy}, 0).Pending) != 0 {
		t.Fatal("elicitation_complete 应移除待确认 elicitation")
	}

	if !tr.Observe(mustBusLine(t, bridgeproto.HarnessAgy, bridgeproto.Header{}, bridgeproto.ConversationResetBody{
		NewSessionID: "s-cleared",
	})) {
		t.Fatal("conversation_reset 应报告会话号变更")
	}
	if tr.Session() != "s-cleared" {
		t.Fatalf("Session() = %q, want s-cleared", tr.Session())
	}

	tr.Observe(mustBusLine(t, bridgeproto.HarnessAgy, bridgeproto.Header{}, bridgeproto.PermissionRequestBody{
		RequestID: "m1", ToolCallID: "u1", ToolName: "Bash",
	}))
	tr.Observe(mustBusLine(t, bridgeproto.HarnessAgy, bridgeproto.Header{}, bridgeproto.PermissionRequestBody{
		RequestID: "a1", ToolCallID: "u2", ToolName: "Bash", AgentID: "sub1",
	}))
	tr.Observe(mustBusLine(t, bridgeproto.HarnessAgy, bridgeproto.Header{}, bridgeproto.TurnResultBody{
		Outcome: bridgeproto.OutcomeCompleted,
	}))
	snap := tr.Snapshot("k", Meta{Harness: bridgeproto.HarnessAgy}, 0)
	if snap.Busy {
		t.Fatal("turn_result 后不应继续 busy")
	}
	var ids []string
	for _, raw := range snap.Pending {
		var o struct {
			RequestID string `json:"request_id"`
		}
		_ = json.Unmarshal(raw, &o)
		ids = append(ids, o.RequestID)
	}
	if !slices.Equal(ids, []string{"a1"}) {
		t.Fatalf("turn_result 后待确认应仅保留后台子代理请求，实际：%v", ids)
	}
}

func TestTrackerIgnoresContextNoteFramesMidTurn(t *testing.T) {
	tr := NewTracker("s1")
	tr.Observe(mustBusLine(t, bridgeproto.HarnessAgy, bridgeproto.Header{SessionID: "s1"}, bridgeproto.SessionInitBody{
		UserMessageUUIDs: []string{"n1"}, ContextNote: true,
	}))
	if tr.Active() {
		t.Fatal("空闲时旁注 init 不应标忙")
	}
	tr.Observe(mustBusLine(t, bridgeproto.HarnessAgy, bridgeproto.Header{SessionID: "s1"}, bridgeproto.TurnResultBody{
		Outcome: bridgeproto.OutcomeCompleted, UserMessageUUIDs: []string{"n1"}, ContextNote: true,
	}))
	if tr.Active() {
		t.Fatal("空闲时旁注 result 不应标忙")
	}

	tr.Observe(mustBusLine(t, bridgeproto.HarnessAgy, bridgeproto.Header{SessionID: "s1"}, bridgeproto.SessionInitBody{}))
	tr.Observe(mustBusLine(t, bridgeproto.HarnessAgy, bridgeproto.Header{}, bridgeproto.PermissionRequestBody{
		RequestID: "m1", ToolCallID: "u1", ToolName: "Bash",
	}))
	tr.Observe(mustBusLine(t, bridgeproto.HarnessAgy, bridgeproto.Header{SessionID: "s1"}, bridgeproto.SessionInitBody{
		UserMessageUUIDs: []string{"n2"}, ContextNote: true,
	}))
	tr.Observe(mustBusLine(t, bridgeproto.HarnessAgy, bridgeproto.Header{SessionID: "s1"}, bridgeproto.TurnResultBody{
		Outcome: bridgeproto.OutcomeCompleted, UserMessageUUIDs: []string{"n2"}, ContextNote: true,
	}))
	snap := tr.Snapshot("k", Meta{Harness: bridgeproto.HarnessAgy}, 0)
	if !snap.Busy || len(snap.Pending) != 1 {
		t.Fatalf("旁注帧误清了进行中轮次状态：busy=%v pending=%d", snap.Busy, len(snap.Pending))
	}
}

func TestParseLifecycleFrameFastPathAndHeaderFallback(t *testing.T) {
	// 高频 content_delta 即使 payload 非法也必须在帧头入口零负载跳过。
	delta := []byte(`{"bus_protocol":2,"kind":"content_delta","harness":"agy","session_id":"s1","payload":"not-an-object"}`)
	if lf, ok := ParseLifecycleFrame(delta); ok || lf.Kind != LifecycleNone {
		t.Fatalf("高频 content_delta 应零负载跳过，得到 ok=%v lf=%+v", ok, lf)
	}

	// 非高频生命周期帧在 payload 解码失败时仍须保留帧头生命周期转换。
	badResult := []byte(`{"bus_protocol":2,"kind":"turn_result","harness":"agy","session_id":"s1","payload":"broken"}`)
	lf, ok := ParseLifecycleFrame(badResult)
	if !ok || lf.Kind != LifecycleResult || lf.SessionID != "s1" || lf.Harness != bridgeproto.HarnessAgy {
		t.Fatalf("坏 payload 的 turn_result 应保留帧头生命周期，得到 ok=%v lf=%+v", ok, lf)
	}
	if !lf.EndsTurn(false) {
		t.Fatalf("保留帧头后的 turn_result 仍应判定 EndsTurn(false)==true")
	}

	badPerm := []byte(`{"bus_protocol":2,"kind":"permission_request","harness":"codex","session_id":"s2","request_id":"r1","payload":123}`)
	lfPerm, ok := ParseLifecycleFrame(badPerm)
	if !ok || !lfPerm.IsPromptRequest() || lfPerm.RequestID != "r1" || lfPerm.RequestSub != "permission" {
		t.Fatalf("permission_request 仅需帧头，应完整保留，得到 ok=%v lf=%+v", ok, lfPerm)
	}

	// 覆盖全部 8 类需载荷帧（含语法损坏 payload）及非 8 类帧的降级保帧头行为。
	cases := []struct {
		name     string
		line     string
		wantKind LifecycleKind
		check    func(t *testing.T, lf LifecycleFrame)
	}{
		{
			name:     "session_init_syntax_broken",
			line:     `{"bus_protocol":2,"kind":"session_init","harness":"agy","session_id":"si1","payload":{bad}}`,
			wantKind: LifecycleInit,
			check: func(t *testing.T, lf LifecycleFrame) {
				if lf.SessionID != "si1" {
					t.Fatalf("sid=%q", lf.SessionID)
				}
			},
		},
		{
			name:     "status_update_syntax_broken",
			line:     `{"bus_protocol":2,"kind":"status_update","harness":"agy","session_id":"su1","lifecycle_state":"running","payload":{bad}}`,
			wantKind: LifecycleSessionState,
			check: func(t *testing.T, lf LifecycleFrame) {
				if lf.State != "running" {
					t.Fatalf("state=%q", lf.State)
				}
			},
		},
		{
			name:     "turn_result_syntax_broken",
			line:     `{"bus_protocol":2,"kind":"turn_result","harness":"agy","session_id":"tr1","payload":{bad}}`,
			wantKind: LifecycleResult,
			check: func(t *testing.T, lf LifecycleFrame) {
				if !lf.EndsTurn(false) {
					t.Fatal("expected EndsTurn(false)==true")
				}
			},
		},
		{
			name:     "conversation_reset_syntax_broken",
			line:     `{"bus_protocol":2,"kind":"conversation_reset","harness":"codex","session_id":"cr1","payload":{bad}}`,
			wantKind: LifecycleConversationReset,
			check: func(t *testing.T, lf LifecycleFrame) {
				if lf.SessionID != "cr1" {
					t.Fatalf("sid=%q", lf.SessionID)
				}
			},
		},
		{
			name:     "background_tasks_changed_syntax_broken",
			line:     `{"bus_protocol":2,"kind":"background_tasks_changed","harness":"agy","session_id":"bt1","task_count":2,"payload":{bad}}`,
			wantKind: LifecycleTasksChanged,
			check: func(t *testing.T, lf LifecycleFrame) {
				if lf.TaskCount != 2 {
					t.Fatalf("task_count=%d", lf.TaskCount)
				}
			},
		},
		{
			name:     "tool_call_syntax_broken",
			line:     `{"bus_protocol":2,"kind":"tool_call","harness":"codex","session_id":"tc1","tool_call_id":"call-9","payload":{bad}}`,
			wantKind: LifecycleAssistant,
			check: func(t *testing.T, lf LifecycleFrame) {
				if lf.ToolUseID != "call-9" {
					t.Fatalf("tool_use_id=%q", lf.ToolUseID)
				}
			},
		},
		{
			name:     "tool_update_syntax_broken",
			line:     `{"bus_protocol":2,"kind":"tool_update","harness":"agy","session_id":"tu1","tool_call_id":"call-u","payload":{bad}}`,
			wantKind: LifecycleToolUpdate,
			check: func(t *testing.T, lf LifecycleFrame) {
				if lf.ToolUseID != "call-u" {
					t.Fatalf("tool_use_id=%q", lf.ToolUseID)
				}
			},
		},
		{
			name:     "assistant_message_syntax_broken",
			line:     `{"bus_protocol":2,"kind":"assistant_message","harness":"agy","session_id":"am1","payload":{bad}}`,
			wantKind: LifecycleAssistant,
			check: func(t *testing.T, lf LifecycleFrame) {
				if lf.SessionID != "am1" {
					t.Fatalf("sid=%q", lf.SessionID)
				}
			},
		},
		{
			name:     "user_replay_syntax_broken",
			line:     `{"bus_protocol":2,"kind":"user_replay","harness":"codex","session_id":"ur1","payload":{bad}}`,
			wantKind: LifecycleUser,
			check: func(t *testing.T, lf LifecycleFrame) {
				if lf.SessionID != "ur1" {
					t.Fatalf("sid=%q", lf.SessionID)
				}
			},
		},
		{
			name:     "non_body_command_lifecycle_syntax_broken",
			line:     `{"bus_protocol":2,"kind":"command_lifecycle","harness":"agy","session_id":"cl1","command_uuid":"u1","lifecycle_state":"started","payload":{bad}}`,
			wantKind: LifecycleCommand,
			check: func(t *testing.T, lf LifecycleFrame) {
				if !lf.StartsTurn(false) || lf.CommandUUID != "u1" {
					t.Fatalf("unexpected command_lifecycle: %+v", lf)
				}
			},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			lf, ok := ParseLifecycleFrame([]byte(tc.line))
			if !ok || lf.Kind != tc.wantKind {
				t.Fatalf("ParseLifecycleFrame(%s) = (%+v, %v), want kind=%v", tc.name, lf, ok, tc.wantKind)
			}
			tc.check(t, lf)
		})
	}
}

func TestTrackerParallelMCPCallsPreservePendingElicitation(t *testing.T) {
	tr := NewTracker("s-par")
	tr.Observe(mustBusLine(t, bridgeproto.HarnessAgy, bridgeproto.Header{SessionID: "s-par"}, bridgeproto.SessionInitBody{}))

	// 同一个 MCP server（github）并行发起两个工具调用
	tr.Observe(mustBusLine(t, bridgeproto.HarnessAgy, bridgeproto.Header{}, bridgeproto.ToolCallBody{
		ToolCallID: "call-gh-1", Name: "mcp__github__list_issues",
	}))
	tr.Observe(mustBusLine(t, bridgeproto.HarnessAgy, bridgeproto.Header{}, bridgeproto.ToolCallBody{
		ToolCallID: "call-gh-2", Name: "mcp__github__create_issue",
	}))

	// call-gh-2 弹出 MCP elicitation 等待用户输入
	tr.Observe(mustBusLine(t, bridgeproto.HarnessAgy, bridgeproto.Header{}, bridgeproto.ElicitationRequestBody{
		RequestID: "e-gh-2", ServerName: "github", Mode: "form",
	}))

	// call-gh-1 先完成返回 ToolResult，另一路 call-gh-2 仍在途 → 绝不能误删 e-gh-2
	tr.Observe(mustBusLine(t, bridgeproto.HarnessAgy, bridgeproto.Header{ToolCallID: "call-gh-1"}, bridgeproto.ToolResultBody{
		ToolCallID: "call-gh-1", Name: "mcp__github__list_issues", Status: bridgeproto.ToolCompleted,
	}))
	snap := tr.Snapshot("k", Meta{Harness: bridgeproto.HarnessAgy}, 0)
	if len(snap.Pending) != 1 {
		t.Fatalf("同 MCP server 还有在途调用时不应误删 pending elicitation，实际 pending=%d", len(snap.Pending))
	}

	// 最后一路 call-gh-2 也结束 → 兜底清理未显式收起的 elicitation
	tr.Observe(mustBusLine(t, bridgeproto.HarnessAgy, bridgeproto.Header{ToolCallID: "call-gh-2"}, bridgeproto.ToolResultBody{
		ToolCallID: "call-gh-2", Name: "mcp__github__create_issue", Status: bridgeproto.ToolCompleted,
	}))
	snap = tr.Snapshot("k", Meta{Harness: bridgeproto.HarnessAgy}, 0)
	if len(snap.Pending) != 0 {
		t.Fatalf("该 MCP server 全部在途调用结束后应兜底清理遗留 elicitation，实际 pending=%d", len(snap.Pending))
	}

	// 校验 turn_result 清理主轮未闭合的孤立 mcpCalls，避免污染下一轮
	tr.Observe(mustBusLine(t, bridgeproto.HarnessAgy, bridgeproto.Header{}, bridgeproto.ToolCallBody{
		ToolCallID: "call-orphan", Name: "mcp__github__orphan",
	}))
	tr.Observe(mustBusLine(t, bridgeproto.HarnessAgy, bridgeproto.Header{}, bridgeproto.TurnResultBody{
		Outcome: bridgeproto.OutcomeCancelled,
	}))
	tr.Observe(mustBusLine(t, bridgeproto.HarnessAgy, bridgeproto.Header{SessionID: "s-par"}, bridgeproto.SessionInitBody{}))
	tr.Observe(mustBusLine(t, bridgeproto.HarnessAgy, bridgeproto.Header{}, bridgeproto.ToolCallBody{
		ToolCallID: "call-next", Name: "mcp__github__next",
	}))
	tr.Observe(mustBusLine(t, bridgeproto.HarnessAgy, bridgeproto.Header{}, bridgeproto.ElicitationRequestBody{
		RequestID: "e-next", ServerName: "github", Mode: "form",
	}))
	tr.Observe(mustBusLine(t, bridgeproto.HarnessAgy, bridgeproto.Header{ToolCallID: "call-next"}, bridgeproto.ToolResultBody{
		ToolCallID: "call-next", Name: "mcp__github__next", Status: bridgeproto.ToolCompleted,
	}))
	if got := len(tr.Snapshot("k", Meta{Harness: bridgeproto.HarnessAgy}, 0).Pending); got != 0 {
		t.Fatalf("上一轮孤立 mcpCall 不应阻塞下一轮 elicitation 兜底清理，实际 pending=%d", got)
	}
}

func TestTrackerParallelMCPCallsIsolateMainAndSubagentElicitations(t *testing.T) {
	tr := NewTracker("s-iso")
	tr.Observe(mustBusLine(t, bridgeproto.HarnessAgy, bridgeproto.Header{SessionID: "s-iso"}, bridgeproto.SessionInitBody{}))

	// 主轮与子代理 sub-1 同时调用同一 MCP server（github）
	tr.Observe(mustBusLine(t, bridgeproto.HarnessAgy, bridgeproto.Header{}, bridgeproto.ToolCallBody{
		ToolCallID: "main-gh", Name: "mcp__github__list_prs",
	}))
	tr.Observe(mustBusLine(t, bridgeproto.HarnessAgy, bridgeproto.Header{ParentAgentID: "sub-1"}, bridgeproto.ToolCallBody{
		ToolCallID: "sub-gh", Name: "mcp__github__review_pr",
	}))

	// 主轮与 sub-1 各自挂一个 github elicitation
	tr.Observe(mustBusLine(t, bridgeproto.HarnessAgy, bridgeproto.Header{}, bridgeproto.ElicitationRequestBody{
		RequestID: "e-main", ServerName: "github", Mode: "form",
	}))
	tr.Observe(mustBusLine(t, bridgeproto.HarnessAgy, bridgeproto.Header{PromptAgentID: "sub-1"}, bridgeproto.ElicitationRequestBody{
		RequestID: "e-sub", ServerName: "github", Mode: "form", AgentID: "sub-1",
	}))

	// 主轮工具先结束：应仅清理主轮的 e-main（不受 sub-1 在途调用阻塞），且绝不误删 sub-1 的 e-sub
	tr.Observe(mustBusLine(t, bridgeproto.HarnessAgy, bridgeproto.Header{ToolCallID: "main-gh"}, bridgeproto.ToolResultBody{
		ToolCallID: "main-gh", Name: "mcp__github__list_prs", Status: bridgeproto.ToolCompleted,
	}))
	snap := tr.Snapshot("k", Meta{Harness: bridgeproto.HarnessAgy}, 0)
	if len(snap.Pending) != 1 || !strings.Contains(string(snap.Pending[0]), `"e-sub"`) {
		t.Fatalf("主轮结束后应仅保留子代理 e-sub，实际 pending=%s", snap.Pending)
	}

	// sub-1 工具结束后，e-sub 被清理
	tr.Observe(mustBusLine(t, bridgeproto.HarnessAgy, bridgeproto.Header{ParentAgentID: "sub-1", ToolCallID: "sub-gh"}, bridgeproto.ToolResultBody{
		ToolCallID: "sub-gh", Name: "mcp__github__review_pr", Status: bridgeproto.ToolCompleted,
	}))
	if got := len(tr.Snapshot("k", Meta{Harness: bridgeproto.HarnessAgy}, 0).Pending); got != 0 {
		t.Fatalf("子代理工具结束后应清理 e-sub，实际 pending=%d", got)
	}
}

func TestTrackerUntaggedElicitationSubagentFallbackAndToolUpdateTracking(t *testing.T) {
	// 1. C13(b): 未带 AgentID 的 elicitation（如 agybridge）在子代理并发调用同 MCP server 时防误删，最后一路结束时兜底收起
	t.Run("untagged_elicitation_subagent_parallel_fallback", func(t *testing.T) {
		tr := NewTracker("s-untagged")
		tr.Observe(mustBusLine(t, bridgeproto.HarnessAgy, bridgeproto.Header{SessionID: "s-untagged"}, bridgeproto.SessionInitBody{}))

		tr.Observe(mustBusLine(t, bridgeproto.HarnessAgy, bridgeproto.Header{ParentAgentID: "sub-1"}, bridgeproto.ToolCallBody{
			ToolCallID: "c1", Name: "mcp__github__a",
		}))
		tr.Observe(mustBusLine(t, bridgeproto.HarnessAgy, bridgeproto.Header{ParentAgentID: "sub-1"}, bridgeproto.ToolCallBody{
			ToolCallID: "c2", Name: "mcp__github__b",
		}))
		// agybridge 发出的 elicitation 不带 AgentID
		tr.Observe(mustBusLine(t, bridgeproto.HarnessAgy, bridgeproto.Header{}, bridgeproto.ElicitationRequestBody{
			RequestID: "e-agy-1", ServerName: "github", Mode: "form",
		}))

		// sub-1 的 c1 先结束，c2 仍在途 → 保留 e-agy-1
		tr.Observe(mustBusLine(t, bridgeproto.HarnessAgy, bridgeproto.Header{ParentAgentID: "sub-1", ToolCallID: "c1"}, bridgeproto.ToolResultBody{
			ToolCallID: "c1", Name: "mcp__github__a", Status: bridgeproto.ToolCompleted,
		}))
		if got := len(tr.Snapshot("k", Meta{Harness: bridgeproto.HarnessAgy}, 0).Pending); got != 1 {
			t.Fatalf("子代理仍有同 server 在途调用时不应误删未标 AgentID 的 elicitation，实际 pending=%d", got)
		}

		// sub-1 的 c2 结束（主轮无 github 调用）→ 兜底清理 e-agy-1
		tr.Observe(mustBusLine(t, bridgeproto.HarnessAgy, bridgeproto.Header{ParentAgentID: "sub-1", ToolCallID: "c2"}, bridgeproto.ToolResultBody{
			ToolCallID: "c2", Name: "mcp__github__b", Status: bridgeproto.ToolCompleted,
		}))
		if got := len(tr.Snapshot("k", Meta{Harness: bridgeproto.HarnessAgy}, 0).Pending); got != 0 {
			t.Fatalf("子代理最后一路结束后应兜底清理 e-agy-1，实际 pending=%d", got)
		}
	})

	// 1b. 兄弟子代理并发同 MCP server（以及主轮与子代理并存）时，未标 AgentID 的 elicitation 不得被先结束的子代理误删
	t.Run("untagged_elicitation_sibling_subagents_and_main_guard", func(t *testing.T) {
		tr := NewTracker("s-sibling")
		tr.Observe(mustBusLine(t, bridgeproto.HarnessAgy, bridgeproto.Header{SessionID: "s-sibling"}, bridgeproto.SessionInitBody{}))

		tr.Observe(mustBusLine(t, bridgeproto.HarnessAgy, bridgeproto.Header{ParentAgentID: "sub-1"}, bridgeproto.ToolCallBody{
			ToolCallID: "s1-c", Name: "mcp__github__a",
		}))
		tr.Observe(mustBusLine(t, bridgeproto.HarnessAgy, bridgeproto.Header{ParentAgentID: "sub-2"}, bridgeproto.ToolCallBody{
			ToolCallID: "s2-c", Name: "mcp__github__b",
		}))
		tr.Observe(mustBusLine(t, bridgeproto.HarnessAgy, bridgeproto.Header{}, bridgeproto.ElicitationRequestBody{
			RequestID: "e-sib", ServerName: "github", Mode: "form",
		}))

		// sub-1 先结束，sub-2 仍在途 → 保留 e-sib
		tr.Observe(mustBusLine(t, bridgeproto.HarnessAgy, bridgeproto.Header{ParentAgentID: "sub-1", ToolCallID: "s1-c"}, bridgeproto.ToolResultBody{
			ToolCallID: "s1-c", Name: "mcp__github__a", Status: bridgeproto.ToolCompleted,
		}))
		if got := len(tr.Snapshot("k", Meta{Harness: bridgeproto.HarnessAgy}, 0).Pending); got != 1 {
			t.Fatalf("兄弟子代理 sub-2 仍在调用同 server 时不应误删 e-sib，实际 pending=%d", got)
		}

		// sub-2 也结束 → 兜底清理 e-sib
		tr.Observe(mustBusLine(t, bridgeproto.HarnessAgy, bridgeproto.Header{ParentAgentID: "sub-2", ToolCallID: "s2-c"}, bridgeproto.ToolResultBody{
			ToolCallID: "s2-c", Name: "mcp__github__b", Status: bridgeproto.ToolCompleted,
		}))
		if got := len(tr.Snapshot("k", Meta{Harness: bridgeproto.HarnessAgy}, 0).Pending); got != 0 {
			t.Fatalf("所有兄弟子代理结束后应兜底清理 e-sib，实际 pending=%d", got)
		}

		// 主轮与子代理并存，子代理先结束时不应误删未标 AgentID 的 elicitation
		tr.Observe(mustBusLine(t, bridgeproto.HarnessAgy, bridgeproto.Header{}, bridgeproto.ToolCallBody{
			ToolCallID: "m-c", Name: "mcp__github__main",
		}))
		tr.Observe(mustBusLine(t, bridgeproto.HarnessAgy, bridgeproto.Header{ParentAgentID: "sub-3"}, bridgeproto.ToolCallBody{
			ToolCallID: "s3-c", Name: "mcp__github__sub",
		}))
		tr.Observe(mustBusLine(t, bridgeproto.HarnessAgy, bridgeproto.Header{}, bridgeproto.ElicitationRequestBody{
			RequestID: "e-mix", ServerName: "github", Mode: "form",
		}))
		tr.Observe(mustBusLine(t, bridgeproto.HarnessAgy, bridgeproto.Header{ParentAgentID: "sub-3", ToolCallID: "s3-c"}, bridgeproto.ToolResultBody{
			ToolCallID: "s3-c", Name: "mcp__github__sub", Status: bridgeproto.ToolCompleted,
		}))
		if got := len(tr.Snapshot("k", Meta{Harness: bridgeproto.HarnessAgy}, 0).Pending); got != 1 {
			t.Fatalf("主轮仍在调用同 server 时子代理结束不应误删 e-mix，实际 pending=%d", got)
		}
		tr.Observe(mustBusLine(t, bridgeproto.HarnessAgy, bridgeproto.Header{ToolCallID: "m-c"}, bridgeproto.ToolResultBody{
			ToolCallID: "m-c", Name: "mcp__github__main", Status: bridgeproto.ToolCompleted,
		}))
		if got := len(tr.Snapshot("k", Meta{Harness: bridgeproto.HarnessAgy}, 0).Pending); got != 0 {
			t.Fatalf("主轮也结束后应清理 e-mix，实际 pending=%d", got)
		}
	})

	// 2. C13(a): 同 callID 跨 agentID 隔离、TasksChanged 清理结束子代理、上限淘汰
	t.Run("mcp_calls_scoped_by_agent_pruned_and_bounded", func(t *testing.T) {
		tr := NewTracker("s-cap")
		tr.Observe(mustBusLine(t, bridgeproto.HarnessAgy, bridgeproto.Header{}, bridgeproto.ToolCallBody{
			ToolCallID: "same-id", Name: "mcp__srv__main",
		}))
		tr.Observe(mustBusLine(t, bridgeproto.HarnessAgy, bridgeproto.Header{ParentAgentID: "sub-done"}, bridgeproto.ToolCallBody{
			ToolCallID: "same-id", Name: "mcp__srv__sub",
		}))
		// sub-done 离开活跃任务列表后，其 mcpCalls 条目应被清理，但主轮同 ID 条目保留
		tr.Observe(mustBusLine(t, bridgeproto.HarnessAgy, bridgeproto.Header{}, bridgeproto.BackgroundTasksChangedBody{
			Tasks: []bridgeproto.BackgroundTaskSummary{{TaskID: "sub-alive", TaskType: bridgeproto.TaskTypeLocalAgent}},
		}))
		if tr.mcpCalls.hasServer("mcp__srv__", "sub-done") || !tr.mcpCalls.hasServer("mcp__srv__", "") {
			t.Fatalf("TasksChanged 应仅清理已退出子代理条目：byKey=%v", tr.mcpCalls.byKey)
		}

		// 上限 maxTrackedMCPCalls 防无限增长
		for i := range maxTrackedMCPCalls + 10 {
			tr.mcpCalls.set(mcpCallKey{agentID: "sub-alive", id: "id-" + string(rune('a'+i%26)) + string(rune('0'+i/26))}, "mcp__srv__op")
		}
		if len(tr.mcpCalls.byKey) > maxTrackedMCPCalls {
			t.Fatalf("mcpCalls 超出上限：%d > %d", len(tr.mcpCalls.byKey), maxTrackedMCPCalls)
		}
	})

	// 3. C14: LifecycleToolUpdate 不触发 busy/stamp 副作用，实时更新 mcpCalls 与主轮 task calls
	t.Run("tool_update_updates_mcp_and_task_calls_without_busy_side_effect", func(t *testing.T) {
		tr := NewTracker("s-upd")
		tr.Observe(mustBusLine(t, bridgeproto.HarnessAgy, bridgeproto.Header{TimestampMs: 1000}, bridgeproto.ToolCallBody{
			ToolCallID: "tc-mcp", Name: "call_mcp_tool",
		}))
		// 经 ToolUpdate 解析为具体 mcp__*（且时间戳不同不应覆盖 stamp、不应置 busy）
		tr.Observe(mustBusLine(t, bridgeproto.HarnessAgy, bridgeproto.Header{TimestampMs: 9999}, bridgeproto.ToolUpdateBody{
			ToolCallID: "tc-mcp", Name: "mcp__github__search", Status: bridgeproto.ToolInProgress,
		}))
		if tr.busy || tr.stamp != 1000 {
			t.Fatalf("LifecycleToolUpdate 不应改变 busy/stamp：busy=%v stamp=%d", tr.busy, tr.stamp)
		}
		if !tr.mcpCalls.hasServer("mcp__github__", "") {
			t.Fatal("ToolUpdate 解析为 mcp__* 后应登记到 mcpCalls")
		}
		// 改写为非 mcp__* 时应从 mcpCalls 删除
		tr.Observe(mustBusLine(t, bridgeproto.HarnessAgy, bridgeproto.Header{}, bridgeproto.ToolUpdateBody{
			ToolCallID: "tc-mcp", Name: "read_file", Status: bridgeproto.ToolInProgress,
		}))
		if tr.mcpCalls.hasServer("mcp__github__", "") {
			t.Fatal("ToolUpdate 改写为非 mcp__* 后应从 mcpCalls 删除")
		}

		// 主轮任务工具入参被 PreToolUse 改写时，task_started 附带的 zeta_tool 应为改写后入参
		tr.Observe(mustBusLine(t, bridgeproto.HarnessAgy, bridgeproto.Header{}, bridgeproto.ToolCallBody{
			ToolCallID: "tc-cmd", Name: "run_command", RawInput: json.RawMessage(`{"CommandLine":"echo old"}`),
		}))
		tr.Observe(mustBusLine(t, bridgeproto.HarnessAgy, bridgeproto.Header{}, bridgeproto.ToolUpdateBody{
			ToolCallID: "tc-cmd", Name: "run_command", Status: bridgeproto.ToolInProgress,
			RawInput: json.RawMessage(`{"CommandLine":"echo rewritten","NotificationTimeoutSeconds":120}`),
		}))
		tr.Observe(mustBusLine(t, bridgeproto.HarnessAgy, bridgeproto.Header{}, bridgeproto.TaskStartedBody{
			TaskID: "bg-1", ToolUseID: "tc-cmd", TaskType: bridgeproto.TaskTypeLocalBash,
		}))
		tr.Observe(mustBusLine(t, bridgeproto.HarnessAgy, bridgeproto.Header{}, bridgeproto.BackgroundTasksChangedBody{
			Tasks: []bridgeproto.BackgroundTaskSummary{{TaskID: "bg-1", TaskType: bridgeproto.TaskTypeLocalBash}},
		}))
		snap := tr.Snapshot("k", Meta{Harness: bridgeproto.HarnessAgy}, 0)
		if len(snap.TaskEvents) == 0 || !strings.Contains(string(snap.TaskEvents[0]), "echo rewritten") {
			t.Fatalf("task_started 未同步 ToolUpdate 改写后的入参：%s", snap.TaskEvents)
		}
	})
}
