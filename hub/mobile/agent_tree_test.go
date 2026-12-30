package mobile

import (
	"encoding/json"
	"testing"

	"github.com/dzshzx/Zeta/helper/coreapi"
	"github.com/dzshzx/Zeta/hub/hubtest"
	"github.com/egoist/mygo/i18n"
)

func TestAgentTreeWatchDeltaPageAndMessage(t *testing.T) {
	t.Cleanup(func() { i18n.SetLocaleFunc(nil) })
	i18n.SetLocaleFunc(func() string { return "zh-Hans" })

	c, d, changed := newWatchedCore(t)
	d.Handle(coreapi.MethodConvAgentTreeMessage, func(_ *hubtest.ChatLink, _ hubtest.Call) (json.RawMessage, error) {
		raw, _ := json.Marshal(coreapi.AgentTreeMessageContent{
			ID:        "m1",
			NodeID:    "dc-1",
			FromID:    "l0-1",
			FromLabel: "初版实现",
			ToID:      "dc-1",
			ToLabel:   "深度编码",
			Content:   "完整的多段汇报正文内容",
			Time:      "10:01:00",
		})
		return raw, nil
	})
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
	baseSeq := dc.state.Seq

	convName := ""
	c.Do(func() { convName = c.hub.Conv(c.hub.ForegroundID()).Conv.Name() })
	l := d.Chat(id)
	l.Push(`{"type":"conv.state","conv":"` + convName + `","full":false,"key":"k-at","process":true,"agent_tree":{` +
		`"totalNodes":2,"activeCount":1,"alertCount":0,"activeLabel":"初版实现","activeAction":"编辑代码",` +
		`"roots":[{"id":"dc-1","typeName":"DeepCoder","role":"编码协调","label":"DeepCoder","status":"waiting"}]}}`)
	until(t, c, changed, func() bool { return c.hub.Conv(c.hub.ForegroundID()).Conv.State().AgentTree != nil })

	delta1 := dc.pull(t, c)
	if delta1.Full || delta1.Seq <= baseSeq || len(delta1.Conversations) != 1 {
		t.Fatalf("应收到增量 agent_tree 补丁：%+v", delta1)
	}
	fg := dc.state.ForegroundChat()
	assertAgentTreeSummaryProjection(t, fg)

	call[OKReply](t, c, "watch", map[string]any{"kind": "agent_tree", "on": true})
	until(t, c, changed, func() bool { return took(l, coreapi.MethodConvAgentTree) })

	prevAgentTreeBoardRev := fg.AgentTreeBoardRev
	l.Push(`{"type":"conv.agent_tree","conv":"` + convName + `","sessionId":"s1","totalNodes":2,"activeCount":1,"totalMessages":1,` +
		`"nodes":[` +
		`{"id":"dc-1","parentId":"s1","depth":1,"typeName":"DeepCoder","role":"编码协调","label":"DeepCoder","status":"waiting","spawnStepIndex":1},` +
		`{"id":"l0-1","parentId":"dc-1","depth":2,"typeName":"DeepCoderWorkerL0","role":"初版实现","label":"L0-1","status":"running","spawnStepIndex":2}],` +
		`"messages":[{"id":"m1","nodeId":"dc-1","fromId":"l0-1","fromLabel":"初版实现","toId":"dc-1","toLabel":"深度编码","kind":"report","preview":"初版已完成","truncated":true,"timestamp":1797250387000,"time":"2026-12-14T12:13:07.000Z"}]}`)
	until(t, c, changed, func() bool { return c.hub.Conv(c.hub.ForegroundID()).Conv.AgentTreeBoard().Loaded })

	delta2 := dc.pull(t, c)
	if delta2.Full || len(delta2.Conversations) != 1 || delta2.Conversations[0].AgentTreeBoardRev <= prevAgentTreeBoardRev {
		t.Fatalf("conv.agent_tree 推送应经 AgentTreeBoardRev 触发增量 StateDelta：prev=%d delta=%+v", prevAgentTreeBoardRev, delta2)
	}
	if delta2.Conversations[0].AgentTree.Set {
		t.Fatalf("仅 AgentTreeBoardRev 变化时不应重复写出未变的 agent_tree：%+v", delta2.Conversations[0].AgentTree)
	}
	if fg2 := dc.state.ForegroundChat(); fg2 == nil || fg2.AgentTree.Value == nil {
		t.Fatalf("ApplyDelta 后应保留先前 agent_tree：%+v", fg2)
	}

	// 同一份已缓存的 Codex 汇报随设备时区切换，计算依据仍是原始时间戳。
	for _, tc := range []struct{ zone, want string }{
		{"Asia/Shanghai", "12-14 20:13"},
		{"America/New_York", "12-14 07:13"},
	} {
		c.SetTimeZone(tc.zone)
		page := call[AgentTreePage](t, c, "agent_tree", nil)
		assertAgentTreePageProjection(t, page)
		if m := page.Messages[0]; m.ShortTime != tc.want || m.Timestamp != 1797250387000 || m.Time != "2026-12-14T12:13:07.000Z" {
			t.Errorf("设备时区 %s，汇报时间 %q，期望 %q", tc.zone, m.ShortTime, tc.want)
		}
	}
	assertAgentTreeProcessExitDelta(t, c, l, convName, changed, dc)

	i18n.SetLocaleFunc(func() string { return "en" })
	enPage := call[AgentTreePage](t, c, "agent_tree", nil)
	if enPage.Pipelines[0].Rounds[0].Label != "Round 1" || enPage.Messages[0].KindText != "Report" {
		t.Fatalf("英文本地化文案不对：round=%q kind=%q", enPage.Pipelines[0].Rounds[0].Label, enPage.Messages[0].KindText)
	}

	msg := call[coreapi.AgentTreeMessageContent](t, c, "agent_tree.message", map[string]string{
		"node_id":    "dc-1",
		"message_id": "m1",
	})
	if msg.ID != "m1" || msg.Content != "完整的多段汇报正文内容" {
		t.Fatalf("agent_tree.message 返回不对：%+v", msg)
	}
}

func assertAgentTreeSummaryProjection(t *testing.T, fg *Chat) {
	t.Helper()
	if fg == nil || !fg.AgentTree.Set || fg.AgentTree.Value == nil {
		t.Fatalf("ApplyDelta 后应保留 agent_tree：%+v", fg)
	}
	tree := fg.AgentTree.Value
	if tree.Mode != "boost" || tree.BoostKind != "coding" || !tree.HasNonSwarm || fg.ActiveTasks != 1 {
		t.Fatalf("agent_tree 摘要投影不对：%+v active_tasks=%d", tree, fg.ActiveTasks)
	}
	if tree.Entry == nil || !tree.Entry.Running || tree.Entry.Title != "深度编码" {
		t.Fatalf("agent_tree 入口摘要不对：%+v", tree.Entry)
	}
	if tree.Fallback == nil || tree.Fallback.Loaded || tree.Fallback.Subtitle != "正在读取执行树…" {
		t.Fatalf("agent_tree 兜底看板不对：%+v", tree.Fallback)
	}
}

func assertAgentTreePageProjection(t *testing.T, page AgentTreePage) {
	t.Helper()
	if !page.Watched || !page.Loaded || page.Mode != "boost" || page.BoostKind != "coding" || len(page.Pipelines) != 1 || len(page.Messages) != 1 {
		t.Fatalf("agent_tree 看板返回不对：%+v", page)
	}
	if page.Pipelines[0].Rounds[0].Label != "第 1 轮" || page.Messages[0].KindText != "汇报" {
		t.Fatalf("中文本地化文案不对：round=%q kind=%q", page.Pipelines[0].Rounds[0].Label, page.Messages[0].KindText)
	}
	if len(page.FilterChoices) != 2 || page.FilterChoices[0].Label != "协调调度" || page.FilterChoices[1].Label != "初版实现" {
		t.Fatalf("看板筛选芯片不对：%+v", page.FilterChoices)
	}
	if page.Nodes[0].DisplayTitle != "编码协调" || page.Nodes[1].DisplayTitle != "初版实现" {
		t.Fatalf("节点展示名不对：%+v", page.Nodes)
	}
}

func assertAgentTreeProcessExitDelta(t *testing.T, c *Core, l *hubtest.ChatLink, convName string, changed chan struct{}, dc *deltaClient) {
	t.Helper()
	l.Push(`{"type":"conv.state","conv":"` + convName + `","full":false,"process":false}`)
	until(t, c, changed, func() bool { return !c.hub.Conv(c.hub.ForegroundID()).Conv.State().Process })
	deltaDead := dc.pull(t, c)
	if len(deltaDead.Conversations) != 1 || !deltaDead.Conversations[0].AgentTree.Set || deltaDead.Conversations[0].AgentTree.Value == nil {
		t.Fatalf("process 退出时应重推 agent_tree：%+v", deltaDead)
	}
	if deltaDead.Conversations[0].AgentTree.Value.Entry == nil || deltaDead.Conversations[0].AgentTree.Value.Entry.Running {
		t.Fatalf("process 退出后 entry 应为非运行态：%+v", deltaDead.Conversations[0].AgentTree.Value.Entry)
	}
}

func TestAgentTreePageGenericOrderAndFallback(t *testing.T) {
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

	convName := ""
	c.Do(func() { convName = c.hub.Conv(c.hub.ForegroundID()).Conv.Name() })
	l := d.Chat(id)
	l.Push(`{"type":"conv.state","conv":"` + convName + `","full":false,"key":"k-order","process":true,"agent_tree":{` +
		`"totalNodes":3,"activeCount":1,"roots":[` +
		`{"id":"old-1","typeName":"research","role":"旧调研","status":"completed"},` +
		`{"id":"new-1","typeName":"worker","role":"新实现","status":"running"}]}}`)
	until(t, c, changed, func() bool { return c.hub.Conv(c.hub.ForegroundID()).Conv.State().AgentTree != nil })

	dc := newDeltaClient(t, c)
	fb := dc.state.ForegroundChat().AgentTree.Value.Fallback
	if fb == nil || len(fb.Nodes) != 2 || fb.Nodes[0].ID != "new-1" || fb.Nodes[1].ID != "old-1" {
		t.Fatalf("兜底看板节点顺序不对：%+v", fb)
	}
	if !fb.Nodes[0].BranchActive || fb.Nodes[1].BranchActive {
		t.Fatalf("兜底看板的活跃子树不对：%+v", fb.Nodes)
	}
	if roots := dc.state.ForegroundChat().AgentTree.Value.Roots; len(roots) != 2 || roots[0].ID != "new-1" || roots[1].ID != "old-1" || !roots[0].Ongoing || roots[1].Ongoing {
		t.Fatalf("根节点顺序不对：%+v", roots)
	}

	call[OKReply](t, c, "watch", map[string]any{"kind": "agent_tree", "on": true})
	until(t, c, changed, func() bool { return took(l, coreapi.MethodConvAgentTree) })
	l.Push(`{"type":"conv.agent_tree","conv":"` + convName + `","sessionId":"s1","totalNodes":3,"activeCount":1,"nodes":[` +
		`{"id":"old-1","parentId":"s1","depth":1,"typeName":"research","role":"旧调研","status":"completed","spawnStepIndex":10,"startedAt":1000},` +
		`{"id":"new-1","parentId":"s1","depth":1,"typeName":"worker","role":"新实现","status":"running","spawnStepIndex":50,"startedAt":5000},` +
		`{"id":"old-child","parentId":"old-1","depth":2,"typeName":"explore","role":"旧子检索","status":"completed","spawnStepIndex":2,"startedAt":1200}]}`)
	until(t, c, changed, func() bool { return c.hub.Conv(c.hub.ForegroundID()).Conv.AgentTreeBoard().Loaded })

	page := call[AgentTreePage](t, c, "agent_tree", nil)
	if len(page.Nodes) != 3 || page.Nodes[0].ID != "new-1" || page.Nodes[1].ID != "old-1" || page.Nodes[2].ID != "old-child" {
		t.Fatalf("移动端看板节点顺序不对（应新在上、子节点跟父节点）：%+v", page.Nodes)
	}
	if !page.Nodes[0].BranchActive || page.Nodes[1].BranchActive || page.Nodes[2].BranchActive {
		t.Fatalf("看板的活跃子树不对：%+v", page.Nodes)
	}
	if len(page.FilterChoices) != 3 || page.FilterChoices[0].ID != "new-1" {
		t.Fatalf("移动端筛选芯片顺序不对：%+v", page.FilterChoices)
	}

	l.Push(`{"type":"conv.state","conv":"` + convName + `","full":false,"key":"k-order","process":true,"agent_tree":{` +
		`"totalNodes":2,"activeCount":0,"roots":[` +
		`{"id":"done-k","typeName":"research","role":"先完成","status":"completed","killed":true},` +
		`{"id":"run-k","typeName":"worker","role":"运行被杀","status":"running","killed":true}]}}`)
	until(t, c, changed, func() bool {
		st := c.hub.Conv(c.hub.ForegroundID()).Conv.State().AgentTree
		return st != nil && len(st.Roots) == 2 && st.Roots[1].ID == "run-k"
	})
	dc.pull(t, c)
	roots := dc.state.ForegroundChat().AgentTree.Value.Roots
	if len(roots) != 2 ||
		roots[0].ID != "run-k" || roots[0].StatusText != "已终止" || roots[0].GroupStatusText != "已终止" || roots[0].Tone != "disabled" || roots[0].Ongoing ||
		roots[1].ID != "done-k" || roots[1].StatusText != "已完成" || roots[1].GroupStatusText != "" || roots[1].Tone != "neutral" || roots[1].Ongoing {
		t.Fatalf("移动端根节点 Killed 投影不对：%+v", roots)
	}

	l.Push(`{"type":"conv.agent_tree","conv":"` + convName + `","sessionId":"s1","totalNodes":2,"activeCount":0,"nodes":[` +
		`{"id":"done-k","parentId":"s1","depth":1,"typeName":"research","role":"先完成","status":"completed","killed":true,"spawnStepIndex":10,"startedAt":1000},` +
		`{"id":"run-k","parentId":"s1","depth":1,"typeName":"worker","role":"运行被杀","status":"running","killed":true,"spawnStepIndex":20,"startedAt":2000}]}`)
	until(t, c, changed, func() bool {
		b := c.hub.Conv(c.hub.ForegroundID()).Conv.AgentTreeBoard()
		return len(b.Nodes) == 2 && b.Nodes[0].ID == "run-k"
	})
	killedPage := call[AgentTreePage](t, c, "agent_tree", nil)
	if len(killedPage.Nodes) != 2 ||
		killedPage.Nodes[0].DisplayStatusText != "已终止" || killedPage.Nodes[0].GroupStatusText != "已终止" || killedPage.Nodes[0].Tone != "disabled" ||
		killedPage.Nodes[1].DisplayStatusText != "已完成" || killedPage.Nodes[1].GroupStatusText != "" || killedPage.Nodes[1].Tone != "neutral" || !killedPage.Setback {
		t.Fatalf("移动端看板节点 Killed 投影不对：%+v", killedPage.Nodes)
	}
}

func TestAgyAgentTreeAndSubagentPageShowFullModelAndEffort(t *testing.T) {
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

	convName := ""
	c.Do(func() { convName = c.hub.Conv(c.hub.ForegroundID()).Conv.Name() })
	l := d.Chat(id)
	l.Push(`{"type":"conv.state","conv":"` + convName + `","full":false,"harness":"agy","process":true,` +
		`"models":[{"value":"gemini-4-neon","displayName":"Gemini 4 Neon"},{"value":"gemini-4-hydrogen-tiered-high","displayName":"Gemini 4 Hydrogen Tiered (High)"}],` +
		`"agent_tree":{"totalNodes":2,"activeCount":1,"roots":[` +
		`{"id":"ag-tiered","typeName":"worker","role":"分档子代理","model":"gemini-4-hydrogen-tiered-high","status":"running"},` +
		`{"id":"ag-plain","typeName":"worker","role":"基础子代理","model":"gemini-4-neon","effort":"high","status":"completed"}]}}`)
	until(t, c, changed, func() bool { return c.hub.Conv(c.hub.ForegroundID()).Conv.State().AgentTree != nil })

	dc := newDeltaClient(t, c)
	fb := dc.state.ForegroundChat().AgentTree.Value.Fallback
	if fb == nil || len(fb.Nodes) != 2 {
		t.Fatalf("兜底看板节点缺失：%+v", fb)
	}
	if fb.Nodes[0].ModelName != "gemini-4-neon · 高" || fb.Nodes[1].ModelName != "gemini-4-hydrogen-tiered-high" {
		t.Fatalf("兜底看板应保留 agy 完整模型名与未内嵌思考强度：%+v", fb.Nodes)
	}

	call[OKReply](t, c, "watch", map[string]any{"kind": "agent_tree", "on": true})
	until(t, c, changed, func() bool { return took(l, coreapi.MethodConvAgentTree) })
	l.Push(`{"type":"conv.agent_tree","conv":"` + convName + `","sessionId":"s1","totalNodes":2,"activeCount":1,"nodes":[` +
		`{"id":"ag-tiered","parentId":"s1","depth":1,"typeName":"worker","role":"分档子代理","model":"gemini-4-hydrogen-tiered-high","effort":"high","status":"running","steps":3,"spawnStepIndex":2,"startedAt":2000},` +
		`{"id":"ag-plain","parentId":"s1","depth":1,"typeName":"worker","role":"基础子代理","model":"gemini-4-neon","effort":"high","status":"completed","steps":2,"spawnStepIndex":1,"startedAt":1000,"updatedAt":5000}]}`)
	until(t, c, changed, func() bool { return c.hub.Conv(c.hub.ForegroundID()).Conv.AgentTreeBoard().Loaded })

	page := call[AgentTreePage](t, c, "agent_tree", nil)
	if len(page.Nodes) != 2 ||
		page.Nodes[0].ModelName != "gemini-4-hydrogen-tiered-high" || page.Nodes[0].MetaLine != "gemini-4-hydrogen-tiered-high · 3 步" ||
		page.Nodes[1].ModelName != "gemini-4-neon · 高" || page.Nodes[1].MetaLine != "gemini-4-neon · 高 · 2 步 · 4 秒" {
		t.Fatalf("执行树节点模型展示不对：%+v", page.Nodes)
	}

	call[OKReply](t, c, "watch", map[string]any{"kind": "subagent", "id": "ag-tiered", "on": true})
	until(t, c, changed, func() bool { _, ok := c.hub.Conv(c.hub.ForegroundID()).Conv.Subagent("ag-tiered"); return ok })
	spTiered := call[SubagentPage](t, c, "subagent", map[string]string{"tool_use_id": "ag-tiered"})
	if spTiered.ModelName != "gemini-4-hydrogen-tiered-high" || spTiered.ModelText != "gemini-4-hydrogen-tiered-high" || spTiered.Meta == nil || spTiered.Meta.Effort != "high" {
		t.Fatalf("模型名已含同一思考强度时顶栏应去重且保留原始 meta.effort：%+v meta=%+v", spTiered, spTiered.Meta)
	}

	call[OKReply](t, c, "watch", map[string]any{"kind": "subagent", "id": "ag-plain", "on": true})
	until(t, c, changed, func() bool { _, ok := c.hub.Conv(c.hub.ForegroundID()).Conv.Subagent("ag-plain"); return ok })
	spPlain := call[SubagentPage](t, c, "subagent", map[string]string{"tool_use_id": "ag-plain"})
	if spPlain.ModelName != "gemini-4-neon" || spPlain.ModelText != "gemini-4-neon · 高" || spPlain.Meta == nil || spPlain.Meta.Effort != "high" {
		t.Fatalf("模型名不含思考强度时详情页应保留完整名、补拼 modelText 并保留 effort：%+v meta=%+v", spPlain, spPlain.Meta)
	}
}

func TestAgentTreePageDelegatedWorktreeProjection(t *testing.T) {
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

	convName := ""
	c.Do(func() { convName = c.hub.Conv(c.hub.ForegroundID()).Conv.Name() })
	l := d.Chat(id)
	l.Push(`{"type":"conv.state","conv":"` + convName + `","full":false,"process":false,"agent_tree":{` +
		`"totalNodes":1,"activeCount":0,"roots":[` +
		`{"id":"delegation:del-wt","typeName":"codex","role":"Codex","label":"可写改动","harness":"codex","delegated":true,"hasWritableWorktree":true,"dirtyWorktrees":1,"status":"completed"}]}}`)
	until(t, c, changed, func() bool { return c.hub.Conv(c.hub.ForegroundID()).Conv.State().AgentTree != nil })

	dc := newDeltaClient(t, c)
	roots := dc.state.ForegroundChat().AgentTree.Value.Roots
	if len(roots) != 1 || !roots[0].HasWritableWorktree || roots[0].DirtyWorktrees != 1 {
		t.Fatalf("ChatAgentTreeRoot 应透传 worktree 摘要标记: %+v", roots)
	}

	call[OKReply](t, c, "watch", map[string]any{"kind": "agent_tree", "on": true})
	until(t, c, changed, func() bool { return took(l, coreapi.MethodConvAgentTree) })
	l.Push(`{"type":"conv.agent_tree","conv":"` + convName + `","sessionId":"s1","totalNodes":1,"nodes":[` +
		`{"id":"delegation:del-wt","parentId":"s1","depth":1,"typeName":"codex","role":"Codex","label":"可写改动","harness":"codex","delegated":true,"round":3,"access_mode":"write","worktree":{"path":"/tmp/wt/del-wt","branch":"task/del-wt","base_commit":"abc1234","dirty":true,"changed_files":1,"ahead_commits":1,"status":"preserved"},"status":"completed","startedAt":1000,"updatedAt":2000}]}`)
	until(t, c, changed, func() bool { return c.hub.Conv(c.hub.ForegroundID()).Conv.AgentTreeBoard().Loaded })

	zhPage := call[AgentTreePage](t, c, "agent_tree", nil)
	if len(zhPage.Nodes) != 1 {
		t.Fatalf("nodes = %+v", zhPage.Nodes)
	}
	n := zhPage.Nodes[0]
	if !n.Delegated || n.Harness != "codex" || n.Round != 3 || n.AccessMode != "write" || n.Worktree == nil || n.Worktree.Branch != "task/del-wt" {
		t.Fatalf("AgentTreeNodeView 未透传委派与 worktree 字段: %+v", n)
	}
	if n.WorktreeLabel != "task/del-wt · 1 个改动文件 · 领先 1 个提交 · 已保留" {
		t.Fatalf("zh WorktreeLabel = %q", n.WorktreeLabel)
	}
	raw, err := json.Marshal(n)
	if err != nil {
		t.Fatal(err)
	}
	var m map[string]any
	if err := json.Unmarshal(raw, &m); err != nil {
		t.Fatal(err)
	}
	for _, k := range []string{"delegated", "harness", "round", "access_mode", "worktree", "worktreeLabel"} {
		if _, ok := m[k]; !ok {
			t.Errorf("AgentTreeNodeView JSON 缺少字段 %q: %s", k, raw)
		}
	}

	i18n.SetLocaleFunc(func() string { return "en" })
	enPage := call[AgentTreePage](t, c, "agent_tree", nil)
	if got := enPage.Nodes[0].WorktreeLabel; got != "task/del-wt · 1 changed file · 1 commit ahead · Preserved" {
		t.Fatalf("en WorktreeLabel = %q", got)
	}
}
