package ui

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/dzshzx/Zeta/client/hostlink"
	"github.com/dzshzx/Zeta/hub"
	"github.com/dzshzx/Zeta/hub/hubtest"
	"github.com/dzshzx/Zeta/hub/settings"
	"github.com/dzshzx/Zeta/windows/internal/ui/uitest"
	"github.com/dzshzx/Zeta/windows/internal/ui/uitest/tester"
	"github.com/egoist/mygo/ui"
)

// 侧栏对等显示 Claude Code 与 Antigravity 图标标识；未开始的新对话可在输入栏切换 Claude Code / Antigravity、选模型和超高（xhigh）思考强度，对话开始后隐藏工具胶囊。
func TestSidebarBadgeAndComposerHarnessSwitch(t *testing.T) {
	f := newChatFixture(t)
	f.devices.Push(f.id, hostlink.SessionsUpdate{Full: false, Upsert: []hostlink.Session{
		{ID: "s-agy", File: "/home/box/.gemini/antigravity/s-agy.pb", Title: "重构路由", Cwd: "/home/box/web", Harness: "agy", Updated: at(14)},
		{ID: "s-cc", File: "/home/box/.claude/projects/web/s-cc.jsonl", Title: "修复测试", Cwd: "/home/box/web", Harness: "claude", Updated: at(13)},
	}})
	f.tt.Frame()
	f.see(t, "重构路由", "Antigravity", "修复测试", "Claude Code")

	f.newChat(t)
	f.link().OnCall(func(c hubtest.Call) (json.RawMessage, error) {
		if c.Method == "config.models.read" && c.Str("harness") == "agy" {
			return json.RawMessage(`{"relay":"","model":"","models":[` +
				`{"id":"gemini-4-neon","displayName":"Gemini 4 Neon","supportsEffort":true,"supportedEffortLevels":["low","medium","high","xhigh"]},` +
				`{"id":"gemini-pro-orchestrator-neon","displayName":"Orchestrator (Neon)","supportsEffort":false,"supportedEffortLevels":[]}` +
				`]}`), nil
		}
		if c.Method == "config.models.read" {
			return json.RawMessage(`{"relay":"","model":"","models":[]}`), nil
		}
		return json.RawMessage(`{}`), nil
	})
	f.see(t, "Claude Code")
	f.click(t, "命令行工具：Claude Code")
	f.clickMenuItem(t, "Antigravity")
	if got := f.sent("conv.harness"); len(got) != 1 || !strings.Contains(got[0], `"value":"agy"`) {
		t.Fatalf("conv.harness: %v", got)
	}
	f.push(`"harness":"agy"`)
	f.see(t, "Antigravity")

	// 点开模型胶囊可看到并选择 Antigravity 基础模型
	f.click(t, "模型：默认")
	f.clickMenuItem(t, "Gemini 4 Neon")
	if got := f.sent("conv.model"); len(got) != 1 || !strings.Contains(got[0], `"value":"gemini-4-neon"`) {
		t.Fatalf("conv.model: %v", got)
	}
	f.push(`"model":"gemini-4-neon"`)
	f.see(t, "Gemini 4 Neon")

	// 思考强度菜单支持 xhigh（「超高」）
	f.click(t, "思考强度：默认")
	f.clickMenuItem(t, "超高")
	if got := f.sent("conv.effort"); len(got) != 1 || !strings.Contains(got[0], `"value":"xhigh"`) {
		t.Fatalf("conv.effort: %v", got)
	}

	// 切到不可调模型 Orchestrator 后隐藏思考强度按钮
	f.push(`"model":"gemini-pro-orchestrator-neon","effort":null`)
	f.notSee(t, "思考强度：默认")

	// 进程启动或进入已有会话后不再显示工具切换胶囊
	f.push(`"session":"s-agy","process":true`)
	f.notSee(t, "命令行工具")
}

func mockAgyDeviceAnswer(c hubtest.Call, agyUpdated *bool) (json.RawMessage, error) {
	switch c.Method {
	case "system.cli":
		if c.Str("harness") == "agy" {
			return json.RawMessage(`{"version":"0.2.1"}`), nil
		}
		return json.RawMessage(`{"version":"2.1.330"}`), nil
	case "system.cli_update":
		if c.Str("harness") == "agy" {
			*agyUpdated = true
			return json.RawMessage(`{"ok":true,"before":"0.2.1","version":"0.2.2","output":"updated","note":"已从 0.2.1 更新到 0.2.2"}`), nil
		}
	case "system.idle":
		return json.RawMessage(`{"minutes":0}`), nil
	case "config.defaults.read":
		if c.Str("harness") == "agy" {
			return json.RawMessage(`{"model":"gemini-4-neon","permissionMode":"default","toolPermission":"always-proceed","efforts":[],"effort":"high","compactWindow":0}`), nil
		}
		return json.RawMessage(`{"model":"","permissionMode":"default","efforts":[],"effort":"","compactWindow":0}`), nil
	case "config.defaults.setEffort":
		return json.RawMessage(`{"model":"gemini-4-neon","permissionMode":"default","toolPermission":"always-proceed","efforts":[],"effort":"xhigh","compactWindow":0}`), nil
	case "config.models.read":
		if c.Str("harness") == "agy" {
			return json.RawMessage(`{"relay":"","model":"gemini-4-neon","models":[` +
				`{"id":"gemini-4-neon","displayName":"Gemini 4 Neon","supportsEffort":true,"supportedEffortLevels":["low","medium","high","xhigh"]},` +
				`{"id":"gemini-pro-orchestrator-neon","displayName":"Orchestrator (Neon)","supportsEffort":false,"supportedEffortLevels":[]}` +
				`]}`), nil
		}
		return json.RawMessage(`{"relay":"","model":"","models":[]}`), nil
	case "accounts.list":
		if c.Str("harness") == "agy" {
			return json.RawMessage(`{"current":{"name":"agy","email":"agy@example.com","subscription":"pro","current":true},` +
				`"accounts":[{"name":"agy","email":"agy@example.com","subscription":"pro","current":true}],"relays":[]}`), nil
		}
		return json.RawMessage(`{"accounts":[],"relays":[]}`), nil
	case "quota.get":
		return json.RawMessage(`{"snapshot":null,"fresh":true}`), nil
	}
	return json.RawMessage(`{}`), nil
}

func newAgyDeviceFixture(t *testing.T, onCall func(hubtest.Call) (json.RawMessage, error)) (*fixture, chan func(), string) {
	t.Helper()
	s, err := settings.Load(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	posts := make(chan func(), 1000)
	d := hubtest.NewDevices()
	d.OnChat = func(l *hubtest.ChatLink) {
		l.Connect()
		l.OnCall(onCall)
	}
	run := func(fn func()) { fn() }
	post := func(fn func()) { posts <- fn }
	h := hub.New(s, hub.Ports{Conn: d, Files: d, SSHConfig: d}, run, post)
	app := newTestApp(t, h, run, post)
	app.now = func() time.Time { return now }
	h.Start()
	f := &fixture{devices: d, hub: h, app: app, tt: tester.New(app.View, uitest.WindowWidth, 1900)}
	x := f.withHosts(t, "box")[0]
	return f, posts, x.ID
}

// 设备页：首页可设默认对话工具（工具列表跟着标「默认」），工具列表点进 Claude Code / Antigravity 的工具页查看对应 CLI 版本与更新、
// 规则与指令及各自账号与额度；工具页标题是「设备名 › 工具名」，返回回到首页。
func TestDevicePageOpensClaudeAndAntigravity(t *testing.T) {
	var agyUpdated bool
	f, posts, hostID := newAgyDeviceFixture(t, func(c hubtest.Call) (json.RawMessage, error) {
		return mockAgyDeviceAnswer(c, &agyUpdated)
	})

	f.click(t, "设置")
	f.clickButton(t, "box", 0)
	f.see(t, "默认命令行工具", "命令行工具", "Claude Code", "Antigravity", "默认")
	uitest.Until(t, f.tt, posts, "工具列表读到 Antigravity CLI 版本", 10*time.Second, func() bool { return f.shows("0.2.1") })

	// 首页把默认对话工具改成 Antigravity，再点进 Antigravity 的工具页
	f.press(t, "默认命令行工具")
	f.clickMenuItem(t, "Antigravity")
	if got := f.hub.DefaultHarness(hostID); got != "agy" {
		t.Fatalf("DefaultHarness = %q", got)
	}
	f.clickButton(t, "Antigravity", 0)
	uitest.Until(t, f.tt, posts, "读到 Antigravity 新对话默认", 10*time.Second, func() bool { return f.shows("Gemini 4 Neon") })
	f.see(t, "box", "Antigravity CLI", "0.2.1", "Antigravity 配置", "规则与指令", "工具权限", "默认思考强度", "高", "默认模式", "逐项确认", "默认工具放行", "全部放行")
	f.notSee(t, "默认命令行工具") // 工具页里不放「设为默认」，只在首页改
	f.press(t, "默认思考强度")
	f.clickMenuItem(t, "超高")
	uitest.Until(t, f.tt, posts, "保存 Antigravity 默认思考强度", 10*time.Second, func() bool { return f.shows("超高") })

	f.click(t, "更新")
	uitest.Until(t, f.tt, posts, "更新完 Antigravity CLI", 10*time.Second, func() bool { return agyUpdated && f.shows("0.2.2") })

	cfgAgy := f.app.cfg
	f.click(t, "账号与额度")
	uitest.Until(t, f.tt, posts, "读到 Antigravity 账号", 10*time.Second, func() bool { return f.shows("agy@example.com") })
	if f.app.acct == nil || f.app.acct.Harness.Name != "agy" {
		t.Fatalf("acct harness: %+v", f.app.acct)
	}
	f.click(t, "返回")
	if f.app.cfg != cfgAgy || f.app.edit.tool != "agy" {
		t.Fatal("账号页返回时没回到原来的 Antigravity 工具页")
	}

	// 工具页返回到首页，首页的工具列表写着更新后的版本；再点进 Claude Code 是它自己的配置
	f.click(t, "返回")
	if f.app.edit.tool != "" || f.app.cfg != nil {
		t.Fatalf("返回后还在工具页 %q", f.app.edit.tool)
	}
	f.see(t, "0.2.2", "检查连接")
	f.clickButton(t, "Claude Code", 0)
	if f.app.cfg == nil || f.app.cfg == cfgAgy || f.app.edit.tool != "claude" {
		t.Fatalf("没进 Claude Code 的工具页：%q", f.app.edit.tool)
	}
	f.see(t, "Claude Code 配置")
}

// 远程主机未安装 Antigravity CLI 时，设备页的工具列表写「未安装」，工具页显示「未安装」和「安装」按钮；点击后调 system.agy_install，安装完成后显示版本号、刷新模型目录并切回「更新」。
func TestDevicePageInstallsMissingAntigravityCLI(t *testing.T) {
	var agyInstalled, agyUpdated bool
	f, posts, _ := newAgyDeviceFixture(t, func(c hubtest.Call) (json.RawMessage, error) {
		switch c.Method {
		case "system.cli":
			if c.Str("harness") == "agy" {
				return json.RawMessage(`{"version":null}`), nil
			}
			return mockAgyDeviceAnswer(c, &agyUpdated)
		case "system.cli_install":
			if c.Str("harness") == "agy" {
				agyInstalled = true
				return json.RawMessage(`{"ok":true,"before":null,"version":"1.5.20","output":"installed","note":"已安装 1.5.20"}`), nil
			}
			return mockAgyDeviceAnswer(c, &agyUpdated)
		case "system.cli_update":
			if c.Str("harness") == "agy" {
				agyUpdated = true
				return json.RawMessage(`{"ok":false,"before":null,"version":null,"output":"agy: not found","note":"更新失败：agy: not found"}`), nil
			}
			return mockAgyDeviceAnswer(c, &agyUpdated)
		case "config.models.read":
			if c.Str("harness") == "agy" && !agyInstalled {
				return json.RawMessage(`{"relay":"","model":"","models":[]}`), nil
			}
			return mockAgyDeviceAnswer(c, &agyUpdated)
		default:
			return mockAgyDeviceAnswer(c, &agyUpdated)
		}
	})

	f.click(t, "设置")
	f.clickButton(t, "box", 0)
	uitest.Until(t, f.tt, posts, "工具列表写着未安装", 10*time.Second, func() bool { return f.shows("未安装") })
	f.clickButton(t, "Antigravity", 0)
	hasButton := func(name string) bool { _, ok := f.tt.AccessByRole(ui.RoleButton, name); return ok }
	uitest.Until(t, f.tt, posts, "读到未安装状态", 10*time.Second, func() bool { return f.shows("未安装") && hasButton("安装") })
	if hasButton("更新") {
		t.Fatal("未安装时不应显示「更新」按钮")
	}

	f.clickButton(t, "安装", 0)
	uitest.Until(t, f.tt, posts, "安装完 Antigravity CLI 并刷新模型", 10*time.Second, func() bool {
		return agyInstalled && f.shows("1.5.20") && f.shows("已安装 1.5.20") && f.shows("Gemini 4 Neon") && hasButton("更新")
	})
	if agyUpdated {
		t.Fatal("未安装时点击安装不应调用 system.agy_update")
	}
}
