package mobile

import (
	"encoding/json"
	"strconv"
	"sync"
	"testing"

	"github.com/dzshzx/Zeta/client/hostlink"
	"github.com/dzshzx/Zeta/client/sshlink"
	"github.com/dzshzx/Zeta/client/sshtest"
	"github.com/dzshzx/Zeta/hub/host"
	"github.com/dzshzx/Zeta/hub/hubtest"
	"github.com/dzshzx/Zeta/hub/locales"
	"github.com/dzshzx/Zeta/hub/settings"
)

// addDevice 探测并添加 me@box，答它的编号。
// addBareDevice 加一台设备，不管它的连接怎么应答。
func addBareDevice(t *testing.T, c *Core) string {
	t.Helper()
	p := call[Probed](t, c, "probe", map[string]string{"target": "me@box"})
	added := call[AddReply](t, c, "add", map[string]string{"token": p.Token})
	return added.ID
}

func device(t *testing.T, c *Core, id string) DeviceInfo {
	t.Helper()
	for _, d := range call[[]DeviceInfo](t, c, "devices", nil) {
		if d.ID == id {
			return d
		}
	}
	t.Fatalf("没有设备 %s", id)
	return DeviceInfo{}
}

// failed 是调 method 答的出错原因；没出错时测试失败。
func failed(t *testing.T, c *Core, method string, params any) string {
	t.Helper()
	raw, _ := json.Marshal(params)
	var v struct{ Error string }
	if err := json.Unmarshal(c.Call(method, raw), &v); err != nil || v.Error == "" {
		t.Fatalf("%s 没出错", method)
	}
	return v.Error
}

// 改名：起了名字用它，清空回到设备自己的名字；和别的设备重名的不行。
func TestDeviceRename(t *testing.T) {
	c, _ := newCore(t)
	id := addBareDevice(t, c)
	call[map[string]bool](t, c, "device.rename", map[string]string{"id": id, "name": " 工作站 "})
	if d := device(t, c, id); d.Name != "工作站" || d.CustomName != "工作站" || d.Original != "me@box" {
		t.Fatalf("改名后 %+v", d)
	}
	call[map[string]bool](t, c, "device.rename", map[string]string{"id": id, "name": ""})
	if d := device(t, c, id); d.Name != "me@box" || d.CustomName != "" {
		t.Fatalf("清空名字后 %+v", d)
	}
	failed(t, c, "device.rename", map[string]string{"id": "gone", "name": "x"})
}

// 默认工作目录：先到设备上核对，进得去才存（~ 换成家目录）；进不去答原因不存；「连接」关着时答核对不了，由界面决定仍然保存。
func TestDeviceCwd(t *testing.T) {
	c, d := newCore(t)
	d.DirProblems = map[string]string{"/srv/no": "进不去"}
	id := addBareDevice(t, c)
	home := device(t, c, id).Home

	got := call[CwdCheck](t, c, "device.checkcwd", map[string]string{"id": id, "path": "~/work/"})
	if got.Path != home+"/work" || got.Problem != "" || got.Unchecked != "" || got.Off {
		t.Fatalf("进得去的 %+v", got)
	}
	if cwd := device(t, c, id).DefaultCwd; cwd != home+"/work" {
		t.Fatalf("没存上：%q", cwd)
	}
	got = call[CwdCheck](t, c, "device.checkcwd", map[string]string{"id": id, "path": "/srv/no"})
	if cwd := device(t, c, id).DefaultCwd; got.Problem != "进不去" || cwd != home+"/work" {
		t.Fatalf("进不去的 %+v，存着 %q", got, cwd)
	}
	failed(t, c, "device.checkcwd", map[string]string{"id": id, "path": "rel"})

	call[map[string]bool](t, c, "connect", map[string]any{"id": id, "on": false})
	got = call[CwdCheck](t, c, "device.checkcwd", map[string]string{"id": id, "path": "/opt"})
	if !got.Off || device(t, c, id).DefaultCwd != home+"/work" {
		t.Fatalf("关着时 %+v", got)
	}
	call[map[string]bool](t, c, "device.setcwd", map[string]string{"id": id, "path": "/opt"})
	if cwd := device(t, c, id).DefaultCwd; cwd != "/opt" {
		t.Fatalf("仍然保存后 %q", cwd)
	}
	if checked := d.Checked(); len(checked) != 2 {
		t.Fatalf("到设备上核对了 %q", checked)
	}
}

// 「常规」的自动加载网络图片存进设置。
func TestPrefs(t *testing.T) {
	c, _ := newCore(t)
	if call[Prefs](t, c, "prefs", nil).AutoLoadRemoteImages {
		t.Fatal("默认就开着")
	}
	call[map[string]bool](t, c, "prefs.set", map[string]bool{"auto_load_remote_images": true})
	if !call[Prefs](t, c, "prefs", nil).AutoLoadRemoteImages || !c.hub.Settings().AutoLoadRemoteImages() {
		t.Fatal("没存上")
	}
}

// quotaAnswer 是 quota.get 的应答：relay 不空时在用中转，否则是用了 42% 的订阅额度。
func quotaAnswer(relay string) json.RawMessage {
	if relay != "" {
		return json.RawMessage(`{"snapshot":null,"relay":"` + relay + `"}`)
	}
	return json.RawMessage(`{"snapshot":{"windows":[{"kind":"five_hour","group":"session","used":0.42,"severity":"warning",` +
		`"label":"5 小时"}],"updatedAt":"2099-01-01T00:00:00Z"},"relay":""}`)
}

// 首页那一行：在用中转时写中转名、不写额度；在用订阅时写最要紧的窗口用了多少。
func TestDeviceHint(t *testing.T) {
	c, d, changed := newWatchedCore(t)
	var mu sync.Mutex
	relay := "r1"
	d.OnChat = func(l *hubtest.ChatLink) {
		l.Connect()
		l.OnCall(func(call hubtest.Call) (json.RawMessage, error) {
			if call.Method == "quota.get" {
				mu.Lock()
				defer mu.Unlock()
				return quotaAnswer(relay), nil
			}
			if call.Method == "accounts.list" { // 和 quota.get 说的一致：读到账号时也告诉额度在用的是不是中转
				mu.Lock()
				defer mu.Unlock()
				return json.RawMessage(`{"accounts":[],"relays":[{"name":"r1","current":` + strconv.FormatBool(relay != "") + `}]}`), nil
			}
			return json.RawMessage(`{}`), nil
		})
	}
	id := addBareDevice(t, c)
	call[map[string]bool](t, c, "settings.open", nil)
	until(t, c, changed, func() bool { // 账号和额度都读完：晚到的那份会改额度认的中转
		r := c.hub.Remote(id)
		_, loaded := r.Accounts.State()
		return loaded && !r.Quota.Refreshing() && r.Quota.Relay() == "r1"
	})
	if h := device(t, c, id); h.Relay != "r1" || h.Used != -1 {
		t.Fatalf("在用中转 %+v", h)
	}
	mu.Lock()
	relay = ""
	mu.Unlock()
	c.Do(func() { c.hub.Remote(id).Quota.Refresh(true) })
	until(t, c, changed, func() bool { r := c.hub.Remote(id); return !r.Quota.Refreshing() && r.Quota.Relay() == "" })
	if h := device(t, c, id); h.Relay != "" || h.Used != 42 {
		t.Fatalf("在用订阅 %+v", h)
	}
}

// device.add 与 settings.sync 把设备与归属中枢的设置写入内存并落盘。
func TestDeviceAddAndSettingsSync(t *testing.T) {
	c, _ := newCore(t)
	c.hasKey = func(id string) bool { return id == "k-1" }
	hostKey := sshlink.EncodeHostKey(sshtest.NewKey(t).PublicKey())
	first := call[AddReply](t, c, "device.add", map[string]any{
		"target":   "me@10.0.0.1:2222",
		"via":      sshlink.ViaDirect,
		"home":     "/home/me",
		"hostname": "ws",
		"host_key": hostKey,
		"key":      "k-1",
	})
	if !first.OK || first.ID == "" || first.Device.ID != first.ID || first.Device.HostKey != hostKey || first.Device.Key != "k-1" {
		t.Fatalf("first device.add = %+v", first)
	}
	call[OKReply](t, c, "device.rename", map[string]string{"id": first.ID, "name": "工作站"})
	second := call[AddReply](t, c, "device.add", map[string]any{
		"target": "deb-box",
		"via":    sshlink.ViaDebian,
		"home":   "/home/zeta",
		"agy":    "1.2.3",
	})
	call[OKReply](t, c, "connect", map[string]any{"id": second.ID, "on": false})

	list := call[[]DeviceInfo](t, c, "devices", nil)
	if len(list) != 2 || list[0].ID != first.ID || list[0].CustomName != "工作站" || list[0].HostKey != hostKey || !list[1].Off || list[1].DefaultHarness != "agy" {
		t.Fatalf("devices = %+v", list)
	}

	dark := true
	call[OKReply](t, c, "settings.sync", map[string]any{
		"backend":                 first.ID,
		"pane_all":                true,
		"session_sort":            "created",
		"dark_set":                true,
		"dark":                    &dark,
		"auto_load_remote_images": true,
		"auto_update_check":       false,
		"update_checked_at":       int64(1795000300000),
		"update_notified":         905,
		"remote_claude":           []string{first.ID + "/defaultHarness=agy", first.ID + "/autoCompact=false"},
	})
	st := call[State](t, c, "state", nil)
	if st.Backend != first.ID || st.Listed != "" || st.Side.Sort != "created" {
		t.Fatalf("settings.sync 后 state = backend:%q listed:%q sort:%q", st.Backend, st.Listed, st.Side.Sort)
	}
	if !call[Prefs](t, c, "prefs", nil).AutoLoadRemoteImages {
		t.Fatal("autoLoadRemoteImages 未同步")
	}
	if d := device(t, c, first.ID); d.DefaultHarness != "agy" {
		t.Fatalf("defaultHarness = %q", d.DefaultHarness)
	}
	s := c.hub.Settings()
	if got, set := s.Dark(); !set || !got {
		t.Fatalf("dark = (%v, %v)", got, set)
	}
	if s.AutoUpdateCheck() || s.UpdateCheckedAt().UnixMilli() != 1795000300000 || s.UpdateNotified() != 905 {
		t.Fatalf("update prefs mismatch: auto=%v at=%d notified=%d", s.AutoUpdateCheck(), s.UpdateCheckedAt().UnixMilli(), s.UpdateNotified())
	}
	if s.SessionSort() != settings.SortCreated {
		t.Fatalf("sessionSort = %q", s.SessionSort())
	}

	// dark 改回跟随系统（dark_set=true, dark=nil）
	call[OKReply](t, c, "settings.sync", map[string]any{"dark_set": true, "dark": nil})
	if _, set := s.Dark(); set {
		t.Fatal("dark 改回跟随系统后不应仍为已设置")
	}

	// pinned_sessions 同步落盘并刷新中枢内存
	call[OKReply](t, c, "settings.sync", map[string]any{
		"pinned_sessions": []string{first.ID + "/s1", "local-1", first.ID + "/s1"},
	})
	if got := s.Pins(); len(got) != 2 || got[0] != "local-1" || got[1] != first.ID+"/s1" {
		t.Fatalf("pins after settings.sync = %v", got)
	}
}

func TestLocalPersistenceAndRenameWithoutDebian(t *testing.T) {
	c, _ := newCore(t)
	snap := call[State](t, c, "state.snapshot", nil)
	if snap.LocalName != "" {
		t.Fatalf("initial LocalName = %q", snap.LocalName)
	}

	// 即使未配本机 Debian，也能给 local 改名并通过 state.delta 增量下发。
	call[OKReply](t, c, "device.rename", map[string]string{"id": settings.Local, "name": "我的手机"})
	d1 := call[StateDelta](t, c, "state.delta", map[string]uint64{"since": snap.Seq})
	if d1.Full || d1.LocalName == nil || *d1.LocalName != "我的手机" {
		t.Fatalf("delta after local rename = %+v", d1)
	}
	snap = ApplyDelta(snap, d1)
	if snap.LocalName != "我的手机" {
		t.Fatalf("applied LocalName = %q", snap.LocalName)
	}

	// 启用本机 Debian 后，local 自动套用已落盘的 customName 和 defaultCwd。
	call[OKReply](t, c, "device.setcwd", map[string]string{"id": settings.Local, "path": "/home/zeta/work"})
	call[LocalStatus](t, c, "local.set_env", map[string]any{
		"rootfs":       hostlink.DebianOwnRootfs,
		"user":         "zeta",
		"uid":          1000,
		"gid":          1000,
		"home":         "/home/zeta",
		"default_cwd":  "/home/zeta",
		"display_name": "Pixel 9",
	})
	st := call[State](t, c, "state.snapshot", nil)
	if len(st.Devices) != 1 || st.Devices[0].ID != settings.Local || st.Devices[0].Name != "我的手机" ||
		st.Devices[0].CustomName != "我的手机" || st.Devices[0].DefaultCwd != "/home/zeta/work" {
		t.Fatalf("local device after set_env = %+v", st.Devices)
	}

	// 清空本机自定义名后回退真实设备名 Pixel 9，且增量下发空串。
	call[OKReply](t, c, "device.rename", map[string]string{"id": settings.Local, "name": ""})
	d2 := call[StateDelta](t, c, "state.delta", map[string]uint64{"since": st.Seq})
	if d2.Full || d2.LocalName == nil || *d2.LocalName != "" {
		t.Fatalf("delta after clear local rename = %+v", d2)
	}
	st = ApplyDelta(st, d2)
	if st.LocalName != "" || st.Devices[0].Name != "Pixel 9" || st.Devices[0].CustomName != "" {
		t.Fatalf("state after clearing local name = %+v", st)
	}
}

func TestDeviceSetViaTrustHostKeyClearKeyAndCheck(t *testing.T) {
	c, d := newCore(t)
	var dropped []string
	c.hasKey = func(id string) bool { return id == "k-1" }
	c.dropKey = func(id string) { dropped = append(dropped, id) }

	key1 := sshlink.EncodeHostKey(sshtest.NewKey(t).PublicKey())
	key2 := sshlink.EncodeHostKey(sshtest.NewKey(t).PublicKey())
	added := call[AddReply](t, c, "device.add", map[string]any{
		"target":   "me@box",
		"via":      sshlink.ViaDirect,
		"home":     "/home/me",
		"hostname": "old-host",
		"host_key": key1,
		"key":      "k-1",
	})
	id := added.ID

	// device.trust_hostkey 拒绝非法公钥，合法公钥则更新并触发重连。
	if got := failed(t, c, "device.trust_hostkey", map[string]string{"id": id, "host_key": "not-a-key"}); got != locales.SshInvalidAcceptHostKey() {
		t.Fatalf("bad host key err = %q", got)
	}
	openedBefore := d.Opened(id)
	call[OKReply](t, c, "device.trust_hostkey", map[string]string{"id": id, "host_key": key2})
	if dev := device(t, c, id); dev.HostKey != key2 || d.Opened(id) != openedBefore+1 {
		t.Fatalf("after trust_hostkey: dev=%+v opened=%d (before=%d)", dev, d.Opened(id), openedBefore)
	}

	// device.clear_key 调用 DropKey 并清空所有引用它的主机 Key。
	call[OKReply](t, c, "device.clear_key", map[string]string{"key": "k-1"})
	if len(dropped) != 1 || dropped[0] != "k-1" {
		t.Fatalf("dropped = %v", dropped)
	}
	if dev := device(t, c, id); dev.Key != "" {
		t.Fatalf("key not cleared: %+v", dev)
	}

	// device.check：刷新 home/defaultCwd/hostname/matchedKey 且不重建连接。
	d.Probes["me@box"] = hubtest.Probe{
		Found: host.Found{
			Home:       "/home/newme",
			Hostname:   "new-host",
			Claude:     "2.0.0",
			System:     "Linux x86_64",
			HostKey:    key2,
			MatchedKey: "k-1",
		},
	}
	openedBefore = d.Opened(id)
	chk := call[DeviceCheck](t, c, "device.check", map[string]string{"id": id})
	if chk.HostKeyChanged || chk.Home != "/home/newme" || chk.Hostname != "new-host" || chk.MatchedKey != "k-1" ||
		chk.Device == nil || chk.Device.DefaultCwd != "/home/newme" || chk.Device.Key != "k-1" {
		t.Fatalf("device.check ok = %+v", chk)
	}
	if d.Opened(id) != openedBefore {
		t.Fatalf("device.check should not tear down connection: before=%d after=%d", openedBefore, d.Opened(id))
	}

	// device.check 指纹变化时返回 HostKeyChanged。
	key3 := sshlink.EncodeHostKey(sshtest.NewKey(t).PublicKey())
	d.Probes["me@box"] = hubtest.Probe{Err: &sshlink.HostKeyChangedError{Seen: key3}}
	chkChanged := call[DeviceCheck](t, c, "device.check", map[string]string{"id": id})
	if !chkChanged.HostKeyChanged || chkChanged.HostKey != key3 || chkChanged.Fingerprint != sshlink.Fingerprint(key3) {
		t.Fatalf("device.check changed = %+v", chkChanged)
	}

	// device.setvia：切 Debian 清空 hostKey/key；再切回直连恢复 hostKey/key。
	call[OKReply](t, c, "device.setvia", map[string]string{
		"id":     id,
		"via":    sshlink.ViaDebian,
		"target": "box-alias",
	})
	if dev := device(t, c, id); dev.Via != sshlink.ViaDebian || dev.Target != "box-alias" || dev.HostKey != "" || dev.Key != "" {
		t.Fatalf("after setvia debian = %+v", dev)
	}
	call[OKReply](t, c, "device.setvia", map[string]string{
		"id":       id,
		"via":      sshlink.ViaDirect,
		"target":   "me@box:2222",
		"host_key": key3,
		"key":      "k-1",
	})
	if dev := device(t, c, id); dev.Via != sshlink.ViaDirect || dev.Target != "me@box:2222" || dev.HostKey != key3 || dev.Key != "k-1" {
		t.Fatalf("after setvia direct = %+v", dev)
	}
}

func TestProbeAndDeviceSetKey(t *testing.T) {
	c, d := newCore(t)
	foundAuto := d.Found("auto-box")
	foundAuto.MatchedKey = "k-matched"
	d.Probes["auto@box"] = hubtest.Probe{Found: foundAuto}

	p1 := call[Probed](t, c, "probe", map[string]string{"target": "auto@box"})
	if p1.MatchedKey != "k-matched" {
		t.Fatalf("p1.MatchedKey = %q, want k-matched", p1.MatchedKey)
	}
	call[OKReply](t, c, "add", map[string]string{"token": p1.Token})

	p2 := call[Probed](t, c, "probe", map[string]string{"target": "explicit@box", "key": sshlink.KeyZeta})
	if p2.MatchedKey != sshlink.KeyZeta {
		t.Fatalf("p2.MatchedKey = %q, want %q", p2.MatchedKey, sshlink.KeyZeta)
	}
	call[OKReply](t, c, "add", map[string]string{"token": p2.Token})

	if got := d.ProbedKeys(); len(got) != 2 || got[0] != "" || got[1] != sshlink.KeyZeta {
		t.Fatalf("ProbedKeys = %v", got)
	}

	devs := call[[]DeviceInfo](t, c, "devices", nil)
	if len(devs) != 2 || devs[0].Key != "k-matched" || devs[1].Key != sshlink.KeyZeta {
		t.Fatalf("devices keys = %+v", devs)
	}

	// device.setkey 校验：不存在的设备、无效密钥 ID 均报错；改为 "" 或 "zeta" 走 UpdateHost 重连。
	if got := failed(t, c, "device.setkey", map[string]string{"id": "gone", "key": "zeta"}); got != locales.MobileDeviceGone() {
		t.Fatalf("gone err = %q", got)
	}
	if got := failed(t, c, "device.setkey", map[string]string{"id": devs[0].ID, "key": "k-missing"}); got != locales.SshImportedKeyInvalid() {
		t.Fatalf("missing key err = %q", got)
	}

	openedBefore := d.Opened(devs[0].ID)
	call[OKReply](t, c, "device.setkey", map[string]string{"id": devs[0].ID, "key": sshlink.KeyZeta})
	if got := device(t, c, devs[0].ID); got.Key != sshlink.KeyZeta {
		t.Fatalf("device key after set zeta = %q", got.Key)
	}
	if d.Opened(devs[0].ID) != openedBefore+1 {
		t.Fatalf("expected watch reopen on setkey, before=%d after=%d", openedBefore, d.Opened(devs[0].ID))
	}

	call[OKReply](t, c, "device.setkey", map[string]string{"id": devs[0].ID, "key": ""})
	if got := device(t, c, devs[0].ID); got.Key != "" {
		t.Fatalf("device key after set auto = %q", got.Key)
	}

	// 带 c.auth 的实例上可选中已导入密钥。
	sc := startCore(t)
	_, pemText := sshtest.NewKeyPEM(t, "")
	imported := call[ImportKeyReply](t, sc, "key.import", map[string]string{
		"name": "ed",
		"key":  pemText,
	})
	var hostID string
	sc.Do(func() {
		h, err := sc.hub.AddHost("me@box", "", host.Found{
			Home: "/home/me", System: "Linux x86_64", HostKey: sshlink.EncodeHostKey(sshtest.NewKey(t).PublicKey()),
		})
		if err != nil {
			t.Fatal(err)
		}
		hostID = h.ID
	})
	call[OKReply](t, sc, "device.setkey", map[string]string{"id": hostID, "key": imported.ID})
	if got := device(t, sc, hostID); got.Key != imported.ID {
		t.Fatalf("startCore device key = %q, want %q", got.Key, imported.ID)
	}
}
