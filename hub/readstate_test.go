package hub

import (
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/dzshzx/Zeta/client/hostlink"
	"github.com/dzshzx/Zeta/helper/sessionproto"
	"github.com/dzshzx/Zeta/hub/chat"
	"github.com/dzshzx/Zeta/hub/chat/items"
	"github.com/dzshzx/Zeta/hub/hubtest"
)

func TestReadStateFullSnapshotNoPopupStorm(t *testing.T) {
	d := hubtest.NewDevices()
	d.OnChat = func(l *hubtest.ChatLink) { l.Connect() }
	h, _ := newHub(t, d)
	a, _ := h.AddHost("a", "", d.Found("a"))

	var alerts []Alert
	var events []ConvEvent
	h.OnAlert(func(al Alert) { alerts = append(alerts, al) })
	h.OnConvEvent(func(ev ConvEvent) { events = append(events, ev) })

	// 冷启动全量快照：只同步未读角标与待办中心，绝不补发 AlertFinished。
	d.PushReadState(a.ID, hostlink.ReadStateUpdate{
		Full: true,
		Entries: map[string]hostlink.ReadStateEntry{
			"s1": {TurnEnd: 100, TurnOutcome: chat.OutcomeDone, TurnPreview: "历史未读一"},
			"s2": {TurnEnd: 200, TurnOutcome: chat.OutcomeFailed, TurnPreview: "历史未读二"},
			"s3": {TurnEnd: 300, TurnOutcome: chat.OutcomeDone, SeenAt: 300},
		},
	})
	if len(alerts) != 0 {
		t.Fatalf("full snapshot cold start must not emit alerts, got %+v", alerts)
	}
	if h.Status(hostlink.Session{Backend: a.ID, ID: "s1"}, Local{}).Activity != Unread {
		t.Fatal("s1 should be unread after full snapshot")
	}
	if h.Status(hostlink.Session{Backend: a.ID, ID: "s3"}, Local{}).Activity != Quiet {
		t.Fatal("s3 should not be unread when seen_at >= turn_end")
	}
	counts := h.ActiveTodoCounts(hostlink.Session{}, Local{})
	if counts.UnreadDone != 1 || counts.UnreadFailed != 1 {
		t.Fatalf("unexpected todo counts: %+v", counts)
	}

	// 重连全量快照：s1 已被另一台设备读掉、s2 被删、s4 新增历史未读。
	// s1 和 s2 应触发 AlertRead + EventSessionRead，s4 不应触发 AlertFinished。
	d.PushReadState(a.ID, hostlink.ReadStateUpdate{
		Full: true,
		Entries: map[string]hostlink.ReadStateEntry{
			"s1": {TurnEnd: 100, TurnOutcome: chat.OutcomeDone, SeenAt: 100},
			"s4": {TurnEnd: 400, TurnOutcome: chat.OutcomeDone, TurnPreview: "离线期间完成"},
		},
	})
	var readIDs []string
	for _, al := range alerts {
		if al.Kind == AlertFinished {
			t.Fatalf("full snapshot reconnect must not burst AlertFinished: %+v", alerts)
		}
		if al.Kind == AlertRead {
			readIDs = append(readIDs, al.Session.ID)
		}
	}
	slices.Sort(readIDs)
	if !slices.Equal(readIDs, []string{"s1", "s2"}) {
		t.Fatalf("expected AlertRead for [s1 s2], got %v (alerts=%+v)", readIDs, alerts)
	}
	var evReadIDs []string
	for _, ev := range events {
		if ev.Type == EventSessionRead {
			evReadIDs = append(evReadIDs, ev.SessionID)
		}
	}
	slices.Sort(evReadIDs)
	if !slices.Equal(evReadIDs, []string{"s1", "s2"}) {
		t.Fatalf("expected EventSessionRead for [s1 s2], got %v", evReadIDs)
	}
}

func TestReadStateAlertFinishedDedupAndSuppressedWhenAlreadyRead(t *testing.T) {
	d := hubtest.NewDevices()
	h, _ := newHub(t, d)
	a, _ := h.AddHost("a", "", d.Found("a"))

	var alerts []Alert
	h.OnAlert(func(al Alert) { alerts = append(alerts, al) })

	d.PushActivity(a.ID, map[string]hostlink.Activity{"s1": {State: "answering"}})
	d.PushReadState(a.ID, hostlink.ReadStateUpdate{
		Entries: map[string]hostlink.ReadStateEntry{
			"s1": {TurnEnd: 100, TurnOutcome: chat.OutcomeDone, TurnPreview: "完成1"},
		},
	})
	// 随后到达的 conv.activity 携带同一 TurnEnd，不应重复弹窗。
	d.PushActivity(a.ID, map[string]hostlink.Activity{
		"s1": {State: "idle", TurnEnd: 100, TurnOutcome: chat.OutcomeDone, TurnPreview: "完成1"},
	})
	if len(alerts) != 1 || alerts[0].Kind != AlertFinished {
		t.Fatalf("expected exactly 1 AlertFinished, got %+v", alerts)
	}

	// 若主机 readstate 已经标记 TurnEnd=200 已读，后续 conv.activity 到达也不应弹 AlertFinished。
	alerts = nil
	d.PushReadState(a.ID, hostlink.ReadStateUpdate{
		Entries: map[string]hostlink.ReadStateEntry{
			"s2": {TurnEnd: 200, TurnOutcome: chat.OutcomeDone, SeenAt: 200},
		},
	})
	d.PushActivity(a.ID, map[string]hostlink.Activity{"s2": {State: "answering"}})
	d.PushActivity(a.ID, map[string]hostlink.Activity{
		"s2": {State: "idle", TurnEnd: 200, TurnOutcome: chat.OutcomeDone, TurnPreview: "已被别处读掉"},
	})
	if len(alerts) != 0 {
		t.Fatalf("already-read session must not alert finished, got %+v", alerts)
	}
}

func TestReadStateAutoMarkGates(t *testing.T) {
	d := hubtest.NewDevices()
	openGate := make(chan struct{})
	d.OnChat = func(l *hubtest.ChatLink) {
		l.Connect()
		l.OnCall(func(c hubtest.Call) (json.RawMessage, error) {
			if c.Method == "conv.open" && c.Str("session") == "s1" {
				<-openGate
				l.Push(`{"type":"conv.state","conv":"` + c.Conv() + `","full":true,"session":"s1","busy":false,"loading_history":true,"turn_end":100}`)
			}
			return nil, nil
		})
	}
	ah := newAsyncHub(t, testPorts(d))
	var hostID, convID string
	var alerts []Alert
	var alertsMu sync.Mutex
	ah.do(func() {
		x, err := ah.hub.AddHost("a", "", d.Found("a"))
		if err != nil {
			t.Fatal(err)
		}
		hostID = x.ID
		ah.hub.Start()
		ah.hub.OnAlert(func(al Alert) {
			alertsMu.Lock()
			alerts = append(alerts, al)
			alertsMu.Unlock()
		})
		// 预置 SWR 快照，验证离线/加载中的快照绝不会触发自动已读。
		ah.hub.snapshotCache().Put(hostID, "s1", chat.Snapshot{
			State: chat.State{Session: "s1", Title: "快照", Harness: "agy"},
			Items: []items.Item{{Kind: "answer", ID: "i1", Text: "old"}},
			Cursor: chat.SyncCursor{
				Epoch:  "e1",
				Count:  1,
				Digest: "d1",
			},
		})
		d.PushReadState(hostID, hostlink.ReadStateUpdate{
			Full: true,
			Entries: map[string]hostlink.ReadStateEntry{
				"s1": {TurnEnd: 100, TurnOutcome: chat.OutcomeDone, TurnPreview: "未读"},
			},
		})
		// 先模拟窗口失焦与上翻。
		ah.hub.SetWindowFocused(false)
		convID = ah.hub.OpenSession(hostlink.Session{Backend: hostID, ID: "s1", Harness: "agy"})
		ah.hub.SetReadingAtBottom(false)
	})
	// 失焦绝不可触发退订 WatchSessions。
	if !slices.Contains(d.Watching(), hostID) {
		t.Fatal("SetWindowFocused(false) must not drop WatchSessions")
	}
	ah.do(func() {
		ch := ah.hub.Conv(convID)
		if ch == nil || ch.Conv == nil || ch.Conv.ReadyForRead() {
			t.Fatalf("SWR snapshot before conv.open completes must not be ReadyForRead: %+v", ch)
		}
		if got := ah.hub.Status(hostlink.Session{Backend: hostID, ID: "s1"}, Local{}).Activity; got != Unread {
			t.Fatalf("should remain Unread while opening SWR snapshot: %v", got)
		}
	})

	// 放行 conv.open，但 loading_history 仍为 true -> 仍不可标记已读。
	close(openGate)
	ah.waitFor(t, 3*time.Second, "conv ready", func() bool {
		ch := ah.hub.Conv(convID)
		return ch != nil && !ch.Opening && ch.Conv != nil
	})
	ah.do(func() {
		if ah.hub.Conv(convID).Conv.ReadyForRead() {
			t.Fatal("loading_history=true must not be ReadyForRead")
		}
		convName := ah.hub.Conv(convID).Conv.Name()
		d.Chat(hostID).Push(`{"type":"conv.state","conv":"` + convName + `","session":"s1","loading_history":false,"turn_end":100}`)
	})
	ah.waitFor(t, 3*time.Second, "loading_history=false received", func() bool {
		return !ah.hub.Conv(convID).Conv.State().LoadingHistory
	})
	ah.do(func() {
		if ah.hub.Conv(convID).Conv.ReadyForRead() {
			t.Fatal("conv.state(loading_history=false) without conv.items or items_sync=unchanged must not be ReadyForRead")
		}
		convName := ah.hub.Conv(convID).Conv.Name()
		d.Chat(hostID).Push(`{"type":"conv.items","conv":"` + convName + `","full":true,"items":[{"kind":"answer","id":"i2","text":"live"}]}`)
	})
	ah.waitFor(t, 3*time.Second, "ReadyForRead true", func() bool {
		return ah.hub.Conv(convID).Conv.ReadyForRead()
	})
	// 仍失焦且上翻 -> 侧栏与待办中心均保持未读（含 Current: true）。
	ah.do(func() {
		s1 := hostlink.Session{Backend: hostID, ID: "s1"}
		if got := ah.hub.Status(s1, Local{}).Activity; got != Unread {
			t.Fatalf("unfocused+scrolled-up should stay Unread, got %v", got)
		}
		active := ah.hub.ActiveChats(s1, Local{})
		if len(active) != 1 || !active[0].Unread || !active[0].Current {
			t.Fatalf("Todo Center should include unread foreground when unfocused/scrolled-up: %+v", active)
		}
		// 仅聚焦但仍在上翻 -> 依旧保持未读。
		ah.hub.SetWindowFocused(true)
		if got := ah.hub.Status(s1, Local{}).Activity; got != Unread {
			t.Fatalf("scrolled-up should stay Unread even when focused, got %v", got)
		}
		// 滚动回底部，但远端此时已有 T2=200 而本端只观测到 T1=100 -> 仅推进到 100，T2 保持未读！
		d.PushReadState(hostID, hostlink.ReadStateUpdate{
			Entries: map[string]hostlink.ReadStateEntry{
				"s1": {TurnEnd: 200, TurnOutcome: chat.OutcomeDone, TurnPreview: "新回复"},
			},
		})
	})
	ah.waitFor(t, 3*time.Second, "host T2=200 received before scroll bottom", func() bool {
		return ah.hub.readState[hostID]["s1"].TurnEnd == 200
	})
	ah.do(func() {
		ah.hub.SetReadingAtBottom(true)
	})
	ah.waitFor(t, 3*time.Second, "mark_read clamped to observed 100", func() bool {
		rs := d.ReadState(hostID)
		return rs["s1"].SeenAt == 100
	})
	ah.do(func() {
		s1 := hostlink.Session{Backend: hostID, ID: "s1"}
		if got := ah.hub.Status(s1, Local{}).Activity; got != Unread {
			t.Fatalf("T2=200 must stay Unread while observed=100, got %v", got)
		}
		// 当 !hasEventHandler 时，conv.turn(finished, turn_end=200) 也必须触发因果追平并自动已读。
		convName := ah.hub.Conv(convID).Conv.Name()
		d.Chat(hostID).Push(`{"type":"conv.turn","conv":"` + convName + `","phase":"finished","outcome":"done","turn_end":200}`)
	})
	ah.waitFor(t, 3*time.Second, "T2 auto-marked read on conv.turn", func() bool {
		return d.ReadState(hostID)["s1"].SeenAt == 200
	})
	ah.do(func() {
		if got := ah.hub.Status(hostlink.Session{Backend: hostID, ID: "s1"}, Local{}).Activity; got != Quiet {
			t.Fatalf("T2 should be Quiet after auto-mark-read, got %v", got)
		}
	})
	alertsMu.Lock()
	defer alertsMu.Unlock()
	foundRead := false
	for _, al := range alerts {
		if al.Kind == AlertRead && al.Session.ID == "s1" {
			foundRead = true
		}
	}
	if !foundRead {
		t.Fatalf("expected AlertRead for s1, got %+v", alerts)
	}
}

func TestReadStateDelayedMarkReadDoesNotSwallowNewTurn(t *testing.T) {
	d := hubtest.NewDevices()
	markStarted := make(chan int64, 4)
	releaseFirst := make(chan struct{})
	var mu sync.Mutex
	var markTargets []int64
	callIdx := 0
	d.Handle("readstate.mark_read", func(l *hubtest.ChatLink, c hubtest.Call) (json.RawMessage, error) {
		upTo := int64(c.Uint64("up_to"))
		mu.Lock()
		callIdx++
		idx := callIdx
		markTargets = append(markTargets, upTo)
		mu.Unlock()
		markStarted <- upTo
		if idx == 1 {
			<-releaseFirst
		}
		// 模拟主机按单调水位钳制：只推进到 upTo。
		rs := d.ReadState(l.Host)
		cur := rs[c.Str("session")]
		if upTo > cur.SeenAt && upTo <= cur.TurnEnd {
			cur.SeenAt = upTo
			if cur.SeenAt >= cur.TurnEnd {
				cur.TurnPreview = ""
			}
			d.PushReadState(l.Host, hostlink.ReadStateUpdate{
				Entries: map[string]hostlink.ReadStateEntry{c.Str("session"): cur},
			})
		}
		return hubtest.JSON(cur)
	})
	d.OnChat = func(l *hubtest.ChatLink) { l.Connect() }

	ah := newAsyncHub(t, testPorts(d))
	var hostID string
	var alerts []Alert
	var alertsMu sync.Mutex
	ah.do(func() {
		x, err := ah.hub.AddHost("a", "", d.Found("a"))
		if err != nil {
			t.Fatal(err)
		}
		hostID = x.ID
		ah.hub.Start()
		ah.hub.OnAlert(func(al Alert) {
			alertsMu.Lock()
			alerts = append(alerts, al)
			alertsMu.Unlock()
		})
		d.PushReadState(hostID, hostlink.ReadStateUpdate{
			Full: true,
			Entries: map[string]hostlink.ReadStateEntry{
				"s1": {TurnEnd: 100, TurnOutcome: chat.OutcomeDone, TurnPreview: "第一轮"},
			},
		})
	})
	ah.waitFor(t, 3*time.Second, "T1 received", func() bool {
		return ah.hub.readState[hostID]["s1"].TurnEnd == 100
	})
	ah.do(func() {
		ah.hub.MarkSeen(hostlink.Session{Backend: hostID, ID: "s1"})
	})
	if got := <-markStarted; got != 100 {
		t.Fatalf("first mark_read upTo = %d, want 100", got)
	}
	// T1 请求仍在途时，T2=200 到达。
	ah.do(func() {
		d.PushReadState(hostID, hostlink.ReadStateUpdate{
			Entries: map[string]hostlink.ReadStateEntry{
				"s1": {TurnEnd: 200, TurnOutcome: chat.OutcomeDone, TurnPreview: "第二轮"},
			},
		})
	})
	ah.waitFor(t, 3*time.Second, "T2 received while T1 in flight", func() bool {
		return ah.hub.readState[hostID]["s1"].TurnEnd == 200
	})
	close(releaseFirst)
	ah.waitFor(t, 3*time.Second, "delayed T1 reply processed", func() bool {
		return d.ReadState(hostID)["s1"].SeenAt == 100 && len(ah.hub.readInFlight) == 0
	})
	ah.do(func() {
		if got := ah.hub.Status(hostlink.Session{Backend: hostID, ID: "s1"}, Local{}).Activity; got != Unread {
			t.Fatalf("delayed mark_read(100) must not swallow T2=200, got %v", got)
		}
	})
	alertsMu.Lock()
	hasT2Alert := false
	for _, al := range alerts {
		if al.Kind == AlertFinished && al.Preview == "第二轮" {
			hasT2Alert = true
		}
	}
	alertsMu.Unlock()
	if !hasT2Alert {
		t.Fatalf("expected AlertFinished for T2, got %+v", alerts)
	}
}

func TestReadStateFollowUpMarkReadWhileInFlight(t *testing.T) {
	d := hubtest.NewDevices()
	firstStarted := make(chan struct{})
	releaseFirst := make(chan struct{})
	var mu sync.Mutex
	var gotUpTo []int64
	d.Handle("readstate.mark_read", func(l *hubtest.ChatLink, c hubtest.Call) (json.RawMessage, error) {
		upTo := int64(c.Uint64("up_to"))
		mu.Lock()
		gotUpTo = append(gotUpTo, upTo)
		n := len(gotUpTo)
		mu.Unlock()
		if n == 1 {
			close(firstStarted)
			<-releaseFirst
		}
		rs := d.ReadState(l.Host)
		cur := rs[c.Str("session")]
		if upTo > cur.SeenAt {
			cur.SeenAt = min(upTo, cur.TurnEnd)
			d.PushReadState(l.Host, hostlink.ReadStateUpdate{
				Entries: map[string]hostlink.ReadStateEntry{c.Str("session"): cur},
			})
		}
		return hubtest.JSON(cur)
	})
	d.OnChat = func(l *hubtest.ChatLink) { l.Connect() }

	ah := newAsyncHub(t, testPorts(d))
	var hostID string
	ah.do(func() {
		x, _ := ah.hub.AddHost("a", "", d.Found("a"))
		hostID = x.ID
		ah.hub.Start()
		d.PushReadState(hostID, hostlink.ReadStateUpdate{
			Full: true,
			Entries: map[string]hostlink.ReadStateEntry{
				"s1": {TurnEnd: 100, TurnOutcome: chat.OutcomeDone, TurnPreview: "一"},
			},
		})
	})
	ah.waitFor(t, 3*time.Second, "T1 received", func() bool {
		return ah.hub.readState[hostID]["s1"].TurnEnd == 100
	})
	ah.do(func() {
		ah.hub.MarkSeen(hostlink.Session{Backend: hostID, ID: "s1"})
	})
	<-firstStarted
	ah.do(func() {
		d.PushReadState(hostID, hostlink.ReadStateUpdate{
			Entries: map[string]hostlink.ReadStateEntry{
				"s1": {TurnEnd: 200, TurnOutcome: chat.OutcomeDone, TurnPreview: "二"},
			},
		})
	})
	ah.waitFor(t, 3*time.Second, "T2 received", func() bool {
		return ah.hub.readState[hostID]["s1"].TurnEnd == 200
	})
	ah.do(func() {
		ah.hub.MarkSeen(hostlink.Session{Backend: hostID, ID: "s1"})
	})
	close(releaseFirst)
	ah.waitFor(t, 3*time.Second, "follow-up mark_read(200) completed", func() bool {
		return d.ReadState(hostID)["s1"].SeenAt == 200
	})
	mu.Lock()
	defer mu.Unlock()
	if !slices.Equal(gotUpTo, []int64{100, 200}) {
		t.Fatalf("expected [100 200] mark_read calls, got %v", gotUpTo)
	}
}

func TestReadStateOfflineMarkReadRetriesOnReconnect(t *testing.T) {
	d := hubtest.NewDevices()
	d.OnChat = func(l *hubtest.ChatLink) { l.Connect() }
	d.FailMethod("readstate.mark_read", errors.New("offline"))

	h, _ := newHub(t, d)
	a, _ := h.AddHost("a", "", d.Found("a"))

	d.PushReadState(a.ID, hostlink.ReadStateUpdate{
		Full: true,
		Entries: map[string]hostlink.ReadStateEntry{
			"s1": {TurnEnd: 100, TurnOutcome: chat.OutcomeDone, TurnPreview: "一"},
		},
	})
	h.MarkSeen(hostlink.Session{Backend: a.ID, ID: "s1"})
	if got := h.Status(hostlink.Session{Backend: a.ID, ID: "s1"}, Local{}).Activity; got != Quiet {
		t.Fatalf("optimistic MarkSeen should clear local unread while offline: %v", got)
	}
	if h.pendingRead[Key(hostlink.Session{Backend: a.ID, ID: "s1"})] != 100 {
		t.Fatalf("pendingRead should retain 100 after failure: %+v", h.pendingRead)
	}

	// 恢复网络；重连期间主机又产生 T2=200（SeenAt 仍为 0）。
	d.FailMethod("readstate.mark_read", nil)
	var alerts []Alert
	h.OnAlert(func(al Alert) { alerts = append(alerts, al) })
	d.PushReadState(a.ID, hostlink.ReadStateUpdate{
		Full: true,
		Entries: map[string]hostlink.ReadStateEntry{
			"s1": {TurnEnd: 200, TurnOutcome: chat.OutcomeDone, TurnPreview: "二"},
		},
	})
	if len(alerts) != 0 {
		t.Fatalf("reconnect full snapshot must not emit alerts: %+v", alerts)
	}
	if got := d.ReadState(a.ID)["s1"].SeenAt; got != 100 {
		t.Fatalf("reconnect must flush pending 100 without swallowing 200: seen_at=%d", got)
	}
	if got := h.Status(hostlink.Session{Backend: a.ID, ID: "s1"}, Local{}).Activity; got != Unread {
		t.Fatalf("T2=200 should still be Unread after flushing 100: %v", got)
	}
	if len(h.pendingRead) != 0 {
		t.Fatalf("pendingRead should be cleared after flush: %+v", h.pendingRead)
	}
}

func TestReadStateArchiveDeleteExtraAndRemoveHostCleanup(t *testing.T) {
	d := hubtest.NewDevices()
	d.OnChat = func(l *hubtest.ChatLink) { l.Connect() }
	h, _ := newHub(t, d)
	h.SearchDelay = 0
	a, _ := h.AddHost("a", "", d.Found("a"))

	var alerts []Alert
	h.OnAlert(func(al Alert) { alerts = append(alerts, al) })

	// 1. 归档会话立即抑制未读并触发 AlertRead；远端归档失败回滚后恢复未读。
	d.Push(a.ID, hostlink.SessionsUpdate{
		Full:   true,
		Upsert: []hostlink.Session{{ID: "s-arch", Title: "归档测试", Updated: 10}},
	})
	d.PushReadState(a.ID, hostlink.ReadStateUpdate{
		Full: true,
		Entries: map[string]hostlink.ReadStateEntry{
			"s-arch": {TurnEnd: 100, TurnOutcome: chat.OutcomeDone, TurnPreview: "待归档"},
		},
	})
	d.FailMethod("sessions.archive", errors.New("boom"))
	h.SetArchived([]hostlink.Session{{Backend: a.ID, ID: "s-arch"}}, true, nil)
	if h.Status(hostlink.Session{Backend: a.ID, ID: "s-arch"}, Local{}).Activity != Unread {
		t.Fatal("failed archive should revert Archived=false and restore Unread visibility")
	}
	d.FailMethod("sessions.archive", nil)
	alerts = nil
	h.SetArchived([]hostlink.Session{{Backend: a.ID, ID: "s-arch"}}, true, nil)
	if h.Status(hostlink.Session{Backend: a.ID, ID: "s-arch"}, Local{}).Activity != Quiet {
		t.Fatal("archived session must not show Unread")
	}
	if len(alerts) != 1 || alerts[0].Kind != AlertRead || alerts[0].Session.ID != "s-arch" {
		t.Fatalf("archiving unread session should emit AlertRead, got %+v", alerts)
	}

	// 2. 仅存在于 search.extra（at == -1）的会话删除返回 ErrActive 时必须完整恢复 readState/pendingRead/lastAlertedTurnEnd。
	extra := hostlink.Session{ID: "s-extra", Title: "Older Hit", Harness: "agy", Updated: 5, Replied: 5}
	d.Handle("sessions.search", func(l *hubtest.ChatLink, c hubtest.Call) (json.RawMessage, error) {
		l.PushMatchItem(c.Params["search"], "s-extra", "hit", &extra)
		return json.RawMessage(`{"scanned":1,"total":1,"matched":1,"complete":true}`), nil
	})
	h.SetQuery("hit")
	d.PushReadState(a.ID, hostlink.ReadStateUpdate{
		Entries: map[string]hostlink.ReadStateEntry{
			"s-extra": {TurnEnd: 250, TurnOutcome: chat.OutcomeDone, TurnPreview: "额外命中"},
		},
	})
	keyExtra := Key(hostlink.Session{Backend: a.ID, ID: "s-extra"})
	h.pendingRead[keyExtra] = 50
	h.lastAlertedTurnEnd[keyExtra] = 250
	d.FailMethod("sessions.delete", hubtest.Refuse("busy", "active"))
	h.Delete([]hostlink.Session{{Backend: a.ID, ID: "s-extra"}}, nil, func(error) {})
	if got := h.Status(hostlink.Session{Backend: a.ID, ID: "s-extra"}, Local{}).Activity; got != Unread {
		t.Fatalf("ErrActive on search.extra session must restore Unread, got %v", got)
	}
	if h.pendingRead[keyExtra] != 50 || h.lastAlertedTurnEnd[keyExtra] != 250 {
		t.Fatalf("ErrActive must restore pendingRead/lastAlertedTurnEnd: pending=%d alerted=%d",
			h.pendingRead[keyExtra], h.lastAlertedTurnEnd[keyExtra])
	}

	// 3. 成功删除发送 AlertRead 并清理。
	d.FailMethod("sessions.delete", nil)
	alerts = nil
	h.Delete([]hostlink.Session{{Backend: a.ID, ID: "s-extra"}}, nil, func(error) {})
	if h.Status(hostlink.Session{Backend: a.ID, ID: "s-extra"}, Local{}).Activity != Quiet {
		t.Fatal("deleted session must not remain Unread")
	}
	if len(alerts) != 1 || alerts[0].Kind != AlertRead || alerts[0].Session.ID != "s-extra" {
		t.Fatalf("deleting unread session should emit AlertRead, got %+v", alerts)
	}

	// 4. u.Remove 清理水位并触发 AlertRead。
	d.PushReadState(a.ID, hostlink.ReadStateUpdate{
		Entries: map[string]hostlink.ReadStateEntry{
			"s-rem": {TurnEnd: 300, TurnOutcome: chat.OutcomeDone, TurnPreview: "将被删"},
		},
	})
	alerts = nil
	d.PushReadState(a.ID, hostlink.ReadStateUpdate{Remove: []string{"s-rem"}})
	if len(alerts) != 1 || alerts[0].Kind != AlertRead || alerts[0].Session.ID != "s-rem" {
		t.Fatalf("u.Remove unread session should emit AlertRead, got %+v", alerts)
	}
	if _, exists := h.readState[a.ID]["s-rem"]; exists {
		t.Fatal("u.Remove should delete entry from readState")
	}

	// 5. RemoveHost 彻底清理该主机相关状态。
	d.PushReadState(a.ID, hostlink.ReadStateUpdate{
		Entries: map[string]hostlink.ReadStateEntry{
			"s-host": {TurnEnd: 400, TurnOutcome: chat.OutcomeDone},
		},
	})
	keyHost := Key(hostlink.Session{Backend: a.ID, ID: "s-host"})
	h.pendingRead[keyHost] = 100
	h.readInFlight[keyHost] = 100
	h.readNeedsResend[keyHost] = true
	h.lastAlertedTurnEnd[keyHost] = 400
	h.localFinishedTurnEnd[keyHost] = 400
	if err := h.RemoveHost(a.ID); err != nil {
		t.Fatal(err)
	}
	for k := range h.pendingRead {
		if strings.HasPrefix(k, a.ID+"/") {
			t.Fatalf("RemoveHost leaked pendingRead key %s", k)
		}
	}
	if _, exists := h.readState[a.ID]; exists {
		t.Fatal("RemoveHost leaked readState map")
	}
	if len(h.readInFlight) != 0 || len(h.readNeedsResend) != 0 || len(h.lastAlertedTurnEnd) != 0 || len(h.localFinishedTurnEnd) != 0 {
		t.Fatalf("RemoveHost leaked maps: inFlight=%v resend=%v alerted=%v localFin=%v",
			h.readInFlight, h.readNeedsResend, h.lastAlertedTurnEnd, h.localFinishedTurnEnd)
	}
}

func TestReadStateConversationResetAndDisconnect(t *testing.T) {
	d := hubtest.NewDevices()
	d.OnChat = func(l *hubtest.ChatLink) {
		l.Connect()
		l.OnCall(func(c hubtest.Call) (json.RawMessage, error) {
			if c.Method == "conv.open" {
				l.Push(`{"type":"conv.state","conv":"` + c.Conv() + `","full":true,"session":"s1","busy":false,"loading_history":false,"items_sync":"unchanged","turn_end":150}`)
			}
			return nil, nil
		})
	}
	h, _ := newHub(t, d)
	a, _ := h.AddHost("a", "", d.Found("a"))
	convID := h.OpenSession(hostlink.Session{Backend: a.ID, ID: "s1"})
	conv := h.Conv(convID).Conv
	if !conv.ReadyForRead() || conv.ObservedTurnEnd() != 150 {
		t.Fatalf("expected ReadyForRead=true observed=150, got ready=%v observed=%d", conv.ReadyForRead(), conv.ObservedTurnEnd())
	}
	// 会话切换/重置到 s2 后，ObservedTurnEnd 归零且 itemsSynced 复位。
	d.Chat(a.ID).Push(`{"type":"conv.state","conv":"` + conv.Name() + `","full":true,"session":"s2","busy":false,"loading_history":false,"turn_end":0}`)
	if conv.ObservedTurnEnd() != 0 {
		t.Fatalf("session reset should reset ObservedTurnEnd to 0, got %d", conv.ObservedTurnEnd())
	}
	if conv.ReadyForRead() {
		t.Fatal("session reset without conv.items/items_sync must reset ReadyForRead=false")
	}
	// 断线后 ReadyForRead 与 ObservedTurnEnd 均复位。
	d.Chat(a.ID).Push(`{"type":"conv.state","conv":"` + conv.Name() + `","session":"s2","turn_end":80}`)
	if conv.ObservedTurnEnd() != 80 {
		t.Fatalf("expected observed=80, got %d", conv.ObservedTurnEnd())
	}
	d.Chat(a.ID).Drop("lost")
	if conv.ReadyForRead() || conv.ObservedTurnEnd() != 0 {
		t.Fatalf("disconnect must reset ReadyForRead=false observed=0, got ready=%v observed=%d", conv.ReadyForRead(), conv.ObservedTurnEnd())
	}
}

func TestReadStateStoppedTurnIgnoredInObservedTurnEnd(t *testing.T) {
	d := hubtest.NewDevices()
	d.OnChat = func(l *hubtest.ChatLink) {
		l.Connect()
		l.OnCall(func(c hubtest.Call) (json.RawMessage, error) {
			if c.Method == "conv.open" {
				l.Push(`{"type":"conv.state","conv":"` + c.Conv() + `","full":true,"session":"s1","busy":false,"loading_history":false,"items_sync":"unchanged","turn_end":1000}`)
			}
			return nil, nil
		})
	}
	h, _ := newHub(t, d)
	a, _ := h.AddHost("a", "", d.Found("a"))
	convID := h.OpenSession(hostlink.Session{Backend: a.ID, ID: "s1"})
	conv := h.Conv(convID).Conv
	d.Chat(a.ID).Push(`{"type":"conv.turn","conv":"` + conv.Name() + `","phase":"finished","outcome":"stopped","turn_end":5000}`)
	if got := conv.ObservedTurnEnd(); got != 1000 {
		t.Fatalf("stopped conv.turn must not advance ObservedTurnEnd, got %d want 1000", got)
	}
}

func TestReadStateItemsSyncedGateAndCallback(t *testing.T) {
	d := hubtest.NewDevices()
	d.OnChat = func(l *hubtest.ChatLink) {
		l.Connect()
		l.OnCall(func(c hubtest.Call) (json.RawMessage, error) {
			if c.Method == "conv.open" {
				l.Push(`{"type":"conv.state","conv":"` + c.Conv() + `","full":true,"session":"s1","busy":false,"loading_history":false,"turn_end":100}`)
			}
			return nil, nil
		})
	}
	ah := newAsyncHub(t, testPorts(d))
	var hostID, convID string
	ah.do(func() {
		x, _ := ah.hub.AddHost("a", "", d.Found("a"))
		hostID = x.ID
		ah.hub.Start()
		ah.hub.snapshotCache().Put(hostID, "s1", chat.Snapshot{
			State:  chat.State{Session: "s1", Title: "SWR", Harness: "agy"},
			Items:  []items.Item{{Kind: "answer", ID: "old", Text: "old"}},
			Cursor: chat.SyncCursor{Epoch: "e1", Count: 1, Digest: "d1"},
		})
		d.PushReadState(hostID, hostlink.ReadStateUpdate{
			Full: true,
			Entries: map[string]hostlink.ReadStateEntry{
				"s1": {TurnEnd: 100, TurnOutcome: chat.OutcomeDone, TurnPreview: "unread"},
			},
		})
		convID = ah.hub.OpenSession(hostlink.Session{Backend: hostID, ID: "s1", Harness: "agy"})
	})
	ah.waitFor(t, 3*time.Second, "conv ready without itemsSynced", func() bool {
		ch := ah.hub.Conv(convID)
		return ch != nil && !ch.Opening && ch.Conv != nil
	})
	ah.do(func() {
		if ah.hub.Conv(convID).Conv.ReadyForRead() {
			t.Fatal("must not be ReadyForRead before conv.items arrives")
		}
		if got := ah.hub.Status(hostlink.Session{Backend: hostID, ID: "s1"}, Local{}).Activity; got != Unread {
			t.Fatalf("must stay Unread before conv.items arrives, got %v", got)
		}
		// 推送实时 conv.items -> OnReadReady 立即触发 auto-mark-read。
		convName := ah.hub.Conv(convID).Conv.Name()
		d.Chat(hostID).Push(`{"type":"conv.items","conv":"` + convName + `","full":true,"items":[{"kind":"answer","id":"new","text":"fresh"}]}`)
	})
	ah.waitFor(t, 3*time.Second, "auto-mark-read after conv.items", func() bool {
		return d.ReadState(hostID)["s1"].SeenAt == 100
	})
	// 再次进入 loading_history=true 后复位 itemsSynced；仅收到 loading_history=false 仍不可 ReadyForRead，收到 items_sync=unchanged 才就绪。
	ah.do(func() {
		convName := ah.hub.Conv(convID).Conv.Name()
		d.Chat(hostID).Push(`{"type":"conv.state","conv":"` + convName + `","session":"s1","loading_history":true,"turn_end":200}`)
		d.PushReadState(hostID, hostlink.ReadStateUpdate{
			Entries: map[string]hostlink.ReadStateEntry{
				"s1": {TurnEnd: 200, TurnOutcome: chat.OutcomeDone, SeenAt: 100, TurnPreview: "T2"},
			},
		})
	})
	ah.waitFor(t, 3*time.Second, "loading_history=true applied", func() bool {
		return ah.hub.Conv(convID).Conv.State().LoadingHistory
	})
	ah.do(func() {
		convName := ah.hub.Conv(convID).Conv.Name()
		d.Chat(hostID).Push(`{"type":"conv.state","conv":"` + convName + `","session":"s1","loading_history":false,"turn_end":200}`)
	})
	ah.waitFor(t, 3*time.Second, "loading_history=false applied", func() bool {
		return !ah.hub.Conv(convID).Conv.State().LoadingHistory
	})
	ah.do(func() {
		if ah.hub.Conv(convID).Conv.ReadyForRead() {
			t.Fatal("loading_history=false alone must not set ReadyForRead after reload")
		}
		if d.ReadState(hostID)["s1"].SeenAt != 100 {
			t.Fatalf("must not mark 200 read before items_sync=unchanged, seen=%d", d.ReadState(hostID)["s1"].SeenAt)
		}
		convName := ah.hub.Conv(convID).Conv.Name()
		d.Chat(hostID).Push(`{"type":"conv.state","conv":"` + convName + `","session":"s1","loading_history":false,"items_sync":"unchanged","turn_end":200}`)
	})
	ah.waitFor(t, 3*time.Second, "items_sync=unchanged marks T2 read", func() bool {
		return d.ReadState(hostID)["s1"].SeenAt == 200
	})
}

func TestReadStateReconnectMarkOpenedTriggersAutoMarkRead(t *testing.T) {
	d := hubtest.NewDevices()
	openCount := 0
	d.OnChat = func(l *hubtest.ChatLink) {
		l.Connect()
		l.OnCall(func(c hubtest.Call) (json.RawMessage, error) {
			if c.Method == "conv.open" {
				openCount++
				if openCount == 1 {
					l.Push(`{"type":"conv.state","conv":"` + c.Conv() + `","full":true,"session":"s1","busy":false,"loading_history":false,"items_sync":"unchanged","turn_end":100}`)
				} else {
					// 重连时在 zeta_reply 之前先推 conv.state + items_sync=unchanged（此时 markOpened 尚未置 connected=true）。
					l.Push(`{"type":"conv.state","conv":"` + c.Conv() + `","full":true,"session":"s1","busy":false,"loading_history":false,"items_sync":"unchanged","turn_end":200}`)
				}
			}
			return nil, nil
		})
	}
	ah := newAsyncHub(t, testPorts(d))
	var hostID, convID string
	ah.do(func() {
		x, _ := ah.hub.AddHost("a", "", d.Found("a"))
		hostID = x.ID
		ah.hub.Start()
		d.PushReadState(hostID, hostlink.ReadStateUpdate{
			Full: true,
			Entries: map[string]hostlink.ReadStateEntry{
				"s1": {TurnEnd: 100, TurnOutcome: chat.OutcomeDone},
			},
		})
		convID = ah.hub.OpenSession(hostlink.Session{Backend: hostID, ID: "s1", Harness: "agy"})
	})
	ah.waitFor(t, 3*time.Second, "initial open marked 100", func() bool {
		return d.ReadState(hostID)["s1"].SeenAt == 100 && ah.hub.Conv(convID).Conv.ReadyForRead()
	})
	ah.do(func() {
		d.Chat(hostID).Drop("network blip")
		d.PushReadState(hostID, hostlink.ReadStateUpdate{
			Entries: map[string]hostlink.ReadStateEntry{
				"s1": {TurnEnd: 200, TurnOutcome: chat.OutcomeDone, SeenAt: 100, TurnPreview: "reconn"},
			},
		})
		d.Chat(hostID).Connect()
	})
	ah.waitFor(t, 3*time.Second, "reconnect markOpened auto-marked 200", func() bool {
		return d.ReadState(hostID)["s1"].SeenAt == 200
	})
}

func TestReadStatePendingReadRetryAcrossInFlightAndChatConnReconnect(t *testing.T) {
	d := hubtest.NewDevices()
	firstStarted := make(chan struct{})
	releaseFirst := make(chan struct{})
	var mu sync.Mutex
	var calls int
	d.Handle("readstate.mark_read", func(l *hubtest.ChatLink, c hubtest.Call) (json.RawMessage, error) {
		mu.Lock()
		calls++
		n := calls
		mu.Unlock()
		if n == 1 {
			close(firstStarted)
			<-releaseFirst
			return nil, errors.New("stale connection failed")
		}
		upTo := int64(c.Uint64("up_to"))
		cur := d.ReadState(l.Host)[c.Str("session")]
		if upTo > cur.SeenAt {
			cur.SeenAt = min(upTo, cur.TurnEnd)
			d.PushReadState(l.Host, hostlink.ReadStateUpdate{
				Entries: map[string]hostlink.ReadStateEntry{c.Str("session"): cur},
			})
		}
		return hubtest.JSON(cur)
	})
	d.OnChat = func(l *hubtest.ChatLink) { l.Connect() }

	ah := newAsyncHub(t, testPorts(d))
	var hostID string
	ah.do(func() {
		x, _ := ah.hub.AddHost("a", "", d.Found("a"))
		hostID = x.ID
		ah.hub.Start()
		d.PushReadState(hostID, hostlink.ReadStateUpdate{
			Full: true,
			Entries: map[string]hostlink.ReadStateEntry{
				"s1": {TurnEnd: 100, TurnOutcome: chat.OutcomeDone, TurnPreview: "retry"},
			},
		})
	})
	ah.waitFor(t, 3*time.Second, "T1 received", func() bool {
		return ah.hub.readState[hostID]["s1"].TurnEnd == 100
	})
	ah.do(func() {
		ah.hub.MarkSeen(hostlink.Session{Backend: hostID, ID: "s1"})
	})
	<-firstStarted
	ah.do(func() {
		d.Chat(hostID).Drop("lost")
		d.Chat(hostID).Connect()
	})
	ah.waitFor(t, 3*time.Second, "readNeedsResend armed on chatConn reconnect", func() bool {
		return ah.hub.readNeedsResend[Key(hostlink.Session{Backend: hostID, ID: "s1"})]
	})
	// 首个陈旧 RPC 失败后应立即重试第二次并成功收敛。
	close(releaseFirst)
	ah.waitFor(t, 3*time.Second, "retried mark_read succeeded", func() bool {
		return d.ReadState(hostID)["s1"].SeenAt == 100 &&
			len(ah.hub.pendingRead) == 0 &&
			len(ah.hub.readNeedsResend) == 0 &&
			len(ah.hub.readInFlight) == 0
	})
	mu.Lock()
	defer mu.Unlock()
	if calls != 2 {
		t.Fatalf("expected exactly 2 mark_read calls, got %d", calls)
	}
}

func TestReadStateDeltaMonotonicMergeAndFinishMarkReadAlert(t *testing.T) {
	d := hubtest.NewDevices()
	d.Handle("readstate.mark_read", func(l *hubtest.ChatLink, c hubtest.Call) (json.RawMessage, error) {
		// 模拟主机在 RPC 返回时已经完成 T2=200，但本端仅标读到 T1=100。
		return hubtest.JSON(sessionproto.ReadStateEntry{
			TurnEnd:     200,
			TurnOutcome: chat.OutcomeDone,
			TurnPreview: "新回合二",
			SeenAt:      100,
		})
	})
	d.OnChat = func(l *hubtest.ChatLink) { l.Connect() }

	h, _ := newHub(t, d)
	a, _ := h.AddHost("a", "", d.Found("a"))
	var alerts []Alert
	h.OnAlert(func(al Alert) { alerts = append(alerts, al) })

	// 1) finishMarkRead 返回 TurnEnd=200 > prevTurnEnd=100 且 SeenAt=100 < 200 -> 应弹出 AlertFinished 并保持 Unread。
	d.PushReadState(a.ID, hostlink.ReadStateUpdate{
		Full: true,
		Entries: map[string]hostlink.ReadStateEntry{
			"s1": {TurnEnd: 100, TurnOutcome: chat.OutcomeDone, TurnPreview: "一"},
		},
	})
	h.MarkSeen(hostlink.Session{Backend: a.ID, ID: "s1"})
	if got := h.readState[a.ID]["s1"]; got.TurnEnd != 200 || got.SeenAt != 100 {
		t.Fatalf("unexpected entry after finishMarkRead: %+v", got)
	}
	if got := h.Status(hostlink.Session{Backend: a.ID, ID: "s1"}, Local{}).Activity; got != Unread {
		t.Fatalf("s1 should remain Unread after partial mark_read(100/200), got %v", got)
	}
	foundT2 := false
	for _, al := range alerts {
		if al.Kind == AlertFinished && al.Preview == "新回合二" {
			foundT2 = true
		}
	}
	if !foundT2 {
		t.Fatalf("finishMarkRead discovering TurnEnd=200 should emit AlertFinished, got %+v", alerts)
	}

	// 2) 乱序旧增量 update(TurnEnd=200, SeenAt=0) 不得把 SeenAt 从 100 回退到 0。
	d.PushReadState(a.ID, hostlink.ReadStateUpdate{
		Entries: map[string]hostlink.ReadStateEntry{
			"s1": {TurnEnd: 200, TurnOutcome: chat.OutcomeDone, TurnPreview: "旧预览", SeenAt: 0},
		},
	})
	if got := h.readState[a.ID]["s1"].SeenAt; got != 100 {
		t.Fatalf("out-of-order delta regressed SeenAt to %d, want 100", got)
	}

	// 3) 已读完时乱序旧增量不得复活 TurnPreview。
	d.PushReadState(a.ID, hostlink.ReadStateUpdate{
		Entries: map[string]hostlink.ReadStateEntry{
			"s1": {TurnEnd: 200, TurnOutcome: chat.OutcomeDone, SeenAt: 200},
		},
	})
	d.PushReadState(a.ID, hostlink.ReadStateUpdate{
		Entries: map[string]hostlink.ReadStateEntry{
			"s1": {TurnEnd: 200, TurnOutcome: chat.OutcomeDone, TurnPreview: "复活预览", SeenAt: 0},
		},
	})
	if got := h.readState[a.ID]["s1"]; got.SeenAt != 200 || got.TurnPreview != "" {
		t.Fatalf("out-of-order delta regressed read entry: %+v", got)
	}
}

func TestReadStateUnwatchedForegroundHostAutoMarksRead(t *testing.T) {
	d := hubtest.NewDevices()
	var mu sync.Mutex
	var markCalls []int64
	d.Handle("readstate.mark_read", func(l *hubtest.ChatLink, c hubtest.Call) (json.RawMessage, error) {
		upTo := int64(c.Uint64("up_to"))
		mu.Lock()
		markCalls = append(markCalls, upTo)
		mu.Unlock()
		return hubtest.JSON(sessionproto.ReadStateEntry{
			TurnEnd:     upTo,
			TurnOutcome: chat.OutcomeDone,
			SeenAt:      upTo,
		})
	})
	d.OnChat = func(l *hubtest.ChatLink) {
		l.Connect()
		l.OnCall(func(c hubtest.Call) (json.RawMessage, error) {
			if c.Method == "conv.open" {
				l.Push(`{"type":"conv.state","conv":"` + c.Conv() + `","full":true,"session":"s1","busy":false,"loading_history":false,"items_sync":"unchanged","turn_end":200}`)
			}
			return nil, nil
		})
	}

	ah := newAsyncHub(t, testPorts(d))
	var hostA, hostB, convID string
	ah.do(func() {
		a, _ := ah.hub.AddHost("a", "", d.Found("a"))
		b, _ := ah.hub.AddHost("b", "", d.Found("b"))
		hostA, hostB = a.ID, b.ID
		ah.hub.Start()
		ah.hub.ListOnly(hostB)
		if ah.hub.watches[hostA] != nil {
			t.Fatal("hostA must be unwatched under ListOnly(hostB)")
		}
		// 即使 h.readState[hostA] 为空，前台打开 hostA 的会话收到 turn_end=200 也应主动上报已读。
		convID = ah.hub.OpenSession(hostlink.Session{Backend: hostA, ID: "s1", Harness: "agy"})
	})
	ah.waitFor(t, 3*time.Second, "unwatched hostA auto-marked 200", func() bool {
		return ah.hub.IsTurnRead(hostA, "s1", 200) && len(ah.hub.pendingRead) == 0
	})
	// 随后 chatConn 推进到 turn_end=300（哪怕 h.readState[hostA] 停留在 200 旧值），仍应自动推进到 300。
	ah.do(func() {
		convName := ah.hub.Conv(convID).Conv.Name()
		d.Chat(hostA).Push(`{"type":"conv.turn","conv":"` + convName + `","phase":"finished","outcome":"done","turn_end":300}`)
	})
	ah.waitFor(t, 3*time.Second, "unwatched hostA auto-marked 300", func() bool {
		return ah.hub.IsTurnRead(hostA, "s1", 300) && len(ah.hub.pendingRead) == 0
	})
	mu.Lock()
	defer mu.Unlock()
	if !slices.Equal(markCalls, []int64{200, 300}) {
		t.Fatalf("expected mark_read calls [200 300], got %v", markCalls)
	}
}

func TestReadStateBackgroundTurnFinishWithdrawnOnFullReconnect(t *testing.T) {
	d := hubtest.NewDevices()
	d.OnChat = func(l *hubtest.ChatLink) {
		l.Connect()
		l.OnCall(func(c hubtest.Call) (json.RawMessage, error) {
			if c.Method == "conv.open" {
				l.Push(`{"type":"conv.state","conv":"` + c.Conv() + `","full":true,"session":"s1","busy":false,"loading_history":false,"items_sync":"unchanged","turn_end":100}`)
			}
			return nil, nil
		})
	}
	h, _ := newHub(t, d)
	a, _ := h.AddHost("a", "", d.Found("a"))
	var alerts []Alert
	var events []ConvEvent
	h.OnAlert(func(al Alert) { alerts = append(alerts, al) })
	h.OnConvEvent(func(ev ConvEvent) { events = append(events, ev) })

	// 模拟 Android 退后台断开 WatchSessions，但在 chatConn 收到 conv.turn(finished, turn_end=200)。
	convID := h.OpenSession(hostlink.Session{Backend: a.ID, ID: "s1", Harness: "agy"})
	convName := h.Conv(convID).Conv.Name()
	h.SetAway(true)
	if h.watches[a.ID] != nil {
		t.Fatal("SetAway(true) should unwatch host")
	}
	d.Chat(a.ID).Push(`{"type":"conv.turn","conv":"` + convName + `","phase":"finished","outcome":"done","turn_end":200,"preview":"后台完成"}`)
	if got := h.localFinishedTurnEnd[Key(hostlink.Session{Backend: a.ID, ID: "s1"})]; got != 200 {
		t.Fatalf("expected localFinishedTurnEnd=200, got %d", got)
	}

	// 回前台时未聚焦/不在底部阅读 s1，Full=true 但 SeenAt=100 < 200：不应撤通知。
	h.SetWindowFocused(false)
	h.SetAway(false)
	alerts = nil
	events = nil
	h.readStateReceived(a.ID, hostlink.ReadStateUpdate{
		Full: true,
		Entries: map[string]hostlink.ReadStateEntry{
			"s1": {TurnEnd: 200, TurnOutcome: chat.OutcomeDone, SeenAt: 100},
		},
	})
	for _, ev := range events {
		if ev.Type == EventSessionRead {
			t.Fatalf("SeenAt=100 < 200 must not emit EventSessionRead: %+v", events)
		}
	}

	// 另一台设备读完 200 后重连 Full=true（SeenAt=200 >= 200）：必须立即发 AlertRead + EventSessionRead 撤通知并清理。
	h.readStateReceived(a.ID, hostlink.ReadStateUpdate{
		Full: true,
		Entries: map[string]hostlink.ReadStateEntry{
			"s1": {TurnEnd: 200, TurnOutcome: chat.OutcomeDone, SeenAt: 200},
		},
	})
	hasAlertRead := false
	for _, al := range alerts {
		if al.Kind == AlertRead && al.Session.ID == "s1" {
			hasAlertRead = true
		}
	}
	hasEvRead := false
	for _, ev := range events {
		if ev.Type == EventSessionRead && ev.SessionID == "s1" {
			hasEvRead = true
		}
	}
	if !hasAlertRead || !hasEvRead {
		t.Fatalf("expected AlertRead and EventSessionRead on full reconnect, alerts=%+v events=%+v", alerts, events)
	}
	if _, exists := h.localFinishedTurnEnd[Key(hostlink.Session{Backend: a.ID, ID: "s1"})]; exists {
		t.Fatal("localFinishedTurnEnd should be deleted after withdrawal")
	}
}

func TestReadStateIsTurnRead(t *testing.T) {
	d := hubtest.NewDevices()
	h, _ := newHub(t, d)
	a, _ := h.AddHost("a", "", d.Found("a"))
	key := Key(hostlink.Session{Backend: a.ID, ID: "s1"})

	if h.IsTurnRead(a.ID, "s1", 0) || h.IsTurnRead(a.ID, "s1", 100) {
		t.Fatal("expected false for turnEnd<=0 or unseen session")
	}
	h.readState[a.ID] = map[string]hostlink.ReadStateEntry{
		"s1": {TurnEnd: 200, SeenAt: 100},
	}
	if !h.IsTurnRead(a.ID, "s1", 100) {
		t.Fatal("expected true when SeenAt == turnEnd")
	}
	if h.IsTurnRead(a.ID, "s1", 150) {
		t.Fatal("expected false when SeenAt < turnEnd")
	}
	h.pendingRead[key] = 150
	if !h.IsTurnRead(a.ID, "s1", 150) {
		t.Fatal("expected true when pendingRead >= turnEnd")
	}
	if h.IsTurnRead(a.ID, "s1", 200) {
		t.Fatal("expected false when max(SeenAt, pendingRead) < turnEnd")
	}
}

func TestReadStateReconnectOrderSuppressesStaleAlertBeforeActivity(t *testing.T) {
	d := hubtest.NewDevices()
	h, _ := newHub(t, d)
	a, _ := h.AddHost("a", "", d.Found("a"))
	var alerts []Alert
	h.OnAlert(func(al Alert) { alerts = append(alerts, al) })

	// 1) 建立 answering 的 activity 基线后退后台断开 WatchSessions（保留 lastKnownActivity）。
	d.PushActivity(a.ID, map[string]hostlink.Activity{
		"s1": {State: "answering", TurnEnd: 100},
	})
	h.SetPresence(true, boolPtr(false), boolPtr(true), boolPtr(false))
	if slices.Contains(d.Watching(), a.ID) {
		t.Fatal("expected host unwatched while screen off")
	}

	// 2) 重连后按 hub/host/devices.go 的顺序先收到 readstate.update(Full=true, SeenAt=200)，再收到 conv.activity(idle, TurnEnd=200)。
	h.SetPresence(false, boolPtr(false), boolPtr(false), boolPtr(false))
	d.PushReadState(a.ID, hostlink.ReadStateUpdate{
		Full: true,
		Entries: map[string]hostlink.ReadStateEntry{
			"s1": {TurnEnd: 200, TurnOutcome: chat.OutcomeDone, SeenAt: 200},
		},
	})
	d.PushActivity(a.ID, map[string]hostlink.Activity{
		"s1": {State: "idle", TurnEnd: 200, TurnOutcome: chat.OutcomeDone, TurnPreview: "already read"},
	})
	for _, al := range alerts {
		if al.Kind == AlertFinished {
			t.Fatalf("already-read session must suppress AlertFinished on reconnect: %+v", alerts)
		}
	}
}

func TestReadStateManualMarkSeenOverridesFocusAndScroll(t *testing.T) {
	d := hubtest.NewDevices()
	d.OnChat = func(l *hubtest.ChatLink) { l.Connect() }
	h, _ := newHub(t, d)
	a, _ := h.AddHost("a", "", d.Found("a"))

	var alerts []Alert
	h.OnAlert(func(al Alert) { alerts = append(alerts, al) })
	h.SetWindowFocused(false)
	h.SetReadingAtBottom(false)
	d.PushReadState(a.ID, hostlink.ReadStateUpdate{
		Full: true,
		Entries: map[string]hostlink.ReadStateEntry{
			"s1": {TurnEnd: 500, TurnOutcome: chat.OutcomeDone, TurnPreview: "manual"},
		},
	})
	h.MarkSeen(hostlink.Session{Backend: a.ID, ID: "s1"})
	if got := h.Status(hostlink.Session{Backend: a.ID, ID: "s1"}, Local{}).Activity; got != Quiet {
		t.Fatalf("manual MarkSeen should clear unread even when unfocused and scrolled up: %v", got)
	}
	if got := d.ReadState(a.ID)["s1"].SeenAt; got != 500 {
		t.Fatalf("manual MarkSeen should send readstate.mark_read(500), got seen_at=%d", got)
	}
	if len(alerts) != 1 || alerts[0].Kind != AlertRead {
		t.Fatalf("expected AlertRead, got %+v", alerts)
	}
}

func TestReadStateFullSnapshotPreservesHigherConfirmedSeenAt(t *testing.T) {
	d := hubtest.NewDevices()
	rpcStarted := make(chan struct{})
	rpcGate := make(chan struct{})
	var markCalls int
	var mu sync.Mutex
	d.Handle("readstate.mark_read", func(l *hubtest.ChatLink, c hubtest.Call) (json.RawMessage, error) {
		mu.Lock()
		markCalls++
		n := markCalls
		mu.Unlock()
		if n == 1 {
			close(rpcStarted)
			<-rpcGate
		}
		return hubtest.JSON(sessionproto.ReadStateEntry{
			TurnEnd:     100,
			SeenAt:      100,
			TurnOutcome: chat.OutcomeDone,
		})
	})
	d.OnChat = func(l *hubtest.ChatLink) { l.Connect() }

	ah := newAsyncHub(t, testPorts(d))
	var hostID string
	ah.do(func() {
		x, err := ah.hub.AddHost("a", "", d.Found("a"))
		if err != nil {
			t.Fatal(err)
		}
		hostID = x.ID
		ah.hub.Start()
		d.PushReadState(hostID, hostlink.ReadStateUpdate{
			Full: true,
			Entries: map[string]hostlink.ReadStateEntry{
				"s1": {TurnEnd: 100, SeenAt: 0, TurnOutcome: chat.OutcomeDone, TurnPreview: "一"},
			},
		})
	})
	ah.waitFor(t, 3*time.Second, "T1 received", func() bool {
		return ah.hub.readState[hostID]["s1"].TurnEnd == 100
	})
	ah.do(func() {
		ah.hub.MarkSeen(hostlink.Session{Backend: hostID, ID: "s1"})
	})
	<-rpcStarted
	close(rpcGate)
	ah.waitFor(t, 3*time.Second, "finishMarkRead confirmed SeenAt=100", func() bool {
		return ah.hub.readState[hostID]["s1"].SeenAt == 100 &&
			ah.hub.pendingRead[Key(hostlink.Session{Backend: hostID, ID: "s1"})] == 0
	})

	// 重连全量快照携带较早的 SeenAt=0 晚到时，不得把已确认的 SeenAt=100 回退为 0。
	var gotSeen int64
	var gotRead bool
	var gotAct Activity
	ah.do(func() {
		ah.hub.readStateReceived(hostID, hostlink.ReadStateUpdate{
			Full: true,
			Entries: map[string]hostlink.ReadStateEntry{
				"s1": {TurnEnd: 100, SeenAt: 0, TurnOutcome: chat.OutcomeDone, TurnPreview: "一"},
			},
		})
		gotSeen = ah.hub.readState[hostID]["s1"].SeenAt
		gotRead = ah.hub.IsTurnRead(hostID, "s1", 100)
		gotAct = ah.hub.Status(hostlink.Session{Backend: hostID, ID: "s1"}, Local{}).Activity
	})
	if gotSeen != 100 || !gotRead || gotAct != Quiet {
		t.Fatalf("stale full snapshot regressed confirmed read state: seen=%d isRead=%v activity=%q", gotSeen, gotRead, gotAct)
	}
	mu.Lock()
	defer mu.Unlock()
	if markCalls != 1 {
		t.Fatalf("stale full snapshot must not trigger duplicate mark_read RPC, got %d calls", markCalls)
	}
}

func TestReadStateTransientRpcErrorRetriesWithBackoff(t *testing.T) {
	d := hubtest.NewDevices()
	var mu sync.Mutex
	var calls int
	d.Handle("readstate.mark_read", func(l *hubtest.ChatLink, c hubtest.Call) (json.RawMessage, error) {
		mu.Lock()
		calls++
		n := calls
		mu.Unlock()
		if n <= 2 {
			return nil, errors.New("transient filelock timeout")
		}
		upTo := int64(c.Uint64("up_to"))
		cur := d.ReadState(l.Host)[c.Str("session")]
		cur.SeenAt = min(upTo, cur.TurnEnd)
		cur.TurnPreview = ""
		d.PushReadState(l.Host, hostlink.ReadStateUpdate{
			Entries: map[string]hostlink.ReadStateEntry{c.Str("session"): cur},
		})
		return hubtest.JSON(cur)
	})
	d.OnChat = func(l *hubtest.ChatLink) { l.Connect() }

	ah := newAsyncHub(t, testPorts(d))
	var hostID string
	ah.do(func() {
		ah.hub.reconnectRetry = func(attempt int) time.Duration { return 5 * time.Millisecond }
		x, err := ah.hub.AddHost("a", "", d.Found("a"))
		if err != nil {
			t.Fatal(err)
		}
		hostID = x.ID
		ah.hub.Start()
		_ = ah.hub.Remote(hostID)
		d.PushReadState(hostID, hostlink.ReadStateUpdate{
			Full: true,
			Entries: map[string]hostlink.ReadStateEntry{
				"s1": {TurnEnd: 100, SeenAt: 0, TurnOutcome: chat.OutcomeDone, TurnPreview: "retry"},
			},
		})
	})
	ah.waitFor(t, 3*time.Second, "chatConn connected & T1 received", func() bool {
		c := ah.hub.conns[hostID]
		return c != nil && c.ever && ah.hub.readState[hostID]["s1"].TurnEnd == 100
	})
	time.Sleep(20 * time.Millisecond)

	// 不断线场景下，前两次瞬时失败后应按退避定时器自动重发，第三次成功并清空 pendingRead 与重试状态。
	ah.do(func() {
		ah.hub.MarkSeen(hostlink.Session{Backend: hostID, ID: "s1"})
	})
	ah.waitFor(t, 3*time.Second, "transient RPC retried and converged", func() bool {
		key := Key(hostlink.Session{Backend: hostID, ID: "s1"})
		ah.hub.readRetryMu.Lock()
		hasTimer := ah.hub.readRetryTimers[key] != nil
		ah.hub.readRetryMu.Unlock()
		return d.ReadState(hostID)["s1"].SeenAt == 100 &&
			ah.hub.readState[hostID]["s1"].SeenAt == 100 &&
			len(ah.hub.pendingRead) == 0 &&
			len(ah.hub.readInFlight) == 0 &&
			len(ah.hub.readRetryAttempt) == 0 &&
			!hasTimer
	})
	mu.Lock()
	defer mu.Unlock()
	if calls != 3 {
		t.Fatalf("expected 3 mark_read calls (2 transient failures + 1 success), got %d", calls)
	}
}
