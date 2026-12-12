package host

import (
	"encoding/json"
	"slices"
	"testing"
)

func TestTrackerReplacesPendingQuestions(t *testing.T) {
	tr := NewTracker("s")
	frame := func(id, question string) []byte {
		return []byte(`{"type":"control_request","request_id":"` + id + `","request":{"subtype":"can_use_tool","async_question":true,"input":{"questions":[{"question":"` + question + `"}]}}}`)
	}
	tr.Observe(frame("q1", "原题"))
	second := frame("q2", "第二组")
	tr.Observe(second)
	first := frame("q1", "剩余题")
	tr.Observe(first)
	got := tr.Snapshot("k", Meta{}, 0).Pending
	if len(got) != 2 || string(got[0]) != string(first) || string(got[1]) != string(second) {
		t.Fatal("重连快照没有原位更新问题")
	}
}

func TestTrackerTracksCodexTaskToolsViaHarnessdef(t *testing.T) {
	tr := NewTracker("")
	lines := []string{
		`{"type":"system","subtype":"init","session_id":"codex-s1","permissionMode":"acceptEdits"}`,
		`{"type":"assistant","timestamp":"2026-12-06T08:00:00Z","message":{"content":[` +
			`{"type":"tool_use","id":"call_exec","name":"exec_command","input":{"cmd":"go test ./..."}},` +
			`{"type":"tool_use","id":"call_shell","name":"shell","input":{"command":"make build"}},` +
			`{"type":"tool_use","id":"call_agent","name":"spawn_agent","input":{"prompt":"review diff"}},` +
			`{"type":"tool_use","id":"call_patch","name":"apply_patch","input":{"path":"a.go"}}` +
			`]}}`,
		`{"type":"system","subtype":"task_started","task_id":"t_exec","tool_use_id":"call_exec","task_type":"local_bash"}`,
		`{"type":"system","subtype":"task_started","task_id":"t_shell","tool_use_id":"call_shell","task_type":"local_bash"}`,
		`{"type":"system","subtype":"task_started","task_id":"t_agent","tool_use_id":"call_agent","task_type":"local_agent"}`,
		`{"type":"system","subtype":"task_started","task_id":"t_patch","tool_use_id":"call_patch","task_type":"other"}`,
		`{"type":"system","subtype":"background_tasks_changed","tasks":[` +
			`{"task_id":"t_exec","task_type":"local_bash"},` +
			`{"task_id":"t_shell","task_type":"local_bash"},` +
			`{"task_id":"t_agent","task_type":"local_agent"},` +
			`{"task_id":"t_patch","task_type":"other"}` +
			`]}`,
	}
	for _, line := range lines {
		tr.Observe([]byte(line))
	}

	snap := tr.Snapshot("k-codex", Meta{Harness: "codex"}, 0)
	if snap.Meta.Session != "codex-s1" || snap.Mode != "acceptEdits" || !snap.Busy || snap.Tasks != 4 {
		t.Fatalf("snap = %+v", snap)
	}

	gotTools := map[string]string{}
	for _, raw := range snap.TaskEvents {
		var ev struct {
			Subtype  string `json:"subtype"`
			TaskID   string `json:"task_id"`
			ZetaTool *struct {
				Name string `json:"name"`
			} `json:"zeta_tool"`
		}
		if json.Unmarshal(raw, &ev) == nil && ev.Subtype == "task_started" && ev.ZetaTool != nil {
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
	// stream_event 快速跳过，但仍计入行数
	if tr.Observe([]byte(`{"type":"stream_event","event":{"type":"content_block_delta"}}`)) {
		t.Fatal("stream_event 不应改变会话号")
	}
	if tr.Lines() != 1 || tr.Active() {
		t.Fatalf("stream_event 后状态异常：lines=%d active=%v", tr.Lines(), tr.Active())
	}

	// session_state_changed(running) 标忙
	tr.Observe([]byte(`{"type":"system","subtype":"session_state_changed","state":"running"}`))
	if !tr.Active() {
		t.Fatal("session_state_changed running 应置为忙")
	}

	// elicitation_complete 收起对应等待请求
	tr.Observe([]byte(`{"type":"control_request","request_id":"e1","request":{"subtype":"elicitation","mcp_server_name":"srv","mode":"url"}}`))
	if len(tr.Snapshot("k", Meta{}, 0).Pending) != 1 {
		t.Fatal("应记录待确认 elicitation")
	}
	tr.Observe([]byte(`{"type":"system","subtype":"elicitation_complete","mcp_server_name":"srv","elicitation_id":"e1"}`))
	if len(tr.Snapshot("k", Meta{}, 0).Pending) != 0 {
		t.Fatal("elicitation_complete 应移除待确认 elicitation")
	}

	// /clear conversation_reset 更新会话号
	if !tr.Observe([]byte(`{"type":"conversation_reset","new_conversation_id":"s-cleared"}`)) {
		t.Fatal("conversation_reset 应报告会话号变更")
	}
	if tr.Session() != "s-cleared" {
		t.Fatalf("Session() = %q, want s-cleared", tr.Session())
	}

	// result 结束本轮，保留后台子代理确认
	tr.Observe([]byte(`{"type":"control_request","request_id":"m1","request":{"subtype":"can_use_tool","tool_use_id":"u1"}}`))
	tr.Observe([]byte(`{"type":"control_request","request_id":"a1","request":{"subtype":"can_use_tool","tool_use_id":"u2","agent_id":"sub1"}}`))
	tr.Observe([]byte(`{"type":"result","subtype":"success"}`))
	snap := tr.Snapshot("k", Meta{}, 0)
	if snap.Busy {
		t.Fatal("result 后不应继续 busy")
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
		t.Fatalf("result 后待确认应仅保留后台子代理请求，实际：%v", ids)
	}
}

func TestTrackerIgnoresContextNoteFramesMidTurn(t *testing.T) {
	tr := NewTracker("s1")
	// 空闲时旁注帧不应把 busy 置真
	tr.Observe([]byte(`{"type":"system","subtype":"init","session_id":"s1","user_message_uuids":["n1"],"zeta_context_note":true}`))
	if tr.Active() {
		t.Fatal("空闲时旁注 init 不应标忙")
	}
	tr.Observe([]byte(`{"type":"result","subtype":"success","session_id":"s1","num_turns":0,"user_message_uuids":["n1"],"zeta_context_note":true}`))
	if tr.Active() {
		t.Fatal("空闲时旁注 result 不应标忙")
	}

	// 进行中轮次 + 主对话待确认期间收到旁注帧，不应误清 busy 或 pending
	tr.Observe([]byte(`{"type":"system","subtype":"init","session_id":"s1"}`))
	tr.Observe([]byte(`{"type":"control_request","request_id":"m1","request":{"subtype":"can_use_tool","tool_use_id":"u1"}}`))
	tr.Observe([]byte(`{"type":"system","subtype":"init","session_id":"s1","user_message_uuids":["n2"],"zeta_context_note":true}`))
	tr.Observe([]byte(`{"type":"result","subtype":"success","session_id":"s1","num_turns":0,"user_message_uuids":["n2"],"zeta_context_note":true}`))
	snap := tr.Snapshot("k", Meta{}, 0)
	if !snap.Busy || len(snap.Pending) != 1 {
		t.Fatalf("旁注帧误清了进行中轮次状态：busy=%v pending=%d", snap.Busy, len(snap.Pending))
	}
}
