package core

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"os"
	"os/signal"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"testing"
	"testing/synctest"
	"time"

	"github.com/dzshzx/Zeta/helper/internal/ready"
	"github.com/dzshzx/Zeta/helper/locales"
)

// childEnv 设成 1 时，测试程序带参数 core 运行就是一个假的核心（见 TestMain），Connect 的测试拉起的就是它。
const childEnv = "ZETA_CORE_TEST_CHILD"

func TestMain(m *testing.M) {
	if os.Getenv(childEnv) == "1" && len(os.Args) == 2 && os.Args[1] == "core" {
		os.Exit(runChild())
	}
	os.Exit(m.Run())
}

func runChild() int {
	p, err := Locate(os.Getenv("HOME"), "zeta")
	if err != nil {
		return 1
	}
	s, err := Listen(p, Info{Build: 7, Version: "v7"})
	if errors.Is(err, ErrRunning) {
		return 0
	}
	if err != nil {
		return 1
	}
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGTERM)
	defer stop()
	notify, err := ready.Take()
	if err != nil {
		return 1
	}
	notify()
	if s.Serve(ctx, pidHandler{}, time.Minute) != nil {
		return 1
	}
	return 0
}

type pidHandler struct{}

func (pidHandler) Request(*Client, Request) (any, error) { return os.Getpid(), nil }
func (pidHandler) Gone(*Client)                          {}
func (pidHandler) Idle() bool                            { return true }

type fakeHandler struct {
	mu      sync.Mutex
	clients []*Client
	busy    atomic.Bool
	gone    chan *Client
}

func newFakeHandler() *fakeHandler { return &fakeHandler{gone: make(chan *Client, 10)} }

func (h *fakeHandler) Request(c *Client, r Request) (any, error) {
	h.mu.Lock()
	if !contains(h.clients, c) {
		h.clients = append(h.clients, c)
	}
	all := append([]*Client(nil), h.clients...)
	h.mu.Unlock()
	switch r.Method {
	case "conv.echo":
		return r.Raw, nil
	case "conv.fail":
		return nil, errors.New("no conversation " + r.Conv)
	case "conv.said":
		return nil, fmt.Errorf("包一层：%w", locales.Err("noticeStopped"))
	case "conv.push":
		if err := SendAll(all, map[string]any{"type": "conv.state", "conv": r.Conv, "from": c.ID()}); err != nil {
			return nil, err
		}
		return nil, nil
	case "conv.bad":
		return func() {}, nil
	case "conv.device":
		device, ssh, ok := c.Introduced()
		if !ok {
			return "-", nil
		}
		return device + "|" + ssh, nil
	}
	return nil, errors.New("unknown method: " + r.Method)
}

func (h *fakeHandler) Gone(c *Client) { h.gone <- c }
func (h *fakeHandler) Idle() bool     { return !h.busy.Load() }

func contains(cs []*Client, c *Client) bool {
	for _, x := range cs {
		if x == c {
			return true
		}
	}
	return false
}

// testPaths 让核心的文件落在一个短的临时目录里（套接字路径有长度上限），家目录也是临时的。
func testPaths(t *testing.T) Paths {
	t.Helper()
	dir, err := os.MkdirTemp("", "zc")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	t.Setenv("HOME", t.TempDir())
	t.Setenv(DirEnv, dir+"/core")
	p, err := Locate(os.Getenv("HOME"), "zeta")
	if err != nil {
		t.Fatal(err)
	}
	return p
}

type running struct {
	t    *testing.T
	p    Paths
	stop context.CancelFunc
	done chan error
}

func serve(t *testing.T, p Paths, h Handler, idle time.Duration) *running {
	t.Helper()
	s, err := Listen(p, Info{Build: 7, Version: "v7"})
	if err != nil {
		t.Fatal(err)
	}
	ctx, stop := context.WithCancel(context.Background())
	r := &running{t: t, p: p, stop: stop, done: make(chan error, 1)}
	go func() { r.done <- s.Serve(ctx, h, idle) }()
	t.Cleanup(func() {
		stop()
		select {
		case <-r.done:
		case <-time.After(5 * time.Second):
		}
	})
	return r
}

func (r *running) exited() {
	r.t.Helper()
	select {
	case err := <-r.done:
		if err != nil {
			r.t.Fatal(err)
		}
		r.done <- nil // 留给 Cleanup
	case <-time.After(5 * time.Second):
		r.t.Fatal("核心 5 秒内没有退出")
	}
}

type client struct {
	t    *testing.T
	conn net.Conn
	got  chan map[string]any
}

func dialRaw(t *testing.T, p Paths) *client {
	t.Helper()
	conn, err := net.Dial("unix", p.Socket)
	if err != nil {
		t.Fatal(err)
	}
	c := &client{t: t, conn: conn, got: make(chan map[string]any, 100)}
	go func() {
		defer close(c.got)
		sc := bufio.NewScanner(conn)
		sc.Buffer(nil, MaxLine)
		for sc.Scan() {
			var m map[string]any
			if json.Unmarshal(sc.Bytes(), &m) != nil {
				m = map[string]any{"type": "not json", "line": sc.Text()}
			}
			c.got <- m
		}
	}()
	t.Cleanup(func() { _ = conn.Close() })
	if hello := c.next(); hello["type"] != "core_hello" || hello["build"] != float64(7) || hello["version"] != "v7" || hello["protocol"] != float64(Protocol) {
		t.Fatalf("连上先收到的：%v", hello)
	}
	return c
}

func dial(t *testing.T, p Paths) *client {
	t.Helper()
	c := dialRaw(t, p)
	if r := c.call(fmt.Sprintf(`{"id":"init","method":"core.client","device":"","protocol":%d}`, Protocol)); r["ok"] != true {
		t.Fatalf("core.client 握手失败：%v", r)
	}
	return c
}

func (c *client) send(line string) {
	c.t.Helper()
	if _, err := c.conn.Write([]byte(line + "\n")); err != nil {
		c.t.Fatal(err)
	}
}

func (c *client) next() map[string]any {
	c.t.Helper()
	select {
	case m, ok := <-c.got:
		if !ok {
			c.t.Fatal("连接没等到下一行就断了")
		}
		return m
	case <-time.After(5 * time.Second):
		c.t.Fatal("5 秒内没等到下一行")
	}
	return nil
}

func (c *client) call(line string) map[string]any {
	c.t.Helper()
	c.send(line)
	return c.next()
}

func TestRepliesPushesAndGone(t *testing.T) {
	p := testPaths(t)
	h := newFakeHandler()
	serve(t, p, h, time.Minute)
	a, b := dial(t, p), dial(t, p)

	r := a.call(`{"id":1,"method":"conv.echo","conv":"c1","text":"<你好>"}`)
	if r["type"] != "zeta_reply" || r["id"] != 1.0 || r["ok"] != true {
		t.Fatalf("echo %v", r)
	}
	if res, _ := r["result"].(map[string]any); res["text"] != "<你好>" || res["conv"] != "c1" {
		t.Errorf("处理器拿到的原始一行不对：%v", r["result"])
	}
	r = b.call(`{"id":"x","method":"conv.fail","conv":"c9"}`)
	if r["id"] != "x" || r["ok"] != false || r["error"] != "no conversation c9" {
		t.Errorf("fail %v", r)
	}
	if _, has := r["result"]; has {
		t.Errorf("出错的应答带了 result：%v", r)
	}
	r = a.call(`not json`)
	if r["id"] != nil || r["ok"] != false || !strings.HasPrefix(r["error"].(string), "not a JSON request") {
		t.Errorf("bad line %v", r)
	}
	r = a.call(`{"id":2,"method":"conv.bad"}`)
	if r["ok"] != false || !strings.Contains(r["error"].(string), "cannot encode") {
		t.Errorf("bad result %v", r)
	}

	a.send(`{"id":3,"method":"conv.push","conv":"c1"}`)
	if m := a.next(); m["type"] != "conv.state" || m["from"] != 1.0 {
		t.Fatalf("a 先收到 %v", m)
	}
	if m := a.next(); m["type"] != "zeta_reply" || m["id"] != 3.0 || m["ok"] != true {
		t.Fatalf("a 的应答 %v", m)
	} else if _, has := m["result"]; has {
		t.Errorf("没有结果的应答带了 result：%v", m)
	}
	if m := b.next(); m["type"] != "conv.state" || m["conv"] != "c1" {
		t.Fatalf("b 收到 %v", m)
	}

	_ = b.conn.Close()
	select {
	case c := <-h.gone:
		if c.ID() != 2 {
			t.Errorf("走的是 %d", c.ID())
		}
		if err := c.Send(map[string]any{"type": "late"}); err != ErrGone {
			t.Errorf("往走了的客户端发：%v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("5 秒内没收到 Gone")
	}
	if r := a.call(`{"id":4,"method":"conv.echo"}`); r["ok"] != true {
		t.Errorf("a 之后 %v", r)
	}
}

func TestCoreClientRemembersTheDeviceOfThatConnection(t *testing.T) {
	p := testPaths(t)
	h := newFakeHandler()
	serve(t, p, h, time.Minute)
	a, b := dial(t, p), dial(t, p)
	if r := a.call(fmt.Sprintf(`{"id":1,"method":"core.client","protocol":%d,"device":"  Xiaomi\t 17\u0007 "}`, Protocol)); r["ok"] != true {
		t.Fatalf("core.client %v", r)
	}
	if r := a.call(`{"id":2,"method":"conv.device"}`); r["result"] != "Xiaomi 17|" {
		t.Fatalf("a 的设备 %v", r)
	}
	if r := b.call(`{"id":3,"method":"conv.device"}`); r["result"] != "-" {
		t.Fatalf("没报过的 b：%v", r)
	}
	b.call(fmt.Sprintf(`{"id":4,"method":"core.client","protocol":%d,"device":"`+strings.Repeat("长", deviceMax+5)+`","ssh":"192.0.2.4 1 192.0.2.2 22"}`, Protocol))
	if r := b.call(`{"id":5,"method":"conv.device"}`); r["result"] != strings.Repeat("长", deviceMax)+"|192.0.2.4 1 192.0.2.2 22" {
		t.Fatalf("太长的设备名 %v", r)
	}
	if r := a.call(fmt.Sprintf(`{"id":6,"method":"core.client","protocol":%d,"device":3}`, Protocol)); r["ok"] != false {
		t.Fatalf("设备名不是字符串也收了：%v", r)
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	if len(h.clients) != 2 {
		t.Fatalf("处理器只该收到 conv.device：%d 个客户端", len(h.clients))
	}
}

func TestProtocolHandshakeEnforcedUnconditionally(t *testing.T) {
	p := testPaths(t)
	h := newFakeHandler()
	serve(t, p, h, time.Minute)

	// 未完成 core.client 握手前，所有方法（含 phone.* / peer.*）一律返回 protocol_mismatch。
	c := dialRaw(t, p)
	for i, method := range []string{"conv.echo", "phone.tools", "phone.call", "phone.client_closed", "peer.call"} {
		r := c.call(fmt.Sprintf(`{"id":%d,"method":%q}`, i+1, method))
		if r["ok"] != false || r["code"] != CodeProtocolMismatch {
			t.Fatalf("未握手调用 %s 应被 protocol_mismatch 拒绝，got=%v", method, r)
		}
	}

	// 缺失 protocol 字段（0）被拒绝。
	if r := c.call(`{"id":10,"method":"core.client","device":""}`); r["ok"] != false || r["code"] != CodeProtocolMismatch {
		t.Fatalf("缺失 protocol 应被拒绝，got=%v", r)
	}

	// v8 <-> v9 协议错配被拒绝。
	if r := c.call(fmt.Sprintf(`{"id":11,"method":"core.client","device":"","protocol":%d}`, Protocol-1)); r["ok"] != false || r["code"] != CodeProtocolMismatch {
		t.Fatalf("v8 协议号应被拒绝，got=%v", r)
	}
	if r := c.call(`{"id":12,"method":"conv.echo"}`); r["ok"] != false || r["code"] != CodeProtocolMismatch {
		t.Fatalf("握手失败后仍不应放行业务请求，got=%v", r)
	}

	// 发送正确协议号后放行。
	if r := c.call(fmt.Sprintf(`{"id":13,"method":"core.client","device":"","protocol":%d}`, Protocol)); r["ok"] != true {
		t.Fatalf("正确协议号握手失败：%v", r)
	}
	if r := c.call(`{"id":14,"method":"conv.echo"}`); r["ok"] != true {
		t.Fatalf("握手后业务请求应放行：%v", r)
	}
}

func TestDialAndHandshake(t *testing.T) {
	p := testPaths(t)
	serve(t, p, newFakeHandler(), time.Minute)
	conn, info, err := DialAndHandshakeBefore(p, time.Now().Add(StartWait))
	if err != nil {
		t.Fatalf("DialAndHandshake: %v", err)
	}
	defer conn.Close()
	if info.Protocol != Protocol {
		t.Fatalf("protocol=%d, want %d", info.Protocol, Protocol)
	}
	if _, err := conn.Write([]byte(`{"id":1,"method":"conv.echo"}` + "\n")); err != nil {
		t.Fatal(err)
	}
	line, err := bufio.NewReader(conn).ReadString('\n')
	if err != nil || !strings.Contains(line, `"ok":true`) {
		t.Fatalf("握手后调用失败: line=%q err=%v", line, err)
	}

	// 对端报 v8 时 DialAndHandshake 必须直接拒连。
	p2 := testPaths(t)
	s2, err := Listen(p2, Info{Protocol: Protocol - 1, Build: 1, Version: "v8"})
	if err != nil {
		t.Fatal(err)
	}
	ctx, stop := context.WithCancel(t.Context())
	done := make(chan error, 1)
	go func() { done <- s2.Serve(ctx, newFakeHandler(), time.Minute) }()
	t.Cleanup(func() { stop(); <-done })
	if _, _, err := DialAndHandshakeBefore(p2, time.Now().Add(StartWait)); !errors.Is(err, ErrProtocolMismatch) {
		t.Fatalf("v8 服务端应返回 ErrProtocolMismatch，实得 %v", err)
	}
}

func TestHandshakeEmptyErrorNotProtocolMismatch(t *testing.T) {
	c1, c2 := net.Pipe()
	defer c1.Close()
	defer c2.Close()
	go func() {
		_, _ = bufio.NewReader(c2).ReadString('\n')
		_, _ = c2.Write([]byte(`{"type":"zeta_reply","id":"handshake","ok":false}` + "\n"))
	}()
	err := Handshake(c1, Protocol)
	if !errors.Is(err, ErrHandshakeFailed) || errors.Is(err, ErrProtocolMismatch) {
		t.Fatalf("空错误握手应答应返回 ErrHandshakeFailed 而非 ErrProtocolMismatch，实得 %v", err)
	}
}

func TestShutdownRemovesSocketAndTellsHandler(t *testing.T) {
	p := testPaths(t)
	h := newFakeHandler()
	r := serve(t, p, h, time.Minute)
	if st, err := os.Stat(p.dir()); err != nil || st.Mode().Perm() != 0o700 {
		t.Fatalf("目录 %v %v", st, err)
	}
	c := dial(t, p)
	c.call(`{"id":1,"method":"conv.echo"}`)
	r.stop() // 同收到 SIGTERM
	r.exited()
	if _, err := os.Lstat(p.Socket); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("套接字文件还在：%v", err)
	}
	select {
	case <-h.gone:
	default:
		t.Error("退出前没告诉处理器客户端走了")
	}
	if _, ok := <-c.got; ok {
		t.Error("客户端的连接没断")
	}
	serve(t, p, h, time.Minute)
}

func TestExitsWhenIdleLongEnough(t *testing.T) {
	p := testPaths(t)
	h := newFakeHandler()
	h.busy.Store(true)
	const idle = 200 * time.Millisecond
	r := serve(t, p, h, idle)
	c := dial(t, p)
	c.call(`{"id":1,"method":"conv.echo"}`)
	_ = c.conn.Close()
	select {
	case <-h.gone:
	case <-time.After(5 * time.Second):
		t.Fatal("5 秒内没收到 Gone")
	}
	start := time.Now()
	h.busy.Store(false)
	r.exited()
	// 从核心看到处理器闲下来算满 idle 才退出：那一刻在 start 之后
	if d := time.Since(start); d < idle {
		t.Errorf("闲了 %v 就退出了，不到 %v", d, idle)
	}
	if _, err := os.Lstat(p.Socket); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("套接字文件还在：%v", err)
	}
}

type idleFunc struct {
	*fakeHandler
	idle func() bool
}

func (h idleFunc) Idle() bool { return h.idle() }

func TestObserveIdleDuration(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		busy := false
		var slow time.Duration
		h := idleFunc{newFakeHandler(), func() bool { time.Sleep(slow); return !busy }}
		s := &Server{clients: map[*Client]struct{}{}}
		want := func(what string, want time.Duration) {
			t.Helper()
			if got := s.observeIdleDuration(h); got != want {
				t.Fatalf("%s：闲了 %v，要 %v", what, got, want)
			}
		}
		slow = time.Hour
		want("处理器一小时后才答闲着", 0)
		slow = 0
		time.Sleep(time.Minute)
		want("又过一分钟", time.Minute)

		c := &Client{}
		s.clients[c] = struct{}{}
		want("有客户端连着", 0)
		time.Sleep(time.Hour)
		want("客户端连着一小时", 0)
		delete(s.clients, c)
		want("客户端刚走", 0)

		busy = true
		time.Sleep(time.Hour)
		want("处理器忙着", 0)
		busy = false
		want("处理器刚闲下来", 0)
		time.Sleep(time.Minute)
		want("闲下来一分钟", time.Minute)
	})
}

// 核心目录被整个删掉后，旧核心的锁挡不住新核心：旧核心要服务完手上的客户端再退出，且不能删掉新核心的套接字。
func TestCoreWhoseDirWasDeletedLeavesTheNewCoreAlone(t *testing.T) {
	p := testPaths(t)
	old, err := Listen(p, Info{Build: 7, Version: "v7"})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	h := newFakeHandler()
	exited := make(chan error, 1)
	go func() { exited <- old.Serve(ctx, h, 100*time.Millisecond) }()
	c := dial(t, p)
	if err := os.RemoveAll(p.dir()); err != nil {
		t.Fatal(err)
	}
	serve(t, p, newFakeHandler(), time.Minute)
	select {
	case err := <-exited:
		t.Fatalf("还有客户端连着，旧核心就退出了：%v", err)
	case <-time.After(200 * time.Millisecond):
	}
	if r := c.call(`{"id":1,"method":"conv.echo"}`); r["ok"] != true {
		t.Errorf("旧核心手上的客户端 %v", r)
	}
	_ = c.conn.Close()
	if err := <-exited; err != nil || ctx.Err() != nil {
		t.Fatalf("旧核心没有闲置退出：%v %v", err, ctx.Err())
	}
	if r := dial(t, p).call(`{"id":1,"method":"conv.echo"}`); r["ok"] != true {
		t.Errorf("旧核心退出后新核心 %v", r)
	}
}

// 只有套接字文件没了时，锁还在旧核心手里：它忙着也要放开锁，新核心才起得来。
func TestCoreWithoutSocketReleasesTheLock(t *testing.T) {
	p := testPaths(t)
	old, err := Listen(p, Info{Build: 7, Version: "v7"})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(p.Socket); err != nil {
		t.Fatal(err)
	}
	h := newFakeHandler()
	h.busy.Store(true)
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	if err := old.Serve(ctx, h, time.Second); !errors.Is(err, errSocketLost) {
		t.Fatalf("退出原因：%v", err)
	}
	serve(t, p, newFakeHandler(), time.Minute)
}

func TestOnlyOneCoreListens(t *testing.T) {
	p := testPaths(t)
	serve(t, p, newFakeHandler(), time.Minute)
	if _, err := Listen(p, Info{Build: 7, Version: "v7"}); !errors.Is(err, ErrRunning) {
		t.Fatalf("第二个核心：%v", err)
	}
	holder, err := os.ReadFile(p.Lock)
	if err != nil || strings.TrimSpace(string(holder)) != strconv.Itoa(os.Getpid()) {
		t.Errorf("锁文件里的进程号 %q %v", holder, err)
	}
}

func TestStaleSocketIsReplaced(t *testing.T) {
	p := testPaths(t)
	if err := p.makeDir(); err != nil {
		t.Fatal(err)
	}
	ln, err := net.ListenUnix("unix", &net.UnixAddr{Name: p.Socket, Net: "unix"})
	if err != nil {
		t.Fatal(err)
	}
	ln.SetUnlinkOnClose(false)
	_ = ln.Close()
	if _, err := os.Lstat(p.Socket); err != nil {
		t.Fatal("没留下残留的套接字文件")
	}
	serve(t, p, newFakeHandler(), time.Minute)
	if r := dial(t, p).call(`{"id":1,"method":"conv.echo"}`); r["ok"] != true {
		t.Errorf("清掉残留后 %v", r)
	}
}

func TestListenWaitsForAHolderThatIsNotListening(t *testing.T) {
	p := testPaths(t)
	if err := p.makeDir(); err != nil {
		t.Fatal(err)
	}
	f, err := os.OpenFile(p.Lock, os.O_RDWR|os.O_CREATE, 0o600)
	if err != nil {
		t.Fatal(err)
	}
	if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	synctest.Test(t, func(t *testing.T) {
		acquired := make(chan error, 1)
		go func() {
			s, err := Listen(p, Info{})
			if err == nil {
				s.shutdown()
			}
			acquired <- err
		}()
		synctest.Wait()
		select {
		case err := <-acquired:
			t.Fatalf("持锁方没有监听也没有释放锁，Listen 提前返回：%v", err)
		default:
		}
		_ = f.Close()
		if err := <-acquired; err != nil {
			t.Fatal(err)
		}
	})

	g, err := os.OpenFile(p.Lock+"2", os.O_RDWR|os.O_CREATE, 0o600)
	if err != nil {
		t.Fatal(err)
	}
	defer g.Close()
	if err := syscall.Flock(int(g.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		t.Fatal(err)
	}
	q := Paths{Socket: p.Socket + "2", Lock: p.Lock + "2", Log: p.Log}
	synctest.Test(t, func(t *testing.T) {
		start := time.Now()
		if _, err := Listen(q, Info{}); err == nil || errors.Is(err, ErrRunning) || !strings.Contains(err.Error(), "nobody listens") {
			t.Errorf("一直占着锁不听：%v", err)
		}
		if elapsed := time.Since(start); elapsed != lockWait {
			t.Errorf("等锁耗时 %v，期望 %v", elapsed, lockWait)
		}
	})
}

func TestLocate(t *testing.T) {
	t.Setenv(DirEnv, "")
	p, err := Locate("/home/u/", "zeta-dev")
	if err != nil {
		t.Fatal(err)
	}
	want := Paths{
		Socket: "/home/u/.cache/zeta-dev/core/core.sock",
		Lock:   "/home/u/.cache/zeta-dev/core/core.lock",
		Log:    "/home/u/.cache/zeta-dev/core/core.log",
	}
	if p != want {
		t.Errorf("%+v", p)
	}
	t.Setenv(DirEnv, "/short")
	if p, err := Locate("/h", "zeta"); err != nil || p.Socket != "/short/core.sock" {
		t.Errorf("%+v %v", p, err)
	}
	t.Setenv(DirEnv, "")
	long := "/home/" + strings.Repeat("u", 80)
	if _, err := Locate(long, "zeta"); err == nil || !strings.Contains(err.Error(), "limit of unix sockets") {
		t.Errorf("路径太长：%v", err)
	}
}

func TestConnectStartsExactlyOneCore(t *testing.T) {
	testPaths(t)
	t.Setenv(childEnv, "1")
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	p, err := Locate(os.Getenv("HOME"), "zeta")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { endChildCores(t, os.Getenv(DirEnv)) })
	const n = 4
	pids := make(chan string, n)
	errs := make(chan error, n)
	for range n {
		go func() {
			conn, info, err := ConnectBefore(p, exe, time.Now().Add(StartWait))
			if err != nil {
				errs <- err
				return
			}
			defer conn.Close()
			if info.Build != 7 || info.Protocol != Protocol {
				errs <- fmt.Errorf("core_hello：%+v", info)
				return
			}
			if err := Handshake(conn, Protocol); err != nil {
				errs <- err
				return
			}
			if _, err := conn.Write([]byte(`{"id":1,"method":"conv.pid"}` + "\n")); err != nil {
				errs <- err
				return
			}
			line, err := bufio.NewReader(conn).ReadString('\n')
			if err != nil {
				errs <- err
				return
			}
			var r struct {
				Result json.Number `json:"result"`
			}
			if err := json.Unmarshal([]byte(line), &r); err != nil {
				errs <- err
				return
			}
			pids <- r.Result.String()
		}()
	}
	seen := map[string]bool{}
	for range n {
		select {
		case pid := <-pids:
			seen[pid] = true
		case err := <-errs:
			t.Fatal(err)
		case <-time.After(10 * time.Second):
			t.Fatal("10 秒内没连上")
		}
	}
	holder, _ := os.ReadFile(p.Lock)
	if len(seen) != 1 || !seen[strings.TrimSpace(string(holder))] {
		t.Errorf("答话的核心 %v，持锁的 %q", seen, holder)
	}
}

// endChildCores 结束这个测试拉起的全部假核心（环境变量 DirEnv 是 dir 的进程），等它们都没了。只结束持锁的那个不够：
// 几个 Connect 同时各拉起一个核心，测试结束时晚起的几个可能还没去抢锁，持锁的一结束它们就抢到锁，在删掉的临时目录里
// 重建核心目录和锁文件，再空等一分钟才退。Connect 都返回了，拉起的子进程都已 exec，环境变量里认得出来。
func endChildCores(t *testing.T, dir string) {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second) // 只防卡死：SIGKILL 以后马上就没了
	for {
		pids := childCores(DirEnv + "=" + dir)
		if len(pids) == 0 {
			return
		}
		if time.Now().After(deadline) {
			t.Errorf("这些假核心 10 秒内没结束：%v", pids)
			return
		}
		for _, pid := range pids {
			_ = syscall.Kill(pid, syscall.SIGKILL)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func childCores(entry string) []int {
	procs, _ := os.ReadDir("/proc")
	var pids []int
	for _, d := range procs {
		pid, err := strconv.Atoi(d.Name())
		if err != nil || pid == os.Getpid() {
			continue
		}
		env, err := os.ReadFile(filepath.Join("/proc", d.Name(), "environ"))
		if err != nil {
			continue
		}
		if slices.Contains(strings.Split(string(env), "\x00"), entry) {
			pids = append(pids, pid)
		}
	}
	return pids
}

func TestReplySpeaksTheClientLanguage(t *testing.T) {
	p := testPaths(t)
	serve(t, p, newFakeHandler(), time.Minute)
	a, b := dial(t, p), dial(t, p)
	a.call(fmt.Sprintf(`{"id":1,"method":"core.client","protocol":%d,"device":"pc","lang":"en-US"}`, Protocol))
	if r := a.call(`{"id":2,"method":"conv.said"}`); r["ok"] != false || r["error"] != "Stopped" || r["code"] != "noticeStopped" {
		t.Fatalf("英文的 a：%v", r)
	}
	if r := b.call(`{"id":3,"method":"conv.said"}`); r["error"] != "已停止" || r["code"] != "noticeStopped" {
		t.Fatalf("没报语言的 b：%v", r)
	}
	if r := b.call(fmt.Sprintf(`{"id":6,"method":"core.client","protocol":%d,"lang":"en"}`, Protocol)); r["ok"] != true {
		t.Fatalf("只报语言：%v", r)
	}
	if r := b.call(`{"id":7,"method":"conv.device"}`); r["result"] != "-" {
		t.Fatalf("只报了语言的 b 不算报过设备：%v", r)
	}
	if r := b.call(`{"id":8,"method":"conv.said"}`); r["error"] != "Stopped" {
		t.Fatalf("只报了语言的 b：%v", r)
	}
	a.call(fmt.Sprintf(`{"id":4,"method":"core.client","protocol":%d,"device":"pc","lang":"zh-Hans"}`, Protocol))
	if r := a.call(`{"id":5,"method":"conv.said"}`); r["error"] != "已停止" {
		t.Fatalf("换回中文的 a：%v", r)
	}
}

func TestClientPrioritizedWriterAndCancellation(t *testing.T) {
	readLines := func(t *testing.T, conn net.Conn, n int) []map[string]any {
		t.Helper()
		r := bufio.NewReader(conn)
		out := make([]map[string]any, 0, n)
		for range n {
			_ = conn.SetReadDeadline(time.Now().Add(5 * time.Second))
			b, err := r.ReadBytes('\n')
			if err != nil {
				t.Fatalf("read line %d: %v", len(out), err)
			}
			var m map[string]any
			if err := json.Unmarshal(b, &m); err != nil {
				t.Fatalf("unmarshal line: %v", err)
			}
			out = append(out, m)
		}
		return out
	}

	t.Run("control_ahead_of_bulk_and_open_reply_order", func(t *testing.T) {
		clientConn, serverConn := net.Pipe()
		defer clientConn.Close()
		c := newClient(1, serverConn)
		defer c.hangUp()

		// 先发一条阻塞帧让 writeLoop 卡在 serverConn.Write，使后续帧稳定排队在内存优先级队列中。
		if err := c.Send(map[string]any{"type": "gate", "seq": 0}); err != nil {
			t.Fatal(err)
		}

		c.out.TrackOpenReq(json.RawMessage("10"), "w1")
		if err := c.Send(map[string]any{"type": "conv.state", "conv": "w1", "full": true}); err != nil {
			t.Fatal(err)
		}
		if err := c.Send(map[string]any{
			"type":  "conv.items",
			"conv":  "w1",
			"slot":  "fg",
			"fence": 1,
			"full":  true,
			"items": []map[string]any{{"kind": "answer", "id": "a1", "text": strings.Repeat("A", 32*1024)}},
		}); err != nil {
			t.Fatal(err)
		}
		c.Reply(json.RawMessage("10"), nil, nil)
		if err := c.Send(map[string]any{"type": "conv.activity"}); err != nil {
			t.Fatal(err)
		}

		got := readLines(t, clientConn, 5)
		if got[0]["type"] != "gate" {
			t.Fatalf("frame 0 = %v, want gate", got[0])
		}
		if got[1]["type"] != "conv.state" || got[2]["type"] != "conv.activity" {
			t.Fatalf("control frames did not overtake bulk: got[1]=%v got[2]=%v", got[1]["type"], got[2]["type"])
		}
		if got[3]["type"] != "conv.items" || got[3]["conv"] != "w1" {
			t.Fatalf("got[3] = %v, want conv.items for w1", got[3]["type"])
		}
		if got[4]["type"] != "zeta_reply" || got[4]["id"] != float64(10) {
			t.Fatalf("got[4] = %v, want conv.open reply after w1 conv.items", got[4])
		}
	})

	t.Run("advance_slot_and_cancel_conv_purge_queued_bulk", func(t *testing.T) {
		clientConn, serverConn := net.Pipe()
		defer clientConn.Close()
		c := newClient(2, serverConn)
		defer c.hangUp()

		if err := c.Send(map[string]any{"type": "gate", "seq": 0}); err != nil {
			t.Fatal(err)
		}
		c.out.TrackOpenReq(json.RawMessage("10"), "w1")
		if err := c.Send(map[string]any{
			"type":  "conv.items",
			"conv":  "w1",
			"slot":  "fg",
			"fence": 1,
			"full":  true,
			"items": []map[string]any{{"kind": "answer", "id": "a1", "text": strings.Repeat("B", 32*1024)}},
		}); err != nil {
			t.Fatal(err)
		}
		c.Reply(json.RawMessage("10"), nil, nil)

		c.AdvanceSlot("fg", 2)

		c.out.TrackOpenReq(json.RawMessage("11"), "w2")
		if err := c.Send(map[string]any{
			"type":  "conv.items",
			"conv":  "w2",
			"slot":  "fg",
			"fence": 2,
			"full":  true,
			"items": []map[string]any{{"kind": "answer", "id": "a2", "text": strings.Repeat("C", 32*1024)}},
		}); err != nil {
			t.Fatal(err)
		}
		c.Reply(json.RawMessage("11"), nil, nil)
		c.CancelConv("w2")

		got := readLines(t, clientConn, 3)
		for _, m := range got {
			if m["type"] == "conv.items" {
				t.Fatalf("cancelled conv.items must not be sent: %v", m["conv"])
			}
		}
		if got[1]["type"] != "zeta_reply" || got[1]["id"] != float64(10) ||
			got[2]["type"] != "zeta_reply" || got[2]["id"] != float64(11) {
			t.Fatalf("expected released replies id=10 and id=11, got %v", got)
		}
	})

	t.Run("hangup_unblocks_and_returns_errgone", func(t *testing.T) {
		clientConn, serverConn := net.Pipe()
		defer clientConn.Close()
		c := newClient(3, serverConn)
		if err := c.Send(map[string]any{"type": "gate"}); err != nil {
			t.Fatal(err)
		}
		c.hangUp()
		if err := c.Send(map[string]any{"type": "after"}); !errors.Is(err, ErrGone) {
			t.Fatalf("Send after hangUp = %v, want ErrGone", err)
		}
	})
}

type forkReopenHandler struct{}

func (forkReopenHandler) Request(c *Client, r Request) (any, error) {
	switch r.Method {
	case "conv.open":
		_ = c.Send(map[string]any{
			"type":  "conv.items",
			"conv":  r.Conv,
			"full":  true,
			"items": []any{map[string]any{"text": "OPEN_" + r.Conv}},
		})
		return map[string]any{"conv": r.Conv}, nil
	case "conv.close":
		c.CancelConv(r.Conv)
		return map[string]any{}, nil
	case "conv.fork":
		var p struct {
			As string `json:"as"`
		}
		_ = json.Unmarshal(r.Raw, &p)
		_ = c.Send(map[string]any{
			"type":  "conv.items",
			"conv":  p.As,
			"full":  true,
			"items": []any{map[string]any{"text": "FORK_AS_" + p.As}},
		})
		return map[string]any{"conv": p.As}, nil
	default:
		return nil, errors.New("unexpected method")
	}
}

func (forkReopenHandler) Gone(*Client) {}
func (forkReopenHandler) Idle() bool   { return false }

func TestCoreServerReopensForkAsTargetConv(t *testing.T) {
	p := testPaths(t)
	serve(t, p, forkReopenHandler{}, time.Minute)
	c := dial(t, p)

	c.send(`{"id":1,"method":"conv.open","conv":"c1","cwd":"/w"}`)
	if m := c.next(); m["type"] != "conv.items" || m["conv"] != "c1" {
		t.Fatalf("open push = %v", m)
	}
	if m := c.next(); m["type"] != "zeta_reply" || m["ok"] != true {
		t.Fatalf("open reply = %v", m)
	}

	if r := c.call(`{"id":2,"method":"conv.close","conv":"c1"}`); r["ok"] != true {
		t.Fatalf("close reply = %v", r)
	}

	c.send(`{"id":3,"method":"conv.fork","conv":"src","as":"c1"}`)
	itemsMsg := c.next()
	if itemsMsg["type"] != "conv.items" || itemsMsg["conv"] != "c1" {
		t.Fatalf("after conv.close+conv.fork(as:c1), got %v, want conv.items for c1", itemsMsg)
	}
	if b, _ := json.Marshal(itemsMsg); !strings.Contains(string(b), "FORK_AS_c1") {
		t.Fatalf("missing FORK_AS_c1 payload in %s", b)
	}
	if r := c.next(); r["type"] != "zeta_reply" || r["ok"] != true {
		t.Fatalf("fork reply = %v", r)
	}
}

func TestServerCloseReleasesSocketAndLock(t *testing.T) {
	p := testPaths(t)
	s, err := Listen(p, Info{})
	if err != nil {
		t.Fatalf("first Listen: %v", err)
	}
	s.Close()
	if _, err := os.Lstat(p.Socket); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("Close 后套接字文件应已移除，实际 err=%v", err)
	}
	// 再次 Listen 必须立刻成功，证明目录锁已释放。
	s2, err := Listen(p, Info{})
	if err != nil {
		t.Fatalf("second Listen after Close failed: %v", err)
	}
	s2.Close()
}
