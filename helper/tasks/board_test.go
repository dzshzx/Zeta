package tasks

import (
	"encoding/json"
	"fmt"
	"reflect"
	"testing"

	"github.com/dzshzx/Zeta/helper/bridgeproto"
)

// 后台任务清单的归约测试。
var (
	bashCall = bridgeproto.ToolCallBody{
		ToolCallID: "toolu_0",
		Name:       "run_command",
		RawInput:   json.RawMessage(`{"command":"echo hello-bg; sleep 300","description":"ticker in background","run_in_background":true}`),
	}
	bashListed = bridgeproto.BackgroundTasksChangedBody{
		Tasks: []bridgeproto.BackgroundTaskSummary{{TaskID: "bvsjk0cv8", TaskType: bridgeproto.TaskTypeLocalBash, Description: "ticker in background"}},
	}
	bashStarted = bridgeproto.TaskStartedBody{
		TaskID:         "bvsjk0cv8",
		ToolUseID:      "toolu_0",
		Description:    "ticker in background",
		IsBackgrounded: true,
		TaskType:       bridgeproto.TaskTypeLocalBash,
	}
	bashStopped = bridgeproto.TaskCompletedBody{
		TaskID:    "bvsjk0cv8",
		Status:    "stopped",
		Summary:   "ticker in background",
		EndTimeMs: 5000,
	}
	empty = bridgeproto.BackgroundTasksChangedBody{Tasks: []bridgeproto.BackgroundTaskSummary{}}
)

func (b *Board) seeBus(body bridgeproto.Body, now int64) bool {
	return b.ObserveBusFrame(bridgeproto.Frame{Kind: body.FrameKind()}, body, now)
}

func (b *Board) seeBusHdr(hdr bridgeproto.Header, body bridgeproto.Body, now int64) bool {
	hdr.Kind = body.FrameKind()
	return b.ObserveBusFrame(bridgeproto.Frame{Header: hdr}, body, now)
}

func eq[T comparable](t *testing.T, what string, got, want T) {
	t.Helper()
	if got != want {
		t.Errorf("%s = %v，应为 %v", what, got, want)
	}
}

func eqPtr[T comparable](t *testing.T, what string, got *T, want T) {
	t.Helper()
	if got == nil {
		t.Errorf("%s 没有，应为 %v", what, want)
	} else if *got != want {
		t.Errorf("%s = %v，应为 %v", what, *got, want)
	}
}

func single(t *testing.T, b *Board) Task {
	t.Helper()
	list := b.Tasks()
	if len(list) != 1 {
		t.Fatalf("清单有 %d 项，应为 1：%v", len(list), list)
	}
	return list[0]
}

func TestBackgroundCommandStartsAndIsStopped(t *testing.T) {
	b := New()
	eq(t, "调用", b.seeBus(bashCall, 1000), false)
	// 清单先到，task_started 随后补上发起它的调用
	eq(t, "清单", b.seeBus(bashListed, 1000), true)
	eq(t, "开始", b.seeBus(bashStarted, 1001), true)
	task := single(t, b)
	eq(t, "id", task.ID, "bvsjk0cv8")
	eq(t, "kind", task.Kind, KindCommand)
	eq(t, "command", task.Command, "echo hello-bg; sleep 300")
	eq(t, "description", task.Description, "ticker in background")
	eq(t, "tool use", task.ToolUseID, "toolu_0")
	eq(t, "running && readable", task.Running() && task.Readable(), true)
	eq(t, "elapsed", task.ElapsedMs(5000), 4000)

	eq(t, "叫停", b.StopRequested("bvsjk0cv8"), true)
	eq(t, "stopping", single(t, b).Stopping, true)
	b.seeBus(bashStopped, 5002)
	b.seeBus(empty, 5003)
	stopped := single(t, b)
	eq(t, "state", stopped.State, StateStopped)
	eq(t, "stopping", stopped.Stopping, false)
	eqPtr(t, "ended", stopped.EndedAt, 5000)
	eq(t, "summary", stopped.Summary, "")
	eq(t, "elapsed", stopped.ElapsedMs(99_999), 4000)
}

func TestStartedBeforeListedIsKeptUntilItGoesToTheBackground(t *testing.T) {
	b := New()
	b.seeBus(bashCall, 1000)
	// 非后台化标记的前台任务只有 task_started，不进清单
	fg := bashStarted
	fg.IsBackgrounded = false
	eq(t, "开始", b.seeBus(fg, 1000), false)
	eq(t, "清单", len(b.Tasks()), 0)
	// 后来转到后台（清单里出现）时用当初记下的开始时间和命令
	eq(t, "列出", b.seeBus(bashListed, 3000), true)
	task := single(t, b)
	eq(t, "started", task.StartedAt, 1000)
	eq(t, "command", task.Command, "echo hello-bg; sleep 300")
}

func TestSubagentProgressAndReport(t *testing.T) {
	b := New()
	b.seeBus(bridgeproto.ToolCallBody{
		ToolCallID: "toolu_0",
		Name:       "invoke_subagent",
		RawInput:   json.RawMessage(`{"description":"look around","prompt":"look at the repo","subagent_type":"general-purpose","run_in_background":true}`),
	}, 0)
	b.seeBus(bridgeproto.BackgroundTasksChangedBody{
		Tasks: []bridgeproto.BackgroundTaskSummary{{TaskID: "aa26421d62638ceff", TaskType: bridgeproto.TaskTypeLocalAgent, SubagentType: "general-purpose", Description: "look around"}},
	}, 10)
	b.seeBus(bridgeproto.TaskStartedBody{
		TaskID:         "aa26421d62638ceff",
		ToolUseID:      "toolu_0",
		Description:    "look around",
		SubagentType:   "general-purpose",
		IsBackgrounded: true,
		TaskType:       bridgeproto.TaskTypeLocalAgent,
	}, 10)
	// 子代理自己的消息带 ParentAgentID，它的工具调用不算主对话的
	b.seeBusHdr(bridgeproto.Header{ParentAgentID: "toolu_0"}, bridgeproto.ToolCallBody{
		ToolCallID: "toolu_s0",
		Name:       "run_command",
		RawInput:   json.RawMessage(`{"command":"echo from-sub"}`),
	}, 20)
	if _, ok := b.calls.get("toolu_s0"); ok {
		t.Error("子代理里的调用不该记下")
	}
	eq(t, "进展", b.seeBus(bridgeproto.TaskProgressBody{
		TaskID:      "aa26421d62638ceff",
		Description: "Running sub cmd",
		ToolUses:    1,
	}, 3000), true)
	task := single(t, b)
	eq(t, "kind", task.Kind, KindAgent)
	eq(t, "agent type", task.AgentType, "general-purpose")
	eq(t, "command", task.Command, "look at the repo")
	eq(t, "progress", task.Progress, "Running sub cmd")
	eqPtr(t, "tool uses", task.ToolUses, 1)
	eq(t, "readable", task.Readable(), false)

	b.seeBus(bridgeproto.TaskCompletedBody{
		TaskID:    "aa26421d62638ceff",
		Status:    "completed",
		Summary:   "sub done REPORT",
		EndTimeMs: 6400,
	}, 6401)
	b.seeBus(empty, 6402)
	task = single(t, b)
	eq(t, "state", task.State, StateCompleted)
	eq(t, "summary", task.Summary, "sub done REPORT")
	eqPtr(t, "ended", task.EndedAt, 6400)
}

func TestCodexExecCommandIsALocalBashTask(t *testing.T) {
	b := New()
	b.seeBus(bridgeproto.ToolCallBody{
		ToolCallID: "toolu_1",
		Name:       "exec_command",
		RawInput:   json.RawMessage(`{"description":"watch events","cmd":"tail -f log"}`),
	}, 0)
	b.seeBus(bridgeproto.BackgroundTasksChangedBody{
		Tasks: []bridgeproto.BackgroundTaskSummary{{TaskID: "bmql5uhd1", TaskType: bridgeproto.TaskTypeLocalBash, Description: "watch events"}},
	}, 0)
	b.seeBus(bridgeproto.TaskStartedBody{
		TaskID:         "bmql5uhd1",
		ToolUseID:      "toolu_1",
		Description:    "watch events",
		IsBackgrounded: true,
		TaskType:       bridgeproto.TaskTypeLocalBash,
	}, 0)
	task := single(t, b)
	eq(t, "kind", task.Kind, KindCommand)
	eq(t, "command", task.Command, "tail -f log")
	eq(t, "readable", task.Readable(), true)
}

func TestDroppedWithoutAnOutcomeOrProcessGoneEndsIt(t *testing.T) {
	b := New()
	b.seeBus(bashListed, 0)
	eq(t, "消失", b.seeBus(empty, 700), true)
	eq(t, "state", single(t, b).State, StateEnded)
	eqPtr(t, "ended", single(t, b).EndedAt, 700)

	other := New()
	other.seeBus(bashListed, 0)
	eq(t, "进程没了", other.ProcessEnded(900), true)
	eq(t, "state", single(t, other).State, StateEnded)
	eq(t, "再一次", other.ProcessEnded(1000), false)
}

func TestFailedCommandKeepsItsExitSummary(t *testing.T) {
	b := New()
	b.seeBus(bashListed, 0)
	b.seeBus(bridgeproto.TaskCompletedBody{
		TaskID:  "bvsjk0cv8",
		Status:  "failed",
		Summary: `Background command "ticker in background" failed with exit code 1`,
	}, 50)
	task := single(t, b)
	eq(t, "state", task.State, StateFailed)
	eq(t, "summary", task.Summary, `Background command "ticker in background" failed with exit code 1`)
	eqPtr(t, "ended", task.EndedAt, 50)
}

func TestReplayFromTheHelperCarriesTheCallAndStartTime(t *testing.T) {
	b := New()
	ts := bridgeproto.TaskStartedBody{
		TaskID:      "bvsjk0cv8",
		ToolUseID:   "toolu_0",
		Description: "ticker in background",
		TaskType:    bridgeproto.TaskTypeLocalBash,
	}
	b.ObserveTaskStarted(bridgeproto.Frame{Kind: bridgeproto.KindTaskStarted}, ts, 9999, StartMeta{
		ToolName:  "run_command",
		ToolInput: json.RawMessage(`{"command":"make test"}`),
		At:        1234,
	})
	b.seeBus(bashListed, 9999)
	task := single(t, b)
	eq(t, "started", task.StartedAt, 1234)
	eq(t, "command", task.Command, "make test")
}

func TestResumedTaskRunsAgainAndOldFinishedOnesAreTrimmed(t *testing.T) {
	b := NewKeeping(2)
	b.seeBus(bashListed, 0)
	b.seeBus(bashStopped, 10)
	b.seeBus(bashListed, 20)
	eq(t, "state", single(t, b).State, StateRunning)
	if single(t, b).EndedAt != nil {
		t.Error("续跑后不该有结束时间")
	}
	for i := 1; i <= 4; i++ {
		b.seeBus(bridgeproto.BackgroundTasksChangedBody{
			Tasks: []bridgeproto.BackgroundTaskSummary{{TaskID: fmt.Sprintf("b%d", i), TaskType: bridgeproto.TaskTypeLocalBash, Description: fmt.Sprintf("t%d", i)}},
		}, int64(100*i))
	}
	b.seeBus(empty, 1000)
	var ids []string
	for _, task := range b.Tasks() {
		ids = append(ids, task.ID)
	}
	if !reflect.DeepEqual(ids, []string{"b4", "b3"}) {
		t.Errorf("清单是 %v，应为 [b4 b3]", ids)
	}
}

func TestStopAnsweredBus(t *testing.T) {
	b := New()
	b.seeBus(bashListed, 0)
	b.StopRequested("bvsjk0cv8")
	eq(t, "成功", b.StopAnsweredBus("bvsjk0cv8", bridgeproto.ControlResponseBody{RequestID: "c1", OK: true}), false)
	eq(t, "stopping", single(t, b).Stopping, true)
	eq(t, "出错", b.StopAnsweredBus("bvsjk0cv8", bridgeproto.ControlResponseBody{RequestID: "c1", OK: false, Error: "no such task"}), true)
	eq(t, "stopping", single(t, b).Stopping, false)
	eq(t, "不认识的任务", b.StopRequested("nope"), false)
}

func TestBusOutputResponse(t *testing.T) {
	ok := ParseBusOutput(bridgeproto.ControlResponseBody{
		RequestID: "c2",
		OK:        true,
		Result:    json.RawMessage(`{"output":"hello-bg\nsecond-line\n","total_bytes":21,"truncated":false}`),
	})
	eq(t, "ok", ok, Output{Text: "hello-bg\nsecond-line\n", TotalBytes: 21})
	failed := ParseBusOutput(bridgeproto.ControlResponseBody{
		RequestID: "c2",
		OK:        false,
		Error:     "get_task_output: no shell or Monitor task with that task_id in this session",
	})
	eq(t, "error", failed.Error, "get_task_output: no shell or Monitor task with that task_id in this session")
	eq(t, "没写原因", ParseBusOutput(bridgeproto.ControlResponseBody{OK: false}).Error, "未能读取输出")
}

func TestTerminalTextAndElapsed(t *testing.T) {
	eq(t, "颜色", PlainTerminalText("\x1b[31mred\x1b[0m plain"), "red plain")
	eq(t, "进度行", PlainTerminalText("10%\r50%\r100%\r\ndone"), "100%\ndone")
	eq(t, "OSC", PlainTerminalText("\x1b]0;title\x07a\x1b]8;;x\x1b\\b"), "ab")
	eq(t, "3 秒", FormatElapsedIn("", 3_400), "3 秒")
	eq(t, "2 分", FormatElapsedIn("", 125_000), "2 分 05 秒")
	eq(t, "1 小时", FormatElapsedIn("", 3_780_000), "1 小时 03 分")
	eq(t, "1 h", FormatElapsedIn("en", 3_780_000), "1 h 03 min")
	eq(t, "2 min", FormatElapsedIn("en", 125_000), "2 min 05 s")
}

func TestRunningTasksAreReplayedWithTheirCallAndStartTime(t *testing.T) {
	b := New()
	b.ObserveTaskStarted(bridgeproto.Frame{Kind: bridgeproto.KindTaskStarted}, bridgeproto.TaskStartedBody{
		TaskID: "b1", ToolUseID: "toolu_0", Description: "run tests", TaskType: bridgeproto.TaskTypeLocalBash,
	}, 9_999_999_999_999, StartMeta{
		ToolName:  "run_command",
		ToolInput: json.RawMessage(`{"command":"make test","run_in_background":true}`),
		At:        1795054409893,
	})
	b.ObserveTaskStarted(bridgeproto.Frame{Kind: bridgeproto.KindTaskStarted}, bridgeproto.TaskStartedBody{
		TaskID: "a1", ToolUseID: "toolu_1", Description: "review", TaskType: bridgeproto.TaskTypeLocalAgent,
	}, 9_999_999_999_999, StartMeta{
		ToolName:  "invoke_subagent",
		ToolInput: json.RawMessage(`{"prompt":"review it","subagent_type":"general-purpose"}`),
		At:        1795054440000,
	})
	b.seeBus(bridgeproto.BackgroundTasksChangedBody{
		Tasks: []bridgeproto.BackgroundTaskSummary{
			{TaskID: "b1", TaskType: bridgeproto.TaskTypeLocalBash, Description: "run tests"},
			{TaskID: "a1", TaskType: bridgeproto.TaskTypeLocalAgent, SubagentType: "general-purpose", Description: "review"},
		},
	}, 9_999_999_999_999)
	b.seeBus(bridgeproto.TaskProgressBody{
		TaskID: "a1", Description: "Running checks", ToolUses: 3,
	}, 9_999_999_999_999)

	byID := map[string]Task{}
	for _, task := range b.Tasks() {
		byID[task.ID] = task
	}
	if len(byID) != 2 {
		t.Fatalf("清单是 %v", byID)
	}
	eq(t, "b1 command", byID["b1"].Command, "make test")
	eq(t, "b1 started", byID["b1"].StartedAt, 1795054409893)
	eq(t, "a1 command", byID["a1"].Command, "review it")
	eq(t, "a1 started", byID["a1"].StartedAt, 1795054440000)
	eq(t, "a1 progress", byID["a1"].Progress, "Running checks")
	eqPtr(t, "a1 tool uses", byID["a1"].ToolUses, 3)
	eq(t, "都在跑", byID["a1"].Running() && byID["b1"].Running(), true)
	eq(t, "running", b.Running(), 2)
}

func TestTaskJSON(t *testing.T) {
	b := New()
	b.seeBus(bashCall, 1000)
	b.seeBus(bashListed, 1000)
	b.seeBus(bashStarted, 1001)
	data, err := json.Marshal(b.Tasks())
	if err != nil {
		t.Fatal(err)
	}
	want := `[{"id":"bvsjk0cv8","type":"local_bash","kind":"command","description":"ticker in background","command":"echo hello-bg; sleep 300","tool_use_id":"toolu_0","started_at":1000,"state":"running","running":true,"readable":true}]`
	eq(t, "JSON", string(data), want)
	data, _ = json.Marshal(ParseBusOutput(bridgeproto.ControlResponseBody{OK: false, Error: "x"}))
	eq(t, "output JSON", string(data), `{"text":"","total_bytes":0,"truncated":false,"error":"x"}`)
}

func TestRememberedCallsAreBounded(t *testing.T) {
	calls := func(b *Board, ids ...int) {
		var blocks []bridgeproto.ContentBlock
		for _, i := range ids {
			blocks = append(blocks, bridgeproto.ContentBlock{
				Type:     "tool_use",
				ToolID:   fmt.Sprintf("u%d", i),
				ToolName: "run_command",
				Input:    json.RawMessage(fmt.Sprintf(`{"command":"c%d"}`, i)),
			})
		}
		b.seeBus(bridgeproto.AssistantMessageBody{Blocks: blocks}, 0)
	}
	commandOf := func(i int) string {
		b := New()
		var first []int
		for n := range maxRemembered + 1 {
			first = append(first, n)
		}
		calls(b, first...)
		calls(b, 1)
		calls(b, maxRemembered+1)
		b.seeBus(bridgeproto.BackgroundTasksChangedBody{
			Tasks: []bridgeproto.BackgroundTaskSummary{{TaskID: "t", TaskType: bridgeproto.TaskTypeLocalBash, Description: "d"}},
		}, 0)
		b.seeBus(bridgeproto.TaskStartedBody{
			TaskID: "t", ToolUseID: fmt.Sprintf("u%d", i), Description: "d", TaskType: bridgeproto.TaskTypeLocalBash,
		}, 0)
		return single(t, b).Command
	}
	for i, want := range map[int]string{0: "", 1: "c1", 2: "", 3: "c3", maxRemembered: "c64", maxRemembered + 1: "c65"} {
		eq(t, fmt.Sprintf("u%d 起的任务的命令", i), commandOf(i), want)
	}
}

// 停下的子代理被 SendMessage 续派：引擎对同一个任务再发一次 task_started，带的是 SendMessage 调用。
// 发起它的仍是原来的 Agent 调用，子代理查看页按它找记录。
func TestResumedSubagentKeepsTheLaunchingCall(t *testing.T) {
	agent := bridgeproto.ToolCallBody{
		ToolCallID: "toolu_agent",
		Name:       "invoke_subagent",
		RawInput:   json.RawMessage(`{"description":"viewer","prompt":"build the viewer","subagent_type":"general-purpose","run_in_background":true}`),
	}
	send := bridgeproto.ToolCallBody{
		ToolCallID: "toolu_send",
		Name:       "send_message",
		RawInput:   json.RawMessage(`{"to":"a405","message":"go on"}`),
	}
	listed := bridgeproto.BackgroundTasksChangedBody{
		Tasks: []bridgeproto.BackgroundTaskSummary{{TaskID: "a405", TaskType: bridgeproto.TaskTypeLocalAgent, SubagentType: "general-purpose", Description: "viewer"}},
	}
	started := func(use string) bridgeproto.TaskStartedBody {
		return bridgeproto.TaskStartedBody{
			TaskID: "a405", ToolUseID: use, Description: "viewer", SubagentType: "general-purpose", IsBackgrounded: true, TaskType: bridgeproto.TaskTypeLocalAgent,
		}
	}
	for _, c := range []struct {
		name   string
		events []bridgeproto.Body
	}{
		{"已在清单里", []bridgeproto.Body{
			agent, listed, started("toolu_agent"),
			bridgeproto.TaskCompletedBody{TaskID: "a405", Status: "killed", EndTimeMs: 50},
			send, listed, started("toolu_send"),
		}},
		{"清单还没到", []bridgeproto.Body{
			agent, started("toolu_agent"), send, started("toolu_send"), listed,
		}},
	} {
		t.Run(c.name, func(t *testing.T) {
			b := New()
			for i, e := range c.events {
				b.seeBus(e, int64(10*i))
			}
			task := single(t, b)
			eq(t, "tool use", task.ToolUseID, "toolu_agent")
			eq(t, "command", task.Command, "build the viewer")
			eq(t, "kind", task.Kind, KindAgent)
			eq(t, "state", task.State, StateRunning)
		})
	}
}

func TestBoardRecognizesWorkflowAndSubagentTaskTypes(t *testing.T) {
	for _, taskType := range []string{"workflow_subagent", "in_process_teammate", "remote_agent", "workflow"} {
		if got := kindOf(taskType, ""); got != KindAgent {
			t.Errorf("%s -> %q, want %q", taskType, got, KindAgent)
		}
	}
	b := New()
	b.seeBus(bridgeproto.ToolCallBody{
		ToolCallID: "wf1",
		Name:       "run_workflow",
		RawInput:   json.RawMessage(`{"prompt":"run checks"}`),
	}, 100)
	b.seeBus(bridgeproto.TaskStartedBody{
		TaskID: "t_wf", ToolUseID: "wf1", TaskType: bridgeproto.TaskType("workflow_subagent"), Description: "workflow step",
	}, 110)
	b.seeBus(bridgeproto.BackgroundTasksChangedBody{
		Tasks: []bridgeproto.BackgroundTaskSummary{{TaskID: "t_wf", TaskType: bridgeproto.TaskType("workflow_subagent"), Description: "workflow step"}},
	}, 120)
	task := single(t, b)
	eq(t, "kind", task.Kind, KindAgent)
	eq(t, "command", task.Command, "run checks")
	eq(t, "tool_use_id", task.ToolUseID, "wf1")
}

func TestResumedFailedTaskResetsSummaryAndErrorOnTaskStarted(t *testing.T) {
	b := New()
	b.seeBus(bashCall, 100)
	b.seeBus(bashListed, 100)
	b.seeBus(bashStarted, 101)
	b.seeBus(bridgeproto.TaskCompletedBody{
		TaskID:    "bvsjk0cv8",
		Status:    "failed",
		Summary:   "命令以退出码 1 结束",
		EndTimeMs: 200,
	}, 201)

	failed := single(t, b)
	eq(t, "failed state", failed.State, StateFailed)
	eq(t, "failed summary", failed.Summary, "命令以退出码 1 结束")
	eqPtr(t, "failed ended", failed.EndedAt, 200)

	eq(t, "task_started 唤醒", b.seeBus(bashStarted, 300), true)
	resumed := single(t, b)
	eq(t, "resumed state", resumed.State, StateRunning)
	eq(t, "resumed stopping", resumed.Stopping, false)
	eq(t, "resumed summary", resumed.Summary, "")
	eq(t, "resumed error", resumed.Error, "")
	if resumed.EndedAt != nil {
		t.Fatalf("续派唤醒后不应保留结束时间：EndedAt=%v", *resumed.EndedAt)
	}
}
