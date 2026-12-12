package chatpage

import (
	"strings"
	"testing"

	"github.com/dzshzx/Zeta/hub"
	"github.com/dzshzx/Zeta/hub/chat/items"
	hubpicker "github.com/dzshzx/Zeta/hub/dirpicker"
	"github.com/dzshzx/Zeta/windows/internal/ui/dirpicker"
)

func TestPaneDialogMutualExclusionAndCleanup(t *testing.T) {
	f := newChatFixture(t)
	f.newChat(t)
	p := f.app.pane

	if got := p.dialog.active(); got != paneDialogNone {
		t.Fatalf("初始 active = %v，期望 paneDialogNone", got)
	}

	// 打开结束对话确认会收起用量弹出框，且不会暴露其他对话框状态。
	p.usage = true
	p.prepareModal()
	p.dialog.openEndChat(&hub.ActionConfirm{Title: "结束这个对话？", Summary: "确认结束", Button: "结束"})
	if p.usage {
		t.Fatal("打开模态对话框后未收起用量弹出框")
	}
	if got := p.dialog.active(); got != paneDialogEndChat {
		t.Fatalf("打开结束对话确认后 active = %v，期望 paneDialogEndChat", got)
	}
	if p.dialog.confirmState() != nil || p.dialog.launchState() != nil || p.dialog.mcpState() != nil {
		t.Fatal("处于结束对话确认态时不应暴露其他模态状态")
	}

	// 切到消息确认框：自动覆盖上一个模态。
	cf := &confirm{kind: confirmDrop, user: items.Item{ID: "u1"}, open: true}
	p.dialog.openConfirm(cf)
	if got := p.dialog.active(); got != paneDialogConfirm || p.dialog.confirmState() != cf {
		t.Fatalf("切到消息确认框失败：active=%v confirm=%v", got, p.dialog.confirmState())
	}

	// 切到启动项对话框：清掉 confirm。
	launch := p.dialog.openLaunch(launchState{agent: "reviewer", sandbox: true})
	if got := p.dialog.active(); got != paneDialogLaunch || p.dialog.launchState() != launch || !launch.open {
		t.Fatalf("切到启动项失败：active=%v launch=%v", got, p.dialog.launchState())
	}
	if p.dialog.confirmState() != nil {
		t.Fatal("切到启动项后未清空消息确认框状态")
	}

	mcp1 := p.dialog.openMCP()
	if got := p.dialog.active(); got != paneDialogMCP || p.dialog.mcpState() != mcp1 {
		t.Fatalf("第一次打开 MCP 面板：active=%v mcp=%+v", got, mcp1)
	}
	if p.dialog.launchState() != nil {
		t.Fatal("切到 MCP 面板后未清空启动项状态")
	}

	p.dialog.openCwd(dirpicker.Options{
		Hub:     f.hub,
		HostID:  f.id,
		Mode:    hubpicker.ModeNewChat,
		Current: "/home/box",
		Async:   func(work func() func()) { work()() },
	})
	if got := p.dialog.active(); got != paneDialogCwd || !p.dialog.cwd.IsOpen() {
		t.Fatalf("切到目录选择器失败：active=%v cwdOpen=%v", got, p.dialog.cwd.IsOpen())
	}
	if p.dialog.mcpState() != nil {
		t.Fatal("切走后 MCP 面板仍在活动")
	}

	mcp2 := p.dialog.openMCP()
	if p.dialog.cwd.IsOpen() {
		t.Fatal("从目录选择器切到 MCP 面板后未关闭目录选择器")
	}
	if mcp2 == mcp1 || p.dialog.mcpState() != mcp2 {
		t.Fatal("重新打开后应当只有新面板处于活动状态")
	}

	p.dialog.close()
	if got := p.dialog.active(); got != paneDialogNone || p.dialog.mcpState() != nil {
		t.Fatalf("关闭后状态不对：active=%v mcp=%v", got, p.dialog.mcpState())
	}
}

func TestPaneDialogSyncClosesCwdOnConversationSwitch(t *testing.T) {
	f := newChatFixture(t)
	f.newChat(t)
	first := f.app.pane
	f.app.openCwdPicker(first, "/home/box")
	if first.dialog.active() != paneDialogCwd || !first.dialog.cwd.IsOpen() {
		t.Fatalf("打开目录选择器失败：active=%v open=%v", first.dialog.active(), first.dialog.cwd.IsOpen())
	}

	f.click(t, "修登录页")
	if first.dialog.active() != paneDialogNone || first.dialog.cwd.IsOpen() {
		t.Fatalf("切换对话后旧窗格目录选择器未关闭：active=%v open=%v", first.dialog.active(), first.dialog.cwd.IsOpen())
	}
}

func TestChatEndAndExitCommandBehavior(t *testing.T) {
	f := newChatFixture(t)
	f.click(t, "修登录页")
	f.devices.TakeCalls("conv.")
	p := f.app.pane

	// 1. 进程空闲：聊天页请求结束与输入 /exit 均直接发 conv.end，不弹确认框
	f.devices.Chat(f.id).Push(`{"type":"conv.state","conv":"w1","session":"s1","process":true,"busy":false}`)
	f.tt.Frame()
	cleared := false
	if !f.app.sendWith("/exit", func() { cleared = true }) || !cleared {
		t.Fatal("空闲时 /exit 应直接处理并清空输入")
	}
	if p.dialog.active() == paneDialogEndChat {
		t.Fatal("空闲时 /exit 不应弹出确认框")
	}
	f.tt.Frame()
	if got := f.devices.TakeCallStrings("conv."); len(got) != 1 || !strings.Contains(got[0], "conv.end") {
		t.Fatalf("空闲时 /exit 应直接发 conv.end，实际 %q", got)
	}

	// 2. 进行中（回答中 / 协同成员工作中）：输入 /quit 弹出确认框，不直接发 conv.end
	f.devices.Chat(f.id).Push(`{"type":"conv.state","conv":"w1","session":"s1","process":true,"busy":true}`)
	f.tt.Frame()
	cleared = false
	if !f.app.sendWith(" /quit ", func() { cleared = true }) || !cleared {
		t.Fatal("回答中 /quit 应拦截并清空输入")
	}
	if p.dialog.active() != paneDialogEndChat || p.dialog.endConfirm == nil {
		t.Fatalf("回答中 /quit 应弹出确认框，实际 active=%v confirm=%+v", p.dialog.active(), p.dialog.endConfirm)
	}
	if got := f.devices.TakeCallStrings("conv."); len(got) != 0 {
		t.Fatalf("确认前不应发 conv.end：%q", got)
	}
	p.dialog.close()

	// 3. 外部占用：请求结束弹出外部占用说明确认框，确认后经 sessions.end_elsewhere 停掉外部进程
	f.devices.Chat(f.id).Push(`{"type":"conv.state","conv":"w1","session":"s1","process":false,"busy":false,"blocked":true}`)
	f.tt.Frame()
	f.app.endChat(p, false)
	if p.dialog.active() != paneDialogEndChat || p.dialog.endConfirm == nil {
		t.Fatalf("外部占用应弹出确认框，实际 active=%v confirm=%+v", p.dialog.active(), p.dialog.endConfirm)
	}
	if !strings.Contains(p.dialog.endConfirm.Summary, "别处运行") {
		t.Fatalf("外部占用确认文案不对：%+v", p.dialog.endConfirm)
	}
	f.app.endChat(p, true)
	f.tt.Frame()
	if got := f.devices.TakeCallStrings("sessions."); len(got) != 1 || !strings.Contains(got[0], `sessions.end_elsewhere {"session":"s1"}`) {
		t.Fatalf("外部占用应发 sessions.end_elsewhere，实际 %q", got)
	}
}
