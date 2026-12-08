package mobile

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/dzshzx/Zeta/client/drafts"
	"github.com/dzshzx/Zeta/client/hostlink"
	"github.com/dzshzx/Zeta/helper/sessionproto"
	"github.com/dzshzx/Zeta/hub/hubtest"
	"github.com/dzshzx/Zeta/hub/settings"
)

// addDevice 加一台假设备，推上 list 这些会话，答设备编号。
func addDevice(t *testing.T, c *Core, d *hubtest.Devices, list ...hostlink.Session) string {
	t.Helper()
	if d.OnChat == nil {
		d.OnChat = func(l *hubtest.ChatLink) { l.Connect() }
	}
	p := call[Probed](t, c, "probe", map[string]string{"target": "me@box"})
	call[AddReply](t, c, "add", map[string]string{"token": p.Token})
	id := fullState(t, c).Devices[0].ID
	d.Push(id, hostlink.SessionsUpdate{Full: true, Upsert: list})
	c.Do(func() {})
	return id
}

// 置顶、改名、归档、删除、结束、手动挪动都经中枢交给设备核心的 sessions.*；不在列表里的会话说已经没了。
func TestSessionOps(t *testing.T) {
	c, d, changed := newWatchedCore(t)
	id := addDevice(t, c, d, hostlink.Session{ID: "s1", Title: "一", Updated: 2, Rank: 2},
		hostlink.Session{ID: "s2", Title: "二", Updated: 1, Rank: 1})
	one := map[string]string{"backend": id, "id": "s1"}
	both := map[string]any{"sessions": []map[string]string{one, {"backend": id, "id": "s2"}}}
	st := fullState(t, c)
	if len(st.Sessions) != 2 || st.Sessions[0].ID != "s1" || st.Sessions[0].SessionLink == "" {
		t.Fatalf("sessions 没照 rank 排或缺少 session_link：%+v", st.Sessions)
	}
	move := map[string]any{"backend": id, "id": "s2", "target": one, "target_pinned": false, "below": false}
	call[map[string]bool](t, c, "move", move)
	if after := fullState(t, c); len(after.Sessions) != 2 || after.Sessions[0].ID != "s2" {
		t.Fatalf("move 后推来的列表没照新位置排：%+v", after.Sessions)
	}
	// 挪回 s1 下面：推来的列表照新位置排好，之后 state.delta 没有变化时不重推 Sessions
	call[map[string]bool](t, c, "move", map[string]any{"backend": id, "id": "s2", "target": one, "target_pinned": false, "below": true})
	dc := newDeltaClient(t, c)
	if len(dc.state.Sessions) != 2 || dc.state.Sessions[1].ID != "s2" {
		t.Fatalf("挪到下面后推来的列表顺序不对：%+v", dc.state.Sessions)
	}
	if delta := dc.pull(t, c); delta.Sessions != nil {
		t.Fatalf("Sessions 无变化不应在 state.delta 中重推：%+v", delta.Sessions)
	}
	// 跨组拖进空置顶区（无 target）
	call[map[string]bool](t, c, "move", map[string]any{"backend": id, "id": "s2", "target_pinned": true, "below": false})
	if afterPin := fullState(t, c); len(afterPin.Sessions) != 2 || !afterPin.Sessions[1].Pinned {
		t.Fatalf("跨组拖进空置顶区后 s2 未置顶：%+v", afterPin.Sessions)
	}
	call[map[string]bool](t, c, "pin", one)
	call[map[string]bool](t, c, "rename", map[string]string{"backend": id, "id": "s1", "title": "新名字"})
	call[map[string]bool](t, c, "archive", map[string]any{"sessions": both["sessions"], "archived": true})
	call[map[string]bool](t, c, "delete", map[string]any{"sessions": []map[string]string{one}})
	if why := failure(c, "pin", `{"backend":"`+id+`","id":"nope"}`); why == "" {
		t.Error("不在列表里的会话也置顶了")
	}
	seen := ""
	want := []string{"sessions.pin", "sessions.rename", "sessions.archive", "sessions.delete", "sessions.order"}
	until(t, c, changed, func() bool {
		seen += strings.Join(d.TakeCallStrings("sessions."), "\n") + "\n"
		got := seen
		return !slices.ContainsFunc(want, func(m string) bool { return !strings.Contains(got, m) })
	})
}

// state 的会话统一按 Rank 降序排好，手机照这个先后画、按 Pinned 分「置顶 / 对话」两组。
func TestSessionsOrderByRank(t *testing.T) {
	c, d := newCore(t)
	now, days := time.Now().UnixMilli(), int64(3*24*time.Hour/time.Millisecond)
	addDevice(t, c, d, hostlink.Session{ID: "old", Updated: now, Created: now - days, Replied: now, Rank: 2},
		hostlink.Session{ID: "new", Updated: now, Created: now, Replied: now - days, Rank: 1})
	var order []string
	for _, s := range fullState(t, c).Sessions {
		order = append(order, s.ID)
	}
	if strings.Join(order, " ") != "old new" {
		t.Errorf("顺序 %v，应为 old new", order)
	}
}

// 结束与归档：含外部占用或进行中时未确认返回 ActionConfirm、确认后再执行；归档空闲运行中会话由中枢编排先停进程再归档；
// 没成的原因放进 side.failed，按游标只交一次且同游标重读幂等。
func TestEndAndFailure(t *testing.T) {
	c, d, changed := newWatchedCore(t)
	id := addDevice(t, c, d, hostlink.Session{ID: "s1", Updated: 2}, hostlink.Session{ID: "s2", External: true, Updated: 1})
	dc := newDeltaClient(t, c)
	both := []map[string]string{{"backend": id, "id": "s1"}, {"backend": id, "id": "s2"}}

	// 未确认：s2 为外部占用，返回批量确认提示，不发核心请求
	ask := call[ActionReply](t, c, "end", map[string]any{"sessions": both})
	if ask.OK || ask.Confirm == nil || !strings.Contains(ask.Confirm.Title, "2") || ask.Confirm.Summary == "" || ask.Confirm.Button == "" {
		t.Fatalf("含外部占用的 end 应返回确认：%+v", ask)
	}
	if got := d.TakeCallStrings("sessions."); len(got) != 0 {
		t.Fatalf("未确认前不应发核心请求：%v", got)
	}

	// 归档同理：未确认返回归档确认，不发核心请求
	askArchive := call[ActionReply](t, c, "archive", map[string]any{"sessions": both, "archived": true})
	if askArchive.OK || askArchive.Confirm == nil || !strings.Contains(askArchive.Confirm.Title, "2") || askArchive.Confirm.Button == "" {
		t.Fatalf("含外部占用的 archive 应返回确认：%+v", askArchive)
	}
	if got := d.TakeCallStrings("sessions."); len(got) != 0 {
		t.Fatalf("归档未确认前不应发核心请求：%v", got)
	}

	// 确认结束：s1 走 sessions.end，s2 走 sessions.end_elsewhere
	seen := ""
	done := call[ActionReply](t, c, "end", map[string]any{"sessions": both, "confirmed": true})
	if !done.OK || done.Confirm != nil {
		t.Fatalf("确认后 end 应直接受理：%+v", done)
	}
	until(t, c, changed, func() bool {
		seen += strings.Join(d.TakeCallStrings("sessions."), "\n") + "\n"
		got := seen
		return strings.Contains(got, "sessions.end ") && strings.Contains(got, "sessions.end_elsewhere")
	})
	dc.pull(t, c)
	d.FailMethod("sessions.pin", hubtest.Refuse("不让置顶", ""))
	call[map[string]bool](t, c, "pin", map[string]string{"backend": id, "id": "s1"})
	until(t, c, changed, func() bool { return c.sidebar.headSeq() > 0 && len(c.sidebar.failed) > 0 })
	// 同一游标重复读取幂等，不破坏内部状态
	savedSeq, savedCursor := dc.state.Seq, dc.cursor
	dup1 := call[StateDelta](t, c, "state.delta", map[string]any{"since": savedSeq, "cursor": savedCursor})
	dup2 := call[StateDelta](t, c, "state.delta", map[string]any{"since": savedSeq, "cursor": savedCursor})
	if dup1.Side == nil || !strings.Contains(dup1.Side.Failed, "不让置顶") || dup2.Side == nil || dup2.Side.Failed != dup1.Side.Failed {
		t.Fatalf("side.failed 幂等读不对：dup1=%+v dup2=%+v", dup1.Side, dup2.Side)
	}
	dc.pull(t, c)
	if next := dc.pull(t, c); next.Side != nil && next.Side.Failed != "" {
		t.Fatalf("推进游标后 side.failed 还在：%q", next.Side.Failed)
	}
}

// 归档空闲运行中会话由中枢统一编排先停进程（sessions.end）再归档（sessions.archive）；取消归档不弹窗、不停进程。
func TestArchiveOrchestratesEndBeforeArchive(t *testing.T) {
	c, d, changed := newWatchedCore(t)
	id := addDevice(t, c, d, hostlink.Session{ID: "s-idle", Updated: 2})
	ref := []map[string]string{{"backend": id, "id": "s-idle"}}
	got := call[ActionReply](t, c, "archive", map[string]any{"sessions": ref, "archived": true})
	if !got.OK || got.Confirm != nil {
		t.Fatalf("空闲运行中会话归档不应弹窗：%+v", got)
	}
	seen := ""
	until(t, c, changed, func() bool {
		seen += strings.Join(d.TakeCallStrings("sessions."), "\n") + "\n"
		return strings.Contains(seen, "sessions.end ") && strings.Contains(seen, "sessions.archive ")
	})
}

// 导出：等设备答来，交回文件名和 Markdown。
func TestExport(t *testing.T) {
	c, d := newCore(t)
	d.Handle("sessions.export", hubtest.ExportReply)
	id := addDevice(t, c, d, hostlink.Session{ID: "s1", Updated: 1})
	e := call[Exported](t, c, "export", map[string]any{"sessions": []map[string]string{{"backend": id, "id": "s1"}}})
	if e.Name == "" || !strings.Contains(e.Content, "# 对话 s1") {
		t.Fatalf("导出 %+v", e)
	}
}

// 搜索：sessions 换成搜索结果，命中内容的带片段；清空后回到整个列表。
func TestSearch(t *testing.T) {
	c, d, changed := newWatchedCore(t)
	addDevice(t, c, d, hostlink.Session{ID: "s1", Title: "苹果", Updated: 2}, hostlink.Session{ID: "s2", Title: "香蕉", Updated: 1})
	d.Handle("sessions.search", func(l *hubtest.ChatLink, c hubtest.Call) (json.RawMessage, error) {
		l.PushMatch(c.Params["search"], "s2", "里面有苹果")
		return json.RawMessage(`{"scanned":1,"total":1,"matched":1,"complete":true}`), nil
	})
	call[map[string]bool](t, c, "search", map[string]string{"query": "苹果"})
	var st State
	until(t, c, changed, func() bool { st = *c.stateDelta(0, "").State; return st.Side.Search == "done" })
	if !st.Side.Searching || len(st.Sessions) != 2 || st.Sessions[1].Snippet != "里面有苹果" {
		t.Fatalf("搜索结果 %+v %+v", st.Side, st.Sessions)
	}
	call[map[string]bool](t, c, "search", map[string]string{"query": ""})
	if st = fullState(t, c); st.Side.Searching || len(st.Sessions) != 2 || st.Sessions[1].Snippet != "" {
		t.Fatalf("清空后 %+v %+v", st.Side, st.Sessions)
	}
	call[map[string]bool](t, c, "search", map[string]string{"query": "苹果"})
	until(t, c, changed, func() bool { return c.stateDelta(0, "").State.Side.Searching })
	call[map[string]bool](t, c, "search.clear", nil)
	if st = fullState(t, c); st.Side.Searching || len(st.Sessions) != 2 {
		t.Fatalf("search.clear 后 %+v %+v", st.Side, st.Sessions)
	}
}

// 核心报的忙闲：行尾标在跑、等你，后台对话列出来；调过 alerts 后开始等你、答完一轮按游标交付提醒，推进游标后不再重复。
func TestActivityAndAlerts(t *testing.T) {
	c, d := newCore(t)
	id := addDevice(t, c, d, hostlink.Session{ID: "s1", Title: "一", Updated: 2}, hostlink.Session{ID: "s2", Updated: 1})
	call[map[string]bool](t, c, "alerts", nil)
	d.PushActivity(id, map[string]hostlink.Activity{"s1": {State: "idle"}, "s2": {State: "idle"}})
	c.Do(func() {})
	dc := newDeltaClient(t, c)
	d.PushActivity(id, map[string]hostlink.Activity{"s1": {State: "waiting"}, "s2": {State: "answering", Tasks: 2}})
	c.Do(func() {})
	dc.pull(t, c)
	st := dc.state
	if st.Sessions[0].Activity != "waiting" || st.Sessions[1].Activity != "answering" || st.Sessions[1].Tasks != 2 {
		t.Fatalf("行尾 %+v", st.Sessions)
	}
	if len(st.Side.Background) != 2 || st.Side.Background[0].ID != "s1" || st.Side.Background[0].Title != "一" {
		t.Fatalf("后台对话 %+v", st.Side.Background)
	}
	if len(st.Side.Alerts) != 1 || st.Side.Alerts[0].Kind != "waiting" || st.Side.Alerts[0].ID != "s1" {
		t.Fatalf("提醒 %+v", st.Side.Alerts)
	}
	d.PushActivity(id, map[string]hostlink.Activity{"s1": {State: "idle", TurnEnd: 5}, "s2": {State: "answering", Tasks: 2}})
	c.Do(func() {})
	dc.pull(t, c)
	if len(dc.state.Side.Alerts) != 1 || dc.state.Side.Alerts[0].Kind != "finished" {
		t.Fatalf("答完一轮的提醒 %+v", dc.state.Side.Alerts)
	}
	dc.pull(t, c)
	if len(dc.state.Side.Alerts) != 0 {
		t.Fatalf("推进游标后还在 %+v", dc.state.Side.Alerts)
	}
}

// 删会话：草稿等核心删成了才清，清完存好盘才收尾；核心不让删的（正在进行）草稿留着。
func TestDeleteForgetsDraftsOfWhatIsGone(t *testing.T) {
	c, d, changed := newWatchedCore(t)
	id := addDevice(t, c, d, hostlink.Session{ID: "s1", Updated: 2}, hostlink.Session{ID: "s2", Updated: 1})
	for _, key := range []string{"s1", "s2"} {
		call[DraftsReply](t, c, "drafts.save", map[string]any{"key": key, "text": "没发的 " + key})
	}
	keys := func(list []drafts.Draft) []string {
		var out []string
		for _, r := range list {
			out = append(out, r.Key)
		}
		slices.Sort(out)
		return out
	}
	answer := make(chan struct{})
	d.Handle("sessions.delete", func(_ *hubtest.ChatLink, c hubtest.Call) (json.RawMessage, error) {
		<-answer
		if c.Str("session") == "s1" {
			return nil, hubtest.Refuse("对话正在进行，结束后再删", sessionproto.CodeActive)
		}
		return json.RawMessage(`{}`), nil
	})
	call[map[string]bool](t, c, "delete", map[string]any{"sessions": []map[string]string{{"backend": id, "id": "s1"}, {"backend": id, "id": "s2"}}})
	if got := keys(call[DraftsReply](t, c, "drafts.list", nil).Drafts); !slices.Equal(got, []string{"s1", "s2"}) {
		t.Fatalf("核心还没答，草稿已经是 %v", got)
	}
	close(answer)
	until(t, c, changed, func() bool { return len(c.sidebar.failed) > 0 })
	// 报原因排在草稿存盘之后：这时盘上已经只剩 s1 的
	var store *settings.Drafts
	c.Do(func() { store = c.drafts().Store() })
	if got := keys(store.Load()); !slices.Equal(got, []string{"s1"}) {
		t.Errorf("盘上的草稿 %v", got)
	}
	if got := keys(call[DraftsReply](t, c, "drafts.list", nil).Drafts); !slices.Equal(got, []string{"s1"}) {
		t.Errorf("草稿 %v", got)
	}
}

// 删会话通过 state.delta 回推 side.drafts_forgotten：仅包含真正删掉的会话号，且按游标只交一次。
func TestDeletePushesForgottenDraftsInDelta(t *testing.T) {
	c, d, changed := newWatchedCore(t)
	id := addDevice(t, c, d, hostlink.Session{ID: "s1", Updated: 2}, hostlink.Session{ID: "s2", Updated: 1})
	for _, key := range []string{"s1", "s2"} {
		call[DraftsReply](t, c, "drafts.save", map[string]any{"key": key, "text": "草稿 " + key})
	}
	dc := newDeltaClient(t, c)

	answer := make(chan struct{})
	d.Handle("sessions.delete", func(_ *hubtest.ChatLink, c hubtest.Call) (json.RawMessage, error) {
		<-answer
		if c.Str("session") == "s1" {
			return nil, hubtest.Refuse("对话正在进行，结束后再删", sessionproto.CodeActive)
		}
		return json.RawMessage(`{}`), nil
	})
	call[map[string]bool](t, c, "delete", map[string]any{
		"sessions": []map[string]string{{"backend": id, "id": "s1"}, {"backend": id, "id": "s2"}},
	})
	// 首轮增量已从列表移除，但核心尚未应答，不该提前推 drafts_forgotten
	first := dc.pull(t, c)
	if first.Side != nil && len(first.Side.DraftsForgotten) > 0 {
		t.Fatalf("核心尚未应答就不应推 drafts_forgotten：%v", first.Side.DraftsForgotten)
	}

	close(answer)
	var forgotten []string
	until(t, c, changed, func() bool {
		if c.Seq() == dc.state.Seq {
			return false
		}
		delta := c.stateDelta(dc.state.Seq, dc.cursor)
		dc.state = ApplyDelta(dc.state, delta)
		if delta.Cursor != "" {
			dc.cursor = delta.Cursor
		}
		if delta.Side != nil && len(delta.Side.DraftsForgotten) > 0 {
			forgotten = append(forgotten, delta.Side.DraftsForgotten...)
		}
		return len(forgotten) > 0
	})
	if !slices.Equal(forgotten, []string{"s2"}) {
		t.Fatalf("drafts_forgotten = %v, want [s2]", forgotten)
	}
	next := dc.pull(t, c)
	if next.Side != nil && len(next.Side.DraftsForgotten) > 0 {
		t.Fatalf("drafts_forgotten 推进游标后不应重复：%v", next.Side.DraftsForgotten)
	}
}

func TestMobileSearchOpenAndOpsBeyondLimit(t *testing.T) {
	c, d, changed := newWatchedCore(t)
	c.Do(func() { c.hub.SearchDelay = 0 })
	id := addDevice(t, c, d, hostlink.Session{ID: "top-1", Title: "recent", Updated: 20})
	older := hostlink.Session{ID: "old-agy", File: "/tmp/agy/transcript.jsonl", Cwd: "/w/agy", Title: "Old Agy", Harness: "agy", Updated: 5, Replied: 5}
	d.Handle("sessions.search", func(l *hubtest.ChatLink, c hubtest.Call) (json.RawMessage, error) {
		l.PushMatchItem(c.Params["search"], "old-agy", "old agy snippet", &older)
		return json.RawMessage(`{"scanned":1,"total":1,"matched":1,"complete":true}`), nil
	})
	d.Handle("sessions.rename", hubtest.RenameReply)
	d.Handle("sessions.export", hubtest.ExportReply)

	call[map[string]bool](t, c, "search", map[string]string{"query": "old agy"})
	var st State
	until(t, c, changed, func() bool {
		st = *c.stateDelta(0, "").State
		return st.Side.Search == "done" && len(st.Sessions) == 1
	})
	if st.Sessions[0].ID != "old-agy" || st.Sessions[0].Harness != "agy" {
		t.Fatalf("search state sessions = %+v", st.Sessions)
	}

	// 只传 {backend, id} 打开不在 Sessions() 里的旧会话，c.session 仍能查出 Harness="agy"
	call[OpenReply](t, c, "open", map[string]string{"backend": id, "id": "old-agy"})
	fg := fullState(t, c).ForegroundChat()
	if fg == nil || fg.Session != "old-agy" || fg.Harness != "agy" {
		t.Fatalf("opened chat = %+v", fg)
	}

	ref := map[string]string{"backend": id, "id": "old-agy"}
	refs := map[string]any{"sessions": []map[string]string{ref}}
	call[map[string]bool](t, c, "rename", map[string]string{"backend": id, "id": "old-agy", "title": "Renamed Old Agy"})
	call[map[string]bool](t, c, "pin", ref)
	call[map[string]bool](t, c, "archive", map[string]any{"sessions": []map[string]string{ref}, "archived": true})
	exp := call[Exported](t, c, "export", refs)
	if !strings.Contains(exp.Content, "对话 old-agy") {
		t.Fatalf("export = %+v", exp)
	}
	st = fullState(t, c)
	if len(st.Sessions) != 1 || st.Sessions[0].Title != "Renamed Old Agy" || !st.Sessions[0].Pinned || !st.Sessions[0].Archived {
		t.Fatalf("patched mobile search hit = %+v", st.Sessions)
	}

	call[map[string]bool](t, c, "delete", refs)
	st = fullState(t, c)
	if len(st.Sessions) != 0 {
		t.Fatalf("deleted hit still visible = %+v", st.Sessions)
	}
}

// 设备断开或界面退到后台时中枢丢掉这台的忙闲：会话条数没变，state.delta 也要重发会话列表，行尾不留「回答中」「等你」。
func TestDroppedActivityResendsSessions(t *testing.T) {
	for _, tc := range []struct {
		name string
		drop func(t *testing.T, c *Core, id string)
	}{
		{"断开设备", func(t *testing.T, c *Core, id string) {
			call[map[string]any](t, c, "connect", map[string]any{"id": id, "on": false})
		}},
		{"退到后台", func(t *testing.T, c *Core, _ string) {
			call[map[string]any](t, c, "away", map[string]any{"away": true})
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c, d := newCore(t)
			id := addDevice(t, c, d, hostlink.Session{ID: "s1", Updated: 2}, hostlink.Session{ID: "s2", Updated: 1})
			d.PushActivity(id, map[string]hostlink.Activity{"s1": {State: "waiting"}, "s2": {State: "answering"}})
			c.Do(func() {})
			dc := newDeltaClient(t, c)
			if dc.state.Sessions[0].Activity != "waiting" || dc.state.Sessions[1].Activity != "answering" || len(dc.state.Side.Background) != 2 {
				t.Fatalf("行尾 %+v，后台对话 %+v", dc.state.Sessions, dc.state.Side.Background)
			}
			tc.drop(t, c, id)
			got := dc.pull(t, c)
			if got.Sessions == nil {
				t.Fatalf("丢了忙闲没重发会话列表：%+v", got)
			}
			for _, s := range dc.state.Sessions {
				if s.Activity != "" {
					t.Fatalf("行尾还留着忙闲：%+v", dc.state.Sessions)
				}
			}
			if len(dc.state.Side.Background) != 0 {
				t.Fatalf("后台对话还列着：%+v", dc.state.Side.Background)
			}
		})
	}
}
