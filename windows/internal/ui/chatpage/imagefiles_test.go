package chatpage

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/dzshzx/Zeta/hub/chat/items"
	"github.com/dzshzx/Zeta/windows/internal/ui/chatview"
	"github.com/egoist/mygo"
)

func TestFallbackImageScopeSeparatesAgentsAndConversations(t *testing.T) {
	var page Page
	scope := func(session, agent string) func(items.Image) string {
		list := chatview.New()
		page.wireStores(list, "host", "conversation", agent, func() string { return session })
		return list.ImageScope
	}
	first, second, worker := scope("one", ""), scope("two", ""), scope("one", "worker")
	for _, im := range []items.Image{{Kind: items.File, Path: "/tmp/gone.png"}, {Kind: items.File, Path: "/tmp/gone.png", Version: "v1"}, {Kind: items.Linked, URL: "/tmp/gone.png"}, {Kind: items.Inline, Key: "i1"}} {
		if first(im) == second(im) || first(im) == worker(im) || second(im) == worker(im) {
			t.Fatalf("%v 不同来源的图片会串用", im.Kind)
		}
	}
	for _, im := range []items.Image{{Kind: items.Session, File: "/one.jsonl", Ref: "1"}, {Kind: items.Remote, URL: "https://example.com/a"}} {
		if first(im) != worker(im) {
			t.Fatalf("%v 相同来源的图片不能共享", im.Kind)
		}
	}
}

// 临时图片：每张图（按缓存键）一个子目录；这次运行里写过的再要时直接用，不再取；第一次写时清掉放了一天以上的，新的留着。
func TestTempImages(t *testing.T) {
	f := newFixture(t)
	files := f.app.images
	dir := files.dir
	old := filepath.Join(dir, "0123456789abcdef")
	fresh := filepath.Join(dir, "fedcba9876543210")
	for _, d := range []string{old, fresh} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(d, "a.png"), []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	long := time.Now().Add(-25 * time.Hour)
	if err := os.Chtimes(old, long, long); err != nil {
		t.Fatal(err)
	}
	shot := testImagePNG(t)
	fetches := 0
	fetch := func() ([]byte, error) { fetches++; return shot, nil }
	p1, err := files.Temp("session:/s.jsonl#1", "截图.png", fetch)
	if err != nil {
		t.Fatal(err)
	}
	if filepath.Base(p1) != "截图.png" || !strings.HasPrefix(p1, dir) {
		t.Fatalf("路径：%q", p1)
	}
	if got, err := os.ReadFile(p1); err != nil || !bytes.Equal(got, shot) {
		t.Fatalf("写进去的：%d 字节 %v", len(got), err)
	}
	if p2, err := files.Temp("session:/s.jsonl#1", "截图.png", fetch); err != nil || p2 != p1 || fetches != 1 {
		t.Fatalf("同一张图再要：%q %v，取了 %d 次", p2, err, fetches)
	}
	if p3, err := files.Temp("session:/s.jsonl#2", "截图.png", fetch); err != nil || p3 == p1 {
		t.Fatalf("另一张同名的图：%q %v", p3, err)
	}
	if _, err := files.Temp("session:/s.jsonl#3", "x.png", func() ([]byte, error) { return nil, errors.New("取不到") }); err == nil {
		t.Error("取不到时该出错")
	}
	if _, err := os.Stat(old); !os.IsNotExist(err) {
		t.Errorf("放了一天以上的没清掉：%v", err)
	}
	if _, err := os.Stat(fresh); err != nil {
		t.Errorf("新的被清掉了：%v", err)
	}
	if leftovers, _ := filepath.Glob(filepath.Join(dir, "*", "*.part")); len(leftovers) != 0 {
		t.Errorf("留下了没写完的：%v", leftovers)
	}
}

func TestTempImagesShareOneWrite(t *testing.T) {
	f := newFixture(t)
	files := f.app.images
	shot := testImagePNG(t)
	entered, gate := make(chan struct{}, 2), make(chan struct{})
	var mu sync.Mutex
	fetches := 0
	fetch := func() ([]byte, error) {
		mu.Lock()
		fetches++
		mu.Unlock()
		entered <- struct{}{}
		<-gate
		return shot, nil
	}
	count := func() int { mu.Lock(); defer mu.Unlock(); return fetches }
	paths := make(chan string, 2)
	go func() { p, _ := files.Temp("k", "a.png", fetch); paths <- p }()
	<-entered // 第一次正在取
	go tempAgain(files, fetch, paths)
	blockedIn(t, "tempAgain")
	if n := count(); n != 1 {
		t.Fatalf("第二次没等第一次，自己也去取了：取了 %d 次", n)
	}
	close(gate)
	p1, p2 := <-paths, <-paths
	if p1 == "" || p1 != p2 || count() != 1 {
		t.Fatalf("两次拿到 %q、%q，取了 %d 次", p1, p2, count())
	}
}

func tempAgain(files *imageFiles, fetch func() ([]byte, error), paths chan<- string) {
	p, _ := files.Temp("k", "a.png", fetch)
	paths <- p
}

func blockedIn(t *testing.T, name string) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	buf := make([]byte, 1<<20)
	for time.Now().Before(deadline) {
		n := runtime.Stack(buf, true)
		for _, g := range strings.Split(string(buf[:n]), "\n\n") {
			if strings.Contains(g, "[chan receive") && strings.Contains(g, "."+name+"(") {
				return
			}
		}
		runtime.Gosched()
	}
	t.Fatalf("%s 没停下来", name)
}

func TestSaveImageFilter(t *testing.T) {
	f := newFixture(t)
	var got []mygo.FileFilter
	testSystem(f.app).Save = func(title, name string, filters []mygo.FileFilter, data []byte) (string, error) {
		if title != "保存图片" || name != "图.jpg" {
			t.Errorf("标题 %q，名字 %q", title, name)
		}
		got = filters
		return "", nil
	}
	if path, err := f.app.images.Save([]byte("x"), "图.jpg"); path != "" || err != nil {
		t.Fatalf("取消了：%q %v", path, err)
	}
	if len(got) != 1 || got[0].Name != "JPG" || !slices.Equal(got[0].Extensions, []string{"jpg"}) {
		t.Fatalf("类型：%+v", got)
	}
}
