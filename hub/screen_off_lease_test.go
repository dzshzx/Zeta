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

// TestHostLeasesVisibilityMatrix 表驱动验证 6 类主机租约（VisibilityState × LeaseSet）核心不变量。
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

// TestGraceKeepsWatchAndConnAndDropsCleanlyOnExpiry 验证锁屏宽限期保留连接、到期只触发一次 DropIdle，且无宽限 SetSilent 立即停止 WatchSessions。
func TestGraceKeepsWatchAndConnAndDropsCleanlyOnExpiry(t *testing.T) {
	f := newChatFixture(t)
	h, d, id := f.hub, f.devices, f.id
	h.Start()
	h.OpenSession(hostlink.Session{Backend: id, ID: "s-1", Cwd: "/w"})
	link := f.link()
	openedBefore := d.Opened(id)

	// 进入 10s 宽限期：不拆 WatchSessions，不关 chatConn
	h.SetPresence(true, boolPtr(false), boolPtr(true), boolPtr(true))
	if !slices.Contains(d.Watching(), id) {
		t.Fatal("grace=true 期间不应拆掉 WatchSessions")
	}
	if link.Closed() {
		t.Fatal("grace=true 期间不应关闭 chatConn")
	}

	// 10s 内解锁：0ms 瞬时恢复，不重新 Open WatchSessions
	h.SetPresence(false, boolPtr(false), boolPtr(false), boolPtr(false))
	if d.Opened(id) != openedBefore {
		t.Fatalf("宽限期内解锁触发了重连：opened %d -> %d", openedBefore, d.Opened(id))
	}

	// 再次息屏并满 10s 撤销 grace：停泊对话、关 WatchSessions、关 chatConn 并调用 DropIdle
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

// TestPhoneInFlightProtectsConnUntilPhoneReply 验证在途 phone.call 保护远端 chatConn 不被锁屏断连，PhoneReply 归零后立即断连。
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

// TestUnwatchPreservesActivityBaselineAndAlertsOnReconnect 验证锁屏 unwatch 保留忙闲基线，解锁重连收到结束快照时补发 AlertFinished。
func TestUnwatchPreservesActivityBaselineAndAlertsOnReconnect(t *testing.T) {
	f := newChatFixture(t)
	h, d, id := f.hub, f.devices, f.id
	h.Start()

	var alerts []Alert
	h.OnAlert(func(a Alert) { alerts = append(alerts, a) })

	d.PushActivity(id, map[string]hostlink.Activity{
		"s-bg": {State: "answering", TurnEnd: 100},
	})
	// 锁屏断开 WatchSessions
	h.SetPresence(true, boolPtr(false), boolPtr(true), boolPtr(false))
	if slices.Contains(d.Watching(), id) {
		t.Fatal("锁屏后应断开 WatchSessions")
	}

	// 解锁重连，期间 s-bg 已完成一轮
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

// TestBlankUnstartedConvClearsKeyOnParkAvoidingConversationGone 验证未落盘空白对话停泊时清空临时 key，解锁重开不携带过期 key。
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

	// 解锁重开：发出的 conv.open 不得带过期 key
	openKeys = nil
	h.SetPresence(false, boolPtr(false), boolPtr(false), boolPtr(false))
	if len(openKeys) == 0 || openKeys[0] != "" {
		t.Fatalf("解锁重开空白页不应携带过期 key，实际 openKeys=%v", openKeys)
	}
}

// TestKeepAliveAndLocalProtectedOnScreenOff 验证锁屏到期时 KeepAlive 远端任务保持不断连，且本机 local 不触发远端 DropIdle。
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

// TestBusyConvRetainsLeaseAcrossDisconnectWhileSilentAndReconcilesAfterFinish 验证锁屏或退后台时，
// 进行中的远端对话遇到瞬时断线（disconnected 清掉 UI busy）仍保留 LeaseRemoteActive 租约，不被误停泊或拆断 chatConn；
// 重连后若远端已回复完毕（busy=false），再干净停泊并关闭空闲连接。
func TestBusyConvRetainsLeaseAcrossDisconnectWhileSilentAndReconcilesAfterFinish(t *testing.T) {
	f := newChatFixture(t)
	h, d, id := f.hub, f.devices, f.id
	h.Start()

	fgID := h.OpenSession(hostlink.Session{Backend: id, ID: "s-busy", Cwd: "/w"})
	link := f.link()
	conv := h.Conv(fgID).Conv
	link.Push(`{"type":"conv.state","conv":"` + conv.Name() + `","session":"s-busy","full":true,"busy":true}`)

	// 锁屏无宽限：因对话正在回答，保留连接与租约
	h.SetPresence(true, boolPtr(false), boolPtr(true), boolPtr(false))
	if link.Closed() {
		t.Fatal("回答中的对话在锁屏时不应关闭 chatConn")
	}
	if !h.HostLeases(id).Has(LeaseRemoteActive) {
		t.Fatalf("回答中的对话应持有 LeaseRemoteActive，实际=%08b", h.HostLeases(id))
	}

	// 锁屏期间发生瞬时网络断线：虽然 disconnected() 会清掉展示态 busy，但重连恢复前绝不可误杀 chatConn 或停泊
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

	// 亮屏退后台时同样不得停泊正在重连的忙碌对话
	h.SetPresence(true, boolPtr(false), boolPtr(false), boolPtr(false))
	if h.parkableForeground() != nil {
		t.Fatal("亮屏退后台时不得停泊断线前仍在回答的前台对话")
	}
	if link.Closed() {
		t.Fatal("切到亮屏退后台时不得关闭正在重连的 chatConn")
	}

	// 回到锁屏无宽限，模拟重连成功且远端已结束本轮（busy=false）：此时应立即清理租约、停泊并关闭空闲连接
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

// TestDropAllGreetedAndReattachRecoverFailedWatchAndForegroundConv 验证冷拆后首拨失败（watches 报错 + 前台 convFailed）时，
// 网络恢复 DropAll、WatchSessions 重连 greeted 以及回前台 reattachParked 都能自动恢复，且不误触手动断开的主机。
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

	// 1. 网络恢复 DropAll 仅断开旧连接（不误在关闭路径重拉订阅）；随后的 RecoverDeadLinks 重建报错的 watch 并重开前台失败对话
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

	// 2. 锁屏停泊后解锁首拨失败进入 convFailed，再次切后台回前台（reattachParked）应自动重开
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

	// 3. 长断网导致前台 convFailed 后，WatchSessions 自动重连收到 greeted 时应自动重开前台对话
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

	// 4. 手动断开的主机绝不被 DropAll / RecoverDeadLinks 自动重开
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

// TestWatchNeedsRebuildPrefersServeEndedOverProblemFlag 验证实现 Ended() 的真实 Serve 优先按 Ended() 判定，
// 不被尚未落盘的异步 h.problems 掩盖，也不误拆仍在退避中的存活 Serve。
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
