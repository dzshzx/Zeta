package hub

import (
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"testing"

	"github.com/dzshzx/Zeta/client/hostlink"
	"github.com/dzshzx/Zeta/client/sshlink"
	"github.com/dzshzx/Zeta/helper/sessionproto"
	"github.com/dzshzx/Zeta/hub/hubtest"
	"github.com/dzshzx/Zeta/hub/settings"
)

// 默认未配置本机 Debian 时，Hub 保持桌面/iOS 行为：无 local，Backend 忽略存着的 "local"。
func TestHubWithoutLocalKeepsDesktopBehavior(t *testing.T) {
	s, err := settings.Load(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	d := hubtest.NewDevices()
	syncRun := func(fn func()) { fn() }
	h := New(s, testPorts(d), syncRun, syncRun)
	h.Start()

	if h.HasLocal() || len(h.Hosts()) != 0 || h.Backend() != "" {
		t.Fatalf("unexpected local state: HasLocal=%v Hosts=%+v Backend=%q", h.HasLocal(), h.Hosts(), h.Backend())
	}
	if _, ok := h.Host(settings.Local); ok {
		t.Fatal("Host(local) should be false when unconfigured")
	}
	x, err := h.AddHost("me@box", "", d.Found("box"))
	if err != nil {
		t.Fatal(err)
	}
	if h.Backend() != x.ID || len(h.Hosts()) != 1 {
		t.Fatalf("after AddHost: Backend=%q Hosts=%+v", h.Backend(), h.Hosts())
	}
}

// 启用本机 Debian 后：local 可用并排在首位，开新对话不启用 Desk，招呼不覆盖本机名称；停用后清理并回退到远程主机。
func TestHubLocalLifecycleSharedFoldersAndTimezone(t *testing.T) {
	s, err := settings.Load(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	d := hubtest.NewDevices()
	syncRun := func(fn func()) { fn() }
	h := New(s, testPorts(d), syncRun, syncRun)

	cfg := hostlink.DebianConfig{
		Rootfs:      hostlink.DebianOwnRootfs,
		User:        "zeta",
		UID:         1000,
		GID:         1000,
		Home:        "/home/zeta",
		DefaultCwd:  "/workspace",
		DisplayName: "我的手机",
	}
	h.SetLocal(cfg)
	h.SetLocalSharedFolders([]hostlink.SharedFolder{{Name: "dl", Source: "/sdcard/Download"}})
	h.SetTimeZone("Asia/Shanghai")
	h.Start()

	if !h.HasLocal() || h.Backend() != settings.Local || !slices.Equal(d.Watching(), []string{settings.Local}) {
		t.Fatalf("local not active: HasLocal=%v Backend=%q Watching=%v", h.HasLocal(), h.Backend(), d.Watching())
	}
	if got := d.TimeZone(); got != "Asia/Shanghai" {
		t.Fatalf("TimeZone = %q", got)
	}
	if got := d.SharedFolders(); len(got) != 1 || got[0].Name != "dl" {
		t.Fatalf("SharedFolders = %+v", got)
	}

	// 招呼里的 uname -n 不应覆盖 local 的设备名
	d.Greet(settings.Local, "localhost")
	if got := h.Name(settings.Local); got != "我的手机" {
		t.Fatalf("local name overwritten to %q", got)
	}

	// 在 local 上开新对话：cwd 为 /workspace 且不启用 Desk（tmux 窗口）
	h.NewChat()
	calls := d.Chat(settings.Local).Took()
	if len(calls) == 0 || calls[0].Method != "conv.open" || calls[0].Str("cwd") != "/workspace" {
		t.Fatalf("local NewChat calls: %+v", calls)
	}
	if opts := h.options(settings.Local, sessionproto.HarnessClaude); opts.Desk {
		t.Fatal("local backend should have Desk=false")
	}

	// 添加一台远程主机后，local 仍在首位且远程主机 Desk=true
	remote, err := h.AddHost("me@srv", "", d.Found("srv"))
	if err != nil {
		t.Fatal(err)
	}
	if ids := []string{h.Hosts()[0].ID, h.Hosts()[1].ID}; !reflect.DeepEqual(ids, []string{settings.Local, remote.ID}) {
		t.Fatalf("Hosts order = %v", ids)
	}
	if opts := h.options(remote.ID, sessionproto.HarnessClaude); !opts.Desk {
		t.Fatal("remote backend should have Desk=true")
	}
	// settings.Hosts() 不应把 local 写进远程主机清单
	if stored := s.Hosts(); len(stored) != 1 || stored[0].ID != remote.ID {
		t.Fatalf("settings.Hosts() leaked local: %+v", stored)
	}

	// 清空本机 Debian 配置后，停用 local 并回退到远程主机
	h.SetLocal(hostlink.DebianConfig{})
	if h.HasLocal() || h.Backend() != remote.ID || h.ForegroundID() != "" {
		t.Fatalf("after clearing local: HasLocal=%v Backend=%q ForegroundID=%q", h.HasLocal(), h.Backend(), h.ForegroundID())
	}
	if slices.Contains(d.Watching(), settings.Local) {
		t.Fatalf("still watching local: %v", d.Watching())
	}
}

// ViaDebian 主机：探测、添加、改连法与 DropAll 统一清理。
func TestHubViaDebianProbeAddUpdateAndDropAll(t *testing.T) {
	s, err := settings.Load(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	d := hubtest.NewDevices()
	syncRun := func(fn func()) { fn() }
	h := New(s, testPorts(d), syncRun, syncRun)
	h.Start()

	directFound, err := h.ProbeVia("me@direct", sshlink.ViaDirect, "", "")
	if err != nil {
		t.Fatal(err)
	}
	directHost, err := h.AddHostVia("me@direct", sshlink.ViaDirect, "", directFound)
	if err != nil {
		t.Fatal(err)
	}

	debFound, err := h.ProbeVia("deb-alias", sshlink.ViaDebian, "", "")
	if err != nil {
		t.Fatal(err)
	}
	debHost, err := h.AddHostVia("deb-alias", sshlink.ViaDebian, "ignored-key", debFound)
	if err != nil {
		t.Fatal(err)
	}
	if debHost.Via != sshlink.ViaDebian || debHost.HostKey != "" || debHost.Key != "" {
		t.Fatalf("ViaDebian host fields unexpected: %+v", debHost)
	}
	if !reflect.DeepEqual(d.ProbedVias(), []string{sshlink.ViaDirect, sshlink.ViaDebian}) {
		t.Fatalf("ProbedVias = %v", d.ProbedVias())
	}

	// Hub.DropAll 把全部 ViaDebian 目标一并交给 Devices.DropAll
	h.DropAll()
	dropped := d.Dropped()
	if len(dropped) != 1 || !reflect.DeepEqual(dropped[0], []string{"deb-alias"}) {
		t.Fatalf("Dropped = %v, want [[deb-alias]]", dropped)
	}

	// 切换连法 ViaDebian -> ViaDirect 触发 Retain 释放旧连接并重订
	updated := debHost
	updated.Via = sshlink.ViaDirect
	updated.Target = "me@10.0.0.9"
	updated.HostKey = d.HostKey()
	if err := h.UpdateHost(updated); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(d.Retained(), []string{directHost.ID}) {
		t.Fatalf("Retained after via change = %v, want [%s]", d.Retained(), directHost.ID)
	}
	if drops := d.RetainedDropped(); len(drops) != 1 || !reflect.DeepEqual(drops[0], []string{"deb-alias"}) {
		t.Fatalf("RetainedDropped after via change = %v, want [[deb-alias]]", drops)
	}
}

// 即便当前进程从未打开过该主机的连接（例如上一进程遗留 ControlPersist=300 主连接或仅探测过），
// SetConnected(false)、RemoveHost、UpdateHost（目标/连法变更）与 DropAll 也都必须把不再保留的 ViaDebian 目标传给底层清理，
// 同时绝不误杀另一台仍保持连接的 ViaDebian 主机共用的同一目标。
func TestHubClosesUnopenedViaDebianMastersOnDisconnectRemoveUpdateAndDropAll(t *testing.T) {
	dir := t.TempDir()
	// 先模拟上一进程已落盘的 ViaDebian 主机清单，在全新的 Hub 中直接加载（从未发起任何连接或探测）
	pre, err := settings.Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	hA := sshlink.Host{ID: "r-deb-a", Target: "box-a", Home: "/home/a", DefaultCwd: "/home/a", Via: sshlink.ViaDebian}
	hB := sshlink.Host{ID: "r-deb-b", Target: "box-b", Home: "/home/b", DefaultCwd: "/home/b", Via: sshlink.ViaDebian}
	hShared1 := sshlink.Host{ID: "r-deb-s1", Target: "shared-box", Home: "/home/s", DefaultCwd: "/home/s", Via: sshlink.ViaDebian}
	hShared2 := sshlink.Host{ID: "r-deb-s2", Target: "shared-box", Home: "/home/s", DefaultCwd: "/home/s", Via: sshlink.ViaDebian}
	if err := pre.SetHosts([]sshlink.Host{hA, hB, hShared1, hShared2}); err != nil {
		t.Fatal(err)
	}

	s, err := settings.Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	d := hubtest.NewDevices()
	syncRun := func(fn func()) { fn() }
	h := New(s, testPorts(d), syncRun, syncRun)
	// 不调用 h.Start()，确保从未订阅或打开过任何连接

	// 1. SetConnected(false) 必须把 box-a 传给 Retain 清理
	if err := h.SetConnected(hA.ID, false); err != nil {
		t.Fatal(err)
	}
	if drops := d.RetainedDropped(); len(drops) != 1 || !reflect.DeepEqual(drops[0], []string{"box-a"}) {
		t.Fatalf("SetConnected(false) RetainedDropped = %v, want [[box-a]]", drops)
	}

	// 2. 再次 SetConnected(true) 不应关闭 box-a
	if err := h.SetConnected(hA.ID, true); err != nil {
		t.Fatal(err)
	}
	if drops := d.RetainedDropped(); len(drops) != 2 || len(drops[1]) != 0 {
		t.Fatalf("SetConnected(true) RetainedDropped = %v, want empty second entry", drops)
	}

	// 3. UpdateHost 更换 ViaDebian 目标：必须把旧目标 box-b 传给 Retain 清理
	renamedTarget := hB
	renamedTarget.Target = "box-b2"
	if err := h.UpdateHost(renamedTarget); err != nil {
		t.Fatal(err)
	}
	if drops := d.RetainedDropped(); len(drops) != 3 || !reflect.DeepEqual(drops[2], []string{"box-b"}) {
		t.Fatalf("UpdateHost(target) RetainedDropped = %v, want [[box-b]]", drops)
	}

	// 4. 仍有另一台已连接主机共用 shared-box 时，断开其中一台不应误关 shared-box；两台都删/断后才关闭
	if err := h.SetConnected(hShared1.ID, false); err != nil {
		t.Fatal(err)
	}
	if drops := d.RetainedDropped(); len(drops) != 4 || len(drops[3]) != 0 {
		t.Fatalf("shared target still active should not drop: %v", drops)
	}
	if err := h.RemoveHost(hShared2.ID); err != nil {
		t.Fatal(err)
	}
	if drops := d.RetainedDropped(); len(drops) != 5 || !reflect.DeepEqual(drops[4], []string{"shared-box"}) {
		t.Fatalf("RemoveHost last shared user RetainedDropped = %v, want [[shared-box]]", drops)
	}

	// 5. RemoveHost 删掉普通未打开过的 ViaDebian 主机（含已关连接的主机）：仍传递其目标
	if err := h.RemoveHost(hShared1.ID); err != nil {
		t.Fatal(err)
	}
	if drops := d.RetainedDropped(); len(drops) != 6 || !reflect.DeepEqual(drops[5], []string{"shared-box"}) {
		t.Fatalf("RemoveHost off host RetainedDropped = %v, want [[shared-box]]", drops)
	}

	// 6. DropAll 收集当前所有 ViaDebian 主机目标（含未打开过的）
	h.DropAll()
	if dropped := d.Dropped(); len(dropped) != 1 || !reflect.DeepEqual(dropped[0], []string{"box-a", "box-b2"}) {
		t.Fatalf("DropAll = %v, want [[box-a box-b2]]", dropped)
	}
}

// 设备清单没存上时（这里是设置文件打开时读不出来），内存里照样改，订阅和重连这些后续也照做：这次运行里界面看到的和实际连着的一致。
func TestHostChangesStillApplyWhenSaveFails(t *testing.T) {
	dir := t.TempDir()
	// 设置文件的位置上是个目录：读不出来，这次运行里写它都报错
	if err := os.Mkdir(filepath.Join(dir, "zeta.json"), 0o700); err != nil {
		t.Fatal(err)
	}
	s, err := settings.Load(dir)
	if err == nil {
		t.Fatal("设置文件读不出来却没报错")
	}
	d := hubtest.NewDevices()
	syncRun := func(fn func()) { fn() }
	h := New(s, testPorts(d), syncRun, syncRun)
	h.Start()

	x, err := h.AddHost("me@box", "", d.Found("box"))
	if err == nil {
		t.Fatal("没存上却没报错")
	}
	if len(h.Hosts()) != 1 || !slices.Contains(d.Watching(), x.ID) {
		t.Fatalf("加的设备没订阅上：Hosts=%+v Watching=%v", h.Hosts(), d.Watching())
	}

	// 换连法：没存上也按新的重连（订阅重开一次）
	opened := d.Opened(x.ID)
	x.Key = "imported:k1"
	if err := h.UpdateHost(x); err == nil {
		t.Fatal("没存上却没报错")
	}
	if d.Opened(x.ID) != opened+1 {
		t.Fatalf("换了私钥没按新的重连：订阅开了 %d 次，原来 %d 次", d.Opened(x.ID), opened)
	}

	if err := h.RemoveHost(x.ID); err == nil {
		t.Fatal("没存上却没报错")
	}
	if len(h.Hosts()) != 0 || slices.Contains(d.Watching(), x.ID) {
		t.Fatalf("删掉的设备还订阅着：Hosts=%+v Watching=%v", h.Hosts(), d.Watching())
	}
}
