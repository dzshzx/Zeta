package mobile

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strconv"
	"sync"
	"testing"
	"time"

	"github.com/dzshzx/Zeta/client/hostlink"
	"github.com/dzshzx/Zeta/client/sshlink"
	"github.com/dzshzx/Zeta/client/sshtest"
	"github.com/dzshzx/Zeta/hub"
	"github.com/dzshzx/Zeta/hub/host"
	"github.com/dzshzx/Zeta/hub/hubtest"
	"github.com/dzshzx/Zeta/hub/locales"
	"github.com/dzshzx/Zeta/hub/settings"
	"golang.org/x/crypto/ssh"
)

type stubMobileKeyStore struct {
	mu      sync.Mutex
	ids     []string
	dropped []string
}

func (s *stubMobileKeyStore) OwnSigner() (ssh.Signer, error) { return nil, errors.New("no own") }
func (s *stubMobileKeyStore) ImportedSigner(string) (ssh.Signer, error) {
	return nil, errors.New("no key")
}
func (s *stubMobileKeyStore) ImportedIDs() ([]string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.Clone(s.ids), nil
}
func (s *stubMobileKeyStore) DropKey(id string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.dropped = append(s.dropped, id)
}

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
	d.DirProblems = map[string]error{"/srv/no": errors.New("进不去")}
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

// prefs / prefs.set 支持全部中枢持有偏好项的局部更新与三态 dark 清空。
func TestPrefs(t *testing.T) {
	c, _ := newCore(t)
	init := call[Prefs](t, c, "prefs", nil)
	if init.Dark != nil || init.AutoLoadRemoteImages || !init.AutoUpdateCheck || init.UpdateCheckedAt != 0 || init.UpdateNotified != 0 || init.SessionSort != string(settings.SortReplied) {
		t.Fatalf("默认 prefs 异常：%+v", init)
	}

	// 只传单个字段（iOS 兼容写法），其他字段保持不变。
	call[OKReply](t, c, "prefs.set", map[string]any{"auto_load_remote_images": true})
	afterImg := call[Prefs](t, c, "prefs", nil)
	if !afterImg.AutoLoadRemoteImages || !afterImg.AutoUpdateCheck || afterImg.Dark != nil {
		t.Fatalf("只改图片开关后：%+v", afterImg)
	}

	// 同时改 dark 与更新三项，再局部改一个字段不覆盖 dark。
	call[OKReply](t, c, "prefs.set", map[string]any{
		"dark":              true,
		"auto_update_check": false,
		"update_checked_at": int64(1795000300000),
		"update_notified":   905,
	})
	call[OKReply](t, c, "prefs.set", map[string]any{"auto_load_remote_images": false})
	mid := call[Prefs](t, c, "prefs", nil)
	if mid.Dark == nil || !*mid.Dark || mid.AutoLoadRemoteImages || mid.AutoUpdateCheck || mid.UpdateCheckedAt != 1795000300000 || mid.UpdateNotified != 905 {
		t.Fatalf("局部更新后：%+v", mid)
	}

	// dark 显式传 null 清除回跟随系统，update_checked_at 传 0 回到 0。
	call[OKReply](t, c, "prefs.set", map[string]any{"dark": nil, "update_checked_at": int64(0)})
	cleared := call[Prefs](t, c, "prefs", nil)
	if cleared.Dark != nil || cleared.UpdateCheckedAt != 0 || cleared.UpdateNotified != 905 {
		t.Fatalf("清空 dark 与 checkedAt 后：%+v", cleared)
	}
	if _, set := c.hub.Settings().Dark(); set {
		t.Fatal("dark 清除后不应仍为已设置")
	}

	// sort 写入后 prefs 只读返回最新排序。
	call[OKReply](t, c, "sort", map[string]string{"sort": "created"})
	if got := call[Prefs](t, c, "prefs", nil).SessionSort; got != "created" {
		t.Fatalf("prefs.session_sort = %q, want created", got)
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
		_, loaded := r.AccountsFor("").State()
		return loaded && !r.QuotaFor("").Refreshing() && r.QuotaFor("").Relay() == "r1"
	})
	if h := device(t, c, id); h.Relay != "r1" || h.Used != -1 {
		t.Fatalf("在用中转 %+v", h)
	}
	mu.Lock()
	relay = ""
	mu.Unlock()
	c.Do(func() { c.hub.Remote(id).QuotaFor("").Refresh(true) })
	until(t, c, changed, func() bool {
		r := c.hub.Remote(id)
		return !r.QuotaFor("").Refreshing() && r.QuotaFor("").Relay() == ""
	})
	if h := device(t, c, id); h.Relay != "" || h.Used != 42 {
		t.Fatalf("在用订阅 %+v", h)
	}
}

// device.add、backend、device.setharness（含 if_unset）与 pins.list / pins.import。
func TestDeviceAddBackendHarnessAndPins(t *testing.T) {
	c, d := newCore(t)
	c.keys = &stubMobileKeyStore{ids: []string{"k-1"}}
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

	// allHosts 模式下调 backend 只切默认设备不退出全设备视图。
	call[OKReply](t, c, "list", map[string]string{"id": ""})
	call[OKReply](t, c, "backend", map[string]string{"id": second.ID})
	st := call[State](t, c, "state", nil)
	if st.Backend != second.ID || st.Listed != "" {
		t.Fatalf("list all + backend 后 state = backend:%q listed:%q", st.Backend, st.Listed)
	}

	// device.setharness 支持 if_unset：未设过时写入，已设过时跳过。
	call[OKReply](t, c, "device.setharness", map[string]any{"id": first.ID, "harness": "agy", "if_unset": true})
	if got := device(t, c, first.ID).DefaultHarness; got != "agy" {
		t.Fatalf("if_unset 首次设置后 = %q, want agy", got)
	}
	call[OKReply](t, c, "device.setharness", map[string]any{"id": first.ID, "harness": "claude", "if_unset": true})
	if got := device(t, c, first.ID).DefaultHarness; got != "agy" {
		t.Fatalf("if_unset 二次不应覆盖 = %q, want agy", got)
	}

	// pins.import 与 pins.list 合并本地待迁置顶和核心已报置顶，且 settings.sync 已删除。
	if why := failed(t, c, "settings.sync", map[string]any{}); why == "" {
		t.Fatal("settings.sync 应已删除")
	}
	call[OKReply](t, c, "pins.import", map[string]any{
		"pins": []string{first.ID + "/s1", "local-1", first.ID + "/s1"},
	})
	gotPins := call[PinsReply](t, c, "pins.list", nil).Pins
	if len(gotPins) != 2 || gotPins[0] != "local-1" || gotPins[1] != first.ID+"/s1" {
		t.Fatalf("pins.list = %v", gotPins)
	}
	// 核心推送新的已置顶会话后，pins.list 同时包含它。
	d.Push(first.ID, hostlink.SessionsUpdate{Full: true, Upsert: []hostlink.Session{{ID: "s-core", Pinned: true}}})
	c.Do(func() {})
	gotPins = call[PinsReply](t, c, "pins.list", nil).Pins
	wantCore := first.ID + "/s-core"
	foundCore := false
	for _, k := range gotPins {
		if k == wantCore {
			foundCore = true
		}
	}
	if !foundCore {
		t.Fatalf("pins.list 缺少核心置顶 %q: %v", wantCore, gotPins)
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

// 给本机改名不把当时推算出来的默认目录存成用户定的：之后 Linux 环境换了默认目录，本机跟着换。
func TestLocalRenameDoesNotPinDefaultCwd(t *testing.T) {
	c, _ := newCore(t)
	env := map[string]any{
		"rootfs": hostlink.DebianOwnRootfs, "user": "zeta", "uid": 1000, "gid": 1000,
		"home": "/home/zeta", "default_cwd": "/home/zeta/a", "display_name": "Pixel 9",
	}
	call[LocalStatus](t, c, "local.set_env", env)
	call[OKReply](t, c, "device.rename", map[string]string{"id": settings.Local, "name": "我的手机"})
	var saved string
	c.Do(func() { saved = c.hub.Settings().LocalCwd() })
	if saved != "" {
		t.Fatalf("只改了名字，默认目录却存成了 %q", saved)
	}
	env["default_cwd"] = "/home/zeta/b"
	call[LocalStatus](t, c, "local.set_env", env)
	st := call[State](t, c, "state.snapshot", nil)
	if len(st.Devices) != 1 || st.Devices[0].Name != "我的手机" || st.Devices[0].DefaultCwd != "/home/zeta/b" {
		t.Fatalf("换了 Linux 环境的默认目录后 = %+v", st.Devices)
	}
}

// 用户主动把本机目录设成与当前推导默认值相同时（经 device.setcwd 或 device.checkcwd），必须落盘保存，
// 后续 Linux 环境默认目录改变时保持用户所选。
func TestLocalSetCwdSameAsDefaultIsPersisted(t *testing.T) {
	c, _ := newCore(t)
	env := map[string]any{
		"rootfs": hostlink.DebianOwnRootfs, "user": "zeta", "uid": 1000, "gid": 1000,
		"home": "/home/zeta", "default_cwd": "/home/zeta/a", "display_name": "Pixel 9",
	}
	call[LocalStatus](t, c, "local.set_env", env)

	// 1. 经 device.checkcwd 选中与当前推导默认值相同的目录，必须核对并落盘保存
	chk := call[CwdCheck](t, c, "device.checkcwd", map[string]string{"id": settings.Local, "path": "/home/zeta/a"})
	if chk.Path != "/home/zeta/a" || chk.Problem != "" || chk.Unchecked != "" || chk.Off {
		t.Fatalf("checkcwd same-as-default = %+v", chk)
	}
	var saved string
	c.Do(func() { saved = c.hub.LocalCwd() })
	if saved != "/home/zeta/a" {
		t.Fatalf("checkcwd did not save local cwd equal to default: got %q", saved)
	}

	// Linux 环境默认目录变化后，用户主动保存的目录保持不变
	env["default_cwd"] = "/home/zeta/b"
	call[LocalStatus](t, c, "local.set_env", env)
	st := call[State](t, c, "state.snapshot", nil)
	if len(st.Devices) != 1 || st.Devices[0].DefaultCwd != "/home/zeta/a" {
		t.Fatalf("user-saved local cwd overwritten by env default: %+v", st.Devices)
	}

	// 2. 清空后经 device.setcwd 再次保存与新默认值相同的目录，同样落盘保存
	c.Do(func() { _ = c.hub.SetHostCwd(settings.Local, "") })
	call[OKReply](t, c, "device.setcwd", map[string]string{"id": settings.Local, "path": "/home/zeta/b"})
	c.Do(func() { saved = c.hub.LocalCwd() })
	if saved != "/home/zeta/b" {
		t.Fatalf("setcwd did not save local cwd equal to default: got %q", saved)
	}
}

func TestDeviceSetViaTrustHostKeyClearKeyAndCheck(t *testing.T) {
	c, d := newCore(t)
	ks := &stubMobileKeyStore{ids: []string{"k-1"}}
	c.keys = ks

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

	// device.clear_key 调用 KeyStore.DropKey 并清空所有引用它的主机 Key。
	call[OKReply](t, c, "device.clear_key", map[string]string{"key": "k-1"})
	if len(ks.dropped) != 1 || ks.dropped[0] != "k-1" {
		t.Fatalf("dropped = %v", ks.dropped)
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
	chk := call[Probed](t, c, "device.check", map[string]string{"id": id})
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
	chkChanged := call[Probed](t, c, "device.check", map[string]string{"id": id})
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

func TestLocalConfigHosts(t *testing.T) {
	c, d := newCore(t)

	// 1. 未配置本机 Debian 时返回未就绪错误
	if got := failed(t, c, "local.config_hosts", nil); got != locales.HubLocalNotReady() {
		t.Fatalf("unconfigured local.config_hosts err = %q, want %q", got, locales.HubLocalNotReady())
	}

	// 2. 配置本机 Debian 后返回别名列表，过滤 localhost；无别名时返回空 JSON 数组 []
	call[LocalStatus](t, c, "local.set_env", map[string]any{
		"rootfs": hostlink.DebianOwnRootfs,
		"user":   "zeta",
		"uid":    1000,
		"gid":    1000,
		"home":   "/home/zeta",
	})
	rawEmpty := string(c.Call("local.config_hosts", nil))
	if rawEmpty != `{"hosts":[]}` {
		t.Fatalf("empty local.config_hosts = %s, want {\"hosts\":[]}", rawEmpty)
	}

	d.Config = []string{"alpha", "localhost", "beta"}
	got := call[ConfigHostsReply](t, c, "local.config_hosts", nil)
	if !slices.Equal(got.Hosts, []string{"alpha", "beta"}) {
		t.Fatalf("local.config_hosts = %v, want [alpha beta]", got.Hosts)
	}

	// 3. 读取出错（含超时与底层错误）返回面向用户的错误消息
	d.ConfigErr = context.DeadlineExceeded
	if errMsg := failed(t, c, "local.config_hosts", nil); errMsg != sshlink.Describe(context.DeadlineExceeded) {
		t.Fatalf("timeout err = %q, want %q", errMsg, sshlink.Describe(context.DeadlineExceeded))
	}
	d.ConfigErr = errors.New("su: permission denied")
	if errMsg := failed(t, c, "local.config_hosts", nil); errMsg != "su: permission denied" {
		t.Fatalf("raw err = %q, want su: permission denied", errMsg)
	}
}

type asyncRetainDevices struct {
	*hubtest.Devices
	mu      sync.Mutex
	entered chan struct{}
	release chan struct{}
	wg      sync.WaitGroup
}

func (d *asyncRetainDevices) arm() (entered, release chan struct{}) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.entered = make(chan struct{})
	d.release = make(chan struct{})
	return d.entered, d.release
}

func (d *asyncRetainDevices) Retain(ids []string, dropDebianTargets ...string) {
	d.Devices.Retain(ids, dropDebianTargets...)
	if len(dropDebianTargets) == 0 {
		return
	}
	d.mu.Lock()
	entered, release := d.entered, d.release
	d.entered, d.release = nil, nil
	d.mu.Unlock()
	if entered == nil {
		return
	}
	d.wg.Add(1)
	go func() {
		defer d.wg.Done()
		close(entered)
		<-release
	}()
}

func (d *asyncRetainDevices) WaitCleanup() { d.wg.Wait() }
func (d *asyncRetainDevices) Close()       { d.wg.Wait() }

func TestRemoveConnectAndSetViaDoNotBlockCoreLoop(t *testing.T) {
	s, err := settings.Load(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	base := hubtest.NewDevices()
	bd := &asyncRetainDevices{Devices: base}
	c := New(s, hub.Ports{Conn: bd, Files: base, Local: base}, nil)
	t.Cleanup(c.Close)
	c.Do(c.hub.Start)

	addDebian := func(target string) string {
		t.Helper()
		added := call[AddReply](t, c, "device.add", map[string]any{
			"target": target,
			"via":    sshlink.ViaDebian,
			"home":   "/home/zeta",
		})
		return added.ID
	}

	assertNonBlocking := func(name, method string, params any) {
		t.Helper()
		entered, release := bd.arm()
		defer func() {
			select {
			case <-release:
			default:
				close(release)
			}
			bd.WaitCleanup()
		}()
		call[OKReply](t, c, method, params)
		select {
		case <-entered:
		case <-time.After(5 * time.Second):
			t.Fatalf("%s did not schedule background CloseMasters", name)
		}
		// 后台回收阻塞期间，依赖核心主循环的 state.snapshot 必须立即返回
		snapDone := make(chan State, 1)
		go func() {
			snapDone <- call[State](t, c, "state.snapshot", nil)
		}()
		select {
		case <-snapDone:
		case <-time.After(2 * time.Second):
			t.Fatalf("%s blocked mobile.Core loop while CloseMasters was running", name)
		}
		close(release)
		bd.WaitCleanup()
	}

	id1 := addDebian("box-connect")
	assertNonBlocking("connect(off)", "connect", map[string]any{"id": id1, "on": false})

	id2 := addDebian("box-setvia")
	assertNonBlocking("device.setvia", "device.setvia", map[string]any{
		"id":     id2,
		"via":    sshlink.ViaDebian,
		"target": "box-setvia-new",
	})

	assertNonBlocking("remove", "remove", map[string]any{"id": id2})
}
