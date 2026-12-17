package mobile

import (
	"encoding/json"
	"errors"
	"slices"
	"sync"
	"testing"

	"github.com/dzshzx/Zeta/client/hostlink"
	"github.com/dzshzx/Zeta/client/sshlink"
	"github.com/dzshzx/Zeta/client/sshtest"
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

func addBareDevice(t *testing.T, c *Core) string {
	t.Helper()
	p := call[Probed](t, c, "probe.via", map[string]string{"target": "me@box"})
	added := call[AddReply](t, c, "add", map[string]string{"token": p.Token})
	return added.ID
}

func device(t *testing.T, c *Core, id string) Device {
	t.Helper()
	for _, d := range fullState(t, c).Devices {
		if d.ID == id {
			return d
		}
	}
	t.Fatalf("没有设备 %s", id)
	return Device{}
}

func failed(t *testing.T, c *Core, method string, params any) string {
	t.Helper()
	raw, _ := json.Marshal(params)
	var v struct{ Error string }
	if err := json.Unmarshal(c.Call(method, raw), &v); err != nil || v.Error == "" {
		t.Fatalf("%s 没出错", method)
	}
	return v.Error
}

func TestDeviceRename(t *testing.T) {
	c, _ := newCore(t)
	id := addBareDevice(t, c)
	call[map[string]bool](t, c, "device.rename", map[string]string{"id": id, "name": " 工作站 "})
	if d := device(t, c, id); d.Name != "工作站" || d.CustomName != "工作站" {
		t.Fatalf("改名后 %+v", d)
	}
	call[map[string]bool](t, c, "device.rename", map[string]string{"id": id, "name": ""})
	if d := device(t, c, id); d.Name != "me@box" || d.CustomName != "" {
		t.Fatalf("清空名字后 %+v", d)
	}
	failed(t, c, "device.rename", map[string]string{"id": "gone", "name": "x"})
}

func TestDeviceCwd(t *testing.T) {
	c, _ := newCore(t)
	id := addBareDevice(t, c)
	home := device(t, c, id).Home

	call[OKReply](t, c, "device.setcwd", map[string]string{"id": id, "path": "~/work/"})
	if cwd := device(t, c, id).DefaultCwd; cwd != home+"/work" {
		t.Fatalf("没存上：%q", cwd)
	}
	failed(t, c, "device.setcwd", map[string]string{"id": id, "path": "rel"})
	failed(t, c, "device.setcwd", map[string]string{"id": "gone", "path": "/opt"})

	call[map[string]bool](t, c, "connect", map[string]any{"id": id, "on": false})
	failed(t, c, "device.setcwd", map[string]string{"id": id, "path": "/opt"})
	if cwd := device(t, c, id).DefaultCwd; cwd != home+"/work" {
		t.Fatalf("设备断开时不应改写核心默认目录：%q", cwd)
	}
}

func TestPrefs(t *testing.T) {
	c, _ := newCore(t)
	init := call[Prefs](t, c, "prefs", nil)
	if init.Dark != nil || init.AutoLoadRemoteImages || !init.WrapLines {
		t.Fatalf("默认 prefs 异常：%+v", init)
	}

	call[OKReply](t, c, "prefs.set", map[string]any{"auto_load_remote_images": true})
	afterImg := call[Prefs](t, c, "prefs", nil)
	if !afterImg.AutoLoadRemoteImages || afterImg.Dark != nil || !afterImg.WrapLines {
		t.Fatalf("只改图片开关后：%+v", afterImg)
	}

	call[OKReply](t, c, "prefs.set", map[string]any{"wrap_lines": false})
	afterWrap := call[Prefs](t, c, "prefs", nil)
	if afterWrap.WrapLines || !afterWrap.AutoLoadRemoteImages {
		t.Fatalf("只改自动折行后：%+v", afterWrap)
	}

	call[OKReply](t, c, "prefs.set", map[string]any{
		"dark": true,
	})
	call[OKReply](t, c, "prefs.set", map[string]any{"auto_load_remote_images": false})
	mid := call[Prefs](t, c, "prefs", nil)
	if mid.Dark == nil || !*mid.Dark || mid.AutoLoadRemoteImages {
		t.Fatalf("局部更新后：%+v", mid)
	}

	call[OKReply](t, c, "prefs.set", map[string]any{"dark": nil})
	cleared := call[Prefs](t, c, "prefs", nil)
	if cleared.Dark != nil {
		t.Fatalf("清空 dark 后：%+v", cleared)
	}
	if _, set := c.hub.Settings().Dark(); set {
		t.Fatal("dark 清除后不应仍为已设置")
	}
}

func TestBusySendModePrefsAndDelta(t *testing.T) {
	c, _ := newCore(t)
	dc := newDeltaClient(t, c)
	if dc.state.BusySendMode != string(settings.BusySendAfterStep) {
		t.Fatalf("initial BusySendMode = %q, want %q", dc.state.BusySendMode, settings.BusySendAfterStep)
	}
	if got := call[Prefs](t, c, "prefs", nil).BusySendMode; got != string(settings.BusySendAfterStep) {
		t.Fatalf("prefs BusySendMode = %q, want %q", got, settings.BusySendAfterStep)
	}

	for _, tc := range []struct {
		in   string
		want string
	}{
		{"steer", string(settings.BusySendInterrupt)},
		{"after_turn", string(settings.BusySendAfterTurn)},
		{"queue", string(settings.BusySendAfterStep)},
		{"interrupt", string(settings.BusySendInterrupt)},
		{"unknown", string(settings.BusySendAfterStep)},
	} {
		prev := dc.state.BusySendMode
		call[OKReply](t, c, "prefs.set", map[string]any{"busy_send_mode": tc.in})
		if got := call[Prefs](t, c, "prefs", nil).BusySendMode; got != tc.want {
			t.Fatalf("prefs.set(%q) -> prefs %q, want %q", tc.in, got, tc.want)
		}
		d := dc.pull(t, c)
		if d.Full {
			t.Fatalf("prefs.set(%q) should not require full delta", tc.in)
		}
		if tc.want != prev {
			if d.BusySendMode == nil || *d.BusySendMode != tc.want {
				t.Fatalf("prefs.set(%q) delta BusySendMode = %v, want %q", tc.in, d.BusySendMode, tc.want)
			}
		} else if d.BusySendMode != nil {
			t.Fatalf("unchanged prefs.set(%q) should not emit BusySendMode delta: %v", tc.in, *d.BusySendMode)
		}
		if dc.state.BusySendMode != tc.want {
			t.Fatalf("applied BusySendMode = %q, want %q", dc.state.BusySendMode, tc.want)
		}
	}
}

func quotaAnswer(relay string) json.RawMessage {
	if relay != "" {
		return json.RawMessage(`{"snapshot":null,"relay":"` + relay + `"}`)
	}
	return json.RawMessage(`{"snapshot":{"windows":[{"kind":"five_hour","group":"session","used":0.42,"severity":"warning",` +
		`"label":"5 小时"}],"updatedAt":"2099-01-01T00:00:00Z"},"relay":""}`)
}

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
	if first.ID == "" || first.Device.ID != first.ID || first.Device.HostKey != hostKey || first.Device.Key != "k-1" {
		t.Fatalf("first device.add = %+v", first)
	}
	call[OKReply](t, c, "device.rename", map[string]string{"id": first.ID, "name": "工作站"})
	second := call[AddReply](t, c, "device.add", map[string]any{
		"target":   "me@10.0.0.2:2222",
		"via":      sshlink.ViaDirect,
		"home":     "/home/zeta",
		"host_key": hostKey,
		"agy":      "1.2.3",
	})
	call[OKReply](t, c, "connect", map[string]any{"id": second.ID, "on": false})

	list := fullState(t, c).Devices
	if len(list) != 2 || list[0].ID != first.ID || list[0].CustomName != "工作站" || list[0].HostKey != hostKey || !list[1].Off {
		t.Fatalf("devices = %+v", list)
	}

	call[OKReply](t, c, "list", map[string]string{"id": ""})
	call[OKReply](t, c, "backend", map[string]string{"id": second.ID})
	st := fullState(t, c)
	if st.Backend != second.ID || st.Listed != "" {
		t.Fatalf("list all + backend 后 state = backend:%q listed:%q", st.Backend, st.Listed)
	}

	call[OKReply](t, c, "device.setharness", map[string]any{"id": first.ID, "harness": "agy", "if_unset": true})
	if got := device(t, c, first.ID).DefaultHarness; got != "agy" {
		t.Fatalf("if_unset 首次设置后 = %q, want agy", got)
	}
	call[OKReply](t, c, "device.setharness", map[string]any{"id": first.ID, "harness": "claude", "if_unset": true})
	if got := device(t, c, first.ID).DefaultHarness; got != "agy" {
		t.Fatalf("if_unset 二次不应覆盖 = %q, want agy", got)
	}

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

	if got := failed(t, c, "device.trust_hostkey", map[string]string{"id": id, "host_key": "not-a-key"}); got != locales.SshInvalidAcceptHostKey() {
		t.Fatalf("bad host key err = %q", got)
	}
	openedBefore := d.Opened(id)
	call[OKReply](t, c, "device.trust_hostkey", map[string]string{"id": id, "host_key": key2})
	if dev := device(t, c, id); dev.HostKey != key2 || d.Opened(id) != openedBefore+1 {
		t.Fatalf("after trust_hostkey: dev=%+v opened=%d (before=%d)", dev, d.Opened(id), openedBefore)
	}

	call[OKReply](t, c, "device.clear_key", map[string]string{"key": "k-1"})
	if len(ks.dropped) != 1 || ks.dropped[0] != "k-1" {
		t.Fatalf("dropped = %v", ks.dropped)
	}
	if dev := device(t, c, id); dev.Key != "" {
		t.Fatalf("key not cleared: %+v", dev)
	}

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

	key3 := sshlink.EncodeHostKey(sshtest.NewKey(t).PublicKey())
	d.Probes["me@box"] = hubtest.Probe{Err: &sshlink.HostKeyChangedError{Seen: key3}}
	chkChanged := call[Probed](t, c, "device.check", map[string]string{"id": id})
	if !chkChanged.HostKeyChanged || chkChanged.HostKey != key3 || chkChanged.Fingerprint != sshlink.Fingerprint(key3) {
		t.Fatalf("device.check changed = %+v", chkChanged)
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

	p1 := call[Probed](t, c, "probe.via", map[string]string{"target": "auto@box"})
	if p1.MatchedKey != "k-matched" {
		t.Fatalf("p1.MatchedKey = %q, want k-matched", p1.MatchedKey)
	}
	call[AddReply](t, c, "add", map[string]string{"token": p1.Token})

	p2 := call[Probed](t, c, "probe.via", map[string]string{"target": "explicit@box", "key": sshlink.KeyZeta})
	if p2.MatchedKey != sshlink.KeyZeta {
		t.Fatalf("p2.MatchedKey = %q, want %q", p2.MatchedKey, sshlink.KeyZeta)
	}
	call[AddReply](t, c, "add", map[string]string{"token": p2.Token})

	if got := d.ProbedKeys(); len(got) != 2 || got[0] != "" || got[1] != sshlink.KeyZeta {
		t.Fatalf("ProbedKeys = %v", got)
	}

	devs := fullState(t, c).Devices
	if len(devs) != 2 || devs[0].Key != "k-matched" || devs[1].Key != sshlink.KeyZeta {
		t.Fatalf("devices keys = %+v", devs)
	}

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

	sc, _ := newCore(t)
	sc.keys = importedKeys{"imp-1"}
	var hostID string
	var addErr error
	sc.Do(func() {
		h, err := sc.hub.AddHost("me@box", "", host.Found{
			Home: "/home/me", System: "Linux x86_64", HostKey: sshlink.EncodeHostKey(sshtest.NewKey(t).PublicKey()),
		})
		if err != nil {
			addErr = err
			return
		}
		hostID = h.ID
	})
	if addErr != nil {
		t.Fatal(addErr)
	}
	call[OKReply](t, sc, "device.setkey", map[string]string{"id": hostID, "key": "imp-1"})
	if got := device(t, sc, hostID); got.Key != "imp-1" {
		t.Fatalf("device key = %q, want imp-1", got.Key)
	}
}

type importedKeys []string

func (importedKeys) OwnSigner() (ssh.Signer, error)            { return nil, errors.New("no own key") }
func (importedKeys) ImportedSigner(string) (ssh.Signer, error) { return nil, errors.New("no signer") }
func (k importedKeys) ImportedIDs() ([]string, error)          { return k, nil }
func (importedKeys) DropKey(string)                            {}
