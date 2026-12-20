package core

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"log"
	"net"
	"os"
	"strings"
	"sync"
	"testing"
	"time"
)

// slowHandler：slow.wait 等 release 关上才答，slow.coded 答带代号的错，slow.panic 故意 panic，slow.ok 立刻答；
// started、draining 非空时分别在进入 slow.wait、Drain 时关上；Release 记下被叫过。
type slowHandler struct {
	started  chan struct{}
	release  chan struct{}
	released chan struct{}
	draining chan struct{}
}

type codeErr struct{}

func (codeErr) Error() string { return "有 Claude Code 开着" }
func (codeErr) Code() string  { return "busy" }

func (h *slowHandler) Request(_ *Client, r Request) (any, error) {
	switch r.Method {
	case "slow.wait":
		if h.started != nil {
			close(h.started)
		}
		<-h.release
		return "等到了", nil
	case "slow.coded":
		return nil, codeErr{}
	case "slow.panic":
		panic("故意的")
	case "slow.ok":
		return "ok", nil
	}
	return nil, errors.New("unknown")
}
func (h *slowHandler) Gone(*Client) {}
func (h *slowHandler) Idle() bool   { return true }
func (h *slowHandler) Release()     { close(h.released) }
func (h *slowHandler) Drain() {
	if h.draining != nil {
		close(h.draining)
	}
}

func TestAsyncRepliesLater(t *testing.T) {
	p := testPaths(t)
	slow := &slowHandler{release: make(chan struct{}), released: make(chan struct{})}
	var m Mux
	m.HandleAsync("slow.", slow)
	m.Handle("conv.", newFakeHandler())
	serve(t, p, &m, time.Minute)
	c := dial(t, p)
	c.send(`{"id":1,"method":"slow.wait"}`)
	if r := c.call(`{"id":2,"method":"conv.echo"}`); r["id"] != float64(2) {
		t.Fatalf("先答的：%v", r)
	}
	close(slow.release)
	if r := c.next(); r["id"] != float64(1) || r["result"] != "等到了" {
		t.Fatalf("慢请求的应答：%v", r)
	}
	if r := c.call(`{"id":3,"method":"slow.coded"}`); r["ok"] != false || r["code"] != "busy" || r["error"] != "有 Claude Code 开着" {
		t.Fatalf("带代号的错：%v", r)
	}
}

func TestHandover(t *testing.T) {
	p := testPaths(t)
	slow := &slowHandler{release: make(chan struct{}), released: make(chan struct{})}
	var m Mux
	m.HandleAsync("slow.", slow)
	r := serve(t, p, &m, time.Minute)
	c := dial(t, p)
	if rep := c.call(`{"id":1,"method":"core.handover"}`); rep["ok"] != true {
		t.Fatalf("交班的应答：%v", rep)
	}
	select {
	case <-slow.released:
	case <-time.After(5 * time.Second):
		t.Fatal("没让处理器放开托管进程")
	}
	r.exited()
	if _, err := os.Stat(p.Socket); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("套接字还在：%v", err)
	}
}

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

func TestAsyncPanicRecovered(t *testing.T) {
	var logs syncBuffer
	log.SetOutput(&logs)
	t.Cleanup(func() { log.SetOutput(os.Stderr) })

	p := testPaths(t)
	var m Mux
	m.HandleAsync("slow.", &slowHandler{})
	serve(t, p, &m, time.Minute)
	c := dial(t, p)

	if r := c.call(`{"id":1,"method":"slow.panic"}`); r["ok"] != false || !strings.Contains(fmt.Sprint(r["error"]), "slow.panic") || !strings.Contains(fmt.Sprint(r["error"]), "故意的") {
		t.Fatalf("panic 的应答：%v", r)
	}
	if r := c.call(`{"id":2,"method":"slow.ok"}`); r["ok"] != true || r["result"] != "ok" {
		t.Fatalf("panic 之后的应答：%v", r)
	}
	if got := logs.String(); !strings.Contains(got, "slow.panic panic: 故意的") || !strings.Contains(got, "goroutine ") {
		t.Fatalf("日志：%q", got)
	}
}

func TestAsyncDrainWaitsInFlight(t *testing.T) {
	var logs syncBuffer
	log.SetOutput(&logs)
	t.Cleanup(func() { log.SetOutput(os.Stderr) })

	p := testPaths(t)
	slow := &slowHandler{
		started:  make(chan struct{}),
		release:  make(chan struct{}),
		draining: make(chan struct{}),
	}
	var m Mux
	m.HandleAsync("slow.", slow)
	r := serve(t, p, &m, time.Minute)
	c := dial(t, p)

	c.send(`{"id":1,"method":"slow.wait"}`)
	<-slow.started

	r.stop()
	<-slow.draining

	if !lockHeld(t, p) {
		t.Error("在途异步请求还没做完就放开了锁")
	}
	select {
	case <-r.done:
		t.Fatal("在途异步请求还没做完 Serve 就返回了")
	default:
	}

	if rep := c.call(`{"id":2,"method":"slow.ok"}`); rep["id"] != float64(2) || rep["ok"] != true {
		t.Fatalf("Drain 期间的新请求：%v", rep)
	}
	if rep := c.call(`{"id":3,"method":"slow.panic"}`); rep["id"] != float64(3) || rep["ok"] != false || !strings.Contains(fmt.Sprint(rep["error"]), "故意的") {
		t.Fatalf("Drain 期间的 panic 请求：%v", rep)
	}

	close(slow.release)
	if rep := c.next(); rep["id"] != float64(1) || rep["result"] != "等到了" {
		t.Fatalf("在途异步请求的应答：%v", rep)
	}
	r.exited()
	if lockHeld(t, p) {
		t.Error("退出后锁没放开")
	}
}

type ctxSlowHandler struct {
	started  chan string
	canceled chan string
	release  chan struct{}
}

func (h *ctxSlowHandler) Request(c *Client, r Request) (any, error) {
	return h.RequestContext(context.Background(), c, r)
}

func (h *ctxSlowHandler) RequestContext(ctx context.Context, _ *Client, r Request) (any, error) {
	switch r.Method {
	case "ctx.wait":
		if h.started != nil {
			h.started <- string(r.ID)
		}
		select {
		case <-ctx.Done():
			if h.canceled != nil {
				h.canceled <- string(r.ID)
			}
			return nil, ctx.Err()
		case <-h.release:
			return "done-" + string(r.ID), nil
		}
	case "ctx.panic":
		panic("ctx boom")
	}
	return "ok", nil
}

func (*ctxSlowHandler) Gone(*Client) {}
func (*ctxSlowHandler) Idle() bool   { return true }

func TestAsyncContextCancelOnGoneDrainAndClosedClient(t *testing.T) {
	var logs syncBuffer
	log.SetOutput(&logs)
	t.Cleanup(func() { log.SetOutput(os.Stderr) })

	p := testPaths(t)
	h := &ctxSlowHandler{
		started:  make(chan string, 4),
		canceled: make(chan string, 4),
		release:  make(chan struct{}),
	}
	var m Mux
	m.HandleAsync("ctx.", h)
	r := serve(t, p, &m, time.Minute)

	// 1. 两个客户端并发发起慢请求：挂起期间 Mux.Idle() 必为 false；c1 断开仅取消 c1，不影响 c2。
	c1 := dial(t, p)
	c2 := dial(t, p)
	c1.send(`{"id":1,"method":"ctx.wait"}`)
	c2.send(`{"id":2,"method":"ctx.wait"}`)
	for range 2 {
		select {
		case <-h.started:
		case <-time.After(2 * time.Second):
			t.Fatal("等待在途请求进入 RequestContext 超时")
		}
	}
	if m.Idle() {
		t.Fatal("有在途异步请求时 Mux.Idle() 应为 false")
	}
	// panic 也能正常恢复
	if rep := c2.call(`{"id":99,"method":"ctx.panic"}`); rep["ok"] != false || !strings.Contains(fmt.Sprint(rep["error"]), "ctx boom") {
		t.Fatalf("ContextHandler panic 应恢复为错误应答：%v", rep)
	}

	_ = c1.conn.Close()
	select {
	case id := <-h.canceled:
		if id != "1" {
			t.Fatalf("断开 c1 取消了错误请求：%s", id)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("c1 断开后未取消其在途请求")
	}
	select {
	case id := <-h.canceled:
		t.Fatalf("断开 c1 不应取消 c2 的请求：%s", id)
	case <-time.After(30 * time.Millisecond):
	}

	close(h.release)
	if rep := c2.next(); rep["id"] != float64(2) || rep["result"] != "done-2" {
		t.Fatalf("c2 应正常拿到应答：%v", rep)
	}
	deadline := time.Now().Add(2 * time.Second)
	for !m.Idle() && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
	}
	if !m.Idle() {
		t.Fatal("所有在途异步请求结束后 Mux.Idle() 应回到 true")
	}

	// 2. Drain 时取消在途请求，并拒绝 Drain 期间新来的 ContextHandler 请求。
	h.release = make(chan struct{})
	c2.send(`{"id":3,"method":"ctx.wait"}`)
	select {
	case <-h.started:
	case <-time.After(2 * time.Second):
		t.Fatal("未收到第三次 ctx.wait")
	}
	r.stop()
	select {
	case id := <-h.canceled:
		if id != "3" {
			t.Fatalf("Drain 取消了错误请求：%s", id)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("Drain 未取消在途 ContextHandler 请求")
	}
	r.exited()
	if _, err := m.Request(nil, Request{Method: "ctx.wait"}); !errors.Is(err, context.Canceled) {
		t.Fatalf("Drain 后新请求应返回 context.Canceled，实得 %v", err)
	}

	// 3. 对已经关闭的 *Client 调用 Mux.Request，立即返回 context.Canceled 且不进入 RequestContext。
	// 通过真实连接获取已 hangUp 的 *Client
	p2 := testPaths(t)
	gotClient := make(chan *Client, 1)
	goneDone := make(chan struct{})
	probe := &probeClientHandler{
		onReq:  func(c *Client) { gotClient <- c },
		onGone: func() { close(goneDone) },
	}
	r2 := serve(t, p2, probe, time.Minute)
	conn, err := net.Dial("unix", p2.Socket)
	if err != nil {
		t.Fatal(err)
	}
	_, _ = conn.Write([]byte(fmt.Sprintf("{\"id\":\"init\",\"method\":\"core.client\",\"device\":\"\",\"protocol\":%d}\n{\"id\":1,\"method\":\"ping\"}\n", Protocol)))
	closedClient := <-gotClient
	_ = conn.Close()
	<-goneDone
	r2.stop()
	r2.exited()

	var m3 Mux
	h3 := &ctxSlowHandler{started: make(chan string, 1), release: make(chan struct{})}
	m3.HandleAsync("ctx.", h3)
	if _, err := m3.Request(closedClient, Request{Method: "ctx.wait"}); !errors.Is(err, context.Canceled) {
		t.Fatalf("已断开客户端应返回 context.Canceled，实得 %v", err)
	}
	select {
	case <-h3.started:
		t.Fatal("已断开客户端不应进入 RequestContext")
	default:
	}
	if !m3.Idle() {
		t.Fatal("提前取消后 Mux.Idle() 应为 true")
	}
}

type probeClientHandler struct {
	onReq  func(*Client)
	onGone func()
}

func (p *probeClientHandler) Request(c *Client, _ Request) (any, error) {
	if p.onReq != nil {
		p.onReq(c)
	}
	return "ok", nil
}
func (p *probeClientHandler) Gone(*Client) {
	if p.onGone != nil {
		p.onGone()
	}
}
func (*probeClientHandler) Idle() bool { return true }
