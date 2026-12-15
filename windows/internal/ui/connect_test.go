package ui

import (
	"testing"

	"github.com/dzshzx/Zeta/windows/internal/ui/uitest/tester"
	"github.com/egoist/mygo/ui"
)

func TestCancelDisconnectKeepsSwitchOn(t *testing.T) {
	f := newChatFixture(t)
	f.click(t, "修登录页")
	f.push(`"session":"s1","busy":true`)
	f.app.device = f.id
	f.app.open(pageDevice)
	tester.Refresh(f.tt)
	f.press(t, "连接")
	f.click(t, "取消")
	if sw, ok := f.tt.AccessByRole(ui.RoleSwitch, "连接"); !ok || !sw.Checked || f.hub.Off(f.id) {
		t.Fatal("取消后连接开关应保持开启")
	}
	f.press(t, "连接")
	f.click(t, "断开")
	if !f.hub.Off(f.id) {
		t.Fatal("再次确认断开后仍在连接")
	}
}

func TestConnectSwitch(t *testing.T) {
	f := newChatFixture(t)
	f.click(t, "修登录页")
	first := f.link()
	first.Took()
	f.app.device = f.id
	f.app.open(pageDevice)
	tester.Refresh(f.tt)
	f.see(t, "使用该设备时自动连接，断开后自动重连")
	f.press(t, "连接")
	if !first.Closed() || !f.hub.Off(f.id) {
		t.Fatalf("拨掉以后：连接关了 %v，Off %v", first.Closed(), f.hub.Off(f.id))
	}
	f.see(t, "已断开：Zeta 不会连接该设备，设备上的对话仍会继续运行")
	f.notSee(t, "闲置超时") // 断开时没有那台上的设置，工具列表灰着、点不进去
	if _, ok := f.tt.AccessByRole(ui.RoleButton, "Claude Code"); ok {
		t.Fatal("断开时工具列表的行还能点")
	}
	f.app.open(pageSettings)
	tester.Refresh(f.tt)
	f.see(t, "已断开")
	f.app.open(pageHome)
	tester.Refresh(f.tt)
	f.see(t, "「box」已断开")
	f.press(t, "连接")
	if f.link() == first || f.hub.Off(f.id) {
		t.Fatal("点了连接没有重新连")
	}
	if open := f.sent("conv.open"); len(open) != 1 {
		t.Fatalf("连上后打开：%v", open)
	}
	// 重连后默认回到最新消息，向上滚到首轮核对历史也已恢复。
	list, ok := f.tt.Find("对话内容")
	if !ok {
		t.Fatal("重连后没有恢复消息列表")
	}
	f.tt.Scroll(list.Center(), 0, -3000)
	f.tt.Frame()
	f.see(t, "你好，介绍一下自己")
	f.notSee(t, "「box」已断开")
}
