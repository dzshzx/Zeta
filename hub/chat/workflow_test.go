package chat

import (
	"encoding/json"
	"reflect"
	"testing"

	"github.com/dzshzx/Zeta/helper/coreapi"
	helperlocales "github.com/dzshzx/Zeta/helper/locales"
	"github.com/dzshzx/Zeta/helper/sessionproto"
	"github.com/dzshzx/Zeta/helper/tasks"
)

func workflowTask(st tasks.State, phases ...coreapi.WorkflowPhase) tasks.Task {
	return tasks.Task{ID: "w1", Type: "local_workflow", Kind: tasks.KindAgent, State: st, ToolUseID: "toolu_wf", Description: "清理四个仓",
		StartedAt: 1000, Workflow: &coreapi.Workflow{Name: "cleanup", Tokens: 715_000, Phases: phases}}
}

func TestWorkflowRunWhileRunning(t *testing.T) {
	s := State{Process: true,
		Tasks: []tasks.Task{workflowTask(tasks.StateRunning,
			coreapi.WorkflowPhase{Title: "修改", Total: 4, Done: 4},
			coreapi.WorkflowPhase{Title: "审查", Total: 6, Done: 2, Failed: 1, Running: 2, Queued: []string{"审查:保留期"}},
			coreapi.WorkflowPhase{Title: "返修"})},
		AgentTree: &coreapi.AgentTreeState{Workflows: []coreapi.WorkflowRunSummary{{ID: "w1", Status: sessionproto.AgentNodeWaiting, ToolUseID: "toolu_wf", StartedAt: 900,
			Workflow: &coreapi.Workflow{Name: "cleanup", Phases: []coreapi.WorkflowPhase{{Title: "修改", Total: 4, Done: 4}}}}}},
	}
	runs := s.WorkflowRuns("zh-Hans")
	if len(runs) != 1 {
		t.Fatalf("两处是同一次运行：%+v", runs)
	}
	r := runs[0]
	if r.Title != "清理四个仓" || r.Name != "cleanup" || r.Mark != WorkflowRunning || r.Current != 1 || r.WorkflowCount != (WorkflowCount{Ended: 7, Failed: 1, Active: 2, Total: 10}) ||
		r.Summary != "2 个运行中" || r.Failures != "1 个失败" || r.Tokens != "共 715K Token" || r.Record != "进行中" || r.Now != "审查 3/6" || r.EndedAt != 0 || r.StartedAt != 900 {
		t.Errorf("总的：%+v", r)
	}
	var got []string
	for _, p := range r.Phases {
		got = append(got, p.Title+" "+string(p.Mark)+" "+p.Progress)
	}
	if want := []string{"修改 done 4/4", "审查 running 3/6", "返修 pending 未开始"}; !reflect.DeepEqual(got, want) {
		t.Errorf("各阶段 %q，要 %q", got, want)
	}
	if n := s.ActiveBackgroundCount(); n != 2 {
		t.Errorf("在跑的后台数 %d，要 2", n)
	}
	if got := s.ExtraTasks(); len(got) != 0 || s.HasExtraTasks() {
		t.Errorf("工作流不再作为普通后台任务列出：%+v", got)
	}
	bg := s.BackgroundStatus(false)
	if bg.Kind != BackgroundKindWorkflow || bg.Running != 2 || bg.Rest != 0 || bg.Total != 10 || !bg.Active || !bg.HasEntries || !reflect.DeepEqual(bg.Order, []string{BackgroundEntryWorkflow}) {
		t.Errorf("后台状态：%+v", bg)
	}

	s.Tasks = append(s.Tasks, tasks.Task{ID: "sh", Kind: tasks.KindCommand, State: tasks.StateRunning})
	if bg := s.BackgroundStatus(false); bg.Kind != BackgroundKindMixed || bg.Running != 3 || bg.Rest != 1 {
		t.Errorf("还有后台命令在跑：%+v", bg)
	}
}

func TestWorkflowMergeOrder(t *testing.T) {
	s := State{
		Tasks: []tasks.Task{
			{ID: "a", Type: "local_workflow", Description: "第一条"},
			{ID: "a", Type: "local_workflow", Description: "重复任务"},
			{ID: "b", Type: "local_workflow", Description: "单独的任务", StartedAt: 2},
		},
		AgentTree: &coreapi.AgentTreeState{Workflows: []coreapi.WorkflowRunSummary{
			{ID: "a", StartedAt: 1}, {ID: "a", Title: "较新", StartedAt: 2}, {ID: "a", Title: "同时", StartedAt: 2},
		}},
	}
	runs := s.WorkflowRuns("zh-Hans")
	var titles []string
	for _, r := range runs {
		titles = append(titles, r.Title)
	}
	if !reflect.DeepEqual(titles, []string{"较新", "同时", "单独的任务", "第一条"}) {
		t.Fatalf("工作流合并顺序错误 %q", titles)
	}
	if page, ok := s.WorkflowPage(WorkflowBoard{}, "a", "zh-Hans"); !ok || !reflect.DeepEqual(page.WorkflowRun, runs[0]) {
		t.Errorf("详情与列表首条不符 %+v", page.WorkflowRun)
	}
}

func TestWorkflowRunBetweenBatches(t *testing.T) {
	s := State{Process: true, Tasks: []tasks.Task{workflowTask(tasks.StateRunning, coreapi.WorkflowPhase{Title: "扫描", Total: 2, Done: 2}, coreapi.WorkflowPhase{Title: "汇总"})}}
	if r := s.WorkflowRuns("zh-Hans")[0]; r.Current != 0 || r.Mark != WorkflowRunning || r.Summary != "" {
		t.Errorf("%+v", r)
	}
	if n := s.ActiveBackgroundCount(); n != 1 {
		t.Errorf("在跑的后台数 %d，要 1", n)
	}
	s.Tasks[0].Workflow = nil
	if r := s.WorkflowRuns("zh-Hans")[0]; r.Current != -1 || len(r.Phases) != 0 || r.Title != "清理四个仓" {
		t.Errorf("还没收到进度：%+v", r)
	}
}

// 在终端里跑着的会话（Blocked）：没有 Zeta 的进程，记录里还没结束的工作流照样在跑。
func TestWorkflowRunInOccupiedSession(t *testing.T) {
	s := State{Blocked: true, AgentTree: &coreapi.AgentTreeState{Workflows: []coreapi.WorkflowRunSummary{
		{ID: "w1", Status: sessionproto.AgentNodeWaiting, StartedAt: 900, Workflow: &coreapi.Workflow{Name: "cleanup"}}}}}
	if r := s.WorkflowRuns("zh-Hans")[0]; r.Mark != WorkflowRunning {
		t.Errorf("标记 %s", r.Mark)
	}
	for _, listed := range [][]tasks.Task{nil, {{ID: "sh", Kind: tasks.KindCommand, State: tasks.StateCompleted}}} {
		s.Tasks = listed
		if bg := s.BackgroundStatus(false); s.ActiveBackgroundCount() != 0 || bg.Active || bg.Running != 0 {
			t.Errorf("在终端里跑的不算 Zeta 的后台（列着 %d 个任务）：%d，%+v", len(listed), s.ActiveBackgroundCount(), bg)
		}
	}
	s.Blocked, s.Tasks = false, nil
	if r := s.WorkflowRuns("zh-Hans")[0]; r.Mark != WorkflowStopped {
		t.Errorf("没有进程了：标记 %s", r.Mark)
	}
}

func TestWorkflowRunRecord(t *testing.T) {
	done := coreapi.WorkflowRunSummary{ID: "w1", Title: "清理", Status: sessionproto.AgentNodeCompleted, StartedAt: 1000, EndedAt: 321_000,
		Workflow: &coreapi.Workflow{Name: "cleanup", Phases: []coreapi.WorkflowPhase{{Title: "修改", Total: 11, Done: 10, Failed: 1}, {Title: "返修"}}}}
	for _, tc := range []struct {
		name    string
		process bool
		run     func(r *coreapi.WorkflowRunSummary)
		task    tasks.State
		mark    WorkflowMark
		record  string
	}{
		{"做完", false, nil, "", WorkflowDone, "11 个子代理 · 1 个失败 · 5 分 20 秒"},
		{"任务里的进度旧了", true, nil, tasks.StateCompleted, WorkflowDone, "11 个子代理 · 1 个失败 · 5 分 20 秒"},
		{"结果还没读到", true, func(r *coreapi.WorkflowRunSummary) { r.Status, r.EndedAt = sessionproto.AgentNodeWaiting, 0 }, tasks.StateStopped, WorkflowStopped, "已停止 · 1 个子代理"},
		{"脚本出错", false, func(r *coreapi.WorkflowRunSummary) { r.Status = sessionproto.AgentNodeFailed }, "", WorkflowFailed, "失败 · 11 个子代理 · 1 个失败 · 5 分 20 秒"},
		{"进程没了", false, func(r *coreapi.WorkflowRunSummary) { r.Status, r.EndedAt = sessionproto.AgentNodeWaiting, 0 }, "", WorkflowStopped, "已停止 · 11 个子代理 · 1 个失败"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := done
			if tc.run != nil {
				tc.run(&r)
			}
			s := State{Process: tc.process, AgentTree: &coreapi.AgentTreeState{Workflows: []coreapi.WorkflowRunSummary{r}}}
			if tc.task != "" {
				s.Tasks = []tasks.Task{workflowTask(tc.task, coreapi.WorkflowPhase{Title: "修改", Total: 1, Done: 1})}
			}
			got := s.WorkflowRuns("zh-Hans")[0]
			if got.Mark != tc.mark || got.Record != tc.record {
				t.Errorf("%s %q，要 %s %q", got.Mark, got.Record, tc.mark, tc.record)
			}
			if s.ActiveBackgroundCount() != 0 {
				t.Error("结束了就不算在跑")
			}
			for _, p := range got.Phases {
				if p.Expanded != (p.Failed > 0 || len(got.Phases) == 1) {
					t.Errorf("结束后展开有失败的和唯一的阶段：%+v", p)
				}
				if p.Total == 0 && p.Progress != "未执行" {
					t.Errorf("没跑到的阶段：%+v", p)
				}
			}
		})
	}
}

func TestWorkflowPageSeparatesRepeatedPhaseNames(t *testing.T) {
	var progress []tasks.WorkflowItem
	if err := json.Unmarshal([]byte(`[
		{"type":"workflow_phase","index":0,"title":"核对"},
		{"type":"workflow_phase","index":2,"title":"核对"},
		{"type":"workflow_agent","index":1,"phaseIndex":0,"phaseTitle":"核对","agentId":"first","state":"done"},
		{"type":"workflow_agent","index":3,"phaseIndex":2,"phaseTitle":"核对","agentId":"second","state":"error"},
		{"type":"workflow_agent","index":4,"agentId":"extra","state":"done"}
	]`), &progress); err != nil {
		t.Fatal(err)
	}
	w := tasks.WorkflowOf("check", progress)
	s := State{Tasks: []tasks.Task{{ID: "w", Type: "local_workflow", State: tasks.StateCompleted, Workflow: w}}}
	board := WorkflowBoard{Loaded: true, agents: []coreapi.AgentTreeNode{
		{ID: "second", Phase: "核对", Status: sessionproto.AgentNodeFailed, StartedAt: 10000, UpdatedAt: 14000},
		{ID: "first", Phase: "核对", Status: sessionproto.AgentNodeCompleted, StartedAt: 1000, UpdatedAt: 3000},
		{ID: "extra", Status: sessionproto.AgentNodeCompleted},
	}}
	page, ok := s.WorkflowPage(board, "w", "zh-Hans")
	if !ok || len(page.Groups) != 3 {
		t.Fatalf("第零阶段与未分组成员合并 %+v", page)
	}
	for i, want := range []string{"first", "second", "extra"} {
		g := page.Groups[i]
		if g.Total != 1 || len(g.Agents) != 1 || g.Agents[0].ID != want {
			t.Fatalf("第 %d 组成员不符 %+v", i, g)
		}
	}
	if page.Groups[0].Elapsed != "2 秒" || page.Groups[1].Elapsed != "4 秒" || page.Groups[0].Expanded || !page.Groups[1].Expanded {
		t.Fatalf("同名阶段耗时或展开错误 %+v", page.Groups)
	}
}

func TestWorkflowPage(t *testing.T) {
	node := func(id, phase, status string, start int64) coreapi.AgentTreeNode {
		return coreapi.AgentTreeNode{ID: id, ParentID: "w1", Label: "审查:" + id, Phase: phase, Status: status, Model: "claude-haiku-5-5", StartedAt: start, UpdatedAt: start + 38_000,
			Tokens: 41_000, Activity: "/w/a.go", ActivityMsg: &helperlocales.Msg{Key: "chatToolRead", Args: map[string]any{"name": "a.go"}}, Summary: "没有问题\n第二行"}
	}
	failed := node("a2", "审查", sessionproto.AgentNodeFailed, 2000)
	failed.Failure = &coreapi.AgentFailure{Kind: "error", Text: "接口返回 400"}
	source, workflows := splitAgentTreePush(coreapi.AgentTreePush{SessionID: "s", Nodes: []coreapi.AgentTreeNode{
		{ID: "w1", ParentID: "s", TypeName: sessionproto.AgentTypeWorkflow, Status: sessionproto.AgentNodeWaiting},
		{ID: "x", ParentID: "s", Status: sessionproto.AgentNodeRunning},
		node("a0", "修改", sessionproto.AgentNodeCompleted, 1000), node("a1", "审查", sessionproto.AgentNodeRunning, 2000), failed,
	}, Alerts: []coreapi.AgentTreeAlert{{Kind: "error", NodeID: "a2"}}})
	if tree := source.board(1); len(tree.Nodes) != 1 || tree.Nodes[0].ID != "x" || len(tree.Alerts) != 0 {
		t.Fatalf("执行树看板里只剩普通子代理：%+v", tree.Nodes)
	}
	board := WorkflowBoard{Loaded: true, agents: workflows[0].Agents}
	s := State{Process: true, Tasks: []tasks.Task{workflowTask(tasks.StateRunning, coreapi.WorkflowPhase{Title: "修改", Total: 1, Done: 1},
		coreapi.WorkflowPhase{Title: "审查", Total: 3, Failed: 1, Running: 1, Queued: []string{"审查:a3"}}, coreapi.WorkflowPhase{Title: "返修"})}}
	page, ok := s.WorkflowPage(board, "w1", "zh-Hans")
	if !ok || !page.Loaded {
		t.Fatal("没有这次工作流")
	}
	var got []string
	for _, g := range page.Groups {
		line := g.Title + " " + g.Elapsed
		if g.Expanded {
			line += " 展开"
		}
		got = append(got, line)
	}
	if want := []string{"审查  展开", "修改 38 秒", "返修 "}; !reflect.DeepEqual(got, want) {
		t.Errorf("阶段 %q，要 %q", got, want)
	}
	meta := "Haiku 5.5 · 38 秒 · 41K Token"
	if want := []WorkflowAgent{
		{ID: "a2", Label: "审查:a2", Mark: WorkflowFailed, Detail: "接口返回 400", Meta: meta, Status: "失败"},
		{ID: "a1", Label: "审查:a1", Mark: WorkflowRunning, Detail: "读取 a.go", Meta: meta, Status: "运行中"},
		{Label: "审查:a3", Mark: WorkflowPending, Status: "排队中"},
	}; !reflect.DeepEqual(page.Groups[0].Agents, want) {
		t.Errorf("子代理\n%+v\n要\n%+v", page.Groups[0].Agents, want)
	}
	if a := page.Groups[1].Agents[0]; a.Detail != "没有问题 第二行" || a.Status != "已完成" {
		t.Errorf("做完的写结果：%+v", a)
	}
	s.Tasks[0].State = tasks.StateStopped
	page, _ = s.WorkflowPage(board, "w1", "zh-Hans")
	if page.Active != 0 {
		t.Errorf("已停止工作流的 Active 应归零，实际 %d", page.Active)
	}
	for _, g := range page.Groups {
		if g.Active != 0 {
			t.Errorf("已停止工作流阶段 %q 的 Active 应归零，实际 %d", g.Title, g.Active)
		}
		for _, a := range g.Agents {
			if a.ID == "a1" && (a.Mark != WorkflowStopped || a.Detail != "没有问题 第二行" || a.Status != WorkflowStopped.Text("zh-Hans")) {
				t.Errorf("整次运行停了，没写完的子代理也算停了：%+v", a)
			}
		}
	}
	if _, ok := s.WorkflowPage(board, "没有", "zh-Hans"); ok {
		t.Error("不认识的 id")
	}
}
