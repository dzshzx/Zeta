package ui

import (
	"context"
	"encoding/json"
	"errors"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/dzshzx/Zeta/helper/sessionproto"
	"github.com/dzshzx/Zeta/hub"
	"github.com/dzshzx/Zeta/hub/appversion"
	"github.com/dzshzx/Zeta/hub/harnesscfg/cfgtest"
	"github.com/dzshzx/Zeta/hub/hubtest"
	"github.com/dzshzx/Zeta/hub/settings"
	"github.com/dzshzx/Zeta/windows/internal/locales"
	"github.com/dzshzx/Zeta/windows/internal/ui/about"
	"github.com/dzshzx/Zeta/windows/internal/ui/uitest"
	"github.com/dzshzx/Zeta/windows/internal/ui/uitest/tester"
	"github.com/dzshzx/Zeta/windows/internal/ui/viewstate"
	"github.com/dzshzx/Zeta/windows/internal/ui/widget"
	"github.com/dzshzx/Zeta/windows/internal/update"
	"github.com/egoist/mygo/ui"
)

// settingsFixture 是设置各页的窗口：假设备的对话连接上，config.*、diag.* 默认返回 {} 桩，调用 ensureServe 后才把它们交给跑在临时 HOME 里的真 zeta-helper serve（cfgtest）；
// accounts.*、quota.* 照 docs/core.md 的格式答。后台的活当场跑，交回主线程的排进队列，until 在测试的 goroutine 上执行。
// 邮箱都是 example.com 的假数据。
type settingsFixture struct {
	*fixture
	serve   *cfgtest.Serve
	posts   chan func()
	updates *fakeUpdates
	// relay 不空时这台在用中转 relay（不是订阅账号）：账号里没有在用的，quota.get 带 relay，conv.quota 被拒。
	relay        string
	resetCredits bool
	consumed     bool
}

func newSettingsFixture(t *testing.T) *settingsFixture {
	t.Helper()
	s, err := settings.Load(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	f := &settingsFixture{posts: make(chan func(), 1000), updates: &fakeUpdates{}}
	d := hubtest.NewDevices()
	d.OnChat = func(l *hubtest.ChatLink) {
		l.Connect()
		l.OnCall(func(c hubtest.Call) (json.RawMessage, error) {
			if c.Method == "conv.open" {
				l.PushAll(hubtest.OpenEmpty(c))
				return nil, nil
			}
			return f.answer(c)
		})
	}
	run := func(fn func()) { fn() }
	post := func(fn func()) { f.posts <- fn }
	h := hub.New(s, hub.Ports{Conn: d, Files: d, SSHConfig: d}, run, post)
	app := newTestApp(t, h, run, post)
	app.now = func() time.Time { return now }
	app.About = &about.Page{Version: appversion.Version{Code: 80, Name: "0.8.0"}, Updates: f.updates, Prefs: s}
	h.Start()
	f.fixture = &fixture{devices: d, hub: h, app: app, tt: tester.NewWith(t, app.View, uitest.WindowWidth, 860, ui.TesterOptions{Now: time.Now()})}
	return f
}

func (f *settingsFixture) ensureServe(t *testing.T) {
	t.Helper()
	if f.serve == nil {
		f.serve = cfgtest.Start(t)
	}
}

func (f *settingsFixture) answer(c hubtest.Call) (json.RawMessage, error) {
	if f.resetCredits && c.Str("harness") == "codex" {
		switch c.Method {
		case "system.cli":
			return json.RawMessage(`{"version":"0.177.3"}`), nil
		case "accounts.list":
			return json.RawMessage(`{"current":{"name":"codex","accountKey":"a","email":"user@example.com","plan":"ChatGPT Pro 200","current":true},"accounts":[{"name":"codex","accountKey":"a","email":"user@example.com","plan":"ChatGPT Pro 200","current":true}]}`), nil
		case "quota.consumeResetCredit":
			if c.Str("key") != "first" || f.consumed {
				return nil, errors.New("过期确认")
			}
			f.consumed = true
			return json.RawMessage(`"reset"`), nil
		case "quota.get", "quota.usage":
			at := time.Now().UTC()
			if f.consumed {
				return json.RawMessage(`{"fresh":true,"snapshot":{"updatedAt":"` + at.Format(time.RFC3339Nano) + `","accountKey":"a","resetCredits":1,"resetKey":"next","windows":[{"kind":"session","label":"5 小时","used":0}]}}`), nil
			}
			return json.RawMessage(`{"fresh":true,"snapshot":{"accountKey":"a","resetCredits":2,"resetKey":"first","subscription":"codex","plan":"ChatGPT Pro 200","updatedAt":"` + at.Format(time.RFC3339) + `","windows":[{"kind":"session","label":"5 小时","labelCode":"quotaSession","used":1,"severity":"critical","resetsAt":"` + at.Add(2*time.Hour).Format(time.RFC3339) + `"},{"kind":"weekly_all","label":"每周 · 全部模型","labelCode":"quotaWeeklyAll","used":0.73,"resetsAt":"` + at.Add(72*time.Hour).Format(time.RFC3339) + `"}]}}`), nil
		}
	}
	switch {
	case strings.HasPrefix(c.Method, "config."), strings.HasPrefix(c.Method, "diag."):
		if f.serve == nil {
			return json.RawMessage("{}"), nil
		}
		return f.serve.Call(context.Background(), c.Method, c.Params)
	case c.Method == "system.cli", c.Method == "system.settings":
		return deviceSystemAnswer(c), nil
	case c.Method == "accounts.list" && f.relay != "":
		return json.RawMessage(`{"current":null,"accounts":[{"name":"agy","email":"a@example.com","subscription":"pro"}],` +
			`"procs":[],"relays":[{"name":"` + f.relay + `","baseUrl":"https://relay.example.com",` +
			`"hasKey":true,"keyEditable":true,"current":true}]}`), nil
	case c.Method == "conv.quota" && f.relay != "":
		return nil, codedErr{"errNoSubscription", "这台设备正在用中转，没有订阅额度"}
	case c.Method == "quota.get" && f.relay != "":
		return json.RawMessage(`{"snapshot":null,"relay":"` + f.relay + `"}`), nil
	case c.Method == "accounts.list":
		return json.RawMessage(`{"current":{"name":"agy","email":"a@example.com","subscription":"pro","current":true},` +
			`"accounts":[{"name":"agy","email":"a@example.com","subscription":"pro","current":true},` +
			`{"name":"agy-b","email":"b@example.com","subscription":"pro"}],"procs":[],"blocker":""}`), nil
	case c.Method == "conv.quota":
		return json.RawMessage(`{"rate_limits_available":true}`), nil
	case c.Method == "quota.get", c.Method == "quota.usage":
		at := time.Now() // 测试窗口和额度应答使用同一时钟
		updated := at
		if c.Method == "quota.get" {
			updated = at.Add(-5 * time.Minute) // 主机存着的数已陈旧，触发向进程问一次最新额度
		}
		reset := at.Add(2 * time.Hour).UTC().Format(time.RFC3339)
		return json.RawMessage(`{"fresh":true,"snapshot":{"windows":[` +
			`{"kind":"weekly_all","label":"每周 · 全部模型","labelCode":"quotaWeeklyAll","used":0.86,"resetsAt":"` + reset + `","severity":"warning","active":true},` +
			`{"kind":"five_hour","label":"5 小时","labelCode":"quotaSession","used":0.3,"resetsAt":"` + reset + `","severity":"normal"}],` +
			`"subscription":"max","updatedAt":"` + updated.UTC().Format(time.RFC3339) + `"}}`), nil
	}
	return nil, errors.New("不认识的方法 " + c.Method)
}

func (f *settingsFixture) until(t *testing.T, what string, done func() bool) {
	t.Helper()
	uitest.Until(t, f.tt, f.posts, what, 30*time.Second, done)
}

type fakeUpdates struct {
	available bool
	updated   int
}

func (u *fakeUpdates) Enabled() bool { return true }
func (u *fakeUpdates) Status() update.Status {
	if !u.available {
		return update.Status{Phase: update.UpToDate}
	}
	return update.Status{Phase: update.Available, Manifest: &update.Manifest{VersionCode: 90, VersionName: "0.9.0",
		Notes: "- 设置页接上了", PublishedAt: "2026-11-22T08:00:00Z", MSI: &update.Package{File: "Zeta-v0.9.0.msi", Size: 48 << 20}}}
}
func (u *fakeUpdates) Check()  {}
func (u *fakeUpdates) Update() { u.updated++ }
func (u *fakeUpdates) Cancel() {}

func TestSettingsPage(t *testing.T) {
	f := newSettingsFixture(t)
	f.withHosts(t, "box")
	f.click(t, "设置")
	// 侧栏换成设置的分类，右边是常规；各台的额度标在分类上
	f.until(t, "读到额度", func() bool { return f.shows("已用 86%") })
	f.see(t, "返回应用", "常规", "设备", "box", "添加设备", "关于", "外观", "主题模式", "跟随系统", "快捷键", "Ctrl+N")
	f.notSee(t, "修登录页", "有新版本")

	f.press(t, "主题模式")
	f.click(t, "深色")
	if dark, set := f.hub.Settings().Dark(); !set || !dark {
		t.Fatalf("外观没存上：%v %v", dark, set)
	}
	f.see(t, "深色")

	// 语言：默认跟随系统，菜单里是文字表里的几种、各用自己的写法；选了交给 mygo（这里是内存里的），按钮上换成它
	f.press(t, "语言")
	f.clickMenuItem(t, "English")
	if got := f.app.Language.Chosen(); got != "en" {
		t.Fatalf("选了 English，记下的是 %q", got)
	}
	f.see(t, "English")
	f.press(t, "语言")
	f.see(t, "简体中文")
	f.clickMenuItem(t, "跟随系统")
	if got := f.app.Language.Chosen(); got != "" {
		t.Fatalf("选回跟随系统，记下的是 %q", got)
	}

	// 有新版本时「关于」标出来，点进关于页能更新
	f.updates.available = true
	tester.Refresh(f.tt)
	f.see(t, "有新版本 0.9.0")
	f.click(t, "关于")
	if f.app.page != pageAbout {
		t.Fatalf("没进关于页：%q", f.app.page)
	}
	f.see(t, "新版本", "Zeta 0.9.0", "设置页接上了", "0.8.0", locales.SettingsUnofficial())
	f.click(t, "更新")
	if f.updates.updated != 1 {
		t.Fatal("点了更新没开始")
	}

	f.click(t, "添加设备")
	f.see(t, "从 SSH 配置导入", "手动添加")
	// Esc 回到对话
	f.tt.Key(0, ui.KeyEscape)
	f.tt.Frame()
	if f.app.page != pageHome {
		t.Fatalf("Esc 以后在 %q", f.app.page)
	}
	f.click(t, "设置")
	f.click(t, "返回应用")
	if f.app.page != pageHome {
		t.Fatalf("返回应用以后在 %q", f.app.page)
	}
}

func TestDevicePageOpensItsAccounts(t *testing.T) {
	f := newSettingsFixture(t)
	hosts := f.withHosts(t, "box", "lab")
	f.click(t, "设置")
	// 账号与额度不单列一组：侧栏只有设备，额度写在设备行上；设备页的工具列表写着各工具的版本和额度，点进工具页再一行进它
	f.until(t, "读到额度", func() bool { return f.shows("已用 86%") })
	f.notSee(t, "账号与额度")
	f.clickButton(t, "lab", 0)
	f.see(t, "命令行工具", "默认命令行工具", "这台设备", "自动生成对话标题", "闲置超时", "连接", "检查连接")
	f.until(t, "工具列表读到版本和额度", func() bool {
		return f.shows("1.4.2 · 额度已用 86%") && f.shows("未安装") && f.shows("30 分钟")
	})
	f.clickButton(t, "Antigravity", 0)
	if f.app.edit.tool != sessionproto.HarnessAgy || f.app.cfg == nil {
		t.Fatalf("没进 Antigravity 的工具页：%q", f.app.edit.tool)
	}
	f.see(t, "账号与程序", "账号与额度", "新对话默认设置", "Antigravity 配置")
	f.notSee(t, "检查连接", "闲置超时", "默认命令行工具", "自动生成对话标题")
	f.click(t, "账号与额度")
	if f.app.page != pageDevice || f.app.acct == nil || f.app.device != hosts[1].ID {
		t.Fatalf("page %q, device %q", f.app.page, f.app.device)
	}
	f.until(t, "账号页读完", func() bool { return f.shows("b@example.com") && f.shows("每周 · 全部模型") })
	f.see(t, "lab · 账号与额度", "订阅额度", "每周 · 全部模型", "当前", "切换", "刷新")
	f.notSee(t, "Esc") // 这里 Esc 回工具页，「返回应用」旁边不标

	// 返回键和 Esc 都回到那台的工具页（工具页的状态留着，不重新读），工具页上 Esc 回设备首页，首页上再按 Esc 才回到对话
	cfg := f.app.cfg
	f.click(t, "返回")
	if f.app.page != pageDevice || f.app.acct != nil || f.app.device != hosts[1].ID || f.app.edit.tool != sessionproto.HarnessAgy {
		t.Fatalf("返回到了 page %q, device %q, tool %q", f.app.page, f.app.device, f.app.edit.tool)
	}
	if f.app.cfg != cfg {
		t.Fatal("返回工具页时重建了配置页")
	}
	f.see(t, "账号与额度")
	f.notSee(t, "Esc")
	f.click(t, "账号与额度")
	f.tt.Key(0, ui.KeyEscape)
	f.tt.Frame()
	if f.app.page != pageDevice || f.app.acct != nil || f.app.edit.tool != sessionproto.HarnessAgy {
		t.Fatalf("Esc 以后在 %q，账号页开着：%v，工具页 %q", f.app.page, f.app.acct != nil, f.app.edit.tool)
	}
	f.tt.Key(0, ui.KeyEscape)
	f.tt.Frame()
	if f.app.page != pageDevice || f.app.edit.tool != "" {
		t.Fatalf("工具页上 Esc 以后在 %q，工具页 %q", f.app.page, f.app.edit.tool)
	}
	f.see(t, "检查连接", "Esc")
	f.clickButton(t, "Antigravity", 0) // 再点进去不重建
	if f.app.cfg != cfg {
		t.Fatal("再进工具页时重建了配置页")
	}
	f.click(t, "返回")
	f.tt.Key(0, ui.KeyEscape)
	f.tt.Frame()
	if f.app.page != pageHome {
		t.Fatalf("设备页上 Esc 以后在 %q", f.app.page)
	}
}

func TestDevicePageShowsHarnessConfig(t *testing.T) {
	f := newSettingsFixture(t)
	f.ensureServe(t)
	f.serve.Write(t, ".gemini/antigravity-cli/settings.json", `{"model":"gemini-4-neon"}`)
	x := f.withHosts(t, "box")[0]
	f.tt.Resize(uitest.WindowWidth, 1800)
	f.click(t, "设置")
	f.clickButton(t, "box", 0)
	if f.app.page != pageDevice || f.app.device != x.ID {
		t.Fatalf("page %q, device %q", f.app.page, f.app.device)
	}
	f.see(t, "命令行工具", "默认命令行工具", "Antigravity", "Codex", "这台设备", "自动生成对话标题", "闲置超时", "连接", "检查连接", "删除设备")
	assertTextOrder(t, f.tt.Texts(), "命令行工具", "默认命令行工具", "这台设备", "自动生成对话标题", "闲置超时", "连接", "删除设备")
	f.notSee(t, "默认模型", "Antigravity 配置")
	f.clickButton(t, "Antigravity", 0)
	f.until(t, "读到新对话默认", func() bool { return f.shows("新对话默认设置") })
	f.see(t, "box", "账号与程序", "账号与额度", "新对话默认设置", "默认模型", "Antigravity 配置", "规则与指令", "工具权限")
	assertTextOrder(t, f.tt.Texts(), "账号与程序", "账号与额度", "新对话默认设置", "Antigravity 配置")
	f.notSee(t, "检查连接", "默认命令行工具", "自动生成对话标题", "删除设备")

	f.click(t, "规则与指令")
	f.notSee(t, "Esc")
	f.click(t, "返回")
	f.see(t, "Antigravity 配置")
	f.notSee(t, "Esc")
	if f.app.page != pageDevice || f.app.edit.tool != sessionproto.HarnessAgy {
		t.Fatalf("返回到了 %q，工具页 %q", f.app.page, f.app.edit.tool)
	}
	f.click(t, "规则与指令")
	f.tt.Key(0, ui.KeyEscape)
	f.tt.Frame()
	if f.app.page != pageDevice || f.app.cfg.Open() || f.app.edit.tool != sessionproto.HarnessAgy {
		t.Fatalf("Esc 以后 page=%q cfgOpen=%v tool=%q", f.app.page, f.app.cfg.Open(), f.app.edit.tool)
	}
	f.tt.Key(0, ui.KeyEscape)
	f.tt.Frame()
	if f.app.page != pageDevice || f.app.edit.tool != "" {
		t.Fatalf("工具页 Esc 以后 page=%q tool=%q", f.app.page, f.app.edit.tool)
	}
	f.see(t, "检查连接", "Esc")
	f.tt.Key(0, ui.KeyEscape)
	f.tt.Frame()
	if f.app.page != pageHome {
		t.Fatalf("设备页再按 Esc 后在 %q", f.app.page)
	}
}

func TestUsagePopoverShowsQuota(t *testing.T) {
	f := newSettingsFixture(t)
	x := f.withHosts(t, "box")[0]
	f.click(t, "新对话")
	f.until(t, "打开新对话", func() bool { c := f.hub.Conv(f.hub.ForegroundID()); return c != nil && c.Conv != nil })
	for _, line := range hubtest.Recorded("turn", f.hub.Conv(f.hub.ForegroundID()).Conv.Name()) {
		f.devices.Chat(x.ID).Push(line)
	}
	f.until(t, "答完一轮", func() bool { return f.shows("上下文用量：0%") })
	f.devices.Chat(x.ID).Took()
	f.click(t, "上下文用量：0%")
	f.until(t, "额度", func() bool { return f.shows("每周 · 全部模型") && f.shows("刚刚更新") })
	f.see(t, "订阅额度", "Max", "86%", "上下文", "本对话累计 · 1 轮")
	var methods []string
	for _, c := range f.devices.Chat(x.ID).Took() {
		methods = append(methods, c.Method)
	}
	if strings.Join(methods, " ") != "quota.get conv.quota quota.usage" {
		t.Fatalf("问额度：%v", methods)
	}
}

func TestUpdateNotice(t *testing.T) {
	f := newFixture(t)
	f.app.About = &about.Page{Version: appversion.Version{Code: 80, Name: "0.8.0"}, Updates: &fakeUpdates{available: true}, Prefs: f.hub.Settings()}
	f.app.ShowUpdate("0.9.0")
	tester.Refresh(f.tt)
	f.see(t, "Zeta 0.9.0 已发布，可在设置中更新", "查看")
	f.click(t, "查看")
	if f.app.page != pageAbout {
		t.Fatalf("没进关于页：%q", f.app.page)
	}
	f.notSee(t, "Zeta 0.9.0 已发布，可在设置中更新")
	f.app.ShowUpdate("0.9.0")
	tester.Refresh(f.tt)
	f.clickButton(t, "关闭提示", 0)
	f.tt.Frame()
	f.notSee(t, "Zeta 0.9.0 已发布，可在设置中更新")
}

// 几何回归：updateBar 的「查看」与关闭按钮同为 32 DIP，关闭按钮悬停提示气泡清晰浮于卡片顶边框之上不压边。
func TestUpdateBarCloseTooltipAndHeight(t *testing.T) {
	f := newFixture(t)
	f.app.About = &about.Page{Version: appversion.Version{Code: 80, Name: "0.8.0"}, Updates: &fakeUpdates{available: true}, Prefs: f.hub.Settings()}
	f.app.ShowUpdate("0.9.0")
	tester.Refresh(f.tt)

	viewBtn, ok := f.tt.AccessByRole(ui.RoleButton, "查看")
	if !ok {
		t.Fatalf("未找到查看按钮：%q", f.tt.Texts())
	}
	closeBtn, ok := f.tt.AccessByRole(ui.RoleButton, "关闭提示")
	if !ok {
		t.Fatalf("未找到关闭提示按钮：%q", f.tt.Texts())
	}
	if math.Abs(float64(viewBtn.Bounds.H-widget.ControlMD)) > 0.5 || math.Abs(float64(viewBtn.Bounds.H-closeBtn.Bounds.H)) > 0.5 {
		t.Errorf("updateBar 按钮高度不一致：查看=%.1f 关闭=%.1f（期望 %.0f）", viewBtn.Bounds.H, closeBtn.Bounds.H, widget.ControlMD)
	}

	f.tt.MoveTo(closeBtn.Bounds.Center())
	f.tt.Advance(time.Second)
	tip, ok := f.tt.AccessByRole(ui.RoleTooltip, "")
	if !ok {
		t.Fatalf("关闭按钮悬停未显示提示气泡：%q", f.tt.Texts())
	}
	// update-bar 顶部内边距为 8 DIP，卡片顶边框位于 closeBtn.Y - 8；气泡底边应严格浮在顶边框之上。
	barTop := closeBtn.Bounds.Y - 8
	if tip.Bounds.Y+tip.Bounds.H > barTop-4 {
		t.Errorf("关闭按钮提示气泡 %v 压近或压住 updateBar 顶边框 %.1f（close=%v）", tip.Bounds, barTop, closeBtn.Bounds)
	}
}

type codedErr struct{ code, msg string }

func (e codedErr) Error() string { return e.msg }
func (e codedErr) Code() string  { return e.code }

func TestRelayHidesQuota(t *testing.T) {
	f := newSettingsFixture(t)
	f.relay = "cpa"
	x := f.withHosts(t, "box")[0]
	f.click(t, "新对话")
	f.until(t, "打开新对话", func() bool { c := f.hub.Conv(f.hub.ForegroundID()); return c != nil && c.Conv != nil })
	for _, line := range hubtest.Recorded("turn", f.hub.Conv(f.hub.ForegroundID()).Conv.Name()) {
		f.devices.Chat(x.ID).Push(line)
	}
	f.until(t, "答完一轮", func() bool { return f.shows("上下文用量：0%") })
	f.devices.Chat(x.ID).Took()
	f.click(t, "上下文用量：0%")
	f.until(t, "读完", func() bool {
		r := f.hub.Remote(x.ID)
		return !r.QuotaFor(sessionproto.HarnessAgy).Refreshing() && r.QuotaFor(sessionproto.HarnessAgy).Relay() == "cpa"
	})
	f.see(t, "上下文", "本对话累计 · 1 轮")
	f.notSee(t, "订阅额度", "86%", "Max")
	for _, c := range f.devices.Chat(x.ID).Took() {
		if c.Method == "conv.quota" || c.Method == "quota.usage" {
			t.Fatalf("在用中转时问了额度：%s", c.Method)
		}
	}

	f.click(t, "上下文用量：0%")
	f.click(t, "设置")
	f.until(t, "读到中转", func() bool { return f.shows("中转 cpa") })
	f.notSee(t, "已用 86%")
	f.click(t, "中转 cpa") // 侧栏那台：进设备页，工具列表不写额度；工具页里「账号与额度」一行写着中转
	f.until(t, "设备页读到版本", func() bool { return f.app.page == pageDevice && f.shows("检查连接") && f.shows("1.4.2") })
	f.notSee(t, "额度已用")
	f.clickButton(t, "Antigravity", 0)
	f.see(t, "中转 cpa")
	f.click(t, "账号与额度")
	f.until(t, "账号页", func() bool { return f.shows("添加中转") })
	f.see(t, "cpa", "当前", "https://relay.example.com", "a@example.com")
	f.notSee(t, "每周 · 全部模型", "还没有登录")
	if f.shows("订阅额度") || f.shows("刷新") { // 中转一组的说明里也有「订阅额度」几个字，按整段比
		t.Fatalf("在用中转还显示额度：%q", f.tt.Texts())
	}
}

func TestAutoLoadRemoteImagesSwitch(t *testing.T) {
	f := newFixture(t)
	f.click(t, "设置")
	f.see(t, "对话", "自动加载网络图片")
	f.press(t, "自动加载网络图片")
	if !f.hub.Settings().AutoLoadRemoteImages() {
		t.Fatal("开关没存上")
	}
}

func TestTranslucentSwitchSavesBeforeRefresh(t *testing.T) {
	f := newFixture(t)
	f.click(t, "设置")
	// 窗口在刷新时把半透明设置同步给毛玻璃，不能等下一次操作才生效。
	var translucent bool
	tester.Update(f.tt, func() {
		viewstate.BeforeRefresh(func() {
			f.app.syncModel()
			translucent = f.hub.Settings().Translucent()
		})
	})
	if !translucent {
		t.Fatal("半透明默认应当开启")
	}
	f.press(t, locales.SettingsTranslucent())
	if translucent {
		t.Fatal("关闭半透明后，窗口刷新时仍读到旧值")
	}
}

func TestWrapLinesSwitch(t *testing.T) {
	f := newFixture(t)
	if !f.hub.Settings().WrapLines() {
		t.Fatal("默认应开启代码与文本框自动折行")
	}
	f.click(t, "设置")
	f.see(t, "对话", "代码与文本框自动折行")
	f.press(t, "代码与文本框自动折行")
	if f.hub.Settings().WrapLines() {
		t.Fatal("关闭后全局设置应持久为 false")
	}
	f.press(t, "代码与文本框自动折行")
	if !f.hub.Settings().WrapLines() {
		t.Fatal("再次开启后全局设置应持久为 true")
	}
}

func TestBusySendModeSetting(t *testing.T) {
	f := newFixture(t)
	if err := f.hub.Settings().SetBusySendMode(settings.BusySendAfterTurn); err != nil {
		t.Fatal(err)
	}
	f.click(t, "设置")
	f.see(t, "回复中发送新消息", "整轮回复完成后发送")

	f.press(t, "回复中发送新消息")
	f.see(t, "当前步骤完成后发送", "立即打断并发送", "整轮回复完成后发送")
	f.clickMenuItem(t, "立即打断并发送")
	if got := f.hub.Settings().BusySendMode(); got != settings.BusySendInterrupt {
		t.Fatalf("BusySendMode = %q, want %q", got, settings.BusySendInterrupt)
	}
	f.see(t, "立即打断并发送")

	f.press(t, "回复中发送新消息")
	f.clickMenuItem(t, "当前步骤完成后发送")
	if got := f.hub.Settings().BusySendMode(); got != settings.BusySendAfterStep {
		t.Fatalf("BusySendMode = %q, want %q", got, settings.BusySendAfterStep)
	}
	f.see(t, "当前步骤完成后发送")
}

func TestSettingsResetCredit(t *testing.T) {
	f := newSettingsFixture(t)
	f.resetCredits = true
	f.withHosts(t, "workstation")
	f.click(t, "设置")
	f.until(t, "读到额度", func() bool { return f.shows("已用 86%") })
	f.clickButton(t, "workstation", 0)
	f.until(t, "工具版本", func() bool { return f.shows("30 分钟") })
	f.clickButton(t, "Codex", 0)
	f.click(t, "账号与额度")
	f.until(t, "账号页", func() bool { return f.shows("user@example.com") && f.shows("使用") })
	f.click(t, "使用")
	f.see(t, "使用 1 张重置卡？", "取消")
	f.click(t, "取消")
	if f.consumed {
		t.Fatal("取消后仍然使用了重置卡")
	}
	f.click(t, "使用")
	f.see(t, "使用 1 张重置卡？")
	f.click(t, "使用")
	f.until(t, "刷新余额", func() bool { return f.shows("重置卡 · 剩余 1 张") })
	f.see(t, "0%", "已使用 1 张重置卡，额度已重置。")
}

func TestSettingsArchivedAutomationsSection(t *testing.T) {
	// 无归档项时不显示该分组
	empty := newSettingsFixture(t)
	empty.app.open(pageSettings)
	tester.Refresh(empty.tt)
	if empty.shows(locales.SettingsArchivedAutomations()) {
		t.Fatal("无历史归档项时不应展示已归档自动化分组")
	}

	// 有归档项时只读展示任务与规则
	dir := t.TempDir()
	rawTasks := `[{"id":"arch-t1","name":"旧日报任务","prompt":"写日报","backend":"r-1","harness":"claude","enabled":false,"archived":true}]`
	rawRules := `[{"id":"arch-n1","name":"旧通知规则","prompt":"总结","backend":"r-1","harness":"claude","enabled":false,"archived":true}]`
	tasksEntry, _ := json.Marshal(rawTasks)
	rulesEntry, _ := json.Marshal(rawRules)
	data, err := json.Marshal(map[string]any{
		"schemaVersion":  map[string]any{"t": "i", "v": 2},
		"scheduledTasks": map[string]any{"t": "s", "v": json.RawMessage(tasksEntry)},
		"notifyRules":    map[string]any{"t": "s", "v": json.RawMessage(rulesEntry)},
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "zeta.json"), data, 0o600); err != nil {
		t.Fatal(err)
	}
	s, err := settings.Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(s.ArchivedScheduledTasks()) != 1 || len(s.ArchivedNotifyRules()) != 1 {
		t.Fatalf("期望读出 1 条归档任务和 1 条归档规则，实际 %d / %d", len(s.ArchivedScheduledTasks()), len(s.ArchivedNotifyRules()))
	}
	run := func(fn func()) { fn() }
	post := func(fn func()) { fn() }
	d := hubtest.NewDevices()
	h := hub.New(s, hub.Ports{Conn: d, Files: d, SSHConfig: d}, run, post)
	app := newTestApp(t, h, run, post)
	app.now = func() time.Time { return now }
	h.Start()
	tt := tester.NewWith(t, app.View, uitest.WindowWidth, 1200, ui.TesterOptions{Now: time.Now()})
	app.open(pageSettings)
	tester.Refresh(tt)
	texts := strings.Join(tt.Texts(), "\n")
	for _, want := range []string{
		locales.SettingsArchivedAutomations(),
		"旧日报任务",
		locales.SettingsArchivedScheduledTask("claude"),
		"旧通知规则",
		locales.SettingsArchivedNotifyRule("claude"),
	} {
		if !strings.Contains(texts, want) {
			t.Fatalf("设置页缺少只读归档文案 %q，实际：%s", want, texts)
		}
	}
}

func assertTextOrder(t *testing.T, texts []string, want ...string) {
	t.Helper()
	pos := -1
	for _, target := range want {
		found := -1
		for i := pos + 1; i < len(texts); i++ {
			if texts[i] == target {
				found = i
				break
			}
		}
		if found < 0 {
			t.Fatalf("未按顺序找到 %q（前一项位置 %d）：%q", target, pos, texts)
		}
		pos = found
	}
}
