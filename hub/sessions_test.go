package hub

import (
	"encoding/json"
	"errors"
	"reflect"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/dzshzx/Zeta/client/hostlink"
	"github.com/dzshzx/Zeta/helper/sessionproto"
	"github.com/dzshzx/Zeta/hub/hubtest"
	"github.com/dzshzx/Zeta/hub/locales"
	"github.com/dzshzx/Zeta/hub/settings"
)

func (f *chatFixture) listed() []hostlink.Session {
	f.devices.Push(f.id, hostlink.SessionsUpdate{Full: true, Upsert: []hostlink.Session{
		{ID: "s1", Title: "修登录页", Updated: 30},
		{ID: "s2", Title: "旧的", Updated: 20, Archived: true},
		{ID: "s3", Title: "部署", Updated: 10},
	}})
	return f.hub.Sessions()
}

func find(h *Hub, id string) hostlink.Session {
	i := slices.IndexFunc(h.Sessions(), func(s hostlink.Session) bool { return s.ID == id })
	if i < 0 {
		return hostlink.Session{}
	}
	return h.Sessions()[i]
}

func TestRenameArchiveAndDeleteGoThroughTheCore(t *testing.T) {
	f := newChatFixture(t)
	list := f.listed()
	var failures []string
	failed := func(err error) { failures = append(failures, err.Error()) }

	var shown string
	f.devices.Handle("sessions.rename", func(l *hubtest.ChatLink, c hubtest.Call) (json.RawMessage, error) {
		shown = find(f.hub, "s1").Title
		return hubtest.RenameReply(l, c)
	})
	f.hub.Rename(list[0], "  新的   名字 ", failed)
	f.devices.Handle("sessions.rename", hubtest.RenameReply)
	if got := find(f.hub, "s1").Title; shown != "  新的   名字 " || got != "新的 名字" {
		t.Errorf("等核心时 %q，答了以后 %q", shown, got)
	}
	f.hub.SetArchived([]hostlink.Session{list[0], list[1]}, true, failed)
	if !find(f.hub, "s1").Archived || len(f.hub.Archived(time.Now(), hostlink.Session{})) != 2 {
		t.Errorf("归档后 %+v", f.hub.Sessions())
	}
	want := []string{
		f.id + ` sessions.rename {"session":"s1","title":"  新的   名字 "}`,
		f.id + ` sessions.archive {"archived":true,"session":"s1"}`,
	}
	if got := f.devices.TakeCallStrings("sessions."); !reflect.DeepEqual(got, want) {
		t.Errorf("发出 %q", got)
	}

	f.devices.FailMethod("sessions.rename", errors.New("写不进去"))
	f.devices.FailMethod("sessions.archive", errors.New("连不上"))
	f.hub.Rename(find(f.hub, "s3"), "别的", failed)
	f.hub.SetArchived([]hostlink.Session{find(f.hub, "s1")}, false, failed)
	if find(f.hub, "s3").Title != "部署" || !find(f.hub, "s1").Archived {
		t.Errorf("没成却没改回去：%+v", f.hub.Sessions())
	}
	if !reflect.DeepEqual(failures, []string{"写不进去", "连不上"}) {
		t.Errorf("原因 %q", failures)
	}

	f.devices.TakeCalls("sessions.")
	f.devices.Handle("sessions.rename", hubtest.RenameReply)
	f.devices.FailMethod("sessions.archive", nil)
	f.hub.Delete([]hostlink.Session{find(f.hub, "s3")}, nil, failed)
	if find(f.hub, "s3").ID != "" {
		t.Errorf("删了还在：%+v", f.hub.Sessions())
	}
	if got := f.devices.TakeCallStrings("sessions."); !reflect.DeepEqual(got, []string{f.id + ` sessions.delete {"session":"s3"}`}) {
		t.Errorf("发出 %q", got)
	}
	opened := f.devices.Opened(f.id)
	f.devices.FailMethod("sessions.delete", errors.New("没有权限"))
	f.hub.Delete([]hostlink.Session{find(f.hub, "s1")}, nil, failed)
	if f.devices.Opened(f.id) != opened+1 || failures[len(failures)-1] != "没有权限" {
		t.Errorf("没删成：订阅 %d 次，原因 %q", f.devices.Opened(f.id), failures)
	}
}

func TestOperationsOnTheOpenChat(t *testing.T) {
	f := newChatFixture(t)
	list := f.listed()
	convID := f.hub.OpenSession(list[0])
	f.link().Took()
	fail := func(err error) { t.Error(err) }

	f.devices.Handle("sessions.rename", hubtest.RenameReply)
	f.hub.Rename(list[0], "新名字", fail)
	if got := f.devices.TakeCallStrings("sessions."); len(got) != 1 || !strings.Contains(got[0], "sessions.rename") {
		t.Errorf("改名发出 %q", got)
	}
	if f.hub.Conv(convID).Session.Title != "新名字" {
		t.Errorf("聊天窗格的标题 %q", f.hub.Conv(convID).Session.Title)
	}

	f.hub.Delete([]hostlink.Session{find(f.hub, "s1")}, nil, fail)
	if f.hub.ForegroundID() != "" {
		t.Error("删了还开着")
	}
	if got := f.link().Methods(); !reflect.DeepEqual(got, []string{"conv.close"}) {
		t.Errorf("删除时发出 %v", got)
	}
	if got := f.devices.TakeCallStrings("sessions."); len(got) != 1 || !strings.Contains(got[0], "sessions.delete") {
		t.Errorf("发出 %q", got)
	}

	f.hub.OpenSession(find(f.hub, "s3"))
	f.hub.SetArchived([]hostlink.Session{find(f.hub, "s3")}, true, fail)
	if f.hub.ForegroundID() != "" {
		t.Error("归档了还开着")
	}
}

func TestDeletingAnActiveSessionIsRefusedByTheCore(t *testing.T) {
	f := newChatFixture(t)
	f.listed()
	for _, id := range []string{"s1", "s3"} {
		if err := f.hub.Settings().SetWorkspace(f.id, "claude", id, settings.Workspace{Pinned: true}); err != nil {
			t.Fatal(err)
		}
	}
	f.devices.PushActivity(f.id, map[string]hostlink.Activity{"s1": {State: "answering"}})
	f.hub.OpenSession(find(f.hub, "s1"))
	errBySession := map[string]error{"s1": hubtest.Refuse("对话正在进行，结束后再删", sessionproto.CodeActive)}
	f.devices.Handle("sessions.delete", func(_ *hubtest.ChatLink, c hubtest.Call) (json.RawMessage, error) {
		if err := errBySession[c.Str("session")]; err != nil {
			return nil, err
		}
		return json.RawMessage(`{}`), nil
	})
	opened := f.devices.Opened(f.id)
	var why error
	f.hub.Delete([]hostlink.Session{find(f.hub, "s1"), find(f.hub, "s3")}, nil, func(err error) { why = err })
	if !errors.Is(why, ErrActive) || why.Error() != "1 项操作失败：对话正在进行，请结束后再删除" {
		t.Errorf("原因 %v", why)
	}
	if got := f.devices.TakeCalls("sessions."); len(got) != 2 {
		t.Errorf("发出 %q", got)
	}
	if f.hub.ForegroundID() == "" || f.devices.Opened(f.id) != opened {
		t.Errorf("开着的关了，或重订了列表（订阅 %d 次）", f.devices.Opened(f.id)-opened)
	}
	if got := ids(f.hub.Sessions()); !reflect.DeepEqual(got, []string{"s1", "s2"}) || find(f.hub, "s1").Title != "修登录页" {
		t.Errorf("放回去的列表 %v", f.hub.Sessions())
	}
	if _, ok := f.hub.Settings().Workspace(f.id, "claude", "s3"); ok {
		t.Error("删除成功的会话仍有右栏")
	}
	if _, ok := f.hub.Settings().Workspace(f.id, "claude", "s1"); !ok {
		t.Error("被拒绝删除的会话丢了右栏")
	}
	errBySession = map[string]error{"s1": hubtest.Refuse("没有这个会话", sessionproto.CodeNoSession)}
	why = nil
	f.hub.Delete([]hostlink.Session{{Backend: f.id, ID: "s1"}}, nil, func(err error) { why = err })
	if _, ok := f.hub.Settings().Workspace(f.id, "claude", "s1"); ok {
		t.Error("不存在的会话仍有右栏")
	}
	if why != nil || f.hub.ForegroundID() != "" {
		t.Errorf("已经没有的：%v，开着 %v", why, f.hub.ForegroundID() != "")
	}
}

func TestFailedDeletesRewatchEachDeviceOnce(t *testing.T) {
	f := newChatFixture(t)
	f.listed()
	f.devices.FailMethod("sessions.delete", errors.New("没有权限"))
	opened := f.devices.Opened(f.id)
	var why error
	f.hub.Delete([]hostlink.Session{find(f.hub, "s1"), find(f.hub, "s2"), find(f.hub, "s3")}, nil, func(err error) { why = err })
	if why == nil || why.Error() != "3 项操作失败：没有权限" || f.devices.Opened(f.id) != opened+1 {
		t.Errorf("原因 %v，重订 %d 次", why, f.devices.Opened(f.id)-opened)
	}
}

func TestExport(t *testing.T) {
	f := newChatFixture(t)
	list := f.listed()
	now := time.Date(2026, 11, 22, 9, 5, 0, 0, time.FixedZone("", 5*3600+45*60))
	var got []Exported
	done := func(e Exported) { got = append(got, e) }
	fail := func(err error) { t.Error(err) }
	f.devices.Handle("sessions.export", hubtest.ExportReply)
	f.hub.Export(list[:1], now, done, fail)
	f.hub.Export([]hostlink.Session{list[2], list[0]}, now, done, fail)
	want := []string{
		f.id + ` sessions.export {"sessions":["s1"],"utc_offset":345}`,
		f.id + ` sessions.export {"sessions":["s3","s1"],"utc_offset":345}`,
	}
	if calls := f.devices.TakeCallStrings("sessions."); !reflect.DeepEqual(calls, want) {
		t.Errorf("发出 %q", calls)
	}
	if len(got) != 2 || got[0].Name != "Zeta-对话 s1-20261122-0905.md" || got[0].Content != "# 对话 s1\n\n正文\n" {
		t.Fatalf("一个：%+v", got)
	}
	if got[1].Name != "Zeta-2个对话-20261122-0905.md" || got[1].Content != "# 对话 s3\n\n正文\n\n---\n\n# 对话 s1\n\n正文\n" {
		t.Errorf("几个：%+v", got[1])
	}
	f.devices.FailMethod("sessions.export", errors.New("读不了"))
	var why error
	f.hub.Export(list[:1], now, done, func(err error) { why = err })
	if why == nil || why.Error() != "读不了" {
		t.Errorf("导不出来：%v", why)
	}
}

func TestPinsGoThroughTheCore(t *testing.T) {
	f := newChatFixture(t)
	f.listed()
	var failures []string
	failed := func(err error) { failures = append(failures, err.Error()) }
	f.hub.TogglePin(find(f.hub, "s3"), failed)
	if !find(f.hub, "s3").Pinned || !reflect.DeepEqual(ids(f.hub.Groups(time.Now(), hostlink.Session{}).Pinned), []string{"s3"}) {
		t.Errorf("置顶后 %+v", f.hub.Sessions())
	}
	f.devices.FailMethod("sessions.pin", errors.New("连不上"))
	f.hub.TogglePin(find(f.hub, "s3"), failed)
	f.hub.TogglePin(find(f.hub, "s1"), failed)
	if !find(f.hub, "s3").Pinned || find(f.hub, "s1").Pinned || len(failures) != 2 {
		t.Errorf("没成：%+v，原因 %q", f.hub.Sessions(), failures)
	}
	want := []string{
		f.id + ` sessions.pin {"pinned":true,"session":"s3"}`,
		f.id + ` sessions.pin {"pinned":false,"session":"s3"}`,
		f.id + ` sessions.pin {"pinned":true,"session":"s1"}`,
	}
	if got := f.devices.TakeCallStrings("sessions."); !reflect.DeepEqual(got, want) {
		t.Errorf("发出 %q", got)
	}
	f.devices.Push(f.id, hostlink.SessionsUpdate{Upsert: []hostlink.Session{{ID: "far", Updated: 1, Pinned: true}}})
	if got := ids(f.hub.Groups(time.Now(), hostlink.Session{}).Pinned); !reflect.DeepEqual(got, []string{"s3", "far"}) {
		t.Errorf("置顶组 %v", got)
	}
}

func TestLocalPinsMoveToTheCore(t *testing.T) {
	d := hubtest.NewDevices()
	h, s, dir := newHubIn(t, d)
	x, err := h.AddHost("box", "", d.Found("box"))
	if err != nil {
		t.Fatal(err)
	}
	other := "r-lab/keep"
	keys := []string{x.ID + "/ok", x.ID + "/gone", x.ID + "/later", x.ID + "/mine", other}
	if err := h.SyncPins(keys); err != nil {
		t.Fatal(err)
	}
	d.Push(x.ID, hostlink.SessionsUpdate{Full: true, Upsert: []hostlink.Session{{ID: "ok", Updated: 3}, {ID: "later", Updated: 2}, {ID: "mine", Updated: 1}}})
	if got := ids(h.Groups(time.Now(), hostlink.Session{}).Pinned); !reflect.DeepEqual(got, []string{"ok", "later", "mine"}) {
		t.Errorf("迁之前的置顶 %v", got)
	}
	h.TogglePin(find(h, "mine"), func(err error) { t.Error(err) })
	if slices.Contains(s.Pins(), keys[3]) || h.Pinned(find(h, "mine")) {
		t.Errorf("取消后本机还记着 %v", s.Pins())
	}
	d.TakeCalls("sessions.")
	h.chatConn(x.ID)
	d.Chat(x.ID).Greet("")
	if got := d.TakeCalls("sessions."); len(got) != 0 {
		t.Errorf("对话连接的招呼也迁了：%q", got)
	}
	pinErr := map[string]error{
		"gone":  hubtest.Refuse("没有这个会话", sessionproto.CodeNoSession),
		"later": hubtest.Refuse("写不进去", ""),
	}
	d.Handle("sessions.pin", func(_ *hubtest.ChatLink, c hubtest.Call) (json.RawMessage, error) {
		if err := pinErr[c.Str("session")]; err != nil {
			return nil, err
		}
		return json.RawMessage(`{}`), nil
	})
	d.Greet(x.ID, "")
	want := []string{
		x.ID + ` sessions.pin {"pinned":true,"session":"gone"}`,
		x.ID + ` sessions.pin {"pinned":true,"session":"later"}`,
		x.ID + ` sessions.pin {"pinned":true,"session":"ok"}`,
	}
	got := d.TakeCallStrings("sessions.")
	slices.Sort(got)
	if !reflect.DeepEqual(got, want) {
		t.Errorf("发出 %q", got)
	}
	if !reflect.DeepEqual(s.Pins(), []string{keys[2], other}) || !find(h, "ok").Pinned || !h.Pinned(find(h, "later")) {
		t.Errorf("迁过以后本机记的 %v，列表 %+v", s.Pins(), h.Sessions())
	}
	d.Handle("sessions.pin", nil)
	d.Greet(x.ID, "")
	if got := d.TakeCalls("sessions."); len(got) != 0 {
		t.Errorf("没迁成的又试了：%q", got)
	}
	s2, err := settings.Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	sync := func(f func()) { f() }
	New(s2, testPorts(d), sync, sync).Start()
	d.Greet(x.ID, "")
	d.Greet(x.ID, "")
	if got := d.TakeCallStrings("sessions."); !reflect.DeepEqual(got, []string{x.ID + ` sessions.pin {"pinned":true,"session":"later"}`}) {
		t.Errorf("再启动发出 %q", got)
	}
	if !reflect.DeepEqual(s2.Pins(), []string{other}) {
		t.Errorf("迁完本机记的 %v", s2.Pins())
	}
}

func TestHelloNamesTheDevice(t *testing.T) {
	f := newChatFixture(t)
	f.devices.Greet(f.id, "")
	if x, _ := f.hub.Host(f.id); x.Hostname != "box" {
		t.Errorf("空的也记了：%q", x.Hostname)
	}
	f.devices.Greet(f.id, "lab")
	if x, _ := f.hub.Host(f.id); x.Name() != "lab" || f.hub.Settings().Hosts()[0].Hostname != "lab" {
		t.Errorf("名字 %q，存下的 %+v", x.Name(), f.hub.Settings().Hosts())
	}
	f.hub.OpenSession(hostlink.Session{Backend: f.id, ID: "s1"})
	f.devices.Chat(f.id).Greet("lab-2")
	if x, _ := f.hub.Host(f.id); x.Hostname != "lab-2" {
		t.Errorf("对话连接的招呼：%q", x.Hostname)
	}
}

func TestImagesComeFromTheCore(t *testing.T) {
	f := newChatFixture(t)
	f.devices.Handle("sessions.image", func(*hubtest.ChatLink, hubtest.Call) (json.RawMessage, error) {
		return hubtest.PNG([]byte("png!"))
	})
	data, err := f.hub.ImageLoader(f.id)("/home/box/.claude/projects/-w/s1.jsonl", "0.1", 0, 0)
	if err != nil || string(data) != "png!" {
		t.Fatalf("取到 %q、%v", data, err)
	}
	f.devices.Handle("sessions.image", nil)
	if _, err := f.hub.ImageLoader(f.id)("/f", "0.0", 0, 0); err == nil {
		t.Error("没有的图也取到了")
	}
}

func TestHandOver(t *testing.T) {
	f := newChatFixture(t)
	convID := f.hub.OpenSession(hostlink.Session{Backend: f.id, ID: "s1"})
	f.devices.Reply("sessions.handoff", `{"handed":false,"status":"busy"}`)
	f.hub.HandOver(convID)
	if ho := f.hub.Conv(convID).Handoff; ho.Problem != nil || ho.Handing {
		t.Errorf("正忙：%+v", ho)
	}
	f.devices.Reply("sessions.handoff", `{"handed":false,"status":"stuck"}`)
	f.hub.HandOver(convID)
	if ho := f.hub.Conv(convID).Handoff; !strings.Contains(locales.ErrorText(ho.Problem), "尚未退出") {
		t.Errorf("没退：%q", locales.ErrorText(ho.Problem))
	}
	f.devices.Reply("sessions.handoff", `{"handed":true,"status":null}`)
	f.hub.HandOver(convID)
	want := []string{f.id + ` sessions.handoff {"session":"s1"}`, f.id + ` sessions.handoff {"session":"s1"}`, f.id + ` sessions.handoff {"session":"s1"}`}
	if got, ho := f.devices.TakeCallStrings("sessions."), f.hub.Conv(convID).Handoff; !reflect.DeepEqual(got, want) || ho.Problem != nil {
		t.Errorf("发出 %q，%+v", got, ho)
	}
	down := errors.New("连不上")
	f.devices.FailMethod("sessions.handoff", down)
	f.hub.HandOver(convID)
	if ho := f.hub.Conv(convID).Handoff; ho.Handing || !errors.Is(ho.Problem, down) || ho.Problem.Error() != locales.HandoffFailed("连不上") {
		t.Errorf("没答成：%+v", ho)
	}
	f.devices.Reply("sessions.handoff", `{"handed":true,"status":null}`)
	f.hub.HandOver(convID)
	if ho := f.hub.Conv(convID).Handoff; ho.Problem != nil || ho.Handing {
		t.Errorf("再接成了：%+v", ho)
	}
}

func status(o *sessionproto.Occupancy) string {
	if o == nil || o.Status == nil {
		return ""
	}
	return *o.Status
}

func TestOnlyTheLatestSearchCounts(t *testing.T) {
	d := hubtest.NewDevices()
	s, err := settings.Load(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	posts := make(chan func(), 100)
	var background sync.WaitGroup
	h := New(s, testPorts(d), background.Go, func(f func()) { posts <- f })
	h.SearchDelay = 0
	x, err := h.AddHost("box", "", d.Found("box"))
	if err != nil {
		t.Fatal(err)
	}
	d.Push(x.ID, hostlink.SessionsUpdate{Full: true, Upsert: []hostlink.Session{{ID: "stale", Updated: 2}, {ID: "fresh", Updated: 1}}})
	drain := func() {
		for {
			select {
			case f := <-posts:
				f()
			default:
				return
			}
		}
	}
	drain()
	oldStarted, release, stalePushed := make(chan struct{}), make(chan struct{}), make(chan struct{})
	afterNew, oldDone := make(chan struct{}), make(chan struct{})
	d.Handle("sessions.search", func(l *hubtest.ChatLink, c hubtest.Call) (json.RawMessage, error) {
		name, query := c.Params["search"], c.Str("query")
		if query == "old" {
			close(oldStarted)
			<-release
			l.PushMatch(name, "stale", "old 的命中")
			close(stalePushed)
			<-afterNew
			l.PushMatch(name, "stale", "old 的命中")
			defer close(oldDone)
			return json.RawMessage(`{"scanned":3,"total":300,"matched":1,"complete":false}`), nil
		}
		close(release)
		<-stalePushed
		l.PushMatch(name, "fresh", "new 的命中")
		return json.RawMessage(`{"scanned":300,"total":300,"matched":1,"complete":true}`), nil
	})
	h.SetQuery("old")
	<-oldStarted
	h.SetQuery("new")
	for h.SearchProgress() != SearchDone {
		(<-posts)()
	}
	close(afterNew)
	<-oldDone
	background.Wait()
	drain()
	r := h.Results(hostlink.Session{}, time.Now())
	if len(r) != 1 || r[0].ID != "fresh" || h.Snippet(r[0]) != "new 的命中" || h.SearchProgress() != SearchDone {
		t.Errorf("结果 %v，片段 %q，进度 %v", ids(r), h.Snippet(hostlink.Session{Backend: x.ID, ID: "stale"}), h.SearchProgress())
	}
}

func TestSearchLateMatchAfterFinishNoPanic(t *testing.T) {
	d := hubtest.NewDevices()
	s, err := settings.Load(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	posts := make(chan func(), 100)
	h := New(s, testPorts(d), func(f func()) { go f() }, func(f func()) { posts <- f })
	h.SearchDelay = 0
	x, err := h.AddHost("box", "", d.Found("box"))
	if err != nil {
		t.Fatal(err)
	}
	d.Push(x.ID, hostlink.SessionsUpdate{Full: true, Upsert: []hostlink.Session{{ID: "s1", Updated: 1}}})
	drain := func() {
		for {
			select {
			case f := <-posts:
				f()
			default:
				return
			}
		}
	}
	drain()

	started := make(chan struct{}, 1)
	release := make(chan struct{})
	d.Handle("sessions.search", func(l *hubtest.ChatLink, c hubtest.Call) (json.RawMessage, error) {
		name := c.Params["search"]
		select {
		case started <- struct{}{}:
		default:
		}
		go func() {
			<-release
			for range 20 {
				l.PushMatch(name, "s1", "late hit")
			}
		}()
		<-release
		return json.RawMessage(`{"scanned":1,"total":1,"matched":1,"complete":true}`), nil
	})

	h.SetQuery("needle")
	<-started
	close(release)
	for h.SearchProgress() != SearchDone {
		(<-posts)()
	}
	drain()

	var capturedHit func(session, snippet string, item *hostlink.Session)
	conn := h.chatConn(x.ID)
	d.Handle("sessions.search", func(_ *hubtest.ChatLink, _ hubtest.Call) (json.RawMessage, error) {
		conn.searchMu.Lock()
		capturedHit = conn.searchHit
		conn.searchMu.Unlock()
		return json.RawMessage(`{"scanned":1,"total":1,"matched":0,"complete":true}`), nil
	})
	h.SetQuery("second")
	for h.SearchProgress() != SearchDone {
		(<-posts)()
	}
	if capturedHit == nil {
		t.Fatal("未拿到 searchHit 回调")
	}
	done := make(chan struct{})
	go func() {
		capturedHit("s1", "after finish", nil)
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("迟到的命中回调阻塞了")
	}
}

func TestDeleteHandsOverWhatIsGone(t *testing.T) {
	f := newChatFixture(t)
	f.listed()
	errBySession := map[string]error{
		"s1": hubtest.Refuse("对话正在进行，结束后再删", sessionproto.CodeActive),
		"s2": hubtest.Refuse("没有这个会话", sessionproto.CodeNoSession),
	}
	f.devices.Handle("sessions.delete", func(_ *hubtest.ChatLink, c hubtest.Call) (json.RawMessage, error) {
		if err := errBySession[c.Str("session")]; err != nil {
			return nil, err
		}
		return json.RawMessage(`{}`), nil
	})
	var order []string
	gone := func(deleted []hostlink.Session) func() {
		got := ids(deleted)
		slices.Sort(got)
		order = append(order, "gone "+strings.Join(got, ","))
		return func() { order = append(order, "saved") }
	}
	failed := func(error) { order = append(order, "failed") }
	f.hub.Delete([]hostlink.Session{find(f.hub, "s1"), find(f.hub, "s2"), find(f.hub, "s3")}, gone, failed)
	if want := []string{"gone s2,s3", "saved", "failed"}; !slices.Equal(order, want) {
		t.Errorf("先后 %v，应当 %v", order, want)
	}
	order = nil
	f.hub.Delete([]hostlink.Session{find(f.hub, "s1")}, gone, failed)
	if want := []string{"failed"}; !slices.Equal(order, want) {
		t.Errorf("一个都没删成时 %v，应当 %v", order, want)
	}
}

func TestOpenUnknownHarnessDoesNotForceClaude(t *testing.T) {
	var openedHarness []string
	var hasHarnessKey []bool
	d := hubtest.NewDevices()
	d.OnChat = func(l *hubtest.ChatLink) {
		l.Connect()
		l.OnCall(func(c hubtest.Call) (json.RawMessage, error) {
			if c.Method == "conv.open" {
				_, hasKey := c.Params["harness"]
				hasHarnessKey = append(hasHarnessKey, hasKey)
				openedHarness = append(openedHarness, c.Str("harness"))
				pushAll(l, hubtest.Recorded("open", c.Conv()))
			}
			return nil, nil
		})
	}
	h, _ := newHub(t, d)
	x, err := h.AddHost("box", "", d.Found("box"))
	if err != nil {
		t.Fatal(err)
	}
	convID := h.OpenSession(hostlink.Session{Backend: x.ID, ID: "unlisted-unknown"})
	if got := h.Conv(convID).Session.Harness; got != "" {
		t.Fatalf("unknown existing session coerced to %q", got)
	}
	if len(openedHarness) != 1 || openedHarness[0] != "" || hasHarnessKey[0] {
		t.Fatalf("conv.open forced harness: val=%v present=%v", openedHarness, hasHarnessKey)
	}
}

func TestOpsWorkOnBeyondLimitSearchHits(t *testing.T) {
	d := hubtest.NewDevices()
	var openHarnesses []string
	d.OnChat = func(l *hubtest.ChatLink) {
		l.Connect()
		l.OnCall(func(c hubtest.Call) (json.RawMessage, error) {
			if c.Method == "conv.open" {
				openHarnesses = append(openHarnesses, c.Str("harness"))
				pushAll(l, hubtest.Recorded("open", c.Conv()))
			}
			return nil, nil
		})
	}
	h, _ := newHub(t, d)
	h.SearchDelay = 0
	x, err := h.AddHost("box", "", d.Found("box"))
	if err != nil {
		t.Fatal(err)
	}
	d.Push(x.ID, hostlink.SessionsUpdate{Full: true, Upsert: []hostlink.Session{{ID: "top-1", Title: "recent", Replied: 10}}})
	older := hostlink.Session{ID: "older-agy", File: "/tmp/agy/transcript.jsonl", Cwd: "/w", Title: "Old Agy", Harness: "agy", Replied: 5}
	d.Handle("sessions.search", func(l *hubtest.ChatLink, c hubtest.Call) (json.RawMessage, error) {
		l.PushMatchItem(c.Params["search"], "older-agy", "old agy hit", &older)
		return json.RawMessage(`{"scanned":1,"total":1,"matched":1,"complete":true}`), nil
	})
	d.Handle("sessions.rename", hubtest.RenameReply)

	h.SetQuery("old agy")
	if h.SearchProgress() != SearchDone {
		t.Fatalf("progress = %v", h.SearchProgress())
	}
	results := h.Results(hostlink.Session{}, time.Now())
	if len(results) != 1 || results[0].ID != "older-agy" || results[0].Harness != "agy" {
		t.Fatalf("results = %+v", results)
	}

	h.OpenSession(hostlink.Session{Backend: x.ID, ID: "older-agy"})
	if len(openHarnesses) != 1 || openHarnesses[0] != "agy" {
		t.Fatalf("open harnesses = %v, want [agy]", openHarnesses)
	}

	var failures []string
	failed := func(err error) { failures = append(failures, err.Error()) }
	hit := h.Results(hostlink.Session{}, time.Now())[0]
	h.Rename(hit, "Renamed Old Agy", failed)
	h.TogglePin(hit, failed)
	h.SetArchived([]hostlink.Session{hit}, true, failed)
	after := h.Results(hostlink.Session{}, time.Now())[0]
	if after.Title != "Renamed Old Agy" || !h.Pinned(after) || !after.Archived {
		t.Fatalf("patched extra hit = %+v (pinned=%v)", after, h.Pinned(after))
	}

	d.FailMethod("sessions.delete", hubtest.Refuse("对话正在进行，结束后再删", sessionproto.CodeActive))
	h.Delete([]hostlink.Session{after}, nil, failed)
	if len(h.Results(hostlink.Session{}, time.Now())) != 1 {
		t.Fatal("failed delete did not restore extra search hit")
	}

	d.FailMethod("sessions.delete", nil)
	h.Delete([]hostlink.Session{after}, nil, failed)
	if len(h.Results(hostlink.Session{}, time.Now())) != 0 {
		t.Fatal("successful delete did not remove extra search hit")
	}
	if len(failures) != 1 {
		t.Fatalf("failures = %v", failures)
	}
}

func TestOpenBackgroundUnknownHarnessDoesNotForceDefault(t *testing.T) {
	var opened []map[string]any
	d := hubtest.NewDevices()
	d.OnChat = func(l *hubtest.ChatLink) {
		l.Connect()
		l.OnCall(func(c hubtest.Call) (json.RawMessage, error) {
			if c.Method == "conv.open" {
				opened = append(opened, c.Params)
				pushAll(l, hubtest.Recorded("open", c.Conv()))
			}
			return nil, nil
		})
	}
	h, _ := newHub(t, d)
	x, err := h.AddHost("box", "", d.Found("box"))
	if err != nil {
		t.Fatal(err)
	}
	d.PushSettings(x.ID, sessionproto.CoreSettings{
		DefaultHarness:    sessionproto.HarnessAgy,
		DefaultHarnessSet: true,
		AutoTitle:         true,
		IdleMinutes:       10,
	})
	h.OpenBackground(BackgroundOpenSpec{Backend: x.ID, SessionID: "unlisted-unknown"}, nil)
	h.OpenBackground(BackgroundOpenSpec{Backend: x.ID}, nil)
	if len(opened) != 2 {
		t.Fatalf("打开了 %d 次：%v", len(opened), opened)
	}
	if _, has := opened[0]["harness"]; has {
		t.Fatalf("列表外的会话补了工具：%v", opened[0])
	}
	if opened[1]["harness"] != sessionproto.HarnessAgy {
		t.Fatalf("后台新开的对话没照设备默认的工具：%v", opened[1])
	}
}

func TestTogglePinUnarchivesArchivedSession(t *testing.T) {
	f := newChatFixture(t)
	f.listed()
	now := time.Now()
	var failures []error
	failed := func(err error) { failures = append(failures, err) }

	f.hub.TogglePin(find(f.hub, "s2"), failed)
	if len(failures) != 0 {
		t.Fatalf("意外报错：%v", failures)
	}
	s2 := find(f.hub, "s2")
	if !f.hub.Pinned(s2) || s2.Archived {
		t.Fatalf("置顶已归档会话后状态不对：%+v (pinned=%v)", s2, f.hub.Pinned(s2))
	}
	groups := f.hub.Groups(now, hostlink.Session{})
	if !slices.ContainsFunc(groups.Pinned, func(s hostlink.Session) bool { return s.ID == "s2" }) {
		t.Fatalf("s2 未进入置顶分组：%+v", groups.Pinned)
	}
	if len(f.hub.Archived(now, hostlink.Session{})) != 0 {
		t.Fatalf("s2 仍留在归档分组：%+v", f.hub.Archived(now, hostlink.Session{}))
	}
	wantCalls := []string{
		f.id + ` sessions.pin {"pinned":true,"session":"s2"}`,
		f.id + ` sessions.archive {"archived":false,"session":"s2"}`,
	}
	if got := f.devices.TakeCallStrings("sessions."); !reflect.DeepEqual(got, wantCalls) {
		t.Fatalf("核心调用 = %v, want %v", got, wantCalls)
	}

	f.hub.TogglePin(find(f.hub, "s2"), failed)
	f.hub.SetArchived([]hostlink.Session{find(f.hub, "s2")}, true, failed)
	f.devices.TakeCallStrings("sessions.")
	f.devices.FailMethod("sessions.archive", errors.New("disk full"))
	f.hub.TogglePin(find(f.hub, "s2"), failed)
	s2 = find(f.hub, "s2")
	if !f.hub.Pinned(s2) || !s2.Archived || len(failures) != 1 {
		t.Fatalf("取消归档失败后状态不对：%+v pinned=%v failures=%v", s2, f.hub.Pinned(s2), failures)
	}
	f.devices.FailMethod("sessions.archive", nil)

	f.hub.TogglePin(find(f.hub, "s2"), failed)
	f.devices.TakeCallStrings("sessions.")
	f.devices.FailMethod("sessions.pin", errors.New("offline"))
	f.hub.TogglePin(find(f.hub, "s2"), failed)
	s2 = find(f.hub, "s2")
	if f.hub.Pinned(s2) || !s2.Archived || len(failures) != 2 {
		t.Fatalf("置顶失败后状态不对：%+v pinned=%v failures=%v", s2, f.hub.Pinned(s2), failures)
	}
	if got := f.devices.TakeCallStrings("sessions."); len(got) != 1 || !strings.Contains(got[0], "sessions.pin") {
		t.Fatalf("置顶失败后不应发 sessions.archive：%v", got)
	}

	f.devices.FailMethod("sessions.pin", nil)
	f.devices.FailMethod("sessions.archive", nil)
	s2 = find(f.hub, "s2")
	var bg []func()
	origRun := f.hub.run
	f.hub.run = func(fn func()) { bg = append(bg, fn) }
	f.devices.FailMethod("sessions.pin", errors.New("offline"))
	f.hub.TogglePin(s2, failed)
	f.devices.Push(f.id, hostlink.SessionsUpdate{Upsert: []hostlink.Session{{ID: "s2", Title: "旧的", Updated: 25, Archived: false}}})
	f.hub.run = origRun
	for _, fn := range bg {
		fn()
	}
	if find(f.hub, "s2").Archived {
		t.Fatal("核心已推来未归档后，旧 TogglePin 失败不应把 Archived 回滚为 true")
	}
}

func TestSearchFollowsListedHosts(t *testing.T) {
	d := hubtest.NewDevices()
	h, _ := newHub(t, d)
	h.Start()
	add := func(name string) string {
		x, err := h.AddHost(name, "", d.Found(name))
		if err != nil {
			t.Fatal(err)
		}
		return x.ID
	}
	first, second := add("one"), add("two")
	var mu sync.Mutex
	var calls []string
	d.Handle("sessions.search", func(l *hubtest.ChatLink, c hubtest.Call) (json.RawMessage, error) {
		mu.Lock()
		calls = append(calls, l.Host)
		mu.Unlock()
		item := hostlink.Session{ID: "same", Title: "日志", Updated: 100}
		l.PushMatchItem(c.Params["search"], item.ID, "匹配的正文", &item)
		return json.RawMessage(`{"scanned":1,"total":1,"matched":1,"complete":true}`), nil
	})
	verify := func(backend ...string) {
		t.Helper()
		var got []string
		for _, x := range h.Results(hostlink.Session{}, time.Now()) {
			got = append(got, x.Backend)
		}
		slices.Sort(got)
		slices.Sort(backend)
		if !slices.Equal(got, backend) || h.Query() != "正文" {
			t.Fatalf("关键词 %q，实际命中 %v，想要 %v", h.Query(), got, backend)
		}
	}
	h.ListOnly(first)
	h.SetQuery("正文")
	verify(first)
	h.ListOnly(second)
	verify(second)
	h.ListAll()
	verify(first, second)
	h.Refresh()
	h.SetQuery("正文")
	mu.Lock()
	defer mu.Unlock()
	if len(calls) != 4 {
		t.Fatalf("相同设备范围不应重复请求，实际请求 %v", calls)
	}
}
