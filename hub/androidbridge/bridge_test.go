package androidbridge

import (
	"bufio"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"errors"
	"io"
	"log"
	"net"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/dzshzx/Zeta/client/drafts"
	"github.com/dzshzx/Zeta/client/hostlink"
	"github.com/dzshzx/Zeta/client/sshlink"
	"github.com/dzshzx/Zeta/hub"
	"github.com/dzshzx/Zeta/hub/assets"
	"github.com/dzshzx/Zeta/hub/assets/helperbin"
	"github.com/dzshzx/Zeta/hub/hubtest"
	"github.com/dzshzx/Zeta/hub/mobile"
	"github.com/dzshzx/Zeta/hub/settings"
	"golang.org/x/crypto/ssh"
)

// harness 封装一条端到端 stdio 管道，把来自 zeta-hub 的应答、changed、event 和反向回调分流到各自通道。
type harness struct {
	t   *testing.T
	dev *hubtest.Devices

	inW  *io.PipeWriter
	done chan error

	writeMu sync.Mutex
	nextID  int64

	mu      sync.Mutex
	pending map[int64]chan json.RawMessage

	hello      helloMsg
	changedCh  chan uint64
	eventCh    chan mobile.Event
	callbackCh chan callMsg
	wireMu     sync.Mutex
	wireLog    []json.RawMessage

	auth         sshlink.Resolver
	dial         func(context.Context, string) (net.Conn, error)
	onKeyMatched func(hostID, keyID string)
}

func startHarness(t *testing.T) *harness {
	t.Helper()
	return startHarnessWithDevices(t, hubtest.NewDevices(), nil)
}

func startHarnessWithDevices(t *testing.T, dev *hubtest.Devices, wrap func(*hubtest.Devices) hub.Ports) *harness {
	t.Helper()
	// 先要一次临时目录：删它的收尾登记在最前、最后才跑，那时中枢桥已经退出，不会再往设置目录里写日志
	t.TempDir()
	t.Cleanup(assets.ResetExternal)
	origLogOut, origLogFlags := log.Writer(), log.Flags()
	t.Cleanup(func() {
		log.SetOutput(origLogOut)
		log.SetFlags(origLogFlags)
	})

	injected := hub.Ports{Conn: dev, Files: dev, Local: dev}
	if wrap != nil {
		injected = wrap(dev)
	}
	inR, inW := io.Pipe()
	outR, outW := io.Pipe()

	h := &harness{
		t:          t,
		dev:        dev,
		inW:        inW,
		done:       make(chan error, 1),
		pending:    map[int64]chan json.RawMessage{},
		changedCh:  make(chan uint64, 64),
		eventCh:    make(chan mobile.Event, 64),
		callbackCh: make(chan callMsg, 16),
	}

	opts := Options{
		Idle: time.Minute,
		NewPorts: func(
			auth sshlink.Resolver,
			dial func(context.Context, string) (net.Conn, error),
			onKeyMatched func(hostID, keyID string),
		) (hub.Ports, *sshlink.Links, error) {
			h.mu.Lock()
			h.auth = auth
			h.dial = dial
			h.onKeyMatched = onKeyMatched
			h.mu.Unlock()
			return injected, nil, nil
		},
	}

	go func() {
		err := Run(inR, outW, opts)
		_ = outW.Close()
		h.done <- err
	}()

	readerDone := make(chan struct{})
	helloReady := make(chan helloMsg, 1)
	go h.readLoop(outR, helloReady, readerDone)

	select {
	case hm := <-helloReady:
		h.hello = hm
	case <-time.After(5 * time.Second):
		t.Fatal("timed out waiting for hello")
	}

	t.Cleanup(func() {
		_ = h.sendRaw(map[string]any{"method": "shutdown", "id": h.allocID()})
		_ = inW.Close()
		select {
		case <-h.done:
		case <-time.After(5 * time.Second):
			t.Errorf("bridge did not exit on cleanup")
		}
		<-readerDone
	})
	return h
}

func (h *harness) readLoop(outR io.Reader, helloReady chan<- helloMsg, readerDone chan<- struct{}) {
	defer close(readerDone)
	sc := bufio.NewScanner(outR)
	sc.Buffer(make([]byte, 64*1024), 16*1024*1024)
	first := true
	for sc.Scan() {
		raw := slices.Clone(sc.Bytes())
		if first && h.tryReadHello(raw, helloReady) {
			first = false
			continue
		}
		h.dispatchIncoming(raw)
	}
}

func (h *harness) tryReadHello(raw []byte, helloReady chan<- helloMsg) bool {
	var hm helloMsg
	if json.Unmarshal(raw, &hm) != nil || hm.Type != "hello" {
		return false
	}
	helloReady <- hm
	return true
}

func (h *harness) dispatchIncoming(raw []byte) {
	h.wireMu.Lock()
	h.wireLog = append(h.wireLog, slices.Clone(raw))
	h.wireMu.Unlock()

	var header struct {
		Type string `json:"type"`
		ID   int64  `json:"id"`
	}
	if json.Unmarshal(raw, &header) != nil {
		return
	}
	switch header.Type {
	case "reply":
		h.mu.Lock()
		ch := h.pending[header.ID]
		delete(h.pending, header.ID)
		h.mu.Unlock()
		if ch != nil {
			ch <- raw
		}
	case "changed":
		var m changedMsg
		if json.Unmarshal(raw, &m) == nil {
			select {
			case h.changedCh <- m.Seq:
			default:
			}
		}
	case "event":
		var m eventMsg
		if json.Unmarshal(raw, &m) == nil {
			m.Event.Seq = m.Seq
			h.eventCh <- m.Event
		}
	case "call":
		var m callMsg
		if json.Unmarshal(raw, &m) == nil {
			h.callbackCh <- m
		}
	}
}

func (h *harness) allocID() int64 {
	h.mu.Lock()
	h.nextID++
	id := h.nextID
	h.mu.Unlock()
	return id
}

func (h *harness) sendRaw(v any) error {
	b, err := json.Marshal(v)
	if err != nil {
		return err
	}
	b = append(b, '\n')
	h.writeMu.Lock()
	defer h.writeMu.Unlock()
	_, err = h.inW.Write(b)
	return err
}

func (h *harness) requestRaw(req map[string]any) json.RawMessage {
	h.t.Helper()
	id := h.allocID()
	req["id"] = id
	ch := make(chan json.RawMessage, 1)
	h.mu.Lock()
	h.pending[id] = ch
	h.mu.Unlock()
	if err := h.sendRaw(req); err != nil {
		h.t.Fatalf("write request: %v", err)
	}
	select {
	case raw := <-ch:
		return raw
	case <-time.After(10 * time.Second):
		h.t.Fatalf("timed out waiting for reply to %v", req["method"])
		return nil
	}
}

func (h *harness) request(req map[string]any) json.RawMessage {
	h.t.Helper()
	raw := h.requestRaw(req)
	var rep replyMsg
	if err := json.Unmarshal(raw, &rep); err != nil {
		h.t.Fatalf("decode reply %s: %v", raw, err)
	}
	if rep.Error != "" {
		h.t.Fatalf("request %v failed: %s", req["method"], rep.Error)
	}
	return rep.Result
}

func (h *harness) call(method string, params any) json.RawMessage {
	h.t.Helper()
	req := map[string]any{"method": "call", "call": method}
	if params != nil {
		req["params"] = params
	}
	return h.request(req)
}

func (h *harness) initDefault(extra map[string]any) initResult {
	h.t.Helper()
	p := map[string]any{
		"dir":    h.t.TempDir(),
		"device": "Pixel-Test",
		"lang":   "zh-Hans",
	}
	for k, v := range extra {
		p[k] = v
	}
	raw := h.request(map[string]any{"method": "init", "params": p})
	var res initResult
	if err := json.Unmarshal(raw, &res); err != nil {
		h.t.Fatalf("decode init result: %v", err)
	}
	return res
}

func decodeAs[T any](t *testing.T, raw json.RawMessage) T {
	t.Helper()
	var v T
	if err := json.Unmarshal(raw, &v); err != nil {
		t.Fatalf("decode %T from %s: %v", v, raw, err)
	}
	return v
}

func (h *harness) fullState() (mobile.State, string) {
	h.t.Helper()
	d := decodeAs[mobile.StateDelta](h.t, h.call("state.delta", map[string]any{"since": 0}))
	if !d.Full || d.State == nil {
		h.t.Fatalf("state.delta(since=0) did not return full state: %+v", d)
	}
	return *d.State, d.Cursor
}

func (h *harness) waitEvent(pred func(mobile.Event) bool) mobile.Event {
	h.t.Helper()
	deadline := time.After(5 * time.Second)
	for {
		select {
		case ev := <-h.eventCh:
			if pred(ev) {
				return ev
			}
		case <-deadline:
			h.t.Fatal("timed out waiting for matching event")
			return mobile.Event{}
		}
	}
}

func (h *harness) waitChangedAfter(minSeq uint64) uint64 {
	h.t.Helper()
	deadline := time.After(5 * time.Second)
	for {
		select {
		case seq := <-h.changedCh:
			if seq > minSeq {
				return seq
			}
		case <-deadline:
			h.t.Fatalf("timed out waiting for changed seq > %d", minSeq)
			return 0
		}
	}
}

func TestRegisteredMethodsContract(t *testing.T) {
	methods := RegisteredMethods()
	if !slices.IsSorted(methods) {
		t.Fatalf("RegisteredMethods not sorted: %v", methods)
	}
	for _, want := range []string{"answer", "call", "drop_all", "drop_key", "init", "parse_key", "parse_ssh_config", "probe_candidates", "shutdown"} {
		if !slices.Contains(methods, want) {
			t.Fatalf("missing method %q in %v", want, methods)
		}
	}
}

func TestBridgeInitCallDeltaAndSnapshot(t *testing.T) {
	h := startHarness(t)
	if h.hello.Type != "hello" || h.hello.Protocol != Protocol || h.hello.PID <= 0 {
		t.Fatalf("unexpected hello: %+v", h.hello)
	}

	assetsDir := t.TempDir()
	amd64Path := filepath.Join(assetsDir, "zeta-helper", "linux-amd64")
	if err := os.MkdirAll(filepath.Dir(amd64Path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(amd64Path, []byte("amd64-bytes"), 0o644); err != nil {
		t.Fatal(err)
	}
	overrideFile := filepath.Join(t.TempDir(), "custom-helper")
	if err := os.WriteFile(overrideFile, []byte("helper-bytes"), 0o644); err != nil {
		t.Fatal(err)
	}

	initRes := h.initDefault(map[string]any{
		"assets_dir":  assetsDir,
		"asset_files": map[string]string{"zeta-helper/linux-arm64": overrideFile},
		"timezone":    "Asia/Shanghai",
		"shared_folders": []hostlink.SharedFolder{
			{Name: "dl", Source: "/sdcard/Download"},
		},
	})
	if !initRes.OK || initRes.Seq == 0 {
		t.Fatalf("init result: %+v", initRes)
	}
	if data, err := helperbin.Read("zeta-helper/linux-amd64"); err != nil || string(data) != "amd64-bytes" {
		t.Fatalf("assets_dir read failed: data=%q err=%v", data, err)
	}
	if data, err := helperbin.Read("zeta-helper/linux-arm64"); err != nil || string(data) != "helper-bytes" {
		t.Fatalf("asset_files read failed: data=%q err=%v", data, err)
	}
	if h.dev.TimeZone() != "Asia/Shanghai" || len(h.dev.SharedFolders()) != 1 {
		t.Fatalf("tz=%q shared=%+v", h.dev.TimeZone(), h.dev.SharedFolders())
	}

	// 添加直连设备并拉取全量快照
	p := decodeAs[mobile.Probed](t, h.call("probe.via", map[string]any{"target": "me@box", "via": sshlink.ViaDirect}))
	h.call("add", map[string]any{"token": p.Token})
	snap, cursor := h.fullState()
	if len(snap.Devices) != 1 || snap.Devices[0].Target != "me@box" {
		t.Fatalf("snapshot devices: %+v", snap.Devices)
	}
	hostID := snap.Devices[0].ID

	// 推送会话列表 -> 等待 changed -> 拉 state.delta 与全量对齐
	h.dev.Push(hostID, hostlink.SessionsUpdate{
		Full:   true,
		Upsert: []hostlink.Session{{ID: "s1", Title: "首个会话", Cwd: "/home/me/app", Updated: 100}},
	})
	seq := h.waitChangedAfter(snap.Seq)
	delta := decodeAs[mobile.StateDelta](t, h.call("state.delta", map[string]any{"since": snap.Seq, "cursor": cursor}))
	if delta.Full || delta.Seq < seq || delta.Sessions == nil || len(*delta.Sessions) != 1 {
		t.Fatalf("unexpected delta: %+v", delta)
	}
	applied := mobile.ApplyDelta(snap, delta)
	if len(applied.Sessions) != 1 || applied.Sessions[0].Title != "首个会话" {
		t.Fatalf("applied state mismatch: %+v", applied.Sessions)
	}

	// drop_all 正常返回
	h.request(map[string]any{"method": "drop_all"})
	if len(h.dev.Dropped()) == 0 {
		t.Fatal("drop_all did not reach devices")
	}
}

func TestBridgePhoneEventsAndPhoneReply(t *testing.T) {
	h := startHarness(t)
	h.initDefault(map[string]any{
		"phone":              true,
		"phone_tools":        []map[string]any{{"name": "screen"}},
		"phone_instructions": "Use phone",
	})

	p := decodeAs[mobile.Probed](t, h.call("probe.via", map[string]any{"target": "me@box", "via": sshlink.ViaDirect}))
	h.call("add", map[string]any{"token": p.Token})
	st0, _ := h.fullState()
	hostID := st0.Devices[0].ID

	h.call("new", map[string]any{"backend": hostID})
	// 等对话在后台打开完成并出现在 state.delta 全量中
	var convID string
	for range 50 {
		st, _ := h.fullState()
		if fg := st.ForegroundChat(); fg != nil && !fg.Opening && fg.ConvID != "" {
			convID = fg.ConvID
			break
		}
		h.waitChangedAfter(st.Seq)
	}
	if convID == "" {
		t.Fatal("foreground chat never opened")
	}
	link := h.dev.Chat(hostID)

	// 验证连上时自动发出了 phone.register，且拿到核心侧对话名
	var openCall hubtest.Call
	var sawRegister bool
	for _, c := range link.Took() {
		switch c.Method {
		case "conv.open":
			openCall = c
		case "phone.register":
			sawRegister = true
		}
	}
	convName := openCall.Conv()
	if !sawRegister {
		t.Fatal("phone.register was not sent on connect")
	}

	// 推送主机级手机工具事件：phone.call、phone.reply_started、phone.cancel、phone.client_closed
	link.Push(`{"type":"phone.call","conv":"` + convName + `","request_id":"req-99","message":{"method":"tools/call"}}`)
	link.Push(`{"type":"phone.reply_started","conv":"` + convName + `","message_id":"msg-5"}`)
	link.Push(`{"type":"phone.cancel","conv":"` + convName + `"}`)
	link.Push(`{"type":"phone.client_closed","client_key":"ext-1"}`)

	evCall := h.waitEvent(func(e mobile.Event) bool { return e.Type == hub.EventPhoneCall })
	if evCall.ConvID != convID || evCall.Backend != hostID || !strings.Contains(string(evCall.Payload), `"req-99"`) {
		t.Fatalf("phone.call event unexpected: %+v", evCall)
	}
	evReply := h.waitEvent(func(e mobile.Event) bool { return e.Type == hub.EventPhoneReplyStarted })
	if evReply.ConvID != convID || !strings.Contains(string(evReply.Payload), `"msg-5"`) {
		t.Fatalf("phone.reply_started event unexpected: %+v", evReply)
	}
	evCancel := h.waitEvent(func(e mobile.Event) bool { return e.Type == hub.EventPhoneCancel })
	if evCancel.ConvID != convID {
		t.Fatalf("phone.cancel event unexpected: %+v", evCancel)
	}
	evClosed := h.waitEvent(func(e mobile.Event) bool { return e.Type == hub.EventPhoneClientClosed })
	if evClosed.Backend != hostID || !strings.Contains(string(evClosed.Payload), `"ext-1"`) {
		t.Fatalf("phone.client_closed event unexpected: %+v", evClosed)
	}

	// 回送 phone.reply
	h.call("phone.reply", map[string]any{
		"backend":    hostID,
		"request_id": "req-99",
		"response":   map[string]any{"ok": true},
	})
	var sawReplyRPC bool
	for _, c := range link.Took() {
		if c.Method == "phone.reply" && c.Str("request_id") == "req-99" {
			sawReplyRPC = true
		}
	}
	if !sawReplyRPC {
		t.Fatal("phone.reply did not reach core")
	}
}

func (h *harness) collectEventsUntilFinished(convID string) []mobile.Event {
	h.t.Helper()
	var out []mobile.Event
	deadline := time.After(5 * time.Second)
	for {
		select {
		case ev := <-h.eventCh:
			if ev.ConvID != convID {
				continue
			}
			out = append(out, ev)
			if ev.Type == hub.EventTurnFinished {
				return out
			}
		case <-deadline:
			h.t.Fatalf("timed out waiting for turnFinished, got %+v", out)
		}
	}
}

// 后台无人值守对话的事件经线上 JSON 交给 Android：bg.open_and_send 带的 unattended 原样进事件，turnFinished 带会话号与标题，
// 放开时 conv_closed、phone_cleanup 带会话号。事件的先后与载荷由中枢的 TestBackgroundUnattendedEventsAndOrder 测，这里只看编码。
func TestBridgeBackgroundUnattendedEventsOnTheWire(t *testing.T) {
	h := startHarness(t)
	h.initDefault(nil)

	p := decodeAs[mobile.Probed](t, h.call("probe.via", map[string]any{"target": "me@box", "via": sshlink.ViaDirect}))
	h.call("add", map[string]any{"token": p.Token})
	st0, _ := h.fullState()
	hostID := st0.Devices[0].ID

	bg := decodeAs[mobile.BackgroundInfo](t, h.call("bg.open_and_send", map[string]any{
		"backend": hostID,
		"text":    "定时巡检",
		"unattended": map[string]any{
			"run_id": "sched-7",
			"name":   "每小时检查",
			"source": "schedule",
		},
	}))
	if bg.ConvID == "" {
		t.Fatalf("unexpected bg info: %+v", bg)
	}

	link := h.dev.Chat(hostID)
	var bgName string
	for _, c := range link.Took() {
		if c.Method == "conv.open" {
			bgName = c.Conv()
		}
	}
	link.Push(`{"type":"conv.state","conv":"` + bgName + `","full":true,"key":"tmp-bg","session":"sid-bg-1","title":"巡检任务","busy":true,"prompts":[]}`)
	link.Push(`{"type":"conv.turn","conv":"` + bgName + `","phase":"started"}`)
	link.Push(`{"type":"conv.turn","conv":"` + bgName + `","phase":"finished","outcome":"done","text":"已完成"}`)

	ev := h.waitEvent(func(e mobile.Event) bool { return e.ConvID == bg.ConvID && e.Type == hub.EventTurnFinished })
	u := ev.Unattended
	if ev.SessionID != "sid-bg-1" || ev.Title != "巡检任务" || u == nil || u.RunID != "sched-7" || u.Name != "每小时检查" || u.Source != "schedule" {
		t.Fatalf("turnFinished on the wire: %+v (unattended %+v)", ev, u)
	}

	h.call("bg.leave", map[string]any{"conv_id": bg.ConvID})
	evClosed := h.waitEvent(func(e mobile.Event) bool { return e.ConvID == bg.ConvID && e.Type == hub.EventConvClosed })
	evCleanup := h.waitEvent(func(e mobile.Event) bool { return e.ConvID == bg.ConvID && e.Type == hub.EventPhoneCleanup })
	if evClosed.SessionID != "sid-bg-1" || evCleanup.SessionID != "sid-bg-1" {
		t.Fatalf("close/cleanup session mismatch: closed=%+v cleanup=%+v", evClosed, evCleanup)
	}
}

// 本机 Debian 的几个方法经桥接收发：没装好时经 Debian 的设备在状态快照里标明不可用原因、直连可用；
// local.set_env 装好后 local 与经 Debian 的设备均为可用且 ready；local.clear_env 以后恢复不可用。
func TestBridgeLocalEnvStatus(t *testing.T) {
	h := startHarness(t)
	h.initDefault(nil)

	dp := decodeAs[mobile.Probed](t, h.call("probe.via", map[string]any{"target": "me@direct", "via": sshlink.ViaDirect}))
	h.call("add", map[string]any{"token": dp.Token})
	bp := decodeAs[mobile.Probed](t, h.call("probe.via", map[string]any{"target": "deb-host", "via": sshlink.ViaDebian}))
	h.call("add", map[string]any{"token": bp.Token})

	findDevice := func(st mobile.State, id string) (mobile.Device, bool) {
		for _, d := range st.Devices {
			if d.ID == id {
				return d, true
			}
		}
		return mobile.Device{}, false
	}

	var directID, debID string
	st0, _ := h.fullState()
	for _, d := range st0.Devices {
		switch d.Target {
		case "me@direct":
			directID = d.ID
		case "deb-host":
			debID = d.ID
		}
	}

	if _, ok := findDevice(st0, settings.Local); ok {
		t.Fatalf("local should not appear before set_env: %+v", st0.Devices)
	}
	if d, ok := findDevice(st0, debID); !ok || !d.NeedsDebian || d.Unavailable == "" {
		t.Fatalf("ViaDebian device before env: ok=%v dev=%+v", ok, d)
	}
	if d, ok := findDevice(st0, directID); !ok || d.NeedsDebian || d.Unavailable != "" {
		t.Fatalf("ViaDirect device before env: ok=%v dev=%+v", ok, d)
	}

	st := decodeAs[mobile.LocalStatus](t, h.call("local.set_env", map[string]any{
		"rootfs": hostlink.DebianOwnRootfs,
		"user":   "zeta",
		"uid":    1000,
		"gid":    1000,
		"home":   "/home/zeta",
	}))
	if !st.Ready || st.Unavailable != "" {
		t.Fatalf("local not ready after set_env: %+v", st)
	}
	st1, _ := h.fullState()
	if d, ok := findDevice(st1, settings.Local); !ok || !d.NeedsDebian || d.Unavailable != "" {
		t.Fatalf("local device after set_env: ok=%v dev=%+v", ok, d)
	}
	if d, ok := findDevice(st1, debID); !ok || d.Unavailable != "" {
		t.Fatalf("ViaDebian device after set_env: ok=%v dev=%+v", ok, d)
	}

	cleared := decodeAs[mobile.LocalStatus](t, h.call("local.clear_env", nil))
	if cleared.Ready || cleared.Unavailable == "" {
		t.Fatalf("expected local unusable after clear_env: %+v", cleared)
	}
	st2, _ := h.fullState()
	if _, ok := findDevice(st2, settings.Local); ok {
		t.Fatalf("local should be removed after clear_env: %+v", st2.Devices)
	}
	if d, ok := findDevice(st2, debID); !ok || d.Unavailable == "" {
		t.Fatalf("ViaDebian device after clear_env: ok=%v dev=%+v", ok, d)
	}
	if d, ok := findDevice(st2, directID); !ok || d.Unavailable != "" {
		t.Fatalf("ViaDirect device after clear_env: ok=%v dev=%+v", ok, d)
	}
}

func (h *harness) startSSHCallbackResponder(t *testing.T, pemText string, sshPub ssh.PublicKey, privRaw ed25519.PrivateKey) *atomic.Int32 {
	t.Helper()
	var importedCalls atomic.Int32
	stopCB := make(chan struct{})
	t.Cleanup(func() { close(stopCB) })
	go func() {
		for {
			select {
			case <-stopCB:
				return
			case cb := <-h.callbackCh:
				h.answerSSHCallback(cb, &importedCalls, pemText, sshPub, privRaw)
			}
		}
	}()
	return &importedCalls
}

func (h *harness) answerSSHCallback(cb callMsg, importedCalls *atomic.Int32, pemText string, sshPub ssh.PublicKey, privRaw ed25519.PrivateKey) {
	switch cb.Method {
	case callListKeys:
		_ = h.sendRaw(map[string]any{"method": "answer", "id": cb.ID, "keys": []string{"k-imp"}})
	case callImportedKey:
		importedCalls.Add(1)
		_ = h.sendRaw(map[string]any{"method": "answer", "id": cb.ID, "data": []byte(pemText)})
	case callPublicKey:
		_ = h.sendRaw(map[string]any{"method": "answer", "id": cb.ID, "data": sshPub.Marshal()})
	case callSign:
		sig := ed25519.Sign(privRaw, cb.Data)
		_ = h.sendRaw(map[string]any{"method": "answer", "id": cb.ID, "data": sig})
	case callResolve:
		_ = h.sendRaw(map[string]any{"method": "answer", "id": cb.ID, "addrs": []string{"127.0.0.1"}})
	}
}

func TestBridgeSSHCallbacksAndHelpers(t *testing.T) {
	h := startHarness(t)
	h.initDefault(nil)

	pubRaw, privRaw, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	sshPub, err := ssh.NewPublicKey(pubRaw)
	if err != nil {
		t.Fatal(err)
	}
	encBlock, err := ssh.MarshalPrivateKeyWithPassphrase(privRaw, "", []byte("pw123"))
	if err != nil {
		t.Fatal(err)
	}
	encPEM := string(pem.EncodeToMemory(encBlock))

	repMissing := decodeAs[parseKeyReply](t, h.requestRaw(map[string]any{"method": "parse_key", "key_text": encPEM}))
	if !repMissing.NeedsPassphrase || repMissing.Problem == "" {
		t.Fatalf("expected NeedsPassphrase: %+v", repMissing)
	}
	repOK := decodeAs[parseKeyReply](t, h.requestRaw(map[string]any{"method": "parse_key", "key_text": encPEM, "passphrase": "pw123"}))
	if repOK.Problem != "" || repOK.PEM == "" || repOK.Fingerprint == "" || repOK.Algorithm != "ssh-ed25519" {
		t.Fatalf("parse_key ok failed: %+v", repOK)
	}

	repCfg := decodeAs[parseSSHConfigReply](t, h.requestRaw(map[string]any{
		"method":       "parse_ssh_config",
		"target":       "devbox",
		"ssh_g_output": "hostname 10.0.0.5\nuser alice\nport 2222\nidentityfile ~/.ssh/id_ed25519\n",
		"home":         "/home/zeta",
		"local_user":   "zeta",
	}))
	if repCfg.Problem != "" || repCfg.Target != "alice@10.0.0.5:2222" || repCfg.Port != 2222 {
		t.Fatalf("parse_ssh_config failed: %+v", repCfg)
	}

	h.mu.Lock()
	auth := h.auth
	onKeyMatched := h.onKeyMatched
	h.mu.Unlock()
	importedCalls := h.startSSHCallbackResponder(t, repOK.PEM, sshPub, privRaw)

	route, err := auth.Resolve("alice@example.com", "")
	if err != nil || len(route.Signers) != 2 || !slices.Equal(route.SignerIDs, []string{"k-imp", sshlink.KeyZeta}) {
		t.Fatalf("auth.Resolve auto: err=%v signers=%+v", err, route.SignerIDs)
	}
	sig, err := route.Signers[1].Sign(rand.Reader, []byte("hello"))
	if err != nil || !ed25519.Verify(pubRaw, []byte("hello"), sig.Blob) {
		t.Fatalf("Keystore sign callback failed: sig=%+v err=%v", sig, err)
	}
	if _, err := auth.Resolve("alice@example.com", "k-imp"); err != nil || importedCalls.Load() != 1 {
		t.Fatalf("expected cached imported key: err=%v calls=%d", err, importedCalls.Load())
	}
	h.request(map[string]any{"method": "drop_key", "key": "k-imp"})
	if _, err := auth.Resolve("alice@example.com", "k-imp"); err != nil || importedCalls.Load() != 2 {
		t.Fatalf("expected re-fetched imported key: err=%v calls=%d", err, importedCalls.Load())
	}

	// onKeyMatched 直接写进中枢 SetHostMatchedKey：保存并推 changed，不拆连接，也不再发送 key_matched 管道消息。
	added := decodeAs[mobile.AddReply](t, h.call("device.add", map[string]any{
		"target": "alice@example.com",
		"via":    sshlink.ViaDirect,
		"home":   "/home/alice",
	}))
	snapBefore, _ := h.fullState()
	openedBefore := h.dev.Opened(added.ID)
	onKeyMatched(added.ID, "k-imp")
	h.waitChangedAfter(snapBefore.Seq)
	snapAfter, _ := h.fullState()
	if len(snapAfter.Devices) != 1 || snapAfter.Devices[0].Key != "k-imp" {
		t.Fatalf("onKeyMatched did not persist key into hub state: %+v", snapAfter.Devices)
	}
	if h.dev.Opened(added.ID) != openedBefore {
		t.Fatalf("onKeyMatched tore down connection: before=%d after=%d", openedBefore, h.dev.Opened(added.ID))
	}
	h.wireMu.Lock()
	for _, raw := range h.wireLog {
		if strings.Contains(string(raw), `"type":"key_matched"`) {
			h.wireMu.Unlock()
			t.Fatalf("unexpected key_matched wire message: %s", raw)
		}
	}
	h.wireMu.Unlock()

	// device.setkey 与 device.clear_key 经反向回调 list_keys 校验与清理导入密钥缓存。
	h.call("device.clear_key", map[string]any{"key": "k-imp"})
	if snapCleared, _ := h.fullState(); snapCleared.Devices[0].Key != "" {
		t.Fatalf("device.clear_key did not clear host key: %+v", snapCleared.Devices)
	}
	h.call("device.setkey", map[string]any{"id": added.ID, "key": "k-imp"})
	if snapSet, _ := h.fullState(); snapSet.Devices[0].Key != "k-imp" {
		t.Fatalf("device.setkey did not set imported key via list_keys: %+v", snapSet.Devices)
	}
}

type blockingDropDevices struct {
	*hubtest.Devices
	entered chan struct{}
	release chan struct{}
	once    sync.Once
	wg      sync.WaitGroup
}

func (d *blockingDropDevices) DropAll(targets ...string) {
	d.Devices.DropAll(targets...)
	d.once.Do(func() {
		d.wg.Add(1)
		go func() {
			defer d.wg.Done()
			close(d.entered)
			<-d.release
		}()
	})
}

func (d *blockingDropDevices) WaitCleanup() { d.wg.Wait() }
func (d *blockingDropDevices) Close()       { d.wg.Wait() }

// 根因 B 回归测试：handleDropAll 在 CloseMasters/DropAll 阻塞期间不得卡住 mobile.Core 主循环，
// state.snapshot 等依赖主循环的请求必须立即返回。
func TestBridgeDropAllDoesNotBlockCoreLoop(t *testing.T) {
	entered := make(chan struct{})
	release := make(chan struct{})
	t.Cleanup(func() {
		select {
		case <-release:
		default:
			close(release)
		}
	})
	h := startHarnessWithDevices(t, hubtest.NewDevices(), func(d *hubtest.Devices) hub.Ports {
		return hub.Ports{Conn: &blockingDropDevices{Devices: d, entered: entered, release: release}, Files: d, Local: d}
	})
	h.initDefault(nil)

	p := decodeAs[mobile.Probed](t, h.call("probe.via", map[string]any{"target": "deb-box", "via": sshlink.ViaDebian}))
	h.call("add", map[string]any{"token": p.Token})

	dropDone := make(chan struct{})
	go func() {
		defer close(dropDone)
		h.request(map[string]any{"method": "drop_all"})
	}()

	select {
	case <-entered:
	case <-time.After(5 * time.Second):
		t.Fatal("drop_all did not enter Devices.DropAll")
	}

	// DropAll 正在阻塞中，此时调 state.delta（需进 mobile.Core.loop()）必须立即完成
	snapDone := make(chan mobile.State, 1)
	go func() {
		st, _ := h.fullState()
		snapDone <- st
	}()
	select {
	case snap := <-snapDone:
		if len(snap.Devices) != 1 || snap.Devices[0].Target != "deb-box" {
			t.Fatalf("unexpected snapshot while drop_all blocked: %+v", snap.Devices)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("mobile.Core loop blocked by drop_all")
	}

	close(release)
	select {
	case <-dropDone:
	case <-time.After(5 * time.Second):
		t.Fatal("drop_all did not finish after release")
	}
	dropped := h.dev.Dropped()
	if len(dropped) == 0 || !slices.Equal(dropped[0], []string{"deb-box"}) {
		t.Fatalf("unexpected dropped targets: %+v", dropped)
	}
}

// init 打开 runlog 后应将标准库 log 接入 <dir>/diag/zeta.log，确保中枢日志真正写入文件。
func TestBridgeInitRedirectsStdLogToRunlog(t *testing.T) {
	h := startHarness(t)
	dir := t.TempDir()
	h.initDefault(map[string]any{"dir": dir})

	const marker = "bridge-runlog-test-marker"
	log.Printf("host: %s", marker)

	data, err := os.ReadFile(filepath.Join(dir, "diag", "zeta.log"))
	if err != nil {
		t.Fatalf("read zeta.log: %v", err)
	}
	if !strings.Contains(string(data), marker) {
		t.Fatalf("zeta.log missing marker %q:\n%s", marker, data)
	}
}

func TestBridgeSSHErrorsFollowLanguage(t *testing.T) {
	h := startHarness(t)
	h.initDefault(map[string]any{"lang": "zh-Hans"})

	_, privRaw, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	encBlock, err := ssh.MarshalPrivateKeyWithPassphrase(privRaw, "", []byte("pw123"))
	if err != nil {
		t.Fatal(err)
	}
	encPEM := string(pem.EncodeToMemory(encBlock))

	h.mu.Lock()
	auth := h.auth
	h.mu.Unlock()

	check := func(lang, wantPass, wantBadKey, wantMissingHost, wantDirect, wantRejected string) {
		t.Helper()
		h.request(map[string]any{"method": "set_lang", "lang": lang})

		repPass := decodeAs[parseKeyReply](t, h.requestRaw(map[string]any{"method": "parse_key", "key_text": encPEM}))
		if repPass.Problem != wantPass {
			t.Errorf("%s parse_key missing passphrase = %q, want %q", lang, repPass.Problem, wantPass)
		}
		repBad := decodeAs[parseKeyReply](t, h.requestRaw(map[string]any{"method": "parse_key", "key_text": "not-a-key"}))
		if repBad.Problem != wantBadKey {
			t.Errorf("%s parse_key bad = %q, want %q", lang, repBad.Problem, wantBadKey)
		}
		repCfg := decodeAs[parseSSHConfigReply](t, h.requestRaw(map[string]any{
			"method":       "parse_ssh_config",
			"target":       "devbox",
			"ssh_g_output": "user alice\n",
		}))
		if repCfg.Problem != wantMissingHost {
			t.Errorf("%s parse_ssh_config = %q, want %q", lang, repCfg.Problem, wantMissingHost)
		}
		if _, err := auth.Resolve("bad-target", ""); err == nil || sshlink.Describe(err) != wantDirect {
			t.Errorf("%s Resolve(bad-target) = %v, want %q", lang, err, wantDirect)
		}
		rejErr := auth.Rejected(sshlink.Route{SignerIDs: []string{sshlink.KeyZeta}})
		if rejErr == nil || sshlink.Describe(rejErr) != wantRejected {
			t.Errorf("%s Rejected = %v, want %q", lang, rejErr, wantRejected)
		}
	}

	check(
		"zh-Hans",
		"私钥受密码保护，请输入密码",
		"无法读取私钥（格式不对或密码有误）",
		"SSH 配置中缺少 devbox 的 HostName",
		"地址写成 用户@主机，端口不是 22 的写成 用户@主机:端口",
		"对方不认 Zeta 的公钥：把它加进那台设备的 ~/.ssh/authorized_keys",
	)
	check(
		"en",
		"This private key is protected by a passphrase; enter it",
		"Couldn't read the private key (invalid format or wrong passphrase)",
		"SSH config for devbox is missing HostName",
		"Use user@host, or user@host:port if the port isn't 22",
		"The server rejected Zeta's public key. Add it to ~/.ssh/authorized_keys on that device.",
	)

	// 切换语言后中枢应推送 changed，且后续 state.delta 因 locale 变更回落全量以刷新中枢预渲染文案。
	snap, cursor := h.fullState()
	h.request(map[string]any{"method": "set_lang", "lang": "zh-Hans"})
	h.waitChangedAfter(snap.Seq)
	delta := decodeAs[mobile.StateDelta](t, h.call("state.delta", map[string]any{
		"since":  snap.Seq,
		"cursor": cursor,
	}))
	if !delta.Full {
		t.Fatalf("set_lang 后的 state.delta 应回落全量：%+v", delta)
	}
}

func (h *harness) resetWireLog() {
	h.wireMu.Lock()
	h.wireLog = nil
	h.wireMu.Unlock()
	for {
		select {
		case <-h.changedCh:
		default:
			return
		}
	}
}

func (h *harness) wireSnapshot() []json.RawMessage {
	h.wireMu.Lock()
	defer h.wireMu.Unlock()
	return slices.Clone(h.wireLog)
}

func (h *harness) waitChatOpened(convID string) (mobile.State, string) {
	h.t.Helper()
	var st mobile.State
	var cursor string
	for range 50 {
		st, cursor = h.fullState()
		if fg := st.ForegroundChat(); fg != nil && !fg.Opening && fg.ConvID == convID {
			return st, cursor
		}
		h.waitChangedAfter(st.Seq)
	}
	h.t.Fatalf("chat %q did not finish opening: %+v", convID, st.ForegroundChat())
	return st, cursor
}

func (h *harness) sendChatAsync(text string) <-chan error {
	done := make(chan error, 1)
	go func() {
		raw := h.requestRaw(map[string]any{"method": "call", "call": "chat.send", "params": map[string]any{"text": text}})
		var rep replyMsg
		if err := json.Unmarshal(raw, &rep); err != nil {
			done <- err
			return
		}
		if rep.Error != "" {
			done <- os.ErrInvalid
			return
		}
		done <- nil
	}()
	return done
}

// assertReplyBeforePush 核对打开类调用的应答早于它引出的推送：带这个 conv_id 的 event 不早于应答，应答之后还有 changed。
// 应答之前的 changed 不算错：应答在核心跑那件事时写出，changed 等那一批跑完才写，上一批的 changed 可能晚于测试
// 上一步取状态的应答才到。
func assertReplyBeforePush(t *testing.T, wire []json.RawMessage, convID string) {
	t.Helper()
	replyIdx, changedAfter := -1, false
	for i, raw := range wire {
		var hdr struct {
			Type   string `json:"type"`
			Result struct {
				ConvID string `json:"conv_id"`
			} `json:"result"`
			Event struct {
				ConvID string `json:"conv_id"`
			} `json:"event"`
		}
		if json.Unmarshal(raw, &hdr) != nil {
			continue
		}
		switch {
		case hdr.Type == "reply" && hdr.Result.ConvID == convID && replyIdx < 0:
			replyIdx = i
		case hdr.Type == "event" && hdr.Event.ConvID == convID && replyIdx < 0:
			t.Fatalf("event for %s arrived before reply: wire=%s", convID, raw)
		case hdr.Type == "changed" && replyIdx >= 0:
			changedAfter = true
		}
	}
	if replyIdx < 0 || !changedAfter {
		t.Fatalf("expected reply then changed, replyIdx=%d changedAfter=%v", replyIdx, changedAfter)
	}
}

func assertMonotonicPushSeqs(t *testing.T, wire []json.RawMessage) {
	t.Helper()
	var pushSeqs []uint64
	for _, raw := range wire {
		var hdr struct {
			Type string `json:"type"`
			Seq  uint64 `json:"seq"`
		}
		if json.Unmarshal(raw, &hdr) == nil && (hdr.Type == "event" || hdr.Type == "changed") {
			pushSeqs = append(pushSeqs, hdr.Seq)
		}
	}
	if len(pushSeqs) < 2 {
		t.Fatalf("expected >=2 push msgs with seq, got %v", pushSeqs)
	}
	for i := 1; i < len(pushSeqs); i++ {
		if pushSeqs[i] <= pushSeqs[i-1] {
			t.Fatalf("push seqs not strictly increasing: %v", pushSeqs)
		}
	}
}

func findMethodArg(calls []hubtest.Call, method, key string) string {
	var out string
	for _, c := range calls {
		if c.Method == method {
			if key == "" {
				out = c.Conv()
			} else {
				out = c.Str(key)
			}
		}
	}
	return out
}

func waitSignal(t *testing.T, ch <-chan struct{}, label string) {
	t.Helper()
	select {
	case <-ch:
	case <-time.After(5 * time.Second):
		t.Fatalf("timed out waiting for %s", label)
	}
}

type seqOrderGate struct {
	mu          sync.Mutex
	releaseOpen chan struct{}
	openEntered chan struct{}
	sendSeen    chan struct{}
}

func attachSeqOrderGate(dev *hubtest.Devices) *seqOrderGate {
	g := &seqOrderGate{
		releaseOpen: make(chan struct{}),
		openEntered: make(chan struct{}, 1),
		sendSeen:    make(chan struct{}, 1),
	}
	dev.OnChat = func(l *hubtest.ChatLink) {
		l.Connect()
		l.OnCall(func(c hubtest.Call) (json.RawMessage, error) {
			return g.handleCall(l, c)
		})
	}
	return g
}

func (g *seqOrderGate) handleCall(l *hubtest.ChatLink, c hubtest.Call) (json.RawMessage, error) {
	switch c.Method {
	case "conv.open":
		select {
		case g.openEntered <- struct{}{}:
		default:
		}
		g.mu.Lock()
		rel := g.releaseOpen
		g.mu.Unlock()
		if rel != nil {
			<-rel
		}
		for _, line := range hubtest.Recorded("open", c.Conv()) {
			l.Push(line)
		}
	case "conv.send":
		select {
		case g.sendSeen <- struct{}{}:
		default:
		}
	case "conv.fork":
		l.Push(`{"type":"conv.state","conv":"` + c.Str("as") + `","full":true,"key":"k-fork","title":"分支"}`)
	}
	return nil, nil
}

func (g *seqOrderGate) unlockOpen() {
	g.mu.Lock()
	rel := g.releaseOpen
	g.releaseOpen = nil
	g.mu.Unlock()
	if rel != nil {
		close(rel)
	}
}

// 验证 event 携带与 changed 共用的顶层 seq，open/new/fork 的 reply 严格早于其触发的 changed/event 写出，
// 且 conv.open 未完成前紧随其后的 chat.send 不会报 MobileChatNotOpen。
func TestBridgeUnifiedSeqAndOpenReplyOrder(t *testing.T) {
	h := startHarness(t)
	h.initDefault(nil)
	gate := attachSeqOrderGate(h.dev)

	p := decodeAs[mobile.Probed](t, h.call("probe.via", map[string]any{"target": "me@box", "via": sshlink.ViaDirect}))
	h.call("add", map[string]any{"token": p.Token})
	snap, _ := h.fullState()
	hostID := snap.Devices[0].ID

	// 1. new 在阻塞的 conv.open 返回前立即带回 conv_id，且 Opening 期间 chat.send 等待完成后发出
	h.resetWireLog()
	newRep := decodeAs[mobile.OpenReply](t, h.call("new", map[string]any{"backend": hostID}))
	if !newRep.OK || newRep.ConvID == "" {
		t.Fatalf("new reply = %+v", newRep)
	}
	_ = h.waitChangedAfter(snap.Seq)
	waitSignal(t, gate.openEntered, "conv.open")
	sendDone := h.sendChatAsync("hi")
	gate.unlockOpen()
	if err := <-sendDone; err != nil {
		t.Fatalf("chat.send during Opening failed: %v", err)
	}
	waitSignal(t, gate.sendSeen, "conv.send")

	_, _ = h.waitChatOpened(newRep.ConvID)
	link := h.dev.Chat(hostID)
	if findMethodArg(link.Took(), "conv.open", "") == "" {
		t.Fatal("missing conv.open")
	}

	// 2. fork 的 reply 同样带 conv_id 且早于其触发的 changed/event
	h.resetWireLog()
	forkRep := decodeAs[mobile.OpenReply](t, h.call("fork", map[string]any{"last": "a1"}))
	if !forkRep.OK || forkRep.ConvID == "" || forkRep.ConvID == newRep.ConvID {
		t.Fatalf("fork reply = %+v", forkRep)
	}
	snap2, cursor2 := h.waitChatOpened(forkRep.ConvID)
	assertReplyBeforePush(t, h.wireSnapshot(), forkRep.ConvID)

	// 3. 推一轮事件与状态，核对顶层 seq 单调递增且与 changed 共用同一条序号线
	forkName := findMethodArg(link.Took(), "conv.fork", "as")
	if forkName == "" {
		t.Fatal("missing conv.fork")
	}
	h.resetWireLog()
	link.Push(`{"type":"conv.state","conv":"` + forkName + `","full":true,"key":"k-fork","busy":true,"prompts":[{"request_id":"p1","kind":"permission","tool_name":"Bash"}]}`)
	link.Push(`{"type":"conv.turn","conv":"` + forkName + `","phase":"finished","outcome":"done","text":"完成"}`)

	evs := h.collectEventsUntilFinished(forkRep.ConvID)
	_ = h.waitChangedAfter(snap2.Seq)
	var lastEvSeq uint64
	for _, ev := range evs {
		if ev.Seq == 0 || ev.Seq <= lastEvSeq || ev.Seq <= snap2.Seq {
			t.Fatalf("event seq not monotonic after snap2.Seq=%d: prev=%d ev=%+v", snap2.Seq, lastEvSeq, ev)
		}
		lastEvSeq = ev.Seq
	}
	assertMonotonicPushSeqs(t, h.wireSnapshot())

	delta := decodeAs[mobile.StateDelta](t, h.call("state.delta", map[string]any{"since": snap2.Seq, "cursor": cursor2}))
	if delta.Full || delta.Seq < lastEvSeq {
		t.Fatalf("expected incremental delta after events, got %+v", delta)
	}
}

// Android 起的核心草稿归界面管（mobile.Config.UIDrafts）：新对话拿到会话号时，界面存的带图草稿中枢的输入栏不动，
// 等界面经 drafts.rekey 改记。
func TestBridgeDraftsOwnedByUI(t *testing.T) {
	h := startHarness(t)
	h.initDefault(nil)
	p := decodeAs[mobile.Probed](t, h.call("probe.via", map[string]any{"target": "me@box", "via": sshlink.ViaDirect}))
	h.call("add", map[string]any{"token": p.Token})
	st0, _ := h.fullState()
	hostID := st0.Devices[0].ID
	opened := decodeAs[mobile.OpenReply](t, h.call("new", map[string]any{"backend": hostID}))
	_, _ = h.waitChatOpened(opened.ConvID)

	h.call("drafts.save", map[string]any{
		"key": drafts.NewKey, "text": "带图的草稿", "at": 100,
		"images": []map[string]any{{"id": "img-1", "type": "image/png", "bytes": 3, "data": base64.StdEncoding.EncodeToString([]byte("abc"))}},
	})
	link := h.dev.Chat(hostID)
	link.Push(`{"type":"conv.state","conv":"` + findMethodArg(link.Took(), "conv.open", "") + `","session":"s1"}`)
	for {
		st, _ := h.fullState()
		if fg := st.ForegroundChat(); fg != nil && fg.Session == "s1" {
			break
		}
		h.waitChangedAfter(st.Seq)
	}
	got := decodeAs[mobile.DraftsReply](t, h.call("drafts.list", nil))
	if len(got.Drafts) != 1 || got.Drafts[0].Key != drafts.NewKey || len(got.Drafts[0].Images) != 1 {
		t.Fatalf("拿到会话号后的草稿：%+v", got.Drafts)
	}
}

func TestBridgeInitTimeZoneFormatsQuotaReset(t *testing.T) {
	h := startHarness(t)
	resetUTC := time.Now().UTC().Add(72 * time.Hour).Truncate(time.Hour)
	h.dev.OnChat = func(l *hubtest.ChatLink) {
		l.Connect()
		l.OnCall(func(req hubtest.Call) (json.RawMessage, error) {
			if req.Method == "quota.get" || req.Method == "quota.usage" {
				return json.Marshal(map[string]any{
					"relay": "",
					"snapshot": map[string]any{
						"windows": []map[string]any{{
							"kind":      "weekly_all",
							"group":     "weekly",
							"used":      0.12,
							"resetsAt":  resetUTC.Format(time.RFC3339),
							"severity":  "normal",
							"label":     "每周 · 全部模型",
							"labelCode": "quotaWeeklyAll",
						}},
						"updatedAt": time.Now().UTC().Format(time.RFC3339),
					},
				})
			}
			return json.RawMessage(`{}`), nil
		})
	}
	h.initDefault(map[string]any{"timezone": "Asia/Shanghai"})
	p := decodeAs[mobile.Probed](t, h.call("probe.via", map[string]any{"target": "me@box", "via": sshlink.ViaDirect}))
	h.call("add", map[string]any{"token": p.Token})
	st0, _ := h.fullState()
	hostID := st0.Devices[0].ID

	h.call("accounts.open", map[string]any{"id": hostID})
	shanghai, err := time.LoadLocation("Asia/Shanghai")
	if err != nil {
		t.Fatalf("load Asia/Shanghai: %v", err)
	}
	wantCST := resetUTC.In(shanghai).Format("15:04")
	for {
		acct := decodeAs[mobile.Accounts](t, h.call("accounts", map[string]any{"id": hostID}))
		if acct.Quota != nil && len(acct.Quota.Windows) == 1 && !acct.Quota.Refreshing {
			if !strings.Contains(acct.Quota.Windows[0].Reset, wantCST) {
				t.Fatalf("init 时区 Asia/Shanghai 下重置时间应含 %s，实际 %q", wantCST, acct.Quota.Windows[0].Reset)
			}
			break
		}
		h.waitChangedAfter(0)
	}
}

// handleCall 经 CallValueWith 直接按 err 分流：正常 JSON 载荷中带 error 字段时不被误判为调用失败，
// 远端核心拒绝错误（*hostlink.ReplyError）则按当前语言本地化返回 error 字段。
func TestBridgeCallValuePreservesPayloadErrorFieldAndLocalizesReplyError(t *testing.T) {
	h := startHarness(t)
	h.dev.OnChat = func(l *hubtest.ChatLink) {
		l.Connect()
		l.OnCall(func(req hubtest.Call) (json.RawMessage, error) {
			switch req.Method {
			case "diag.status":
				return json.RawMessage(`{"ok":true,"error":"payload field not rpc failure"}`), nil
			case "diag.fail":
				return nil, &hostlink.ReplyError{
					Message: "fallback message",
				}
			default:
				return json.RawMessage(`{}`), nil
			}
		})
	}
	h.initDefault(nil)
	p := decodeAs[mobile.Probed](t, h.call("probe.via", map[string]any{"target": "me@box", "via": sshlink.ViaDirect}))
	h.call("add", map[string]any{"token": p.Token})
	st0, _ := h.fullState()
	hostID := st0.Devices[0].ID

	got := decodeAs[map[string]any](t, h.call("core", map[string]any{
		"backend": hostID,
		"method":  "diag.status",
	}))
	if got["error"] != "payload field not rpc failure" {
		t.Fatalf("正常载荷里的 error 字段被篡改或误判：%+v", got)
	}

	raw := h.requestRaw(map[string]any{
		"method": "call",
		"call":   "core",
		"params": map[string]any{"backend": hostID, "method": "diag.fail"},
	})
	var rep replyMsg
	if err := json.Unmarshal(raw, &rep); err != nil {
		t.Fatalf("decode reply: %v", err)
	}
	if rep.Error != "fallback message" || len(rep.Result) != 0 {
		t.Fatalf("出错应只返回 error 字段，实际 %+v", rep)
	}
}

func startTCPAcceptLoop(t *testing.T, payload string) (net.Listener, string) {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen tcp: %v", err)
	}
	t.Cleanup(func() { _ = ln.Close() })
	go func() {
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			_, _ = conn.Write([]byte(payload))
			_ = conn.Close()
		}
	}()
	_, port, err := net.SplitHostPort(ln.Addr().String())
	if err != nil {
		t.Fatalf("split listen addr: %v", err)
	}
	return ln, port
}

func answerTestResolve(h *harness, cb callMsg) {
	if cb.Method != callResolve {
		return
	}
	addrsByHost := map[string][]string{
		"multi.example.com":  {"127.0.0.2", "127.0.0.1"},
		"allbad.example.com": {"127.0.0.2", "127.0.0.3"},
		"empty.example.com":  {},
	}
	if cb.Host == "err.example.com" {
		_ = h.sendRaw(map[string]any{"method": "answer", "id": cb.ID, "error": "dns failed"})
		return
	}
	if addrs, ok := addrsByHost[cb.Host]; ok {
		_ = h.sendRaw(map[string]any{"method": "answer", "id": cb.ID, "addrs": addrs})
	}
}

func startResolveResponder(t *testing.T, h *harness) {
	t.Helper()
	stopCB := make(chan struct{})
	t.Cleanup(func() { close(stopCB) })
	go func() {
		for {
			select {
			case <-stopCB:
				return
			case cb := <-h.callbackCh:
				answerTestResolve(h, cb)
			}
		}
	}()
}

func assertDialDNSError(t *testing.T, dial func(context.Context, string) (net.Conn, error), addr string) {
	t.Helper()
	_, err := dial(context.Background(), addr)
	if err == nil {
		t.Fatalf("%s expected DNS error, got nil", addr)
	}
	var dnsErr *net.DNSError
	if !errors.As(err, &dnsErr) || !dnsErr.IsNotFound {
		t.Fatalf("%s expected *net.DNSError{IsNotFound:true}, got %T %v", addr, err, err)
	}
}

// 经 callResolve 解析并拨号：首位地址连接被拒时回退到下一个可达地址并成功建连，全部不可达、空列表或错误均返回相应错误。
func TestBridgeDialResolveFallbackAndErrors(t *testing.T) {
	h := startHarness(t)
	h.initDefault(nil)

	ln, port := startTCPAcceptLoop(t, "pong")
	if probeConn, err := net.DialTimeout("tcp", net.JoinHostPort("127.0.0.2", port), time.Second); err == nil {
		_ = probeConn.Close()
		t.Skip("loopback 127.0.0.2 unexpectedly accepted connection on 127.0.0.1 listener port")
	}

	startResolveResponder(t, h)
	h.mu.Lock()
	dial := h.dial
	h.mu.Unlock()

	// 多 IP 回退：127.0.0.2 不可达后自动切到 127.0.0.1 成功连接并可读写数据
	conn, err := dial(context.Background(), net.JoinHostPort("multi.example.com", port))
	if err != nil {
		t.Fatalf("multi-IP fallback dial failed: %v", err)
	}
	got, err := io.ReadAll(conn)
	_ = conn.Close()
	if err != nil || string(got) != "pong" {
		t.Fatalf("unexpected fallback conn payload=%q err=%v", got, err)
	}

	// 传入字面 IP 时直接拨号，不经过 callResolve
	ipConn, err := dial(context.Background(), net.JoinHostPort("127.0.0.1", port))
	if err != nil {
		t.Fatalf("direct IP dial failed: %v", err)
	}
	_ = ipConn.Close()

	// 全部解析地址不可达及监听关闭后均返回错误
	if c, err := dial(context.Background(), net.JoinHostPort("allbad.example.com", port)); err == nil {
		_ = c.Close()
		t.Fatal("expected error when all resolved addresses are unreachable")
	}
	_ = ln.Close()
	if c, err := dial(context.Background(), net.JoinHostPort("multi.example.com", port)); err == nil {
		_ = c.Close()
		t.Fatal("expected error after listener closed")
	}

	assertDialDNSError(t, dial, net.JoinHostPort("empty.example.com", port))
	assertDialDNSError(t, dial, net.JoinHostPort("err.example.com", port))
	if _, err := dial(context.Background(), "missing-port"); err == nil {
		t.Fatal("expected SplitHostPort error")
	}
	canceledCtx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := dial(canceledCtx, net.JoinHostPort("slow.example.com", port)); !errors.Is(err, context.Canceled) {
		t.Fatalf("expected context.Canceled, got %v", err)
	}
}

func waitTwoCallbackMethods(t *testing.T, ch <-chan callMsg) {
	t.Helper()
	seen := map[string]bool{}
	deadline := time.After(5 * time.Second)
	for len(seen) < 2 {
		select {
		case cb := <-ch:
			seen[cb.Method] = true
		case <-deadline:
			t.Fatalf("timed out waiting for callbacks, seen=%v", seen)
		}
	}
}

// 关机时 cleanup/failCalls 立即关闭所有挂起中的反向回调通道，避免等待 30s 超时而挂死。
func TestBridgeShutdownFailsPendingCalls(t *testing.T) {
	h := startHarness(t)
	h.initDefault(nil)

	h.mu.Lock()
	auth := h.auth
	dial := h.dial
	h.mu.Unlock()

	authErrCh := make(chan error, 1)
	go func() {
		_, err := auth.Resolve("alice@example.com", "")
		authErrCh <- err
	}()
	dialErrCh := make(chan error, 1)
	go func() {
		_, err := dial(context.Background(), "pending.example.com:22")
		dialErrCh <- err
	}()

	waitTwoCallbackMethods(t, h.callbackCh)

	rep := decodeAs[mobile.OKReply](t, h.request(map[string]any{"method": "shutdown"}))
	if !rep.OK {
		t.Fatalf("shutdown reply unexpected: %+v", rep)
	}
	// 关闭写端，避免测试结束清理再次向已退出的无缓冲管道写入而阻塞。
	_ = h.inW.Close()

	for _, item := range []struct {
		name string
		ch   <-chan error
	}{
		{"auth.Resolve", authErrCh},
		{"dial", dialErrCh},
	} {
		select {
		case err := <-item.ch:
			if err == nil {
				t.Fatalf("%s expected error on shutdown, got nil", item.name)
			}
		case <-time.After(2 * time.Second):
			t.Fatalf("%s did not unblock promptly after shutdown", item.name)
		}
	}
}

// init 完成前触发的 onKeyMatched 先缓冲在 pendingMatched，init 完成后统一派发并写入中枢设备状态。
func TestBridgePendingMatchedFlushedAfterInit(t *testing.T) {
	dir := t.TempDir()

	// 先初始化并写入一台直连设备，持久化到配置目录。
	h1 := startHarness(t)
	h1.initDefault(map[string]any{"dir": dir})
	p := decodeAs[mobile.Probed](t, h1.call("probe.via", map[string]any{
		"target": "alice@example.com",
		"via":    sshlink.ViaDirect,
	}))
	added := decodeAs[mobile.AddReply](t, h1.call("add", map[string]any{"token": p.Token}))
	hostID := added.ID
	_ = h1.request(map[string]any{"method": "shutdown"})
	_ = h1.inW.Close()

	// 第二次启动：在 NewPorts 阶段（core 尚未赋值）模拟 onKeyMatched 提前到达，验证 init 完成后正确落盘。
	t.Cleanup(assets.ResetExternal)
	dev2 := hubtest.NewDevices()
	inR, inW := io.Pipe()
	outR, outW := io.Pipe()
	h2 := &harness{
		t:          t,
		dev:        dev2,
		inW:        inW,
		done:       make(chan error, 1),
		pending:    map[int64]chan json.RawMessage{},
		changedCh:  make(chan uint64, 64),
		eventCh:    make(chan mobile.Event, 64),
		callbackCh: make(chan callMsg, 16),
	}
	opts := Options{
		Idle: time.Minute,
		NewPorts: func(
			_ sshlink.Resolver,
			_ func(context.Context, string) (net.Conn, error),
			onKeyMatched func(hID, kID string),
		) (hub.Ports, *sshlink.Links, error) {
			// 空参数忽略，有效事件在 init 完成前先入 pendingMatched 缓冲。
			onKeyMatched("", "ignored")
			onKeyMatched(hostID, "")
			onKeyMatched(hostID, "k-preinit")
			return hub.Ports{Conn: dev2, Files: dev2, Local: dev2}, nil, nil
		},
	}
	go func() {
		err := Run(inR, outW, opts)
		_ = outW.Close()
		h2.done <- err
	}()
	readerDone := make(chan struct{})
	helloReady := make(chan helloMsg, 1)
	go h2.readLoop(outR, helloReady, readerDone)
	select {
	case <-helloReady:
	case <-time.After(5 * time.Second):
		t.Fatal("timed out waiting for second hello")
	}
	t.Cleanup(func() {
		_ = h2.sendRaw(map[string]any{"method": "shutdown", "id": h2.allocID()})
		_ = inW.Close()
		select {
		case <-h2.done:
		case <-time.After(5 * time.Second):
			t.Errorf("second bridge did not exit on cleanup")
		}
		<-readerDone
	})

	h2.initDefault(map[string]any{"dir": dir})
	snap, _ := h2.fullState()
	for len(snap.Devices) == 1 && snap.Devices[0].Key != "k-preinit" {
		h2.waitChangedAfter(snap.Seq)
		snap, _ = h2.fullState()
	}
	if len(snap.Devices) != 1 || snap.Devices[0].Key != "k-preinit" {
		t.Fatalf("pendingMatched not applied after init: %+v", snap.Devices)
	}
}

// 未知管道方法、未初始化时调用受保护方法（call）以及非法 init 参数、未知 RPC 方法均返回协议错误。
func TestBridgeProtocolErrorsAndUninitializedCalls(t *testing.T) {
	h := startHarness(t)

	assertReplyErr := func(req map[string]any, wantSub string) {
		t.Helper()
		raw := h.requestRaw(req)
		var rep replyMsg
		if err := json.Unmarshal(raw, &rep); err != nil {
			t.Fatalf("decode reply %s: %v", raw, err)
		}
		if !strings.Contains(rep.Error, wantSub) || len(rep.Result) != 0 {
			t.Fatalf("request %v reply = %+v, want error containing %q", req, rep, wantSub)
		}
	}

	// 未知顶层方法
	assertReplyErr(map[string]any{"method": "no_such_method"}, "unknown method: no_such_method")

	// init 前调用受保护的 call 方法
	assertReplyErr(map[string]any{"method": "call", "call": "state.delta", "params": map[string]any{"since": 0}}, "core not initialized")
	assertReplyErr(map[string]any{"method": "call", "call": "device.add", "params": map[string]any{"target": "me@box", "via": sshlink.ViaDirect}}, "core not initialized")

	// 非法 init 参数不会误标为已初始化
	assertReplyErr(map[string]any{"method": "init", "params": "bad-json-type"}, "invalid init params")
	assertReplyErr(map[string]any{"method": "call", "call": "state.delta"}, "core not initialized")

	// 正常初始化后：缺少 call 方法名、未知 RPC 方法返回各自错误
	h.initDefault(nil)
	assertReplyErr(map[string]any{"method": "call", "call": ""}, "missing call method")
	assertReplyErr(map[string]any{"method": "call", "call": "no.such.rpc"}, "unknown method")
}
