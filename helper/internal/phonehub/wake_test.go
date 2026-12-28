package phonehub

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/dzshzx/Zeta/helper/conv"
	"github.com/dzshzx/Zeta/helper/core"
)

func TestPhoneHubWakeDisabledFailsFast(t *testing.T) {
	hub := New(Options{
		ZetaName:  "zeta",
		ConfigDir: t.TempDir(), // 目录里没有 phone-wake.json
	})
	var mux core.Mux
	mux.Handle("phone.", hub)
	p, _, _ := startTestCore(t, &mux, time.Minute)

	caller := dialTestCore(t, p)
	start := time.Now()
	caller.send(t, map[string]any{
		"id":        "c1",
		"method":    "phone.call",
		"device_id": "dev-off",
		"message":   map[string]any{"jsonrpc": "2.0", "id": 1, "method": "tools/call", "params": map[string]any{"name": "screen"}},
	})
	rep := caller.readMap(t)
	if ok, _ := rep["ok"].(bool); ok {
		t.Fatalf("未配唤醒命令时应立即报错，实际=%v", rep)
	}
	if took := time.Since(start); took > time.Second {
		t.Fatalf("未配唤醒命令应零等待失败，实际耗时=%v", took)
	}
	if errMsg, _ := rep["error"].(string); !strings.Contains(errMsg, "dev-off") {
		t.Fatalf("报错应包含设备 ID，实际=%q", errMsg)
	}
}

func TestPhoneHubWakeSingleFlightAndForwardOnRegister(t *testing.T) {
	var wakeCalls atomic.Int32
	var gotMu sync.Mutex
	var gotCmd string
	var gotEnv []string
	wakeStarted := make(chan struct{}, 4)

	hub := New(Options{
		ZetaName: "zeta-dev",
		WakeConfig: func() WakeConfig {
			return WakeConfig{Command: "echo wake", TimeoutSeconds: 10}
		},
		WakeRunner: func(_ context.Context, cmd string, env []string) error {
			wakeCalls.Add(1)
			gotMu.Lock()
			gotCmd = cmd
			gotEnv = slices.Clone(env)
			gotMu.Unlock()
			wakeStarted <- struct{}{}
			return nil // 秒返回，验证注册前后续并发调用依然单飞去重
		},
	})
	var mux core.Mux
	mux.Handle("phone.", hub)
	p, _, _ := startTestCore(t, &mux, time.Minute)

	caller1 := dialTestCore(t, p)
	caller2 := dialTestCore(t, p)

	caller1.send(t, map[string]any{
		"id":        "c1",
		"method":    "phone.call",
		"device_id": "Phone-A",
		"message":   map[string]any{"jsonrpc": "2.0", "id": 1, "method": "tools/call", "params": map[string]any{"name": "screen"}},
	})
	<-wakeStarted

	// 第二个调用（大小写不同但同 phonemcp.MemoryDeviceKey）必须复用同一次唤醒。
	caller2.send(t, map[string]any{
		"id":        "c2",
		"method":    "phone.call",
		"device_id": "phone-a",
		"message":   map[string]any{"jsonrpc": "2.0", "id": 2, "method": "tools/call", "params": map[string]any{"name": "tap"}},
	})
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		hub.mu.Lock()
		n := len(hub.waiters)
		hub.mu.Unlock()
		if n == 2 {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}
	if hub.Idle() {
		t.Fatal("有唤醒等待者时 Idle() 必须为 false")
	}
	if got := wakeCalls.Load(); got != 1 {
		t.Fatalf("同一设备并发调用应只触发一次唤醒，实际=%d", got)
	}
	gotMu.Lock()
	cmd, env := gotCmd, gotEnv
	gotMu.Unlock()
	if cmd != "echo wake" {
		t.Fatalf("wake cmd = %q, want %q", cmd, "echo wake")
	}
	if !slices.Contains(env, "ZETA_PHONE_DEVICE_ID=Phone-A") || !slices.Contains(env, "ZETA_NAME=zeta-dev") {
		t.Fatalf("env 缺少 ZETA_PHONE_DEVICE_ID 或 ZETA_NAME: %v", env)
	}

	// 不匹配的手机先注册：不应唤醒 phone-a 的等待者。
	other := dialTestCore(t, p)
	other.send(t, map[string]any{"id": "ro", "method": "phone.register", "device_id": "phone-b", "tools": []any{}})
	other.readMap(t)
	hub.mu.Lock()
	stillWaiting := len(hub.waiters)
	hub.mu.Unlock()
	if stillWaiting != 2 {
		t.Fatalf("其他设备注册不得提前消费 phone-a 的等待者，实际剩余=%d", stillWaiting)
	}

	// 匹配手机注册上来：两个等待者应无缝转发并收到各自回复。
	prov := dialTestCore(t, p)
	prov.send(t, map[string]any{"id": "rp", "method": "phone.register", "device_id": "Phone-A", "tools": []any{}})
	if ok, _ := prov.readMap(t)["ok"].(bool); !ok {
		t.Fatal("register Phone-A failed")
	}

	pushes := make([]map[string]any, 0, 2)
	for len(pushes) < 2 {
		msg := prov.readMap(t)
		if msg["type"] != "phone.call" {
			t.Fatalf("期望 phone.call 转发，实际=%v", msg)
		}
		pushes = append(pushes, msg)
	}
	for _, push := range pushes {
		var msg struct {
			ID int `json:"id"`
		}
		b, _ := json.Marshal(push["message"])
		_ = json.Unmarshal(b, &msg)
		prov.send(t, map[string]any{
			"id":         "reply-" + push["request_id"].(string),
			"method":     "phone.reply",
			"request_id": push["request_id"],
			"response":   map[string]any{"jsonrpc": "2.0", "id": msg.ID, "result": map[string]any{"ok": true}},
		})
	}
	for range 2 {
		rep := prov.readMap(t)
		if ok, _ := rep["ok"].(bool); !ok {
			t.Fatalf("phone.reply 失败: %v", rep)
		}
	}

	rep1 := caller1.readMap(t)
	rep2 := caller2.readMap(t)
	if ok, _ := rep1["ok"].(bool); !ok {
		t.Fatalf("caller1 应成功收到回复，实际=%v", rep1)
	}
	if ok, _ := rep2["ok"].(bool); !ok {
		t.Fatalf("caller2 应成功收到回复，实际=%v", rep2)
	}
	if !hub.Idle() {
		t.Fatal("转发完成后 Idle() 应回到 true")
	}
}

func TestPhoneHubWakeWildcardMatchesAnyRegisterAndChecksUnattendedRules(t *testing.T) {
	var denyOnWake atomic.Bool
	hub := New(Options{
		ZetaName: "zeta",
		Lookup: func(hostKey string, _ int) (conv.PhoneBinding, bool) {
			b := conv.PhoneBinding{ConvKey: "c1", HostKey: hostKey}
			if denyOnWake.Load() {
				b.Denied = map[string]bool{"dangerous_tool": true}
			}
			return b, true
		},
		WakeConfig: func() WakeConfig {
			return WakeConfig{Command: "wake", TimeoutSeconds: 10}
		},
		WakeRunner: func(_ context.Context, _ string, _ []string) error {
			denyOnWake.Store(true)
			return nil
		},
	})
	var mux core.Mux
	mux.Handle("phone.", hub)
	p, _, _ := startTestCore(t, &mux, time.Minute)

	caller := dialTestCore(t, p)
	caller.send(t, map[string]any{
		"id":      "c1",
		"method":  "phone.call",
		"host":    "zeta/hk-1",
		"message": map[string]any{"jsonrpc": "2.0", "id": 9, "method": "tools/call", "params": map[string]any{"name": "dangerous_tool"}},
	})
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		hub.mu.Lock()
		n := len(hub.waiters)
		hub.mu.Unlock()
		if n == 1 {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}

	prov := dialTestCore(t, p)
	prov.send(t, map[string]any{"id": "r1", "method": "phone.register", "device_id": "any-dev", "tools": []any{}})
	prov.readMap(t)

	rep := caller.readMap(t)
	if ok, _ := rep["ok"].(bool); !ok {
		t.Fatalf("期望等待后仍由 unattendedRules 拦截并返回 isError，实际=%v", rep)
	}
	b, _ := json.Marshal(rep)
	if !strings.Contains(string(b), `"isError":true`) || !strings.Contains(string(b), "dangerous_tool") {
		t.Fatalf("期望被拒绝响应，实际=%s", b)
	}
}

func TestPhoneHubWakeCommandFailureReturnsImmediately(t *testing.T) {
	hub := New(Options{
		ZetaName: "zeta",
		WakeConfig: func() WakeConfig {
			return WakeConfig{Command: "fail-now", TimeoutSeconds: 30}
		},
		WakeRunner: func(_ context.Context, _ string, _ []string) error {
			return errors.New("push gateway down")
		},
	})
	var mux core.Mux
	mux.Handle("phone.", hub)
	p, _, _ := startTestCore(t, &mux, time.Minute)

	caller := dialTestCore(t, p)
	start := time.Now()
	caller.send(t, map[string]any{
		"id":      "c1",
		"method":  "phone.call",
		"message": map[string]any{"jsonrpc": "2.0", "id": 1, "method": "tools/call", "params": map[string]any{"name": "screen"}},
	})
	rep := caller.readMap(t)
	if ok, _ := rep["ok"].(bool); ok {
		t.Fatalf("唤醒失败应返回错误，实际=%v", rep)
	}
	if took := time.Since(start); took > 2*time.Second {
		t.Fatalf("唤醒命令失败应立即返回，不应等待超时，实际耗时=%v", took)
	}
	if errMsg, _ := rep["error"].(string); !strings.Contains(errMsg, "push gateway down") {
		t.Fatalf("错误应包含唤醒命令失败原因，实际=%q", errMsg)
	}
	if !hub.Idle() {
		t.Fatal("唤醒失败后 Idle() 应回到 true")
	}
}

func TestPhoneHubWakeTimeoutAndCallerGoneCleanup(t *testing.T) {
	canceled := make(chan struct{}, 1)
	hub := New(Options{
		ZetaName: "zeta",
		WakeConfig: func() WakeConfig {
			return WakeConfig{Command: "slow", TimeoutSeconds: 10}
		},
		WakeRunner: func(ctx context.Context, _ string, _ []string) error {
			<-ctx.Done()
			canceled <- struct{}{}
			return ctx.Err()
		},
	})
	hub.wakeTimeoutOverride = 120 * time.Millisecond
	var mux core.Mux
	mux.Handle("phone.", hub)
	p, _, _ := startTestCore(t, &mux, time.Minute)

	// 场景 1：超时报错并清理 flight/waiters。
	caller1 := dialTestCore(t, p)
	caller1.send(t, map[string]any{
		"id":        "c1",
		"method":    "phone.call",
		"device_id": "dev-timeout",
		"message":   map[string]any{"jsonrpc": "2.0", "id": 1, "method": "tools/call", "params": map[string]any{"name": "screen"}},
	})
	rep := caller1.readMap(t)
	if ok, _ := rep["ok"].(bool); ok {
		t.Fatalf("等待超时应报错，实际=%v", rep)
	}
	if errMsg, _ := rep["error"].(string); !strings.Contains(errMsg, "超时") {
		t.Fatalf("报错应说明超时，实际=%q", errMsg)
	}
	select {
	case <-canceled:
	case <-time.After(2 * time.Second):
		t.Fatal("超时后应取消唤醒命令上下文")
	}
	if !hub.Idle() {
		t.Fatal("超时后 Idle() 应为 true")
	}

	// 场景 2：调用方中途 Gone() 清理不泄漏且取消唤醒。
	hub.wakeTimeoutOverride = 5 * time.Second
	caller2 := dialTestCore(t, p)
	caller2.send(t, map[string]any{
		"id":        "c2",
		"method":    "phone.call",
		"device_id": "dev-gone",
		"message":   map[string]any{"jsonrpc": "2.0", "id": 2, "method": "tools/call", "params": map[string]any{"name": "screen"}},
	})
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		hub.mu.Lock()
		n := len(hub.waiters)
		hub.mu.Unlock()
		if n == 1 {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}
	_ = caller2.c.Close()
	select {
	case <-canceled:
	case <-time.After(2 * time.Second):
		t.Fatal("调用方断开后应取消孤立的唤醒命令上下文")
	}
	deadline = time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if hub.Idle() {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}
	if !hub.Idle() {
		t.Fatal("调用方 Gone 后 waiters 未清理，Idle() 仍为 false")
	}
}

func TestPhoneHubWakeConfigFileAndEnvOverride(t *testing.T) {
	dir := t.TempDir()
	h := New(Options{ZetaName: "zeta", ConfigDir: dir})

	// 文件缺失：静默返回空配置。
	if cfg := h.loadWakeConfig(); cfg.Command != "" {
		t.Fatalf("缺失文件应返回空命令，实际=%+v", cfg)
	}

	// 非法 JSON：返回空配置。
	cfgPath := filepath.Join(dir, WakeConfigFileName)
	if err := os.WriteFile(cfgPath, []byte("{bad"), 0o600); err != nil {
		t.Fatal(err)
	}
	if cfg := h.loadWakeConfig(); cfg.Command != "" {
		t.Fatalf("非法 JSON 应返回空命令，实际=%+v", cfg)
	}

	// 合法文件与超时钳位。
	if err := os.WriteFile(cfgPath, []byte(`{"command":"file-cmd","timeout_seconds":2}`), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg := h.loadWakeConfig()
	if cfg.Command != "file-cmd" || cfg.timeout() != 5*time.Second {
		t.Fatalf("文件读取或下限钳位错误: cfg=%+v timeout=%v", cfg, cfg.timeout())
	}

	// 环境变量覆盖并测试上限钳位。
	t.Setenv("ZETA_PHONE_WAKE_CMD", "env-cmd")
	t.Setenv("ZETA_PHONE_WAKE_TIMEOUT_SECONDS", "120")
	cfg = h.loadWakeConfig()
	if cfg.Command != "env-cmd" || cfg.timeout() != 60*time.Second {
		t.Fatalf("环境变量覆盖或上限钳位错误: cfg=%+v timeout=%v", cfg, cfg.timeout())
	}

	// 默认超时 20s。
	if got := (WakeConfig{Command: "x"}).timeout(); got != 20*time.Second {
		t.Fatalf("默认超时 = %v, want 20s", got)
	}
}

func TestPhoneHubGoneCancelsDispatchingWaiter(t *testing.T) {
	lookupEntered := make(chan struct{}, 1)
	releaseLookup := make(chan struct{})
	var closeOnce sync.Once
	unblock := func() { closeOnce.Do(func() { close(releaseLookup) }) }
	t.Cleanup(unblock)

	var blockLookup atomic.Bool
	hub := New(Options{
		ZetaName: "zeta",
		Lookup: func(string, int) (conv.PhoneBinding, bool) {
			if blockLookup.Load() {
				select {
				case lookupEntered <- struct{}{}:
				default:
				}
				<-releaseLookup
			}
			return conv.PhoneBinding{}, false
		},
	})
	var mux core.Mux
	mux.Handle("phone.", hub)
	p, _, _ := startTestCore(t, &mux, time.Minute)

	caller := dialTestCore(t, p)
	prov := dialTestCore(t, p)
	hub.wakeConfigFn = func() WakeConfig { return WakeConfig{Command: "noop", TimeoutSeconds: 10} }
	hub.wakeRunner = func(context.Context, string, []string) error { return nil }

	caller.send(t, map[string]any{
		"id":        "call-race",
		"method":    "phone.call",
		"device_id": "dev-race",
		"host":      "zeta/hk-1",
		"message":   json.RawMessage(`{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"screen"}}`),
	})
	deadline := time.Now().Add(2 * time.Second)
	var callerClient *core.Client
	for time.Now().Before(deadline) {
		hub.mu.Lock()
		if len(hub.waiters) == 1 {
			callerClient = hub.waiters[0].caller
			hub.mu.Unlock()
			break
		}
		hub.mu.Unlock()
		time.Sleep(5 * time.Millisecond)
	}
	if callerClient == nil {
		t.Fatal("waiter 未进入队列")
	}

	// 提供端注册：弹出 waiter 进入 dispatchWaitersAsync，并在 Lookup 处暂停。
	blockLookup.Store(true)
	prov.send(t, map[string]any{
		"id":        "reg2",
		"method":    "phone.register",
		"device_id": "dev-race",
		"tools":     []any{},
	})
	_ = prov.readMap(t)

	select {
	case <-lookupEntered:
	case <-time.After(2 * time.Second):
		t.Fatal("dispatchWaitersAsync 未进入 Lookup")
	}

	// 在 waiter 已弹出但尚未写入 pending 的窗口内触发 Gone(caller)。
	hub.Gone(callerClient)
	unblock()

	deadline = time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if hub.Idle() {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}
	if !hub.Idle() {
		t.Fatal("Gone 取消的在途 waiter 泄漏，Idle() 仍为 false")
	}
	hub.mu.Lock()
	pendingN := len(hub.pending)
	hub.mu.Unlock()
	if pendingN != 0 {
		t.Fatalf("已取消的 waiter 不应写入 pending，实际=%d", pendingN)
	}
}

func TestPhoneHubDispatchingTransfersToPendingAtomically(t *testing.T) {
	secondEntered := make(chan struct{}, 1)
	releaseSecond := make(chan struct{})
	var closeOnce sync.Once
	unblock := func() { closeOnce.Do(func() { close(releaseSecond) }) }
	t.Cleanup(unblock)

	var blockSecond atomic.Bool
	hub := New(Options{
		ZetaName: "zeta",
		Lookup: func(hostKey string, _ int) (conv.PhoneBinding, bool) {
			if blockSecond.Load() && hostKey == "hk-second" {
				select {
				case secondEntered <- struct{}{}:
				default:
				}
				<-releaseSecond
			}
			return conv.PhoneBinding{}, false
		},
		WakeConfig: func() WakeConfig {
			return WakeConfig{Command: "noop", TimeoutSeconds: 10}
		},
		WakeRunner: func(context.Context, string, []string) error { return nil },
	})
	var mux core.Mux
	mux.Handle("phone.", hub)
	p, _, _ := startTestCore(t, &mux, time.Minute)

	caller1 := dialTestCore(t, p)
	caller2 := dialTestCore(t, p)

	caller1.send(t, map[string]any{
		"id":        "c1",
		"method":    "phone.call",
		"device_id": "Phone-A",
		"message":   map[string]any{"jsonrpc": "2.0", "id": 1, "method": "tools/call", "params": map[string]any{"name": "screen"}},
	})
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		hub.mu.Lock()
		n := len(hub.waiters)
		hub.mu.Unlock()
		if n == 1 {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}
	caller2.send(t, map[string]any{
		"id":        "c2",
		"method":    "phone.call",
		"device_id": "Phone-A",
		"host":      "zeta/hk-second",
		"message":   map[string]any{"jsonrpc": "2.0", "id": 2, "method": "tools/call", "params": map[string]any{"name": "tap"}},
	})
	deadline = time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		hub.mu.Lock()
		n := len(hub.waiters)
		hub.mu.Unlock()
		if n == 2 {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}
	hub.mu.Lock()
	enqueued := len(hub.waiters)
	hub.mu.Unlock()
	if enqueued != 2 {
		t.Fatalf("期望两条 waiter 均入队，实际=%d", enqueued)
	}

	blockSecond.Store(true)
	prov := dialTestCore(t, p)
	prov.send(t, map[string]any{"id": "rp", "method": "phone.register", "device_id": "Phone-A", "tools": []any{}})
	if ok, _ := prov.readMap(t)["ok"].(bool); !ok {
		t.Fatal("register Phone-A failed")
	}

	push1 := prov.readMap(t)
	if push1["type"] != "phone.call" {
		t.Fatalf("期望第一条 phone.call 转发，实际=%v", push1)
	}
	select {
	case <-secondEntered:
	case <-time.After(2 * time.Second):
		t.Fatal("第二条 waiter 未进入 Lookup")
	}

	// 第一条 waiter 已原子移交至 pending，dispatching 必须只剩尚未移交的第二条（1 而非 2）。
	hub.mu.Lock()
	gotDispatching := hub.dispatching
	gotPending := len(hub.pending)
	hub.mu.Unlock()
	if gotDispatching != 1 || gotPending != 1 {
		t.Fatalf("第一条移交后 dispatching=%d pending=%d, want 1, 1", gotDispatching, gotPending)
	}

	unblock()
	push2 := prov.readMap(t)
	if push2["type"] != "phone.call" {
		t.Fatalf("期望第二条 phone.call 转发，实际=%v", push2)
	}
	// 第二条也已推给提供端，此时在提供端回包前 dispatching 必须已归零，确保回包完成后 Idle() 无竞态。
	hub.mu.Lock()
	gotDispatching = hub.dispatching
	gotPending = len(hub.pending)
	hub.mu.Unlock()
	if gotDispatching != 0 || gotPending != 2 {
		t.Fatalf("第二条移交后 dispatching=%d pending=%d, want 0, 2", gotDispatching, gotPending)
	}

	for i, push := range []map[string]any{push1, push2} {
		prov.send(t, map[string]any{
			"id":         "reply-" + push["request_id"].(string),
			"method":     "phone.reply",
			"request_id": push["request_id"],
			"response":   map[string]any{"jsonrpc": "2.0", "id": i + 1, "result": map[string]any{"ok": true}},
		})
		if ok, _ := prov.readMap(t)["ok"].(bool); !ok {
			t.Fatal("phone.reply failed")
		}
	}
	if ok, _ := caller1.readMap(t)["ok"].(bool); !ok {
		t.Fatal("caller1 reply failed")
	}
	if ok, _ := caller2.readMap(t)["ok"].(bool); !ok {
		t.Fatal("caller2 reply failed")
	}
	if !hub.Idle() {
		t.Fatal("两条转发均完成回包后 Idle() 必须立即为 true")
	}
}
