package sshlink

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"io"
	"net"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/dzshzx/Zeta/client/sshtest"
	"golang.org/x/crypto/ssh"
)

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

// keepaliveStub 是进程内 SSH 测试服务，统计建连次数，并支持挂起通道打开。
type keepaliveStub struct {
	listener   net.Listener
	hostKey    ssh.Signer
	authorized [][]byte
	dialCount  atomic.Int64
	probes     atomic.Int64 // 收到的保活包

	mu           sync.Mutex
	conns        []net.Conn
	blockNextCh  *openGate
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
			if req.WantReply {
				s.probes.Add(1)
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
			close(gate.entered)
			select {
			case <-gate.release:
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
		default:
			sendExitStatus(ch, 1)
			return
		}
	}
}

func sendExitStatus(ch ssh.Channel, code uint32) {
	status := make([]byte, 4)
	binary.BigEndian.PutUint32(status, code)
	_, _ = ch.SendRequest("exit-status", false, status)
}

type openGate struct {
	entered chan struct{}
	release chan struct{}
}

func (s *keepaliveStub) blockNextOpen(gate *openGate) {
	s.mu.Lock()
	s.blockNextCh = gate
	s.mu.Unlock()
}

func (s *keepaliveStub) close() {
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

// 拨通的连接一有数据就算有动静：握手和命令的数据刚到过，间隔没到就不该发保活包。
func TestKeepaliveHearsRealConnection(t *testing.T) {
	stub, links, h, _ := stubLinks(t, time.Hour, time.Hour)
	for range 5 {
		if r := run(t, links, h, "ok"); r.Code != 0 || r.Stdout != "ok\n" {
			t.Fatalf("执行失败：%+v", r)
		}
	}
	if n := stub.probes.Load(); n != 0 {
		t.Fatalf("刚有过数据却发了 %d 次保活包", n)
	}
}

// 1 -> 0 -> 1 复用同一连接后不丢保活，闲置期静默断连后重用也会在探活保护下重连。
func TestKeepaliveIdleSuspendAndReuse(t *testing.T) {
	t.Run("reuse keeps keepalive active", func(t *testing.T) {
		stub, links, h, conn := stubLinks(t, 50*time.Millisecond, 150*time.Millisecond)
		if r := run(t, links, h, "ok"); r.Code != 0 || r.Stdout != "ok\n" {
			t.Fatalf("第一次执行失败：%+v", r)
		}
		if stub.dialCount.Load() != 1 {
			t.Fatalf("dialCount = %d, want 1", stub.dialCount.Load())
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
		gate := &openGate{entered: make(chan struct{}), release: make(chan struct{})}
		release := sync.OnceFunc(func() { close(gate.release) })
		t.Cleanup(release)
		stub.blockNextOpen(gate)

		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		result := make(chan error, 1)
		go func() { _, err := links.StartContext(ctx, h, "ok"); result <- err }()
		select {
		case <-gate.entered:
			cancel()
		case <-time.After(5 * time.Second):
			t.Fatal("没有收到打开通道的请求")
		}
		select {
		case err := <-result:
			if !errors.Is(err, context.Canceled) {
				t.Fatalf("StartContext err = %v", err)
			}
		case <-time.After(5 * time.Second):
			t.Fatal("取消后仍在等通道")
		}
		release()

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
