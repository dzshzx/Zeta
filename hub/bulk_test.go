package hub

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/dzshzx/Zeta/client/hostlink"
	"github.com/dzshzx/Zeta/hub/host"
	"github.com/dzshzx/Zeta/hub/hubtest"
)

func TestBigRepliesDoNotHoldUpTheChat(t *testing.T) {
	f := newChatFixture(t)
	convID := f.hub.OpenSession(hostlink.Session{Backend: f.id, ID: "s1"})
	conv := f.hub.Conv(convID).Conv.Name()
	f.take()
	started, release := make(chan struct{}), make(chan struct{})
	t.Cleanup(func() {
		select {
		case <-release:
		default:
			close(release)
		}
	})
	f.devices.Handle("sessions.image", func(_ *hubtest.ChatLink, _ hubtest.Call) (json.RawMessage, error) {
		close(started)
		<-release
		return hubtest.PNG([]byte("png!"))
	})
	load := f.hub.ImageLoader(f.id)
	loaded := make(chan error, 1)
	go func() {
		_, err := load("/home/box/.gemini/antigravity/conversations/s1.pb", "0.1", 0, 0)
		loaded <- err
	}()
	<-started

	pushed := make(chan struct{})
	go func() {
		f.link().Push(`{"type":"conv.state","conv":"` + conv + `","full":true,"title":"推来的标题"}`)
		close(pushed)
	}()
	select {
	case <-pushed:
	case <-time.After(5 * time.Second):
		t.Fatal("取图没完时对话的推送被挡住了")
	}
	if f.take(); f.state.Title != "推来的标题" {
		t.Errorf("推送没送到：%+v", f.state)
	}
	close(release)
	if err := <-loaded; err != nil {
		t.Fatal(err)
	}
	if n := len(f.devices.Bulks()); n != 1 {
		t.Errorf("取大块数据的连接起了 %d 条", n)
	}
}

func TestBulkLinkOpensLazilyAndClosesWhenIdle(t *testing.T) {
	f := newChatFixture(t)
	f.hub.bulkIdle = 20 * time.Millisecond
	f.devices.Handle("sessions.image", func(*hubtest.ChatLink, hubtest.Call) (json.RawMessage, error) {
		return hubtest.PNG([]byte("png!"))
	})
	f.devices.Handle("sessions.export", hubtest.ExportReply)
	load := f.hub.ImageLoader(f.id)
	if n := len(f.devices.Bulks()); n != 0 {
		t.Fatalf("还没取就连了 %d 条", n)
	}
	if _, err := load("/f", "0.0", 0, 0); err != nil {
		t.Fatal(err)
	}
	first := f.devices.Bulks()[0]
	waitUntil(t, 5*time.Second, "闲着的连接关掉", first.Closed)
	f.hub.bulks[f.id].idle = time.Hour
	f.hub.Export(f.listed()[:1], time.Now(), func(Exported) {}, func(err error) { t.Error(err) })
	if bulks := f.devices.Bulks(); len(bulks) != 2 || bulks[1].Closed() {
		t.Errorf("再要用时没重新连：%d 条", len(bulks))
	}
	f.hub.closeBulk(f.id)
	if !f.devices.Bulks()[1].Closed() {
		t.Error("closeBulk 没关掉")
	}
}

func TestBatchesRunFourAtATimePerHost(t *testing.T) {
	d := hubtest.NewDevices()
	h, _ := newHub(t, d)
	a, _ := h.AddHost("a", "", d.Found("a"))
	b, _ := h.AddHost("b", "", d.Found("b"))
	h.ListAll()
	var list []hostlink.Session
	for i := range 6 {
		list = append(list, hostlink.Session{Backend: a.ID, ID: fmt.Sprintf("a%d", i)})
	}
	list = append(list, hostlink.Session{Backend: b.ID, ID: "b0"}, hostlink.Session{Backend: b.ID, ID: "b1"})

	var mu sync.Mutex
	busy, peak := map[string]int{}, map[string]int{}
	release := make(chan struct{})
	d.Handle("sessions.archive", func(l *hubtest.ChatLink, _ hubtest.Call) (json.RawMessage, error) {
		mu.Lock()
		busy[l.Host]++
		peak[l.Host] = max(peak[l.Host], busy[l.Host])
		mu.Unlock()
		<-release
		mu.Lock()
		busy[l.Host]--
		mu.Unlock()
		return json.RawMessage(`{}`), nil
	})
	done := make(chan struct{})
	go func() {
		defer close(done)
		h.SetArchived(list, true, func(err error) { t.Error(err) })
	}()
	deadline := time.Now().Add(5 * time.Second)
	for {
		mu.Lock()
		na, nb := busy[a.ID], busy[b.ID]
		mu.Unlock()
		if na == perDevice && nb == 2 {
			break
		}
		if time.Now().After(deadline) {
			close(release)
			<-done
			t.Fatalf("没有同时发：a %d 个、b %d 个", na, nb)
		}
		time.Sleep(time.Millisecond)
	}
	close(release)
	<-done
	if peak[a.ID] != perDevice || peak[b.ID] != 2 {
		t.Errorf("同时发的最多：a %d、b %d", peak[a.ID], peak[b.ID])
	}
	if got := d.TakeCalls("sessions."); len(got) != len(list) {
		t.Errorf("发出 %q", got)
	}
}

func TestExportKeepsTheOrder(t *testing.T) {
	d := hubtest.NewDevices()
	h, _ := newHub(t, d)
	a, _ := h.AddHost("a", "", d.Found("a"))
	b, _ := h.AddHost("b", "", d.Found("b"))
	list := []hostlink.Session{{Backend: b.ID, ID: "b0"}, {Backend: a.ID, ID: "a0"}, {Backend: b.ID, ID: "b1"}}
	answered := make(chan struct{})
	d.Handle("sessions.export", func(l *hubtest.ChatLink, c hubtest.Call) (json.RawMessage, error) {
		if l.Host == a.ID {
			defer close(answered)
			return hubtest.ExportReply(l, c)
		}
		select {
		case <-answered:
		case <-time.After(5 * time.Second):
		}
		return hubtest.ExportReply(l, c)
	})
	var got Exported
	h.Export(list, time.Date(2026, 11, 22, 9, 5, 0, 0, time.UTC), func(e Exported) { got = e }, func(err error) { t.Error(err) })
	var order []string
	for _, part := range strings.Split(got.Content, "\n---\n\n") {
		order = append(order, strings.TrimPrefix(strings.SplitN(part, "\n", 2)[0], "# 对话 "))
	}
	if fmt.Sprint(order) != "[b0 a0 b1]" || got.Name != "Zeta-3个对话-20261122-0905.md" {
		t.Errorf("接起来的先后 %v，文件名 %q", order, got.Name)
	}
	if calls := d.TakeCalls("sessions."); len(calls) != 2 {
		t.Errorf("发出 %q", calls)
	}
}

func TestBackgroundTimeout(t *testing.T) {
	h, _ := newHub(t, hubtest.NewDevices())
	var limited, unlimited bool
	h.background(time.Minute, func(ctx context.Context) func() {
		_, limited = ctx.Deadline()
		return func() {}
	})
	applied := false
	h.background(0, func(ctx context.Context) func() {
		_, unlimited = ctx.Deadline()
		return func() { applied = true }
	})
	if !limited || unlimited || !applied {
		t.Errorf("带时限 %v，不带 %v，交回 %v", limited, !unlimited, applied)
	}
}

// C9a: bulkLink.Close() 置终态后再次 Call 立即报错且不再触发 open()；
// 并发 Close() 发生在 Call 在途时，返回后立即关闭 link 且不挂空闲定时器。
func TestBulkLinkClosePreventsReopenAndConcurrentCloseDoesNotLeakTimer(t *testing.T) {
	f := newChatFixture(t)
	h, _ := f.hub.Host(f.id)
	var mu sync.Mutex
	opens := 0
	b := &bulkLink{
		open: func() host.ChatLink {
			mu.Lock()
			opens++
			mu.Unlock()
			return f.devices.OpenBulk(h)
		},
		idle: 20 * time.Millisecond,
	}
	b.Close()
	if _, err := b.Call(context.Background(), "sessions.image", nil); err == nil {
		t.Fatal("bulkLink.Close() 后 Call 应立即返回错误")
	}
	mu.Lock()
	gotOpens := opens
	mu.Unlock()
	if gotOpens != 0 {
		t.Fatalf("bulkLink.Close() 后不得再调用 open()，实际调用 %d 次", gotOpens)
	}

	// 并发场景：Call 已打开 link 正在执行时 Close()，Call 返回后不得挂空闲定时器。
	started := make(chan struct{})
	release := make(chan struct{})
	f.devices.Handle("sessions.image", func(*hubtest.ChatLink, hubtest.Call) (json.RawMessage, error) {
		close(started)
		<-release
		return hubtest.PNG([]byte("png!"))
	})
	b2 := &bulkLink{
		open: func() host.ChatLink { return f.devices.OpenBulk(h) },
		idle: 20 * time.Millisecond,
	}
	done := make(chan struct{})
	go func() {
		defer close(done)
		_, _ = b2.Call(context.Background(), "sessions.image", nil)
	}()
	<-started
	b2.Close()
	close(release)
	<-done
	b2.mu.Lock()
	hasTimer := b2.timer != nil
	hasLink := b2.link != nil
	b2.mu.Unlock()
	if hasTimer || hasLink {
		t.Fatalf("并发 Close 后 Call 返回不应残留 link 或空闲定时器：hasTimer=%v hasLink=%v", hasTimer, hasLink)
	}
}

func TestCloseIdleBulkClosesLinkWithoutPoisoningInFlightCaller(t *testing.T) {
	f := newChatFixture(t)
	f.devices.Handle("system.translate_thinking", func(*hubtest.ChatLink, hubtest.Call) (json.RawMessage, error) {
		return json.RawMessage(`{"status":"translated","translation":"ok"}`), nil
	})

	// 1. 先打通一次 bulk 连接，确保已有底层 link；随后再取一个尚未进入 Call 的调用器（busy==0）。
	cl, err := f.hub.BulkCaller(f.id)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := cl.Caller().Call(context.Background(), "system.translate_thinking", map[string]any{"text": "first"}); err != nil {
		t.Fatalf("首次调用失败：%v", err)
	}
	if n := len(f.devices.Bulks()); n != 1 {
		t.Fatalf("期望建立 1 条 bulk 连接，实际 %d", n)
	}
	first := f.devices.Bulks()[0]

	// 2. 在已拿到 cl 但尚未进入 Call()（busy==0）的窗口触发 away/silent 空闲回收 closeIdleBulk。
	f.hub.closeIdleBulk(f.id)
	if !first.Closed() {
		t.Fatal("closeIdleBulk 应关闭当前空闲的底层连接")
	}

	// 3. 此前已取出的调用器继续发起 Call：不得报 bulk link closed，应按需重连新连接成功。
	if _, err := cl.Caller().Call(context.Background(), "system.translate_thinking", map[string]any{"text": "second"}); err != nil {
		t.Fatalf("closeIdleBulk 后已取出的调用器不应永久报闭链：%v", err)
	}
	if bulks := f.devices.Bulks(); len(bulks) != 2 || bulks[1].Closed() {
		t.Fatalf("closeIdleBulk 后再次调用应按需重连第 2 条连接，实际 %d 条", len(bulks))
	}
}
