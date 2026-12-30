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
	if thinkingTranslateTimeout != 45*time.Second || thinkingTranslateTimeout >= coreTimeout {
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
	if !dev.Settings.ThinkingTranslateEnabled || dev.Settings.ThinkingTranslateBaseURL != "https://api.example.com/v1" ||
		dev.Settings.ThinkingTranslateModel != "gpt-4o-mini" || !dev.Settings.ThinkingTranslateHasKey || dev.Settings.ThinkingTranslateKeyRev != 1 {
		t.Fatalf("Device 投影字段不匹配：%+v", dev)
	}

	// 仅 KeyRev 递增（原地轮换密钥，HasKey 仍为 true）必须推送 Devices 增量
	snap.ThinkingTranslateKeyRev = 2
	d.PushSettings(id, snap)
	c.Do(func() {})

	delta2 := dc.pull(t, c)
	if delta2.Devices == nil || len(*delta2.Devices) != 1 || (*delta2.Devices)[0].Settings.ThinkingTranslateKeyRev != 2 {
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
	if devB == nil || !devB.Settings.ThinkingTranslateEnabled || devB.Settings.ThinkingTranslateBaseURL != "https://new.example.com/v1" ||
		devB.Settings.ThinkingTranslateModel != "gpt-4o-mini" || !devB.Settings.ThinkingTranslateHasKey || devB.Settings.ThinkingTranslateKeyRev != 2 {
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
	if devBAfterRead == nil || devBAfterRead.Settings.ThinkingTranslateModel != "gpt-4.1-mini" || devBAfterRead.Settings.ThinkingTranslateKeyRev != 3 {
		t.Fatalf("经 core 路由读取后 Hub 未同步更新 Device B 投影：%+v", devBAfterRead)
	}
}

func TestDeviceProjectsFastGUISettingsDeltaAndDefensiveClone(t *testing.T) {
	c, d := newCore(t)
	id := addBareDevice(t, c)
	dc := newDeltaClient(t, c)

	// 零值 FastGUI 字段在 JSON 中应被 omitempty 省略，不污染基础状态契约
	zeroRaw, err := json.Marshal(dc.state.Devices[0])
	if err != nil {
		t.Fatal(err)
	}
	for _, omitted := range []string{`"fastgui_enabled"`, `"fastgui_active_id"`, `"fastgui_endpoints"`, `"fastgui_max_turns"`} {
		if strings.Contains(string(zeroRaw), omitted) {
			t.Fatalf("未配置 FastGUI 时 Device JSON 应省略 %s：%s", omitted, zeroRaw)
		}
	}

	snap := sessionproto.CoreSettings{
		DefaultHarness:  sessionproto.HarnessAgy,
		AutoTitle:       true,
		NextSuggestion:  true,
		IdleMinutes:     10,
		FastGUIEnabled:  true,
		FastGUIActiveID: "ep-1",
		FastGUIEndpoints: []sessionproto.FastGUIEndpoint{
			{
				ID:              "ep-1",
				Name:            "Primary",
				BaseURL:         "https://vision.example.com/v1",
				Model:           "vision-pro",
				ReasoningEffort: "low",
				HasKey:          true,
				KeyRev:          1,
			},
			{
				ID:            "ep-2",
				Name:          "Local",
				BaseURL:       "http://127.0.0.1:8000/v1",
				Model:         "local-vision",
				AllowFailover: true,
			},
		},
		FastGUIMaxTurns: 60,
	}
	d.PushSettings(id, snap)
	c.Do(func() {})

	delta1 := dc.pull(t, c)
	if delta1.Full || delta1.Devices == nil || len(*delta1.Devices) != 1 {
		t.Fatalf("推送 FastGUI 设置后应触发增量 Devices，实际 %+v", delta1)
	}
	dev := (*delta1.Devices)[0]
	if !dev.Settings.FastGUIEnabled || dev.Settings.FastGUIActiveID != "ep-1" || dev.Settings.FastGUIMaxTurns != 60 || len(dev.Settings.FastGUIEndpoints) != 2 {
		t.Fatalf("Device FastGUI 投影字段不匹配：%+v", dev)
	}
	if ep := dev.Settings.FastGUIEndpoints[0]; ep.ID != "ep-1" || ep.Name != "Primary" || ep.BaseURL != "https://vision.example.com/v1" ||
		ep.Model != "vision-pro" || ep.ReasoningEffort != "low" || !ep.HasKey || ep.KeyRev != 1 {
		t.Fatalf("首套端点投影不匹配：%+v", ep)
	}
	// ApplyDelta 合并后的客户端状态同步一致
	if !dc.state.Devices[0].Settings.FastGUIEnabled || dc.state.Devices[0].Settings.FastGUIActiveID != "ep-1" || len(dc.state.Devices[0].Settings.FastGUIEndpoints) != 2 {
		t.Fatalf("ApplyDelta 后的 Device 状态不匹配：%+v", dc.state.Devices[0])
	}

	// 验证 JSON 键名精确对齐：设置位于嵌套 settings 对象下，顶层不再平铺旧键
	encoded, err := json.Marshal(dev)
	if err != nil {
		t.Fatal(err)
	}
	var obj map[string]any
	if err := json.Unmarshal(encoded, &obj); err != nil {
		t.Fatal(err)
	}
	for _, legacyFlat := range []string{"default_harness", "auto_title", "next_suggestion", "idle_minutes", "fastgui_enabled", "fastgui_active_id", "fastgui_endpoints", "fastgui_max_turns"} {
		if _, exists := obj[legacyFlat]; exists {
			t.Fatalf("Device 顶层不得再平铺设置键 %q：%v", legacyFlat, obj)
		}
	}
	settingsObj, ok := obj["settings"].(map[string]any)
	if !ok {
		t.Fatalf("Device 缺少嵌套 settings 对象：%v", obj)
	}
	if settingsObj["fastgui_enabled"] != true || settingsObj["fastgui_active_id"] != "ep-1" || settingsObj["fastgui_max_turns"] != float64(60) {
		t.Fatalf("Device.settings FastGUI JSON 键异常：%v", settingsObj)
	}
	eps, ok := settingsObj["fastgui_endpoints"].([]any)
	if !ok || len(eps) != 2 {
		t.Fatalf("fastgui_endpoints JSON 类型或长度异常：%v", settingsObj["fastgui_endpoints"])
	}
	ep0 := eps[0].(map[string]any)
	for _, k := range []string{"id", "name", "base_url", "model", "reasoning_effort", "has_key", "key_rev"} {
		if _, exists := ep0[k]; !exists {
			t.Fatalf("fastgui_endpoints[0] 缺少 JSON 键 %q：%v", k, ep0)
		}
	}
	ep1 := eps[1].(map[string]any)
	for _, omitted := range []string{"reasoning_effort", "has_key", "key_rev"} {
		if _, exists := ep1[omitted]; exists {
			t.Fatalf("fastgui_endpoints[1] 零值键 %q 应省略：%v", omitted, ep1)
		}
	}
	if _, exists := ep0["allow_failover"]; exists {
		t.Fatalf("fastgui_endpoints[0] allow_failover=false 应省略：%v", ep0)
	}
	if ep1["allow_failover"] != true {
		t.Fatalf("fastgui_endpoints[1] allow_failover 应为 true：%v", ep1)
	}

	// 防御克隆：修改返回 Device.Settings.FastGUIEndpoints 不得污染中枢缓存
	dev.Settings.FastGUIEndpoints[0].Name = "Tampered"
	if fresh := device(t, c, id); fresh.Settings.FastGUIEndpoints[0].Name != "Primary" {
		t.Fatalf("修改 Device.Settings.FastGUIEndpoints 污染了中枢缓存：%+v", fresh.Settings.FastGUIEndpoints)
	}

	// 重复推送等价快照不触发多余 Devices 增量
	d.PushSettings(id, snap)
	c.Do(func() {})
	if deltaDup := dc.pull(t, c); deltaDup.Devices != nil {
		t.Fatalf("等价 FastGUI 快照不应再推 Devices 增量：%+v", deltaDup)
	}

	// 原地轮换密钥（仅 KeyRev 递增）必须推送 Devices 增量
	snap2 := snap.Clone()
	snap2.FastGUIEndpoints[0].KeyRev = 2
	d.PushSettings(id, snap2)
	c.Do(func() {})
	delta2 := dc.pull(t, c)
	if delta2.Devices == nil || len(*delta2.Devices) != 1 || (*delta2.Devices)[0].Settings.FastGUIEndpoints[0].KeyRev != 2 {
		t.Fatalf("FastGUIEndpoint KeyRev 递增应推送 Devices 增量：%+v", delta2)
	}

	// 仅切换 AllowFailover 必须推送 Devices 增量
	snap2b := snap2.Clone()
	snap2b.FastGUIEndpoints[0].AllowFailover = true
	d.PushSettings(id, snap2b)
	c.Do(func() {})
	delta2b := dc.pull(t, c)
	if delta2b.Devices == nil || len(*delta2b.Devices) != 1 || !(*delta2b.Devices)[0].Settings.FastGUIEndpoints[0].AllowFailover {
		t.Fatalf("FastGUIEndpoint AllowFailover 变化应推送 Devices 增量：%+v", delta2b)
	}

	// 切换激活端点与清空端点列表均应推送增量
	snap3 := snap2b.Clone()
	snap3.FastGUIActiveID = ""
	snap3.FastGUIEndpoints = nil
	snap3.FastGUIEnabled = false
	snap3.FastGUIMaxTurns = 0
	d.PushSettings(id, snap3)
	c.Do(func() {})
	delta3 := dc.pull(t, c)
	if delta3.Devices == nil || len(*delta3.Devices) != 1 {
		t.Fatalf("清空 FastGUI 端点应推送 Devices 增量：%+v", delta3)
	}
	cleared := (*delta3.Devices)[0]
	if cleared.Settings.FastGUIEnabled || cleared.Settings.FastGUIActiveID != "" || len(cleared.Settings.FastGUIEndpoints) != 0 || cleared.Settings.FastGUIMaxTurns != 0 {
		t.Fatalf("清空 FastGUI 后投影异常：%+v", cleared)
	}

	// prefs 绝不暴露任何 fastgui 字段
	prefsRaw := string(c.Call("prefs", nil))
	if strings.Contains(strings.ToLower(prefsRaw), "fastgui") {
		t.Fatalf("prefs 不得包含 fastgui 字段：%s", prefsRaw)
	}
}

func TestCoreRouteFastGUISaveDeleteBeginWriteGuard(t *testing.T) {
	c, d := newCore(t)
	var current atomic.Value
	initial := sessionproto.CoreSettings{
		DefaultHarness: sessionproto.HarnessAgy,
		AutoTitle:      true,
		NextSuggestion: true,
		IdleMinutes:    10,
	}
	current.Store(initial)

	savedSnap := sessionproto.CoreSettings{
		DefaultHarness:  sessionproto.HarnessAgy,
		AutoTitle:       true,
		NextSuggestion:  true,
		IdleMinutes:     10,
		FastGUIEnabled:  true,
		FastGUIActiveID: "ep-a",
		FastGUIEndpoints: []sessionproto.FastGUIEndpoint{
			{ID: "ep-a", Name: "Primary", BaseURL: "https://a.example.com/v1", Model: "m1", ReasoningEffort: "low", HasKey: true, KeyRev: 1, AllowFailover: true},
		},
		FastGUIMaxTurns: 45,
	}
	deletedSnap := sessionproto.CoreSettings{
		DefaultHarness:  sessionproto.HarnessAgy,
		AutoTitle:       true,
		NextSuggestion:  true,
		IdleMinutes:     10,
		FastGUIEnabled:  true,
		FastGUIActiveID: "",
		FastGUIMaxTurns: 45,
	}

	var saveStarted chan struct{}
	var releaseSave chan struct{}
	var deleteStarted chan struct{}
	var releaseDelete chan struct{}
	var settingsReadCount atomic.Int32

	d.Handle("system.settings", func(*hubtest.ChatLink, hubtest.Call) (json.RawMessage, error) {
		settingsReadCount.Add(1)
		return json.Marshal(current.Load().(sessionproto.CoreSettings))
	})
	var sawAllowFailover atomic.Bool
	d.Handle("system.save_fastgui_endpoint", func(_ *hubtest.ChatLink, req hubtest.Call) (json.RawMessage, error) {
		if req.Str("name") == "fail-me" {
			return nil, errors.New("bad endpoint")
		}
		if v, ok := req.Params["allow_failover"].(bool); ok && v {
			sawAllowFailover.Store(true)
		}
		if saveStarted != nil {
			close(saveStarted)
			<-releaseSave
			// 返回可能过时的旧写入快照，验证 BeginWrite 护栏不会回滚已推送的新态
			return json.Marshal(savedSnap)
		}
		current.Store(savedSnap)
		return json.Marshal(savedSnap)
	})
	d.Handle("system.delete_fastgui_endpoint", func(_ *hubtest.ChatLink, req hubtest.Call) (json.RawMessage, error) {
		if deleteStarted != nil {
			close(deleteStarted)
			<-releaseDelete
			return json.Marshal(deletedSnap)
		}
		current.Store(deletedSnap)
		return json.Marshal(deletedSnap)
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
		t.Fatal("未找到设备 B")
	}

	// 1. 无后台推送订阅的多主机场景：save / delete 写回包必须同步更新 Hub 缓存与 Device 投影
	d.PushSettings(idB, initial)
	c.Do(func() { c.hub.ListOnly(idA) })

	saveReply := call[map[string]any](t, c, "core", map[string]any{
		"backend": idB,
		"method":  "system.save_fastgui_endpoint",
		"params": map[string]any{
			"name":           "Primary",
			"base_url":       "https://a.example.com/v1",
			"model":          "m1",
			"activate":       true,
			"allow_failover": true,
		},
	})
	if saveReply["fastgui_active_id"] != "ep-a" || !sawAllowFailover.Load() {
		t.Fatalf("save_fastgui_endpoint 未透传 allow_failover 或返回异常：saw=%v reply=%v", sawAllowFailover.Load(), saveReply)
	}
	devB := device(t, c, idB)
	if !devB.Settings.FastGUIEnabled || devB.Settings.FastGUIActiveID != "ep-a" || len(devB.Settings.FastGUIEndpoints) != 1 || devB.Settings.FastGUIEndpoints[0].ID != "ep-a" || !devB.Settings.FastGUIEndpoints[0].AllowFailover {
		t.Fatalf("save_fastgui_endpoint 后 Hub 未同步更新 Device B：%+v", devB)
	}

	// 失败写入不污染缓存
	if errMsg := failed(t, c, "core", map[string]any{
		"backend": idB,
		"method":  "system.save_fastgui_endpoint",
		"params":  map[string]any{"name": "fail-me"},
	}); !strings.Contains(errMsg, "bad endpoint") {
		t.Fatalf("失败写入应返回原错误，实际 %q", errMsg)
	}
	if got := device(t, c, idB); got.Settings.FastGUIActiveID != "ep-a" || len(got.Settings.FastGUIEndpoints) != 1 {
		t.Fatalf("失败写入污染了缓存：%+v", got)
	}

	// delete_fastgui_endpoint 同步更新缓存
	delReply := call[map[string]any](t, c, "core", map[string]any{
		"backend": idB,
		"method":  "system.delete_fastgui_endpoint",
		"params":  map[string]any{"endpoint_id": "ep-a"},
	})
	if _, hasActive := delReply["fastgui_active_id"]; hasActive && delReply["fastgui_active_id"] != "" {
		t.Fatalf("delete_fastgui_endpoint 返回异常：%v", delReply)
	}
	devBAfterDel := device(t, c, idB)
	if devBAfterDel.Settings.FastGUIActiveID != "" || len(devBAfterDel.Settings.FastGUIEndpoints) != 0 {
		t.Fatalf("delete_fastgui_endpoint 后 Hub 未同步更新 Device B：%+v", devBAfterDel)
	}

	// 2. BeginWrite 版本护栏验证（save_fastgui_endpoint 与并发异步推送冲突不回滚旧态，并核实最新真值）
	saveStarted = make(chan struct{})
	releaseSave = make(chan struct{})
	concurrentTruth := sessionproto.CoreSettings{
		DefaultHarness:  sessionproto.HarnessAgy,
		AutoTitle:       true,
		NextSuggestion:  true,
		IdleMinutes:     10,
		FastGUIEnabled:  true,
		FastGUIActiveID: "ep-newer",
		FastGUIEndpoints: []sessionproto.FastGUIEndpoint{
			{ID: "ep-a", Name: "Primary", BaseURL: "https://a.example.com/v1", Model: "m1", HasKey: true, KeyRev: 1},
			{ID: "ep-newer", Name: "Newer", BaseURL: "https://b.example.com/v1", Model: "m2", ReasoningEffort: "high", HasKey: true, KeyRev: 2},
		},
		FastGUIMaxTurns: 90,
	}
	current.Store(concurrentTruth)
	settingsReadCount.Store(0)

	saveDone := make(chan struct{})
	go func() {
		defer close(saveDone)
		_ = call[map[string]any](t, c, "core", map[string]any{
			"backend": idA,
			"method":  "system.save_fastgui_endpoint",
			"params":  map[string]any{"name": "Primary", "base_url": "https://a.example.com/v1", "model": "m1"},
		})
	}()
	waitChan(t, saveStarted, "save_fastgui_endpoint in flight")
	// 写操作在途期间，异步 system.settings_watch 推来更新态
	d.PushSettings(idA, concurrentTruth)
	c.Do(func() {})
	// 放行旧写回包（返回仅含 ep-a 的 savedSnap）
	close(releaseSave)
	waitChan(t, saveDone, "save_fastgui_endpoint done")
	// 等待 BeginWrite 冲突触发的核实回读结束并收敛
	deadline := time.Now().Add(5 * time.Second)
	for settingsReadCount.Load() == 0 && time.Now().Before(deadline) {
		time.Sleep(time.Millisecond)
	}
	c.Do(func() {})
	if settingsReadCount.Load() == 0 {
		t.Fatal("save_fastgui_endpoint 遇并发推送冲突时未走 BeginWrite 触发核实回读")
	}
	if devA := device(t, c, idA); devA.Settings.FastGUIActiveID != "ep-newer" || len(devA.Settings.FastGUIEndpoints) != 2 || devA.Settings.FastGUIMaxTurns != 90 {
		t.Fatalf("save_fastgui_endpoint 旧回包回滚了并发推送的新态：%+v", devA)
	}

	// 3. BeginWrite 版本护栏验证（delete_fastgui_endpoint 与并发异步推送冲突不回滚旧态）
	saveStarted = nil
	deleteStarted = make(chan struct{})
	releaseDelete = make(chan struct{})
	afterDeleteTruth := concurrentTruth.Clone()
	afterDeleteTruth.FastGUIEndpoints = []sessionproto.FastGUIEndpoint{
		{ID: "ep-newer", Name: "Newer", BaseURL: "https://b.example.com/v1", Model: "m2", ReasoningEffort: "high", HasKey: true, KeyRev: 3},
	}
	current.Store(afterDeleteTruth)
	settingsReadCount.Store(0)

	delDone := make(chan struct{})
	go func() {
		defer close(delDone)
		_ = call[map[string]any](t, c, "core", map[string]any{
			"backend": idA,
			"method":  "system.delete_fastgui_endpoint",
			"params":  map[string]any{"endpoint_id": "ep-a"},
		})
	}()
	waitChan(t, deleteStarted, "delete_fastgui_endpoint in flight")
	d.PushSettings(idA, afterDeleteTruth)
	c.Do(func() {})
	close(releaseDelete)
	waitChan(t, delDone, "delete_fastgui_endpoint done")
	deadline = time.Now().Add(5 * time.Second)
	for settingsReadCount.Load() == 0 && time.Now().Before(deadline) {
		time.Sleep(time.Millisecond)
	}
	c.Do(func() {})
	if settingsReadCount.Load() == 0 {
		t.Fatal("delete_fastgui_endpoint 遇并发推送冲突时未走 BeginWrite 触发核实回读")
	}
	if devA := device(t, c, idA); devA.Settings.FastGUIActiveID != "ep-newer" || len(devA.Settings.FastGUIEndpoints) != 1 || devA.Settings.FastGUIEndpoints[0].KeyRev != 3 {
		t.Fatalf("delete_fastgui_endpoint 旧回包回滚了并发推送的新态：%+v", devA)
	}
}

func TestCoreForwardsFastGUITestViaBulkWith45sTimeout(t *testing.T) {
	if _, inSlow := slowMethods["system.test_fastgui"]; inSlow {
		t.Fatal("system.test_fastgui 绝不得混入 slowMethods")
	}
	gotTimeout, ok := bulkMethodTimeouts["system.test_fastgui"]
	if !ok || gotTimeout != sessionproto.FastGUITestTimeout {
		t.Fatalf("bulkMethodTimeouts[system.test_fastgui] = %v (ok=%v), want %v", gotTimeout, ok, sessionproto.FastGUITestTimeout)
	}
	if gotTimeout != 45*time.Second {
		t.Fatalf("bulkMethodTimeouts[system.test_fastgui] = %v, want 45s", gotTimeout)
	}

	c, d := newCore(t)
	var bulkVerified atomic.Int32
	var checkErr atomic.Value
	d.Handle("system.test_fastgui", func(l *hubtest.ChatLink, req hubtest.Call) (json.RawMessage, error) {
		isBulk := false
		for _, b := range d.Bulks() {
			if b == l {
				isBulk = true
				break
			}
		}
		if !isBulk {
			checkErr.Store("system.test_fastgui 未经 serve[bulk] 发出")
			return nil, nil
		}
		if _, hasTopID := req.Params["id"]; hasTopID {
			checkErr.Store("system.test_fastgui 不得携带顶层 id")
			return nil, nil
		}
		dl, ok := req.Ctx.Deadline()
		if !ok {
			checkErr.Store("system.test_fastgui 缺少超时上下文")
			return nil, nil
		}
		if rem := time.Until(dl); rem <= 35*time.Second || rem > fastGUITestTimeout+time.Second {
			checkErr.Store("system.test_fastgui 超时未按 45s 绑定: " + rem.String())
			return nil, nil
		}
		if req.Str("endpoint_id") != "ep-1" || req.Str("reasoning_effort") != "low" {
			checkErr.Store("system.test_fastgui 参数未透传: " + req.JSON())
			return nil, nil
		}
		bulkVerified.Add(1)
		if req.Str("model") == "bad-model" {
			return json.RawMessage(`{"ok":false,"error":"HTTP 404"}`), nil
		}
		return json.RawMessage(`{"ok":true,"latency_ms":187}`), nil
	})

	p := probeDevice(t, c, "me@box", "")
	call[AddReply](t, c, "add", map[string]string{"token": p.Token})
	id := fullState(t, c).Devices[0].ID

	// 未知设备：不触发 OpenBulk
	raw, _ := json.Marshal(map[string]any{"backend": "gone", "method": "system.test_fastgui", "params": map[string]any{"endpoint_id": "ep-1"}})
	if out := string(c.Call("core", raw)); !strings.Contains(out, `"error"`) {
		t.Fatalf("未知设备应报错，实际 %s", out)
	}
	if n := len(d.Bulks()); n != 0 {
		t.Fatalf("未知设备不得打开 bulk 连接，实际 %d", n)
	}

	// 可用设备：走 serve[bulk] 且携带 45s 超时上下文
	okRes := call[map[string]any](t, c, "core", map[string]any{
		"backend": id,
		"method":  "system.test_fastgui",
		"params": map[string]any{
			"endpoint_id":      "ep-1",
			"base_url":         "https://vision.example.com/v1",
			"api_key":          "",
			"model":            "vision-pro",
			"reasoning_effort": "low",
		},
	})
	if okRes["ok"] != true || okRes["latency_ms"] != float64(187) {
		t.Fatalf("system.test_fastgui 成功应答异常（应透传 latency_ms）：%v", okRes)
	}
	failRes := call[map[string]any](t, c, "core", map[string]any{
		"backend": id,
		"method":  "system.test_fastgui",
		"params": map[string]any{
			"endpoint_id":      "ep-1",
			"model":            "bad-model",
			"reasoning_effort": "low",
		},
	})
	if failRes["ok"] != false || failRes["error"] != "HTTP 404" {
		t.Fatalf("system.test_fastgui 失败应答异常：%v", failRes)
	}
	if errMsg, _ := checkErr.Load().(string); errMsg != "" {
		t.Fatal(errMsg)
	}
	if bulkVerified.Load() != 2 {
		t.Fatalf("bulk+deadline 校验命中次数 = %d, want 2", bulkVerified.Load())
	}
	if n := len(d.Bulks()); n != 1 {
		t.Fatalf("应复用 1 条 serve[bulk] 连接，实际 %d", n)
	}

	// 离线设备：拦截返回错误，不新建 bulk 连接
	call[OKReply](t, c, "connect", map[string]any{"id": id, "on": false})
	raw, _ = json.Marshal(map[string]any{"backend": id, "method": "system.test_fastgui", "params": map[string]any{"endpoint_id": "ep-1"}})
	if out := string(c.Call("core", raw)); !strings.Contains(out, `"error"`) {
		t.Fatalf("离线设备应报错，实际 %s", out)
	}
	if n := len(d.Bulks()); n != 1 {
		t.Fatalf("离线设备不得新建 bulk 连接，实际 %d", n)
	}
}
