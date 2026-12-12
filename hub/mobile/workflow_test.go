package mobile

import (
	"encoding/json"
	"strconv"
	"testing"

	"github.com/dzshzx/Zeta/helper/coreapi"
	"github.com/dzshzx/Zeta/hub/chat"
	"github.com/dzshzx/Zeta/hub/hubtest"
	"github.com/egoist/mygo/i18n"
)

// 工作流和协同队伍随 state.delta 交：进度、成员或进程在不在变了才写出，没变时省略；工作流页另取。
func TestWorkflowsAndCrewFollowState(t *testing.T) {
	t.Cleanup(func() { i18n.SetLocaleFunc(nil) })
	i18n.SetLocaleFunc(func() string { return "zh-Hans" })
	c, d, changed := newWatchedCore(t)
	d.OnChat = func(l *hubtest.ChatLink) {
		l.Connect()
		l.OnCall(func(req hubtest.Call) (json.RawMessage, error) {
			if req.Method == "conv.open" {
				for _, line := range hubtest.Recorded("open", req.Conv()) {
					l.Push(line)
				}
			}
			return nil, nil
		})
	}
	id := addDevice(t, c, d)
	call[OpenReply](t, c, "new", map[string]string{"backend": id})
	until(t, c, changed, func() bool { ch := c.hub.Conv(c.hub.ForegroundID()); return ch != nil && !ch.Opening && ch.Conv != nil })
	dc := newDeltaClient(t, c)
	if fg := dc.state.ForegroundChat(); !fg.Workflows.Set || len(fg.Workflows.Value) != 0 || !fg.SwarmCrew.Set || fg.SwarmCrew.Value != nil {
		t.Fatalf("整份快照里没有也要写明：%+v", fg)
	}
	var conv *chat.Conversation
	c.Do(func() { conv = c.hub.Conv(c.hub.ForegroundID()).Conv })
	l := d.Chat(id)
	// push 推一条 conv.state，等它生效后取增量，返回合好的前台对话和这次增量里的。
	push := func(fields string) (fg, delta *Chat) {
		t.Helper()
		before := conv.ReadSince(0, 0, false).Revs
		l.Push(`{"type":"conv.state","conv":"` + conv.Name() + `","full":false,` + fields + `}`)
		until(t, c, changed, func() bool { return conv.ReadSince(0, 0, false).Revs != before })
		dl := dc.pull(t, c)
		if len(dl.Conversations) != 1 {
			t.Fatalf("应有一条增量：%+v", dl)
		}
		return dc.state.ForegroundChat(), &dl.Conversations[0]
	}

	task := `"process":true,"tasks":[{"id":"w1","type":"local_workflow","kind":"agent","state":"running","description":"清理","started_at":5,` +
		`"workflow":{"name":"cleanup","phases":[{"title":"修改","total":2,"running":1,"queued":["b"]}]}}]`
	fg, _ := push(task)
	if w := fg.Workflows.Value; len(w) != 1 || w[0].Phases[0].Progress != "0/2" || w[0].Mark != chat.WorkflowRunning || fg.Background.Kind != chat.BackgroundKindWorkflow {
		t.Fatalf("工作流：%+v %+v", w, fg.Background)
	}
	page := call[chat.WorkflowPage](t, c, "workflow", map[string]string{"task": "w1"})
	if len(page.Groups) != 1 || !page.Groups[0].Expanded || page.Groups[0].Agents[0].Label != "b" {
		t.Errorf("工作流页：%+v", page)
	}
	if why := failure(c, "workflow", `{"task":"没有"}`); why != "找不到这次工作流了" {
		t.Errorf("不认识的工作流：%q", why)
	}

	_, delta := push(`"title":"换了标题"`)
	if delta.Workflows.Set {
		t.Errorf("没有执行树和队伍、工作流也没变：不重写 %+v", delta.Workflows)
	}
	crew := coreapi.SwarmState{Title: "队伍", Members: []coreapi.SwarmMember{{Name: "a", Role: "worker", Status: "working", ConversationID: "c1"}}, WorkingCount: 1}
	raw, _ := json.Marshal(crew)
	if fg, _ = push(`"swarm":` + string(raw)); !fg.SwarmCrew.Value.Live || len(fg.Workflows.Value) != 1 {
		t.Errorf("队伍：%+v", fg.SwarmCrew.Value)
	}
	before := conv.ReadSince(0, 0, false).ItemSeq
	l.Push(`{"type":"conv.items","conv":"` + conv.Name() + `","full":true,"items":[{"kind":"work","id":"k","steps":[{"id":"add","swarm":true,"status":"success"}]}]}`)
	until(t, c, changed, func() bool { return conv.ReadSince(0, 0, false).ItemSeq != before })
	dc.pull(t, c)
	if g := dc.state.ForegroundChat().CrewRecords.Value["k"]; !g.Swarm || len(g.Hidden) != 1 || g.Hidden[0] != "add" {
		t.Fatalf("步骤晚到时缺少记录行：%+v", g)
	}
	for _, team := range []bool{true, false} {
		before = conv.ReadSince(0, 0, false).ItemSeq
		l.Push(`{"type":"conv.items","conv":"` + conv.Name() + `","at":0,"step_patch":{"id":"k","updates":[{"index":0,"step":{"id":"add","result":"updated","status":"success","swarm":` + strconv.FormatBool(team) + `}}]}}`)
		until(t, c, changed, func() bool { return conv.ReadSince(0, 0, false).ItemSeq != before })
		dl := dc.pull(t, c)
		if len(dl.Conversations) != 1 || dl.Conversations[0].CrewRecords.Set == team || dc.state.ForegroundChat().CrewRecords.Value["k"].Swarm != team {
			t.Fatalf("加人标记 %v，记录行更新不符", team)
		}
	}
	if fg, _ = push(`"process":false`); fg.SwarmCrew.Value.Live {
		t.Error("进程没了，队伍就不在了")
	}
}
