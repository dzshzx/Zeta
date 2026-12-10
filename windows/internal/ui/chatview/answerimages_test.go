package chatview

import (
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/dzshzx/Zeta/hub/chat/items"
	"github.com/dzshzx/Zeta/windows/internal/ui/uitest"
	"github.com/egoist/mygo/ui"
)

// 回答里写的主机上的图（核心拆解在 AnswerImages 里）画在回答下面，点了看大图，左右翻这段回答里的图。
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
	tt, w := viewerTester(ch, false, nil)
	settleImages(ch, tt)
	slices.Sort(asked)
	if !slices.Equal(asked, []string{"/tmp/p/page-0.png", "/w/out/page-4.png"}) {
		t.Errorf("取图：%q", asked)
	}
	if tt.HasText("区域汇总样图") || !tt.HasText("样图出来了：") {
		t.Errorf("正文：%q", tt.Texts())
	}
	var shown []ui.Rect
	for _, a := range tt.AccessAll() {
		if a.Role == ui.RoleImage && a.Name == "图片" {
			shown = append(shown, a.Bounds)
		}
	}
	text, _ := tt.Find("样图出来了：")
	if len(shown) != 2 || shown[0].Y < text.Y+text.H {
		t.Fatalf("画出的图 %v，正文在 %v", shown, text)
	}
	at := shown[1]
	tt.ClickAt(at.X+at.W/2, at.Y+at.H/2)
	tt.Frame()
	if w.v == nil || !tt.HasText("2 / 2") {
		t.Fatalf("点第二张：开着 %v，%q", w.v != nil, tt.Texts())
	}
}

// 网络图先是「加载图片 · 网站」，点了才取（访问图片地址会把 IP 交给对方）；取过的在看大图里直接显示。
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
	tt := newTester(ch, 700, 600, false)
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

// 查找只查照常排版的正文：取出来画在下面的图，它的说明文字不算命中。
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

// 设置里开着「自动加载网络图片」时网络图直接取，不先问；开关是每帧问的，打开以后还在问的那张马上去取。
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
	tt := newTester(ch, 700, 600, false)
	settleImages(ch, tt)
	if len(asked) != 0 || !tt.HasText("加载图片 · img.example.com") {
		t.Fatalf("关着时要先问：取了 %d 张，%q", len(asked), tt.Texts())
	}
	on = true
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
	tt := newTester(ch, 700, 600, false)
	settleImages(ch, tt)
	if calls != 1 {
		t.Fatalf("首次加载应调 1 次，实际 %d", calls)
	}
	// 版本不变时复用缓存，不重新拉取。
	ch.SetItems([]items.Item{itemWithVersion("100:10")})
	settleImages(ch, tt)
	if calls != 1 {
		t.Fatalf("版本不变不应重拉，实际 %d", calls)
	}
	// 文件被覆写导致 Version 变更：缓存键变化，重新拉取并刷新尺寸。
	ch.SetItems([]items.Item{itemWithVersion("200:25")})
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
