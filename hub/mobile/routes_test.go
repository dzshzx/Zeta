package mobile

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/dzshzx/Zeta/hub/chat"
	"github.com/dzshzx/Zeta/hub/hubtest"
)

// core 把 config.*、diag.*、system.* 原样转给设备的核心、结果原样交回；别的方法不转（对话、账号要经中枢）。
func TestCoreForwardsOnlyListedGroups(t *testing.T) {
	c, d := newCore(t)
	d.OnChat = func(l *hubtest.ChatLink) {
		l.Connect()
		l.OnCall(func(call hubtest.Call) (json.RawMessage, error) {
			if call.Method == "config.memory.read" {
				return json.RawMessage(`{"text":"` + call.Str("scope") + `"}`), nil
			}
			return nil, nil
		})
	}
	p := call[Probed](t, c, "probe.via", map[string]string{"target": "me@box"})
	call[AddReply](t, c, "add", map[string]string{"token": p.Token})
	id := fullState(t, c).Devices[0].ID

	got := call[map[string]string](t, c, "core", map[string]any{"backend": id, "method": "config.memory.read",
		"params": map[string]string{"scope": "user"}})
	if got["text"] != "user" {
		t.Fatalf("转发的结果 %v", got)
	}
	raw, _ := json.Marshal(map[string]any{"backend": id, "method": "conv.send"})
	if out := string(c.Call("core", raw)); !strings.Contains(out, `"error"`) {
		t.Fatalf("conv.send 不该转发，答的是 %s", out)
	}
	raw, _ = json.Marshal(map[string]any{"backend": "gone", "method": "diag.list"})
	if out := string(c.Call("core", raw)); !strings.Contains(out, `"error"`) {
		t.Fatalf("没有的设备答的是 %s", out)
	}
}

// 登记过的方法名不能再登记一次。
func TestRegisterTwicePanics(t *testing.T) {
	defer func() {
		if recover() == nil {
			t.Fatal("重名没有 panic")
		}
	}()
	reading("state.delta", func(*Core, none) (any, error) { return nil, nil })
}

// 慢的方法（连 MCP 服务器、跑 claude update）经 core 转发时也能用，结果原样交回。
func TestCoreForwardsSlowMethods(t *testing.T) {
	c, d := newCore(t)
	id := addAnswering(t, c, d, func(call hubtest.Call) (json.RawMessage, error) {
		if call.Method == "config.mcp.tools" {
			return json.RawMessage(`[{"name":"` + call.Str("name") + `"}]`), nil
		}
		return nil, nil
	})
	got := call[[]map[string]string](t, c, "core", map[string]any{"backend": id, "method": "config.mcp.tools",
		"params": map[string]string{"name": "gh"}})
	if len(got) != 1 || got[0]["name"] != "gh" {
		t.Fatalf("工具 %v", got)
	}
	if slowMethods["config.mcp.tools"] <= coreTimeout {
		t.Fatal("连 MCP 服务器的方法该比一般的等得久")
	}
}

// CallValueWith 直接交付类型化结果与原始 error，跳过中间 JSON 序列化与错误字段反解。
func TestCallValueWithTypedResultAndError(t *testing.T) {
	c, _ := newCore(t)

	var gotVal any
	var gotErr error
	c.CallValueWith("state.delta", []byte(`{"since":0}`), func(v any, err error) {
		gotVal, gotErr = v, err
	})
	if gotErr != nil {
		t.Fatalf("state.delta 返回错误：%v", gotErr)
	}
	if _, ok := gotVal.(StateDelta); !ok {
		t.Fatalf("state.delta 应返回类型化 StateDelta，实际 %T", gotVal)
	}

	c.CallValueWith("no.such.method", nil, func(v any, err error) {
		gotVal, gotErr = v, err
	})
	if !errors.Is(gotErr, errUnknown) {
		t.Fatalf("未知方法应返回 errUnknown，实际 %v", gotErr)
	}
	if gotVal != nil {
		t.Fatalf("出错时结果应为 nil，实际 %#v", gotVal)
	}
}

func setupReadyChat(t *testing.T) (*Core, *hubtest.Devices, string) {
	t.Helper()
	c, d, changed := newWatchedCore(t)
	d.OnChat = func(l *hubtest.ChatLink) {
		l.Connect()
		l.OnCall(func(req hubtest.Call) (json.RawMessage, error) {
			if req.Method == "conv.open" {
				for _, line := range hubtest.Recorded("open", req.Conv()) {
					l.Push(line)
				}
			}
			return nil, nil
		})
	}
	p := call[Probed](t, c, "probe.via", map[string]string{"target": "me@box"})
	call[AddReply](t, c, "add", map[string]string{"token": p.Token})
	id := fullState(t, c).Devices[0].ID
	rep := call[OpenReply](t, c, "new", map[string]string{"backend": id})
	until(t, c, changed, func() bool {
		ch := c.hub.Conv(rep.ConvID)
		return ch != nil && ch.Conv != nil && !ch.Opening
	})
	return c, d, rep.ConvID
}

func setupBlockingOpenChat(t *testing.T, d *hubtest.Devices) <-chan struct{} {
	t.Helper()
	openEntered := make(chan struct{})
	releaseOpen := make(chan struct{})
	var openOnce sync.Once
	t.Cleanup(func() { close(releaseOpen) })
	d.OnChat = func(l *hubtest.ChatLink) {
		l.Connect()
		l.OnCall(func(req hubtest.Call) (json.RawMessage, error) {
			if req.Method == "conv.open" {
				openOnce.Do(func() { close(openEntered) })
				<-releaseOpen
				for _, line := range hubtest.Recorded("open", req.Conv()) {
					l.Push(line)
				}
			}
			return nil, nil
		})
	}
	return openEntered
}

// runConvCall 在 WaitReady 等待阶段遇到并发 Core.Close 时必须立即解除阻塞并返回错误，不等待 30s 超时且幂等无竞争。
func TestRunConvCallWhileWaitReadyClosedConcurrently(t *testing.T) {
	c, d := newCore(t)
	openEntered := setupBlockingOpenChat(t, d)

	p := call[Probed](t, c, "probe.via", map[string]string{"target": "me@box"})
	call[AddReply](t, c, "add", map[string]string{"token": p.Token})
	id := fullState(t, c).Devices[0].ID
	convID := call[OpenReply](t, c, "new", map[string]string{"backend": id}).ConvID
	<-openEntered

	const n = 4
	entered := make(chan struct{}, n)
	errs := make(chan error, n)
	var doCalled atomic.Int32
	for i := range n {
		async := i%2 == 0
		go func() {
			_, err := c.runConvCall(convID, 30*time.Second, !async, async, func(string) {
				entered <- struct{}{}
			}, func(context.Context, *chat.Conversation) (any, error) {
				doCalled.Add(1)
				return ok, nil
			})
			errs <- err
		}()
	}
	for range n {
		waitChan(t, entered, "runConvCall to enter WaitReady")
	}
	// 等排进同一主循环的 WaitReady 全部完成登记后并发关核。
	c.Do(func() {})

	var closeWG sync.WaitGroup
	for range 2 {
		closeWG.Go(c.Close)
	}
	for range n {
		select {
		case err := <-errs:
			if err == nil {
				t.Fatal("expected error when core closed during WaitReady, got nil")
			}
		case <-time.After(5 * time.Second):
			t.Fatal("runConvCall hung during concurrent Core.Close")
		}
	}
	closeWG.Wait()
	if doCalled.Load() != 0 {
		t.Fatalf("do should not run when WaitReady aborted on close, got %d", doCalled.Load())
	}
	if _, err := c.runConvSync(convID, 30*time.Second, true, func(*chat.Conversation) (any, error) {
		return ok, nil
	}); !errors.Is(err, errClosed) {
		t.Fatalf("expected errClosed after Close, got %v", err)
	}
}

func waitChan(t *testing.T, ch <-chan struct{}, label string) {
	t.Helper()
	select {
	case <-ch:
	case <-time.After(5 * time.Second):
		t.Fatalf("timed out waiting for %s", label)
	}
}

// 异步 do 已启动但卡住时，并发调用 Core.Close() 关闭 loopDone，runConvCall 必须通过 <-c.loopDone 立即返回 errClosed。
func TestRunConvCallBlockedDoUnblockedByLoopDoneOnClose(t *testing.T) {
	c, _, convID := setupReadyChat(t)

	doEntered := make(chan struct{})
	releaseDo := make(chan struct{})
	doDone := make(chan struct{})
	t.Cleanup(func() {
		select {
		case <-releaseDo:
		default:
			close(releaseDo)
		}
		<-doDone
	})

	callErr := make(chan error, 1)
	go func() {
		_, err := c.runConvBlocking(convID, 30*time.Second, false, nil, func(context.Context, *chat.Conversation) (any, error) {
			close(doEntered)
			<-releaseDo
			close(doDone)
			return ok, nil
		})
		callErr <- err
	}()

	select {
	case <-doEntered:
	case <-time.After(5 * time.Second):
		t.Fatal("timed out waiting for async do to start")
	}

	c.Close()

	select {
	case err := <-callErr:
		if !errors.Is(err, errClosed) {
			t.Fatalf("expected errClosed via <-c.loopDone, got %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("runConvCall deadlocked waiting on blocked do after Core.Close")
	}
}

// 持续高频并发发起 runConvBlocking / runConvSync 与 Core.Close() 竞态冲撞，验证 -race 下无竞争、无 panic、全部迅速退出。
func TestRunConvCallConcurrentStormWithClose(t *testing.T) {
	c, _, convID := setupReadyChat(t)

	const workers = 8
	var firstPass atomic.Int32
	allWarmed := make(chan struct{})
	var once sync.Once
	var wg sync.WaitGroup
	for i := range workers {
		wg.Go(func() {
			for step := 0; step < 50; step++ {
				var err error
				if (i+step)%2 == 0 {
					_, err = c.runConvBlocking(convID, 5*time.Second, false, nil, func(context.Context, *chat.Conversation) (any, error) {
						return ok, nil
					})
				} else {
					_, err = c.runConvSync(convID, 5*time.Second, true, func(*chat.Conversation) (any, error) {
						return ok, nil
					})
				}
				if step == 0 && firstPass.Add(1) == workers {
					once.Do(func() { close(allWarmed) })
				}
				if err != nil {
					return
				}
			}
		})
	}

	select {
	case <-allWarmed:
	case <-time.After(5 * time.Second):
		t.Fatal("workers did not start before close")
	}
	c.Close()

	done := make(chan struct{})
	go func() {
		wg.Wait()
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("runConvCall storm workers did not exit promptly after Core.Close")
	}
}
