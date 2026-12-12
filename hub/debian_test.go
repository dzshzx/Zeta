package hub

import (
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"testing"

	"github.com/dzshzx/Zeta/client/hostlink"
	"github.com/dzshzx/Zeta/client/sshlink"
	"github.com/dzshzx/Zeta/hub/hubtest"
	"github.com/dzshzx/Zeta/hub/settings"
)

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

	d.Greet(settings.Local, "localhost")
	if got := h.Name(settings.Local); got != "我的手机" {
		t.Fatalf("local name overwritten to %q", got)
	}

	h.NewChat()
	calls := d.Chat(settings.Local).Took()
	if len(calls) == 0 || calls[0].Method != "conv.open" || calls[0].Str("cwd") != "/workspace" {
		t.Fatalf("local NewChat calls: %+v", calls)
	}

	remote, err := h.AddHost("me@srv", "", d.Found("srv"))
	if err != nil {
		t.Fatal(err)
	}
	if ids := []string{h.Hosts()[0].ID, h.Hosts()[1].ID}; !reflect.DeepEqual(ids, []string{settings.Local, remote.ID}) {
		t.Fatalf("Hosts order = %v", ids)
	}
	if stored := s.Hosts(); len(stored) != 1 || stored[0].ID != remote.ID {
		t.Fatalf("settings.Hosts() leaked local: %+v", stored)
	}

	h.SetLocal(hostlink.DebianConfig{})
	if h.HasLocal() || h.Backend() != remote.ID || h.ForegroundID() != "" {
		t.Fatalf("after clearing local: HasLocal=%v Backend=%q ForegroundID=%q", h.HasLocal(), h.Backend(), h.ForegroundID())
	}
	if slices.Contains(d.Watching(), settings.Local) {
		t.Fatalf("still watching local: %v", d.Watching())
	}
}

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

	h.DropAll()
	dropped := d.Dropped()
	if len(dropped) != 1 || !reflect.DeepEqual(dropped[0], []string{"deb-alias"}) {
		t.Fatalf("Dropped = %v, want [[deb-alias]]", dropped)
	}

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

func TestHubClosesUnopenedViaDebianMastersOnDisconnectRemoveUpdateAndDropAll(t *testing.T) {
	dir := t.TempDir()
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

	if err := h.SetConnected(hA.ID, false); err != nil {
		t.Fatal(err)
	}
	if drops := d.RetainedDropped(); len(drops) != 1 || !reflect.DeepEqual(drops[0], []string{"box-a"}) {
		t.Fatalf("SetConnected(false) RetainedDropped = %v, want [[box-a]]", drops)
	}

	if err := h.SetConnected(hA.ID, true); err != nil {
		t.Fatal(err)
	}
	if drops := d.RetainedDropped(); len(drops) != 2 || len(drops[1]) != 0 {
		t.Fatalf("SetConnected(true) RetainedDropped = %v, want empty second entry", drops)
	}

	renamedTarget := hB
	renamedTarget.Target = "box-b2"
	if err := h.UpdateHost(renamedTarget); err != nil {
		t.Fatal(err)
	}
	if drops := d.RetainedDropped(); len(drops) != 3 || !reflect.DeepEqual(drops[2], []string{"box-b"}) {
		t.Fatalf("UpdateHost(target) RetainedDropped = %v, want [[box-b]]", drops)
	}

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

	if err := h.RemoveHost(hShared1.ID); err != nil {
		t.Fatal(err)
	}
	if drops := d.RetainedDropped(); len(drops) != 6 || !reflect.DeepEqual(drops[5], []string{"shared-box"}) {
		t.Fatalf("RemoveHost off host RetainedDropped = %v, want [[shared-box]]", drops)
	}

	h.DropAll()
	if dropped := d.Dropped(); len(dropped) != 1 || !reflect.DeepEqual(dropped[0], []string{"box-a", "box-b2"}) {
		t.Fatalf("DropAll = %v, want [[box-a box-b2]]", dropped)
	}
}

func TestHostChangesStillApplyWhenSaveFails(t *testing.T) {
	dir := t.TempDir()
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
