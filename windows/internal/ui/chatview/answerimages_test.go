package chatview

import (
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/dzshzx/Zeta/hub/chat/items"
	"github.com/dzshzx/Zeta/windows/internal/ui/uitest"
	"github.com/dzshzx/Zeta/windows/internal/ui/uitest/tester"
)

func TestAnswerImagesShowAndOpen(t *testing.T) {
	shot := testPNG(t, 160, 100)
	var mu sync.Mutex
	var asked []string
	ch := New()
	ch.LoadMarkdownImage = func(url string) ([]byte, error) {
		mu.Lock()
		asked = append(asked, url)
		mu.Unlock()
		return shot, nil
	}
	ch.SetItems([]items.Item{{
		Kind: items.Answer,
		ID:   "a",
		Text: "样图出来了：\n\n![区域汇总样图](/tmp/p/page-0.png)\n\n![蚌马区域样图](out/page-4.png)",
		AnswerImages: &items.AnswerImages{
			Text: "样图出来了：",
			Groups: [][]items.Image{{
				{Kind: items.File, Path: "/tmp/p/page-0.png", Version: "100:10"},
				{Kind: items.File, Path: "/w/out/page-4.png", Version: "101:20"},
			}},
		},
	}})
	tt, w := viewerTester(t, ch, false, nil)
	settleImages(ch, tt)
	slices.Sort(asked)
	if !slices.Equal(asked, []string{"/tmp/p/page-0.png", "/w/out/page-4.png"}) {
		t.Errorf("取图：%q", asked)
	}
	if tt.HasText("区域汇总样图") || !tt.HasText("样图出来了：") {
		t.Errorf("正文：%q", tt.Texts())
	}
	shown := uitest.ImageBounds(tt)
	text, _ := tt.Find("样图出来了：")
	if len(shown) != 2 || shown[0].Y < text.Y+text.H {
		t.Fatalf("画出的图 %v，正文在 %v", shown, text)
	}
	at := shown[1]
	tt.ClickAt(at.Center())
	tt.Frame()
	if w.v == nil || !tt.HasText("2 / 2") {
		t.Fatalf("点第二张：开着 %v，%q", w.v != nil, tt.Texts())
	}
}

func TestRemoteAnswerImageWaitsForTap(t *testing.T) {
	asked := make(chan string, 2)
	ch := New()
	ch.LoadMarkdownImage = func(url string) ([]byte, error) {
		asked <- url
		return testPNG(t, 40, 30), nil
	}
	ch.SetItems([]items.Item{{
		Kind: items.Answer,
		ID:   "a",
		Text: "看这张：\n\n![远处](https://img.example.com/a/b.png)",
		AnswerImages: &items.AnswerImages{
			Text:   "看这张：",
			Groups: [][]items.Image{{{Kind: items.Remote, URL: "https://img.example.com/a/b.png"}}},
		},
	}})
	tt := newTester(t, ch, 700, 600, false)
	settleImages(ch, tt)
	if len(asked) != 0 {
		t.Fatal("没点就取了网络图")
	}
	uitest.Click(t, tt, "加载图片 · img.example.com")
	settleImages(ch, tt)
	if got := <-asked; got != "https://img.example.com/a/b.png" {
		t.Errorf("取图：%q", got)
	}
	if tt.HasText("加载图片 · img.example.com") {
		t.Error("点过以后还在问")
	}
}

func TestViewerStepHonorsRemoteImageOptIn(t *testing.T) {
	ch := New()
	asked := make(chan string, 4)
	png := testPNG(t, 40, 30)
	ch.LoadMarkdownImage = func(url string) ([]byte, error) { asked <- url; return png, nil }
	tt, w := viewerTester(t, ch, false, newFakeFiles(t))
	images := []items.Image{{Kind: items.File, Path: "/local.png"}, {Kind: items.Remote, URL: "https://img.example.com/r.png"}}
	tester.Update(tt, func() { w.v = NewViewer(ch, images, 0) })
	waitForFile := func(im items.Image) {
		t.Helper()
		settleImages(ch, tt)
		waitFor(t, tt, func() bool {
			d := w.v.outs[ch.scopedImageKey(im)]
			return d != nil && d.ready() != ""
		})
	}
	waitForFile(images[0])
	if len(asked) != 1 || <-asked != "/local.png" {
		t.Fatalf("首张本地图应只取一次，实际请求队列中有 %d 项", len(asked))
	}
	tester.Update(tt, func() { w.v.step(1) })
	settleImages(ch, tt)
	if len(asked) != 0 || !tt.HasText("加载图片 · img.example.com") {
		t.Fatal("翻页时没有等待点击就加载网络图片")
	}
	uitest.Click(t, tt, "加载图片 · img.example.com")
	waitForFile(images[1])
	if len(asked) != 1 || <-asked != images[1].URL {
		t.Fatal("点击后未加载网络图片")
	}
}

func TestImageFetcherKeepsOriginalConnection(t *testing.T) {
	ch := New()
	for _, im := range []items.Image{{Kind: items.Inline, Key: "i1"}, {Kind: items.File, Path: "/a.png"}, {Kind: items.Session, File: "s", Ref: "r"}} {
		load := func(string) ([]byte, error) { return []byte("a"), nil }
		ch.LoadMarkdownImage, ch.LoadInlineImage = load, load
		ch.LoadImage = func(string, string, int, int) ([]byte, error) { return []byte("a"), nil }
		fetch := ch.fetcher(im)
		ch.LoadMarkdownImage, ch.LoadInlineImage, ch.LoadImage = nil, nil, nil
		if got, err := fetch(); err != nil || string(got) != "a" {
			t.Errorf("%v 没有使用发起请求时的连接", im.Kind)
		}
	}
}

func TestFindSkipsAnswerImages(t *testing.T) {
	ch := New()
	ch.SetItems([]items.Item{{
		Kind: items.Answer,
		ID:   "a",
		Text: "样图在下面\n\n![区域汇总样图](/tmp/p/page-0.png)",
		AnswerImages: &items.AnswerImages{
			Text:   "样图在下面",
			Groups: [][]items.Image{{{Kind: items.File, Path: "/tmp/p/page-0.png"}}},
		},
	}})
	if got := ch.findable(ch.Items()[0]); got == nil || strings.Contains(got.src, "区域汇总") {
		t.Fatalf("能查的正文：%+v", got)
	}
}

func TestRemoteAnswerImageAutoLoads(t *testing.T) {
	asked := make(chan string, 2)
	on := false
	ch := New()
	ch.AutoLoadRemote = func() bool { return on }
	ch.LoadMarkdownImage = func(url string) ([]byte, error) {
		asked <- url
		return testPNG(t, 40, 30), nil
	}
	ch.SetItems([]items.Item{{
		Kind: items.Answer,
		ID:   "a",
		Text: "看这张：\n\n![远处](https://img.example.com/a/b.png)",
		AnswerImages: &items.AnswerImages{
			Text:   "看这张：",
			Groups: [][]items.Image{{{Kind: items.Remote, URL: "https://img.example.com/a/b.png"}}},
		},
	}})
	tt := newTester(t, ch, 700, 600, false)
	settleImages(ch, tt)
	if len(asked) != 0 || !tt.HasText("加载图片 · img.example.com") {
		t.Fatalf("关着时要先问：取了 %d 张，%q", len(asked), tt.Texts())
	}
	tester.Update(tt, func() { on = true })
	settleImages(ch, tt)
	if len(asked) != 1 {
		t.Fatalf("打开以后没去取：%q", tt.Texts())
	}
	if got := <-asked; got != "https://img.example.com/a/b.png" {
		t.Errorf("取图：%q", got)
	}
	if tt.HasText("加载图片 · img.example.com") {
		t.Error("开着时还在问")
	}
}

// 同路径主机图片的文件版本（Version）变化后，缓存键刷新并重新经 LoadMarkdownImage 拉取新图。
func TestAnswerImageFileVersionChangeReloads(t *testing.T) {
	v1 := testPNG(t, 60, 40)
	v2 := testPNG(t, 120, 80)
	var mu sync.Mutex
	calls := 0
	ch := New()
	ch.LoadMarkdownImage = func(path string) ([]byte, error) {
		mu.Lock()
		calls++
		n := calls
		mu.Unlock()
		if path != "/tmp/shot.png" {
			t.Errorf("取图路径：%q", path)
		}
		if n == 1 {
			return v1, nil
		}
		return v2, nil
	}
	itemWithVersion := func(ver string) items.Item {
		return items.Item{
			Kind: items.Answer,
			ID:   "a",
			Text: "截图：\n\n![首页](/tmp/shot.png)",
			AnswerImages: &items.AnswerImages{
				Text:   "截图：",
				Groups: [][]items.Image{{{Kind: items.File, Path: "/tmp/shot.png", Version: ver}}},
			},
		}
	}
	ch.SetItems([]items.Item{itemWithVersion("100:10")})
	tt := newTester(t, ch, 700, 600, false)
	settleImages(ch, tt)
	if calls != 1 {
		t.Fatalf("首次加载应调 1 次，实际 %d", calls)
	}
	// 版本不变时复用缓存，不重新拉取。
	tester.Update(tt, func() { ch.SetItems([]items.Item{itemWithVersion("100:10")}) })
	settleImages(ch, tt)
	if calls != 1 {
		t.Fatalf("版本不变不应重拉，实际 %d", calls)
	}
	// 文件被覆写导致 Version 变更：缓存键变化，重新拉取并刷新尺寸。
	tester.Update(tt, func() { ch.SetItems([]items.Item{itemWithVersion("200:25")}) })
	settleImages(ch, tt)
	if calls != 2 {
		t.Fatalf("版本变化后应重新拉取，实际 %d", calls)
	}
	e := ch.images.entries[items.Image{Kind: items.File, Path: "/tmp/shot.png", Version: "200:25"}.CacheKey()]
	if e == nil {
		t.Fatal("新版本缓存项不存在")
	}
	bmp, done, err := e.result()
	if !done || err != nil || bmp == nil {
		t.Fatalf("新版本图片加载结果：bmp=%v done=%v err=%v", bmp, done, err)
	}
	if w, h := bmp.Size(); w != 120 || h != 80 {
		t.Fatalf("新版本图片尺寸 %dx%d，期望 120x80", w, h)
	}
}
