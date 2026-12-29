package chatview

import (
	"bytes"
	"context"
	"errors"
	"image"
	"image/color"
	"image/png"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/dzshzx/Zeta/helper/sessionproto"
	"github.com/dzshzx/Zeta/hub/chat/items"
	"github.com/dzshzx/Zeta/windows/internal/locales"
	"github.com/dzshzx/Zeta/windows/internal/ui/uitest/tester"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func testPNGBytes(t *testing.T, w, h int) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := range h {
		for x := range w {
			img.Set(x, y, color.RGBA{R: 0x22, G: 0x66, B: 0xCC, A: 0xFF})
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func TestOpenMarkdownLinkLineRange(t *testing.T) {
	type hit struct {
		path       string
		start, end int
	}
	var got []hit
	var plain []string
	openFile := func(p string) { plain = append(plain, p) }
	openAt := func(p string, s, e int) { got = append(got, hit{p, s, e}) }

	openMarkdownLinkAt("file:///work/a.go#L10-L20", openFile, openAt, nil, nil)
	openMarkdownLinkAt("file:///work/b.go#L12", openFile, openAt, nil, nil)
	openMarkdownLinkAt("file:///work/c.go:15:4", openFile, openAt, nil, nil)
	openMarkdownLinkAt("file:///work/d.go:5-9", openFile, openAt, nil, nil)
	openMarkdownLinkAt("file:///work/e.go", openFile, openAt, nil, nil)

	want := []hit{
		{"/work/a.go", 10, 20},
		{"/work/b.go", 12, 12},
		{"/work/c.go", 15, 15},
		{"/work/d.go", 5, 9},
	}
	if !slices.Equal(got, want) {
		t.Fatalf("OnOpenFileAt = %+v, want %+v", got, want)
	}
	if !slices.Equal(plain, []string{"/work/e.go"}) {
		t.Fatalf("OnOpenFile = %v, want [/work/e.go]", plain)
	}
}

func TestStreamingFileLinksAndInlineCodeLink(t *testing.T) {
	ch := New()
	ch.ResolveBase = func() (string, string) { return "/work", "/home/u" }
	type hit struct {
		path       string
		start, end int
	}
	var hits []hit
	ch.OnOpenFileAt = func(p string, s, e int) { hits = append(hits, hit{p, s, e}) }

	ch.SetItems([]items.Item{{
		ID:        "a1",
		Kind:      items.Answer,
		Streaming: true,
		Text:      "查看 [main](src/main.go:10-20) 与 `src/util.go:12` 以及 src/app.go:8。",
	}})

	tt := tester.New(t, func() {
		ch.View().Style(style.Width(style.Fill), style.Height(style.Fill))
	}, 800, 500)
	tt.Frame()

	for _, label := range []string{"main", "src/util.go:12", "src/app.go:8"} {
		info, ok := tt.AccessByRole(ui.RoleLink, label)
		if !ok {
			t.Fatalf("未找到链接 %q（界面：%v）", label, tt.Texts())
		}
		tt.ClickAt(info.Bounds.Center())
		tt.Frame()
	}
	want := []hit{
		{"/work/src/main.go", 10, 20},
		{"/work/src/util.go", 12, 12},
		{"/work/src/app.go", 8, 8},
	}
	if !slices.Equal(hits, want) {
		t.Fatalf("流式文件链接命中 = %+v, want %+v", hits, want)
	}
}

func TestLocalAudioVideoMediaCards(t *testing.T) {
	ch := New()
	var opened []string
	ch.OnOpenFile = func(p string) { opened = append(opened, p) }

	ch.SetItems([]items.Item{{
		ID:   "m1",
		Kind: items.Answer,
		Text: "试听：\n\n![语音说明](file:///work/voice.mp3)\n\n![演示录像](file:///work/demo.mp4)",
	}})

	tt := tester.New(t, func() {
		ch.View().Style(style.Width(style.Fill), style.Height(style.Fill))
	}, 800, 600)
	tt.Frame()

	if !tt.HasText(locales.PreviewAudioCard()) || !tt.HasText(locales.PreviewVideoCard()) {
		t.Fatalf("未渲染音视频卡片：%v", tt.Texts())
	}
	if err := tt.Click("语音说明"); err != nil {
		t.Fatalf("点击音频卡片失败：%v", err)
	}
	if err := tt.Click("演示录像"); err != nil {
		t.Fatalf("点击视频卡片失败：%v", err)
	}
	want := []string{"/work/voice.mp3", "/work/demo.mp4"}
	if !slices.Equal(opened, want) {
		t.Fatalf("打开媒体路径 = %v, want %v", opened, want)
	}
}

func TestMermaidDiagramRenderToggleZoomAndFallback(t *testing.T) {
	pngBytes := testPNGBytes(t, 120, 80)

	t.Run("render_toggle_and_zoom", func(t *testing.T) {
		ch := New()
		var zoomed []items.Image
		ch.OpenImages = func(list []items.Image, _ int) { zoomed = list }
		ch.RenderMermaid = func(code string, dark bool) ([]byte, error) {
			if strings.Contains(code, "A --> B") {
				return pngBytes, nil
			}
			return nil, errors.New("syntax error")
		}
		ch.SetItems([]items.Item{{
			ID:   "mm1",
			Kind: items.Answer,
			Text: "```mermaid\ngraph TD\n  A --> B\n```",
		}})
		tt := tester.New(t, func() {
			ch.View().Style(style.Width(style.Fill), style.Height(style.Fill))
		}, 800, 600)

		hasLabel := func(label string) bool { _, ok := tt.Find(label); return ok }
		deadline := time.Now().Add(3 * time.Second)
		for time.Now().Before(deadline) {
			tt.Frame()
			if hasLabel(locales.PreviewMermaidZoom()) && hasLabel(locales.PreviewMermaidShowSource()) {
				break
			}
			time.Sleep(15 * time.Millisecond)
		}
		if !hasLabel(locales.PreviewMermaidZoom()) {
			t.Fatalf("未渲染 Mermaid 图表：%v", tt.Texts())
		}
		if err := tt.Click(locales.PreviewMermaidZoom()); err != nil {
			t.Fatalf("点击全屏查看失败：%v", err)
		}
		if len(zoomed) != 1 || zoomed[0].Kind != items.Inline || zoomed[0].Data == "" {
			t.Fatalf("点击图表未打开看图器：%v", zoomed)
		}
		if err := tt.Click(locales.PreviewMermaidShowSource()); err != nil {
			t.Fatalf("切换源码失败：%v", err)
		}
		tt.Frame()
		if !tt.HasText("A --> B") || !hasLabel(locales.PreviewMermaidShowDiagram()) {
			t.Fatalf("切换源码后未显示源码或切回图表按钮：%v", tt.Texts())
		}
		if err := tt.Click(locales.PreviewMermaidShowDiagram()); err != nil {
			t.Fatalf("切回图表失败：%v", err)
		}
		tt.Frame()
		if !hasLabel(locales.PreviewMermaidShowSource()) {
			t.Fatalf("未切回 Mermaid 图表视图：%v", tt.Texts())
		}
	})

	t.Run("streaming_open_and_syntax_error_fallback", func(t *testing.T) {
		ch := New()
		called := 0
		ch.RenderMermaid = func(code string, _ bool) ([]byte, error) {
			called++
			return nil, errors.New("bad syntax")
		}
		ch.SetItems([]items.Item{
			{ID: "mm-open", Kind: items.Answer, Streaming: true, Text: "```mermaid\ngraph TD\n  X -->"},
			{ID: "mm-err", Kind: items.Answer, Text: "```mermaid\nnot valid mermaid\n```"},
		})
		tt := tester.New(t, func() {
			ch.View().Style(style.Width(style.Fill), style.Height(style.Fill))
		}, 800, 600)
		deadline := time.Now().Add(3 * time.Second)
		for time.Now().Before(deadline) {
			tt.Frame()
			if called > 0 && tt.HasText("not valid mermaid") {
				break
			}
			time.Sleep(15 * time.Millisecond)
		}
		if !tt.HasText("not valid mermaid") || !tt.HasText("X -->") {
			t.Fatalf("流式未闭合或语法错误未回退源码：%v", tt.Texts())
		}
	})
}

func TestCarouselBlockNavigationAndNestedCode(t *testing.T) {
	ch := New()
	carouselMD := "````carousel\n第一页说明\n\n```go\n// <!-- slide --> inside code\nfmt.Println(1)\n```\n<!-- slide -->\n第二页内容\n<!-- slide -->\n第三页结尾\n````"
	ch.SetItems([]items.Item{{
		ID:   "c1",
		Kind: items.Answer,
		Text: carouselMD,
	}})
	tt := tester.New(t, func() {
		ch.View().Style(style.Width(style.Fill), style.Height(style.Fill))
	}, 800, 600)
	tt.Frame()

	if !tt.HasText("第一页说明") || !tt.HasText("fmt.Println(1)") || !tt.HasText(locales.PreviewCarouselPage(1, 3)) {
		t.Fatalf("首屏轮播卡片内容异常：%v", tt.Texts())
	}
	if err := tt.Click(locales.PreviewCarouselNext()); err != nil {
		t.Fatalf("点下一页失败：%v", err)
	}
	tt.Frame()
	if !tt.HasText("第二页内容") || !tt.HasText(locales.PreviewCarouselPage(2, 3)) {
		t.Fatalf("未翻到第 2 页：%v", tt.Texts())
	}
	if err := tt.Click(locales.PreviewCarouselPrev()); err != nil {
		t.Fatalf("点上一页失败：%v", err)
	}
	tt.Frame()
	if !tt.HasText("第一页说明") || !tt.HasText(locales.PreviewCarouselPage(1, 3)) {
		t.Fatalf("未翻回第 1 页：%v", tt.Texts())
	}
}

func TestWebEmbedCardsNoRawMarkers(t *testing.T) {
	ch := New()
	ch.ResolveBase = func() (string, string) { return "/work", "/home/u" }
	var embeds []sessionproto.WebEmbed
	ch.OnOpenEmbed = func(e sessionproto.WebEmbed) { embeds = append(embeds, e) }

	ch.SetItems([]items.Item{
		{
			ID:   "e1",
			Kind: items.Answer,
			Text: "统计如下：\n\uE200visualize\uE202{\"path\":\"charts/sales.html\",\"title\":\"销售趋势\"}\uE201\n\n<agent-embed src=\"file:///work/app.html\" title=\"交互演示\"></agent-embed>",
		},
		{
			ID:        "e2",
			Kind:      items.Answer,
			Streaming: true,
			Text:      "生成中 \uE200visualize\uE202{\"path\":\"/work/half.html",
		},
	})

	tt := tester.New(t, func() {
		ch.View().Style(style.Width(style.Fill), style.Height(style.Fill))
	}, 800, 600)
	tt.Frame()

	joined := strings.Join(tt.Texts(), "\n")
	if strings.Contains(joined, "visualize") || strings.Contains(joined, "agent-embed") || strings.Contains(joined, "half.html") {
		t.Fatalf("正文中裸露了原始嵌入标记：%q", joined)
	}
	if err := tt.Click("销售趋势"); err != nil {
		t.Fatalf("点击 Codex 可视化卡片失败：%v（%v）", err, tt.Texts())
	}
	if err := tt.Click("交互演示"); err != nil {
		t.Fatalf("点击 agent-embed 卡片失败：%v（%v）", err, tt.Texts())
	}
	if len(embeds) != 2 || embeds[0].Title != "销售趋势" || !embeds[0].Fragment || embeds[1].Title != "交互演示" {
		t.Fatalf("嵌入回调异常：%+v", embeds)
	}
}

func TestEmbedMarkersPreservedInsideInlineCodeAndFences(t *testing.T) {
	cases := []struct {
		name      string
		src       string
		streaming bool
		wantSub   string
	}{
		{
			name:      "streaming_inline_code_closed",
			src:       "用法：`<agent-embed src=\"a.html\">` 继续说明",
			streaming: true,
			wantSub:   `<agent-embed src="a.html">`,
		},
		{
			name:      "streaming_inline_code_unclosed",
			src:       "用法：`<agent-embed src=\"a.html",
			streaming: true,
			wantSub:   `<agent-embed src="a.html`,
		},
		{
			name:      "streaming_fenced_html_unclosed",
			src:       "示例：\n```html\n<agent-embed src=\"a.html\">\n",
			streaming: true,
			wantSub:   `<agent-embed src="a.html">`,
		},
		{
			name:      "finalized_inline_and_fenced_visualize",
			src:       "代码：`\uE200visualize\uE202{\"path\":\"x.html\"}\uE201` 与\n```html\n<agent-embed src=\"b.html\" />\n```",
			streaming: false,
			wantSub:   `<agent-embed src="b.html" />`,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := prepareMarkdownDisplay(tc.src, "/work", "/home/u", tc.streaming)
			if strings.Contains(got, embedBlockLang) {
				t.Fatalf("代码块内的嵌入标记不应被提取为卡片：%q", got)
			}
			if !strings.Contains(got, tc.wantSub) {
				t.Fatalf("代码块内的嵌入标记被错误裁剪：got %q, want substring %q", got, tc.wantSub)
			}
		})
	}
}

func TestMermaidUnsupportedAndTransientRetry(t *testing.T) {
	t.Run("err_unsupported_cached_no_infinite_retry", func(t *testing.T) {
		ch := New()
		var calls atomic.Int32
		ch.RenderMermaid = func(code string, dark bool) ([]byte, error) {
			calls.Add(1)
			return nil, errors.ErrUnsupported
		}
		ch.SetItems([]items.Item{{
			ID:   "m-unsup",
			Kind: items.Answer,
			Text: "```mermaid\ngraph TD\n  U --> V\n```",
		}})
		tt := tester.New(t, func() {
			ch.View().Style(style.Width(style.Fill), style.Height(style.Fill))
		}, 800, 600)

		deadline := time.Now().Add(2 * time.Second)
		for time.Now().Before(deadline) {
			tt.Frame()
			if calls.Load() >= 1 && tt.HasText("U --> V") {
				break
			}
			time.Sleep(10 * time.Millisecond)
		}
		for range 8 {
			tester.Refresh(tt)
			tt.Advance(2 * time.Second)
			tt.Frame()
		}
		if got := calls.Load(); got != 1 {
			t.Fatalf("errors.ErrUnsupported 不应触发无限重试：实际调用 %d 次", got)
		}
		if !tt.HasText("U --> V") {
			t.Fatalf("errors.ErrUnsupported 应回退源码：%v", tt.Texts())
		}
	})

	t.Run("deadline_exceeded_retries_bounded_with_backoff", func(t *testing.T) {
		pngBytes := testPNGBytes(t, 120, 80)
		var mu sync.Mutex
		now := time.Unix(1700000000, 0)
		var calls atomic.Int32

		ch := New()
		ch.Now = func() time.Time {
			mu.Lock()
			defer mu.Unlock()
			return now
		}
		ch.RenderMermaid = func(code string, dark bool) ([]byte, error) {
			n := calls.Add(1)
			if n < 3 {
				return nil, context.DeadlineExceeded
			}
			return pngBytes, nil
		}
		ch.SetItems([]items.Item{{
			ID:   "m-retry",
			Kind: items.Answer,
			Text: "```mermaid\ngraph TD\n  R1 --> R2\n```",
		}})
		tt := tester.New(t, func() {
			ch.View().Style(style.Width(style.Fill), style.Height(style.Fill))
		}, 800, 600)

		// 第 1 次尝试超时后回退源码，退避未到前刷新不重拉。
		deadline := time.Now().Add(2 * time.Second)
		for time.Now().Before(deadline) {
			tt.Frame()
			if calls.Load() == 1 && tt.HasText("R1 --> R2") {
				break
			}
			time.Sleep(10 * time.Millisecond)
		}
		for range 4 {
			tester.Refresh(tt)
		}
		if calls.Load() != 1 {
			t.Fatalf("退避期内不应提前重试：calls=%d", calls.Load())
		}

		// 推进第 1 轮退避（1s），触发第 2 次尝试（仍超时）。
		mu.Lock()
		now = now.Add(1100 * time.Millisecond)
		mu.Unlock()
		tt.Advance(1100 * time.Millisecond)
		deadline = time.Now().Add(2 * time.Second)
		for time.Now().Before(deadline) {
			tt.Frame()
			if calls.Load() == 2 && tt.HasText("R1 --> R2") {
				break
			}
			time.Sleep(10 * time.Millisecond)
		}
		if calls.Load() != 2 {
			t.Fatalf("第 1 轮退避到期后应重试到第 2 次：calls=%d", calls.Load())
		}

		// 推进第 2 轮退避（2s），触发第 3 次尝试并渲染成功。
		mu.Lock()
		now = now.Add(2100 * time.Millisecond)
		mu.Unlock()
		tt.Advance(2100 * time.Millisecond)
		deadline = time.Now().Add(2 * time.Second)
		for time.Now().Before(deadline) {
			tt.Frame()
			if calls.Load() == 3 {
				if _, ok := tt.Find(locales.PreviewMermaidZoom()); ok {
					break
				}
			}
			time.Sleep(10 * time.Millisecond)
		}
		if calls.Load() != 3 {
			t.Fatalf("第 2 轮退避到期后应完成第 3 次渲染：calls=%d", calls.Load())
		}
		if _, ok := tt.Find(locales.PreviewMermaidZoom()); !ok {
			t.Fatalf("第 3 次成功后应展示 Mermaid 图表：%v", tt.Texts())
		}
	})

	t.Run("deadline_exceeded_stops_at_max_attempts", func(t *testing.T) {
		var mu sync.Mutex
		now := time.Unix(1700000000, 0)
		var calls atomic.Int32

		ch := New()
		ch.Now = func() time.Time {
			mu.Lock()
			defer mu.Unlock()
			return now
		}
		ch.RenderMermaid = func(code string, dark bool) ([]byte, error) {
			calls.Add(1)
			return nil, context.DeadlineExceeded
		}
		ch.SetItems([]items.Item{{
			ID:   "m-max",
			Kind: items.Answer,
			Text: "```mermaid\ngraph TD\n  Z1 --> Z2\n```",
		}})
		tt := tester.New(t, func() {
			ch.View().Style(style.Width(style.Fill), style.Height(style.Fill))
		}, 800, 600)

		waitCalls := func(want int32) {
			deadline := time.Now().Add(2 * time.Second)
			for time.Now().Before(deadline) {
				tt.Frame()
				if calls.Load() >= want && tt.HasText("Z1 --> Z2") {
					return
				}
				time.Sleep(10 * time.Millisecond)
			}
			t.Fatalf("等待调用 %d 次超时，当前 %d 次", want, calls.Load())
		}

		waitCalls(1)
		mu.Lock()
		now = now.Add(1100 * time.Millisecond)
		mu.Unlock()
		tt.Advance(1100 * time.Millisecond)
		waitCalls(2)

		mu.Lock()
		now = now.Add(2100 * time.Millisecond)
		mu.Unlock()
		tt.Advance(2100 * time.Millisecond)
		waitCalls(3)

		// 达到最大尝试次数后不再继续调度重试。
		for range 5 {
			mu.Lock()
			now = now.Add(10 * time.Second)
			mu.Unlock()
			tt.Advance(10 * time.Second)
			tester.Refresh(tt)
		}
		if got := calls.Load(); got != maxMermaidAttempts {
			t.Fatalf("达到最大重试上限后不应继续调用：calls=%d want=%d", got, maxMermaidAttempts)
		}
	})
}

func TestMermaidCacheLRUEvictionAndOversizedSkip(t *testing.T) {
	pngSmall := testPNGBytes(t, 20, 20) // 20*20*4 = 1600B + len(pngSmall) (~100B)
	pngHuge := testPNGBytes(t, 80, 80)  // 80*80*4 = 25600B > budget

	cache := NewMermaidCache(4000) // 可容纳 2 张 20x20 图，第 3 张触发 LRU 淘汰
	done := make(chan struct{})
	render := func(code string, _ bool) ([]byte, error) {
		if code == "huge" {
			return pngHuge, nil
		}
		return pngSmall, nil
	}
	waitEntry := func(e *mermaidCacheEntry) {
		deadline := time.Now().Add(2 * time.Second)
		for time.Now().Before(deadline) {
			_, _, d, _, _, _ := e.snapshot()
			if d {
				return
			}
			time.Sleep(5 * time.Millisecond)
		}
		t.Fatal("等待 Mermaid 渲染超时")
	}
	_ = done

	e1 := cache.acquire(mermaidCacheKey{"d1", false}, render, nil, nil)
	waitEntry(e1)
	e2 := cache.acquire(mermaidCacheKey{"d2", false}, render, nil, nil)
	waitEntry(e2)
	if cache.Len() != 2 || cache.UsedBytes() == 0 || cache.UsedBytes() > cache.BudgetBytes() {
		t.Fatalf("初始缓存异常：len=%d used=%d budget=%d", cache.Len(), cache.UsedBytes(), cache.BudgetBytes())
	}

	// 访问 d1 提升至 MRU，写入 d3 淘汰 LRU 的 d2。
	cache.acquire(mermaidCacheKey{"d1", false}, render, nil, nil)
	e3 := cache.acquire(mermaidCacheKey{"d3", false}, render, nil, nil)
	waitEntry(e3)
	if cache.peek(mermaidCacheKey{"d2", false}) != nil {
		t.Fatal("LRU 尾部 d2 应已被淘汰")
	}
	if cache.peek(mermaidCacheKey{"d1", false}) == nil || cache.peek(mermaidCacheKey{"d3", false}) == nil {
		t.Fatal("MRU d1 与新项 d3 应保留在缓存中")
	}

	// 超预算大图不入缓存且不驱逐已有项。
	eHuge := cache.acquire(mermaidCacheKey{"huge", false}, render, nil, nil)
	waitEntry(eHuge)
	if cache.peek(mermaidCacheKey{"huge", false}) != nil || cache.peek(mermaidCacheKey{"d1", false}) == nil || cache.peek(mermaidCacheKey{"d3", false}) == nil {
		t.Fatal("超预算大图不应进入缓存且不应清空已有缓存")
	}

	cache.Clear()
	if cache.Len() != 0 || cache.UsedBytes() != 0 {
		t.Fatalf("Clear 后应清空缓存：len=%d used=%d", cache.Len(), cache.UsedBytes())
	}
}

func TestCarouselPreservesSlideOptsImageCache(t *testing.T) {
	pngBytes := testPNGBytes(t, 24, 24)
	var mu sync.Mutex
	counts := map[string]int{}

	ch := New()
	ch.LoadMarkdownImage = func(u string) ([]byte, error) {
		mu.Lock()
		counts[u]++
		mu.Unlock()
		return pngBytes, nil
	}
	ch.SetItems([]items.Item{{
		ID:   "c-img",
		Kind: items.Answer,
		Text: "````carousel\n![图一](/a/s1.png)\n<!-- slide -->\n![图二](/a/s2.png)\n````",
	}})

	tt := tester.New(t, func() {
		ch.View().Style(style.Width(style.Fill), style.Height(style.Fill))
	}, 800, 600)

	waitFetch := func(path string, want int) {
		deadline := time.Now().Add(2 * time.Second)
		for time.Now().Before(deadline) {
			tt.Frame()
			mu.Lock()
			got := counts[path]
			mu.Unlock()
			if got >= want {
				return
			}
			time.Sleep(10 * time.Millisecond)
		}
		t.Fatalf("等待加载图片 %s 超时", path)
	}

	waitFetch("/a/s1.png", 1)
	if err := tt.Click(locales.PreviewCarouselNext()); err != nil {
		t.Fatalf("翻到第 2 页失败：%v", err)
	}
	waitFetch("/a/s2.png", 1)
	if err := tt.Click(locales.PreviewCarouselPrev()); err != nil {
		t.Fatalf("翻回第 1 页失败：%v", err)
	}
	tt.Frame()
	time.Sleep(30 * time.Millisecond)
	tt.Frame()

	mu.Lock()
	c1, c2 := counts["/a/s1.png"], counts["/a/s2.png"]
	mu.Unlock()
	if c1 != 1 || c2 != 1 {
		t.Fatalf("轮播翻页不应重建 slideOpts 丢弃内嵌图片缓存：s1=%d s2=%d", c1, c2)
	}
}

func TestDocumentStandaloneImageClickAfterNewDocument(t *testing.T) {
	pngBytes := testPNGBytes(t, 48, 32)
	bmp, err := ui.DecodeImage(pngBytes)
	if err != nil {
		t.Fatal(err)
	}

	doc := NewDocument()
	doc.LoadImage = func(u string) (ui.ImageSource, error) {
		if u == "diagram.png" {
			return bmp, nil
		}
		return nil, errors.New("not found")
	}

	var firstOpened []string
	var secondOpened []string
	// 在 NewDocument() 之后再设置 OnOpenImage，确认独立图片块仍能触发回调。
	doc.OnOpenImage = func(u string) { firstOpened = append(firstOpened, u) }

	tt := tester.New(t, func() {
		doc.View("![架构示意图](diagram.png)\n\n![缺失图片](missing.png)").Style(style.Width(style.Fill), style.Height(style.Fill))
	}, 640, 480)

	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		tt.Frame()
		if _, ok := tt.Find("架构示意图"); ok {
			if _, ok2 := tt.Find("缺失图片"); ok2 {
				break
			}
		}
		time.Sleep(10 * time.Millisecond)
	}
	if err := tt.Click("架构示意图"); err != nil {
		t.Fatalf("点击独立图片失败：%v", err)
	}
	if !slices.Equal(firstOpened, []string{"diagram.png"}) {
		t.Fatalf("首次独立图片回调 = %v, want [diagram.png]", firstOpened)
	}

	// 渲染后再替换 OnOpenImage，转发闭包也应动态读取最新回调。
	doc.OnOpenImage = func(u string) { secondOpened = append(secondOpened, u) }
	if err := tt.Click("架构示意图"); err != nil {
		t.Fatalf("替换回调后点击独立图片失败：%v", err)
	}
	if err := tt.Click("缺失图片"); err != nil {
		t.Fatalf("点击占位独立图片失败：%v", err)
	}
	if !slices.Equal(secondOpened, []string{"diagram.png", "missing.png"}) {
		t.Fatalf("更新后的独立图片回调 = %v, want [diagram.png missing.png]", secondOpened)
	}
}

func TestMermaidOversizedDiagramRendersWithoutSpinnerLoop(t *testing.T) {
	pngHuge := testPNGBytes(t, 80, 80) // 80*80*4 = 25600B > budget 4000B
	cache := NewMermaidCache(4000)
	var calls atomic.Int32

	ch := New()
	ch.MermaidCache = cache
	ch.RenderMermaid = func(code string, dark bool) ([]byte, error) {
		calls.Add(1)
		return pngHuge, nil
	}
	const diagram = "graph TD\n  BigA --> BigB"
	ch.SetItems([]items.Item{{
		ID:   "mm-huge",
		Kind: items.Answer,
		Text: "```mermaid\n" + diagram + "\n```",
	}})

	tt := tester.New(t, func() {
		ch.View().Style(style.Width(style.Fill), style.Height(style.Fill))
	}, 800, 600)

	hasLabel := func(label string) bool { _, ok := tt.Find(label); return ok }
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		tt.Frame()
		if hasLabel(locales.PreviewMermaidZoom()) && hasLabel(locales.PreviewMermaidShowSource()) {
			break
		}
		time.Sleep(15 * time.Millisecond)
	}
	if !hasLabel(locales.PreviewMermaidZoom()) {
		t.Fatalf("超预算单张 Mermaid 图不应永久转圈：%v", tt.Texts())
	}
	if cache.peek(mermaidCacheKey{diagram, false}) != nil || cache.UsedBytes() != 0 {
		t.Fatalf("超预算 Mermaid 图不应占满或写入 LRU 缓存：peek=%v used=%d", cache.peek(mermaidCacheKey{diagram, false}), cache.UsedBytes())
	}
	for range 5 {
		tester.Refresh(tt)
	}
	if got := calls.Load(); got != 1 {
		t.Fatalf("超预算 Mermaid 图完成后不应重复触发渲染：calls=%d", got)
	}

	// 切换源码与图表视图也应直接复用该节点保存的条目。
	if err := tt.Click(locales.PreviewMermaidShowSource()); err != nil {
		t.Fatalf("切换源码失败：%v", err)
	}
	tt.Frame()
	if !tt.HasText("BigA --> BigB") {
		t.Fatalf("未展示 Mermaid 源码：%v", tt.Texts())
	}
	if err := tt.Click(locales.PreviewMermaidShowDiagram()); err != nil {
		t.Fatalf("切回图表失败：%v", err)
	}
	tt.Frame()
	if !hasLabel(locales.PreviewMermaidZoom()) {
		t.Fatalf("切回图表后应直接显示超预算图表：%v", tt.Texts())
	}
	if got := calls.Load(); got != 1 {
		t.Fatalf("切回图表不应重新渲染：calls=%d", got)
	}
}

// 音视频只有独占一行时换成卡片；表格、链接、句子里的换成普通链接，不拆散原来的排版。
func TestMediaImagesInsideOtherBlocks(t *testing.T) {
	for src, want := range map[string]string{
		"| 片段 | ![演示](out/a%20b.mp4) |":     "| 片段 | [演示](file:///work/out/a%20b.mp4) |",
		"[![封面](/w/a.mp4)](https://x.test)": "[封面](https://x.test)",
		"先听 ![](~/v.mp3) 再说":                "先听 [v.mp3](file:///home/u/v.mp3) 再说",
		"`x` ![a](/w/a.mp3)":                "`x` [a](file:///w/a.mp3)",
		"![图](/w/a.png)":                    "![图](/w/a.png)",
	} {
		if got := prepareMarkdownDisplay(src, "/work", "/home/u", false); got != want {
			t.Errorf("%q\n得到 %q\n应为 %q", src, got, want)
		}
	}
	card := prepareMarkdownDisplay("![<mark>演示</mark>](/w/a.mp4)", "/work", "/home/u", false)
	if !strings.Contains(card, mediaBlockLang) || strings.Contains(card, "mark") {
		t.Errorf("独占一行的视频应换成卡片，标题不带查找标记：%q", card)
	}
}

func TestFileLinkTargetDriveLetter(t *testing.T) {
	ft, ok := fileLinkTarget("file:///C:/Users/a%20b.txt#L3")
	if !ok || ft.Path != "C:/Users/a b.txt" || ft.StartLine != 3 {
		t.Fatalf("盘符路径 = %+v %v", ft, ok)
	}
}

// 没开「自动加载网络图片」时，流式回答和轮播里的网络图都不自动取；轮播里点一下能打开看图器。
func TestRemoteImagesWaitForSetting(t *testing.T) {
	for _, auto := range []bool{false, true} {
		for name, it := range map[string]items.Item{
			"流式": {ID: "s", Kind: items.Answer, Streaming: true, Text: "![远程](https://x.test/a.png)"},
			"轮播": {ID: "c", Kind: items.Answer, Text: "````carousel\n![远程](https://x.test/a.png)\n<!-- slide -->\n二\n````"},
		} {
			var mu sync.Mutex
			loads := 0
			ch := New()
			ch.AutoLoadRemote = func() bool { return auto }
			ch.LoadMarkdownImage = func(string) ([]byte, error) {
				mu.Lock()
				defer mu.Unlock()
				loads++
				return testPNGBytes(t, 8, 8), nil
			}
			var opened []items.Image
			ch.OpenImages = func(list []items.Image, _ int) { opened = append(opened, list...) }
			ch.SetItems([]items.Item{it})
			tt := tester.New(t, func() { ch.View().Style(style.Width(style.Fill), style.Height(style.Fill)) }, 800, 600)
			got := 0
			for deadline := time.Now().Add(2 * time.Second); time.Now().Before(deadline); time.Sleep(10 * time.Millisecond) {
				tt.Frame()
				mu.Lock()
				got = loads
				mu.Unlock()
				if got > 0 || !auto && time.Now().After(deadline.Add(-1800*time.Millisecond)) {
					break
				}
			}
			if (got > 0) != auto {
				t.Errorf("%s，自动加载=%v：取了 %d 次", name, auto, got)
			}
			if name == "轮播" && !auto {
				if err := tt.Click("远程"); err != nil {
					t.Errorf("轮播里的网络图点不开：%v", err)
				} else if len(opened) != 1 || !opened[0].Remote() {
					t.Errorf("打开的图 = %+v", opened)
				}
			}
		}
	}
}

// 轮播里的代码块点折行开关，改的是这一页自己的排版选项。
func TestCarouselCodeFollowsWrapSetting(t *testing.T) {
	ch := New()
	wrap := false
	ch.WrapLines, ch.SetWrapLines = func() bool { return wrap }, func(on bool) { wrap = on }
	ch.SetItems([]items.Item{{ID: "c", Kind: items.Answer, Text: "````carousel\n```go\n" + strings.Repeat("long ", 80) + "\n```\n````"}})
	tt := tester.New(t, func() { ch.View().Style(style.Width(style.Fill), style.Height(style.Fill)) }, 500, 900)
	tt.Frame()
	height := func() float32 {
		info, ok := tt.AccessByRole(ui.RoleGroup, locales.ChatCode())
		if !ok {
			t.Fatalf("没有代码块：%v", tt.Texts())
		}
		return info.Bounds.H
	}
	before := height()
	if err := tt.Click(locales.ChatWrapLines()); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if after := height(); after <= before {
		t.Fatalf("折行后代码块没变高：%v → %v", before, after)
	}
}

func TestCarouselUsesSharedImageStoreAndLRU(t *testing.T) {
	pngBytes := testPNGBytes(t, 20, 20) // 像素 1600B + 原始 PNG 约 100B

	t.Run("shared_store_no_refetch_on_flip", func(t *testing.T) {
		store := NewImageStore(1 << 20)
		var mu sync.Mutex
		counts := map[string]int{}

		ch := New()
		ch.Images = store
		ch.ImageScope = func(im items.Image) string { return "b1|" + im.CacheKey() }
		ch.LoadMarkdownImage = func(u string) ([]byte, error) {
			mu.Lock()
			counts[u]++
			mu.Unlock()
			return pngBytes, nil
		}
		ch.SetItems([]items.Item{{
			ID:   "c-store",
			Kind: items.Answer,
			Text: "````carousel\n![图一](/a/c1.png)\n<!-- slide -->\n![图二](/a/c2.png)\n````",
		}})
		tt := tester.New(t, func() {
			ch.View().Style(style.Width(style.Fill), style.Height(style.Fill))
		}, 800, 600)

		k1 := "b1|" + (items.Image{Kind: items.File, Path: "/a/c1.png"}).CacheKey()
		k2 := "b1|" + (items.Image{Kind: items.File, Path: "/a/c2.png"}).CacheKey()
		waitFor(t, tt, func() bool {
			mu.Lock()
			defer mu.Unlock()
			return counts["/a/c1.png"] >= 1 && store.HasCompleted(k1)
		})
		if store.UsedBytes() <= 0 || store.Len() <= 0 {
			t.Fatalf("轮播图片应进入 ImageStore：len=%d used=%d", store.Len(), store.UsedBytes())
		}
		if err := tt.Click(locales.PreviewCarouselNext()); err != nil {
			t.Fatalf("翻到第 2 页失败：%v", err)
		}
		waitFor(t, tt, func() bool {
			mu.Lock()
			defer mu.Unlock()
			return counts["/a/c2.png"] >= 1 && store.HasCompleted(k2)
		})
		if err := tt.Click(locales.PreviewCarouselPrev()); err != nil {
			t.Fatalf("翻回第 1 页失败：%v", err)
		}
		tt.Frame()
		time.Sleep(30 * time.Millisecond)
		tt.Frame()

		// 经正文 LoadImage 再取同图也应命中同一份 ImageStore，不重新拉取。
		if src, err := ch.answer.LoadImage("/a/c1.png"); err != nil || isNilImageSource(src) {
			t.Fatalf("正文复用轮播缓存失败：src=%v err=%v", src, err)
		}
		mu.Lock()
		c1, c2 := counts["/a/c1.png"], counts["/a/c2.png"]
		mu.Unlock()
		if c1 != 1 || c2 != 1 {
			t.Fatalf("配置 ImageStore 后轮播翻页与正文复用不应重拉：c1=%d c2=%d", c1, c2)
		}
	})

	t.Run("evicted_by_lru_budget", func(t *testing.T) {
		store := NewImageStore(2500) // 只容得下 1 张 20x20 图
		var mu sync.Mutex
		counts := map[string]int{}

		ch := New()
		ch.Images = store
		ch.ImageScope = func(im items.Image) string { return "b1|" + im.CacheKey() }
		ch.LoadMarkdownImage = func(u string) ([]byte, error) {
			mu.Lock()
			counts[u]++
			mu.Unlock()
			return pngBytes, nil
		}
		ch.SetItems([]items.Item{{
			ID:   "c-lru",
			Kind: items.Answer,
			Text: "````carousel\n![图一](/a/l1.png)\n<!-- slide -->\n![图二](/a/l2.png)\n````",
		}})
		tt := tester.New(t, func() {
			ch.View().Style(style.Width(style.Fill), style.Height(style.Fill))
		}, 800, 600)

		k1 := "b1|" + (items.Image{Kind: items.File, Path: "/a/l1.png"}).CacheKey()
		k2 := "b1|" + (items.Image{Kind: items.File, Path: "/a/l2.png"}).CacheKey()
		waitFor(t, tt, func() bool {
			mu.Lock()
			defer mu.Unlock()
			return counts["/a/l1.png"] >= 1 && store.HasCompleted(k1)
		})
		if err := tt.Click(locales.PreviewCarouselNext()); err != nil {
			t.Fatalf("翻到第 2 页失败：%v", err)
		}
		waitFor(t, tt, func() bool {
			mu.Lock()
			defer mu.Unlock()
			return counts["/a/l2.png"] >= 1 && store.HasCompleted(k2)
		})
		if store.HasCompleted(k1) {
			t.Fatalf("受 LRU 预算约束，第 2 页图应淘汰第 1 页图：hasK1=%v hasK2=%v used=%d budget=%d", store.HasCompleted(k1), store.HasCompleted(k2), store.UsedBytes(), store.BudgetBytes())
		}
		if store.UsedBytes() <= 0 || store.UsedBytes() > store.BudgetBytes() || store.Len() != 1 {
			t.Fatalf("LRU 淘汰后预算统计异常：len=%d used=%d budget=%d", store.Len(), store.UsedBytes(), store.BudgetBytes())
		}
		// 已被淘汰的第 1 页图再次经 loadChatMDImage 取用时会重新拉取（不被私有 rememberImages 死锁住）。
		if src, err := ch.answer.LoadImage("/a/l1.png"); err != nil || isNilImageSource(src) {
			t.Fatalf("淘汰后重载第 1 页图失败：src=%v err=%v", src, err)
		}
		mu.Lock()
		c1 := counts["/a/l1.png"]
		mu.Unlock()
		if c1 != 2 {
			t.Fatalf("淘汰后应重新拉取第 1 页图：c1=%d want=2", c1)
		}
	})
}

func TestCarouselDoesNotNestOrMutateParentOptions(t *testing.T) {
	t.Run("nested_carousel_degrades_to_code_block", func(t *testing.T) {
		ch := New()
		ch.SetItems([]items.Item{{
			ID:   "c-nest",
			Kind: items.Answer,
			Text: "````carousel\n```carousel\n内层第一页\n<!-- slide -->\n内层第二页\n```\n<!-- slide -->\n外层第二页\n````",
		}})
		tt := tester.New(t, func() {
			ch.View().Style(style.Width(style.Fill), style.Height(style.Fill))
		}, 700, 600)
		tt.Frame()

		carouselGroups := 0
		for _, a := range tt.AccessAll() {
			if a.Role == ui.RoleGroup && a.Name == locales.PreviewCarouselPage(1, 2) {
				carouselGroups++
			}
		}
		if carouselGroups != 1 {
			t.Fatalf("内层 carousel 不应递归渲染为轮播组：轮播组数量=%d", carouselGroups)
		}
		if _, ok := tt.AccessByRole(ui.RoleGroup, locales.ChatCode()); !ok || !tt.HasText("内层第二页") {
			t.Fatalf("内层 carousel 未降级为普通代码块：%v", tt.Texts())
		}
	})

	t.Run("parent_mermaid_wrap_isolated_after_carousel", func(t *testing.T) {
		mermaidMD := "```mermaid\ngraph LR\n  A[" + strings.Repeat("long ", 80) + "] --> B\n```"
		measure := func(withCarouselFirst bool) float32 {
			ch := New()
			ch.WrapLines = func() bool { return true }
			if withCarouselFirst {
				ch.SetItems([]items.Item{{ID: "c1", Kind: items.Answer, Text: "````carousel\n幻灯片正文\n````"}})
			}
			tt := tester.New(t, func() {
				ch.View().Style(style.Width(style.Fill), style.Height(style.Fill))
			}, 500, 900)
			tt.Frame()
			ch.SetItems([]items.Item{{ID: "m1", Kind: items.Answer, Text: mermaidMD}})
			tt.Frame()
			info, ok := tt.AccessByRole(ui.RoleGroup, locales.ChatCode())
			if !ok {
				t.Fatalf("未找到回退 Mermaid 代码块：%v", tt.Texts())
			}
			return info.Bounds.H
		}
		want := measure(false)
		got := measure(true)
		if got != want {
			t.Fatalf("渲染过轮播后顶层 Mermaid 折行高度失步：got=%v want=%v", got, want)
		}
	})
}
