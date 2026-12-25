package harnesscfg

import (
	"context"
	"encoding/json"
	"slices"
	"testing"

	"github.com/dzshzx/Zeta/helper/coreapi"
	"github.com/dzshzx/Zeta/helper/sessionproto"
	"github.com/dzshzx/Zeta/windows/internal/locales"
	"github.com/egoist/mygo/ui"
)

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

func (f *fixture) script(answer func(method string, params map[string]any) (any, bool, error)) {
	f.page.opts.Core = coreapi.New(scripted{Caller: f.base, answer: answer}).WithHarness(f.page.opts.Harness)
	f.host.core = f.page.opts.Core
}

func (f *fixture) queued() *[]func() {
	var q []func()
	f.page.opts.Run = func(fn func()) { q = append(q, fn) }
	f.host.run = f.page.opts.Run
	return &q
}

func (f *fixture) drain(q *[]func()) {
	for len(*q) > 0 {
		fn := (*q)[0]
		*q = (*q)[1:]
		fn()
	}
	f.refresh()
}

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

func TestLateToolsDroppedWhenOpeningProjectServer(t *testing.T) {
	servers := []coreapi.McpServer{
		{Name: "alpha", Scope: "user", Type: "http", URL: "https://alpha.invalid/mcp"},
		{Name: "proj-srv", Scope: "project", Type: "stdio", Command: "echo"},
	}
	f := newMemFixture(t, Options{Harness: sessionproto.HarnessAgy})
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
	f.press(locales.HarnesscfgOpenEntry(locales.HarnesscfgMcpServers()))
	f.drain(q)
	f.press(locales.HarnesscfgOpenEntry("alpha"))
	alphaTools := take(t, q)
	f.press(locales.WidgetBack())
	f.press(locales.HarnesscfgOpenEntry("proj-srv"))
	if f.page.mcp.toolsBusy {
		t.Fatal("切到 project 服务器后 toolsBusy 应重置为 false")
	}
	alphaTools()
	f.refresh()
	if f.tt.HasText("alpha-tool") {
		t.Errorf("project 服务器页上出现了 alpha 晚到的工具：%q", f.tt.Texts())
	}
}

func shown(f *fixture, text string) bool {
	f.refresh()
	if f.tt.HasText(text) {
		return true
	}
	return slices.ContainsFunc(f.tt.AccessAll(), func(a ui.AccessInfo) bool { return a.Value == text })
}

func TestLateReloadOfAPageIsDropped(t *testing.T) {
	for _, c := range []struct {
		name, harness, method string
		open                  func(f *fixture)
		answer                func(item string) any // 只有一项、名叫 item 的整页内容
	}{
		{name: "MCP 服务器", harness: sessionproto.HarnessAgy, method: "config.mcp.list",
			open: func(f *fixture) { f.press(locales.HarnesscfgOpenEntry(locales.HarnesscfgMcpServers())) },
			answer: func(item string) any {
				return []coreapi.McpServer{{Name: item, Scope: "user", Type: "http", URL: "https://x.invalid/mcp"}}
			}},
		{name: "规则与指令", harness: sessionproto.HarnessAgy, method: "config.memory.read",
			open:   func(f *fixture) { f.press(locales.HarnesscfgOpenEntry(locales.HarnesscfgRules())) },
			answer: func(item string) any { return coreapi.Memory{Instructions: coreapi.ConfigFile{Path: "/h/" + item}} }},
		{name: "Skills", harness: sessionproto.HarnessAgy, method: "config.skills.list",
			open:   func(f *fixture) { f.press(locales.HarnesscfgOpenEntry("Skills")) },
			answer: func(item string) any { return coreapi.Skills{User: []coreapi.Skill{{Name: item, Valid: true}}} }},
		{name: "Subagent", harness: sessionproto.HarnessAgy, method: "config.agents.list",
			open:   func(f *fixture) { f.press(locales.HarnesscfgOpenEntry(locales.HarnesscfgSubagents())) },
			answer: func(item string) any { return []coreapi.Subagent{{File: item + ".md", Name: item}} }},
		{name: "工具权限", harness: sessionproto.HarnessAgy, method: "config.permissions.read",
			open: func(f *fixture) { f.press(locales.HarnesscfgOpenEntry(locales.HarnesscfgPermissions())) },
			answer: func(item string) any {
				return coreapi.Permissions{Rules: []coreapi.RuleView{{Rule: coreapi.Rule{Behavior: coreapi.Allow, Text: item}}}}
			}},
		{name: "Antigravity 设置", harness: sessionproto.HarnessAgy, method: "config.agy.settings.read",
			open:   func(f *fixture) { f.press(locales.HarnesscfgOpenEntry(locales.HarnesscfgAgySettings())) },
			answer: func(item string) any { return coreapi.AgySettings{GCP: coreapi.AgyGCP{Project: item}} }},
		{name: "钩子", harness: sessionproto.HarnessAgy, method: "config.hooks.read",
			open: func(f *fixture) { f.press(locales.HarnesscfgOpenEntry(locales.HarnesscfgHooks())) },
			answer: func(item string) any {
				return coreapi.HooksView{Hooks: []coreapi.HookEntry{{Name: item, Scope: "user"}}}
			}},
		{name: "插件", harness: sessionproto.HarnessAgy, method: "config.plugins.list",
			open:   func(f *fixture) { f.press(locales.HarnesscfgOpenEntry(locales.HarnesscfgPlugins())) },
			answer: func(item string) any { return []coreapi.Plugin{{Name: item}} }},
		{name: "Sidecar", harness: sessionproto.HarnessAgy, method: "config.sidecars.list",
			open:   func(f *fixture) { f.press(locales.HarnesscfgOpenEntry(locales.HarnesscfgAgySidecars())) },
			answer: func(item string) any { return []coreapi.AgySidecar{{ID: item, DisplayName: item}} }},
	} {
		t.Run(c.name, func(t *testing.T) {
			f := newMemFixture(t, Options{Harness: c.harness})
			item := "fresh" // 读取结果：测试在执行前一次读取前换成 stale，当作它在早先的时刻读到的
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

func TestSaveAfterLeavingDocumentIsNotApplied(t *testing.T) {
	f := newFixture(t, Options{Harness: sessionproto.HarnessAgy})
	f.serve.Write(t, ".gemini/config/rules/AGENTS.md", "原文")
	f.press(locales.HarnesscfgOpenEntry(locales.HarnesscfgRules()))
	f.press(locales.HarnesscfgOpenEntry("AGENTS.md"))
	f.press("编辑")
	f.typeInto("AGENTS.md", "，再加一句")
	q := f.queued()
	f.click(locales.CommonSave())
	save := take(t, q)
	f.press(locales.WidgetBack())
	f.click(locales.HarnesscfgDiscard())
	f.press(locales.HarnesscfgOpenEntry("AGENTS.md"))
	f.drain(q)
	f.see("原文")
	save()
	f.drain(q)
	if got := f.serve.Read(".gemini/config/rules/AGENTS.md"); got != "原文，再加一句" {
		t.Fatalf("AGENTS.md %q", got)
	}
	if f.tt.HasText(locales.HarnesscfgDocumentUnsaved()) {
		t.Errorf("前一次打开时的保存结果写进了这一次的页面：%q", f.tt.Texts())
	}
}

func TestLateHooksReadAfterAddIsDropped(t *testing.T) {
	a := &fakeAgy{}
	f := newAgyFixture(t, a)
	q := f.queued()
	f.press(locales.HarnesscfgOpenEntry(locales.HarnesscfgHooks()))
	read := take(t, q)
	f.click(locales.HarnesscfgHookAdd())
	f.typeInto(locales.HarnesscfgHookFieldName(), "notify")
	f.typeInto(locales.HarnesscfgHookFieldCommand(), "notify-send done")
	f.click(locales.CommonSave())
	f.drain(q)
	f.see("notify")
	a.hooks = nil // 读取发起在新建之前，读到的是新建前的空清单
	read()
	f.drain(q)
	f.see("notify")
}

func TestLateBack(t *testing.T) {
	t.Run("saveAgent", func(t *testing.T) {
		f := newFixture(t, Options{Harness: sessionproto.HarnessAgy})
		f.serve.Write(t, ".gemini/config/agents/fast.md", "---\nname: fast\ndescription: 快速检查\n---\n快一点\n")
		f.press(locales.HarnesscfgOpenEntry(locales.HarnesscfgSubagents()))
		f.press(locales.HarnesscfgOpenEntry("fast"))
		f.typeInto(locales.HarnesscfgAgentPrompt(), "，再快点")
		q := f.queued()
		f.click(locales.CommonSave())
		save := take(t, q)
		f.press(locales.WidgetBack())
		f.click(locales.HarnesscfgDiscard())
		if got := f.page.top(); got != viewAgents {
			t.Fatalf("返回后应在子代理列表，实际 %v", got)
		}
		save()
		f.drain(q)
		if got := f.page.top(); got != viewAgents {
			t.Fatalf("晚到的保存回调退错了页，当前 %v", got)
		}
	})

	t.Run("delAgent", func(t *testing.T) {
		f := newFixture(t, Options{Harness: sessionproto.HarnessAgy})
		f.serve.Write(t, ".gemini/config/agents/fast.md", "---\nname: fast\ndescription: 快速检查\n---\n快一点\n")
		f.press(locales.HarnesscfgOpenEntry(locales.HarnesscfgSubagents()))
		f.press(locales.HarnesscfgOpenEntry("fast"))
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

	t.Run("delRule", func(t *testing.T) {
		f := newMemFixture(t, Options{Harness: sessionproto.HarnessAgy})
		f.script(func(method string, _ map[string]any) (any, bool, error) {
			switch method {
			case "config.memory.read":
				return coreapi.Memory{
					Instructions: coreapi.ConfigFile{Path: "/h/AGENTS.md"},
					Index:        &coreapi.ConfigFile{Path: "/w/AGENTS.md"},
					Files:        []coreapi.MemoryEntry{{Path: "/h/note.md", FileName: "note.md", Name: "笔记"}},
				}, true, nil
			case "config.memory.readFile":
				return coreapi.Document{Content: "内容", Exists: true, SHA: "sha1"}, true, nil
			case "config.memory.delete":
				return map[string]any{}, true, nil
			}
			return nil, false, nil
		})
		f.press(locales.HarnesscfgOpenEntry(locales.HarnesscfgRules()))
		f.press(locales.HarnesscfgOpenEntry("笔记"))
		q := f.queued()
		f.click(locales.CommonDelete())
		f.clickButtonN(locales.CommonDelete(), 0)
		del := take(t, q)
		f.press(locales.WidgetBack())
		if got := f.page.top(); got != viewRules {
			t.Fatalf("返回后应在规则与指令列表，实际 %v", got)
		}
		del()
		f.drain(q)
		if got := f.page.top(); got != viewRules {
			t.Fatalf("晚到的删规则回调退错了页，当前 %v", got)
		}
	})

	t.Run("delMcp", func(t *testing.T) {
		f := newMemFixture(t, Options{Harness: sessionproto.HarnessAgy})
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
		f.press(locales.HarnesscfgOpenEntry(locales.HarnesscfgMcpServers()))
		f.press(locales.HarnesscfgOpenEntry("alpha"))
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

func TestIdleTimeoutDisabledWhileSaving(t *testing.T) {
	f := newMemFixture(t, Options{Harness: sessionproto.HarnessAgy})
	f.script(func(method string, params map[string]any) (any, bool, error) {
		if method == "system.set_settings" {
			return map[string]any{
				"default_harness": sessionproto.HarnessAgy,
				"auto_title":      true,
				"idle_minutes":    params["idle_minutes"],
			}, true, nil
		}
		return nil, false, nil
	})
	q := f.queued()
	f.pick(locales.HarnesscfgIdleTimeout(), idleLabel(30))
	save := take(t, q)
	if !f.controlDisabled(locales.HarnesscfgIdleTimeout()) {
		t.Fatal("闲置超时保存期间应置灰")
	}
	save()
	f.refresh()
	if f.controlDisabled(locales.HarnesscfgIdleTimeout()) {
		t.Fatal("闲置超时保存完成后应恢复可用")
	}
	if f.host.coreSettings == nil || f.host.coreSettings.IdleMinutes != 30 {
		t.Fatalf("保存后 coreSettings = %+v, want IdleMinutes=30", f.host.coreSettings)
	}
}

func TestSkillsDisabledWhileWorking(t *testing.T) {
	f := newMemFixture(t, Options{Harness: sessionproto.HarnessCodex})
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
	f.press(locales.HarnesscfgOpenEntry("Skills"))
	q := f.queued()
	f.press(locales.HarnesscfgEnableItem("tidy"))
	toggle := take(t, q)
	if sw, ok := f.tt.AccessByRole(ui.RoleSwitch, locales.HarnesscfgEnableItem("tidy")); !ok || !sw.Disabled {
		t.Fatalf("切换期间开关应置灰：ok=%v disabled=%v", ok, sw.Disabled)
	}
	if delBtn, ok := f.tt.AccessByRole(ui.RoleButton, locales.HarnesscfgDeleteItem("tidy")); !ok || !delBtn.Disabled {
		t.Fatalf("切换期间删除按钮应置灰：ok=%v disabled=%v", ok, delBtn.Disabled)
	}
	toggle()
	f.drain(q)
	if sw, ok := f.tt.AccessByRole(ui.RoleSwitch, locales.HarnesscfgEnableItem("tidy")); !ok || sw.Disabled {
		t.Fatalf("切换完成后开关应恢复可用：ok=%v disabled=%v", ok, sw.Disabled)
	}

	f.press(locales.HarnesscfgDeleteItem("tidy"))
	f.clickButtonN(locales.CommonDelete(), 0)
	del := take(t, q)
	if delBtn, ok := f.tt.AccessByRole(ui.RoleButton, locales.HarnesscfgDeleteItem("tidy")); !ok || !delBtn.Disabled {
		t.Fatalf("删除期间删除按钮应置灰：ok=%v disabled=%v", ok, delBtn.Disabled)
	}
	del()
	f.drain(q)
	if f.page.skills.working {
		t.Fatal("删除完成后 working 应清零")
	}
}
