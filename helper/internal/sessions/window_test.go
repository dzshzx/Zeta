package sessions

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"testing/synctest"
	"time"

	"github.com/dzshzx/Zeta/helper/internal/fsutil"
	"github.com/dzshzx/Zeta/helper/internal/harness"
	"github.com/klauspost/compress/zstd"
)

const windowID = "019b1234-5678-7abc-def0-000000000099"
const windowFirst = `{"timestamp":"2026-12-01T08:00:00Z","type":"response_item","payload":{"type":"message","role":"user","content":[{"type":"input_text","text":"保留的正文"}]}}`
const windowNext = `{"timestamp":"2026-12-01T09:00:00Z","type":"response_item","payload":{"type":"message","role":"user","content":[{"type":"input_text","text":"新输入"}]}}`

func TestWindowValidCopies(t *testing.T) {
	e := harness.NewEnvAt(t.TempDir(), "zeta")
	good := filepath.Join(e.Home, ".codex", "sessions", "2026", "12", "01", "rollout-2026-12-01T08-00-00-"+windowID+".jsonl")
	writeLinesForTest(t, good, windowFirst)
	if err := os.Chtimes(good, time.Unix(0, 0), time.Unix(0, 0)); err != nil {
		t.Fatal(err)
	}
	for i, body := range []string{"", "{", `{}`} {
		day := "0" + string(rune('2'+i))
		writeLinesForTest(t, filepath.Join(e.Home, ".codex", "sessions", "2026", "12", day, "rollout-2026-12-"+day+"T08-00-00-"+windowID+".jsonl"), body)
	}
	for _, suffix := range []string{" 备份", "\n" + windowID + " 999"} {
		writeLinesForTest(t, filepath.Join(e.Home, ".codex", "sessions", "2026", "12", "01", "rollout-2026-12-01T08-00-00-"+windowID+suffix+".jsonl"), windowNext)
	}
	check := func(rows []fsutil.Obj) {
		t.Helper()
		if len(rows) != 1 || rows[0]["file"] != good {
			t.Fatalf("无效副本遮挡主记录：%v", rows)
		}
	}
	check((&SessionWatch{e: e}).snapshotWith(nil))
	check(LookupSessions(e, []string{windowID}))
	if _, err := OrderSession(e, windowID, 42); err != nil {
		t.Fatal(err)
	}
	check((&SessionWatch{e: e}).snapshotWith(nil))
	if marks := ReadMarkLines(e.Order); len(marks) != 1 || !strings.HasPrefix(marks[windowID], "{") || strings.Count(fsutil.ReadText(e.Order), "\n") != 0 {
		t.Fatalf("异常文件名进入了排序记录：%v", marks)
	}
	var hits []SearchMatch
	_, err := SearchSessions(t.Context(), e, NewSummaryCache(), "保留的正文", "", func(m SearchMatch) { hits = append(hits, m) })
	if err != nil || len(hits) != 1 || hits[0].ID != windowID || hits[0].Item != nil {
		t.Fatalf("搜索与侧栏选中不同副本：%v，%v", hits, err)
	}
}

func TestLookupSessionsPreservesRequestOrder(t *testing.T) {
	e := harness.NewEnvAt(t.TempDir(), "zeta")
	second := strings.Replace(windowID, "099", "100", 1)
	for _, id := range []string{windowID, second} {
		writeLinesForTest(t, codexRolloutPath(e, id), windowFirst)
	}
	got := LookupSessions(e, []string{second, windowID, second})
	if len(got) != 3 || got[0]["id"] != second || got[1]["id"] != windowID || got[2]["id"] != second {
		t.Fatalf("批量查询未保留请求顺序和重复项 %v", got)
	}
}

func TestWindowRestoresArchivedCodexPin(t *testing.T) {
	e := harness.NewEnvAt(t.TempDir(), "zeta")
	path := filepath.Join(e.Home, ".codex", "archived_sessions", "rollout-2026-12-01T08-00-00-"+windowID+".jsonl")
	writeLinesForTest(t, path, `{"timestamp":"2026-12-01T08:00:00Z","type":"session_meta","payload":{"id":"`+windowID+`","source":"cli"}}`, `{"timestamp":"2026-12-01T08:00:01Z","type":"response_item","payload":{"type":"message","role":"user","content":[{"type":"input_text","text":"原生归档正文"}]}}`)
	if rows := (&SessionWatch{e: e}).snapshotWith(nil); len(rows) != 0 {
		t.Fatalf("未置顶的原生归档：%v", rows)
	}
	if err := PinSessions(e, []string{windowID}, true); err != nil {
		t.Fatal(err)
	}
	// 常规目录中的新副本只写了半截，仍应从归档副本读到原会话。
	partial := filepath.Join(e.Home, ".codex", "sessions", "2026", "12", "01", filepath.Base(path))
	if err := os.MkdirAll(filepath.Dir(partial), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(partial, nil, 0600); err != nil {
		t.Fatal(err)
	}
	if rows := (&SessionWatch{e: e}).snapshotWith(nil); len(rows) != 1 || rows[0]["file"] != path {
		t.Fatalf("空文件遮住了归档会话 %v", rows)
	}
	writeLinesForTest(t, partial, "{")
	if rows := (&SessionWatch{e: e}).snapshotWith(nil); len(rows) != 1 || rows[0]["pinned"] != true || rows[0]["id"] != windowID || rows[0]["file"] != path {
		t.Fatalf("未补回置顶：%v", rows)
	}
	var hits []SearchMatch
	_, err := SearchSessions(t.Context(), e, NewSummaryCache(), "原生归档正文", "", func(m SearchMatch) { hits = append(hits, m) })
	if err != nil || len(hits) != 1 || hits[0].Item != nil {
		t.Fatalf("置顶搜索：%v %v", hits, err)
	}
}

func TestWindowReplaysFirstInputAfterRewrite(t *testing.T) {
	for _, mode := range []string{"replace", "partial", "compressed"} {
		t.Run(mode, func(t *testing.T) {
			e := harness.NewEnvAt(t.TempDir(), "zeta")
			path := filepath.Join(e.Home, ".codex", "sessions", "2026", "12", "01", "rollout-2026-12-01T08-00-00-"+windowID+".jsonl")
			first := `{"timestamp":"2026-12-01T08:00:00Z","type":"event_msg","payload":{"type":"user_message","message":"开头"}}`
			pending := strings.Replace(first, "08:00", "08:01", 1)
			next := strings.Replace(first, "08:00", "08:02", 1)
			reply := `{"timestamp":"2026-12-01T08:03:00Z","type":"event_msg","payload":{"type":"task_complete","last_agent_message":"回复"}}`
			writeLinesForTest(t, path, first)
			(&SessionWatch{e: e}).snapshotWith(nil)
			writeLinesForTest(t, path, first, pending)
			(&SessionWatch{e: e}).snapshotWith(nil)
			if _, err := OrderSession(e, windowID, 2); err != nil {
				t.Fatal(err)
			}
			if mode == "partial" {
				if err := os.WriteFile(path, []byte(first+"\n"+pending+"\n"+next[:10]), 0600); err != nil {
					t.Fatal(err)
				}
				(&SessionWatch{e: e}).snapshotWith(nil)
			} else if err := os.Rename(path, path+".previous"); err != nil {
				t.Fatal(err)
			}
			if mode == "compressed" {
				enc, err := zstd.NewWriter(nil)
				if err != nil {
					t.Fatal(err)
				}
				defer enc.Close()
				if err := os.WriteFile(path+".zst", enc.EncodeAll([]byte(strings.Join([]string{first, pending, next, reply, ""}, "\n")), nil), 0600); err != nil {
					t.Fatal(err)
				}
			} else {
				writeLinesForTest(t, path, first, pending, next, reply)
			}
			want := float64(time.Date(2026, 12, 1, 8, 2, 0, 0, time.UTC).UnixMilli())
			for range 2 {
				if got := (&SessionWatch{e: e}).snapshotWith(nil); len(got) != 1 || got[0]["rank"] != want || got[0]["rank_rev"] != uint64(4) {
					t.Fatalf("没有按首次续聊时间上浮一次：%v", got)
				}
			}
		})
	}
}

func TestWindowDoesNotPublishFailedWrite(t *testing.T) {
	e := harness.NewEnvAt(t.TempDir(), "zeta")
	path := codexRolloutPath(e, windowID)
	writeLinesForTest(t, path, windowFirst)
	w := SessionWatch{e: e}
	base := w.snapshotWith(nil)[0]
	writeLinesForTest(t, path, windowFirst, windowNext)
	lock := e.Order + ".lock"
	if err := os.Rename(lock, lock+".saved"); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(lock, 0700); err != nil {
		t.Fatal(err)
	}
	if got := w.snapshotWith(nil)[0]; !w.retry || got["rank"] != base["rank"] || got["rank_rev"] != base["rank_rev"] {
		t.Fatalf("写入失败虚报位置：%v", got)
	}
	if err := os.Remove(lock); err != nil {
		t.Fatal(err)
	}
	if got := w.snapshotWith(nil)[0]; w.retry || got["rank_rev"] != uint64(2) || got["rank"] == base["rank"] {
		t.Fatalf("重试未生效：%v", got)
	}
}

func TestWindowCancelWhileWaitingForLock(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		e := harness.NewEnvAt(t.TempDir(), "zeta")
		path := codexRolloutPath(e, windowID)
		writeLinesForTest(t, path, windowFirst)
		(&SessionWatch{e: e}).snapshotWith(nil)
		before := fsutil.ReadText(e.Order)
		writeLinesForTest(t, path, windowFirst, windowNext)
		lock, err := os.OpenFile(e.Order+".lock", os.O_RDWR, 0)
		if err != nil {
			t.Fatal(err)
		}
		defer lock.Close()
		if err = syscall.Flock(int(lock.Fd()), syscall.LOCK_EX); err != nil {
			t.Fatal(err)
		}
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		done := make(chan SearchDone, 1)
		go func() {
			d, _ := SearchSessions(ctx, e, NewSummaryCache(), "新输入", "", func(SearchMatch) { t.Error("已取消的搜索不应返回结果") })
			done <- d
		}()
		synctest.Wait()
		if len(done) > 0 {
			t.Fatal("没有等锁")
		}
		cancel()
		synctest.Wait()
		if len(done) != 1 || (<-done).Complete || fsutil.ReadText(e.Order) != before {
			t.Fatal("取消时没有退出或写入了未完成的快照")
		}
	})
}

func TestWindowSameTimeReplayDoesNotBump(t *testing.T) {
	e := harness.NewEnvAt(t.TempDir(), "zeta")
	path := codexRolloutPath(e, windowID)
	writeLinesForTest(t, path, windowFirst, `{"timestamp":"2026-12-01T08:00:00Z","type":"event_msg","payload":{"type":"task_complete","last_agent_message":"回答"}}`)
	w := SessionWatch{e: e}
	first := w.snapshotWith(nil)[0]
	if err := os.Chtimes(path, time.Unix(2, 0), time.Unix(2, 0)); err != nil {
		t.Fatal(err)
	}
	if got := w.snapshotWith(nil)[0]; got["rank_rev"] != first["rank_rev"] || got["rank"] != first["rank"] {
		t.Fatal("重读同一毫秒的输入和回复产生了虚假续聊", got)
	}
}
