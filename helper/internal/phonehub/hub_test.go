package phonehub

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"net"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/dzshzx/Zeta/helper/conv"
	"github.com/dzshzx/Zeta/helper/core"
)

type testConn struct {
	c  net.Conn
	br *bufio.Reader
}

func dialTestCore(t *testing.T, p core.Paths) *testConn {
	t.Helper()
	c, _, err := core.DialExisting(p)
	if err != nil {
		t.Fatalf("DialExisting: %v", err)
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

func (tc *testConn) readMap(t *testing.T) map[string]any {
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

func startTestCore(t *testing.T, h core.Handler, idle time.Duration) (core.Paths, context.CancelFunc, <-chan error) {
	t.Helper()
	dir := t.TempDir()
	t.Setenv(core.DirEnv, dir)
	p, err := core.Locate(dir, "zeta")
	if err != nil {
		t.Fatal(err)
	}
	srv, err := core.Listen(p, core.Info{Build: 1, Version: "test"})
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
	})
	rep := provider.readMap(t)
	if ok, _ := rep["ok"].(bool); !ok {
		t.Fatalf("register failed: %v", rep)
	}

	// 验证工具清单已原子写入文件
	cached, err := ReadCache(cachePath)
	if err != nil {
		t.Fatalf("ReadCache: %v", err)
	}
	if len(cached.Tools) != 1 || cached.Instructions != "Use phone tools carefully" {
		t.Fatalf("unexpected cache: %+v", cached)
	}

	// 发起 phone.call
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

	// 提供端回复 phone.reply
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

	// 定时回合：核心侧直接拦截，不发给提供端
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

	// 普通回合：撤销拒绝规则后正常透传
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

	// 提供端断连后在途调用必须立即报错结束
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
	provider.readMap(t) // phone.call

	_ = caller.c.Close()
	cancelPush := provider.readMap(t)
	if cancelPush["type"] != "phone.cancel" || cancelPush["client_key"] != "ext-cancel" {
		t.Fatalf("expected phone.cancel for ext-cancel, got %v", cancelPush)
	}
}

func TestPhoneHubHostEventsDeliveredWithoutHoldingConv(t *testing.T) {
	hub := New(Options{ZetaName: "zeta"})
	var mux core.Mux
	mux.Handle("phone.", hub)
	p, _, _ := startTestCore(t, &mux, time.Minute)

	provider := dialTestCore(t, p)
	provider.send(t, map[string]any{"id": "r1", "method": "phone.register", "tools": []any{}})
	provider.readMap(t)

	// 先通过一次成功的 phone.call 为 hk-win 登记手机工具使用，再验证未持有该对话时也能收到 reply_started。
	caller := dialTestCore(t, p)
	caller.send(t, map[string]any{
		"id":         "c1",
		"method":     "phone.call",
		"host":       "zeta/hk-win",
		"client_key": "cli-win",
		"message":    map[string]any{"jsonrpc": "2.0", "id": 1, "method": "tools/call", "params": map[string]any{"name": "screen"}},
	})
	callPush := provider.readMap(t)
	if callPush["type"] != "phone.call" {
		t.Fatalf("expected phone.call, got %v", callPush)
	}
	provider.send(t, map[string]any{
		"id":         "rep1",
		"method":     "phone.reply",
		"request_id": callPush["request_id"],
		"response":   map[string]any{"jsonrpc": "2.0", "id": 1, "result": map[string]any{}},
	})
	provider.readMap(t)
	caller.readMap(t)

	// 模拟 Windows 端持有对话（clientID=999），Android 提供端未持有该对话
	hub.OnReplyStarted(conv.PhoneHostEvent{
		ConvKey:   "c2",
		HostKey:   "hk-win",
		SessionID: "sess-win",
		Harness:   "claude",
		MessageID: "msg-42",
		Holders:   map[int]string{999: "win-conv-1"},
	})
	push := provider.readMap(t)
	if push["type"] != "phone.reply_started" || push["conv_key"] != "c2" || push["message_id"] != "msg-42" {
		t.Fatalf("unexpected reply_started push: %v", push)
	}
	if _, hasConv := push["conv"]; hasConv {
		t.Fatalf("provider does not hold conv, should omit conv field: %v", push)
	}

	hub.OnCancel(conv.PhoneHostEvent{
		ConvKey:   "c2",
		HostKey:   "hk-win",
		SessionID: "sess-win",
		Harness:   "claude",
		Holders:   map[int]string{999: "win-conv-1"},
	})
	cancelPush := provider.readMap(t)
	if cancelPush["type"] != "phone.cancel" || cancelPush["conv_key"] != "c2" {
		t.Fatalf("unexpected cancel push: %v", cancelPush)
	}
}

func TestPhoneHubReplyStartedGatedByUsedHostsAndHandover(t *testing.T) {
	var syncedHost string
	var syncedClients []string
	hub := New(Options{
		ZetaName: "zeta",
		SyncHostClients: func(hostKey string, clients []string) {
			syncedHost = hostKey
			syncedClients = append([]string(nil), clients...)
		},
	})
	var mux core.Mux
	mux.Handle("phone.", hub)
	p, _, _ := startTestCore(t, &mux, time.Minute)

	provider := dialTestCore(t, p)
	provider.send(t, map[string]any{"id": "r1", "method": "phone.register", "tools": []any{}})
	provider.readMap(t)

	// 未调用过手机工具的托管进程（含子代理）不转发 reply_started；用紧随其后的 OnCancel 作为栅栏断言。
	hub.OnReplyStarted(conv.PhoneHostEvent{ConvKey: "c1", HostKey: "hk-unused", MessageID: "m0"})
	hub.OnCancel(conv.PhoneHostEvent{ConvKey: "c1", HostKey: "hk-unused"})
	if msg := provider.readMap(t); msg["type"] != "phone.cancel" {
		t.Fatalf("expected unused host reply_started to be suppressed, got %v", msg)
	}

	// 同一 host 下分别用空 client_key 与具名 client_key 发起调用。
	caller := dialTestCore(t, p)
	for i, ck := range []string{"", "sub-1"} {
		caller.send(t, map[string]any{
			"id":         fmt.Sprintf("c%d", i),
			"method":     "phone.call",
			"host":       "zeta/hk-used",
			"client_key": ck,
			"message":    map[string]any{"jsonrpc": "2.0", "id": i + 1, "method": "tools/call", "params": map[string]any{"name": "screen"}},
		})
		cp := provider.readMap(t)
		provider.send(t, map[string]any{
			"id":         fmt.Sprintf("rep%d", i),
			"method":     "phone.reply",
			"request_id": cp["request_id"],
			"response":   map[string]any{"jsonrpc": "2.0", "id": i + 1, "result": map[string]any{}},
		})
		provider.readMap(t)
		caller.readMap(t)
	}
	if syncedHost != "hk-used" || len(syncedClients) != 2 {
		t.Fatalf("expected 2 synced clients for hk-used, got host=%q clients=%v", syncedHost, syncedClients)
	}

	// 关闭一个 client_key 后，仍保留另一个，reply_started 照常转发。
	caller.send(t, map[string]any{"id": "cl1", "method": "phone.client_closed", "host": "zeta/hk-used", "client_key": "sub-1"})
	caller.readMap(t)
	provider.readMap(t) // phone.client_closed

	hub.OnReplyStarted(conv.PhoneHostEvent{ConvKey: "c2", HostKey: "hk-used", MessageID: "m1"})
	if msg := provider.readMap(t); msg["type"] != "phone.reply_started" || msg["message_id"] != "m1" {
		t.Fatalf("expected reply_started while empty client_key still active, got %v", msg)
	}

	// 模拟 core.handover：新 Hub 通过 AdoptHosted 恢复剩余的空 client_key 登记。
	hub2 := New(Options{ZetaName: "zeta"})
	hub2.AdoptHosted([]conv.Hosted{{Key: "hk-used", PhoneClients: syncedClients}})
	var mux2 core.Mux
	mux2.Handle("phone.", hub2)
	p2, _, _ := startTestCore(t, &mux2, time.Minute)
	prov2 := dialTestCore(t, p2)
	prov2.send(t, map[string]any{"id": "r2", "method": "phone.register", "tools": []any{}})
	prov2.readMap(t)

	hub2.OnReplyStarted(conv.PhoneHostEvent{ConvKey: "c2", HostKey: "hk-used", MessageID: "m2"})
	if msg := prov2.readMap(t); msg["type"] != "phone.reply_started" || msg["message_id"] != "m2" {
		t.Fatalf("expected reply_started after AdoptHosted handover, got %v", msg)
	}

	// 托管进程退出后清理登记，不再转发。
	hub2.OnHostExited("hk-used")
	hub2.OnReplyStarted(conv.PhoneHostEvent{ConvKey: "c2", HostKey: "hk-used", MessageID: "m3"})
	hub2.OnCancel(conv.PhoneHostEvent{ConvKey: "c2", HostKey: "hk-used"})
	if msg := prov2.readMap(t); msg["type"] != "phone.cancel" {
		t.Fatalf("expected reply_started suppressed after OnHostExited, got %v", msg)
	}

	// 原 Hub 关掉最后一个空 client_key 后同样停止转发。
	caller.send(t, map[string]any{"id": "cl2", "method": "phone.client_closed", "host": "zeta/hk-used", "client_key": ""})
	caller.readMap(t)
	provider.readMap(t) // phone.client_closed
	hub.OnReplyStarted(conv.PhoneHostEvent{ConvKey: "c2", HostKey: "hk-used", MessageID: "m4"})
	hub.OnCancel(conv.PhoneHostEvent{ConvKey: "c2", HostKey: "hk-used"})
	if msg := provider.readMap(t); msg["type"] != "phone.cancel" {
		t.Fatalf("expected reply_started suppressed after all clients closed, got %v", msg)
	}
}
