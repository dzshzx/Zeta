package harnesscfg

import (
	"errors"
	"testing"

	"github.com/dzshzx/Zeta/client/hostlink"
	"github.com/dzshzx/Zeta/helper/coreapi"
	"github.com/dzshzx/Zeta/helper/sessionproto"
	"github.com/dzshzx/Zeta/windows/internal/locales"
	"github.com/dzshzx/Zeta/windows/internal/ui/uitest"
	"github.com/egoist/mygo/ui"
)

func TestAddCommandServer(t *testing.T) {
	f := newFixture(t, Options{Harness: sessionproto.HarnessAgy})
	var sent []map[string]any
	f.script(func(method string, params map[string]any) (any, bool, error) {
		if method == "config.mcp.addStdio" {
			sent = append(sent, params)
		}
		return nil, false, nil // 照常交给 serve
	})
	f.press(locales.HarnesscfgOpenEntry(locales.HarnesscfgMcpServers()))
	f.click(locales.HarnesscfgMcpAdd())
	f.pick(locales.HarnesscfgMcpType(), locales.HarnesscfgMcpTypeCommand())
	f.typeInto(locales.HarnesscfgName(), "files")
	f.click(locales.CommonAdd())
	f.see(locales.HarnesscfgMcpCommandMissing())
	if len(sent) != 0 {
		t.Fatalf("命令为空时不应发给核心：%v", sent)
	}

	f.typeInto(locales.HarnesscfgMcpTypeCommand(), "  /opt/mcp/files  ")
	f.typeInto(locales.HarnesscfgMcpArgs(), `--root "/home/me/my docs" -v ''`)
	f.typeInto(locales.HarnesscfgMcpEnv(), "TOKEN=abc=def\nnot valid")
	f.click(locales.CommonAdd())
	f.see("环境变量每行一条，格式为 KEY=VALUE")
	if len(sent) != 1 {
		t.Fatalf("环境变量校验应交给核心，实际发送 %d 次", len(sent))
	}

	f.press(locales.HarnesscfgMcpEnv())
	f.tt.Key(ui.Cmd, ui.KeyA)
	f.tt.Type("TOKEN=abc=def\n\n  DEBUG=1  ")
	f.click(locales.CommonAdd())
	if len(sent) != 2 {
		t.Fatalf("发给核心的：%v", sent)
	}
	got := sent[1]
	if got["name"] != "files" || got["command"] != "/opt/mcp/files" {
		t.Errorf("名字、命令：%v", got)
	}
	if got["argsText"] != `--root "/home/me/my docs" -v ''` || got["args"] != nil {
		t.Errorf("参数应原样走 argsText：%v", got)
	}
	if got["envText"] != "TOKEN=abc=def\n\n  DEBUG=1  " || got["env"] != nil {
		t.Errorf("环境变量应原样走 envText：%v", got)
	}
	f.see("files", "/opt/mcp/files --root /home/me/my docs -v")
}

func TestLoadFailuresAreShown(t *testing.T) {
	f := newFixture(t, Options{Harness: sessionproto.HarnessAgy})
	failDefaults := true
	failMcp := true
	f.script(func(method string, _ map[string]any) (any, bool, error) {
		switch method {
		case "config.defaults.read":
			if failDefaults {
				return nil, true, &hostlink.ReplyError{Message: "设备上的 settings.json 读不出来"}
			}
		case "config.mcp.list":
			if failMcp {
				return nil, true, errors.New("agy mcp list 退出码 1")
			}
		}
		return nil, false, nil
	})
	f.page.RefreshDefaults()
	f.refresh()
	f.see(locales.HarnesscfgNotRead("Antigravity"), "设备上的 settings.json 读不出来", locales.CommonRetry())
	failDefaults = false
	f.click(locales.CommonRetry())
	f.refresh()
	if f.tt.HasText("设备上的 settings.json 读不出来") {
		t.Errorf("默认值重试成功后还显示错误：%q", f.tt.Texts())
	}
	f.see(locales.HarnesscfgDefaultModel(), locales.HarnesscfgDefaultModeShort())
	f.press(locales.HarnesscfgOpenEntry(locales.HarnesscfgMcpServers()))
	f.see(locales.HarnesscfgMcpLoadFailed(), "agy mcp list 退出码 1", locales.CommonRetry())
	failMcp = false
	f.click(locales.CommonRetry())
	f.refresh()
	if f.tt.HasText("agy mcp list 退出码 1") {
		t.Errorf("重试成功后还显示错误：%q", f.tt.Texts())
	}
}

func TestChangeFailureIsShown(t *testing.T) {
	f := newFixture(t, Options{Harness: sessionproto.HarnessAgy})
	f.script(func(method string, _ map[string]any) (any, bool, error) {
		if method == "config.permissions.setTool" {
			return nil, true, errors.New("settings.json 不是合法的 JSON")
		}
		return nil, false, nil
	})
	f.press("打开工具权限")
	before := f.dropdownValue("command")
	f.pick("command", "拒绝")
	f.see(locales.HarnesscfgChangeFailed(), "settings.json 不是合法的 JSON")
	f.click(locales.HarnesscfgOK())
	if got := f.dropdownValue("command"); got != before {
		t.Errorf("改不成以后 command 是 %q，原来是 %q", got, before)
	}
}

func TestMcpStatePrefersServerTerminalState(t *testing.T) {
	m := &mcpState{
		status: &coreapi.McpStatus{
			Servers: map[string]coreapi.McpState{
				"user/dup": {State: "connected"},
			},
		},
	}
	got := m.stateOf(coreapi.McpServer{
		Name:       "dup",
		Scope:      "user",
		ShadowedBy: "local",
		State:      &coreapi.McpState{State: "shadowed", Issue: "已被本地配置中的同名服务器覆盖"},
	})
	if got == nil || got.State != "shadowed" || got.Issue != "已被本地配置中的同名服务器覆盖" {
		t.Fatalf("stateOf = %+v", got)
	}
}

func TestPermissionsExpectedVersionAndBulkSummary(t *testing.T) {
	f := newMemFixture(t, Options{Harness: sessionproto.HarnessAgy})
	var gotVersion string
	f.script(func(method string, params map[string]any) (any, bool, error) {
		switch method {
		case "config.permissions.read":
			return coreapi.Permissions{
				Version: "perm-v1",
				Builtin: []coreapi.ToolView{{Name: "command", Label: "执行命令", Rule: "command(*)"}},
				BuiltinBulk: coreapi.BulkPair{
					Enable: coreapi.BulkChange{
						Add:     []coreapi.Rule{{Behavior: coreapi.Allow, Text: "command(*)"}},
						Summary: "核心摘要：将允许 command(*)",
					},
				},
			}, true, nil
		case "config.permissions.bulk":
			gotVersion, _ = params["expectedVersion"].(string)
			return coreapi.Permissions{
				Version: "perm-v2",
				Builtin: []coreapi.ToolView{{Name: "command", Label: "执行命令", Rule: "command(*)", Own: coreapi.Allow}},
			}, true, nil
		}
		return nil, false, nil
	})
	f.press(locales.HarnesscfgOpenEntry(locales.HarnesscfgPermissions()))
	f.press(locales.HarnesscfgPermEnableAllBuiltin())
	f.see("核心摘要：将允许 command(*)")
	f.click(locales.HarnesscfgPermEnableAll())
	if gotVersion != "perm-v1" {
		t.Fatalf("expectedVersion = %q, want perm-v1", gotVersion)
	}
	if f.page.perm.data == nil || f.page.perm.data.Version != "perm-v2" {
		t.Fatalf("保存后版本未更新：%+v", f.page.perm.data)
	}
}

func TestAutoTitleUpdatesOnTheUIThread(t *testing.T) {
	f := newMemFixture(t, Options{Harness: sessionproto.HarnessAgy})
	f.script(func(method string, params map[string]any) (any, bool, error) {
		if method == "system.set_settings" {
			autoTitle, _ := params["auto_title"].(bool)
			return sessionproto.CoreSettings{
				DefaultHarness: sessionproto.HarnessAgy,
				AutoTitle:      autoTitle,
				AutoTitleSet:   true,
				IdleMinutes:    10,
			}, true, nil
		}
		return nil, false, nil
	})
	var background, posted []func()
	run := func(fn func()) { background = append(background, fn) }
	post := func(fn func()) { posted = append(posted, fn) }
	f.page.opts.Run, f.page.opts.Post = run, post
	f.host.run, f.host.post = run, post
	f.press(locales.HarnesscfgAutoTitle())
	if len(background) != 1 {
		t.Fatalf("应有 1 件后台的事，实际 %d", len(background))
	}
	for _, fn := range background {
		fn()
	}
	csBefore, _ := f.host.currentCoreSettings()
	if !csBefore.AutoTitle {
		t.Fatal("后台线程不应直接改界面状态")
	}
	for _, fn := range posted {
		fn()
	}
	f.refresh()
	cs, _ := f.host.currentCoreSettings()
	if cs.AutoTitle {
		t.Fatalf("回到界面线程后自动标题应已关：%v", cs.AutoTitle)
	}
}

func TestNextSuggestionUpdatesOnTheUIThread(t *testing.T) {
	f := newMemFixture(t, Options{Harness: sessionproto.HarnessAgy})
	f.script(func(method string, params map[string]any) (any, bool, error) {
		if method == "system.set_settings" {
			nextSuggestion, _ := params["next_suggestion"].(bool)
			return sessionproto.CoreSettings{
				DefaultHarness:    sessionproto.HarnessAgy,
				AutoTitle:         true,
				AutoTitleSet:      true,
				NextSuggestion:    nextSuggestion,
				NextSuggestionSet: true,
				IdleMinutes:       10,
			}, true, nil
		}
		return nil, false, nil
	})
	var background, posted []func()
	run := func(fn func()) { background = append(background, fn) }
	post := func(fn func()) { posted = append(posted, fn) }
	f.page.opts.Run, f.page.opts.Post = run, post
	f.host.run, f.host.post = run, post
	f.press(locales.HarnesscfgNextSuggestion())
	if len(background) != 1 {
		t.Fatalf("应有 1 件后台的事，实际 %d", len(background))
	}
	for _, fn := range background {
		fn()
	}
	csBefore, _ := f.host.currentCoreSettings()
	if !csBefore.NextSuggestion {
		t.Fatal("后台线程不应直接改界面状态")
	}
	for _, fn := range posted {
		fn()
	}
	f.refresh()
	cs, _ := f.host.currentCoreSettings()
	if cs.NextSuggestion {
		t.Fatalf("回到界面线程后下一句建议应已关：%v", cs.NextSuggestion)
	}
}

func TestAddCommandServerCompactWindow(t *testing.T) {
	f := newFixture(t, Options{Harness: sessionproto.HarnessAgy})
	f.press(locales.HarnesscfgOpenEntry(locales.HarnesscfgMcpServers()))
	f.click(locales.HarnesscfgMcpAdd())
	f.pick(locales.HarnesscfgMcpType(), locales.HarnesscfgMcpTypeCommand())
	f.typeInto(locales.HarnesscfgMcpEnv(), "A=1\nB=2\nC=3\nD=4\nE=5")
	f.tt.SetTitleBar(uitest.WindowTitleBar)
	f.tt.Resize(720, 480)
	uitest.CheckDialogButtons(t, f.tt, locales.CommonAdd(), locales.CommonCancel())
	area, ok := f.tt.AccessByRole(ui.RoleScroll, "")
	if !ok {
		t.Fatal("没有可滚动的添加服务器表单")
	}
	f.tt.Scroll(area.Bounds.Center(), 0, 1000)
	env, ok := f.tt.Find(locales.HarnesscfgMcpEnv())
	if !ok || !area.Bounds.Contains(env.Center()) {
		t.Fatalf("滚到底后看不到环境变量：输入框 %v，滚动区 %v", env, area.Bounds)
	}
	f.click(locales.CommonCancel())
}
