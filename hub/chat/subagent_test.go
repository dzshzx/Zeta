package chat

import (
	"context"
	"testing"
	"time"
)

func TestSubagentWatchAndPushes(t *testing.T) {
	link, client, conv, notified := opened(t)
	ctx := context.Background()
	*notified = 0
	client.Handle(line(`{"type":"conv.subagent","conv":"w1","tool_use_id":"toolu_1","full":true,"items":[{"kind":"answer","id":"x"}]}`))
	if _, ok := conv.Subagent("toolu_1"); ok || *notified != 0 {
		t.Fatal("没看着的子代理也收下了")
	}

	if err := conv.Watch(ctx, SubagentTarget("toolu_1"), true); err != nil {
		t.Fatal(err)
	}
	if got := link.took(); len(got) != 1 || got[0].method != "conv.subagent" || got[0].params != `{"conv":"w1","tool_use_id":"toolu_1","watch":true}` {
		t.Fatalf("看：%+v", got)
	}
	s, ok := conv.Subagent("toolu_1")
	if !ok || s.Rev != 0 || s.Items != nil {
		t.Fatalf("还没推来时：%+v", s)
	}
	client.Handle(line(`{"type":"conv.subagent","conv":"w1","tool_use_id":"toolu_1","full":true,"at":0,"remove":0,
		"items":[{"kind":"work","id":"w"},{"kind":"answer","id":"a"}],
		"meta":{"agent_id":"ag1","agent_type":"Explore","description":"查找","model":"claude-haiku","finished":false,"stopped":false,"background":null},
		"prompt":"找出所有读配置的地方","tool_uses":3,"running":true,"loaded":true,"missing":false,"file":"/h/a.jsonl","skipped":0}`))
	s, _ = conv.Subagent("toolu_1")
	if s.Rev != 1 || ids(t, s.Items) != "w,a" || s.Meta == nil || s.Meta.AgentType != "Explore" || s.Prompt != "找出所有读配置的地方" ||
		s.ToolUses != 3 || !s.Running || !s.Loaded || s.Outcome != "" {
		t.Fatalf("整份：%+v", s)
	}
	first := s.Items
	client.Handle(line(`{"type":"conv.subagent","conv":"w1","tool_use_id":"toolu_1","at":1,"remove":1,
		"items":[{"kind":"answer","id":"a2"},{"kind":"answer","id":"b"}],"meta":null,"prompt":"找出所有读配置的地方",
		"tool_uses":4,"running":false,"loaded":true,"outcome":"completed","file":"/h/a.jsonl","skipped":2}`))
	s, _ = conv.Subagent("toolu_1")
	if s.Rev != 2 || ids(t, s.Items) != "w,a2,b" || s.Outcome != "completed" || s.Running || s.Skipped != 2 || s.Meta != nil {
		t.Fatalf("增量：%+v", s)
	}
	if ids(t, first) != "w,a" {
		t.Fatalf("先前拿到的条目被改了：%s", ids(t, first))
	}

	again := make(chan struct{})
	link.onCall = func(method string, _ map[string]any) {
		if method == "conv.subagent" {
			close(again)
		}
	}
	client.Handle(line(`{"type":"conv.subagent","conv":"w1","tool_use_id":"toolu_1","at":9,"remove":1,"items":[]}`))
	select {
	case <-again:
	case <-time.After(5 * time.Second):
		t.Fatal("对不上以后没再看一次")
	}
	link.onCall = nil
	if got := link.took(); len(got) != 1 || got[0].params != `{"conv":"w1","tool_use_id":"toolu_1","watch":true}` {
		t.Fatalf("对不上以后：%+v", got)
	}

	client.Disconnected()
	if err := client.Reconnected(ctx); err != nil {
		t.Fatal(err)
	}
	if got := link.took(); len(got) != 2 || got[0].method != "conv.open" || got[1].method != "conv.subagent" {
		t.Fatalf("重连：%+v", got)
	}

	if err := conv.Watch(ctx, SubagentTarget("toolu_1"), false); err != nil {
		t.Fatal(err)
	}
	if got := link.took(); len(got) != 1 || got[0].params != `{"conv":"w1","tool_use_id":"toolu_1","watch":false}` {
		t.Fatalf("不看：%+v", got)
	}
	if _, ok := conv.Subagent("toolu_1"); ok {
		t.Fatal("不看以后还留着")
	}
}

func TestSubagentChangesSince(t *testing.T) {
	_, client, conv, _ := opened(t)
	if err := conv.Watch(context.Background(), SubagentTarget("toolu_1"), true); err != nil {
		t.Fatal(err)
	}
	push := func(change string) {
		client.Handle(line(`{"type":"conv.subagent","conv":"w1","tool_use_id":"toolu_1",` + change + `,"running":true,"loaded":true}`))
	}
	push(`"full":true,"items":[{"kind":"work","id":"w"}]`)
	push(`"at":1,"remove":0,"items":[{"kind":"answer","id":"a"}]`)
	push(`"at":1,"remove":1,"items":[{"kind":"answer","id":"a2"}]`)
	s, _ := conv.Subagent("toolu_1")
	if got, ok := s.ChangesSince(s.Rev); !ok || len(got) != 0 {
		t.Fatalf("同一版：%v %v", got, ok)
	}
	got, ok := s.ChangesSince(1)
	if !ok || len(got) != 2 || got[0].At != 1 || got[0].Remove != 0 || got[1].Remove != 1 || got[1].Items[0].ID != "a2" {
		t.Fatalf("从第 1 版起：%+v %v", got, ok)
	}
	if got, ok := s.ChangesSince(0); !ok || len(got) != 3 || !got[0].Full {
		t.Fatalf("从头：%+v %v", got, ok)
	}
	push(`"full":true,"items":[{"kind":"answer","id":"z"}]`)
	s, _ = conv.Subagent("toolu_1")
	if _, ok := s.ChangesSince(2); ok {
		t.Fatal("整份推来以前的版本不该还能接上")
	}
	if got, ok := s.ChangesSince(3); !ok || len(got) != 1 || !got[0].Full {
		t.Fatalf("上一版：%+v %v", got, ok)
	}
	for range keptChanges + 1 {
		push(`"at":0,"remove":1,"items":[{"kind":"answer","id":"z"}]`)
	}
	s, _ = conv.Subagent("toolu_1")
	if _, ok := s.ChangesSince(s.Rev - keptChanges - 1); ok {
		t.Fatal("差得太多还说接得上")
	}
	if got, ok := s.ChangesSince(s.Rev - keptChanges); !ok || len(got) != keptChanges {
		t.Fatalf("刚好记着的：%d %v", len(got), ok)
	}
}

func TestSubagentFilledFromItsTask(t *testing.T) {
	_, client, conv, _ := opened(t)
	client.Handle(line(`{"type":"conv.state","conv":"w1","tasks":[
		{"id":"b1","type":"local_bash","kind":"command","description":"别的","command":"tail","tool_use_id":"toolu_1","started_at":1,"state":"running","running":true},
		{"id":"a1","type":"local_agent","kind":"agent","description":"查找","command":"找出读配置的地方","agent_type":"Explore",
		 "tool_use_id":"toolu_1","started_at":1,"state":"running","running":true}]}`))
	if err := conv.Watch(context.Background(), SubagentTarget("toolu_1"), true); err != nil {
		t.Fatal(err)
	}
	s, _ := conv.Subagent("toolu_1")
	if s.Rev != 0 || s.Meta == nil || s.Meta.Description != "查找" || s.Meta.AgentType != "Explore" || s.Prompt != "找出读配置的地方" {
		t.Fatalf("还没推来时：%+v %+v", s, s.Meta)
	}
	client.Handle(line(`{"type":"conv.subagent","conv":"w1","tool_use_id":"toolu_1","full":true,"items":[],
		"meta":{"agent_id":"ag1","agent_type":"","description":"核心给的说明","model":"claude-haiku"},"prompt":"核心给的任务"}`))
	s, _ = conv.Subagent("toolu_1")
	if s.Meta.Description != "核心给的说明" || s.Meta.AgentType != "Explore" || s.Meta.Model != "claude-haiku" || s.Prompt != "核心给的任务" {
		t.Fatalf("推来以后：%+v %+v", s, s.Meta)
	}
	client.Handle(line(`{"type":"conv.state","conv":"w1","tasks":[]}`))
	if s, _ = conv.Subagent("toolu_1"); s.Meta.AgentType != "" {
		t.Fatalf("垫上的写进了记着的那份：%+v", s.Meta)
	}
	if err := conv.Watch(context.Background(), SubagentTarget("toolu_2"), true); err != nil {
		t.Fatal(err)
	}
	if s, _ = conv.Subagent("toolu_2"); s.Meta != nil || s.Prompt != "" {
		t.Fatalf("不在清单里：%+v", s)
	}
}

func TestSubagentErrorParseAndFallbacks(t *testing.T) {
	ctx := context.Background()

	_, client, conv, _ := opened(t)
	client.Handle(line(`{"type":"conv.state","conv":"w1","tasks":[
		{"id":"a1","type":"local_agent","kind":"agent","description":"t1","tool_use_id":"tu_err","started_at":1,"state":"failed","error":"任务出错","summary":"摘要"},
		{"id":"a2","type":"local_agent","kind":"agent","description":"t2","tool_use_id":"tu_sum","started_at":1,"state":"failed","summary":"失败摘要"},
		{"id":"a3","type":"local_agent","kind":"agent","description":"t3","tool_use_id":"tu_ok","started_at":1,"state":"completed","summary":"正常完成摘要"}
	]}`))
	for _, id := range []string{"tu_err", "tu_sum", "tu_ok"} {
		if err := conv.Watch(ctx, SubagentTarget(id), true); err != nil {
			t.Fatal(err)
		}
	}
	if s, _ := conv.Subagent("tu_err"); s.Error != "任务出错" {
		t.Fatalf("tu_err 垫底错：%q", s.Error)
	}
	if s, _ := conv.Subagent("tu_sum"); s.Error != "失败摘要" {
		t.Fatalf("tu_sum 垫底错：%q", s.Error)
	}
	if s, _ := conv.Subagent("tu_ok"); s.Error != "" {
		t.Fatalf("tu_ok 不应垫底 summary：%q", s.Error)
	}
	client.Handle(line(`{"type":"conv.subagent","conv":"w1","tool_use_id":"tu_sum","full":true,"items":[],"state":"failed","error":"核心报错"}`))
	if s, _ := conv.Subagent("tu_sum"); s.Error != "核心报错" {
		t.Fatalf("核心下发 error 后应覆盖垫底：%q", s.Error)
	}

	if err := conv.Watch(ctx, AgentTreeTarget(), true); err != nil {
		t.Fatal(err)
	}
	client.Handle(line(`{"type":"conv.agent_tree","conv":"w1","sessionId":"s1","nodes":[
		{"id":"node_fail","depth":1,"status":"failed","failure":{"kind":"error","text":"节点执行失败"}},
		{"id":"node_done","depth":1,"status":"completed","failure":{"kind":"error","text":"历史残留"}}
	]}`))
	for _, id := range []string{"node_fail", "node_done"} {
		if err := conv.Watch(ctx, SubagentTarget(id), true); err != nil {
			t.Fatal(err)
		}
	}
	if s, _ := conv.Subagent("node_fail"); s.Error != "节点执行失败" {
		t.Fatalf("node_fail 首次推送前应垫底：%q", s.Error)
	}
	client.Handle(line(`{"type":"conv.subagent","conv":"w1","tool_use_id":"node_fail","full":true,"items":[],"state":"failed"}`))
	if s, _ := conv.Subagent("node_fail"); s.Error != "节点执行失败" {
		t.Fatalf("node_fail failed 状态应垫底：%q", s.Error)
	}
	client.Handle(line(`{"type":"conv.subagent","conv":"w1","tool_use_id":"node_done","full":true,"items":[],"state":"completed"}`))
	if s, _ := conv.Subagent("node_done"); s.Error != "" {
		t.Fatalf("node_done completed 状态不应垫底：%q", s.Error)
	}

	if err := conv.Watch(ctx, SwarmTarget(), true); err != nil {
		t.Fatal(err)
	}
	client.Handle(line(`{"type":"conv.swarm","conv":"w1","full":true,"members":[
		{"name":"alpha","status":"waiting","conversationId":"sw_1","failure":{"kind":"error","text":"成员配额耗尽"}}
	]}`))
	if err := conv.Watch(ctx, SubagentTarget("sw_1"), true); err != nil {
		t.Fatal(err)
	}
	client.Handle(line(`{"type":"conv.subagent","conv":"w1","tool_use_id":"sw_1","full":true,"items":[],"state":"waiting","swarm_status":"waiting"}`))
	if s, _ := conv.Subagent("sw_1"); s.Error != "成员配额耗尽" {
		t.Fatalf("swarm 成员 failure 垫底错：%q", s.Error)
	}
}
