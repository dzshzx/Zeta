package hub

import (
	"encoding/json"
	"errors"
	"maps"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/dzshzx/Zeta/client/hostlink"
	"github.com/dzshzx/Zeta/hub/hubtest"
)

func TestCurrentSessionStaysListed(t *testing.T) {
	d := hubtest.NewDevices()
	h, _ := newHub(t, d)
	a, _ := h.AddHost("a", "", d.Found("a"))
	b, _ := h.AddHost("b", "", d.Found("b"))
	h.ListOnly(a.ID)
	now := time.Date(2026, 11, 22, 15, 0, 0, 0, time.Local)
	d.Push(a.ID, hostlink.SessionsUpdate{Full: true, Upsert: []hostlink.Session{{ID: "old", Updated: now.Add(-48 * time.Hour).UnixMilli()}}})
	fresh := hostlink.Session{ID: "fresh", Backend: a.ID, Title: "新对话"}
	g := h.Groups(now, fresh)
	if !reflect.DeepEqual(ids(g.Chats), []string{"fresh", "old"}) {
		t.Errorf("groups %v", ids(g.Chats))
	}
	d.Push(a.ID, hostlink.SessionsUpdate{Upsert: []hostlink.Session{{ID: "fresh", Title: "起好的标题", Updated: now.UnixMilli()}}})
	g = h.Groups(now, fresh)
	if len(g.Chats) != 2 || g.Chats[0].Title != "起好的标题" {
		t.Errorf("chats %+v", g.Chats)
	}
	if g := h.Groups(now, hostlink.Session{Backend: a.ID}); len(g.Chats) != 2 {
		t.Errorf("no id: %v", ids(g.Chats))
	}
	if g := h.Groups(now, hostlink.Session{ID: "x", Backend: b.ID}); len(g.Chats) != 2 {
		t.Errorf("other host: %v", ids(g.Chats))
	}
}

func TestStatusFollowsTheCore(t *testing.T) {
	d := hubtest.NewDevices()
	d.OnChat = func(l *hubtest.ChatLink) {
		l.Connect()
		l.OnCall(func(c hubtest.Call) (json.RawMessage, error) {
			if c.Method == "conv.open" && c.Str("session") == "s2" {
				l.Push(`{"type":"conv.state","conv":"` + c.Conv() + `","full":true,"session":"s2","busy":false,"loading_history":false,"items_sync":"unchanged","turn_end":9}`)
			}
			return nil, nil
		})
	}
	h, _ := newHub(t, d)
	a, _ := h.AddHost("a", "", d.Found("a"))
	s1, s2 := hostlink.Session{ID: "s1", Backend: a.ID}, hostlink.Session{ID: "s2", Backend: a.ID}
	if got := h.Status(s1, Local{}); got != (Status{}) {
		t.Errorf("history only: %+v", got)
	}
	d.PushActivity(a.ID, map[string]hostlink.Activity{"s1": {State: "answering", Tasks: 1}, "s2": {State: "idle", TurnEnd: 5}})
	if got := h.Status(s1, Local{}); got != (Status{Answering, 1}) {
		t.Errorf("answering: %+v", got)
	}
	if got := h.Status(s2, Local{}); got != (Status{Activity: Idle}) {
		t.Errorf("idle: %+v", got)
	}
	if got := h.Status(s1, Local{Waiting: true}); got.Activity != Waiting {
		t.Errorf("waiting: %+v", got)
	}
	// 仅推 conv.activity 不再制造本地猜测的未读态；必须以主机权威 readstate 为准。
	d.PushActivity(a.ID, map[string]hostlink.Activity{"s2": {State: "idle", TurnEnd: 9}})
	if got := h.Status(s2, Local{}); got.Activity != Idle {
		t.Errorf("activity alone should not mark unread: %+v", got)
	}
	d.PushReadState(a.ID, hostlink.ReadStateUpdate{
		Entries: map[string]hostlink.ReadStateEntry{"s2": {TurnEnd: 9, TurnOutcome: "done", TurnPreview: "完成"}},
	})
	if got := h.Status(s2, Local{}); got.Activity != Unread {
		t.Errorf("unread: %+v", got)
	}
	if got := h.Status(s1, Local{}); got != (Status{}) {
		t.Errorf("s1 gone from the core: %+v", got)
	}
	fgID := h.OpenSession(s2)
	if got := h.Status(s2, Local{}); got.Activity != Idle {
		t.Errorf("after opening: %+v", got)
	}
	conv := h.Conv(fgID).Conv
	link := d.Chat(a.ID)
	link.Push(`{"type":"conv.state","conv":"` + conv.Name() + `","session":"s2","turn_end":12}`)
	d.PushActivity(a.ID, map[string]hostlink.Activity{"s2": {State: "idle", TurnEnd: 12}})
	d.PushReadState(a.ID, hostlink.ReadStateUpdate{
		Entries: map[string]hostlink.ReadStateEntry{"s2": {TurnEnd: 12, TurnOutcome: "done", TurnPreview: "又完成"}},
	})
	if got := h.Status(s2, Local{}); got.Activity != Idle {
		t.Errorf("current one ended a turn: %+v", got)
	}
	d.Fail(a.ID, "断了")
	h.Refresh()
	if got := h.Status(s2, Local{}); got != (Status{}) {
		t.Errorf("after reconnecting: %+v", got)
	}
}

func TestSearchMatchesTitlesAndContent(t *testing.T) {
	d := hubtest.NewDevices()
	h, _ := newHub(t, d)
	a, _ := h.AddHost("a", "", d.Found("a"))
	b, _ := h.AddHost("b", "", d.Found("b"))
	h.ListAll()
	now := time.Date(2026, 11, 22, 15, 0, 0, 0, time.Local)
	d.Push(a.ID, hostlink.SessionsUpdate{Full: true, Upsert: []hostlink.Session{
		{ID: "a1", Title: "修 login 页", Updated: 30}, {ID: "a2", Preview: "看看 Login 日志", Updated: 20}, {ID: "a3", Title: "别的", Updated: 10, Archived: true},
	}})
	d.Push(b.ID, hostlink.SessionsUpdate{Full: true, Upsert: []hostlink.Session{{ID: "b1", Title: "部署", Updated: 25}}})
	hits := map[string]map[string]string{a.ID: {"a3": "…加上 login 的重试…"}, b.ID: {"b1": "…LOGIN 失败…"}}
	partial := map[string]bool{b.ID: true}
	var searchErr map[string]error
	d.Handle("sessions.search", func(l *hubtest.ChatLink, c hubtest.Call) (json.RawMessage, error) {
		if err := searchErr[l.Host]; err != nil {
			return nil, err
		}
		q := strings.ToLower(c.Str("query"))
		matched := 0
		for _, sid := range slices.Sorted(maps.Keys(hits[l.Host])) {
			if strings.Contains(strings.ToLower(hits[l.Host][sid]), q) {
				l.PushMatch(c.Params["search"], sid, hits[l.Host][sid])
				matched++
			}
		}
		return hubtest.JSON(map[string]any{"scanned": len(hits[l.Host]), "total": len(hits[l.Host]), "matched": matched, "complete": !partial[l.Host]})
	})
	h.SetQuery("  login ")
	if !h.Searching() || h.SearchProgress() != SearchPartial {
		t.Fatalf("progress %v", h.SearchProgress())
	}
	got := h.Results(hostlink.Session{}, now)
	if !reflect.DeepEqual(ids(got), []string{"a1", "b1", "a2", "a3"}) {
		t.Errorf("results %v", ids(got))
	}
	if h.Snippet(got[1]) != "…LOGIN 失败…" || h.Snippet(got[0]) != "" {
		t.Errorf("snippets %q %q", h.Snippet(got[1]), h.Snippet(got[0]))
	}
	h.SetQuery("login")
	if searched := d.TakeCalls("sessions.search"); len(searched) != 2 {
		t.Errorf("searched %v", searched)
	}
	searchErr = map[string]error{a.ID: errors.New("连不上"), b.ID: errors.New("连不上")}
	h.SetQuery("部署")
	if h.SearchProgress() != SearchFailed || !reflect.DeepEqual(ids(h.Results(hostlink.Session{}, now)), []string{"b1"}) {
		t.Errorf("failed: %v %v", h.SearchProgress(), ids(h.Results(hostlink.Session{}, now)))
	}
	h.SetQuery(" ")
	if h.Searching() || h.SearchProgress() != SearchIdle || h.Results(hostlink.Session{}, now) != nil {
		t.Error("cleared")
	}
}

func TestCombinedSearchOutcome(t *testing.T) {
	for _, c := range []struct {
		in   []searchOutcome
		want SearchProgress
	}{
		{[]searchOutcome{{true, true}, {true, true}}, SearchDone},
		{[]searchOutcome{{true, true}, {false, true}}, SearchPartial},
		{[]searchOutcome{{true, true}, {false, false}}, SearchPartial},
		{[]searchOutcome{{false, false}}, SearchFailed},
		{nil, SearchFailed},
	} {
		if got := combined(c.in); got != c.want {
			t.Errorf("%v: %v, want %v", c.in, got, c.want)
		}
	}
}

func TestBackgroundChatsAreRunningSessionsOtherThanTheOpenOne(t *testing.T) {
	d := hubtest.NewDevices()
	h, _ := newHub(t, d)
	a, _ := h.AddHost("a", "", d.Found("a"))
	b, _ := h.AddHost("b", "", d.Found("b"))
	h.ListOnly(a.ID)
	d.Push(a.ID, hostlink.SessionsUpdate{Full: true, Upsert: []hostlink.Session{
		{ID: "old", Title: "旧的", Updated: 10}, {ID: "new", Title: "新的", Updated: 30}, {ID: "quiet", Updated: 40}, {ID: "open", Updated: 50},
	}})
	if got := h.BackgroundChats(); got != nil {
		t.Fatalf("before activity: %+v", got)
	}
	d.PushActivity(a.ID, map[string]hostlink.Activity{
		"old": {State: "background", Tasks: 2}, "new": {State: "waiting"}, "quiet": {State: "idle"}, "zz": {State: "answering"},
		"open": {State: "answering"},
	})
	d.PushActivity(b.ID, map[string]hostlink.Activity{"b1": {State: "answering"}})
	h.OpenSession(hostlink.Session{ID: "open", Backend: a.ID})
	got := h.BackgroundChats()
	var keys []string
	for _, x := range got {
		keys = append(keys, x.Session.ID+":"+x.Session.Title+":"+x.Activity.State)
	}
	if want := []string{"new:新的:waiting", "old:旧的:background", "zz::answering"}; !reflect.DeepEqual(keys, want) {
		t.Errorf("backgrounds %v, want %v", keys, want)
	}
	if got[1].Activity.Tasks != 2 || got[2].Session.Backend != a.ID {
		t.Errorf("fields %+v", got)
	}
	h.ListAll()
	d.PushActivity(b.ID, map[string]hostlink.Activity{"b1": {State: "answering"}})
	if n := len(h.BackgroundChats()); n != 4 {
		t.Errorf("all hosts: %+v", h.BackgroundChats())
	}
}

func TestActiveChatsStaysConstantAcrossConversationSwitches(t *testing.T) {
	d := hubtest.NewDevices()
	h, _ := newHub(t, d)
	a, _ := h.AddHost("a", "", d.Found("a"))
	b, _ := h.AddHost("b", "", d.Found("b"))
	h.ListOnly(a.ID)
	d.Push(a.ID, hostlink.SessionsUpdate{Full: true, Upsert: []hostlink.Session{
		{ID: "bg", Title: "后台", Updated: 10},
		{ID: "wait", Title: "待确认", Updated: 30},
		{ID: "ans", Title: "回答中", Updated: 20},
		{ID: "idle", Title: "闲置", Updated: 40},
	}})
	d.PushActivity(a.ID, map[string]hostlink.Activity{
		"bg":   {State: "background", Tasks: 3},
		"wait": {State: "waiting"},
		"ans":  {State: "answering"},
		"idle": {State: "idle"},
	})
	d.PushActivity(b.ID, map[string]hostlink.Activity{"b1": {State: "answering"}})

	wantOrder := []string{"wait", "ans", "bg"}
	checkOrder := func(name string, got []ActiveChat, wantCurrent string) {
		t.Helper()
		var ids []string
		var currentID string
		for _, c := range got {
			ids = append(ids, c.Session.ID)
			if c.Current {
				if currentID != "" {
					t.Fatalf("%s: 多个 Current 标记：%+v", name, got)
				}
				currentID = c.Session.ID
			}
		}
		if !reflect.DeepEqual(ids, wantOrder) || currentID != wantCurrent {
			t.Fatalf("%s: ids=%v (want %v), current=%q (want %q)", name, ids, wantOrder, currentID, wantCurrent)
		}
	}

	// 无前台会话
	checkOrder("none", h.ActiveChats(hostlink.Session{}, Local{}), "")
	// 切到各活跃会话（含刚 OpenSession 尚未拿到 local 状态）
	h.OpenSession(hostlink.Session{ID: "ans", Backend: a.ID})
	checkOrder("ans-no-local", h.ActiveChats(hostlink.Session{ID: "ans", Backend: a.ID}, Local{}), "ans")
	checkOrder("ans-with-local", h.ActiveChats(hostlink.Session{ID: "ans", Backend: a.ID}, Local{Busy: true, Tasks: 2}), "ans")
	// 列表里已有最新标题时不被 current 的旧标题覆盖
	renamed := h.ActiveChats(hostlink.Session{ID: "ans", Backend: a.ID, Title: "旧标题"}, Local{})
	if renamed[1].Session.Title != "回答中" {
		t.Fatalf("应保留列表最新标题：%q", renamed[1].Session.Title)
	}
	// 切到后台会话、闲置会话与空白新会话：数量和顺序保持恒定
	h.OpenSession(hostlink.Session{ID: "bg", Backend: a.ID})
	checkOrder("bg", h.ActiveChats(hostlink.Session{ID: "bg", Backend: a.ID}, Local{Tasks: 3}), "bg")
	h.OpenSession(hostlink.Session{ID: "idle", Backend: a.ID})
	checkOrder("idle", h.ActiveChats(hostlink.Session{ID: "idle", Backend: a.ID}, Local{}), "")
	h.OpenSession(hostlink.Session{Backend: a.ID})
	checkOrder("blank", h.ActiveChats(hostlink.Session{Backend: a.ID}, Local{}), "")

	// 尚未分配 Session.ID 的新对话开始回答/跑任务时立即计入，拿到 ID 且收到 activity 后合并去重
	fresh := hostlink.Session{Backend: a.ID, Title: "新对话标题"}
	gotFresh := h.ActiveChats(fresh, Local{Busy: true})
	if len(gotFresh) != 4 || !gotFresh[3].Current || gotFresh[3].Session.Title != "新对话标题" || gotFresh[3].Activity.State != "answering" {
		t.Fatalf("新对话回答中应计入：%+v", gotFresh)
	}
	gotFreshTasks := h.ActiveChats(fresh, Local{Tasks: 1})
	if len(gotFreshTasks) != 4 || !gotFreshTasks[3].Current || gotFreshTasks[3].Activity.State != "background" || gotFreshTasks[3].Activity.Tasks != 1 {
		t.Fatalf("新对话跑后台任务应计入：%+v", gotFreshTasks)
	}
	d.PushActivity(a.ID, map[string]hostlink.Activity{
		"bg":   {State: "background", Tasks: 3},
		"wait": {State: "waiting"},
		"ans":  {State: "answering"},
		"idle": {State: "idle"},
		"new1": {State: "answering"},
	})
	assigned := hostlink.Session{Backend: a.ID, ID: "new1", Title: "新对话标题"}
	gotAssigned := h.ActiveChats(assigned, Local{Busy: true})
	if len(gotAssigned) != 4 || !gotAssigned[3].Current || gotAssigned[3].Session.ID != "new1" {
		t.Fatalf("拿到会话号后应合并去重：%+v", gotAssigned)
	}

	// 显式传入不同 current 或空 current 时，不被 h.showing() 污染；同时忽略 h.activity 中的空键
	h.OpenSession(hostlink.Session{ID: "idle", Backend: a.ID})
	d.PushActivity(a.ID, map[string]hostlink.Activity{
		"":     {State: "answering"},
		"bg":   {State: "background", Tasks: 3},
		"wait": {State: "waiting"},
		"ans":  {State: "answering"},
		"idle": {State: "idle"},
		"new1": {State: "answering"},
	})
	if got := h.ActiveChats(hostlink.Session{}, Local{Busy: true}); len(got) != 4 {
		t.Fatalf("空 current 且含空键时不应误混入 foreground 或空键：%d %+v", len(got), got)
	} else {
		for _, c := range got {
			if c.Current {
				t.Fatalf("空 current 不应标记任何 Current：%+v", got)
			}
		}
	}
	if w, ans, bg := h.ActiveChatCounts(hostlink.Session{}, Local{Busy: true}); w != 1 || ans != 2 || bg != 1 {
		t.Fatalf("空 current 计数异常：w=%d ans=%d bg=%d", w, ans, bg)
	}
	gotMismatch := h.ActiveChats(hostlink.Session{Backend: a.ID, ID: "bg"}, Local{Busy: true})
	if len(gotMismatch) != 4 {
		t.Fatalf("foreground=idle 且传入 current=bg 时不应污染 idle：%d %+v", len(gotMismatch), gotMismatch)
	}
	currentCount := 0
	for _, c := range gotMismatch {
		if c.Current {
			currentCount++
			if c.Session.ID != "bg" || c.Activity.State != "answering" {
				t.Fatalf("应仅标记并合并 bg：%+v", c)
			}
		}
	}
	if currentCount != 1 {
		t.Fatalf("应恰好有 1 个 Current，实际 %d：%+v", currentCount, gotMismatch)
	}

	// 设备范围过滤：ListOnly(a.ID) 时即使 current 在 b.ID 上也只返回 a.ID 的活跃对话
	if got := h.ActiveChats(hostlink.Session{Backend: b.ID, ID: "b1"}, Local{Busy: true}); len(got) != 4 {
		t.Fatalf("ListOnly(a.ID) 不应包含 b.ID：%d %+v", len(got), got)
	}
	h.ListAll()
	if got := h.ActiveChats(hostlink.Session{Backend: b.ID, ID: "b1"}, Local{Busy: true}); len(got) != 5 {
		t.Fatalf("ListAll() 应包含 b.ID：%d %+v", len(got), got)
	}
}

func TestSearchMergesOlderExtraHitsAndLookup(t *testing.T) {
	d := hubtest.NewDevices()
	d.OnChat = func(l *hubtest.ChatLink) { l.Connect() }
	h, _ := newHub(t, d)
	h.SearchDelay = 0
	a, _ := h.AddHost("a", "", d.Found("a"))
	b, _ := h.AddHost("b", "", d.Found("b"))
	h.ListOnly(a.ID)
	now := time.Now()
	d.Push(a.ID, hostlink.SessionsUpdate{Full: true, Upsert: []hostlink.Session{
		{ID: "recent", Title: "needle recent", Replied: 100, Created: 100, Updated: 100, Rank: 100},
		{ID: "other", Title: "unrelated", Replied: 50, Created: 50, Updated: 50, Rank: 50},
	}})
	hits := map[string]map[string]string{
		a.ID: {"recent": "needle in recent", "old-agy": "needle in older agy", "old-mid": "needle in older mid"},
		b.ID: {"b-old": "needle on b"},
	}
	items := map[string]map[string]hostlink.Session{
		a.ID: {
			"old-agy": {ID: "old-agy", Title: "Older Agy", Harness: "agy", Archived: true, Replied: 200, Created: 200, Updated: 200, Rank: 200},
			"old-mid": {ID: "old-mid", Title: "Older Mid", Harness: "codex", Replied: 80, Created: 80, Updated: 80, Rank: 80},
			"recent":  {ID: "recent", Title: "stale copy", Replied: 10, Rank: 10},
		},
		b.ID: {"b-old": {ID: "b-old", Title: "B Older", Replied: 300, Rank: 300}},
	}
	d.Handle("sessions.search", func(l *hubtest.ChatLink, c hubtest.Call) (json.RawMessage, error) {
		q := strings.ToLower(c.Str("query"))
		matched := 0
		for _, sid := range slices.Sorted(maps.Keys(hits[l.Host])) {
			if strings.Contains(strings.ToLower(hits[l.Host][sid]), q) {
				var it *hostlink.Session
				if v, ok := items[l.Host][sid]; ok {
					it = &v
				}
				l.PushMatchItem(c.Params["search"], sid, hits[l.Host][sid], it)
				matched++
			}
		}
		return hubtest.JSON(map[string]any{"scanned": len(hits[l.Host]), "total": len(hits[l.Host]), "matched": matched, "complete": true})
	})
	h.SetQuery("needle")
	if h.SearchProgress() != SearchDone {
		t.Fatalf("progress = %v, want done", h.SearchProgress())
	}
	results := h.Results(hostlink.Session{}, now)
	if got := ids(results); !reflect.DeepEqual(got, []string{"old-agy", "recent", "old-mid"}) {
		t.Fatalf("results = %v, want [old-agy recent old-mid]", got)
	}
	if s, ok := h.Session(a.ID, "old-agy"); !ok || s.Harness != "agy" || s.Backend != a.ID || !s.Archived {
		t.Fatalf("Session extra = %+v, %v", s, ok)
	}
	if s, ok := h.Session(a.ID, "recent"); !ok || s.Title != "needle recent" {
		t.Fatalf("listed session should take precedence over extra: %+v, %v", s, ok)
	}

	h.ListAll()
	h.SetQuery("needle")
	h.ListOnly(a.ID)
	if _, ok := h.Session(b.ID, "b-old"); ok {
		t.Fatal("Refresh did not clear unlisted backend extra session")
	}

	h.SetQuery("")
	if _, ok := h.Session(a.ID, "old-agy"); ok {
		t.Fatal("SetQuery(\"\") did not clear extra cache")
	}
}
