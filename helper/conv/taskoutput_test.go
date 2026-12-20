package conv

import (
	"encoding/json"
	"reflect"
	"testing"
	"time"

	"github.com/dzshzx/Zeta/helper/bridgeproto"
	"github.com/dzshzx/Zeta/helper/host"
	"github.com/dzshzx/Zeta/helper/transcript"
)

func TestTaskOutputWatchForRunningToolStep(t *testing.T) {
	old := taskOutputPoll
	taskOutputPoll = time.Hour
	t.Cleanup(func() { taskOutputPoll = old })

	h := newHarness(t)
	h.call(1, "conv.open", map[string]any{"conv": "a", "cwd": "/w"})
	h.call(1, "conv.send", map[string]any{"conv": "a", "text": "跑测试"})
	c, l := h.conv(1, "a"), h.link(0)
	h.feed(c, l, initLine("s1"))
	// 发起一个普通前台命令步骤（不进 background_tasks_changed）
	h.feed(c, l, busOut(bridgeproto.HarnessAgy, bridgeproto.AssistantMessageBody{
		MessageID: "m1",
		Blocks:    []bridgeproto.ContentBlock{{Type: "tool_use", ToolID: "cmd-1", ToolName: "exec_command", Input: json.RawMessage(`{"command":"go test ./..."}`)}},
	}))

	// 普通前台命令不得伪装进后台任务列表
	if list, _ := h.state(1, "tasks").([]any); len(list) != 0 {
		t.Fatalf("前台命令不应进入 tasks 列表：%v", list)
	}

	if v := h.call(1, "conv.task_output", map[string]any{"conv": "a", "task": "cmd-1", "watch": true}); v != nil {
		t.Fatalf("带 watch 的应答：%v", v)
	}
	answer := func(n int, text string) {
		t.Helper()
		req, id := waitRequest(t, l, "get_task_output", n)
		if req["task_id"] != "cmd-1" {
			t.Fatalf("第 %d 次 task_id = %v，应为 cmd-1", n, req["task_id"])
		}
		b, _ := json.Marshal(bridgeproto.TaskOutputResult{Output: text, TotalBytes: int64(len(text)), Truncated: false})
		h.respond(c, l, id, string(b), "")
	}

	// 1. 运行中轮询 + ANSI 剥离 + 不变去重
	answer(1, "\x1b[32mPASS\x1b[0m pkg1\n")
	if !tickTaskOutput(c, "cmd-1") {
		t.Fatal("运行中命令步骤应继续排下一次轮询")
	}
	answer(2, "\x1b[32mPASS\x1b[0m pkg1\n") // 相同内容不重复推送
	if !tickTaskOutput(c, "cmd-1") {
		t.Fatal("运行中命令步骤去重后应继续排下一次轮询")
	}
	answer(3, "PASS pkg1\nPASS pkg2\n")
	if got := h.taskOutputs(1, "cmd-1"); !reflect.DeepEqual(got, []string{"PASS pkg1\n", "PASS pkg1\nPASS pkg2\n"}) {
		t.Fatalf("推送输出不对：%q", got)
	}

	// 2. 退后台 silent 停表，回到前台恢复
	h.call(1, "conv.options", map[string]any{"conv": "a", "options": map[string]any{"away": true, "silent": true}})
	if tickTaskOutput(c, "cmd-1") {
		t.Fatal("silent 后轮询定时器应停止")
	}
	h.call(1, "conv.options", map[string]any{"conv": "a", "options": map[string]any{"away": false, "silent": false}})
	answer(4, "PASS pkg1\nPASS pkg2\nPASS pkg3\n")
	if got := h.taskOutputs(1, "cmd-1"); len(got) != 4 || got[3] != "PASS pkg1\nPASS pkg2\nPASS pkg3\n" {
		t.Fatalf("唤醒恢复后输出不对：%q", got)
	}

	// 3. 步骤结束后做最后一次刷新并自然停表
	h.feed(c, l, busOut(bridgeproto.HarnessAgy, bridgeproto.ToolResultBody{ToolCallID: "cmd-1", Status: bridgeproto.ToolCompleted, Text: "done"}))
	if !tickTaskOutput(c, "cmd-1") {
		t.Fatal("步骤刚结束应做最后一次刷新")
	}
	answer(5, "PASS pkg1\nPASS pkg2\nPASS pkg3\nDONE\n")
	if tickTaskOutput(c, "cmd-1") {
		t.Fatal("步骤结束后不应再排下一次轮询")
	}
	if n := len(l.lines("control_request/get_task_output")); n != 5 {
		t.Fatalf("步骤结束后不应再发 get_task_output，实际 %d 次", n)
	}
	if got := h.taskOutputs(1, "cmd-1"); len(got) != 5 || got[4] != "PASS pkg1\nPASS pkg2\nPASS pkg3\nDONE\n" {
		t.Fatalf("终态尾日志不对：%q", got)
	}
}

func TestTaskOutputWatchByToolUseIDResolvesBackgroundTask(t *testing.T) {
	old := taskOutputPoll
	taskOutputPoll = time.Hour
	t.Cleanup(func() { taskOutputPoll = old })

	h := newHarness(t)
	h.call(1, "conv.open", map[string]any{"conv": "a", "cwd": "/w"})
	h.call(1, "conv.send", map[string]any{"conv": "a", "text": "后台跑命令"})
	c, l := h.conv(1, "a"), h.link(0)
	h.feed(c, l,
		initLine("s1"),
		busOut(bridgeproto.HarnessAgy, bridgeproto.AssistantMessageBody{
			MessageID: "m1",
			Blocks:    []bridgeproto.ContentBlock{{Type: "tool_use", ToolID: "toolu_bg1", ToolName: "Bash", Input: json.RawMessage(`{"command":"npm run dev","run_in_background":true}`)}},
		}),
		busOut(bridgeproto.HarnessAgy, bridgeproto.TaskStartedBody{
			TaskID:      "b1",
			ToolUseID:   "toolu_bg1",
			TaskType:    bridgeproto.TaskTypeLocalBash,
			Description: "dev server",
		}),
		busOut(bridgeproto.HarnessAgy, bridgeproto.BackgroundTasksChangedBody{
			Tasks: []bridgeproto.BackgroundTaskSummary{{
				TaskID:      "b1",
				TaskType:    bridgeproto.TaskTypeLocalBash,
				Description: "dev server",
			}},
		}),
		// 转后台后工具步骤自身返回已转后台结果，但后台任务仍在运行
		busOut(bridgeproto.HarnessAgy, bridgeproto.ToolResultBody{
			ToolCallID: "toolu_bg1",
			Status:     bridgeproto.ToolCompleted,
			Text:       "Command running in background with ID: b1",
		}),
	)

	h.call(1, "conv.task_output", map[string]any{"conv": "a", "task": "toolu_bg1", "watch": true})
	req1, id1 := waitRequest(t, l, "get_task_output", 1)
	if req1["task_id"] != "b1" {
		t.Fatalf("按 step.ID 订阅应转查后台任务 b1，实际：%v", req1["task_id"])
	}
	h.respond(c, l, id1, `{"output":"listening :3000\n","total_bytes":16,"truncated":false}`, "")
	if got := h.taskOutputs(1, "toolu_bg1"); !reflect.DeepEqual(got, []string{"listening :3000\n"}) {
		t.Fatalf("应按订阅的 toolu_bg1 回推，实际：%q", got)
	}

	if !tickTaskOutput(c, "toolu_bg1") {
		t.Fatal("后台任务仍在跑时应继续轮询")
	}
	req2, id2 := waitRequest(t, l, "get_task_output", 2)
	if req2["task_id"] != "b1" {
		t.Fatalf("第 2 次应继续查 b1，实际：%v", req2["task_id"])
	}
	h.respond(c, l, id2, `{"output":"listening :3000\nready\n","total_bytes":22,"truncated":false}`, "")

	// 后台任务结束后停表
	h.feed(c, l, busOut(bridgeproto.HarnessAgy, bridgeproto.TaskCompletedBody{
		TaskID:  "b1",
		Status:  "completed",
		Summary: "exit 0",
	}))
	if !tickTaskOutput(c, "toolu_bg1") {
		t.Fatal("任务刚结束应做最后一次刷新")
	}
	_, id3 := waitRequest(t, l, "get_task_output", 3)
	h.respond(c, l, id3, `{"output":"listening :3000\nready\nexit 0\n","total_bytes":29,"truncated":false}`, "")
	if tickTaskOutput(c, "toolu_bg1") {
		t.Fatal("后台任务结束后不应继续轮询")
	}
}

func TestSyncLiveOutputFlagLifecycle(t *testing.T) {
	h := newHarness(t)
	h.call(1, "conv.open", map[string]any{"conv": "a", "cwd": "/w"})
	h.call(1, "conv.send", map[string]any{"conv": "a", "text": "跑测试"})
	c, l := h.conv(1, "a"), h.link(0)
	h.feed(c, l, initLine("s1"))

	stepLive := func(stepID string) bool {
		h.settle(c)
		var got bool
		_, _ = c.Call(func() (any, error) {
			if s, ok := findWorkToolStep(c.r.Items, "", stepID); ok {
				got = s.Look.LiveOutput
			}
			return nil, nil
		})
		return got
	}

	// 1. 运行中主机命令（run_command）置 LiveOutput=true；手机工具 shell 与普通 read_file 保持 false。
	h.feed(c, l, busOut(bridgeproto.HarnessAgy, bridgeproto.AssistantMessageBody{
		MessageID: "m1",
		Blocks: []bridgeproto.ContentBlock{
			{Type: "tool_use", ToolID: "cmd-1", ToolName: "run_command", Input: json.RawMessage(`{"CommandLine":"go test ./..."}`)},
			{Type: "tool_use", ToolID: "phone-1", ToolName: "mcp__phone__shell", Input: json.RawMessage(`{"command":"id"}`)},
			{Type: "tool_use", ToolID: "read-1", ToolName: "read_file", Input: json.RawMessage(`{"Path":"/a.go"}`)},
		},
	}))
	if !stepLive("cmd-1") {
		t.Fatal("运行中 run_command 步骤的 Look.LiveOutput 应为 true")
	}
	if stepLive("phone-1") {
		t.Fatal("手机工具 mcp__phone__shell 的 Look.LiveOutput 应为 false")
	}
	if stepLive("read-1") {
		t.Fatal("read_file 步骤的 Look.LiveOutput 应为 false")
	}

	// 2. 非后台命令结束：LiveOutput 变为 false。
	h.feed(c, l, busOut(bridgeproto.HarnessAgy, bridgeproto.ToolResultBody{ToolCallID: "cmd-1", Status: bridgeproto.ToolCompleted, Text: "PASS"}))
	if stepLive("cmd-1") {
		t.Fatal("已结束非后台命令的 Look.LiveOutput 应为 false")
	}

	// 3. 转后台命令：步骤返回 Success 后仍因关联运行中可读后台任务保持 LiveOutput=true；后台任务结束后变 false。
	h.feed(c, l,
		busOut(bridgeproto.HarnessAgy, bridgeproto.AssistantMessageBody{
			MessageID: "m2",
			Blocks:    []bridgeproto.ContentBlock{{Type: "tool_use", ToolID: "bg-1", ToolName: "run_command", Input: json.RawMessage(`{"CommandLine":"npm run dev"}`)}},
		}),
		busOut(bridgeproto.HarnessAgy, bridgeproto.TaskStartedBody{
			TaskID:      "b1",
			ToolUseID:   "bg-1",
			TaskType:    bridgeproto.TaskTypeLocalBash,
			Description: "dev server",
		}),
		busOut(bridgeproto.HarnessAgy, bridgeproto.BackgroundTasksChangedBody{
			Tasks: []bridgeproto.BackgroundTaskSummary{{
				TaskID:      "b1",
				TaskType:    bridgeproto.TaskTypeLocalBash,
				Description: "dev server",
			}},
		}),
		busOut(bridgeproto.HarnessAgy, bridgeproto.ToolResultBody{ToolCallID: "bg-1", Status: bridgeproto.ToolCompleted, Text: "running in background"}),
	)
	if !stepLive("bg-1") {
		t.Fatal("关联运行中可读后台任务的步骤 Look.LiveOutput 应保持 true")
	}
	h.feed(c, l, busOut(bridgeproto.HarnessAgy, bridgeproto.TaskCompletedBody{
		TaskID:  "b1",
		Status:  "completed",
		Summary: "exit 0",
	}))
	if stepLive("bg-1") {
		t.Fatal("后台任务结束后步骤 Look.LiveOutput 应置为 false")
	}

	// 4. 运行中命令遇到进程退出：LiveOutput 自动清为 false。
	h.feed(c, l, busOut(bridgeproto.HarnessAgy, bridgeproto.AssistantMessageBody{
		MessageID: "m3",
		Blocks:    []bridgeproto.ContentBlock{{Type: "tool_use", ToolID: "cmd-exit", ToolName: "exec_command", Input: json.RawMessage(`{"command":"sleep 99"}`)}},
	}))
	if !stepLive("cmd-exit") {
		t.Fatal("运行中 exec_command 步骤的 Look.LiveOutput 应为 true")
	}
	l.emit(host.Exit{Code: 0})
	if stepLive("cmd-exit") {
		t.Fatal("进程退出后步骤 Look.LiveOutput 应清为 false")
	}

	// 5. 死进程对话被替换进带残留 LiveOutput=true 的新 reducer（如历史合并场景）时，首次 sync 仍须将其清零；
	// copyItems 产出的分支副本也应立即清掉 LiveOutput。
	_, _ = c.Call(func() (any, error) {
		stale := &transcript.Step{
			Kind:   transcript.StepTool,
			ID:     "stale-bg",
			Name:   "Bash",
			Status: transcript.ToolSuccess,
			Look:   transcript.Look{LiveOutput: true},
		}
		it := &transcript.Item{Kind: transcript.KindWork, ID: "w-stale", Steps: []*transcript.Step{stale}}
		if copied := copyItems([]*transcript.Item{it}); copied[0].Steps[0].Look.LiveOutput {
			t.Error("copyItems 复制出的分支步骤不应保留 LiveOutput=true")
		}
		next := transcript.New("h-")
		next.Items = []*transcript.Item{it}
		c.r = next
		c.syncLiveOutputSteps()
		if stale.Look.LiveOutput {
			t.Error("无活跃进程时替换进来的 reducer 残留 LiveOutput=true 应被清零")
		}
		return nil, nil
	})
}
