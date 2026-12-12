package sessions

import (
	"maps"
	"os"
	"slices"
	"testing"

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
	w.open()
	if w.notify == nil {
		t.Fatal("inotify 打不开")
	}
	defer w.notify.Close()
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
		w.open()
		if w.notify == nil {
			t.Fatal("inotify 打不开")
		}
		defer w.notify.Close()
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
