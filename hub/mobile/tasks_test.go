package mobile

import (
	"encoding/json"
	"testing"

	"github.com/dzshzx/Zeta/hub/chat"
	"github.com/dzshzx/Zeta/hub/hubtest"
	"github.com/egoist/mygo/i18n"
)

// 后台任务跟着 state 交；watch 让核心开始推输出，推来后 taskoutput 取到去掉转义的文字；stoptask 交给核心。
func TestTasks(t *testing.T) {
	c, d, changed := newWatchedCore(t)
	d.OnChat = func(l *hubtest.ChatLink) {
		l.Connect()
		l.OnCall(func(call hubtest.Call) (json.RawMessage, error) {
			if call.Method == "conv.open" {
				for _, line := range hubtest.Recorded("open", call.Conv()) {
					l.Push(line)
				}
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
	// 协同工作板成员：看板上的状态照看板的说法出好字，error 字段经 JSON 透传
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

func took(l *hubtest.ChatLink, method string) bool {
	for _, x := range l.Took() {
		if x.Method == method {
			return true
		}
	}
	return false
}
