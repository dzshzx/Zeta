package hub

import (
	"errors"
	"fmt"
	"math"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/dzshzx/Zeta/client/hostlink"
	"github.com/dzshzx/Zeta/hub/hubtest"
)

// 全局手动排序的分组和先后：固定分为「置顶」与「对话」两组，按 Rank 降序排（不看 Updated/Replied），相同时按 Key；
// 新开的会话未出现在列表时 Rank 默认为 now，自动排在最上面。
func TestUnifiedManualGroupAndOrder(t *testing.T) {
	d := hubtest.NewDevices()
	h, _, _ := newHubIn(t, d)
	x, _ := h.AddHost("box", "", d.Found("box"))
	now := time.Date(2026, 11, 22, 15, 0, 0, 0, time.Local)
	midnight := time.Date(2026, 11, 22, 0, 0, 0, 0, time.Local).UnixMilli()
	hour := int64(time.Hour / time.Millisecond)
	d.Push(x.ID, hostlink.SessionsUpdate{Full: true, Upsert: []hostlink.Session{
		{ID: "old-busy", Created: midnight - 5*hour, Replied: midnight + 2*hour, Rank: 5, Updated: midnight + 9*hour},
		{ID: "new", Created: midnight + 3*hour, Replied: midnight + 4*hour, Rank: 9, Updated: midnight + 4*hour},
		{ID: "old", Created: midnight - 9*hour, Replied: midnight - hour, Rank: 5, Updated: midnight - hour},
		{ID: "pinned", Created: midnight - 20*hour, Replied: midnight + hour, Rank: 1, Pinned: true},
		{ID: "pinned2", Created: midnight + hour, Replied: midnight - 2*hour, Rank: 2, Pinned: true},
		{ID: "gone", Created: midnight + 5*hour, Replied: midnight + 5*hour, Rank: 100, Archived: true},
	}})
	g := h.Groups(now, hostlink.Session{})
	// Rank 相同（old-busy、old 都是 5）时按 Key
	if !reflect.DeepEqual(ids(g.Pinned), []string{"pinned2", "pinned"}) || !reflect.DeepEqual(ids(g.Chats), []string{"new", "old", "old-busy"}) {
		t.Errorf("分组先后不对：pinned=%v chats=%v", ids(g.Pinned), ids(g.Chats))
	}
	if got := ids(h.Archived(now, hostlink.Session{})); !reflect.DeepEqual(got, []string{"gone"}) {
		t.Errorf("归档 %v", got)
	}
	current := hostlink.Session{Backend: x.ID, ID: "fresh"}
	g = h.Groups(now, current)
	if len(g.Chats) == 0 || g.Chats[0].ID != "fresh" {
		t.Errorf("开着的新会话不在最上面 %v", ids(g.Chats))
	}
}

// manualHub 是列着一台设备的中枢，会话按 ranks 给的位置（会话号 s0、s1……），pinned 里的置顶。
func manualHub(t *testing.T, ranks []float64, pinned ...string) (*Hub, *hubtest.Devices, string) {
	t.Helper()
	d := hubtest.NewDevices()
	h, _ := newHub(t, d)
	x, _ := h.AddHost("box", "", d.Found("box"))
	var list []hostlink.Session
	for i, r := range ranks {
		id := fmt.Sprintf("s%d", i)
		list = append(list, hostlink.Session{ID: id, Created: 1, Rank: r, Pinned: slices.Contains(pinned, id)})
	}
	d.Push(x.ID, hostlink.SessionsUpdate{Full: true, Upsert: list})
	h.Groups(time.Now(), hostlink.Session{})
	return h, d, x.ID
}

// session 是设备 id 上的会话 sid。
func session(id, sid string) hostlink.Session { return hostlink.Session{Backend: id, ID: sid} }

func sessionPtr(id, sid string) *hostlink.Session {
	s := session(id, sid)
	return &s
}

// orders 是发出的 sessions.order：会话号 → 位置。
func orders(t *testing.T, d *hubtest.Devices) map[string]float64 {
	t.Helper()
	out := map[string]float64{}
	for _, call := range d.TakeCallStrings("sessions.") {
		var sid string
		var rank float64
		_, rest, ok := strings.Cut(call, " sessions.order ")
		if !ok {
			continue
		}
		if _, err := fmt.Sscanf(rest, `{"rank":%g,"session":%q}`, &rank, &sid); err != nil {
			t.Fatalf("不是 sessions.order：%q（%v）", call, err)
		}
		out[sid] = rank
	}
	return out
}

// 拖到两行中间取两者的中点，拖到最上面、最下面比挨着的大、小 1000；界面马上照新位置排。
func TestMovePicksMidpointTopAndBottom(t *testing.T) {
	cases := []struct {
		what       string
		drag, onto string
		below      bool
		want       map[string]float64
		order      []string
		ranks      []float64
	}{
		{what: "中间", drag: "s3", onto: "s1", below: true, ranks: []float64{400, 300, 200, 100},
			want: map[string]float64{"s3": 250}, order: []string{"s0", "s1", "s3", "s2"}},
		{what: "最上面", drag: "s2", onto: "s0", ranks: []float64{400, 300, 200, 100},
			want: map[string]float64{"s2": 1400}, order: []string{"s2", "s0", "s1", "s3"}},
		{what: "最下面", drag: "s0", onto: "s3", below: true, ranks: []float64{400, 300, 200, 100},
			want: map[string]float64{"s0": -900}, order: []string{"s1", "s2", "s3", "s0"}},
		{what: "下面那行的上半", drag: "s0", onto: "s2", ranks: []float64{400, 300, 200, 100},
			want: map[string]float64{"s0": 250}, order: []string{"s1", "s0", "s2", "s3"}},
	}
	for _, c := range cases {
		h, d, id := manualHub(t, c.ranks)
		if !h.CanMove(session(id, c.drag), sessionPtr(id, c.onto), false, c.below) {
			t.Errorf("%s：说不能挪", c.what)
		}
		if !h.Move(session(id, c.drag), sessionPtr(id, c.onto), false, c.below, func(err error) { t.Error(err) }) {
			t.Errorf("%s：没挪", c.what)
			continue
		}
		if got := orders(t, d); !reflect.DeepEqual(got, c.want) {
			t.Errorf("%s：发出 %v，要 %v", c.what, got, c.want)
		}
		if got := ids(h.Groups(time.Now(), hostlink.Session{}).Chats); !reflect.DeepEqual(got, c.order) {
			t.Errorf("%s：先后 %v，要 %v", c.what, got, c.order)
		}
	}
}

// 中点分不开（等于邻居）时，从落点往下挨着的几行在上面那行和下一个分得开的行之间均匀重排，逐个发 sessions.order。
func TestMoveSpreadsWhenThereIsNoRoom(t *testing.T) {
	h, d, id := manualHub(t, []float64{400, 300, 300, 100, 50})
	if !h.Move(session(id, "s4"), sessionPtr(id, "s1"), false, true, func(err error) { t.Error(err) }) {
		t.Fatal("没挪")
	}
	step := (300 - 100) / 3.0
	want := map[string]float64{"s4": 300 - step, "s2": 300 - 2*step}
	if got := orders(t, d); !reflect.DeepEqual(got, want) {
		t.Errorf("发出 %v，要 %v", got, want)
	}
	if got := ids(h.Groups(time.Now(), hostlink.Session{}).Chats); !reflect.DeepEqual(got, []string{"s0", "s1", "s4", "s2", "s3"}) {
		t.Errorf("先后 %v", got)
	}
	a := 1e12
	b := math.Nextafter(a, math.Inf(1))
	h, d, id = manualHub(t, []float64{b, a, a - 10, 5})
	if !h.Move(session(id, "s3"), sessionPtr(id, "s0"), false, true, func(err error) { t.Error(err) }) {
		t.Fatal("没挪")
	}
	got := orders(t, d)
	if len(got) != 2 || !(b > got["s3"] && got["s3"] > got["s1"] && got["s1"] > a-10) {
		t.Errorf("挨着的两行：发出 %v", got)
	}
	if got := ids(h.Groups(time.Now(), hostlink.Session{}).Chats); !reflect.DeepEqual(got, []string{"s0", "s3", "s1", "s2"}) {
		t.Errorf("先后 %v", got)
	}
}

// 落回原处、拖到自己身上无效；置顶组内照常调序；支持跨组拖进置顶区、拖回对话区、以及拖进原本空的置顶区。
func TestMoveSameGroupGuardsAndCrossGroupPin(t *testing.T) {
	h, d, id := manualHub(t, []float64{400, 300, 200, 100}, "s0", "s1")
	nope := func(what string, drag, onto string, targetPinned, below bool) {
		t.Helper()
		if h.CanMove(session(id, drag), sessionPtr(id, onto), targetPinned, below) ||
			h.Move(session(id, drag), sessionPtr(id, onto), targetPinned, below, func(err error) { t.Error(err) }) {
			t.Errorf("%s：挪了", what)
		}
	}
	nope("落回原处（下面那行的上半）", "s2", "s3", false, false)
	nope("落回原处（上面那行的下半）", "s3", "s2", false, true)
	nope("拖到自己身上", "s2", "s2", false, true)
	if got := d.TakeCalls("sessions."); len(got) != 0 {
		t.Errorf("发出了 %v", got)
	}
	// 置顶组内调序
	if !h.Move(session(id, "s1"), sessionPtr(id, "s0"), true, false, func(err error) { t.Error(err) }) {
		t.Fatal("置顶组里没挪")
	}
	if got := orders(t, d); !reflect.DeepEqual(got, map[string]float64{"s1": 1400}) {
		t.Errorf("置顶组里：发出 %v", got)
	}
	// 普通对话 s3 跨组拖进置顶组（落在 s1 与 s0 之间）
	if !h.Move(session(id, "s3"), sessionPtr(id, "s1"), true, true, func(err error) { t.Error(err) }) {
		t.Fatal("跨组置顶没挪")
	}
	g := h.Groups(time.Now(), hostlink.Session{})
	if !reflect.DeepEqual(ids(g.Pinned), []string{"s1", "s3", "s0"}) || !reflect.DeepEqual(ids(g.Chats), []string{"s2"}) {
		t.Fatalf("跨组置顶后分组不对：pinned=%v chats=%v", ids(g.Pinned), ids(g.Chats))
	}
	calls := d.TakeCallStrings("sessions.")
	if len(calls) != 2 || !strings.Contains(calls[0], `sessions.pin {"pinned":true,"session":"s3"}`) ||
		!strings.Contains(calls[1], `sessions.order {"rank":900,"session":"s3"}`) {
		t.Fatalf("跨组置顶核心调用不对：%v", calls)
	}
	// 置顶对话 s0 跨组拖回对话组顶部（落在 s2 上方）
	if !h.Move(session(id, "s0"), sessionPtr(id, "s2"), false, false, func(err error) { t.Error(err) }) {
		t.Fatal("跨组取消置顶没挪")
	}
	g = h.Groups(time.Now(), hostlink.Session{})
	if !reflect.DeepEqual(ids(g.Pinned), []string{"s1", "s3"}) || !reflect.DeepEqual(ids(g.Chats), []string{"s0", "s2"}) {
		t.Fatalf("跨组取消置顶后分组不对：pinned=%v chats=%v", ids(g.Pinned), ids(g.Chats))
	}
	calls = d.TakeCallStrings("sessions.")
	if len(calls) != 2 || !strings.Contains(calls[0], `sessions.pin {"pinned":false,"session":"s0"}`) ||
		!strings.Contains(calls[1], `sessions.order {"rank":1200,"session":"s0"}`) {
		t.Fatalf("跨组取消置顶核心调用不对：%v", calls)
	}

	// 原本无置顶会话时，把普通对话拖进空置顶区（target == nil）：只发 sessions.pin
	h2, d2, id2 := manualHub(t, []float64{300, 200})
	if !h2.CanMove(session(id2, "s1"), nil, true, false) ||
		!h2.Move(session(id2, "s1"), nil, true, false, func(err error) { t.Error(err) }) {
		t.Fatal("拖进空置顶区失败")
	}
	g2 := h2.Groups(time.Now(), hostlink.Session{})
	if !reflect.DeepEqual(ids(g2.Pinned), []string{"s1"}) || !reflect.DeepEqual(ids(g2.Chats), []string{"s0"}) {
		t.Fatalf("拖进空置顶区后分组不对：pinned=%v chats=%v", ids(g2.Pinned), ids(g2.Chats))
	}
	if calls2 := d2.TakeCallStrings("sessions."); len(calls2) != 1 || !strings.Contains(calls2[0], `sessions.pin {"pinned":true,"session":"s1"}`) {
		t.Fatalf("拖进空置顶区应仅调用 sessions.pin：%v", calls2)
	}
}

// 核心拒绝 sessions.order 或 sessions.pin 时改回原来的位置与置顶状态，原因交给 failed。
func TestMoveRevertsWhenTheCoreRefuses(t *testing.T) {
	h, d, id := manualHub(t, []float64{400, 300, 200})
	d.FailMethod("sessions.order", errors.New("写不进去"))
	var failed []error
	if !h.Move(session(id, "s2"), sessionPtr(id, "s0"), false, false, func(err error) { failed = append(failed, err) }) {
		t.Fatal("没挪")
	}
	if len(failed) != 1 || failed[0].Error() != "写不进去" {
		t.Errorf("failed %v", failed)
	}
	if got := ids(h.Groups(time.Now(), hostlink.Session{}).Chats); !reflect.DeepEqual(got, []string{"s0", "s1", "s2"}) {
		t.Errorf("没改回去：%v", got)
	}
	if r := find(h, "s2").Rank; r != 200 {
		t.Errorf("s2 的位置 %v", r)
	}

	// 跨组置顶时 sessions.pin 失败：置顶状态与 Rank 全部回滚
	h2, d2, id2 := manualHub(t, []float64{400, 200}, "s0")
	d2.FailMethod("sessions.pin", errors.New("不让置顶"))
	var pinFailed []error
	if !h2.Move(session(id2, "s1"), sessionPtr(id2, "s0"), true, false, func(err error) { pinFailed = append(pinFailed, err) }) {
		t.Fatal("跨组没挪")
	}
	if len(pinFailed) != 1 || pinFailed[0].Error() != "不让置顶" {
		t.Errorf("pinFailed %v", pinFailed)
	}
	g2 := h2.Groups(time.Now(), hostlink.Session{})
	if !reflect.DeepEqual(ids(g2.Pinned), []string{"s0"}) || !reflect.DeepEqual(ids(g2.Chats), []string{"s1"}) || find(h2, "s1").Rank != 200 {
		t.Errorf("跨组 pin 失败未完整回滚：pinned=%v chats=%v rank=%v", ids(g2.Pinned), ids(g2.Chats), find(h2, "s1").Rank)
	}

	// 本地待迁置顶跨组取消置顶失败时，本地置顶标记一并回滚
	h3, d3, id3 := manualHub(t, []float64{400, 200})
	h3.pins.keys[id3+"/s0"] = true
	h3.changed()
	d3.FailMethod("sessions.pin", errors.New("网络中断"))
	var unpinFailed []error
	if !h3.Move(session(id3, "s0"), sessionPtr(id3, "s1"), false, false, func(err error) { unpinFailed = append(unpinFailed, err) }) {
		t.Fatal("跨组取消置顶没挪")
	}
	if len(unpinFailed) != 1 || !h3.Pinned(session(id3, "s0")) || find(h3, "s0").Pinned {
		t.Errorf("本地待迁置顶失败未正确回滚：err=%v pinned=%v corePinned=%v", unpinFailed, h3.Pinned(session(id3, "s0")), find(h3, "s0").Pinned)
	}
}

// 落在末尾且上一行 Rank 极大以致减 rankGap 分不开时，spread 不应越界 panic。
func TestSpreadAtTailWithHugeRankDoesNotPanic(t *testing.T) {
	list := []hostlink.Session{
		{ID: "s0", Rank: 1e20},
		{ID: "s1", Rank: 1e20},
	}
	if got := placeRanks(list, 1); len(got) != 0 {
		t.Errorf("不可分时应返回空，实际 %v", got)
	}
}

// 取消置顶与置顶的落位规则：
// 取消置顶：活动会话放到对话区首位；已结束会话放到对话区最后一个活动会话下方（无活动会话时即首位）。
// 置顶：放到置顶区首位（含置顶已归档会话）。核心拒绝 sessions.pin 时 Rank 一并回滚。
func TestTogglePinMovesToGroupEntry(t *testing.T) {
	d := hubtest.NewDevices()
	h, _ := newHub(t, d)
	x, _ := h.AddHost("box", "", d.Found("box"))
	now := time.Now()
	d.Push(x.ID, hostlink.SessionsUpdate{Full: true, Upsert: []hostlink.Session{
		{ID: "pin-top", Rank: 900, Pinned: true},
		{ID: "pin-live", Rank: 10, Pinned: true, Ended: false},
		{ID: "pin-ended", Rank: 20, Pinned: true, Ended: true},
		{ID: "live1", Rank: 400, Ended: false},
		{ID: "live2", Rank: 300, Ended: false},
		{ID: "ended1", Rank: 200, Ended: true},
		{ID: "ended2", Rank: 100, Ended: true},
		{ID: "arch1", Rank: 5, Archived: true, Ended: true},
	}})
	h.Groups(now, hostlink.Session{})

	// 1. 取消置顶活动会话 pin-live：移到对话区第 1 位
	h.TogglePin(find(h, "pin-live"), func(err error) { t.Error(err) })
	g := h.Groups(now, hostlink.Session{})
	if got := ids(g.Chats); !reflect.DeepEqual(got, []string{"pin-live", "live1", "live2", "ended1", "ended2"}) {
		t.Fatalf("活动会话取消置顶后顺序不对：%v", got)
	}
	if got := orders(t, d); !reflect.DeepEqual(got, map[string]float64{"pin-live": 1400}) {
		t.Fatalf("活动会话取消置顶发出的 order = %v", got)
	}

	// 2. 取消置顶已结束会话 pin-ended：放到最后一个活动会话 live2 的下方（ended1 上方）
	h.TogglePin(find(h, "pin-ended"), func(err error) { t.Error(err) })
	g = h.Groups(now, hostlink.Session{})
	if got := ids(g.Chats); !reflect.DeepEqual(got, []string{"pin-live", "live1", "live2", "pin-ended", "ended1", "ended2"}) {
		t.Fatalf("已结束会话取消置顶后顺序不对：%v", got)
	}
	if got := orders(t, d); !reflect.DeepEqual(got, map[string]float64{"pin-ended": 250}) {
		t.Fatalf("已结束会话取消置顶发出的 order = %v", got)
	}

	// 3. 置顶旧会话 ended2：移到置顶区首位（pin-top 上方）
	h.TogglePin(find(h, "ended2"), func(err error) { t.Error(err) })
	g = h.Groups(now, hostlink.Session{})
	if got := ids(g.Pinned); !reflect.DeepEqual(got, []string{"ended2", "pin-top"}) {
		t.Fatalf("置顶旧会话后置顶区顺序不对：%v", got)
	}
	if got := orders(t, d); !reflect.DeepEqual(got, map[string]float64{"ended2": 1900}) {
		t.Fatalf("置顶旧会话发出的 order = %v", got)
	}

	// 4. 置顶已归档会话 arch1：取消归档并移到置顶区首位
	h.TogglePin(find(h, "arch1"), func(err error) { t.Error(err) })
	g = h.Groups(now, hostlink.Session{})
	if got := ids(g.Pinned); !reflect.DeepEqual(got, []string{"arch1", "ended2", "pin-top"}) {
		t.Fatalf("置顶已归档会话后置顶区顺序不对：%v", got)
	}
	if got := orders(t, d); !reflect.DeepEqual(got, map[string]float64{"arch1": 2900}) {
		t.Fatalf("置顶已归档会话发出的 order = %v", got)
	}

	// 5. 核心拒绝 sessions.pin 时 Rank 一并回滚
	d.FailMethod("sessions.pin", errors.New("拒绝"))
	var failed []error
	oldRank := find(h, "ended1").Rank
	h.TogglePin(find(h, "ended1"), func(err error) { failed = append(failed, err) })
	if len(failed) != 1 || find(h, "ended1").Pinned || find(h, "ended1").Rank != oldRank {
		t.Fatalf("pin 失败未回滚：err=%v session=%+v", failed, find(h, "ended1"))
	}
	d.FailMethod("sessions.pin", nil)
	d.TakeCallStrings("sessions.")

	// 6. 对话区全是已结束会话时，取消置顶已结束会话放到首位
	d2 := hubtest.NewDevices()
	h2, _ := newHub(t, d2)
	x2, _ := h2.AddHost("box2", "", d2.Found("box2"))
	d2.Push(x2.ID, hostlink.SessionsUpdate{Full: true, Upsert: []hostlink.Session{
		{ID: "p-end", Rank: 10, Pinned: true, Ended: true},
		{ID: "e1", Rank: 400, Ended: true},
		{ID: "e2", Rank: 300, Ended: true},
	}})
	h2.Groups(now, hostlink.Session{})
	h2.TogglePin(find(h2, "p-end"), func(err error) { t.Error(err) })
	if got := ids(h2.Groups(now, hostlink.Session{}).Chats); !reflect.DeepEqual(got, []string{"p-end", "e1", "e2"}) {
		t.Fatalf("无活动会话时已结束会话取消置顶应在首位：%v", got)
	}

	// 7. 对话区全是活动会话时，取消置顶已结束会话放到末尾（最后一个活动会话下方）
	d3 := hubtest.NewDevices()
	h3, _ := newHub(t, d3)
	x3, _ := h3.AddHost("box3", "", d3.Found("box3"))
	d3.Push(x3.ID, hostlink.SessionsUpdate{Full: true, Upsert: []hostlink.Session{
		{ID: "p-end", Rank: 900, Pinned: true, Ended: true},
		{ID: "l1", Rank: 400, Ended: false},
		{ID: "l2", Rank: 300, Ended: false},
	}})
	h3.Groups(now, hostlink.Session{})
	h3.TogglePin(find(h3, "p-end"), func(err error) { t.Error(err) })
	if got := ids(h3.Groups(now, hostlink.Session{}).Chats); !reflect.DeepEqual(got, []string{"l1", "l2", "p-end"}) {
		t.Fatalf("全是活动会话时已结束会话取消置顶应在末尾：%v", got)
	}

	// 8. 已归档且已置顶会话取消置顶：留在归档组，不改写 Rank 也不发 sessions.order
	d4 := hubtest.NewDevices()
	h4, _ := newHub(t, d4)
	x4, _ := h4.AddHost("box4", "", d4.Found("box4"))
	d4.Push(x4.ID, hostlink.SessionsUpdate{Full: true, Upsert: []hostlink.Session{
		{ID: "arch-pin", Rank: 10, Pinned: true, Archived: true, Ended: true},
		{ID: "l1", Rank: 400, Ended: false},
	}})
	h4.Groups(now, hostlink.Session{})
	h4.TogglePin(find(h4, "arch-pin"), func(err error) { t.Error(err) })
	if s := find(h4, "arch-pin"); s.Pinned || !s.Archived || s.Rank != 10 {
		t.Fatalf("已归档置顶会话取消置顶不应改 Rank：%+v", s)
	}
	if got := orders(t, d4); len(got) != 0 {
		t.Fatalf("已归档置顶会话取消置顶不应发 sessions.order：%v", got)
	}
}

// 取消归档落位规则：活动会话放对话区首位，已结束会话放最后一个活动会话下方，批量时保持各自相对顺序；失败时回滚 Rank。
func TestUnarchiveMovesToGroupEntry(t *testing.T) {
	d := hubtest.NewDevices()
	h, _ := newHub(t, d)
	x, _ := h.AddHost("box", "", d.Found("box"))
	now := time.Now()
	d.Push(x.ID, hostlink.SessionsUpdate{Full: true, Upsert: []hostlink.Session{
		{ID: "l1", Rank: 400, Ended: false},
		{ID: "e1", Rank: 200, Ended: true},
		{ID: "a-live", Rank: 50, Archived: true, Ended: false},
		{ID: "a-end1", Rank: 40, Archived: true, Ended: true},
		{ID: "a-end2", Rank: 30, Archived: true, Ended: true},
		{ID: "a-fail", Rank: 10, Archived: true, Ended: true},
	}})
	h.Groups(now, hostlink.Session{})

	// 批量取消归档混合活动与已结束会话
	h.SetArchived([]hostlink.Session{find(h, "a-live"), find(h, "a-end1"), find(h, "a-end2")}, false, func(err error) { t.Error(err) })
	if got := ids(h.Groups(now, hostlink.Session{}).Chats); !reflect.DeepEqual(got, []string{"a-live", "l1", "a-end1", "a-end2", "e1"}) {
		t.Fatalf("批量取消归档后顺序不对：%v", got)
	}
	if got := orders(t, d); len(got) != 3 {
		t.Fatalf("批量取消归档发出的 order = %v", got)
	}

	// 核心拒绝 sessions.archive(false) 时，Archived 与 Rank 全部回滚
	d.FailMethod("sessions.archive", errors.New("写失败"))
	var failed []error
	oldRank := find(h, "a-fail").Rank
	h.SetArchived([]hostlink.Session{find(h, "a-fail"), find(h, "a-fail")}, false, func(err error) { failed = append(failed, err) })
	if len(failed) != 1 || !find(h, "a-fail").Archived || find(h, "a-fail").Rank != oldRank {
		t.Fatalf("取消归档失败未回滚：err=%v session=%+v", failed, find(h, "a-fail"))
	}
	if calls := d.TakeCallStrings("sessions."); len(calls) != 1 {
		t.Fatalf("重复入参应去重，实际调用：%v", calls)
	}

	// 陈旧快照中仍为 Archived=true 但 Hub 已取消归档的会话应被过滤，不发 RPC 也不误回滚
	stale := find(h, "a-live")
	stale.Archived = true
	h.SetArchived([]hostlink.Session{stale}, false, func(err error) { t.Errorf("不应触发：%v", err) })
	if calls := d.TakeCallStrings("sessions."); len(calls) != 0 || find(h, "a-live").Archived {
		t.Fatalf("陈旧快照未被过滤：calls=%v session=%+v", calls, find(h, "a-live"))
	}

	// 在途取消归档失败前，若核心已推来 Archived=false，则旧失败不应将其强行改回 Archived=true
	var bg []func()
	origRun := h.run
	h.run = func(fn func()) { bg = append(bg, fn) }
	h.SetArchived([]hostlink.Session{find(h, "a-fail")}, false, func(err error) { failed = append(failed, err) })
	d.Push(x.ID, hostlink.SessionsUpdate{Upsert: []hostlink.Session{{ID: "a-fail", Rank: oldRank, Archived: false, Ended: true}}})
	h.run = origRun
	for _, fn := range bg {
		fn()
	}
	if find(h, "a-fail").Archived {
		t.Fatal("核心已推来未归档后，旧 SetArchived 失败不应把 Archived 回滚为 true")
	}
}

// 跨组拖拽、菜单置顶/取消置顶与取消归档在 sessions.pin / sessions.archive 与 sessions.order 之间收到带旧 Rank 的中间推送，
// 或在 sessions.order 返回后收到迟到的旧 Rank 推送时，分组顺序不得跳变；确认或外部新值到达后恢复正常跟随。
func TestPendingRankGuardsMidPushJump(t *testing.T) {
	now := time.Now()
	drainOne := func(q *[]func()) {
		t.Helper()
		if len(*q) == 0 {
			t.Fatal("预期有待执行的后台任务")
		}
		fn := (*q)[0]
		*q = (*q)[1:]
		fn()
	}

	// 1. 跨组拖出置顶：sessions.pin 完成瞬间核心推回旧 Rank，以及 sessions.order 返回后迟到的旧 Rank 推送，都不应导致跳回列表深处
	d := hubtest.NewDevices()
	h, _ := newHub(t, d)
	x, _ := h.AddHost("box", "", d.Found("box"))
	d.Push(x.ID, hostlink.SessionsUpdate{Full: true, Upsert: []hostlink.Session{
		{ID: "s0", Rank: 100, Pinned: true},
		{ID: "s1", Rank: 400},
		{ID: "s2", Rank: 300},
		{ID: "s3", Rank: 200},
	}})
	h.Groups(now, hostlink.Session{})

	var bg []func()
	h.run = func(fn func()) { bg = append(bg, fn) }

	if !h.Move(find(h, "s0"), sessionPtr(x.ID, "s1"), false, false, func(err error) { t.Error(err) }) {
		t.Fatal("跨组取消置顶没挪")
	}
	// 第一步 sessions.pin 完成并排入 sessions.order，此时模拟 zeta-helper 立即推回带旧 Rank=100 的中间状态
	drainOne(&bg)
	d.Push(x.ID, hostlink.SessionsUpdate{Upsert: []hostlink.Session{{ID: "s0", Rank: 100, Pinned: false}}})
	if got := ids(h.Groups(now, hostlink.Session{}).Chats); !reflect.DeepEqual(got, []string{"s0", "s1", "s2", "s3"}) {
		t.Fatalf("sessions.pin 中间推送冲掉了乐观 Rank，导致跳变：%v", got)
	}
	// 第二步 sessions.order 返回后，若来自 sessions.pin 阶段的旧推送迟到，仍不得回跳
	drainOne(&bg)
	d.Push(x.ID, hostlink.SessionsUpdate{Upsert: []hostlink.Session{{ID: "s0", Rank: 100, Pinned: false}}})
	if got := ids(h.Groups(now, hostlink.Session{}).Chats); !reflect.DeepEqual(got, []string{"s0", "s1", "s2", "s3"}) {
		t.Fatalf("sessions.order 返回后的迟到旧推送冲掉了新 Rank：%v", got)
	}
	// 收到确认新 Rank=1400 后释放保护，后续外部修改 Rank=250 应正常生效
	d.Push(x.ID, hostlink.SessionsUpdate{Upsert: []hostlink.Session{{ID: "s0", Rank: 1400, Pinned: false}}})
	d.Push(x.ID, hostlink.SessionsUpdate{Upsert: []hostlink.Session{{ID: "s0", Rank: 250, Pinned: false}}})
	if got := ids(h.Groups(now, hostlink.Session{}).Chats); !reflect.DeepEqual(got, []string{"s1", "s2", "s0", "s3"}) {
		t.Fatalf("确认后外部新 Rank 未生效：%v", got)
	}

	// 2. 菜单 TogglePin 取消置顶与 SetArchived(false) 取消归档：同类中间推送均不得跳变
	d2 := hubtest.NewDevices()
	h2, _ := newHub(t, d2)
	x2, _ := h2.AddHost("box2", "", d2.Found("box2"))
	d2.Push(x2.ID, hostlink.SessionsUpdate{Full: true, Upsert: []hostlink.Session{
		{ID: "p0", Rank: 100, Pinned: true},
		{ID: "a0", Rank: 50, Archived: true},
		{ID: "c1", Rank: 400},
		{ID: "c2", Rank: 300},
	}})
	h2.Groups(now, hostlink.Session{})
	var bg2 []func()
	h2.run = func(fn func()) { bg2 = append(bg2, fn) }

	h2.TogglePin(find(h2, "p0"), func(err error) { t.Error(err) })
	drainOne(&bg2)
	d2.Push(x2.ID, hostlink.SessionsUpdate{Upsert: []hostlink.Session{{ID: "p0", Rank: 100, Pinned: false}}})
	if got := ids(h2.Groups(now, hostlink.Session{}).Chats); !reflect.DeepEqual(got, []string{"p0", "c1", "c2"}) {
		t.Fatalf("TogglePin 中间推送导致跳变：%v", got)
	}
	drainOne(&bg2)

	h2.SetArchived([]hostlink.Session{find(h2, "a0")}, false, func(err error) { t.Error(err) })
	drainOne(&bg2)
	d2.Push(x2.ID, hostlink.SessionsUpdate{Upsert: []hostlink.Session{{ID: "a0", Rank: 50, Archived: false}}})
	if got := ids(h2.Groups(now, hostlink.Session{}).Chats); !reflect.DeepEqual(got, []string{"a0", "p0", "c1", "c2"}) {
		t.Fatalf("SetArchived(false) 中间推送导致跳变：%v", got)
	}
	drainOne(&bg2)

	// 3. sessions.order 失败回滚后释放保护，且并发二次移动不被前一次完成/失败误清
	d3 := hubtest.NewDevices()
	h3, _ := newHub(t, d3)
	x3, _ := h3.AddHost("box3", "", d3.Found("box3"))
	d3.Push(x3.ID, hostlink.SessionsUpdate{Full: true, Upsert: []hostlink.Session{
		{ID: "s1", Rank: 400},
		{ID: "s2", Rank: 300},
		{ID: "s3", Rank: 200},
	}})
	h3.Groups(now, hostlink.Session{})
	var bg3 []func()
	h3.run = func(fn func()) { bg3 = append(bg3, fn) }

	// 第一次移动 s3 到首位（Rank=1400）失败前，立即第二次移动 s3 到 s1/s2 之间（Rank=350）
	h3.Move(find(h3, "s3"), sessionPtr(x3.ID, "s1"), false, false, func(error) {})
	h3.Move(find(h3, "s3"), sessionPtr(x3.ID, "s1"), false, true, func(err error) { t.Error(err) })
	d3.FailMethod("sessions.order", hubtest.Refuse("第一次失败", "io_error"))
	drainOne(&bg3)
	// 第一次失败不得清掉第二次的在途保护，此时旧推送 Rank=200 仍应保持 s3 在 s1/s2 之间
	d3.Push(x3.ID, hostlink.SessionsUpdate{Upsert: []hostlink.Session{{ID: "s3", Rank: 200}}})
	if got := ids(h3.Groups(now, hostlink.Session{}).Chats); !reflect.DeepEqual(got, []string{"s1", "s3", "s2"}) {
		t.Fatalf("前一次失败误清了后一次的在途保护：%v", got)
	}
	d3.FailMethod("sessions.order", nil)
	drainOne(&bg3)
	if got := ids(h3.Groups(now, hostlink.Session{}).Chats); !reflect.DeepEqual(got, []string{"s1", "s3", "s2"}) {
		t.Fatalf("第二次移动完成后顺序不对：%v", got)
	}

	// 单次 sessions.order 失败回滚后，应立即释放保护，后续核心推送的新 Rank 正常生效
	d3.FailMethod("sessions.order", hubtest.Refuse("拒绝写入", "io_error"))
	var orderFailed []error
	h3.Move(find(h3, "s2"), sessionPtr(x3.ID, "s1"), false, false, func(err error) { orderFailed = append(orderFailed, err) })
	drainOne(&bg3)
	if len(orderFailed) != 1 || find(h3, "s2").Rank != 300 {
		t.Fatalf("单次失败未回滚：err=%v rank=%v", orderFailed, find(h3, "s2").Rank)
	}
	d3.Push(x3.ID, hostlink.SessionsUpdate{Upsert: []hostlink.Session{{ID: "s2", Rank: 500}}})
	if got := ids(h3.Groups(now, hostlink.Session{}).Chats); !reflect.DeepEqual(got, []string{"s2", "s1", "s3"}) {
		t.Fatalf("失败回滚后在途保护残留，挡住了后续推送：%v", got)
	}
}
