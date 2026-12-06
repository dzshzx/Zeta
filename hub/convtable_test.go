package hub

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/dzshzx/Zeta/client/hostlink"
	"github.com/dzshzx/Zeta/client/sshlink"
	"github.com/dzshzx/Zeta/hub/chat"
	"github.com/dzshzx/Zeta/hub/hubtest"
)

// 1. 并发打开合并：同一会话前后台并发打开只发一次 conv.open，共享稳定 convID。
func TestConvTableMergesConcurrentOpens(t *testing.T) {
	d := hubtest.NewDevices()
	openEntered := make(chan struct{})
	releaseOpen := make(chan struct{})
	var openCount atomic.Int32
	d.OnChat = func(l *hubtest.ChatLink) {
		l.Connect()
		l.OnCall(func(c hubtest.Call) (json.RawMessage, error) {
			if c.Method == "conv.open" && c.Str("session") == "s-shared" {
				if openCount.Add(1) == 1 {
					close(openEntered)
				}
				<-releaseOpen
				l.Push(`{"type":"conv.state","conv":"` + c.Conv() + `","full":true,"session":"s-shared","busy":true}`)
			}
			return nil, nil
		})
	}
	ah := newAsyncHub(t, testPorts(d))
	var hostID, fgID, bgReturnedID string
	bgDone := make(chan string, 1)
	ah.do(func() {
		x, err := ah.hub.AddHost("srv", "", d.Found("srv"))
		if err != nil {
			t.Fatal(err)
		}
		hostID = x.ID
		fgID = ah.hub.OpenSession(hostlink.Session{Backend: hostID, ID: "s-shared"})
		bgReturnedID = ah.hub.OpenBackground(BackgroundOpenSpec{Backend: hostID, SessionID: "s-shared"}, func(id string, err error) {
			if err != nil {
				t.Errorf("OpenBackground err: %v", err)
			}
			bgDone <- id
		})
	})
	<-openEntered
	close(releaseOpen)

	gotBgID := <-bgDone
	if fgID == "" || bgReturnedID != fgID || gotBgID != fgID {
		t.Fatalf("merged convID mismatch: fg=%q bgRet=%q bgDone=%q", fgID, bgReturnedID, gotBgID)
	}
	if n := openCount.Load(); n != 1 {
		t.Fatalf("expected 1 conv.open call, got %d", n)
	}
	ah.do(func() {
		ch := ah.hub.Conv(fgID)
		if ch == nil || !ch.KeepAlive || !ch.Foreground || ch.Conv == nil {
			t.Fatalf("merged entry state unexpected: %+v", ch)
		}
	})
}

// 2. 焦点与 keepAlive 解耦：
//   - 带 keepAlive 的对话切进前台查看后再切出，即使已变闲仍保留在 convTable 后台直到显式 Leave；
//   - 普通对话（keepAlive=false）离焦时闲置立即释放，开启 trackRunning 且忙时停放。
func TestConvTableKeepAliveSurvivesFocusAndDefocus(t *testing.T) {
	h, d := newSyncHub(t)
	h.SetTrackRunning(true)
	remote := mustAddHostVia(t, h, "me@srv", sshlink.ViaDirect)
	h.Start()

	bgID := mustOpenBackground(t, h, BackgroundOpenSpec{
		Backend:    remote.ID,
		SessionID:  "s-sched",
		Unattended: &Unattended{RunID: "r1", Name: "巡检", Source: "schedule"},
	})
	// 变为空闲
	link := d.Chat(remote.ID)
	bgConv := h.Conv(bgID).Conv
	link.Push(`{"type":"conv.state","conv":"` + bgConv.Name() + `","full":true,"session":"s-sched","busy":false}`)
	link.Took()

	// 切进前台查看，再切到另一个普通对话 s-other
	if !h.Focus(bgID) {
		t.Fatal("Focus(bgID) failed")
	}
	if h.ForegroundID() != bgID {
		t.Fatalf("ForegroundID = %q, want %q", h.ForegroundID(), bgID)
	}
	otherID := h.OpenSession(hostlink.Session{Backend: remote.ID, ID: "s-other"})
	if h.ForegroundID() != otherID {
		t.Fatalf("ForegroundID = %q, want %q", h.ForegroundID(), otherID)
	}

	// s-sched 虽已闲置但有 keepAlive，离焦后必须继续保留且不发 conv.close
	if ch := h.Conv(bgID); ch == nil || !ch.KeepAlive || ch.Foreground || ch.Conv != bgConv {
		t.Fatalf("keepAlive conv should survive defocus while idle: %+v", ch)
	}
	if findCall(link.Took(), "conv.close") != nil {
		t.Fatal("keepAlive conv must not be closed on defocus")
	}

	// 普通对话 s-other 闲置离焦后立即释放关闭
	thirdID := h.OpenSession(hostlink.Session{Backend: remote.ID, ID: "s-third"})
	if h.ForegroundID() != thirdID {
		t.Fatalf("ForegroundID = %q, want %q", h.ForegroundID(), thirdID)
	}
	if h.Conv(otherID) != nil {
		t.Fatalf("idle non-keepAlive conv should be released on defocus: %+v", h.Conv(otherID))
	}
	if findCall(link.Took(), "conv.close") == nil {
		t.Fatal("expected conv.close for idle non-keepAlive conv on defocus")
	}

	// 显式 Leave 清除 keepAlive 后，闲置的 s-sched 立即关闭
	h.Leave(bgID, false, nil)
	if h.Conv(bgID) != nil {
		t.Fatalf("keepAlive conv should close after explicit Leave: %+v", h.Conv(bgID))
	}
}

// 3. WaitReady / RunOnConv 超时与启动执行在 Hub 主循环内严格原子互斥：超时后即使打开最终返回也绝不晚发 do(ctx, conv)。
func TestWaitReadyTimeoutMutuallyExclusiveWithExecution(t *testing.T) {
	d := hubtest.NewDevices()
	openEntered := make(chan struct{})
	releaseOpen := make(chan struct{})
	d.OnChat = func(l *hubtest.ChatLink) {
		l.Connect()
		l.OnCall(func(c hubtest.Call) (json.RawMessage, error) {
			if c.Method == "conv.open" {
				close(openEntered)
				<-releaseOpen
			}
			return nil, nil
		})
	}
	ah := newAsyncHub(t, testPorts(d))
	var convID string
	ah.do(func() {
		x, err := ah.hub.AddHost("srv", "", d.Found("srv"))
		if err != nil {
			t.Fatal(err)
		}
		convID = ah.hub.OpenSession(hostlink.Session{Backend: x.ID, ID: "s-slow"})
	})
	<-openEntered

	var executed atomic.Bool
	runDone := make(chan error, 1)
	ctx, cancel := context.WithCancel(context.Background())
	ah.do(func() {
		ah.hub.RunOnConv(ctx, convID, func(_ context.Context, _ *chat.Conversation) error {
			executed.Store(true)
			return nil
		}, func(err error) {
			runDone <- err
		})
	})

	// 在打开完成前取消共享 ctx，确认先收到取消错误
	cancel()
	select {
	case err := <-runDone:
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("RunOnConv err = %v, want context.Canceled", err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("RunOnConv did not unblock on ctx cancel")
	}

	// 放行迟到的 conv.open：绝不能再晚发执行
	close(releaseOpen)
	ah.waitFor(t, 3*time.Second, "open settled", func() bool {
		ch := ah.hub.Conv(convID)
		return ch != nil && !ch.Opening && ch.Conv != nil
	})
	if executed.Load() {
		t.Fatal("RunOnConv executed do(ctx, conv) after WaitReady ctx was canceled")
	}
}

// 4. 全量遍历（SetPhoneConfig 与 SetAway）不再遗漏正在 convOpening 中的在途对话。
func TestFullTraversalCoversInFlightOpeningConversations(t *testing.T) {
	d := hubtest.NewDevices()
	openEntered := make(chan struct{})
	releaseOpen := make(chan struct{})
	var mu sync.Mutex
	var optionsCalls []hubtest.Call
	d.OnChat = func(l *hubtest.ChatLink) {
		l.Connect()
		l.OnCall(func(c hubtest.Call) (json.RawMessage, error) {
			switch c.Method {
			case "conv.open":
				close(openEntered)
				<-releaseOpen
			case "conv.options":
				mu.Lock()
				optionsCalls = append(optionsCalls, c)
				mu.Unlock()
			}
			return nil, nil
		})
	}
	ah := newAsyncHub(t, testPorts(d))
	var convID string
	ah.do(func() {
		x, err := ah.hub.AddHost("srv", "", d.Found("srv"))
		if err != nil {
			t.Fatal(err)
		}
		convID = ah.hub.OpenSession(hostlink.Session{Backend: x.ID, ID: "s-inflight"})
	})
	<-openEntered

	// 在 conv.open 仍在途期间同时更新手机工具配置与 away 状态
	ah.do(func() {
		ah.hub.SetPhoneConfig(chat.OpenOptions{Phone: true, MCPConfig: json.RawMessage(`{"mcpServers":{"phone":{"type":"sdk"}}}`)})
		ah.hub.SetAway(true)
	})
	close(releaseOpen)

	ah.waitFor(t, 3*time.Second, "in-flight conv receives updated options", func() bool {
		ch := ah.hub.Conv(convID)
		if ch == nil || ch.Conv == nil {
			return false
		}
		mu.Lock()
		defer mu.Unlock()
		for _, c := range optionsCalls {
			raw := c.JSON()
			if strings.Contains(raw, `"phone":true`) && strings.Contains(raw, `"away":true`) {
				return true
			}
		}
		return false
	})
}
