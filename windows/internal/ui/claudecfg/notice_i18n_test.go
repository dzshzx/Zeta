package claudecfg

import (
	"errors"
	"testing"

	"github.com/dzshzx/Zeta/helper/coreapi"
	corelocales "github.com/dzshzx/Zeta/helper/locales"
	clientlocales "github.com/dzshzx/Zeta/hub/locales"
	"github.com/dzshzx/Zeta/windows/internal/locales"
	"github.com/dzshzx/Zeta/windows/internal/ui/uitest/tester"
)

func TestNoticeDialogUpdatesOnLocaleChange(t *testing.T) {
	f := newMemFixture(t, Options{})
	t.Cleanup(func() { f.tt.SetLocale("") })

	errLocalized := clientlocales.Err(corelocales.ErrConvClosed)
	f.script(func(method string, _ map[string]any) (any, bool, error) {
		switch method {
		case "config.permissions.read":
			return coreapi.Permissions{
				Version: "v1",
				Builtin: []coreapi.ToolView{{Name: "Bash", Label: "Bash", Rule: "Bash"}},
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
	f.press(zh.ClaudecfgOpenEntry(zh.ClaudecfgPermissions()))
	f.pick("Bash", zh.ClaudecfgBehaviorDeny())
	f.see(zh.ClaudecfgChangeFailed(), coreZh.ErrConvClosed(), zh.ClaudecfgOK())

	f.tt.SetLocale("en")
	f.tt.Frame()
	f.see(en.ClaudecfgChangeFailed(), coreEn.ErrConvClosed(), en.ClaudecfgOK())
	if f.tt.HasText(zh.ClaudecfgChangeFailed()) || f.tt.HasText(coreZh.ErrConvClosed()) {
		t.Fatalf("切到英文后 Page 错误弹窗仍保留中文：%q", f.tt.Texts())
	}

	f.tt.SetLocale("zh-Hans")
	f.tt.Frame()
	f.see(zh.ClaudecfgChangeFailed(), coreZh.ErrConvClosed(), zh.ClaudecfgOK())
	f.click(zh.ClaudecfgOK())

	// 2. Page.notice 非错误提示弹窗（func() string）在打开状态下切换语言即时更新。
	f.page.say(locales.ClaudecfgSkillInstalled, func() string { return locales.ClaudecfgSkillInstalledMessage("demo-skill") })
	f.refresh()
	f.see(zh.ClaudecfgSkillInstalled(), zh.ClaudecfgSkillInstalledMessage("demo-skill"), zh.ClaudecfgOK())

	f.tt.SetLocale("en")
	f.tt.Frame()
	f.see(en.ClaudecfgSkillInstalled(), en.ClaudecfgSkillInstalledMessage("demo-skill"), en.ClaudecfgOK())
	if f.tt.HasText(zh.ClaudecfgSkillInstalled()) {
		t.Fatalf("切到英文后 Page 提示弹窗仍保留中文：%q", f.tt.Texts())
	}
	f.click(en.ClaudecfgOK())

	// 3. Skills 详情弹窗（skills.showing）在打开状态下切换语言即时更新。
	f.page.back()
	f.refresh()
	f.press(en.ClaudecfgOpenEntry("Skills"))
	f.click(en.ClaudecfgSkillDetailsOf("demo-skill"))
	f.see("demo-skill", en.ClaudecfgSkillNoDescription(), en.CommonClose())

	f.tt.SetLocale("zh-Hans")
	f.tt.Frame()
	f.see("demo-skill", zh.ClaudecfgSkillNoDescription(), zh.CommonClose())
	if f.tt.HasText(en.ClaudecfgSkillNoDescription()) {
		t.Fatalf("切到中文后 Skill 详情弹窗仍保留英文：%q", f.tt.Texts())
	}
	f.click(zh.CommonClose())

	// 4. Host.notice 错误弹窗在打开状态下切换语言即时更新。
	f.page.back()
	f.host.Load()
	f.refresh()
	tester.Post(f.tt, func() { f.host.applyPeerMcp(true) })
	f.refresh()
	f.see(zh.ClaudecfgChangeFailed(), coreZh.ErrConvClosed(), zh.ClaudecfgOK())

	f.tt.SetLocale("en")
	f.tt.Frame()
	f.see(en.ClaudecfgChangeFailed(), coreEn.ErrConvClosed(), en.ClaudecfgOK())
	if f.tt.HasText(zh.ClaudecfgChangeFailed()) || f.tt.HasText(coreZh.ErrConvClosed()) {
		t.Fatalf("切到英文后 Host 错误弹窗仍保留中文：%q", f.tt.Texts())
	}
	f.click(en.ClaudecfgOK())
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
	return setupZhFixture(t, newMemFixture(t, Options{}), answer)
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
		f.see(zh.ClaudecfgNotRead("Claude Code"), zh.CommonRetry())
	})

	t.Run("loadStateErr", func(t *testing.T) {
		f := newMemZhFixture(t, func(method string, _ map[string]any) (any, bool, error) {
			if method == "config.mcp.list" {
				return nil, true, errSlice
			}
			return nil, false, nil
		})
		f.refresh()
		f.press(zh.ClaudecfgOpenEntry(zh.ClaudecfgMcpServers()))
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
		f.press(zh.ClaudecfgOpenEntry(zh.ClaudecfgMcpServers()))

		// statusErr
		assertLocaleSwitch(t, f, zh.ClaudecfgMcpStatusFailed(coreZh.ErrConvClosed()), en.ClaudecfgMcpStatusFailed(coreEn.ErrConvClosed()))

		// serverForm.problem（本地校验 + 服务端错误）
		f.click(zh.ClaudecfgMcpAdd())
		f.click(zh.CommonAdd())
		assertLocaleSwitch(t, f, zh.ClaudecfgMcpNameMissing(), en.ClaudecfgMcpNameMissing())

		f.typeInto(zh.ClaudecfgName(), "docs")
		f.click(zh.CommonAdd())
		assertLocaleSwitch(t, f, coreZh.ErrConvClosed(), coreEn.ErrConvClosed())
		f.click(zh.CommonCancel())

		// toolsErr
		f.press(zh.ClaudecfgOpenEntry("alpha"))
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
		f.press(zh.ClaudecfgOpenEntry(zh.ClaudecfgSubagents()))
		f.press(zh.ClaudecfgAgentNew())
		f.typeInto(zh.ClaudecfgName(), "reviewer")
		f.typeInto(zh.ClaudecfgAgentWhen(), "review code")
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
					Servers: []coreapi.ServerView{{Name: "srv", Scope: "user", Rule: "mcp__srv"}},
				}, true, nil
			case "config.permissions.add", "config.permissions.setAdditionalDirectories", "config.permissions.setAutoMode":
				return nil, true, errSlice
			case "config.mcp.tools":
				return nil, true, errSlice
			}
			return nil, false, nil
		})
		f.refresh()
		f.press(zh.ClaudecfgOpenEntry(zh.ClaudecfgPermissions()))

		// permState.loadErr
		assertLocaleSwitch(t, f, zh.ClaudecfgLoadFailed(coreZh.ErrConvClosed()), en.ClaudecfgLoadFailed(coreEn.ErrConvClosed()))

		// 重新加载成功后再测规则/目录/自动模式表单与服务器工具列表报错
		failLoad = false
		f.click(zh.ClaudecfgPermReload())

		// ruleEdit.problem（本地校验 + 服务端错误）
		f.click(zh.ClaudecfgPermAddRule())
		f.click(zh.CommonSave())
		assertLocaleSwitch(t, f, zh.ClaudecfgPermRuleEmpty(), en.ClaudecfgPermRuleEmpty())

		f.typeInto(zh.ClaudecfgPermRule(), "Bash(ls)")
		f.click(zh.CommonSave())
		assertLocaleSwitch(t, f, coreZh.ErrConvClosed(), coreEn.ErrConvClosed())
		f.click(zh.CommonCancel())

		// dirsEdit.problem
		f.press(zh.ClaudecfgOpenEntry(zh.ClaudecfgPermAdditionalDirs()))
		f.click(zh.CommonSave())
		assertLocaleSwitch(t, f, coreZh.ErrConvClosed(), coreEn.ErrConvClosed())
		f.click(zh.CommonCancel())

		// autoModeEdit.problem
		f.press(zh.ClaudecfgOpenEntry(zh.ClaudecfgPermAutoMode()))
		f.click(zh.CommonSave())
		assertLocaleSwitch(t, f, coreZh.ErrConvClosed(), coreEn.ErrConvClosed())
		f.click(zh.CommonCancel())

		// permState.toolsErr
		f.press(zh.ClaudecfgOpenEntry("srv"))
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
		f.press(zh.ClaudecfgOpenEntry(zh.ClaudecfgAgyHooks()))
		f.click(zh.ClaudecfgAgyHookAdd())
		f.typeInto(zh.ClaudecfgAgyHookFieldName(), "check")
		f.typeInto(zh.ClaudecfgAgyHookFieldCommand(), "echo ok")
		f.click(zh.CommonSave())
		assertLocaleSwitch(t, f, coreZh.ErrConvClosed(), coreEn.ErrConvClosed())
		f.click(zh.CommonCancel())

		// pluginsState.addProblem
		f.page.back()
		f.refresh()
		f.press(zh.ClaudecfgOpenEntry(zh.ClaudecfgAgyPlugins()))
		f.click(zh.ClaudecfgAgyPluginInstall())
		f.typeInto(zh.ClaudecfgAgyPluginTarget(), "lint-kit")
		f.clickButtonN(zh.ClaudecfgAgyPluginInstall(), 0)
		assertLocaleSwitch(t, f, coreZh.ErrConvClosed(), coreEn.ErrConvClosed())
		f.click(zh.CommonCancel())
	})
}
