package ui

import (
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/dzshzx/Zeta/client/hostlink"
	"github.com/dzshzx/Zeta/client/sshlink"
	"github.com/dzshzx/Zeta/helper/coreapi"
	"github.com/dzshzx/Zeta/helper/sessionproto"
	"github.com/dzshzx/Zeta/hub"
	"github.com/dzshzx/Zeta/hub/hubtest"
	"github.com/dzshzx/Zeta/windows/internal/locales"
	"github.com/dzshzx/Zeta/windows/internal/ui/uitest"
	"github.com/dzshzx/Zeta/windows/internal/ui/uitest/hubfix"
	"github.com/dzshzx/Zeta/windows/internal/ui/uitest/tester"
	"github.com/egoist/mygo/ui"
)

type fixture struct {
	devices *hubtest.Devices
	hub     *hub.Hub
	app     *App
	tt      *ui.Tester
}

var now = time.Date(2026, 11, 22, 15, 0, 0, 0, time.Local)

func newFixture(t *testing.T) *fixture {
	t.Helper()
	f := &fixture{}
	post := func(fn func()) {
		if f.tt == nil {
			fn()
			return
		}
		tester.Post(f.tt, fn)
	}
	d, h := hubfix.HubWithPost(t, post)
	app := newTestApp(t, h, func(fn func()) { fn() }, post)
	app.now = func() time.Time { return now }
	h.Start()
	f.devices, f.hub, f.app = d, h, app
	f.tt = tester.New(t, app.View, uitest.WindowWidth, 860)
	return f
}

func (f *fixture) withHosts(t *testing.T, names ...string) []sshlink.Host {
	t.Helper()
	hosts := hubfix.AddHosts(t, f.hub, f.devices, names...)
	tester.Refresh(f.tt)
	return hosts
}

func (f *fixture) click(t *testing.T, text string) { t.Helper(); uitest.Click(t, f.tt, text) }

func (f *fixture) see(t *testing.T, texts ...string) { t.Helper(); uitest.See(t, f.tt, texts...) }

func (f *fixture) notSee(t *testing.T, texts ...string) { t.Helper(); uitest.NotSee(t, f.tt, texts...) }

func (f *fixture) shows(text string) bool { return uitest.Shows(f.tt, text) }

func (f *fixture) showsPrefix(text string) bool { return uitest.ShowsPrefix(f.tt, text) }

func (f *fixture) press(t *testing.T, name string) { t.Helper(); uitest.Press(t, f.tt, name) }
func at(hours int) int64 {
	return time.Date(2026, 11, 22, hours, 0, 0, 0, time.Local).UnixMilli()
}

func TestFirstRunAddsADeviceFromTheSSHConfig(t *testing.T) {
	f := newFixture(t)
	f.devices.Config = []string{"box", "localhost", "lab"}
	f.devices.KeyList = []string{"~/.ssh/id_ed25519", "~/.ssh/work"}
	f.see(t, "暂无设备", "添加设备")
	f.click(t, "添加设备")
	f.see(t, "从 SSH 配置导入", "box", "lab", "自动选择", locales.DevicesFooter())
	f.notSee(t, "localhost")
	if f.shows("已添加") {
		t.Error("added hosts listed before any was added")
	}
	f.click(t, "自动选择")
	f.click(t, "work")
	if f.app.add.key != "~/.ssh/work" {
		t.Fatalf("key %q", f.app.add.key)
	}
	if err := f.tt.Click("添加"); err != nil {
		t.Fatal(err)
	}
	fp := sshlink.Fingerprint(f.devices.HostKey())
	f.see(t, locales.DevicesVerifyTitle(), "box", "ssh-ed25519", fp, locales.DevicesTrustAndAdd(), locales.CommonCancel())
	if len(f.hub.Hosts()) != 0 || len(f.devices.Probed()) != 0 {
		t.Fatalf("added or authenticated before confirm: hosts=%v probed=%v", f.hub.Hosts(), f.devices.Probed())
	}
	f.click(t, locales.DevicesTrustAndAdd())
	f.see(t, locales.DevicesAdded("box"), f.devices.Found("box").Summary()+" · "+locales.DevicesSummaryKey("work"), locales.DevicesSummaryFingerprint(fp))
	f.click(t, "好")
	x := f.hub.Hosts()[0]
	if x.Target != "box" || x.Key != "~/.ssh/work" || f.hub.Backend() != x.ID {
		t.Errorf("host %+v", x)
	}
	if len(f.devices.Probed()) != 1 || f.devices.Probed()[0] != "box" || f.devices.ProbedKeys()[0] != "~/.ssh/work" {
		t.Errorf("probed %v keys %v", f.devices.Probed(), f.devices.ProbedKeys())
	}
	f.see(t, "已添加", "lab")
	if f.tt.HasText("暂无设备") {
		t.Error("sidebar still empty")
	}
	f.devices.Push(x.ID, hostlink.SessionsUpdate{Full: true})
	f.click(t, "返回应用")
	f.see(t, "暂无对话")
}

func TestManualAddExplainsWhatWentWrong(t *testing.T) {
	f := newFixture(t)
	f.devices.Probes["zeta@lab:2222"] = hubtest.Probe{Err: sshlink.Problem("连接被拒绝（该端口未运行 SSH 服务）")}
	f.app.open(pageDevices)
	tester.Refresh(f.tt)
	f.click(t, "地址")
	f.tt.Type("bad address")
	if f.app.add.draft != "bad address" {
		t.Fatalf("typed %q", f.app.add.draft)
	}
	if b, ok := f.tt.AccessByRole(ui.RoleButton, "添加"); !ok || !b.Disabled {
		t.Errorf("add enabled for a bad address: %+v", b)
	}
	f.app.add.draft = " ssh://zeta@lab:2222/ "
	tester.Refresh(f.tt)
	f.click(t, "添加")
	f.see(t, "无法添加「zeta@lab:2222」", "连接被拒绝（该端口未运行 SSH 服务）")
	if len(f.hub.Hosts()) != 0 || len(f.devices.Probed()) != 0 {
		t.Errorf("hosts %v, probed %v", f.hub.Hosts(), f.devices.Probed())
	}
}

func TestAddDeviceCancelBeforeConfirmDoesNotProbeOrAdd(t *testing.T) {
	f := newFixture(t)
	f.devices.Config = []string{"box"}
	f.app.open(pageDevices)
	tester.Refresh(f.tt)
	f.click(t, locales.CommonAdd())
	fp := sshlink.Fingerprint(f.devices.HostKey())
	f.see(t, locales.DevicesVerifyTitle(), "box", "ssh-ed25519", fp, locales.DevicesTrustAndAdd(), locales.CommonCancel())
	f.click(t, locales.CommonCancel())
	f.notSee(t, locales.DevicesVerifyTitle())
	if len(f.devices.Probed()) != 0 || len(f.hub.Hosts()) != 0 {
		t.Fatalf("cancel must not probe or add: probed=%v hosts=%v", f.devices.Probed(), f.hub.Hosts())
	}
	if f.app.add.pendingTarget != "" || f.app.add.pendingKey != "" || f.app.add.pendingHostKey != "" ||
		f.app.add.pendingFingerprint != "" || f.app.add.pendingAlgorithm != "" {
		t.Fatalf("pending state not cleared: %+v", f.app.add)
	}
}

func TestAddDeviceRejectsHostKeyChangeBetweenSteps(t *testing.T) {
	f := newFixture(t)
	f.devices.Config = []string{"box"}
	f.app.open(pageDevices)
	tester.Refresh(f.tt)
	oldFP := sshlink.Fingerprint(f.devices.HostKey())
	fresh := hubtest.NewDevices().HostKey()
	newFP := sshlink.Fingerprint(fresh)
	moved := f.devices.Found("box")
	moved.HostKey = fresh

	// 第 1 次：确认后密钥变更，点取消不入库且不再探测。
	f.click(t, locales.CommonAdd())
	f.see(t, locales.DevicesVerifyTitle(), oldFP)
	f.devices.Probes["box"] = hubtest.Probe{Found: moved}
	f.click(t, locales.DevicesTrustAndAdd())
	if len(f.hub.Hosts()) != 0 || len(f.devices.Probed()) != 1 {
		t.Fatalf("changed key must be rejected: hosts=%v probed=%v", f.hub.Hosts(), f.devices.Probed())
	}
	f.see(t, locales.DevicesVerifyChangedTitle(), oldFP, "ssh-ed25519", newFP, locales.DevicesTrustNewAndAdd(), locales.CommonCancel())
	f.click(t, locales.CommonCancel())
	f.notSee(t, locales.DevicesVerifyChangedTitle())
	if len(f.hub.Hosts()) != 0 || len(f.devices.Probed()) != 1 {
		t.Fatalf("cancel after change must not add or reprobe: hosts=%v probed=%v", f.hub.Hosts(), f.devices.Probed())
	}

	// 第 2 次：再次触发变更提示后，用户显式基于新指纹重新确认，钉扎新密钥认证通过后才入库。
	delete(f.devices.Probes, "box")
	f.click(t, locales.CommonAdd())
	f.see(t, locales.DevicesVerifyTitle(), oldFP)
	f.devices.Probes["box"] = hubtest.Probe{Found: moved}
	f.click(t, locales.DevicesTrustAndAdd())
	f.see(t, locales.DevicesVerifyChangedTitle(), newFP)
	f.click(t, locales.DevicesTrustNewAndAdd())
	f.see(t, locales.DevicesAdded("box"))
	hosts := f.hub.Hosts()
	if len(hosts) != 1 || hosts[0].HostKey != fresh {
		t.Fatalf("expected added host pinned to new key, got %+v", hosts)
	}
}

func TestLateHostKeyFetchIgnoredAfterLeaveOrSwitch(t *testing.T) {
	f := newFixture(t)
	f.devices.Config = []string{"box", "lab"}
	labKey := hubtest.NewDevices().HostKey()
	labFound := f.devices.Found("lab")
	labFound.HostKey = labKey
	f.devices.Probes["lab"] = hubtest.Probe{Found: labFound}
	f.app.open(pageDevices)
	tester.Refresh(f.tt)

	// 场景 1：离开页面后，迟到的指纹结果被忽略。
	var finishBox func()
	run := f.app.run
	f.app.run = func(fn func()) { finishBox = fn }
	f.click(t, locales.CommonAdd())
	f.app.run = run
	if finishBox == nil {
		t.Fatal("未发出取指纹请求")
	}
	f.see(t, locales.DevicesFetchingFingerprint())
	f.app.open(pageSettings)
	tester.Refresh(f.tt)
	finishBox()
	tester.Refresh(f.tt)
	f.notSee(t, locales.DevicesVerifyTitle())
	if f.app.add.confirming || f.app.add.pendingHostKey != "" || len(f.devices.Probed()) != 0 || len(f.hub.Hosts()) != 0 {
		t.Fatalf("late fetch leaked after leaving page: %+v probed=%v hosts=%v", f.app.add, f.devices.Probed(), f.hub.Hosts())
	}

	// 场景 2：切换目标后，旧目标迟到的指纹结果不覆盖新目标状态。
	f.app.open(pageDevices)
	tester.Refresh(f.tt)
	var finishLab func()
	finishBox = nil
	f.app.run = func(fn func()) { finishBox = fn }
	f.app.fetchHostKey("box", "")
	f.app.run = func(fn func()) { finishLab = fn }
	f.app.fetchHostKey("lab", "")
	f.app.run = run
	if finishBox == nil || finishLab == nil {
		t.Fatal("未发出两个取指纹请求")
	}
	finishBox()
	tester.Refresh(f.tt)
	f.notSee(t, locales.DevicesVerifyTitle())
	if f.app.add.confirming || f.app.add.fetching != "lab" {
		t.Fatalf("stale target overwrote active fetch: %+v", f.app.add)
	}
	finishLab()
	tester.Refresh(f.tt)
	f.see(t, locales.DevicesVerifyTitle(), "lab", sshlink.Fingerprint(labKey))
	if f.app.add.pendingTarget != "lab" || f.app.add.pendingHostKey != labKey {
		t.Fatalf("unexpected pending state: %+v", f.app.add)
	}
}

func TestSidebarGroupsAndPins(t *testing.T) {
	f := newFixture(t)
	x := f.withHosts(t, "box")[0]
	f.devices.Push(x.ID, hostlink.SessionsUpdate{Full: true, Upsert: []hostlink.Session{
		{ID: "s1", Title: "修登录页", Cwd: "/home/box/web", Updated: at(14)},
		{ID: "s2", Preview: "看看日志", Cwd: "/srv/logs/", Updated: at(14) - 25*3600*1000, External: true},
		{ID: "s3", Title: "归档的", Updated: at(13), Archived: true},
	}})
	tester.Refresh(f.tt)
	// 「新对话」和「搜索对话」也含有「对话」，需要按按钮全名找分组。
	f.rowBox(t, locales.SidebarGroupChats())
	f.see(t, "修登录页", "看看日志", "别处运行中")
	f.notSee(t, "置顶", "归档的")
	if err := f.tt.RightClick("看看日志"); err != nil {
		t.Fatal(err)
	}
	if err := uitest.ChooseMenuItem(f.tt, "置顶"); err != nil {
		t.Fatalf("menu %v: %v", uitest.MenuItems(f.tt), err)
	}
	f.rowBox(t, locales.SidebarGroupPinned())
	f.rowBox(t, locales.SidebarGroupChats())
	if err := f.tt.RightClick("看看日志"); err != nil {
		t.Fatal(err)
	}
	if err := uitest.ChooseMenuItem(f.tt, "取消置顶"); err != nil {
		t.Fatalf("menu %v: %v", uitest.MenuItems(f.tt), err)
	}
	f.notSee(t, "置顶")
	f.rowBox(t, locales.SidebarGroupChats())
}

func TestHostSwitcherListsAllDevices(t *testing.T) {
	f := newFixture(t)
	hosts := f.withHosts(t, "box", "lab")
	f.devices.Push(hosts[0].ID, hostlink.SessionsUpdate{Full: true, Upsert: []hostlink.Session{{ID: "a", Title: "盒子上的", Cwd: "/w/proj", Updated: at(10)}}})
	tester.Refresh(f.tt)
	f.see(t, "盒子上的")
	f.press(t, "box")
	f.click(t, "全部设备")
	if !f.hub.AllHosts() {
		t.Fatal("not listing all hosts")
	}
	f.devices.Push(hosts[1].ID, hostlink.SessionsUpdate{Full: true, Upsert: []hostlink.Session{{ID: "b", Title: "实验室的", Cwd: "/x/exp", Updated: at(11)}}})
	tester.Refresh(f.tt)
	f.see(t, "盒子上的", "实验室的", "box", "lab", "全部设备")
	f.click(t, "全部设备")
	f.clickMenuItem(t, "lab")
	f.see(t, "实验室的")
	f.notSee(t, "盒子上的")
	f.devices.Fail(hosts[1].ID, "连不上 lab：网络不通")
	tester.Refresh(f.tt)
	f.see(t, "无法读取对话列表：连不上 lab：网络不通")
}

func TestEditingADevice(t *testing.T) {
	f := newFixture(t)
	f.devices.KeyList = []string{"~/.ssh/k"}
	hosts := f.withHosts(t, "box", "lab")
	f.tt.Resize(uitest.WindowWidth, 1800)
	f.click(t, "设置")
	f.clickButton(t, "box", 0)
	if f.app.page != pageDevice || f.app.device != hosts[0].ID {
		t.Fatalf("page %q, device %q", f.app.page, f.app.device)
	}
	f.see(t, "/home/box", "SHA256:")

	f.click(t, "自定义设备名")
	f.app.edit.name = "lab"
	tester.Refresh(f.tt)
	f.see(t, "已存在名为「lab」的设备")
	if a, _ := f.tt.AccessByRole(ui.RoleButton, "确定"); !a.Disabled {
		t.Error("重名也能确定")
	}
	f.app.edit.name = "工作站"
	tester.Refresh(f.tt)
	f.click(t, "确定")
	if f.hub.Name(hosts[0].ID) != "工作站" {
		t.Errorf("name %q", f.hub.Name(hosts[0].ID))
	}

	// 默认工作目录：~ 开头的换成家目录下
	stubDirListings(f.devices, map[string]coreapi.Listing{
		"/home/box":     {Path: "/home/box"},
		"/home/box/src": {Path: "/home/box/src"},
	}, nil)
	f.click(t, "默认工作目录")
	f.typePath(t, "~/src/")
	f.click(t, "前往")
	f.click(t, "使用此目录")
	x, _ := f.hub.Host(hosts[0].ID)
	if x.DefaultCwd != "/home/box/src" {
		t.Errorf("cwd %q", x.DefaultCwd)
	}

	f.click(t, "自动选择")
	f.click(t, "k")
	f.see(t, "SSH 密钥已改为 k")
	f.click(t, "好")
	if x, _ := f.hub.Host(hosts[0].ID); x.Key != "~/.ssh/k" {
		t.Errorf("key %q", x.Key)
	}
}

func TestLateHostCheckCannotChangeAnotherDevice(t *testing.T) {
	f := newFixture(t)
	hosts := f.withHosts(t, "box", "lab")
	f.tt.Resize(uitest.WindowWidth, 1800)
	f.devices.Probes["box"] = hubtest.Probe{Err: &sshlink.HostKeyChangedError{Seen: hubtest.NewDevices().HostKey()}}
	f.app.device = hosts[0].ID
	f.app.open(pageDevice)
	tester.Refresh(f.tt)
	var finish func()
	run := f.app.run
	f.app.run = func(fn func()) { finish = fn }
	f.click(t, "检查连接")
	f.app.run = run
	f.app.device = hosts[1].ID
	f.app.open(pageDevice)
	tester.Refresh(f.tt)
	finish()
	f.tt.Frame()
	f.notSee(t, "主机指纹已变更")
	if f.app.edit.trusting || f.app.edit.changedKey != "" {
		t.Fatal("旧设备的指纹进入了新设备的确认框")
	}
}

func TestCheckingFindsAChangedHostKey(t *testing.T) {
	f := newFixture(t)
	x := f.withHosts(t, "box")[0]
	f.tt.Resize(uitest.WindowWidth, 1800)
	fresh := hubtest.NewDevices().HostKey()
	f.devices.Probes["box"] = hubtest.Probe{Err: &sshlink.HostKeyChangedError{Seen: fresh}}
	f.app.device = x.ID
	f.app.open(pageDevice)
	tester.Refresh(f.tt)
	f.click(t, "检查连接")
	f.see(t, "主机指纹已变更", "当前值："+sshlink.Fingerprint(fresh))
	f.click(t, "信任新指纹")
	f.see(t, "已信任新的主机指纹，请重新检查连接")
	if got, _ := f.hub.Host(x.ID); got.HostKey != fresh {
		t.Error("new host key not saved")
	}
	// 连上了：家目录变了就跟着改
	moved := f.devices.Found("box")
	moved.Home = "/srv/box"
	moved.HostKey = fresh
	f.devices.Probes["box"] = hubtest.Probe{Found: moved}
	f.click(t, "检查连接")
	f.see(t, "连接成功："+moved.Summary())
	if got, _ := f.hub.Host(x.ID); got.Home != "/srv/box" || got.DefaultCwd != "/srv/box" {
		t.Errorf("host %+v", got)
	}
	f.devices.Probes["box"] = hubtest.Probe{Err: errors.New("dial tcp: i/o timeout")}
	f.click(t, "检查连接")
	f.see(t, "连接失败：连接超时")
}

func TestRemovingADevice(t *testing.T) {
	f := newFixture(t)
	f.tt.Resize(uitest.WindowWidth, 1800) // 删除设备在设备页最下面
	hosts := f.withHosts(t, "box", "lab")
	f.app.device = hosts[0].ID
	f.app.open(pageDevice)
	tester.Refresh(f.tt)
	f.click(t, "删除设备")
	f.see(t, "删除「box」？")
	f.click(t, "删除")
	if len(f.hub.Hosts()) != 1 || f.app.page != pageSettings || f.hub.Backend() != hosts[1].ID {
		t.Errorf("hosts %v, page %q", f.hub.Hosts(), f.app.page)
	}
	f.see(t, "lab")
}

func (f *fixture) clickButton(t *testing.T, name string, n int) {
	t.Helper()
	uitest.ClickButton(t, f.tt, name, n)
}

func (f *fixture) clickMenuItem(t *testing.T, name string) {
	t.Helper()
	uitest.ClickMenuItem(t, f.tt, name)
}

// deviceSystemAnswer 是假设备对设备页那几个 system.* 的应答：各工具的 CLI 版本（Codex 没装）和核心设置（闲置超时 30 分钟）。
func deviceSystemAnswer(c hubtest.Call) json.RawMessage {
	if c.Method == "system.settings" {
		return json.RawMessage(`{"default_harness":"agy","auto_title":true,"idle_minutes":30,"idle_minutes_set":true}`)
	}
	switch c.Str("harness") {
	case sessionproto.HarnessAgy:
		return json.RawMessage(`{"version":"1.4.2"}`)
	case sessionproto.HarnessCodex:
		return json.RawMessage(`{"version":null}`)
	}
	return json.RawMessage(`{"version":null}`)
}
