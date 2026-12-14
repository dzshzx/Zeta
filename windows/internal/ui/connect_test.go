package ui

import (
	"testing"

	"github.com/dzshzx/Zeta/windows/internal/ui/uitest/tester"
	"github.com/egoist/mygo/ui"
)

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
	f.see(t, "你好，介绍一下自己")
	f.notSee(t, "「box」已断开")
}
