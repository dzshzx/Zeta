package chatpage

import (
	"encoding/json"
	"slices"
	"testing"
	"time"

	"github.com/dzshzx/Zeta/helper/coreapi"
	"github.com/dzshzx/Zeta/helper/sessionproto"
	"github.com/dzshzx/Zeta/hub"
	"github.com/dzshzx/Zeta/hub/chat"
	"github.com/dzshzx/Zeta/hub/hubtest"
	"github.com/dzshzx/Zeta/hub/settings"
	"github.com/dzshzx/Zeta/windows/internal/locales"
	"github.com/dzshzx/Zeta/windows/internal/ui/claudecfg"
	"github.com/dzshzx/Zeta/windows/internal/ui/uitest"
	"github.com/dzshzx/Zeta/windows/internal/ui/uitest/hubfix"
	"github.com/dzshzx/Zeta/windows/internal/ui/uitest/tester"
	"github.com/dzshzx/Zeta/windows/internal/ui/widget"
	"github.com/egoist/mygo/ui"
)

func TestComposerUsesRelayModelIDs(t *testing.T) {
	f := newChatFixture(t)
	f.answers["config.models.read"] = `{"relay":"gw","model":"relay-a","models":[{"id":"relay-a","displayName":"Relay A"},{"id":"relay-b","displayName":"Relay B"}]}`
	f.newChat(t)
	f.push(`"models":` + uitest.ReportedModels)
	f.click(t, "模型：Relay A")
	// 流式回复更新上下文用量时，已经展开的模型菜单仍可选。
	f.push(`"usage":{"fraction":0.4}`)
	f.see(t, "Relay A", "Relay B")
	f.notSee(t, "Opus 5.5", "Sonnet 5.5", "更多模型")
	f.clickMenuItem(t, "Relay B")
	if got := f.sent("conv.model"); !slices.Equal(got, []string{`{"conv":"w1","value":"relay-b"}`}) {
		t.Fatalf("中转模型应该按 ID 选择：%q", got)
	}
}

func TestComposerModelMenuSplitsOlder(t *testing.T) {
	f := newChatFixture(t)
	f.newChat(t)
	// 空白对话停留到模型目录重读后，启动 Claude Code 仍能收下它报来的清单。
	f.app.now = func() time.Time { return now.Add(hub.ModelsTTL) }
	f.push(`"process":true,"models":` + uitest.ReportedModels)
	if calls := f.sent("config.models.read"); len(calls) != 1 {
		t.Fatalf("模型目录过期后未重读：%q", calls)
	}
	f.click(t, "模型：Opus 5.5")
	f.see(t, "Opus 5.5", "Sonnet 5.5", "更多模型")
	f.notSee(t, "Opus 4.6")
	f.click(t, "更多模型")
	f.clickMenuItem(t, "Opus 4.6")
	got := f.link().Took()
	if len(got) != 1 || got[0].Method != "conv.model" || got[0].JSON() != `{"conv":"w1","value":"claude-opus-4-6"}` {
		t.Fatalf("选旧版本：%+v", got)
	}
	f.push(`"model":"claude-opus-4-6"`)
	f.click(t, "模型：Opus 4.6") // 按钮上换成了它；点开菜单
	texts := f.tt.Texts()
	n := slices.Index(texts, "更多模型")
	for n >= 0 && n+1 < len(texts) && texts[n+1] == "更多模型" { // 读屏名和字各一条
		n++
	}
	if n < 0 || n+1 >= len(texts) || texts[n+1] != "Opus 4.6" {
		t.Fatalf("更多模型旁边没写选中的旧版本：%q", texts)
	}
}

func TestComposerModelButtonLabels(t *testing.T) {
	f := newChatFixture(t)
	f.newChat(t)
	f.push(`"process":true,"reported_model":"claude-opus-5-5","models":` + uitest.ReportedModels)
	f.see(t, "Opus 5.5")
	f.click(t, "模型：Opus 5.5")
	radios := f.itemsByRole(ui.RoleMenuItemRadio)
	if idx := slices.IndexFunc(radios, func(a ui.AccessInfo) bool { return a.Name == "Opus 5.5" }); idx < 0 || !radios[idx].Checked {
		t.Fatalf("应勾选 Opus：%+v", radios)
	}
	f.tt.Key(0, ui.KeyEscape)
	f.tt.Frame()

	f.push(`"model":"default"`)
	f.see(t, "Opus 5.5")

	f.push(`"model":null,"reported_model":"claude-sonnet-4-6"`)
	f.see(t, "Sonnet 4.6")
	f.notSee(t, "默认（Sonnet 4.6）")
	f.click(t, "模型：Sonnet 4.6")
	f.click(t, "更多模型")
	radios = f.itemsByRole(ui.RoleMenuItemRadio)
	if idx := slices.IndexFunc(radios, func(a ui.AccessInfo) bool { return a.Name == "Sonnet 4.6" }); idx < 0 || !radios[idx].Checked {
		t.Fatalf("应勾选 Sonnet：%+v", radios)
	}
	f.tt.Key(0, ui.KeyEscape)
	f.tt.Frame()
	f.clickMenuItem(t, "Opus 5.5")
	if got := f.sent("conv.model"); !slices.Equal(got, []string{`{"conv":"w1","value":"opus"}`}) {
		t.Fatalf("选中模型请求：%q", got)
	}

	f.push(`"model":"opus"`)
	f.see(t, "Opus 5.5")
	f.click(t, "模型：Opus 5.5")
	radios = f.itemsByRole(ui.RoleMenuItemRadio)
	if idx := slices.IndexFunc(radios, func(a ui.AccessInfo) bool { return a.Name == "Opus 5.5" }); idx < 0 || !radios[idx].Checked {
		t.Fatalf("显式选模型时应勾选 Opus 5.5：%+v", radios)
	}
	if idx := slices.IndexFunc(radios, func(a ui.AccessInfo) bool { return a.Name == "默认" }); idx >= 0 {
		t.Fatalf("显式选模型时不应勾选默认：%+v", radios)
	}
}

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

func TestComposerModelMenuDisabledWhenRelayEmpty(t *testing.T) {
	f := newChatFixture(t)
	f.answers["config.models.read"] = `{"relay":"gw","models":[]}`
	f.newChat(t)
	if btn := f.control(t, "模型"); !btn.Disabled {
		t.Fatalf("空列表的中转模型按钮应禁用：%+v", btn)
	}
	f.click(t, "模型")
	f.tt.Key(ui.Alt, ui.KeyM)
	f.tt.Frame()
	if items := f.itemsByRole(ui.RoleMenuItemRadio); len(items) != 0 {
		t.Fatalf("空列表中转不应打开模型菜单：%+v", items)
	}
}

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
	h := hub.New(s, hub.Ports{Conn: d, Files: d, SSHConfig: d}, run, post)
	f := &chatFixture{fixture: newWindow(t, h, run, post, 860), answers: map[string]string{}}
	f.devices, f.win = d, f.shell.window
	f.app.now = func() time.Time { return now }
	h.Now = func() time.Time { return f.app.now() }
	h.Start()
	hubfix.ServeChats(f.devices, f.answers)
	f.id = f.withHosts(t, "box")[0].ID
	f.tt.Frame()

	f.newChat(t)
	if btn := f.control(t, "模型"); btn.Disabled {
		t.Fatalf("切换账号前模型按钮应可点：%+v", btn)
	}
	deferPost = true
	f.hub.Remote(f.id).AccountsFor("").Switch(coreapi.Account{Name: "other"})
	tester.Refresh(f.tt)
	if btn := f.control(t, "模型"); !btn.Disabled {
		t.Fatalf("切换账号中模型按钮应禁用：%+v", btn)
	}
	f.click(t, "模型")
	f.tt.Key(ui.Alt, ui.KeyM)
	f.tt.Frame()
	if items := f.itemsByRole(ui.RoleMenuItemRadio); len(items) != 0 {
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
	tester.Refresh(f.tt)
	if btn := f.control(t, "模型"); btn.Disabled {
		t.Fatalf("切换账号完成后模型按钮应恢复可点：%+v", btn)
	}
	f.click(t, "模型")
	f.see(t, "Opus", "Sonnet")
}

// Antigravity ≥2 个 Orchestrator 预设收进 Orchestrator 子菜单，选中后按钮与用量弹框都写完整名、子菜单旁写短名。
func TestComposerAgyOrchestratorSubmenu(t *testing.T) {
	f := newChatFixture(t)
	f.newChat(t)
	f.link().OnCall(func(c hubtest.Call) (json.RawMessage, error) {
		if c.Method == "config.models.read" && c.Str("harness") == "agy" {
			return json.RawMessage(`{"relay":"","model":"","models":[` +
				`{"id":"gemini-helium","displayName":"Gemini Helium"},` +
				`{"id":"gemini-pro-orchestrator-neon","displayName":"Orchestrator (Neon)"},` +
				`{"id":"gemini-pro-orchestrator","displayName":"Orchestrator (Carbon)"}` +
				`]}`), nil
		}
		return json.RawMessage(`{}`), nil
	})
	f.click(t, "命令行工具：Claude Code")
	f.clickMenuItem(t, "Antigravity")
	f.push(`"harness":"agy"`)
	f.click(t, "模型")
	f.see(t, "Orchestrator", "Helium")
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
	f.push(`"model":"gemini-pro-orchestrator-neon","usage":{"model":"gemini-pro-orchestrator-neon"}`)
	f.see(t, "Orchestrator (Neon)")
	f.click(t, "模型：Orchestrator (Neon)")
	texts := f.tt.Texts()
	n := slices.Index(texts, "Orchestrator")
	for n >= 0 && n+1 < len(texts) && texts[n+1] == "Orchestrator" {
		n++
	}
	if n < 0 || n+1 >= len(texts) || texts[n+1] != "Neon" {
		t.Fatalf("Orchestrator 旁边没写选中的预设：%q", texts)
	}
	f.tt.Key(0, ui.KeyEscape)
	f.tt.Frame()
	f.click(t, "上下文用量")
	f.see(t, "Orchestrator (Neon)")
}

// SetDefaultModel 变更中转默认模型后，必须递增 source.Gen 以刷新缓存的 ModelMenuSpec 按钮文案。
func TestSetDefaultModelInvalidatesModelMenuCache(t *testing.T) {
	f := newChatFixture(t)
	f.answers["config.models.read"] = `{"relay":"gw","model":"relay-a","models":[{"id":"relay-a","displayName":"Relay A"},{"id":"relay-b","displayName":"Relay B"}]}`
	f.newChat(t)
	f.see(t, "Relay A")

	f.hub.SetDefaultModel(f.id, sessionproto.HarnessClaude, f.hub.Remote(f.id), "relay-b")
	tester.Refresh(f.tt)
	f.see(t, "Relay B")
}

func TestComposerModelButtonFollowsReportedModels(t *testing.T) {
	f := newChatFixture(t)
	f.answers["config.models.read"] = `{"relay":"gw","model":"relay-a","models":[{"id":"relay-a","displayName":"Relay A"}]}`
	f.newChat(t)
	f.push(`"process":true,"reported_model":"x-model"`)
	f.see(t, "x-model")
	f.push(`"models":[{"value":"x-model","displayName":"X Model"}]`)
	f.see(t, "X Model")
	f.notSee(t, "x-model")
}

func TestComposerEffortGaugeScalingAndOutOfRangeChosen(t *testing.T) {
	// Gauge(level, 0) 不除零崩溃
	if g := widget.Gauge(0, 0, 0); g == nil {
		t.Fatal("Gauge(0, 0) should return valid SVG")
	}

	f := newChatFixture(t)
	f.newChat(t)
	f.link().OnCall(func(c hubtest.Call) (json.RawMessage, error) {
		if c.Method == "config.models.read" && c.Str("harness") == "agy" {
			return json.RawMessage(`{"relay":"","model":"","models":[` +
				`{"id":"claude-opus-5-5","displayName":"Claude Opus 5.5","supportsEffort":true,"supportedEffortLevels":["low","medium","high"]}` +
				`]}`), nil
		}
		return json.RawMessage(`{}`), nil
	})
	f.click(t, "命令行工具：Claude Code")
	f.clickMenuItem(t, "Antigravity")
	f.push(`"harness":"agy","process":true,"reported_model":"claude-opus-5-5-high","effort":"high"`)

	spec := chat.BuildEffortSpec(f.app.pane.state, "", "", f.hub.ModelLists(f.id, sessionproto.HarnessAgy, f.app.pane.state.Models)...)
	if len(spec.Levels) != 3 || spec.ActiveIndex != 3 {
		t.Fatalf("3-level spec = %+v", spec)
	}
	if got := widget.Gauge(spec.ActiveIndex, len(spec.Levels), 0); got != widget.Gauge(3, 3, 0) || got == widget.Gauge(3, 6, 0) {
		t.Fatalf("gauge icon should scale steps to len(spec.Levels)=3")
	}

	f.push(`"effort":"max"`)
	f.click(t, "思考强度：高")
	f.notSee(t, claudecfg.EffortLabel("max"))
}

// Claude Code 对话的思考强度菜单：核心报了能用才在分隔线下多一项 Ultracode；读屏看到的是勾选框项（开着时勾着），档位那组照旧只有一个勾；
// 点它只发 conv.ultracode；开着时按钮名字补一句。这个进程用不了时没有这一项。
func TestComposerUltracodeToggle(t *testing.T) {
	f := newChatFixture(t)
	f.newChat(t)
	f.replay("turn")
	ultracodeItems := func() []ui.AccessInfo {
		return slices.DeleteFunc(f.itemsByRole(ui.RoleMenuItemCheckBox), func(a ui.AccessInfo) bool { return a.Name != "Ultracode" })
	}

	f.push(`"ultracode":null`)
	f.click(t, "思考强度：中")
	if got := ultracodeItems(); len(got) != 0 {
		t.Fatalf("没报 ultracode 时不该有开关：%+v", got)
	}
	f.click(t, "中")
	f.link().Took()

	f.push(`"ultracode":{"on":false,"available":true}`)
	f.click(t, "思考强度：中")
	if got := ultracodeItems(); len(got) != 1 || got[0].Checked {
		t.Fatalf("关着时：%+v", got)
	}
	f.click(t, "Ultracode")
	if got := f.sent("conv.ultracode"); !slices.Equal(got, []string{`{"conv":"w1","on":true}`}) {
		t.Fatalf("打开：%v", got)
	}

	f.push(`"ultracode":{"on":true,"available":true}`)
	label := locales.ComposerEffortUltracode("思考强度：中")
	f.see(t, label)
	f.click(t, label)
	if got := ultracodeItems(); len(got) != 1 || !got[0].Checked {
		t.Fatalf("开着时：%+v", got)
	}
	if n := len(slices.DeleteFunc(f.itemsByRole(ui.RoleMenuItemRadio), func(a ui.AccessInfo) bool { return !a.Checked })); n != 1 {
		t.Fatalf("档位那组应只有一个勾：%d", n)
	}
	f.click(t, "Ultracode")
	if got := f.sent("conv.ultracode"); !slices.Equal(got, []string{`{"conv":"w1","on":false}`}) {
		t.Fatalf("关掉：%v", got)
	}

	f.push(`"ultracode":{"on":false,"available":false}`)
	f.click(t, "思考强度：中")
	if got := ultracodeItems(); len(got) != 0 {
		t.Fatalf("用不了时不该有开关：%+v", got)
	}
	f.click(t, "中")
	f.link().Took()

	f.push(`"ultracode":{"on":false,"available":true},"reported_model":"plain","models":[{"value":"plain","displayName":"Plain","resolvedModel":"plain","supportsEffort":false}]`)
	f.click(t, "思考强度")
	if got := ultracodeItems(); len(got) != 1 {
		t.Fatalf("模型不支持思考强度时应仍有 Ultracode 开关：%+v", got)
	}
	if radios := f.itemsByRole(ui.RoleMenuItemRadio); len(radios) != 0 {
		t.Fatalf("模型不支持思考强度时不该列档位：%+v", radios)
	}
}

// Codex 对话的思考强度菜单另有一组速度档：列当前模型能用的，勾在生效的那一档；点了发 conv.speed；比标准快时按钮名字补一句。
// 模型只有标准时没有这一组。
func TestComposerSpeedChoices(t *testing.T) {
	f := newChatFixture(t)
	f.newChat(t)
	f.replay("turn")
	model := func(tiers string) string {
		return `"reported_model":"gpt-6.2-sol","models":[{"value":"gpt-6.2-sol","displayName":"GPT-6.2 Sol","resolvedModel":"gpt-6.2-sol",` +
			`"supportsEffort":true,"supportedEffortLevels":["low","medium","high"],"speedTiers":` + tiers + `}]`
	}
	f.push(`"harness":"codex","ultracode":null,"speed":"default",` + model(`["priority","ultrafast"]`))
	const label = "思考强度：中"
	checked := func() []string {
		var names []string
		for _, a := range f.itemsByRole(ui.RoleMenuItemRadio) {
			if a.Checked {
				names = append(names, a.Name)
			}
		}
		return names
	}
	f.click(t, label)
	f.see(t, "标准", "Fast", "Ultrafast")
	if got := checked(); !slices.Equal(got, []string{"中", "标准"}) {
		t.Fatalf("勾着的：%v", got)
	}
	f.link().Took()
	f.click(t, "Ultrafast")
	if got := f.sent("conv.speed"); !slices.Equal(got, []string{`{"conv":"w1","value":"ultrafast"}`}) {
		t.Fatalf("选 Ultrafast：%v", got)
	}

	f.push(`"speed":"ultrafast"`)
	fast := locales.ComposerEffortSpeed(label, "Ultrafast")
	f.see(t, fast)
	f.click(t, fast)
	if got := checked(); !slices.Equal(got, []string{"中", "Ultrafast"}) {
		t.Fatalf("换成 Ultrafast 后勾着的：%v", got)
	}
	f.click(t, "标准")
	if got := f.sent("conv.speed"); !slices.Equal(got, []string{`{"conv":"w1","value":"default"}`}) {
		t.Fatalf("切回标准：%v", got)
	}

	f.push(`"speed":"ultrafast","speed_inherited":true,` + model(`["priority"]`))
	f.click(t, locales.ComposerEffortSpeed(label, "Fast"))
	if got := checked(); !slices.Equal(got, []string{"中", "Fast"}) {
		t.Fatalf("默认 Ultrafast 退档后勾着的：%v", got)
	}
	f.click(t, locales.ComposerEffortSpeed(label, "Fast"))
	f.push(model(`[]`))
	f.click(t, label)
	f.notSee(t, "标准")
}

func TestComposerCodexModesAndSpeed(t *testing.T) {
	f := newChatFixture(t)
	f.newChat(t)
	f.replay("turn")
	f.push(`"harness":"codex","ultracode":null,"reported_model":"astra","models":[{"value":"astra","supportedEffortLevels":["low","high","ultra","persistent"],"speedTiers":["priority"]}],"effort":"ultra","speed":"priority"`)
	f.click(t, locales.ComposerEffortSpeed(locales.ComposerEffortChosen("Ultra"), "Fast"))
	var checked []string
	for _, row := range f.itemsByRole(ui.RoleMenuItemRadio) {
		if row.Name == "默认" {
			t.Fatal("不应出现默认项")
		}
		if row.Checked {
			checked = append(checked, row.Name)
		}
	}
	if !slices.Equal(checked, []string{"Ultra", "Fast"}) {
		t.Fatal(checked)
	}
	f.click(t, "Persistent")
	if got := f.sent("conv.effort"); !slices.Equal(got, []string{`{"conv":"w1","value":"persistent"}`}) {
		t.Fatal(got)
	}
	f.push(`"effort":"persistent","speed":"default"`)
	f.click(t, locales.ComposerEffortChosen("Persistent"))
	f.click(t, "高")
	if got := f.sent("conv.effort"); !slices.Equal(got, []string{`{"conv":"w1","value":"high"}`}) {
		t.Fatal(got)
	}
}

func TestModelShortcutKeepsDraftAndUsesCurrentCatalog(t *testing.T) {
	f := newChatFixture(t)
	f.answers["config.models.read"] = `{"relay":"gw","model":"relay-a","models":[{"id":"relay-a","displayName":"Relay A"},{"id":"relay-b","displayName":"Relay B"}]}`
	f.newChat(t)
	f.tt.Type("原稿")
	f.tt.Key(ui.Alt, ui.KeyM)
	f.tt.Frame()
	f.see(t, "Relay B")
	f.tt.Key(0, ui.KeyEscape)
	f.tt.Frame()
	if !f.tt.Focused(locales.ComposerMessage()) || f.app.pane.draft != "原稿" {
		t.Fatal("关闭模型选择菜单后输入焦点或草稿丢失")
	}
	f.tt.Resize(720, 560)
	f.tt.Key(ui.Alt, ui.KeyM)
	f.tt.Frame()
	f.tt.Key(0, ui.KeyEnd)
	f.tt.Frame()
	f.tt.Key(0, ui.KeyEnter)
	f.tt.Frame()
	if got := f.sent("conv.model"); !slices.Equal(got, []string{`{"conv":"w1","value":"relay-b"}`}) {
		t.Fatalf("模型选择请求 %q", got)
	}
}
