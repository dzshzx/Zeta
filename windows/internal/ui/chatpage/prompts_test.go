package chatpage

import (
	"encoding/json"
	"errors"
	"math"
	"slices"
	"strings"
	"testing"

	"github.com/dzshzx/Zeta/helper/prompt"
	"github.com/dzshzx/Zeta/hub/chat"
	"github.com/egoist/mygo/ui"
)

func TestPromptDetailSharesPanelScroll(t *testing.T) {
	text := strings.Repeat("目录/文件名/", 18) + strings.Repeat("\n逐行确认", 40)
	command, err := json.Marshal(text)
	if err != nil {
		t.Fatal(err)
	}
	for _, wrap := range []bool{true, false} {
		f := newChatFixture(t)
		f.newChat(t)
		f.app.setWrapLines(wrap)
		tt := f.tt
		tt.Resize(1280, 720)
		f.push(`"busy":true,"prompts":[{"kind":"permission","request_id":"p1","tool_name":"run_command","input":{"command":` + string(command) + `,"description":"检查目录"},"suggestion_lines":["仅对当前项目应用这个选择"]}]`)
		tt.Frame()
		block, ok := tt.Find(text)
		if !ok {
			t.Fatal("没有详情")
		}
		at := ui.Point{X: block.X + 80, Y: block.Y + 22}
		tt.Scroll(at, 80, 0)
		panned, _ := tt.Find(text)
		if (panned.X < block.X) == wrap {
			t.Errorf("折行 %v 时横滚结果错误 %v → %v", wrap, block, panned)
		}
		tt.Scroll(at, 0, 3000)
		tt.Frame()
		last, ok := tt.Find("拒绝的理由")
		button, found := tt.Find("允许")
		if !ok || !found || last.Y < 0 || last.Y+last.H > button.Y || button.Y+button.H > 720 {
			t.Fatalf("折行 %v 时在详情内滚到底仍看不到反馈框 %v，按钮 %v", wrap, last, button)
		}
	}
}

func TestAsyncQuestionCard(t *testing.T) {
	f := newChatFixture(t)
	f.newChat(t)
	f.push(`"busy":true,"prompts":[{"kind":"permission","request_id":"aq","tool_name":"AskUserQuestion","async_question":true,"no_clarify":true,"questions":[{"question":"选哪个？","answer_key":"key1","options":[{"label":"选甲"}]},{"question":"选哪个？","answer_key":"key2","options":[{"label":"选乙"}]}]}]`)
	f.see(t, "选甲", "发送", "下一题")
	f.click(t, "选甲")
	f.click(t, "下一题")
	f.click(t, "收起")
	f.see(t, "需要你回答", "发送")
	f.app.SaveDrafts()
	for i := 0; i < 50 && !f.tt.Focused("需要你回答"); i++ {
		f.tt.Key(0, ui.KeyTab)
		f.tt.Frame()
	}
	if !f.tt.Focused("需要你回答") {
		t.Fatal("折叠条无法用 Tab 聚焦")
	}
	f.tt.Key(0, ui.KeyEnter)
	f.tt.Frame()
	f.click(t, "选乙")
	f.click(t, "确定")
	if got := f.sent("conv.answer"); len(got) != 1 || !strings.Contains(got[0], `"answers":{"key1":"选甲","key2":"选乙"}`) {
		t.Fatalf("回答：%v", got)
	}
}

func TestAsyncQuestionLeavesComposerKeys(t *testing.T) {
	f := newChatFixture(t)
	f.newChat(t)
	f.tt.Type("草稿")
	f.push(`"busy":true,"prompts":[{"kind":"permission","request_id":"a","tool_name":"AskUserQuestion","async_question":true,"questions":[{"question":"选哪个？","answer_key":"k","options":[{"label":"选甲"}]}]}]`)
	f.tt.Key(0, ui.KeyEscape)
	f.tt.Type("仍在")
	if f.app.pane.draft != "草稿仍在" || !f.tt.Focused("消息") || len(f.sent("conv.answer")) != 0 {
		t.Fatal("异步问题抢走了草稿的焦点或 Esc")
	}
	f.click(t, "选甲")
	f.click(t, "确定")
	if replies := f.sent("conv.answer"); len(replies) != 1 || !strings.Contains(replies[0], `"k":"选甲"`) {
		t.Fatalf("回答 %v", replies)
	}
}

func TestAsyncDraftSurvivesApprovalAndCompletion(t *testing.T) {
	p := chatPane{draft: "主草稿"}
	q := prompt.Prompt{Kind: prompt.KindPermission, AsyncQuestion: true, RequestID: "a", Questions: []prompt.Question{{Question: "问题", AnswerKey: "id"}}}
	p.state.Prompts = []prompt.Prompt{q}
	p.syncAsyncForm()
	p.asyncForm.question.answers[0].other = "未发出"
	p.state.Prompts = []prompt.Prompt{{RequestID: "approval"}, q}
	p.syncAsyncForm()
	if !p.blockingPrompt() || p.draft != "主草稿" {
		t.Fatal("同步审批必须优先，草稿应留在卡片中")
	}
	p.state.Prompts = nil
	p.syncAsyncForm()
	p.syncAsyncForm()
	if p.draft != "主草稿\n\n> 问题\n\n未发出" {
		t.Fatal(p.draft)
	}
}

func TestToolPromptStateCachedDetailInvalidatesOnToolOrInputChange(t *testing.T) {
	ts := &toolPromptState{}
	got1 := ts.cachedDetail("custom_shell", json.RawMessage(`{"command":"ls"}`), "zh-Hans")
	if got1 != "$ ls" {
		t.Fatalf("first cachedDetail = %q, want $ ls", got1)
	}
	got2 := ts.cachedDetail("custom_shell", json.RawMessage(`{"command":"rm -rf build"}`), "zh-Hans")
	if got2 != "$ rm -rf build" {
		t.Fatalf("input 变更时命中脏缓存：%q", got2)
	}
	got3 := ts.cachedDetail("run_command", json.RawMessage(`{"command":"rm -rf build"}`), "zh-Hans")
	if got3 != "rm -rf build" {
		t.Fatalf("toolName 变更时命中脏缓存：%q", got3)
	}
	got4 := ts.cachedDetail("mcp__ide__dispatch", json.RawMessage(`{"command":"rm -rf build"}`), "zh-Hans")
	if !strings.Contains(got4, `"command": "rm -rf build"`) {
		t.Fatalf("MCP 工具应保留 JSON 详情：%q", got4)
	}
}

func TestAsyncQuestionPartialAndLateFailure(t *testing.T) {
	f := newChatFixture(t)
	f.newChat(t)
	p := f.app.pane
	q := prompt.Prompt{Kind: prompt.KindPermission, AsyncQuestion: true, RequestID: "q", Questions: []prompt.Question{{Question: "一", AnswerKey: "a"}, {Question: "二", AnswerKey: "b"}}}
	p.updateAsyncForm(q)
	p.asyncForm.question.answers[1].other = "待发"
	f.app.leaveDraft(p)
	p.asyncForm = promptForm{}
	f.app.enterDraft(p)
	q.Questions = q.Questions[1:]
	p.updateAsyncForm(q)
	if p.asyncForm.question.answers[0].other != "待发" || p.draft != "" {
		t.Fatal("换会话或部分回答后丢失输入")
	}
	p.asyncForm.sending = true
	sent := p.asyncForm
	p.updateAsyncForm(prompt.Prompt{})
	if p.draft != "" {
		t.Fatal("未确认发送结果就退回草稿")
	}
	f.app.failedAnswer(p.questionKey(), sent, errors.New("断线"))
	if p.draft != "> 二\n\n待发" {
		t.Fatal(p.draft)
	}
}

func TestPromptFormSyncSwitchesMutuallyExclusiveKinds(t *testing.T) {
	var f promptForm

	// 1. 工具确认卡（即使 RequestID 为空也应正确初始化 tool 子状态）。
	toolPr := prompt.Prompt{ToolName: "Bash", SuggestionLines: []string{"允许 Bash"}}
	f.sync(toolPr)
	if f.kind != promptKindTool || f.tool == nil || f.plan != nil || f.question != nil || f.elicit != nil {
		t.Fatalf("工具卡初始化状态不对：%+v", f)
	}
	f.tool.feedback = "  换只读命令  "
	f.tool.remember = true
	f.sending = true
	// 同请求再次 sync 不重置已填内容。
	f.sync(toolPr)
	if !f.sending || !f.tool.remember || f.tool.feedback != "  换只读命令  " {
		t.Fatalf("同请求 sync 误清空状态：%+v %+v", f, f.tool)
	}
	if r := f.tool.denyReply(); r.Kind != prompt.ReplyDeny || r.Feedback != "换只读命令" {
		t.Fatalf("tool denyReply = %+v", r)
	}
	if r := f.tool.allowReply(true); r.Kind != prompt.ReplyAllowAlways {
		t.Fatalf("tool allowReply(true) = %+v", r)
	}
	if r := f.tool.allowReply(false); r.Kind != prompt.ReplyAllow {
		t.Fatalf("tool allowReply(false) = %+v", r)
	}

	// 2. 切到计划审批卡：清空 tool 状态并重置 sending。
	planPr := prompt.Prompt{RequestID: "p1", IsPlan: true}
	f.sync(planPr)
	if f.kind != promptKindPlan || f.plan == nil || f.tool != nil || f.sending {
		t.Fatalf("切到计划卡状态不对：%+v", f)
	}
	if f.plan.mode != "acceptEdits" || f.plan.canRevise() {
		t.Fatalf("计划卡初始值不对：%+v", f.plan)
	}
	f.plan.mode = "default"
	f.plan.feedback = " 补单测 "
	if !f.plan.canRevise() {
		t.Fatal("写完修改意见后应允许继续完善")
	}
	if r := f.plan.approveReply(); r.Kind != prompt.ReplyApprovePlan || r.Mode != "default" {
		t.Fatalf("plan approveReply = %+v", r)
	}
	if r := f.plan.reviseReply(); r.Kind != prompt.ReplyDeny || r.Feedback != "补单测" {
		t.Fatalf("plan reviseReply = %+v", r)
	}

	// 3. 切到问答卡：清空 plan 状态并按题数建答案槽。
	qPr := prompt.Prompt{
		RequestID: "q1",
		Questions: []prompt.Question{
			{Question: "Q1", Options: []prompt.Option{{Label: "A"}, {Label: "B"}}},
			{Question: "Q2", MultiSelect: true, Options: []prompt.Option{{Label: "X"}, {Label: "Y"}}},
		},
	}
	f.sync(qPr)
	if f.kind != promptKindQuestion || f.question == nil || f.plan != nil || len(f.question.answers) != 2 {
		t.Fatalf("切到问答卡状态不对：%+v", f)
	}

	// 4. 切到 MCP 表单卡：清空 question 状态并深拷贝默认值。
	defaults := []string{"prod"}
	ePr := prompt.Prompt{
		RequestID: "e1",
		Kind:      prompt.KindElicitation,
		Fields: []prompt.Field{
			{Key: "env", Kind: prompt.FieldSingle, Required: true, Default: defaults},
			{Key: "port", Kind: "integer", Required: true},
		},
	}
	f.sync(ePr)
	if f.kind != promptKindElicit || f.elicit == nil || f.question != nil {
		t.Fatalf("切到表单卡状态不对：%+v", f)
	}
	defaults[0] = "mutated"
	if got := f.elicit.values["env"]; !slices.Equal(got, []string{"prod"}) {
		t.Fatalf("表单默认值未深拷贝：%v", got)
	}

	// 5. 切到跨对话入站扣留卡：清空 elicit 状态并初始化 peerHold。
	peerPr := prompt.NewPeerHold(prompt.PeerHoldParams{
		RequestID:  "peer:h1",
		From:       "Codex 助手",
		Harness:    "codex",
		Cause:      "permission-mismatch",
		Preview:    "请核对接口",
		CanDeliver: true,
		CanAlways:  true,
	})
	f.sync(*peerPr)
	if f.kind != promptKindPeerHold || f.peerHold == nil || f.elicit != nil {
		t.Fatalf("切到跨对话扣留卡状态不对：%+v", f)
	}
}

func TestQuestionPromptStateTransitions(t *testing.T) {
	qs := []prompt.Question{
		{Question: "选引擎", Options: []prompt.Option{{Label: "标准库"}, {Label: "第三方"}}, TakesNotes: true},
		{Question: "选测试", MultiSelect: true, Options: []prompt.Option{{Label: "单元"}, {Label: "集成"}}},
		{Question: "选阶段", Options: []prompt.Option{{Label: "现在"}, {Label: "稍后"}}},
	}
	s := newQuestionPromptState(len(qs))

	if s.isComplete(qs) || !s.showNext(qs) {
		t.Fatalf("初始应未完成且显示下一题：complete=%v showNext=%v", s.isComplete(qs), s.showNext(qs))
	}

	// 单选在选项与「其他」之间互斥。
	s.answers[0].selectOption(qs[0], "第三方")
	if got := s.answers[0].text(qs[0]); got != "第三方" {
		t.Fatalf("单选结果 = %q", got)
	}
	s.answers[0].toggleOther(qs[0])
	s.answers[0].other = " 自研 "
	if got := s.answers[0].text(qs[0]); got != "自研" || len(s.answers[0].chosen) != 0 {
		t.Fatalf("切到其他后状态不对：text=%q chosen=%v", got, s.answers[0].chosen)
	}
	s.answers[0].selectOption(qs[0], "标准库")
	s.answers[0].notes = " 轻量优先 "
	if s.answers[0].otherOn || s.answers[0].text(qs[0]) != "标准库" {
		t.Fatalf("切回单选项应关掉 otherOn：%+v", s.answers[0])
	}

	// 先答完第 2 题，从第 1 题 advance 应直接跳到第 3 题（未答）。
	s.answers[1].selectOption(qs[1], "单元")
	s.answers[1].selectOption(qs[1], "集成")
	s.answers[1].selectOption(qs[1], "集成") // 再次点击取消勾选
	s.answers[1].toggleOther(qs[1])
	s.answers[1].other = "冒烟"
	if got := s.answers[1].text(qs[1]); got != "单元, 冒烟" {
		t.Fatalf("多选加其他结果 = %q", got)
	}

	s.advance(qs)
	if s.active != 2 {
		t.Fatalf("advance 应跳过已答的第 2 题到索引 2，实际 %d", s.active)
	}
	if s.showNext(qs) {
		t.Fatal("在最后一题不应显示下一题")
	}

	s.answers[2].selectOption(qs[2], "现在")
	if !s.isComplete(qs) || s.showNext(qs) {
		t.Fatalf("全答完后应 complete=true 且 showNext=false")
	}

	answers, notes := s.replies(qs)
	if answers["选引擎"] != "标准库" || answers["选测试"] != "单元, 冒烟" || answers["选阶段"] != "现在" || notes["选引擎"] != "轻量优先" {
		t.Fatalf("replies 不符：answers=%v notes=%v", answers, notes)
	}
}

func TestElicitPromptStateTransitions(t *testing.T) {
	fields := []prompt.Field{
		{Key: "port", Kind: "integer", Required: true},
		{Key: "tls", Kind: prompt.FieldToggle, Required: true, Default: []string{"false"}},
		{Key: "tags", Kind: prompt.FieldMulti, Required: true, Choices: []prompt.Choice{{Value: "a", Label: "A"}, {Value: "b", Label: "B"}}},
	}
	es := newElicitPromptState(fields)

	if es.requiredFilled(fields) {
		t.Fatal("port 与 tags 为空时不应视为已填满必填项")
	}

	// 文本输入与多选切换。
	*es.textPtr("port") = "8080"
	if es.requiredFilled(fields) {
		t.Fatal("tags 为空时仍不应视为填满")
	}
	es.toggleChoice(fields[2], "a")
	es.toggleChoice(fields[2], "b")
	es.toggleChoice(fields[2], "a")
	if !es.requiredFilled(fields) {
		t.Fatal("所有必填项填好后应返回 true")
	}

	// 写入表单校验错误后，改对应字段应清除该字段报错。
	if !es.applyError(chat.FormError{"port": "端口超范围", "tags": "无效标签"}) {
		t.Fatal("FormError 应被吸收")
	}
	if es.applyError(errors.New("普通错误")) {
		t.Fatal("普通错误不应被当作 FormError 吸收")
	}
	es.clearError("port")
	if es.errors["port"] != "" || es.errors["tags"] == "" {
		t.Fatalf("clearError 只应清除对应字段：%v", es.errors)
	}
	es.toggleChoice(fields[2], "a")
	if es.errors["tags"] != "" {
		t.Fatalf("修改多选项应清除 tags 报错：%v", es.errors)
	}

	// 拒绝提交时不携带值；确认提交时合并 texts 与 values 的深拷贝。
	if got := es.submitValues(false); got != nil {
		t.Fatalf("submitValues(false) = %v，期望 nil", got)
	}
	vals := es.submitValues(true)
	if !slices.Equal(vals["port"], []string{"8080"}) || !slices.Equal(vals["tls"], []string{"false"}) || !slices.Equal(vals["tags"], []string{"b", "a"}) {
		t.Fatalf("submitValues(true) = %v", vals)
	}
}

// 问答卡几何回归：步骤栏选中/未选中胶囊等高，多选「可多选」徽章按内容收紧而不被拉成全宽灰条。
func TestQuestionCardLayout(t *testing.T) {
	f := newChatFixture(t)
	f.newChat(t)
	f.push(`"prompts":[{"kind":"permission","request_id":"q1","tool_name":"AskUserQuestion","input":{},"asks_input":true,` +
		`"questions":[{"question":"用哪个库？","header":"库","options":[{"label":"标准库"},{"label":"第三方"}]},` +
		`{"question":"要测试吗？","header":"测试","options":[{"label":"单元"},{"label":"端到端"}],"multi_select":true}]}]`)

	step1, ok := f.tt.AccessByRole(ui.RoleButton, "库")
	if !ok {
		t.Fatalf("缺少第 1 题步骤胶囊：%q", f.tt.Texts())
	}
	step2, ok := f.tt.AccessByRole(ui.RoleButton, "测试")
	if !ok {
		t.Fatalf("缺少第 2 题步骤胶囊：%q", f.tt.Texts())
	}
	if math.Abs(float64(step1.Bounds.H-step2.Bounds.H)) > 0.5 {
		t.Errorf("步骤栏选中胶囊高 %.1f 与未选中胶囊高 %.1f 不等高", step1.Bounds.H, step2.Bounds.H)
	}

	f.click(t, "测试")
	hint, ok := f.tt.Find("可多选")
	if !ok {
		t.Fatalf("缺少可多选徽章：%q", f.tt.Texts())
	}
	img := f.tt.Image()
	y := int(hint.Y + hint.H/2)
	badgeBg := img.RGBAAt(int(hint.X)-3, y)
	farBg := img.RGBAAt(int(hint.X+hint.W)+120, y)
	if badgeBg == farBg {
		t.Errorf("可多选徽章被拉伸到右侧（徽章底色 %v 与右侧 120px 处 %v 相同，hint=%v）", badgeBg, farBg, hint)
	}
}

func TestPlanCardRendersMathViaDocument(t *testing.T) {
	f := newChatFixture(t)
	f.newChat(t)
	const blockTex = `\sum_{i=1}^{n} i = \frac{n(n+1)}{2}`
	plan := "# 变更方案\n\n复杂度满足 $O(n \\log n)$，求和为：\n\n$$\n" + blockTex + "\n$$\n"
	planJSON, err := json.Marshal(plan)
	if err != nil {
		t.Fatal(err)
	}
	f.push(`"prompts":[{"kind":"permission","request_id":"p-math","tool_name":"ExitPlanMode","input":{"plan":` + string(planJSON) + `},"is_plan":true}]`)

	all := strings.Join(f.tt.Texts(), "\n")
	if !strings.Contains(all, "复杂度满足 \uFFFC，求和为：") {
		t.Fatalf("计划卡片行内公式未走 RaTeX 渲染：%q", all)
	}
	if strings.Contains(all, `O(n \log n)`) {
		t.Fatalf("计划卡片行内公式不应露出原始 TeX：%q", all)
	}
	img, ok := f.tt.AccessByRole(ui.RoleImage, blockTex)
	if !ok || img.Bounds.W <= 0 || img.Bounds.H <= 0 {
		t.Fatalf("计划卡片块公式未渲染为图像节点：ok=%v bounds=%+v texts=%q", ok, img.Bounds, all)
	}
}

func TestDelegatedPromptsEffectiveSingleTrackAndScope(t *testing.T) {
	// 1. 仅 DelegatedPrompts 非空时，blockingPrompt() 为 false（不锁主输入栏），syncAsyncForm() 仍能捕获异步提问并保留草稿。
	p := chatPane{draft: "主草稿"}
	dpAsync := prompt.Prompt{
		Kind:                prompt.KindPermission,
		AsyncQuestion:       true,
		RequestID:           "del-aq",
		DelegatedTaskID:     "task-aq",
		DelegatedTitle:      "委派异步提问",
		DelegatedAccessMode: "read-only",
		Questions:           []prompt.Question{{Question: "选哪项？", AnswerKey: "dk"}},
	}
	p.state.DelegatedPrompts = []prompt.Prompt{dpAsync}
	if p.blockingPrompt() {
		t.Fatal("仅委派异步提问时 blockingPrompt() 应为 false")
	}
	p.syncAsyncForm()
	if p.asyncForm.id != "del-aq" || p.asyncForm.question == nil {
		t.Fatalf("syncAsyncForm() 未捕获 DelegatedPrompts 中的异步提问：%+v", p.asyncForm)
	}
	p.asyncForm.question.answers[0].other = "委派草稿"
	p.state.DelegatedPrompts = nil
	p.syncAsyncForm()
	if p.draft != "主草稿\n\n> 选哪项？\n\n委派草稿" {
		t.Fatalf("委派异步提问撤回后未归还草稿：%q", p.draft)
	}

	// 2. 仅 DelegatedPrompts 为阻塞工具审批时，blockingPrompt() 仍为 false，streamStatus 不重复渲染「等待你确认」，
	// toolCard 即使 AgentID 为空也展示 DelegatedTitle 来源、「可写委派」以及目标 worktree 分支/路径。
	f := newChatFixture(t)
	f.newChat(t)
	f.push(`"busy":true,"prompts":[],"delegated_prompts":[{` +
		`"kind":"permission","request_id":"del-w1","tool_name":"run_command",` +
		`"title":"运行单元测试","input":{"command":"go test ./..."},` +
		`"delegated_task_id":"t-w1","delegated_title":"Codex 可写修复",` +
		`"delegated_access_mode":"write","delegated_worktree_branch":"task/del-fix","delegated_worktree_path":"/tmp/wt/del-fix"` +
		`}]`)
	if f.app.pane.blockingPrompt() {
		t.Fatal("仅委派审批时 blockingPrompt() 不应锁死主输入栏")
	}
	f.see(t, "来自子代理：Codex 可写修复", "可写委派", "task/del-fix · /tmp/wt/del-fix")
	f.notSee(t, "等待你确认")

	// 3. 只读委派 elicitCard 展示「只读委派」、DelegatedTitle 与目标路径。
	f.push(`"delegated_prompts":[{` +
		`"kind":"elicitation","request_id":"del-e1","server":"git-mcp","message":"确认检查范围",` +
		`"delegated_task_id":"t-e1","delegated_title":"只读审查代理",` +
		`"delegated_access_mode":"read-only","delegated_worktree_branch":"main","delegated_worktree_path":"/repo/main",` +
		`"fields":[{"key":"confirm","title":"继续","kind":"toggle"}]` +
		`}]`)
	f.see(t, "来自子代理：只读审查代理", "只读委派", "main · /repo/main", "确认检查范围")

	// 4. 可写委派 questionCard 展示「可写委派」、DelegatedTitle 与分支。
	f.push(`"delegated_prompts":[{` +
		`"kind":"permission","request_id":"del-q1","tool_name":"AskUserQuestion","asks_input":true,` +
		`"delegated_task_id":"t-q1","delegated_title":"修复策略确认",` +
		`"delegated_access_mode":"write","delegated_worktree_branch":"task/del-q",` +
		`"questions":[{"question":"使用哪种修复方案？","answer_key":"plan","options":[{"label":"最小改动"}]}]` +
		`}]`)
	f.see(t, "来自子代理：修复策略确认", "可写委派", "task/del-q", "使用哪种修复方案？")

	// 5. 计划审批 card 同样展示委派来源与模式。
	f.push(`"delegated_prompts":[{` +
		`"kind":"permission","request_id":"del-p1","tool_name":"ExitPlanMode","is_plan":true,` +
		`"input":{"plan":"执行计划正文"},` +
		`"delegated_task_id":"t-p1","delegated_title":"委派计划代理",` +
		`"delegated_access_mode":"write","delegated_worktree_branch":"task/del-p","delegated_worktree_path":"/tmp/wt/del-p"` +
		`}]`)
	f.see(t, "来自子代理：委派计划代理", "可写委派", "task/del-p · /tmp/wt/del-p", "执行计划正文")
}
