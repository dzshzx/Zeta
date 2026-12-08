package claudecfg

import (
	"errors"
	"testing"

	"github.com/dzshzx/Zeta/client/hostlink"
	"github.com/dzshzx/Zeta/helper/coreapi"
	"github.com/dzshzx/Zeta/windows/internal/locales"
	"github.com/egoist/mygo/ui"
)

// 按命令方式添加 MCP 服务器：没填命令时本地即时提示不发核心；格式错的环境变量由核心返回本地化报错；
// 填好后直接发原始 argsText/envText 交由核心解析校验，加好后出现在列表里。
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

// 核心读不到时说出来：新对话默认初次失败原地显示错误与重试按钮，点重试恢复，MCP 服务器页同理。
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
	f.tt.Frame()
	f.see(locales.ClaudecfgNotRead("Claude Code"), "设备上的 settings.json 读不出来", locales.CommonRetry())
	failDefaults = false
	f.click(locales.CommonRetry())
	f.tt.Frame()
	if f.tt.HasText("设备上的 settings.json 读不出来") {
		t.Errorf("默认值重试成功后还显示错误：%q", f.tt.Texts())
	}
	f.see(locales.ClaudecfgDefaultModel(), locales.ClaudecfgDefaultEffort())
	f.press(locales.ClaudecfgOpenEntry(locales.ClaudecfgMcpServers()))
	f.see(locales.ClaudecfgMcpLoadFailed(), "claude mcp list 退出码 1", locales.CommonRetry())
	failMcp = false
	f.click(locales.CommonRetry())
	f.tt.Frame()
	if f.tt.HasText("claude mcp list 退出码 1") {
		t.Errorf("重试成功后还显示错误：%q", f.tt.Texts())
	}
}

// 核心改不成时弹出修改失败和原因，下拉留在原来那一项。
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

// MCP 服务器列表与详情直接使用核心下发的终态 State（含 shadowed 与本地化 Issue），不再按 ShadowedBy 拼接。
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

// 工具权限写入带上当前快照的 ExpectedVersion；批量操作确认弹窗直接使用核心生成的 Summary。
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

// RefreshDefaults 将远端 autoCompactEnabled 同步到本地；切换自动压缩在远端失败时弹错且不修改本地偏好。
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
	f.tt.Frame()
	if f.page.opts.Device.AutoCompact() {
		t.Fatal("RefreshDefaults 应把远端 autoCompactEnabled=false 同步到本地")
	}

	f.press(locales.ClaudecfgAutoCompact())
	f.see(locales.ClaudecfgChangeFailed(), "settings.json 只读")
	f.click(locales.ClaudecfgOK())
	if f.page.opts.Device.AutoCompact() {
		t.Fatal("远端同步失败时不应改写本地 autoCompact")
	}

	failSync = false
	f.press(locales.ClaudecfgAutoCompact())
	if !f.page.opts.Device.AutoCompact() {
		t.Fatal("远端同步成功后本地 autoCompact 应变为 true")
	}
}

// 切换自动压缩时后台只改远端，本机这项设置回到界面线程才写：本机这几项（自动压缩、压缩时机、自动标题）存在同一串里，
// 读改写整串，后台写会和界面线程上改自动标题交错，丢掉其中一项。
func TestAutoCompactWritesLocalOnTheUIThread(t *testing.T) {
	f := newMemFixture(t, Options{})
	f.script(func(method string, params map[string]any) (any, bool, error) {
		if method == "config.defaults.setAutoCompact" {
			on, _ := params["value"].(bool)
			return coreapi.Defaults{AutoCompactEnabled: &on}, true, nil
		}
		return nil, false, nil
	})
	var background, posted []func()
	f.page.opts.Run = func(fn func()) { background = append(background, fn) }
	f.page.opts.Post = func(fn func()) { posted = append(posted, fn) }
	if !f.page.opts.Device.AutoCompact() {
		t.Fatal("自动压缩默认应开着")
	}
	f.press(locales.ClaudecfgAutoCompact())
	f.press(locales.ClaudecfgAutoTitle()) // 后台在改时，界面上关掉自动标题
	if len(background) != 1 {
		t.Fatalf("应有 1 件后台的事，实际 %d", len(background))
	}
	background[0]()
	if !f.page.opts.Device.AutoCompact() {
		t.Fatal("后台线程不应写本机设置")
	}
	for _, fn := range posted {
		fn()
	}
	f.tt.Frame()
	if f.page.opts.Device.AutoCompact() || f.page.opts.Device.AutoTitle() {
		t.Fatalf("回到界面线程后：自动压缩 %v，自动标题 %v，都应已关", f.page.opts.Device.AutoCompact(), f.page.opts.Device.AutoTitle())
	}
}
