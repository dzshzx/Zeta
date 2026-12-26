package ui

import (
	"encoding/json"
	"errors"
	"slices"
	"testing"

	"github.com/dzshzx/Zeta/helper/coreapi"
	"github.com/dzshzx/Zeta/helper/sessionproto"
	"github.com/dzshzx/Zeta/hub/host"
	"github.com/dzshzx/Zeta/hub/hubtest"
	"github.com/dzshzx/Zeta/windows/internal/locales"
	"github.com/dzshzx/Zeta/windows/internal/ui/uitest"
	"github.com/dzshzx/Zeta/windows/internal/ui/uitest/tester"
	"github.com/egoist/mygo/ui"
)

func stubDirListings(d *hubtest.Devices, listings map[string]coreapi.Listing, errs map[string]error) {
	d.Handle("files.ls", func(_ *hubtest.ChatLink, c hubtest.Call) (json.RawMessage, error) {
		p := c.Str("path")
		if err := errs[p]; err != nil {
			return nil, err
		}
		if err := errs[""]; err != nil {
			return nil, err
		}
		if l, ok := listings[p]; ok {
			dirsOnly, _ := c.Params["dirs_only"].(bool)
			return hubtest.ListingReply(p, l, dirsOnly)
		}
		return nil, hubtest.Refuse("no such directory", coreapi.FileMissing)
	})
}

func (f *fixture) typePath(t *testing.T, p string) {
	t.Helper()
	uitest.ClickRole(t, f.tt, ui.RoleTextField, "目录路径")
	f.tt.Key(ui.Cmd, ui.KeyA)
	f.tt.Type(p)
	f.tt.Frame()
}

func TestReopenedToolUsesUpdatedWorkingDirectory(t *testing.T) {
	f := newFixture(t)
	x := f.withHosts(t, "box")[0]
	f.app.device = x.ID
	f.app.open(pageDevice)
	f.app.openDeviceTool(sessionproto.HarnessAgy)
	old := f.app.cfg
	if old == nil {
		t.Fatal("未打开工具页")
	}
	cs := sessionproto.DefaultCoreSettings(sessionproto.HarnessAgy)
	cs.DefaultCwd = "/project"
	f.hub.ReceiveCoreSettings(x.ID, cs)
	if f.app.cfg != old {
		t.Fatal("推送打断了正在使用的工具页")
	}
	f.app.closeDeviceTool()
	f.app.openDeviceTool(sessionproto.HarnessAgy)
	if f.app.cfg == old || f.app.cfg == nil {
		t.Fatal("重新打开工具页仍沿用旧目录")
	}
}

func TestDefaultCwdIsCheckedOnTheDevice(t *testing.T) {
	f := newFixture(t)
	stubDirListings(f.devices, map[string]coreapi.Listing{
		"/home/box": {Path: "/home/box"},
		"/srv/gone": {Path: "/srv/gone"},
		"/srv/ok":   {Path: "/srv/ok"},
	}, nil)
	f.devices.DirProblems = map[string]error{"/srv/gone": errors.New("「box」上没有 /srv/gone 这个目录")}
	x := f.withHosts(t, "box")[0]
	f.tt.Resize(uitest.WindowWidth, 1800)
	f.app.device = x.ID
	f.app.open(pageDevice)
	tester.Refresh(f.tt)

	f.click(t, "默认工作目录")
	f.typePath(t, "/srv/gone")
	f.see(t, "前往")
	if a, _ := f.tt.AccessByRole(ui.RoleButton, "使用此目录"); !a.Disabled {
		t.Fatal("路径栏有未提交修改时「使用此目录」应置灰")
	}
	f.click(t, "前往")
	f.click(t, "使用此目录")
	f.see(t, "「box」上没有 /srv/gone 这个目录")
	if !f.app.edit.cwdPicker.IsOpen() {
		t.Fatal("进不去时选择器要留着")
	}
	if a, _ := f.tt.AccessByRole(ui.RoleButton, "使用此目录"); !a.Disabled {
		t.Fatal("进不去时「使用此目录」应置灰")
	}
	if got, _ := f.hub.Host(x.ID); got.DefaultCwd != "/home/box" {
		t.Fatalf("进不去也存了：%q", got.DefaultCwd)
	}
	// 改去进得去的目录，保存并关闭选择器
	f.typePath(t, "/srv/ok")
	f.click(t, "前往")
	f.notSee(t, "「box」上没有 /srv/gone 这个目录")
	f.click(t, "使用此目录")
	if got, _ := f.hub.Host(x.ID); got.DefaultCwd != "/srv/ok" || f.app.edit.cwdPicker.IsOpen() {
		t.Fatalf("进得去要存上并关掉选择器：%q %v", got.DefaultCwd, f.app.edit.cwdPicker.IsOpen())
	}
	if !slices.Equal(f.devices.Checked(), []string{"/srv/gone", "/srv/ok"}) {
		t.Fatalf("到设备上查的：%q", f.devices.Checked())
	}

	f.click(t, "默认工作目录")
	f.click(t, "使用此目录")
	if len(f.devices.Checked()) != 2 || f.app.edit.cwdPicker.IsOpen() {
		t.Fatalf("没改也去查了：%q", f.devices.Checked())
	}
}

func TestDefaultCwdWhenTheDeviceIsOff(t *testing.T) {
	f := newFixture(t)
	x := f.withHosts(t, "box")[0]
	if err := f.hub.SetConnected(x.ID, false); err != nil {
		t.Fatal(err)
	}
	f.app.device = x.ID
	f.app.open(pageDevice)
	tester.Refresh(f.tt)

	// 连接关闭时无法写目标主机核心，默认工作目录行只展示当前路径、不打开选择器
	f.see(t, "默认工作目录", "/home/box")
	if f.app.edit.cwdPicker.IsOpen() {
		t.Fatal("断开的设备不应打开默认目录选择器")
	}
	if len(f.devices.Checked()) != 0 {
		t.Fatalf("断开的设备不该去连：%q", f.devices.Checked())
	}
}

func TestDefaultCwdCheckAfterCancelIsDropped(t *testing.T) {
	f := newFixture(t)
	stubDirListings(f.devices, map[string]coreapi.Listing{
		"/home/box": {Path: "/home/box"},
		"/srv/late": {Path: "/srv/late"},
	}, nil)
	x := f.withHosts(t, "box")[0]
	f.tt.Resize(uitest.WindowWidth, 1800)
	f.app.device = x.ID
	f.app.open(pageDevice)
	tester.Refresh(f.tt)
	f.click(t, "默认工作目录")
	f.typePath(t, "/srv/late")
	f.click(t, "前往")

	var finish func()
	f.app.run = func(fn func()) { finish = fn }
	f.click(t, "使用此目录")
	f.see(t, "正在检查「box」上的 /srv/late 是否可访问…")
	if a, _ := f.tt.AccessByRole(ui.RoleButton, "使用此目录"); !a.Disabled {
		t.Error("核对时还能再点「使用此目录」")
	}
	f.tt.Key(0, ui.KeyEscape)
	f.tt.Frame()
	if finish == nil {
		t.Fatal("未发出核对任务")
	}
	finish()
	tester.Refresh(f.tt)
	if got, _ := f.hub.Host(x.ID); got.DefaultCwd != "/home/box" {
		t.Fatalf("取消后回来的结果也存了：%q", got.DefaultCwd)
	}
}

// 改名与信任新指纹都应基于 hub 中最新的主机信息做局部修改，不拿帧初旧副本覆盖并发改动。
func TestDeviceRenameAndTrustFingerprintPreserveConcurrentEdits(t *testing.T) {
	f := newFixture(t)
	x := f.withHosts(t, "box")[0]
	f.tt.Resize(uitest.WindowWidth, 1800)
	f.app.device = x.ID
	f.app.open(pageDevice)
	tester.Refresh(f.tt)

	f.click(t, "自定义设备名")
	f.app.edit.name = "新机器"
	tester.Refresh(f.tt)
	f.hub.ApplyCoreSettings(x.ID, sessionproto.CoreSettings{
		DefaultHarness: sessionproto.HarnessAgy,
		AutoTitle:      true,
		DefaultCwd:     "/srv/updated-1",
		IdleMinutes:    10,
	})
	f.clickButton(t, "确定", 0)
	f.tt.Frame()
	got, _ := f.hub.Host(x.ID)
	if got.CustomName != "新机器" || got.DefaultCwd != "/srv/updated-1" {
		t.Fatalf("改名后主机信息被旧副本覆盖：CustomName=%q DefaultCwd=%q", got.CustomName, got.DefaultCwd)
	}

	// 2. 打开信任新指纹确认框，并在提交前经核心更新 DefaultCwd
	f.app.edit.changedKey = "ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAINewTestKeyForDeviceFingerprintCheck000"
	f.app.edit.trusting = true
	tester.Refresh(f.tt)
	updated := sessionproto.CoreSettings{
		DefaultHarness: sessionproto.HarnessAgy,
		AutoTitle:      true,
		DefaultCwd:     "/srv/updated-2",
		IdleMinutes:    10,
	}
	f.devices.PushSettings(x.ID, updated)
	f.hub.ApplyCoreSettings(x.ID, updated)
	f.clickButton(t, "信任新指纹", 0)
	f.tt.Frame()
	got, _ = f.hub.Host(x.ID)
	if got.HostKey != "ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAINewTestKeyForDeviceFingerprintCheck000" || got.DefaultCwd != "/srv/updated-2" {
		t.Fatalf("信任新指纹后主机信息被旧副本覆盖：HostKey=%q DefaultCwd=%q", got.HostKey, got.DefaultCwd)
	}
}

func TestDeviceProbeCancelAndReentryGuards(t *testing.T) {
	f := newFixture(t)
	x := f.withHosts(t, "box")[0]
	f.devices.Probes[x.Target] = hubtest.Probe{
		Found: host.Found{Home: "/home/box", Hostname: "box"},
	}

	var queued []func()
	f.app.run = func(fn func()) { queued = append(queued, fn) }
	f.app.post = func(fn func()) { fn() }

	// 1. 换私钥在途时离页取消：状态立即重置，且延迟回调不弹窗。
	f.app.device = x.ID
	f.app.open(pageDevice)
	f.app.changeKey(x, "id_ed25519")
	if !f.app.edit.changing || f.app.edit.cancel == nil {
		t.Fatal("换私钥后应进入 changing 状态并持有 cancel")
	}
	f.app.cancelDeviceProbe()
	f.app.open(pageHome)
	if f.app.edit.changing || f.app.edit.checking || f.app.edit.cancel != nil {
		t.Fatalf("取消探测后状态未重置：changing=%v checking=%v cancel=%v", f.app.edit.changing, f.app.edit.checking, f.app.edit.cancel != nil)
	}
	for _, fn := range queued {
		fn()
	}
	queued = nil
	if f.app.notice != nil {
		t.Fatalf("已取消的换私钥回调不应弹窗：%#v", f.app.notice)
	}

	// 2. 检查连接在途时离页取消：状态立即重置，且延迟回调不覆写检查结果。
	f.app.device = x.ID
	f.app.open(pageDevice)
	f.app.checkHost(x)
	if !f.app.edit.checking || f.app.edit.cancel == nil {
		t.Fatal("检查连接后应进入 checking 状态并持有 cancel")
	}
	f.app.cancelDeviceProbe()
	f.app.open(pageHome)
	if f.app.edit.checking || f.app.edit.cancel != nil {
		t.Fatalf("取消检查后状态未重置：checking=%v cancel=%v", f.app.edit.checking, f.app.edit.cancel != nil)
	}
	for _, fn := range queued {
		fn()
	}
	queued = nil
	if f.app.edit.check != nil || f.app.edit.checkFailed {
		t.Fatalf("已取消的检查回调不应写入结果：check=%v failed=%v", f.app.edit.check != nil, f.app.edit.checkFailed)
	}

	// 3. 重入换私钥：第一轮过期回调不得提前清除第二轮的 cancel / changing 状态。
	f.app.device = x.ID
	f.app.open(pageDevice)
	f.app.changeKey(x, "id_rsa")
	first := queued[0]
	f.app.changeKey(x, "id_ed25519")
	second := queued[1]
	queued = nil
	first()
	if !f.app.edit.changing || f.app.edit.cancel == nil {
		t.Fatalf("第一轮过期回调提前清除了第二轮状态：changing=%v cancel=%v", f.app.edit.changing, f.app.edit.cancel != nil)
	}
	if f.app.notice != nil {
		t.Fatalf("第一轮被取代回调不应弹窗：%#v", f.app.notice)
	}
	second()
	if f.app.edit.changing || f.app.edit.cancel != nil {
		t.Fatalf("第二轮完成后应清除状态：changing=%v cancel=%v", f.app.edit.changing, f.app.edit.cancel != nil)
	}

	// 4. refreshed 在 f.Home 为空时保留原有 Home。
	orig := x
	orig.Home = "/home/keep"
	orig.Hostname = "old-name"
	got := refreshed(orig, host.Found{Home: "", Hostname: "new-name"})
	if got.Home != "/home/keep" || got.Hostname != "new-name" {
		t.Fatalf("refreshed = %+v, want Home=/home/keep Hostname=new-name", got)
	}
}

// C9b: 设备页修改连接相关字段（如私钥/指纹）触发 UpdateHost 重建 Remote 后，
// a.edit.host 必须同步重绑到新连接（包含新的 thinkingTranslateTest 闭包）。
func TestDeviceSaveRebindsHostConfigWhenConnectionChanges(t *testing.T) {
	f := newFixture(t)
	x := f.withHosts(t, "box")[0]
	f.app.device = x.ID
	f.app.open(pageDevice)
	tester.Refresh(f.tt)

	oldRemote := f.app.edit.remote
	oldHost := f.app.edit.host
	if oldRemote == nil || oldHost == nil {
		t.Fatal("打开在线设备页后应已绑定 remote 与 host")
	}

	cur, ok := f.hub.Host(x.ID)
	if !ok {
		t.Fatal("找不到设备")
	}
	cur.Key = "id_ed25519_new"
	f.app.save(cur)

	if f.app.edit.remote == nil || f.app.edit.remote == oldRemote {
		t.Fatalf("UpdateHost 变更连接后 remote 应重绑到新实例")
	}
	if f.app.edit.host == nil || f.app.edit.host == oldHost {
		t.Fatalf("UpdateHost 变更连接后 a.edit.host 应重绑到新实例（含新 thinkingTranslateTest 闭包）")
	}

	// 仅改名（不改变连接）不应无谓重建 host。
	reboundRemote := f.app.edit.remote
	reboundHost := f.app.edit.host
	cur, _ = f.hub.Host(x.ID)
	cur.CustomName = "renamed-box"
	f.app.save(cur)
	if f.app.edit.remote != reboundRemote || f.app.edit.host != reboundHost {
		t.Fatalf("仅改名未重建连接时不应重建 remote/host")
	}
}

func TestDevicePageWiresFastGUITestViaBulk(t *testing.T) {
	f := newFixture(t)
	bulkCalls := 0
	f.devices.Handle("system.test_fastgui", func(l *hubtest.ChatLink, c hubtest.Call) (json.RawMessage, error) {
		if !slices.Contains(f.devices.Bulks(), l) {
			t.Errorf("system.test_fastgui 未经 serve[bulk] 发送")
		}
		bulkCalls++
		if c.Str("base_url") != "https://vision.example.com/v1" || c.Str("model") != "vision-1" {
			t.Errorf("system.test_fastgui 入参不符：%+v", c.Params)
		}
		return json.RawMessage(`{"ok":true,"latency_ms":156}`), nil
	})
	x := f.withHosts(t, "box")[0]
	f.tt.Resize(uitest.WindowWidth, 1800)
	f.app.device = x.ID
	f.app.open(pageDevice)
	tester.Refresh(f.tt)

	f.press(t, locales.HarnesscfgOpenEntry(locales.HarnesscfgFastGUI()))
	f.press(t, locales.HarnesscfgFastGUIAddEndpoint())
	uitest.ClickRole(t, f.tt, ui.RoleTextField, locales.HarnesscfgThinkingTranslateBaseURL())
	f.tt.Type("https://vision.example.com/v1")
	uitest.ClickRole(t, f.tt, ui.RoleTextField, locales.HarnesscfgThinkingTranslateModel())
	f.tt.Type("vision-1")
	f.click(t, locales.HarnesscfgThinkingTranslateTest())
	f.see(t, locales.HarnesscfgFastGUITestOKLatency(156))
	if bulkCalls != 1 {
		t.Fatalf("设备页应经 serve[bulk] 调用 1 次 system.test_fastgui，实际 %d 次", bulkCalls)
	}
}
