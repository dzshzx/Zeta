package main

import (
	"encoding/binary"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/dzshzx/Zeta/helper/agystore"
	"github.com/dzshzx/Zeta/helper/internal/fsutil"
	"github.com/dzshzx/Zeta/helper/internal/harness"
	"github.com/dzshzx/Zeta/helper/internal/sessions"
	"github.com/dzshzx/Zeta/helper/tests/contract/fakeagy"
)

func startSessions(t *testing.T, e *env) *serveClient {
	t.Helper()
	inProcessCore(t, e, fastWatch)
	return startServe(t, e, testIdle)
}

func upserted(id string, want func(obj) bool) func(obj) bool {
	return func(m obj) bool {
		for _, it := range asList(m["upsert"]) {
			if item := asObj(it); item["id"] == id && want(item) {
				return true
			}
		}
		return false
	}
}

func TestSessionsRenameAndExportUseValidCopy(t *testing.T) {
	e := testEnv(t)
	good := writeSession(t, e, sessionA, "旧副本里的正文")
	age(t, good, time.Hour)
	incomplete := filepath.Join(e.Home, ".codex", "sessions", "2026", "12", "02", "rollout-2026-12-02T08-00-00-"+sessionA+".jsonl")
	writeFile(t, incomplete, "{}\n")
	c := startSessions(t, e)
	c.ok("sessions.rename", `"session":"`+sessionA+`","title":"有效标题"`)
	got := asObj(c.ok("sessions.export", `"session":"`+sessionA+`"`))
	if got["title"] != "有效标题" || !strings.Contains(asString(got["markdown"]), "旧副本里的正文") {
		t.Fatalf("改名和导出没有使用同一份有效副本 %v", got)
	}
}

func TestSessionsMethodsThroughServe(t *testing.T) {
	e := testEnv(t)
	a := writeSession(t, e, sessionA, "说说天气")
	age(t, a, time.Hour)
	writeSession(t, e, sessionB, "另一个话题")
	c := startSessions(t, e)
	c.ok("sessions.watch", "")
	c.nextWhere("zeta_sessions", func(m obj) bool { return m["full"] == true })

	if got := c.ok("sessions.rename", `"session":"`+sessionA+`","title":"  天气\t预报 "`); asObj(got)["title"] != "天气 预报" {
		t.Fatalf("改名：%v", got)
	}
	c.nextWhere("zeta_sessions", upserted(sessionA, func(it obj) bool { return it["title"] == "天气 预报" }))

	if got := c.ok("sessions.archive", `"session":"`+sessionA+`","archived":true`); asObj(got)["archived"] != true {
		t.Fatalf("归档：%v", got)
	}
	c.nextWhere("zeta_sessions", upserted(sessionA, func(it obj) bool { return it["archived"] == true }))

	got := asList(c.ok("sessions.lookup", `"sessions":["`+sessionA+`","cccccccc-0000-0000-0000-000000000003"]`))
	if len(got) != 1 {
		t.Fatalf("查：%v", got)
	}
	item := asObj(got[0])
	listed := sessions.LookupSessions(e, []string{sessionA})[0]
	if fsutil.CompactJSON(item) != fsutil.CompactJSON(roundTrip(t, listed)) || item["archived"] != true || item["title"] != "天气 预报" {
		t.Fatalf("查到的 %v，列表里的 %v", item, listed)
	}
	c.ok("sessions.archive", `"session":"`+sessionA+`","archived":false`)
	c.nextWhere("zeta_sessions", upserted(sessionA, func(it obj) bool { return it["archived"] == false }))

	exported := asObj(c.ok("sessions.export", `"session":"`+sessionA+`"`))
	if !strings.HasPrefix(asString(exported["markdown"]), "# 天气 预报\n\n## 用户\n\n说说天气") || exported["title"] != "天气 预报" ||
		!strings.HasPrefix(asString(exported["file_name"]), "Zeta-天气 预报-") || !strings.HasSuffix(asString(exported["file_name"]), ".md") {
		t.Fatalf("导出：%v", exported)
	}

	result := asObj(c.ok("sessions.search", `"query":"话题"`))
	if result["matches"] != nil || num(t, result["matched"]) != 1 ||
		num(t, result["scanned"]) != 2 || num(t, result["total"]) != 2 || result["complete"] != true {
		t.Fatalf("搜索：%v", result)
	}
	if m := c.stashed("sessions.match"); len(m) != 1 || m[0]["id"] != sessionB || m[0]["role"] != "user" || fmt.Sprint(m[0]["search"]) != fmt.Sprint(c.seq) {
		t.Fatalf("搜索的推送：%v", m)
	}

	deleted := asObj(c.ok("sessions.delete", `"session":"`+sessionA+`"`))
	if d := asList(deleted["deleted"]); len(d) != 1 || asObj(d[0])["file"] != a {
		t.Fatalf("删除：%v", deleted)
	}
	if lexists(a) {
		t.Fatal("记录还在")
	}
	c.nextWhere("zeta_sessions", func(m obj) bool { return slices.Contains(strs(m["remove"]), sessionA) })

	for _, method := range []string{"sessions.rename", "sessions.export"} {
		if r := c.call(method, `"session":"`+sessionA+`","title":"x"`); r["ok"] != false || r["code"] != "no_session" {
			t.Fatalf("%s 删掉的会话：%v", method, r)
		}
	}
	if again := asObj(c.ok("sessions.delete", `"session":"`+sessionA+`"`)); len(asList(again["deleted"])) != 0 {
		t.Fatalf("再删：%v", again)
	}
}

func roundTrip(t *testing.T, v any) obj {
	t.Helper()
	data, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	m, ok := fsutil.ParseObject(data)
	if !ok {
		t.Fatalf("not an object: %s", data)
	}
	return m
}

func TestSessionsMethodsRejectBadParams(t *testing.T) {
	e := testEnv(t)
	c := startSessions(t, e)
	for _, req := range [][2]string{
		{"sessions.rename", `"session":"../x","title":"t"`},
		{"sessions.delete", ``},
		{"sessions.lookup", `"sessions":["ok","../x"]`},
		{"sessions.search", `"query":"  "`},
		{"sessions.image", `"ref":"0.0"`},
		{"sessions.nope", `"session":"` + sessionA + `"`},
		{"sessions.rename", `"session":1`},
	} {
		if r := c.call(req[0], req[1]); r["ok"] != false || r["code"] != nil {
			t.Fatalf("%s %s：%v", req[0], req[1], r)
		}
	}
	writeSession(t, e, sessionA, "一")
	if r := c.call("sessions.rename", `"session":"`+sessionA+`","title":" \t "`); r["ok"] != false {
		t.Fatalf("空标题：%v", r)
	}
}

func TestSessionsImageReadsTheRecord(t *testing.T) {
	e := testEnv(t)
	path := codexPath(e, sessionA)
	writeLines(t, path,
		`{"timestamp":"2026-12-01T08:00:00Z","type":"response_item","payload":{"type":"message","role":"user","content":[{"type":"input_text","text":"看图"},{"type":"input_image","image_url":"data:image/png;base64,aGk="}]}}`)
	outside := t.TempDir() + "/x.jsonl"
	writeFile(t, outside, "{}\n")
	c := startSessions(t, e)
	img := asObj(c.ok("sessions.image", `"file":`+quote(path)+`,"ref":"0.0"`))
	if img["media_type"] != "image/png" || img["data"] != "aGk=" {
		t.Fatalf("图：%v", img)
	}
	if r := c.call("sessions.image", `"file":`+quote(path)+`,"ref":"0.1"`); r["ok"] != false || r["code"] != nil {
		t.Fatalf("越界索引：%v", r)
	}
	if r := c.call("sessions.image", `"file":`+quote(outside)+`,"ref":"0.0"`); r["ok"] != false || r["code"] != nil {
		t.Fatalf("记录目录外的文件：%v", r)
	}
	if r := c.call("sessions.image", `"file":`+quote(codexPath(e, "cccccccc-0000-0000-0000-000000000099"))+`,"ref":"0.0"`); r["code"] != "no_session" {
		t.Fatalf("记录不在：%v", r)
	}
}

func TestSessionsHandoff(t *testing.T) {
	e := testEnv(t)
	_, done := agyTerminal(t, e, handoffID, "idle", false)
	c := startSessions(t, e)
	if occ := e.Occupancy(handoffID); occ.Status == nil || *occ.Status != "idle" || !occ.HandsOver {
		t.Fatalf("占用：%+v", occ)
	}
	if handed := asObj(c.ok("sessions.handoff", `"session":"`+handoffID+`"`)); handed["handed"] != true || !exited(done) {
		t.Fatalf("接管：%v", handed)
	}
	if occ := e.Occupancy(handoffID); occ.Status != nil {
		t.Fatalf("接过来以后还有人占着：%+v", occ)
	}
}

func silentRecord(t *testing.T, path string) func(uint32, string) {
	t.Helper()
	if err := syscall.Mkfifo(path, 0600); err != nil {
		t.Fatal(err)
	}
	holder, err := os.OpenFile(path, os.O_RDWR|syscall.O_NONBLOCK, 0)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = holder.Close() })
	fd, err := syscall.InotifyInit1(syscall.IN_NONBLOCK | syscall.IN_CLOEXEC)
	if err != nil {
		t.Fatal(err)
	}
	watcher := os.NewFile(uintptr(fd), "record")
	if _, err := syscall.InotifyAddWatch(fd, path, syscall.IN_OPEN|syscall.IN_CLOSE_NOWRITE); err != nil {
		_ = watcher.Close()
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = watcher.Close() })
	return func(want uint32, what string) {
		t.Helper()
		if err := watcher.SetReadDeadline(time.Now().Add(5 * time.Second)); err != nil {
			t.Fatal(err)
		}
		var event [syscall.SizeofInotifyEvent]byte
		if _, err := watcher.Read(event[:]); err != nil {
			t.Fatalf("没等到%s：%v", what, err)
		}
		if got := binary.NativeEndian.Uint32(event[4:]); got != want {
			t.Fatalf("%s，收到事件 %#x，期望 %#x", what, got, want)
		}
	}
}

func TestSessionsSearchReleasesMarkPipeOnDisconnect(t *testing.T) {
	e := testEnv(t)
	c := startSessions(t, e)
	if err := os.MkdirAll(fsutil.DirName(e.Order), 0700); err != nil {
		t.Fatal(err)
	}
	expect := silentRecord(t, e.Order)
	c.send(`{"id":"order","method":"sessions.search","query":"天气"}`)
	expect(syscall.IN_OPEN, "搜索检查排序文件")
	if err := c.in.Close(); err != nil {
		t.Fatal(err)
	}
	expect(syscall.IN_CLOSE_NOWRITE, "搜索跳过非常规排序文件")
}

func watchFile(t *testing.T, path string) func(uint32, string) {
	t.Helper()
	fd, err := syscall.InotifyInit1(syscall.IN_NONBLOCK | syscall.IN_CLOEXEC)
	if err != nil {
		t.Fatal(err)
	}
	watcher := os.NewFile(uintptr(fd), "record")
	if _, err := syscall.InotifyAddWatch(fd, path, syscall.IN_OPEN|syscall.IN_CLOSE_NOWRITE); err != nil {
		_ = watcher.Close()
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = watcher.Close() })
	return func(want uint32, what string) {
		t.Helper()
		if err := watcher.SetReadDeadline(time.Now().Add(5 * time.Second)); err != nil {
			t.Fatal(err)
		}
		var event [syscall.SizeofInotifyEvent]byte
		if _, err := watcher.Read(event[:]); err != nil {
			t.Fatalf("没等到%s：%v", what, err)
		}
		if got := binary.NativeEndian.Uint32(event[4:]); got != want {
			t.Fatalf("%s，收到事件 %#x，期望 %#x", what, got, want)
		}
	}
}

func TestSessionsSearchCancels(t *testing.T) {
	e := testEnv(t)
	e.SearchTime, e.SearchLimit = time.Minute, 1
	// 命中的那份排在慢记录前面；慢记录为真实常规文件（SearchTranscript 拒绝 FIFO），行数足够多以便被新搜索和断连可靠取消。
	age(t, writeSession(t, e, sessionB, "说说天气"), -time.Hour)
	slowPath := agyPath(e, sessionA)
	const line = `{"step_index":0,"source":"MODEL","type":"PLANNER_RESPONSE","status":"DONE","content":"这是一段不包含目标关键词的填充文本"}` + "\n"
	writeFile(t, slowPath, strings.Repeat(line, 40000))
	// 先把位置文件初始化，避免首次 workingSet 读取 slowPath 触发 IN_OPEN。
	_ = sessions.Snapshot(e)
	c := startSessions(t, e)
	expect := watchFile(t, slowPath)

	c.send(`{"id":"old","method":"sessions.search","query":"找不到的词"}`)
	expect(syscall.IN_OPEN, "搜索读到那份记录")
	if r := asObj(c.ok("sessions.search", `"query":"天气"`)); num(t, r["matched"]) != 1 {
		t.Fatalf("新的搜索：%v", r)
	}
	old := c.nextWhere("zeta_reply", func(m obj) bool { return m["id"] == "old" })
	if r := asObj(old["result"]); old["ok"] != true || r["complete"] != false || num(t, r["scanned"]) != 2 {
		t.Fatalf("被新的搜索取消的那次：%v", old)
	}
	expect(syscall.IN_CLOSE_NOWRITE, "被取消的搜索放开记录")

	c.send(`{"id":"gone","method":"sessions.search","query":"找不到的词"}`)
	expect(syscall.IN_OPEN, "又一次搜索读到那份记录")
	if err := c.in.Close(); err != nil {
		t.Fatal(err)
	}
	expect(syscall.IN_CLOSE_NOWRITE, "客户端断开后搜索放开记录")
}

func TestSessionsMethodsReachOpenConversation(t *testing.T) {
	e, _ := coreEnv(t, "zeta-dev")
	fakeAgyIn(t, e, []fakeagy.Turn{{Steps: []fakeagy.Step{{Text: "好"}}}})
	c := startServe(t, e, testIdle)
	c.ok("conv.open", `"conv":"a","harness":"agy","cwd":`+quote(e.Home))
	c.ok("conv.send", `"conv":"a","text":"你好"`)
	state := c.nextWhere("conv.state", func(m obj) bool { return asString(m["session"]) != "" })
	session := asString(state["session"])
	c.nextWhere("conv.turn", func(m obj) bool { return m["phase"] == "finished" })
	// 假 agy 不写会话记录，这里摆一份
	record := writeSession(t, e, session, "你好")

	if got := asObj(c.ok("sessions.rename", `"session":`+quote(session)+`,"title":"新 名字"`)); got["title"] != "新 名字" {
		t.Fatalf("改名：%v", got)
	}
	c.nextWhere("conv.state", func(m obj) bool { return m["title"] == "新 名字" })

	deleted := asObj(c.ok("sessions.delete", `"session":`+quote(session)))
	if d := asList(deleted["deleted"]); len(d) != 1 || asObj(d[0])["file"] != record || lexists(record) {
		t.Fatalf("删除：%v", deleted)
	}
	c.nextWhere("conv.state", func(m obj) bool { return m["process"] == false })
}

func TestSessionsWritesPushAtOnce(t *testing.T) {
	e := testEnv(t)
	writeSession(t, e, sessionA, "一")
	writeSession(t, e, sessionB, "二")
	// 防抖长得等不到：推来的只能是写操作马上推的
	inProcessCore(t, e, sessions.WatchOptions{Debounce: time.Hour, Poll: time.Hour})
	a, b := startServe(t, e, testIdle), startServe(t, e, testIdle)
	views := map[*serveClient]map[string]obj{a: {}, b: {}}
	follow := func(c *serveClient, want func(map[string]obj) bool) {
		t.Helper()
		c.nextWhere("zeta_sessions", func(m obj) bool {
			applyPush(views[c], m)
			return want(views[c])
		})
	}
	both := func(want func(map[string]obj) bool) {
		t.Helper()
		follow(a, want)
		follow(b, want)
	}
	field := func(key string, value any) func(map[string]obj) bool {
		return func(v map[string]obj) bool { return v[sessionA] != nil && v[sessionA][key] == value }
	}
	for _, c := range []*serveClient{a, b} {
		c.ok("sessions.watch", "")
		follow(c, func(v map[string]obj) bool { return len(v) == 2 })
	}

	a.ok("sessions.pin", `"session":"`+sessionA+`","pinned":true`)
	views[a][sessionA]["pinned"] = true
	b.ok("sessions.pin", `"session":"`+sessionA+`","pinned":false`)
	views[b][sessionA]["pinned"] = false
	both(field("pinned", false))

	a.ok("sessions.order", `"session":"`+sessionA+`","rank":12.5`)
	both(func(v map[string]obj) bool { return v[sessionA] != nil && fmt.Sprint(v[sessionA]["rank"]) == "12.5" })
	if r := a.call("sessions.order", `"session":"`+sessionA+`"`); r["ok"] == true {
		t.Errorf("sessions.order without rank: %v", r)
	}

	b.ok("sessions.rename", `"session":"`+sessionA+`","title":"新名字"`)
	both(field("title", "新名字"))
	a.ok("sessions.archive", `"session":"`+sessionA+`","archived":true`)
	both(field("archived", true))

	fresh := map[string]obj{}
	c := startServe(t, e, testIdle)
	c.ok("sessions.watch", "")
	applyPush(fresh, c.nextWhere("zeta_sessions", func(m obj) bool { return m["full"] == true }))
	for _, v := range []map[string]obj{views[a], views[b]} {
		if fsutil.CompactJSON(v) != fsutil.CompactJSON(fresh) {
			t.Fatalf("客户端的列表 %v，核心的 %v", v, fresh)
		}
	}

	b.ok("sessions.delete", `"session":"`+sessionA+`"`)
	both(func(v map[string]obj) bool { return v[sessionA] == nil })
}

func applyPush(view map[string]obj, m obj) {
	if m["full"] == true {
		clear(view)
	}
	for _, it := range asList(m["upsert"]) {
		item := asObj(it)
		view[asString(item["id"])] = item
	}
	for _, id := range strs(m["remove"]) {
		delete(view, id)
	}
}

func TestSessionsEndEndsTheOpenConversation(t *testing.T) {
	e, _ := coreEnv(t, "zeta-dev")
	fakeAgyIn(t, e, []fakeagy.Turn{{Steps: []fakeagy.Step{{Text: "好"}}}})
	c := startServe(t, e, testIdle)
	c.ok("conv.open", `"conv":"a","harness":"agy","cwd":`+quote(e.Home))
	c.ok("conv.send", `"conv":"a","text":"你好"`)
	state := c.nextWhere("conv.state", func(m obj) bool { return asString(m["session"]) != "" })
	session := asString(state["session"])
	c.nextWhere("conv.turn", func(m obj) bool { return m["phase"] == "finished" })
	writeSession(t, e, session, "你好")

	if got := asObj(c.ok("sessions.end", `"session":`+quote(session))); num(t, got["ended"]) != 1 {
		t.Fatalf("结束：%v", got)
	}
	c.nextWhere("conv.state", func(m obj) bool { return m["process"] == false })
	if got := asObj(c.ok("sessions.end", `"session":`+quote(session))); num(t, got["ended"]) != 0 {
		t.Fatalf("再结束：%v", got)
	}
}

func TestSessionsDeleteEndsAnOwnHostedProcess(t *testing.T) {
	e := testEnv(t)
	_, _, done := hosted(t, e, e.Name, handoffID, turnDone...)
	record := writeSession(t, e, handoffID, "删掉")
	c := startSessions(t, e)
	c.ok("sessions.delete", `"session":"`+handoffID+`"`)
	if !exited(done) {
		t.Fatal("删了会话，本包托管、跑着它的进程还在")
	}
	if lexists(record) {
		t.Fatal("记录没删")
	}
}

func TestSessionsEndEndsAnOwnHostedProcess(t *testing.T) {
	e := testEnv(t)
	_, _, done := hosted(t, e, e.Name, handoffID, turnDone...)
	_, _, otherDone := hosted(t, e, "zeta-dev", handoffID, turnDone...)
	c := startSessions(t, e)
	if got := asObj(c.ok("sessions.end", `"session":"`+handoffID+`"`)); num(t, got["ended"]) != 1 || !exited(done) {
		t.Fatalf("结束：%v", got)
	}
	if !stillUp(otherDone) {
		t.Fatal("另一个包托管的进程被结束了")
	}
}

func TestSessionsSearchBeyondLimitEmitsItemAndRefreshesOnRename(t *testing.T) {
	e := testEnv(t)
	now := time.Now()
	for i := range harness.ListLimit {
		id := fmt.Sprintf("77777777-0000-0000-0000-%012d", i+1)
		p := writeSession(t, e, id, fmt.Sprintf("top body %d", i))
		mt := now.Add(-time.Duration(i+1) * time.Minute)
		_ = os.Chtimes(p, mt, mt)
	}
	olderID := "77777777-0000-0000-0001-000000000001"
	olderPath := writeSession(t, e, olderID, "older preview keyword")
	mtOld := now.Add(-120 * time.Hour)
	_ = os.Chtimes(olderPath, mtOld, mtOld)

	olderAgyID := "88888888-0000-0000-0001-000000000002"
	olderAgyPath := agystore.TranscriptPath(e.Agy, olderAgyID)
	writeLines(t, olderAgyPath,
		`{"step_index":0,"source":"USER_EXPLICIT","type":"USER_INPUT","status":"DONE","created_at":"2026-11-01T08:00:00Z","content":"<USER_REQUEST>\nolder agy prompt\n</USER_REQUEST>"}`,
	)
	agystore.WriteZetaMeta(e.Agy, olderAgyID, agystore.ZetaMeta{Cwd: "/w/agy", Title: "Initial Older Agy"})
	_ = os.Chtimes(olderAgyPath, now.Add(-130*time.Hour), now.Add(-130*time.Hour))

	c := startSessions(t, e)
	c.ok("sessions.watch", "")
	c.nextWhere("zeta_sessions", func(m obj) bool { return m["full"] == true })
	res := asObj(c.ok("sessions.search", `"query":"older preview"`))
	if num(t, res["matched"]) != 1 || res["complete"] != true {
		t.Fatalf("search result = %v", res)
	}
	matches := c.stashed("sessions.match")
	if len(matches) != 1 || matches[0]["id"] != olderID || matches[0]["item"] == nil {
		t.Fatalf("matches = %v", matches)
	}
	listed := sessions.LookupSessions(e, []string{olderID})[0]
	if fsutil.CompactJSON(matches[0]["item"]) != fsutil.CompactJSON(roundTrip(t, listed)) {
		t.Fatalf("match item = %v, want %v", matches[0]["item"], listed)
	}

	// agy 改名不动 transcript mtime，靠元数据指纹失效 summaryCache，立即被下次搜索找到
	c.ok("sessions.search", `"query":"initial older agy"`)
	if m := c.stashed("sessions.match"); len(m) != 1 || m[0]["id"] != olderAgyID {
		t.Fatalf("initial agy search = %v", m)
	}
	c.ok("sessions.rename", `"session":"`+olderAgyID+`","title":"Renamed Agy Beyond Limit"`)
	c.ok("sessions.search", `"query":"renamed agy beyond"`)
	renamedAgy := c.stashed("sessions.match")
	if len(renamedAgy) != 1 || renamedAgy[0]["id"] != olderAgyID || asObj(renamedAgy[0]["item"])["title"] != "Renamed Agy Beyond Limit" {
		t.Fatalf("after agy rename search = %v", renamedAgy)
	}

	// Claude 改名虽然会写入文件，但仍在窗口外，搜索返回改名后的完整概要。
	c.ok("sessions.rename", `"session":"`+olderID+`","title":"Renamed Beyond Limit"`)
	c.nextWhere("zeta_sessions", func(m obj) bool { return slices.Contains(strs(m["remove"]), olderID) })
	c.ok("sessions.search", `"query":"renamed beyond limit"`)
	if m := c.stashed("sessions.match"); len(m) != 1 || asObj(m[0]["item"])["title"] != "Renamed Beyond Limit" {
		t.Fatalf("窗口外重命名：%v", m)
	}
}
