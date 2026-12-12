package main

// serve 的 accounts.*、quota.*：直接调入口 handleAccounts，在临时 HOME 里真改登录状态。
// 登录状态是假的：邮箱用 example.com，令牌是随手写的字符串。

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/dzshzx/Zeta/helper/accounts"
	"github.com/dzshzx/Zeta/helper/core"
	"github.com/dzshzx/Zeta/helper/internal/acctrpc"
	"github.com/dzshzx/Zeta/helper/internal/harness"
)

// accountsHome 摆好一个临时 HOME，登录 uuid-a。
func accountsHome(t *testing.T) *env {
	t.Helper()
	home := t.TempDir()
	fakeLogin(t, home, "uuid-a", "a@example.com")
	return newEnvAt(home, "zeta")
}

func fakeLogin(t *testing.T, home, uuid, email string) {
	t.Helper()
	writeFile(t, filepath.Join(home, ".claude.json"),
		`{"oauthAccount":{"accountUuid":"`+uuid+`","emailAddress":"`+email+`"}}`)
	writeFile(t, filepath.Join(home, ".claude/.credentials.json"),
		`{"claudeAiOauth":{"accessToken":"fake-`+uuid+`","refreshToken":"fake-r-`+uuid+`","subscriptionType":"max"}}`)
}

// callAccounts 调一个方法，结果按 JSON 读出来（同客户端收到的样子）。
func callAccounts(t *testing.T, e *env, method, params string) (obj, error) {
	t.Helper()
	result, err := acctrpc.Handle(context.Background(), harness.AccountsResolver(e), method, "", json.RawMessage(params))
	if err != nil {
		return nil, err
	}
	data, err := json.Marshal(result)
	if err != nil {
		t.Fatal(err)
	}
	var m obj
	if err := json.Unmarshal(data, &m); err != nil {
		t.Fatal(err)
	}
	return m, nil
}

func mustAccounts(t *testing.T, e *env, method, params string) obj {
	t.Helper()
	m, err := callAccounts(t, e, method, params)
	if err != nil {
		t.Fatalf("%s：%v", method, err)
	}
	return m
}

func currentName(m obj) any {
	cur, _ := m["current"].(map[string]any)
	if cur == nil {
		return nil
	}
	return cur["name"]
}

func TestServeAccounts(t *testing.T) {
	e := accountsHome(t)
	home := e.Home
	list := mustAccounts(t, e, "accounts.list", `{"id":1,"method":"accounts.list"}`)
	if currentName(list) != "claude-a" || len(list["accounts"].([]any)) != 1 || len(list["procs"].([]any)) != 0 {
		t.Fatalf("list：%v", list)
	}
	if got := mustAccounts(t, e, "accounts.prepare_login", ``); got["name"] != "claude-b" {
		t.Fatalf("prepare_login：%v", got)
	}
	fakeLogin(t, home, "uuid-b", "b@example.com")
	mustAccounts(t, e, "accounts.switch", `{"name":"claude-a"}`)
	list = mustAccounts(t, e, "accounts.list", ``)
	if currentName(list) != "claude-a" || len(list["accounts"].([]any)) != 2 {
		t.Fatalf("换回以后：%v", list)
	}
	mustAccounts(t, e, "accounts.remove", `{"name":"claude-b"}`)

	// 认得出的出错带代号
	_, err := callAccounts(t, e, "accounts.switch", `{"name":"claude-b"}`)
	var coded interface{ Code() string }
	if !errors.As(err, &coded) || coded.Code() != "no_account" {
		t.Fatalf("换到删掉的号：%v", err)
	}
	if _, err := callAccounts(t, e, "accounts.nope", ``); err == nil || !strings.Contains(err.Error(), "unknown method") {
		t.Fatalf("不认识的方法：%v", err)
	}
	if _, err := callAccounts(t, e, "accounts.list", `[1]`); err == nil {
		t.Fatal("参数不是对象时要报错")
	}
}

// 入口可以并发调用（serve 把慢的请求放进 goroutine）：同时来的请求各自答得和一个一个来时一样。
func TestServeAccountsConcurrent(t *testing.T) {
	e := accountsHome(t)
	methods := []string{"accounts.list", "quota.get"}
	answer := func(method string) (string, error) {
		result, err := acctrpc.Handle(context.Background(), harness.AccountsResolver(e), method, "", nil)
		if err != nil {
			return "", err
		}
		data, err := json.Marshal(result)
		return string(data), err
	}
	var wg sync.WaitGroup
	got := make(chan [2]string, 8*len(methods))
	errs := make(chan error, 8*len(methods))
	for range 8 {
		wg.Go(func() {
			for _, m := range methods {
				if a, err := answer(m); err != nil {
					errs <- fmt.Errorf("%s：%w", m, err)
				} else {
					got <- [2]string{m, a}
				}
			}
		})
	}
	wg.Wait()
	close(errs)
	close(got)
	for err := range errs {
		t.Error(err)
	}
	want := map[string]string{}
	for _, m := range methods {
		a, err := answer(m)
		if err != nil {
			t.Fatalf("%s：%v", m, err)
		}
		want[m] = a
	}
	if list := mustAccounts(t, e, "accounts.list", ``); currentName(list) != "claude-a" || len(list["accounts"].([]any)) != 1 {
		t.Fatalf("list：%v", list)
	}
	n := 0
	for g := range got {
		n++
		if g[1] != want[g[0]] {
			t.Errorf("%s 并发时答的 %s，一个一个来时答的 %s", g[0], g[1], want[g[0]])
		}
	}
	if n != 8*len(methods) {
		t.Errorf("答了 %d 个，应为 %d", n, 8*len(methods))
	}
}

const serveUsage = `{"subscription_type":"max","rate_limits_available":true,"rate_limits":{"limits":[
 {"kind":"weekly_all","group":"weekly","percent":86,"severity":"warning","resets_at":"2099-11-21T17:00:00Z","is_active":true}]}}`

func TestServeQuota(t *testing.T) {
	e := accountsHome(t)
	home := e.Home
	if got := mustAccounts(t, e, "quota.get", ``); got["snapshot"] != nil {
		t.Fatalf("还没有数：%v", got)
	}
	got := mustAccounts(t, e, "quota.usage", `{"response":`+serveUsage+`}`)
	snap, _ := got["snapshot"].(map[string]any)
	if got["fresh"] != true || snap == nil || snap["subscription"] != "max" {
		t.Fatalf("usage：%v", got)
	}
	windows := mustAccounts(t, e, "quota.get", ``)["snapshot"].(map[string]any)["windows"].([]any)
	if w := windows[0].(map[string]any); w["label"] != "每周 · 全部模型" || w["used"] != 0.86 || w["severity"] != "warning" {
		t.Fatalf("get：%v", w)
	}
	got = mustAccounts(t, e, "quota.event", `{"info":{"status":"allowed","unifiedWindows":{"five_hour":{"utilization":0.3,"resetsAt":1795057510,"status":"allowed"}}}}`)
	if got["changed"] != true || len(got["snapshot"].(map[string]any)["windows"].([]any)) != 2 {
		t.Fatalf("event：%v", got)
	}
	// 换了号读不到上一个号的
	fakeLogin(t, home, "uuid-b", "b@example.com")
	if got := mustAccounts(t, e, "quota.get", ``); got["snapshot"] != nil {
		t.Fatalf("新号：%v", got)
	}
	if _, err := callAccounts(t, e, "quota.usage", `{"response":{"models":[]}}`); err == nil {
		t.Fatal("不是额度的应答要报错")
	}
}

// 经 serve 走一遍：请求和 id、method 平级带参数，答的 zeta_reply 带 result；出错带 code；慢的请求不挡 ping。
func TestServeAccountsOverServe(t *testing.T) {
	e := accountsHome(t)
	inProcessCore(t, e, fastWatch)
	c := startServe(t, e, testIdle)
	c.send(`{"id":1,"method":"accounts.list"}`)
	c.send(`{"id":2,"method":"ping"}`)
	got := map[string]obj{}
	for len(got) < 2 {
		r := c.next("zeta_reply")
		got[string(r["id"].(json.Number))] = r
	}
	result, _ := got["1"]["result"].(map[string]any)
	if got["1"]["ok"] != true || currentName(result) != "claude-a" {
		t.Fatalf("accounts.list：%v", got["1"])
	}
	c.send(`{"id":3,"method":"accounts.switch","name":"nobody"}`)
	if r := c.next("zeta_reply"); r["ok"] != false || r["code"] != "no_account" || r["error"] != "该账号已不存在" {
		t.Fatalf("换到没有的号：%v", r)
	}
	c.send(`{"id":4,"method":"quota.get"}`)
	if r := c.next("zeta_reply"); r["ok"] != true || r["result"].(map[string]any)["snapshot"] != nil {
		t.Fatalf("quota.get：%v", r)
	}
	_ = c.in.Close()
	c.exited()
}

// 对话交来的额度（conv.Harness.Quota）存进 quota.get 读的那份；起进程时顺便问的，五分钟里这台主机上只问一次。
func TestQuotaSink(t *testing.T) {
	home := t.TempDir()
	fakeLogin(t, home, "uuid-a", "a@example.com")
	e := newEnvAt(home, "zeta")
	now := time.Date(2026, 11, 22, 8, 0, 0, 0, time.UTC)
	q := acctrpc.NewQuotaSink(harness.For("claude").Quota(e), nil)
	q.Now = func() time.Time { return now }

	if !q.ClaimQuery() || q.ClaimQuery() {
		t.Fatal("头一次该问、紧接着不该再问")
	}
	now = now.Add(acctrpc.AutoQuotaEvery - time.Second)
	if q.ClaimQuery() {
		t.Fatal("没过五分钟又问了")
	}
	now = now.Add(time.Second)
	if !q.ClaimQuery() {
		t.Fatal("过了五分钟没再问")
	}

	q.Usage(json.RawMessage(serveUsage))
	q.RateLimit(json.RawMessage(`{"status":"allowed","unifiedWindows":{"five_hour":{"utilization":0.3,"resetsAt":1795057510,"status":"allowed"}}}`))
	q.Usage(json.RawMessage(`{"models":[]}`)) // 不是额度的应答：记进日志，存着的不动
	snap := mustAccounts(t, e, "quota.get", ``)["snapshot"].(map[string]any)
	var labels []string
	for _, w := range snap["windows"].([]any) {
		labels = append(labels, w.(map[string]any)["label"].(string))
	}
	if snap["subscription"] != "max" || strings.Join(labels, "|") != "5 小时|每周 · 全部模型" {
		t.Fatalf("存下的额度：%v", snap)
	}
}

// 起进程时顺便问额度的五分钟间隔只对同一份登录算：重新登录（凭据重写）后起的头一个进程照问，新登录的额度不用等上一份
// 登录问过以后的五分钟。
func TestQuotaSinkAsksAgainAfterRelogin(t *testing.T) {
	home := t.TempDir()
	fakeLogin(t, home, "uuid-a", "a@example.com")
	credentials := filepath.Join(home, ".claude/.credentials.json")
	writeFile(t, credentials, `{}`)
	loggedIn := time.Date(2026, 11, 22, 7, 0, 0, 0, time.UTC)
	if err := os.Chtimes(credentials, loggedIn, loggedIn); err != nil {
		t.Fatal(err)
	}
	q := acctrpc.NewQuotaSink(harness.For("claude").Quota(newEnvAt(home, "zeta")), nil)
	q.Now = func() time.Time { return loggedIn.Add(time.Hour) }

	if !q.ClaimQuery() || q.ClaimQuery() {
		t.Fatal("头一次该问、紧接着不该再问")
	}
	relogin := loggedIn.Add(time.Hour)
	if err := os.Chtimes(credentials, relogin, relogin); err != nil {
		t.Fatal(err)
	}
	if !q.ClaimQuery() {
		t.Fatal("重新登录后起的进程该问")
	}
	if q.ClaimQuery() {
		t.Fatal("同一份登录紧接着不该再问")
	}
}

// 问了以后没等到应答（进程先结束了）：这次不算问过，下一个起来的进程照问，不用等满五分钟。
func TestQuotaSinkAsksAgainWhenAnswerNeverCame(t *testing.T) {
	home := t.TempDir()
	fakeLogin(t, home, "uuid-a", "a@example.com")
	q := acctrpc.NewQuotaSink(harness.For("claude").Quota(newEnvAt(home, "zeta")), nil)
	if !q.ClaimQuery() || q.ClaimQuery() {
		t.Fatal("头一次该问、紧接着不该再问")
	}
	q.QueryDropped()
	if !q.ClaimQuery() {
		t.Fatal("上一次没问成，这次该问")
	}
	if q.ClaimQuery() {
		t.Fatal("紧接着不该再问")
	}
}

// quota.usage 没带应答（这台上没有开着的对话进程可借）：核心自己单起一个 Claude Code 问，问到的存进去；没登录时没有可问的，
// 不起进程，答存着的（没有）。
func TestQuotaUsageAsksClaudeItself(t *testing.T) {
	home := t.TempDir()
	e := newEnvAt(home, "zeta")
	t.Setenv("PATH", "/usr/bin:/bin")
	asked := filepath.Join(home, "asked")
	writeFile(t, filepath.Join(home, ".local/bin/claude"), `#!/bin/bash
echo "$ZETA_HOST" >> "$HOME/asked"
while read -r line; do
  case $line in
  *'"subtype":"get_usage"'*) echo '{"type":"control_response","response":{"subtype":"success","request_id":"usage","response":`+
		strings.ReplaceAll(serveUsage, "\n", "")+`}}' ;;
  esac
done
`)
	if err := os.Chmod(filepath.Join(home, ".local/bin/claude"), 0o755); err != nil {
		t.Fatal(err)
	}

	got := mustAccounts(t, e, "quota.usage", `{"response":null}`)
	if _, err := os.Stat(asked); got["snapshot"] != nil || got["fresh"] != false || !os.IsNotExist(err) {
		t.Fatalf("没登录时不该问：%v（起过进程：%v）", got, err == nil)
	}

	fakeLogin(t, home, "uuid-a", "a@example.com")
	got = mustAccounts(t, e, "quota.usage", `{}`)
	snap, _ := got["snapshot"].(map[string]any)
	if snap == nil || got["fresh"] != true || snap["subscription"] != "max" || len(snap["windows"].([]any)) == 0 {
		t.Fatalf("自己问到的：%v", got)
	}
	if mark, _ := os.ReadFile(asked); strings.TrimSpace(string(mark)) != "zeta/quota" {
		t.Fatalf("单起的进程的记号：%q", mark)
	}
	if stored := mustAccounts(t, e, "quota.get", ``)["snapshot"]; stored == nil {
		t.Fatal("问到的没存下来")
	}
}

// syncBuffer 是可以并发写的日志缓冲。
type syncBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *syncBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *syncBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

// 账号请求处理中 panic（请求在 HandleAsync 起的 goroutine 里）：答一句出错、写进日志带上调用栈，核心照常答后面的请求。
func TestAccountsPanicBecomesErrorReply(t *testing.T) {
	e := accountsHome(t)
	var logs syncBuffer
	log.SetOutput(&logs)
	t.Cleanup(func() { log.SetOutput(os.Stderr) })
	dir, err := os.MkdirTemp("", "zp") // 套接字路径有长度上限，用短的临时目录
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	t.Setenv(core.DirEnv, dir+"/core")
	p, err := core.Locate(e.Home, e.Name)
	if err != nil {
		t.Fatal(err)
	}
	s, err := core.Listen(p, buildInfo())
	if err != nil {
		t.Fatal(err)
	}
	var m core.Mux
	h := acctrpc.Handler{
		Resolver: harness.AccountsResolver(e),
		Quota:    acctrpc.NewQuotaWatch(harness.QuotaBackends(e), func(name string) string { return harness.For(name).Name() }),
		HandleFn: func(ctx context.Context, method, lang string, params json.RawMessage) (any, error) {
			if method == "accounts.list" {
				panic("故意的")
			}
			return acctrpc.Handle(ctx, harness.AccountsResolver(e), method, lang, params)
		},
	}
	m.HandleAsync("accounts.", h)
	m.HandleAsync("quota.", h)
	ctx, stop := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- s.Serve(ctx, &m, time.Hour) }()
	t.Cleanup(func() {
		stop()
		<-done
	})

	conn, err := net.Dial("unix", p.Socket)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	lines := bufio.NewScanner(conn)
	reply := func(req string) obj {
		t.Helper()
		if _, err := io.WriteString(conn, req+"\n"); err != nil {
			t.Fatal(err)
		}
		for lines.Scan() {
			var m obj
			if json.Unmarshal(lines.Bytes(), &m) == nil && m["type"] == "zeta_reply" {
				return m
			}
		}
		t.Fatalf("没等到应答：%v", lines.Err())
		return nil
	}
	if r := reply(`{"id":0,"method":"core.client","protocol":2}`); r["ok"] != true {
		t.Fatal(r)
	}
	if r := reply(`{"id":1,"method":"accounts.list"}`); r["ok"] != false || !strings.Contains(fmt.Sprint(r["error"]), "故意的") {
		t.Fatalf("panic 的请求：%v", r)
	}
	if r := reply(`{"id":2,"method":"quota.get"}`); r["ok"] != true {
		t.Fatalf("panic 以后的请求：%v", r)
	}
	if got := logs.String(); !strings.Contains(got, "accounts.list panic: 故意的") || !strings.Contains(got, "goroutine ") {
		t.Fatalf("日志：%q", got)
	}
}

// 核心的处理器在退出前关上改登录状态的闸门：之后到的改登录状态的请求不做，读的照常。
func TestCoreHandlerDrainClosesAccountGate(t *testing.T) {
	e := accountsHome(t)
	d, ok := newCoreHandler(e, fastWatch).(core.Drainer)
	if !ok {
		t.Fatal("核心的处理器不是 core.Drainer")
	}
	d.Drain()
	if _, err := callAccounts(t, e, "accounts.prepare_login", ``); !errors.Is(err, accounts.ErrClosing) {
		t.Fatalf("关上以后准备登录：%v", err)
	}
	if _, err := callAccounts(t, e, "accounts.list", ``); err != nil {
		t.Fatalf("关上以后读账号：%v", err)
	}
}
