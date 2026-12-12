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

// listed 推一份 box 上的整份列表：s1 今天、s2 归档的、s3 更早。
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

	// 改名：发用户输入的原样，换成核心答的（空白压过的）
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
	f.hub.SetArchived([]hostlink.Session{list[0], list[1]}, true, failed) // 已经归档的不再发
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

	// 没成：改回去，说原因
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

	// 删除：列表马上去掉；没删成时重读那台的列表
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

	// 开着的也走 sessions.rename（核心跟着改开着的对话的标题）；聊天窗格的标题跟着换
	f.devices.Handle("sessions.rename", hubtest.RenameReply)
	f.hub.Rename(list[0], "新名字", fail)
	if got := f.devices.TakeCallStrings("sessions."); len(got) != 1 || !strings.Contains(got[0], "sessions.rename") {
		t.Errorf("改名发出 %q", got)
	}
	if f.hub.Conv(convID).Session.Title != "新名字" {
		t.Errorf("聊天窗格的标题 %q", f.hub.Conv(convID).Session.Title)
	}

	// 删开着的：核心删成了，聊天窗格关掉它（放开），进程由核心结束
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

	// 归档开着的：聊天窗格关掉它
	f.hub.OpenSession(find(f.hub, "s3"))
	f.hub.SetArchived([]hostlink.Session{find(f.hub, "s3")}, true, fail)
	if f.hub.ForegroundID() != "" {
		t.Error("归档了还开着")
	}
}

// 能不能删以核心的应答为准：这边不筛，核心答 active 的是 ErrActive，照原样放回列表原处、不重订，开着的不关；其余照删。
func TestDeletingAnActiveSessionIsRefusedByTheCore(t *testing.T) {
	f := newChatFixture(t)
	f.listed()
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
	// 核心说已经没有的算删成了
	errBySession = map[string]error{"s1": hubtest.Refuse("没有这个会话", sessionproto.CodeNoSession)}
	why = nil
	f.hub.Delete([]hostlink.Session{{Backend: f.id, ID: "s1"}}, nil, func(err error) { why = err })
	if why != nil || f.hub.ForegroundID() != "" {
		t.Errorf("已经没有的：%v，开着 %v", why, f.hub.ForegroundID() != "")
	}
}

// 别的原因没删成的不知道删到哪一步：收尾时那台重订一次列表拿整份对上，几个没成也只订一次。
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

// 每台发一次带 sessions 和这边 utc_offset 的请求，各会话的导出照选中的先后合成，文件名的时刻是这边的。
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

// 置顶看列表项的 pinned，点置顶发 sessions.pin；没成时改回去。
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
	// 核心推来的列表里置顶的（不在最新 100 个里的也在）就在置顶组
	f.devices.Push(f.id, hostlink.SessionsUpdate{Upsert: []hostlink.Session{{ID: "far", Updated: 1, Pinned: true}}})
	if got := ids(f.hub.Groups(time.Now(), hostlink.Session{}).Pinned); !reflect.DeepEqual(got, []string{"s3", "far"}) {
		t.Errorf("置顶组 %v", got)
	}
}

// 本机设置里从前记的置顶：会话列表的订阅连上那台（收到招呼）时逐个发 sessions.pin，答成功或 no_session 的从本机删掉，
// 别的出错留着；同一个进程里每台只迁一次，没迁成的等下次启动。对话连接的招呼不迁。迁完之前置顶取 pinned 和本机记的并集，
// 取消置顶也删本机记的。别的设备的不动。
func TestLocalPinsMoveToTheCore(t *testing.T) {
	d := hubtest.NewDevices()
	h, s, dir := newHubIn(t, d)
	x, err := h.AddHost("box", "", d.Found("box"))
	if err != nil {
		t.Fatal(err)
	}
	other := "r-lab/keep" // 别的设备的
	keys := []string{x.ID + "/ok", x.ID + "/gone", x.ID + "/later", x.ID + "/mine", other}
	// 本机设置里记着这些置顶（像从备份恢复的），设备还没连上
	if err := h.SyncPins(keys); err != nil {
		t.Fatal(err)
	}
	d.Push(x.ID, hostlink.SessionsUpdate{Full: true, Upsert: []hostlink.Session{{ID: "ok", Updated: 3}, {ID: "later", Updated: 2}, {ID: "mine", Updated: 1}}})
	if got := ids(h.Groups(time.Now(), hostlink.Session{}).Pinned); !reflect.DeepEqual(got, []string{"ok", "later", "mine"}) {
		t.Errorf("迁之前的置顶 %v", got)
	}
	// 取消置顶：本机记的也删
	h.TogglePin(find(h, "mine"), func(err error) { t.Error(err) })
	if slices.Contains(s.Pins(), keys[3]) || h.Pinned(find(h, "mine")) {
		t.Errorf("取消后本机还记着 %v", s.Pins())
	}
	d.TakeCalls("sessions.")
	// 对话连接的招呼只补主机名
	h.chatConn(x.ID)
	d.Chat(x.ID).Greet("")
	if got := d.TakeCalls("sessions."); len(got) != 0 {
		t.Errorf("对话连接的招呼也迁了：%q", got)
	}
	pinErr := map[string]error{
		"gone":  hubtest.Refuse("没有这个会话", sessionproto.CodeNoSession),
		"later": hubtest.Refuse("写不进去", ""), // 别的出错：留着下次启动再迁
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
	slices.Sort(got) // 几个一起发，先后不定
	if !reflect.DeepEqual(got, want) {
		t.Errorf("发出 %q", got)
	}
	if !reflect.DeepEqual(s.Pins(), []string{keys[2], other}) || !find(h, "ok").Pinned || !h.Pinned(find(h, "later")) {
		t.Errorf("迁过以后本机记的 %v，列表 %+v", s.Pins(), h.Sessions())
	}
	// 同一个进程里再连上也不再试
	d.Handle("sessions.pin", nil)
	d.Greet(x.ID, "")
	if got := d.TakeCalls("sessions."); len(got) != 0 {
		t.Errorf("没迁成的又试了：%q", got)
	}
	// 下次启动（从同一个设置目录重新读设置、新建中枢）再迁剩下的；迁完了不再发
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

// 招呼里的主机名补上设备的主机名（没起名字的设备就叫它）；空的不动。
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
	// 核心没答成：说接管失败和原因，不再显示正在接管；再接时清掉原因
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

// status 是占着的进程报的状态；没有时是空。
func status(o *sessionproto.Occupancy) string {
	if o == nil || o.Status == nil {
		return ""
	}
	return *o.Status
}

// 同一条连接再发 sessions.search 时核心停掉上一个，上一个照样答一份 complete 为假的汇总；它停下前推来的命中、
// 那份汇总都晚于新的一次到。命中按搜索的名字分发，侧栏只算最新那次的。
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
	// 上一次的命中两处推来：新的一次正在搜时（这条连接上最近的名字已经是新的），和新的一次答完以后
	oldStarted, release, stalePushed := make(chan struct{}), make(chan struct{}), make(chan struct{})
	afterNew, oldDone := make(chan struct{}), make(chan struct{})
	d.Handle("sessions.search", func(l *hubtest.ChatLink, c hubtest.Call) (json.RawMessage, error) {
		name, query := c.Params["search"], c.Str("query")
		if query == "old" {
			close(oldStarted)
			<-release // 核心收到新的一次才停掉这个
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

// 读协程在 searchMu 解锁后、搜索已经结束时才把命中送进来：不能向已关闭的通道发送触发 panic，也不能阻塞。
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
		// 持续推送命中，与外层取消/返回并发碰撞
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

	// 另直接构造解锁后迟到的 hit 回调：搜索结束后调用不应 panic 或阻塞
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

// 删成了的（连同核心说已经没有的）交给 gone，核心不让删的不交；gone 给的存盘等完了才收尾（报原因）。一个都没删成时不叫 gone。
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

	// ErrActive 删除失败时，forget 的 restore 必须把超限命中放回 Results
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

// 后台按会话号打开列表外的会话（说不出是哪种工具）时也不补成默认工具：conv.open 不带 harness，由核心按会话记录认；
// 后台新开的对话照设备默认的工具。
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
	if err := h.SetDefaultHarness(x.ID, sessionproto.HarnessAgy); err != nil {
		t.Fatal(err)
	}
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

// 置顶已归档会话时一并取消归档（串行先 pin 后 archive），使其立刻出现在侧栏置顶区；
// pin 失败时两者都回滚，archive 失败时只回滚归档标记。
func TestTogglePinUnarchivesArchivedSession(t *testing.T) {
	f := newChatFixture(t)
	f.listed()
	now := time.Now()
	var failures []error
	failed := func(err error) { failures = append(failures, err) }

	// 1. 置顶已归档会话 s2：串行发 sessions.pin 与 sessions.archive(false)，s2 移入置顶区且不在归档中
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

	// 2. sessions.archive 失败：Pinned 保留，Archived 回滚为 true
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

	// 3. sessions.pin 失败：Pinned 与 Archived 都回滚，不发 sessions.archive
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

	// 4. 在途 TogglePin 失败前，若核心已推来 Archived=false，则失败回滚不得把它强行改回 Archived=true
	f.devices.FailMethod("sessions.pin", nil)
	f.devices.FailMethod("sessions.archive", nil)
	s2 = find(f.hub, "s2")
	var bg []func()
	origRun := f.hub.run
	f.hub.run = func(fn func()) { bg = append(bg, fn) }
	f.devices.FailMethod("sessions.pin", errors.New("offline"))
	f.hub.TogglePin(s2, failed)
	// 在途期间另一客户端已取消归档并推来列表
	f.devices.Push(f.id, hostlink.SessionsUpdate{Upsert: []hostlink.Session{{ID: "s2", Title: "旧的", Updated: 25, Archived: false}}})
	f.hub.run = origRun
	for _, fn := range bg {
		fn()
	}
	if find(f.hub, "s2").Archived {
		t.Fatal("核心已推来未归档后，旧 TogglePin 失败不应把 Archived 回滚为 true")
	}
}
