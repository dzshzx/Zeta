package claudecfg

import (
	"encoding/json"
	"slices"
	"testing"

	"github.com/dzshzx/Zeta/helper/coreapi"
	"github.com/dzshzx/Zeta/windows/internal/locales"
	"github.com/egoist/mygo/ui"
)

// fakeAgy 是 Antigravity 钩子、插件、Sidecar 三页背后的核心：记着收到的改动，回改过的整份清单（同真核心）。
// 文件怎么读写在 helper/claudecfg 的 TestAgyHooksCRUDAndScopes、TestAgyPluginsRunnerMock、TestAgySidecarsDiscoverAndToggle 里测。
type fakeAgy struct {
	hooks    []coreapi.AgyHookEntry
	plugins  []coreapi.AgyPlugin
	sidecars []coreapi.AgySidecar
	calls    []string         // 收到的改动的方法名
	params   []map[string]any // 和方法名一一对应的参数
}

func (a *fakeAgy) answer(method string, params map[string]any) (any, bool, error) {
	switch method {
	case "config.hooks.read":
		return coreapi.AgyHooksView{Hooks: a.hooks}, true, nil
	case "config.plugins.list":
		return a.plugins, true, nil
	case "config.sidecars.list":
		return a.sidecars, true, nil
	}
	record := func() {
		a.calls = append(a.calls, method)
		a.params = append(a.params, params)
	}
	switch method {
	case "config.hooks.setEnabled":
		record()
		for i := range a.hooks {
			if a.hooks[i].Name == params["name"] && a.hooks[i].Scope == params["scope"] {
				a.hooks[i].Enabled = params["enabled"].(bool)
			}
		}
		return coreapi.AgyHooksView{Hooks: a.hooks}, true, nil
	case "config.hooks.save":
		record()
		d := params["draft"].(coreapi.AgyHookDraft)
		a.hooks = slices.DeleteFunc(a.hooks, func(h coreapi.AgyHookEntry) bool { return h.Name == d.OriginalName && h.Scope == d.Scope })
		a.hooks = append(a.hooks, coreapi.AgyHookEntry{Name: d.Name, Scope: d.Scope, Enabled: d.Enabled, Event: d.Event, Command: d.Command, Timeout: d.Timeout, Rev: "r2"})
		return coreapi.AgyHooksView{Hooks: a.hooks}, true, nil
	case "config.hooks.delete":
		record()
		a.hooks = slices.DeleteFunc(a.hooks, func(h coreapi.AgyHookEntry) bool { return h.Name == params["name"] && h.Scope == params["scope"] })
		return coreapi.AgyHooksView{Hooks: a.hooks}, true, nil
	case "config.plugins.setEnabled":
		record()
		for i := range a.plugins {
			if a.plugins[i].Name == params["name"] {
				a.plugins[i].Enabled = params["enabled"].(bool)
			}
		}
		return a.plugins, true, nil
	case "config.plugins.install":
		record()
		a.plugins = append(a.plugins, coreapi.AgyPlugin{Name: params["target"].(string), Enabled: true})
		return a.plugins, true, nil
	case "config.plugins.uninstall":
		record()
		a.plugins = slices.DeleteFunc(a.plugins, func(p coreapi.AgyPlugin) bool { return p.Name == params["name"] })
		return a.plugins, true, nil
	case "config.plugins.update":
		record()
		for i := range a.plugins {
			if a.plugins[i].Name == params["name"] {
				a.plugins[i].Version = "2.0.0"
			}
		}
		return a.plugins, true, nil
	case "config.sidecars.setEnabled":
		record()
		for i := range a.sidecars {
			if a.sidecars[i].ID == params["id"] {
				a.sidecars[i].Enabled = params["enabled"].(bool)
			}
		}
		return a.sidecars, true, nil
	}
	return nil, false, nil
}

func (a *fakeAgy) last(t *testing.T) (string, string) {
	t.Helper()
	if len(a.calls) == 0 {
		t.Fatal("核心没收到改动")
	}
	b, err := json.Marshal(a.params[len(a.params)-1])
	if err != nil {
		t.Fatal(err)
	}
	return a.calls[len(a.calls)-1], string(b)
}

func newAgyFixture(t *testing.T, a *fakeAgy) *fixture {
	f := newMemFixture(t, Options{Harness: "agy"})
	f.script(a.answer)
	return f
}

func (f *fixture) switchNames() []string {
	f.refresh()
	var out []string
	for _, a := range f.tt.AccessAll() {
		if a.Role == ui.RoleSwitch {
			out = append(out, a.Name)
		}
	}
	return out
}

func (f *fixture) switchOn(name string) bool {
	f.t.Helper()
	f.refresh()
	for _, a := range f.tt.AccessAll() {
		if a.Role == ui.RoleSwitch && a.Name == name {
			return a.Checked
		}
	}
	f.t.Fatalf("没有叫 %q 的开关；开关有 %q", name, f.switchNames())
	return false
}

func TestAgyHooksPage(t *testing.T) {
	a := &fakeAgy{hooks: []coreapi.AgyHookEntry{
		{Name: "lint", Scope: "user", Enabled: true, Event: "PreToolUse", Command: "npm run lint", Rev: "r1"},
		{Name: "fmt", Scope: "plugin", Plugin: "acme", ReadOnly: true, Events: []string{"Stop"}},
	}}
	f := newAgyFixture(t, a)
	f.press(locales.ClaudecfgOpenEntry(locales.ClaudecfgAgyHooks()))
	userScope := locales.ClaudecfgAgyHookScopeUser()
	pluginScope := locales.ClaudecfgAgyHookScopePlugin()
	f.see("lint", userScope+" · npm run lint", "fmt", pluginScope+" (acme) · Stop", locales.ClaudecfgAgyHookReadOnly())
	lint := locales.ClaudecfgAgyHookEnableOf("lint", userScope)
	if got := f.switchNames(); !slices.Equal(got, []string{lint}) {
		t.Fatalf("开关只该有 lint 的一个，只读的钩子没有：%q", got)
	}

	f.press(lint)
	if m, p := a.last(t); m != "config.hooks.setEnabled" || p != `{"cwd":"","enabled":false,"harness":"agy","name":"lint","scope":"user"}` {
		t.Errorf("关掉 lint：%s %s", m, p)
	}
	if f.switchOn(lint) {
		t.Error("关掉后开关还开着")
	}

	f.click(locales.ClaudecfgAgyHookAdd())
	f.typeInto(locales.ClaudecfgAgyHookFieldName(), "notify")
	f.typeInto(locales.ClaudecfgAgyHookFieldCommand(), "notify-send done")
	f.typeInto(locales.ClaudecfgAgyHookFieldTimeout(), "30")
	f.click(locales.CommonSave())
	m, p := a.last(t)
	if m != "config.hooks.save" || p != `{"cwd":"","draft":{"name":"notify","scope":"user","enabled":true,"event":"PreToolUse","command":"notify-send done","timeout":30},"harness":"agy"}` {
		t.Errorf("新建：%s %s", m, p)
	}
	f.see("notify", userScope+" · notify-send done")

	f.press(locales.ClaudecfgEditItem("lint"))
	f.typeInto(locales.ClaudecfgAgyHookFieldTimeout(), "45")
	f.click(locales.CommonSave())
	if m, p := a.last(t); m != "config.hooks.save" || p != `{"cwd":"","draft":{"originalName":"lint","originalRev":"r1","name":"lint","scope":"user","enabled":false,"event":"PreToolUse","command":"npm run lint","timeout":45},"harness":"agy"}` {
		t.Errorf("编辑：%s %s", m, p)
	}

	f.press(locales.ClaudecfgDeleteItem("lint"))
	f.see(locales.CommonDelete(), "lint")
	f.clickButtonN(locales.CommonDelete(), 0) // 确认框开着时只按得到它里面的按钮
	if m, p := a.last(t); m != "config.hooks.delete" || p != `{"cwd":"","harness":"agy","name":"lint","rev":"r2","scope":"user"}` {
		t.Errorf("删除：%s %s", m, p)
	}
	if f.tt.HasText(userScope + " · npm run lint") {
		t.Errorf("删掉的还在：%q", f.tt.Texts())
	}
}

// 钩子超时只接受留空或非负整数：非数字与负数禁用保存按钮，且直接调用 saveHook 也不会提交；提交中禁用保存与取消按钮。
func TestHookDraftKeepsCaretOnModelUpdate(t *testing.T) {
	f := newAgyFixture(t, &fakeAgy{})
	f.press(locales.ClaudecfgOpenEntry(locales.ClaudecfgAgyHooks()))
	f.click(locales.ClaudecfgAgyHookAdd())
	f.typeInto(locales.ClaudecfgAgyHookFieldName(), "ac")
	f.tt.Key(0, ui.KeyLeft)
	// 设备上的默认设置回包与正在编辑的钩子无关。
	f.page.RefreshDefaults()
	f.refresh()
	f.tt.Type("b")
	if got := f.page.hooks.draft.Name; got != "abc" {
		t.Fatalf("窗口更新打断了输入，钩子名称变成 %q", got)
	}
}

func TestAgyHookTimeoutValidation(t *testing.T) {
	a := &fakeAgy{}
	f := newAgyFixture(t, a)
	f.press(locales.ClaudecfgOpenEntry(locales.ClaudecfgAgyHooks()))
	f.click(locales.ClaudecfgAgyHookAdd())
	f.typeInto(locales.ClaudecfgAgyHookFieldName(), "check")
	f.typeInto(locales.ClaudecfgAgyHookFieldCommand(), "echo ok")

	for _, bad := range []string{"abc", "-5", "12s"} {
		f.page.hooks.timeoutIn = bad
		f.refresh()
		btn, ok := f.tt.AccessByRole(ui.RoleButton, locales.CommonSave())
		if !ok || !btn.Disabled {
			t.Fatalf("非法超时 %q 时保存按钮应置灰：ok=%v disabled=%v", bad, ok, btn.Disabled)
		}
		f.page.saveHook()
		if len(a.calls) != 0 {
			t.Fatalf("非法超时 %q 不应提交：%v", bad, a.calls)
		}
	}

	f.page.hooks.timeoutIn = ""
	f.page.hooks.working = true
	f.refresh()
	if btn, ok := f.tt.AccessByRole(ui.RoleButton, locales.CommonSave()); !ok || !btn.Disabled {
		t.Fatalf("提交中保存按钮应置灰：ok=%v disabled=%v", ok, btn.Disabled)
	}
	if btn, ok := f.tt.AccessByRole(ui.RoleButton, locales.CommonCancel()); !ok || !btn.Disabled {
		t.Fatalf("提交中取消按钮应置灰：ok=%v disabled=%v", ok, btn.Disabled)
	}
	f.page.saveHook()
	if len(a.calls) != 0 {
		t.Fatalf("提交中不应重复提交：%v", a.calls)
	}

	f.page.hooks.working = false
	f.refresh()
	if btn, ok := f.tt.AccessByRole(ui.RoleButton, locales.CommonSave()); !ok || btn.Disabled {
		t.Fatalf("留空超时时保存按钮应可用：ok=%v disabled=%v", ok, btn.Disabled)
	}
	f.click(locales.CommonSave())
	if m, p := a.last(t); m != "config.hooks.save" || p != `{"cwd":"","draft":{"name":"check","scope":"user","enabled":true,"event":"PreToolUse","command":"echo ok"},"harness":"agy"}` {
		t.Errorf("留空超时保存：%s %s", m, p)
	}
}

func TestAgyPluginsPage(t *testing.T) {
	a := &fakeAgy{plugins: []coreapi.AgyPlugin{
		{Name: "acme", Version: "1.2.0", Description: "格式化", Enabled: true, Updatable: new(true)},
		{Name: "local-only", Version: "0.1.0", Description: "本地脚本", Enabled: true, Updatable: new(false)},
	}}
	f := newAgyFixture(t, a)
	f.press(locales.ClaudecfgOpenEntry(locales.ClaudecfgAgyPlugins()))
	f.see("acme", "1.2.0 · 格式化", "local-only", "0.1.0 · 本地脚本")

	if _, ok := f.tt.AccessByRole(ui.RoleButton, locales.ClaudecfgUpdateItem("acme")); !ok {
		t.Fatal("可更新插件应显示更新按钮")
	}
	if _, ok := f.tt.AccessByRole(ui.RoleButton, locales.ClaudecfgUpdateItem("local-only")); ok {
		t.Fatal("不可更新的纯本地插件应隐藏更新按钮")
	}
	if _, ok := f.tt.AccessByRole(ui.RoleButton, locales.ClaudecfgDeleteItem("local-only")); !ok {
		t.Fatal("不可更新的纯本地插件仍应保留删除按钮")
	}

	f.press(locales.ClaudecfgEnableItem("acme"))
	if m, p := a.last(t); m != "config.plugins.setEnabled" || p != `{"enabled":false,"harness":"agy","name":"acme"}` {
		t.Errorf("停用：%s %s", m, p)
	}

	f.click(locales.ClaudecfgAgyPluginInstall())
	f.typeInto(locales.ClaudecfgAgyPluginTarget(), "  lint-kit  ")
	f.clickButtonN(locales.ClaudecfgAgyPluginInstall(), 0) // 对话框开着时只按得到它里面的按钮
	if m, p := a.last(t); m != "config.plugins.install" || p != `{"harness":"agy","target":"lint-kit"}` {
		t.Errorf("安装：%s %s", m, p)
	}
	f.see("lint-kit")

	f.press(locales.ClaudecfgUpdateItem("acme"))
	if m, p := a.last(t); m != "config.plugins.update" || p != `{"harness":"agy","name":"acme"}` {
		t.Errorf("更新：%s %s", m, p)
	}
	f.see("2.0.0 · 格式化")

	f.press(locales.ClaudecfgDeleteItem("acme"))
	f.see(locales.ClaudecfgAgyPluginUninstall())
	f.clickButtonN(locales.CommonDelete(), 0)
	if m, p := a.last(t); m != "config.plugins.uninstall" || p != `{"harness":"agy","name":"acme"}` {
		t.Errorf("卸载：%s %s", m, p)
	}
	if f.tt.HasText("1.2.0 · 格式化") {
		t.Errorf("卸掉的还在：%q", f.tt.Texts())
	}
}

func TestAgySidecarsPage(t *testing.T) {
	a := &fakeAgy{sidecars: []coreapi.AgySidecar{
		{ID: "web", DisplayName: "Web 预览", Description: "本地预览服务"},
		{ID: "acme.indexer", DisplayName: "索引", Enabled: true},
	}}
	f := newAgyFixture(t, a)
	f.press(locales.ClaudecfgOpenEntry(locales.ClaudecfgAgySidecars()))
	f.see(locales.ClaudecfgAgySidecars(), "Web 预览", "本地预览服务", "索引", "acme.indexer")
	f.press(locales.ClaudecfgEnableItem("Web 预览"))
	if m, p := a.last(t); m != "config.sidecars.setEnabled" || p != `{"enabled":true,"harness":"agy","id":"web"}` {
		t.Errorf("启用 web：%s %s", m, p)
	}
	if !f.switchOn(locales.ClaudecfgEnableItem("Web 预览")) {
		t.Error("启用后开关还关着")
	}
	if !f.switchOn(locales.ClaudecfgEnableItem("索引")) {
		t.Error("没动的索引被关掉了")
	}
}

func (f *fixture) clickButtonN(name string, n int) {
	f.t.Helper()
	f.refresh()
	for _, a := range f.tt.AccessAll() {
		if a.Role != ui.RoleButton || a.Name != name {
			continue
		}
		if n == 0 {
			f.tt.ClickAt(a.Bounds.Center())
			f.refresh()
			return
		}
		n--
	}
	f.t.Fatalf("没有第 %d 个 %q 按钮；%q", n, name, f.tt.Texts())
}
