package conv

import (
	"cmp"
	"encoding/json"
	"errors"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/dzshzx/Zeta/helper/host"
)

func TestAdoptHosts(t *testing.T) {
	h := newHarness(t)
	h.history = HistoryResult{Events: []HistoryEvent{histUser("u1", "跑个后台任务")}}
	pending := json.RawMessage(`{"type":"control_request","request_id":"p1","request":{"subtype":"can_use_tool","tool_name":"Bash","input":{"command":"ls"}}}`)
	h.m.Adopt([]Hosted{
		{Key: "idle", Session: "s0", Cwd: "/w"},
		{Key: "asking", Session: "s1", Cwd: "/w", Lines: 7, Busy: true, Pending: []json.RawMessage{pending}, Mode: "acceptEdits"},
		{Key: "tasks", Session: "s2", File: "/s2.jsonl", Cwd: "/w", Lines: 3, Tasks: 1},
	})

	// 闲着的不接也不动（留给看门狗），历史载完才接：两个都接上了，各从日志的下一行读起
	deadline := time.Now().Add(5 * time.Second)
	for {
		h.mu.Lock()
		n := len(h.attaches)
		h.mu.Unlock()
		if n == 2 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("接上的：%v", h.attaches)
		}
		time.Sleep(5 * time.Millisecond)
	}
	if got := slices.Sorted(slices.Values(h.attaches)); !reflect.DeepEqual(got, []string{"asking@8", "tasks@4"}) {
		t.Fatalf("接上的：%v", got)
	}

	// 客户端打开同一个会话拿到的就是接回的那个：还在回答，确认请求重新排上了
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
	// 答了确认，回答照常推回来
	h.call(1, "conv.answer", map[string]any{"conv": "a", "request_id": "p1", "reply": map[string]any{"kind": "allow"}})
	l := linkOf(t, h, "asking")
	if resp := l.lines("control_response"); len(resp) != 1 {
		t.Fatalf("应答：%v", resp)
	}
	h.feed(c, l, `{"type":"assistant","message":{"id":"m1","content":[{"type":"text","text":"好了"}]}}`, resultOK)
	if got := h.texts(1); !slices.Contains(got, "answer:好了") || h.state(1, "busy") != false {
		t.Fatalf("条目 %v，busy %v", got, h.state(1, "busy"))
	}

	// 再扫一次：已经接着的不再接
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

// 接不上托管进程：列表里说明原因，这一轮按结束算（不再显示在回答、确认请求不排上），之后发消息照常起新进程接着会话。
func TestReattachFails(t *testing.T) {
	h := newHarness(t)
	h.m.deps.Host.Attach = func(string, int) (Link, error) { return nil, errors.New("输出日志没了") }
	pending := json.RawMessage(`{"type":"control_request","request_id":"p1","request":{"subtype":"can_use_tool","tool_name":"Bash","input":{"command":"ls"}}}`)
	h.m.Adopt([]Hosted{{Key: "asking", Session: "s1", Cwd: "/w", Lines: 7, Busy: true, Ultracode: true, Pending: []json.RawMessage{pending}}})
	h.call(1, "conv.open", map[string]any{"conv": "a", "session": "s1", "cwd": "/w"})
	c := h.conv(1, "a")
	h.settle(c)
	wantUltracode(t, h, false, true)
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
	deadline := time.Now().Add(5 * time.Second)
	for {
		h.mu.Lock()
		n := len(h.attaches)
		h.mu.Unlock()
		if n == want {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("Adopt 未接上托管进程：%v", h.attaches)
		}
		time.Sleep(5 * time.Millisecond)
	}
}

// 同一批录制 stream-json 样本：实时 conv 消费与 host.Tracker -> conv.Adopt 交班恢复后的核心状态完全一致。
func TestHostTrackerAndConvAdoptParity(t *testing.T) {
	samples := []struct {
		name    string
		harness string
		lines   []string
	}{
		{
			name:    "claude_active_prompts_and_tasks",
			harness: "claude",
			lines: []string{
				`{"type":"system","subtype":"init","session_id":"s-claude","permissionMode":"default"}`,
				`{"type":"system","subtype":"status","permissionMode":"acceptEdits"}`,
				`{"type":"assistant","timestamp":"2026-12-06T08:00:00Z","message":{"id":"m1","content":[{"type":"tool_use","id":"tu_bash","name":"Bash","input":{"command":"sleep 30"}},{"type":"tool_use","id":"tu_agent","name":"Agent","input":{"description":"跑审查","prompt":"review code"}}]}}`,
				`{"type":"system","subtype":"task_started","task_id":"b1","tool_use_id":"tu_bash","task_type":"local_bash","description":"sleep 30"}`,
				`{"type":"system","subtype":"task_started","task_id":"ag1","tool_use_id":"tu_agent","task_type":"local_agent","description":"跑审查"}`,
				`{"type":"system","subtype":"background_tasks_changed","tasks":[{"task_id":"b1","task_type":"local_bash","description":"sleep 30"},{"task_id":"ag1","task_type":"local_agent","description":"跑审查"}]}`,
				`{"type":"control_request","request_id":"req_cancelled","request":{"subtype":"can_use_tool","tool_name":"Bash","tool_use_id":"tu_cancel","input":{"command":"rm -rf"}}}`,
				`{"type":"control_cancel_request","request_id":"req_cancelled"}`,
				`{"type":"control_request","request_id":"req_elicit","request":{"subtype":"elicitation","mcp_server_name":"srv","mode":"url","url":"https://example.com"}}`,
				`{"type":"system","subtype":"elicitation_complete","mcp_server_name":"srv","elicitation_id":"req_elicit"}`,
				`{"type":"control_request","request_id":"req_main","request":{"subtype":"can_use_tool","tool_name":"Bash","tool_use_id":"tu_main","input":{"command":"ls"}}}`,
				`{"type":"control_request","request_id":"req_sub","request":{"subtype":"can_use_tool","tool_name":"Bash","tool_use_id":"tu_sub","agent_id":"ag1","input":{"command":"pwd"}}}`,
			},
		},
		{
			name:    "codex_background_tools_and_tasks",
			harness: "codex",
			lines: []string{
				`{"type":"system","subtype":"init","session_id":"s-codex","permissionMode":"auto"}`,
				`{"type":"assistant","timestamp":"2026-12-06T08:01:00Z","message":{"id":"m2","content":[{"type":"tool_use","id":"tu_exec","name":"exec_command","input":{"cmd":"go test ./helper/..."}},{"type":"tool_use","id":"tu_spawn","name":"spawn_agent","input":{"prompt":"audit tracker"}}]}}`,
				`{"type":"system","subtype":"task_started","task_id":"cx1","tool_use_id":"tu_exec","task_type":"local_bash","description":"go test"}`,
				`{"type":"system","subtype":"task_started","task_id":"cx2","tool_use_id":"tu_spawn","task_type":"local_agent","description":"audit"}`,
				`{"type":"system","subtype":"background_tasks_changed","tasks":[{"task_id":"cx1","task_type":"local_bash","description":"go test"},{"task_id":"cx2","task_type":"local_agent","description":"audit"}]}`,
			},
		},
		{
			name:    "result_drops_main_prompt_keeps_subagent_and_task",
			harness: "claude",
			lines: []string{
				`{"type":"system","subtype":"init","session_id":"s-turn-end","permissionMode":"plan"}`,
				`{"type":"assistant","timestamp":"2026-12-06T08:02:00Z","message":{"id":"m3","content":[{"type":"tool_use","id":"tu_ag","name":"Agent","input":{"description":"后台检查","prompt":"check"}}]}}`,
				`{"type":"system","subtype":"task_started","task_id":"ag2","tool_use_id":"tu_ag","task_type":"local_agent","description":"后台检查"}`,
				`{"type":"system","subtype":"background_tasks_changed","tasks":[{"task_id":"ag2","task_type":"local_agent","description":"后台检查"}]}`,
				`{"type":"control_request","request_id":"req_m","request":{"subtype":"can_use_tool","tool_name":"Bash","tool_use_id":"tu_m","input":{"command":"echo 1"}}}`,
				`{"type":"control_request","request_id":"req_s","request":{"subtype":"can_use_tool","tool_name":"Bash","tool_use_id":"tu_s","agent_id":"ag2","input":{"command":"echo 2"}}}`,
				`{"type":"result","subtype":"success"}`,
			},
		},
		{
			name:    "conversation_reset_and_session_state_running",
			harness: "claude",
			lines: []string{
				`{"type":"system","subtype":"init","session_id":"s-before","permissionMode":"default"}`,
				`{"type":"result","subtype":"success"}`,
				`{"type":"conversation_reset","new_conversation_id":"s-after-clear"}`,
				`{"type":"system","subtype":"session_state_changed","state":"running"}`,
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

// 接管仍在运行的进程时：不把历史记录里的 effort 当成用户显式覆盖，且 initialize 返回的 current_model 覆盖历史变体模型 ID。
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

	// 接管时未从历史恢复为显式 effort 覆盖，且历史变体模型先占位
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
	h.feed(c, l, `{"type":"control_response","response":{"subtype":"success","request_id":"`+initReqID+`","response":{"current_model":"gemini-4-neon"}}}`)
	if got := h.state(1, "reported_model"); got != "gemini-4-neon" {
		t.Fatalf("initialize current_model 未覆盖历史变体模型：%v", got)
	}
}
