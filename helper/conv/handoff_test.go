package conv

import (
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/dzshzx/Zeta/helper/sessionproto"
)

// 会话正被别处占着：打开时输入栏就锁着，发不了消息；接不过来时还锁着，接过来以后解开。
func TestHandoffUnblocks(t *testing.T) {
	h := newHarness(t)
	busy, idle := "busy", "idle"
	occupant := &busy
	handed := make(chan sessionproto.Handoff, 2)
	h.m.deps.Coord.Occupant = func(session string) sessionproto.Occupancy {
		if session != "s1" || occupant == nil {
			return sessionproto.Occupancy{HandsOver: true}
		}
		return sessionproto.Occupancy{Status: occupant, HandsOver: *occupant == idle}
	}
	h.m.deps.Coord.Handoff = func(string) sessionproto.Handoff { return <-handed }

	h.call(1, "conv.open", map[string]any{"conv": "a", "session": "s1", "cwd": "/w"})
	h.call(2, "conv.open", map[string]any{"conv": "b", "session": "s2", "cwd": "/w"})
	waitFor(t, "打开时锁着", func() bool { return h.state(1, "blocked") == true })
	waitFor(t, "没人占着的不锁", func() bool { return h.state(2, "blocked") == false })
	if _, err := h.m.Request(1, "conv.send", []byte(`{"conv":"a","text":"一"}`)); !errors.Is(err, errBlocked) {
		t.Fatalf("锁着时发消息：%v", err)
	}
	if got := h.call(1, "conv.occupant", map[string]any{"conv": "a"}).(sessionproto.Occupancy); got.Status == nil || *got.Status != busy || got.HandsOver {
		t.Fatalf("占用：%+v", got)
	}

	handed <- sessionproto.Handoff{Status: &busy}
	if got := h.call(1, "conv.handoff", map[string]any{"conv": "a"}).(sessionproto.Handoff); got.Handed {
		t.Fatalf("那边正忙却交出来了：%+v", got)
	}
	if _, err := h.m.Request(1, "conv.send", []byte(`{"conv":"a","text":"一"}`)); !errors.Is(err, errBlocked) {
		t.Fatalf("没接过来却解开了：%v", err)
	}

	occupant = &idle
	handed <- sessionproto.Handoff{Handed: true}
	if got := h.call(1, "conv.handoff", map[string]any{"conv": "a"}).(sessionproto.Handoff); !got.Handed {
		t.Fatalf("没交出来：%+v", got)
	}
	waitFor(t, "接过来后解开", func() bool { return h.state(1, "blocked") == false })
	h.call(1, "conv.send", map[string]any{"conv": "a", "text": "一"})
	if len(h.starts) != 1 || !slices.Contains(h.starts[0].Args, "s1") {
		t.Fatalf("接过来以后发消息该起进程接着 s1：%+v", h.starts)
	}
}

// 要等的请求不挡着同一个客户端后面的请求：Start 把交接发出去就返回，交接还没完时同一条连接照样能发消息。
func TestPendingDoesNotHoldTheClient(t *testing.T) {
	h := newHarness(t)
	release := make(chan sessionproto.Handoff)
	h.m.deps.Coord.Handoff = func(string) sessionproto.Handoff { return <-release }
	h.call(1, "conv.open", map[string]any{"conv": "a", "session": "s1", "cwd": "/w"})

	started := make(chan any, 1)
	go func() {
		v, err := h.m.Start(1, "conv.handoff", []byte(`{"conv":"a"}`))
		if err != nil {
			t.Error(err)
		}
		started <- v
	}()
	var p Pending
	select {
	case v := <-started:
		p = v.(Pending)
	case <-time.After(5 * time.Second):
		t.Fatal("Start 在等交接，没有返回")
	}
	type result struct {
		v   any
		err error
	}
	done := make(chan result, 1)
	go func() { v, err := p(); done <- result{v, err} }()
	h.call(1, "conv.send", map[string]any{"conv": "a", "text": "一"})
	release <- sessionproto.Handoff{Handed: true}
	if r := <-done; r.err != nil || !r.v.(sessionproto.Handoff).Handed {
		t.Fatalf("交接结果：%v %v", r.v, r.err)
	}
}

// host_key：接着进程时是托管标识，没有进程时为空。
func TestStateHostKey(t *testing.T) {
	h := newHarness(t)
	h.call(1, "conv.open", map[string]any{"conv": "a", "cwd": "/w"})
	waitFor(t, "没进程时为空", func() bool { return h.state(1, "host_key") == "" })
	h.call(1, "conv.send", map[string]any{"conv": "a", "text": "一"})
	key := h.starts[0].Key
	if key == "" {
		t.Fatal("起进程没给托管标识")
	}
	waitFor(t, "接着进程时是托管标识", func() bool { return h.state(1, "host_key") == key })
}

// 核心里已有的对话再被打开时，背后没有自己的进程就再查一次别处占用：结束了的对话，终端里又接着它（claude --resume），
// 再打开就锁上，已经拿着它的客户端也跟着锁上。接着自己进程的不查：别处接回时 SessionStart hook 会让这边的进程退出。
func TestReopenChecksOccupant(t *testing.T) {
	h := newHarness(t)
	idle := "idle"
	var occupant *string
	h.m.deps.Coord.Occupant = func(session string) sessionproto.Occupancy {
		if session != "s1" || occupant == nil {
			return sessionproto.Occupancy{HandsOver: true}
		}
		return sessionproto.Occupancy{Status: occupant, HandsOver: true}
	}
	h.call(1, "conv.open", map[string]any{"conv": "a", "session": "s1", "cwd": "/w"})
	h.call(1, "conv.send", map[string]any{"conv": "a", "text": "一"})
	occupant = &idle
	h.call(2, "conv.open", map[string]any{"conv": "b", "session": "s1", "cwd": "/w"})
	waitFor(t, "接着自己进程的不锁", func() bool { return h.state(2, "blocked") == false })

	h.call(1, "conv.end", map[string]any{"conv": "a"})
	h.call(3, "conv.open", map[string]any{"conv": "c", "session": "s1", "cwd": "/w"})
	waitFor(t, "没进程了再打开就锁上", func() bool { return h.state(3, "blocked") == true })
	waitFor(t, "拿着它的客户端也锁上", func() bool { return h.state(1, "blocked") == true && h.state(2, "blocked") == true })
	if o, ok := h.state(3, "occupant").(map[string]any); !ok || o["status"] != idle {
		t.Fatalf("占用：%v", h.state(3, "occupant"))
	}
}
