package sshlink

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"io"
	"net"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/dzshzx/Zeta/client/sshtest"
	"golang.org/x/crypto/ssh"
)

// slowLine 是上行很慢、前面排着发送缓冲的连接：Write 马上返回（内容进缓冲），后台按每秒 rate 字节往外送，
// 像蜂窝网络上内核的发送缓冲里排着几 MB。cut 之后两个方向都不通，像对方没了又没人告诉这一头。
type slowLine struct {
	net.Conn
	rate  int
	queue chan []byte

	mu     sync.Mutex
	dead   chan struct{} // cut 之后关掉
	closed chan struct{} // 这一头 Close 之后关掉
}

func newSlowLine(conn net.Conn, rate int) *slowLine {
	s := &slowLine{Conn: conn, rate: rate, queue: make(chan []byte, 1<<16), dead: make(chan struct{}), closed: make(chan struct{})}
	go s.drain()
	return s
}

func (s *slowLine) drain() {
	const slice = 10 * time.Millisecond
	step := max(s.rate/int(time.Second/slice), 1)
	for {
		var b []byte
		select {
		case <-s.closed:
			return
		case b = <-s.queue:
		}
		for len(b) > 0 {
			n := min(step, len(b))
			select {
			case <-s.dead:
				return
			case <-time.After(slice):
			}
			if _, err := s.Conn.Write(b[:n]); err != nil {
				return
			}
			b = b[n:]
		}
	}
}

func (s *slowLine) Write(p []byte) (int, error) {
	select {
	case <-s.dead:
		return len(p), nil // 不通了：发出去的没人收，这一头不知道
	case s.queue <- append([]byte(nil), p...):
		return len(p), nil
	}
}

// Read：不通之后到的内容不算数，一直等到这一头自己关连接。
func (s *slowLine) Read(p []byte) (int, error) {
	n, err := s.Conn.Read(p)
	select {
	case <-s.dead:
		<-s.closed
		return 0, net.ErrClosed
	default:
		return n, err
	}
}

func (s *slowLine) Close() error {
	s.mu.Lock()
	select {
	case <-s.closed:
	default:
		close(s.closed)
	}
	s.mu.Unlock()
	return s.Conn.Close()
}

func (s *slowLine) cut() {
	s.mu.Lock()
	defer s.mu.Unlock()
	select {
	case <-s.dead:
	default:
		close(s.dead)
	}
}

// slowLinks 是连到 device 的 Links：连接换成 slowLine，保活的间隔和等回音的时间缩到测试等得起的长短。
func slowLinks(t *testing.T, auth KeyAuth, rate int, pause, wait time.Duration) (*Links, func() *slowLine) {
	t.Helper()
	links := NewLinks(auth, time.Minute)
	links.keepalivePause, links.keepaliveWait = pause, wait
	var mu sync.Mutex
	var line *slowLine
	links.SetDial(func(ctx context.Context, addr string) (net.Conn, error) {
		conn, err := systemDial(ctx, addr)
		if err != nil {
			return nil, err
		}
		mu.Lock()
		defer mu.Unlock()
		line = newSlowLine(conn, rate)
		return line, nil
	})
	t.Cleanup(links.DropAll)
	return links, func() *slowLine {
		mu.Lock()
		defer mu.Unlock()
		return line
	}
}

// 往慢的网络上传大块内容时，保活包的回音排在还没送出去的内容后面，比等回音的时间晚得多才到；这期间对方一直在发窗口更新，
// 连接是好的，不能当成断了（蜂窝网络上装 zeta-helper、传附件传到一半被自己断开）。
func TestKeepaliveToleratesLateReplyWhileBusy(t *testing.T) {
	_, auth, h := device(t)
	// 3 MB 按 1 MB/s 送：保活包排在已经进了发送缓冲的 2 MB（一个通道的窗口）后面，回音约两秒后才到，等动静只等半秒；
	// 对方每收约 100 KB 发一次窗口更新，约十分之一秒一次
	const size = 3 << 20
	links, _ := slowLinks(t, auth, 1<<20, 20*time.Millisecond, 500*time.Millisecond)
	p, err := links.Start(h, "wc -c")
	if err != nil {
		t.Fatal(err)
	}
	r := p.Capture(make([]byte, size), 30*time.Second)
	if r.Code != 0 || strings.TrimSpace(r.Stdout) != strconv.Itoa(size) {
		t.Fatalf("传到一半被断开了：%+v", r)
	}
}

// 对方真没了（什么都收不到）时，保活照样在等回音的时间过后发现，上面的命令以 ConnectionFailed 结束。
func TestKeepaliveDropsSilentConnection(t *testing.T) {
	_, auth, h := device(t)
	links, line := slowLinks(t, auth, 64<<20, 20*time.Millisecond, 200*time.Millisecond)
	p, err := links.Start(h, "echo up; cat")
	if err != nil {
		t.Fatal(err)
	}
	up := make([]byte, 3)
	if _, err := p.Stdout.Read(up); err != nil || string(up) != "up\n" {
		t.Fatalf("没连上：%q %v", up, err)
	}
	line().cut()
	done := make(chan int, 1)
	go func() { done <- p.Wait() }()
	select {
	case code := <-done:
		if code != ConnectionFailed {
			t.Errorf("退出码 %d，要 %d", code, ConnectionFailed)
		}
	case <-time.After(20 * time.Second):
		t.Fatal("对方没了以后保活一直没发现")
	}
}

// silentConn 模拟半开静默断连：cut 之后 Write 假装进了内核发送缓冲，Read 阻塞到这一头自己关连接。
type silentConn struct {
	net.Conn
	cutOnce   sync.Once
	closeOnce sync.Once
	dead      chan struct{}
	closed    chan struct{}
}

func newSilentConn(conn net.Conn) *silentConn {
	return &silentConn{Conn: conn, dead: make(chan struct{}), closed: make(chan struct{})}
}

func (c *silentConn) Write(p []byte) (int, error) {
	select {
	case <-c.dead:
		return len(p), nil
	default:
		return c.Conn.Write(p)
	}
}

func (c *silentConn) Read(p []byte) (int, error) {
	n, err := c.Conn.Read(p)
	select {
	case <-c.dead:
		<-c.closed
		return 0, net.ErrClosed
	default:
		return n, err
	}
}

func (c *silentConn) Close() error {
	c.closeOnce.Do(func() { close(c.closed) })
	return c.Conn.Close()
}

func (c *silentConn) cut() {
	c.cutOnce.Do(func() { close(c.dead) })
}

// keepaliveStub 是进程内 SSH 测试服务，精确统计保活请求与建连次数，并支持按命令模拟持续输出、挂起通道打开等场景。
type keepaliveStub struct {
	listener   net.Listener
	hostKey    ssh.Signer
	authorized [][]byte
	keepalives atomic.Int64
	dialCount  atomic.Int64

	stopStream chan struct{}
	streamOnce sync.Once

	mu           sync.Mutex
	conns        []net.Conn
	blockNextCh  chan struct{}
	closed       bool
	shutdownChan chan struct{}
	wg           sync.WaitGroup
}

func newKeepaliveStub(t *testing.T, authKey ssh.PublicKey) *keepaliveStub {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	s := &keepaliveStub{
		listener:     ln,
		hostKey:      sshtest.NewKey(t),
		authorized:   [][]byte{authKey.Marshal()},
		stopStream:   make(chan struct{}),
		shutdownChan: make(chan struct{}),
	}
	s.wg.Add(1)
	go func() {
		defer s.wg.Done()
		s.accept()
	}()
	t.Cleanup(s.close)
	return s
}

func (s *keepaliveStub) accept() {
	for {
		conn, err := s.listener.Accept()
		if err != nil {
			return
		}
		s.mu.Lock()
		if s.closed {
			s.mu.Unlock()
			_ = conn.Close()
			return
		}
		s.conns = append(s.conns, conn)
		s.wg.Add(1)
		s.mu.Unlock()
		go func() {
			defer s.wg.Done()
			s.serve(conn)
		}()
	}
}

func (s *keepaliveStub) serve(conn net.Conn) {
	defer conn.Close()
	cfg := &ssh.ServerConfig{
		PublicKeyCallback: func(_ ssh.ConnMetadata, key ssh.PublicKey) (*ssh.Permissions, error) {
			if len(s.authorized) > 0 && bytes.Equal(key.Marshal(), s.authorized[0]) {
				return nil, nil
			}
			return nil, errors.New("rejected")
		},
	}
	cfg.AddHostKey(s.hostKey)
	sc, chans, reqs, err := ssh.NewServerConn(conn, cfg)
	if err != nil {
		return
	}
	defer sc.Close()
	go func() {
		for req := range reqs {
			if req.Type == "keepalive@openssh.com" {
				s.keepalives.Add(1)
			}
			if req.WantReply {
				_ = req.Reply(false, nil)
			}
		}
	}()
	for ch := range chans {
		if ch.ChannelType() != "session" {
			_ = ch.Reject(ssh.UnknownChannelType, "only sessions")
			continue
		}
		s.mu.Lock()
		gate := s.blockNextCh
		s.blockNextCh = nil
		s.mu.Unlock()
		if gate != nil {
			select {
			case <-gate:
			case <-s.shutdownChan:
				return
			}
		}
		channel, requests, err := ch.Accept()
		if err != nil {
			continue
		}
		s.wg.Add(1)
		go func() {
			defer s.wg.Done()
			s.handleSession(channel, requests)
		}()
	}
}

func (s *keepaliveStub) handleSession(ch ssh.Channel, reqs <-chan *ssh.Request) {
	defer ch.Close()
	for req := range reqs {
		if req.Type != "exec" || len(req.Payload) < 4 {
			_ = req.Reply(false, nil)
			continue
		}
		n := binary.BigEndian.Uint32(req.Payload)
		cmd := string(req.Payload[4 : 4+n])
		_ = req.Reply(true, nil)
		switch cmd {
		case "ok":
			_, _ = io.WriteString(ch, "ok\n")
			sendExitStatus(ch, 0)
			return
		case "hold":
			_, _ = io.WriteString(ch, "up\n")
			_, _ = io.Copy(io.Discard, ch)
			sendExitStatus(ch, 0)
			return
		case "stream":
			s.streamTicks(ch)
			return
		default:
			sendExitStatus(ch, 1)
			return
		}
	}
}

func (s *keepaliveStub) streamTicks(ch ssh.Channel) {
	chDone := make(chan struct{})
	go func() {
		defer close(chDone)
		_, _ = io.Copy(io.Discard, ch)
	}()
	tick := time.NewTicker(15 * time.Millisecond)
	defer tick.Stop()
	streaming := true
	for streaming {
		select {
		case <-s.shutdownChan:
			return
		case <-chDone:
			return
		case <-s.stopStream:
			streaming = false
		case <-tick.C:
			if _, err := io.WriteString(ch, "tick\n"); err != nil {
				return
			}
		}
	}
	select {
	case <-s.shutdownChan:
	case <-chDone:
	}
	sendExitStatus(ch, 0)
}

func sendExitStatus(ch ssh.Channel, code uint32) {
	status := make([]byte, 4)
	binary.BigEndian.PutUint32(status, code)
	_, _ = ch.SendRequest("exit-status", false, status)
}

func (s *keepaliveStub) stopStreaming() {
	s.streamOnce.Do(func() { close(s.stopStream) })
}

func (s *keepaliveStub) blockNextOpen(gate chan struct{}) {
	s.mu.Lock()
	s.blockNextCh = gate
	s.mu.Unlock()
}

func (s *keepaliveStub) close() {
	s.stopStreaming()
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return
	}
	s.closed = true
	close(s.shutdownChan)
	conns := s.conns
	s.conns = nil
	s.mu.Unlock()
	_ = s.listener.Close()
	for _, c := range conns {
		_ = c.Close()
	}
	s.wg.Wait()
}

func stubLinks(t *testing.T, pause, wait time.Duration) (*keepaliveStub, *Links, Host, func() *silentConn) {
	t.Helper()
	key := sshtest.NewKey(t)
	stub := newKeepaliveStub(t, key.PublicKey())
	links := NewLinks(KeyAuth{Signer: key}, 10*time.Second)
	links.keepalivePause, links.keepaliveWait = pause, wait
	var mu sync.Mutex
	var line *silentConn
	links.SetDial(func(ctx context.Context, _ string) (net.Conn, error) {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		stub.dialCount.Add(1)
		conn, err := systemDial(ctx, stub.listener.Addr().String())
		if err != nil {
			return nil, err
		}
		sc := newSilentConn(conn)
		mu.Lock()
		line = sc
		mu.Unlock()
		return sc, nil
	})
	t.Cleanup(links.DropAll)
	h := Host{
		ID:      "stub-1",
		Target:  "zeta@" + stub.listener.Addr().String(),
		Via:     ViaDirect,
		HostKey: EncodeHostKey(stub.hostKey.PublicKey()),
	}
	return stub, links, h, func() *silentConn {
		mu.Lock()
		defer mu.Unlock()
		return line
	}
}

// 有持续回包时不发冗余 keepalive@openssh.com；对端停止回包满 keepalivePause 后再恢复探活。
func TestKeepaliveSkipsWhenReceivingData(t *testing.T) {
	stub, links, h, _ := stubLinks(t, 180*time.Millisecond, 400*time.Millisecond)
	p, err := links.Start(h, "stream")
	if err != nil {
		t.Fatal(err)
	}
	defer p.Close()

	// 持续收 25 轮数据（约 375ms > 2 倍 keepalivePause），期间不应发出任何保活包
	buf := make([]byte, 5)
	for range 25 {
		if _, err := io.ReadFull(p.Stdout, buf); err != nil {
			t.Fatalf("读取流数据失败：%v", err)
		}
	}
	if got := stub.keepalives.Load(); got != 0 {
		t.Fatalf("持续收包期间不应发送保活包，实际发送 %d 次", got)
	}

	// 停止回包后，超过 keepalivePause 应触发至少一次保活包
	stub.stopStreaming()
	waitFor(t, func() bool { return stub.keepalives.Load() >= 1 })
}

// lk.active == 0 闲置期不发保活包；1 -> 0 -> 1 复用同一连接后不丢保活，且闲置期静默断连后重用也会在探活保护下重连。
func TestKeepaliveIdleSuspendAndReuse(t *testing.T) {
	t.Run("reuse keeps keepalive active", func(t *testing.T) {
		stub, links, h, conn := stubLinks(t, 50*time.Millisecond, 150*time.Millisecond)
		if r := run(t, links, h, "ok"); r.Code != 0 || r.Stdout != "ok\n" {
			t.Fatalf("第一次执行失败：%+v", r)
		}
		if stub.dialCount.Load() != 1 {
			t.Fatalf("dialCount = %d, want 1", stub.dialCount.Load())
		}

		// lk.active == 0 挂起超过 3 倍 keepalivePause，期间不应发送任何保活包
		time.Sleep(180 * time.Millisecond)
		if got := stub.keepalives.Load(); got != 0 {
			t.Fatalf("闲置期不应发送保活包，实际发送 %d 次", got)
		}

		// 1 -> 0 -> 1 复用同一连接后切断底层通路，保活必须能唤醒并发现断连
		p, err := links.Start(h, "hold")
		if err != nil {
			t.Fatal(err)
		}
		defer p.Close()
		if stub.dialCount.Load() != 1 {
			t.Fatalf("复用时不应重拨，dialCount = %d", stub.dialCount.Load())
		}
		up := make([]byte, 3)
		if _, err := io.ReadFull(p.Stdout, up); err != nil || string(up) != "up\n" {
			t.Fatalf("没读到启动标记：%q %v", up, err)
		}
		conn().cut()
		done := make(chan int, 1)
		go func() { done <- p.Wait() }()
		select {
		case code := <-done:
			if code != ConnectionFailed {
				t.Fatalf("断连后退出码 %d，要 %d", code, ConnectionFailed)
			}
		case <-time.After(5 * time.Second):
			t.Fatal("1 -> 0 -> 1 复用后保活未发现断连")
		}
	})

	t.Run("dead idle reuse wakes probe and reconnects", func(t *testing.T) {
		stub, links, h, conn := stubLinks(t, 40*time.Millisecond, 120*time.Millisecond)
		if r := run(t, links, h, "ok"); r.Code != 0 || r.Stdout != "ok\n" {
			t.Fatalf("第一次执行失败：%+v", r)
		}
		time.Sleep(120 * time.Millisecond)
		// 闲置期静默断连后直接用无超时 Start 复用，应靠保活探出死连接并重拨成功
		conn().cut()
		done := make(chan Result, 1)
		go func() { done <- run(t, links, h, "ok") }()
		select {
		case r := <-done:
			if r.Code != 0 || r.Stdout != "ok\n" {
				t.Fatalf("重连执行失败：%+v", r)
			}
		case <-time.After(5 * time.Second):
			t.Fatal("闲置死连接复用进入 session 后卡死")
		}
		if stub.dialCount.Load() != 2 {
			t.Fatalf("dialCount = %d, want 2", stub.dialCount.Load())
		}
	})

	t.Run("session respects ctx cancel without dropping live reused conn", func(t *testing.T) {
		stub, links, h, _ := stubLinks(t, 3*time.Second, 3*time.Second)
		if r := run(t, links, h, "ok"); r.Code != 0 || r.Stdout != "ok\n" {
			t.Fatalf("第一次执行失败：%+v", r)
		}
		gate := make(chan struct{})
		t.Cleanup(func() {
			select {
			case <-gate:
			default:
				close(gate)
			}
		})
		stub.blockNextOpen(gate)

		ctx, cancel := context.WithTimeout(context.Background(), 60*time.Millisecond)
		defer cancel()
		start := time.Now()
		_, err := links.StartContext(ctx, h, "ok")
		if !errors.Is(err, context.DeadlineExceeded) {
			t.Fatalf("StartContext err = %v, want context.DeadlineExceeded", err)
		}
		if elapsed := time.Since(start); elapsed > time.Second {
			t.Fatalf("ctx 取消后 session 等待过久：%v", elapsed)
		}
		close(gate)

		// 取消的是本次开通道，健康的复用连接应继续保留给后续命令
		if r := run(t, links, h, "ok"); r.Code != 0 || r.Stdout != "ok\n" {
			t.Fatalf("后续命令执行失败：%+v", r)
		}
		if stub.dialCount.Load() != 1 {
			t.Fatalf("ctx 取消不应拆掉健康复用连接，dialCount = %d", stub.dialCount.Load())
		}
	})
}

// 系统时间向后回拨导致 line.heard() 落在当前时间之后时，since 应钳制为 0，不能把保活等待拉长到回拨时长。
func TestKeepaliveClampsClockRollback(t *testing.T) {
	key := sshtest.NewKey(t)
	stub := newKeepaliveStub(t, key.PublicKey())
	links := NewLinks(KeyAuth{Signer: key}, time.Minute)
	links.keepalivePause, links.keepaliveWait = 40*time.Millisecond, 120*time.Millisecond
	var line *heardConn
	var raw *silentConn
	tcp := func(ctx context.Context, _ string) (net.Conn, error) {
		conn, err := systemDial(ctx, stub.listener.Addr().String())
		if err != nil {
			return nil, err
		}
		raw = newSilentConn(conn)
		line = &heardConn{Conn: raw}
		return line, nil
	}
	c, _, _, err := dial(context.Background(), links.auth, tcp, "zeta@"+stub.listener.Addr().String(), "", stub.hostKey.PublicKey().Marshal())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = c.Close() })

	stop := make(chan struct{})
	wake := make(chan struct{}, 1)
	lk := &link{owner: links, conn: c, gone: stop, wake: wake, active: 1}
	go func() {
		defer close(stop)
		defer lk.forget(c)
		_ = c.Wait()
	}()
	go lk.keepalive(c, line, stop, wake)

	// 模拟 line.heard() 落在当前时刻之后 1 小时（如时钟回拨场景），并立即切断对端通路
	line.at.Store(int64(time.Since(heardEpoch)+time.Hour) + 1)
	raw.cut()

	select {
	case <-stop:
	case <-time.After(2 * time.Second):
		t.Fatal("时间回拨后保活未在 pause + wait 内发现断连")
	}
}
