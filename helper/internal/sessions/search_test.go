package sessions

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"testing/synctest"
	"time"

	"github.com/dzshzx/Zeta/helper/agystore"
	"github.com/dzshzx/Zeta/helper/codexstore"
	"github.com/dzshzx/Zeta/helper/internal/harness"
)

func writeLinesForTest(t *testing.T, path string, lines ...string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(strings.Join(lines, "\n")+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestSearchSummaryCacheHasReplyShortCircuit(t *testing.T) {
	e := harness.NewEnvAt(t.TempDir(), "zeta")
	e.TmpDir = t.TempDir()
	cache := NewSummaryCache()
	now := time.Now()
	for i := range harness.ListLimit {
		id := fmt.Sprintf("77777777-0000-0000-0000-%012d", i+1)
		p := codexRolloutPath(e, id)
		writeLinesForTest(t, p, `{"timestamp":"2026-11-02T11:00:00Z","type":"event_msg","payload":{"type":"user_message","message":"filler"}}`)
		mt := now.Add(-time.Duration(i+1) * time.Minute)
		_ = os.Chtimes(p, mt, mt)
	}

	shortID := "77777777-0000-0000-0001-000000000001"
	shortPath := codexRolloutPath(e, shortID)
	writeLinesForTest(t, shortPath,
		`{"timestamp":"2026-11-02T10:00:00Z","type":"event_msg","payload":{"type":"user_message","message":"short older session"}}`,
		`{"timestamp":"2026-11-02T10:00:08Z","type":"event_msg","payload":{"type":"task_complete","last_agent_message":"done"}}`,
	)
	_ = codexstore.Rename(codexstore.Dir(e.Home), shortID, "Short Replied Title")
	_ = os.Chtimes(shortPath, now.Add(-200*time.Hour), now.Add(-200*time.Hour))

	longID := "77777777-0000-0000-0001-000000000002"
	longPath := codexRolloutPath(e, longID)
	writeLinesForTest(t, longPath,
		`{"timestamp":"2026-11-02T09:00:00Z","type":"event_msg","payload":{"type":"user_message","message":"long older session"}}`,
		`{"timestamp":"2026-11-02T09:00:07Z","type":"event_msg","payload":{"type":"task_complete","last_agent_message":"done"}}`,
		strings.Repeat(`{"timestamp":"2026-11-02T09:00:01Z","type":"event_msg","payload":{"type":"agent_message","phase":"commentary","message":"pad"}}`+"\n", 200),
	)
	_ = codexstore.Rename(codexstore.Dir(e.Home), longID, "Long Replied Title")
	_ = os.Chtimes(longPath, now.Add(-201*time.Hour), now.Add(-201*time.Hour))

	runSearch := func(q string) []SearchMatch {
		t.Helper()
		var out []SearchMatch
		if _, err := SearchSessions(context.Background(), e, cache, q, "", func(m SearchMatch) { out = append(out, m) }); err != nil {
			t.Fatal(err)
		}
		return out
	}

	m1 := runSearch("short replied")
	if len(m1) != 1 {
		t.Fatalf("short search = %v", m1)
	}
	wantShortReplied := time.Date(2026, 11, 2, 10, 0, 8, 0, time.UTC).UnixMilli()
	if got, _ := m1[0].Item["replied"].(int64); got != wantShortReplied {
		t.Fatalf("short replied = %d, want %d", got, wantShortReplied)
	}
	cache.mu.RLock()
	shortEntry := cache.entries[shortPath]
	cache.mu.RUnlock()
	if !shortEntry.hasReply || shortEntry.s.Replied != wantShortReplied {
		t.Fatalf("short cache entry = %+v, want hasReply=true replied=%d", shortEntry, wantShortReplied)
	}

	m2 := runSearch("long replied")
	if len(m2) != 1 {
		t.Fatalf("long search = %v", m2)
	}
	wantLongReplied := time.Date(2026, 11, 2, 9, 0, 7, 0, time.UTC).UnixMilli()
	if got, _ := m2[0].Item["replied"].(int64); got != wantLongReplied {
		t.Fatalf("long replied = %d, want %d", got, wantLongReplied)
	}
	cache.mu.RLock()
	longEntryAfter := cache.entries[longPath]
	cache.mu.RUnlock()
	if !longEntryAfter.hasReply || longEntryAfter.s.Replied != wantLongReplied {
		t.Fatalf("long cache entry after hit = %+v, want hasReply=true replied=%d", longEntryAfter, wantLongReplied)
	}
}

func TestAgySummaryCacheFollowsItsOwnSummaryRow(t *testing.T) {
	sqliteBin, err := exec.LookPath("sqlite3")
	if err != nil {
		if os.Getenv("CI") != "" {
			t.Skip("CI 环境未安装 sqlite3，跳过 SQLite 集成测试")
		}
		t.Fatalf("本机缺少 sqlite3：%v", err)
	}
	e := harness.NewEnvAt(t.TempDir(), "zeta")
	e.TmpDir = t.TempDir()
	const idA, idB = "99999999-0000-4000-8000-00000000000a", "99999999-0000-4000-8000-00000000000b"
	pathA := agystore.TranscriptPath(e.Agy, idA)
	mt := time.Now().Add(-300 * time.Hour)
	writeA := func(word string) {
		writeLinesForTest(t, pathA, `{"step_index":0,"source":"USER_EXPLICIT","type":"USER_INPUT","status":"DONE","created_at":"2026-11-01T08:00:00Z","content":"<USER_REQUEST>\nhello `+word+`\n</USER_REQUEST>"}`)
		if err := os.Chtimes(pathA, mt, mt); err != nil {
			t.Fatal(err)
		}
	}
	writeA("alpha")
	db := filepath.Join(e.Agy, "conversation_summaries.db")
	sql := func(stmt string) {
		t.Helper()
		if out, err := exec.Command(sqliteBin, db, stmt).CombinedOutput(); err != nil {
			t.Fatalf("sqlite3：%v %s", err, out)
		}
	}
	sql(`CREATE TABLE conversation_summaries (conversation_id text PRIMARY KEY, title text NOT NULL DEFAULT "", preview text NOT NULL DEFAULT "",
  step_count integer NOT NULL DEFAULT 0, last_modified_time datetime NOT NULL, workspace_uris text NOT NULL, status text NOT NULL DEFAULT "",
  parent_conversation_id text NOT NULL DEFAULT "", not_fully_idle numeric NOT NULL DEFAULT false, killed numeric NOT NULL DEFAULT false, last_user_input_time datetime NOT NULL);
INSERT INTO conversation_summaries (conversation_id, title, preview, step_count, last_modified_time, workspace_uris, status, parent_conversation_id, not_fully_idle, last_user_input_time) VALUES
  ('` + idA + `','First Title','',1,'2026-11-01 08:00:00+00:00','[]','CASCADE_RUN_STATUS_IDLE','',0,'2026-11-01 08:00:00+00:00'),
  ('` + idB + `','Busy','',1,'2026-11-01 09:00:00+00:00','[]','CASCADE_RUN_STATUS_RUNNING','',1,'2026-11-01 09:00:00+00:00');`)

	c := NewSummaryCache()
	get := func() harness.Summary {
		t.Helper()
		s, ok := c.get(SortedSessionFiles([]string{pathA})[0], map[string]map[string]string{})
		if !ok {
			t.Fatal("概要读不出")
		}
		return s
	}
	if s := get(); s.Title != "First Title" || !strings.Contains(s.Preview, "alpha") {
		t.Fatalf("第一次：title %q preview %q", s.Title, s.Preview)
	}
	writeA("omega")
	sql(`UPDATE conversation_summaries SET step_count = 2, last_modified_time = '2026-11-01 09:30:00+00:00' WHERE conversation_id = '` + idB + `';`)
	if s := get(); !strings.Contains(s.Preview, "alpha") {
		t.Fatalf("别的会话那一行变了，不该重新概要：preview %q", s.Preview)
	}
	sql(`UPDATE conversation_summaries SET title = 'Second Title' WHERE conversation_id = '` + idA + `';`)
	if s := get(); s.Title != "Second Title" {
		t.Fatalf("自己那一行变了应读到新标题：title %q", s.Title)
	}
}

func TestSearchKeepsTimeForOlderSessionsWhenRecentOverruns(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		e := harness.NewEnvAt(t.TempDir(), "zeta")
		now := time.Now()
		write := func(id, title string, age time.Duration) {
			p := codexRolloutPath(e, id)
			ts := now.Add(-age).UTC().Format(time.RFC3339)
			writeLinesForTest(t, p, `{"timestamp":"`+ts+`","type":"response_item","payload":{"type":"message","role":"user","content":[{"type":"input_text","text":"needle `+title+`"}]}}`)
			if err := os.Chtimes(p, now.Add(-age), now.Add(-age)); err != nil {
				t.Fatal(err)
			}
		}
		for i := range harness.ListLimit {
			write(fmt.Sprintf("88888888-0000-0000-0000-%012d", i), "recent", time.Duration(i+1)*time.Minute)
		}
		olderID := "88888888-0000-0000-0001-000000000001"
		write(olderID, "older", 200*time.Hour)

		var got []string
		cache := NewSummaryCache()
		done, err := SearchSessions(t.Context(), e, cache, "needle", "", func(m SearchMatch) {
			if len(got) == 0 {
				time.Sleep(2 * e.SearchTime)
				synctest.Wait()
				if _, ok := cache.entries[codexRolloutPath(e, olderID)]; !ok {
					t.Error("原时限内没有扫描旧标题")
				}
			}
			got = append(got, m.ID)
		})
		if err != nil {
			t.Fatal(err)
		}
		if done.Complete || done.Scanned != 2 || done.Matched != 2 || len(got) != 2 || got[1] != olderID {
			t.Fatalf("应只找到第一份最近会话和更早会话：%v", got)
		}
	})
}

func TestGoneJoinsSupersededSearch(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s := NewSessionSearches(nil)
		old, finishOld := s.start(nil)
		current, finishCurrent := s.start(nil)
		<-old.Done()
		gone := false
		go func() { s.Gone(nil); gone = true }()
		<-current.Done()
		finishCurrent()
		synctest.Wait()
		if gone {
			t.Error("被替换的搜索还没收尾就返回")
		}
		finishOld()
		synctest.Wait()
		if !gone {
			t.Error("搜索都已退出，客户端仍未释放")
		}
	})
}

func TestMarkEditRejectsNonRegularFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "pinned")
	if err := syscall.Mkfifo(path, 0600); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() {
		done <- lockedMarks(t.Context(), path, func(map[string]string) bool { t.Error("不应写入管道"); return false })
	}()
	select {
	case err := <-done:
		if err == nil {
			t.Fatal("非常规文件应明确报错")
		}
	case <-time.After(5 * time.Second):
		if f, err := os.OpenFile(path, os.O_RDWR|syscall.O_NONBLOCK, 0); err == nil {
			_ = f.Close()
		}
		<-done
		t.Fatal("修改标记时等待管道的写端")
	}
	if fi, err := os.Stat(path); err != nil || fi.Mode()&os.ModeNamedPipe == 0 {
		t.Fatal("原标记文件被替换")
	}
}

func TestSearchSkipsUnopenedPipe(t *testing.T) {
	e := harness.NewEnvAt(t.TempDir(), "zeta")
	path := codexRolloutPath(e, "88888888-0000-0000-0000-000000000001")
	if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
		t.Fatal(err)
	}
	if err := syscall.Mkfifo(path, 0600); err != nil {
		t.Fatal(err)
	}
	done := make(chan struct{})
	go func() {
		defer close(done)
		_, _ = SearchSessions(t.Context(), e, NewSummaryCache(), "needle", "", func(SearchMatch) { t.Error("管道不应产生匹配") })
		if _, ok, _ := harness.Summarize(path); ok {
			t.Error("管道不应产生摘要")
		}
	}()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		if w, err := os.OpenFile(path, os.O_RDWR|syscall.O_NONBLOCK, 0); err == nil {
			_ = w.Close()
		}
		t.Fatal("没有写端的管道阻塞了搜索或摘要")
	}
}
