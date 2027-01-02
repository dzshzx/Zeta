package main

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/dzshzx/Zeta/helper/agystore"
	"github.com/dzshzx/Zeta/helper/conv"
	"github.com/dzshzx/Zeta/helper/internal/acctrpc"
	"github.com/dzshzx/Zeta/helper/internal/fsutil"
	"github.com/dzshzx/Zeta/helper/internal/harness"
	"github.com/dzshzx/Zeta/helper/internal/sessions"
	"github.com/dzshzx/Zeta/helper/internal/storage"
	"github.com/dzshzx/Zeta/helper/transcript"
)

type (
	obj = fsutil.Obj
	env = harness.Env
)

var (
	asString = fsutil.AsString
	newEnvAt = harness.NewEnvAt
	lexists  = fsutil.Lexists
)

func asObj(v any) obj {
	m, _ := v.(obj)
	return m
}

func asList(v any) []any {
	l, _ := v.([]any)
	return l
}

func snapshotSessions(t *testing.T, e *env) []obj {
	t.Helper()
	gotCh := make(chan []obj, 1)
	w := sessions.StartSessionWatch(e, sessions.WatchOptions{Debounce: 20 * time.Millisecond, Poll: time.Hour}, func(v any) error {
		if m, ok := v.(obj); ok {
			if raw, ok := m["upsert"].([]obj); ok {
				select {
				case gotCh <- raw:
				default:
				}
			}
		}
		return nil
	})
	defer w.Close()
	select {
	case rows := <-gotCh:
		return rows
	case <-time.After(5 * time.Second):
		t.Fatal("等待会话列表快照超时")
		return nil
	}
}

func newStorageCtx(e *env, keep []string) *storage.Ctx {
	return storage.NewCtx(e.StorageHostPaths(), keep)
}

func scanStorage(e *env, keep []string) storage.Report {
	r, _ := storage.ScanContext(context.Background(), e.StorageHostPaths(), harness.StorageProviders(), keep)
	return r
}

func storageSessions(e *env, project string, keep []string) (storage.ProjectUsage, error) {
	return storage.SessionsContext(context.Background(), e.StorageHostPaths(), harness.StorageProviders(), project, keep)
}

func cleanStorage(e *env, key string, keep []string) storage.Cleaned {
	r, _ := storage.CleanContext(context.Background(), e.StorageHostPaths(), harness.StorageProviders(), key, keep)
	return r
}

func cleanedKeys(t *testing.T, e *env, kind string) map[string]bool {
	t.Helper()
	for _, d := range storage.AllPlans(harness.StorageProviders()) {
		if d.Key == kind {
			p := d.Plan(newStorageCtx(e, nil))
			out := make(map[string]bool, len(p.Items))
			for _, it := range p.Items {
				out[it.Name] = true
			}
			return out
		}
	}
	t.Fatalf("unknown storage plan %q", kind)
	return nil
}

func mustAccounts(t *testing.T, e *env, method, params string) obj {
	t.Helper()
	v, err := acctrpc.Handle(context.Background(), harness.AccountsResolver(e), method, "zh-Hans", json.RawMessage(params))
	if err != nil {
		t.Fatalf("%s(%s): %v", method, params, err)
	}
	return jsonObj(t, v)
}

func currentName(list obj) string {
	return asString(asObj(list["current"])["name"])
}

func codexPath(e *env, id string) string {
	return filepath.Join(e.Home, ".codex", "sessions", "2026", "12", "01", "rollout-2026-12-01T08-00-00-"+id+".jsonl")
}

func agyPath(e *env, id string) string {
	return agystore.TranscriptPath(e.Agy, id)
}

var agyDBBump int64

// setAgyStatus 在 e.Agy/conversation_summaries.db 中写入指定会话的运行态（"idle" 或 "busy"），
// 并推进文件修改时刻确保 agystore 缓存失效。
func setAgyStatus(t *testing.T, e *env, session, status string) {
	t.Helper()
	if err := os.MkdirAll(e.Agy, 0o755); err != nil {
		t.Fatal(err)
	}
	db := filepath.Join(e.Agy, "conversation_summaries.db")
	runStatus := "CASCADE_RUN_STATUS_IDLE"
	notIdle := "0"
	if status == "busy" {
		runStatus = "CASCADE_RUN_STATUS_RUNNING"
		notIdle = "1"
	}
	sql := `CREATE TABLE IF NOT EXISTS conversation_summaries (
  conversation_id text PRIMARY KEY, title text NOT NULL DEFAULT "", preview text NOT NULL DEFAULT "",
  step_count integer NOT NULL DEFAULT 0, last_modified_time datetime NOT NULL, workspace_uris text NOT NULL,
  status text NOT NULL DEFAULT "", parent_conversation_id text NOT NULL DEFAULT "",
  not_fully_idle numeric NOT NULL DEFAULT false, killed numeric NOT NULL DEFAULT false,
  last_user_input_time datetime NOT NULL);
INSERT OR REPLACE INTO conversation_summaries
  (conversation_id, title, preview, step_count, last_modified_time, workspace_uris, status, parent_conversation_id, not_fully_idle, last_user_input_time)
VALUES ('` + fsutil.QuoteSQL(session) + `', '', '', 1, '2026-12-01 08:00:00+00:00', '[]', '` + runStatus + `', '', ` + notIdle + `, '2026-12-01 08:00:00+00:00');`
	sqliteBin, err := exec.LookPath("sqlite3")
	if err != nil {
		t.Fatalf("sqlite3 not found: %v", err)
	}
	if out, err := exec.Command(sqliteBin, db, sql).CombinedOutput(); err != nil {
		t.Fatalf("sqlite3 %s: %v\n%s", db, err, out)
	}
	agyDBBump++
	mt := time.Now().Add(time.Duration(agyDBBump) * time.Second)
	_ = os.Chtimes(db, mt, mt)
}

func writeFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func writeLines(t *testing.T, path string, lines ...string) {
	t.Helper()
	writeFile(t, path, strings.Join(lines, "\n")+"\n")
}

func age(t *testing.T, path string, ago time.Duration) {
	t.Helper()
	when := time.Now().Add(-ago)
	if err := os.Chtimes(path, when, when); err != nil {
		t.Fatal(err)
	}
}

func testEnv(t *testing.T) *env {
	t.Helper()
	e := harness.NewEnvAt(t.TempDir(), "zeta")
	e.TmpDir = t.TempDir()
	return e
}

func mustHistory(t *testing.T, e *env, req conv.HistoryRequest) conv.HistoryResult {
	t.Helper()
	res, err := sessions.ReadHistory(e, req)
	if err != nil {
		t.Fatalf("history %+v: %v", req, err)
	}
	return res
}

func msgText(m *transcript.Message) string {
	if m == nil {
		return ""
	}
	if m.Content.Blocks == nil {
		return m.Content.Text
	}
	var parts []string
	for _, b := range m.Content.Blocks {
		if b.Type == "text" {
			parts = append(parts, b.Text)
		}
	}
	return strings.Join(parts, "|")
}

func jsonObj(t *testing.T, v any) obj {
	t.Helper()
	data, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.UseNumber()
	var m obj
	if err := dec.Decode(&m); err != nil {
		t.Fatalf("not a JSON object: %s", data)
	}
	return m
}

func num(t *testing.T, v any) int64 {
	t.Helper()
	n, ok := v.(json.Number)
	if !ok {
		t.Fatalf("not a number: %#v", v)
	}
	i, err := n.Int64()
	if err != nil {
		t.Fatal(err)
	}
	return i
}

// stub 起一个命令行里带 agy 的脚本 body（第一个参数是 dir），另加环境变量 env，返回 pid 和它退出后关闭的通道。
// 测试本身跑在 Zeta 托管进程里时会继承它的记号（harness.HostMark），这里去掉，只留 env 里给的。
func stub(t *testing.T, body, dir string, extraArgs []string, env ...string) (int, <-chan struct{}) {
	t.Helper()
	script := filepath.Join(t.TempDir(), "agy")
	writeFile(t, script, "#!/bin/bash\n"+body)
	if err := os.Chmod(script, 0o755); err != nil {
		t.Fatal(err)
	}
	args := append([]string{dir}, extraArgs...)
	cmd := exec.Command(script, args...)
	// 跑测试的环境自己的 ZETA_HOST、SSH_CONNECTION 不传给假进程：要的由 env 给
	for _, kv := range os.Environ() {
		if !strings.HasPrefix(kv, harness.HostMark+"=") && !strings.HasPrefix(kv, "SSH_CONNECTION=") {
			cmd.Env = append(cmd.Env, kv)
		}
	}
	cmd.Env = append(cmd.Env, env...)
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	done := make(chan struct{})
	go func() { _ = cmd.Wait(); close(done) }()
	t.Cleanup(func() { _ = cmd.Process.Kill(); <-done })
	return cmd.Process.Pid, done
}

// trappedLock 起一个持有 <e.Agy>/presence/<session>.lock 文件描述符、argv[0]=="agy" 的单进程假 agy，设好信号屏蔽并就绪后返回。
func trappedLock(t *testing.T, e *env, session, status, trap string, env ...string) (int, <-chan struct{}) {
	t.Helper()
	presenceDir := filepath.Join(e.Agy, "presence")
	if err := os.MkdirAll(presenceDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if status != "" {
		setAgyStatus(t, e, session, status)
	}
	ready := filepath.Join(t.TempDir(), "ready")
	lockPath := filepath.Join(presenceDir, session+".lock")
	body := trap + "\nexec 9> \"$2\"\n: > \"$1\"\nexec -a agy sleep 300\n"
	pid, done := stub(t, body, ready, []string{lockPath}, env...)
	waitFile(t, ready)
	waitFor(t, func() bool {
		a, _ := fsutil.ProcArgv(pid)
		return len(a) > 0 && string(a[0]) == "agy"
	})
	return pid, done
}

// agyTerminal 起一个模拟终端里的 agy 进程：持有 presence/<session>.lock，收到 SIGINT 就退出，stubborn 为真时忽略 SIGINT。
func agyTerminal(t *testing.T, e *env, session, status string, stubborn bool, env ...string) (int, <-chan struct{}) {
	t.Helper()
	trap := ":"
	if stubborn {
		trap = "trap '' INT"
	}
	return trappedLock(t, e, session, status, trap, env...)
}

// agyProc 起一个持有 presence/<session>.lock 的假 agy 进程，ignoreTerm 为真时忽略 SIGTERM。
func agyProc(t *testing.T, e *env, session, status string, ignoreTerm bool, env ...string) (int, <-chan struct{}) {
	t.Helper()
	trap := ":"
	if ignoreTerm {
		trap = "trap '' TERM"
	}
	return trappedLock(t, e, session, status, trap, env...)
}

func waitFile(t *testing.T, path string) {
	t.Helper()
	waitFor(t, func() bool { _, err := os.Stat(path); return err == nil })
}

func waitFor(t *testing.T, cond func() bool) {
	t.Helper()
	for deadline := time.Now().Add(30 * time.Second); time.Now().Before(deadline); time.Sleep(10 * time.Millisecond) {
		if cond() {
			return
		}
	}
	t.Fatal("等了 30 秒没等到")
}

func stillUp(done <-chan struct{}) bool {
	select {
	case <-done:
		return false
	default:
		return true
	}
}

func searched(t *testing.T, e *env, query string) ([]obj, sessions.SearchDone, error) {
	t.Helper()
	return searchedWithCache(t, e, sessions.NewSummaryCache(), query)
}

func searchedWithCache(t *testing.T, e *env, cache *sessions.SummaryCache, query string) ([]obj, sessions.SearchDone, error) {
	t.Helper()
	var found []obj
	done, err := sessions.SearchSessions(context.Background(), e, cache, query, "", func(m sessions.SearchMatch) {
		found = append(found, jsonObj(t, m))
	})
	return found, done, err
}
