package conv

import (
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/dzshzx/Zeta/helper/bridgeproto"
	"github.com/dzshzx/Zeta/helper/host"
)

func TestAdoptHosts(t *testing.T) {
	h := newHarness(t)
	h.history = HistoryResult{Events: []HistoryEvent{histUser("u1", "跑个后台任务")}}
	pending := json.RawMessage(busOut(bridgeproto.HarnessAgy, bridgeproto.PermissionRequestBody{
		RequestID: "p1", ToolName: "run_command", Input: json.RawMessage(`{"CommandLine":"ls"}`),
	}))
	h.m.Adopt([]Hosted{
		{Key: "idle", Session: "s0", Cwd: "/w", Harness: "agy"},
		{Key: "asking", Session: "s1", Cwd: "/w", Harness: "agy", Lines: 7, Busy: true, Pending: []json.RawMessage{pending}, Mode: "acceptEdits"},
		{Key: "tasks", Session: "s2", File: "/s2.jsonl", Cwd: "/w", Harness: "agy", Lines: 3, Tasks: 1},
	})

	waitAttachCount(t, h, 2)
	if got := slices.Sorted(slices.Values(h.attaches)); !reflect.DeepEqual(got, []string{"asking@8", "tasks@4"}) {
		t.Fatalf("接上的：%v", got)
	}

	h.call(1, "conv.open", map[string]any{"conv": "a", "session": "s1", "cwd": "/w"})
	c := h.conv(1, "a")
	h.settle(c)
	prompts, _ := h.state(1, "prompts").([]any)
	if h.state(1, "busy") != true || h.state(1, "process") != true || len(prompts) != 1 {
		t.Fatalf("busy %v process %v prompts %v", h.state(1, "busy"), h.state(1, "process"), prompts)
	}
	if mode := h.state(1, "mode").(map[string]any); mode["process"] != "acceptEdits" {
		t.Fatalf("权限模式：%v", mode)
	}
	h.call(1, "conv.answer", map[string]any{"conv": "a", "request_id": "p1", "reply": map[string]any{"kind": "allow"}})
	l := linkOf(t, h, "asking")
	if resp := l.lines("control_response"); len(resp) != 1 {
		t.Fatalf("应答：%v", resp)
	}
	h.feed(c, l, busOut(bridgeproto.HarnessAgy, bridgeproto.AssistantMessageBody{
		MessageID: "m1", Blocks: []bridgeproto.ContentBlock{{Type: "text", Text: "好了"}},
	}), resultOK)
	if got := h.texts(1); !slices.Contains(got, "answer:好了") || h.state(1, "busy") != false {
		t.Fatalf("条目 %v，busy %v", got, h.state(1, "busy"))
	}

	h.m.Adopt([]Hosted{{Key: "asking", Session: "s1", Busy: true}})
	if len(h.attaches) != 2 {
		t.Fatalf("重复处理：接上 %v", h.attaches)
	}
}

func linkOf(t *testing.T, h *harness, key string) *fakeLink {
	t.Helper()
	h.mu.Lock()
	defer h.mu.Unlock()
	for _, l := range h.links {
		if l.key == key {
			return l
		}
	}
	t.Fatalf("没有接上 %s", key)
	return nil
}

func TestReattachFails(t *testing.T) {
	h := newHarness(t)
	h.m.deps.Host.Attach = func(string, int) (Link, error) { return nil, errors.New("输出日志没了") }
	pending := json.RawMessage(busOut(bridgeproto.HarnessAgy, bridgeproto.PermissionRequestBody{
		RequestID: "p1", ToolName: "run_command", Input: json.RawMessage(`{"CommandLine":"ls"}`),
	}))
	h.m.Adopt([]Hosted{{Key: "asking", Session: "s1", Cwd: "/w", Harness: "agy", Lines: 7, Busy: true, Pending: []json.RawMessage{pending}}})
	h.call(1, "conv.open", map[string]any{"conv": "a", "session": "s1", "cwd": "/w"})
	c := h.conv(1, "a")
	h.settle(c)
	prompts, _ := h.state(1, "prompts").([]any)
	if got := h.texts(1); !reflect.DeepEqual(got, []string{"notice:重新连接后台进程失败：输出日志没了"}) ||
		h.state(1, "busy") != false || h.state(1, "process") != false || len(prompts) != 0 {
		t.Fatalf("条目 %v，busy %v，process %v，prompts %v", got, h.state(1, "busy"), h.state(1, "process"), prompts)
	}
	h.call(1, "conv.send", map[string]any{"conv": "a", "text": "接着"})
	if len(h.starts) != 1 || !strings.Contains(strings.Join(h.starts[0].Args, " "), "--resume s1") {
		t.Fatalf("接不上之后起的进程：%v", h.starts)
	}
}

type parityTaskSummary struct {
	ID        string
	Kind      string
	Command   string
	ToolUseID string
}

type parityConvSummary struct {
	Session   string
	Busy      bool
	Mode      string
	PromptIDs []string
	TaskCount int
	Tasks     []parityTaskSummary
}

func readParitySummary(h *harness, client int) parityConvSummary {
	st := h.client(client).state
	var mode string
	if m, ok := st["mode"].(map[string]any); ok {
		mode, _ = m["process"].(string)
	}
	var promptIDs []string
	if ps, ok := st["prompts"].([]any); ok {
		for _, item := range ps {
			if pm, ok := item.(map[string]any); ok {
				id, _ := pm["request_id"].(string)
				promptIDs = append(promptIDs, id)
			}
		}
	}
	var taskList []parityTaskSummary
	if ts, ok := st["tasks"].([]any); ok {
		for _, item := range ts {
			tm, _ := item.(map[string]any)
			id, _ := tm["id"].(string)
			kind, _ := tm["kind"].(string)
			cmd, _ := tm["command"].(string)
			useID, _ := tm["tool_use_id"].(string)
			taskList = append(taskList, parityTaskSummary{ID: id, Kind: kind, Command: cmd, ToolUseID: useID})
		}
	}
	slices.SortFunc(taskList, func(a, b parityTaskSummary) int { return cmp.Compare(a.ID, b.ID) })
	sess, _ := st["session"].(string)
	busy, _ := st["busy"].(bool)
	return parityConvSummary{
		Session:   sess,
		Busy:      busy,
		Mode:      mode,
		PromptIDs: promptIDs,
		TaskCount: len(taskList),
		Tasks:     taskList,
	}
}

func runLiveParitySample(t *testing.T, harnessName string, lines []string) parityConvSummary {
	t.Helper()
	live := newHarness(t)
	live.call(1, "conv.open", map[string]any{"conv": "a", "cwd": "/w", "harness": harnessName})
	live.call(1, "conv.send", map[string]any{"conv": "a", "text": "start"})
	cLive, lLive := live.conv(1, "a"), live.link(0)
	live.feed(cLive, lLive, lines...)
	return readParitySummary(live, 1)
}

func runAdoptedParitySample(t *testing.T, name, harnessName string, lines []string) parityConvSummary {
	t.Helper()
	tr := host.NewTracker("")
	for _, line := range lines {
		tr.Observe([]byte(line))
	}
	snap := tr.Snapshot("k-"+name, host.Meta{Harness: harnessName, Cwd: "/w"}, 0)
	if !snap.Active() {
		t.Fatalf("样本 %s 结束后快照应保持 Active：%#v", name, snap)
	}

	adopted := newHarness(t)
	adopted.m.Adopt([]Hosted{{
		Key:        snap.Key,
		Cwd:        snap.Meta.Cwd,
		Harness:    snap.Meta.Harness,
		Session:    snap.Meta.Session,
		Lines:      snap.Lines,
		Busy:       snap.Busy,
		Pending:    snap.Pending,
		Mode:       snap.Mode,
		Tasks:      snap.Tasks,
		TaskEvents: snap.TaskEvents,
	}})
	waitAttachCount(t, adopted, 1)
	adopted.call(1, "conv.open", map[string]any{"conv": "a", "session": snap.Meta.Session, "cwd": "/w", "harness": harnessName})
	adopted.settle(adopted.conv(1, "a"))
	return readParitySummary(adopted, 1)
}

func waitAttachCount(t *testing.T, h *harness, want int) {
	t.Helper()
	waitFor(t, fmt.Sprintf("接上 %d 个托管进程", want), func() bool {
		h.mu.Lock()
		defer h.mu.Unlock()
		return len(h.attaches) == want
	})
}

func waitProcess(t *testing.T, h *harness, c *Conversation) {
	t.Helper()
	waitFor(t, "对话接上托管进程", func() bool { h.settle(c); return h.state(1, "process") == true })
}

func TestHostTrackerAndConvAdoptParity(t *testing.T) {
	samples := []struct {
		name    string
		harness string
		lines   []string
	}{
		{
			name:    "agy_active_prompts_and_tasks",
			harness: "agy",
			lines: []string{
				busOutHdr(bridgeproto.Header{Harness: "agy", SessionID: "s-agy"}, bridgeproto.SessionInitBody{SessionID: "s-agy", Mode: bridgeproto.ModeState{Canonical: "default"}}),
				busOut("agy", bridgeproto.StatusUpdateBody{Mode: &bridgeproto.ModeState{Canonical: "acceptEdits", Native: "accept-edits"}}),
				busOutHdr(bridgeproto.Header{Harness: "agy", TimestampMs: 1796544000000}, bridgeproto.ToolCallBody{ToolCallID: "tu_cmd", Name: "run_command", RawInput: json.RawMessage(`{"CommandLine":"sleep 30"}`)}),
				busOutHdr(bridgeproto.Header{Harness: "agy", TimestampMs: 1796544000000}, bridgeproto.ToolCallBody{ToolCallID: "tu_agent", Name: "invoke_subagent", RawInput: json.RawMessage(`{"Role":"跑审查","Prompt":"review code"}`)}),
				busOut("agy", bridgeproto.TaskStartedBody{TaskID: "b1", ToolUseID: "tu_cmd", TaskType: bridgeproto.TaskTypeLocalBash, Description: "sleep 30"}),
				busOut("agy", bridgeproto.TaskStartedBody{TaskID: "ag1", ToolUseID: "tu_agent", TaskType: bridgeproto.TaskTypeLocalAgent, Description: "跑审查"}),
				busOut("agy", bridgeproto.BackgroundTasksChangedBody{Tasks: []bridgeproto.BackgroundTaskSummary{
					{TaskID: "b1", TaskType: bridgeproto.TaskTypeLocalBash, Description: "sleep 30"},
					{TaskID: "ag1", TaskType: bridgeproto.TaskTypeLocalAgent, Description: "跑审查"},
				}}),
				busOut("agy", bridgeproto.PermissionRequestBody{RequestID: "req_cancelled", ToolName: "run_command", ToolCallID: "tu_cancel", Input: json.RawMessage(`{"CommandLine":"rm -rf"}`)}),
				busOut("agy", bridgeproto.PromptCancelBody{RequestID: "req_cancelled"}),
				busOut("agy", bridgeproto.ElicitationRequestBody{RequestID: "req_elicit", ServerName: "srv", Mode: "url", URL: "https://example.com"}),
				busOut("agy", bridgeproto.ElicitationCompleteBody{RequestID: "req_elicit", ServerName: "srv"}),
				busOut("agy", bridgeproto.PermissionRequestBody{RequestID: "req_main", ToolName: "run_command", ToolCallID: "tu_main", Input: json.RawMessage(`{"CommandLine":"ls"}`)}),
				busOut("agy", bridgeproto.PermissionRequestBody{RequestID: "req_sub", ToolName: "run_command", ToolCallID: "tu_sub", AgentID: "ag1", Input: json.RawMessage(`{"CommandLine":"pwd"}`)}),
			},
		},
		{
			name:    "codex_background_tools_and_tasks",
			harness: "codex",
			lines: []string{
				busOutHdr(bridgeproto.Header{Harness: "codex", SessionID: "s-codex"}, bridgeproto.SessionInitBody{SessionID: "s-codex", Mode: bridgeproto.ModeState{Canonical: "auto"}}),
				busOutHdr(bridgeproto.Header{Harness: "codex", TimestampMs: 1796544060000}, bridgeproto.ToolCallBody{ToolCallID: "tu_exec", Name: "exec_command", RawInput: json.RawMessage(`{"cmd":"go test ./helper/..."}`)}),
				busOutHdr(bridgeproto.Header{Harness: "codex", TimestampMs: 1796544060000}, bridgeproto.ToolCallBody{ToolCallID: "tu_spawn", Name: "spawn_agent", RawInput: json.RawMessage(`{"prompt":"audit tracker"}`)}),
				busOut("codex", bridgeproto.TaskStartedBody{TaskID: "cx1", ToolUseID: "tu_exec", TaskType: bridgeproto.TaskTypeLocalBash, Description: "go test"}),
				busOut("codex", bridgeproto.TaskStartedBody{TaskID: "cx2", ToolUseID: "tu_spawn", TaskType: bridgeproto.TaskTypeLocalAgent, Description: "audit"}),
				busOut("codex", bridgeproto.BackgroundTasksChangedBody{Tasks: []bridgeproto.BackgroundTaskSummary{
					{TaskID: "cx1", TaskType: bridgeproto.TaskTypeLocalBash, Description: "go test"},
					{TaskID: "cx2", TaskType: bridgeproto.TaskTypeLocalAgent, Description: "audit"},
				}}),
			},
		},
		{
			name:    "result_drops_main_prompt_keeps_subagent_and_task",
			harness: "agy",
			lines: []string{
				busOutHdr(bridgeproto.Header{Harness: "agy", SessionID: "s-turn-end"}, bridgeproto.SessionInitBody{SessionID: "s-turn-end", Mode: bridgeproto.ModeState{Canonical: "plan"}}),
				busOutHdr(bridgeproto.Header{Harness: "agy", TimestampMs: 1796544120000}, bridgeproto.ToolCallBody{ToolCallID: "tu_ag", Name: "invoke_subagent", RawInput: json.RawMessage(`{"Role":"后台检查","Prompt":"check"}`)}),
				busOut("agy", bridgeproto.TaskStartedBody{TaskID: "ag2", ToolUseID: "tu_ag", TaskType: bridgeproto.TaskTypeLocalAgent, Description: "后台检查"}),
				busOut("agy", bridgeproto.BackgroundTasksChangedBody{Tasks: []bridgeproto.BackgroundTaskSummary{{TaskID: "ag2", TaskType: bridgeproto.TaskTypeLocalAgent, Description: "后台检查"}}}),
				busOut("agy", bridgeproto.PermissionRequestBody{RequestID: "req_m", ToolName: "run_command", ToolCallID: "tu_m", Input: json.RawMessage(`{"CommandLine":"echo 1"}`)}),
				busOut("agy", bridgeproto.PermissionRequestBody{RequestID: "req_s", ToolName: "run_command", ToolCallID: "tu_s", AgentID: "ag2", Input: json.RawMessage(`{"CommandLine":"echo 2"}`)}),
				resultOK,
			},
		},
		{
			name:    "conversation_reset_and_session_state_running",
			harness: "agy",
			lines: []string{
				busOutHdr(bridgeproto.Header{Harness: "agy", SessionID: "s-before"}, bridgeproto.SessionInitBody{SessionID: "s-before", Mode: bridgeproto.ModeState{Canonical: "default"}}),
				resultOK,
				busOut("agy", bridgeproto.ConversationResetBody{NewSessionID: "s-after-clear", PreviousSessionID: "s-before"}),
				busOut("agy", bridgeproto.StatusUpdateBody{Status: bridgeproto.StatusRunning}),
			},
		},
	}

	for _, sample := range samples {
		t.Run(sample.name, func(t *testing.T) {
			want := runLiveParitySample(t, sample.harness, sample.lines)
			got := runAdoptedParitySample(t, sample.name, sample.harness, sample.lines)
			if !reflect.DeepEqual(got, want) {
				t.Fatalf("host.Tracker -> conv.Adopt 与实时 conv 状态不一致：\nadopt = %+v\nlive  = %+v", got, want)
			}
		})
	}
}

func TestAdoptIgnoresHistoryEffortAndUsesInitCurrentModel(t *testing.T) {
	h := newHarness(t)
	h.history = HistoryResult{
		Model:  "gemini-4-neon-xhigh",
		Effort: "xhigh",
		Events: []HistoryEvent{histUser("u1", "在跑了")},
	}
	h.m.Adopt([]Hosted{{
		Key:     "agy-live",
		Session: "s-agy-live",
		File:    "/agy-live.jsonl",
		Harness: "agy",
		Cwd:     "/w",
		Lines:   2,
		Busy:    true,
	}})
	waitAttachCount(t, h, 1)

	h.call(1, "conv.open", map[string]any{"conv": "a", "session": "s-agy-live", "cwd": "/w", "harness": "agy"})
	c := h.conv(1, "a")
	h.settle(c)

	if got := h.state(1, "effort"); got != nil {
		t.Fatalf("adopt 时不应从历史恢复 effort 显式覆盖，实际 %v", got)
	}
	if got := h.state(1, "reported_model"); got != "gemini-4-neon-xhigh" {
		t.Fatalf("initialize 前 reported_model = %v，want gemini-4-neon-xhigh", got)
	}

	l := linkOf(t, h, "agy-live")
	initReqs := l.lines("control_request/initialize")
	if len(initReqs) == 0 {
		t.Fatal("adopt 后未发出 initialize 请求")
	}
	initReqID := initReqs[0]["request_id"].(string)
	h.respond(c, l, initReqID, `{"current_model":"gemini-4-neon"}`, "")
	if got := h.state(1, "reported_model"); got != "gemini-4-neon" {
		t.Fatalf("initialize current_model 未覆盖历史变体模型：%v", got)
	}
}

func TestAdoptClearsStalePendingPromptsOnInitialize(t *testing.T) {
	staleQuestion := json.RawMessage(busOut(bridgeproto.HarnessAgy, bridgeproto.PermissionRequestBody{
		RequestID: "agy-elicit-stale-1",
		ToolName:  "ask_question",
		NoClarify: true,
		Input:     json.RawMessage(`{"questions":[{"question":"采用哪一档？","options":["A","B"]}]}`),
	}))

	cases := []struct {
		name           string
		pendingPrompts []json.RawMessage
	}{
		{name: "new_bridge_empty_slice", pendingPrompts: []json.RawMessage{}},
		{name: "legacy_bridge_omitted_field", pendingPrompts: nil},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			h := newHarness(t)
			h.m.Adopt([]Hosted{{
				Key:     "agy-stale-" + tc.name,
				Session: "s-stale-" + tc.name,
				Cwd:     "/w",
				Harness: "agy",
				Lines:   10,
				Busy:    true,
				Pending: []json.RawMessage{staleQuestion},
			}})
			waitAttachCount(t, h, 1)

			h.call(1, "conv.open", map[string]any{"conv": "a", "session": "s-stale-" + tc.name, "cwd": "/w", "harness": "agy"})
			c := h.conv(1, "a")
			h.settle(c)

			l := linkOf(t, h, "agy-stale-"+tc.name)
			_, initID := lastRequest(t, l, "initialize")
			h.feed(c, l, busOut(bridgeproto.HarnessAgy, bridgeproto.ControlResponseBody{
				RequestID:      initID,
				OK:             true,
				PendingPrompts: tc.pendingPrompts,
				Result:         json.RawMessage(`{"session_id":"s-stale-` + tc.name + `"}`),
			}))
			if prompts, _ := h.state(1, "prompts").([]any); len(prompts) != 0 {
				t.Fatalf("initialize 对账后滞留弹窗未清空：%v", prompts)
			}
		})
	}
}
