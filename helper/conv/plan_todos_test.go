package conv

import (
	"encoding/json"
	"reflect"
	"testing"

	"github.com/dzshzx/Zeta/helper/bridgeproto"
	"github.com/dzshzx/Zeta/helper/host"
	"github.com/dzshzx/Zeta/helper/sessionproto"
)

func planUpdateLine(entries ...bridgeproto.PlanEntry) string {
	if entries == nil {
		entries = []bridgeproto.PlanEntry{}
	}
	return busOut(bridgeproto.HarnessAgy, bridgeproto.PlanUpdateBody{Entries: entries})
}

func TestPlanUpdatedDrivesTodosAndYieldsToAuthoritativeTools(t *testing.T) {
	h := newAgyHarness(t, nil)
	h.call(1, "conv.open", map[string]any{"conv": "a", "cwd": "/w", "harness": "agy"})
	h.call(1, "conv.send", map[string]any{"conv": "a", "text": "推进任务"})
	c, l := h.conv(1, "a"), h.link(0)
	const sid = "11111111-2222-3333-4444-555555555501"
	h.feed(c, l, initLine(sid))

	// 1. 收到 plan_update：仅更新 conv.state.todos，不产生任何工作组/工具卡片
	h.feed(c, l, planUpdateLine(
		bridgeproto.PlanEntry{Key: "plan-0", Content: "调研", ActiveForm: "调研", Status: bridgeproto.PlanCompleted},
		bridgeproto.PlanEntry{Key: "plan-1", Content: "实现", ActiveForm: "实现", Status: bridgeproto.PlanInProgress},
	))
	wantPlan := []string{"plan-0 completed 调研/调研", "plan-1 in_progress 实现/实现"}
	if got := h.todos(1); !reflect.DeepEqual(got, wantPlan) {
		t.Fatalf("plan_update 未驱动 todos：got=%v want=%v", got, wantPlan)
	}
	for _, raw := range h.client(1).items {
		if it, _ := raw.(map[string]any); it["kind"] == "work" {
			t.Fatalf("plan_update 不得生成工具工作组条目：%v", it)
		}
	}

	// 2. 相同 plan_update 重复推送时不应再次下发 todos 状态增量
	pushes := h.todoPushes(1)
	h.feed(c, l, planUpdateLine(
		bridgeproto.PlanEntry{Key: "plan-0", Content: "调研", ActiveForm: "调研", Status: bridgeproto.PlanCompleted},
		bridgeproto.PlanEntry{Key: "plan-1", Content: "实现", ActiveForm: "实现", Status: bridgeproto.PlanInProgress},
	))
	if h.todoPushes(1) != pushes {
		t.Fatalf("相同 plan_update 不应重复推送 todos：before=%d after=%d", pushes, h.todoPushes(1))
	}

	// 3. 本轮正常结束后不清理 livePlan，避免待办条闪烁消失
	h.feed(c, l, answerLines("m1", "第一轮完成")...)
	h.feed(c, l, resultOK)
	if got := h.todos(1); !reflect.DeepEqual(got, wantPlan) {
		t.Fatalf("本轮结束后 livePlan 应保持展示：got=%v want=%v", got, wantPlan)
	}

	// 4. 收到真实 update_steps 的 tool_call 但尚未收到参数时，不应提前清空 livePlan
	h.call(1, "conv.send", map[string]any{"conv": "a", "text": "继续"})
	h.feed(c, l,
		initLine(sid),
		busOut(bridgeproto.HarnessAgy, bridgeproto.MessageStartBody{MessageID: "m2"}),
		busOut(bridgeproto.HarnessAgy, bridgeproto.ToolCallBody{ToolCallID: "tc-steps-1", Name: "update_steps"}),
	)
	if got := h.todos(1); !reflect.DeepEqual(got, wantPlan) {
		t.Fatalf("update_steps 参数未到前 livePlan 不应闪烁清空：got=%v want=%v", got, wantPlan)
	}

	// 5. 真实 update_steps 参数到达并推导出非空待办后，livePlan 让位于权威工具步骤
	h.feed(c, l,
		busOut(bridgeproto.HarnessAgy, bridgeproto.ToolUpdateBody{
			ToolCallID: "tc-steps-1",
			Name:       "update_steps",
			Status:     bridgeproto.ToolInProgress,
			RawInput:   json.RawMessage(`{"steps":[{"title":"调研","status":"done"},{"title":"实现","status":"done"},{"title":"测试","status":"in_progress"}]}`),
		}),
		busOut(bridgeproto.HarnessAgy, bridgeproto.ToolResultBody{ToolCallID: "tc-steps-1", Status: bridgeproto.ToolCompleted, Text: "ok"}),
	)
	wantSteps := []string{"step-0 completed 调研/调研", "step-1 completed 实现/实现", "step-2 in_progress 测试/测试"}
	if got := h.todos(1); !reflect.DeepEqual(got, wantSteps) {
		t.Fatalf("update_steps 到达后应接管 todos：got=%v want=%v", got, wantSteps)
	}

	// 6. 后续新一轮 ACP plan_update 覆盖展示时，无关工具调用（read_file）不得把 livePlan 冲掉回退成旧步骤
	h.feed(c, l, planUpdateLine(
		bridgeproto.PlanEntry{Key: "plan-0", Content: "新阶段", ActiveForm: "新阶段", Status: bridgeproto.PlanInProgress},
	))
	wantPhase2 := []string{"plan-0 in_progress 新阶段/新阶段"}
	if got := h.todos(1); !reflect.DeepEqual(got, wantPhase2) {
		t.Fatalf("后续 plan_update 应覆盖展示：got=%v want=%v", got, wantPhase2)
	}
	h.feed(c, l, toolCall("m3", "tc-read", "read_file", `{"Path":"README.md"}`, "content", false)...)
	if got := h.todos(1); !reflect.DeepEqual(got, wantPhase2) {
		t.Fatalf("无关工具调用不得清除 livePlan：got=%v want=%v", got, wantPhase2)
	}

	// 7. 空列表 plan_update 显式清空展示（即便历史里存在旧 update_steps）
	h.feed(c, l, planUpdateLine())
	if got := h.todos(1); len(got) != 0 {
		t.Fatalf("空列表 plan_update 应清空 todos：got=%v", got)
	}

	// 8. 进程退出后清理 livePlan，回落到落盘历史里的权威工具步骤
	h.feed(c, l, planUpdateLine(
		bridgeproto.PlanEntry{Key: "plan-0", Content: "进程内临时计划", ActiveForm: "进程内临时计划", Status: bridgeproto.PlanInProgress},
	))
	if got := h.todos(1); !reflect.DeepEqual(got, []string{"plan-0 in_progress 进程内临时计划/进程内临时计划"}) {
		t.Fatalf("设置临时计划失败：got=%v", got)
	}
	l.emit(host.Exit{Code: 0})
	h.settle(c)
	if got := h.todos(1); !reflect.DeepEqual(got, wantSteps) {
		t.Fatalf("进程退出后应清理 livePlan 并回落到工具步骤：got=%v want=%v", got, wantSteps)
	}
}

func TestPlanUpdatedYieldsToStepTools(t *testing.T) {
	h := newAgyHarness(t, nil)
	h.call(1, "conv.open", map[string]any{"conv": "a", "cwd": "/w", "harness": "agy"})
	h.call(1, "conv.send", map[string]any{"conv": "a", "text": "开始"})
	c, l := h.conv(1, "a"), h.link(0)
	h.feed(c, l, initLine("s-tools"))

	// AGY update_steps 让位
	h.feed(c, l, planUpdateLine(bridgeproto.PlanEntry{Content: "临时项", Status: bridgeproto.PlanPending}))
	if got := h.todos(1); !reflect.DeepEqual(got, []string{"plan-0 pending 临时项/临时项"}) {
		t.Fatalf("plan_update 未生效：got=%v", got)
	}
	h.feed(c, l, toolCall("m1", "w1", "update_steps", `{"steps":[{"title":"权威项","status":"in_progress"}]}`, "ok", false)...)
	if got := h.todos(1); !reflect.DeepEqual(got, []string{"step-0 in_progress 权威项/权威项"}) {
		t.Fatalf("update_steps 未接管 livePlan：got=%v", got)
	}

	// Codex update_plan 让位
	h.feed(c, l, planUpdateLine(bridgeproto.PlanEntry{Content: "再覆盖", Status: bridgeproto.PlanInProgress}))
	h.feed(c, l, toolCall("m2", "t1", "update_plan", `{"plan":[{"step":"建任务","status":"completed"}]}`, "ok", false)...)
	if got := h.todos(1); !reflect.DeepEqual(got, []string{"step-0 completed 建任务/建任务"}) {
		t.Fatalf("update_plan 未接管 livePlan：got=%v", got)
	}
}

func TestPlanUpdatedClearedOnConversationReset(t *testing.T) {
	h := newAgyHarness(t, nil)
	h.call(1, "conv.open", map[string]any{"conv": "a", "cwd": "/w", "harness": "agy"})
	h.call(1, "conv.send", map[string]any{"conv": "a", "text": "开始"})
	c, l := h.conv(1, "a"), h.link(0)
	h.feed(c, l,
		initLine("s-before-clear"),
		planUpdateLine(bridgeproto.PlanEntry{Key: "plan-0", Content: "旧会话待办", ActiveForm: "旧会话待办", Status: bridgeproto.PlanInProgress}),
	)
	if got := h.todos(1); len(got) != 1 {
		t.Fatalf("清理前应有 1 条 livePlan：got=%v", got)
	}

	h.feed(c, l, busOut(bridgeproto.HarnessAgy, bridgeproto.ConversationResetBody{NewSessionID: "s-after-clear"}))
	if got := h.todos(1); len(got) != 0 {
		t.Fatalf("/clear (conversation_reset) 后应清空 livePlan：got=%v", got)
	}
}

func TestPlanUpdatedClearedOnReloadHistory(t *testing.T) {
	h := newHarness(t)
	file := reloadRecord(t, h)
	h.m.deps.Coord.Handoff = func(string) sessionproto.Handoff { return sessionproto.Handoff{Handed: true} }
	h.call(1, "conv.open", map[string]any{"conv": "a", "cwd": "/w"})
	h.call(1, "conv.send", map[string]any{"conv": "a", "text": "一"})
	c, l := h.conv(1, "a"), h.link(0)
	h.feed(c, l,
		initLine("s1"),
		planUpdateLine(bridgeproto.PlanEntry{Key: "plan-0", Content: "内存计划", ActiveForm: "内存计划", Status: bridgeproto.PlanInProgress}),
	)
	h.feed(c, l, answerLines("m1", "答一")...)
	h.feed(c, l, resultOK)
	if got := h.todos(1); !reflect.DeepEqual(got, []string{"plan-0 in_progress 内存计划/内存计划"}) {
		t.Fatalf("handoff 前 livePlan 应存在：got=%v", got)
	}

	// 即使 reloadHistory 被直接调用（不经过进程退出）或经 handoff 触发，都应清理 livePlan 并以重载历史为准
	_, err := c.Call(func() (any, error) {
		c.setLivePlan([]sessionproto.Todo{{Key: "plan-0", Content: "待重载清理", ActiveForm: "待重载清理", Status: sessionproto.TodoInProgress}})
		c.reloadHistory(&freshRecord{
			file: file,
			res: HistoryResult{
				Events: []HistoryEvent{
					histUser("u1", "一"),
					histToolUse("m1", "tc-s", "update_steps", `{"steps":[{"title":"历史落盘步骤","status":"done"}]}`),
					histToolResult("tc-s", "ok", false, ""),
				},
			},
		})
		return nil, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	h.settle(c)
	want := []string{"step-0 completed 历史落盘步骤/历史落盘步骤"}
	if got := h.todos(1); !reflect.DeepEqual(got, want) {
		t.Fatalf("reloadHistory 后应清理 livePlan 并采用历史步骤：got=%v want=%v", got, want)
	}

	// 再验证完整 handoff 触发 reloadHistory 流程同样清理 livePlan
	h.feed(c, l, planUpdateLine(bridgeproto.PlanEntry{Key: "plan-0", Content: "旧实时计划", ActiveForm: "旧实时计划", Status: bridgeproto.PlanPending}))
	l.emit(host.Exit{Reason: host.ReasonReleased})
	waitFor(t, "终端接走后锁上", func() bool { return h.state(1, "blocked") == true })
	growRecord(t, h, file)
	h.call(1, "conv.handoff", map[string]any{"conv": "a"})
	h.settle(c)
	if got := h.todos(1); len(got) != 0 {
		t.Fatalf("handoff 重载无待办历史后 todos 应为空：got=%v", got)
	}
}

func TestPlanUpdatedYieldsOnEmptyTodoWriteAndDoesNotResurrectOnEarlier(t *testing.T) {
	h := newAgyHarness(t, nil)
	h.call(1, "conv.open", map[string]any{"conv": "a", "cwd": "/w", "harness": "agy"})
	h.call(1, "conv.send", map[string]any{"conv": "a", "text": "开始"})
	c, l := h.conv(1, "a"), h.link(0)
	h.feed(c, l,
		initLine("s-edge"),
		planUpdateLine(bridgeproto.PlanEntry{Key: "plan-0", Content: "临时计划", ActiveForm: "临时计划", Status: bridgeproto.PlanInProgress}),
	)

	// 同一批事件内先写非空再清空 update_steps，livePlan 必须让位为空清单
	var lines []string
	lines = append(lines, toolCall("m1", "w1", "update_steps", `{"steps":[{"title":"任务1","status":"in_progress"}]}`, "ok", false)...)
	lines = append(lines, toolCall("m2", "w2", "update_steps", `{"steps":[]}`, "ok", false)...)
	h.feed(c, l, lines...)
	if got := h.todos(1); len(got) != 0 {
		t.Fatalf("同批非空后清空 update_steps 应使 livePlan 让位为空清单：got=%v", got)
	}

	// epochGen 变更后（如 reload）在防抖刷出前 applyEarlier 不得复活旧 livePlan
	h.feed(c, l, planUpdateLine(bridgeproto.PlanEntry{Key: "plan-0", Content: "重载前计划", ActiveForm: "重载前计划", Status: bridgeproto.PlanInProgress}))
	_, err := c.Call(func() (any, error) {
		c.earlierFile = "f1"
		c.earlier = 1
		c.earlierAnchor = "anc1"
		c.epochGen++ // 模拟 reload 在防抖刷出前递增代次
		_ = c.applyEarlier(HistoryResult{
			Events: []HistoryEvent{histUser("u0", "更早消息")},
		}, nil, "f1", 1, "anc1")
		return nil, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	h.settle(c)
	if got := h.todos(1); len(got) != 0 {
		t.Fatalf("epochGen 已变后 applyEarlier 不得复活失效 livePlan：got=%v", got)
	}
}

func TestCodexPlanUpdateAndStepConsistentAcrossReload(t *testing.T) {
	h := newHarness(t)
	h.call(1, "conv.open", map[string]any{"conv": "a", "cwd": "/w", "harness": "codex"})
	h.call(1, "conv.send", map[string]any{"conv": "a", "text": "执行计划"})
	c, l := h.conv(1, "a"), h.link(0)

	const planInput = `{"explanation":"先调研再修改","steps":[{"title":"查","status":"completed"},{"title":"改","status":"in_progress"}]}`
	h.feed(c, l,
		initLineFor(bridgeproto.HarnessCodex, "codex-plan-s1"),
		busOut(bridgeproto.HarnessCodex, bridgeproto.PlanUpdateBody{
			Explanation: "先调研再修改",
			Entries: []bridgeproto.PlanEntry{
				{Content: "查", Status: bridgeproto.PlanCompleted},
				{Content: "改", Status: bridgeproto.PlanInProgress},
			},
		}),
		busOut(bridgeproto.HarnessCodex, bridgeproto.ToolCallBody{
			ToolCallID: "codex-plan-1",
			Name:       "update_plan",
			Status:     bridgeproto.ToolInProgress,
			RawInput:   json.RawMessage(planInput),
		}),
		busOut(bridgeproto.HarnessCodex, bridgeproto.ToolResultBody{
			ToolCallID: "codex-plan-1",
			Name:       "update_plan",
			Status:     bridgeproto.ToolCompleted,
			Text:       "先调研再修改",
		}),
	)

	wantTodos := []string{"step-0 completed 查/查", "step-1 in_progress 改/改"}
	if got := h.todos(1); !reflect.DeepEqual(got, wantTodos) {
		t.Fatalf("实时 Codex todos 不对：got=%v want=%v", got, wantTodos)
	}

	var liveResult string
	var liveInput map[string]any
	for _, raw := range h.client(1).items {
		it, _ := raw.(map[string]any)
		if it["kind"] != "work" {
			continue
		}
		steps, _ := it["steps"].([]any)
		for _, sr := range steps {
			s, _ := sr.(map[string]any)
			if s["name"] == "update_plan" {
				liveResult, _ = s["result"].(string)
				liveInput, _ = s["input"].(map[string]any)
			}
		}
	}
	if liveResult != "先调研再修改" || liveInput["explanation"] != "先调研再修改" {
		t.Fatalf("实时 update_plan 缺少 explanation：input=%v result=%q", liveInput, liveResult)
	}

	// 重载历史（含与实时一致的 update_plan tool_use + tool_result）
	_, err := c.Call(func() (any, error) {
		c.reloadHistory(&freshRecord{
			file: "/tmp/codex-plan-s1.jsonl",
			res: HistoryResult{
				Events: []HistoryEvent{
					histUser("u1", "执行计划"),
					histToolUse("m1", "c1", "update_plan", planInput),
					histToolResult("c1", "先调研再修改", false, ""),
				},
			},
		})
		return nil, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	h.settle(c)

	if got := h.todos(1); !reflect.DeepEqual(got, wantTodos) {
		t.Fatalf("重载后 Codex todos 与实时不一致：got=%v want=%v", got, wantTodos)
	}
	var reloadResult string
	var reloadInput map[string]any
	for _, raw := range h.client(1).items {
		it, _ := raw.(map[string]any)
		if it["kind"] != "work" {
			continue
		}
		steps, _ := it["steps"].([]any)
		for _, sr := range steps {
			s, _ := sr.(map[string]any)
			if s["name"] == "update_plan" {
				reloadResult, _ = s["result"].(string)
				reloadInput, _ = s["input"].(map[string]any)
			}
		}
	}
	if reloadResult != liveResult || !reflect.DeepEqual(reloadInput, liveInput) {
		t.Fatalf("重载后 update_plan 与实时不一致：\nlive:   input=%v result=%q\nreload: input=%v result=%q",
			liveInput, liveResult, reloadInput, reloadResult)
	}
}
