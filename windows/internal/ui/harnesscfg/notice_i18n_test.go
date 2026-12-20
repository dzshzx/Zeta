package harnesscfg

import (
	"errors"
	"testing"

	"github.com/dzshzx/Zeta/helper/coreapi"
	corelocales "github.com/dzshzx/Zeta/helper/locales"
	"github.com/dzshzx/Zeta/helper/sessionproto"
	clientlocales "github.com/dzshzx/Zeta/hub/locales"
	"github.com/dzshzx/Zeta/windows/internal/locales"
	"github.com/dzshzx/Zeta/windows/internal/ui/uitest/tester"
)

func TestNoticeDialogUpdatesOnLocaleChange(t *testing.T) {
	f := newMemFixture(t, Options{Harness: sessionproto.HarnessAgy})
	t.Cleanup(func() { f.tt.SetLocale("") })

	errLocalized := clientlocales.Err(corelocales.ErrConvClosed)
	f.script(func(method string, _ map[string]any) (any, bool, error) {
		switch method {
		case "config.permissions.read":
			return coreapi.Permissions{
				Version: "v1",
				Builtin: []coreapi.ToolView{{Name: "command", Label: "command", Rule: "command(*)"}},
			}, true, nil
		case "config.permissions.setTool":
			return nil, true, errLocalized
		case "config.peer_mcp.status":
			return coreapi.PeerMcpStatus{
				BinaryReady: true,
				Harnesses:   []coreapi.PeerMcpHarnessStatus{{CLIInstalled: true}},
			}, true, nil
		case "config.peer_mcp.install":
			return nil, true, errLocalized
		case "config.skills.list":
			return coreapi.Skills{
				User: []coreapi.Skill{{Name: "demo-skill", Valid: true}},
			}, true, nil
		}
		return nil, false, nil
	})

	f.tt.SetLocale("zh-Hans")
	f.refresh()

	zh := locales.In("zh-Hans")
	en := locales.In("en")
	coreZh := corelocales.In("zh-Hans")
	coreEn := corelocales.In("en")

	// 1. Page.notice 错误弹窗在打开状态下切换语言，标题、正文与按钮即时更新。
	f.press(zh.HarnesscfgOpenEntry(zh.HarnesscfgPermissions()))
	f.pick("command", zh.HarnesscfgBehaviorDeny())
	f.see(zh.HarnesscfgChangeFailed(), coreZh.ErrConvClosed(), zh.HarnesscfgOK())

	f.tt.SetLocale("en")
	f.tt.Frame()
	f.see(en.HarnesscfgChangeFailed(), coreEn.ErrConvClosed(), en.HarnesscfgOK())
	if f.tt.HasText(zh.HarnesscfgChangeFailed()) || f.tt.HasText(coreZh.ErrConvClosed()) {
		t.Fatalf("切到英文后 Page 错误弹窗仍保留中文：%q", f.tt.Texts())
	}

	f.tt.SetLocale("zh-Hans")
	f.tt.Frame()
	f.see(zh.HarnesscfgChangeFailed(), coreZh.ErrConvClosed(), zh.HarnesscfgOK())
	f.click(zh.HarnesscfgOK())

	// 2. Page.notice 非错误提示弹窗（func() string）在打开状态下切换语言即时更新。
	f.page.say(locales.HarnesscfgSkillInstalled, func() string { return locales.HarnesscfgSkillInstalledMessage("demo-skill") })
	f.refresh()
	f.see(zh.HarnesscfgSkillInstalled(), zh.HarnesscfgSkillInstalledMessage("demo-skill"), zh.HarnesscfgOK())

	f.tt.SetLocale("en")
	f.tt.Frame()
	f.see(en.HarnesscfgSkillInstalled(), en.HarnesscfgSkillInstalledMessage("demo-skill"), en.HarnesscfgOK())
	if f.tt.HasText(zh.HarnesscfgSkillInstalled()) {
		t.Fatalf("切到英文后 Page 提示弹窗仍保留中文：%q", f.tt.Texts())
	}
	f.click(en.HarnesscfgOK())

	// 3. Skills 详情弹窗（skills.showing）在打开状态下切换语言即时更新。
	f.page.back()
	f.refresh()
	f.press(en.HarnesscfgOpenEntry("Skills"))
	f.click(en.HarnesscfgSkillDetailsOf("demo-skill"))
	f.see("demo-skill", en.HarnesscfgSkillNoDescription(), en.CommonClose())

	f.tt.SetLocale("zh-Hans")
	f.tt.Frame()
	f.see("demo-skill", zh.HarnesscfgSkillNoDescription(), zh.CommonClose())
	if f.tt.HasText(en.HarnesscfgSkillNoDescription()) {
		t.Fatalf("切到中文后 Skill 详情弹窗仍保留英文：%q", f.tt.Texts())
	}
	f.click(zh.CommonClose())

	// 4. Host.notice 错误弹窗在打开状态下切换语言即时更新。
	f.page.back()
	f.host.Load()
	f.refresh()
	tester.Post(f.tt, func() { f.host.applyPeerMcp(true) })
	f.refresh()
	f.see(zh.HarnesscfgChangeFailed(), coreZh.ErrConvClosed(), zh.HarnesscfgOK())

	f.tt.SetLocale("en")
	f.tt.Frame()
	f.see(en.HarnesscfgChangeFailed(), coreEn.ErrConvClosed(), en.HarnesscfgOK())
	if f.tt.HasText(zh.HarnesscfgChangeFailed()) || f.tt.HasText(coreZh.ErrConvClosed()) {
		t.Fatalf("切到英文后 Host 错误弹窗仍保留中文：%q", f.tt.Texts())
	}
	f.click(en.HarnesscfgOK())
}

// uncomparableLocalizedErr 故意用不可比较的切片类型实现 error，验证 DynamicOn 比较状态键时不直接比较 error 接口。
type uncomparableLocalizedErr []string

func (uncomparableLocalizedErr) Error() string { return corelocales.ErrConvClosed() }

func assertLocaleSwitch(t *testing.T, f *fixture, zhWant, enWant string) {
	t.Helper()
	f.see(zhWant)
	f.tt.SetLocale("en")
	f.tt.Frame()
	f.see(enWant)
	if f.tt.HasText(zhWant) {
		t.Fatalf("切到英文后仍保留中文 %q：%q", zhWant, f.tt.Texts())
	}
	f.tt.SetLocale("zh-Hans")
	f.tt.Frame()
	f.see(zhWant)
}

func setupZhFixture(t *testing.T, f *fixture, answer func(method string, params map[string]any) (any, bool, error)) *fixture {
	t.Helper()
	t.Cleanup(func() { f.tt.SetLocale("") })
	f.script(answer)
	f.tt.SetLocale("zh-Hans")
	return f
}

func newMemZhFixture(t *testing.T, answer func(method string, params map[string]any) (any, bool, error)) *fixture {
	t.Helper()
	return setupZhFixture(t, newMemFixture(t, Options{Harness: sessionproto.HarnessAgy}), answer)
}

func TestInlineAndFormErrorsUpdateOnLocaleChange(t *testing.T) {
	zh := locales.In("zh-Hans")
	en := locales.In("en")
	coreZh := corelocales.In("zh-Hans")
	coreEn := corelocales.In("en")
	errSlice := uncomparableLocalizedErr{"non-comparable"}

	t.Run("defaultsErr", func(t *testing.T) {
		var readErr error = errSlice
		f := newMemZhFixture(t, func(method string, _ map[string]any) (any, bool, error) {
			if method == "config.defaults.read" {
				return nil, true, readErr
			}
			return nil, false, nil
		})
		f.page.RefreshDefaults()
		f.refresh()
		assertLocaleSwitch(t, f, coreZh.ErrConvClosed(), coreEn.ErrConvClosed())

		// 即使错误文案为空，非 nil 错误也必须令 retainedDefaults 从 LoadingRow 切到带重试的 ErrorRow。
		readErr = errors.New("")
		q := f.queued()
		f.page.RefreshDefaults()
		f.refresh()
		f.see(zh.CommonLoading())
		f.drain(q)
		f.see(zh.HarnesscfgNotRead("Antigravity"), zh.CommonRetry())
	})

	t.Run("loadStateErr", func(t *testing.T) {
		f := newMemZhFixture(t, func(method string, _ map[string]any) (any, bool, error) {
			if method == "config.mcp.list" {
				return nil, true, errSlice
			}
			return nil, false, nil
		})
		f.refresh()
		f.press(zh.HarnesscfgOpenEntry(zh.HarnesscfgMcpServers()))
		assertLocaleSwitch(t, f, coreZh.ErrConvClosed(), coreEn.ErrConvClosed())
	})

	t.Run("mcpStatusFormAndToolsErr", func(t *testing.T) {
		f := newMemZhFixture(t, func(method string, _ map[string]any) (any, bool, error) {
			switch method {
			case "config.mcp.list":
				return []coreapi.McpServer{{Name: "alpha", Scope: "user", Type: "http", URL: "https://alpha.invalid/mcp"}}, true, nil
			case "config.mcp.status":
				return nil, true, errSlice
			case "config.mcp.addHttp":
				return nil, true, errSlice
			case "config.mcp.tools":
				return nil, true, errSlice
			}
			return nil, false, nil
		})
		f.refresh()
		f.press(zh.HarnesscfgOpenEntry(zh.HarnesscfgMcpServers()))

		// statusErr
		assertLocaleSwitch(t, f, zh.HarnesscfgMcpStatusFailed(coreZh.ErrConvClosed()), en.HarnesscfgMcpStatusFailed(coreEn.ErrConvClosed()))

		// serverForm.problem（本地校验 + 服务端错误）
		f.click(zh.HarnesscfgMcpAdd())
		f.click(zh.CommonAdd())
		assertLocaleSwitch(t, f, zh.HarnesscfgMcpNameMissing(), en.HarnesscfgMcpNameMissing())

		f.typeInto(zh.HarnesscfgName(), "docs")
		f.click(zh.CommonAdd())
		assertLocaleSwitch(t, f, coreZh.ErrConvClosed(), coreEn.ErrConvClosed())
		f.click(zh.CommonCancel())

		// toolsErr
		f.press(zh.HarnesscfgOpenEntry("alpha"))
		assertLocaleSwitch(t, f, coreZh.ErrConvClosed(), coreEn.ErrConvClosed())
	})

	t.Run("agentProblem", func(t *testing.T) {
		f := newMemZhFixture(t, func(method string, _ map[string]any) (any, bool, error) {
			switch method {
			case "config.agents.list":
				return []coreapi.Subagent{}, true, nil
			case "config.agents.save":
				return nil, true, errSlice
			}
			return nil, false, nil
		})
		f.refresh()
		f.press(zh.HarnesscfgOpenEntry(zh.HarnesscfgSubagents()))
		f.press(zh.HarnesscfgAgentNew())
		f.typeInto(zh.HarnesscfgName(), "reviewer")
		f.typeInto(zh.HarnesscfgAgentWhen(), "review code")
		f.click(zh.CommonSave())
		assertLocaleSwitch(t, f, coreZh.ErrConvClosed(), coreEn.ErrConvClosed())
	})

	t.Run("permissionsLoadFormAndToolsErr", func(t *testing.T) {
		failLoad := true
		f := newMemZhFixture(t, func(method string, _ map[string]any) (any, bool, error) {
			switch method {
			case "config.permissions.read":
				if failLoad {
					return nil, true, errSlice
				}
				return coreapi.Permissions{
					Version: "v1",
					Servers: []coreapi.ServerView{{Name: "srv", Scope: "user", Rule: "mcp(srv/*)"}},
				}, true, nil
			case "config.permissions.add":
				return nil, true, errSlice
			case "config.mcp.tools":
				return nil, true, errSlice
			}
			return nil, false, nil
		})
		f.refresh()
		f.press(zh.HarnesscfgOpenEntry(zh.HarnesscfgPermissions()))

		// permState.loadErr
		assertLocaleSwitch(t, f, zh.HarnesscfgLoadFailed(coreZh.ErrConvClosed()), en.HarnesscfgLoadFailed(coreEn.ErrConvClosed()))

		// 重新加载成功后再测规则表单与服务器工具列表报错
		failLoad = false
		f.click(zh.HarnesscfgPermReload())

		// ruleEdit.problem（本地校验 + 服务端错误）
		f.click(zh.HarnesscfgPermAddRule())
		f.click(zh.CommonSave())
		assertLocaleSwitch(t, f, zh.HarnesscfgPermRuleEmpty(), en.HarnesscfgPermRuleEmpty())

		f.typeInto(zh.HarnesscfgPermRule(), "command(ls)")
		f.click(zh.CommonSave())
		assertLocaleSwitch(t, f, coreZh.ErrConvClosed(), coreEn.ErrConvClosed())
		f.click(zh.CommonCancel())

		// permState.toolsErr
		f.press(zh.HarnesscfgOpenEntry("srv"))
		assertLocaleSwitch(t, f, coreZh.ErrConvClosed(), coreEn.ErrConvClosed())
	})

	t.Run("agyHooksAndPluginsProblem", func(t *testing.T) {
		a := &fakeAgy{}
		f := setupZhFixture(t, newAgyFixture(t, a), func(method string, params map[string]any) (any, bool, error) {
			if method == "config.hooks.save" || method == "config.plugins.install" {
				return nil, true, errSlice
			}
			return a.answer(method, params)
		})
		f.refresh()

		// hooksState.editProblem
		f.press(zh.HarnesscfgOpenEntry(zh.HarnesscfgHooks()))
		f.click(zh.HarnesscfgHookAdd())
		f.typeInto(zh.HarnesscfgHookFieldName(), "check")
		f.typeInto(zh.HarnesscfgHookFieldCommand(), "echo ok")
		f.click(zh.CommonSave())
		assertLocaleSwitch(t, f, coreZh.ErrConvClosed(), coreEn.ErrConvClosed())
		f.click(zh.CommonCancel())

		// pluginsState.addProblem
		f.page.back()
		f.refresh()
		f.press(zh.HarnesscfgOpenEntry(zh.HarnesscfgPlugins()))
		f.click(zh.HarnesscfgPluginInstall())
		f.typeInto(zh.HarnesscfgPluginTarget(), "lint-kit")
		f.clickButtonN(zh.HarnesscfgPluginInstall(), 0)
		assertLocaleSwitch(t, f, coreZh.ErrConvClosed(), coreEn.ErrConvClosed())
		f.click(zh.CommonCancel())
	})
}
