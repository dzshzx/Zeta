package chatview

import (
	"bytes"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/dzshzx/Zeta/hub/chat/items"
	"github.com/dzshzx/Zeta/windows/internal/ui/uitest/tester"
	"github.com/dzshzx/Zeta/windows/internal/ui/widget"
	"github.com/egoist/mygo/transfer"
	"github.com/egoist/mygo/ui"
)

// 300×200 的图在 900×700 的测试窗里看大图：放大两倍成 600×400，在标题栏和底栏之间、翻页键让出的两边之间居中，
// 在 imageRect；imageX、imageY 是它的中心。
var imageRect = ui.Rect{X: imageX - 300, Y: imageY - 200, W: 600, H: 400}

const imageX, imageY float32 = 450, (700 + widget.TitleBarHeight - viewerBottom) / 2

type savedImage struct {
	data       []byte
	name, path string
}

// fakeFiles 是测试用的 ImageFiles：保存不弹对话框，直接说存到了 dir/saved/<名字>（不真写）；临时文件真写进 dir/temp，
// 同一个缓存键只写一次；打开、在文件夹中显示只记下来。gate 不为空时写临时文件先等它关上（测试控制什么时候写好）。
type fakeFiles struct {
	dir   string
	gate  chan struct{}
	mu    sync.Mutex
	saved []savedImage
	temps map[string]string
	log   []string // "temp <路径>"、"open <路径>"、"reveal <路径>"
}

func newFakeFiles(t *testing.T) *fakeFiles {
	return &fakeFiles{dir: t.TempDir(), temps: map[string]string{}}
}

func (f *fakeFiles) Save(data []byte, name string) (string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	path := filepath.Join(f.dir, "saved", name)
	f.saved = append(f.saved, savedImage{data: data, name: name, path: path})
	return path, nil
}

func (f *fakeFiles) Temp(key, name string, data func() ([]byte, error)) (string, error) {
	if f.gate != nil {
		<-f.gate
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if path, ok := f.temps[key]; ok {
		return path, nil
	}
	b, err := data()
	if err != nil {
		return "", err
	}
	// 预写与保存可以并发。每个键独占目录，写完后才允许其他操作读取。
	path := filepath.Join(f.dir, "temp", strconv.Itoa(len(f.temps)), name)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return "", err
	}
	if err := os.WriteFile(path, b, 0o644); err != nil {
		return "", err
	}
	f.temps[key] = path
	f.log = append(f.log, "temp "+path)
	return path, nil
}

// 不同会话图片的导出名可能在同一秒内相同。翻页预写第二张时，第一张仍可复制、保存和拖出。
func TestViewerTempKeepsImagesWithSameName(t *testing.T) {
	files := newFakeFiles(t)
	const name = "Zeta_20261214_185809.png"
	first, err := files.Temp("one", name, func() ([]byte, error) { return []byte("one"), nil })
	if err != nil {
		t.Fatal(err)
	}
	second, err := files.Temp("two", name, func() ([]byte, error) { return []byte("two"), nil })
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct{ path, want string }{{first, "one"}, {second, "two"}} {
		if data, err := os.ReadFile(tc.path); err != nil || string(data) != tc.want || filepath.Base(tc.path) != name {
			t.Fatalf("翻页后 %s 的内容为 %q，预期 %q，错误 %v", tc.path, data, tc.want, err)
		}
	}
}

func (f *fakeFiles) Open(path string) error {
	f.note("open " + path)
	return nil
}

func (f *fakeFiles) Reveal(path string) {
	f.note("reveal " + path)
}

func (f *fakeFiles) note(s string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.log = append(f.log, s)
}

func (f *fakeFiles) saves() []savedImage {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.saved)
}

func (f *fakeFiles) calls() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.log)
}

func waitFor(t *testing.T, tt *ui.Tester, done func() bool) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		tt.Frame()
		if done() {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("没等到；界面上：%q", tt.Texts())
}

func finish(tt *ui.Tester) {
	tt.Frame()
	tt.Advance(time.Second)
}

func userImages(t *testing.T, n int) []items.Item {
	t.Helper()
	var list []string
	for i := range n {
		list = append(list, `{"kind":"session","file":"/s.jsonl","ref":"`+string(rune('1'+i))+`"}`)
	}
	return decodeItems(t, `[{"kind":"user","id":"u","text":"看图","images":[`+strings.Join(list, ",")+`]}]`)
}

func oneImage(t *testing.T, files *fakeFiles, still bool) (ch *Chat, tt *ui.Tester, w *viewing, shot []byte) {
	t.Helper()
	shot = testPNG(t, 300, 200)
	ch = New()
	ch.LoadImage = func(file, ref string, maxEdge, minEdge int) ([]byte, error) { return shot, nil }
	ch.SetItems(userImages(t, 1))
	tt, w = viewerTesterWith(t, ch, false, files, still)
	settleImages(ch, tt)
	tt.Advance(time.Second) // 列表跟到底的动画放完
	return ch, tt, w, shot
}

func firstImage(t *testing.T, tt *ui.Tester) ui.Rect {
	t.Helper()
	a, ok := tt.AccessByRole(ui.RoleImage, "图片")
	if !ok {
		t.Fatal("没有图")
	}
	return a.Bounds
}

func center(r ui.Rect) (float32, float32) { return r.X + r.W/2, r.Y + r.H/2 }

func openFirst(t *testing.T, tt *ui.Tester, w *viewing) *Viewer {
	t.Helper()
	tt.ClickAt(firstImage(t, tt).Center())
	finish(tt)
	if w.v == nil {
		t.Fatal("没打开看大图")
	}
	tt.Advance(time.Second) // 和打开时的点击隔开，下一次点不算双击
	return w.v
}

func TestViewerCopySurvivesNavigation(t *testing.T) {
	for _, leave := range []string{"翻页", "关闭", "切换对话"} {
		t.Run(leave, func(t *testing.T) {
			ch := New()
			png := testPNG(t, 240, 160)
			ch.LoadImage = func(string, string, int, int) ([]byte, error) { return png, nil }
			ch.SetItems(userImages(t, 2))
			tt, w := viewerTester(t, ch, false, nil)
			settleImages(ch, tt)
			v := openFirst(t, tt, w)
			gate := make(chan struct{})
			ch.LoadImage = func(string, string, int, int) ([]byte, error) { <-gate; return png, nil }
			tt.SetClipboard("")
			if err := tt.Click("复制"); err != nil {
				t.Fatal(err)
			}
			job := v.task
			if job == nil {
				t.Fatal("没有发起复制")
			}
			switch leave {
			case "翻页":
				tester.Update(tt, func() { v.step(1) })
			case "关闭":
				tester.Update(tt, v.close)
			case "切换对话":
				w.v = nil
				w.chat = New()
				tester.Refresh(tt)
			}
			finish(tt)
			close(gate)
			waitFor(t, tt, func() bool { return job.done })
			tt.Frame()
			if got, err := tt.ClipboardData().Read(transfer.PNG); err != nil || !bytes.Equal(got, png) {
				t.Fatalf("离开图片后没有写入剪贴板，得到 %d 字节", len(got))
			}
			tt.SetClipboard("")
			tt.Frame()
			if got, _ := tt.ClipboardData().Read(transfer.PNG); len(got) != 0 {
				t.Fatal("重复写入了剪贴板")
			}
		})
	}
}

type delayedImageSave struct {
	*fakeFiles
	resume chan struct{}
}

func (f delayedImageSave) Save(data []byte, name string) (string, error) {
	<-f.resume
	return f.fakeFiles.Save(data, name)
}

func TestViewerSaveSurvivesClose(t *testing.T) {
	files := delayedImageSave{newFakeFiles(t), make(chan struct{})}
	ch, tt, w, _ := oneImage(t, nil, true)
	ch.Files = files
	v := openFirst(t, tt, w)
	if err := tt.Click("保存"); err != nil {
		t.Fatal(err)
	}
	job := v.task
	if job == nil {
		t.Fatal("没有发起保存")
	}
	tester.Update(tt, v.close)
	finish(tt)
	close(files.resume)
	waitFor(t, tt, func() bool { return job.done })
	tt.Frame()
	key := ch.scopedImageKey(ch.items[0].Images[0])
	if saved := files.saves(); len(saved) != 1 || ch.revealable(key) != saved[0].path {
		t.Fatalf("关闭后没有记住保存路径，得到 %q", ch.revealable(key))
	}
}

func TestImageMenuKeepsExportsSeparateAcrossHosts(t *testing.T) {
	files := newFakeFiles(t)
	for i, backend := range []string{"host1", "host2"} {
		ch := New()
		ch.ImageScope = func(im items.Image) string { return backend + "|" + im.CacheKey() }
		png := testPNG(t, 200+i*20, 160)
		ch.LoadImage = func(string, string, int, int) ([]byte, error) { return png, nil }
		ch.SetItems(userImages(t, 1))
		tt, _ := viewerTester(t, ch, false, files)
		settleImages(ch, tt)
		tt.Advance(time.Second)
		x, y := center(firstImage(t, tt))
		tt.RightClickAt(ui.Point{X: x, Y: y})
		if err := tt.ChooseMenuItem("另存为…"); err != nil {
			t.Fatal(err)
		}
		waitText(t, tt, "已保存到 ")
		saved := files.saves()
		if len(saved) != i+1 || !bytes.Equal(saved[i].data, png) {
			t.Fatalf("主机 %s 保存了其他主机的同名图片", backend)
		}
	}
}

func TestChatImageMenu(t *testing.T) {
	files := newFakeFiles(t)
	ch, tt, _, shot := oneImage(t, files, true)
	x, y := center(firstImage(t, tt))
	menu := func() []string {
		tt.RightClickAt(ui.Point{X: x, Y: y})
		return tt.Menu()
	}
	if got := menu(); !slices.Equal(got, []string{"复制图片", "另存为…", "用默认应用打开"}) {
		t.Fatalf("菜单：%q", got)
	}
	if err := tt.ChooseMenuItem("另存为…"); err != nil {
		t.Fatal(err)
	}
	waitText(t, tt, "已保存到 ")
	saved := files.saves()
	if len(saved) != 1 || !bytes.Equal(saved[0].data, shot) || !strings.HasPrefix(saved[0].name, "Zeta_") {
		t.Fatalf("保存：%+v", saved)
	}
	if err := tt.Click("在文件夹中显示"); err != nil {
		t.Fatalf("toast 上的在文件夹中显示：%v；%q", err, tt.Texts())
	}
	// 保存先经 Temp 拿本地文件（四件事共用的那一份），再弹保存框
	if got := files.calls(); len(got) != 2 || !strings.HasPrefix(got[0], "temp ") || got[1] != "reveal "+saved[0].path {
		t.Fatalf("toast 上点了：%q", got)
	}
	if got := menu(); !slices.Equal(got, []string{"复制图片", "另存为…", "用默认应用打开", "-", "在文件夹中显示"}) {
		t.Fatalf("存过以后的菜单：%q", got)
	}
	if err := tt.ChooseMenuItem("在文件夹中显示"); err != nil {
		t.Fatal(err)
	}
	menu()
	if err := tt.ChooseMenuItem("用默认应用打开"); err != nil {
		t.Fatal(err)
	}
	waitFor(t, tt, func() bool { return len(files.calls()) == 4 })
	// 打开用的是保存时已经写好的那个本地文件，不再写
	got := files.calls()
	temp := strings.TrimPrefix(got[0], "temp ")
	if got[2] != "reveal "+saved[0].path || got[3] != "open "+temp || !strings.HasPrefix(filepath.Base(temp), "Zeta_") ||
		filepath.Ext(temp) != ".png" {
		t.Fatalf("打开：%q", got)
	}
	tt.SetClipboard("")
	menu()
	if err := tt.ChooseMenuItem("复制图片"); err != nil {
		t.Fatal(err)
	}
	waitText(t, tt, "已复制图片")
	if clip, err := tt.ClipboardData().Read(transfer.PNG); err != nil || !bytes.Equal(clip, shot) {
		t.Fatalf("复制：%d 字节，%v", len(clip), err)
	}

	// 没给 Files：另存为、打开是灰的
	bare := New()
	bare.LoadImage = ch.LoadImage
	bare.SetItems(userImages(t, 1))
	tt, _ = viewerTester(t, bare, false, nil)
	settleImages(bare, tt)
	tt.RightClickAt(ui.Point{X: x, Y: y})
	if err := tt.ChooseMenuItem("另存为…"); err == nil {
		t.Error("没给 Files 时另存为该是灰的")
	}
}

// 认不出类型的图（显示得出，但 sessionproto.ImageMime 认不出：这里载入后把缓存里认出的类型清掉）：聊天里右键没有菜单，
// 看大图里保存、复制是灰的，Ctrl+S 不存，也不准备拖出去的文件。
func TestUnknownImageTypeCannotExport(t *testing.T) {
	files := newFakeFiles(t)
	ch, tt, w, _ := oneImage(t, files, true)
	e := ch.images.entries[ch.items[0].Images[0].CacheKey()]
	e.mu.Lock()
	e.mime = ""
	e.mu.Unlock()
	tt.Frame()
	x, y := center(firstImage(t, tt))
	tt.RightClickAt(ui.Point{X: x, Y: y})
	if got := tt.Menu(); len(got) != 0 {
		t.Fatalf("认不出类型时聊天里的菜单：%q", got)
	}
	tt.CloseMenu()
	openFirst(t, tt, w)
	for _, name := range []string{"保存", "复制"} {
		if b, ok := tt.AccessByRole(ui.RoleButton, name); !ok || !b.Disabled {
			t.Fatalf("认不出类型时%s该是灰的：%+v", name, b)
		}
	}
	tt.Key(ui.Cmd, ui.KeyS)
	tt.MoveTo(ui.Point{X: imageX, Y: imageY})
	tt.Frame()
	if len(files.saves()) != 0 || w.v.task != nil || len(w.v.outs) != 0 {
		t.Fatalf("存了 %+v，准备了拖出去的 %d 个", files.saves(), len(w.v.outs))
	}
}

func TestViewerImageMenu(t *testing.T) {
	files := newFakeFiles(t)
	_, tt, w, _ := oneImage(t, files, true)
	openFirst(t, tt, w)
	tt.RightClickAt(ui.Point{X: imageX, Y: imageY})
	if got := tt.Menu(); !slices.Equal(got, []string{"复制图片", "另存为…", "用默认应用打开"}) {
		t.Fatalf("菜单：%q", got)
	}
	if err := tt.ChooseMenuItem("用默认应用打开"); err != nil {
		t.Fatal(err)
	}
	waitFor(t, tt, func() bool {
		// Open 在后台返回以后，界面还要收到完成回调才会重新启用菜单。
		return w.v != nil && !w.v.busy() && slices.ContainsFunc(files.calls(), func(s string) bool { return strings.HasPrefix(s, "open ") })
	})
	tt.RightClickAt(ui.Point{X: imageX, Y: imageY})
	if err := tt.ChooseMenuItem("另存为…"); err != nil {
		t.Fatal(err)
	}
	waitText(t, tt, "已保存到 ")
	if w.v == nil {
		t.Fatal("右键菜单把看大图关上了")
	}
	tt.RightClickAt(ui.Point{X: imageX, Y: imageY})
	if got := tt.Menu(); !slices.Contains(got, "在文件夹中显示") {
		t.Fatalf("存过以后的菜单：%q", got)
	}
	tt.CloseMenu()
}

func TestViewerDragOut(t *testing.T) {
	files := newFakeFiles(t)
	ch, tt, w, _ := oneImage(t, files, true)
	v := openFirst(t, tt, w)
	key := ch.items[0].Images[0].CacheKey()
	waitFor(t, tt, func() bool { d := v.outs[key]; return d != nil && d.ready() != "" })
	temp := v.outs[key].ready()
	if !strings.HasPrefix(filepath.Base(temp), "Zeta_") || filepath.Ext(temp) != ".png" {
		t.Fatalf("临时文件：%q", temp)
	}
	tt.Press(ui.Point{X: imageX, Y: imageY}, 0)
	tt.MoveTo(ui.Point{X: imageX + 20, Y: imageY + 18})
	paths, err := v.offered.Files()
	if err != nil || !slices.Equal(paths, []string{temp}) {
		t.Fatalf("拖出去的文件：%q %v", paths, err)
	}
	if v.zoom.Peek().x != 0 || v.zoom.Peek().y != 0 {
		t.Errorf("拖出去时平移了：%+v", v.zoom)
	}
	tt.Key(0, ui.KeyEscape) // 放弃这次拖
	tt.Release(ui.Point{X: imageX + 20, Y: imageY + 18})
	tt.Frame()

	// 放大后：拖动是平移
	tt.Advance(time.Second)
	tt.Wheel(ui.Point{X: imageX, Y: imageY}, 0, -100, false, 0)
	tt.Frame()
	if w.v == nil || !v.zoom.Peek().zoomed() {
		t.Fatalf("没放大：开着 %v，%+v", w.v != nil, v.zoom)
	}
	v.offered = transfer.Data{}
	x0 := v.zoom.Peek().x
	tt.Press(ui.Point{X: imageX, Y: imageY}, 0)
	tt.MoveTo(ui.Point{X: imageX + 20, Y: imageY})
	tt.Release(ui.Point{X: imageX + 20, Y: imageY})
	tt.Frame()
	if len(v.offered.Formats()) != 0 || v.zoom.Peek().x-x0 != 20 {
		t.Errorf("放大后拖动：给了 %v，平移 %v", v.offered.Formats(), v.zoom.Peek().x-x0)
	}

	tt.Key(0, ui.KeyEscape)
	finish(tt)
	v = openFirst(t, tt, w)
	waitFor(t, tt, func() bool { d := v.outs[key]; return d != nil && d.ready() == temp })
	if n := len(slices.DeleteFunc(files.calls(), func(s string) bool { return !strings.HasPrefix(s, "temp ") })); n != 1 {
		t.Errorf("写了 %d 次临时文件", n)
	}
}

func TestViewerDragOutRightAway(t *testing.T) {
	files := newFakeFiles(t)
	files.gate = make(chan struct{})
	ch, tt, w, _ := oneImage(t, files, true)
	v := openFirst(t, tt, w)
	key := ch.items[0].Images[0].CacheKey()
	d := v.outs[key]
	if d == nil || d.ready() != "" {
		t.Fatalf("显示后：开始准备了 %v", d != nil)
	}
	tt.Press(ui.Point{X: imageX, Y: imageY}, 0)
	tt.MoveTo(ui.Point{X: imageX + 20, Y: imageY + 18}) // 文件还在等 gate：开始拖时等它的话这里回不来
	if len(v.offered.Formats()) != 0 {
		t.Fatalf("没写好时给了 %v", v.offered.Formats())
	}
	tt.Key(0, ui.KeyEscape)
	tt.Release(ui.Point{X: imageX + 20, Y: imageY + 18})
	tt.Frame()

	close(files.gate)
	waitFor(t, tt, func() bool { return d.ready() != "" })
	tt.Advance(time.Second)
	tt.Press(ui.Point{X: imageX, Y: imageY}, 0)
	tt.MoveTo(ui.Point{X: imageX + 20, Y: imageY + 18})
	paths, err := v.offered.Files()
	if err != nil || !slices.Equal(paths, []string{d.ready()}) {
		t.Fatalf("拖出去的文件：%q %v，写好的 %q", paths, err, d.ready())
	}
	tt.Key(0, ui.KeyEscape) // 放弃这次拖
	tt.Release(ui.Point{X: imageX + 20, Y: imageY + 18})
	tt.Frame()
}

func TestViewerLoadedImageFetchedOnce(t *testing.T) {
	shot := testPNG(t, 300, 200)
	files := newFakeFiles(t)
	gate := make(chan struct{})
	var mu sync.Mutex
	fetches := 0
	ch := New()
	ch.ImageScope = func(im items.Image) string { return "host|session|" + im.CacheKey() }
	ch.LoadImage = func(file, ref string, maxEdge, minEdge int) ([]byte, error) {
		<-gate
		mu.Lock()
		fetches++
		mu.Unlock()
		return shot, nil
	}
	ch.SetItems(userImages(t, 1))
	tt, w := viewerTesterWith(t, ch, false, files, true)
	tt.Frame() // 聊天里开始取，卡在 gate
	tester.Update(tt, func() { w.v = NewViewer(ch, ch.items[0].Images, 0) })
	tt.Frame() // 看大图显示着它
	close(gate)
	settleImages(ch, tt)
	v := w.v
	key := ch.scopedImageKey(ch.items[0].Images[0])
	waitFor(t, tt, func() bool { d := v.outs[key]; return d != nil && d.ready() != "" })
	files.mu.Lock()
	path := files.temps[key]
	files.mu.Unlock()
	if path == "" {
		t.Fatal("查看器的预写文件没有使用会话图片键")
	}
	tt.Key(ui.Cmd, ui.KeyC)
	waitText(t, tt, "已复制图片")
	tt.Key(ui.Cmd, ui.KeyS)
	waitText(t, tt, "已保存到 ")
	mu.Lock()
	n := fetches
	mu.Unlock()
	writes := slices.DeleteFunc(files.calls(), func(s string) bool { return !strings.HasPrefix(s, "temp ") })
	if n != 1 || len(writes) != 1 || strings.TrimPrefix(writes[0], "temp ") != v.outs[key].ready() {
		t.Fatalf("取了 %d 次，写了 %q，拖出去的 %q", n, writes, v.outs[key].ready())
	}
	if saved := files.saves(); len(saved) != 1 || !bytes.Equal(saved[0].data, shot) {
		t.Fatalf("保存：%+v", saved)
	}
}

func near(a, b ui.Rect) bool {
	return max(math.Abs(float64(a.X-b.X)), math.Abs(float64(a.Y-b.Y)), math.Abs(float64(a.W-b.W)), math.Abs(float64(a.H-b.H))) < 0.5
}

func between(a, from, to ui.Rect) bool {
	in := func(v, x, y float32) bool { return x == y && v == x || min(x, y) < v && v < max(x, y) }
	return in(a.X, from.X, to.X) && in(a.Y, from.Y, to.Y) && in(a.W, from.W, to.W) && in(a.H, from.H, to.H)
}

func TestViewerOpenCloseMotion(t *testing.T) {
	ch, tt, w, _ := oneImage(t, nil, false)
	thumb := firstImage(t, tt)
	key := ch.items[0].Images[0].CacheKey()
	tt.ClickAt(thumb.Center())
	tt.Frame()
	v := w.v
	if v == nil {
		t.Fatal("没打开看大图")
	}
	if !near(v.motion.chat, thumb) || ch.hidden.Peek() != key {
		t.Fatalf("开始时：起点 %+v，聊天里那张在 %+v，聊天里不画的 %q", v.motion.chat, thumb, ch.hidden.Peek())
	}
	finish(tt)
	tt.Frame()
	if ch.hidden.Peek() != "" {
		t.Fatalf("开好了聊天里还不画 %q", ch.hidden.Peek())
	}
	if tt.FrameRequested() {
		t.Error("开好了还在要帧")
	}

	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if w.v == nil || !v.motion.closing.Peek() || !near(v.motion.chat, thumb) || !near(v.motion.big, imageRect) {
		t.Fatalf("关上开始：开着 %v，%+v", w.v != nil, v.motion)
	}
	tt.Advance(motionAnimation.Duration / 2)
	if w.v == nil || ch.hidden.Peek() != key {
		t.Fatalf("关到一半：开着 %v，聊天里不画的 %q", w.v != nil, ch.hidden.Peek())
	}
	tt.Advance(motionAnimation.Duration)
	tt.Frame()
	if w.v != nil || ch.hidden.Peek() != "" {
		t.Fatalf("关上后：开着 %v，聊天里不画的 %q", w.v != nil, ch.hidden.Peek())
	}
}

func flightTester(t testing.TB, v *Viewer, big ui.Rect, f *flight) *ui.Tester {
	return tester.New(t, func() {
		v.mountMotion()
		ui.Watch(func() flight { return v.flight(big) }, func(value, _ flight) { *f = value })
	}, 900, 700)
}

func TestViewerFlight(t *testing.T) {
	ch := New()
	list := userImages(t, 1)[0].Images
	thumb := ui.Rect{X: 600, Y: 500, W: 148, H: 148}
	v := NewViewer(ch, list, 0)
	v.motion.chat = thumb
	var f flight
	tt := flightTester(t, v, imageRect, &f)
	if !f.flying || !f.fromChat || !near(f.rect, thumb) || f.reveal != 0 || f.radius != thumbRadius {
		t.Fatalf("开始时：%+v", f)
	}
	tt.Advance(motionAnimation.Duration / 2)
	if !between(f.rect, thumb, imageRect) || !(f.reveal > 0 && f.reveal < 1) {
		t.Errorf("一半时：%+v", f)
	}
	tt.Advance(motionAnimation.Duration)
	tt.Frame()
	if f.flying || f.reveal != 1 {
		t.Fatalf("开好了：%+v", f)
	}

	tester.Update(tt, func() { v.motion.close(imageRect, thumb) })
	tt.Frame()
	tt.Advance(motionAnimation.Duration / 2)
	if !f.flying || !between(f.rect, imageRect, thumb) {
		t.Errorf("关到一半：%+v", f)
	}
	tt.Advance(motionAnimation.Duration)
	tt.Frame()
	if !v.motion.done || !near(f.rect, thumb) {
		t.Fatalf("关上后：关好了 %v，%+v", v.motion.done, f)
	}
}

func TestViewerMotionWithoutPlace(t *testing.T) {
	ch, tt, w, _ := oneImage(t, nil, false)
	list := ch.items[0].Images
	tester.Update(tt, func() { ch.SetItems(decodeItems(t, `[{"kind":"user","id":"u2","text":"没有图"}]`)) })
	tester.Update(tt, func() { w.v = NewViewer(ch, list, 0) })
	tt.Frame()
	if w.v.motion.chat.W != 0 {
		t.Fatalf("起点：%+v", w.v.motion.chat)
	}
	for _, p := range []float32{0, 1} {
		f := flyAt(p, ui.Rect{}, imageRect)
		if !f.flying || f.alpha != p || f.fromChat {
			t.Fatalf("进度 %v：%+v", p, f)
		}
	}
	if f := flyAt(0, ui.Rect{}, imageRect); !near(f.rect, shrunk(imageRect)) {
		t.Fatalf("聊天那一头：%+v", f.rect)
	}
	finish(tt)
	tester.Update(tt, w.v.close)
	finish(tt)
	if w.v != nil {
		t.Fatal("没关上")
	}

	// animate 给的：从缩小的那一头淡入
	v := NewViewer(New(), list, 0)
	var f flight
	flightTester(t, v, imageRect, &f)
	if !f.flying || f.fromChat || !near(f.rect, shrunk(imageRect)) || f.alpha != 0 {
		t.Fatalf("开始时：%+v", f)
	}
}

func TestViewerBackdropFades(t *testing.T) {
	frosted(t)
	_, tt, w, _ := oneImage(t, nil, false)
	luma := func() float64 {
		p := tt.Image().RGBAAt(30, 300)
		return 0.2126*float64(p.R) + 0.7152*float64(p.G) + 0.0722*float64(p.B)
	}
	under := luma()
	tt.ClickAt(firstImage(t, tt).Center())
	tt.Frame()
	tt.Advance(motionAnimation.Duration / 2)
	half := luma()
	tt.Advance(motionAnimation.Duration)
	tt.Frame()
	open := luma()
	if w.v == nil || !(open < half && half < under) {
		t.Fatalf("亮度：底下 %.0f，一半 %.0f，开好了 %.0f", under, half, open)
	}
}
