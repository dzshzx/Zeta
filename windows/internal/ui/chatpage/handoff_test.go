package chatpage

import (
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
)

// 卡片照 conv.state 的 occupant 说话，不自己去查；点「接管」才发 sessions.handoff。
func TestHandoffCardReplacesTheComposer(t *testing.T) {
	f := newChatFixture(t)
	f.click(t, "修登录页")
	f.tt.Frame()
	session := f.hub.Conv(f.hub.ForegroundID()).Conv.Session() // 录的对话报的会话号
	f.push(`"blocked":true,"occupant":null`)
	f.tt.Frame()
	f.see(t, "对话正在别处运行", "正在查询运行状态。")
	f.push(`"occupant":{"status":"busy","waiting_for":null,"hands_over":false,"app":"terminal","device":"work-pc"}`)
	f.see(t, "对话正在 work-pc 的终端中运行", "正在回答，本轮结束后可以接管。", "等待对方空闲")
	f.push(`"occupant":{"status":"idle","waiting_for":null,"hands_over":true,"app":"zeta-dev","local":true}`)
	f.see(t, "对话正在本机的 Zeta 测试版中运行", "当前空闲。接管后原设备上的对话将停止运行，并转至此设备继续。", "接管对话")
	if _, ok := f.tt.AccessByRole(ui.RoleTextField, "消息"); ok {
		t.Error("输入栏还在")
	}
	if got := f.devices.TakeCalls("sessions."); len(got) != 0 {
		t.Errorf("卡片显示着时自己发了请求：%q", got)
	}
	f.click(t, "接管对话")
	if got := f.devices.TakeCallStrings("sessions."); len(got) != 1 || !strings.Contains(got[0], `sessions.handoff {"session":"`+session+`"}`) {
		t.Errorf("发出 %q", got)
	}
	// 核心解开 blocked：卡片收起
	f.push(`"blocked":false,"occupant":null`)
	f.tt.Frame()
	f.notSee(t, "对话正在别处运行")
	if _, ok := f.tt.AccessByRole(ui.RoleTextField, "消息"); !ok {
		t.Error("输入栏没回来")
	}
}

// 那边发了中断还不退：卡片上说原因。
func TestHandoffStuck(t *testing.T) {
	f := newChatFixture(t)
	f.click(t, "修登录页")
	f.tt.Frame()
	f.devices.Reply("sessions.handoff", `{"handed":false,"status":"stuck"}`)
	f.push(`"blocked":true,"occupant":{"status":"idle","waiting_for":null,"hands_over":true}`)
	f.click(t, "接管对话")
	f.tt.Frame()
	f.see(t, "尚未退出", "接管对话")
}
