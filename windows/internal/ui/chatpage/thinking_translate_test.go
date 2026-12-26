package chatpage

import (
	"context"
	"encoding/json"
	"sync"
	"testing"
	"time"

	"github.com/dzshzx/Zeta/helper/sessionproto"
	"github.com/dzshzx/Zeta/hub"
	"github.com/dzshzx/Zeta/hub/hubtest"
	"github.com/dzshzx/Zeta/windows/internal/locales"
	"github.com/dzshzx/Zeta/windows/internal/ui/chatview"
	"github.com/dzshzx/Zeta/windows/internal/ui/uitest"
	"github.com/dzshzx/Zeta/windows/internal/ui/uitest/tester"
)

func TestThinkingTranslateRecoversAfterHostOfflineAndReconnect(t *testing.T) {
	f := newChatFixture(t)
	t.Cleanup(func() { f.tt.SetLocale("") })
	f.tt.SetLocale("zh-Hans")

	var mu sync.Mutex
	var usedLinks []*hubtest.ChatLink
	f.devices.Handle("system.translate_thinking", func(l *hubtest.ChatLink, c hubtest.Call) (json.RawMessage, error) {
		mu.Lock()
		usedLinks = append(usedLinks, l)
		mu.Unlock()
		return json.RawMessage(`{"status":"translated","translation":"译文：` + c.Str("text") + `"}`), nil
	})

	readySettings := sessionproto.CoreSettings{
		DefaultHarness:           sessionproto.HarnessAgy,
		ThinkingTranslateEnabled: true,
		ThinkingTranslateBaseURL: "https://api.example.com/v1",
		ThinkingTranslateModel:   "gpt-4o-mini",
		ThinkingTranslateHasKey:  true,
		ThinkingTranslateKeyRev:  1,
	}
	f.hub.ReceiveCoreSettings(f.id, readySettings)

	// 1. 打开会话并先完成一次在线翻译，建立首条 serve[bulk] 连接。
	f.click(t, "修登录页")
	f.pushItems(`[{"kind":"work","id":"w1","steps":[{"kind":"thinking","id":"th1","text":"First live thought before disconnect.","running":false,"live":true,"seconds":3}]}]`)
	uitest.Click(t, f.tt, locales.ChatThinkingDoneIn(3))
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		f.tt.Frame()
		if f.tt.HasText("译文：First live thought before disconnect.") {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}
	if !f.tt.HasText("译文：First live thought before disconnect.") {
		t.Fatalf("首次在线展开实时思考步未完成翻译：%q", f.tt.Texts())
	}
	if len(f.devices.Bulks()) != 1 {
		t.Fatalf("首次在线翻译应建立 1 条 bulk 连接，实际 %d", len(f.devices.Bulks()))
	}
	firstBulk := f.devices.Bulks()[0]

	// 2. 在同一窗格下打开子代理页并核对其 TranslateThinking 同样已绑定。
	p := f.app.pane
	if p == nil {
		t.Fatal("缺少活动聊天窗格")
	}
	tester.Update(f.tt, func() {
		f.app.openSubagent(p, "sub-1")
	})
	var sub *subagentView
	if top := p.ws.current(); top != nil {
		sub = top.top().agent
	}
	if sub == nil || sub.list.TranslateThinking == nil {
		t.Fatal("子代理视图初始化时未绑定 TranslateThinking")
	}

	// 3. 主机离线（closeBulk 删掉 h.bulks[backend] 且 Remote 置空）：主对话与子代理的 TranslateThinking 均应被清掉。
	tester.Update(f.tt, func() {
		f.hub.SetConnected(f.id, false)
	})
	f.tt.Frame()
	if p.list.TranslateThinking != nil {
		t.Fatal("主机离线后主对话 TranslateThinking 应清为 nil")
	}
	if sub.list.TranslateThinking != nil {
		t.Fatal("主机离线后子代理 TranslateThinking 应清为 nil")
	}

	// 4. 主机重连（即使沿用同一 pane 与 c.Conv）：TranslateThinking 自动恢复并绑定新的 serve[bulk] 连接。
	tester.Update(f.tt, func() {
		f.hub.SetConnected(f.id, true)
		f.hub.ReceiveCoreSettings(f.id, readySettings)
	})
	f.tt.Frame()
	if p.list.TranslateThinking == nil {
		t.Fatal("主机重连后主对话 TranslateThinking 未自动恢复")
	}
	if sub.list.TranslateThinking == nil {
		t.Fatal("主机重连后子代理 TranslateThinking 未自动恢复")
	}

	// 在重连后推送新的实时思考步并展开，验证能经新的 serve[bulk] 连接成功翻译（而非复用已关闭的旧连接）。
	f.pushItems(`[{"kind":"work","id":"w2","steps":[{"kind":"thinking","id":"th2","text":"Second live thought after reconnect.","running":false,"live":true,"seconds":4}]}]`)
	uitest.Click(t, f.tt, locales.ChatThinkingDoneIn(4))
	deadline = time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		f.tt.Frame()
		if f.tt.HasText("译文：Second live thought after reconnect.") {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}
	if !f.tt.HasText("译文：Second live thought after reconnect.") {
		t.Fatalf("重连后展开实时思考步未恢复翻译：%q", f.tt.Texts())
	}
	mu.Lock()
	defer mu.Unlock()
	if len(usedLinks) < 2 {
		t.Fatalf("期望至少触发 2 次翻译，实际 %d 次", len(usedLinks))
	}
	if usedLinks[len(usedLinks)-1] == firstBulk {
		t.Fatal("重连后仍复用了断线前的旧 bulkLink，未绑定新的 h.bulks 连接")
	}
}

func TestSyncThinkingTranslateOfflineCancelsInflightViaStore(t *testing.T) {
	f := newChatFixture(t)
	readySettings := sessionproto.CoreSettings{
		DefaultHarness:                   sessionproto.HarnessAgy,
		ThinkingTranslateEnabled:         true,
		ThinkingTranslateBaseURL:         "https://api.example.com/v1",
		ThinkingTranslateModel:           "gpt-4o-mini",
		ThinkingTranslateReasoningEffort: "low",
		ThinkingTranslateHasKey:          true,
		ThinkingTranslateKeyRev:          1,
	}
	f.hub.ReceiveCoreSettings(f.id, readySettings)

	list := chatview.New()
	var boundRemote *hub.Remote
	tester.Update(f.tt, func() {
		f.app.syncThinkingTranslate(list, f.id, &boundRemote, true)
	})
	cfg := list.ThinkingTranslateConfig()
	if !cfg.Ready() || cfg.ReasoningEffort != "low" {
		t.Fatalf("期望初始翻译配置就绪且透传 ReasoningEffort=low，实际 %+v", cfg)
	}

	started := make(chan struct{}, 1)
	canceled := make(chan struct{}, 1)
	// 使用独立的 waitCtx 在 store 上直接起在途任务，确保仅靠 store.SyncConfig(offline) 才能取消。
	f.app.thinkingTranslateStore.Start(context.Background(), 4242, cfg, "zh-Hans", "offline-cancel-thought", false,
		func(ctx context.Context, _, _ string, _ bool) (chatview.ThinkingTranslateResult, error) {
			started <- struct{}{}
			<-ctx.Done()
			canceled <- struct{}{}
			return chatview.ThinkingTranslateResult{}, ctx.Err()
		}, nil)
	<-started

	tester.Update(f.tt, func() {
		f.hub.SetConnected(f.id, false)
		f.app.syncThinkingTranslate(list, f.id, &boundRemote, false)
	})

	select {
	case <-canceled:
	case <-time.After(2 * time.Second):
		t.Fatal("离线 syncThinkingTranslate 未通过 store.SyncConfig 取消在途翻译")
	}
	f.app.thinkingTranslateStore.WaitPending()
}

func TestReconnectRefreshesChatAndSubagentLoadImage(t *testing.T) {
	f := newChatFixture(t)
	var mu sync.Mutex
	var usedLinks []*hubtest.ChatLink
	f.devices.Handle("sessions.image", func(l *hubtest.ChatLink, _ hubtest.Call) (json.RawMessage, error) {
		mu.Lock()
		usedLinks = append(usedLinks, l)
		mu.Unlock()
		return hubtest.PNG([]byte("png-ok"))
	})

	f.click(t, "修登录页")
	p := f.app.pane
	if p == nil || p.list.LoadImage == nil {
		t.Fatal("主对话窗格未绑定 LoadImage")
	}
	tester.Update(f.tt, func() {
		f.app.openSubagent(p, "sub-img")
	})
	f.tt.Frame()
	var sub *subagentView
	if top := p.ws.current(); top != nil {
		sub = top.top().agent
	}
	if sub == nil || sub.list.LoadImage == nil {
		t.Fatal("子代理视图未绑定 LoadImage")
	}

	// 1. 断线前主对话与子代理均可经首条 bulk 连接加载图片
	if _, err := p.list.LoadImage("/f", "0.1", 0, 0); err != nil {
		t.Fatalf("断线前主对话 LoadImage 失败：%v", err)
	}
	if _, err := sub.list.LoadImage("/f", "0.2", 0, 0); err != nil {
		t.Fatalf("断线前子代理 LoadImage 失败：%v", err)
	}
	firstBulk := f.devices.Bulks()[0]

	// 2. 主机断线再重连（触发 closeBulk 并将旧 bulkLink 永久置为 closed，同时沿用同一 pane 与 subagentView）
	tester.Update(f.tt, func() {
		f.hub.SetConnected(f.id, false)
	})
	f.tt.Frame()
	tester.Update(f.tt, func() {
		f.hub.SetConnected(f.id, true)
	})
	f.tt.Frame()

	// 3. 重连后主对话与子代理的 LoadImage 均必须切换到新 bulkLink 并成功加载
	if _, err := p.list.LoadImage("/f", "0.3", 0, 0); err != nil {
		t.Fatalf("重连后主对话 LoadImage 仍复用旧闭链：%v", err)
	}
	if _, err := sub.list.LoadImage("/f", "0.4", 0, 0); err != nil {
		t.Fatalf("重连后子代理 LoadImage 仍复用旧闭链：%v", err)
	}
	mu.Lock()
	defer mu.Unlock()
	if len(usedLinks) < 4 || usedLinks[len(usedLinks)-1] == firstBulk || usedLinks[len(usedLinks)-2] == firstBulk {
		t.Fatalf("重连后 LoadImage 未绑定到新的 bulk 连接（calls=%d）", len(usedLinks))
	}
}
