package ui

import (
	"context"
	"encoding/json"
	"errors"
	"image"
	"slices"
	"testing"
	"time"

	"github.com/dzshzx/Zeta/client/hostlink"
	"github.com/dzshzx/Zeta/helper/coreapi"
	"github.com/dzshzx/Zeta/hub/hubtest"
	"github.com/dzshzx/Zeta/windows/internal/ui/uitest"
	"github.com/egoist/mygo/i18n"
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

// 改默认工作目录：先到设备上看进不进得去。进不去时选择器留着、列表位置红字写原因，不存；换个进得去的才存。
func TestDefaultCwdIsCheckedOnTheDevice(t *testing.T) {
	f := newFixture(t)
	stubDirListings(f.devices, map[string]coreapi.Listing{
		"/home/box": {Path: "/home/box"},
		"/srv/gone": {Path: "/srv/gone"},
		"/srv/ok":   {Path: "/srv/ok"},
	}, nil)
	f.devices.DirProblems = map[string]error{"/srv/gone": errors.New("「box」上没有 /srv/gone 这个目录")}
	x := f.withHosts(t, "box")[0]
	f.app.device = x.ID
	f.app.open(pageDevice)
	f.tt.Frame()

	f.click(t, "默认工作目录")
	f.typePath(t, "/srv/gone")
	// 路径栏有未提交修改：「前往」出现，「使用此目录」置灰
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

	// 没改就确定：不查，直接关上
	f.click(t, "默认工作目录")
	f.click(t, "使用此目录")
	if len(f.devices.Checked()) != 2 || f.app.edit.cwdPicker.IsOpen() {
		t.Fatalf("没改也去查了：%q", f.devices.Checked())
	}
}

// 设备没连上时列表区说明原因、提供重试和提示，「使用此目录」仍可用；点了后弹窗问仍然保存或取消。
func TestDefaultCwdWhenTheDeviceIsOff(t *testing.T) {
	f := newFixture(t)
	x := f.withHosts(t, "box")[0]
	if err := f.hub.SetConnected(x.ID, false); err != nil {
		t.Fatal(err)
	}
	f.app.device = x.ID
	f.app.open(pageDevice)
	f.tt.Frame()

	f.click(t, "默认工作目录")
	f.see(t, "「box」已断开", "重试", "无法浏览时仍可直接输入路径")
	f.typePath(t, "/srv/a")
	if a, _ := f.tt.AccessByRole(ui.RoleButton, "使用此目录"); a.Disabled {
		t.Fatal("连不上且输入了有效路径时「使用此目录」应可用")
	}
	f.click(t, "使用此目录")
	f.see(t, "无法核对这个目录", "无法连接「box」，暂时无法确认 /srv/a 是否可访问：「box」已断开。若仍然保存，新建对话时如无法访问会再提示。")
	f.click(t, "取消")
	if got, _ := f.hub.Host(x.ID); got.DefaultCwd != "/home/box" {
		t.Fatalf("取消了也存了：%q", got.DefaultCwd)
	}

	f.click(t, "默认工作目录")
	f.typePath(t, "/srv/b")
	f.click(t, "使用此目录")
	f.clickButton(t, "仍然保存", 0)
	f.tt.Frame()
	if got, _ := f.hub.Host(x.ID); got.DefaultCwd != "/srv/b" {
		t.Fatalf("仍然保存没存上：%q", got.DefaultCwd)
	}
	if len(f.devices.Checked()) != 0 {
		t.Fatalf("断开的设备不该去连：%q", f.devices.Checked())
	}
}

// 核对期间关掉选择器：之后回来的结果不用，不存。
func TestDefaultCwdCheckAfterCancelIsDropped(t *testing.T) {
	f := newFixture(t)
	stubDirListings(f.devices, map[string]coreapi.Listing{
		"/home/box": {Path: "/home/box"},
		"/srv/late": {Path: "/srv/late"},
	}, nil)
	x := f.withHosts(t, "box")[0]
	f.app.device = x.ID
	f.app.open(pageDevice)
	f.tt.Frame()
	f.click(t, "默认工作目录")
	f.typePath(t, "/srv/late")
	f.click(t, "前往")

	var finish func()
	f.app.run = func(fn func()) { finish = fn } // 后台核对先攒着，取消以后再跑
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
	f.tt.Frame()
	if got, _ := f.hub.Host(x.ID); got.DefaultCwd != "/home/box" {
		t.Fatalf("取消后回来的结果也存了：%q", got.DefaultCwd)
	}
}

// setupDirPickerPreview 把假设备和示例目录、最近会话摆成和设计图一致的场景，返回可修改的目录表。
func setupDirPickerPreview(t *testing.T, f *fixture) map[string]coreapi.Listing {
	t.Helper()
	x := f.withHosts(t, "box")[0]
	x.DefaultCwd = "/home/box/workspace"
	if err := f.hub.UpdateHost(x); err != nil {
		t.Fatal(err)
	}
	f.devices.Push(x.ID, hostlink.SessionsUpdate{Full: true, Upsert: []hostlink.Session{
		{ID: "s1", Title: "A", Cwd: "/home/box/workspace/Zeta", Updated: at(14)},
		{ID: "s2", Title: "B", Cwd: "/home/box/workspace/fleet-state", Updated: at(13)},
		{ID: "s3", Title: "C", Cwd: "/home/box/workspace/dotfiles", Updated: at(12)},
	}})
	listings := map[string]coreapi.Listing{
		"/home/box/workspace": {
			Path: "/home/box/workspace",
			Entries: []coreapi.DirEntry{
				{Name: ".git", Dir: true},
				{Name: "Zeta", Dir: true},
				{Name: "dingtalk-automation", Dir: true},
				{Name: "dotfiles", Dir: true},
				{Name: "fleet-state", Dir: true},
				{Name: "home-repo", Dir: true},
				{Name: "notes", Dir: true, Target: "/mnt/data/notes"},
				{Name: "toolbox", Dir: true},
				{Name: "xiaomi-retail", Dir: true},
			},
			Total: 9,
		},
	}
	stubDirListings(f.devices, listings, nil)
	f.app.device = x.ID
	f.app.open(pageDevice)
	f.tt.Frame()
	return listings
}

// TestDeviceCwdPreviews 在设了 ZETA_PREVIEW_DIR 时把目录选择器的几种典型状态画成 PNG（浅色、深色、英文）。
func TestDeviceCwdPreviews(t *testing.T) {
	dir := uitest.PreviewDir(t)
	scenes := map[string]func(t *testing.T, f *fixture){
		"dirpicker-normal": func(t *testing.T, f *fixture) {
			setupDirPickerPreview(t, f)
			f.click(t, "默认工作目录")
			if btns := uitest.Buttons(f.tt, "dotfiles"); len(btns) >= 2 {
				b := btns[1].Bounds
				f.tt.Move(b.X+b.W/2, b.Y+b.H/2)
			}
		},
		"dirpicker-offline": func(t *testing.T, f *fixture) {
			setupDirPickerPreview(t, f)
			f.devices.FailMethod("files.ls", context.DeadlineExceeded)
			f.click(t, "默认工作目录")
			f.tt.Move(1275, 5)
		},
		"dirpicker-problem": func(t *testing.T, f *fixture) {
			listings := setupDirPickerPreview(t, f)
			stubDirListings(f.devices, listings, map[string]error{"/srv/projects/stocktake": hubtest.Refuse("permission denied", coreapi.FileDenied)})
			f.click(t, "默认工作目录")
			f.typePath(t, "/srv/projects/stocktake")
			f.click(t, "前往")
			f.tt.Move(1275, 5)
		},
		"dirpicker-editing": func(t *testing.T, f *fixture) {
			setupDirPickerPreview(t, f)
			f.click(t, "默认工作目录")
			f.typePath(t, "/srv/projects/sto")
			f.tt.Move(1275, 5)
		},
		"dirpicker-truncated": func(t *testing.T, f *fixture) {
			listings := setupDirPickerPreview(t, f)
			l := listings["/home/box/workspace"]
			l.Entries = l.Entries[:7]
			l.Total = 2500
			l.Truncated = true
			listings["/home/box/workspace"] = l
			f.click(t, "默认工作目录")
			f.tt.Move(1275, 5)
		},
		"device-cwd-unchecked": func(t *testing.T, f *fixture) {
			x := f.withHosts(t, "box")[0]
			_ = f.hub.SetConnected(x.ID, false)
			f.app.device = x.ID
			f.app.open(pageDevice)
			f.tt.Frame()
			f.click(t, "默认工作目录")
			f.typePath(t, "/srv/gone")
			f.click(t, "使用此目录")
			f.tt.Move(1275, 5)
		},
	}
	for name, setup := range scenes {
		for _, look := range uitest.PreviewLooks(dir) {
			i18n.SetLocaleFunc(nil) // 场景按源语言的文字点控件，画之前再换语言
			f := newFixture(t)
			f.tt.SetTitleBar(uitest.WindowTitleBar)
			f.tt.SetDark(look.Dark)
			setup(t, f)
			uitest.SettlePreview(f.tt, dir, time.Second)
			f.tt.Frame()
			look.Speak(t, f.tt)
			f.tt.Frame()
			if look.Lang != "zh-Hans" && name == "dirpicker-offline" {
				f.click(t, "Retry")
			}
			f.tt.Frame()
			uitest.SavePreview(t, dir, name+"-"+look.Suffix()+".png", func() image.Image {
				return uitest.WithCaptionButtons(f.tt.Image(), look.Dark)
			})
		}
	}
}

// 改名与信任新指纹都应基于 hub 中最新的主机信息做局部修改，不拿帧初旧副本覆盖并发改动。
func TestDeviceRenameAndTrustFingerprintPreserveConcurrentEdits(t *testing.T) {
	f := newFixture(t)
	x := f.withHosts(t, "box")[0]
	f.app.device = x.ID
	f.app.open(pageDevice)
	f.tt.Frame()

	// 1. 打开改名对话框，并在提交前经 hub 更新 DefaultCwd
	f.click(t, "自定义设备名")
	f.app.edit.name = "新机器"
	f.tt.Frame()
	cur, ok := f.hub.Host(x.ID)
	if !ok {
		t.Fatal("找不到主机")
	}
	cur.DefaultCwd = "/srv/updated-1"
	if err := f.hub.UpdateHost(cur); err != nil {
		t.Fatal(err)
	}
	f.clickButton(t, "确定", 0)
	f.tt.Frame()
	got, _ := f.hub.Host(x.ID)
	if got.CustomName != "新机器" || got.DefaultCwd != "/srv/updated-1" {
		t.Fatalf("改名后主机信息被旧副本覆盖：CustomName=%q DefaultCwd=%q", got.CustomName, got.DefaultCwd)
	}

	// 2. 打开信任新指纹确认框，并在提交前经 hub 更新 DefaultCwd
	f.app.edit.changedKey = "ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAINewTestKeyForDeviceFingerprintCheck000"
	f.app.edit.trusting = true
	f.tt.Frame()
	cur, _ = f.hub.Host(x.ID)
	cur.DefaultCwd = "/srv/updated-2"
	if err := f.hub.UpdateHost(cur); err != nil {
		t.Fatal(err)
	}
	f.clickButton(t, "信任新指纹", 0)
	f.tt.Frame()
	got, _ = f.hub.Host(x.ID)
	if got.HostKey != "ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAINewTestKeyForDeviceFingerprintCheck000" || got.DefaultCwd != "/srv/updated-2" {
		t.Fatalf("信任新指纹后主机信息被旧副本覆盖：HostKey=%q DefaultCwd=%q", got.HostKey, got.DefaultCwd)
	}
}
