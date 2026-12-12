package main

import (
	"encoding/binary"
	"encoding/json"
	"fmt"
	"os"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/dzshzx/Zeta/helper/agystore"
	"github.com/dzshzx/Zeta/helper/internal/fsutil"
	"github.com/dzshzx/Zeta/helper/internal/harness"
	"github.com/dzshzx/Zeta/helper/internal/sessions"
)

// 核心的 sessions.* 方法：经真的 serve 和核心走，临时 HOME 里有真的会话记录。

// startSessions 起核心和一个 serve，扮侧栏的客户端。
func startSessions(t *testing.T, e *env) *serveClient {
	t.Helper()
	inProcessCore(t, e, fastWatch)
	return startServe(t, e, testIdle)
}

// upserted：会话列表的增量里有 id 这一项，项满足 want。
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

// 侧栏的一串操作：改名、归档、按会话号查、导出、搜索、删除都经核心，订阅着的列表跟着变。
func TestSessionsMethodsThroughServe(t *testing.T) {
	e := testEnv(t)
	a := writeSession(t, e, sessionA, "说说天气")
	age(t, a, time.Hour)
	writeSession(t, e, sessionB, "另一个话题")
	c := startSessions(t, e)
	c.ok("sessions.watch", "")
	c.nextWhere("zeta_sessions", func(m obj) bool { return m["full"] == true })

	// 改名：写进记录，应答带实际写下的标题，列表推来新标题
	if got := c.ok("sessions.rename", `"session":"`+sessionA+`","title":"  天气\t预报 "`); asObj(got)["title"] != "天气 预报" {
		t.Fatalf("改名：%v", got)
	}
	c.nextWhere("zeta_sessions", upserted(sessionA, func(it obj) bool { return it["title"] == "天气 预报" }))

	// 归档：列表推来 archived；取消归档再推回来
	if got := c.ok("sessions.archive", `"session":"`+sessionA+`","archived":true`); asObj(got)["archived"] != true {
		t.Fatalf("归档：%v", got)
	}
	c.nextWhere("zeta_sessions", upserted(sessionA, func(it obj) bool { return it["archived"] == true }))

	// 按会话号查：每项和列表推来的一项相同，找不到的不在里面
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

	// 导出：正文和建议的文件名
	exported := asObj(c.ok("sessions.export", `"session":"`+sessionA+`"`))
	if !strings.HasPrefix(asString(exported["markdown"]), "# 天气 预报\n\n## 用户\n\n说说天气") || exported["title"] != "天气 预报" ||
		!strings.HasPrefix(asString(exported["file_name"]), "Zeta-天气 预报-") || !strings.HasSuffix(asString(exported["file_name"]), ".md") {
		t.Fatalf("导出：%v", exported)
	}

	// 搜索：命中边找边推，应答只有汇总
	result := asObj(c.ok("sessions.search", `"query":"话题"`))
	if result["matches"] != nil || num(t, result["matched"]) != 1 ||
		num(t, result["scanned"]) != 2 || num(t, result["total"]) != 2 || result["complete"] != true {
		t.Fatalf("搜索：%v", result)
	}
	if m := c.stashed("sessions.match"); len(m) != 1 || m[0]["id"] != sessionB || m[0]["role"] != "user" || fmt.Sprint(m[0]["search"]) != fmt.Sprint(c.seq) {
		t.Fatalf("搜索的推送：%v", m)
	}

	// 删除：记录和同名目录都没了，列表推来 remove
	writeFile(t, e.Root+"/-w/"+sessionA+"/subagents/agent-1.jsonl", "{}\n")
	deleted := asObj(c.ok("sessions.delete", `"session":"`+sessionA+`"`))
	if d := asList(deleted["deleted"]); len(d) != 1 || asObj(d[0])["file"] != a || asObj(d[0])["dir"] != true {
		t.Fatalf("删除：%v", deleted)
	}
	if lexists(a) || lexists(e.Root+"/-w/"+sessionA) {
		t.Fatal("记录或同名目录还在")
	}
	c.nextWhere("zeta_sessions", func(m obj) bool { return slices.Contains(strs(m["remove"]), sessionA) })

	// 已经删了：改名、导出答 no_session，再删不算出错
	for _, method := range []string{"sessions.rename", "sessions.export"} {
		if r := c.call(method, `"session":"`+sessionA+`","title":"x"`); r["ok"] != false || r["code"] != "no_session" {
			t.Fatalf("%s 删掉的会话：%v", method, r)
		}
	}
	if again := asObj(c.ok("sessions.delete", `"session":"`+sessionA+`"`)); len(asList(again["deleted"])) != 0 {
		t.Fatalf("再删：%v", again)
	}
}

// roundTrip 把 v 编成 JSON 再按客户端那样读出来（数字是 json.Number）。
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
	path := e.Root + "/-w/" + sessionA + ".jsonl"
	writeLines(t, path,
		`{"type":"user","cwd":"/w","message":{"content":[{"type":"text","text":"看图"},{"type":"image","source":{"type":"base64","media_type":"image/png","data":"aGk="}}]}}`)
	outside := t.TempDir() + "/x.jsonl"
	writeFile(t, outside, "{}\n")
	c := startSessions(t, e)
	img := asObj(c.ok("sessions.image", `"file":`+quote(path)+`,"ref":"0.1"`))
	if img["media_type"] != "image/png" || img["data"] != "aGk=" {
		t.Fatalf("图：%v", img)
	}
	if r := c.call("sessions.image", `"file":`+quote(path)+`,"ref":"0.0"`); r["ok"] != false || r["code"] != nil {
		t.Fatalf("不是图的块：%v", r)
	}
	if r := c.call("sessions.image", `"file":`+quote(outside)+`,"ref":"0.0"`); r["ok"] != false || r["code"] != nil {
		t.Fatalf("记录目录外的文件：%v", r)
	}
	if r := c.call("sessions.image", `"file":`+quote(e.Root+"/-w/gone.jsonl")+`,"ref":"0.1"`); r["code"] != "no_session" {
		t.Fatalf("记录不在：%v", r)
	}
}

// 别处占用与接管：终端里的 Claude Code 闲着时接得过来，它照 /exit 退出。
func TestSessionsHandoff(t *testing.T) {
	e := testEnv(t)
	pid, done := tui(t, false)
	registerStatus(t, e, pid, handoffID, "idle", "")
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

// silentRecord 保持写端打开但不发数据，直接观察读取方的打开和关闭事件。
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

// 搜索能取消：同一个客户端发来新的搜索时上一个停下（照样答汇总，complete 为假）；客户端断开时正在跑的停下。
// 写端保持静默，读取方只有在取消后才能继续。个数限成 1 个，让命中的那次搜索不去读它。
func TestSessionsSearchCancels(t *testing.T) {
	e := testEnv(t)
	e.SearchTime, e.SearchLimit = time.Minute, 1
	// 命中的那份排在管道前面。
	age(t, writeSession(t, e, sessionB, "说说天气"), -time.Hour)
	c := startSessions(t, e)
	expect := silentRecord(t, e.Root+"/-w/"+sessionA+".jsonl")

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

// 会话在核心里开着时，改名经那个对话（标题跟着变）；删除先结束它的进程，记录照删。
func TestSessionsMethodsReachOpenConversation(t *testing.T) {
	e0, _ := coreEnv(t)
	e := newEnvAt(e0.Home, "zeta-dev")
	t.Setenv("ZETA_NAME", e.Name)
	fakeClaudeIn(t, e, `{"steps":[{"text":"好"}]}`)
	c := startServe(t, e, testIdle)
	c.ok("conv.open", `"conv":"a","cwd":`+quote(e.Home))
	c.ok("conv.send", `"conv":"a","text":"你好"`)
	state := c.nextWhere("conv.state", func(m obj) bool { return asString(m["session"]) != "" })
	session := asString(state["session"])
	c.nextWhere("conv.turn", func(m obj) bool { return m["phase"] == "finished" })
	// 假 Claude 不写会话记录，这里摆一份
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

// 侧栏的写操作写完马上推给所有订阅的客户端，不等防抖：A 置顶、B 在防抖期内改回去，
// 两边最后看到的都和核心一致。客户端照界面的做法，自己的写操作先在本地改上。
func TestSessionsWritesPushAtOnce(t *testing.T) {
	e := testEnv(t)
	writeSession(t, e, sessionA, "一")
	writeSession(t, e, sessionB, "二")
	// 防抖长得等不到：推来的只能是写操作马上推的
	inProcessCore(t, e, sessions.WatchOptions{Debounce: time.Hour, Poll: time.Hour})
	a, b := startServe(t, e, testIdle), startServe(t, e, testIdle)
	views := map[*serveClient]map[string]obj{a: {}, b: {}}
	// follow 让 c 一条条收推送、记进它的列表，直到 want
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

	// 两边的列表和新订阅拿到的整份一样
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

// applyPush 把一行 zeta_sessions 记进客户端的列表 view：整份时先清空。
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

// sessions.end：核心里开着的会话经那个对话结束进程（同 conv.end），对话推 process 为假；没进程了再结束答 0。
func TestSessionsEndEndsTheOpenConversation(t *testing.T) {
	e0, _ := coreEnv(t)
	e := newEnvAt(e0.Home, "zeta-dev")
	t.Setenv("ZETA_NAME", e.Name)
	fakeClaudeIn(t, e, `{"steps":[{"text":"好"}]}`)
	c := startServe(t, e, testIdle)
	c.ok("conv.open", `"conv":"a","cwd":`+quote(e.Home))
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

// 删会话同结束：核心里没开着、本包托管的闲着的进程还在跑这个会话时，先结束它再删记录，不留给看门狗（它之后退出时还会写那份记录）。
func TestSessionsDeleteEndsAnOwnHostedProcess(t *testing.T) {
	e := testEnv(t)
	// 搭法同下面 TestSessionsEndEndsAnOwnHostedProcess
	dir, pid, done := hosted(t, e, e.Name, handoffID, turnDone...)
	writeFile(t, fsutil.JoinPath(dir, "pid"), fmt.Sprint(pid))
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

// 核心里没开着、本包托管的进程还在时（客户端都放开了），sessions.end 直接结束它；另一个包托管的不动。
func TestSessionsEndEndsAnOwnHostedProcess(t *testing.T) {
	e := testEnv(t)
	// 先搭好托管进程、再起核心：核心起来时扫一遍托管目录（adoptHosts），pid 不是还在跑的 claude 的目录当作结束了删掉，
	// 和这里的搭建赛跑。pid 改记假 Claude 自己，核心看到的就是一个闲着的托管进程：不删，也不接回（闲着的留给看门狗），
	// sessions.end 走的就是核心没开着它的那条路
	dir, pid, done := hosted(t, e, e.Name, handoffID, turnDone...)
	writeFile(t, fsutil.JoinPath(dir, "pid"), fmt.Sprint(pid))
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

	// claude 改名后文件 mtime 变新，会进最新 listLimit 列表并经 zeta_sessions 推来
	c.ok("sessions.rename", `"session":"`+olderID+`","title":"Renamed Beyond Limit"`)
	c.nextWhere("zeta_sessions", upserted(olderID, func(it obj) bool { return it["title"] == "Renamed Beyond Limit" }))
}
