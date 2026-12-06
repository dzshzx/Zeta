package chatpage

import (
	"strings"
	"testing"

	"github.com/dzshzx/Zeta/helper/sessionproto"
	"github.com/egoist/mygo/ui"
)

func TestHandoffText(t *testing.T) {
	for _, c := range []struct {
		o       *sessionproto.Occupancy
		handing bool
		problem string
		title   string
		summary string
		button  string
		enabled bool
	}{
		{nil, false, "", "对话正在别处运行", "正在查询运行状态", "接管对话", false},
		{&sessionproto.Occupancy{Status: ptr("idle"), HandsOver: true, App: "terminal", Local: true}, false, "",
			"对话正在本机终端中运行", "当前空闲。接管后对方将退出，对话转至 Zeta 继续。", "接管对话", true},
		{&sessionproto.Occupancy{Status: ptr("idle"), HandsOver: true, App: "zeta-dev", Device: "Xiaomi 17"}, false, "",
			"对话正在 Xiaomi 17 的 Zeta 测试版中运行", "接管后原设备将停止运行", "接管对话", true},
		{&sessionproto.Occupancy{Status: ptr("waiting"), WaitingFor: ptr("Bash"), HandsOver: true}, false, "",
			"对话正在别处运行", "正在等待确认：Bash。", "接管对话", true},
		{&sessionproto.Occupancy{Status: ptr("busy"), App: "terminal", Device: "work-pc"}, false, "",
			"对话正在 work-pc 的终端中运行", "正在回答，本轮结束后可以接管。", "等待对方空闲", false},
		{&sessionproto.Occupancy{Status: ptr("shell"), App: "terminal"}, false, "", "对话正在终端中运行", "! 命令", "等待对方空闲", false},
		{&sessionproto.Occupancy{Status: ptr("idle"), HandsOver: true}, true, "", "对话正在别处运行", "当前空闲", "正在接管…", false},
		{&sessionproto.Occupancy{Status: ptr("idle"), HandsOver: true}, false, "接管失败：连不上", "对话正在别处运行", "接管失败：连不上", "接管对话", true},
	} {
		title, summary, button, enabled := handoffText(c.o, c.handing, c.problem)
		if title != c.title || !strings.Contains(summary, c.summary) || button != c.button || enabled != c.enabled {
			t.Errorf("%+v：%q %q %q %v", c.o, title, summary, button, enabled)
		}
	}
}

// 用例同手机版 SessionHandoffTest 的 occupantPlaceCases。那种工具自己的应用（agy）说 harness 那种工具的命令行名，
// 不认识的工具说不出是什么。
func TestOccupantPlace(t *testing.T) {
	for _, c := range []struct {
		app, harness, device string
		local                bool
		want                 string
	}{
		{"terminal", "claude", "", true, "本机终端中"},
		{"terminal", "claude", "work-pc", false, "work-pc 的终端中"},
		{"terminal", "claude", "100.64.0.9", false, "100.64.0.9 的终端中"},
		{"terminal", "agy", "", false, "终端中"},
		{"zeta", "claude", "", true, "本机的 Zeta 中"},
		{"zeta", "claude", "DESKTOP-7", false, "DESKTOP-7 的 Zeta 中"},
		{"zeta-dev", "claude", "work-pc", false, "work-pc 的 Zeta 测试版中"},
		{"zeta-dev", "claude", "", true, "本机的 Zeta 测试版中"},
		{"zeta-dev", "agy", "", false, "Zeta 测试版中"},
		{"claude-vscode", "claude", "", false, "VS Code 中"},
		{"claude-vscode", "claude", "小米 17", false, "小米 17 的 VS Code 中"},
		{"claude-desktop", "claude", "", true, "本机的 Claude 桌面版中"},
		{"agy", "agy", "", false, "Antigravity CLI 中"},
		{"agy", "agy", "work-pc", false, "work-pc 的 Antigravity CLI 中"},
		{"codex", "codex", "", false, "Codex CLI 中"},
		{"codex", "codex", "work-pc", false, "work-pc 的 Codex CLI 中"},
		{"terminal", "codex", "", false, "终端中"},
		{"agy", "", "work-pc", false, ""},
		{"agy", "foo", "", false, ""},
		{"sdk-ts", "claude", "work-pc", false, ""},
		{"", "", "", true, ""},
	} {
		o := sessionproto.Occupancy{App: c.app, Harness: c.harness, Device: c.device, Local: c.local}
		if got := OccupantPlace(o); got != c.want {
			t.Errorf("%q %q %q %v：%q，要 %q", c.app, c.harness, c.device, c.local, got, c.want)
		}
	}
}

func ptr(s string) *string { return &s }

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
	f.see(t, "对话正在本机的 Zeta 测试版中运行", "当前空闲。接管后原设备将停止运行，对话转至此设备继续。", "接管对话")
	if _, ok := f.tt.AccessByRole(ui.RoleTextField, "消息"); ok {
		t.Error("输入栏还在")
	}
	if got := f.devices.SessionCalls(); len(got) != 0 {
		t.Errorf("卡片显示着时自己发了请求：%q", got)
	}
	f.click(t, "接管对话")
	if got := f.devices.SessionCalls(); len(got) != 1 || !strings.Contains(got[0], `sessions.handoff {"session":"`+session+`"}`) {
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
	session := f.hub.Conv(f.hub.ForegroundID()).Conv.Session()
	f.devices.Handoffs = map[string]string{session: `{"handed":false,"status":"stuck"}`}
	f.push(`"blocked":true,"occupant":{"status":"idle","waiting_for":null,"hands_over":true}`)
	f.click(t, "接管对话")
	f.tt.Frame()
	f.see(t, "尚未退出", "接管对话")
}
