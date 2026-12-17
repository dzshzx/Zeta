package conv

import (
	"reflect"
	"testing"

	"github.com/dzshzx/Zeta/helper/host"
	"github.com/dzshzx/Zeta/helper/sessionproto"
)

func TestPlanUpdatedDrivesTodosAndYieldsToAuthoritativeTools(t *testing.T) {
	h := newAgyHarness(t, nil)
	h.call(1, "conv.open", map[string]any{"conv": "a", "cwd": "/w", "harness": "agy"})
	h.call(1, "conv.send", map[string]any{"conv": "a", "text": "推进任务"})
	c, l := h.conv(1, "a"), h.link(0)
	const sid = "11111111-2222-3333-4444-555555555501"
	h.feed(c, l, initLine(sid))

	// 1. 收到 system/plan_updated：仅更新 conv.state.todos，不产生任何工作组/工具卡片
	h.feed(c, l, `{"type":"system","subtype":"plan_updated","todos":[{"key":"plan-0","content":"调研","active_form":"调研","status":"completed"},{"key":"plan-1","content":"实现","active_form":"实现","status":"in_progress"}]}`)
	wantPlan := []string{"plan-0 completed 调研/调研", "plan-1 in_progress 实现/实现"}
	if got := h.todos(1); !reflect.DeepEqual(got, wantPlan) {
		t.Fatalf("plan_updated 未驱动 todos：got=%v want=%v", got, wantPlan)
	}
	for _, raw := range h.client(1).items {
		if it, _ := raw.(map[string]any); it["kind"] == "work" {
			t.Fatalf("plan_updated 不得生成工具工作组条目：%v", it)
		}
	}

	// 2. 相同 plan_updated 重复推送时不应再次下发 todos 状态增量
	pushes := h.todoPushes(1)
	h.feed(c, l, `{"type":"system","subtype":"plan_updated","todos":[{"key":"plan-0","content":"调研","active_form":"调研","status":"completed"},{"key":"plan-1","content":"实现","active_form":"实现","status":"in_progress"}]}`)
	if h.todoPushes(1) != pushes {
		t.Fatalf("相同 plan_updated 不应重复推送 todos：before=%d after=%d", pushes, h.todoPushes(1))
	}

	// 3. 本轮正常结束后不清理 livePlan，避免待办条闪烁消失
	h.feed(c, l, answerLines("m1", "第一轮完成")...)
	h.feed(c, l, resultOK)
	if got := h.todos(1); !reflect.DeepEqual(got, wantPlan) {
		t.Fatalf("本轮结束后 livePlan 应保持展示：got=%v want=%v", got, wantPlan)
	}

	// 4. 收到真实 update_steps 的 stream_event(content_block_start) 但尚未收到参数时，不应提前清空 livePlan
	h.call(1, "conv.send", map[string]any{"conv": "a", "text": "继续"})
	h.feed(c, l,
		initLine(sid),
		`{"type":"stream_event","event":{"type":"message_start","message":{"id":"m2"}}}`,
		`{"type":"stream_event","event":{"type":"content_block_start","index":0,"content_block":{"type":"tool_use","id":"tc-steps-1","name":"update_steps"}}}`,
	)
	if got := h.todos(1); !reflect.DeepEqual(got, wantPlan) {
		t.Fatalf("update_steps 参数未到前 livePlan 不应闪烁清空：got=%v want=%v", got, wantPlan)
	}

	// 5. 真实 update_steps 参数到达并推导出非空待办后，livePlan 让位于权威工具步骤
	h.feed(c, l,
		`{"type":"assistant","message":{"id":"m2","content":[{"type":"tool_use","id":"tc-steps-1","name":"update_steps","input":{"steps":[{"title":"调研","status":"done"},{"title":"实现","status":"done"},{"title":"测试","status":"in_progress"}]}}]}}`,
		`{"type":"user","message":{"content":[{"type":"tool_result","tool_use_id":"tc-steps-1","content":"ok"}]}}`,
	)
	wantSteps := []string{"step-0 completed 调研/调研", "step-1 completed 实现/实现", "step-2 in_progress 测试/测试"}
	if got := h.todos(1); !reflect.DeepEqual(got, wantSteps) {
		t.Fatalf("update_steps 到达后应接管 todos：got=%v want=%v", got, wantSteps)
	}

	// 6. 后续新一轮 ACP plan_updated 覆盖展示时，无关工具调用（read_file）不得把 livePlan 冲掉回退成旧步骤
	h.feed(c, l, `{"type":"system","subtype":"plan_updated","todos":[{"key":"plan-0","content":"新阶段","active_form":"新阶段","status":"in_progress"}]}`)
	wantPhase2 := []string{"plan-0 in_progress 新阶段/新阶段"}
	if got := h.todos(1); !reflect.DeepEqual(got, wantPhase2) {
		t.Fatalf("后续 plan_updated 应覆盖展示：got=%v want=%v", got, wantPhase2)
	}
	h.feed(c, l, toolCall("m3", "tc-read", "read_file", `{"Path":"README.md"}`, "content", false)...)
	if got := h.todos(1); !reflect.DeepEqual(got, wantPhase2) {
		t.Fatalf("无关工具调用不得清除 livePlan：got=%v want=%v", got, wantPhase2)
	}

	// 7. 空列表 plan_updated 显式清空展示（即便历史里存在旧 update_steps）
	h.feed(c, l, `{"type":"system","subtype":"plan_updated","todos":[]}`)
	if got := h.todos(1); len(got) != 0 {
		t.Fatalf("空列表 plan_updated 应清空 todos：got=%v", got)
	}

	// 8. 进程退出后清理 livePlan，回落到落盘历史里的权威工具步骤
	h.feed(c, l, `{"type":"system","subtype":"plan_updated","todos":[{"key":"plan-0","content":"进程内临时计划","active_form":"进程内临时计划","status":"in_progress"}]}`)
	if got := h.todos(1); !reflect.DeepEqual(got, []string{"plan-0 in_progress 进程内临时计划/进程内临时计划"}) {
		t.Fatalf("设置临时计划失败：got=%v", got)
	}
	l.emit(host.Exit{Code: 0})
	h.settle(c)
	if got := h.todos(1); !reflect.DeepEqual(got, wantSteps) {
		t.Fatalf("进程退出后应清理 livePlan 并回落到工具步骤：got=%v want=%v", got, wantSteps)
	}
}

func TestPlanUpdatedYieldsToTaskToolsAndTodoWrite(t *testing.T) {
	h := newAgyHarness(t, nil)
	h.call(1, "conv.open", map[string]any{"conv": "a", "cwd": "/w", "harness": "agy"})
	h.call(1, "conv.send", map[string]any{"conv": "a", "text": "开始"})
	c, l := h.conv(1, "a"), h.link(0)
	h.feed(c, l, initLine("s-tools"))

	// TodoWrite 让位
	h.feed(c, l, `{"type":"system","subtype":"plan_updated","todos":[{"content":"临时项","status":"pending"}]}`)
	if got := h.todos(1); !reflect.DeepEqual(got, []string{"plan-0 pending 临时项/临时项"}) {
		t.Fatalf("plan_updated 未生效：got=%v", got)
	}
	h.feed(c, l, toolCall("m1", "w1", "TodoWrite", `{"todos":[{"content":"权威项","status":"in_progress","activeForm":"处理中"}]}`, "ok", false)...)
	if got := h.todos(1); !reflect.DeepEqual(got, []string{"todo-0 in_progress 权威项/处理中"}) {
		t.Fatalf("TodoWrite 未接管 livePlan：got=%v", got)
	}

	// TaskCreate + TaskUpdate 让位
	h.feed(c, l, `{"type":"system","subtype":"plan_updated","todos":[{"content":"再覆盖","status":"in_progress"}]}`)
	h.feed(c, l, toolCall("m2", "t1", "TaskCreate", `{"subject":"建任务","activeForm":"创建中"}`, "Task #1 created successfully: 建任务", false)...)
	if got := h.todos(1); !reflect.DeepEqual(got, []string{"1 pending 建任务/创建中"}) {
		t.Fatalf("TaskCreate 未接管 livePlan：got=%v", got)
	}
	h.feed(c, l, `{"type":"system","subtype":"plan_updated","todos":[{"content":"又覆盖","status":"in_progress"}]}`)
	h.feed(c, l, toolCall("m3", "t2", "TaskUpdate", `{"taskId":"1","status":"completed"}`, "ok", false)...)
	if got := h.todos(1); !reflect.DeepEqual(got, []string{"1 completed 建任务/创建中"}) {
		t.Fatalf("TaskUpdate 未接管 livePlan：got=%v", got)
	}
}

func TestPlanUpdatedClearedOnConversationReset(t *testing.T) {
	h := newAgyHarness(t, nil)
	h.call(1, "conv.open", map[string]any{"conv": "a", "cwd": "/w", "harness": "agy"})
	h.call(1, "conv.send", map[string]any{"conv": "a", "text": "开始"})
	c, l := h.conv(1, "a"), h.link(0)
	h.feed(c, l,
		initLine("s-before-clear"),
		`{"type":"system","subtype":"plan_updated","todos":[{"key":"plan-0","content":"旧会话待办","active_form":"旧会话待办","status":"in_progress"}]}`,
	)
	if got := h.todos(1); len(got) != 1 {
		t.Fatalf("清理前应有 1 条 livePlan：got=%v", got)
	}

	h.feed(c, l, `{"type":"conversation_reset","new_conversation_id":"s-after-clear"}`)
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
		`{"type":"system","subtype":"plan_updated","todos":[{"key":"plan-0","content":"内存计划","active_form":"内存计划","status":"in_progress"}]}`,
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
	h.feed(c, l, `{"type":"system","subtype":"plan_updated","todos":[{"key":"plan-0","content":"旧实时计划","active_form":"旧实时计划","status":"pending"}]}`)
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
		`{"type":"system","subtype":"plan_updated","todos":[{"key":"plan-0","content":"临时计划","active_form":"临时计划","status":"in_progress"}]}`,
	)

	// 同一批事件内先写非空再清空 TodoWrite，livePlan 必须让位为空清单
	var lines []string
	lines = append(lines, toolCall("m1", "w1", "TodoWrite", `{"todos":[{"content":"任务1","status":"in_progress"}]}`, "ok", false)...)
	lines = append(lines, toolCall("m2", "w2", "TodoWrite", `{"todos":[]}`, "ok", false)...)
	h.feed(c, l, lines...)
	if got := h.todos(1); len(got) != 0 {
		t.Fatalf("同批非空后清空 TodoWrite 应使 livePlan 让位为空清单：got=%v", got)
	}

	// epochGen 变更后（如 rewind/reload）在防抖刷出前 applyEarlier 不得复活旧 livePlan
	h.feed(c, l, `{"type":"system","subtype":"plan_updated","todos":[{"key":"plan-0","content":"回退前计划","active_form":"回退前计划","status":"in_progress"}]}`)
	_, err := c.Call(func() (any, error) {
		c.earlierFile = "f1"
		c.earlier = 1
		c.earlierAnchor = "anc1"
		c.epochGen++ // 模拟 rewind 在防抖刷出前递增代次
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
