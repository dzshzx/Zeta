package mobile

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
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
	call[map[string]bool](t, c, "move", map[string]any{"backend": id, "id": "s2", "target": one, "target_pinned": false, "below": true})
	dc := newDeltaClient(t, c)
	if len(dc.state.Sessions) != 2 || dc.state.Sessions[1].ID != "s2" {
		t.Fatalf("挪到下面后推来的列表顺序不对：%+v", dc.state.Sessions)
	}
	if delta := dc.pull(t, c); delta.Sessions != nil {
		t.Fatalf("Sessions 无变化不应在 state.delta 中重推：%+v", delta.Sessions)
	}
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

func TestEndAndFailure(t *testing.T) {
	c, d, changed := newWatchedCore(t)
	id := addDevice(t, c, d, hostlink.Session{ID: "s1", Updated: 2}, hostlink.Session{ID: "s2", External: true, Updated: 1})
	dc := newDeltaClient(t, c)
	both := []map[string]string{{"backend": id, "id": "s1"}, {"backend": id, "id": "s2"}}

	ask := call[ActionReply](t, c, "end", map[string]any{"sessions": both})
	if ask.OK || ask.Confirm == nil || !strings.Contains(ask.Confirm.Title, "2") || ask.Confirm.Summary == "" || ask.Confirm.Button == "" {
		t.Fatalf("含外部占用的 end 应返回确认：%+v", ask)
	}
	if got := d.TakeCallStrings("sessions."); len(got) != 0 {
		t.Fatalf("未确认前不应发核心请求：%v", got)
	}

	askArchive := call[ActionReply](t, c, "archive", map[string]any{"sessions": both, "archived": true})
	if askArchive.OK || askArchive.Confirm == nil || !strings.Contains(askArchive.Confirm.Title, "2") || askArchive.Confirm.Button == "" {
		t.Fatalf("含外部占用的 archive 应返回确认：%+v", askArchive)
	}
	if got := d.TakeCallStrings("sessions."); len(got) != 0 {
		t.Fatalf("归档未确认前不应发核心请求：%v", got)
	}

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

func TestExport(t *testing.T) {
	c, d := newCore(t)
	d.Handle("sessions.export", hubtest.ExportReply)
	id := addDevice(t, c, d, hostlink.Session{ID: "s1", Updated: 1})
	e := call[Exported](t, c, "export", map[string]any{"sessions": []map[string]string{{"backend": id, "id": "s1"}}})
	if e.Name == "" || !strings.Contains(e.Content, "# 对话 s1") {
		t.Fatalf("导出 %+v", e)
	}
}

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

func TestActivity(t *testing.T) {
	c, d := newCore(t)
	id := addDevice(t, c, d, hostlink.Session{ID: "s1", Title: "一", Updated: 2}, hostlink.Session{ID: "s2", Updated: 1})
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
}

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
	var store *settings.Drafts
	c.Do(func() { store = c.drafts().Store() })
	if got := keys(store.Load()); !slices.Equal(got, []string{"s1"}) {
		t.Errorf("盘上的草稿 %v", got)
	}
	if got := keys(call[DraftsReply](t, c, "drafts.list", nil).Drafts); !slices.Equal(got, []string{"s1"}) {
		t.Errorf("草稿 %v", got)
	}
}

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

func TestLookupAnyParallelCancelsSlowHost(t *testing.T) {
	c, d := newCore(t)
	d.OnChat = func(l *hubtest.ChatLink) { l.Connect() }

	p1 := call[Probed](t, c, "probe", map[string]string{"target": "me@slow"})
	call[AddReply](t, c, "add", map[string]string{"token": p1.Token})
	p2 := call[Probed](t, c, "probe", map[string]string{"target": "me@fast"})
	call[AddReply](t, c, "add", map[string]string{"token": p2.Token})
	devs := fullState(t, c).Devices
	if len(devs) != 2 {
		t.Fatalf("want 2 devices, got %+v", devs)
	}
	slowID, fastID := devs[0].ID, devs[1].ID

	slowStarted := make(chan struct{})
	slowCanceled := make(chan struct{})
	d.Handle("sessions.lookup", func(l *hubtest.ChatLink, req hubtest.Call) (json.RawMessage, error) {
		if l.Host == slowID {
			close(slowStarted)
			<-req.Ctx.Done()
			close(slowCanceled)
			return nil, req.Ctx.Err()
		}
		if l.Host == fastID {
			<-slowStarted
			return json.RawMessage(`[{"id":"s-target","file":"/home/fast/s-target.jsonl","cwd":"/w","title":"快速命中","preview_code":"previewImage","live":true,"harness":"claude"}]`), nil
		}
		return json.RawMessage(`[]`), nil
	})

	got := call[LookupAnyReply](t, c, "sessions.lookup_any", map[string]string{
		"id":                "s-target",
		"preferred_backend": slowID,
	})
	if !got.Found || got.Session == nil || got.Session.Backend != fastID || got.Session.ID != "s-target" || got.Session.Title != "快速命中" || got.Session.PreviewCode != "previewImage" {
		t.Fatalf("lookup_any = %+v, want fastID=%s s-target previewImage", got, fastID)
	}
	select {
	case <-slowCanceled:
	case <-time.After(2 * time.Second):
		t.Fatal("fast host hit should cancel slow host lookup immediately")
	}
	// 被取消的慢主机不应被误判死连接拆掉（不额外重开连接）
	c.Do(func() {})
	if opened := d.Opened(slowID); opened != 1 {
		t.Fatalf("canceled slow host lookup should not drop/reopen connection: opened=%d", opened)
	}
}

func TestBrokenSettingsMarksDevicesDegraded(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "zeta.json"), []byte("{corrupt"), 0o644); err != nil {
		t.Fatal(err)
	}
	s, err := settings.Load(dir)
	if err == nil {
		t.Fatal("expected broken settings error")
	}
	d := hubtest.NewDevices()
	d.OnChat = func(l *hubtest.ChatLink) { l.Connect() }
	c := New(s, testPorts(d), nil)
	c.Do(c.hub.Start)
	t.Cleanup(c.Close)

	dc := newDeltaClient(t, c)
	if !dc.state.DevicesDegraded || len(dc.state.Devices) != 0 {
		t.Fatalf("broken settings full state should mark devices_degraded=true: %+v", dc.state)
	}

	p := call[Probed](t, c, "probe", map[string]string{"target": "me@recovered"})
	call[AddReply](t, c, "add", map[string]string{"token": p.Token})
	dc.pull(t, c)
	if dc.state.DevicesDegraded || len(dc.state.Devices) != 1 {
		t.Fatalf("adding host should clear devices_degraded: degraded=%v devices=%d", dc.state.DevicesDegraded, len(dc.state.Devices))
	}
}

func TestLookupAnyRemoteSharedSetsCanEndFalse(t *testing.T) {
	c, d := newCore(t)
	d.OnChat = func(l *hubtest.ChatLink) { l.Connect() }

	p := call[Probed](t, c, "probe", map[string]string{"target": "me@box"})
	call[AddReply](t, c, "add", map[string]string{"token": p.Token})
	devID := fullState(t, c).Devices[0].ID

	d.Handle("sessions.lookup", func(l *hubtest.ChatLink, req hubtest.Call) (json.RawMessage, error) {
		return json.RawMessage(`[{"id":"s-remote-shared","file":"/home/box/s.jsonl","cwd":"/w","title":"共享对话","live":true,"external":true,"shared":true,"shared_note_code":"occupancySharedCodex","harness":"codex"}]`), nil
	})

	got := call[LookupAnyReply](t, c, "sessions.lookup_any", map[string]string{
		"id":                "s-remote-shared",
		"preferred_backend": devID,
	})
	if !got.Found || got.Session == nil {
		t.Fatalf("lookup_any 未命中：%+v", got)
	}
	if got.Session.CanEnd {
		t.Fatalf("远端共享服务占用的会话 CanEnd 应为 false：%+v", got.Session)
	}
}

func TestConvStateSharedBlockedPushesSessionDelta(t *testing.T) {
	c, d, changed, devID := setupDeltaCore(t)

	d.Push(devID, hostlink.SessionsUpdate{
		Full:   true,
		Upsert: []hostlink.Session{{Backend: devID, ID: "s-1", Title: "对话一"}},
	})
	c.Do(func() {})
	call[OpenReply](t, c, "open", map[string]string{"backend": devID, "id": "s-1"})
	until(t, c, changed, func() bool { ch := c.hub.Conv(c.hub.ForegroundID()); return ch != nil && !ch.Opening })

	dc := newDeltaClient(t, c)
	if len(dc.state.Sessions) != 1 || !dc.state.Sessions[0].CanEnd {
		t.Fatalf("初始 CanEnd 应为 true：%+v", dc.state.Sessions)
	}

	link := d.Chat(devID)
	link.Push(`{"type":"conv.state","conv":"w1","session":"s-1","process":false,"blocked":true,"occupant":{"shared":true,"shared_note_code":"occupancySharedAgy"}}`)
	c.Do(func() {})
	deltaShared := dc.pull(t, c)
	if deltaShared.Sessions == nil || len(*deltaShared.Sessions) != 1 || (*deltaShared.Sessions)[0].CanEnd {
		t.Fatalf("conv.state 切入共享占用后 state.delta 应下发 CanEnd=false：%+v", deltaShared.Sessions)
	}

	link.Push(`{"type":"conv.state","conv":"w1","session":"s-1","process":true,"blocked":false}`)
	c.Do(func() {})
	deltaOwned := dc.pull(t, c)
	if deltaOwned.Sessions == nil || len(*deltaOwned.Sessions) != 1 || !(*deltaOwned.Sessions)[0].CanEnd {
		t.Fatalf("conv.state 解除共享占用后 state.delta 应下发 CanEnd=true：%+v", deltaOwned.Sessions)
	}
}

func TestLookupSingleBackendProjectionAndErrors(t *testing.T) {
	c, d := newCore(t)
	d.OnChat = func(l *hubtest.ChatLink) { l.Connect() }

	p := call[Probed](t, c, "probe", map[string]string{"target": "me@box"})
	call[AddReply](t, c, "add", map[string]string{"token": p.Token})
	devID := fullState(t, c).Devices[0].ID

	// 1. 命中本地缓存时直接返回中枢投影（不发远端 sessions.lookup）
	remoteCalls := 0
	d.Handle("sessions.lookup", func(l *hubtest.ChatLink, req hubtest.Call) (json.RawMessage, error) {
		remoteCalls++
		rawParams, _ := json.Marshal(req.Params)
		var params struct {
			Sessions []string `json:"sessions"`
		}
		_ = json.Unmarshal(rawParams, &params)
		var out []map[string]any
		for _, id := range params.Sessions {
			switch id {
			case "s-shared":
				out = append(out, map[string]any{
					"id": "s-shared", "file": "/home/box/s-shared.jsonl", "cwd": "/w", "title": "共享",
					"live": true, "external": true, "shared": true, "shared_note_code": "occupancySharedCodex", "harness": "codex",
				})
			case "s-boom":
				return nil, errors.New("rpc boom")
			}
		}
		if out == nil {
			return json.RawMessage(`[]`), nil
		}
		b, _ := json.Marshal(out)
		return b, nil
	})
	d.Push(devID, hostlink.SessionsUpdate{
		Full:   true,
		Upsert: []hostlink.Session{{Backend: devID, ID: "s-cached", File: "/home/box/s-cached.jsonl", Cwd: "/w", Title: "已缓存", Harness: "claude"}},
	})
	c.Do(func() {})

	gotCached := call[LookupSessionsReply](t, c, "sessions.lookup", map[string]any{"backend": devID, "ids": []string{"s-cached"}})
	if len(gotCached.Sessions) != 1 || !gotCached.Sessions[0].CanEnd || gotCached.Sessions[0].SessionLink == "" {
		t.Fatalf("缓存命中投影不对：%+v", gotCached)
	}
	if remoteCalls != 0 {
		t.Fatalf("缓存命中不应发起远端 sessions.lookup：calls=%d", remoteCalls)
	}

	// 2. 混合批量：缓存命中 + 远端回查（共享占用须投影为 CanEnd=false）+ 不存在项，保持请求顺序
	gotMix := call[LookupSessionsReply](t, c, "sessions.lookup", map[string]any{
		"backend": devID,
		"ids":     []string{"s-shared", "s-missing", "s-cached"},
	})
	if len(gotMix.Sessions) != 2 || gotMix.Sessions[0].ID != "s-shared" || gotMix.Sessions[0].CanEnd || gotMix.Sessions[0].SessionLink == "" ||
		gotMix.Sessions[1].ID != "s-cached" || !gotMix.Sessions[1].CanEnd {
		t.Fatalf("混合批量投影不对：%+v", gotMix)
	}

	// 3. 远端明确不存在时返回空列表且无报错
	gotMissing := call[LookupSessionsReply](t, c, "sessions.lookup", map[string]any{"backend": devID, "ids": []string{"s-missing"}})
	if len(gotMissing.Sessions) != 0 {
		t.Fatalf("不存在时应返回空列表：%+v", gotMissing)
	}

	// 4. 远端查询失败或主机不可用时返回错误（不能伪装为空列表）
	if why := failure(c, "sessions.lookup", string(mustJSON(map[string]any{"backend": devID, "ids": []string{"s-boom"}}))); why == "" {
		t.Fatal("远端 RPC 失败时 sessions.lookup 必须返回错误")
	}
	if why := failure(c, "sessions.lookup", string(mustJSON(map[string]any{"backend": "r-unknown", "ids": []string{"s-1"}}))); why == "" {
		t.Fatal("未知主机时 sessions.lookup 必须返回错误")
	}
}
