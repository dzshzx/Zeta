package conv

import (
	"encoding/json"
	"testing"

	"github.com/dzshzx/Zeta/helper/bridgeproto"
	"github.com/dzshzx/Zeta/helper/sessionproto"
)

func TestSubagentControlRequiresLiveBridgeAndKnownAgent(t *testing.T) {
	h := newHarness(t)
	h.call(1, "conv.open", map[string]any{"conv": "a", "cwd": "/w", "harness": sessionproto.HarnessCodex})
	h.call(1, "conv.prepare", map[string]any{"conv": "a"})
	c, l := h.conv(1, "a"), h.link(0)
	h.feed(c, l,
		initLineFor(bridgeproto.HarnessCodex, "root"),
		busOut(bridgeproto.HarnessCodex, bridgeproto.BackgroundTasksChangedBody{
			Tasks: []bridgeproto.BackgroundTaskSummary{
				{TaskID: "child", TaskType: bridgeproto.TaskTypeLocalAgent},
				{TaskID: "shell", TaskType: bridgeproto.TaskTypeLocalBash},
			},
		}),
		busOut(bridgeproto.HarnessCodex, bridgeproto.TaskStartedBody{
			TaskID:    "child",
			ToolUseID: "launch",
			TaskType:  bridgeproto.TaskTypeLocalAgent,
		}),
	)
	send := func(id string) <-chan asked {
		return h.ask(1, "conv.subagent_control", map[string]any{"conv": "a", "operation": "send", "subagent_id": id, "text": "hello"})
	}
	if r := <-send("child"); r.err == nil {
		t.Fatal("没有声明控制能力的进程也收到了请求")
	}
	h.feed(c, l, initLineFor(bridgeproto.HarnessCodex, "root", sessionproto.SubagentControlCapability))
	for _, id := range []string{"unknown", "root", "", "shell"} {
		if r := <-send(id); r.err == nil {
			t.Errorf("放过了无效 ID %q", id)
		}
	}
	done := send("launch")
	req, rid := waitRequest(t, l, "subagent_control", 1)
	sub, _ := req["subagent"].(map[string]any)
	if sub["session_id"] != "root" || sub["subagent_id"] != "child" || sub["operation"] != "send" || sub["text"] != "hello" {
		t.Fatalf("请求 %v", req)
	}
	h.respond(c, l, rid, `{"can_send":true}`, "")
	if r := <-done; r.err != nil {
		t.Fatal(r.err)
	}
	stop := h.ask(1, "conv.stop_task", map[string]any{"conv": "a", "task": "child"})
	req, rid = waitRequest(t, l, "subagent_control", 2)
	sub, _ = req["subagent"].(map[string]any)
	if sub["operation"] != "stop" || sub["subagent_id"] != "child" {
		t.Fatalf("停止 %v", req)
	}
	h.respond(c, l, rid, "", "not active")
	if r := <-stop; r.err == nil {
		t.Fatal("后端拒绝时误报成功")
	}
	// D14: SubagentControlThread 收到空 Result 必须 fail-closed 报错。
	emptyRes := send("launch")
	_, rid = waitRequest(t, l, "subagent_control", 3)
	h.respond(c, l, rid, "", "")
	if r := <-emptyRes; r.err == nil {
		t.Fatal("SubagentControlThread 空 Result 必须 fail-closed 报错")
	}
	if len(l.lines("user")) > 0 || len(l.lines("control_request/interrupt")) > 0 || len(l.lines("control_request/stop_task")) > 0 {
		t.Fatal("操作发到了主对话或走了不支持的控制接口")
	}
}

func TestAgyDoesNotExposeTaskSubagentStop(t *testing.T) {
	h := newHarness(t)
	h.call(1, "conv.open", map[string]any{"conv": "a", "cwd": "/w"})
	h.call(1, "conv.prepare", map[string]any{"conv": "a"})
	c, l := h.conv(1, "a"), h.link(0)
	h.feed(c, l,
		initLine("root"),
		busOut(bridgeproto.HarnessAgy, bridgeproto.BackgroundTasksChangedBody{
			Tasks: []bridgeproto.BackgroundTaskSummary{
				{TaskID: "child", TaskType: bridgeproto.TaskTypeLocalAgent},
				{TaskID: "shell", TaskType: bridgeproto.TaskTypeLocalBash},
			},
		}),
	)
	if mode, _ := h.state(1, "agent_control").(string); mode != "" {
		t.Fatalf("Antigravity 不支持单停子代理，agent_control 应为空，实际 %q", mode)
	}
	action := func(id, op string) <-chan asked {
		return h.ask(1, "conv.subagent_control", map[string]any{"conv": "a", "operation": op, "subagent_id": id, "text": "hello"})
	}
	for _, tc := range []struct{ id, op string }{
		{"child", "query"},
		{"child", "stop"},
		{"child", "send"},
		{"shell", "stop"},
	} {
		if r := <-action(tc.id, tc.op); r.err == nil {
			t.Errorf("Antigravity 未声明子代理控制能力时，(%q, %q) 应被拒绝", tc.id, tc.op)
		}
	}
	if len(l.lines("control_request/stop_task")) != 0 || len(l.lines("control_request/subagent_control")) != 0 {
		t.Fatalf("Antigravity 不应下发 stop_task 或 subagent_control 控制请求：%v %v",
			l.lines("control_request/stop_task"), l.lines("control_request/subagent_control"))
	}
}

func TestMainInterruptKeepsAgentPermission(t *testing.T) {
	h := newHarness(t)
	h.call(1, "conv.open", map[string]any{"conv": "a", "cwd": "/w", "harness": sessionproto.HarnessCodex})
	h.call(1, "conv.send", map[string]any{"conv": "a", "text": "go"})
	c, l := h.conv(1, "a"), h.link(0)
	h.feed(c, l,
		initLineFor(bridgeproto.HarnessCodex, "root", sessionproto.SubagentControlCapability),
		busOut(bridgeproto.HarnessCodex, bridgeproto.PermissionRequestBody{
			RequestID:  "child-prompt",
			ToolCallID: "cmd",
			ToolName:   "exec_command",
			Input:      json.RawMessage(`{"command":"pwd"}`),
			AgentID:    "child",
		}),
	)
	h.call(1, "conv.interrupt", map[string]any{"conv": "a"})
	h.settle(c)
	if prompts, _ := h.state(1, "prompts").([]any); len(prompts) != 1 || len(l.lines("control_response")) != 0 {
		t.Fatalf("主轮打断不应代答子代理：%v", prompts)
	}
	h.call(1, "conv.answer", map[string]any{"conv": "a", "request_id": "child-prompt", "reply": map[string]any{"kind": "allow"}})
	if len(l.lines("control_response")) != 1 {
		t.Fatal("应当仍可正常回复子代理审批")
	}
}
