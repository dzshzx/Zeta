package core

import (
	"bytes"
	"errors"
	"fmt"
	"log"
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
