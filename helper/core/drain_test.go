package core

import (
	"errors"
	"net"
	"os"
	"syscall"
	"testing"
	"time"
)

// drainHandler 在 Drain 里停住：进来时关上 draining，等 release 关上才返回（同手上还有一个换号没做完）。
type drainHandler struct {
	*fakeHandler
	draining, release chan struct{}
}

func (h *drainHandler) Drain() {
	close(h.draining)
	<-h.release
}

// lockHeld 是核心的锁还被拿着（另开一次锁文件拿不到）。
func lockHeld(t *testing.T, p Paths) bool {
	t.Helper()
	f, err := os.OpenFile(p.Lock, os.O_RDWR, 0o600)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	err = syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB)
	if err == nil {
		_ = syscall.Flock(int(f.Fd()), syscall.LOCK_UN)
		return false
	}
	if !errors.Is(err, syscall.EWOULDBLOCK) {
		t.Fatal(err)
	}
	return true
}

func TestServeDrainsBeforeReleasingTheLock(t *testing.T) {
	for _, how := range []string{"sigterm", "handover"} {
		t.Run(how, func(t *testing.T) {
			p := testPaths(t)
			h := &drainHandler{fakeHandler: newFakeHandler(), draining: make(chan struct{}), release: make(chan struct{})}
			r := serve(t, p, h, time.Minute)
			c := dial(t, p)
			if how == "sigterm" {
				r.stop()
			} else {
				c.call(`{"id":1,"method":"core.handover"}`)
			}
			<-h.draining
			if _, err := net.Dial("unix", p.Socket); err == nil {
				t.Error("等手上的事时还接新连接")
			}
			if got := c.call(`{"id":2,"method":"conv.echo"}`); got["ok"] != true {
				t.Errorf("等手上的事时连着的客户端没收到应答：%v", got)
			}
			if !lockHeld(t, p) {
				t.Error("手上的事还没做完就放开了锁")
			}
			select {
			case <-r.done:
				t.Fatal("手上的事还没做完 Serve 就返回了")
			default:
			}
			close(h.release)
			r.exited()
			if lockHeld(t, p) {
				t.Error("退出后锁没放开")
			}
		})
	}
}

func TestMuxDrainsEveryHandler(t *testing.T) {
	a := &drainHandler{fakeHandler: newFakeHandler(), draining: make(chan struct{}), release: make(chan struct{})}
	b := &drainHandler{fakeHandler: newFakeHandler(), draining: make(chan struct{}), release: make(chan struct{})}
	close(a.release)
	close(b.release)
	var m Mux
	m.Handle("conv.", a)
	m.HandleAsync("accounts.", b)
	m.Handle("files.", newFakeHandler())
	m.Drain()
	for _, h := range []*drainHandler{a, b} {
		select {
		case <-h.draining:
		default:
			t.Error("有处理器没收到 Drain")
		}
	}
}
