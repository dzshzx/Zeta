package androidbridge

import (
	"bufio"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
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

func startHarnessWithDevices(t *testing.T, dev *hubtest.Devices, wrap func(*hubtest.Devices) hub.Devices) *harness {
	t.Helper()
	// 先要一次临时目录：删它的收尾登记在最前、最后才跑，那时中枢桥已经退出，不会再往设置目录里写日志
	t.TempDir()
	t.Cleanup(assets.ResetExternal)
	origLogOut, origLogFlags := log.Writer(), log.Flags()
	t.Cleanup(func() {
		log.SetOutput(origLogOut)
		log.SetFlags(origLogFlags)
	})

	var injected hub.Devices = dev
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
		NewDevices: func(
			auth sshlink.Resolver,
			dial func(context.Context, string) (net.Conn, error),
			onKeyMatched func(hostID, keyID string),
		) (hub.Devices, *sshlink.Links, error) {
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
	scriptPath := filepath.Join(assetsDir, "zeta_host.sh")
	if err := os.WriteFile(scriptPath, []byte("#!/bin/sh\necho ok\n"), 0o644); err != nil {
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
	if data, err := assets.Read("zeta_host.sh"); err != nil || !strings.Contains(string(data), "echo ok") {
		t.Fatalf("assets_dir read failed: data=%q err=%v", data, err)
	}
	if data, err := assets.Read("zeta-helper/linux-arm64"); err != nil || string(data) != "helper-bytes" {
		t.Fatalf("asset_files read failed: data=%q err=%v", data, err)
	}
	if h.dev.TimeZone() != "Asia/Shanghai" || len(h.dev.SharedFolders()) != 1 {
		t.Fatalf("tz=%q shared=%+v", h.dev.TimeZone(), h.dev.SharedFolders())
	}

	// 添加直连设备并拉取全量快照
	p := decodeAs[mobile.Probed](t, h.call("probe.via", map[string]any{"target": "me@box", "via": sshlink.ViaDirect}))
	h.call("add", map[string]any{"token": p.Token})
	snap := decodeAs[mobile.State](t, h.call("state.snapshot", nil))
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
	delta := decodeAs[mobile.StateDelta](t, h.call("state.delta", map[string]any{"since": snap.Seq}))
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

func TestBridgePhoneEventsAndMCPReply(t *testing.T) {
	h := startHarness(t)
	h.initDefault(map[string]any{
		"phone":      true,
		"mcp_config": json.RawMessage(`{"mcpServers":{"phone":{"type":"sdk"}}}`),
	})

	p := decodeAs[mobile.Probed](t, h.call("probe.via", map[string]any{"target": "me@box", "via": sshlink.ViaDirect}))
	h.call("add", map[string]any{"token": p.Token})
	hostID := decodeAs[mobile.State](t, h.call("state.snapshot", nil)).Devices[0].ID

	h.call("new", map[string]any{"backend": hostID})
	// 等对话在后台打开完成并出现在 state.snapshot 中
	var convID string
	for range 50 {
		st := decodeAs[mobile.State](t, h.call("state.snapshot", nil))
		if st.Chat != nil && !st.Chat.Opening && st.Chat.ConvID != "" {
			convID = st.Chat.ConvID
			break
		}
		h.waitChangedAfter(st.Seq)
	}
	if convID == "" {
		t.Fatal("foreground chat never opened")
	}
	link := h.dev.Chat(hostID)

	// 验证 conv.open 携带 phone 与 mcp_config
	var openCall hubtest.Call
	for _, c := range link.Took() {
		if c.Method == "conv.open" {
			openCall = c
		}
	}
	// 核心那边的对话名是 conv.open 带的名字，和交给客户端的 ConvID 无关
	convName := openCall.Conv()
	if !strings.Contains(openCall.JSON(), `"phone":true`) || !strings.Contains(openCall.JSON(), `"mcp_config"`) {
		t.Fatalf("conv.open missing phone config: %s", openCall.JSON())
	}

	// 推送手机工具事件：conv.mcp、conv.reply、conv.phone_cancel
	link.Push(`{"type":"conv.mcp","conv":"` + convName + `","request_id":"req-99","message":{"method":"tools/call"}}`)
	link.Push(`{"type":"conv.reply","conv":"` + convName + `","message_id":"msg-5"}`)
	link.Push(`{"type":"conv.phone_cancel","conv":"` + convName + `"}`)

	evMCP := h.waitEvent(func(e mobile.Event) bool { return e.Type == hub.EventPhoneMCP })
	if evMCP.ConvID != convID || !strings.Contains(string(evMCP.Payload), `"req-99"`) {
		t.Fatalf("conv.mcp event unexpected: %+v", evMCP)
	}
	evReply := h.waitEvent(func(e mobile.Event) bool { return e.Type == hub.EventPhoneReply })
	if evReply.ConvID != convID || !strings.Contains(string(evReply.Payload), `"msg-5"`) {
		t.Fatalf("conv.reply event unexpected: %+v", evReply)
	}
	evCancel := h.waitEvent(func(e mobile.Event) bool { return e.Type == hub.EventPhoneCancel })
	if evCancel.ConvID != convID {
		t.Fatalf("conv.phone_cancel event unexpected: %+v", evCancel)
	}

	// 回送 conv.mcp_reply
	h.call("conv.mcp_reply", map[string]any{
		"conv_id":    convID,
		"request_id": "req-99",
		"response":   map[string]any{"ok": true},
	})
	var sawReplyRPC bool
	for _, c := range link.Took() {
		if c.Method == "conv.mcp_reply" && c.Str("request_id") == "req-99" {
			sawReplyRPC = true
		}
	}
	if !sawReplyRPC {
		t.Fatal("conv.mcp_reply did not reach core")
	}
}

func (h *harness) openForegroundOn(hostID string) string {
	h.t.Helper()
	h.call("new", map[string]any{"backend": hostID})
	for range 50 {
		st := decodeAs[mobile.State](h.t, h.call("state.snapshot", nil))
		if st.Chat != nil && !st.Chat.Opening && st.Chat.ConvID != "" && st.Chat.Backend == hostID {
			return st.Chat.ConvID
		}
		h.waitChangedAfter(st.Seq)
	}
	h.t.Fatal("foreground chat never opened")
	return ""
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

func assertBridgeBgTurnEvents(t *testing.T, seqEvents []mobile.Event) {
	t.Helper()
	var sawRekey, sawPending bool
	endingIdx, finishedIdx := -1, -1
	for i, ev := range seqEvents {
		switch ev.Type {
		case hub.EventConvRekey:
			sawRekey = sawRekey || (ev.FromKey == "tmp-bg" && ev.ToKey == "sid-bg-1")
		case hub.EventPendingChanged:
			sawPending = sawPending || (len(ev.Prompts) == 1 && ev.Prompts[0].RequestID == "pr-1")
		case hub.EventTurnEnding:
			endingIdx = i
			if !ev.Busy || ev.Answer != "全部服务健康" || ev.Unattended == nil || ev.Unattended.RunID != "sched-7" {
				t.Fatalf("turnEnding unexpected: %+v", ev)
			}
		case hub.EventTurnFinished:
			finishedIdx = i
			if ev.Busy || ev.Stopped || ev.SessionID != "sid-bg-1" || ev.Title != "巡检任务" || ev.Unattended == nil || ev.Unattended.Name != "每小时检查" {
				t.Fatalf("turnFinished unexpected: %+v", ev)
			}
		}
	}
	if !sawRekey || !sawPending {
		t.Fatalf("missing rekey=%v pending=%v in %+v", sawRekey, sawPending, seqEvents)
	}
	if endingIdx < 0 || finishedIdx != endingIdx+1 {
		t.Fatalf("turnEnding (%d) must immediately precede turnFinished (%d)", endingIdx, finishedIdx)
	}
}

func TestBridgeBackgroundUnattendedAndTurnOrder(t *testing.T) {
	h := startHarness(t)
	h.initDefault(nil)

	p := decodeAs[mobile.Probed](t, h.call("probe.via", map[string]any{"target": "me@box", "via": sshlink.ViaDirect}))
	h.call("add", map[string]any{"token": p.Token})
	hostID := decodeAs[mobile.State](t, h.call("state.snapshot", nil)).Devices[0].ID

	fgConvID := h.openForegroundOn(hostID)

	bg := decodeAs[mobile.BackgroundInfo](t, h.call("bg.open_and_send", map[string]any{
		"backend": hostID,
		"cwd":     "/home/me/proj",
		"text":    "定时巡检",
		"mode":    "bypassPermissions",
		"rules":   map[string]any{"deny": []string{"mcp__phone__schedule_create"}},
		"unattended": map[string]any{
			"run_id": "sched-7",
			"name":   "每小时检查",
			"source": "schedule",
		},
	}))
	if bg.ConvID == "" || bg.ConvID == fgConvID {
		t.Fatalf("unexpected bg info: %+v (fg=%q)", bg, fgConvID)
	}

	snap := decodeAs[mobile.State](t, h.call("state.snapshot", nil))
	if snap.Chat == nil || snap.Chat.ConvID != fgConvID {
		t.Fatalf("foreground chat changed to %+v", snap.Chat)
	}
	bgList := decodeAs[[]mobile.BackgroundInfo](t, h.call("bg.list", nil))
	if len(bgList) != 1 || bgList[0].ConvID != bg.ConvID {
		t.Fatalf("bg.list = %+v", bgList)
	}

	link := h.dev.Chat(hostID)
	var bgName string
	for _, c := range link.Took() {
		if c.Method == "conv.open" {
			bgName = c.Conv() // 最后打开的是后台那个
		}
	}
	link.Push(`{"type":"conv.state","conv":"` + bgName + `","full":true,"key":"tmp-bg","title":"巡检任务","busy":true,"prompts":[]}`)
	link.Push(`{"type":"conv.turn","conv":"` + bgName + `","phase":"started"}`)
	link.Push(`{"type":"conv.state","conv":"` + bgName + `","session":"sid-bg-1","prompts":[{"request_id":"pr-1","kind":"permission","tool_name":"Bash"}]}`)
	link.Push(`{"type":"conv.state","conv":"` + bgName + `","busy":false,"prompts":[]}`)
	link.Push(`{"type":"conv.items","conv":"` + bgName + `","full":true,"items":[{"kind":"answer","id":"ans-1","text":"全部服务健康"}]}`)
	link.Push(`{"type":"conv.turn","conv":"` + bgName + `","phase":"finished","outcome":"done","text":"已完成"}`)

	assertBridgeBgTurnEvents(t, h.collectEventsUntilFinished(bg.ConvID))

	h.call("bg.leave", map[string]any{"conv_id": bg.ConvID})
	evClosed := h.waitEvent(func(e mobile.Event) bool { return e.ConvID == bg.ConvID && e.Type == hub.EventConvClosed })
	evCleanup := h.waitEvent(func(e mobile.Event) bool { return e.ConvID == bg.ConvID && e.Type == hub.EventPhoneCleanup })
	if evClosed.SessionID != "sid-bg-1" || evCleanup.SessionID != "sid-bg-1" {
		t.Fatalf("close/cleanup session mismatch: closed=%+v cleanup=%+v", evClosed, evCleanup)
	}
}

func TestBridgeLocalEnvSwitchKeepsDirect(t *testing.T) {
	h := startHarness(t)
	h.initDefault(nil)

	// 添加直连和经 Debian 两台远程主机
	dp := decodeAs[mobile.Probed](t, h.call("probe.via", map[string]any{"target": "me@direct", "via": sshlink.ViaDirect}))
	h.call("add", map[string]any{"token": dp.Token})
	bp := decodeAs[mobile.Probed](t, h.call("probe.via", map[string]any{"target": "deb-host", "via": sshlink.ViaDebian}))
	h.call("add", map[string]any{"token": bp.Token})

	snap := decodeAs[mobile.State](t, h.call("state.snapshot", nil))
	var directID, debID string
	for _, d := range snap.Devices {
		if d.Target == "me@direct" {
			directID = d.ID
		} else if d.Target == "deb-host" {
			debID = d.ID
		}
	}

	// 未就绪时：local 与 ViaDebian 不可用，ViaDirect 可用
	if u := decodeAs[mobile.DeviceUsable](t, h.call("device.usable", map[string]any{"id": settings.Local})); u.Usable || u.Unavailable == "" {
		t.Fatalf("local usable before env: %+v", u)
	}
	if u := decodeAs[mobile.DeviceUsable](t, h.call("device.usable", map[string]any{"id": debID})); u.Usable || u.Unavailable == "" {
		t.Fatalf("ViaDebian usable before env: %+v", u)
	}
	if u := decodeAs[mobile.DeviceUsable](t, h.call("device.usable", map[string]any{"id": directID})); !u.Usable || u.Unavailable != "" {
		t.Fatalf("ViaDirect should be usable: %+v", u)
	}

	// 启用本机 Debian
	st := decodeAs[mobile.LocalStatus](t, h.call("local.set_env", map[string]any{
		"rootfs": hostlink.DebianOwnRootfs,
		"user":   "zeta",
		"uid":    1000,
		"gid":    1000,
		"home":   "/home/zeta",
	}))
	if !st.Ready {
		t.Fatalf("local not ready after set_env: %+v", st)
	}

	// 在直连开当前对话，在直连/local/ViaDebian 各开后台对话
	h.call("new", map[string]any{"backend": directID})
	var fgDirectID string
	for range 50 {
		s := decodeAs[mobile.State](t, h.call("state.snapshot", nil))
		if s.Chat != nil && !s.Chat.Opening && s.Chat.ConvID != "" && s.Chat.Backend == directID {
			fgDirectID = s.Chat.ConvID
			break
		}
		h.waitChangedAfter(s.Seq)
	}
	bgDirect := decodeAs[mobile.BackgroundInfo](t, h.call("bg.open_and_send", map[string]any{"backend": directID, "text": "keep"}))
	bgLocal := decodeAs[mobile.BackgroundInfo](t, h.call("bg.open_and_send", map[string]any{"backend": settings.Local, "text": "drop1"}))
	bgDeb := decodeAs[mobile.BackgroundInfo](t, h.call("bg.open_and_send", map[string]any{"backend": debID, "text": "drop2"}))

	// 更换 Debian rootfs：只收 local 与 ViaDebian，直连当前与后台全保留
	h.call("local.set_env", map[string]any{
		"rootfs": "/data/local/zeta/debian-new/rootfs",
		"user":   "zeta",
		"uid":    1000,
		"gid":    1000,
		"home":   "/home/zeta",
	})

	afterSnap := decodeAs[mobile.State](t, h.call("state.snapshot", nil))
	if afterSnap.Chat == nil || afterSnap.Chat.ConvID != fgDirectID {
		t.Fatalf("direct foreground chat lost on Debian switch: %+v", afterSnap.Chat)
	}
	bgList := decodeAs[[]mobile.BackgroundInfo](t, h.call("bg.list", nil))
	if len(bgList) != 1 || bgList[0].ConvID != bgDirect.ConvID {
		t.Fatalf("expected only direct bg (%s) to remain, got %+v (dropped %s, %s)", bgDirect.ConvID, bgList, bgLocal.ConvID, bgDeb.ConvID)
	}

	// 清空 Debian 环境：直连照常保留，local 变不可用
	cleared := decodeAs[mobile.LocalStatus](t, h.call("local.clear_env", nil))
	if cleared.Ready || cleared.Unavailable == "" {
		t.Fatalf("expected local unusable after clear_env: %+v", cleared)
	}
	afterClear := decodeAs[mobile.State](t, h.call("state.snapshot", nil))
	if afterClear.Chat == nil || afterClear.Chat.ConvID != fgDirectID {
		t.Fatalf("direct foreground chat lost after clear_env: %+v", afterClear.Chat)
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

	// onKeyMatched 直接写进中枢 SetHostMatchedKey：落盘并推 changed，不拆连接，也不再发送 key_matched 管道消息。
	added := decodeAs[mobile.AddReply](t, h.call("device.add", map[string]any{
		"target": "alice@example.com",
		"via":    sshlink.ViaDirect,
		"home":   "/home/alice",
	}))
	snapBefore := decodeAs[mobile.State](t, h.call("state.snapshot", nil))
	openedBefore := h.dev.Opened(added.ID)
	onKeyMatched(added.ID, "k-imp")
	h.waitChangedAfter(snapBefore.Seq)
	snapAfter := decodeAs[mobile.State](t, h.call("state.snapshot", nil))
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
	if snapCleared := decodeAs[mobile.State](t, h.call("state.snapshot", nil)); snapCleared.Devices[0].Key != "" {
		t.Fatalf("device.clear_key did not clear host key: %+v", snapCleared.Devices)
	}
	h.call("device.setkey", map[string]any{"id": added.ID, "key": "k-imp"})
	if snapSet := decodeAs[mobile.State](t, h.call("state.snapshot", nil)); snapSet.Devices[0].Key != "k-imp" {
		t.Fatalf("device.setkey did not set imported key via list_keys: %+v", snapSet.Devices)
	}
}

type blockingDropDevices struct {
	*hubtest.Devices
	entered chan struct{}
	release chan struct{}
	once    sync.Once
}

func (d *blockingDropDevices) DropAll(targets ...string) {
	d.once.Do(func() {
		close(d.entered)
		<-d.release
	})
	d.Devices.DropAll(targets...)
}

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
	h := startHarnessWithDevices(t, hubtest.NewDevices(), func(d *hubtest.Devices) hub.Devices {
		return &blockingDropDevices{Devices: d, entered: entered, release: release}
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

	// DropAll 正在阻塞中，此时调 state.snapshot（需进 mobile.Core.loop()）必须立即完成
	snapDone := make(chan mobile.State, 1)
	go func() {
		snapDone <- decodeAs[mobile.State](t, h.call("state.snapshot", nil))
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

// init 打开 runlog 后应将标准库 log 接入 <dir>/diag/zeta.log，确保中枢日志真正落盘。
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

func (h *harness) waitChatOpened(convID string) mobile.State {
	h.t.Helper()
	var st mobile.State
	for range 50 {
		st = decodeAs[mobile.State](h.t, h.call("state.snapshot", nil))
		if st.Chat != nil && !st.Chat.Opening && st.Chat.ConvID == convID {
			return st
		}
		h.waitChangedAfter(st.Seq)
	}
	h.t.Fatalf("chat %q did not finish opening: %+v", convID, st.Chat)
	return st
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
	snap := decodeAs[mobile.State](t, h.call("state.snapshot", nil))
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

	h.waitChatOpened(newRep.ConvID)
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
	snap2 := h.waitChatOpened(forkRep.ConvID)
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

	delta := decodeAs[mobile.StateDelta](t, h.call("state.delta", map[string]any{"since": snap2.Seq}))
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
	hostID := decodeAs[mobile.State](t, h.call("state.snapshot", nil)).Devices[0].ID
	opened := decodeAs[mobile.OpenReply](t, h.call("new", map[string]any{"backend": hostID}))
	h.waitChatOpened(opened.ConvID)

	h.call("drafts.save", map[string]any{
		"key": drafts.NewKey, "text": "带图的草稿", "at": 100,
		"images": []map[string]any{{"id": "img-1", "type": "image/png", "bytes": 3, "data": base64.StdEncoding.EncodeToString([]byte("abc"))}},
	})
	link := h.dev.Chat(hostID)
	link.Push(`{"type":"conv.state","conv":"` + findMethodArg(link.Took(), "conv.open", "") + `","session":"s1"}`)
	for st := decodeAs[mobile.State](t, h.call("state.snapshot", nil)); st.Chat == nil || st.Chat.Session != "s1"; st = decodeAs[mobile.State](t, h.call("state.snapshot", nil)) {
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
	hostID := decodeAs[mobile.State](t, h.call("state.snapshot", nil)).Devices[0].ID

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
