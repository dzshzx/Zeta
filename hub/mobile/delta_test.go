package mobile

import (
	"encoding/json"
	"reflect"
	"testing"

	"github.com/dzshzx/Zeta/client/hostlink"
	"github.com/dzshzx/Zeta/hub/hubtest"
)

func setupDeltaCore(t *testing.T) (*Core, *hubtest.Devices, chan struct{}, string) {
	t.Helper()
	c, d, changed := newWatchedCore(t)
	d.OnChat = func(l *hubtest.ChatLink) {
		l.Connect()
		l.OnCall(func(call hubtest.Call) (json.RawMessage, error) {
			if call.Method == "conv.open" {
				for _, line := range hubtest.Recorded("open", call.Conv()) {
					l.Push(line)
				}
			}
			return nil, nil
		})
	}
	p := call[Probed](t, c, "probe", map[string]string{"target": "me@box"})
	call[OKReply](t, c, "add", map[string]string{"token": p.Token})
	st := call[State](t, c, "state", nil)
	return c, d, changed, st.Devices[0].ID
}

func waitModelCatalogReady(t *testing.T, c *Core, changed chan struct{}) {
	t.Helper()
	until(t, c, changed, func() bool {
		for _, src := range c.comp().models {
			if src.pending {
				return false
			}
		}
		return true
	})
}

func assertEmptyDeltaJSON(t *testing.T, c *Core, seq uint64) {
	t.Helper()
	raw := c.Call("state.delta", mustJSON(map[string]any{"since": seq}))
	var obj map[string]any
	if err := json.Unmarshal(raw, &obj); err != nil {
		t.Fatalf("unmarshal empty delta: %v", err)
	}
	if len(obj) != 3 || obj["full"] != false {
		t.Fatalf("empty delta should only have seq/base_seq/full, got %s", raw)
	}
	var d StateDelta
	_ = json.Unmarshal(raw, &d)
	if d.Seq != seq || d.BaseSeq != seq {
		t.Fatalf("empty delta seq mismatch: %+v (want %d)", d, seq)
	}
}

func TestStateDeltaEmptyAndSingleBlockUpdates(t *testing.T) {
	c, d, _ := newWatchedCore(t)

	// since=0 回退全量
	d0 := call[StateDelta](t, c, "state.delta", map[string]any{"since": 0})
	if !d0.Full || d0.State == nil || d0.Seq == 0 || d0.State.Seq != d0.Seq {
		t.Fatalf("since=0 delta = %+v", d0)
	}
	cur := ApplyDelta(State{}, d0)
	assertEmptyDeltaJSON(t, c, cur.Seq)

	// 添加设备：仅下发 devices/listed/backend
	p := call[Probed](t, c, "probe", map[string]string{"target": "me@box"})
	call[OKReply](t, c, "add", map[string]string{"token": p.Token})
	dAdd := call[StateDelta](t, c, "state.delta", map[string]any{"since": cur.Seq})
	if dAdd.Full || dAdd.Seq <= cur.Seq || dAdd.BaseSeq != cur.Seq {
		t.Fatalf("add delta header = %+v", dAdd)
	}
	if dAdd.Devices == nil || dAdd.Listed == nil || dAdd.Backend == nil ||
		dAdd.Sessions != nil || dAdd.Side != nil || dAdd.Chat != nil || dAdd.Problem != nil {
		t.Fatalf("unexpected blocks in add delta: %+v", dAdd)
	}
	cur = ApplyDelta(cur, dAdd)
	id := cur.Devices[0].ID

	// 仅改会话列表：只发 sessions
	d.Push(id, hostlink.SessionsUpdate{
		Full:   true,
		Upsert: []hostlink.Session{{ID: "s1", Title: "第一条", Cwd: "/home/me/app", Updated: 100}},
	})
	c.Do(func() {})
	dSess := call[StateDelta](t, c, "state.delta", map[string]any{"since": cur.Seq})
	if dSess.Full || dSess.Seq <= cur.Seq || dSess.Sessions == nil || len(*dSess.Sessions) != 1 ||
		dSess.Devices != nil || dSess.Listed != nil || dSess.Backend != nil || dSess.Side != nil || dSess.Chat != nil {
		t.Fatalf("only sessions should be sent: %+v", dSess)
	}
	cur = ApplyDelta(cur, dSess)

	// 仅改排序：只发 side
	call[OKReply](t, c, "sort", map[string]string{"sort": "created"})
	dSide := call[StateDelta](t, c, "state.delta", map[string]any{"since": cur.Seq})
	if dSide.Full || dSide.Seq <= cur.Seq || dSide.Side == nil || dSide.Side.Sort != "created" ||
		dSide.Devices != nil || dSide.Sessions != nil || dSide.Chat != nil {
		t.Fatalf("only side should be sent: %+v", dSide)
	}
}

func TestStateDeltaChatAlignmentAndFallbacks(t *testing.T) {
	c, d, changed, id := setupDeltaCore(t)
	d0 := call[StateDelta](t, c, "state.delta", map[string]any{"since": 0})
	cur := ApplyDelta(State{}, d0)

	// 打开新对话：换对话必须回退 full=true
	call[OKReply](t, c, "new", map[string]string{"backend": id})
	until(t, c, changed, func() bool { ch := c.hub.Chat(); return ch != nil && !ch.Opening })
	dOpen := call[StateDelta](t, c, "state.delta", map[string]any{"since": cur.Seq})
	if !dOpen.Full || dOpen.State == nil || dOpen.State.Chat == nil ||
		len(dOpen.State.Chat.Items) != 1 || !dOpen.State.Chat.Items[0].Full {
		t.Fatalf("opening chat should fallback to full delta: %+v", dOpen)
	}
	cur = ApplyDelta(cur, dOpen)

	waitModelCatalogReady(t, c, changed)
	cur = ApplyDelta(cur, call[StateDelta](t, c, "state.delta", map[string]any{"since": cur.Seq}))

	// 推来一轮条目：仅发 chat 增量块
	l := d.Chat(id)
	for _, line := range hubtest.Recorded("turn", "w1") {
		l.Push(line)
	}
	c.Do(func() {})
	dTurn := call[StateDelta](t, c, "state.delta", map[string]any{"since": cur.Seq})
	if dTurn.Full || dTurn.Chat == nil || len(dTurn.Chat.Items) == 0 ||
		dTurn.Devices != nil || dTurn.Sessions != nil || dTurn.Side != nil {
		t.Fatalf("expected chat-only incremental delta: %+v", dTurn)
	}
	cur = ApplyDelta(cur, dTurn)
	assertEmptyDeltaJSON(t, c, cur.Seq)

	// 序号落后回退 full=true
	staleSeq := cur.Seq - 1
	dStale := call[StateDelta](t, c, "state.delta", map[string]any{"since": staleSeq})
	if !dStale.Full || dStale.State == nil || dStale.BaseSeq != staleSeq {
		t.Fatalf("stale since=%d should fallback to full: %+v", staleSeq, dStale)
	}

	// 显式全量快照 state.snapshot 与多次增量应用结果完全一致
	snap := call[State](t, c, "state.snapshot", nil)
	if snap.Seq != cur.Seq {
		t.Fatalf("snapshot seq=%d != incremental seq=%d", snap.Seq, cur.Seq)
	}
	cur = ApplyDelta(cur, StateDelta{Seq: cur.Seq, BaseSeq: cur.Seq})
	if !reflect.DeepEqual(cur, snap) {
		t.Fatalf("applied state differs from snapshot:\napplied: %s\nsnapshot: %s", mustJSON(cur), mustJSON(snap))
	}

	// resync 后下一次 state.delta 强制回退 full=true
	call[OKReply](t, c, "resync", nil)
	dResync := call[StateDelta](t, c, "state.delta", map[string]any{"since": snap.Seq})
	if !dResync.Full || dResync.State == nil {
		t.Fatalf("after resync, state.delta should return full: %+v", dResync)
	}
}
