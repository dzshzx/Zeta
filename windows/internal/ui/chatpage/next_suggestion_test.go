package chatpage

import (
	"errors"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/dzshzx/Zeta/windows/internal/locales"
	"github.com/dzshzx/Zeta/windows/internal/ui/uitest/tester"
	"github.com/egoist/mygo/ui"
)

func draftDescription(t *testing.T, f *chatFixture) string {
	t.Helper()
	f.tt.Frame()
	field, ok := f.tt.AccessByRole(ui.RoleTextField, locales.ComposerMessage())
	if !ok {
		t.Fatalf("找不到消息输入框：%q", f.tt.Texts())
	}
	return field.Description
}

func TestNextSuggestionDisplayTabAcceptAndNoRightArrow(t *testing.T) {
	f := newChatFixture(t)
	f.newChat(t)
	f.push(`"harness":"codex","next_suggestion":"补齐单测并复跑竞态检查"`)

	const want = "补齐单测并复跑竞态检查"
	f.see(t, locales.ComposerNextSuggestionHint(want))
	if got := draftDescription(t, f); got != locales.ComposerNextSuggestionDescription(want) {
		t.Fatalf("读屏描述 = %q，期望 %q", got, locales.ComposerNextSuggestionDescription(want))
	}

	// Right 方向键与 Shift+Tab 不应采纳建议。
	f.tt.Key(0, ui.KeyRight)
	f.tt.Frame()
	if f.app.pane.draft != "" {
		t.Fatalf("Right 键误采纳了建议：%q", f.app.pane.draft)
	}
	f.tt.Key(ui.Shift, ui.KeyTab)
	f.tt.Frame()
	if f.app.pane.draft != "" {
		t.Fatalf("Shift+Tab 误采纳了建议：%q", f.app.pane.draft)
	}

	// 重新聚焦后按 Tab 采纳建议，光标置尾且允许继续追加编辑。
	f.click(t, locales.ComposerMessage())
	f.tt.Key(0, ui.KeyTab)
	f.tt.Frame()
	if f.app.pane.draft != want {
		t.Fatalf("Tab 采纳后草稿 = %q，期望 %q", f.app.pane.draft, want)
	}
	wantLen := utf8.RuneCountInString(want)
	if start, end := f.app.pane.input.doc.Selection(); start != wantLen || end != wantLen {
		t.Fatalf("Tab 采纳后光标 = (%d,%d)，期望 (%d,%d)", start, end, wantLen, wantLen)
	}
	if got := draftDescription(t, f); got != "" {
		t.Fatalf("填字后读屏描述应为空，实际 %q", got)
	}
	f.notSee(t, locales.ComposerNextSuggestionHint(want))

	f.tt.Type("，顺便检查门禁")
	if f.app.pane.draft != want+"，顺便检查门禁" {
		t.Fatalf("光标未在末尾导致续写错位：%q", f.app.pane.draft)
	}

	// 发送后本地立即抑制旧建议闪烁，核心清空并下发新建议后恢复展示。
	f.tt.Key(0, ui.KeyEnter)
	f.tt.Frame()
	if f.app.pane.draft != "" {
		t.Fatalf("发送后草稿未清空：%q", f.app.pane.draft)
	}
	f.notSee(t, locales.ComposerNextSuggestionHint(want))
	f.push(`"next_suggestion":""`)
	f.push(`"next_suggestion":"继续收尾文档"`)
	f.see(t, locales.ComposerNextSuggestionHint("继续收尾文档"))
}

func TestNextSuggestionEscDismissPriorityAndReset(t *testing.T) {
	f := newChatFixture(t)
	f.newChat(t)
	f.push(`"harness":"codex","next_suggestion":"先看日志"`)
	f.see(t, locales.ComposerNextSuggestionHint("先看日志"))

	// Esc 局部隐藏建议，不发协议，回退默认占位，且后续 Tab 恢复焦点遍历。
	f.link().Took()
	f.tt.Key(0, ui.KeyEscape)
	f.tt.Frame()
	if calls := f.link().Took(); len(calls) != 0 {
		t.Fatalf("Esc 隐藏建议不应发送协议请求：%v", calls)
	}
	f.notSee(t, locales.ComposerNextSuggestionHint("先看日志"))
	if got := draftDescription(t, f); got != locales.ComposerDescribe("Codex") {
		t.Fatalf("隐藏后读屏描述 = %q，期望默认占位 %q", got, locales.ComposerDescribe("Codex"))
	}
	if !f.tt.Focused(locales.ComposerMessage()) {
		t.Fatal("Esc 隐藏建议后输入框不应失焦")
	}
	f.tt.Key(0, ui.KeyTab)
	f.tt.Frame()
	if f.app.pane.draft != "" || f.tt.Focused(locales.ComposerMessage()) {
		t.Fatalf("隐藏建议后 Tab 应恢复焦点遍历，draft=%q focused=%v", f.app.pane.draft, f.tt.Focused(locales.ComposerMessage()))
	}

	// 新建议到达后自动重置隐藏态。
	f.click(t, locales.ComposerMessage())
	f.push(`"next_suggestion":"检查配置"`)
	f.see(t, locales.ComposerNextSuggestionHint("检查配置"))

	// 隐藏后再经核心清空为 "" 并再次下发相同文案时，也应自然重置恢复展示。
	f.tt.Key(0, ui.KeyEscape)
	f.tt.Frame()
	f.notSee(t, locales.ComposerNextSuggestionHint("检查配置"))
	f.push(`"next_suggestion":""`)
	f.push(`"next_suggestion":"检查配置"`)
	f.see(t, locales.ComposerNextSuggestionHint("检查配置"))

	// 查找栏打开时：若焦点在输入框且有可见建议，首次 Esc 隐藏建议，二次 Esc 放行关闭查找栏。
	f.tt.Key(ui.Cmd, ui.KeyF)
	f.tt.Frame()
	f.see(t, locales.FindScope())
	f.click(t, locales.ComposerMessage())
	f.tt.Key(0, ui.KeyEscape)
	f.tt.Frame()
	f.notSee(t, locales.ComposerNextSuggestionHint("检查配置"))
	f.see(t, locales.FindScope())
	f.tt.Key(0, ui.KeyEscape)
	f.tt.Frame()
	f.notSee(t, locales.FindScope())
}

func TestNextSuggestionExpandedPriorityAndHidden(t *testing.T) {
	f := newChatFixture(t)
	f.newChat(t)
	f.push(`"harness":"codex","next_suggestion":"运行完整测试"`)

	// 先制造多行草稿以展开编辑区，再清空草稿保持展开态。
	f.tt.Type("第一行\n第二行")
	f.click(t, locales.ComposerExpand())
	f.tt.Key(ui.Cmd, ui.KeyA)
	f.tt.Key(0, ui.KeyBackspace)
	f.tt.Frame()
	if !f.app.pane.editorExpanded || f.app.pane.draft != "" {
		t.Fatalf("期望展开且为空，expanded=%v draft=%q", f.app.pane.editorExpanded, f.app.pane.draft)
	}

	// 展开态下不显示建议，回退默认占位，Tab 不采纳。
	f.notSee(t, locales.ComposerNextSuggestionHint("运行完整测试"))
	if got := draftDescription(t, f); got != locales.ComposerDescribe("Codex") {
		t.Fatalf("展开态读屏描述 = %q，期望默认占位", got)
	}
	f.tt.Key(0, ui.KeyTab)
	f.tt.Frame()
	if f.app.pane.draft != "" {
		t.Fatalf("展开态按 Tab 误采纳建议：%q", f.app.pane.draft)
	}

	// 展开态按 Esc 优先折叠编辑区，而不误隐藏建议。
	f.click(t, locales.ComposerMessage())
	f.tt.Key(0, ui.KeyEscape)
	f.tt.Frame()
	if f.app.pane.editorExpanded {
		t.Fatal("展开态按 Esc 未折叠编辑区")
	}
	f.see(t, locales.ComposerNextSuggestionHint("运行完整测试"))
}

func TestNextSuggestionHiddenDuringIMEComposition(t *testing.T) {
	f := newChatFixture(t)
	f.newChat(t)
	f.push(`"harness":"codex","next_suggestion":"提交当前修改"`)
	f.see(t, locales.ComposerNextSuggestionHint("提交当前修改"))

	// IME 组词期隐藏占位，且 Tab 与 Esc 都不应采纳或隐藏建议。
	f.tt.Compose("ti", 2)
	f.tt.Frame()
	f.notSee(t, locales.ComposerNextSuggestionHint("提交当前修改"))
	if got := draftDescription(t, f); got != "" {
		t.Fatalf("组词期读屏描述应为空，实际 %q", got)
	}
	f.tt.Key(0, ui.KeyTab)
	f.tt.Key(0, ui.KeyEscape)
	f.tt.Frame()
	if f.app.pane.draft != "" || f.app.pane.dismissedSuggestion != "" {
		t.Fatalf("组词期误拦按键：draft=%q dismissed=%q", f.app.pane.draft, f.app.pane.dismissedSuggestion)
	}

	// 退出组词后建议恢复展示并可被 Tab 采纳。
	f.tt.Compose("", 0)
	f.tt.Frame()
	f.see(t, locales.ComposerNextSuggestionHint("提交当前修改"))
	f.tt.Key(0, ui.KeyTab)
	f.tt.Frame()
	if f.app.pane.draft != "提交当前修改" {
		t.Fatalf("退出组词后 Tab 未采纳建议：%q", f.app.pane.draft)
	}
}

func TestNextSuggestionSuppressedByBusyAttachmentsOfflineAndPrompts(t *testing.T) {
	f := newChatFixture(t)
	f.newChat(t)
	const suggestion = "整理改动摘要"
	f.push(`"harness":"codex","next_suggestion":"` + suggestion + `"`)
	f.see(t, locales.ComposerNextSuggestionHint(suggestion))

	// 1. 忙碌态回退忙碌占位，不拦 Tab。
	f.push(`"busy":true`)
	f.notSee(t, locales.ComposerNextSuggestionHint(suggestion))
	if got := draftDescription(t, f); got != locales.ComposerHintBusy("Codex") {
		t.Fatalf("忙碌态读屏描述 = %q，期望 %q", got, locales.ComposerHintBusy("Codex"))
	}
	f.tt.Key(0, ui.KeyTab)
	f.tt.Frame()
	if f.app.pane.draft != "" {
		t.Fatalf("忙碌态 Tab 误采纳：%q", f.app.pane.draft)
	}
	f.push(`"busy":false`)
	f.click(t, locales.ComposerMessage())
	f.see(t, locales.ComposerNextSuggestionHint(suggestion))

	// 2. 待发附件态回退默认占位，不拦 Tab。
	f.pickReturns(localFiles(t)["需求说明.pdf"])
	f.tt.Key(ui.Cmd, ui.KeyU)
	f.tt.Frame()
	f.notSee(t, locales.ComposerNextSuggestionHint(suggestion))
	if got := draftDescription(t, f); got != locales.ComposerDescribe("Codex") {
		t.Fatalf("附件态读屏描述 = %q，期望默认占位", got)
	}
	f.tt.Key(0, ui.KeyTab)
	f.tt.Frame()
	if f.app.pane.draft != "" {
		t.Fatalf("附件态 Tab 误采纳：%q", f.app.pane.draft)
	}
	f.app.pane.att.Clear()
	tester.Refresh(f.tt)
	f.click(t, locales.ComposerMessage())
	f.see(t, locales.ComposerNextSuggestionHint(suggestion))

	// 3. 异步提问折叠条（EffectivePrompts）存在时回退默认占位，且 Tab 可聚焦折叠条。
	f.push(`"prompts":[{"kind":"permission","request_id":"aq1","tool_name":"AskUserQuestion","async_question":true,"no_clarify":true,"questions":[{"question":"继续哪一项？","answer_key":"k1","options":[{"label":"甲"}]}]}]`)
	f.click(t, "收起")
	f.click(t, locales.ComposerMessage())
	f.notSee(t, locales.ComposerNextSuggestionHint(suggestion))
	if got := draftDescription(t, f); got != locales.ComposerDescribe("Codex") {
		t.Fatalf("提问折叠条态读屏描述 = %q，期望默认占位", got)
	}
	for i := 0; i < 50 && !f.tt.Focused("需要你回答"); i++ {
		f.tt.Key(0, ui.KeyTab)
		f.tt.Frame()
	}
	if !f.tt.Focused("需要你回答") || f.app.pane.draft != "" {
		t.Fatalf("提问折叠条态 Tab 应遍历到折叠条且不填建议，focused=%v draft=%q", f.tt.Focused("需要你回答"), f.app.pane.draft)
	}
	f.push(`"prompts":[]`)
	f.click(t, locales.ComposerMessage())
	f.see(t, locales.ComposerNextSuggestionHint(suggestion))

	// 4. 委派子会话待审批（delegated_prompts）存在时也回退默认占位。
	f.push(`"delegated_prompts":[{"kind":"permission","request_id":"dp1","tool_name":"AskUserQuestion","async_question":true,"no_clarify":true,"questions":[{"question":"委派确认？","answer_key":"dk1","options":[{"label":"同意"}]}]}]`)
	f.click(t, "收起")
	f.notSee(t, locales.ComposerNextSuggestionHint(suggestion))
	f.push(`"delegated_prompts":[]`)
	f.click(t, locales.ComposerMessage())
	f.see(t, locales.ComposerNextSuggestionHint(suggestion))

	// 5. 离线/断线与目录不可用态回退默认占位，不拦 Tab。
	f.link().Drop("网络断开")
	f.tt.Frame()
	f.notSee(t, locales.ComposerNextSuggestionHint(suggestion))
	if got := draftDescription(t, f); got != locales.ComposerDescribe("Codex") {
		t.Fatalf("断线离线态读屏描述 = %q，期望默认占位", got)
	}
	f.tt.Key(0, ui.KeyTab)
	f.tt.Frame()
	if f.app.pane.draft != "" || strings.Contains(strings.Join(f.tt.Texts(), "\n"), locales.ComposerNextSuggestionHint(suggestion)) {
		t.Fatalf("断线离线态不应采纳或展示建议：draft=%q", f.app.pane.draft)
	}
	f.link().Connect()
	f.push(`"harness":"codex","next_suggestion":"` + suggestion + `"`)
	f.click(t, locales.ComposerMessage())
	f.see(t, locales.ComposerNextSuggestionHint(suggestion))

	// 目录不可用时（CwdProblem != nil）也不展示建议。
	origSrc := f.app.pane.src
	srcCopy := *origSrc
	srcCopy.CwdProblem = errors.New("目录不存在")
	f.app.pane.src = &srcCopy
	if got := f.app.visibleSuggestion(f.app.pane); got != "" {
		t.Fatalf("目录不可用态不应返回建议：%q", got)
	}
	f.app.pane.src = origSrc

	// 设备关闭连接（hub.Off）时也不展示建议。
	if err := f.hub.SetConnected(f.id, false); err != nil {
		t.Fatal(err)
	}
	tester.Refresh(f.tt)
	f.notSee(t, locales.ComposerNextSuggestionHint(suggestion))
	if got := f.app.visibleSuggestion(f.app.pane); got != "" {
		t.Fatalf("设备离线态不应返回建议：%q", got)
	}
}
