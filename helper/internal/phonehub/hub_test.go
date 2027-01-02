package phonehub

import (
	"bufio"
	"context"
	"encoding/json"
	"net"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/dzshzx/Zeta/helper/conv"
	"github.com/dzshzx/Zeta/helper/core"
	"github.com/dzshzx/Zeta/helper/internal/phonemcp"
)

type testConn struct {
	c       net.Conn
	br      *bufio.Reader
	pending []map[string]any
}

func dialTestCore(t *testing.T, p core.Paths) *testConn {
	t.Helper()
	c, _, err := core.DialAndHandshakeBefore(p, time.Now().Add(core.StartWait))
	if err != nil {
		t.Fatalf("DialAndHandshake: %v", err)
	}
	t.Cleanup(func() { _ = c.Close() })
	return &testConn{c: c, br: bufio.NewReader(c)}
}

func (tc *testConn) send(t *testing.T, msg any) {
	t.Helper()
	b, err := json.Marshal(msg)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := tc.c.Write(append(b, '\n')); err != nil {
		t.Fatalf("write: %v", err)
	}
}

func (tc *testConn) readMapRaw(t *testing.T) map[string]any {
	t.Helper()
	_ = tc.c.SetReadDeadline(time.Now().Add(5 * time.Second))
	line, err := tc.br.ReadBytes('\n')
	if err != nil {
		t.Fatalf("read line: %v", err)
	}
	var m map[string]any
	if err := json.Unmarshal(line, &m); err != nil {
		t.Fatalf("unmarshal %q: %v", line, err)
	}
	return m
}

func (tc *testConn) readMap(t *testing.T) map[string]any {
	t.Helper()
	if len(tc.pending) > 0 {
		m := tc.pending[0]
		tc.pending = tc.pending[1:]
		return m
	}
	return tc.readMapRaw(t)
}

func (tc *testConn) readReply(t *testing.T, wantID string) map[string]any {
	t.Helper()
	for i, m := range tc.pending {
		if id, _ := m["id"].(string); id == wantID {
			tc.pending = append(tc.pending[:i], tc.pending[i+1:]...)
			return m
		}
	}
	for {
		m := tc.readMapRaw(t)
		if id, _ := m["id"].(string); id == wantID {
			return m
		}
		tc.pending = append(tc.pending, m)
	}
}

func startTestCore(t *testing.T, h core.Handler, idle time.Duration) (core.Paths, context.CancelFunc, <-chan error) {
	t.Helper()
	dir := t.TempDir()
	t.Setenv(core.DirEnv, dir)
	p, err := core.Locate(dir, "zeta")
	if err != nil {
		t.Fatal(err)
	}
	srv, err := core.Listen(p, core.Info{Build: 1, Version: "test", Protocol: core.Protocol})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- srv.Serve(ctx, h, idle) }()
	t.Cleanup(func() {
		cancel()
		<-done
	})
	return p, cancel, done
}

func TestPhoneHubRegisterRoundTripAndCache(t *testing.T) {
	cachePath := filepath.Join(t.TempDir(), CacheFileName)
	var lookedUpHost string
	hub := New(Options{
		ZetaName:  "zeta",
		CachePath: cachePath,
		Lookup: func(hostKey string, providerClient int) (conv.PhoneBinding, bool) {
			lookedUpHost = hostKey
			if hostKey == "hk-1" {
				return conv.PhoneBinding{
					ConvKey:   "c1",
					HostKey:   "hk-1",
					SessionID: "sess-1",
					Harness:   "agy",
					Conv:      "c-local",
				}, true
			}
			return conv.PhoneBinding{}, false
		},
	})
	var mux core.Mux
	mux.Handle("phone.", hub)
	p, _, _ := startTestCore(t, &mux, time.Minute)

	provider := dialTestCore(t, p)
	provider.send(t, map[string]any{
		"id":           "r1",
		"method":       "phone.register",
		"tools":        []map[string]any{{"name": "screen", "description": "Read screen"}},
		"instructions": "Use phone tools carefully",
		"device":       "phone-1",
		"device_id":    "0123456789ab",
	})
	rep := provider.readMap(t)
	if ok, _ := rep["ok"].(bool); !ok {
		t.Fatalf("register failed: %v", rep)
	}
	hub.mu.Lock()
	active := hub.resolveProviderLocked("")
	var gotDevice, gotDeviceID string
	if active != nil {
		gotDevice, gotDeviceID = active.snapshot.Device, active.snapshot.DeviceID
	}
	hub.mu.Unlock()
	if gotDevice != "phone-1" || gotDeviceID != "0123456789ab" {
		t.Fatalf("device/deviceID = (%q, %q), want (phone-1, 0123456789ab)", gotDevice, gotDeviceID)
	}

	cached, err := ReadCache(cachePath)
	if err != nil {
		t.Fatalf("ReadCache: %v", err)
	}
	if len(cached.Tools) != 1 || cached.Instructions != "Use phone tools carefully" {
		t.Fatalf("unexpected cache: %+v", cached)
	}

	caller := dialTestCore(t, p)
	caller.send(t, map[string]any{
		"id":         "c1",
		"method":     "phone.call",
		"host":       "zeta/hk-1",
		"client_key": "ext-1",
		"message":    map[string]any{"jsonrpc": "2.0", "id": 7, "method": "tools/call", "params": map[string]any{"name": "screen"}},
	})

	push := provider.readMap(t)
	if push["type"] != "phone.call" {
		t.Fatalf("expected phone.call push, got %v", push)
	}
	if lookedUpHost != "hk-1" {
		t.Fatalf("expected lookup hk-1, got %q", lookedUpHost)
	}
	if push["conv"] != "c-local" || push["conv_key"] != "c1" || push["session_id"] != "sess-1" || push["harness"] != "agy" {
		t.Fatalf("missing conversation binding fields: %v", push)
	}
	reqID, _ := push["request_id"].(string)
	if reqID == "" {
		t.Fatalf("missing request_id: %v", push)
	}

	provider.send(t, map[string]any{
		"id":         "rp1",
		"method":     "phone.reply",
		"request_id": reqID,
		"response":   map[string]any{"jsonrpc": "2.0", "id": 7, "result": map[string]any{"content": []any{map[string]any{"type": "text", "text": "ok"}}}},
	})
	if ok, _ := provider.readMap(t)["ok"].(bool); !ok {
		t.Fatal("phone.reply failed")
	}

	callRep := caller.readMap(t)
	if ok, _ := callRep["ok"].(bool); !ok {
		t.Fatalf("phone.call failed: %v", callRep)
	}
	res, _ := callRep["result"].(map[string]any)
	resp, _ := res["response"].(map[string]any)
	if resp["id"] != float64(7) {
		t.Fatalf("unexpected response payload: %v", callRep)
	}
}

func TestPhoneHubUnattendedRuleDenial(t *testing.T) {
	denied := true
	hub := New(Options{
		ZetaName: "zeta",
		Lookup: func(hostKey string, providerClient int) (conv.PhoneBinding, bool) {
			b := conv.PhoneBinding{ConvKey: "c1", HostKey: hostKey}
			if denied {
				b.Denied = map[string]bool{"create_scheduled_task": true}
			}
			return b, true
		},
	})
	var mux core.Mux
	mux.Handle("phone.", hub)
	p, _, _ := startTestCore(t, &mux, time.Minute)

	provider := dialTestCore(t, p)
	provider.send(t, map[string]any{"id": "r1", "method": "phone.register", "tools": []any{}})
	provider.readMap(t)

	caller := dialTestCore(t, p)
	caller.send(t, map[string]any{
		"id":      "c1",
		"method":  "phone.call",
		"host":    "zeta/hk-sched",
		"message": map[string]any{"jsonrpc": "2.0", "id": 1, "method": "tools/call", "params": map[string]any{"name": "create_scheduled_task"}},
	})
	rep := caller.readMap(t)
	if ok, _ := rep["ok"].(bool); !ok {
		t.Fatalf("expected denied tool call to return ok response with isError, got %v", rep)
	}
	b, _ := json.Marshal(rep)
	if !strings.Contains(string(b), `"isError":true`) || !strings.Contains(string(b), "create_scheduled_task") {
		t.Fatalf("expected isError denial, got %s", b)
	}

	denied = false
	caller.send(t, map[string]any{
		"id":      "c2",
		"method":  "phone.call",
		"host":    "zeta/hk-sched",
		"message": map[string]any{"jsonrpc": "2.0", "id": 2, "method": "tools/call", "params": map[string]any{"name": "create_scheduled_task"}},
	})
	push := provider.readMap(t)
	if push["type"] != "phone.call" {
		t.Fatalf("expected forwarded phone.call after clearing deny, got %v", push)
	}
	provider.send(t, map[string]any{
		"id":         "rp2",
		"method":     "phone.reply",
		"request_id": push["request_id"],
		"response":   map[string]any{"jsonrpc": "2.0", "id": 2, "result": map[string]any{"ok": true}},
	})
	provider.readMap(t)
	caller.readMap(t)
}

func TestPhoneHubProviderDisconnectFailsInFlight(t *testing.T) {
	hub := New(Options{ZetaName: "zeta"})
	var mux core.Mux
	mux.Handle("phone.", hub)
	p, _, _ := startTestCore(t, &mux, time.Minute)

	provider := dialTestCore(t, p)
	provider.send(t, map[string]any{"id": "r1", "method": "phone.register", "tools": []any{}})
	provider.readMap(t)

	caller := dialTestCore(t, p)
	caller.send(t, map[string]any{
		"id":      "c1",
		"method":  "phone.call",
		"message": map[string]any{"jsonrpc": "2.0", "id": 1, "method": "tools/call", "params": map[string]any{"name": "screen"}},
	})
	push := provider.readMap(t)
	if push["type"] != "phone.call" {
		t.Fatalf("expected phone.call, got %v", push)
	}

	_ = provider.c.Close()
	rep := caller.readMap(t)
	if ok, _ := rep["ok"].(bool); ok {
		t.Fatalf("expected error on provider disconnect, got %v", rep)
	}
	if !hub.Idle() {
		t.Fatal("expected hub to be idle after provider disconnect")
	}
}

func TestPhoneHubCallerDisconnectPushesCancel(t *testing.T) {
	hub := New(Options{ZetaName: "zeta"})
	var mux core.Mux
	mux.Handle("phone.", hub)
	p, _, _ := startTestCore(t, &mux, time.Minute)

	provider := dialTestCore(t, p)
	provider.send(t, map[string]any{"id": "r1", "method": "phone.register", "tools": []any{}})
	provider.readMap(t)

	caller := dialTestCore(t, p)
	caller.send(t, map[string]any{
		"id":         "c1",
		"method":     "phone.call",
		"client_key": "ext-cancel",
		"message":    map[string]any{"jsonrpc": "2.0", "id": 1, "method": "tools/call", "params": map[string]any{"name": "wait"}},
	})
	provider.readMap(t)

	_ = caller.c.Close()
	cancelPush := provider.readMap(t)
	if cancelPush["type"] != "phone.cancel" || cancelPush["client_key"] != "ext-cancel" {
		t.Fatalf("expected phone.cancel for ext-cancel, got %v", cancelPush)
	}
}

func TestPhoneHubHostEventsDeliveredWithoutHoldingConv(t *testing.T) {
	hub := New(Options{
		ZetaName: "zeta",
		Lookup: func(hostKey string, _ int) (conv.PhoneBinding, bool) {
			if hostKey == "hk-win" {
				return conv.PhoneBinding{
					ConvKey:   "c2",
					HostKey:   "hk-win",
					SessionID: "sess-win",
					Harness:   "agy",
					MessageID: "msg-42",
				}, true
			}
			return conv.PhoneBinding{}, false
		},
	})
	var mux core.Mux
	mux.Handle("phone.", hub)
	p, _, _ := startTestCore(t, &mux, time.Minute)

	provider := dialTestCore(t, p)
	provider.send(t, map[string]any{"id": "r1", "method": "phone.register", "tools": []any{}})
	provider.readMap(t)

	caller := dialTestCore(t, p)
	caller.send(t, map[string]any{
		"id":         "c1",
		"method":     "phone.call",
		"host":       "zeta/hk-win",
		"client_key": "cli-win",
		"message":    map[string]any{"jsonrpc": "2.0", "id": 1, "method": "tools/call", "params": map[string]any{"name": "screen"}},
	})
	callPush := provider.readMap(t)
	if callPush["type"] != "phone.call" || callPush["conv_key"] != "c2" || callPush["message_id"] != "msg-42" {
		t.Fatalf("expected phone.call with message_id msg-42, got %v", callPush)
	}
	if _, hasConv := callPush["conv"]; hasConv {
		t.Fatalf("provider does not hold conv, should omit conv field: %v", callPush)
	}
	provider.send(t, map[string]any{
		"id":         "rep1",
		"method":     "phone.reply",
		"request_id": callPush["request_id"],
		"response":   map[string]any{"jsonrpc": "2.0", "id": 1, "result": map[string]any{}},
	})
	provider.readMap(t)
	caller.readMap(t)

	hub.OnCancel(conv.PhoneHostEvent{
		ConvKey:   "c2",
		HostKey:   "hk-win",
		SessionID: "sess-win",
		Harness:   "agy",
		Holders:   map[int]string{999: "win-conv-1"},
	})
	cancelPush := provider.readMap(t)
	if cancelPush["type"] != "phone.cancel" || cancelPush["conv_key"] != "c2" {
		t.Fatalf("unexpected cancel push: %v", cancelPush)
	}
}

func assertToolsResp(t *testing.T, rep map[string]any, wantReg bool, wantTool, wantInstr string) {
	t.Helper()
	if ok, _ := rep["ok"].(bool); !ok {
		t.Fatalf("phone.tools failed: %v", rep)
	}
	res := rep["result"].(map[string]any)
	if gotReg, _ := res["registered"].(bool); gotReg != wantReg {
		t.Fatalf("registered = %v, want %v (full: %v)", gotReg, wantReg, res)
	}
	if gotInstr, _ := res["instructions"].(string); gotInstr != wantInstr {
		t.Fatalf("instructions = %q, want %q (full: %v)", gotInstr, wantInstr, res)
	}
	tools := res["tools"].([]any)
	if len(tools) != 1 || tools[0].(map[string]any)["name"] != wantTool {
		t.Fatalf("tools = %v, want single tool %q", tools, wantTool)
	}
}

func TestPhoneHubMultiDeviceRoutingAndOfflineCache(t *testing.T) {
	coreDir := t.TempDir()
	cachePath := CachePath(coreDir)
	hub := New(Options{ZetaName: "zeta", CachePath: cachePath})
	var mux core.Mux
	mux.Handle("phone.", hub)
	p, _, _ := startTestCore(t, &mux, time.Minute)

	devA := dialTestCore(t, p)
	devA.send(t, map[string]any{
		"id":           "ra",
		"method":       "phone.register",
		"tools":        []map[string]any{{"name": "tool_a"}},
		"instructions": "instr-a",
		"device":       "Phone A",
		"device_id":    "DevA-01",
	})
	if ok, _ := devA.readMap(t)["ok"].(bool); !ok {
		t.Fatal("register devA failed")
	}

	devB := dialTestCore(t, p)
	devB.send(t, map[string]any{
		"id":           "rb",
		"method":       "phone.register",
		"tools":        []map[string]any{{"name": "tool_b"}},
		"instructions": "instr-b",
		"device":       "Phone B",
		"device_id":    "DevB-02",
	})
	if ok, _ := devB.readMap(t)["ok"].(bool); !ok {
		t.Fatal("register devB failed")
	}

	caller := dialTestCore(t, p)

	// Online phone.tools with explicit device_id (case-insensitive via phonemcp.MemoryDeviceKey) and empty default.
	caller.send(t, map[string]any{"id": "ta", "method": "phone.tools", "device_id": "deva-01"})
	assertToolsResp(t, caller.readMap(t), true, "tool_a", "instr-a")

	caller.send(t, map[string]any{"id": "tb", "method": "phone.tools", "device_id": "DevB-02"})
	assertToolsResp(t, caller.readMap(t), true, "tool_b", "instr-b")

	caller.send(t, map[string]any{"id": "tdef", "method": "phone.tools"})
	assertToolsResp(t, caller.readMap(t), true, "tool_b", "instr-b")

	// phone.call with explicit device_id routes strictly to target device.
	caller.send(t, map[string]any{
		"id":        "ca",
		"method":    "phone.call",
		"device_id": "deva-01",
		"message":   map[string]any{"jsonrpc": "2.0", "id": 11, "method": "tools/call", "params": map[string]any{"name": "tool_a"}},
	})
	pushA := devA.readMap(t)
	if pushA["type"] != "phone.call" {
		t.Fatalf("expected phone.call on devA, got %v", pushA)
	}
	devA.send(t, map[string]any{
		"id":         "rpa",
		"method":     "phone.reply",
		"request_id": pushA["request_id"],
		"response":   map[string]any{"jsonrpc": "2.0", "id": 11, "result": map[string]any{"from": "devA"}},
	})
	devA.readMap(t)
	repA := caller.readMap(t)
	if got := repA["result"].(map[string]any)["response"].(map[string]any)["result"].(map[string]any)["from"]; got != "devA" {
		t.Fatalf("expected reply from devA, got %v", repA)
	}

	// Default empty device_id routes to active device (devB).
	caller.send(t, map[string]any{
		"id":      "cb",
		"method":  "phone.call",
		"message": map[string]any{"jsonrpc": "2.0", "id": 12, "method": "tools/call", "params": map[string]any{"name": "tool_b"}},
	})
	pushB := devB.readMap(t)
	if pushB["type"] != "phone.call" {
		t.Fatalf("expected phone.call on devB, got %v", pushB)
	}
	devB.send(t, map[string]any{
		"id":         "rpb",
		"method":     "phone.reply",
		"request_id": pushB["request_id"],
		"response":   map[string]any{"jsonrpc": "2.0", "id": 12, "result": map[string]any{"from": "devB"}},
	})
	devB.readMap(t)
	repB := caller.readMap(t)
	if got := repB["result"].(map[string]any)["response"].(map[string]any)["result"].(map[string]any)["from"]; got != "devB" {
		t.Fatalf("expected reply from devB, got %v", repB)
	}

	// phone.client_closed with device_id goes strictly to devA.
	caller.send(t, map[string]any{
		"id":         "cc-a",
		"method":     "phone.client_closed",
		"device_id":  "deva-01",
		"client_key": "ext-only-a",
	})
	caller.readMap(t)
	closedA := devA.readMap(t)
	if closedA["type"] != "phone.client_closed" || closedA["client_key"] != "ext-only-a" {
		t.Fatalf("expected phone.client_closed on devA, got %v", closedA)
	}

	// Disconnect devA: devA tools fall back to ReadCacheForDevice, devA call returns clear offline error, devB stays live.
	_ = devA.c.Close()
	for range 100 {
		hub.mu.Lock()
		_, still := hub.providers[phonemcp.MemoryDeviceKey("DevA-01")]
		hub.mu.Unlock()
		if !still {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}

	caller.send(t, map[string]any{"id": "ta-off", "method": "phone.tools", "device_id": "DevA-01"})
	assertToolsResp(t, caller.readMap(t), false, "tool_a", "instr-a")

	caller.send(t, map[string]any{
		"id":        "ca-off",
		"method":    "phone.call",
		"device_id": "DevA-01",
		"message":   map[string]any{"jsonrpc": "2.0", "id": 13, "method": "tools/call", "params": map[string]any{"name": "tool_a"}},
	})
	offRep := caller.readMap(t)
	if ok, _ := offRep["ok"].(bool); ok {
		t.Fatalf("expected error calling offline devA, got %v", offRep)
	}
	if errMsg, _ := offRep["error"].(string); !strings.Contains(errMsg, "DevA-01") {
		t.Fatalf("expected offline error mentioning DevA-01, got %q", errMsg)
	}

	caller.send(t, map[string]any{"id": "tb-still", "method": "phone.tools", "device_id": "DevB-02"})
	assertToolsResp(t, caller.readMap(t), true, "tool_b", "instr-b")

	// Disconnect devB: both offline; devA reads devA slot, devB reads devB slot, empty reads compat/last cache (devB).
	_ = devB.c.Close()
	for range 100 {
		if !hub.Registered() {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}

	caller.send(t, map[string]any{"id": "ta-off2", "method": "phone.tools", "device_id": "DevA-01"})
	assertToolsResp(t, caller.readMap(t), false, "tool_a", "instr-a")

	caller.send(t, map[string]any{"id": "tb-off2", "method": "phone.tools", "device_id": "DevB-02"})
	assertToolsResp(t, caller.readMap(t), false, "tool_b", "instr-b")

	caller.send(t, map[string]any{"id": "tdef-off", "method": "phone.tools"})
	assertToolsResp(t, caller.readMap(t), false, "tool_b", "instr-b")
}

func TestPhoneHubActiveFallbackAndMultiProviderCancel(t *testing.T) {
	hub := New(Options{ZetaName: "zeta"})
	var mux core.Mux
	mux.Handle("phone.", hub)
	p, _, _ := startTestCore(t, &mux, time.Minute)

	devA := dialTestCore(t, p)
	devA.send(t, map[string]any{"id": "ra", "method": "phone.register", "device_id": "devA", "tools": []map[string]any{{"name": "a"}}})
	devA.readMap(t)

	devB := dialTestCore(t, p)
	devB.send(t, map[string]any{"id": "rb", "method": "phone.register", "device_id": "devB", "tools": []map[string]any{{"name": "b"}}})
	devB.readMap(t)

	// One caller sends in-flight calls to BOTH devices, then disconnects -> both providers get phone.cancel.
	caller := dialTestCore(t, p)
	caller.send(t, map[string]any{
		"id":         "c-a",
		"method":     "phone.call",
		"device_id":  "devA",
		"client_key": "ext-dual",
		"message":    map[string]any{"jsonrpc": "2.0", "id": 1, "method": "tools/call", "params": map[string]any{"name": "a"}},
	})
	devA.readMap(t)
	caller.send(t, map[string]any{
		"id":         "c-b",
		"method":     "phone.call",
		"device_id":  "devB",
		"client_key": "ext-dual",
		"message":    map[string]any{"jsonrpc": "2.0", "id": 2, "method": "tools/call", "params": map[string]any{"name": "b"}},
	})
	devB.readMap(t)

	_ = caller.c.Close()
	cancelA := devA.readMap(t)
	cancelB := devB.readMap(t)
	if cancelA["type"] != "phone.cancel" || cancelA["client_key"] != "ext-dual" {
		t.Fatalf("devA expected phone.cancel, got %v", cancelA)
	}
	if cancelB["type"] != "phone.cancel" || cancelB["client_key"] != "ext-dual" {
		t.Fatalf("devB expected phone.cancel, got %v", cancelB)
	}

	// Disconnect active device devB -> activeDeviceID falls back to still-connected devA.
	devB.send(t, map[string]any{"id": "ub", "method": "phone.unregister"})
	devB.readMap(t)

	c2 := dialTestCore(t, p)
	c2.send(t, map[string]any{"id": "t-def", "method": "phone.tools"})
	assertToolsResp(t, c2.readMap(t), true, "a", "")

	c2.send(t, map[string]any{
		"id":      "c-def",
		"method":  "phone.call",
		"message": map[string]any{"jsonrpc": "2.0", "id": 3, "method": "tools/call", "params": map[string]any{"name": "a"}},
	})
	pushA := devA.readMap(t)
	if pushA["type"] != "phone.call" {
		t.Fatalf("expected fallback call on devA, got %v", pushA)
	}
	devA.send(t, map[string]any{
		"id":         "rp-a",
		"method":     "phone.reply",
		"request_id": pushA["request_id"],
		"response":   map[string]any{"jsonrpc": "2.0", "id": 3, "result": map[string]any{"ok": true}},
	})
	devA.readMap(t)
	if ok, _ := c2.readMap(t)["ok"].(bool); !ok {
		t.Fatal("expected fallback call reply ok")
	}
}

func TestPhoneHubInMemoryDisconnectSnapshotRetention(t *testing.T) {
	hub := New(Options{ZetaName: "zeta"})
	var mux core.Mux
	mux.Handle("phone.", hub)
	p, _, _ := startTestCore(t, &mux, time.Minute)

	devA := dialTestCore(t, p)
	devA.send(t, map[string]any{
		"id":           "ra",
		"method":       "phone.register",
		"tools":        []map[string]any{{"name": "tool_mem"}},
		"instructions": "instr-mem",
		"device":       "Mem Phone",
		"device_id":    "mem-01",
	})
	if ok, _ := devA.readMap(t)["ok"].(bool); !ok {
		t.Fatal("register failed")
	}
	_ = devA.c.Close()
	for range 100 {
		if !hub.Registered() {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if hub.Registered() {
		t.Fatal("expected Registered() == false after disconnect")
	}

	caller := dialTestCore(t, p)
	caller.send(t, map[string]any{"id": "t1", "method": "phone.tools", "device_id": "MEM-01"})
	assertToolsResp(t, caller.readMap(t), false, "tool_mem", "instr-mem")

	caller.send(t, map[string]any{"id": "t2", "method": "phone.tools"})
	assertToolsResp(t, caller.readMap(t), false, "tool_mem", "instr-mem")

	caller.send(t, map[string]any{
		"id":        "c1",
		"method":    "phone.call",
		"device_id": "mem-01",
		"message":   map[string]any{"jsonrpc": "2.0", "id": 1, "method": "tools/call", "params": map[string]any{"name": "tool_mem"}},
	})
	rep := caller.readMap(t)
	if ok, _ := rep["ok"].(bool); ok {
		t.Fatalf("expected offline error for handleCall after disconnect, got %v", rep)
	}
}

func TestPhoneHubDistinctPunctuationDeviceIDs(t *testing.T) {
	coreDir := t.TempDir()
	hub := New(Options{ZetaName: "zeta", CachePath: CachePath(coreDir)})
	var mux core.Mux
	mux.Handle("phone.", hub)
	p, _, _ := startTestCore(t, &mux, time.Minute)

	devDot := dialTestCore(t, p)
	devDot.send(t, map[string]any{
		"id":           "r1",
		"method":       "phone.register",
		"device_id":    "dev.1",
		"tools":        []map[string]any{{"name": "tool_dot"}},
		"instructions": "instr-dot",
	})
	if ok, _ := devDot.readMap(t)["ok"].(bool); !ok {
		t.Fatal("register dev.1 failed")
	}

	devPlain := dialTestCore(t, p)
	devPlain.send(t, map[string]any{
		"id":           "r2",
		"method":       "phone.register",
		"device_id":    "dev1",
		"tools":        []map[string]any{{"name": "tool_plain"}},
		"instructions": "instr-plain",
	})
	if ok, _ := devPlain.readMap(t)["ok"].(bool); !ok {
		t.Fatal("register dev1 failed")
	}

	caller := dialTestCore(t, p)
	caller.send(t, map[string]any{"id": "tdot", "method": "phone.tools", "device_id": "dev.1"})
	assertToolsResp(t, caller.readMap(t), true, "tool_dot", "instr-dot")

	caller.send(t, map[string]any{"id": "tplain", "method": "phone.tools", "device_id": "dev1"})
	assertToolsResp(t, caller.readMap(t), true, "tool_plain", "instr-plain")

	// Routing to dev.1 must not hit dev1.
	caller.send(t, map[string]any{
		"id":        "cdot",
		"method":    "phone.call",
		"device_id": "dev.1",
		"message":   map[string]any{"jsonrpc": "2.0", "id": 1, "method": "tools/call", "params": map[string]any{"name": "tool_dot"}},
	})
	pushDot := devDot.readMap(t)
	if pushDot["type"] != "phone.call" {
		t.Fatalf("expected phone.call on dev.1, got %v", pushDot)
	}
	devDot.send(t, map[string]any{
		"id":         "rpdot",
		"method":     "phone.reply",
		"request_id": pushDot["request_id"],
		"response":   map[string]any{"jsonrpc": "2.0", "id": 1, "result": map[string]any{"from": "dev.1"}},
	})
	devDot.readMap(t)
	rep := caller.readMap(t)
	if got := rep["result"].(map[string]any)["response"].(map[string]any)["result"].(map[string]any)["from"]; got != "dev.1" {
		t.Fatalf("expected reply from dev.1, got %v", rep)
	}

	// Disconnect dev.1: dev.1 retains its own snapshot while dev1 stays live.
	_ = devDot.c.Close()
	for range 100 {
		hub.mu.Lock()
		_, still := hub.providers[phonemcp.MemoryDeviceKey("dev.1")]
		hub.mu.Unlock()
		if !still {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	caller.send(t, map[string]any{"id": "tdot-off", "method": "phone.tools", "device_id": "dev.1"})
	assertToolsResp(t, caller.readMap(t), false, "tool_dot", "instr-dot")
	caller.send(t, map[string]any{"id": "tplain-live", "method": "phone.tools", "device_id": "dev1"})
	assertToolsResp(t, caller.readMap(t), true, "tool_plain", "instr-plain")
}

// --- 回归测试：C4 / C5 / S2-1 / C6 ---

func TestDispatchCallDrainingRecheckAfterWakeEnqueue(t *testing.T) {
	var hub *Hub
	var prov *testConn
	var wakeCfgCalled atomic.Bool

	hub = New(Options{
		ZetaName: "zeta",
		WakeConfig: func() WakeConfig {
			if wakeCfgCalled.CompareAndSwap(false, true) {
				// 模拟解锁读取唤醒配置期间：核心开始排空且提供端恰好上线。
				hub.mu.Lock()
				hub.draining = true
				hub.mu.Unlock()
			}
			return WakeConfig{Command: "echo wake", TimeoutSeconds: 5}
		},
	})
	var mux core.Mux
	mux.Handle("phone.", hub)
	p, _, _ := startTestCore(t, &mux, time.Minute)
	_ = prov

	waiter := &wakeWaiter{wantDeviceID: "d-wake"}
	hub.mu.Lock()
	hub.dispatchingWaiters[waiter] = struct{}{}
	hub.mu.Unlock()

	msg := json.RawMessage(`{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"screen"}}`)
	_, err := hub.dispatchCallForWaiter(nil, json.RawMessage(`"c1"`), "", "ck", "d-wake", msg, true, waiter)
	if err == nil || !strings.Contains(err.Error(), "核心正在退出") {
		t.Fatalf("expected draining abort error after tryEnqueueWake returns false, got err=%v", err)
	}
	hub.mu.Lock()
	_, stillWaiting := hub.dispatchingWaiters[waiter]
	hub.mu.Unlock()
	if stillWaiting {
		t.Fatal("waiter must be removed from dispatchingWaiters on draining abort")
	}
	_ = p
}

func TestDispatchCallDrainingRecheckAfterLookupSwitch(t *testing.T) {
	var hub *Hub
	var prov2 *testConn
	var calls atomic.Int32

	hub = New(Options{
		ZetaName: "zeta",
		Lookup: func(hostKey string, providerClient int) (conv.PhoneBinding, bool) {
			n := calls.Add(1)
			if n == 1 {
				// 在首次 lookup 期间切换提供端（触发重查分支）。
				prov2.send(t, map[string]any{
					"id":        "r2",
					"method":    "phone.register",
					"device_id": "d-sw",
					"tools":     []map[string]any{{"name": "screen"}},
				})
				if ok, _ := prov2.readMap(t)["ok"].(bool); !ok {
					t.Errorf("prov2 register failed")
				}
				return conv.PhoneBinding{ConvKey: "c1", HostKey: hostKey, SessionID: "s1", Harness: "agy"}, true
			}
			// 在第二次 lookup 返回前进入排空态。
			hub.mu.Lock()
			hub.draining = true
			hub.mu.Unlock()
			return conv.PhoneBinding{ConvKey: "c1", HostKey: hostKey, SessionID: "s1", Harness: "agy"}, true
		},
	})
	var mux core.Mux
	mux.Handle("phone.", hub)
	p, _, _ := startTestCore(t, &mux, time.Minute)

	prov1 := dialTestCore(t, p)
	prov1.send(t, map[string]any{
		"id":        "r1",
		"method":    "phone.register",
		"device_id": "d-sw",
		"tools":     []map[string]any{{"name": "screen"}},
	})
	if ok, _ := prov1.readMap(t)["ok"].(bool); !ok {
		t.Fatal("prov1 register failed")
	}
	prov2 = dialTestCore(t, p)

	waiter := &wakeWaiter{wantDeviceID: "d-sw"}
	hub.mu.Lock()
	hub.dispatchingWaiters[waiter] = struct{}{}
	hub.mu.Unlock()

	msg := json.RawMessage(`{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"screen"}}`)
	_, err := hub.dispatchCallForWaiter(nil, json.RawMessage(`"c1"`), "zeta/hk-sw", "ck", "d-sw", msg, false, waiter)
	if err == nil || !strings.Contains(err.Error(), "核心正在退出") {
		t.Fatalf("expected draining abort error after lookup relock, got err=%v", err)
	}
	hub.mu.Lock()
	_, stillWaiting := hub.dispatchingWaiters[waiter]
	hub.mu.Unlock()
	if stillWaiting {
		t.Fatal("waiter must be removed from dispatchingWaiters on draining abort")
	}
}

func TestExternalPendingCallSerializesCancelAndSend(t *testing.T) {
	hub := New(Options{ZetaName: "zeta"})
	var mux core.Mux
	mux.Handle("phone.", hub)
	p, _, _ := startTestCore(t, &mux, time.Minute)

	prov := dialTestCore(t, p)
	prov.send(t, map[string]any{
		"id":        "r1",
		"method":    "phone.register",
		"device_id": "d-c5",
		"tools":     []map[string]any{{"name": "screen"}},
	})
	if ok, _ := prov.readMap(t)["ok"].(bool); !ok {
		t.Fatal("register failed")
	}

	hub.mu.Lock()
	provClient := hub.resolveClientLocked("d-c5")
	if provClient == nil {
		hub.mu.Unlock()
		t.Fatal("provider client not registered")
	}
	// 子用例 1：OnCancel 遇到尚未发送（sent == false）的外部 pendingCall 时不得下发 phone.cancel{request_id}，且应置 canceled=true。
	call1 := &pendingCall{
		reqID:     "req-unsent-oncancel",
		caller:    &core.Client{},
		provider:  provClient,
		convKey:   "c-c5",
		hostKey:   "hk-c5",
		sessionID: "sess-c5",
	}
	hub.pending[call1.reqID] = call1
	hub.mu.Unlock()

	hub.OnCancel(conv.PhoneHostEvent{
		ConvKey:   "c-c5",
		HostKey:   "hk-c5",
		SessionID: "sess-c5",
		Harness:   "agy",
		Holders:   map[int]string{int(provClient.ID()): "conv-override"},
	})
	// 应仅收到会话级无 request_id 的 phone.cancel（S2-1），绝不得收到带 request_id=req-unsent-oncancel 的取消。
	msg := prov.readMap(t)
	if msg["type"] != "phone.cancel" {
		t.Fatalf("expected phone.cancel, got %v", msg)
	}
	if _, hasReq := msg["request_id"]; hasReq {
		t.Fatalf("unsent external pendingCall must not emit phone.cancel with request_id, got %v", msg)
	}
	call1.sendMu.Lock()
	canceled1 := call1.canceled
	call1.sendMu.Unlock()
	if !canceled1 {
		t.Fatal("OnCancel must mark unsent external pendingCall as canceled")
	}

	// 子用例 2：Gone 遇到尚未发送（sent == false）的外部 pendingCall 时不得下发 phone.cancel{request_id}，且应置 canceled=true。
	fakeCaller := &core.Client{}
	hub.mu.Lock()
	delete(hub.pending, call1.reqID)
	call2 := &pendingCall{
		reqID:    "req-unsent-gone",
		caller:   fakeCaller,
		provider: provClient,
		convKey:  "c-c5-gone",
	}
	hub.pending[call2.reqID] = call2
	hub.mu.Unlock()

	hub.Gone(fakeCaller)
	_ = prov.c.SetReadDeadline(time.Now().Add(120 * time.Millisecond))
	if stray, err := prov.br.ReadBytes('\n'); err == nil {
		t.Fatalf("unsent external pendingCall must not emit phone.cancel on Gone, got %s", stray)
	}
	call2.sendMu.Lock()
	canceled2 := call2.canceled
	call2.sendMu.Unlock()
	if !canceled2 {
		t.Fatal("Gone must mark unsent external pendingCall as canceled")
	}

	// 子用例 3：cancelIfSentWithConv 对 sent==true 只发送一次且支持 conv 覆盖。
	call3 := &pendingCall{
		reqID:    "req-sent-once",
		caller:   fakeCaller,
		provider: provClient,
		conv:     "conv-old",
		convKey:  "c-c5-sent",
		sent:     true,
	}
	if !call3.cancelIfSentWithConv("conv-new") {
		t.Fatal("expected first cancelIfSentWithConv to send")
	}
	if call3.cancelIfSentWithConv("conv-new") {
		t.Fatal("expected second cancelIfSentWithConv to be a no-op")
	}
	m3 := prov.readMap(t)
	if m3["type"] != "phone.cancel" || m3["request_id"] != "req-sent-once" || m3["conv"] != "conv-new" {
		t.Fatalf("unexpected cancelIfSentWithConv push: %v", m3)
	}
}

func TestOnCancelExternalPendingStillBroadcastsSessionCancel(t *testing.T) {
	hub := New(Options{
		ZetaName: "zeta",
		Lookup: func(hostKey string, providerClient int) (conv.PhoneBinding, bool) {
			if hostKey == "hk-s2" {
				return conv.PhoneBinding{
					ConvKey:   "c-s2",
					HostKey:   "hk-s2",
					SessionID: "sess-s2",
					Harness:   "agy",
				}, true
			}
			return conv.PhoneBinding{}, false
		},
	})
	var mux core.Mux
	mux.Handle("phone.", hub)
	p, _, _ := startTestCore(t, &mux, time.Minute)

	prov := dialTestCore(t, p)
	prov.send(t, map[string]any{
		"id":        "r1",
		"method":    "phone.register",
		"device_id": "d-s2",
		"tools":     []map[string]any{{"name": "screen"}},
	})
	if ok, _ := prov.readMap(t)["ok"].(bool); !ok {
		t.Fatal("register failed")
	}

	caller := dialTestCore(t, p)
	caller.send(t, map[string]any{
		"id":        "call-s2",
		"method":    "phone.call",
		"host":      "zeta/hk-s2",
		"device_id": "d-s2",
		"message":   map[string]any{"jsonrpc": "2.0", "id": 1, "method": "tools/call", "params": map[string]any{"name": "screen"}},
	})
	callPush := prov.readMap(t)
	reqID, _ := callPush["request_id"].(string)
	if callPush["type"] != "phone.call" || reqID == "" {
		t.Fatalf("expected phone.call, got %v", callPush)
	}

	hub.mu.Lock()
	provID := int(hub.resolveClientLocked("d-s2").ID())
	hub.mu.Unlock()

	hub.OnCancel(conv.PhoneHostEvent{
		ConvKey:   "c-s2",
		HostKey:   "hk-s2",
		SessionID: "sess-s2",
		Harness:   "agy",
		Holders:   map[int]string{provID: "conv-s2-holder"},
	})

	// 必须同时收到：1) 定向 phone.cancel{request_id}；2) 会话级无 request_id 的 phone.cancel。
	m1 := prov.readMap(t)
	m2 := prov.readMap(t)
	var sawDirected, sawSession bool
	for _, m := range []map[string]any{m1, m2} {
		if m["type"] != "phone.cancel" {
			t.Fatalf("expected phone.cancel, got %v", m)
		}
		if rid, has := m["request_id"]; has {
			if rid != reqID || m["conv"] != "conv-s2-holder" {
				t.Fatalf("unexpected directed cancel: %v", m)
			}
			sawDirected = true
		} else {
			if m["conv_key"] != "c-s2" || m["conv"] != "conv-s2-holder" {
				t.Fatalf("unexpected session cancel: %v", m)
			}
			sawSession = true
		}
	}
	if !sawDirected || !sawSession {
		t.Fatalf("must receive both directed and session cancel: sawDirected=%v sawSession=%v (%v, %v)", sawDirected, sawSession, m1, m2)
	}
}

func TestDispatchCallProviderSwitchBindingLossOrDeny(t *testing.T) {
	t.Run("binding lost", func(t *testing.T) {
		var prov2 *testConn
		var calls atomic.Int32
		hub := New(Options{
			ZetaName: "zeta",
			Lookup: func(hostKey string, providerClient int) (conv.PhoneBinding, bool) {
				if calls.Add(1) == 1 {
					prov2.send(t, map[string]any{"id": "r2", "method": "phone.register", "device_id": "d-c6", "tools": []map[string]any{{"name": "screen"}}})
					prov2.readMap(t)
					return conv.PhoneBinding{ConvKey: "c-orig", HostKey: hostKey, SessionID: "s1", Harness: "agy"}, true
				}
				return conv.PhoneBinding{}, false
			},
		})
		var mux core.Mux
		mux.Handle("phone.", hub)
		p, _, _ := startTestCore(t, &mux, time.Minute)
		prov1 := dialTestCore(t, p)
		prov1.send(t, map[string]any{"id": "r1", "method": "phone.register", "device_id": "d-c6", "tools": []map[string]any{{"name": "screen"}}})
		prov1.readMap(t)
		prov2 = dialTestCore(t, p)

		waiter := &wakeWaiter{wantDeviceID: "d-c6"}
		hub.mu.Lock()
		hub.dispatchingWaiters[waiter] = struct{}{}
		hub.mu.Unlock()
		msg := json.RawMessage(`{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"screen"}}`)
		_, err := hub.dispatchCallForWaiter(nil, json.RawMessage(`"c1"`), "zeta/hk-c6", "ck", "d-c6", msg, false, waiter)
		if err == nil || !strings.Contains(err.Error(), "所属对话已结束或切换") {
			t.Fatalf("expected binding-lost abort error, got err=%v", err)
		}
		hub.mu.Lock()
		_, stillWaiting := hub.dispatchingWaiters[waiter]
		hub.mu.Unlock()
		if stillWaiting {
			t.Fatal("waiter must be cleaned up on binding loss")
		}
	})

	t.Run("convKey switched", func(t *testing.T) {
		var prov2 *testConn
		var calls atomic.Int32
		hub := New(Options{
			ZetaName: "zeta",
			Lookup: func(hostKey string, providerClient int) (conv.PhoneBinding, bool) {
				if calls.Add(1) == 1 {
					prov2.send(t, map[string]any{"id": "r2", "method": "phone.register", "device_id": "d-c6", "tools": []map[string]any{{"name": "screen"}}})
					prov2.readMap(t)
					return conv.PhoneBinding{ConvKey: "c-orig", HostKey: hostKey, SessionID: "s1", Harness: "agy"}, true
				}
				return conv.PhoneBinding{ConvKey: "c-other", HostKey: hostKey, SessionID: "s2", Harness: "agy"}, true
			},
		})
		var mux core.Mux
		mux.Handle("phone.", hub)
		p, _, _ := startTestCore(t, &mux, time.Minute)
		prov1 := dialTestCore(t, p)
		prov1.send(t, map[string]any{"id": "r1", "method": "phone.register", "device_id": "d-c6", "tools": []map[string]any{{"name": "screen"}}})
		prov1.readMap(t)
		prov2 = dialTestCore(t, p)

		msg := json.RawMessage(`{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"screen"}}`)
		_, err := hub.dispatchCallForWaiter(nil, json.RawMessage(`"c1"`), "zeta/hk-c6", "ck", "d-c6", msg, false, nil)
		if err == nil || !strings.Contains(err.Error(), "所属对话已结束或切换") {
			t.Fatalf("expected conv-switched abort error, got err=%v", err)
		}
	})

	t.Run("updated binding denies tool", func(t *testing.T) {
		var prov2 *testConn
		var calls atomic.Int32
		hub := New(Options{
			ZetaName: "zeta",
			Lookup: func(hostKey string, providerClient int) (conv.PhoneBinding, bool) {
				if calls.Add(1) == 1 {
					prov2.send(t, map[string]any{"id": "r2", "method": "phone.register", "device_id": "d-c6", "tools": []map[string]any{{"name": "tap"}}})
					prov2.readMap(t)
					return conv.PhoneBinding{ConvKey: "c-orig", HostKey: hostKey, SessionID: "s1", Harness: "agy"}, true
				}
				return conv.PhoneBinding{
					ConvKey:   "c-orig",
					HostKey:   hostKey,
					SessionID: "s1",
					Harness:   "agy",
					Denied:    map[string]bool{"tap": true},
				}, true
			},
		})
		var mux core.Mux
		mux.Handle("phone.", hub)
		p, _, _ := startTestCore(t, &mux, time.Minute)
		prov1 := dialTestCore(t, p)
		prov1.send(t, map[string]any{"id": "r1", "method": "phone.register", "device_id": "d-c6", "tools": []map[string]any{{"name": "tap"}}})
		prov1.readMap(t)
		prov2 = dialTestCore(t, p)

		msg := json.RawMessage(`{"jsonrpc":"2.0","id":7,"method":"tools/call","params":{"name":"run_steps","arguments":{"steps":[{"op":"tap","x":1,"y":2}]}}}`)
		res, err := hub.dispatchCallForWaiter(nil, json.RawMessage(`"c1"`), "zeta/hk-c6", "ck", "d-c6", msg, false, nil)
		if err != nil {
			t.Fatalf("expected denied tool reply, got err=%v", err)
		}
		m, ok := res.(map[string]any)
		if !ok {
			t.Fatalf("expected map response, got %T %v", res, res)
		}
		raw, _ := m["response"].(json.RawMessage)
		if !strings.Contains(string(raw), "disabled during unattended runs") {
			t.Fatalf("expected deniedToolCallReply, got %s", raw)
		}
	})
}

func TestMainDisplayMutexBlocksExternalMainOpsAllowsBackgroundOps(t *testing.T) {
	hub := New(Options{ZetaName: "zeta"})
	var mux core.Mux
	mux.Handle("phone.", hub)
	p, _, _ := startTestCore(t, &mux, time.Minute)

	prov := dialTestCore(t, p)
	prov.send(t, map[string]any{
		"id":        "r1",
		"method":    "phone.register",
		"device_id": "d-main",
		"tools":     []map[string]any{{"name": "open_app"}, {"name": "screen"}, {"name": "show_to_user"}, {"name": "press_key"}, {"name": "run_steps"}, {"name": "tap"}},
	})
	prov.readMap(t)

	// 模拟另一会话正持有 d-main 物理主屏。
	slot := phonemcp.MemoryDeviceKey("d-main")
	hub.mu.Lock()
	hub.mainDisplayTasks[slot] = "task-other-session"
	hub.mu.Unlock()

	call := func(id int, name string, args map[string]any) (any, error) {
		msg, _ := json.Marshal(map[string]any{
			"jsonrpc": "2.0",
			"id":      id,
			"method":  "tools/call",
			"params":  map[string]any{"name": name, "arguments": args},
		})
		return hub.dispatchCallForWaiter(nil, json.RawMessage(`"c"`), "", "ext-other", "d-main", msg, false, nil)
	}

	// 1. 显式触及物理主屏的调用必须被拒绝。
	blocked := []struct {
		label string
		name  string
		args  map[string]any
	}{
		{"open_app main", "open_app", map[string]any{"package": "com.example", "display": "main"}},
		{"screen main uppercase", "screen", map[string]any{"display": " MAIN "}},
		{"show_to_user", "show_to_user", map[string]any{}},
		{"press_key wake", "press_key", map[string]any{"key": "wake"}},
		{"press_key notifications", "press_key", map[string]any{"key": "notifications"}},
		{"press_key quick_settings", "press_key", map[string]any{"key": "quick_settings"}},
		{"run_steps open_app main", "run_steps", map[string]any{"steps": []any{map[string]any{"op": "open_app", "display": "main"}}}},
		{"run_steps legacy action press_key global", "run_steps", map[string]any{"steps": []any{map[string]any{"action": "press_key", "key": "notifications"}}}},
		{"run_steps screen main", "run_steps", map[string]any{"steps": []any{map[string]any{"op": "screen", "display": "main"}}}},
		{"run_steps show_to_user", "run_steps", map[string]any{"steps": []any{map[string]any{"op": "show_to_user"}}}},
	}
	for i, tc := range blocked {
		res, err := call(100+i, tc.name, tc.args)
		if err != nil {
			t.Fatalf("%s: expected MCP error reply, got err=%v", tc.label, err)
		}
		m, ok := res.(map[string]any)
		if !ok {
			t.Fatalf("%s: expected immediate reply map, got %T %v", tc.label, res, res)
		}
		raw, _ := m["response"].(json.RawMessage)
		if !strings.Contains(string(raw), `"isError":true`) || !strings.Contains(string(raw), "物理主屏") {
			t.Fatalf("%s: expected main-display mutex rejection, got %s", tc.label, raw)
		}
	}

	// 2. 后台虚拟屏操作（display: "auto" 或未指定主屏）必须正常放行。
	allowed := []struct {
		label string
		name  string
		args  map[string]any
	}{
		{"open_app auto", "open_app", map[string]any{"package": "com.example", "display": "auto"}},
		{"screen default", "screen", map[string]any{}},
		{"press_key back", "press_key", map[string]any{"key": "back"}},
		{"tap background", "tap", map[string]any{"x": 10, "y": 20}},
		{"run_steps background", "run_steps", map[string]any{"steps": []any{map[string]any{"op": "press_key", "key": "home"}, map[string]any{"op": "open_app", "display": "auto"}}}},
	}
	for i, tc := range allowed {
		res, err := call(200+i, tc.name, tc.args)
		if err != nil {
			t.Fatalf("%s: unexpected error: %v", tc.label, err)
		}
		if res != core.Later {
			t.Fatalf("%s: expected core.Later (forwarded), got %T %v", tc.label, res, res)
		}
		// 消费推送给 provider 的 phone.call，保持连接干净。
		msg := prov.readMap(t)
		if msg["type"] != "phone.call" {
			t.Fatalf("%s: expected phone.call, got %v", tc.label, msg)
		}
		reqID := msg["request_id"].(string)
		hub.mu.Lock()
		hub.deletePendingLocked(reqID)
		hub.mu.Unlock()
	}
}
