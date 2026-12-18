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
	"strings"
	"testing"

	"github.com/dzshzx/Zeta/helper/accounts"
	"github.com/dzshzx/Zeta/helper/internal/fsutil"
	"github.com/dzshzx/Zeta/helper/internal/proctest"
	"github.com/dzshzx/Zeta/helper/tests/contract/harness"
)

// serverRestartMark 是假 agy 收到 server restart 时在自己的 HOME 下写的记录：一行参数，一行带来的环境标记。
const serverRestartMark = "server-restarted"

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
	home, h := twoAgyAccounts(t)
	spawnFakeAgy(t, home, []string{"server", "run"}, "FAKE_AGY_REFUSE=1")
	var logged bytes.Buffer
	log.SetOutput(&logged)
	defer log.SetOutput(os.Stderr)
	if err := h.Switch(context.Background(), "agy-a"); err != nil {
		t.Fatalf("agy 拒绝重启时换号仍应成功：%v", err)
	}
	if !strings.Contains(logged.String(), "not restarted to protect work in flight") {
		t.Fatalf("应记下拒绝的原因：%q", logged.String())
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
