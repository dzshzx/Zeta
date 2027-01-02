package main

import (
	"fmt"
	"os"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/dzshzx/Zeta/helper/codexstore"
	"github.com/dzshzx/Zeta/helper/internal/sessions"
)

func liveBaseTime() time.Time {
	return time.Date(2026, 12, 1, 8, 0, 0, 0, time.UTC)
}

func ms(sec int) int64 {
	return liveBaseTime().Add(time.Duration(sec) * time.Second).UnixMilli()
}

func codexUserAt(sec int, text string) string {
	ts := liveBaseTime().Add(time.Duration(sec) * time.Second).Format(time.RFC3339)
	return fmt.Sprintf(`{"timestamp":%q,"type":"event_msg","payload":{"type":"user_message","message":%q}}`, ts, text)
}

func codexCompleteAt(sec int, text string) string {
	ts := liveBaseTime().Add(time.Duration(sec) * time.Second).Format(time.RFC3339)
	return fmt.Sprintf(`{"timestamp":%q,"type":"event_msg","payload":{"type":"task_complete","last_agent_message":%q}}`, ts, text)
}

func codexCommentaryAt(sec int, text string) string {
	ts := liveBaseTime().Add(time.Duration(sec) * time.Second).Format(time.RFC3339)
	return fmt.Sprintf(`{"timestamp":%q,"type":"event_msg","payload":{"type":"agent_message","phase":"commentary","message":%q}}`, ts, text)
}

// 会话列表每一项的 live：有活着的 agy 进程持有它的 presence 锁时为真。进程被杀后，订阅按 poll 核对进程，推一份 live 为假的这一项。
func TestSessionsWatchLiveFollowsProcesses(t *testing.T) {
	e := testEnv(t)
	writeSession(t, e, sessionA, "开着的")
	writeSession(t, e, sessionB, "结束了的")
	pid, done := agyProc(t, e, sessionA, "idle", false)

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
	a := codexPath(e, sessionA)
	b := codexPath(e, sessionB)
	writeLines(t, a, codexUserAt(1, "第一句"), codexCompleteAt(2, "答完了"))
	writeLines(t, b, codexUserAt(3, "更新的会话"))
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
		rows := snapshotSessions(t, e)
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
	pid, done := agyProc(t, e, sessionA, "idle", false)
	check(sessionB, 0.5, true)
	for _, line := range []string{codexCommentaryAt(5, "进度"), codexCommentaryAt(6, "再看")} {
		appendLine(line)
		check(sessionB, 0.5, true)
	}
	if err := codexstore.Rename(codexstore.Dir(e.Home), sessionA, "改名"); err != nil {
		t.Fatal(err)
	}
	check(sessionB, 0.5, true)
	appendLine(codexUserAt(8, "重新聊"))
	var wg sync.WaitGroup
	for range 2 {
		wg.Go(func() { snapshotSessions(t, e) })
	}
	wg.Wait()
	check(sessionA, float64(ms(8)), true)
	if rev := sessions.LookupSessions(e, []string{sessionA})[0]["rank_rev"]; rev != uint64(3) {
		t.Fatalf("两个订阅重复上浮，版本 %v", rev)
	}
	if _, err := sessions.OrderSession(e, sessionA, -2.5); err != nil {
		t.Fatal(err)
	}
	for _, line := range []string{codexCompleteAt(9, "完成"), codexUserAt(10, "活跃期间再聊"), codexCompleteAt(11, "完成2")} {
		appendLine(line)
		check(sessionB, -2.5, true)
	}
	if err := syscall.Kill(pid, syscall.SIGKILL); err != nil || !exited(done) {
		t.Fatal("结束假进程失败", err)
	}
	check(sessionB, -2.5, false)
	appendLine(codexUserAt(12, "终端短暂续聊"))
	check(sessionA, float64(ms(12)), false)
	if _, err := sessions.OrderSession(e, sessionA, 5); err != nil {
		t.Fatal(err)
	}
	appendLine(codexCompleteAt(13, "结束"))
	check(sessionB, 5, false)
}
