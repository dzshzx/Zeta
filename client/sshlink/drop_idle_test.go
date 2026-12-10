package sshlink

import (
	"context"
	"net"
	"sync/atomic"
	"testing"
	"time"
)

// TestDropIdleDropsOnlyInactiveLinks 验证 DropIdle 只关闭 active==0 的空闲直连 SSH 连接，不误伤活跃通道。
func TestDropIdleDropsOnlyInactiveLinks(t *testing.T) {
	_, auth, h := device(t)
	hIdle := h
	hIdle.ID = "h-idle"
	hBusy := h
	hBusy.ID = "h-busy"
	links := NewLinks(auth, time.Hour)

	pIdle, err := links.Start(hIdle, "echo ok")
	if err != nil {
		t.Fatalf("start idle: %v", err)
	}
	_ = pIdle.Capture(nil, 5*time.Second)

	pBusy, err := links.Start(hBusy, "cat")
	if err != nil {
		t.Fatalf("start busy: %v", err)
	}
	defer pBusy.Close()

	if n := links.DropIdle(); n != 1 {
		t.Fatalf("DropIdle expected 1 dropped, got %d", n)
	}
	links.mu.Lock()
	idleConn := links.links["h-idle"].conn
	busyConn := links.links["h-busy"].conn
	links.mu.Unlock()
	if idleConn != nil {
		t.Fatal("h-idle connection should be nil after DropIdle")
	}
	if busyConn == nil {
		t.Fatal("h-busy connection must remain alive during DropIdle")
	}
}

// TestDropIdleMidDialCancelLeavesNoSocket 验证在途 SSH 握手被 ctx 取消并与 DropIdle 并发时，已建立的 TCP 连接会被全部关闭不残留。
func TestDropIdleMidDialCancelLeavesNoSocket(t *testing.T) {
	_, auth, h := device(t)
	h.ID = "h-race"
	links := NewLinks(auth, time.Hour)

	handshakeEntered := make(chan struct{})
	releaseRead := make(chan struct{})
	var openTCP atomic.Int32
	links.SetDial(func(_ context.Context, addr string) (net.Conn, error) {
		var d net.Dialer
		c, err := d.DialContext(context.Background(), "tcp", addr)
		if err != nil {
			return nil, err
		}
		openTCP.Add(1)
		return &blockingHandshakeConn{
			trackingConn: trackingConn{Conn: c, open: &openTCP},
			entered:      handshakeEntered,
			release:      releaseRead,
		}, nil
	})

	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() {
		_, err := links.StartContext(ctx, h, "echo hi")
		done <- err
	}()

	<-handshakeEntered
	if got := openTCP.Load(); got != 1 {
		t.Fatalf("expected 1 open TCP socket during handshake, got %d", got)
	}
	cancel()
	links.DropIdle("h-race")
	close(releaseRead)

	select {
	case err := <-done:
		if err == nil {
			t.Fatal("expected StartContext to fail after cancel")
		}
	case <-time.After(5 * time.Second):
		t.Fatal("StartContext did not exit after cancel")
	}

	if got := openTCP.Load(); got != 0 {
		t.Fatalf("leaked %d TCP connections after cancelled dial + DropIdle", got)
	}
}

type blockingHandshakeConn struct {
	trackingConn
	entered chan struct{}
	release chan struct{}
	once    atomic.Bool
}

func (c *blockingHandshakeConn) Read(b []byte) (int, error) {
	if c.once.CompareAndSwap(false, true) {
		close(c.entered)
	}
	<-c.release
	return c.trackingConn.Read(b)
}

type trackingConn struct {
	net.Conn
	open   *atomic.Int32
	closed atomic.Bool
}

func (c *trackingConn) Close() error {
	if c.closed.CompareAndSwap(false, true) {
		c.open.Add(-1)
	}
	return c.Conn.Close()
}
