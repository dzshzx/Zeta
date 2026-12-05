package claudecfg

import (
	"context"
	"encoding/json"
	"slices"
	"testing"

	"github.com/dzshzx/Zeta/helper/coreapi"
	"github.com/dzshzx/Zeta/windows/internal/locales"
	"github.com/egoist/mygo/ui"
)

// scripted 是夹在页面和真 serve 之间的核心连接：answer 认得的方法（handled 为真）按它回，给了 err 时当核心报错，别的照常交给 serve。
type scripted struct {
	coreapi.Caller
	answer func(method string, params map[string]any) (any, bool, error)
}

func (s scripted) Call(ctx context.Context, method string, params map[string]any) (json.RawMessage, error) {
	if v, ok, err := s.answer(method, params); ok {
		if err != nil {
			return nil, err
		}
		return json.Marshal(v)
	}
	return s.Caller.Call(ctx, method, params)
}

// script 让 answer 认得的方法不经 serve，按它回。
func (f *fixture) script(answer func(method string, params map[string]any) (any, bool, error)) {
	f.page.opts.Core = coreapi.New(scripted{Caller: f.serve, answer: answer}).WithHarness(f.page.opts.Harness)
}

// queued 让后台的活不再当场跑：排进返回的队列，测试按想要的先后逐个执行（每个连同交回主线程的那步一起做完）。
func (f *fixture) queued() *[]func() {
	var q []func()
	f.page.opts.Run = func(fn func()) { q = append(q, fn) }
	return &q
}

// drain 按先后执行队列里的活，执行中又排进来的也接着执行，直到空。
func (f *fixture) drain(q *[]func()) {
	for len(*q) > 0 {
		fn := (*q)[0]
		*q = (*q)[1:]
		fn()
	}
	f.tt.Frame()
}

// take 取出队列里最早的一个活（不执行）。
func take(t *testing.T, q *[]func()) func() {
	t.Helper()
	if len(*q) == 0 {
		t.Fatal("队列是空的")
	}
	fn := (*q)[0]
	*q = (*q)[1:]
	return fn
}

var twoServers = []coreapi.McpServer{
	{Name: "alpha", Scope: "user", Type: "http", URL: "https://alpha.invalid/mcp"},
	{Name: "beta", Scope: "user", Type: "http", URL: "https://beta.invalid/mcp"},
}

// 先点开 alpha、它的工具还在取时返回、再点开 beta：alpha 的工具晚于 beta 的到，beta 的页上仍是 beta 的工具。
func TestLateToolsOfAnotherServerAreDropped(t *testing.T) {
	f := newFixture(t, Options{})
	f.script(func(method string, params map[string]any) (any, bool, error) {
		switch method {
		case "config.mcp.list":
			return twoServers, true, nil
		case "config.mcp.status":
			return coreapi.McpStatus{}, true, nil
		case "config.mcp.tools":
			return []coreapi.McpTool{{Name: params["name"].(string) + "-tool"}}, true, nil
		}
		return nil, false, nil
	})
	q := f.queued()
	f.press(locales.ClaudecfgOpenEntry(locales.ClaudecfgMcpServers()))
	f.drain(q)
	f.press(locales.ClaudecfgOpenEntry("alpha"))
	alphaTools := take(t, q)
	f.press(locales.WidgetBack())
	f.press(locales.ClaudecfgOpenEntry("beta"))
	f.drain(q)
	f.see("beta-tool")
	alphaTools()
	f.tt.Frame()
	f.see("beta-tool")
	if f.tt.HasText("alpha-tool") {
		t.Errorf("beta 的页上出现了 alpha 的工具：%q", f.tt.Texts())
	}
}

// 先点开自动拉工具的 alpha、未返回时切到不自动拉工具的 project 服务器：页面不卡加载中，alpha 晚到的工具也不写入。
func TestLateToolsDroppedWhenOpeningProjectServer(t *testing.T) {
	servers := []coreapi.McpServer{
		{Name: "alpha", Scope: "user", Type: "http", URL: "https://alpha.invalid/mcp"},
		{Name: "proj-srv", Scope: "project", Type: "stdio", Command: "echo"},
	}
	f := newFixture(t, Options{})
	f.script(func(method string, params map[string]any) (any, bool, error) {
		switch method {
		case "config.mcp.list":
			return servers, true, nil
		case "config.mcp.status":
			return coreapi.McpStatus{}, true, nil
		case "config.mcp.tools":
			return []coreapi.McpTool{{Name: params["name"].(string) + "-tool"}}, true, nil
		}
		return nil, false, nil
	})
	q := f.queued()
	f.press(locales.ClaudecfgOpenEntry(locales.ClaudecfgMcpServers()))
	f.drain(q)
	f.press(locales.ClaudecfgOpenEntry("alpha"))
	alphaTools := take(t, q)
	f.press(locales.WidgetBack())
	f.press(locales.ClaudecfgOpenEntry("proj-srv"))
	if f.page.mcp.toolsBusy {
		t.Fatal("切到 project 服务器后 toolsBusy 应重置为 false")
	}
	alphaTools()
	f.tt.Frame()
	if f.tt.HasText("alpha-tool") {
		t.Errorf("project 服务器页上出现了 alpha 晚到的工具：%q", f.tt.Texts())
	}
}

// 打开服务器列表、健康检查还没回来时返回再打开：后一次检查先回来，前一次晚到的结果不盖掉它。
func TestLateHealthCheckIsDropped(t *testing.T) {
	f := newFixture(t, Options{})
	state := "connected" // 检查回什么：测试在执行前一次检查前换成 failed，当作它在早先的时刻查到的
	f.script(func(method string, _ map[string]any) (any, bool, error) {
		switch method {
		case "config.mcp.list":
			return twoServers[:1], true, nil
		case "config.mcp.status":
			return coreapi.McpStatus{Servers: map[string]coreapi.McpState{"user/alpha": {State: state}}}, true, nil
		}
		return nil, false, nil
	})
	q := f.queued()
	f.press(locales.ClaudecfgOpenEntry(locales.ClaudecfgMcpServers()))
	take(t, q)() // 列表读回来，接着排上第一次检查
	firstCheck := take(t, q)
	f.press(locales.WidgetBack())
	f.press(locales.ClaudecfgOpenEntry(locales.ClaudecfgMcpServers()))
	f.drain(q)
	f.see(locales.ClaudecfgMcpStateConnected())
	state = "failed"
	firstCheck()
	f.tt.Frame()
	f.see(locales.ClaudecfgMcpStateConnected())
	if f.tt.HasText(locales.ClaudecfgMcpStateFailed()) {
		t.Errorf("前一次检查晚到的结果盖掉了后一次的：%q", f.tt.Texts())
	}
}

// 工具权限页同样：先点开 alpha、它的工具还在取时返回、再点开 beta，alpha 的工具晚到时不算进 beta 的页。
func TestLateToolsOfAnotherPermissionServerAreDropped(t *testing.T) {
	f := newFixture(t, Options{})
	f.script(func(method string, params map[string]any) (any, bool, error) {
		if method == "config.mcp.tools" {
			return []coreapi.McpTool{{Name: params["name"].(string) + "-tool"}}, true, nil
		}
		return nil, false, nil
	})
	q := f.queued()
	f.page.openPermServer(coreapi.ServerView{Name: "alpha", Scope: "user"})
	alphaTools := take(t, q)
	f.page.back()
	f.page.openPermServer(coreapi.ServerView{Name: "beta", Scope: "user"})
	f.drain(q)
	alphaTools()
	f.drain(q)
	if got := f.page.perm.tools; len(got) != 1 || got[0].Name != "beta-tool" {
		t.Errorf("beta 的页上的工具：%+v", got)
	}
}

// shown：界面上有这段字，或有个输入框里是它。
func shown(f *fixture, text string) bool {
	f.tt.Frame()
	if f.tt.HasText(text) {
		return true
	}
	return slices.ContainsFunc(f.tt.AccessAll(), func(a ui.AccessInfo) bool { return a.Value == text })
}

// 各配置页整页重读：打开、还没读回来时返回再打开，后一次先回来，前一次晚到的结果不盖掉它。
func TestLateReloadOfAPageIsDropped(t *testing.T) {
	for _, c := range []struct {
		name, harness, method string
		open                  func(f *fixture)
		answer                func(item string) any // 只有一项、名叫 item 的整页内容
	}{
		{name: "MCP 服务器", method: "config.mcp.list",
			open: func(f *fixture) { f.press(locales.ClaudecfgOpenEntry(locales.ClaudecfgMcpServers())) },
			answer: func(item string) any {
				return []coreapi.McpServer{{Name: item, Scope: "user", Type: "http", URL: "https://x.invalid/mcp"}}
			}},
		{name: "记忆", method: "config.memory.read",
			open:   func(f *fixture) { f.press(locales.ClaudecfgOpenEntry(locales.ClaudecfgMemory())) },
			answer: func(item string) any { return coreapi.Memory{Instructions: coreapi.ConfigFile{Path: "/h/" + item}} }},
		{name: "Skills", method: "config.skills.list",
			open:   func(f *fixture) { f.press(locales.ClaudecfgOpenEntry("Skills")) },
			answer: func(item string) any { return coreapi.Skills{User: []coreapi.Skill{{Name: item, Valid: true}}} }},
		{name: "Subagent", method: "config.agents.list",
			open:   func(f *fixture) { f.press(locales.ClaudecfgOpenEntry(locales.ClaudecfgSubagents())) },
			answer: func(item string) any { return []coreapi.Subagent{{File: item + ".md", Name: item}} }},
		{name: "工具权限", method: "config.permissions.read",
			open: func(f *fixture) { f.press(locales.ClaudecfgOpenEntry(locales.ClaudecfgPermissions())) },
			answer: func(item string) any {
				return coreapi.Permissions{Rules: []coreapi.RuleView{{Rule: coreapi.Rule{Behavior: coreapi.Allow, Text: item}}}}
			}},
		{name: "Antigravity 设置", harness: "agy", method: "config.agy.settings.read",
			open:   func(f *fixture) { f.press(locales.ClaudecfgOpenEntry(locales.ClaudecfgAgySettings())) },
			answer: func(item string) any { return coreapi.AgySettings{GCP: coreapi.AgyGCP{Project: item}} }},
		{name: "钩子", harness: "agy", method: "config.hooks.read",
			open: func(f *fixture) { f.press(locales.ClaudecfgOpenEntry(locales.ClaudecfgAgyHooks())) },
			answer: func(item string) any {
				return coreapi.AgyHooksView{Hooks: []coreapi.AgyHookEntry{{Name: item, Scope: "user"}}}
			}},
		{name: "插件", harness: "agy", method: "config.plugins.list",
			open:   func(f *fixture) { f.press(locales.ClaudecfgOpenEntry(locales.ClaudecfgAgyPlugins())) },
			answer: func(item string) any { return []coreapi.AgyPlugin{{Name: item}} }},
		{name: "Sidecar", harness: "agy", method: "config.sidecars.list",
			open:   func(f *fixture) { f.press(locales.ClaudecfgOpenEntry("Sidecars")) },
			answer: func(item string) any { return []coreapi.AgySidecar{{ID: item, DisplayName: item}} }},
	} {
		t.Run(c.name, func(t *testing.T) {
			f := newFixture(t, Options{Harness: c.harness})
			item := "fresh" // 读回什么：测试在执行前一次读取前换成 stale，当作它在早先的时刻读到的
			f.script(func(method string, _ map[string]any) (any, bool, error) {
				switch method {
				case c.method:
					return c.answer(item), true, nil
				case "config.mcp.status":
					return coreapi.McpStatus{}, true, nil
				}
				return nil, false, nil
			})
			q := f.queued()
			c.open(f)
			first := take(t, q)
			f.press(locales.WidgetBack())
			c.open(f)
			f.drain(q)
			if !shown(f, "fresh") {
				t.Fatalf("后一次读到的没显示：%q", f.tt.Texts())
			}
			item = "stale"
			first()
			f.drain(q)
			if !shown(f, "fresh") || shown(f, "stale") {
				t.Errorf("前一次晚到的结果盖掉了后一次的：%q", f.tt.Texts())
			}
		})
	}
}

// 打开一份记忆文件、还没读回来时返回再打开：前一次晚到的内容不盖掉后一次的。
func TestLateDocumentReadIsDropped(t *testing.T) {
	f := newFixture(t, Options{})
	content := "后一次读到的"
	f.script(func(method string, _ map[string]any) (any, bool, error) {
		if method == "config.memory.readFile" {
			return coreapi.Document{Content: content, Exists: true, SHA: content}, true, nil
		}
		return nil, false, nil
	})
	f.press(locales.ClaudecfgOpenEntry(locales.ClaudecfgMemory()))
	q := f.queued()
	f.press(locales.ClaudecfgOpenEntry("CLAUDE.md"))
	first := take(t, q)
	f.press(locales.WidgetBack())
	f.press(locales.ClaudecfgOpenEntry("CLAUDE.md"))
	f.drain(q)
	f.see("后一次读到的")
	content = "前一次读到的"
	first()
	f.drain(q)
	f.see("后一次读到的")
	if f.tt.HasText("前一次读到的") {
		t.Errorf("前一次晚到的内容盖掉了后一次的：%q", f.tt.Texts())
	}
}

// 保存还没回来时放弃更改离开、再打开同一份文件：晚到的保存结果不写进新打开的页面（不会凭空出现未保存的更改）。
func TestSaveAfterLeavingDocumentIsNotApplied(t *testing.T) {
	f := newFixture(t, Options{})
	f.serve.Write(t, ".claude/CLAUDE.md", "原文")
	f.press(locales.ClaudecfgOpenEntry(locales.ClaudecfgMemory()))
	f.press(locales.ClaudecfgOpenEntry("CLAUDE.md"))
	f.press("编辑")
	f.typeInto("CLAUDE.md", "，再加一句")
	q := f.queued()
	f.click(locales.CommonSave())
	save := take(t, q)
	f.press(locales.WidgetBack())
	f.click(locales.ClaudecfgDiscard())
	f.press(locales.ClaudecfgOpenEntry("CLAUDE.md"))
	f.drain(q)
	f.see("原文")
	save()
	f.drain(q)
	if got := f.serve.Read(".claude/CLAUDE.md"); got != "原文，再加一句" {
		t.Fatalf("CLAUDE.md %q", got)
	}
	if f.tt.HasText(locales.ClaudecfgDocumentUnsaved()) {
		t.Errorf("前一次打开时的保存结果写进了这一次的页面：%q", f.tt.Texts())
	}
}

// 钩子页还在读清单时新建了一个钩子：新建先回来，较早发起的读取晚到，不把新建的盖掉。
func TestLateHooksReadAfterAddIsDropped(t *testing.T) {
	a := &fakeAgy{}
	f := newAgyFixture(t, a)
	q := f.queued()
	f.press(locales.ClaudecfgOpenEntry(locales.ClaudecfgAgyHooks()))
	read := take(t, q)
	f.click(locales.ClaudecfgAgyHookAdd())
	f.typeIntoPlaceholder("hook-name", "notify")
	f.typeIntoPlaceholder("command", "notify-send done")
	f.click(locales.CommonSave())
	f.drain(q)
	f.see("notify")
	a.hooks = nil // 读取发起在新建之前，读到的是新建前的空清单
	read()
	f.drain(q)
	f.see("notify")
}

// 异步保存或删除期间用户已离开原详情页：晚到的结果不应再退掉用户当前所在的页面。
func TestLateBackAfterLeavingDoesNotPopOtherPage(t *testing.T) {
	t.Run("保存子代理", func(t *testing.T) {
		f := newFixture(t, Options{})
		f.serve.Write(t, ".claude/agents/fast.md", "---\nname: fast\ndescription: 快速检查\n---\n快一点\n")
		f.press(locales.ClaudecfgOpenEntry(locales.ClaudecfgSubagents()))
		f.press(locales.ClaudecfgOpenEntry("fast"))
		f.typeInto(locales.ClaudecfgAgentPrompt(), "，再快点")
		q := f.queued()
		f.click(locales.CommonSave())
		save := take(t, q)
		f.press(locales.WidgetBack())
		f.click(locales.ClaudecfgDiscard())
		if got := f.page.top(); got != viewAgents {
			t.Fatalf("返回后应在子代理列表，实际 %v", got)
		}
		save()
		f.drain(q)
		if got := f.page.top(); got != viewAgents {
			t.Fatalf("晚到的保存回调退错了页，当前 %v", got)
		}
	})

	t.Run("删除子代理", func(t *testing.T) {
		f := newFixture(t, Options{})
		f.serve.Write(t, ".claude/agents/fast.md", "---\nname: fast\ndescription: 快速检查\n---\n快一点\n")
		f.press(locales.ClaudecfgOpenEntry(locales.ClaudecfgSubagents()))
		f.press(locales.ClaudecfgOpenEntry("fast"))
		q := f.queued()
		f.click(locales.CommonDelete())
		f.clickButtonN(locales.CommonDelete(), 0)
		del := take(t, q)
		f.press(locales.WidgetBack())
		if got := f.page.top(); got != viewAgents {
			t.Fatalf("返回后应在子代理列表，实际 %v", got)
		}
		del()
		f.drain(q)
		if got := f.page.top(); got != viewAgents {
			t.Fatalf("晚到的删除回调退错了页，当前 %v", got)
		}
	})

	t.Run("删除记忆", func(t *testing.T) {
		f := newFixture(t, Options{})
		f.script(func(method string, _ map[string]any) (any, bool, error) {
			switch method {
			case "config.memory.read":
				return coreapi.Memory{
					Instructions: coreapi.ConfigFile{Path: "/h/CLAUDE.md"},
					Index:        &coreapi.ConfigFile{Path: "/h/MEMORY.md"},
					Files:        []coreapi.MemoryEntry{{Path: "/h/note.md", FileName: "note.md", Name: "笔记"}},
				}, true, nil
			case "config.memory.readFile":
				return coreapi.Document{Content: "内容", Exists: true, SHA: "sha1"}, true, nil
			case "config.memory.delete":
				return map[string]any{}, true, nil
			}
			return nil, false, nil
		})
		f.press(locales.ClaudecfgOpenEntry(locales.ClaudecfgMemory()))
		f.press(locales.ClaudecfgOpenEntry("笔记"))
		q := f.queued()
		f.click(locales.CommonDelete())
		f.clickButtonN(locales.CommonDelete(), 0)
		del := take(t, q)
		f.press(locales.WidgetBack())
		if got := f.page.top(); got != viewMemory {
			t.Fatalf("返回后应在记忆列表，实际 %v", got)
		}
		del()
		f.drain(q)
		if got := f.page.top(); got != viewMemory {
			t.Fatalf("晚到的删记忆回调退错了页，当前 %v", got)
		}
	})

	t.Run("删除 MCP 服务器", func(t *testing.T) {
		f := newFixture(t, Options{})
		f.script(func(method string, _ map[string]any) (any, bool, error) {
			switch method {
			case "config.mcp.list":
				return twoServers[:1], true, nil
			case "config.mcp.status":
				return coreapi.McpStatus{}, true, nil
			case "config.mcp.tools":
				return []coreapi.McpTool{}, true, nil
			case "config.mcp.remove":
				return map[string]any{}, true, nil
			}
			return nil, false, nil
		})
		f.press(locales.ClaudecfgOpenEntry(locales.ClaudecfgMcpServers()))
		f.press(locales.ClaudecfgOpenEntry("alpha"))
		q := f.queued()
		f.click(locales.CommonDelete())
		f.clickButtonN(locales.CommonDelete(), 0)
		del := take(t, q)
		f.press(locales.WidgetBack())
		if got := f.page.top(); got != viewMcp {
			t.Fatalf("返回后应在 MCP 列表，实际 %v", got)
		}
		del()
		f.drain(q)
		if got := f.page.top(); got != viewMcp {
			t.Fatalf("晚到的删 MCP 回调退错了页，当前 %v", got)
		}
	})
}

// 闲置超时修改保存期间下拉应置灰防重，保存返回后恢复可用。
func TestIdleTimeoutDisabledWhileSaving(t *testing.T) {
	f := newFixture(t, Options{})
	f.script(func(method string, params map[string]any) (any, bool, error) {
		if method == "system.idle.set" {
			return map[string]any{"minutes": params["minutes"]}, true, nil
		}
		return nil, false, nil
	})
	q := f.queued()
	f.pick(locales.ClaudecfgIdleTimeout(), idleLabel(30))
	save := take(t, q)
	if !f.controlDisabled(locales.ClaudecfgIdleTimeout()) {
		t.Fatal("闲置超时保存期间应置灰")
	}
	save()
	f.tt.Frame()
	if f.controlDisabled(locales.ClaudecfgIdleTimeout()) {
		t.Fatal("闲置超时保存完成后应恢复可用")
	}
	if f.page.idle == nil || *f.page.idle != 30 {
		t.Fatalf("保存后 idle = %v, want 30", f.page.idle)
	}
}

// Skills 开关与删除在后台执行期间应置灰防重，完成后恢复可用。
func TestSkillsDisabledWhileWorking(t *testing.T) {
	f := newFixture(t, Options{})
	enabled := true
	f.script(func(method string, params map[string]any) (any, bool, error) {
		switch method {
		case "config.skills.list":
			return coreapi.Skills{User: []coreapi.Skill{{Name: "tidy", Valid: true, Enabled: enabled}}}, true, nil
		case "config.skills.setEnabled":
			enabled = params["enabled"].(bool)
			return map[string]any{}, true, nil
		case "config.skills.delete":
			return map[string]any{}, true, nil
		}
		return nil, false, nil
	})
	f.press(locales.ClaudecfgOpenEntry("Skills"))
	q := f.queued()
	f.press(locales.ClaudecfgEnableItem("tidy"))
	toggle := take(t, q)
	if sw, ok := f.tt.AccessByRole(ui.RoleSwitch, locales.ClaudecfgEnableItem("tidy")); !ok || !sw.Disabled {
		t.Fatalf("切换期间开关应置灰：ok=%v disabled=%v", ok, sw.Disabled)
	}
	if delBtn, ok := f.tt.AccessByRole(ui.RoleButton, locales.ClaudecfgDeleteItem("tidy")); !ok || !delBtn.Disabled {
		t.Fatalf("切换期间删除按钮应置灰：ok=%v disabled=%v", ok, delBtn.Disabled)
	}
	toggle()
	f.drain(q)
	if sw, ok := f.tt.AccessByRole(ui.RoleSwitch, locales.ClaudecfgEnableItem("tidy")); !ok || sw.Disabled {
		t.Fatalf("切换完成后开关应恢复可用：ok=%v disabled=%v", ok, sw.Disabled)
	}

	f.press(locales.ClaudecfgDeleteItem("tidy"))
	f.clickButtonN(locales.CommonDelete(), 0)
	del := take(t, q)
	if delBtn, ok := f.tt.AccessByRole(ui.RoleButton, locales.ClaudecfgDeleteItem("tidy")); !ok || !delBtn.Disabled {
		t.Fatalf("删除期间删除按钮应置灰：ok=%v disabled=%v", ok, delBtn.Disabled)
	}
	del()
	f.drain(q)
	if f.page.skills.working {
		t.Fatal("删除完成后 working 应清零")
	}
}
