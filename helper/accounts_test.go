package main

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
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/dzshzx/Zeta/helper/accounts"
	"github.com/dzshzx/Zeta/helper/core"
	"github.com/dzshzx/Zeta/helper/internal/acctrpc"
	"github.com/dzshzx/Zeta/helper/internal/harness"
)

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

func TestAccountsPanicBecomesErrorReply(t *testing.T) {
	e := testEnv(t)
	var logs syncBuffer
	log.SetOutput(&logs)
	t.Cleanup(func() { log.SetOutput(os.Stderr) })
	dir, err := os.MkdirTemp("", "zp")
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
		Quota: acctrpc.NewQuotaWatch(harness.QuotaBackends(e), func(name string) string {
			if hh, err := harness.Lookup(name); err == nil {
				return hh.Name()
			}
			return ""
		}),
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
	if r := reply(fmt.Sprintf(`{"id":0,"method":"core.client","protocol":%d}`, core.Protocol)); r["ok"] != true {
		t.Fatal(r)
	}
	if r := reply(`{"id":1,"method":"accounts.list","harness":"agy"}`); r["ok"] != false || !strings.Contains(fmt.Sprint(r["error"]), "故意的") {
		t.Fatalf("panic 的请求：%v", r)
	}
	if r := reply(`{"id":2,"method":"quota.get","harness":"agy"}`); r["ok"] != true {
		t.Fatalf("panic 以后的请求：%v", r)
	}
	if got := logs.String(); !strings.Contains(got, "accounts.list panic: 故意的") || !strings.Contains(got, "goroutine ") {
		t.Fatalf("日志：%q", got)
	}
}

func TestCoreHandlerDrainClosesAccountGate(t *testing.T) {
	e := testEnv(t)
	d, ok := newCoreHandler(e, fastWatch).(core.Drainer)
	if !ok {
		t.Fatal("核心的处理器不是 core.Drainer")
	}
	d.Drain()
	if _, err := acctrpc.Handle(context.Background(), harness.AccountsResolver(e), "accounts.prepare_login", "", json.RawMessage(`{"harness":"agy"}`)); !errors.Is(err, accounts.ErrClosing) {
		t.Fatalf("关上以后准备登录：%v", err)
	}
	if _, err := acctrpc.Handle(context.Background(), harness.AccountsResolver(e), "accounts.list", "", json.RawMessage(`{"harness":"agy"}`)); err != nil {
		t.Fatalf("关上以后读账号：%v", err)
	}
}

func TestAccountsAndQuotaCancelOnCoreHandover(t *testing.T) {
	e := testEnv(t)
	dir, err := os.MkdirTemp("", "zp")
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
	started := make(chan struct{}, 1)
	canceled := make(chan struct{}, 1)
	var m core.Mux
	h := acctrpc.Handler{
		Resolver: harness.AccountsResolver(e),
		HandleFn: func(ctx context.Context, method, lang string, params json.RawMessage) (any, error) {
			started <- struct{}{}
			<-ctx.Done()
			canceled <- struct{}{}
			return nil, ctx.Err()
		},
	}
	if _, ok := any(h).(core.ContextHandler); !ok {
		t.Fatal("acctrpc.Handler 未实现 core.ContextHandler")
	}
	m.HandleAsync("accounts.", h)
	m.HandleAsync("quota.", h)

	ctx, stop := context.WithCancel(context.Background())
	done := make(chan struct{})
	var serveErr error
	go func() {
		defer close(done)
		serveErr = s.Serve(ctx, &m, time.Hour)
	}()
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
	if _, err := io.WriteString(conn, fmt.Sprintf(`{"id":0,"method":"core.client","protocol":%d}`+"\n", core.Protocol)); err != nil {
		t.Fatal(err)
	}
	for lines.Scan() {
		var rep obj
		if json.Unmarshal(lines.Bytes(), &rep) == nil && rep["type"] == "zeta_reply" {
			break
		}
	}
	if _, err := io.WriteString(conn, `{"id":1,"method":"quota.usage","harness":"agy"}`+"\n"); err != nil {
		t.Fatal(err)
	}
	select {
	case <-started:
	case <-time.After(2 * time.Second):
		t.Fatal("quota.usage 未进入处理器")
	}

	// 新版本 serve 发起 core.handover 时，在途 quota.usage 必须立刻收到取消，核心不得被 25s 外部查询卡住交班。
	handoverConn, err := net.Dial("unix", p.Socket)
	if err != nil {
		t.Fatal(err)
	}
	defer handoverConn.Close()
	if _, err := io.WriteString(handoverConn, `{"id":0,"method":"core.handover"}`+"\n"); err != nil {
		t.Fatal(err)
	}
	select {
	case <-canceled:
	case <-time.After(2 * time.Second):
		t.Fatal("core.handover 未取消在途 quota.usage 请求")
	}
	select {
	case <-done:
		if serveErr != nil {
			t.Fatalf("Serve 交班返回错误：%v", serveErr)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("core.handover 后核心未能及时退出")
	}
}
