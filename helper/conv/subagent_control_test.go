package conv

import (
	"testing"

	"github.com/dzshzx/Zeta/helper/sessionproto"
)

func TestSubagentControlRequiresLiveBridgeAndKnownAgent(t *testing.T) {
	h := newHarness(t)
	h.call(1, "conv.open", map[string]any{"conv": "a", "cwd": "/w", "harness": sessionproto.HarnessCodex})
	h.call(1, "conv.prepare", map[string]any{"conv": "a"})
	c, l := h.conv(1, "a"), h.link(0)
	h.feed(c, l, initLine("root"),
		`{"type":"system","subtype":"background_tasks_changed","tasks":[{"task_id":"child","task_type":"local_agent"},{"task_id":"shell","task_type":"local_bash"}]}`,
		`{"type":"system","subtype":"task_started","task_type":"local_agent","tool_use_id":"launch","task_id":"child"}`)
	send := func(id string) <-chan asked {
		return h.ask(1, "conv.subagent_control", map[string]any{"conv": "a", "operation": "send", "subagent_id": id, "text": "hello"})
	}
	if r := <-send("child"); r.err == nil {
		t.Fatal("没有声明控制能力的进程也收到了请求")
	}
	h.feed(c, l, initLine("root", sessionproto.SubagentControlCapability))
	for _, id := range []string{"unknown", "root", "", "shell"} {
		if r := <-send(id); r.err == nil {
			t.Errorf("放过了无效 ID %q", id)
		}
	}
	done := send("launch")
	req, rid := waitRequest(t, l, "subagent_control", 1)
	if req["session_id"] != "root" || req["subagent_id"] != "child" || req["operation"] != "send" || req["text"] != "hello" {
		t.Fatalf("请求 %v", req)
	}
	h.respond(c, l, rid, `{"can_send":true}`, "")
	if r := <-done; r.err != nil {
		t.Fatal(r.err)
	}
	stop := h.ask(1, "conv.stop_task", map[string]any{"conv": "a", "task": "child"})
	req, rid = waitRequest(t, l, "subagent_control", 2)
	if req["operation"] != "stop" || req["subagent_id"] != "child" {
		t.Fatalf("停止 %v", req)
	}
	h.respond(c, l, rid, "", "not active")
	if r := <-stop; r.err == nil {
		t.Fatal("后端拒绝时误报成功")
	}
	if len(l.lines("user")) > 0 || len(l.lines("control_request/interrupt")) > 0 || len(l.lines("control_request/stop_task")) > 0 {
		t.Fatal("操作发到了主对话或走了不支持的控制接口")
	}
}

func TestStopSubagentOnlyAgentTasks(t *testing.T) {
	h := newHarness(t)
	h.call(1, "conv.open", map[string]any{"conv": "a", "cwd": "/w"})
	h.call(1, "conv.prepare", map[string]any{"conv": "a"})
	c, l := h.conv(1, "a"), h.link(0)
	h.feed(c, l, initLine("root"), `{"type":"system","subtype":"background_tasks_changed","tasks":[{"task_id":"child","task_type":"local_agent"},{"task_id":"shell","task_type":"local_bash"}]}`)
	action := func(id, op string) <-chan asked {
		return h.ask(1, "conv.subagent_control", map[string]any{"conv": "a", "operation": op, "subagent_id": id, "text": "hello"})
	}
	if r := <-action("shell", "stop"); r.err == nil {
		t.Fatal("误停了命令")
	}
	if r := <-action("child", "send"); r.err == nil {
		t.Fatal("不支持发消息的任务收到了请求")
	}
	done := action("child", "stop")
	req, rid := waitRequest(t, l, "stop_task", 1)
	if req["task_id"] != "child" {
		t.Fatalf("停止 %v", req)
	}
	h.respond(c, l, rid, "", "")
	if r := <-done; r.err != nil {
		t.Fatal(r.err)
	}
}

func TestMainInterruptKeepsAgentPermission(t *testing.T) {
	h := newHarness(t)
	h.call(1, "conv.open", map[string]any{"conv": "a", "cwd": "/w", "harness": sessionproto.HarnessCodex})
	h.call(1, "conv.send", map[string]any{"conv": "a", "text": "go"})
	c, l := h.conv(1, "a"), h.link(0)
	h.feed(c, l, initLine("root", sessionproto.SubagentControlCapability),
		`{"type":"control_request","request_id":"child-prompt","request":{"subtype":"can_use_tool","tool_name":"exec_command","input":{"command":"pwd"},"agent_id":"child","tool_use_id":"cmd"}}`)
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
