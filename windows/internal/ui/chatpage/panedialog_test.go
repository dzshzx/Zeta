package chatpage

import (
	"testing"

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
	p.dialog.openEndChat()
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

	// 切到 MCP 面板：seq 单调递增；关上再开会得到新 seq，旧 seq 的回调被拦住。
	mcp1 := p.dialog.openMCP()
	if got := p.dialog.active(); got != paneDialogMCP || p.dialog.mcpState() != mcp1 || mcp1.seq != 1 {
		t.Fatalf("第一次打开 MCP 面板：active=%v mcp=%+v", got, mcp1)
	}
	if p.dialog.launchState() != nil {
		t.Fatal("切到 MCP 面板后未清空启动项状态")
	}
	if p.dialog.mcpFor(1) != mcp1 {
		t.Fatal("当前 seq 的 mcpFor 应返回活动面板")
	}

	// 切到目录选择器：关闭 MCP 面板，并打开 dirpicker.Dialog。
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
	if p.dialog.mcpFor(1) != nil {
		t.Fatal("切走后旧 MCP seq 回调不应再命中")
	}

	// 再打开 MCP 面板：先关闭 dirpicker.Dialog，并继续递增 mcpSeq。
	mcp2 := p.dialog.openMCP()
	if p.dialog.cwd.IsOpen() {
		t.Fatal("从目录选择器切到 MCP 面板后未关闭目录选择器")
	}
	if mcp2.seq != 2 || p.dialog.mcpFor(1) != nil || p.dialog.mcpFor(2) != mcp2 {
		t.Fatalf("再次打开 MCP 面板 seq 保护失效：mcp2=%+v for1=%v for2=%v", mcp2, p.dialog.mcpFor(1), p.dialog.mcpFor(2))
	}

	// 关闭后回到 None，同时保留 mcpSeq 计数。
	p.dialog.close()
	if got := p.dialog.active(); got != paneDialogNone || p.dialog.mcpState() != nil || p.dialog.mcpSeq != 2 {
		t.Fatalf("关闭后状态不对：active=%v mcp=%v mcpSeq=%d", got, p.dialog.mcpState(), p.dialog.mcpSeq)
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

	// 切换到旧会话：Sync 离开旧窗格时应自动关掉旧窗格的目录选择器。
	f.click(t, "修登录页")
	if first.dialog.active() != paneDialogNone || first.dialog.cwd.IsOpen() {
		t.Fatalf("切换对话后旧窗格目录选择器未关闭：active=%v open=%v", first.dialog.active(), first.dialog.cwd.IsOpen())
	}
}
