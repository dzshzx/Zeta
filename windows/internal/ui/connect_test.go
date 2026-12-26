package ui

import (
	"testing"

	"github.com/dzshzx/Zeta/windows/internal/ui/uitest"
	"github.com/dzshzx/Zeta/windows/internal/ui/uitest/tester"
	"github.com/egoist/mygo/ui"
)

func TestCancelDisconnectKeepsSwitchOn(t *testing.T) {
	f := newChatFixture(t)
	f.click(t, "修登录页")
	f.push(`"session":"s1","busy":true`)
	f.tt.Resize(uitest.WindowWidth, 1800)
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
	f.tt.Resize(uitest.WindowWidth, 1800)
	f.app.device = f.id
	f.app.open(pageDevice)
	tester.Refresh(f.tt)
	f.see(t, "使用该设备时自动连接，断开后自动重连")
	f.press(t, "连接")
	if !first.Closed() || !f.hub.Off(f.id) {
		t.Fatalf("拨掉以后：连接关了 %v，Off %v", first.Closed(), f.hub.Off(f.id))
	}
	f.see(t, "Zeta 不会连接该设备，设备上的对话仍会继续运行")
	// 断开时保留「这台设备」结构但整组灰显禁用，默认命令行工具与工具列表同样灰显不可点
	f.see(t, "这台设备", "跨对话互通（zeta-peers）", "手机快速操作（FastGUI）", "自动生成对话标题", "闲置超时", "默认命令行工具", "开启「连接」后才能更改这台设备的设置。")
	for _, name := range []string{"默认命令行工具", "跨对话互通（zeta-peers）", "自动生成对话标题", "闲置超时"} {
		found := false
		for _, a := range f.tt.AccessAll() {
			if a.Name == name && a.Role != ui.RoleText {
				found = true
				if !a.Disabled {
					t.Fatalf("断开时 %q 应禁用", name)
				}
			}
		}
		if !found {
			t.Fatalf("断开时未找到控件 %q：%q", name, f.tt.Texts())
		}
	}
	if _, ok := f.tt.AccessByRole(ui.RoleButton, "Antigravity"); ok {
		t.Fatal("断开时工具列表的行还能点")
	}
	f.app.open(pageSettings)
	tester.Refresh(f.tt)
	f.see(t, "已断开")
	f.tt.Resize(uitest.WindowWidth, 860)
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
