package mobile

import (
	"encoding/json"
	"testing"

	"github.com/dzshzx/Zeta/hub/chat"
	"github.com/dzshzx/Zeta/hub/hubtest"
	"github.com/egoist/mygo/i18n"
)

func TestTasks(t *testing.T) {
	c, d, changed := newWatchedCore(t)
	d.OnChat = func(l *hubtest.ChatLink) {
		l.Connect()
		l.OnCall(func(call hubtest.Call) (json.RawMessage, error) {
			if call.Method == "conv.open" {
				l.PushAll(hubtest.OpenEmpty(call))
			}
			return nil, nil
		})
	}
	id := addDevice(t, c, d)
	call[OpenReply](t, c, "new", map[string]string{"backend": id})
	until(t, c, changed, func() bool { ch := c.hub.Conv(c.hub.ForegroundID()); return ch != nil && !ch.Opening && ch.Conv != nil })
	conv := c.hub.Conv(c.hub.ForegroundID()).Conv.Name()
	l := d.Chat(id)
	l.Push(`{"type":"conv.state","conv":"` + conv + `","tasks":[{"id":"t1","type":"local_bash","kind":"command","description":"跑测试","started_at":1,"state":"running"}],` +
		`"todos":[{"key":"1","content":"写代码","active_form":"在写代码","status":"in_progress"}]}`)
	var fg *Chat
	until(t, c, changed, func() bool {
		fg = c.stateDelta(0, "").State.ForegroundChat()
		return fg != nil && len(fg.Tasks.Value) == 1
	})
	if fg.Tasks.Value[0].ID != "t1" || len(fg.Todos.Value) != 1 || fg.Todos.Value[0].ActiveForm != "在写代码" {
		t.Fatalf("任务 %+v 清单 %+v", fg.Tasks.Value, fg.Todos.Value)
	}
	if out := call[TaskOutput](t, c, "taskoutput", map[string]string{"task": "t1"}); out.Got {
		t.Fatalf("没看着就有输出 %+v", out)
	}
	call[map[string]bool](t, c, "watch", map[string]any{"kind": "output", "id": "t1", "on": true})
	until(t, c, changed, func() bool { return took(l, "conv.task_output") })
	l.Push(`{"type":"conv.task_output","conv":"` + conv + `","task":"t1","text":"\u001b[32mok\u001b[0m\n","total_bytes":3}`)
	var out TaskOutput
	until(t, c, changed, func() bool { _, got := c.hub.Conv(c.hub.ForegroundID()).Conv.TaskOutput("t1"); return got })
	out = call[TaskOutput](t, c, "taskoutput", map[string]string{"task": "t1"})
	if out.Text != "ok" {
		t.Fatalf("输出 %+v", out)
	}
	call[map[string]bool](t, c, "watch", map[string]any{"kind": "subagent", "id": "tu1", "on": true})
	until(t, c, changed, func() bool { _, ok := c.hub.Conv(c.hub.ForegroundID()).Conv.Subagent("tu1"); return ok })
	if p := call[SubagentPage](t, c, "subagent", map[string]string{"tool_use_id": "tu1"}); !p.Watched {
		t.Fatalf("子代理 %+v", p)
	}
	l.Push(`{"type":"conv.subagent","conv":"` + conv + `","tool_use_id":"tu1","full":true,"items":[],"state":"waiting","swarm_status":"waiting","prompt":"写接口","error":"调用额度耗尽"}`)
	until(t, c, changed, func() bool {
		s, _ := c.hub.Conv(c.hub.ForegroundID()).Conv.Subagent("tu1")
		return s.SwarmStatus == "waiting" && s.Error == "调用额度耗尽"
	})
	p := call[SubagentPage](t, c, "subagent", map[string]string{"tool_use_id": "tu1"})
	if p.State != "waiting" || p.Prompt != "写接口" || p.Error != "调用额度耗尽" ||
		p.SwarmStatusText != chat.SwarmStatusText("waiting", i18n.Locale()) || p.SwarmStatusText == "waiting" {
		t.Fatalf("成员页 %+v", p)
	}
	rawJSON, err := json.Marshal(p)
	if err != nil {
		t.Fatal(err)
	}
	var wire map[string]any
	if err := json.Unmarshal(rawJSON, &wire); err != nil {
		t.Fatal(err)
	}
	if wire["error"] != "调用额度耗尽" {
		t.Fatalf("SubagentPage JSON 未透传 error：%s", rawJSON)
	}
	call[map[string]bool](t, c, "stoptask", map[string]string{"task": "t1"})
	until(t, c, changed, func() bool { return took(l, "conv.stop_task") })
}

func TestStoppableSubagentsProjectedInMobileChat(t *testing.T) {
	c, d, changed := newWatchedCore(t)
	d.OnChat = func(l *hubtest.ChatLink) {
		l.Connect()
		l.OnCall(func(call hubtest.Call) (json.RawMessage, error) {
			if call.Method == "conv.open" {
				l.PushAll(hubtest.OpenEmpty(call))
			}
			return nil, nil
		})
	}
	id := addDevice(t, c, d)
	call[OpenReply](t, c, "new", map[string]string{"backend": id})
	until(t, c, changed, func() bool { ch := c.hub.Conv(c.hub.ForegroundID()); return ch != nil && !ch.Opening && ch.Conv != nil })
	convName := c.hub.Conv(c.hub.ForegroundID()).Conv.Name()
	l := d.Chat(id)

	// 无 agent_control（例如 Antigravity）：StoppableSubagents 必须为空。
	l.Push(`{"type":"conv.state","conv":"` + convName + `","process":true,"agent_control":"","tasks":[{"id":"a1","type":"local_agent","kind":"agent","description":"排查","started_at":1,"state":"running"}]}`)
	var fg *Chat
	until(t, c, changed, func() bool {
		fg = c.stateDelta(0, "").State.ForegroundChat()
		return fg != nil && len(fg.Tasks.Value) == 1
	})
	if fg.AgentControl != "" || len(fg.StoppableSubagents) != 0 {
		t.Fatalf("无 agent_control 时不应标为可停：control=%q stoppable=%v", fg.AgentControl, fg.StoppableSubagents)
	}

	// 有 thread 级控制能力（例如 Codex）：StoppableSubagents 包含运行中的子代理。
	l.Push(`{"type":"conv.state","conv":"` + convName + `","process":true,"agent_control":"thread","tasks":[{"id":"a1","type":"local_agent","kind":"agent","description":"排查","started_at":1,"state":"running"}]}`)
	until(t, c, changed, func() bool {
		fg = c.stateDelta(0, "").State.ForegroundChat()
		return fg != nil && fg.AgentControl == "thread"
	})
	if len(fg.StoppableSubagents) != 1 || fg.StoppableSubagents[0] != "a1" {
		t.Fatalf("thread 控制模式下应透传可停子代理：%v", fg.StoppableSubagents)
	}
}

func TestWatchedExtrasPushViaWatchedRevDelta(t *testing.T) {
	c, d, changed := newWatchedCore(t)
	d.OnChat = func(l *hubtest.ChatLink) {
		l.Connect()
		l.OnCall(func(call hubtest.Call) (json.RawMessage, error) {
			if call.Method == "conv.open" {
				l.PushAll(hubtest.OpenEmpty(call))
			}
			return nil, nil
		})
	}
	id := addDevice(t, c, d)
	call[OpenReply](t, c, "new", map[string]string{"backend": id})
	until(t, c, changed, func() bool { ch := c.hub.Conv(c.hub.ForegroundID()); return ch != nil && !ch.Opening && ch.Conv != nil })
	convName := c.hub.Conv(c.hub.ForegroundID()).Conv.Name()
	l := d.Chat(id)

	dc := newDeltaClient(t, c)
	prev := dc.state.ForegroundChat()

	call[OKReply](t, c, "watch", map[string]any{"kind": "output", "id": "t1", "on": true})
	until(t, c, changed, func() bool { return took(l, "conv.task_output") })
	l.Push(`{"type":"conv.task_output","conv":"` + convName + `","task":"t1","text":"line1\n","total_bytes":6}`)
	until(t, c, changed, func() bool { _, ok := c.hub.Conv(c.hub.ForegroundID()).Conv.TaskOutput("t1"); return ok })
	dOut := dc.pull(t, c)
	if dOut.Full || len(dOut.Conversations) != 1 || dOut.Conversations[0].TaskOutputRev <= prev.TaskOutputRev {
		t.Fatalf("conv.task_output 应经 TaskOutputRev 推增量 StateDelta：prev=%d delta=%+v", prev.TaskOutputRev, dOut)
	}
	if dOut.Conversations[0].Tasks.Set {
		t.Fatalf("仅 TaskOutputRev 变化时不应重推未变的 tasks：%+v", dOut.Conversations[0].Tasks)
	}
	prev = dc.state.ForegroundChat()

	call[OKReply](t, c, "watch", map[string]any{"kind": "subagent", "id": "tu1", "on": true})
	until(t, c, changed, func() bool { _, ok := c.hub.Conv(c.hub.ForegroundID()).Conv.Subagent("tu1"); return ok })
	l.Push(`{"type":"conv.subagent","conv":"` + convName + `","tool_use_id":"tu1","full":true,"items":[],"state":"running"}`)
	until(t, c, changed, func() bool { s, _ := c.hub.Conv(c.hub.ForegroundID()).Conv.Subagent("tu1"); return s.Rev > 0 })
	dSub := dc.pull(t, c)
	if dSub.Full || len(dSub.Conversations) != 1 || dSub.Conversations[0].SubagentRev <= prev.SubagentRev {
		t.Fatalf("conv.subagent 应经 SubagentRev 推增量 StateDelta：prev=%d delta=%+v", prev.SubagentRev, dSub)
	}
	prev = dc.state.ForegroundChat()

	call[OKReply](t, c, "watch", map[string]any{"kind": "swarm", "on": true})
	until(t, c, changed, func() bool { return c.hub.Conv(c.hub.ForegroundID()).Conv.SwarmBoard().Watched })
	l.Push(`{"type":"conv.swarm","conv":"` + convName + `","full":true,"id":"sw1","head":1,"total":1}`)
	until(t, c, changed, func() bool { return c.hub.Conv(c.hub.ForegroundID()).Conv.SwarmBoard().Loaded })
	dSwarm := dc.pull(t, c)
	if dSwarm.Full || len(dSwarm.Conversations) != 1 || dSwarm.Conversations[0].SwarmBoardRev <= prev.SwarmBoardRev {
		t.Fatalf("conv.swarm 应经 SwarmBoardRev 推增量 StateDelta：prev=%d delta=%+v", prev.SwarmBoardRev, dSwarm)
	}
	if dSwarm.Conversations[0].Swarm.Set {
		t.Fatalf("仅 SwarmBoardRev 变化时不应重推未变的 swarm：%+v", dSwarm.Conversations[0].Swarm)
	}
}

func TestSubagentControlsAndSend(t *testing.T) {
	c, d, changed := newWatchedCore(t)
	var sentText string
	var sentID string
	d.OnChat = func(l *hubtest.ChatLink) {
		l.Connect()
		l.OnCall(func(call hubtest.Call) (json.RawMessage, error) {
			switch call.Method {
			case "conv.open":
				l.PushAll(hubtest.OpenEmpty(call))
				return nil, nil
			case "conv.subagent_control":
				op, _ := call.Params["operation"].(string)
				subID, _ := call.Params["subagent_id"].(string)
				txt, _ := call.Params["text"].(string)
				switch op {
				case "query":
					return json.RawMessage(`{"can_send":true,"can_stop":true,"model":"codex","effort":"high"}`), nil
				case "send":
					sentID = subID
					sentText = txt
					return json.RawMessage(`{"can_send":true,"can_stop":true}`), nil
				}
			}
			return nil, nil
		})
	}
	id := addDevice(t, c, d)
	call[OpenReply](t, c, "new", map[string]string{"backend": id})
	until(t, c, changed, func() bool { ch := c.hub.Conv(c.hub.ForegroundID()); return ch != nil && !ch.Opening && ch.Conv != nil })

	ctrl := call[chat.SubagentControls](t, c, "subagent.controls", map[string]string{"subagent_id": "agent-42"})
	if !ctrl.CanSend || !ctrl.CanStop || ctrl.Model != "codex" || ctrl.Effort != "high" {
		t.Fatalf("subagent.controls 返回异常：%+v", ctrl)
	}
	rep := call[OKReply](t, c, "subagent.send", map[string]string{"subagent_id": "agent-42", "text": "优先检查边界测试"})
	if !rep.OK {
		t.Fatalf("subagent.send 应返回 ok=true：%+v", rep)
	}
	if sentID != "agent-42" || sentText != "优先检查边界测试" {
		t.Fatalf("conv.subagent_control 参数不符：id=%q text=%q", sentID, sentText)
	}
}

func took(l *hubtest.ChatLink, method string) bool {
	for _, x := range l.Took() {
		if x.Method == method {
			return true
		}
	}
	return false
}
