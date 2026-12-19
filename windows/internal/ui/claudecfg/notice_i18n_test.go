package claudecfg

import (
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
