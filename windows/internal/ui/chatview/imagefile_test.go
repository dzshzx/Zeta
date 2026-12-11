package chatview

import (
	"bytes"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/dzshzx/Zeta/hub/chat/items"
	"github.com/dzshzx/Zeta/windows/internal/ui/uitest/tester"
	"github.com/egoist/mygo/transfer"
	"github.com/egoist/mygo/ui"
)

// 300×200 的图在 900×700 的测试窗里看大图：放大两倍成 600×400，在标题栏（52）和底栏（128）之间、翻页键让出的两边之间居中，
// 在 imageRect；imageX、imageY 是它的中心。
var imageRect = ui.Rect{X: 150, Y: 112, W: 600, H: 400}

const imageX, imageY float32 = 450, 312

// savedImage 是交给 fakeFiles.Save 的一张图。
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
	f.mu.Lock()
	path, ok := f.temps[key]
	f.mu.Unlock()
	if ok {
		return path, nil
	}
	if f.gate != nil {
		<-f.gate
	}
	b, err := data()
	if err != nil {
		return "", err
	}
	path = filepath.Join(f.dir, "temp", name)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return "", err
	}
	if err := os.WriteFile(path, b, 0o644); err != nil {
		return "", err
	}
	f.mu.Lock()
	f.temps[key] = path
	f.mu.Unlock()
	f.note("temp " + path)
	return path, nil
}

func (f *fakeFiles) Open(path string) error { f.note("open " + path); return nil }

func (f *fakeFiles) Reveal(path string) { f.note("reveal " + path) }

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

// waitFor 等后台做完的事让 done 成立，最多 5 秒。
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

// finish 画一帧，再让开合动画放完。
func finish(tt *ui.Tester) {
	tt.Frame()
	tt.Advance(time.Second)
}

// userImages 是带 n 张会话记录里的图的一条用户消息。
func userImages(t *testing.T, n int) []items.Item {
	t.Helper()
	var list []string
	for i := range n {
		list = append(list, `{"kind":"session","file":"/s.jsonl","ref":"`+string(rune('1'+i))+`"}`)
	}
	return decodeItems(t, `[{"kind":"user","id":"u","text":"看图","images":[`+strings.Join(list, ",")+`]}]`)
}

// oneImage 是一条带一张 300×200 的图（shot）的用户消息的列表，画在测试窗里、图已载入；still 时开合不放动画。
func oneImage(t *testing.T, files *fakeFiles, still bool) (ch *Chat, tt *ui.Tester, w *viewing, shot []byte) {
	t.Helper()
	shot = testPNG(t, 300, 200)
	ch = New()
	ch.LoadImage = func(file, ref string, maxEdge, minEdge int) ([]byte, error) { return shot, nil }
	ch.SetItems(userImages(t, 1))
	tt, w = viewerTesterWith(ch, false, files, still)
	settleImages(ch, tt)
	tt.Advance(time.Second) // 列表跟到底的动画放完
	return ch, tt, w, shot
}

// firstImage 是界面上第一张图（读屏的「图片」）的位置。
func firstImage(t *testing.T, tt *ui.Tester) ui.Rect {
	t.Helper()
	a, ok := tt.AccessByRole(ui.RoleImage, "图片")
	if !ok {
		t.Fatal("没有图")
	}
	return a.Bounds
}

func center(r ui.Rect) (float32, float32) { return r.X + r.W/2, r.Y + r.H/2 }

// openFirst 点聊天里第一张图打开看大图，等开好；返回它。
func openFirst(t *testing.T, tt *ui.Tester, w *viewing) *Viewer {
	t.Helper()
	tt.ClickAt(center(firstImage(t, tt)))
	finish(tt)
	if w.v == nil {
		t.Fatal("没打开看大图")
	}
	tt.Advance(time.Second) // 和打开时的点击隔开，下一次点不算双击
	return w.v
}

// 聊天里的图右键：复制图片、另存为…、用默认应用打开；存过以后多一项「在文件夹中显示」。结果弹 toast，保存的 toast 上能点
// 「在文件夹中显示」；用默认应用打开的是写进临时目录、照规则起名的文件。没给 Files 时另存为、打开是灰的。
func TestChatImageMenu(t *testing.T) {
	files := newFakeFiles(t)
	ch, tt, _, shot := oneImage(t, files, true)
	x, y := center(firstImage(t, tt))
	menu := func() []string {
		tt.RightClickAt(x, y)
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
	tt, _ = viewerTester(bare, false, nil)
	settleImages(bare, tt)
	tt.RightClickAt(x, y)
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
	tt.RightClickAt(x, y)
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
	tt.Move(imageX, imageY)
	tt.Frame()
	if len(files.saves()) != 0 || w.v.task != nil || len(w.v.outs) != 0 {
		t.Fatalf("存了 %+v，准备了拖出去的 %d 个", files.saves(), len(w.v.outs))
	}
}

// 看大图里的图右键：同样的几项（复制、另存为带着 Ctrl+C、Ctrl+S），结果写在底栏下面。
func TestViewerImageMenu(t *testing.T) {
	files := newFakeFiles(t)
	_, tt, w, _ := oneImage(t, files, true)
	openFirst(t, tt, w)
	tt.RightClickAt(imageX, imageY)
	if got := tt.Menu(); !slices.Equal(got, []string{"复制图片", "另存为…", "用默认应用打开"}) {
		t.Fatalf("菜单：%q", got)
	}
	if err := tt.ChooseMenuItem("用默认应用打开"); err != nil {
		t.Fatal(err)
	}
	waitFor(t, tt, func() bool {
		return slices.ContainsFunc(files.calls(), func(s string) bool { return strings.HasPrefix(s, "open ") })
	})
	tt.RightClickAt(imageX, imageY)
	if err := tt.ChooseMenuItem("另存为…"); err != nil {
		t.Fatal(err)
	}
	waitText(t, tt, "已保存到 ")
	if w.v == nil {
		t.Fatal("右键菜单把看大图关上了")
	}
	tt.RightClickAt(imageX, imageY)
	if got := tt.Menu(); !slices.Contains(got, "在文件夹中显示") {
		t.Fatalf("存过以后的菜单：%q", got)
	}
	tt.CloseMenu()
}

// 看大图里没放大时按住图拖出去：当前这张载入了就准备临时文件（照规则起名，同一张图再打开时不再写），给的是这个文件；
// 拖的时候不平移。放大后按住拖动是平移，不拖出去。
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
	tt.Press(imageX, imageY)
	tt.Move(imageX+20, imageY+18)
	paths, err := v.offered.Files()
	if err != nil || !slices.Equal(paths, []string{temp}) {
		t.Fatalf("拖出去的文件：%q %v", paths, err)
	}
	if v.zoom.x != 0 || v.zoom.y != 0 {
		t.Errorf("拖出去时平移了：%+v", v.zoom)
	}
	tt.Key(0, ui.KeyEscape) // 放弃这次拖
	tt.Release(imageX+20, imageY+18)
	tt.Frame()

	// 放大后：拖动是平移
	tt.Advance(time.Second)
	tt.Wheel(imageX, imageY, 0, -100)
	tt.Frame()
	if w.v == nil || !v.zoom.zoomed() {
		t.Fatalf("没放大：开着 %v，%+v", w.v != nil, v.zoom)
	}
	v.offered = transfer.Data{}
	x0 := v.zoom.x
	tt.Press(imageX, imageY)
	tt.Move(imageX+20, imageY)
	tt.Release(imageX+20, imageY)
	tt.Frame()
	if len(v.offered.Formats()) != 0 || v.zoom.x-x0 != 20 {
		t.Errorf("放大后拖动：给了 %v，平移 %v", v.offered.Formats(), v.zoom.x-x0)
	}

	// 关上再打开：同一张图的临时文件不再写
	tt.Key(0, ui.KeyEscape)
	finish(tt)
	v = openFirst(t, tt, w)
	waitFor(t, tt, func() bool { d := v.outs[key]; return d != nil && d.ready() == temp })
	if n := len(slices.DeleteFunc(files.calls(), func(s string) bool { return !strings.HasPrefix(s, "temp ") })); n != 1 {
		t.Errorf("写了 %d 次临时文件", n)
	}
}

// 当前这张一显示就在后台准备临时文件，不等指针移上去；还没写好时开始拖不等它，这一下什么都不给；写好后再拖给的是它。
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
	tt.Press(imageX, imageY)
	tt.Move(imageX+20, imageY+18) // 文件还在等 gate：开始拖时等它的话这里回不来
	if len(v.offered.Formats()) != 0 {
		t.Fatalf("没写好时给了 %v", v.offered.Formats())
	}
	tt.Key(0, ui.KeyEscape)
	tt.Release(imageX+20, imageY+18)
	tt.Frame()

	close(files.gate)
	waitFor(t, tt, func() bool { return d.ready() != "" })
	tt.Advance(time.Second) // 不算双击
	tt.Press(imageX, imageY)
	tt.Move(imageX+20, imageY+18)
	paths, err := v.offered.Files()
	if err != nil || !slices.Equal(paths, []string{d.ready()}) {
		t.Fatalf("拖出去的文件：%q %v，写好的 %q", paths, err, d.ready())
	}
	tt.Key(0, ui.KeyEscape) // 放弃这次拖
	tt.Release(imageX+20, imageY+18)
	tt.Frame()
}

// 看大图显示着还在取的图：取到时就用这份数据写好本地文件，拖出去、复制、保存都用它，这张图从头到尾只取一次。
func TestViewerLoadedImageFetchedOnce(t *testing.T) {
	shot := testPNG(t, 300, 200)
	files := newFakeFiles(t)
	gate := make(chan struct{})
	var mu sync.Mutex
	fetches := 0
	ch := New()
	ch.LoadImage = func(file, ref string, maxEdge, minEdge int) ([]byte, error) {
		<-gate
		mu.Lock()
		fetches++
		mu.Unlock()
		return shot, nil
	}
	ch.SetItems(userImages(t, 1))
	tt, w := viewerTesterWith(ch, false, files, true)
	tt.Frame() // 聊天里开始取，卡在 gate
	w.v = NewViewer(ch, ch.items[0].Images, 0)
	tt.Frame() // 看大图显示着它
	close(gate)
	settleImages(ch, tt)
	v := w.v
	key := ch.items[0].Images[0].CacheKey()
	waitFor(t, tt, func() bool { d := v.outs[key]; return d != nil && d.ready() != "" })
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

// near：两个框差不到半个 DIP。
func near(a, b ui.Rect) bool {
	return max(math.Abs(float64(a.X-b.X)), math.Abs(float64(a.Y-b.Y)), math.Abs(float64(a.W-b.W)), math.Abs(float64(a.H-b.H))) < 0.5
}

// between：a 的每一边都在 from 和 to 之间（不含两端，那一边两头一样的除外）。
func between(a, from, to ui.Rect) bool {
	in := func(v, x, y float32) bool { return x == y && v == x || min(x, y) < v && v < max(x, y) }
	return in(a.X, from.X, to.X) && in(a.Y, from.Y, to.Y) && in(a.W, from.W, to.W) && in(a.H, from.H, to.H)
}

// 打开看大图：起点是聊天里被点的那张，飞着时聊天里那张不画；关上时终点是当前这张在聊天里的位置，缩到了才关上，
// 聊天里那张再画出来。飞到哪见 TestViewerFlight。
func TestViewerOpenCloseMotion(t *testing.T) {
	ch, tt, w, _ := oneImage(t, nil, false)
	thumb := firstImage(t, tt)
	key := ch.items[0].Images[0].CacheKey()
	tt.ClickAt(center(thumb))
	tt.Frame()
	v := w.v
	if v == nil {
		t.Fatal("没打开看大图")
	}
	if !near(v.motion.chat, thumb) || ch.hidden != key {
		t.Fatalf("开始时：起点 %+v，聊天里那张在 %+v，聊天里不画的 %q", v.motion.chat, thumb, ch.hidden)
	}
	finish(tt)
	tt.Frame()
	if ch.hiding != "" {
		t.Fatalf("开好了聊天里还不画 %q", ch.hiding)
	}
	if tt.FramePending() {
		t.Error("开好了还在要帧")
	}

	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if w.v == nil || !v.motion.closing || !near(v.motion.chat, thumb) || !near(v.motion.big, imageRect) {
		t.Fatalf("关上开始：开着 %v，%+v", w.v != nil, v.motion)
	}
	tt.Advance(motionAnimation.Duration / 2)
	if w.v == nil || ch.hidden != key {
		t.Fatalf("关到一半：开着 %v，聊天里不画的 %q", w.v != nil, ch.hidden)
	}
	tt.Advance(motionAnimation.Duration)
	tt.Frame()
	if w.v != nil || ch.hiding != "" {
		t.Fatalf("关上后：开着 %v，聊天里不画的 %q", w.v != nil, ch.hiding)
	}
}

// flightTester 只画 v 的开合进度（挂在一个空的框上），每帧把 animate 返回的样子记进 f；big 是看大图里的位置。
func flightTester(v *Viewer, key string, big ui.Rect, f *flight) *ui.Tester {
	return tester.New(func(c *ui.Context) {
		if !v.motion.done {
			*f = v.animate(c, ui.Box(c).Size(10, 10), key, big)
		}
	}, 900, 700)
}

// animate 每帧给的样子：打开时图从聊天里那张的位置走到看大图里的位置，遮罩跟着淡入，到了不再飞；关上时从看大图里的位置
// 走回 close 给的聊天里的位置，到了标成关好。
func TestViewerFlight(t *testing.T) {
	ch := New()
	list := userImages(t, 1)[0].Images
	key := list[0].CacheKey()
	thumb := ui.Rect{X: 600, Y: 500, W: 148, H: 148}
	ch.placed[key] = thumb
	v := NewViewer(ch, list, 0)
	var f flight
	tt := flightTester(v, key, imageRect, &f)
	tt.Frame()
	if !f.flying || !f.fromChat || !near(f.rect, thumb) || f.reveal != 0 || f.radius != thumbRadius {
		t.Fatalf("开始时：%+v", f)
	}
	tt.Advance(motionAnimation.Duration / 2)
	if !between(f.rect, thumb, imageRect) || !(f.reveal > 0 && f.reveal < 1) || ch.hidden != key {
		t.Errorf("一半时：%+v，聊天里不画的 %q", f, ch.hidden)
	}
	tt.Advance(motionAnimation.Duration)
	tt.Frame()
	if f.flying || f.reveal != 1 {
		t.Fatalf("开好了：%+v", f)
	}

	v.motion.close(imageRect, thumb)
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

// 聊天里拿不到那张的位置时（这里是条目换掉了、那张不在列表里），从中间缩放加淡入淡出：一头是看大图里的大小缩到 motionShrink 倍、
// 透明。
func TestViewerMotionWithoutPlace(t *testing.T) {
	ch, tt, w, _ := oneImage(t, nil, false)
	list := ch.items[0].Images
	ch.SetItems(decodeItems(t, `[{"kind":"user","id":"u2","text":"没有图"}]`))
	tt.Frame()
	w.v = NewViewer(ch, list, 0)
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
	w.v.close()
	finish(tt)
	if w.v != nil {
		t.Fatal("没关上")
	}

	// animate 给的：从缩小的那一头淡入
	v := NewViewer(New(), list, 0)
	var f flight
	ft := flightTester(v, list[0].CacheKey(), imageRect, &f)
	ft.Frame()
	if !f.flying || f.fromChat || !near(f.rect, shrunk(imageRect)) || f.alpha != 0 {
		t.Fatalf("开始时：%+v", f)
	}
}

// 遮罩跟着开合淡入淡出：打开到一半时比开好了亮（底下浅色的界面透出来得多）。
func TestViewerBackdropFades(t *testing.T) {
	frosted(t)
	_, tt, w, _ := oneImage(t, nil, false)
	luma := func() float64 {
		p := tt.Image().RGBAAt(30, 300)
		return 0.2126*float64(p.R) + 0.7152*float64(p.G) + 0.0722*float64(p.B)
	}
	under := luma()
	tt.ClickAt(center(firstImage(t, tt)))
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
