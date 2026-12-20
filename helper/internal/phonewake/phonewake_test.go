package phonewake

import (
	"bytes"
	"context"
	"errors"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/dzshzx/Zeta/helper/internal/fsutil"
	"github.com/dzshzx/Zeta/helper/internal/phonemcp"
)

var testToken = strings.Repeat("a", 32)

func waitUntil(t *testing.T, timeout time.Duration, desc string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		if cond() {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for %s", desc)
}

func TestHubAndAgentAuthWakeAndReconnect(t *testing.T) {
	hub, err := StartHub(HubOptions{
		ListenAddr:  "127.0.0.1:0",
		ControlAddr: "127.0.0.1:0",
		Token:       testToken,
		Heartbeat:   40 * time.Millisecond,
	})
	if err != nil {
		t.Fatal(err)
	}
	defer hub.Close()

	var wakeMu sync.Mutex
	var wokePkg string
	var wokeDur int
	var wakeCount atomic.Int32

	ctx, cancel := context.WithCancel(context.Background())
	agentDone := make(chan error, 1)
	go func() {
		agentDone <- RunAgent(ctx, AgentOptions{
			ServerAddr: hub.ListenAddr(),
			Token:      testToken,
			DeviceID:   "Phone-A1",
			Package:    "com.dzshzx.zeta",
			Heartbeat:  40 * time.Millisecond,
			MinBackoff: 10 * time.Millisecond,
			MaxBackoff: 50 * time.Millisecond,
			Wake: func(_ context.Context, pkg string, durationSec int) error {
				wakeMu.Lock()
				wokePkg = pkg
				wokeDur = durationSec
				wakeMu.Unlock()
				wakeCount.Add(1)
				return nil
			},
		})
	}()
	defer func() {
		cancel()
		<-agentDone
	}()

	waitUntil(t, 2*time.Second, "agent connected", func() bool {
		return len(hub.ConnectedDevices()) == 1
	})

	// 通过回环控制口按 device_id（大小写不敏感）唤醒。
	wokeID, err := SendWake(context.Background(), hub.ControlAddr(), testToken, "phone-a1", 180)
	if err != nil {
		t.Fatalf("SendWake failed: %v", err)
	}
	if wokeID != "Phone-A1" {
		t.Fatalf("wokeID = %q, want Phone-A1", wokeID)
	}
	wakeMu.Lock()
	gotPkg, gotDur := wokePkg, wokeDur
	wakeMu.Unlock()
	if gotPkg != "com.dzshzx.zeta" || gotDur != 180 {
		t.Fatalf("wake args = (%q, %d), want (com.dzshzx.zeta, 180)", gotPkg, gotDur)
	}

	// 等几个心跳周期，验证 PING/PONG 保持连接存活，并支持通配唤醒。
	time.Sleep(130 * time.Millisecond)
	if _, err := SendWake(context.Background(), hub.ControlAddr(), testToken, "", 0); err != nil {
		t.Fatalf("wildcard SendWake after heartbeat failed: %v", err)
	}
	if got := wakeCount.Load(); got != 2 {
		t.Fatalf("wakeCount = %d, want 2", got)
	}
	wakeMu.Lock()
	gotDur = wokeDur
	wakeMu.Unlock()
	if gotDur != DefaultWakeDurationSec {
		t.Fatalf("default duration = %d, want %d", gotDur, DefaultWakeDurationSec)
	}
}

func TestHubRejectsBadAuthAndNonLoopbackControl(t *testing.T) {
	if _, err := StartHub(HubOptions{
		ListenAddr:  "127.0.0.1:0",
		ControlAddr: "0.0.0.0:19877",
		Token:       testToken,
	}); err == nil {
		t.Fatal("expected error for non-loopback control address")
	}

	hub, err := StartHub(HubOptions{
		ListenAddr:  "127.0.0.1:0",
		ControlAddr: "127.0.0.1:0",
		Token:       testToken,
	})
	if err != nil {
		t.Fatal(err)
	}
	defer hub.Close()

	// 错误 token 的 agent 应被拒绝，不进入 ConnectedDevices。
	ctx, cancel := context.WithTimeout(context.Background(), 150*time.Millisecond)
	defer cancel()
	_ = RunAgent(ctx, AgentOptions{
		ServerAddr: hub.ListenAddr(),
		Token:      strings.Repeat("b", 32),
		DeviceID:   "bad-dev",
		Package:    "com.dzshzx.zeta",
		MinBackoff: 50 * time.Millisecond,
		MaxBackoff: 50 * time.Millisecond,
		Wake:       func(context.Context, string, int) error { return nil },
	})
	if devs := hub.ConnectedDevices(); len(devs) != 0 {
		t.Fatalf("bad auth should not register device, got %v", devs)
	}

	// 错误 Bearer token 调用控制口 /wake 应返回 401。
	req, _ := http.NewRequest(http.MethodPost, "http://"+hub.ControlAddr()+"/wake", bytes.NewReader([]byte(`{}`)))
	req.Header.Set("Authorization", "Bearer "+strings.Repeat("b", 32))
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("status = %d, want 401", resp.StatusCode)
	}
}

func TestHubWakePropagatesAgentErrorAndOffline(t *testing.T) {
	hub, err := StartHub(HubOptions{
		ListenAddr:  "127.0.0.1:0",
		ControlAddr: "127.0.0.1:0",
		Token:       testToken,
	})
	if err != nil {
		t.Fatal(err)
	}
	defer hub.Close()

	// 无在线 agent 时返回明确离线错误。
	if _, err := SendWake(context.Background(), hub.ControlAddr(), testToken, "missing", 120); err == nil || !strings.Contains(err.Error(), "not connected") {
		t.Fatalf("expected not connected error, got %v", err)
	}

	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() {
		done <- RunAgent(ctx, AgentOptions{
			ServerAddr: hub.ListenAddr(),
			Token:      testToken,
			DeviceID:   "dev-err",
			Package:    "com.dzshzx.zeta",
			Wake: func(context.Context, string, int) error {
				return errors.New("broadcast denied")
			},
		})
	}()
	defer func() {
		cancel()
		<-done
	}()

	waitUntil(t, 2*time.Second, "dev-err connected", func() bool {
		return len(hub.ConnectedDevices()) == 1
	})

	if _, err := SendWake(context.Background(), hub.ControlAddr(), testToken, "dev-err", 120); err == nil || !strings.Contains(err.Error(), "broadcast denied") {
		t.Fatalf("expected agent error propagated, got %v", err)
	}
}

func TestSendCLIReadsEnvDeviceIDAndTokenFile(t *testing.T) {
	hub, err := StartHub(HubOptions{
		ListenAddr:  "127.0.0.1:0",
		ControlAddr: "127.0.0.1:0",
		Token:       testToken,
	})
	if err != nil {
		t.Fatal(err)
	}
	defer hub.Close()

	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() {
		done <- RunAgent(ctx, AgentOptions{
			ServerAddr: hub.ListenAddr(),
			Token:      testToken,
			DeviceID:   "env-dev",
			Package:    "com.dzshzx.zeta",
			Wake:       func(context.Context, string, int) error { return nil },
		})
	}()
	defer func() {
		cancel()
		<-done
	}()
	waitUntil(t, 2*time.Second, "env-dev connected", func() bool {
		return len(hub.ConnectedDevices()) == 1
	})

	tokenPath := filepath.Join(t.TempDir(), "token")
	if err := os.WriteFile(tokenPath, []byte(testToken+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("ZETA_PHONE_DEVICE_ID", "env-dev")

	var out, errBuf bytes.Buffer
	code := Run([]string{"send", "--control", hub.ControlAddr(), "--token-file", tokenPath}, &out, &errBuf)
	if code != 0 {
		t.Fatalf("send exited %d: stderr=%s", code, errBuf.String())
	}
	if !strings.Contains(out.String(), "woke env-dev") {
		t.Fatalf("stdout = %q, want woke env-dev", out.String())
	}
}

func TestValidationHelpers(t *testing.T) {
	if err := phonemcp.ValidatePackage("com.dzshzx.zeta"); err != nil {
		t.Fatalf("valid package failed: %v", err)
	}
	if err := phonemcp.ValidatePackage("com.dzshzx.zeta; rm -rf /"); err == nil {
		t.Fatal("expected invalid package error")
	}
	if !fsutil.IsLoopbackAddr("127.0.0.1:19877") || !fsutil.IsLoopbackAddr("[::1]:19877") || !fsutil.IsLoopbackAddr("localhost:19877") {
		t.Fatal("expected loopback addresses to pass")
	}
	if fsutil.IsLoopbackAddr("0.0.0.0:19877") || fsutil.IsLoopbackAddr("192.168.1.2:19877") {
		t.Fatal("expected non-loopback addresses to fail")
	}
	if ClampDurationSec(0) != DefaultWakeDurationSec || ClampDurationSec(5) != MinWakeDurationSec || ClampDurationSec(9999) != MaxWakeDurationSec {
		t.Fatal("ClampDurationSec boundary mismatch")
	}

	// 验证同 device_id 重连原子替换旧连接。
	hub, err := StartHub(HubOptions{
		ListenAddr:  "127.0.0.1:0",
		ControlAddr: "127.0.0.1:0",
		Token:       testToken,
	})
	if err != nil {
		t.Fatal(err)
	}
	defer hub.Close()

	c1, err := net.Dial("tcp", hub.ListenAddr())
	if err != nil {
		t.Fatal(err)
	}
	defer c1.Close()
	buf := make([]byte, 256)
	n, _ := c1.Read(buf)
	nonce := strings.Fields(string(buf[:n]))[1]
	_, _ = c1.Write([]byte("AUTH same-dev " + computeAuthMAC(testToken, nonce, "same-dev") + "\n"))
	_, _ = c1.Read(buf)
	waitUntil(t, 2*time.Second, "first conn registered", func() bool {
		return len(hub.ConnectedDevices()) == 1
	})

	c2, err := net.Dial("tcp", hub.ListenAddr())
	if err != nil {
		t.Fatal(err)
	}
	defer c2.Close()
	n, _ = c2.Read(buf)
	nonce2 := strings.Fields(string(buf[:n]))[1]
	_, _ = c2.Write([]byte("AUTH same-dev " + computeAuthMAC(testToken, nonce2, "same-dev") + "\n"))
	_, _ = c2.Read(buf)

	// 旧连接应被主动关闭。
	_ = c1.SetReadDeadline(time.Now().Add(time.Second))
	if _, rerr := c1.Read(buf); rerr == nil {
		t.Fatal("expected old connection to be closed after replacement")
	}
	if devs := hub.ConnectedDevices(); len(devs) != 1 || devs[0] != "same-dev" {
		t.Fatalf("ConnectedDevices = %v, want [same-dev]", devs)
	}
}

func TestHubWakeHTTPStatusMapping(t *testing.T) {
	postWake := func(t *testing.T, addr, deviceID string) int {
		t.Helper()
		body := `{"device_id":"` + deviceID + `","duration_sec":60}`
		req, err := http.NewRequest(http.MethodPost, "http://"+addr+"/wake", strings.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Authorization", "Bearer "+testToken)
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		_ = resp.Body.Close()
		return resp.StatusCode
	}

	hub, err := StartHub(HubOptions{
		ListenAddr:     "127.0.0.1:0",
		ControlAddr:    "127.0.0.1:0",
		Token:          testToken,
		WakeAckTimeout: 80 * time.Millisecond,
	})
	if err != nil {
		t.Fatal(err)
	}
	defer hub.Close()

	// 1. 未连接 -> ErrAgentNotConnected / 503。
	if _, err := hub.Wake(context.Background(), "offline", 60); !errors.Is(err, ErrAgentNotConnected) {
		t.Fatalf("offline Wake err = %v, want errors.Is(ErrAgentNotConnected)", err)
	}
	if status := postWake(t, hub.ControlAddr(), "offline"); status != http.StatusServiceUnavailable {
		t.Fatalf("offline status = %d, want 503", status)
	}

	// 2. 远端 ERR 含 "not connected" / "timed out" 字样 -> 仍透传为 502，不得误判 503/504。
	var errMsg atomic.Value
	errMsg.Store("downstream service not connected")
	ctxErr, cancelErr := context.WithCancel(context.Background())
	doneErr := make(chan error, 1)
	go func() {
		doneErr <- RunAgent(ctxErr, AgentOptions{
			ServerAddr: hub.ListenAddr(),
			Token:      testToken,
			DeviceID:   "dev-msg",
			Package:    "com.dzshzx.zeta",
			Wake: func(context.Context, string, int) error {
				return errors.New(errMsg.Load().(string))
			},
		})
	}()
	defer func() {
		cancelErr()
		<-doneErr
	}()
	waitUntil(t, 2*time.Second, "dev-msg connected", func() bool {
		return len(hub.ConnectedDevices()) == 1
	})
	if status := postWake(t, hub.ControlAddr(), "dev-msg"); status != http.StatusBadGateway {
		t.Fatalf("remote err containing 'not connected' status = %d, want 502", status)
	}
	errMsg.Store("downstream request timed out")
	if status := postWake(t, hub.ControlAddr(), "dev-msg"); status != http.StatusBadGateway {
		t.Fatalf("remote err containing 'timed out' status = %d, want 502", status)
	}

	// 3. 在途并发唤醒 -> ErrWakeInProgress / 409；等待 ACK 超时 -> ErrWakeAckTimeout / 504。
	releaseSlow := make(chan struct{})
	defer close(releaseSlow)
	slowStarted := make(chan struct{})
	var startOnce sync.Once
	ctxSlow, cancelSlow := context.WithCancel(context.Background())
	doneSlow := make(chan error, 1)
	go func() {
		doneSlow <- RunAgent(ctxSlow, AgentOptions{
			ServerAddr: hub.ListenAddr(),
			Token:      testToken,
			DeviceID:   "dev-slow",
			Package:    "com.dzshzx.zeta",
			Wake: func(wctx context.Context, _ string, _ int) error {
				startOnce.Do(func() { close(slowStarted) })
				select {
				case <-releaseSlow:
				case <-wctx.Done():
				}
				return nil
			},
		})
	}()
	defer func() {
		cancelSlow()
		<-doneSlow
	}()
	waitUntil(t, 2*time.Second, "dev-slow connected", func() bool {
		return len(hub.ConnectedDevices()) == 2
	})

	slowDone := make(chan error, 1)
	go func() {
		_, werr := hub.Wake(context.Background(), "dev-slow", 60)
		slowDone <- werr
	}()
	select {
	case <-slowStarted:
	case <-time.After(time.Second):
		t.Fatal("timed out waiting for dev-slow wake to start")
	}
	if _, werr := hub.Wake(context.Background(), "dev-slow", 60); !errors.Is(werr, ErrWakeInProgress) {
		t.Fatalf("concurrent Wake err = %v, want errors.Is(ErrWakeInProgress)", werr)
	}
	if status := postWake(t, hub.ControlAddr(), "dev-slow"); status != http.StatusConflict {
		t.Fatalf("in-progress status = %d, want 409", status)
	}
	if werr := <-slowDone; !errors.Is(werr, ErrWakeAckTimeout) {
		t.Fatalf("slow Wake err = %v, want errors.Is(ErrWakeAckTimeout)", werr)
	}
	if status := postWake(t, hub.ControlAddr(), "dev-slow"); status != http.StatusGatewayTimeout {
		t.Fatalf("ack timeout status = %d, want 504", status)
	}
}
