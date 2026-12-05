package chatpage

import (
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"testing"
	"time"

	"github.com/dzshzx/Zeta/helper/coreapi"
	"github.com/dzshzx/Zeta/helper/sessionproto"
	"github.com/dzshzx/Zeta/hub"
	"github.com/dzshzx/Zeta/hub/accounts"
	"github.com/dzshzx/Zeta/hub/chat"
	"github.com/dzshzx/Zeta/hub/hubtest"
	"github.com/dzshzx/Zeta/hub/settings"
	"github.com/dzshzx/Zeta/windows/internal/ui/uitest"
	"github.com/egoist/mygo/ui"
)

func TestLateCatalogCannotReplaceCurrentSource(t *testing.T) {
	f := newFixture(t)
	f.devices.OnChat = func(l *hubtest.ChatLink) { l.Connect() }
	hosts := f.withHosts(t, "box", "lab")
	x, y := hosts[0], hosts[1]
	// 两台设备的回包按相反顺序应用；box 另外还保留切换和保存前的回包。
	var apply []func()
	f.app.post = func(fn func()) { apply = append(apply, fn) }
	r := f.hub.Remote(x.ID)
	catalog := `{"relay":"before"}`
	f.devices.Chat(x.ID).OnCall(func(c hubtest.Call) (json.RawMessage, error) {
		switch c.Method {
		case "config.models.read":
			return json.RawMessage(catalog), nil
		case "accounts.list":
			return json.RawMessage(`{}`), nil
		case "accounts.switch":
			catalog = `{"relay":"after"}`
		case "accounts.relay_save":
			catalog = `{"relay":"after","models":[{"id":"new-id"}]}`
		}
		return nil, nil
	})
	otherRemote := f.hub.Remote(y.ID)
	f.devices.Chat(y.ID).OnCall(func(hubtest.Call) (json.RawMessage, error) {
		return json.RawMessage(`{"relay":"other"}`), nil
	})
	old := f.app.modelSource(x.ID, r, false)
	other := f.app.modelSource(y.ID, otherRemote, false)
	r.AccountsFor("").SwitchRelay(coreapi.Relay{Name: "after"})
	switched := f.app.modelSource(x.ID, r, false)
	r.AccountsFor("").SaveRelay(accounts.EditRelayDraftFor("", coreapi.Relay{Name: "after", BaseURL: "https://example.com"}), nil)
	current := f.app.modelSource(x.ID, r, false)
	if len(apply) != 4 {
		t.Fatalf("切换和编辑应该各启动一次新请求，两台设备共四个回包，拿到 %d 个", len(apply))
	}
	for i := len(apply) - 1; i >= 0; i-- {
		apply[i]()
	}
	if old.catalog.Relay != "before" || switched.catalog.Relay != "after" {
		t.Fatal("测试没有收到新旧中转的回包")
	}
	if got := f.app.modelSource(y.ID, otherRemote, false); got != other || got.catalog.Relay != "other" {
		t.Fatal("另一台设备的中转回包被覆盖")
	}
	if got := f.app.modelSource(x.ID, r, false); got != current || len(got.catalog.Models) != 1 || got.catalog.Models[0].ID != "new-id" {
		t.Fatal("过时的中转回包污染了当前模型清单")
	}
}

func TestFailedModelCatalogRetriesOnReopen(t *testing.T) {
	f := newFixture(t)
	f.devices.OnChat = func(l *hubtest.ChatLink) { l.Connect() }
	x := f.withHosts(t, "box")[0]
	r := f.hub.Remote(x.ID)
	calls := 0
	f.devices.Chat(x.ID).OnCall(func(c hubtest.Call) (json.RawMessage, error) {
		if c.Method != "config.models.read" {
			t.Fatalf("意外调用：%s", c.Method)
		}
		calls++
		if calls == 1 {
			return nil, errors.New("temporary")
		}
		return json.RawMessage(`{"relay":"gw"}`), nil
	})
	if s := f.app.modelSource(x.ID, r, false); s.ready {
		t.Fatal("RPC 失败时不能当成 Claude Code 订阅")
	}
	if s := f.app.modelSource(x.ID, r, false); s.ready || calls != 1 {
		t.Fatal("不应在每一帧重试")
	}
	if s := f.app.modelSource(x.ID, r, true); !s.ready || s.catalog.Relay != "gw" || calls != 2 {
		t.Fatal("重开时应重试读取模型来源")
	}
}

func TestRelayModelsExpire(t *testing.T) {
	f := newFixture(t)
	f.devices.OnChat = func(l *hubtest.ChatLink) { l.Connect() }
	x := f.withHosts(t, "box")[0]
	r := f.hub.Remote(x.ID)
	clock := now
	f.app.now = func() time.Time { return clock }
	calls := 0
	f.devices.Chat(x.ID).OnCall(func(hubtest.Call) (json.RawMessage, error) {
		calls++
		return json.RawMessage(fmt.Sprintf(`{"relay":"gw","models":[{"id":"model-%d"}]}`, calls)), nil
	})
	first := f.app.modelSource(x.ID, r, false)
	clock = now.Add(modelsTTL - time.Nanosecond)
	if got := f.app.modelSource(x.ID, r, false); got != first {
		t.Fatal("还没过期不应重查")
	}
	clock = now.Add(modelsTTL)
	second := f.app.modelSource(x.ID, r, false)
	if calls != 2 || len(second.catalog.Models) != 1 || second.catalog.Models[0].ID != "model-2" {
		t.Fatal("过期后应更新仍在用的中转清单")
	}
	if second != first {
		t.Fatal("同一来源到期重查应原地更新，不换对象（设备页见换了对象会重读默认值）")
	}
}

func TestComposerUsesRelayModelIDs(t *testing.T) {
	f := newChatFixture(t)
	f.answers["config.models.read"] = `{"relay":"gw","model":"relay-a","models":[{"id":"relay-a","displayName":"Relay A"},{"id":"relay-b","displayName":"Relay B"}]}`
	f.newChat(t)
	f.push(`"models":` + uitest.ReportedModels)
	f.click(t, "默认（Relay A）")
	f.see(t, "Relay A", "Relay B")
	f.notSee(t, "Opus 5.5", "Sonnet 5.5", "更多模型")
	f.clickMenuItem(t, "Relay B")
	if got := f.sent("conv.model"); !slices.Equal(got, []string{`{"conv":"w1","value":"relay-b"}`}) {
		t.Fatalf("中转模型应该按 ID 选择：%q", got)
	}
}

// 输入栏的模型菜单也分两层（同设置里的默认模型）：上层是各系列最新的，旧版本在「更多模型」里；选了旧版本，那一项右边写着它。
func TestComposerModelMenuSplitsOlder(t *testing.T) {
	f := newChatFixture(t)
	f.newChat(t)
	// 空白对话停留到模型目录重读后，启动 Claude Code 仍能收下它报来的清单。
	f.app.now = func() time.Time { return now.Add(modelsTTL) }
	f.push(`"process":true,"models":` + uitest.ReportedModels)
	if calls := f.sent("config.models.read"); len(calls) != 1 {
		t.Fatalf("模型目录过期后未重读：%q", calls)
	}
	f.click(t, "默认")
	f.see(t, "Opus 5.5", "Sonnet 5.5", "更多模型")
	f.notSee(t, "Opus 4.6")
	f.click(t, "更多模型")
	f.clickMenuItem(t, "Opus 4.6")
	got := f.link().Took()
	if len(got) != 1 || got[0].Method != "conv.model" || got[0].JSON() != `{"conv":"w1","value":"claude-opus-4-6"}` {
		t.Fatalf("选旧版本：%+v", got)
	}
	f.push(`"model":"claude-opus-4-6"`)
	f.click(t, "Opus 4.6") // 按钮上换成了它；点开菜单
	texts := f.tt.Texts()
	n := slices.Index(texts, "更多模型")
	for n >= 0 && n+1 < len(texts) && texts[n+1] == "更多模型" { // 读屏名和字各一条
		n++
	}
	if n < 0 || n+1 >= len(texts) || texts[n+1] != "Opus 4.6" {
		t.Fatalf("更多模型旁边没写选中的旧版本：%q", texts)
	}
}

// 交给设备设置页的模型带上思考强度按它设的 ID：中转报的 ID 就是它自己（不论像不像 Claude 的完整 ID），名字用它报的。
func TestDeviceModelChoicesRelayID(t *testing.T) {
	s := &modelSource{harness: &harnessModels{}}
	s.setCatalog(coreapi.ModelCatalog{Relay: "r", Models: []coreapi.RelayModel{
		{ID: "gpt-x", DisplayName: "GPT X"}, {ID: "claude-opus-5-5", DisplayName: "Opus"},
	}}, nil, time.Now())
	var got []string
	for _, m := range deviceModelChoices(s) {
		got = append(got, m.Value+"/"+m.ID+"/"+m.Label)
	}
	if want := []string{"gpt-x/gpt-x/GPT X", "claude-opus-5-5/claude-opus-5-5/Opus"}; !slices.Equal(got, want) {
		t.Fatalf("得到 %v，要 %v", got, want)
	}
}

// 工具描述说模型目录就是工具自己的清单（caps.catalog_models）的，还没有对话报过清单时先拿目录当清单；
// 走中转的、描述没这么说的、对话已经报过清单的都不拿。
func TestCatalogStandsInForHarnessModels(t *testing.T) {
	reported := []chat.ModelOption{{Value: "gemini-4-flash", DisplayName: "Gemini 4 Flash"}}
	for _, c := range []struct {
		tool, relay string
		had         []chat.ModelOption
		want        []string
	}{
		{sessionproto.HarnessAgy, "", nil, []string{"gemini-4-neon"}},
		{sessionproto.HarnessAgy, "r", nil, nil},
		{sessionproto.HarnessAgy, "", reported, []string{"gemini-4-flash"}},
		{sessionproto.HarnessClaude, "", nil, nil},
	} {
		s := &modelSource{tool: c.tool, harness: &harnessModels{list: c.had}}
		s.setCatalog(coreapi.ModelCatalog{Relay: c.relay, Models: []coreapi.RelayModel{{ID: "gemini-4-neon", DisplayName: "Gemini 4 Neon"}}},
			nil, time.Now())
		var got []string
		for _, m := range s.harness.list {
			got = append(got, m.Value)
		}
		if !slices.Equal(got, c.want) {
			t.Errorf("%s 中转 %q 原有 %v：清单 %v，要 %v", c.tool, c.relay, c.had, got, c.want)
		}
	}
}

// 丢掉一台设备的模型来源时每种工具的都丢，别的设备的不动。
func TestForgetModelsDropsBothHarnesses(t *testing.T) {
	a := &Page{modelLists: map[string]*modelSource{
		modelListKey("d", sessionproto.HarnessClaude): {},
		modelListKey("d", sessionproto.HarnessAgy):    {},
		modelListKey("e", sessionproto.HarnessClaude): {},
	}}
	a.ForgetModels("d")
	if _, kept := a.modelLists[modelListKey("e", sessionproto.HarnessClaude)]; len(a.modelLists) != 1 || !kept {
		t.Fatalf("modelLists = %v", a.modelLists)
	}
}

// 按钮标签与选中态：默认指向当前模型写「默认（…）」；沿会话记录接着别的模型只写模型名；显式选模型写 ChosenName。
func TestComposerModelButtonLabels(t *testing.T) {
	f := newChatFixture(t)
	f.newChat(t)
	f.push(`"process":true,"reported_model":"claude-opus-5-5","models":` + uitest.ReportedModels)
	f.see(t, "默认（Opus 5.5）")
	f.click(t, "默认（Opus 5.5）")
	radios := f.menuItems(ui.RoleMenuItemRadio)
	if idx := slices.IndexFunc(radios, func(a ui.AccessInfo) bool { return a.Name == "默认" }); idx < 0 || !radios[idx].Checked {
		t.Fatalf("默认指向当前模型时应勾选默认项：%+v", radios)
	}
	f.tt.Key(0, ui.KeyEscape)
	f.tt.Frame()

	f.push(`"model":"default"`)
	f.see(t, "默认（Opus 5.5）")

	// 接着旧会话的非默认模型：不写「默认（…）」，菜单仍勾选「默认」
	f.push(`"model":null,"reported_model":"claude-sonnet-4-6"`)
	f.see(t, "Sonnet 4.6")
	f.notSee(t, "默认（Sonnet 4.6）")
	f.click(t, "Sonnet 4.6")
	radios = f.menuItems(ui.RoleMenuItemRadio)
	if idx := slices.IndexFunc(radios, func(a ui.AccessInfo) bool { return a.Name == "默认" }); idx < 0 || !radios[idx].Checked {
		t.Fatalf("未选模型时默认项应保持勾选：%+v", radios)
	}
	f.clickMenuItem(t, "Opus 5.5")
	if got := f.sent("conv.model"); !slices.Equal(got, []string{`{"conv":"w1","value":"opus"}`}) {
		t.Fatalf("选中模型请求：%q", got)
	}

	// 显式选中模型后显示 ChosenName，勾选对应项
	f.push(`"model":"opus"`)
	f.see(t, "Opus 5.5")
	f.click(t, "Opus 5.5")
	radios = f.menuItems(ui.RoleMenuItemRadio)
	if idx := slices.IndexFunc(radios, func(a ui.AccessInfo) bool { return a.Name == "Opus 5.5" }); idx < 0 || !radios[idx].Checked {
		t.Fatalf("显式选模型时应勾选 Opus 5.5：%+v", radios)
	}
	if idx := slices.IndexFunc(radios, func(a ui.AccessInfo) bool { return a.Name == "默认" }); idx < 0 || radios[idx].Checked {
		t.Fatalf("显式选模型时不应勾选默认：%+v", radios)
	}
}

// control 返回无障碍名字为 name 的非文本控件（按钮、菜单触发器等）。
func (f *chatFixture) control(t *testing.T, name string) ui.AccessInfo {
	t.Helper()
	for _, a := range f.tt.AccessAll() {
		if a.Name == name && a.Role != ui.RoleText {
			return a
		}
	}
	t.Fatalf("没有控件 %q；全部：%q", name, f.tt.Texts())
	return ui.AccessInfo{}
}

// 中转没有可用模型时按钮禁用（!CanOpen），点击不弹菜单。
func TestComposerModelMenuDisabledWhenRelayEmpty(t *testing.T) {
	f := newChatFixture(t)
	f.answers["config.models.read"] = `{"relay":"gw","models":[]}`
	f.newChat(t)
	if btn := f.control(t, "默认"); !btn.Disabled {
		t.Fatalf("空列表的中转模型按钮应禁用：%+v", btn)
	}
	f.click(t, "默认")
	if items := f.menuItems(ui.RoleMenuItemRadio); len(items) != 0 {
		t.Fatalf("空列表中转不应打开模型菜单：%+v", items)
	}
}

// 账号切换期间模型按钮禁用（!Available），切换完成后恢复可点。
func TestComposerModelMenuDisabledWhileSwitchingAccount(t *testing.T) {
	s, err := settings.Load(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	d := hubtest.NewDevices()
	var pending []func()
	deferPost := false
	run := func(fn func()) { fn() }
	post := func(fn func()) {
		if deferPost {
			pending = append(pending, fn)
			return
		}
		fn()
	}
	h := hub.New(s, d, run, post)
	f := &chatFixture{fixture: newWindow(t, h, run, post, 860), answers: map[string]string{}}
	f.devices, f.win = d, f.shell.window
	f.app.now = func() time.Time { return now }
	h.Start()
	uitest.ServeChats(f.devices, f.answers)
	f.id = f.withHosts(t, "box")[0].ID
	f.tt.Frame()

	f.newChat(t)
	if btn := f.control(t, "默认"); btn.Disabled {
		t.Fatalf("切换账号前模型按钮应可点：%+v", btn)
	}
	deferPost = true
	f.hub.Remote(f.id).AccountsFor("").Switch(coreapi.Account{Name: "other"})
	f.tt.Frame()
	if btn := f.control(t, "默认"); !btn.Disabled {
		t.Fatalf("切换账号中模型按钮应禁用：%+v", btn)
	}
	f.click(t, "默认")
	if items := f.menuItems(ui.RoleMenuItemRadio); len(items) != 0 {
		t.Fatalf("切换账号中不应打开模型菜单：%+v", items)
	}
	deferPost = false
	for len(pending) > 0 {
		q := pending
		pending = nil
		for _, fn := range q {
			fn()
		}
	}
	f.tt.Frame()
	if btn := f.control(t, "默认"); btn.Disabled {
		t.Fatalf("切换账号完成后模型按钮应恢复可点：%+v", btn)
	}
	f.click(t, "默认")
	f.see(t, "Opus", "Sonnet")
}

// Antigravity ≥2 个 Orchestrator 预设收进 Orchestrator 子菜单，选中后按钮写完整名、子菜单旁写短名。
func TestComposerAgyOrchestratorSubmenu(t *testing.T) {
	f := newChatFixture(t)
	f.newChat(t)
	f.link().OnCall(func(c hubtest.Call) (json.RawMessage, error) {
		if c.Method == "config.models.read" && c.Str("harness") == "agy" {
			return json.RawMessage(`{"relay":"","model":"","models":[` +
				`{"id":"gemini-4-neon","displayName":"Gemini 4 Neon"},` +
				`{"id":"gemini-pro-orchestrator-neon","displayName":"Orchestrator (Neon)"},` +
				`{"id":"gemini-pro-orchestrator","displayName":"Orchestrator (Carbon)"}` +
				`]}`), nil
		}
		return json.RawMessage(`{}`), nil
	})
	f.click(t, "对话工具")
	f.clickMenuItem(t, "Antigravity")
	f.push(`"harness":"agy"`)
	f.click(t, "默认")
	f.see(t, "默认", "Orchestrator", "Gemini 4 Neon")
	for _, hidden := range []string{"Neon", "Carbon", "Orchestrator (Neon)", "Orchestrator (Carbon)"} {
		if f.shows(hidden) {
			t.Fatalf("展开子菜单前不应直接列出 %q：%q", hidden, f.tt.Texts())
		}
	}
	f.clickMenuItem(t, "Orchestrator")
	f.see(t, "Neon", "Carbon")
	f.clickMenuItem(t, "Neon")
	if got := f.sent("conv.model"); !slices.Equal(got, []string{`{"conv":"w1","value":"gemini-pro-orchestrator-neon"}`}) {
		t.Fatalf("选择 Orchestrator 预设：%q", got)
	}
	f.push(`"model":"gemini-pro-orchestrator-neon"`)
	f.see(t, "Orchestrator (Neon)")
	f.click(t, "Orchestrator (Neon)")
	texts := f.tt.Texts()
	n := slices.Index(texts, "Orchestrator")
	for n >= 0 && n+1 < len(texts) && texts[n+1] == "Orchestrator" {
		n++
	}
	if n < 0 || n+1 >= len(texts) || texts[n+1] != "Neon" {
		t.Fatalf("Orchestrator 旁边没写选中的预设：%q", texts)
	}
}

// SetDefaultModel 变更中转默认模型后，必须递增 source.gen 以刷新缓存的 ModelMenuSpec 按钮文案。
func TestSetDefaultModelInvalidatesModelMenuCache(t *testing.T) {
	f := newChatFixture(t)
	f.answers["config.models.read"] = `{"relay":"gw","model":"relay-a","models":[{"id":"relay-a","displayName":"Relay A"},{"id":"relay-b","displayName":"Relay B"}]}`
	f.newChat(t)
	f.see(t, "默认（Relay A）")

	f.app.SetDefaultModel(f.id, sessionproto.HarnessClaude, f.hub.Remote(f.id), "relay-b")
	f.tt.Frame()
	f.see(t, "默认（Relay B）")
}
