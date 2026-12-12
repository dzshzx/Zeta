package hub

import (
	"encoding/json"
	"errors"
	"slices"
	"testing"

	"github.com/dzshzx/Zeta/client/hostlink"
	"github.com/dzshzx/Zeta/hub/hubtest"
	"github.com/dzshzx/Zeta/hub/settings"
)

func boolPtr(v bool) *bool { return &v }

func TestHostLeasesVisibilityMatrix(t *testing.T) {
	cases := []struct {
		name           string
		away           bool
		watching       bool
		silent         bool
		grace          bool
		keepAlive      bool
		phoneInFlight  bool
		remoteInFlight bool
		wantWatch      bool
		wantLeases     HostLease
	}{
		{
			name:       "UnlockedFG_Idle",
			wantWatch:  true,
			wantLeases: LeaseUIView,
		},
		{
			name:       "Background_Idle",
			away:       true,
			wantWatch:  false,
			wantLeases: 0,
		},
		{
			name:       "ScreenOff_Grace10s_Idle",
			away:       true,
			silent:     true,
			grace:      true,
			wantWatch:  true,
			wantLeases: LeaseGrace,
		},
		{
			name:       "ScreenOff_AfterGrace_Idle",
			away:       true,
			silent:     true,
			grace:      false,
			wantWatch:  false,
			wantLeases: 0,
		},
		{
			name:       "ScreenOff_AfterGrace_KeepAlive",
			away:       true,
			silent:     true,
			grace:      false,
			keepAlive:  true,
			wantWatch:  false,
			wantLeases: LeaseRemoteActive,
		},
		{
			name:          "ScreenOff_AfterGrace_PhoneInFlight",
			away:          true,
			silent:        true,
			grace:         false,
			phoneInFlight: true,
			wantWatch:     false,
			wantLeases:    LeasePhoneInFlight,
		},
		{
			name:           "ScreenOff_AfterGrace_RPCInFlight",
			away:           true,
			silent:         true,
			grace:          false,
			remoteInFlight: true,
			wantWatch:      false,
			wantLeases:     LeaseRPCInFlight,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f := newChatFixture(t)
			h, d, id := f.hub, f.devices, f.id
			h.Start()

			if tc.keepAlive {
				mustOpenBackground(t, h, BackgroundOpenSpec{Backend: id, SessionID: "s-ka"})
			} else if tc.phoneInFlight || tc.remoteInFlight {
				h.NewChat()
				conn := h.conns[id]
				if tc.phoneInFlight {
					conn.phoneInFlight.Store(1)
				}
				if tc.remoteInFlight {
					conn.remoteInFlight.Store(1)
				}
			}

			h.SetPresence(tc.away, boolPtr(tc.watching), boolPtr(tc.silent), boolPtr(tc.grace))

			gotWatch := slices.Contains(d.Watching(), id)
			if gotWatch != tc.wantWatch {
				t.Fatalf("watching=%v, want %v", gotWatch, tc.wantWatch)
			}
			gotLeases := h.HostLeases(id)
			if gotLeases != tc.wantLeases {
				t.Fatalf("HostLeases=%08b, want %08b", gotLeases, tc.wantLeases)
			}
		})
	}
}

func TestGraceKeepsWatchAndConnAndDropsCleanlyOnExpiry(t *testing.T) {
	f := newChatFixture(t)
	h, d, id := f.hub, f.devices, f.id
	h.Start()
	h.OpenSession(hostlink.Session{Backend: id, ID: "s-1", Cwd: "/w"})
	link := f.link()
	openedBefore := d.Opened(id)

	h.SetPresence(true, boolPtr(false), boolPtr(true), boolPtr(true))
	if !slices.Contains(d.Watching(), id) {
		t.Fatal("grace=true 期间不应拆掉 WatchSessions")
	}
	if link.Closed() {
		t.Fatal("grace=true 期间不应关闭 chatConn")
	}

	h.SetPresence(false, boolPtr(false), boolPtr(false), boolPtr(false))
	if d.Opened(id) != openedBefore {
		t.Fatalf("宽限期内解锁触发了重连：opened %d -> %d", openedBefore, d.Opened(id))
	}

	h.SetPresence(true, boolPtr(false), boolPtr(true), boolPtr(true))
	h.SetPresence(true, boolPtr(false), boolPtr(true), boolPtr(false))
	if slices.Contains(d.Watching(), id) {
		t.Fatal("grace=false 后应关闭 WatchSessions")
	}
	if !link.Closed() {
		t.Fatal("grace=false 且无活跃租约后应关闭 chatConn")
	}
	dropped := d.IdleDropped()
	if len(dropped) != 1 || !slices.Equal(dropped[0], []string{id}) {
		t.Fatalf("grace=false 后应对空闲远端主机只调用一次 DropIdle([%s])，实际=%v", id, dropped)
	}
	for _, c := range link.Took() {
		if c.Method == "conv.close" {
			t.Fatalf("关闭整条空闲 chatConn 时不应再发异步 conv.close: %+v", c)
		}
	}

	h.SetPresence(false, boolPtr(false), boolPtr(false), boolPtr(false))
	if !slices.Contains(d.Watching(), id) {
		t.Fatal("解锁后应重新订阅 WatchSessions")
	}
	h.SetSilent(true)
	if slices.Contains(d.Watching(), id) {
		t.Fatal("SetSilent(true) 无宽限时必须关闭 WatchSessions")
	}
}

func TestPhoneInFlightProtectsConnUntilPhoneReply(t *testing.T) {
	f := newChatFixture(t)
	h, d, id := f.hub, f.devices, f.id
	h.Start()
	h.NewChat()
	link := f.link()
	conn := h.conns[id]
	conn.phoneInFlight.Store(1)

	h.SetPresence(true, boolPtr(false), boolPtr(true), boolPtr(false))
	if link.Closed() {
		t.Fatal("phoneInFlight > 0 时锁屏绝不可关闭 chatConn")
	}

	var replyErr error
	h.PhoneReply(id, "req-1", json.RawMessage(`{"ok":true}`), func(err error) {
		replyErr = err
	})
	if replyErr != nil {
		t.Fatalf("PhoneReply: %v", replyErr)
	}
	if !link.Closed() {
		t.Fatal("PhoneReply 归零且仍处锁屏态后应立即关闭空闲 chatConn")
	}
	if len(d.IdleDropped()) == 0 {
		t.Fatal("PhoneReply 归零后应调用 DropIdle 清理远端底层连接")
	}
}

func TestUnwatchPreservesActivityBaselineAndAlertsOnReconnect(t *testing.T) {
	f := newChatFixture(t)
	h, d, id := f.hub, f.devices, f.id
	h.Start()

	var alerts []Alert
	h.OnAlert(func(a Alert) { alerts = append(alerts, a) })

	d.PushActivity(id, map[string]hostlink.Activity{
		"s-bg": {State: "answering", TurnEnd: 100},
	})
	h.SetPresence(true, boolPtr(false), boolPtr(true), boolPtr(false))
	if slices.Contains(d.Watching(), id) {
		t.Fatal("锁屏后应断开 WatchSessions")
	}

	h.SetPresence(false, boolPtr(false), boolPtr(false), boolPtr(false))
	d.PushActivity(id, map[string]hostlink.Activity{
		"s-bg": {State: "idle", TurnEnd: 200, TurnOutcome: "done", TurnPreview: "completed"},
	})

	found := false
	for _, a := range alerts {
		if a.Kind == AlertFinished && a.Session.ID == "s-bg" {
			found = true
		}
	}
	if !found {
		t.Fatalf("重连后应按 lastKnownActivity 基线补发 AlertFinished，实际 alerts=%+v", alerts)
	}
}

func TestBlankUnstartedConvClearsKeyOnParkAvoidingConversationGone(t *testing.T) {
	f := newChatFixture(t)
	h, d, id := f.hub, f.devices, f.id
	h.Start()

	var openKeys []string
	d.OnChat = func(l *hubtest.ChatLink) {
		l.Connect()
		l.OnCall(func(c hubtest.Call) (json.RawMessage, error) {
			if c.Method == "conv.open" {
				k, _ := c.Params["key"].(string)
				openKeys = append(openKeys, k)
				l.Push(`{"type":"conv.state","conv":"` + c.Conv() + `","key":"k-temp","full":true,"busy":false}`)
			}
			return nil, nil
		})
	}

	fgID := h.NewChat()
	_ = id
	h.SetPresence(true, boolPtr(false), boolPtr(true), boolPtr(false))

	e := h.convs.get(fgID)
	if e == nil || e.status != convParked {
		t.Fatalf("空白对话应已停泊，实际: %+v", e)
	}
	if e.key != "" {
		t.Fatalf("未落盘空白对话停泊后应清空临时 key，实际 key=%q", e.key)
	}

	openKeys = nil
	h.SetPresence(false, boolPtr(false), boolPtr(false), boolPtr(false))
	if len(openKeys) == 0 || openKeys[0] != "" {
		t.Fatalf("解锁重开空白页不应携带过期 key，实际 openKeys=%v", openKeys)
	}
}

func TestKeepAliveAndLocalProtectedOnScreenOff(t *testing.T) {
	f := newChatFixture(t)
	h, d, id := f.hub, f.devices, f.id
	h.Start()

	bgID := mustOpenBackground(t, h, BackgroundOpenSpec{Backend: id, SessionID: "s-sched"})
	link := f.link()

	h.SetPresence(true, boolPtr(false), boolPtr(true), boolPtr(false))
	if link.Closed() {
		t.Fatal("KeepAlive 定时任务所在主机在锁屏时绝不可关闭 chatConn")
	}
	if ch := h.Conv(bgID); ch == nil || ch.Conv == nil || ch.Parked {
		t.Fatalf("KeepAlive 对话在锁屏时不应被停泊或移除: %+v", ch)
	}
	for _, batch := range d.IdleDropped() {
		if slices.Contains(batch, id) || slices.Contains(batch, settings.Local) {
			t.Fatalf("DropIdle 不得包含活跃 KeepAlive 主机或 local: %v", batch)
		}
	}
}

func TestBusyConvRetainsLeaseAcrossDisconnectWhileSilentAndReconcilesAfterFinish(t *testing.T) {
	f := newChatFixture(t)
	h, d, id := f.hub, f.devices, f.id
	h.Start()

	fgID := h.OpenSession(hostlink.Session{Backend: id, ID: "s-busy", Cwd: "/w"})
	link := f.link()
	conv := h.Conv(fgID).Conv
	link.Push(`{"type":"conv.state","conv":"` + conv.Name() + `","session":"s-busy","full":true,"busy":true}`)

	h.SetPresence(true, boolPtr(false), boolPtr(true), boolPtr(false))
	if link.Closed() {
		t.Fatal("回答中的对话在锁屏时不应关闭 chatConn")
	}
	if !h.HostLeases(id).Has(LeaseRemoteActive) {
		t.Fatalf("回答中的对话应持有 LeaseRemoteActive，实际=%08b", h.HostLeases(id))
	}

	link.Drop("network reset")
	h.reconcileHost(id)
	if link.Closed() {
		t.Fatal("回答中的对话断线等待重连期间，reconcileHost 不得关闭 chatConn")
	}
	if !h.HostLeases(id).Has(LeaseRemoteActive) {
		t.Fatalf("回答中的对话断线等待重连期间应保持 LeaseRemoteActive，实际=%08b", h.HostLeases(id))
	}
	if e := h.convs.get(fgID); e == nil || e.status != convReady {
		t.Fatalf("回答中的对话断线等待重连期间不应被停泊，实际=%+v", e)
	}

	h.SetPresence(true, boolPtr(false), boolPtr(false), boolPtr(false))
	if h.parkableForeground() != nil {
		t.Fatal("亮屏退后台时不得停泊断线前仍在回答的前台对话")
	}
	if link.Closed() {
		t.Fatal("切到亮屏退后台时不得关闭正在重连的 chatConn")
	}

	h.SetPresence(true, boolPtr(false), boolPtr(true), boolPtr(false))
	link.OnCall(func(c hubtest.Call) (json.RawMessage, error) {
		if c.Method == "conv.open" {
			link.Push(`{"type":"conv.state","conv":"` + c.Conv() + `","session":"s-busy","full":true,"busy":false}`)
		}
		return nil, nil
	})
	link.Connect()
	if !link.Closed() {
		t.Fatal("重连后确认远端已 idle，锁屏下应立即关闭空闲 chatConn")
	}
	if e := h.convs.get(fgID); e == nil || e.status != convParked {
		t.Fatalf("重连后确认远端已 idle，应停泊对话，实际=%+v", e)
	}
	if len(d.IdleDropped()) == 0 {
		t.Fatal("重连后关闭空闲远端连接应触发 DropIdle")
	}
}

func TestDropAllGreetedAndReattachRecoverFailedWatchAndForegroundConv(t *testing.T) {
	f := newChatFixture(t)
	h, d, id := f.hub, f.devices, f.id
	h.Start()

	failOpen := true
	d.OnChat = func(l *hubtest.ChatLink) {
		l.OnCall(func(c hubtest.Call) (json.RawMessage, error) {
			if c.Method == "conv.open" && failOpen {
				return nil, errors.New("network unreachable")
			}
			return nil, nil
		})
		if !failOpen {
			l.Connect()
		}
	}

	fgID := h.OpenSession(hostlink.Session{Backend: id, ID: "s-1", Cwd: "/w"})
	if e := h.convs.get(fgID); e == nil || e.status != convFailed || e.problem == nil {
		t.Fatalf("首次打开失败应进入带 problem 的 convFailed，实际=%+v", e)
	}
	d.Fail(id, "network unreachable")
	openedBefore := d.Opened(id)

	failOpen = false
	h.DropAll()
	if d.Opened(id) != openedBefore {
		t.Fatalf("DropAll 本身不应重建 WatchSessions（避免 Close 泄漏）：opened %d -> %d", openedBefore, d.Opened(id))
	}
	h.RecoverDeadLinks()
	if d.Opened(id) <= openedBefore {
		t.Fatalf("RecoverDeadLinks 应重建失败的 WatchSessions：opened %d -> %d", openedBefore, d.Opened(id))
	}
	if e := h.convs.get(fgID); e == nil || e.status != convReady {
		t.Fatalf("RecoverDeadLinks 应自动重开前台失败对话，实际=%+v", e)
	}

	h.SetPresence(true, boolPtr(false), boolPtr(true), boolPtr(false))
	failOpen = true
	h.SetPresence(false, boolPtr(false), boolPtr(false), boolPtr(false))
	if e := h.convs.get(fgID); e == nil || e.status != convFailed {
		t.Fatalf("解锁首拨失败应进入 convFailed，实际=%+v", e)
	}
	failOpen = false
	h.SetPresence(true, boolPtr(false), boolPtr(false), boolPtr(false))
	h.SetPresence(false, boolPtr(false), boolPtr(false), boolPtr(false))
	if e := h.convs.get(fgID); e == nil || e.status != convReady {
		t.Fatalf("回前台 reattachParked 应自动重试 convFailed，实际=%+v", e)
	}

	h.SetPresence(true, boolPtr(false), boolPtr(true), boolPtr(false))
	failOpen = true
	h.SetPresence(false, boolPtr(false), boolPtr(false), boolPtr(false))
	if e := h.convs.get(fgID); e == nil || e.status != convFailed {
		t.Fatalf("应进入 convFailed，实际=%+v", e)
	}
	failOpen = false
	d.Greet(id, "box")
	if e := h.convs.get(fgID); e == nil || e.status != convReady {
		t.Fatalf("WatchSessions 重连 greeted 后应自动重开前台 convFailed，实际=%+v", e)
	}

	if err := h.SetConnected(id, false); err != nil {
		t.Fatal(err)
	}
	openedOff := d.Opened(id)
	h.DropAll()
	h.RecoverDeadLinks()
	if d.Opened(id) != openedOff {
		t.Fatalf("手动断开的主机不应被 RecoverDeadLinks 重新 watch：%d -> %d", openedOff, d.Opened(id))
	}
	if e := h.convs.get(fgID); e != nil && e.status == convReady {
		t.Fatalf("手动断开的主机不应被 RecoverDeadLinks 重开对话: %+v", e)
	}
}

type fakeEndedCloser struct{ ended bool }

func (fakeEndedCloser) Close() error  { return nil }
func (f fakeEndedCloser) Ended() bool { return f.ended }

func TestWatchNeedsRebuildPrefersServeEndedOverProblemFlag(t *testing.T) {
	if !watchNeedsRebuild(fakeEndedCloser{ended: true}, false) {
		t.Fatal("已 Ended 的 Serve 即使异步 Problem 尚未到达也必须重建")
	}
	if watchNeedsRebuild(fakeEndedCloser{ended: false}, true) {
		t.Fatal("仍在退避存活的 Serve 即使有历史 Problem 也不应被 RecoverDeadLinks 重复拆建")
	}
	if !watchNeedsRebuild(nil, false) {
		t.Fatal("缺失的 watch 必须重建")
	}
}
