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

	"github.com/dzshzx/Zeta/helper/sessionproto"
	"github.com/dzshzx/Zeta/hub/chat"
	"github.com/dzshzx/Zeta/hub/hubtest"
)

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
	p := probeDevice(t, c, "me@box", "")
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

func TestRegisterTwicePanics(t *testing.T) {
	defer func() {
		if recover() == nil {
			t.Fatal("重名没有 panic")
		}
	}()
	reading("state.delta", func(*Core, none) (any, error) { return nil, nil })
}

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
	if coreCallTimeout("config.mcp.tools") <= coreTimeout {
		t.Fatal("连 MCP 服务器的方法该比一般的等得久")
	}
}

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
				l.PushAll(hubtest.OpenEmpty(req))
			}
			return nil, nil
		})
	}
	p := probeDevice(t, c, "me@box", "")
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
				l.PushAll(hubtest.OpenEmpty(req))
			}
			return nil, nil
		})
	}
	return openEntered
}

func TestRunConvCallWhileWaitReadyClosedConcurrently(t *testing.T) {
	c, d := newCore(t)
	openEntered := setupBlockingOpenChat(t, d)

	p := probeDevice(t, c, "me@box", "")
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

func TestPhoneSetConfigPreservesDeviceAndDeviceID(t *testing.T) {
	c, _ := newCore(t)
	call[map[string]any](t, c, "phone.set_config", map[string]any{
		"enabled":      true,
		"tools":        []map[string]any{{"name": "screen"}},
		"instructions": "phone instr",
		"device":       "Xiaomi 17",
		"device_id":    "0123456789ab",
	})
	got := c.Hub().PhoneProvider()
	if !got.Enabled || got.Device != "Xiaomi 17" || got.DeviceID != "0123456789ab" || len(got.Tools) != 1 {
		t.Fatalf("enabled PhoneProvider = %+v", got)
	}

	call[map[string]any](t, c, "phone.set_config", map[string]any{
		"enabled":   false,
		"device":    "Xiaomi 17",
		"device_id": "0123456789ab",
	})
	got = c.Hub().PhoneProvider()
	if got.Enabled || got.Device != "Xiaomi 17" || got.DeviceID != "0123456789ab" || len(got.Tools) != 0 {
		t.Fatalf("disabled PhoneProvider = %+v", got)
	}
}

func TestCoreForwardsThinkingTranslateViaBulkWith30sTimeout(t *testing.T) {
	if _, inSlow := slowMethods["system.translate_thinking"]; inSlow {
		t.Fatal("system.translate_thinking 不得混入 slowMethods")
	}
	if _, inSlow := slowMethods["system.test_thinking_translate"]; inSlow {
		t.Fatal("system.test_thinking_translate 不得混入 slowMethods")
	}
	if thinkingTranslateTimeout != 30*time.Second || thinkingTranslateTimeout >= coreTimeout {
		t.Fatalf("thinkingTranslateTimeout = %v, coreTimeout = %v", thinkingTranslateTimeout, coreTimeout)
	}

	c, d := newCore(t)
	var bulkVerified atomic.Int32
	var deadlineErr atomic.Value
	checkBulkAndDeadline := func(l *hubtest.ChatLink, req hubtest.Call) {
		isBulk := false
		for _, b := range d.Bulks() {
			if b == l {
				isBulk = true
				break
			}
		}
		if !isBulk {
			deadlineErr.Store("RPC 未经 serve[bulk] 发出")
			return
		}
		dl, ok := req.Ctx.Deadline()
		if !ok {
			deadlineErr.Store("RPC 缺少超时上下文")
			return
		}
		if rem := time.Until(dl); rem <= 0 || rem > thinkingTranslateTimeout+time.Second || rem >= coreTimeout-time.Second {
			deadlineErr.Store("RPC 超时未按 30s 绑定: " + rem.String())
			return
		}
		bulkVerified.Add(1)
	}
	d.Handle("system.translate_thinking", func(l *hubtest.ChatLink, req hubtest.Call) (json.RawMessage, error) {
		checkBulkAndDeadline(l, req)
		return json.RawMessage(`{"status":"translated","translation":"` + req.Str("text") + `-zh"}`), nil
	})
	d.Handle("system.test_thinking_translate", func(l *hubtest.ChatLink, req hubtest.Call) (json.RawMessage, error) {
		checkBulkAndDeadline(l, req)
		return json.RawMessage(`{"ok":true}`), nil
	})

	p := probeDevice(t, c, "me@box", "")
	call[AddReply](t, c, "add", map[string]string{"token": p.Token})
	id := fullState(t, c).Devices[0].ID

	// 未知设备：不触发 OpenBulk
	raw, _ := json.Marshal(map[string]any{"backend": "gone", "method": "system.translate_thinking", "params": map[string]any{"text": "hi"}})
	if out := string(c.Call("core", raw)); !strings.Contains(out, `"error"`) {
		t.Fatalf("未知设备应报错，实际 %s", out)
	}
	if n := len(d.Bulks()); n != 0 {
		t.Fatalf("未知设备不得打开 bulk 连接，实际 %d", n)
	}

	// 可用设备：两个方法均走 serve[bulk] 且携带 30s 超时上下文
	tr := call[map[string]any](t, c, "core", map[string]any{
		"backend": id,
		"method":  "system.translate_thinking",
		"params":  map[string]any{"text": "plan", "manual": true},
	})
	if tr["status"] != "translated" || tr["translation"] != "plan-zh" {
		t.Fatalf("translate_thinking 返回异常：%v", tr)
	}
	probeRes := call[map[string]any](t, c, "core", map[string]any{
		"backend": id,
		"method":  "system.test_thinking_translate",
		"params":  map[string]any{"base_url": "https://api.example.com/v1", "api_key": "", "model": "mini"},
	})
	if probeRes["ok"] != true {
		t.Fatalf("test_thinking_translate 返回异常：%v", probeRes)
	}
	if errMsg, _ := deadlineErr.Load().(string); errMsg != "" {
		t.Fatal(errMsg)
	}
	if bulkVerified.Load() != 2 {
		t.Fatalf("bulk+deadline 校验命中次数 = %d, want 2", bulkVerified.Load())
	}
	if n := len(d.Bulks()); n != 1 {
		t.Fatalf("应通过 1 条 serve[bulk] 连接调用，实际 %d", n)
	}

	// 离线设备：立即拦截返回不可用，且不再新增 bulk 连接
	call[OKReply](t, c, "connect", map[string]any{"id": id, "on": false})
	raw, _ = json.Marshal(map[string]any{"backend": id, "method": "system.test_thinking_translate", "params": map[string]any{}})
	if out := string(c.Call("core", raw)); !strings.Contains(out, `"error"`) {
		t.Fatalf("离线设备应报错，实际 %s", out)
	}
	if n := len(d.Bulks()); n != 1 {
		t.Fatalf("离线设备不得新建 bulk 连接，实际 %d", n)
	}
}

func TestDeviceProjectsThinkingTranslateSettingsAndKeyRevDelta(t *testing.T) {
	c, d := newCore(t)
	id := addBareDevice(t, c)
	dc := newDeltaClient(t, c)

	snap := sessionproto.CoreSettings{
		DefaultHarness:           sessionproto.HarnessAgy,
		AutoTitle:                true,
		IdleMinutes:              10,
		ThinkingTranslateEnabled: true,
		ThinkingTranslateBaseURL: "https://api.example.com/v1",
		ThinkingTranslateModel:   "gpt-4o-mini",
		ThinkingTranslateHasKey:  true,
		ThinkingTranslateKeyRev:  1,
	}
	d.PushSettings(id, snap)
	c.Do(func() {})

	delta1 := dc.pull(t, c)
	if delta1.Devices == nil || len(*delta1.Devices) != 1 {
		t.Fatalf("推送思维链翻译设置后应触发 Devices 增量，实际 %+v", delta1)
	}
	dev := (*delta1.Devices)[0]
	if !dev.ThinkingTranslateEnabled || dev.ThinkingTranslateBaseURL != "https://api.example.com/v1" ||
		dev.ThinkingTranslateModel != "gpt-4o-mini" || !dev.ThinkingTranslateHasKey || dev.ThinkingTranslateKeyRev != 1 {
		t.Fatalf("Device 投影字段不匹配：%+v", dev)
	}

	// 仅 KeyRev 递增（原地轮换密钥，HasKey 仍为 true）必须推送 Devices 增量
	snap.ThinkingTranslateKeyRev = 2
	d.PushSettings(id, snap)
	c.Do(func() {})

	delta2 := dc.pull(t, c)
	if delta2.Devices == nil || len(*delta2.Devices) != 1 || (*delta2.Devices)[0].ThinkingTranslateKeyRev != 2 {
		t.Fatalf("KeyRev 递增应推送 Devices 增量，实际 %+v", delta2)
	}
}

func TestCoreRouteSyncsHubCoreSettingsOnSetAndGet(t *testing.T) {
	c, d := newCore(t)
	var current atomic.Value
	oldSnap := sessionproto.CoreSettings{
		DefaultHarness:           sessionproto.HarnessAgy,
		AutoTitle:                true,
		IdleMinutes:              10,
		ThinkingTranslateEnabled: false,
		ThinkingTranslateBaseURL: "https://old.example.com/v1",
		ThinkingTranslateModel:   "old-model",
		ThinkingTranslateHasKey:  false,
		ThinkingTranslateKeyRev:  0,
	}
	current.Store(oldSnap)

	d.Handle("system.settings", func(*hubtest.ChatLink, hubtest.Call) (json.RawMessage, error) {
		raw, err := json.Marshal(current.Load().(sessionproto.CoreSettings))
		return raw, err
	})
	d.Handle("system.set_settings", func(*hubtest.ChatLink, hubtest.Call) (json.RawMessage, error) {
		updated := sessionproto.CoreSettings{
			DefaultHarness:           sessionproto.HarnessAgy,
			AutoTitle:                true,
			IdleMinutes:              10,
			ThinkingTranslateEnabled: true,
			ThinkingTranslateBaseURL: "https://new.example.com/v1",
			ThinkingTranslateModel:   "gpt-4o-mini",
			ThinkingTranslateHasKey:  true,
			ThinkingTranslateKeyRev:  2,
		}
		current.Store(updated)
		raw, err := json.Marshal(updated)
		return raw, err
	})

	idA := addBareDevice(t, c)
	pB := probeDevice(t, c, "me@box-b", "")
	call[AddReply](t, c, "add", map[string]string{"token": pB.Token})
	var idB string
	for _, dev := range fullState(t, c).Devices {
		if dev.ID != idA {
			idB = dev.ID
		}
	}
	if idB == "" {
		t.Fatal("未找到第二台设备 B")
	}

	// 先同步设备 B 的旧设置，再将列表切至仅监听设备 A（停掉设备 B 的 WatchSessions，模拟无后台推送的多主机场景）
	d.PushSettings(idB, oldSnap)
	c.Do(func() { c.hub.ListOnly(idA) })

	// 1. 经移动端 "core" 路由调用 system.set_settings 更新设备 B 的思维链翻译配置
	got := call[map[string]any](t, c, "core", map[string]any{
		"backend": idB,
		"method":  "system.set_settings",
		"params": map[string]any{
			"thinking_translate_enabled":  true,
			"thinking_translate_base_url": "https://new.example.com/v1",
			"thinking_translate_model":    "gpt-4o-mini",
		},
	})
	if got["thinking_translate_enabled"] != true || got["thinking_translate_model"] != "gpt-4o-mini" {
		t.Fatalf("core system.set_settings 返回异常：%v", got)
	}

	// Hub 缓存与 Device 投影必须立即同步到新值，不能在下一次全量/增量 state 同步时把客户端回滚成旧值
	var devB *Device
	for i := range fullState(t, c).Devices {
		devs := fullState(t, c).Devices
		if devs[i].ID == idB {
			devB = &devs[i]
			break
		}
	}
	if devB == nil || !devB.ThinkingTranslateEnabled || devB.ThinkingTranslateBaseURL != "https://new.example.com/v1" ||
		devB.ThinkingTranslateModel != "gpt-4o-mini" || !devB.ThinkingTranslateHasKey || devB.ThinkingTranslateKeyRev != 2 {
		t.Fatalf("经 core 路由写入后 Hub 未同步更新 Device B 投影：%+v", devB)
	}

	// 2. 服务端状态变化后经 "core" 路由调用 system.settings，也应回写 Hub 缓存
	refreshed := current.Load().(sessionproto.CoreSettings)
	refreshed.ThinkingTranslateModel = "gpt-4.1-mini"
	refreshed.ThinkingTranslateKeyRev = 3
	current.Store(refreshed)

	_ = call[map[string]any](t, c, "core", map[string]any{
		"backend": idB,
		"method":  "system.settings",
		"params":  map[string]any{},
	})
	var devBAfterRead *Device
	for _, dev := range fullState(t, c).Devices {
		if dev.ID == idB {
			cp := dev
			devBAfterRead = &cp
			break
		}
	}
	if devBAfterRead == nil || devBAfterRead.ThinkingTranslateModel != "gpt-4.1-mini" || devBAfterRead.ThinkingTranslateKeyRev != 3 {
		t.Fatalf("经 core 路由读取后 Hub 未同步更新 Device B 投影：%+v", devBAfterRead)
	}
}
