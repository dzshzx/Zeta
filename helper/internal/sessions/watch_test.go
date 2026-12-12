package sessions

import (
	"maps"
	"os"
	"slices"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/dzshzx/Zeta/helper/core"
	"github.com/dzshzx/Zeta/helper/internal/fsutil"
	"github.com/dzshzx/Zeta/helper/internal/harness"
)

// Force 过的项不管和上次发的同不同都发，不在列表里的发 remove；只发一次。
func TestSessionWatchForcedItems(t *testing.T) {
	e := harness.NewEnvAt(t.TempDir(), "zeta")
	e.TmpDir = t.TempDir()
	const sessionA = "aaaaaaaa-0000-0000-0000-000000000001"
	writeLinesForTest(t, e.Root+"/-w/"+sessionA+".jsonl", `{"type":"user","cwd":"/w","message":{"content":"一"}}`)
	var sent []fsutil.Obj
	w := &SessionWatch{e: e, send: func(v any) error {
		sent = append(sent, v.(fsutil.Obj))
		return nil
	}}
	gone := "cccccccc-0000-0000-0000-000000000003"
	for _, step := range []func(){
		func() { _ = w.publish(true) },
		func() { _ = w.publish(false) }, // 没变：不发
		func() {
			w.Force([]string{sessionA, gone})
			_ = w.publish(false)
		},
		func() { _ = w.publish(false) }, // 发过了：不再发
	} {
		step()
	}
	if len(sent) != 2 {
		t.Fatalf("发了 %d 次：%v", len(sent), sent)
	}
	got := sent[1]
	upsert, _ := got["upsert"].([]fsutil.Obj)
	remove, _ := got["remove"].([]string)
	if len(upsert) != 1 || upsert[0]["id"] != sessionA || !slices.Equal(remove, []string{gone}) {
		t.Fatalf("Force 后发的：%v", got)
	}
}

// 列出目录之后、登记上级目录之前才建的项目目录没有事件可等，登记完要重列一遍把它补上。
func TestSessionWatchCatchesDirCreatedWhileRegistering(t *testing.T) {
	e := harness.NewEnvAt(t.TempDir(), "zeta")
	if err := os.MkdirAll(e.Root, 0o755); err != nil {
		t.Fatal(err)
	}
	w := &SessionWatch{e: e, watched: map[string]watch{}}
	events := w.open()
	if w.notify == nil {
		t.Fatal("inotify 打不开")
	}
	defer func() {
		_ = w.notify.Close()
		for range events {
		}
	}()
	late := e.Root + "/-late"
	w.ensureWatches(func() map[string]uint32 {
		want := w.wantedDirs()
		if err := os.MkdirAll(late, 0o755); err != nil {
			t.Fatal(err)
		}
		return want
	})
	if _, ok := w.watched[late]; !ok {
		t.Fatalf("没有监听刚建的项目目录，已监听 %v", slices.Sorted(maps.Keys(w.watched)))
	}
}

// 项目目录删掉又建、或挪走换了新的，中间没来得及重新登记：路径没变，监听要换到新目录上。
func TestSessionWatchFollowsRecreatedDir(t *testing.T) {
	for what, remove := range map[string]func(string) error{
		"删掉": os.Remove,
		"挪走": func(dir string) error { return os.Rename(dir, dir+".old") },
	} {
		e := harness.NewEnvAt(t.TempDir(), "zeta")
		dir := e.Root + "/-p"
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		w := &SessionWatch{e: e, watched: map[string]watch{}}
		events := w.open()
		if w.notify == nil {
			t.Fatal("inotify 打不开")
		}
		defer func() {
			_ = w.notify.Close()
			for range events {
			}
		}()
		w.ensureWatches(w.wantedDirs)
		before := w.watched[dir]
		w.ensureWatches(w.wantedDirs)
		if w.watched[dir] != before {
			t.Fatalf("目录没变，登记却从 %v 变成 %v", before, w.watched[dir])
		}
		if err := remove(dir); err != nil {
			t.Fatal(err)
		}
		if err := os.Mkdir(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		w.ensureWatches(w.wantedDirs)
		if w.watched[dir].wd == before.wd {
			t.Fatalf("%s重建后还指着原来的目录", what)
		}
	}
}

func TestWatchCoalescesBurstsAndJoinsOnUnwatch(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		e := harness.NewEnvAt(t.TempDir(), "zeta")
		e.TmpDir = t.TempDir()
		const delay = time.Second
		h := NewSessionsHandler(e, WatchOptions{Debounce: delay, Poll: time.Hour})
		events := make(chan bool, 10)
		var pushes atomic.Int32
		release := make(chan struct{})
		w := &SessionWatch{e: e, opts: h.opts, ready: make(chan struct{}), stop: make(chan struct{}), done: make(chan struct{}),
			send: func(any) error {
				if pushes.Add(1) == 2 {
					<-release
				}
				return nil
			}}
		h.watches[nil] = w
		unblock := sync.OnceFunc(func() { close(release) })
		defer h.Gone(nil)
		defer unblock()
		go func() { defer close(w.done); w.loop(events) }()
		<-w.ready
		synctest.Wait()
		if pushes.Load() != 1 {
			t.Fatalf("初始推送 %d 次", pushes.Load())
		}
		for i := range 10 {
			writeLinesForTest(t, e.Root+"/-w/aaaaaaaa-0000-0000-0000-000000000001.jsonl", `{"type":"user","message":{"content":"消息"}}`)
			events <- true
			synctest.Wait()
			if i < 9 {
				time.Sleep(delay / 10)
			}
		}
		synctest.Wait()
		if pushes.Load() != 1 {
			t.Errorf("合并期内已推送 %d 次", pushes.Load())
		}
		time.Sleep(delay / 10)
		synctest.Wait()
		if pushes.Load() != 2 {
			t.Fatalf("首个事件到期后累计推送 %d 次", pushes.Load())
		}
		unsubscribed := false
		go func() { _, _ = h.Request(nil, core.Request{Method: "sessions.unwatch"}); unsubscribed = true }()
		synctest.Wait()
		if unsubscribed {
			t.Error("推送未完成，退订已返回")
		}
		unblock()
		synctest.Wait()
		if !unsubscribed || len(h.watches) != 0 || pushes.Load() != 2 {
			t.Fatalf("退订=%v，订阅数=%d，推送数=%d", unsubscribed, len(h.watches), pushes.Load())
		}
	})
}

func TestWatchAcknowledgesRegistration(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h := NewSessionsHandler(nil, WatchOptions{})
		w := &SessionWatch{ready: make(chan struct{}), again: make(chan struct{}, 1)}
		h.watches[nil] = w
		done := make(chan struct{})
		go func() { _, _ = h.Request(nil, core.Request{Method: "sessions.watch"}); close(done) }()
		<-w.again
		synctest.Wait()
		select {
		case <-done:
			t.Error("目录尚未登记就确认了订阅")
		default:
		}
		close(w.ready)
		<-done
	})
}
