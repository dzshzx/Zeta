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

func TestWorkflowsAndCrewFollowState(t *testing.T) {
	t.Cleanup(func() { i18n.SetLocaleFunc(nil) })
	i18n.SetLocaleFunc(func() string { return "zh-Hans" })
	c, d, changed := newWatchedCore(t)
	d.OnChat = func(l *hubtest.ChatLink) {
		l.Connect()
		l.OnCall(func(req hubtest.Call) (json.RawMessage, error) {
			if req.Method == "conv.open" {
				l.PushAll(hubtest.OpenEmpty(req))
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

	call[OKReply](t, c, "watch", map[string]any{"kind": "workflow", "id": "w1", "on": true})
	until(t, c, changed, func() bool { return took(l, "conv.agent_tree") })
	dc.pull(t, c)
	prev := dc.state.ForegroundChat()
	prevRevs := [5]uint64{prev.TaskOutputRev, prev.SubagentRev, prev.SwarmBoardRev, prev.AgentTreeBoardRev, prev.WorkflowRev}
	l.Push(`{"type":"conv.agent_tree","conv":"` + conv.Name() + `","sessionId":"s","nodes":[{"id":"w1","depth":1,"typeName":"workflow","status":"running"},` +
		`{"id":"a1","parentId":"w1","depth":2,"label":"a","phase":"修改","status":"running"}]}`)
	until(t, c, changed, func() bool { return conv.WorkflowBoard("w1").Loaded })
	dl := dc.pull(t, c)
	if len(dl.Conversations) != 1 {
		t.Fatalf("应有一条增量：%+v", dl)
	}
	got := dl.Conversations[0]
	if got.WorkflowRev <= prevRevs[4] || got.TaskOutputRev != prevRevs[0] || got.SubagentRev != prevRevs[1] || got.SwarmBoardRev != prevRevs[2] || got.AgentTreeBoardRev != prevRevs[3] {
		t.Fatalf("工作流的进展只推进 workflow_rev：prev=%v got=%+v", prevRevs, got)
	}
	if page := call[chat.WorkflowPage](t, c, "workflow", map[string]string{"task": "w1"}); !page.Loaded || len(page.Groups[0].Agents) != 2 || page.Groups[0].Agents[0].ID != "a1" {
		t.Errorf("推来以后的工作流页：%+v", page)
	}

	// 同时订阅其余 4 类目标后，各自推送只推进对应 rev，不牵连另外 4 个。
	call[OKReply](t, c, "watch", map[string]any{"kind": "output", "id": "t1", "on": true})
	until(t, c, changed, func() bool { return took(l, "conv.task_output") })
	call[OKReply](t, c, "watch", map[string]any{"kind": "subagent", "id": "tu1", "on": true})
	until(t, c, changed, func() bool { _, ok := conv.Subagent("tu1"); return ok })
	call[OKReply](t, c, "watch", map[string]any{"kind": "swarm", "on": true})
	until(t, c, changed, func() bool { return conv.SwarmBoard().Watched })
	call[OKReply](t, c, "watch", map[string]any{"kind": "agent_tree", "on": true})
	until(t, c, changed, func() bool { return conv.AgentTreeBoard().Watched })
	dc.pull(t, c)
	checkOnly := func(what string, wantIdx int, pushLine string, wait func() bool) {
		t.Helper()
		p := dc.state.ForegroundChat()
		before := [5]uint64{p.TaskOutputRev, p.SubagentRev, p.SwarmBoardRev, p.AgentTreeBoardRev, p.WorkflowRev}
		l.Push(pushLine)
		until(t, c, changed, wait)
		dl := dc.pull(t, c)
		if len(dl.Conversations) != 1 {
			t.Fatalf("%s：应有一条增量：%+v", what, dl)
		}
		d0 := dl.Conversations[0]
		after := [5]uint64{d0.TaskOutputRev, d0.SubagentRev, d0.SwarmBoardRev, d0.AgentTreeBoardRev, d0.WorkflowRev}
		for i := range after {
			if i == wantIdx && after[i] <= before[i] {
				t.Fatalf("%s：索引 %d 未递增：before=%v after=%v", what, i, before, after)
			}
			if i != wantIdx && after[i] != before[i] {
				t.Fatalf("%s：索引 %d 不应被牵连：before=%v after=%v", what, i, before, after)
			}
		}
	}
	checkOnly("task_output", 0,
		`{"type":"conv.task_output","conv":"`+conv.Name()+`","task":"t1","text":"hi\n"}`,
		func() bool { out, ok := conv.TaskOutput("t1"); return ok && out.Text == "hi\n" })
	checkOnly("subagent", 1,
		`{"type":"conv.subagent","conv":"`+conv.Name()+`","tool_use_id":"tu1","full":true,"items":[]}`,
		func() bool { s, ok := conv.Subagent("tu1"); return ok && s.Rev == 1 })
	checkOnly("swarm", 2,
		`{"type":"conv.swarm","conv":"`+conv.Name()+`","full":true,"id":"sw1","head":1,"total":1}`,
		func() bool { return conv.SwarmBoard().Loaded })
	checkOnly("agent_tree", 3,
		`{"type":"conv.agent_tree","conv":"`+conv.Name()+`","sessionId":"s","nodes":[{"id":"x","depth":1,"status":"running"},{"id":"w1","depth":1,"typeName":"workflow","status":"running"},{"id":"a1","parentId":"w1","depth":2,"label":"a","phase":"修改","status":"running"}]}`,
		func() bool { return conv.AgentTreeBoard().Loaded })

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
