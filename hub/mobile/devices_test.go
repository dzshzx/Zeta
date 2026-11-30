package mobile

import (
	"encoding/json"
	"strconv"
	"sync"
	"testing"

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
	call[map[string]bool](t, c, "add", map[string]string{"token": p.Token})
	return call[State](t, c, "state", nil).Devices[0].ID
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

// devices.sync 与 settings.sync 把设备清单与归属中枢的设置同步进内存并落盘。
func TestDevicesSyncAndSettingsSync(t *testing.T) {
	c, _ := newCore(t)
	hostKey := sshlink.EncodeHostKey(sshtest.NewKey(t).PublicKey())
	hosts := []sshlink.Host{
		{
			ID: "r-11111111", CustomName: "工作站", Target: "me@10.0.0.1:2222",
			Home: "/home/me", DefaultCwd: "/home/me/work", Via: sshlink.ViaDirect,
			HostKey: hostKey, Hostname: "ws", Key: "k-1",
		},
		{
			ID: "r-22222222", Target: "deb-box", Home: "/home/zeta", DefaultCwd: "/home/zeta",
			Via: sshlink.ViaDebian, Off: true,
		},
	}
	call[OKReply](t, c, "devices.sync", map[string]any{"hosts": sshlink.EncodeHosts(hosts)})
	list := call[[]DeviceInfo](t, c, "devices", nil)
	if len(list) != 2 || list[0].ID != "r-11111111" || list[0].CustomName != "工作站" || !list[1].Off {
		t.Fatalf("devices.sync 后 devices = %+v", list)
	}

	dark := true
	call[OKReply](t, c, "settings.sync", map[string]any{
		"backend":                 "r-11111111",
		"pane_all":                true,
		"session_sort":            "created",
		"dark_set":                true,
		"dark":                    &dark,
		"auto_load_remote_images": true,
		"auto_update_check":       false,
		"update_checked_at":       int64(1795000300000),
		"update_notified":         905,
		"remote_claude":           []string{"r-11111111/defaultHarness=agy", "r-11111111/autoCompact=false"},
	})
	st := call[State](t, c, "state", nil)
	if st.Backend != "r-11111111" || st.Listed != "" || st.Side.Sort != "created" {
		t.Fatalf("settings.sync 后 state = backend:%q listed:%q sort:%q", st.Backend, st.Listed, st.Side.Sort)
	}
	if !call[Prefs](t, c, "prefs", nil).AutoLoadRemoteImages {
		t.Fatal("autoLoadRemoteImages 未同步")
	}
	if d := device(t, c, "r-11111111"); d.DefaultHarness != "agy" {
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
		"pinned_sessions": []string{"r-11111111/s1", "local-1", "r-11111111/s1"},
	})
	if got := s.Pins(); len(got) != 2 || got[0] != "local-1" || got[1] != "r-11111111/s1" {
		t.Fatalf("pins after settings.sync = %v", got)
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
