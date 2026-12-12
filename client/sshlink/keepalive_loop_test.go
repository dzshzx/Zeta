package sshlink

import (
	"net"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"golang.org/x/crypto/ssh"
)

// probedConn 是只认保活包的假连接：onProbe 决定多久后给回音（回音本身也是收到的数据），关掉后 closed 为真。
type probedConn struct {
	ssh.Conn
	probes  atomic.Int32
	closed  atomic.Bool
	onProbe func()
	hear    func()
}

func (c *probedConn) SendRequest(string, bool, []byte) (bool, []byte, error) {
	c.probes.Add(1)
	if c.onProbe != nil {
		c.onProbe()
	}
	c.hear()
	return false, nil, nil
}

func (c *probedConn) Close() error { c.closed.Store(true); return nil }

// oneByte 是每次读出一个字节的假连接。
type oneByte struct{ net.Conn }

func (oneByte) Read([]byte) (int, error) { return 1, nil }

// keepaliveLoop 在假时钟里跑一条连接的保活循环；open 打开第一个通道，hear 表示刚收到对方的数据。
func keepaliveLoop(t *testing.T, conn *probedConn) (open, hear func()) {
	t.Helper()
	c := &ssh.Client{Conn: conn}
	stop, wake := make(chan struct{}), make(chan struct{}, 1)
	lk := &link{owner: NewLinks(KeyAuth{}, time.Minute), conn: c, gone: stop, wake: wake}
	line := &heardConn{Conn: oneByte{}}
	hear = func() { _, _ = line.Read(make([]byte, 1)) }
	hear()
	conn.hear = hear
	go lk.keepalive(c, line, stop, wake)
	t.Cleanup(func() { close(stop) })
	return func() {
		if !lk.acquire(c) {
			t.Error("连接已经不在了")
		}
	}, hear
}

// 没有通道开着、或一直有数据收进来时不发保活包；对方安静满 keepalivePause 才发。
func TestKeepaliveProbesOnlyWhenActiveAndQuiet(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		conn := &probedConn{}
		open, hear := keepaliveLoop(t, conn)
		time.Sleep(time.Hour)
		synctest.Wait()
		if n := conn.probes.Load(); n != 0 {
			t.Fatalf("没有通道开着时发了 %d 次保活包", n)
		}
		hear()
		open()
		for range 20 {
			time.Sleep(keepalivePause / 2)
			hear()
		}
		synctest.Wait()
		if n := conn.probes.Load(); n != 0 {
			t.Fatalf("一直有数据收进来时发了 %d 次保活包", n)
		}
		time.Sleep(keepalivePause + time.Second)
		synctest.Wait()
		if n := conn.probes.Load(); n != 1 {
			t.Fatalf("安静满间隔后发了 %d 次保活包，要 1 次", n)
		}
	})
}

// 往慢的网络上传大块内容时，保活包的回音排在还没送出去的内容后面，比 keepaliveWait 晚得多才到；这期间对方一直在发窗口更新，
// 连接是好的，不能当成断了。对方什么都不发了，满 keepaliveWait 就断开。
func TestKeepaliveToleratesLateReplyWhileBusy(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		conn := &probedConn{}
		open, hear := keepaliveLoop(t, conn)
		silent := make(chan struct{})
		t.Cleanup(func() { close(silent) })
		conn.onProbe = func() {
			if conn.probes.Load() > 1 {
				<-silent // 第二次起没有回音
				return
			}
			for range 20 { // 回音晚到 4 倍 keepaliveWait
				time.Sleep(keepaliveWait / 5)
				hear()
			}
		}
		open()
		time.Sleep(keepalivePause + 4*keepaliveWait + time.Second)
		synctest.Wait()
		if conn.closed.Load() {
			t.Fatal("对方一直有动静却被当成断了")
		}
		time.Sleep(keepalivePause + keepaliveWait)
		synctest.Wait()
		if n := conn.probes.Load(); n != 2 || !conn.closed.Load() {
			t.Fatalf("对方没了以后没断开：发了 %d 次保活包，关掉 %v", n, conn.closed.Load())
		}
	})
}
