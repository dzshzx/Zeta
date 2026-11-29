package ui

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

	"github.com/dzshzx/Zeta/hub"
	"github.com/egoist/mygo"
)

// fakeSystem 是测试用的 system：选文件、保存对话框照 pick、save 答（没设时是取消了），打开、在文件夹中显示只记下来。
type fakeSystem struct {
	mu               sync.Mutex
	pick             func(title string, images, folder bool) []string
	save             func(title, name string, filters []mygo.FileFilter, data []byte) (string, error)
	opened, revealed []string
}

func (s *fakeSystem) Pick(title string, images, folder bool) []string {
	if s.pick == nil {
		return nil
	}
	return s.pick(title, images, folder)
}

func (s *fakeSystem) SaveFile(title, name string, filters []mygo.FileFilter, data []byte) (string, error) {
	if s.save == nil {
		return "", nil
	}
	return s.save(title, name, filters, data)
}

func (s *fakeSystem) OpenPath(path string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.opened = append(s.opened, path)
	return nil
}

func (s *fakeSystem) Reveal(path string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.revealed = append(s.revealed, path)
}

func (s *fakeSystem) got() (opened, revealed []string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.Clone(s.opened), slices.Clone(s.revealed)
}

// newTestApp 是测试用的 App：碰系统的都换成 fakeSystem（testSystem 取它），图片的临时文件写进测试的临时目录。
func newTestApp(t *testing.T, h *hub.Hub, run, post func(func())) *App {
	t.Helper()
	return newApp(h, run, post, &fakeSystem{}, t.TempDir())
}

// testSystem 是 newTestApp 建的 app 的 fakeSystem。
func testSystem(app *App) *fakeSystem { return app.sys.(*fakeSystem) }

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

// 同一张图同时要几次（看大图的拖出去和复制一起来）：只取、只写一次，后来的等先来的那次的结果。
// 取数据卡在 gate 上：第一次进了取数据以后再起第二次，等它确实停下来（blockedIn）再看取了几次，然后放开。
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

// tempAgain 是 TestTempImagesShareOneWrite 的第二次 Temp：单独一个函数，blockedIn 按名字在调用栈里认它。
func tempAgain(files *imageFiles, fetch func() ([]byte, error), paths chan<- string) {
	p, _ := files.Temp("k", "a.png", fetch)
	paths <- p
}

// blockedIn 等到调用栈里有函数 name 的那个 goroutine 停在收通道上（最多 5 秒，到了算失败）。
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

// 另存为：标题是「保存图片」，类型按文件名的扩展名给。
func TestSaveImageFilter(t *testing.T) {
	f := newFixture(t)
	var got []mygo.FileFilter
	testSystem(f.app).save = func(title, name string, filters []mygo.FileFilter, data []byte) (string, error) {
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
