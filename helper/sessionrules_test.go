package main

import (
	"fmt"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/dzshzx/Zeta/helper/core"
	"github.com/dzshzx/Zeta/helper/internal/fsutil"
	"github.com/dzshzx/Zeta/helper/internal/harness"
	"github.com/dzshzx/Zeta/helper/internal/sessions"
	"github.com/dzshzx/Zeta/helper/tests/contract/fakeagy"
)

func TestSessionsPinKeepsFarSessionsListed(t *testing.T) {
	e := testEnv(t)
	ids := make([]string, harness.ListLimit+1)
	for i := range ids {
		ids[i] = fmt.Sprintf("%08d-0000-0000-0000-000000000000", i)
		age(t, writeSession(t, e, ids[i], "第"+fmt.Sprint(i)+"个"), time.Duration(len(ids)-i)*time.Minute)
	}
	far := ids[0]
	c := startSessions(t, e)
	c.ok("sessions.watch", "")
	full := c.nextWhere("zeta_sessions", func(m obj) bool { return m["full"] == true })
	if items := asList(full["upsert"]); len(items) != harness.ListLimit || asObj(items[0])["pinned"] != false {
		t.Fatalf("整份 %d 项：%v", len(items), asObj(items[0]))
	}

	if got := asObj(c.ok("sessions.pin", `"session":"`+far+`","pinned":true`)); got["pinned"] != true {
		t.Fatalf("置顶：%v", got)
	}
	c.nextWhere("zeta_sessions", upserted(far, func(it obj) bool { return it["pinned"] == true }))
	if got := asList(c.ok("sessions.lookup", `"sessions":["`+far+`"]`)); len(got) != 1 || asObj(got[0])["pinned"] != true {
		t.Fatalf("查：%v", got)
	}

	other := startServe(t, e, testIdle)
	other.ok("sessions.watch", "")
	items := asList(other.nextWhere("zeta_sessions", func(m obj) bool { return m["full"] == true })["upsert"])
	if last := asObj(items[len(items)-1]); len(items) != harness.ListLimit+1 || last["id"] != far || last["pinned"] != true {
		t.Fatalf("另一个客户端的整份 %d 项，最后一项 %v", len(items), last)
	}

	c.ok("sessions.pin", `"session":"`+far+`","pinned":false`)
	c.nextWhere("zeta_sessions", func(m obj) bool { return slices.Contains(strs(m["remove"]), far) })
	if sessions.PinnedSessions(e)[far] {
		t.Fatal("取消置顶后标记还在")
	}
}

func TestSessionsPinDropsGoneSessions(t *testing.T) {
	e := testEnv(t)
	writeSession(t, e, sessionA, "一")
	writeSession(t, e, sessionB, "二")
	c := startSessions(t, e)
	c.ok("sessions.pin", `"session":"`+sessionA+`","pinned":true`)
	c.ok("sessions.pin", `"session":"`+sessionB+`","pinned":true`)
	if err := os.Remove(codexPath(e, sessionA)); err != nil {
		t.Fatal(err)
	}
	c.ok("sessions.pin", `"session":"`+sessionB+`","pinned":true`)
	if got := fsutil.ReadText(e.Pinned); got != sessionB {
		t.Fatalf("置顶文件：%q", got)
	}
	if r := c.call("sessions.pin", `"session":"../x","pinned":true`); r["ok"] != false {
		t.Fatalf("坏的会话号：%v", r)
	}
}

func TestSessionsExportSeveral(t *testing.T) {
	e := testEnv(t)
	writeSession(t, e, sessionA, "说说天气")
	writeSession(t, e, sessionB, "另一个话题")
	gone := "cccccccc-0000-0000-0000-000000000003"
	c := startSessions(t, e)

	got := asObj(c.ok("sessions.export", `"sessions":["`+sessionB+`","`+gone+`","`+sessionA+`","`+sessionB+`"],"utc_offset":-720`))
	one, _, _ := sessions.ExportSession(codexPath(e, sessionB), "")
	two, twoTitle, _ := sessions.ExportSession(codexPath(e, sessionA), "")
	want := strings.TrimRight(one, "\n") + "\n\n---\n\n" + strings.TrimRight(two, "\n") + "\n"
	if got["markdown"] != want || got["title"] != "2个对话" {
		t.Fatalf("合成的：%q，要 %q（%v）", got["markdown"], want, got["title"])
	}
	if strs(got["exported"])[0] != sessionB || len(strs(got["exported"])) != 2 || !slices.Equal(strs(got["failed"]), []string{gone}) {
		t.Fatalf("导出成的、没导出成的：%v %v", got["exported"], got["failed"])
	}
	// 各自的导出按给的先后另放在 parts 里，客户端拿它们按用户选的先后重新合成
	parts := asList(got["parts"])
	if len(parts) != 2 || asObj(parts[0])["session"] != sessionB || asObj(parts[0])["markdown"] != one ||
		asObj(parts[1])["session"] != sessionA || asObj(parts[1])["markdown"] != two || asObj(parts[1])["title"] != twoTitle {
		t.Fatalf("parts：%v", parts)
	}
	day := time.Now().UTC().Add(-12 * time.Hour).Format("20060102-1504")
	if name := asString(got["file_name"]); name != "Zeta-2个对话-"+day+".md" {
		if later := time.Now().UTC().Add(-12 * time.Hour).Format("20060102-1504"); name != "Zeta-2个对话-"+later+".md" {
			t.Fatalf("文件名：%q，要 %s", name, day)
		}
	}

	single := asObj(c.ok("sessions.export", `"session":"`+sessionA+`"`))
	if only := asObj(c.ok("sessions.export", `"sessions":["`+gone+`","`+sessionA+`"]`)); only["markdown"] != single["markdown"] || only["title"] != single["title"] {
		t.Fatalf("只成一个：%v", only)
	}
	if r := c.call("sessions.export", `"sessions":["`+gone+`"]`); r["ok"] != false || r["code"] != "no_session" {
		t.Fatalf("一个都不在：%v", r)
	}
	if r := c.call("sessions.export", `"sessions":["`+sessionA+`","../x"]`); r["ok"] != false || r["code"] != nil {
		t.Fatalf("坏的会话号：%v", r)
	}
}

func TestSessionsDeleteRefusesActiveSessions(t *testing.T) {
	e := testEnv(t)
	record := writeSession(t, e, handoffID, "一")
	c := startSessions(t, e)

	_, done := agyTerminal(t, e, handoffID, "idle", false)
	if r := c.call("sessions.delete", `"session":"`+handoffID+`"`); r["ok"] != false || r["code"] != "active" || !lexists(record) {
		t.Fatalf("终端里开着：%v", r)
	}
	c.ok("sessions.handoff", `"session":"`+handoffID+`"`)
	if !exited(done) {
		t.Fatal("终端的进程没退")
	}

	_, _, _ = hosted(t, e, e.Name, handoffID, turnDone...)
	setAgyStatus(t, e, handoffID, "busy")
	if r := c.call("sessions.delete", `"session":"`+handoffID+`"`); r["code"] != "active" || !lexists(record) {
		t.Fatalf("本包托管的正忙：%v", r)
	}
	setAgyStatus(t, e, handoffID, "idle")
	if d := asObj(c.ok("sessions.delete", `"session":"`+handoffID+`"`)); len(asList(d["deleted"])) != 1 || lexists(record) {
		t.Fatalf("闲着时删：%v", d)
	}

	// 即使摘要库显示 idle，托管快照存在运行中后台任务时仍须拒绝删除
	bgRecord := writeSession(t, e, handoffID, "二")
	bgLines := append(append([]string(nil), turnDone...),
		`{"bus_protocol":3,"harness":"agy","dir":"out","kind":"background_tasks_changed","session_id":"`+handoffID+`","task_count":1,"payload":{"tasks":[{"task_id":"`+handoffID+`/task-1","task_type":"local_bash","status":"running"}]}}`,
	)
	_, _, _ = hosted(t, e, e.Name, handoffID, bgLines...)
	setAgyStatus(t, e, handoffID, "idle")
	if r := c.call("sessions.delete", `"session":"`+handoffID+`"`); r["code"] != "active" || !lexists(bgRecord) {
		t.Fatalf("本包托管有后台任务时不应允许删除：%v", r)
	}
}

func TestSessionsDeleteWaitsForTheTurn(t *testing.T) {
	e, _ := coreEnv(t, "zeta-dev")
	fake := fakeAgyIn(t, e, []fakeagy.Turn{{Steps: []fakeagy.Step{
		{Text: "前半", Chunk: 8, DelayMs: 1},
		{WaitMark: "go", WaitMs: 20000},
		{Text: "后半"},
	}}})
	c := startServe(t, e, testIdle)
	c.ok("conv.open", `"conv":"a","harness":"agy","cwd":`+quote(e.Home))
	c.ok("conv.send", `"conv":"a","text":"你好"`)
	session := asString(c.nextWhere("conv.state", func(m obj) bool { return asString(m["session"]) != "" })["session"])
	record := writeSession(t, e, session, "你好")
	c.nextWhere("conv.items", func(m obj) bool { return strings.Contains(fsutil.CompactJSON(m), "前半") })

	if r := c.call("sessions.delete", `"session":`+quote(session)); r["ok"] != false || r["code"] != "active" || !lexists(record) {
		t.Fatalf("回答中：%v", r)
	}
	if err := os.WriteFile(fake+"/marks/go", nil, 0o644); err != nil {
		t.Fatal(err)
	}
	c.nextWhere("conv.turn", func(m obj) bool { return m["phase"] == "finished" })
	if d := asObj(c.ok("sessions.delete", `"session":`+quote(session))); len(asList(d["deleted"])) != 1 || lexists(record) {
		t.Fatalf("答完以后：%v", d)
	}
}

func TestSessionsSearchNamedByClient(t *testing.T) {
	e := testEnv(t)
	writeSession(t, e, sessionA, "说说天气")
	c := startSessions(t, e)
	c.ok("sessions.search", `"query":"天气","search":"第一次"`)
	if m := c.stashed("sessions.match"); len(m) != 1 || m[0]["search"] != "第一次" || m[0]["id"] != sessionA {
		t.Fatalf("带名字的：%v", m)
	}
	c.ok("sessions.search", `"query":"天气","search":null`)
	if m := c.stashed("sessions.match"); len(m) != 1 || fmt.Sprint(m[0]["search"]) != fmt.Sprint(c.seq) {
		t.Fatalf("没带名字的：%v", m)
	}
}

func TestSessionsExportInClientLanguage(t *testing.T) {
	e := testEnv(t)
	writeSession(t, e, sessionA, "说说天气")
	writeSession(t, e, sessionB, "另一个话题")
	c := startSessions(t, e)
	c.ok("core.client", fmt.Sprintf(`"protocol":%d,"lang":"en"`, core.Protocol))

	got := asObj(c.ok("sessions.export", `"sessions":["`+sessionA+`","`+sessionB+`"]`))
	if got["title"] != "2 conversations" || !strings.Contains(asString(got["markdown"]), "## User\n\n说说天气") ||
		!strings.HasPrefix(asString(got["file_name"]), "Zeta-2 conversations-") {
		t.Fatalf("英文的导出：%v %q %v", got["title"], got["markdown"], got["file_name"])
	}
	gone := "cccccccc-0000-0000-0000-000000000003"
	if r := c.call("sessions.export", `"session":"`+gone+`"`); r["error"] != "This conversation's transcript no longer exists" || r["code"] != "no_session" {
		t.Fatalf("英文的出错：%v", r)
	}
}
