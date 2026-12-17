package claudecfg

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
	f := newFixture(t, Options{})
	var sent []map[string]any
	f.script(func(method string, params map[string]any) (any, bool, error) {
		if method == "config.mcp.addStdio" {
			sent = append(sent, params)
		}
		return nil, false, nil // 照常交给 serve
	})
	f.press(locales.ClaudecfgOpenEntry(locales.ClaudecfgMcpServers()))
	f.click(locales.ClaudecfgMcpAdd())
	f.pick(locales.ClaudecfgMcpType(), locales.ClaudecfgMcpTypeCommand())
	f.typeInto(locales.ClaudecfgName(), "files")
	f.click(locales.CommonAdd())
	f.see(locales.ClaudecfgMcpCommandMissing())
	if len(sent) != 0 {
		t.Fatalf("命令为空时不应发给核心：%v", sent)
	}

	f.typeInto(locales.ClaudecfgMcpTypeCommand(), "  /opt/mcp/files  ")
	f.typeInto(locales.ClaudecfgMcpArgs(), `--root "/home/me/my docs" -v ''`)
	f.typeInto(locales.ClaudecfgMcpEnv(), "TOKEN=abc=def\nnot valid")
	f.click(locales.CommonAdd())
	f.see("环境变量每行一条，格式为 KEY=VALUE")
	if len(sent) != 1 {
		t.Fatalf("环境变量校验应交给核心，实际发送 %d 次", len(sent))
	}

	f.press(locales.ClaudecfgMcpEnv())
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
	f := newFixture(t, Options{})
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
				return nil, true, errors.New("claude mcp list 退出码 1")
			}
		}
		return nil, false, nil
	})
	f.page.RefreshDefaults()
	f.refresh()
	f.see(locales.ClaudecfgNotRead("Claude Code"), "设备上的 settings.json 读不出来", locales.CommonRetry())
	failDefaults = false
	f.click(locales.CommonRetry())
	f.refresh()
	if f.tt.HasText("设备上的 settings.json 读不出来") {
		t.Errorf("默认值重试成功后还显示错误：%q", f.tt.Texts())
	}
	f.see(locales.ClaudecfgDefaultModel(), locales.ClaudecfgDefaultEffort())
	f.press(locales.ClaudecfgOpenEntry(locales.ClaudecfgMcpServers()))
	f.see(locales.ClaudecfgMcpLoadFailed(), "claude mcp list 退出码 1", locales.CommonRetry())
	failMcp = false
	f.click(locales.CommonRetry())
	f.refresh()
	if f.tt.HasText("claude mcp list 退出码 1") {
		t.Errorf("重试成功后还显示错误：%q", f.tt.Texts())
	}
}

func TestChangeFailureIsShown(t *testing.T) {
	f := newFixture(t, Options{})
	f.script(func(method string, _ map[string]any) (any, bool, error) {
		if method == "config.permissions.setTool" {
			return nil, true, errors.New("settings.json 不是合法的 JSON")
		}
		return nil, false, nil
	})
	f.press("打开工具权限")
	before := f.dropdownValue("Bash")
	f.pick("Bash", "拒绝")
	f.see(locales.ClaudecfgChangeFailed(), "settings.json 不是合法的 JSON")
	f.click(locales.ClaudecfgOK())
	if got := f.dropdownValue("Bash"); got != before {
		t.Errorf("改不成以后 Bash 是 %q，原来是 %q", got, before)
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
	f := newMemFixture(t, Options{})
	var gotVersion string
	f.script(func(method string, params map[string]any) (any, bool, error) {
		switch method {
		case "config.permissions.read":
			return coreapi.Permissions{
				Version: "perm-v1",
				Builtin: []coreapi.ToolView{{Name: "Bash", Label: "执行命令", Rule: "Bash"}},
				BuiltinBulk: coreapi.BulkPair{
					Enable: coreapi.BulkChange{
						Add:     []coreapi.Rule{{Behavior: coreapi.Allow, Text: "Bash"}},
						Summary: "核心摘要：将允许 Bash",
					},
				},
			}, true, nil
		case "config.permissions.bulk":
			gotVersion, _ = params["expectedVersion"].(string)
			return coreapi.Permissions{
				Version: "perm-v2",
				Builtin: []coreapi.ToolView{{Name: "Bash", Label: "执行命令", Rule: "Bash", Own: coreapi.Allow}},
			}, true, nil
		}
		return nil, false, nil
	})
	f.press(locales.ClaudecfgOpenEntry(locales.ClaudecfgPermissions()))
	f.press(locales.ClaudecfgPermEnableAllBuiltin())
	f.see("核心摘要：将允许 Bash")
	f.click(locales.ClaudecfgPermEnableAll())
	if gotVersion != "perm-v1" {
		t.Fatalf("expectedVersion = %q, want perm-v1", gotVersion)
	}
	if f.page.perm.data == nil || f.page.perm.data.Version != "perm-v2" {
		t.Fatalf("保存后版本未更新：%+v", f.page.perm.data)
	}
}

func TestAutoCompactSyncAndRollbackOnFailure(t *testing.T) {
	f := newMemFixture(t, Options{})
	remoteOff := false
	failSync := true
	f.script(func(method string, _ map[string]any) (any, bool, error) {
		switch method {
		case "config.defaults.read":
			return coreapi.Defaults{AutoCompactEnabled: &remoteOff}, true, nil
		case "config.defaults.setAutoCompact":
			if failSync {
				return nil, true, errors.New("settings.json 只读")
			}
			on := true
			return coreapi.Defaults{AutoCompactEnabled: &on}, true, nil
		}
		return nil, false, nil
	})

	f.page.RefreshDefaults()
	f.refresh()
	if f.page.defaults == nil || f.page.defaults.AutoCompactEnabled == nil || *f.page.defaults.AutoCompactEnabled {
		t.Fatalf("RefreshDefaults 应读取远端 autoCompactEnabled=false：%+v", f.page.defaults)
	}

	f.press(locales.ClaudecfgAutoCompact())
	f.see(locales.ClaudecfgChangeFailed(), "settings.json 只读")
	f.click(locales.ClaudecfgOK())
	if f.page.defaults == nil || f.page.defaults.AutoCompactEnabled == nil || *f.page.defaults.AutoCompactEnabled {
		t.Fatal("远端同步失败时不应改写 autoCompact 状态")
	}

	failSync = false
	f.press(locales.ClaudecfgAutoCompact())
	if f.page.defaults == nil || f.page.defaults.AutoCompactEnabled == nil || !*f.page.defaults.AutoCompactEnabled {
		t.Fatal("远端同步成功后 autoCompact 应变为 true")
	}
}

func TestAutoCompactAndAutoTitleUpdateOnTheUIThread(t *testing.T) {
	f := newMemFixture(t, Options{})
	f.script(func(method string, params map[string]any) (any, bool, error) {
		switch method {
		case "config.defaults.setAutoCompact":
			on, _ := params["value"].(bool)
			return coreapi.Defaults{AutoCompactEnabled: &on}, true, nil
		case "system.set_settings":
			autoTitle, _ := params["auto_title"].(bool)
			return sessionproto.CoreSettings{
				DefaultHarness: sessionproto.HarnessClaude,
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
	if f.page.defaults == nil || (f.page.defaults.AutoCompactEnabled != nil && !*f.page.defaults.AutoCompactEnabled) {
		t.Fatal("自动压缩默认应开着")
	}
	f.press(locales.ClaudecfgAutoCompact())
	f.press(locales.ClaudecfgAutoTitle())
	if len(background) != 2 {
		t.Fatalf("应有 2 件后台的事，实际 %d", len(background))
	}
	for _, fn := range background {
		fn()
	}
	if f.page.defaults.AutoCompactEnabled != nil && !*f.page.defaults.AutoCompactEnabled {
		t.Fatal("后台线程不应直接改界面状态")
	}
	for _, fn := range posted {
		fn()
	}
	f.refresh()
	cs, _ := f.host.currentCoreSettings()
	if f.page.defaults.AutoCompactEnabled == nil || *f.page.defaults.AutoCompactEnabled || cs.AutoTitle {
		t.Fatalf("回到界面线程后：自动压缩 %v，自动标题 %v，都应已关", f.page.defaults.AutoCompactEnabled, cs.AutoTitle)
	}
}

func TestAddCommandServerCompactWindow(t *testing.T) {
	f := newFixture(t, Options{})
	f.press(locales.ClaudecfgOpenEntry(locales.ClaudecfgMcpServers()))
	f.click(locales.ClaudecfgMcpAdd())
	f.pick(locales.ClaudecfgMcpType(), locales.ClaudecfgMcpTypeCommand())
	f.typeInto(locales.ClaudecfgMcpEnv(), "A=1\nB=2\nC=3\nD=4\nE=5")
	f.tt.SetTitleBar(uitest.WindowTitleBar)
	f.tt.Resize(720, 480)
	uitest.CheckDialogButtons(t, f.tt, locales.CommonAdd(), locales.CommonCancel())
	area, ok := f.tt.AccessByRole(ui.RoleScroll, "")
	if !ok {
		t.Fatal("没有可滚动的添加服务器表单")
	}
	f.tt.Scroll(area.Bounds.Center(), 0, 1000)
	env, ok := f.tt.Find(locales.ClaudecfgMcpEnv())
	if !ok || !area.Bounds.Contains(env.Center()) {
		t.Fatalf("滚到底后看不到环境变量：输入框 %v，滚动区 %v", env, area.Bounds)
	}
	f.click(locales.CommonCancel())
}
