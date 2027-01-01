package chatview

import (
	"bytes"
	"errors"
	"image"
	"image/gif"
	"image/png"
	"math"
	"os"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/dzshzx/Zeta/hub/chat/items"
	"github.com/dzshzx/Zeta/windows/internal/ui/uitest"
	"github.com/dzshzx/Zeta/windows/internal/ui/uitest/tester"
	"github.com/dzshzx/Zeta/windows/internal/ui/viewstate"
	"github.com/dzshzx/Zeta/windows/internal/ui/widget"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/transfer"
	"github.com/egoist/mygo/ui"
)

// TestMain 让本包的用例默认按「设置里关了半透明」画看大图的遮罩：不透明的深色，和用户关了半透明时走同一条路径。
// 无窗口测试窗用 mygo 的软件着色器逐像素解释毛玻璃（背景模糊加着色），900×700 的一帧约 150 毫秒，关着约 1 毫秒；
// 看大图的用例开合、缩放、等提示要画上百帧，整包在负载下逼近 scripts/check.sh 的 3 分钟超时。
// 要看毛玻璃本身的用例先调用 frosted。
func TestMain(m *testing.M) {
	widget.SetTranslucent(false)
	os.Exit(m.Run())
}

func frosted(t *testing.T) {
	t.Helper()
	widget.SetTranslucent(true)
	t.Cleanup(func() { widget.SetTranslucent(false) })
}

type viewing struct {
	chat *Chat
	v    *Viewer
}

func viewerTester(t testing.TB, ch *Chat, dark bool, files *fakeFiles) (*ui.Tester, *viewing) {
	return viewerTesterWith(t, ch, dark, files, true)
}

func viewerTesterWith(t testing.TB, ch *Chat, dark bool, files *fakeFiles, still bool) (*ui.Tester, *viewing) {
	w := &viewing{chat: ch}
	if files != nil {
		ch.Files = files
	}
	ch.OpenImages = func(list []items.Image, index int) { w.v = NewViewer(ch, list, index) }
	view := func() {
		c := ui.Current()
		c.SetTheme(widget.Theme(c.Theme().Dark))
		ui.Column().Style(style.Width(style.Fill), style.Height(style.Fill), style.Background(style.Palette.Background)).Children(func() {
			ui.DynamicOn(viewstate.Bind(func() *Chat { return w.chat }), func(ch *Chat) { ch.View().Style(style.Grow(1), style.Width(style.Fill)) })
		})
		w.mountViewer()
	}
	return tester.NewWith(t, view, 900, 700, ui.TesterOptions{Dark: dark, Preferences: ui.Preferences{ReduceMotion: still}}), w
}

func (w *viewing) mountViewer() {
	ui.DynamicOn(viewstate.Bind(func() *Viewer {
		if w.v.Open() {
			return w.v
		}
		return nil
	}), func(v *Viewer) {
		w.v = v
		if v != nil {
			v.View()
		}
	})
}

func TestImageViewer(t *testing.T) {
	shot := testPNG(t, 300, 200)
	ch := New()
	ch.LoadImage = func(file, ref string, maxEdge, minEdge int) ([]byte, error) { return shot, nil }
	files := newFakeFiles(t)
	ch.SetItems(decodeItems(t, `[
		{"kind":"user","id":"u","text":"看图","images":[{"kind":"session","file":"/s.jsonl","ref":"1"},{"kind":"session","file":"/s.jsonl","ref":"2"},{"kind":"session","file":"/s.jsonl","ref":"3"}]}
	]`))
	tt, w := viewerTester(t, ch, false, files)
	settleImages(ch, tt)
	images := uitest.ImageBounds(tt)
	if len(images) != 3 {
		t.Fatalf("显示了 %d 张用户图片，期望 3 张", len(images))
	}
	at := images[1]
	tt.ClickAt(at.Center())
	tt.Frame()
	if w.v == nil || !tt.HasText("2 / 3") {
		t.Fatalf("点第二张：开着 %v，%q", w.v != nil, tt.Texts())
	}
	tt.Key(0, ui.KeyRight)
	tt.Key(0, ui.KeyRight) // 到头了不动
	if !tt.HasText("3 / 3") {
		t.Fatalf("往后翻：%q", tt.Texts())
	}
	if b, ok := tt.AccessByRole(ui.RoleButton, "下一张"); !ok || !b.Disabled {
		t.Fatalf("最后一张时下一张该是灰的：%+v", b)
	}
	if err := tt.Click("上一张"); err != nil {
		t.Fatal(err)
	}
	if !tt.HasText("2 / 3") {
		t.Fatalf("上一张：%q", tt.Texts())
	}

	if err := tt.Click("保存"); err != nil {
		t.Fatal(err)
	}
	waitText(t, tt, "已保存到 ")
	saves := files.saves()
	if len(saves) != 1 || !bytes.Equal(saves[0].data, shot) || !strings.HasPrefix(saves[0].name, "Zeta_") || !strings.HasSuffix(saves[0].name, ".png") {
		t.Fatalf("保存：%+v", saves)
	}
	if err := tt.Click("在文件夹中显示"); err != nil {
		t.Fatal(err)
	}
	if got := files.calls(); !slices.Contains(got, "reveal "+saves[0].path) {
		t.Fatalf("在文件夹中显示：%q", got)
	}
	tt.Key(ui.Cmd, ui.KeyS)
	waitFor(t, tt, func() bool { return len(files.saves()) == 2 })
	waitText(t, tt, "已保存到 ")

	if err := tt.Click("复制"); err != nil {
		t.Fatal(err)
	}
	waitText(t, tt, "已复制图片")
	if clip, err := tt.ClipboardData().Read(transfer.PNG); err != nil || !bytes.Equal(clip, shot) {
		t.Fatalf("复制：%d 字节，%v", len(clip), err)
	}
	tt.SetClipboard("")
	tt.Key(ui.Cmd, ui.KeyC)
	waitText(t, tt, "已复制图片")
	if clip, err := tt.ClipboardData().Read(transfer.PNG); err != nil || !bytes.Equal(clip, shot) {
		t.Fatalf("Ctrl+C 复制：%d 字节，%v", len(clip), err)
	}

	tt.Key(0, ui.KeyEscape)
	finish(tt)
	if w.v != nil {
		t.Fatal("Esc 没关上")
	}
	tt.ClickAt(at.Center())
	tt.Frame()
	if err := tt.Click("返回"); err != nil {
		t.Fatal(err)
	}
	finish(tt)
	if w.v != nil {
		t.Fatal("返回没关上")
	}
}

func TestImageViewerOfToolImages(t *testing.T) {
	ch := New()
	ch.LoadImage = func(file, ref string, maxEdge, minEdge int) ([]byte, error) {
		return nil, errors.New("记录里没有这张图")
	}
	ch.SetItems(decodeItems(t, `[{"kind":"work","id":"w","steps":[{"kind":"tool","id":"r","name":"read_file","status":"success",
		"input":{"file_path":"/a.png"},"images":[{"kind":"session","file":"/s.jsonl","ref":"2.0"}]}]}]`))
	tt, w := viewerTester(t, ch, true, nil)
	settleImages(ch, tt)
	if !tt.HasText("读取 a.png") {
		t.Fatalf("单步工作组应直接显示步骤标题：%q", tt.Texts())
	}
	if tt.HasText("/a.png") || tt.HasText("图片无法显示") || len(ch.images.entries) != 0 {
		t.Fatal("折叠的单步不应显示详情或加载图片")
	}
	uitest.Click(t, tt, "读取 a.png")
	settleImages(ch, tt)
	if strings.Count(strings.Join(tt.Texts(), "\n"), "/a.png") != 1 {
		t.Fatalf("展开后路径只应出现在文件栏：%q", tt.Texts())
	}
	if err := tt.Click("图片无法显示"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if w.v == nil || len(w.v.images) != 1 {
		t.Fatal("没打开")
	}
	if tt.HasText("1 / 1") {
		t.Error("只有一张时不该有页码")
	}
	for _, name := range []string{"保存", "复制"} {
		if b, ok := tt.AccessByRole(ui.RoleButton, name); !ok || !b.Disabled {
			t.Fatalf("取不到的图，%s该是灰的：%+v", name, b)
		}
	}
}

func TestToolImagesOfAGroup(t *testing.T) {
	shot := testPNG(t, 60, 40)
	ch := New()
	ch.LoadImage = func(file, ref string, maxEdge, minEdge int) ([]byte, error) { return shot, nil }
	ch.SetItems(decodeItems(t, `[{"kind":"work","id":"w","steps":[
		{"kind":"tool","id":"a","name":"view_image","icon":"image","title":"校对图片","status":"success","images":[{"kind":"session","file":"/s.jsonl","ref":"1.0"},{"kind":"session","file":"/s.jsonl","ref":"1.1"}]},
		{"kind":"tool","id":"b","name":"read_file","status":"success","input":{"file_path":"/b.png"},"images":[{"kind":"session","file":"/s.jsonl","ref":"2.0"}]}]},
		{"kind":"answer","id":"reply","text":"核对完成","answer_images":{"text":"核对完成","groups":[[{"kind":"session","file":"/s.jsonl","ref":"3.0"}]]}}]`))
	tt, w := viewerTester(t, ch, false, nil)
	pictures := func(want int) []ui.Rect {
		t.Helper()
		settleImages(ch, tt)
		shown := uitest.ImageBounds(tt)
		if len(shown) != want {
			t.Fatalf("显示了 %d 张图，期望 %d 张", len(shown), want)
		}
		return shown
	}
	pictures(1)
	uitest.Click(t, tt, "调用 2 个工具")
	pictures(1)
	uitest.Click(t, tt, "校对图片")
	second := pictures(3)[1]
	tt.ClickAt(second.Center())
	tt.Frame()
	if w.v == nil || !tt.HasText("2 / 2") {
		t.Fatalf("点第二张：%q", tt.Texts())
	}
	tt.Key(0, ui.KeyEscape)
	finish(tt)
	uitest.Click(t, tt, "校对图片")
	pictures(1)
	uitest.Click(t, tt, "读取 b.png")
	pictures(2)
	uitest.Click(t, tt, "调用 2 个工具")
	pictures(1)
}

func TestSubagentStepImagesAndNavigation(t *testing.T) {
	shot := testPNG(t, 60, 40)
	for _, grouped := range []bool{false, true} {
		ch := New()
		ch.LoadImage = func(file, ref string, maxEdge, minEdge int) ([]byte, error) { return shot, nil }
		var opened []string
		ch.OpenSubagent = func(id string) { opened = append(opened, id) }
		steps := []items.Step{{
			Kind: items.Tool, ID: "child", Title: "校对图片", Status: items.ToolSuccess, Subagent: true,
			Result: "校对记录", Images: []items.Image{{Kind: items.Session, File: "/s.jsonl", Ref: "1.0"}},
		}}
		if grouped {
			steps = append(steps, items.Step{Kind: items.Tool, ID: "next", Title: "读表", Status: items.ToolSuccess})
		}
		ch.SetItems([]items.Item{{Kind: items.Work, ID: "w", Steps: steps}})
		tt := newTester(t, ch, 900, 700, false)
		if grouped {
			uitest.Click(t, tt, "调用 2 个工具")
		}
		assertFolded := func() {
			t.Helper()
			settleImages(ch, tt)
			uitest.NotSee(t, tt, "校对记录", "查看子代理的步骤")
			if len(uitest.ImageBounds(tt)) != 0 {
				t.Fatal("步骤已折叠，仍然显示了校对图")
			}
		}
		assertFolded()
		uitest.Click(t, tt, "校对图片")
		settleImages(ch, tt)
		if len(opened) != 0 || len(uitest.ImageBounds(tt)) != 1 {
			t.Fatalf("点标题应只展开步骤，实际跳转到 %v，图片数 %d", opened, len(uitest.ImageBounds(tt)))
		}
		uitest.See(t, tt, "校对记录")
		uitest.Click(t, tt, "查看子代理的步骤")
		if !slices.Equal(opened, []string{"child"}) {
			t.Fatalf("子代理跳转 = %v", opened)
		}
		uitest.Click(t, tt, "校对图片")
		assertFolded()
	}
}

func TestEditImagesFollowDiff(t *testing.T) {
	shot := testPNG(t, 60, 40)
	for _, count := range []int{1, 2} {
		ch := New()
		ch.LoadImage = func(file, ref string, maxEdge, minEdge int) ([]byte, error) { return shot, nil }
		list := manyEdits(t, count)
		list[1].Steps[0].Images = []items.Image{{Kind: items.Session, File: "/s.jsonl", Ref: "1.0"}}
		ch.SetItems(list)
		tt := newTester(t, ch, 900, 700, false)
		if count > 1 {
			settleImages(ch, tt)
			if _, shown := tt.AccessByRole(ui.RoleImage, "图片"); shown {
				t.Fatalf("%d 步工作组折叠时不应显示步骤图片", count)
			}
			uitest.Click(t, tt, "调用 2 个工具")
		}
		for i, open := range []bool{false, true, false} {
			if i > 0 {
				uitest.Click(t, tt, "编辑 file0.go")
			}
			settleImages(ch, tt)
			if _, shown := tt.AccessByRole(ui.RoleImage, "图片"); shown != open {
				t.Fatalf("%d 步，文件对比展开 = %t，图片可见 = %t", count, open, shown)
			}
		}
	}
}

func TestPNGOf(t *testing.T) {
	src := image.NewRGBA(image.Rect(0, 0, 4, 3))
	for i := range src.Pix {
		src.Pix[i] = 255
	}
	var gifData bytes.Buffer
	if err := gif.Encode(&gifData, src, nil); err != nil {
		t.Fatal(err)
	}
	out, err := pngOf(gifData.Bytes())
	if err != nil {
		t.Fatal(err)
	}
	img, err := png.Decode(bytes.NewReader(out))
	if err != nil || img.Bounds() != src.Bounds() {
		t.Fatalf("转出的 PNG：%v %v", img.Bounds(), err)
	}
	if r, g, b, _ := img.At(2, 1).RGBA(); r>>8 != 255 || g>>8 != 255 || b>>8 != 255 {
		t.Fatalf("像素变了：%v", img.At(2, 1))
	}
	if _, err := pngOf([]byte("不是图")); err == nil {
		t.Fatal("认不出的数据该失败")
	}
}

func TestImagesNeedOpener(t *testing.T) {
	ch := New()
	ch.LoadImage = func(file, ref string, maxEdge, minEdge int) ([]byte, error) { return testPNG(t, 30, 20), nil }
	ch.SetItems(decodeItems(t, `[{"kind":"user","id":"u","text":"看图","images":[{"kind":"session","file":"/s.jsonl","ref":"1"}]}]`))
	tt := newTester(t, ch, 900, 700, false)
	settleImages(ch, tt)
	if err := tt.Click("图片"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if _, ok := tt.AccessNamed("查看大图"); ok {
		t.Fatal("没接 OpenImages 却打开了看大图")
	}
}

func TestImageBytes(t *testing.T) {
	shot := testPNG(t, 2, 2)
	load := func(file, ref string, maxEdge, minEdge int) ([]byte, error) { return shot, nil }
	if got, err := ImageBytes(items.Image{Kind: items.Session, File: "/s.jsonl", Ref: "1"}, load, nil); err != nil || !bytes.Equal(got, shot) {
		t.Fatalf("会话记录里的：%d 字节 %v", len(got), err)
	}
	if got, err := ImageBytes(items.Image{Kind: items.Inline, Data: "aGk="}, nil, nil); err != nil || string(got) != "hi" {
		t.Fatalf("带着的：%q %v", got, err)
	}
	// 只带了 key 的经 loadInline 取
	inline := func(key string) ([]byte, error) { return []byte("key:" + key), nil }
	if got, err := ImageBytes(items.Image{Kind: items.Inline, Key: "t1:0"}, nil, inline); err != nil || string(got) != "key:t1:0" {
		t.Fatalf("只带 key 的：%q %v", got, err)
	}
	if _, err := ImageBytes(items.Image{Kind: items.Inline, Key: "t1:0"}, load, nil); !errors.Is(err, errNoLoader) {
		t.Fatalf("只带 key、没给 loadInline：%v", err)
	}
	if _, err := ImageBytes(items.Image{Kind: items.Session}, nil, inline); !errors.Is(err, errNoLoader) {
		t.Fatalf("没给 load：%v", err)
	}
	if _, err := ImageBytes(items.Image{Kind: "什么"}, load, inline); err == nil {
		t.Fatal("不认识的种类该出错")
	}
}

func waitText(t *testing.T, tt *ui.Tester, prefix string) {
	t.Helper()
	waitFor(t, tt, func() bool {
		return slices.ContainsFunc(tt.Texts(), func(s string) bool { return strings.HasPrefix(s, prefix) })
	})
}

func TestViewerZoom(t *testing.T) {
	ch := New()
	ch.LoadImage = func(file, ref string, maxEdge, minEdge int) ([]byte, error) { return testPNG(t, 300, 200), nil }
	ch.SetItems(decodeItems(t, `[
		{"kind":"user","id":"u","text":"看图","images":[{"kind":"session","file":"/s.jsonl","ref":"1"},{"kind":"session","file":"/s.jsonl","ref":"2"}]}
	]`))
	tt, w := viewerTester(t, ch, false, nil)
	settleImages(ch, tt)
	at, ok := tt.AccessByRole(ui.RoleImage, "图片")
	if !ok {
		t.Fatal("没有图")
	}
	tt.ClickAt(at.Bounds.Center())
	tt.Frame()
	if w.v == nil {
		t.Fatal("没打开看大图")
	}
	zoomValue := w.v.zoom.Peek
	// 图在 900×700 的窗口里：框是两边各让出翻页键、上下让出两条栏的那块，中心在窗口中心偏下
	cx, cy := imageX, imageY

	// 触控板的捏合和精确滚动从不同回调进入；捏合固定指针下的图像位置，滑动只平移。
	point := ui.Point{X: cx + 60, Y: cy}
	tt.Pinch(point, 2)
	if got := zoomValue(); got.factor() != 2 || got.x != -60 || got.y != 0 {
		t.Fatalf("双指捏合后，指针下的图像位置发生变化：%+v", got)
	}
	tt.Wheel(point, 10, -12, true, 0)
	if got := zoomValue(); got.factor() != 2 || got.x != -70 || got.y != 12 {
		t.Fatalf("放大后双指滑动：%+v", got)
	}
	tt.Key(ui.Cmd, ui.Key0)
	tt.Wheel(ui.Point{X: cx, Y: cy}, 0, -100, false, 0)
	tt.Frame()
	if zoomValue().factor() != wheelStep || zoomValue().x != 0 || zoomValue().y != 0 {
		t.Fatalf("在中心滚一格：%+v", zoomValue())
	}
	// 在中心右下 100 处再滚一格：那一点留在原处
	before := (100 - zoomValue().x) / zoomValue().factor()
	tt.Wheel(ui.Point{X: cx + 100, Y: cy + 100}, 0, -100, false, 0)
	tt.Frame()
	if after := (100 - zoomValue().x) / zoomValue().factor(); math.Abs(float64(after-before)) > 0.01 {
		t.Errorf("指针下的点挪了：%v → %v", before, after)
	}
	for range 20 {
		tt.Wheel(ui.Point{X: cx, Y: cy}, 0, -100, false, 0)
	}
	tt.Frame()
	if zoomValue().factor() != maxZoom {
		t.Errorf("放大的上限：%v", zoomValue().factor())
	}
	// 放大了：按住拖动平移
	x0, y0 := zoomValue().x, zoomValue().y
	tt.Press(ui.Point{X: cx, Y: cy}, 0)
	tt.MoveTo(ui.Point{X: cx + 30, Y: cy - 20})
	tt.Release(ui.Point{X: cx + 30, Y: cy - 20})
	tt.Frame()
	if zoomValue().x-x0 != 30 || zoomValue().y-y0 != -20 {
		t.Errorf("拖动：(%v, %v) → (%v, %v)", x0, y0, zoomValue().x, zoomValue().y)
	}
	for range 30 {
		tt.Wheel(ui.Point{X: cx, Y: cy}, 0, 100, false, 0)
	}
	tt.Frame()
	if zoomValue().factor() != minZoom || zoomValue().x != 0 || zoomValue().y != 0 {
		t.Errorf("缩小的下限、缩小时不平移：%+v", zoomValue())
	}
	tt.ClickCount(ui.Point{X: cx, Y: cy}, 2)
	tt.Frame()
	if zoomValue().factor() != 1 {
		t.Errorf("双击回到原大：%v", zoomValue().factor())
	}
	tt.Advance(time.Second)
	tt.ClickCount(ui.Point{X: cx, Y: cy}, 2)
	tt.Frame()
	if zoomValue().factor() != doubleClickZoom {
		t.Errorf("原大时双击放大：%v", zoomValue().factor())
	}
	if _, ok := tt.AccessByRole(ui.RoleImage, "图片"); !ok {
		t.Error("放大后读屏找不到图")
	}
	tt.Key(0, ui.KeyRight)
	if w.v.zoom.Peek().factor() != 1 {
		t.Errorf("翻页后没回到原大：%v", w.v.zoom.Peek().factor())
	}
	tt.Press(ui.Point{X: cx, Y: cy}, 0)
	tt.MoveTo(ui.Point{X: cx + 30, Y: cy})
	tt.Release(ui.Point{X: cx + 30, Y: cy})
	tt.Frame()
	if zoomValue().x != 0 || zoomValue().y != 0 {
		t.Errorf("原大时被拖动了：%+v", zoomValue())
	}
	tt.Key(0, ui.KeyEscape)
	finish(tt)
	if w.v != nil {
		t.Error("Esc 没关上")
	}
}

func TestZoomSnapsToFit(t *testing.T) {
	var z zoom
	z.by(1/wheelStep, 10, 10, 0, 0)
	z.by(wheelStep, 10, 10, 0, 0)
	if z.scale != 1 || z.x != 0 || z.y != 0 {
		t.Errorf("%+v", z)
	}
}

// 在遮罩上点一下关上看大图：图旁边、两边、底栏的空白处都算；点在图上、标题栏上不关；按下后拖开了不算点。
// 900×700 的窗里，300×200 的图放大两倍成 600×400，在标题栏（52）和底栏（128）之间、翻页键让出的两边之间居中：
// 横着 150 到 750，竖着 112 到 512（测试窗按 1 倍缩放画，DIP 就是像素）。
// 遮罩是毛玻璃，透出底下的聊天界面：浅色窗口里，遮罩上一点（窗口左边、标题栏以下）比底下暗，又远比深色主题的底色亮；
// 系统要求减少透明（Windows 关了透明效果）时也一样，只有设置里关了半透明（widget.SetTranslucent）时是不透明的深色。
func TestViewerBackdropCloses(t *testing.T) {
	frosted(t)
	ch := New()
	ch.LoadImage = func(file, ref string, maxEdge, minEdge int) ([]byte, error) { return testPNG(t, 300, 200), nil }
	ch.SetItems(decodeItems(t, `[{"kind":"user","id":"u","text":"看图","images":[{"kind":"session","file":"/s.jsonl","ref":"1"}]}]`))
	tt, w := viewerTester(t, ch, false, nil)
	settleImages(ch, tt)
	luma := func(r, g, b uint8) float64 { return 0.2126*float64(r) + 0.7152*float64(g) + 0.0722*float64(b) }
	backdrop := func() float64 { p := tt.Image().RGBAAt(30, 300); return luma(p.R, p.G, p.B) }
	under := backdrop()
	open := func() {
		tester.Update(tt, func() { w.v = NewViewer(ch, ch.items[0].Images, 0) })
		tt.Frame()
		tt.Advance(time.Second) // 和上一次点隔开，不算双击
	}
	bg := widget.Theme(true).Background
	for _, reduce := range []bool{false, true} {
		tt.SetPreferences(ui.Preferences{ReduceMotion: true, ReduceTransparency: reduce})
		open()
		if got, dark := backdrop(), luma(bg.R, bg.G, bg.B); got < dark+60 || got >= under {
			t.Errorf("系统要求减少透明 %v：遮罩亮度 %.0f，底下是 %.0f，深色底色 %.0f，要在两者之间且比底色亮 60 以上", reduce, got, under, dark)
		}
	}
	tester.Update(tt, func() { widget.SetTranslucent(false) })
	if got, want := tt.Image().RGBAAt(30, 300), widget.For(true).Window; got.R != want.R || got.G != want.G || got.B != want.B {
		t.Errorf("半透明关着：遮罩是 %v，要是不透明的深色窗口底色 %v", got, want)
	}
	for _, c := range []struct {
		name   string
		x, y   float32
		closes bool
	}{
		{"图上", imageX, imageY, false},
		{"标题栏", 450, 20, false},
		{"图左边", 110, 312, true},
		{"图下面", 450, 560, true},
		{"窗口左边", 30, 200, true},
		{"底栏空白处", 100, 680, true},
	} {
		open()
		tt.ClickAt(ui.Point{X: c.x, Y: c.y})
		finish(tt)
		if closed := w.v == nil; closed != c.closes {
			t.Errorf("点%s：关上了 %v，要 %v", c.name, closed, c.closes)
		}
	}
	open()
	tt.Press(ui.Point{X: 110, Y: 312}, 0)
	tt.MoveTo(ui.Point{X: 200, Y: 312})
	tt.Release(ui.Point{X: 200, Y: 312})
	tt.Frame()
	if w.v == nil {
		t.Error("按下后拖开了，不该关上")
	}
}

func TestViewerZoomShortcutsAndClamp(t *testing.T) {
	ch := New()
	ch.LoadImage = func(file, ref string, maxEdge, minEdge int) ([]byte, error) { return testPNG(t, 300, 200), nil }
	ch.SetItems(decodeItems(t, `[{"kind":"user","id":"u","text":"看图","images":[{"kind":"session","file":"/s.jsonl","ref":"1"}]}]`))
	tt, w := viewerTester(t, ch, false, nil)
	settleImages(ch, tt)
	tester.Update(tt, func() { w.v = NewViewer(ch, ch.items[0].Images, 0) })
	tt.Frame()

	tt.Key(ui.Cmd, ui.KeyEqual)
	tt.Frame()
	if got := w.v.zoom.Peek().factor(); got != wheelStep {
		t.Fatalf("Ctrl+= 放大：得 %v，要 %v", got, wheelStep)
	}
	tt.Key(ui.Cmd|ui.Shift, ui.KeyEqual)
	tt.Frame()
	if got := w.v.zoom.Peek().factor(); math.Abs(float64(got-wheelStep*wheelStep)) > 0.001 {
		t.Fatalf("Ctrl+Shift+= 放大：得 %v", got)
	}
	tt.Press(ui.Point{X: imageX, Y: imageY}, 0)
	tt.MoveTo(ui.Point{X: imageX + 5000, Y: imageY + 5000})
	tt.Release(ui.Point{X: imageX + 5000, Y: imageY + 5000})
	tt.Frame()
	if w.v.zoom.Peek().x > 500 || w.v.zoom.Peek().y > 500 {
		t.Errorf("平移未被限制：(%v, %v)", w.v.zoom.Peek().x, w.v.zoom.Peek().y)
	}
	tt.Resize(460, 360)
	tt.Frame()
	room := photoRoom(ui.Size{Width: 460, Height: 360})
	before := place(ui.NewBitmap(image.NewRGBA(image.Rect(0, 0, 300, 200))), room, w.v.zoom.Peek())
	tt.Wheel(room.Center(), 10, 0, true, 0)
	if got, want := w.v.zoom.Peek().x, before.pose.X-10; math.Abs(float64(got-want)) > 0.1 {
		t.Fatalf("缩小窗口后反向平移：位置 %v，期望 %v", got, want)
	}
	tt.Key(ui.Cmd, ui.KeyMinus)
	tt.Frame()
	if got := w.v.zoom.Peek().factor(); math.Abs(float64(got-wheelStep)) > 0.001 {
		t.Fatalf("Ctrl+- 缩小：得 %v，要 %v", got, wheelStep)
	}
	tt.Key(ui.Cmd, ui.Key0)
	tt.Frame()
	if w.v.zoom.Peek().factor() != 1 || w.v.zoom.Peek().x != 0 || w.v.zoom.Peek().y != 0 {
		t.Errorf("Ctrl+0 没回到原大：%+v", w.v.zoom)
	}
}

func TestUserFileImagesThumbnailAndArrowKeyGallerySwitching(t *testing.T) {
	shot := testPNG(t, 240, 180)
	ch := New()
	var thumbLoads, fullLoads atomic.Int32
	ch.LoadFileImage = func(path string, maxEdge, minEdge int) ([]byte, error) {
		if maxEdge > 0 || minEdge > 0 {
			thumbLoads.Add(1)
		}
		return shot, nil
	}
	ch.LoadMarkdownImage = func(url string) ([]byte, error) {
		fullLoads.Add(1)
		return shot, nil
	}
	var openedFile string
	ch.OnOpenFile = func(path string) { openedFile = path }

	ch.SetItems(decodeItems(t, `[
		{"kind":"user","id":"u6","text":"看六张图","files":["/c/1.png","/c/2.png","/c/3.png","/c/4.png","/c/5.png","/c/6.png","/c/doc.pdf"],
		 "images":[
			{"kind":"file","path":"/c/1.png","original":"/c/1.png"},
			{"kind":"file","path":"/c/2.png","original":"/c/2.png"},
			{"kind":"file","path":"/c/3.png","original":"/c/3.png"},
			{"kind":"file","path":"/c/4.png","original":"/c/4.png"},
			{"kind":"file","path":"/c/5.png","original":"/c/5.png"},
			{"kind":"file","path":"/c/6.png","original":"/c/6.png"}
		 ]}
	]`))
	tt, w := viewerTester(t, ch, false, newFakeFiles(t))
	settleImages(ch, tt)

	if got := thumbLoads.Load(); got != 4 {
		t.Fatalf("前 4 张气泡图应走带尺寸的 LoadFileImage 缩略图，实际调用 %d 次", got)
	}
	images := uitest.ImageBounds(tt)
	if len(images) != 4 {
		t.Fatalf("气泡应展示 4 张缩略图，实际 %d 张", len(images))
	}

	// 1. 点第 1 张缩略图应以 1 / 6 打开全组，并可用右方向键一直翻到第 6 张
	tt.ClickAt(images[0].Center())
	tt.Frame()
	if w.v == nil || !tt.HasText("1 / 6") {
		t.Fatalf("点第 1 张缩略图未打开 1 / 6：%q", tt.Texts())
	}
	for want := 2; want <= 6; want++ {
		tt.Key(0, ui.KeyRight)
		settleImages(ch, tt)
	}
	if !tt.HasText("6 / 6") {
		t.Fatalf("按右方向键未翻到 6 / 6：%q", tt.Texts())
	}
	if got := fullLoads.Load(); got != 6 {
		t.Fatalf("看大图翻完 6 张应走 LoadMarkdownImage 加载原图 6 次，实际调用 %d 次", got)
	}
	tt.Key(0, ui.KeyLeft)
	if !tt.HasText("5 / 6") {
		t.Fatalf("按左方向键未退回 5 / 6：%q", tt.Texts())
	}
	tt.Key(0, ui.KeyEscape)
	tt.Frame()

	// 2. 第 5、6 张图片已归入缩略图组，不重复显示为文件卡片；点第 4 张缩略图直接定位 4 / 6 并继续向右翻到 6 / 6
	if tt.HasText("5.png") || tt.HasText("6.png") {
		t.Fatalf("已归入图片组的文件不应重复渲染卡片：%q", tt.Texts())
	}
	tt.ClickAt(images[3].Center())
	settleImages(ch, tt)
	if w.v == nil || !tt.HasText("4 / 6") {
		t.Fatalf("点第 4 张缩略图未打开 4 / 6：%q", tt.Texts())
	}
	tt.Key(0, ui.KeyRight)
	tt.Key(0, ui.KeyRight)
	if !tt.HasText("6 / 6") {
		t.Fatalf("从第 4 张缩略图按右方向键未翻到 6 / 6：%q", tt.Texts())
	}
	tt.Key(0, ui.KeyEscape)
	tt.Frame()

	// 3. 普通非图片文件卡片点击走 OnOpenFile 预览
	if err := tt.Click("doc.pdf"); err != nil {
		t.Fatalf("普通文件卡片应可点击：%v", err)
	}
	if openedFile != "/c/doc.pdf" {
		t.Fatalf("点 doc.pdf 应触发 OnOpenFile(\"/c/doc.pdf\")，实际 %q", openedFile)
	}
}
