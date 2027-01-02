package agy

import (
	"bytes"
	"context"
	"errors"
	"io/fs"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/dzshzx/Zeta/helper/accounts"
	"github.com/dzshzx/Zeta/helper/internal/fsutil"
	"github.com/dzshzx/Zeta/helper/internal/proctest"
	"github.com/dzshzx/Zeta/helper/tests/contract/harness"
)

// serverRestartMark 是假 agy 收到 server restart 时在自己的 HOME 下写的记录：一行参数，一行带来的环境标记。
const (
	serverRestartMark = "server-restarted"
	serverStatusMark  = "server-status"
)

func resetStatusCache(t *testing.T) {
	t.Helper()
	clearCache := func() {
		serverStatusCache.mu.Lock()
		clear(serverStatusCache.entries)
		serverStatusCache.mu.Unlock()
	}
	clearCache()
	t.Cleanup(clearCache)
}

func fakeServerStatus() {
	if n := len(os.Args); n < 3 || !slices.Equal(os.Args[n-2:], []string{"server", "status"}) {
		return
	}
	if countFile := os.Getenv("FAKE_AGY_STATUS_COUNT_FILE"); countFile != "" {
		if f, err := os.OpenFile(countFile, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600); err == nil {
			_, _ = f.WriteString("hit\n")
			_ = f.Close()
		}
	}
	if sleepStr := os.Getenv("FAKE_AGY_STATUS_SLEEP_MS"); sleepStr != "" {
		if ms, err := strconv.Atoi(sleepStr); err == nil && ms > 0 {
			time.Sleep(time.Duration(ms) * time.Millisecond)
		}
	}
	if failFile := os.Getenv("FAKE_AGY_STATUS_FAIL_FILE"); failFile != "" {
		if _, err := os.Stat(failFile); err == nil {
			os.Stdout.WriteString("Status: unreachable\n")
			os.Exit(1)
		}
	}
	if os.Getenv("FAKE_AGY_RECORD_STATUS") != "" {
		_, seeded := os.LookupEnv(tokenSeededEnv)
		cwd, _ := os.Getwd()
		rec := strings.Join(os.Args[1:], " ") + "\nproxy=" + os.Getenv("HTTPS_PROXY") + " cwd=" + filepath.Base(cwd)
		if seeded {
			rec += " seeded"
		}
		if mark, ok := os.LookupEnv("ZETA_HOST"); ok {
			rec += " host=" + mark
		}
		_ = os.WriteFile(filepath.Join(os.Getenv("HOME"), serverStatusMark), []byte(rec), 0o600)
	}
	if out, ok := os.LookupEnv("FAKE_AGY_STATUS_OUT"); ok {
		os.Stdout.WriteString(out)
		if os.Getenv("FAKE_AGY_STATUS_FAIL") != "" {
			os.Exit(1)
		}
		os.Exit(0)
	}
	turns := os.Getenv("FAKE_AGY_ACTIVE_TURNS")
	if turns == "" {
		turns = "0"
	}
	os.Stdout.WriteString("Status: running\nActive turns: " + turns + "\n")
	os.Exit(0)
}

func statusRecord(t *testing.T, home string) string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(home, serverStatusMark))
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		t.Fatal(err)
	}
	return string(data)
}

func fakeServerRestart() {
	if n := len(os.Args); n < 3 || !slices.Equal(os.Args[n-2:], []string{"server", "restart"}) {
		return
	}
	if os.Getenv("FAKE_AGY_REFUSE") != "" {
		os.Stdout.WriteString("Active conversations (1):\nError: server was not restarted to protect work in flight\n")
		os.Exit(1)
	}
	_, seeded := os.LookupEnv(tokenSeededEnv)
	cwd, _ := os.Getwd()
	rec := strings.Join(os.Args[1:], " ") + "\nproxy=" + os.Getenv("HTTPS_PROXY") + " cwd=" + filepath.Base(cwd)
	if seeded {
		rec += " seeded"
	}
	if mark, ok := os.LookupEnv("ZETA_HOST"); ok {
		rec += " host=" + mark
	}
	_ = os.WriteFile(filepath.Join(os.Getenv("HOME"), serverRestartMark), []byte(rec), 0o600)
	os.Exit(0)
}

func restartRecord(t *testing.T, home string) string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(home, serverRestartMark))
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		t.Fatal(err)
	}
	return string(data)
}

// twoAgyAccounts 备好两个账号 agy-a、agy-b，在用的是 agy-b。
func twoAgyAccounts(t *testing.T) (string, *Host) {
	t.Helper()
	home, h := loggedInAgy(t)
	if _, err := h.PrepareLogin(context.Background()); err != nil {
		t.Fatal(err)
	}
	writeFakeToken(t, home, "opaque-oauth-token-beta")
	if name, err := h.FinishLogin(context.Background(), ""); err != nil || name != "agy-b" {
		t.Fatalf("FinishLogin = %q, %v", name, err)
	}
	return home, h
}

func TestSharedServerRestartedOnSwitch(t *testing.T) {
	resetStatusCache(t)
	home, h := twoAgyAccounts(t)
	other := t.TempDir()
	args := []string{"--add-dir=/w", "--log-file=/l/cli-server.log", "server", "run"}
	// server 是在某个 Zeta 托管的会话里、从工作区 ws 拉起的
	server := fakeAgyCmd(t, home, args, "HTTPS_PROXY=http://proxy.example:1", tokenSeededEnv+"=1", "ZETA_HOST=zeta/k")
	server.Dir = filepath.Join(t.TempDir(), "ws")
	if err := os.Mkdir(server.Dir, 0o755); err != nil {
		t.Fatal(err)
	}
	proctest.Start(t, server)
	spawnFakeAgy(t, other, args)
	if procs := h.Procs(); len(procs) != 0 {
		t.Fatalf("闲着的共享 server 不应挡换号：%+v", procs)
	}

	if err := h.Switch(context.Background(), "agy-a"); err != nil {
		t.Fatalf("Switch: %v", err)
	}
	// 原来的全局参数、环境（代理）与工作目录要带上，agy 自己加的日志参数、内部标记与 Zeta 的托管标记不带
	if got, want := restartRecord(t, home), "--add-dir=/w server restart\nproxy=http://proxy.example:1 cwd=ws"; got != want {
		t.Fatalf("重启命令 = %q，应为 %q", got, want)
	}
	if got := restartRecord(t, other); got != "" {
		t.Fatalf("不应重启别的家目录下的 server：%q", got)
	}
}

// 没有登录时 agy 会停掉旧 server 又起不来新的：切到中转和登录流程都先移走登录文件，这时不重启，登录完成后再重启。
func TestSharedServerKeptWhileLoggedOut(t *testing.T) {
	resetStatusCache(t)
	home, h := loggedInAgy(t)
	saveRelays(t, h, accounts.RelayInput{Name: "r1"})
	spawnFakeAgy(t, home, []string{"server"})
	if err := h.Switch(context.Background(), "r1"); err != nil {
		t.Fatal(err)
	}
	if _, err := h.PrepareLogin(context.Background()); err != nil {
		t.Fatal(err)
	}
	if got := restartRecord(t, home); got != "" {
		t.Fatalf("登录文件不在时不应重启：%q", got)
	}
	writeFakeToken(t, home, "opaque-oauth-token-beta")
	if _, err := h.FinishLogin(context.Background(), ""); err != nil {
		t.Fatal(err)
	}
	if got := restartRecord(t, home); !strings.HasPrefix(got, "server restart\n") {
		t.Fatalf("登录完成后应重启：%q", got)
	}
}

func TestSharedServerRefusingRestartDoesNotFailSwitch(t *testing.T) {
	resetStatusCache(t)
	home, h := twoAgyAccounts(t)
	spawnFakeAgy(t, home, []string{"server", "run"}, "FAKE_AGY_REFUSE=1")
	var logged bytes.Buffer
	log.SetOutput(&logged)
	defer log.SetOutput(os.Stderr)
	if err := h.Switch(context.Background(), "agy-a"); err != nil {
		t.Fatalf("agy 拒绝重启时换号仍应成功：%v", err)
	}
	if !strings.Contains(logged.String(), "not restarted to protect work in flight") ||
		!strings.Contains(logged.String(), "exit status 1") ||
		!strings.Contains(logged.String(), "账号已切换") ||
		!strings.Contains(logged.String(), "agy server restart") {
		t.Fatalf("应记下清晰的保护性拒绝原因、退出错误与后续操作提示：%q", logged.String())
	}
}

func TestIsSharedServerRestartRefused(t *testing.T) {
	if !isSharedServerRestartRefused("Active conversations (1):\nError: server was not restarted to protect work in flight\n") {
		t.Fatal("保护性拒绝明确文案应返回 true")
	}
	if isSharedServerRestartRefused("Active conversations (1):\nError: permission denied\n") {
		t.Fatal("仅含活跃会话计数但无保护性拒绝文案的普通错误不应误判为保护性拒绝")
	}
}

// 共享 server 执行命令时派生的沙箱进程，命令行与独立终端一样是裸 agy，不算会话进程。
func TestCommandSandboxIsNotASession(t *testing.T) {
	home, h := loggedInAgy(t)
	sandbox := fakeAgyCmd(t, home, nil)
	sandbox.Env = append(sandbox.Env, "_EXEBOX_SBOXSERVE=1")
	proctest.Start(t, sandbox)
	terminal, _ := proctest.Start(t, fakeAgyCmd(t, home, nil))

	if procs := h.Procs(); len(procs) != 1 || procs[0].PID != terminal {
		t.Fatalf("只应有独立终端 %d：%+v", terminal, procs)
	}
}

// 共享 server 托管的会话还在回答时挡住换号（重启会打断那一轮）；它持有几把会话锁都只算一个进程。
func TestSharedServerBlocksSwitchWhileAnswering(t *testing.T) {
	resetStatusCache(t)
	sqlite := fsutil.SQLite3Path()
	harness.Require(t, "sqlite3", sqlite != "")
	home, h := loggedInAgy(t)
	ids := []string{"11111111-2222-4333-8444-555555555555", "66666666-2222-4333-8444-555555555555"}
	db := filepath.Join(AgyDir(home), "conversation_summaries.db")
	sql := func(text string) {
		t.Helper()
		if out, err := exec.Command(sqlite, db, text).CombinedOutput(); err != nil {
			t.Fatalf("sqlite3: %v %s", err, out)
		}
	}
	sql(`CREATE TABLE conversation_summaries (conversation_id text PRIMARY KEY, title text NOT NULL DEFAULT "", preview text NOT NULL DEFAULT "",
		step_count integer NOT NULL DEFAULT 0, last_modified_time datetime NOT NULL, workspace_uris text NOT NULL, status text NOT NULL DEFAULT "",
		parent_conversation_id text NOT NULL DEFAULT "", not_fully_idle numeric NOT NULL DEFAULT false, killed numeric NOT NULL DEFAULT false, last_user_input_time datetime NOT NULL);
		INSERT INTO conversation_summaries (conversation_id, last_modified_time, workspace_uris, status, not_fully_idle, last_user_input_time) VALUES
		('` + ids[0] + `','2026-12-18 01:00:00+00:00','[]','CASCADE_RUN_STATUS_IDLE',0,'2026-12-18 01:00:00+00:00'),
		('` + ids[1] + `','2026-12-18 01:00:00+00:00','[]','CASCADE_RUN_STATUS_RUNNING',1,'2026-12-18 01:00:00+00:00');`)

	// 前一个有终端附着，server 持有会话锁；后一个没人附着、在后台接着跑，server 只开着会话库
	cmd := fakeAgyCmd(t, home, []string{"--log-file=/l", "server", "run"})
	for _, path := range []string{filepath.Join("presence", ids[0]+".lock"), filepath.Join("conversations", ids[1]+".db")} {
		path = filepath.Join(AgyDir(home), path)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		f, err := os.Create(path)
		if err != nil {
			t.Fatal(err)
		}
		defer f.Close()
		cmd.ExtraFiles = append(cmd.ExtraFiles, f)
	}
	pid, _ := proctest.Start(t, cmd)

	procs := h.Procs()
	if len(procs) != 1 || procs[0].PID != pid || !procs[0].Busy() || procs[0].Owner != "" {
		t.Fatalf("正在回答的共享 server 应算 1 个忙的阻碍：%+v", procs)
	}
	sql(`UPDATE conversation_summaries SET status = 'CASCADE_RUN_STATUS_RUNNING', not_fully_idle = 1 WHERE conversation_id = '` + ids[0] + `';
		UPDATE conversation_summaries SET status = 'CASCADE_RUN_STATUS_IDLE', not_fully_idle = 0 WHERE conversation_id = '` + ids[1] + `';`)
	if procs := h.Procs(); len(procs) != 1 || procs[0].PID != pid {
		t.Fatalf("有终端附着的会话在回答也应挡住：%+v", procs)
	}
	sql(`UPDATE conversation_summaries SET status = 'CASCADE_RUN_STATUS_IDLE', not_fully_idle = 0;`)
	if procs := h.Procs(); len(procs) != 0 {
		t.Fatalf("回答完后不应再挡：%+v", procs)
	}
}

func TestParseSharedServerActive(t *testing.T) {
	for _, tc := range []struct {
		name string
		out  string
		want bool
	}{
		{"零活跃轮次", "Status: running\nActive turns: 0\n", false},
		{"存在活跃轮次", "Status: running\nActive turns: 2\n  - conv-1\n", true},
		{"存在活跃会话列表", "Active conversations (1):\n  - conv-1 (running)\n", true},
		{"零活跃会话", "Active conversations (0):\n", false},
		{"不可达", "Status: unreachable (pid 123)\n", false},
		{"空输出", "", false},
	} {
		if got := parseSharedServerActive(tc.out); got != tc.want {
			t.Errorf("%s: parseSharedServerActive(%q) = %v, want %v", tc.name, tc.out, got, tc.want)
		}
	}
}

// 1.6.2 共享 server 仅在内存中有运行中后台任务或子代理（SQLite 摘要库空闲/缺失）时，经 agy server status 兜底拦住换号。
func TestSharedServerBlocksSwitchOnStatusProbeActiveTasks(t *testing.T) {
	resetStatusCache(t)
	home, h := twoAgyAccounts(t)
	args := []string{"--add-dir=/w", "--log-file=/l/cli-server.log", "server", "run"}
	server := fakeAgyCmd(t, home, args,
		"HTTPS_PROXY=http://proxy.example:1",
		tokenSeededEnv+"=1",
		"ZETA_HOST=zeta/k",
		"FAKE_AGY_RECORD_STATUS=1",
		"FAKE_AGY_ACTIVE_TURNS=1",
	)
	server.Dir = filepath.Join(t.TempDir(), "ws")
	if err := os.Mkdir(server.Dir, 0o755); err != nil {
		t.Fatal(err)
	}
	pid, _ := proctest.Start(t, server)

	procs := h.Procs()
	if len(procs) != 1 || procs[0].PID != pid || !procs[0].Busy() || procs[0].Kind != "server" {
		t.Fatalf("status 探测报活跃任务时应拦住换号：%+v", procs)
	}
	if got, want := statusRecord(t, home), "--add-dir=/w server status\nproxy=http://proxy.example:1 cwd=ws"; got != want {
		t.Fatalf("status 命令/环境不符：%q，want %q", got, want)
	}
	if err := h.Switch(context.Background(), "agy-a"); err == nil {
		t.Fatal("共享 server 存在内存态活跃任务时 Switch 应被拦住")
	}
}

// 共享 server 托管的父会话本身已 IDLE，但后代子代理仍在运行或等待用户确认（且子代理 .db 未打开）时也应拦住换号。
func TestSharedServerBlocksSwitchOnRunningChildSubagent(t *testing.T) {
	resetStatusCache(t)
	sqlite := fsutil.SQLite3Path()
	harness.Require(t, "sqlite3", sqlite != "")
	home, h := loggedInAgy(t)
	parentID := "11111111-2222-4333-8444-555555555555"
	childID := "22222222-2222-4333-8444-555555555555"
	db := filepath.Join(AgyDir(home), "conversation_summaries.db")
	sql := func(text string) {
		t.Helper()
		if out, err := exec.Command(sqlite, db, text).CombinedOutput(); err != nil {
			t.Fatalf("sqlite3: %v %s", err, out)
		}
	}
	sql(`CREATE TABLE conversation_summaries (conversation_id text PRIMARY KEY, title text NOT NULL DEFAULT "", preview text NOT NULL DEFAULT "",
		step_count integer NOT NULL DEFAULT 0, last_modified_time datetime NOT NULL, workspace_uris text NOT NULL, status text NOT NULL DEFAULT "",
		parent_conversation_id text NOT NULL DEFAULT "", not_fully_idle numeric NOT NULL DEFAULT false, killed numeric NOT NULL DEFAULT false, last_user_input_time datetime NOT NULL);
		INSERT INTO conversation_summaries (conversation_id, last_modified_time, workspace_uris, status, parent_conversation_id, not_fully_idle, last_user_input_time) VALUES
		('` + parentID + `','2026-12-22 01:00:00+00:00','[]','CASCADE_RUN_STATUS_IDLE','',0,'2026-12-22 01:00:00+00:00'),
		('` + childID + `','2026-12-22 01:00:05+00:00','[]','CASCADE_RUN_STATUS_RUNNING','` + parentID + `',0,'2026-12-22 01:00:00+00:00');`)

	// server 仅持有父会话锁，不打开子代理 .db；并关闭 status 探测以证实本地后代检测独立命中。
	origProbe := sharedServerStatusProbe
	sharedServerStatusProbe = func(context.Context, string, sharedServerProc) bool { return false }
	t.Cleanup(func() { sharedServerStatusProbe = origProbe })

	cmd := fakeAgyCmd(t, home, []string{"--log-file=/l", "server", "run"})
	lockPath := filepath.Join(AgyDir(home), "presence", parentID+".lock")
	if err := os.MkdirAll(filepath.Dir(lockPath), 0o755); err != nil {
		t.Fatal(err)
	}
	f, err := os.Create(lockPath)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	cmd.ExtraFiles = append(cmd.ExtraFiles, f)
	pid, _ := proctest.Start(t, cmd)

	if procs := h.Procs(); len(procs) != 1 || procs[0].PID != pid || !procs[0].Busy() {
		t.Fatalf("后代子代理 RUNNING 时应拦住换号：%+v", procs)
	}
	sql(`UPDATE conversation_summaries SET status = 'CASCADE_RUN_STATUS_WAITING_FOR_USER' WHERE conversation_id = '` + childID + `';`)
	if procs := h.Procs(); len(procs) != 1 || procs[0].PID != pid || !procs[0].Busy() {
		t.Fatalf("后代子代理 WAITING_FOR_USER 时应拦住换号：%+v", procs)
	}
	sql(`UPDATE conversation_summaries SET status = 'CASCADE_RUN_STATUS_IDLE', not_fully_idle = 0 WHERE conversation_id = '` + childID + `';`)
	if procs := h.Procs(); len(procs) != 0 {
		t.Fatalf("后代子代理空闲后不应再挡：%+v", procs)
	}
}

// 短 TTL 缓存：换号前高频轮询同一共享 server 进程时，TTL 内仅同步 fork 一次 server status。
func TestSharedServerStatusProbeCachesWithinTTL(t *testing.T) {
	resetStatusCache(t)
	home, h := loggedInAgy(t)
	countFile := filepath.Join(t.TempDir(), "status-hits")
	proctest.Start(t, fakeAgyCmd(t, home, []string{"server", "run"},
		"FAKE_AGY_STATUS_COUNT_FILE="+countFile,
		"FAKE_AGY_ACTIVE_TURNS=1",
	))

	for range 4 {
		procs := h.Procs()
		if len(procs) != 1 || !procs[0].Busy() || procs[0].Kind != "server" {
			t.Fatalf("活跃探针结果异常：%+v", procs)
		}
	}
	raw, err := os.ReadFile(countFile)
	if err != nil {
		t.Fatal(err)
	}
	if hits := len(strings.Split(strings.TrimSpace(string(raw)), "\n")); hits != 1 {
		t.Fatalf("TTL 内应仅执行 1 次外部 status 探测，实际执行 %d 次", hits)
	}
}

// 探针遇到短暂错误/不可达时不得负缓存；非零退出码但输出显式报告活跃计数时仍须判忙并可缓存。
func TestSharedServerStatusProbeNoNegativeCacheAndActiveOnError(t *testing.T) {
	resetStatusCache(t)
	home, h := loggedInAgy(t)
	countFile := filepath.Join(t.TempDir(), "status-hits")
	failFile := filepath.Join(t.TempDir(), "fail-flag")
	if err := os.WriteFile(failFile, []byte("1"), 0o600); err != nil {
		t.Fatal(err)
	}
	proctest.Start(t, fakeAgyCmd(t, home, []string{"server", "run"},
		"FAKE_AGY_STATUS_COUNT_FILE="+countFile,
		"FAKE_AGY_STATUS_FAIL_FILE="+failFile,
		"FAKE_AGY_ACTIVE_TURNS=1",
	))

	// 1. 首次探测失败不应写入负缓存。
	if procs := h.Procs(); len(procs) != 0 {
		t.Fatalf("探针失败无活跃输出时不应判忙：%+v", procs)
	}
	// 2. 故障解除后在 TTL 内立即重扫必须重新探测并命中活跃。
	if err := os.Remove(failFile); err != nil {
		t.Fatal(err)
	}
	if procs := h.Procs(); len(procs) != 1 || !procs[0].Busy() || procs[0].Kind != "server" {
		t.Fatalf("故障解除后不得受负缓存影响，应立即判忙：%+v", procs)
	}
	// 3. 紧接着第三次查询命中正缓存，不再新增外部进程执行。
	if procs := h.Procs(); len(procs) != 1 || !procs[0].Busy() {
		t.Fatalf("正缓存命中结果异常：%+v", procs)
	}
	raw, err := os.ReadFile(countFile)
	if err != nil {
		t.Fatal(err)
	}
	if hits := len(strings.Split(strings.TrimSpace(string(raw)), "\n")); hits != 2 {
		t.Fatalf("预期先失败 1 次 + 恢复后成功 1 次共 2 次探测，实际 %d 次", hits)
	}

	// 4. 非零退出码但输出明确含活跃计数时仍判忙。
	resetStatusCache(t)
	home2, h2 := loggedInAgy(t)
	proctest.Start(t, fakeAgyCmd(t, home2, []string{"server", "run"},
		"FAKE_AGY_STATUS_OUT=Active conversations (1):\nwarning\n",
		"FAKE_AGY_STATUS_FAIL=1",
	))
	if procs := h2.Procs(); len(procs) != 1 || !procs[0].Busy() || procs[0].Kind != "server" {
		t.Fatalf("非零退出但输出明确报告活跃会话时仍应判忙：%+v", procs)
	}
}

// List / Switch 在外部 agy server status 慢探测期间应立即响应调用方 ctx 取消，不拖满 serverStatusTimeout。
func TestSharedServerStatusProbeRespectsContextCancel(t *testing.T) {
	resetStatusCache(t)
	home, h := twoAgyAccounts(t)
	proctest.Start(t, fakeAgyCmd(t, home, []string{"server", "run"},
		"FAKE_AGY_STATUS_SLEEP_MS=2500",
		"FAKE_AGY_ACTIVE_TURNS=0",
	))

	start := time.Now()
	ctx, cancel := context.WithTimeout(context.Background(), 150*time.Millisecond)
	defer cancel()
	_, err := h.List(ctx)
	elapsed := time.Since(start)
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("List(ctx) 应返回 DeadlineExceeded，实得 %v", err)
	}
	if elapsed > 1500*time.Millisecond {
		t.Fatalf("List(ctx) 取消耗时过长（未及时中断 status 探针）：%v", elapsed)
	}

	start = time.Now()
	ctx2, cancel2 := context.WithTimeout(context.Background(), 150*time.Millisecond)
	defer cancel2()
	err = h.Switch(ctx2, "agy-a")
	elapsed = time.Since(start)
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("Switch(ctx) 应返回 DeadlineExceeded，实得 %v", err)
	}
	if elapsed > 1500*time.Millisecond {
		t.Fatalf("Switch(ctx) 取消耗时过长（未及时中断 status 探针）：%v", elapsed)
	}
}
