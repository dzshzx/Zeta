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

func session(id, sid string) hostlink.Session { return hostlink.Session{Backend: id, ID: sid} }

func sessionPtr(id, sid string) *hostlink.Session {
	s := session(id, sid)
	return &s
}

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
			want: map[string]float64{"s2": 400.5}, order: []string{"s2", "s0", "s1", "s3"}},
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
	if !h.Move(session(id, "s1"), sessionPtr(id, "s0"), true, false, func(err error) { t.Error(err) }) {
		t.Fatal("置顶组里没挪")
	}
	if got := orders(t, d); !reflect.DeepEqual(got, map[string]float64{"s1": 400.5}) {
		t.Errorf("置顶组里：发出 %v", got)
	}
	if !h.Move(session(id, "s3"), sessionPtr(id, "s1"), true, true, func(err error) { t.Error(err) }) {
		t.Fatal("跨组置顶没挪")
	}
	g := h.Groups(time.Now(), hostlink.Session{})
	if !reflect.DeepEqual(ids(g.Pinned), []string{"s1", "s3", "s0"}) || !reflect.DeepEqual(ids(g.Chats), []string{"s2"}) {
		t.Fatalf("跨组置顶后分组不对：pinned=%v chats=%v", ids(g.Pinned), ids(g.Chats))
	}
	calls := d.TakeCallStrings("sessions.")
	if len(calls) != 2 || !strings.Contains(calls[0], `sessions.pin {"pinned":true,"session":"s3"}`) ||
		!strings.Contains(calls[1], `sessions.order {"rank":400.25,"session":"s3"}`) {
		t.Fatalf("跨组置顶核心调用不对：%v", calls)
	}
	if !h.Move(session(id, "s0"), sessionPtr(id, "s2"), false, false, func(err error) { t.Error(err) }) {
		t.Fatal("跨组取消置顶没挪")
	}
	g = h.Groups(time.Now(), hostlink.Session{})
	if !reflect.DeepEqual(ids(g.Pinned), []string{"s1", "s3"}) || !reflect.DeepEqual(ids(g.Chats), []string{"s0", "s2"}) {
		t.Fatalf("跨组取消置顶后分组不对：pinned=%v chats=%v", ids(g.Pinned), ids(g.Chats))
	}
	calls = d.TakeCallStrings("sessions.")
	if len(calls) != 2 || !strings.Contains(calls[0], `sessions.pin {"pinned":false,"session":"s0"}`) ||
		!strings.Contains(calls[1], `sessions.order {"rank":200.5,"session":"s0"}`) {
		t.Fatalf("跨组取消置顶核心调用不对：%v", calls)
	}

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

func TestSpreadAtTailWithHugeRankDoesNotPanic(t *testing.T) {
	list := []hostlink.Session{
		{ID: "s0", Rank: 1e20},
		{ID: "s1", Rank: 1e20},
	}
	if got := placeRanks(list, 1); len(got) != 0 {
		t.Errorf("不可分时应返回空，实际 %v", got)
	}
}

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

	h.TogglePin(find(h, "pin-live"), func(err error) { t.Error(err) })
	g := h.Groups(now, hostlink.Session{})
	if got := ids(g.Chats); !reflect.DeepEqual(got, []string{"pin-live", "live1", "live2", "ended1", "ended2"}) {
		t.Fatalf("活动会话取消置顶后顺序不对：%v", got)
	}
	if got := orders(t, d); !reflect.DeepEqual(got, map[string]float64{"pin-live": 400.5}) {
		t.Fatalf("活动会话取消置顶发出的 order = %v", got)
	}

	h.TogglePin(find(h, "pin-ended"), func(err error) { t.Error(err) })
	g = h.Groups(now, hostlink.Session{})
	if got := ids(g.Chats); !reflect.DeepEqual(got, []string{"pin-live", "live1", "live2", "pin-ended", "ended1", "ended2"}) {
		t.Fatalf("已结束会话取消置顶后顺序不对：%v", got)
	}
	if got := orders(t, d); !reflect.DeepEqual(got, map[string]float64{"pin-ended": 250}) {
		t.Fatalf("已结束会话取消置顶发出的 order = %v", got)
	}

	h.TogglePin(find(h, "ended2"), func(err error) { t.Error(err) })
	g = h.Groups(now, hostlink.Session{})
	if got := ids(g.Pinned); !reflect.DeepEqual(got, []string{"ended2", "pin-top"}) {
		t.Fatalf("置顶旧会话后置顶区顺序不对：%v", got)
	}
	if got := orders(t, d); !reflect.DeepEqual(got, map[string]float64{"ended2": 900.5}) {
		t.Fatalf("置顶旧会话发出的 order = %v", got)
	}

	h.TogglePin(find(h, "arch1"), func(err error) { t.Error(err) })
	g = h.Groups(now, hostlink.Session{})
	if got := ids(g.Pinned); !reflect.DeepEqual(got, []string{"arch1", "ended2", "pin-top"}) {
		t.Fatalf("置顶已归档会话后置顶区顺序不对：%v", got)
	}
	if got := orders(t, d); !reflect.DeepEqual(got, map[string]float64{"arch1": 900.75}) {
		t.Fatalf("置顶已归档会话发出的 order = %v", got)
	}

	d.FailMethod("sessions.pin", errors.New("拒绝"))
	var failed []error
	oldRank := find(h, "ended1").Rank
	h.TogglePin(find(h, "ended1"), func(err error) { failed = append(failed, err) })
	if len(failed) != 1 || find(h, "ended1").Pinned || find(h, "ended1").Rank != oldRank {
		t.Fatalf("pin 失败未回滚：err=%v session=%+v", failed, find(h, "ended1"))
	}
	d.FailMethod("sessions.pin", nil)
	d.TakeCallStrings("sessions.")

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

	h.SetArchived([]hostlink.Session{find(h, "a-live"), find(h, "a-end1"), find(h, "a-end2")}, false, func(err error) { t.Error(err) })
	if got := ids(h.Groups(now, hostlink.Session{}).Chats); !reflect.DeepEqual(got, []string{"a-live", "l1", "a-end1", "a-end2", "e1"}) {
		t.Fatalf("批量取消归档后顺序不对：%v", got)
	}
	if got := orders(t, d); len(got) != 3 {
		t.Fatalf("批量取消归档发出的 order = %v", got)
	}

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

	stale := find(h, "a-live")
	stale.Archived = true
	h.SetArchived([]hostlink.Session{stale}, false, func(err error) { t.Errorf("不应触发：%v", err) })
	if calls := d.TakeCallStrings("sessions."); len(calls) != 0 || find(h, "a-live").Archived {
		t.Fatalf("陈旧快照未被过滤：calls=%v session=%+v", calls, find(h, "a-live"))
	}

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
	drainOne(&bg)
	d.Push(x.ID, hostlink.SessionsUpdate{Upsert: []hostlink.Session{{ID: "s0", Rank: 100, Pinned: false}}})
	if got := ids(h.Groups(now, hostlink.Session{}).Chats); !reflect.DeepEqual(got, []string{"s0", "s1", "s2", "s3"}) {
		t.Fatalf("sessions.pin 中间推送冲掉了乐观 Rank，导致跳变：%v", got)
	}
	drainOne(&bg)
	d.Push(x.ID, hostlink.SessionsUpdate{Upsert: []hostlink.Session{{ID: "s0", Rank: 100, Pinned: false}}})
	if got := ids(h.Groups(now, hostlink.Session{}).Chats); !reflect.DeepEqual(got, []string{"s0", "s1", "s2", "s3"}) {
		t.Fatalf("sessions.order 返回后的迟到旧推送冲掉了新 Rank：%v", got)
	}
	d.Push(x.ID, hostlink.SessionsUpdate{Upsert: []hostlink.Session{{ID: "s0", Rank: 400.5, RankRev: 1, Pinned: false}}})
	d.Push(x.ID, hostlink.SessionsUpdate{Upsert: []hostlink.Session{{ID: "s0", Rank: 250, RankRev: 2, Pinned: false}}})
	if got := ids(h.Groups(now, hostlink.Session{}).Chats); !reflect.DeepEqual(got, []string{"s1", "s2", "s0", "s3"}) {
		t.Fatalf("确认后外部新 Rank 未生效：%v", got)
	}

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

	h3.Move(find(h3, "s3"), sessionPtr(x3.ID, "s1"), false, false, func(error) {})
	h3.Move(find(h3, "s3"), sessionPtr(x3.ID, "s1"), false, true, func(err error) { t.Error(err) })
	d3.FailMethod("sessions.order", hubtest.Refuse("第一次失败", "io_error"))
	drainOne(&bg3)
	d3.Push(x3.ID, hostlink.SessionsUpdate{Upsert: []hostlink.Session{{ID: "s3", Rank: 200}}})
	if got := ids(h3.Groups(now, hostlink.Session{}).Chats); !reflect.DeepEqual(got, []string{"s1", "s3", "s2"}) {
		t.Fatalf("前一次失败误清了后一次的在途保护：%v", got)
	}
	d3.FailMethod("sessions.order", nil)
	drainOne(&bg3)
	if got := ids(h3.Groups(now, hostlink.Session{}).Chats); !reflect.DeepEqual(got, []string{"s1", "s3", "s2"}) {
		t.Fatalf("第二次移动完成后顺序不对：%v", got)
	}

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

func TestBumpWhileMovingAcrossHosts(t *testing.T) {
	d := hubtest.NewDevices()
	h, _, _ := newHubIn(t, d)
	x, _ := h.AddHost("box", "", d.Found("box"))
	y, _ := h.AddHost("desk", "", d.Found("desk"))
	h.ListAll()
	d.Push(x.ID, hostlink.SessionsUpdate{Full: true, Upsert: []hostlink.Session{
		{ID: "P", Pinned: true, Rank: 1, RankRev: 1},
		{ID: "A", Rank: 100, RankRev: 1},
		{ID: "E", Rank: 10, RankRev: 1, Ended: true},
	}})
	d.Push(y.ID, hostlink.SessionsUpdate{Full: true, Upsert: []hostlink.Session{
		{ID: "B", Rank: 90, RankRev: 1},
		{ID: "C", Rank: 80, RankRev: 1, Ended: true},
		{ID: "D", Rank: 70, RankRev: 1, Ended: true},
	}})
	check := func(want string) {
		t.Helper()
		g := h.Groups(time.Now(), hostlink.Session{})
		if got := strings.Join(ids(g.Chats), ""); got != want || strings.Join(ids(g.Pinned), "") != "P" {
			t.Fatalf("对话=%s，置顶=%v，要%s", got, ids(g.Pinned), want)
		}
	}
	check("ABCDE")
	push := func(rank float64, rev uint64, ended bool) {
		d.Push(x.ID, hostlink.SessionsUpdate{Upsert: []hostlink.Session{{ID: "E", Rank: rank, RankRev: rev, Ended: ended}}})
	}
	push(10, 1, false)
	check("ABCDE")
	push(110, 2, false)
	check("EABCD")
	var bg []func()
	h.run = func(f func()) { bg = append(bg, f) }
	d.Reply("sessions.order", `{"rank_rev":3}`)
	if !h.Move(find(h, "E"), sessionPtr(y.ID, "C"), false, true, func(err error) { t.Error(err) }) {
		t.Fatal("拖动未生效")
	}
	check("ABCED")
	push(110, 2, false)
	check("ABCED")
	// 本次拖拽的确认晚于别的设备把 E 再拖回原位置，位置值与最早的推送相同。
	push(110, 4, false)
	check("ABCED")
	bg[0]()
	check("EABCD")
	push(75, 3, false)
	check("EABCD")
	push(110, 4, true)
	check("EABCD")
}

func TestFailedMoveRevealsLatestBump(t *testing.T) {
	h, d, id := manualHub(t, []float64{100, 70, 10})
	var bg []func()
	h.run = func(f func()) { bg = append(bg, f) }
	d.FailMethod("sessions.order", errors.New("拒绝"))
	h.Move(find(h, "s2"), sessionPtr(id, "s0"), false, true, nil)
	d.Push(id, hostlink.SessionsUpdate{Upsert: []hostlink.Session{{ID: "s2", Rank: 200, RankRev: 2}}})
	bg[0]()
	if got := find(h, "s2"); got.Rank != 200 || got.RankRev != 2 {
		t.Fatalf("失败时覆盖了续聊：%+v", got)
	}
}

func TestDragBeforeNextHostBump(t *testing.T) {
	const ms = 1797000000000
	changes := placeRanks([]hostlink.Session{{Rank: 1}, {Rank: ms}}, 0)
	if len(changes) != 1 || changes[0].rank <= ms || changes[0].rank >= ms+1 {
		t.Fatalf("拖到首位占用了下一毫秒的位置：%v", changes)
	}
}

func TestRankWriteWaitsForBatchConfirmation(t *testing.T) {
	h, d, id := manualHub(t, []float64{100, 70, 10})
	var posted []func()
	post := h.post
	h.post = func(f func()) { posted = append(posted, f) }
	s := find(h, "s2")
	h.applyRankChanges([]rankChange{{s: s, rank: 85}, {s: find(h, "s1"), rank: 65}}).commit(h, nil)
	// 两个请求均已返回，但主线程还没有收到批量回执。
	first := h.pendingRanks[Key(s)].last
	if first.settled {
		t.Fatal("批量位置尚未确认就允许了下一次写入")
	}
	var bg []func()
	h.run = func(f func()) { bg = append(bg, f) }
	h.Move(find(h, "s2"), sessionPtr(id, "s0"), false, false, nil)
	if len(bg) != 0 {
		t.Fatal("主线程确认前已启动下一次写入")
	}
	posted[0]()
	if !first.settled || len(bg) != 1 {
		t.Fatal("已确认的位置没有释放写入")
	}
	d.FailMethod("sessions.order", errors.New("第二次失败"))
	h.post = post
	bg[0]()
	if got := find(h, "s2"); got.Rank != 85 || got.RankRev != 1 {
		t.Fatalf("应回到批量重排的位置：%+v", got)
	}
}

func TestRankQueueIsBoundToOriginalHost(t *testing.T) {
	for _, remove := range []bool{false, true} {
		t.Run(fmt.Sprintf("remove=%t", remove), func(t *testing.T) {
			h, d, id := manualHub(t, []float64{100, 70, 10})
			post := h.post
			var pending []func()
			h.post = func(f func()) { pending = append(pending, f) }
			if !h.Move(find(h, "s2"), sessionPtr(id, "s0"), false, true, nil) || !h.Move(find(h, "s2"), sessionPtr(id, "s0"), false, false, nil) {
				t.Fatal("连续拖动未生效")
			}
			if len(pending) != 1 {
				t.Fatalf("排队时有 %d 组回执", len(pending))
			}
			h.post = post
			if got := orders(t, d); got["s2"] != 85 {
				t.Fatalf("首个请求未发送 %v", got)
			}
			if remove {
				if err := h.RemoveHost(id); err != nil {
					t.Fatal(err)
				}
			} else {
				x, _ := h.Host(id)
				x.Target = "other"
				if err := h.UpdateHost(x); err != nil {
					t.Fatal(err)
				}
				d.Push(id, hostlink.SessionsUpdate{Full: true, Upsert: []hostlink.Session{{ID: "s2", Rank: 9}}})
			}
			pending[0]()
			if got := orders(t, d); len(got) != 0 || len(h.pendingRanks) != 0 {
				t.Fatalf("旧目标的排队写入没有作废 %v", got)
			}
			if !remove && find(h, "s2").Rank != 9 {
				t.Fatal("旧排序回执覆盖了新主机的位置")
			}
		})
	}
}

func TestFailedCrossGroupMoveKeepsEarlierRank(t *testing.T) {
	h, d, id := manualHub(t, []float64{100, 70, 10, 120}, "s3")
	var bg []func()
	h.run = func(f func()) { bg = append(bg, f) }
	if !h.Move(find(h, "s2"), sessionPtr(id, "s0"), false, true, nil) {
		t.Fatal("首次拖动未生效")
	}
	d.FailMethod("sessions.pin", hubtest.Refuse("拒绝置顶", "denied"))
	if !h.Move(find(h, "s2"), sessionPtr(id, "s3"), true, true, nil) {
		t.Fatal("跨组拖动未生效")
	}
	bg[1]()
	bg[0]()
	if got := find(h, "s2"); got.Pinned || got.Rank != 85 || got.RankRev != 1 {
		t.Fatalf("置顶失败后应保留首次拖动的位置：%+v", got)
	}
}

func TestCrossGroupMoveCommitsBeforeLaterDrag(t *testing.T) {
	h, d, id := manualHub(t, []float64{100, 70, 10}, "s0", "s1")
	var bg []func()
	h.run = func(f func()) { bg = append(bg, f) }
	if !h.Move(find(h, "s2"), sessionPtr(id, "s0"), true, true, nil) {
		t.Fatal("首次跨组置顶未生效")
	}
	if !h.Move(find(h, "s2"), sessionPtr(id, "s0"), true, false, nil) {
		t.Fatal("第二次组内拖动未生效")
	}
	bg[0]() // 第一次置顶刚刚成功，第二次已展示在最上方。
	if len(bg) < 2 {
		t.Fatal("未安排首次排序")
	}
	bg[1]()
	if got := orders(t, d); got["s2"] != 85 {
		t.Fatalf("首次落点未保存 %v", got)
	}
	if len(bg) != 3 {
		t.Fatalf("未接着提交第二次拖动，任务数 %d", len(bg))
	}
	d.FailMethod("sessions.order", errors.New("第二次写入失败"))
	bg[2]()
	if got := find(h, "s2"); !got.Pinned || got.Rank != 85 || got.RankRev != 1 || len(h.pendingRanks) != 0 {
		t.Fatalf("第二次失败后没有保留首次跨组落点 %+v", got)
	}
}

func TestRejectedPinCancelsDependentRanks(t *testing.T) {
	h, d, id := manualHub(t, []float64{100, 70, 10, 50}, "s0", "s1")
	var bg []func()
	h.run = func(f func()) { bg = append(bg, f) }
	h.Move(find(h, "s2"), sessionPtr(id, "s0"), true, true, nil)
	h.Move(find(h, "s2"), sessionPtr(id, "s0"), true, false, nil)
	h.Move(find(h, "s2"), sessionPtr(id, "s1"), true, true, nil)
	if len(bg) != 1 {
		t.Fatalf("等待置顶时启动了 %d 个请求", len(bg))
	}
	d.FailMethod("sessions.pin", hubtest.Refuse("置顶失败", "denied"))
	for i := 0; i < len(bg); i++ {
		bg[i]()
	}
	if got := orders(t, d); len(got) != 0 {
		t.Fatalf("置顶失败仍写入了置顶组的位置：%v", got)
	}
	if got := find(h, "s2"); got.Pinned || got.Rank != 10 || len(h.pendingRanks) != 0 {
		t.Fatalf("应恢复普通组的初始位置 %+v", got)
	}
	h.run = func(f func()) { f() }
	if !h.Move(find(h, "s2"), sessionPtr(id, "s3"), false, false, nil) || orders(t, d)["s2"] != 50.5 {
		t.Fatal("回滚影响了后续普通组中的拖动")
	}
}

func TestLatestMoveFailureKeepsEarlierSuccess(t *testing.T) {
	h, d, id := manualHub(t, []float64{100, 70, 10})
	var bg []func()
	h.run = func(f func()) { bg = append(bg, f) }
	h.Move(find(h, "s2"), sessionPtr(id, "s0"), false, true, nil)
	h.Move(find(h, "s2"), sessionPtr(id, "s0"), false, false, nil)
	bg[0]()
	d.FailMethod("sessions.order", errors.New("第二次失败"))
	bg[1]()
	if got := find(h, "s2"); got.Rank != 85 || got.RankRev != 1 {
		t.Fatalf("应回到第一次拖动的位置：%+v", got)
	}
}

func TestPendingMoveSurvivesWindowEviction(t *testing.T) {
	for _, full := range []bool{false, true} {
		for _, archived := range []bool{false, true} {
			t.Run(fmt.Sprintf("full=%t/archive=%t", full, archived), func(t *testing.T) {
				d := hubtest.NewDevices()
				h, _ := newHub(t, d)
				x, _ := h.AddHost("box", "", d.Found("box"))
				top := hostlink.Session{ID: "top", Rank: 100}
				old := hostlink.Session{ID: "old", Rank: 10, Pinned: !archived, Archived: archived}
				d.Push(x.ID, hostlink.SessionsUpdate{Full: true, Upsert: []hostlink.Session{top, old}})
				h.Groups(time.Now(), hostlink.Session{})
				var bg []func()
				h.run = func(f func()) { bg = append(bg, f) }
				if archived {
					h.SetArchived([]hostlink.Session{find(h, "old")}, false, nil)
				} else if !h.Move(find(h, "old"), sessionPtr(x.ID, "top"), false, false, nil) {
					t.Fatal("没有移动")
				}
				if full {
					d.Push(x.ID, hostlink.SessionsUpdate{Full: true, Upsert: []hostlink.Session{top}})
				} else {
					d.Push(x.ID, hostlink.SessionsUpdate{Remove: []string{"old"}})
				}
				for i := 0; i < len(bg); i++ {
					bg[i]()
				}
				if got := orders(t, d); got["old"] != 100.5 || len(h.pendingRanks) != 0 {
					t.Fatalf("窗口外的位置写入丢失：%v，剩余 %v", got, h.pendingRanks)
				}
			})
		}
	}
}
