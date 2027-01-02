package hub

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/dzshzx/Zeta/client/hostlink"
	"github.com/dzshzx/Zeta/client/sshlink"
	"github.com/dzshzx/Zeta/helper/coreapi"
	"github.com/dzshzx/Zeta/hub/host"
)

type interceptChatDevices struct {
	*host.Devices
	onCall func(ctx context.Context, method string, params map[string]any, next func() (json.RawMessage, error)) (json.RawMessage, error)
}

func (d *interceptChatDevices) OpenChat(h sshlink.Host, push func(string, []byte), hello func(hostlink.Hello), problem func(string)) host.ChatLink {
	inner := d.Devices.OpenChat(h, push, hello, problem)
	return &interceptChatLink{ChatLink: inner, onCall: d.onCall}
}

type interceptChatLink struct {
	host.ChatLink
	onCall func(ctx context.Context, method string, params map[string]any, next func() (json.RawMessage, error)) (json.RawMessage, error)
}

func (l *interceptChatLink) Call(ctx context.Context, method string, params map[string]any) (json.RawMessage, error) {
	next := func() (json.RawMessage, error) { return l.ChatLink.Call(ctx, method, params) }
	if l.onCall != nil {
		return l.onCall(ctx, method, params, next)
	}
	return next()
}

func openAndWaitConv(t *testing.T, e *e2e, h *Hub, sid string) *Chat {
	t.Helper()
	e.until(t, "列出 "+sid, func() bool { return find(h, sid).ID != "" })
	cid := h.OpenSession(find(h, sid))
	e.until(t, "打开 "+sid, func() bool {
		c := h.Conv(cid)
		return c != nil && !c.Opening && c.Conv != nil && c.Conv.ReadyForRead()
	})
	return h.Conv(cid)
}

func runOneTurn(t *testing.T, e *e2e, h *Hub, sid, text string) {
	t.Helper()
	c := h.Conv(h.ForegroundID())
	if c == nil || c.Conv == nil || c.Session.ID != sid {
		c = openAndWaitConv(t, e, h, sid)
	}
	before := c.Conv.ObservedTurnEnd()
	sent := make(chan error, 1)
	go func() { sent <- c.Conv.Send(context.Background(), coreapi.Outgoing{Text: text}) }()
	e.until(t, "发送并完成回合 "+sid, func() bool {
		return c.Conv.ObservedTurnEnd() > before && !c.Conv.Busy()
	})
	if err := <-sent; err != nil {
		t.Fatal(err)
	}
}

func hasAlert(mu *sync.Mutex, list *[]Alert, kind AlertKind, sid string) bool {
	mu.Lock()
	defer mu.Unlock()
	for _, al := range *list {
		if al.Kind == kind && al.Session.ID == sid {
			return true
		}
	}
	return false
}

func TestReadStateE2ELiveCrossHubSync(t *testing.T) {
	e := newE2E(t, `{"steps":[{"text":"第一轮完成"}]}`+"\n")
	const sid = "aaaaaaaa-0000-4000-8000-000000000101"
	seedAgySession(t, e.server.Home, sid, e.server.Home, "", "跨端同步")

	hubA := e.hub
	hubB := e.another(t)
	var muA, muB sync.Mutex
	var alertsA []Alert
	var eventsA []ConvEvent
	hubA.OnAlert(func(al Alert) { muA.Lock(); alertsA = append(alertsA, al); muA.Unlock() })
	hubA.OnConvEvent(func(ev ConvEvent) { muA.Lock(); eventsA = append(eventsA, ev); muA.Unlock() })
	var alertsB []Alert
	hubB.OnAlert(func(al Alert) { muB.Lock(); alertsB = append(alertsB, al); muB.Unlock() })

	hubA.Start()
	hubB.Start()
	e.untilConnect(t, "hubA 列出", func() bool { return find(hubA, sid).ID != "" })
	e.until(t, "hubB 列出", func() bool { return find(hubB, sid).ID != "" })

	hostID := hubA.Hosts()[0].ID
	sess := hostlink.Session{ID: sid, Backend: hostID, Harness: "agy"}

	// hubB 打开但失焦，回合完成后两端均应看到未读且 hubA 弹出 AlertFinished。
	hubB.SetWindowFocused(false)
	openAndWaitConv(t, e, hubB, sid)
	runOneTurn(t, e, hubB, sid, "你好")

	e.until(t, "hubA 收到未读与 AlertFinished", func() bool {
		return hubA.Status(sess, Local{}).Activity == Unread && hasAlert(&muA, &alertsA, AlertFinished, sid)
	})
	e.until(t, "hubB 失焦保持未读", func() bool {
		return hubB.Status(sess, Local{}).Activity == Unread
	})

	// hubB 窗口聚焦后自动上报已读，hubA 同步清未读并触发 AlertRead + EventSessionRead。
	hubB.SetWindowFocused(true)
	e.until(t, "hubA 收到跨端已读并撤通知", func() bool {
		muA.Lock()
		hasEv := false
		for _, ev := range eventsA {
			if ev.Type == EventSessionRead && ev.SessionID == sid {
				hasEv = true
			}
		}
		muA.Unlock()
		return hubA.Status(sess, Local{}).Activity != Unread && hasAlert(&muA, &alertsA, AlertRead, sid) && hasEv
	})
	if got := hubA.ActiveTodoCounts(hostlink.Session{}, Local{}).UnreadDone; got != 0 {
		t.Fatalf("hubA todo center should drop unread after cross-hub read, got %d", got)
	}
}

func TestReadStateE2EOfflineMarkReadFlush(t *testing.T) {
	e := newE2E(t, `{"steps":[{"text":"离线已读测试"}]}`+"\n")
	const sid = "aaaaaaaa-0000-4000-8000-000000000102"
	seedAgySession(t, e.server.Home, sid, e.server.Home, "", "离线标已读")

	var failMark atomic.Bool
	failMark.Store(true)
	markFailed := make(chan struct{}, 1)
	hubA := e.hub
	hubB := e.anotherWrap(t, func(d *host.Devices) Connector {
		return &interceptChatDevices{
			Devices: d,
			onCall: func(_ context.Context, method string, _ map[string]any, next func() (json.RawMessage, error)) (json.RawMessage, error) {
				if method == "readstate.mark_read" && failMark.Load() {
					select {
					case markFailed <- struct{}{}:
					default:
					}
					return nil, errors.New("simulated offline")
				}
				return next()
			},
		}
	})
	var muA sync.Mutex
	var alertsA []Alert
	hubA.OnAlert(func(al Alert) { muA.Lock(); alertsA = append(alertsA, al); muA.Unlock() })

	hubA.Start()
	hubB.Start()
	hostID := hubA.Hosts()[0].ID
	sess := hostlink.Session{ID: sid, Backend: hostID, Harness: "agy"}

	hubA.SetWindowFocused(false)
	openAndWaitConv(t, e, hubA, sid)
	runOneTurn(t, e, hubA, sid, "请完成")
	e.until(t, "hubA 与 hubB 都看到未读", func() bool {
		return hubA.Status(sess, Local{}).Activity == Unread && hubB.Status(sess, Local{}).Activity == Unread
	})

	// hubB 离线标已读：本地乐观清未读，hubA 仍未读。
	hubB.MarkSeen(sess)
	<-markFailed
	// 等失败回包回到主线程并清空 readInFlight。
	e.until(t, "离线 mark_read 失败回包落地", func() bool {
		return len(hubB.readInFlight) == 0 && hubB.pendingRead[Key(sess)] > 0
	})
	if hubB.Status(sess, Local{}).Activity == Unread {
		t.Fatal("hubB should optimistically clear unread on MarkSeen")
	}
	if hubA.Status(sess, Local{}).Activity != Unread {
		t.Fatal("hubA must stay unread while hubB mark_read failed")
	}

	// 恢复网络并重订 readstate.watch -> hubB 自动冲刷 pendingRead，hubA 收敛为已读。
	failMark.Store(false)
	hubB.rewatch(hostID)
	e.until(t, "hubA 收到离线冲刷后的已读", func() bool {
		return hubA.Status(sess, Local{}).Activity != Unread && hasAlert(&muA, &alertsA, AlertRead, sid)
	})
}

func TestReadStateE2EReconnectNoPopupStorm(t *testing.T) {
	e := newE2E(t, `{"steps":[{"text":"离线期间完成"}]}`+"\n")
	const sid = "aaaaaaaa-0000-4000-8000-000000000103"
	seedAgySession(t, e.server.Home, sid, e.server.Home, "", "防弹窗风暴")

	hubA := e.hub
	hubB := e.another(t)
	var muB sync.Mutex
	var alertsB []Alert
	hubB.OnAlert(func(al Alert) { muB.Lock(); alertsB = append(alertsB, al); muB.Unlock() })

	hubA.Start()
	hubB.Start()
	hostID := hubA.Hosts()[0].ID
	sess := hostlink.Session{ID: sid, Backend: hostID, Harness: "agy"}
	e.until(t, "hubB 初始就绪", func() bool { return find(hubB, sid).ID != "" })

	// hubB 离开后台（断开订阅），期间 hubA 产生未读回合。
	hubB.SetAway(true)
	hubA.SetWindowFocused(false)
	openAndWaitConv(t, e, hubA, sid)
	runOneTurn(t, e, hubA, sid, "离线完成")
	e.until(t, "hubA 看到未读", func() bool { return hubA.Status(sess, Local{}).Activity == Unread })

	// hubB 回到前台：经 readstate.update(full=true) 同步角标与待办中心，绝不弹 AlertFinished。
	hubB.SetAway(false)
	e.until(t, "hubB 重连同步未读角标", func() bool {
		return hubB.Status(sess, Local{}).Activity == Unread &&
			hubB.ActiveTodoCounts(hostlink.Session{}, Local{}).UnreadDone == 1
	})
	if hasAlert(&muB, &alertsB, AlertFinished, sid) {
		muB.Lock()
		defer muB.Unlock()
		t.Fatalf("reconnect full snapshot must not burst AlertFinished: %+v", alertsB)
	}
}

func TestReadStateE2EScrolledUpAndUnfocusedHoldUnread(t *testing.T) {
	e := newE2E(t, `{"steps":[{"text":"上翻与失焦测试"}]}`+"\n")
	const sid = "aaaaaaaa-0000-4000-8000-000000000104"
	seedAgySession(t, e.server.Home, sid, e.server.Home, "", "阅读门禁")

	hubA := e.hub
	hubB := e.another(t)
	var muA, muB sync.Mutex
	var alertsA, alertsB []Alert
	hubA.OnAlert(func(al Alert) { muA.Lock(); alertsA = append(alertsA, al); muA.Unlock() })
	hubB.OnAlert(func(al Alert) { muB.Lock(); alertsB = append(alertsB, al); muB.Unlock() })

	hubA.Start()
	hubB.Start()
	hostID := hubA.Hosts()[0].ID
	sess := hostlink.Session{ID: sid, Backend: hostID, Harness: "agy"}

	hubB.SetReadingAtBottom(false)
	hubB.SetWindowFocused(false)
	openAndWaitConv(t, e, hubB, sid)

	hubA.SetWindowFocused(false)
	openAndWaitConv(t, e, hubA, sid)
	runOneTurn(t, e, hubA, sid, "发一轮")

	e.until(t, "hubB 收到未读但保持未读", func() bool {
		return hubB.Status(sess, Local{}).Activity == Unread && hubA.Status(sess, Local{}).Activity == Unread
	})
	// 仅滚回底部但仍失焦 -> 仍未读。
	hubB.SetReadingAtBottom(true)
	if hubB.Status(sess, Local{}).Activity != Unread {
		t.Fatal("unfocused hubB must keep unread after scrolling to bottom")
	}
	active := hubB.ActiveChats(sess, Local{})
	foundCurr := false
	for _, item := range active {
		if item.Session.ID == sid && item.Unread && item.Current {
			foundCurr = true
		}
	}
	if !foundCurr {
		t.Fatalf("hubB todo center should keep current unread while unfocused: %+v", active)
	}
	// 聚焦后立刻自动标已读并同步给 hubA。
	hubB.SetWindowFocused(true)
	e.until(t, "hubB 与 hubA 双端收敛已读", func() bool {
		return hubB.Status(sess, Local{}).Activity != Unread &&
			hubA.Status(sess, Local{}).Activity != Unread &&
			hasAlert(&muB, &alertsB, AlertRead, sid) &&
			hasAlert(&muA, &alertsA, AlertRead, sid)
	})
}

func TestReadStateE2EDelayedMarkReadDoesNotSwallowT2(t *testing.T) {
	e := newE2E(t, `{"steps":[{"text":"第一轮"}]}`+"\n"+`{"steps":[{"text":"第二轮"}]}`+"\n")
	const sid = "aaaaaaaa-0000-4000-8000-000000000105"
	seedAgySession(t, e.server.Home, sid, e.server.Home, "", "防吞新回合")

	markStarted := make(chan int64, 1)
	releaseT1 := make(chan struct{})
	markDone := make(chan struct{}, 1)
	var intercepted atomic.Bool

	hubA := e.hub
	hubB := e.anotherWrap(t, func(d *host.Devices) Connector {
		return &interceptChatDevices{
			Devices: d,
			onCall: func(_ context.Context, method string, params map[string]any, next func() (json.RawMessage, error)) (json.RawMessage, error) {
				if method == "readstate.mark_read" && intercepted.CompareAndSwap(false, true) {
					var upTo int64
					switch v := params["up_to"].(type) {
					case int64:
						upTo = v
					case int:
						upTo = int64(v)
					case float64:
						upTo = int64(v)
					}
					markStarted <- upTo
					<-releaseT1
					res, err := next()
					markDone <- struct{}{}
					return res, err
				}
				return next()
			},
		}
	})

	hubA.Start()
	hubB.Start()
	hostID := hubA.Hosts()[0].ID
	sess := hostlink.Session{ID: sid, Backend: hostID, Harness: "agy"}

	hubA.SetWindowFocused(false)
	openAndWaitConv(t, e, hubA, sid)
	runOneTurn(t, e, hubA, sid, "轮次一")
	e.until(t, "hubB 看到 T1 未读", func() bool { return hubB.Status(sess, Local{}).Activity == Unread })
	t1 := hubB.readState[hostID][sid].TurnEnd

	hubB.MarkSeen(sess)
	gotUpTo := <-markStarted
	if gotUpTo != t1 {
		close(releaseT1)
		t.Fatalf("delayed mark_read up_to = %d, want %d", gotUpTo, t1)
	}

	// 在 mark_read(T1) 卡住期间完成 T2。
	runOneTurn(t, e, hubA, sid, "轮次二")
	e.until(t, "两端看到 T2", func() bool {
		return hubA.readState[hostID][sid].TurnEnd > t1 && hubB.readState[hostID][sid].TurnEnd > t1
	})

	// 放行迟到的 mark_read(T1)，两端必须保留 T2 为未读。
	close(releaseT1)
	<-markDone
	e.until(t, "迟到 mark_read(T1) 落地后 SeenAt==T1 且 T2 仍未读", func() bool {
		a := hubA.readState[hostID][sid]
		b := hubB.readState[hostID][sid]
		return a.SeenAt == t1 && b.SeenAt == t1 && a.TurnEnd > a.SeenAt && b.TurnEnd > b.SeenAt
	})
	if hubA.Status(sess, Local{}).Activity != Unread || hubB.Status(sess, Local{}).Activity != Unread {
		t.Fatalf("T2 was swallowed! hubA=%v hubB=%v", hubA.Status(sess, Local{}), hubB.Status(sess, Local{}))
	}
}

func TestReadStateE2EArchiveAndDeleteCleanup(t *testing.T) {
	e := newE2E(t, `{"steps":[{"text":"归档会话"}]}`+"\n"+`{"steps":[{"text":"删除会话"}]}`+"\n")
	const (
		sidArch = "aaaaaaaa-0000-4000-8000-000000000106"
		sidDel  = "aaaaaaaa-0000-4000-8000-000000000107"
	)
	seedAgySession(t, e.server.Home, sidArch, e.server.Home, "", "待归档")
	seedAgySession(t, e.server.Home, sidDel, e.server.Home, "", "待删除")

	hubA := e.hub
	hubB := e.another(t)
	var muA, muB sync.Mutex
	var alertsA, alertsB []Alert
	hubA.OnAlert(func(al Alert) { muA.Lock(); alertsA = append(alertsA, al); muA.Unlock() })
	hubB.OnAlert(func(al Alert) { muB.Lock(); alertsB = append(alertsB, al); muB.Unlock() })

	hubA.Start()
	hubB.Start()
	hostID := hubA.Hosts()[0].ID
	sArch := hostlink.Session{ID: sidArch, Backend: hostID, Harness: "agy"}
	sDel := hostlink.Session{ID: sidDel, Backend: hostID, Harness: "agy"}

	hubA.SetWindowFocused(false)
	openAndWaitConv(t, e, hubA, sidArch)
	runOneTurn(t, e, hubA, sidArch, "完成归档")
	openAndWaitConv(t, e, hubA, sidDel)
	runOneTurn(t, e, hubA, sidDel, "完成删除")

	e.until(t, "两端均看到两会话未读", func() bool {
		return hubA.Status(sArch, Local{}).Activity == Unread &&
			hubB.Status(sArch, Local{}).Activity == Unread &&
			hubA.Status(sDel, Local{}).Activity == Unread &&
			hubB.Status(sDel, Local{}).Activity == Unread
	})

	// 归档 sidArch -> 两端同步清未读并触发 AlertRead。
	hubA.SetArchived([]hostlink.Session{find(hubA, sidArch)}, true, func(err error) { t.Errorf("archive: %v", err) })
	e.until(t, "归档后两端均撤未读", func() bool {
		return hubA.Status(sArch, Local{}).Activity != Unread &&
			hubB.Status(sArch, Local{}).Activity != Unread &&
			hasAlert(&muA, &alertsA, AlertRead, sidArch) &&
			hasAlert(&muB, &alertsB, AlertRead, sidArch)
	})

	// 结束并删除 sidDel -> read_state.json 移除 sidDel，两端同步清理并触发 AlertRead。
	delConv := hubA.Conv(hubA.ForegroundID()).Conv
	ended := make(chan error, 1)
	go func() { ended <- delConv.End(context.Background()) }()
	e.until(t, "结束待删除进程", func() bool { return !delConv.State().Process })
	if err := <-ended; err != nil {
		t.Fatal(err)
	}
	hubA.CloseChat()
	e.until(t, "sidDel 不再活跃", func() bool { return find(hubA, sidDel).Ended })
	hubA.Delete([]hostlink.Session{find(hubA, sidDel)}, nil, func(err error) { t.Errorf("delete: %v", err) })
	e.until(t, "删除后两端均撤未读与条目", func() bool {
		_, aHas := hubA.readState[hostID][sidDel]
		_, bHas := hubB.readState[hostID][sidDel]
		return !aHas && !bHas &&
			hasAlert(&muA, &alertsA, AlertRead, sidDel) &&
			hasAlert(&muB, &alertsB, AlertRead, sidDel)
	})

	data, err := os.ReadFile(filepath.Join(e.server.Home, ".config", host.LinuxName, "read_state.json"))
	if err != nil {
		t.Fatalf("read read_state.json: %v", err)
	}
	var payload struct {
		Entries map[string]hostlink.ReadStateEntry `json:"entries"`
	}
	if err := json.Unmarshal(data, &payload); err != nil {
		t.Fatalf("parse read_state.json: %v", err)
	}
	if _, exists := payload.Entries[sidDel]; exists {
		t.Fatalf("deleted session %s still in read_state.json: %s", sidDel, data)
	}
	if entry, exists := payload.Entries[sidArch]; !exists || (entry.TurnEnd > 0 && entry.TurnEnd > entry.SeenAt) {
		t.Fatalf("archived session %s should be marked read in read_state.json: %s", sidArch, data)
	}
}

func TestReadStateE2EReconnectSuppressesReadAlertBeforeActivity(t *testing.T) {
	e := newE2E(t, `{"steps":[{"text":"重连期间已读"}]}`+"\n")
	const sid = "aaaaaaaa-0000-4000-8000-000000000108"
	seedAgySession(t, e.server.Home, sid, e.server.Home, "", "防重连误报")

	hubA := e.hub
	hubB := e.another(t)
	var muB sync.Mutex
	var alertsB []Alert
	hubB.OnAlert(func(al Alert) { muB.Lock(); alertsB = append(alertsB, al); muB.Unlock() })

	hubA.Start()
	hubB.Start()
	hostID := hubA.Hosts()[0].ID
	sess := hostlink.Session{ID: sid, Backend: hostID, Harness: "agy"}
	e.until(t, "hubB 初始就绪", func() bool { return find(hubB, sid).ID != "" })

	openAndWaitConv(t, e, hubA, sid)
	hubA.SetWindowFocused(true)
	hubB.SetAway(false)
	// hubB 退后台断订阅（保留 lastKnownActivity），期间 hubA 完成一轮并已读。
	hubB.SetAway(true)
	runOneTurn(t, e, hubA, sid, "完成并已读")
	e.until(t, "hubA 已自动标已读", func() bool {
		rs := hubA.readState[hostID][sid]
		return rs.TurnEnd > 0 && rs.SeenAt >= rs.TurnEnd
	})

	// 预设 hubB 的 lastKnownActivity 为 answering，确保重连时若 conv.activity 先于 readstate.update 到达必会误弹 AlertFinished。
	hubB.lastKnownActivity[hostID] = map[string]hostlink.Activity{
		sid: {State: "answering", TurnEnd: 1},
	}

	// hubB 回前台重连：readstate.watch 排在 conv.activity 之前，必先应用 SeenAt==TurnEnd 再处理 activity，绝不误弹 AlertFinished。
	hubB.SetAway(false)
	e.until(t, "hubB 重连同步已读水位", func() bool {
		rs := hubB.readState[hostID][sid]
		return rs.TurnEnd > 0 && rs.SeenAt >= rs.TurnEnd
	})
	e.until(t, "hubB 收到 conv.activity", func() bool {
		_, ok := hubB.activity[hostID][sid]
		return ok
	})
	if hasAlert(&muB, &alertsB, AlertFinished, sid) {
		muB.Lock()
		defer muB.Unlock()
		t.Fatalf("readstate.watch before conv.activity must suppress already-read AlertFinished on reconnect: %+v", alertsB)
	}
	if hubB.Status(sess, Local{}).Activity == Unread {
		t.Fatal("hubB should not show Unread after reconnect")
	}
}
