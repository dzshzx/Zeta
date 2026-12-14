package main

import (
	"os"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/dzshzx/Zeta/helper/internal/sessions"
)

// 会话列表每一项的 live：有活着的 Claude Code 进程登记着它时为真。进程被杀、登记文件留着（目录不变，inotify 看不出）时，
// 订阅按 poll 核对登记的进程，推一份 live 为假的这一项。
func TestSessionsWatchLiveFollowsProcesses(t *testing.T) {
	e := testEnv(t)
	writeSession(t, e, sessionA, "开着的")
	writeSession(t, e, sessionB, "结束了的")
	pid, done := fakeClaude(t, false)
	register(t, e, pid, sessionA, "")

	inProcessCore(t, e, sessions.WatchOptions{Debounce: 20 * time.Millisecond, Poll: 50 * time.Millisecond})
	c := startServe(t, e, testIdle)
	c.ok("sessions.watch", "")
	full := c.nextWhere("zeta_sessions", func(m obj) bool { return m["full"] == true })
	live := map[string]any{}
	for _, it := range asList(full["upsert"]) {
		item := asObj(it)
		live[item["id"].(string)] = item["live"]
	}
	if live[sessionA] != true || live[sessionB] != false {
		t.Fatalf("整份里的 live：%v", live)
	}

	if err := syscall.Kill(pid, syscall.SIGKILL); err != nil {
		t.Fatal(err)
	}
	if !exited(done) {
		t.Fatal("进程没退出")
	}
	c.nextWhere("zeta_sessions", upserted(sessionA, func(it obj) bool { return it["live"] == false }))
}

func TestBumpOnlyFirstRealMessageAfterEnd(t *testing.T) {
	e := testEnv(t)
	a := e.Root + "/-w/" + sessionA + ".jsonl"
	b := e.Root + "/-w/" + sessionB + ".jsonl"
	writeLines(t, a, userAt(1, "第一句"), assistantLine(2, "end_turn", false))
	writeLines(t, b, userAt(3, "更新的会话"))
	appendLine := func(line string) {
		t.Helper()
		f, err := os.OpenFile(a, os.O_APPEND|os.O_WRONLY, 0)
		if err != nil {
			t.Fatal(err)
		}
		defer f.Close()
		if _, err = f.WriteString(line + "\n"); err != nil {
			t.Fatal(err)
		}
	}
	check := func(top string, rank float64, live bool) {
		t.Helper()
		rows := sessions.Snapshot(e)
		if len(rows) != 2 || rows[0]["id"] != top {
			t.Fatalf("列表顺序 %v，应为 %s 在前", rows, top)
		}
		for _, r := range rows {
			if r["id"] == sessionA && (r["rank"] != rank || r["live"] != live) {
				t.Fatalf("位置或状态变化：%v，希望 %v %v", r, rank, live)
			}
		}
	}
	check(sessionB, float64(ms(1)), false)
	if _, err := sessions.OrderSession(e, sessionA, 0.5); err != nil {
		t.Fatal(err)
	}
	pid, done := fakeClaude(t, false)
	register(t, e, pid, sessionA, "")
	check(sessionB, 0.5, true)
	for _, line := range []string{userAt(4, "/rename 改名"), assistantLine(5, "tool_use", false), assistantLine(6, "max_tokens", false), assistantLine(7, "end_turn", true), `{"type":"custom-title","customTitle":"改名"}`} {
		appendLine(line)
		check(sessionB, 0.5, true)
	}
	appendLine(userAt(8, "重新聊"))
	var wg sync.WaitGroup
	for range 2 {
		wg.Go(func() { sessions.Snapshot(e) })
	}
	wg.Wait()
	check(sessionA, float64(ms(8)), true)
	if rev := sessions.LookupSessions(e, []string{sessionA})[0]["rank_rev"]; rev != uint64(3) {
		t.Fatalf("两个订阅重复上浮，版本 %v", rev)
	}
	if _, err := sessions.OrderSession(e, sessionA, -2.5); err != nil {
		t.Fatal(err)
	}
	for _, line := range []string{assistantLine(9, "end_turn", false), userAt(10, "活跃期间再聊"), assistantLine(11, "end_turn", false)} {
		appendLine(line)
		check(sessionB, -2.5, true)
	}
	if err := syscall.Kill(pid, syscall.SIGKILL); err != nil || !exited(done) {
		t.Fatal("结束假进程失败", err)
	}
	check(sessionB, -2.5, false)
	appendLine(userAt(12, "终端短暂续聊"))
	check(sessionA, float64(ms(12)), false)
	if _, err := sessions.OrderSession(e, sessionA, 5); err != nil {
		t.Fatal(err)
	}
	appendLine(assistantLine(13, "end_turn", false))
	check(sessionB, 5, false)
}
