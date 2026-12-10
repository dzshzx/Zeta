package hub

import (
	"encoding/json"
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
