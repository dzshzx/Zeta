package hub

import (
	"encoding/json"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/dzshzx/Zeta/client/hostlink"
	"github.com/dzshzx/Zeta/client/sshlink"
	"github.com/dzshzx/Zeta/hub/hubtest"
	"github.com/dzshzx/Zeta/hub/settings"
)

func testPorts(d *hubtest.Devices) Ports {
	return Ports{Conn: d, Files: d, SSHConfig: d, Local: d}
}

func newHub(t *testing.T, devices *hubtest.Devices) (*Hub, *settings.Settings) {
	t.Helper()
	h, s, _ := newHubIn(t, devices)
	return h, s
}

func newHubIn(t *testing.T, devices *hubtest.Devices) (*Hub, *settings.Settings, string) {
	t.Helper()
	dir := t.TempDir()
	s, err := settings.Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	sync := func(f func()) { f() }
	h := New(s, testPorts(devices), sync, sync)
	h.SearchDelay = 0
	return h, s, dir
}

func ids(list []hostlink.Session) []string {
	var out []string
	for _, s := range list {
		out = append(out, s.ID)
	}
	return out
}

func TestAddingTheFirstHostShowsItsSessions(t *testing.T) {
	d := hubtest.NewDevices()
	h, s, dir := newHubIn(t, d)
	h.Start()
	if h.Backend() != "" || len(h.Listed()) != 0 || d.Watching() != nil {
		t.Fatal("watching without hosts")
	}
	x, err := h.AddHost("box", "~/.ssh/k", d.Found("box"))
	if err != nil {
		t.Fatal(err)
	}
	if h.Backend() != x.ID || s.Backend() != x.ID || x.Hostname != "box" || x.Key != "~/.ssh/k" || x.DefaultCwd != x.Home {
		t.Errorf("host %+v, backend %q", x, h.Backend())
	}
	if !reflect.DeepEqual(d.Watching(), []string{x.ID}) {
		t.Fatalf("watching %v", d.Watching())
	}
	d.Push(x.ID, hostlink.SessionsUpdate{Full: true, Upsert: []hostlink.Session{{ID: "b", Updated: 2}, {ID: "a", Updated: 1}}})
	if got := ids(h.Sessions()); !reflect.DeepEqual(got, []string{"b", "a"}) || h.Sessions()[0].Backend != x.ID {
		t.Errorf("sessions %v", got)
	}
	// 再加一台：侧栏不换
	y, _ := h.AddHost("lab", "", d.Found("lab"))
	if h.Backend() != x.ID || !reflect.DeepEqual(d.Watching(), []string{x.ID}) {
		t.Errorf("backend %q after adding %s", h.Backend(), y.ID)
	}
	again, _ := settings.Load(dir)
	if len(again.Hosts()) != 2 {
		t.Errorf("saved hosts %v", again.Hosts())
	}
}

func TestUpdatesMergeAndAllHostsListTogether(t *testing.T) {
	d := hubtest.NewDevices()
	h, _ := newHub(t, d)
	a, _ := h.AddHost("a", "", d.Found("a"))
	b, _ := h.AddHost("b", "", d.Found("b"))
	h.Start()
	d.Push(a.ID, hostlink.SessionsUpdate{Full: true, Upsert: []hostlink.Session{{ID: "a2", Updated: 20}, {ID: "a1", Updated: 10}}})
	h.ListAll()
	if !h.AllHosts() || !reflect.DeepEqual(d.Watching(), []string{a.ID, b.ID}) {
		t.Fatalf("watching %v", d.Watching())
	}
	d.Push(b.ID, hostlink.SessionsUpdate{Full: true, Upsert: []hostlink.Session{{ID: "b1", Updated: 15}}})
	if got := ids(h.Ordered(time.Now(), hostlink.Session{})); !reflect.DeepEqual(got, []string{"a2", "b1", "a1"}) {
		t.Errorf("merged %v", got)
	}
	// 增量：a1 有了新回答、a2 删掉，b 的不动
	d.Push(a.ID, hostlink.SessionsUpdate{Upsert: []hostlink.Session{{ID: "a1", Updated: 30}}, Remove: []string{"a2"}})
	if got := ids(h.Ordered(time.Now(), hostlink.Session{})); !reflect.DeepEqual(got, []string{"a1", "b1"}) {
		t.Errorf("after update %v", got)
	}
	// 一台连不上：列着几台时注明是哪台；连上了就清掉
	d.Fail(b.ID, "对方拒绝连接")
	if got := h.Problem(); got != "b：无法读取对话列表：对方拒绝连接" {
		t.Errorf("problem %q", got)
	}
	// 连不上的那台，刷新时重连
	h.Refresh()
	if d.Opened(b.ID) != 2 || d.Opened(a.ID) != 1 {
		t.Errorf("opened a %d, b %d", d.Opened(a.ID), d.Opened(b.ID))
	}
	d.Fail(b.ID, "")
	if h.Problem() != "" {
		t.Errorf("problem %q", h.Problem())
	}
	// 只列 b：a 的订阅断开、会话拿掉
	h.ListOnly(b.ID)
	if h.AllHosts() || h.Backend() != b.ID || !reflect.DeepEqual(d.Watching(), []string{b.ID}) || !reflect.DeepEqual(ids(h.Sessions()), []string{"b1"}) {
		t.Errorf("watching %v, sessions %v", d.Watching(), ids(h.Sessions()))
	}
	// 断开以后那台再推来的不算
	d.PushStale(a.ID, hostlink.SessionsUpdate{Full: true, Upsert: []hostlink.Session{{ID: "late"}}})
	if got := ids(h.Sessions()); !reflect.DeepEqual(got, []string{"b1"}) {
		t.Errorf("stale push landed: %v", got)
	}
}

func TestGroupsAndPins(t *testing.T) {
	d := hubtest.NewDevices()
	h, s := newHub(t, d)
	a, _ := h.AddHost("a", "", d.Found("a"))
	now := time.Date(2026, 11, 22, 15, 0, 0, 0, time.Local)
	midnight := time.Date(2026, 11, 22, 0, 0, 0, 0, time.Local).UnixMilli()
	d.Push(a.ID, hostlink.SessionsUpdate{Full: true, Upsert: []hostlink.Session{
		{ID: "new", Updated: midnight + 1000},
		{ID: "pinned-old", Updated: midnight - 1000},
		{ID: "archived", Updated: midnight + 500, Archived: true},
		{ID: "old", Updated: midnight - 2000},
	}})
	failed := func(err error) { t.Error(err) }
	h.TogglePin(h.Sessions()[1], failed)
	g := h.Groups(now, hostlink.Session{})
	if !reflect.DeepEqual(ids(g.Pinned), []string{"pinned-old"}) || !reflect.DeepEqual(ids(g.Chats), []string{"new", "old"}) {
		t.Errorf("groups %v %v", ids(g.Pinned), ids(g.Chats))
	}
	// 置顶记在核心里，本机设置不记
	if got := d.TakeCallStrings("sessions."); !reflect.DeepEqual(got, []string{a.ID + ` sessions.pin {"pinned":true,"session":"pinned-old"}`}) || s.Pins() != nil {
		t.Errorf("发出 %q，本机记的 %v", got, s.Pins())
	}
	h.TogglePin(h.Sessions()[1], failed)
	g = h.Groups(now, hostlink.Session{})
	if got := d.TakeCallStrings("sessions."); len(g.Pinned) != 0 ||
		!reflect.DeepEqual(ids(g.Chats), []string{"pinned-old", "new", "old"}) ||
		len(got) != 2 || !strings.Contains(got[0], `"pinned":false`) || !strings.Contains(got[1], `sessions.order`) {
		t.Errorf("取消置顶：chats=%v 发出 %q", ids(g.Chats), got)
	}
}

func TestRemovingTheViewedHost(t *testing.T) {
	d := hubtest.NewDevices()
	h, _ := newHub(t, d)
	a, _ := h.AddHost("a", "", d.Found("a"))
	b, _ := h.AddHost("b", "", d.Found("b"))
	h.Start()
	d.Push(a.ID, hostlink.SessionsUpdate{Full: true, Upsert: []hostlink.Session{{ID: "a1"}}})
	if err := h.RemoveHost(a.ID); err != nil {
		t.Fatal(err)
	}
	if h.Backend() != b.ID || !reflect.DeepEqual(d.Watching(), []string{b.ID}) || len(h.Sessions()) != 0 || !reflect.DeepEqual(d.Retained(), []string{b.ID}) {
		t.Errorf("backend %q, watching %v, sessions %v, retained %v", h.Backend(), d.Watching(), h.Sessions(), d.Retained())
	}
	if h.Name(a.ID) != "已删除的设备" {
		t.Error("removed host still named")
	}
}

func TestChangingTheKeyReconnects(t *testing.T) {
	d := hubtest.NewDevices()
	h, _ := newHub(t, d)
	a, _ := h.AddHost("a", "", d.Found("a"))
	h.Start()
	renamed := a
	renamed.CustomName = "工作站"
	_ = h.UpdateHost(renamed)
	if d.Opened(a.ID) != 1 || h.Name(a.ID) != "工作站" {
		t.Errorf("rename reconnected: %d", d.Opened(a.ID))
	}
	rekeyed := renamed
	rekeyed.Key = "~/.ssh/other"
	_ = h.UpdateHost(rekeyed)
	if d.Opened(a.ID) != 2 {
		t.Errorf("opened %d", d.Opened(a.ID))
	}
	if got := h.OtherNames("x"); !reflect.DeepEqual(got, []string{"工作站"}) {
		t.Errorf("names %v", got)
	}
}

func TestConfigHostsSkipKnownAndLocalhost(t *testing.T) {
	d := hubtest.NewDevices()
	d.Config = []string{"box", "localhost", "lab"}
	h, _ := newHub(t, d)
	got, err := h.ConfigHosts([]string{"box"})
	if err != nil || !reflect.DeepEqual(got, []string{"lab"}) {
		t.Errorf("config hosts %v %v", got, err)
	}
}

// 分组算好存着：列表、置顶、开着的会话变了才重算，侧栏每帧取到的是同一份。
func TestGroupsFollowChanges(t *testing.T) {
	d := hubtest.NewDevices()
	h, _ := newHub(t, d)
	x, _ := h.AddHost("box", "", d.Found("box"))
	now := time.Date(2026, 11, 22, 12, 0, 0, 0, time.Local)
	today := now.Add(-time.Hour).UnixMilli()
	d.Push(x.ID, hostlink.SessionsUpdate{Full: true, Upsert: []hostlink.Session{
		{ID: "a", Updated: today, Created: today, Rank: float64(today)}, {ID: "b", Updated: today - 1, Created: today - 1, Rank: float64(today - 1)}, {ID: "c", Updated: 1, Archived: true},
	}})
	g := h.Groups(now, hostlink.Session{})
	if again := h.Groups(now, hostlink.Session{}); &again.Chats[0] != &g.Chats[0] {
		t.Error("没变却重算了")
	}
	check := func(what string, now time.Time, current hostlink.Session, pinned, chats, archived []string) {
		t.Helper()
		g := h.Groups(now, current)
		got := [][]string{ids(g.Pinned), ids(g.Chats), ids(h.Archived(now, current))}
		if want := [][]string{pinned, chats, archived}; !reflect.DeepEqual(got, want) {
			t.Errorf("%s：%v，要 %v", what, got, want)
		}
	}
	check("起头", now, hostlink.Session{}, nil, []string{"a", "b"}, []string{"c"})
	h.TogglePin(hostlink.Session{Backend: x.ID, ID: "b"}, func(err error) { t.Error(err) })
	check("置顶", now, hostlink.Session{}, []string{"b"}, []string{"a"}, []string{"c"})
	h.SetArchived([]hostlink.Session{{Backend: x.ID, ID: "a"}}, true, func(err error) { t.Error(err) })
	check("归档", now, hostlink.Session{}, []string{"b"}, nil, []string{"a", "c"})
	d.Push(x.ID, hostlink.SessionsUpdate{Upsert: []hostlink.Session{{ID: "n", Updated: today + 1, Created: today + 1, Rank: float64(today + 1)}}})
	check("推来新的", now, hostlink.Session{}, []string{"b"}, []string{"n"}, []string{"a", "c"})
	check("开着的不在列表里", now, hostlink.Session{Backend: x.ID, ID: "new"}, []string{"b"}, []string{"new", "n"}, []string{"a", "c"})
	h.ListOnly(x.ID) // 列哪几台没变，照样重算
	check("刷新", now.Add(24*time.Hour), hostlink.Session{}, []string{"b"}, []string{"n"}, []string{"a", "c"})
}

func TestSetHostMatchedKeyPersistsWithoutReconnecting(t *testing.T) {
	d := hubtest.NewDevices()
	d.OnChat = func(l *hubtest.ChatLink) { l.Connect() }
	h, _, dir := newHubIn(t, d)
	h.Start()
	direct, err := h.AddHost("box", "", d.Found("box"))
	if err != nil {
		t.Fatal(err)
	}
	h.NewChat()
	watchBefore := h.watches[direct.ID]
	connBefore := h.conns[direct.ID]
	if watchBefore == nil || connBefore == nil {
		t.Fatalf("expected active watch and conn, got watch=%v conn=%v", watchBefore, connBefore)
	}

	// 空 keyID 不写入
	if err := h.SetHostMatchedKey(direct.ID, ""); err != nil {
		t.Fatal(err)
	}
	if x, _ := h.Host(direct.ID); x.Key != "" {
		t.Fatalf("empty keyID should not update host: %q", x.Key)
	}

	// 自动模式首次匹配：写盘、不重建 watch/conn
	if err := h.SetHostMatchedKey(direct.ID, "k-12345678"); err != nil {
		t.Fatal(err)
	}
	if x, _ := h.Host(direct.ID); x.Key != "k-12345678" {
		t.Fatalf("expected Key=k-12345678, got %q", x.Key)
	}
	if h.watches[direct.ID] != watchBefore || h.conns[direct.ID] != connBefore || d.Opened(direct.ID) != 1 {
		t.Fatalf("SetHostMatchedKey tore down active links: opened=%d", d.Opened(direct.ID))
	}
	reloaded, err := settings.Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	if got := reloaded.Hosts(); len(got) != 1 || got[0].Key != "k-12345678" {
		t.Fatalf("persisted hosts = %+v", got)
	}

	// 已有 Key 时不再覆盖
	if err := h.SetHostMatchedKey(direct.ID, "k-99999999"); err != nil {
		t.Fatal(err)
	}
	if x, _ := h.Host(direct.ID); x.Key != "k-12345678" {
		t.Fatalf("existing Key should not be overwritten, got %q", x.Key)
	}

	// ViaDebian 不写入 Key
	deb, err := h.AddHostVia("deb-box", sshlink.ViaDebian, "", d.Found("deb-box"))
	if err != nil {
		t.Fatal(err)
	}
	if err := h.SetHostMatchedKey(deb.ID, "k-12345678"); err != nil {
		t.Fatal(err)
	}
	if x, _ := h.Host(deb.ID); x.Key != "" {
		t.Fatalf("ViaDebian host should stay empty key, got %q", x.Key)
	}
}

type retainLogDevices struct {
	*hubtest.Devices
	retainLog [][]string
}

func (d *retainLogDevices) Retain(ids []string, dropDebianTargets ...string) {
	d.retainLog = append(d.retainLog, slices.Clone(ids))
	d.Devices.Retain(ids, dropDebianTargets...)
}

func TestUpdateHostKeyChangeDropsExistingLink(t *testing.T) {
	d := &retainLogDevices{Devices: hubtest.NewDevices()}
	s, err := settings.Load(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	sync := func(f func()) { f() }
	h := New(s, Ports{Conn: d, Files: d.Devices, SSHConfig: d.Devices, Local: d.Devices}, sync, sync)
	h.SearchDelay = 0
	h.Start()
	direct, err := h.AddHost("box", "", d.Found("box"))
	if err != nil {
		t.Fatal(err)
	}
	if err := h.SetHostMatchedKey(direct.ID, "k-1"); err != nil {
		t.Fatal(err)
	}
	d.retainLog = nil

	// 用户显式切回自动模式（Key=""）时，UpdateHost 必须先经 Retain 释放旧 SSH 连接再重订
	cur, _ := h.Host(direct.ID)
	cur.Key = ""
	if err := h.UpdateHost(cur); err != nil {
		t.Fatal(err)
	}
	if len(d.retainLog) == 0 || slices.Contains(d.retainLog[0], direct.ID) {
		t.Fatalf("expected Retain excluding %s before Refresh, got retainLog=%v", direct.ID, d.retainLog)
	}
}

func TestLocalConfigPersistenceAndIndependentWrites(t *testing.T) {
	d := hubtest.NewDevices()
	h, _, dir := newHubIn(t, d)
	baseCfg := hostlink.DebianConfig{
		Rootfs:      hostlink.DebianOwnRootfs,
		User:        "zeta",
		UID:         1000,
		GID:         1000,
		Home:        "/home/zeta",
		DefaultCwd:  "/home/zeta/default",
		DisplayName: "Pixel 9",
	}
	h.SetLocal(baseCfg)
	x, ok := h.Host(settings.Local)
	if !ok || x.Name() != "Pixel 9" || x.DefaultCwd != "/home/zeta/default" || h.LocalCwd() != "" {
		t.Fatalf("initial local = %+v, ok=%v userCwd=%q", x, ok, h.LocalCwd())
	}

	// 只改名不固化推导出的默认目录。
	if err := h.RenameHost(settings.Local, "开发机"); err != nil {
		t.Fatal(err)
	}
	if got, _ := h.Host(settings.Local); got.Name() != "开发机" || got.CustomName != "开发机" || got.DefaultCwd != "/home/zeta/default" || h.LocalCwd() != "" {
		t.Fatalf("after RenameHost: %+v userCwd=%q", got, h.LocalCwd())
	}

	// 用户主动把本机目录设成与当前默认值相同的路径：必须写入配置文件，后续环境默认目录变化时保持用户所选。
	if err := h.SetHostCwd(settings.Local, "/home/zeta/default"); err != nil {
		t.Fatal(err)
	}
	if h.LocalCwd() != "/home/zeta/default" {
		t.Fatalf("LocalCwd after setting same-as-default = %q", h.LocalCwd())
	}
	changedDefault := baseCfg
	changedDefault.DefaultCwd = "/home/zeta/env-new"
	h.SetLocal(changedDefault)
	if got, _ := h.Host(settings.Local); got.DefaultCwd != "/home/zeta/default" {
		t.Fatalf("user-set cwd should survive env default change: %+v", got)
	}

	// 改到另一个自定义目录并模拟重启恢复。
	if err := h.SetHostCwd(settings.Local, "/home/zeta/proj"); err != nil {
		t.Fatal(err)
	}
	s2, err := settings.Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	h2 := New(s2, testPorts(d), func(f func()) { f() }, func(f func()) { f() })
	h2.SetLocal(baseCfg)
	got2, ok := h2.Host(settings.Local)
	if !ok || got2.Name() != "开发机" || got2.CustomName != "开发机" || got2.DefaultCwd != "/home/zeta/proj" || h2.LocalCwd() != "/home/zeta/proj" {
		t.Fatalf("reloaded local = %+v, ok=%v userCwd=%q", got2, ok, h2.LocalCwd())
	}

	// 清空自定义名回退回真实的 DisplayName（Pixel 9），同时保持自定义工作目录。
	if err := h2.RenameHost(settings.Local, ""); err != nil {
		t.Fatal(err)
	}
	if got3, _ := h2.Host(settings.Local); got3.Name() != "Pixel 9" || got3.CustomName != "" || got3.DefaultCwd != "/home/zeta/proj" {
		t.Fatalf("after clearing custom name: %+v", got3)
	}

	// 清空用户设置目录后，立即回退到 Linux 环境默认目录。
	if err := h2.SetHostCwd(settings.Local, ""); err != nil {
		t.Fatal(err)
	}
	if got4, _ := h2.Host(settings.Local); got4.DefaultCwd != "/home/zeta/default" || h2.LocalCwd() != "" {
		t.Fatalf("after clearing user cwd: %+v userCwd=%q", got4, h2.LocalCwd())
	}
}

func TestOptionalPlatformPortsAreTrulyOptional(t *testing.T) {
	d := hubtest.NewDevices()
	d.Config = []string{"box", "localhost", "lab"}
	d.KeyList = []string{"~/.ssh/id_ed25519"}
	sync := func(f func()) { f() }

	// 1. 最小形态：只注入必选 Conn + Files，不注入 SSHConfig 与 Local
	sMin, err := settings.Load(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	hMin := New(sMin, Ports{Conn: d, Files: d}, sync, sync)
	if hosts, err := hMin.ConfigHosts(nil); err != nil || hosts != nil {
		t.Fatalf("minimal ConfigHosts = %v, %v", hosts, err)
	}
	if keys := hMin.Keys(); keys != nil {
		t.Fatalf("minimal Keys = %v, want nil", keys)
	}
	if _, err := hMin.EnsureLocalHelper(); err == nil {
		t.Fatal("minimal EnsureLocalHelper should fail without LocalEnv port")
	}
	hMin.SetLocal(hostlink.DebianConfig{Rootfs: hostlink.DebianOwnRootfs, User: "zeta", Home: "/home/zeta"})
	hMin.SetLocalSharedFolders([]hostlink.SharedFolder{{Name: "dl", Source: "/sdcard"}})
	if hMin.HasLocal() {
		t.Fatal("minimal hub must stay without local device when LocalEnv port is nil")
	}

	// 2. Windows 形态：Conn + Files + SSHConfig（不注入 Local）
	sWin, err := settings.Load(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	hWin := New(sWin, Ports{Conn: d, Files: d, SSHConfig: d}, sync, sync)
	if hosts, err := hWin.ConfigHosts([]string{"box"}); err != nil || !reflect.DeepEqual(hosts, []string{"lab"}) {
		t.Fatalf("Windows ConfigHosts = %v, %v", hosts, err)
	}
	if keys := hWin.Keys(); !reflect.DeepEqual(keys, []string{"~/.ssh/id_ed25519"}) {
		t.Fatalf("Windows Keys = %v", keys)
	}
	if _, err := hWin.EnsureLocalHelper(); err == nil {
		t.Fatal("Windows EnsureLocalHelper should fail without LocalEnv port")
	}

	// 3. Android 形态：Conn + Files + Local（不注入 SSHConfig）
	sAnd, err := settings.Load(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	hAnd := New(sAnd, Ports{Conn: d, Files: d, Local: d}, sync, sync)
	if hosts, err := hAnd.ConfigHosts(nil); err != nil || !reflect.DeepEqual(hosts, []string{"box", "lab"}) {
		t.Fatalf("Android ConfigHosts = %v, %v", hosts, err)
	}
	if keys := hAnd.Keys(); keys != nil {
		t.Fatalf("Android Keys = %v, want nil", keys)
	}
	if helperPath, err := hAnd.EnsureLocalHelper(); err != nil || helperPath == "" {
		t.Fatalf("Android EnsureLocalHelper = %q, %v", helperPath, err)
	}

	// 4. 两步 TOFU 探测原语直通 Connector 端口
	info, err := hMin.FetchHostKey(t.Context(), "me@box")
	if err != nil || info.HostKey != d.HostKey() || info.Fingerprint == "" {
		t.Fatalf("FetchHostKey = %+v, %v", info, err)
	}
	if found, err := hMin.ProbeVerified(t.Context(), "me@box", info.HostKey, ""); err != nil || found.HostKey != info.HostKey {
		t.Fatalf("ProbeVerified = %+v, %v", found, err)
	}
}

func TestLookupSession(t *testing.T) {
	d := hubtest.NewDevices()
	h, _ := newHub(t, d)
	a, _ := h.AddHost("a", "", d.Found("a"))
	h.Start()
	d.Push(a.ID, hostlink.SessionsUpdate{Full: true, Upsert: []hostlink.Session{
		{ID: "cached-1", File: "/tmp/cached-1.jsonl", Title: "本地已有"},
	}})

	if got, ok := h.Session(a.ID, "cached-1"); !ok || got.Title != "本地已有" {
		t.Fatalf("缓存命中失败：got=%+v ok=%v", got, ok)
	}
	if calls := d.TakeCallStrings("sessions.lookup"); len(calls) != 0 {
		t.Fatalf("缓存命中不应发起远端 lookup：%v", calls)
	}

	d.OnChat = func(l *hubtest.ChatLink) {
		l.Connect()
		l.OnCall(func(c hubtest.Call) (json.RawMessage, error) {
			if c.Method == "sessions.lookup" {
				if raw, ok := c.Params["sessions"].([]string); ok && len(raw) == 1 && raw[0] == "remote-2" {
					return json.RawMessage(`[{"id":"remote-2","file":"/tmp/r2.jsonl","harness":"agy","cwd":"/w","title":"远端命中","live":true}]`), nil
				}
				return json.RawMessage(`[]`), nil
			}
			return nil, nil
		})
	}

	got, ok, err := LookupRemoteSession(t.Context(), h.Remote(a.ID), a.ID, "remote-2")
	if err != nil || !ok || got.ID != "remote-2" || got.Backend != a.ID || got.Harness != "agy" || got.Title != "远端命中" {
		t.Fatalf("远端 lookup 失败：got=%+v ok=%v err=%v", got, ok, err)
	}
	if _, ok, err := LookupRemoteSession(t.Context(), h.Remote(a.ID), a.ID, "missing-3"); err != nil || ok {
		t.Fatalf("缺失会话不应命中：ok=%v err=%v", ok, err)
	}
}
