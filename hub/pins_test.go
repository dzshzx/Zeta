package hub

import (
	"encoding/json"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/dzshzx/Zeta/client/hostlink"
	"github.com/dzshzx/Zeta/hub/hubtest"
	"github.com/dzshzx/Zeta/hub/settings"
)

func TestMigratePinsSkipsOtherHostKeys(t *testing.T) {
	s, err := settings.Load(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	d := hubtest.NewDevices()
	syncRun := func(fn func()) { fn() }

	h := New(s, testPorts(d), syncRun, syncRun)
	r1, err := h.AddHost("me@srv1", "", d.Found("srv1"))
	if err != nil {
		t.Fatal(err)
	}
	r2, err := h.AddHost("me@srv2", "", d.Found("srv2"))
	if err != nil {
		t.Fatal(err)
	}
	if err := s.SetPins([]string{
		"legacy-no-prefix",
		settings.PinKey(r1.ID, "remote-1"),
		settings.PinKey(r2.ID, "remote-2"),
	}); err != nil {
		t.Fatal(err)
	}

	h = New(s, testPorts(d), syncRun, syncRun)
	h.ListAll()
	h.Start()

	var mu sync.Mutex
	var r1Pinned []string
	d.Handle("sessions.pin", func(l *hubtest.ChatLink, c hubtest.Call) (json.RawMessage, error) {
		mu.Lock()
		defer mu.Unlock()
		if l.Host == r1.ID {
			r1Pinned = append(r1Pinned, c.Str("session"))
		}
		return json.RawMessage(`{}`), nil
	})

	d.Greet(r1.ID, "srv1")
	if !slices.Equal(r1Pinned, []string{"remote-1"}) {
		t.Fatalf("r1 migrated pins = %v, want [remote-1]", r1Pinned)
	}
	remaining := s.Pins()
	slices.Sort(remaining)
	wantAfterR1 := []string{settings.PinKey(r2.ID, "remote-2")}
	if !slices.Equal(remaining, wantAfterR1) {
		t.Fatalf("settings.Pins after r1 migrate = %v, want %v", remaining, wantAfterR1)
	}
}

func TestSyncPinsPersistsAndMigratesAlreadyGreetedDevice(t *testing.T) {
	s, err := settings.Load(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	d := hubtest.NewDevices()
	syncRun := func(fn func()) { fn() }

	h := New(s, testPorts(d), syncRun, syncRun)
	r1, err := h.AddHost("me@srv1", "", d.Found("srv1"))
	if err != nil {
		t.Fatal(err)
	}
	h.Start()
	d.Greet(r1.ID, "srv1")

	var migrated []string
	d.Handle("sessions.pin", func(l *hubtest.ChatLink, c hubtest.Call) (json.RawMessage, error) {
		if l.Host == r1.ID {
			migrated = append(migrated, c.Str("session"))
		}
		return json.RawMessage(`{}`), nil
	})

	if err := h.SyncPins([]string{"local-a", settings.PinKey(r1.ID, "s-restored"), "local-a", " "}); err != nil {
		t.Fatalf("SyncPins: %v", err)
	}
	if !slices.Equal(migrated, []string{"s-restored"}) {
		t.Fatalf("already-greeted host migrated = %v, want [s-restored]", migrated)
	}
	if got := s.Pins(); len(got) != 0 {
		t.Fatalf("不带设备编号的旧置顶应丢弃，仍剩 %v", got)
	}
}

func TestPinAndArchiveUnlistedForegroundNewChat(t *testing.T) {
	s, err := settings.Load(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	d := hubtest.NewDevices()
	var queued []func()
	flush := func() {
		for len(queued) > 0 {
			fn := queued[0]
			queued = queued[1:]
			fn()
		}
	}
	h := New(s, testPorts(d), func(fn func()) { fn() }, func(fn func()) {
		queued = append(queued, fn)
	})
	x, err := h.AddHost("box", "", d.Found("box"))
	if err != nil {
		t.Fatal(err)
	}
	h.Start()
	flush()
	d.Push(x.ID, hostlink.SessionsUpdate{Full: true, Upsert: []hostlink.Session{
		{ID: "pinned-1", Title: "已有置顶", Harness: "agy", Pinned: true, Updated: 1000, Created: 1000, Rank: 1000},
		{ID: "chat-1", Title: "已有对话", Harness: "agy", Updated: 900, Created: 900, Rank: 900},
	}})
	flush()

	convID := h.NewChat()
	flush()
	calls := d.Chat(x.ID).Took()
	if len(calls) != 1 || calls[0].Method != "conv.open" {
		t.Fatalf("NewChat calls = %+v", calls)
	}
	convName := calls[0].Conv()

	const newSID = "09bcfb16-001c-4fa7-914e-cd4d77baecff"
	// 模拟 conv.state 已在客户端解码但 Hub 主循环的 handleStateEvent 尚未跑完（以及跑完后 sessions.watch 尚未推来）两个阶段。
	d.Chat(x.ID).Push(`{"type":"conv.state","conv":"` + convName + `","full":true,"session":"` + newSID + `","harness":"agy","title":"分析 Zeta 运行日志警告","cwd":"/home/box/repo","busy":true}`)

	// 阶段 1：handleStateEvent 尚在队列中，UI 已从 Conv.State() 读到新会话号并立即点击置顶。
	ch := h.Conv(convID)
	st := ch.Conv.State()
	cur := MergeCurrentSession(ch, &st)
	if got, ok := h.Session(x.ID, newSID); !ok || got.ID != newSID || got.Backend != x.ID || got.Title != "分析 Zeta 运行日志警告" {
		t.Fatalf("handleStateEvent 前 Hub.Session = (%+v, %v)", got, ok)
	}

	now := time.UnixMilli(2000)
	_ = h.Groups(now, cur)

	var failures []error
	failed := func(err error) { failures = append(failures, err) }
	h.TogglePin(cur, failed)
	flush()

	if len(failures) != 0 {
		t.Fatalf("新对话列表未推来前置顶报错：%v", failures)
	}
	if got := d.TakeCallStrings("sessions."); !slices.Equal(got, []string{
		x.ID + ` sessions.pin {"pinned":true,"session":"` + newSID + `"}`,
	}) {
		t.Fatalf("新对话置顶发出的 RPC = %v", got)
	}

	chAfter := h.Conv(convID)
	stAfter := chAfter.Conv.State()
	curAfter := MergeCurrentSession(chAfter, &stAfter)
	if !curAfter.Pinned || curAfter.ID != newSID {
		t.Fatalf("乐观置顶未写入当前会话快照：%+v", curAfter)
	}
	g := h.Groups(now, curAfter)
	if !slices.Equal(ids(g.Pinned), []string{newSID, "pinned-1"}) {
		t.Fatalf("乐观置顶后置顶组 = %v", ids(g.Pinned))
	}

	// 乐观改名后收到仍带旧标题的流式 conv.state，不应冲掉乐观标题。
	d.Handle("sessions.rename", hubtest.RenameReply)
	h.Rename(curAfter, "新标题", failed)
	d.Chat(x.ID).Push(`{"type":"conv.state","conv":"` + convName + `","title":"分析 Zeta 运行日志警告","busy":true}`)
	flush()
	if got := h.Conv(convID).Session.Title; got != "新标题" {
		t.Fatalf("流式状态冲掉了改名后的会话标题：%q", got)
	}
	_ = d.TakeCallStrings("sessions.")

	// 列表仍未推来时归档该新对话，也不得发出空会话号。
	h.SetArchived([]hostlink.Session{h.Conv(convID).Session}, true, failed)
	flush()
	if len(failures) != 0 {
		t.Fatalf("新对话归档报错：%v", failures)
	}
	if got := d.TakeCallStrings("sessions."); !slices.Equal(got, []string{
		x.ID + ` sessions.archive {"archived":true,"session":"` + newSID + `"}`,
	}) {
		t.Fatalf("新对话归档发出的 RPC = %v", got)
	}
}

func TestSessionTransitionBeforeStateEventDrains(t *testing.T) {
	s, err := settings.Load(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	d := hubtest.NewDevices()
	var queued []func()
	flush := func() {
		for len(queued) > 0 {
			fn := queued[0]
			queued = queued[1:]
			fn()
		}
	}
	h := New(s, testPorts(d), func(fn func()) { fn() }, func(fn func()) {
		queued = append(queued, fn)
	})
	x, err := h.AddHost("box", "", d.Found("box"))
	if err != nil {
		t.Fatal(err)
	}
	h.Start()
	flush()

	const (
		oldSID = "09bcfb16-001c-4fa7-914e-cd4d77baecff"
		newSID = "11111111-2222-4333-8444-555555555555"
	)
	// 打开一条不在 h.sessions 中的既有会话（如超出最近 100 条的历史已置顶会话），随后在同一对话内重置切换到 newSID。
	convID := h.OpenSession(hostlink.Session{
		Backend: x.ID,
		ID:      oldSID,
		File:    "/home/box/.gemini/antigravity-cli/conversations/old.pb",
		Cwd:     "/home/box/old",
		Title:   "旧会话标题",
		Harness: "agy",
		Pinned:  true,
		Rank:    500,
		RankRev: 3,
	})
	flush()
	calls := d.Chat(x.ID).Took()
	if len(calls) != 1 || calls[0].Method != "conv.open" {
		t.Fatalf("OpenSession calls = %+v", calls)
	}
	convName := calls[0].Conv()

	// 推送重置后的新会话状态（conv.State() 已更新为 newSID，但 Hub 主循环的 handleStateEvent 尚未执行）。
	d.Chat(x.ID).Push(`{"type":"conv.state","conv":"` + convName + `","full":true,"session":"` + newSID + `","harness":"agy","title":"","preview":"","cwd":"/home/box/new","busy":true}`)

	// 断言 1（C3）：查询 oldSID 时必须返回 oldSID 自身，不得被改写成 newSID。
	if gotOld, ok := h.Session(x.ID, oldSID); !ok || gotOld.ID != oldSID || !gotOld.Pinned || gotOld.Title != "旧会话标题" || gotOld.File == "" {
		t.Fatalf("切换窗口内查询 oldSID 返回错误：(%+v, %v)", gotOld, ok)
	}

	// 断言 2（C2）：查询 newSID 与合成当前会话时不得混入 oldSID 的置顶、标题、路径或手动排序版本。
	gotNew, ok := h.Session(x.ID, newSID)
	if !ok || gotNew.ID != newSID || gotNew.Pinned || gotNew.Title != "" || gotNew.File != "" || gotNew.Rank != 0 || gotNew.RankRev != 0 {
		t.Fatalf("切换窗口内查询 newSID 混入旧会话元数据：(%+v, %v)", gotNew, ok)
	}
	ch := h.Conv(convID)
	st := ch.Conv.State()
	cur := MergeCurrentSession(ch, &st)
	if cur.ID != newSID || cur.Pinned || cur.Title != "" || cur.File != "" || cur.Rank != 0 || cur.RankRev != 0 {
		t.Fatalf("切换窗口内 MergeCurrentSession 混入旧会话元数据：%+v", cur)
	}

	// 断言 3（updateCopies + handleStateEvent）：在该窗口内立即对 newSID 置顶，应发 pinned:true，且后续排队的 handleStateEvent 不得冲掉乐观置顶。
	var failures []error
	h.TogglePin(cur, func(err error) { failures = append(failures, err) })
	flush()
	if len(failures) != 0 {
		t.Fatalf("切换窗口内置顶 newSID 报错：%v", failures)
	}
	if got := d.TakeCallStrings("sessions."); !slices.Equal(got, []string{
		x.ID + ` sessions.pin {"pinned":true,"session":"` + newSID + `"}`,
	}) {
		t.Fatalf("切换窗口内置顶 newSID 发出的 RPC = %v", got)
	}
	if after := h.Conv(convID).Session; after.ID != newSID || !after.Pinned {
		t.Fatalf("handleStateEvent 排空后乐观置顶丢失：%+v", after)
	}
}
