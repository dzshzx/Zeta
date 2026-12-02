package mobile

import (
	"encoding/json"
	"fmt"
	"reflect"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/dzshzx/Zeta/client/hostlink"
	"github.com/dzshzx/Zeta/hub"
	"github.com/dzshzx/Zeta/hub/chat/items"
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

// waitHarnessesFetched 等设备 id 的对话连接问到核心的工具描述、存进中枢（连上后另起一路取，晚到时设备块会跟着变）。
func waitHarnessesFetched(t *testing.T, c *Core, changed chan struct{}, id string) {
	t.Helper()
	builtin := &hub.BuiltinHarnesses()[0]
	until(t, c, changed, func() bool { return &c.hub.Harnesses(id)[0] != builtin })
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

	waitHarnessesFetched(t, c, changed, id)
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

// fullItems 是 chat 的条目变化里打头的整份（没有整份时 ok 为假）。
func fullItems(ch *Chat) (n int, ok bool) {
	if ch == nil || len(ch.Items) == 0 || !ch.Items[0].Full {
		return 0, false
	}
	return len(ch.Items[0].Items), true
}

// 混用 state 和 state.delta（同一份条目变化两边都会取走）：哪一边取走了，另一边下一次整份交条目，不丢；不混用时各自照常只交变化，
// 不会每次都是整份。iOS 只用 state，Android 只用 state.delta / state.snapshot。
func TestStateAndDeltaMixedDoNotLoseItems(t *testing.T) {
	c, d, changed, id := setupDeltaCore(t)
	// 假核心像真的一样：每次 conv.open（连上时中枢会再开一次）交状态和到现在为止的全部条目
	var mu sync.Mutex
	var pushed []string
	d.OnChat = func(l *hubtest.ChatLink) {
		l.Connect()
		l.OnCall(func(call hubtest.Call) (json.RawMessage, error) {
			if call.Method == "conv.open" {
				mu.Lock()
				all := strings.Join(pushed, ",")
				mu.Unlock()
				l.Push(hubtest.Recorded("open", call.Conv())[0])
				l.Push(`{"type":"conv.items","conv":"` + call.Conv() + `","full":true,"items":[` + all + `]}`)
			}
			return nil, nil
		})
	}
	cur := ApplyDelta(State{}, call[StateDelta](t, c, "state.delta", map[string]any{"since": 0}))
	call[OKReply](t, c, "new", map[string]string{"backend": id})
	until(t, c, changed, func() bool { ch := c.hub.Chat(); return ch != nil && !ch.Opening })
	waitModelCatalogReady(t, c, changed)
	cur = ApplyDelta(cur, call[StateDelta](t, c, "state.delta", map[string]any{"since": cur.Seq}))
	l := d.Chat(id)
	// push 在对话末尾加一条回答（核心推来的 conv.items）
	push := func(text string) {
		item := fmt.Sprintf(`{"kind":"answer","id":"a-%s","text":"%s"}`, text, text)
		mu.Lock()
		n := len(pushed)
		pushed = append(pushed, item)
		mu.Unlock()
		l.Push(fmt.Sprintf(`{"type":"conv.items","conv":"w1","at":%d,"remove":0,"items":[%s]}`, n, item))
		until(t, c, changed, func() bool {
			return slices.ContainsFunc(c.hub.Chat().Conv.Items(), func(it items.Item) bool { return it.ID == "a-"+text })
		})
	}

	// state 取走了这一轮的条目变化：下一次 state.delta 整份，套上后和快照一样
	push("一")
	if st := call[State](t, c, "state", nil); st.Chat == nil || len(st.Chat.Items) == 0 {
		t.Fatalf("state 应交出这一轮的条目变化：%+v", st.Chat)
	}
	dAfterState := call[StateDelta](t, c, "state.delta", map[string]any{"since": cur.Seq})
	if !dAfterState.Full || dAfterState.State == nil {
		t.Fatalf("调过 state 后 state.delta 应回退整份：%+v", dAfterState)
	}
	cur = ApplyDelta(cur, dAfterState)
	got, ok := fullItems(cur.Chat)
	snap := call[State](t, c, "state.snapshot", nil)
	want, _ := fullItems(snap.Chat)
	if !ok || got != want || got == 0 {
		t.Fatalf("整份的条目 %d 项，快照 %d 项", got, want)
	}
	// 不再混用时照常是增量
	push("二")
	if dNext := call[StateDelta](t, c, "state.delta", map[string]any{"since": snap.Seq}); dNext.Full || dNext.Chat == nil {
		t.Fatalf("只用 state.delta 时应是增量：%+v", dNext)
	}

	// state.delta 取走了条目变化：下一次 state 整份交条目
	push("三")
	_ = call[StateDelta](t, c, "state.delta", map[string]any{"since": c.Seq()})
	st := call[State](t, c, "state", nil)
	n, ok := fullItems(st.Chat)
	all := call[State](t, c, "state.snapshot", nil)
	total, _ := fullItems(all.Chat)
	if !ok || n != total {
		t.Fatalf("调过 state.delta 后 state 应整份交条目：%d 项（全部 %d 项）", n, total)
	}
	// 只用 state 时照常只交变化：刚取过整份、没有新变化时没有条目变化
	call[State](t, c, "state", nil)
	if again := call[State](t, c, "state", nil); again.Chat == nil || len(again.Chat.Items) != 0 {
		t.Fatalf("只用 state 时不该每次整份：%+v", again.Chat.Items)
	}
}
