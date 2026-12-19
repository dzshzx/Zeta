package chat

import (
	"strings"
	"testing"

	"github.com/dzshzx/Zeta/helper/coreapi"
	"github.com/dzshzx/Zeta/helper/harnessdef"
	"github.com/dzshzx/Zeta/helper/prompt"
	"github.com/dzshzx/Zeta/helper/sessionproto"
	"github.com/dzshzx/Zeta/helper/tasks"
)

func strPtr(s string) *string { return &s }

func TestOccupantPlace(t *testing.T) {
	harnesses := harnessdef.Infos()
	for _, c := range []struct {
		app, harness, device string
		local                bool
		wantZh               string
	}{
		{"terminal", "claude", "", true, "本机终端中"},
		{"terminal", "claude", "work-pc", false, "work-pc 的终端中"},
		{"terminal", "claude", "192.0.2.9", false, "192.0.2.9 的终端中"},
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
		{"agy", "codex", "work-pc", false, "work-pc 的 Codex CLI 中"},
		{"terminal", "codex", "", false, "终端中"},
		{"shared", "codex", "", false, "Codex 共享服务中"},
		{"shared", "agy", "", false, "Antigravity 共享服务中"},
		{"shared", "foo", "", false, ""},
		{"agy", "", "work-pc", false, ""},
		{"agy", "foo", "", false, ""},
		{"sdk-ts", "claude", "work-pc", false, ""},
		{"", "", "", true, ""},
	} {
		o := sessionproto.Occupancy{App: c.app, Harness: c.harness, Device: c.device, Local: c.local}
		if got := OccupantPlace(o, harnesses, "zh-Hans"); got != c.wantZh {
			t.Errorf("%q %q %q %v：got %q, want %q", c.app, c.harness, c.device, c.local, got, c.wantZh)
		}
	}
	enLocal := OccupantPlace(sessionproto.Occupancy{App: "terminal", Local: true}, harnesses, "en")
	if enLocal != "in a terminal on this device" {
		t.Errorf("en local terminal = %q", enLocal)
	}
	enShared := OccupantPlace(sessionproto.Occupancy{App: "shared", Harness: "codex"}, harnesses, "en")
	if enShared != "in the Codex shared service" {
		t.Errorf("en shared = %q", enShared)
	}
}

func TestBuildHandoffCard(t *testing.T) {
	harnesses := harnessdef.Infos()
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
		{&sessionproto.Occupancy{Status: strPtr("idle"), HandsOver: true, App: "terminal", Local: true}, false, "",
			"对话正在本机终端中运行", "当前空闲。接管后对方将退出，对话转至 Zeta 继续。", "接管对话", true},
		{&sessionproto.Occupancy{Status: strPtr("idle"), HandsOver: true, App: "zeta-dev", Device: "Xiaomi 17"}, false, "",
			"对话正在 Xiaomi 17 的 Zeta 测试版中运行", "接管后原设备上的对话将停止运行", "接管对话", true},
		{&sessionproto.Occupancy{Status: strPtr("waiting"), WaitingFor: strPtr("Bash"), HandsOver: true}, false, "",
			"对话正在别处运行", "正在等待确认：Bash。", "接管对话", true},
		{&sessionproto.Occupancy{Status: strPtr("busy"), App: "terminal", Device: "work-pc"}, false, "",
			"对话正在 work-pc 的终端中运行", "正在回答，本轮结束后可以接管。", "等待对方空闲", false},
		{&sessionproto.Occupancy{Status: strPtr("shell"), App: "terminal"}, false, "",
			"对话正在终端中运行", "! 命令", "等待对方空闲", false},
		{&sessionproto.Occupancy{Status: strPtr("unknown"), HandsOver: true}, false, "",
			"对话正在别处运行", "无法判断是否空闲", "接管对话", true},
		{&sessionproto.Occupancy{Status: strPtr("idle"), HandsOver: true}, true, "",
			"对话正在别处运行", "当前空闲", "正在接管…", false},
		{&sessionproto.Occupancy{Status: strPtr("idle"), HandsOver: true}, false, "接管失败：连不上",
			"对话正在别处运行", "接管失败：连不上", "接管对话", true},
		{&sessionproto.Occupancy{Status: strPtr("idle"), Shared: true, SharedNoteCode: "occupancySharedAgy", SharedNote: "原文", App: "shared", Harness: "agy"}, false, "",
			"对话正在 Antigravity 共享服务中运行", "并在终端或 Agent View 中退出该对话后", "接管对话", false},
		// 核心按工具给出说明；这一端不认识种类码时用核心带来的原文，核心没给时用不点名工具的说法
		{&sessionproto.Occupancy{Status: strPtr("unknown"), Shared: true, SharedNoteCode: "occupancySharedCodex", SharedNote: "原文", App: "shared", Harness: "codex"}, false, "",
			"对话正在 Codex 共享服务中运行", "Codex 后台服务", "接管对话", false},
		{&sessionproto.Occupancy{Status: strPtr("idle"), Shared: true, SharedNoteCode: "occupancySharedFuture", SharedNote: "核心带来的原文", App: "shared"}, false, "",
			"对话正在别处运行", "核心带来的原文", "接管对话", false},
		{&sessionproto.Occupancy{Status: strPtr("idle"), Shared: true, App: "shared"}, false, "",
			"对话正在别处运行", "同时托管多个对话的服务", "接管对话", false},
	} {
		card := BuildHandoffCard(c.o, c.handing, c.problem, harnesses, "zh-Hans")
		if card.Title != c.title || !strings.Contains(card.Summary, c.summary) || card.Button != c.button || card.Enabled != c.enabled {
			t.Errorf("%+v => %+v", c.o, card)
		}
	}

	enCard := BuildHandoffCard(&sessionproto.Occupancy{Status: strPtr("busy"), App: "terminal", Device: "work-pc"}, false, "", harnesses, "en")
	if enCard.Title != "Conversation is running in a terminal on work-pc" || enCard.Button != "Waiting until idle" || enCard.Enabled {
		t.Errorf("enCard = %+v", enCard)
	}
}

func TestStateEndConfirmPredicate(t *testing.T) {
	for _, tc := range []struct {
		name        string
		state       State
		wantCanEnd  bool
		wantConfirm bool
	}{
		{"已结束", State{}, false, false},
		{"本端空闲", State{Process: true}, true, false},
		{"回答中", State{Process: true, Busy: true}, true, true},
		{"等待确认", State{Process: true, Prompts: []prompt.Prompt{{RequestID: "p1"}}}, true, true},
		{"后台任务运行中", State{Process: true, Tasks: []tasks.Task{{ID: "t1", State: tasks.StateRunning}}}, true, true},
		{"已完成后台任务不算忙", State{Process: true, Tasks: []tasks.Task{{ID: "t1", State: tasks.StateCompleted}}}, true, false},
		{"协同工作板成员工作中", State{Process: true, Swarm: &coreapi.SwarmState{WorkingCount: 1}}, true, true},
		{"协同工作板全部休眠不算忙", State{Process: true, Swarm: &coreapi.SwarmState{WorkingCount: 0}}, true, false},
		{"外部占用", State{Blocked: true}, true, true},
		{"共享 server 占着不能从这里结束", State{Blocked: true, Occupant: &sessionproto.Occupancy{Shared: true}}, false, true},
	} {
		if got := tc.state.CanEnd(); got != tc.wantCanEnd {
			t.Errorf("%s: CanEnd() = %v, want %v", tc.name, got, tc.wantCanEnd)
		}
		if got := tc.state.EndNeedsConfirm(); got != tc.wantConfirm {
			t.Errorf("%s: EndNeedsConfirm() = %v, want %v", tc.name, got, tc.wantConfirm)
		}
	}
}
