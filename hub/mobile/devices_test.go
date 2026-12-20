package mobile

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"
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

func addBareDevice(t *testing.T, c *Core) string {
	t.Helper()
	p := probeDevice(t, c, "me@box", "")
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

func addProbed(t *testing.T, c *Core, d *hubtest.Devices, target, key string, f host.Found) AddReply {
	t.Helper()
	d.Probes[target] = hubtest.Probe{Found: f}
	p := probeDevice(t, c, target, key)
	return call[AddReply](t, c, "add", map[string]string{"token": p.Token})
}

func TestDeviceAddBackendHarnessAndPins(t *testing.T) {
	c, d := newCore(t)
	c.keys = &stubMobileKeyStore{ids: []string{"k-1"}}
	hostKey := sshlink.EncodeHostKey(sshtest.NewKey(t).PublicKey())
	first := addProbed(t, c, d, "me@10.0.0.1:2222", "k-1", host.Found{Home: "/home/me", Hostname: "ws", HostKey: hostKey})
	if first.ID == "" || first.Device.ID != first.ID || first.Device.HostKey != hostKey || first.Device.Key != "k-1" {
		t.Fatalf("first add = %+v", first)
	}
	call[OKReply](t, c, "device.rename", map[string]string{"id": first.ID, "name": "工作站"})
	second := addProbed(t, c, d, "me@10.0.0.2:2222", "", host.Found{Home: "/home/zeta", HostKey: hostKey, Agy: "1.2.3"})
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

	call[OKReply](t, c, "device.setharness", map[string]any{"id": first.ID, "harness": "agy"})
	if got := device(t, c, first.ID).DefaultHarness; got != "agy" {
		t.Fatalf("改默认工具后 = %q, want agy", got)
	}

	call[OKReply](t, c, "pins.import", map[string]any{
		"pins": []string{first.ID + "/s1", "local-1", first.ID + "/s1"},
	})
	gotPins := call[PinsReply](t, c, "pins.list", nil).Pins
	if !slices.Equal(gotPins, []string{first.ID + "/s1"}) {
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

func TestDeviceTrustHostKeyClearKeyAndCheck(t *testing.T) {
	c, d := newCore(t)
	ks := &stubMobileKeyStore{ids: []string{"k-1"}}
	c.keys = ks

	key1 := sshlink.EncodeHostKey(sshtest.NewKey(t).PublicKey())
	key2 := sshlink.EncodeHostKey(sshtest.NewKey(t).PublicKey())
	id := addProbed(t, c, d, "me@box", "k-1", host.Found{Home: "/home/me", Hostname: "old-host", HostKey: key1}).ID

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
			Agy:        "0.24.0",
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
}

func TestProbeAndDeviceSetKey(t *testing.T) {
	c, d := newCore(t)
	foundAuto := d.Found("auto-box")
	foundAuto.MatchedKey = "k-matched"
	d.Probes["auto@box"] = hubtest.Probe{Found: foundAuto}

	p1 := probeDevice(t, c, "auto@box", "")
	if p1.MatchedKey != "k-matched" {
		t.Fatalf("p1.MatchedKey = %q, want k-matched", p1.MatchedKey)
	}
	call[AddReply](t, c, "add", map[string]string{"token": p1.Token})

	p2 := probeDevice(t, c, "explicit@box", sshlink.KeyZeta)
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

type tofuSpyConnector struct {
	*hubtest.Devices

	mu                sync.Mutex
	fetchCalls        int
	fetchTargets      []string
	fetchHasDeadline  bool
	fetchRaw          bool
	fetchInfo         sshlink.HostKeyInfo
	fetchErr          error
	probeCalls        int
	verifiedCalls     int
	verifiedExpecteds []string
	verifiedDeadline  bool
	verifiedFound     host.Found
	verifiedErr       error
}

func (s *tofuSpyConnector) FetchHostKey(ctx context.Context, target string) (sshlink.HostKeyInfo, error) {
	_, hasDeadline := ctx.Deadline()
	s.mu.Lock()
	s.fetchCalls++
	s.fetchTargets = append(s.fetchTargets, target)
	s.fetchHasDeadline = hasDeadline
	raw, info, err := s.fetchRaw, s.fetchInfo, s.fetchErr
	s.mu.Unlock()
	if err != nil {
		return sshlink.HostKeyInfo{}, err
	}
	if raw || info.HostKey != "" {
		return info, nil
	}
	return s.Devices.FetchHostKey(ctx, target)
}

func (s *tofuSpyConnector) Probe(target, expected, key string) (host.Found, error) {
	s.mu.Lock()
	s.probeCalls++
	s.mu.Unlock()
	return s.Devices.Probe(target, expected, key)
}

func (s *tofuSpyConnector) ProbeVerified(ctx context.Context, target, expected, key string) (host.Found, error) {
	_, hasDeadline := ctx.Deadline()
	s.mu.Lock()
	s.verifiedCalls++
	s.verifiedExpecteds = append(s.verifiedExpecteds, expected)
	s.verifiedDeadline = hasDeadline
	found, err := s.verifiedFound, s.verifiedErr
	s.mu.Unlock()
	if err != nil {
		return host.Found{}, err
	}
	if found.HostKey != "" {
		return found, nil
	}
	return s.Devices.ProbeVerified(ctx, target, expected, key)
}

func newSpyCore(t *testing.T, spy *tofuSpyConnector) *Core {
	t.Helper()
	s, err := settings.Load(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	c := New(s, hub.Ports{Conn: spy, Files: spy.Devices, SSHConfig: spy.Devices}, nil)
	c.Do(c.hub.Start)
	t.Cleanup(c.Close)
	return c
}

func TestTwoStepTOFUHostKeyFetchProbeAndCheck(t *testing.T) {
	base := hubtest.NewDevices()
	key1Pub := sshtest.NewKey(t).PublicKey()
	key1 := sshlink.EncodeHostKey(key1Pub)
	key2 := sshlink.EncodeHostKey(sshtest.NewKey(t).PublicKey())
	fp1 := sshlink.Fingerprint(key1)
	alg1 := key1Pub.Type()

	spy := &tofuSpyConnector{
		Devices: base,
		fetchInfo: sshlink.HostKeyInfo{
			HostKey:     key1,
			Fingerprint: fp1,
			Algorithm:   alg1,
		},
		verifiedFound: host.Found{
			Home:     "/home/me",
			Hostname: "box",
			Agy:      "0.24.0",
			System:   "Linux x86_64",
			HostKey:  key1,
		},
	}
	c := newSpyCore(t, spy)

	// 空 target 在发请求前被拦截
	if got := failed(t, c, "hostkey.fetch", map[string]string{"target": "   "}); got != locales.SshDirectHint() {
		t.Fatalf("empty target hostkey.fetch err = %q, want %q", got, locales.SshDirectHint())
	}
	if got := failed(t, c, "probe", map[string]string{"target": "   ", "expected": key1}); got != locales.SshDirectHint() {
		t.Fatalf("empty target probe err = %q, want %q", got, locales.SshDirectHint())
	}
	if spy.fetchCalls != 0 || spy.probeCalls != 0 || spy.verifiedCalls != 0 {
		t.Fatalf("empty target should not touch connector: fetch=%d probe=%d verified=%d", spy.fetchCalls, spy.probeCalls, spy.verifiedCalls)
	}

	// 第 1 步：hostkey.fetch 仅取公钥与指纹，不触发 Probe/ProbeVerified
	hk := call[HostKeyReply](t, c, "hostkey.fetch", map[string]string{"target": " me@box "})
	if hk.Target != "me@box" || hk.HostKey != key1 || hk.Fingerprint != fp1 || hk.Algorithm != alg1 {
		t.Fatalf("hostkey.fetch = %+v", hk)
	}
	if spy.fetchCalls != 1 || !spy.fetchHasDeadline || spy.probeCalls != 0 || spy.verifiedCalls != 0 {
		t.Fatalf("after hostkey.fetch: fetch=%d deadline=%v probe=%d verified=%d",
			spy.fetchCalls, spy.fetchHasDeadline, spy.probeCalls, spy.verifiedCalls)
	}

	// hostkey.fetch 错误透传与超时本地化映射
	spy.fetchErr = &sshlink.Error{Code: sshlink.CodeRefused}
	if got := failed(t, c, "hostkey.fetch", map[string]string{"target": "me@box"}); got != locales.SshRefused() {
		t.Fatalf("hostkey.fetch refused err = %q, want %q", got, locales.SshRefused())
	}
	spy.fetchErr = context.DeadlineExceeded
	if got := failed(t, c, "hostkey.fetch", map[string]string{"target": "me@box"}); got != locales.SshTimeout() || strings.Contains(strings.ToLower(got), "context deadline exceeded") {
		t.Fatalf("hostkey.fetch deadline err = %q, want %q", got, locales.SshTimeout())
	}
	spy.fetchErr = nil

	// hostkey.fetch 缺少主机公钥或指纹时必须 fail-closed
	wantMissing := locales.SshMissingHostKey("me@box")
	savedFetchInfo := spy.fetchInfo
	spy.fetchRaw = true
	for _, incomplete := range []sshlink.HostKeyInfo{
		{HostKey: "", Fingerprint: fp1, Algorithm: alg1},
		{HostKey: "   ", Fingerprint: fp1, Algorithm: alg1},
		{HostKey: key1, Fingerprint: "", Algorithm: alg1},
		{HostKey: key1, Fingerprint: "   ", Algorithm: alg1},
	} {
		spy.fetchInfo = incomplete
		if got := failed(t, c, "hostkey.fetch", map[string]string{"target": "me@box"}); got != wantMissing {
			t.Fatalf("hostkey.fetch incomplete %+v err = %q, want %q", incomplete, got, wantMissing)
		}
	}
	spy.fetchRaw = false
	spy.fetchInfo = savedFetchInfo

	// 第 2 步缺少 expected 或损坏 expected：立即 fail-closed，不调用 Probe/ProbeVerified，不签发 token
	if got := failed(t, c, "probe", map[string]string{"target": "me@box"}); got != wantMissing {
		t.Fatalf("missing expected err = %q, want %q", got, wantMissing)
	}
	if got := failed(t, c, "probe", map[string]string{"target": "me@box", "expected": "not-a-valid-key"}); got != locales.SshCorruptHostKey() {
		t.Fatalf("corrupt expected err = %q, want %q", got, locales.SshCorruptHostKey())
	}
	if spy.probeCalls != 0 || spy.verifiedCalls != 0 || len(c.probes) != 0 {
		t.Fatalf("invalid expected must fail closed: probe=%d verified=%d tokens=%d",
			spy.probeCalls, spy.verifiedCalls, len(c.probes))
	}

	// 第 2 步携带第 1 步返回的 host_key：仅走 ProbeVerified 并签发 token，add 后落盘
	// probeVerified 不得叠加提前截断拨号/认证/探测命令的总 deadline。
	p := call[Probed](t, c, "probe", map[string]string{"target": "me@box", "expected": " " + hk.HostKey + " "})
	if p.Token == "" || p.HostKey != key1 || p.HostKeyChanged {
		t.Fatalf("probe ok = %+v", p)
	}
	if spy.probeCalls != 0 || spy.verifiedCalls != 1 || spy.verifiedDeadline || spy.verifiedExpecteds[0] != key1 {
		t.Fatalf("after probe: probe=%d verified=%d deadline=%v expecteds=%v",
			spy.probeCalls, spy.verifiedCalls, spy.verifiedDeadline, spy.verifiedExpecteds)
	}
	added := call[AddReply](t, c, "add", map[string]string{"token": p.Token})
	if added.Device.HostKey != key1 {
		t.Fatalf("added host_key = %q, want %q", added.Device.HostKey, key1)
	}

	// probeVerified 底层返回 context.DeadlineExceeded 时映射为本地化超时文案
	spy.verifiedErr = context.DeadlineExceeded
	if got := failed(t, c, "probe", map[string]string{"target": "me@box", "expected": hk.HostKey}); got != locales.SshTimeout() || strings.Contains(strings.ToLower(got), "context deadline exceeded") {
		t.Fatalf("probe deadline err = %q, want %q", got, locales.SshTimeout())
	}
	if got := failed(t, c, "device.check", map[string]string{"id": added.ID}); got != locales.SshTimeout() || strings.Contains(strings.ToLower(got), "context deadline exceeded") {
		t.Fatalf("device.check deadline err = %q, want %q", got, locales.SshTimeout())
	}
	spy.verifiedErr = nil

	// 第 1 步与第 2 步之间主机密钥变更：返回 host_key_changed 且不签发 token
	spy.verifiedErr = &sshlink.HostKeyChangedError{Seen: key2}
	changed := call[Probed](t, c, "probe", map[string]string{"target": "me@box", "expected": hk.HostKey})
	if !changed.HostKeyChanged || changed.Token != "" || changed.HostKey != key2 || changed.Fingerprint != sshlink.Fingerprint(key2) {
		t.Fatalf("probe host key changed = %+v", changed)
	}
	c.mu.Lock()
	tokenCount := len(c.probes)
	c.mu.Unlock()
	if tokenCount != 0 {
		t.Fatalf("host key changed must not store token, got %d", tokenCount)
	}
	spy.verifiedErr = nil

	// device.check 走 ProbeVerified（不调用旧 Probe）
	verifiedBefore := spy.verifiedCalls
	chk := call[Probed](t, c, "device.check", map[string]string{"id": added.ID})
	if chk.HostKeyChanged || chk.HostKey != key1 || chk.Device == nil {
		t.Fatalf("device.check = %+v", chk)
	}
	if spy.probeCalls != 0 || spy.verifiedCalls != verifiedBefore+1 {
		t.Fatalf("device.check must use ProbeVerified: probe=%d verified=%d (before=%d)",
			spy.probeCalls, spy.verifiedCalls, verifiedBefore)
	}

	// 存量设备缺失或损坏 HostKey 时，device.check 也 fail-closed
	c.Do(func() {
		x, _ := c.hub.Host(added.ID)
		x.HostKey = ""
		if err := c.hub.UpdateHost(x); err != nil {
			t.Fatal(err)
		}
	})
	verifiedBefore = spy.verifiedCalls
	if got := failed(t, c, "device.check", map[string]string{"id": added.ID}); got != wantMissing {
		t.Fatalf("device.check empty hostkey err = %q, want %q", got, wantMissing)
	}
	c.Do(func() {
		x, _ := c.hub.Host(added.ID)
		x.HostKey = "corrupt!!!"
		if err := c.hub.UpdateHost(x); err != nil {
			t.Fatal(err)
		}
	})
	if got := failed(t, c, "device.check", map[string]string{"id": added.ID}); got != locales.SshCorruptHostKey() {
		t.Fatalf("device.check corrupt hostkey err = %q, want %q", got, locales.SshCorruptHostKey())
	}
	if spy.probeCalls != 0 || spy.verifiedCalls != verifiedBefore {
		t.Fatalf("invalid stored hostkey must fail closed: probe=%d verified=%d (before=%d)",
			spy.probeCalls, spy.verifiedCalls, verifiedBefore)
	}

	// device.setkey 不触发 Probe 或 ProbeVerified，直接更新密钥
	c.keys = &stubMobileKeyStore{ids: []string{"k-1"}}
	call[OKReply](t, c, "device.setkey", map[string]string{"id": added.ID, "key": "k-1"})
	if spy.probeCalls != 0 || spy.verifiedCalls != verifiedBefore {
		t.Fatalf("device.setkey must not probe: probe=%d verified=%d (before=%d)",
			spy.probeCalls, spy.verifiedCalls, verifiedBefore)
	}
	if got := device(t, c, added.ID).Key; got != "k-1" {
		t.Fatalf("device key after setkey = %q, want k-1", got)
	}
}

func TestProbeTokenBoundsAndExpiry(t *testing.T) {
	c, d := newCore(t)
	hk := d.HostKey()

	baseAt := time.Now().Add(-time.Minute)
	tokens := make([]string, maxProbeTokens+1)
	for i := range tokens {
		p := call[Probed](t, c, "probe", map[string]string{"target": "me@box", "expected": hk})
		tokens[i] = p.Token
		// 确保每条记录时间戳严格递增且均早于当前时刻，避免极快机器上出现同刻竞争
		c.mu.Lock()
		entry := c.probes[p.Token]
		entry.at = baseAt.Add(time.Duration(i) * time.Millisecond)
		c.probes[p.Token] = entry
		c.mu.Unlock()
	}

	c.mu.Lock()
	gotLen := len(c.probes)
	c.mu.Unlock()
	if gotLen != maxProbeTokens {
		t.Fatalf("len(c.probes) = %d, want %d", gotLen, maxProbeTokens)
	}
	if got := failed(t, c, "add", map[string]string{"token": tokens[0]}); got != locales.MobileProbeFirst() {
		t.Fatalf("oldest evicted token should fail, got %q", got)
	}
	call[AddReply](t, c, "add", map[string]string{"token": tokens[len(tokens)-1]})

	// 验证 add 时清理已过期的 token
	expAdd := call[Probed](t, c, "probe", map[string]string{"target": "me@box", "expected": hk})
	c.mu.Lock()
	entry := c.probes[expAdd.Token]
	entry.at = time.Now().Add(-probeTokenTTL - time.Second)
	c.probes[expAdd.Token] = entry
	c.mu.Unlock()
	if got := failed(t, c, "add", map[string]string{"token": expAdd.Token}); got != locales.MobileProbeFirst() {
		t.Fatalf("expired token should fail on add, got %q", got)
	}

	// 验证新 probe 时顺带清理已过期的 token
	expProbe := call[Probed](t, c, "probe", map[string]string{"target": "me@box", "expected": hk})
	c.mu.Lock()
	entry = c.probes[expProbe.Token]
	entry.at = time.Now().Add(-probeTokenTTL - time.Second)
	c.probes[expProbe.Token] = entry
	c.mu.Unlock()
	_ = call[Probed](t, c, "probe", map[string]string{"target": "me@box", "expected": hk})
	c.mu.Lock()
	_, stillExists := c.probes[expProbe.Token]
	c.mu.Unlock()
	if stillExists {
		t.Fatal("expired token should be pruned on subsequent probe")
	}
}
