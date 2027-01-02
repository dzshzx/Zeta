package chatview

import (
	"bytes"
	"errors"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/dzshzx/Zeta/hub/chat/items"
	"github.com/dzshzx/Zeta/windows/internal/ui/uitest"
	"github.com/dzshzx/Zeta/windows/internal/ui/uitest/tester"
	"github.com/egoist/mygo/ui"
)

func renderOneFrame(t testing.TB, ch *Chat, w, h int) *ui.Tester {
	tt := newTester(t, ch, w, h, false)
	tt.Frame()
	return tt
}

func TestImageStoreLRUEvictionAndInFlightPreserved(t *testing.T) {
	pngSmall := testPNG(t, 20, 20) // 20*20*4 = 1600 bytes decoded
	pngHuge := testPNG(t, 80, 80)  // 80*80*4 = 25600 bytes > budget

	store := NewImageStore(4000) // 可容纳 2 张 1600B 图，放第 3 张必淘汰 LRU

	inFlightStarted := make(chan struct{})
	releaseInFlight := make(chan struct{})
	failNext := atomic.Bool{}
	failNext.Store(true)

	var mu sync.Mutex
	counts := map[string]int{}

	newPane := func(backend string) *Chat {
		ch := New()
		ch.Images = store
		ch.ImageScope = func(im items.Image) string {
			return backend + "|" + im.CacheKey()
		}
		ch.LoadImage = func(file, ref string, _, _ int) ([]byte, error) {
			key := file + "#" + ref
			mu.Lock()
			counts[key]++
			mu.Unlock()
			switch ref {
			case "inflight":
				close(inFlightStarted)
				<-releaseInFlight
				return pngSmall, nil
			case "huge":
				return pngHuge, nil
			case "flaky":
				if failNext.Load() {
					return nil, errors.New("temporary error")
				}
				return pngSmall, nil
			default:
				return pngSmall, nil
			}
		}
		return ch
	}

	// 1. 加载 k1、发起 kInFlight，再加载 k2 -> 占用 3200B，在途项不占淘汰队列
	p1 := newPane("h1")
	p1.SetItems(decodeItems(t, `[{"kind":"user","id":"u1","text":"a","images":[{"kind":"session","file":"/a.jsonl","ref":"k1"},{"kind":"session","file":"/a.jsonl","ref":"inflight"}]}]`))
	tt1 := renderOneFrame(t, p1, 700, 900)
	<-inFlightStarted

	// 单独完成 k1，再在另一列表加载 k2
	p2 := newPane("h1")
	p2.SetItems(decodeItems(t, `[{"kind":"user","id":"u2","text":"b","images":[{"kind":"session","file":"/a.jsonl","ref":"k2"}]}]`))
	settleImages(p2, renderOneFrame(t, p2, 700, 900))
	settleImagesWaitNonBlocking := func(ch *Chat, tt *ui.Tester, targetKey string) {
		for !store.HasCompleted(targetKey) {
			time.Sleep(time.Millisecond)
			tt.Frame()
		}
	}
	settleImagesWaitNonBlocking(p1, tt1, "h1|session:/a.jsonl#k1")

	if !store.HasCompleted("h1|session:/a.jsonl#k1") || !store.HasCompleted("h1|session:/a.jsonl#k2") {
		t.Fatalf("k1/k2 均应在缓存中：%v", store.UsedBytes())
	}

	// 切回查看 k1 将其提到 MRU 头部，此时 k2 为 LRU 尾部
	p1Again := newPane("h1")
	p1Again.SetItems(decodeItems(t, `[{"kind":"user","id":"u1","text":"a","images":[{"kind":"session","file":"/a.jsonl","ref":"k1"}]}]`))
	settleImages(p1Again, renderOneFrame(t, p1Again, 700, 900))

	// 加载 k3 触发淘汰：必须淘汰 LRU 的 k2，保留 MRU 的 k1 且不破坏仍在途的 inflight
	p3 := newPane("h1")
	p3.SetItems(decodeItems(t, `[{"kind":"user","id":"u3","text":"c","images":[{"kind":"session","file":"/a.jsonl","ref":"k3"}]}]`))
	settleImages(p3, renderOneFrame(t, p3, 700, 900))

	if store.HasCompleted("h1|session:/a.jsonl#k2") {
		t.Fatal("LRU 尾部 k2 应已被淘汰")
	}
	if !store.HasCompleted("h1|session:/a.jsonl#k1") || !store.HasCompleted("h1|session:/a.jsonl#k3") {
		t.Fatal("MRU k1 与新项 k3 应保持存活")
	}

	// 单张超预算大图不清空现有缓存
	pHuge := newPane("h1")
	pHuge.SetItems(decodeItems(t, `[{"kind":"user","id":"uh","text":"h","images":[{"kind":"session","file":"/a.jsonl","ref":"huge"}]}]`))
	settleImages(pHuge, renderOneFrame(t, pHuge, 700, 900))
	if store.HasCompleted("h1|session:/a.jsonl#huge") || !store.HasCompleted("h1|session:/a.jsonl#k1") {
		t.Fatal("超大单图不得入池且不得驱逐已有缓存")
	}

	// 放行在途加载 -> 它仍在 store 中跟踪，完结后也参与淘汰逻辑
	close(releaseInFlight)
	settleImages(p1, tt1)

	// 失败项在当前面板不每帧疯狂重拉，但也不锁死 ImageStore：切新面板可重试成功
	pErr := newPane("h1")
	pErr.SetItems(decodeItems(t, `[{"kind":"user","id":"ue","text":"err","images":[{"kind":"session","file":"/a.jsonl","ref":"flaky"}]}]`))
	ttErr := renderOneFrame(t, pErr, 700, 900)
	settleImages(pErr, ttErr)
	ttErr.Frame()
	ttErr.Frame()
	mu.Lock()
	errCalls := counts["/a.jsonl#flaky"]
	mu.Unlock()
	if errCalls != 1 {
		t.Fatalf("同面板失败项重绘多帧不应重复请求，实际 %d 次", errCalls)
	}
	if store.HasCompleted("h1|session:/a.jsonl#flaky") {
		t.Fatal("失败项不得标记为已完成")
	}

	failNext.Store(false)
	pRetry := newPane("h1")
	pRetry.SetItems(decodeItems(t, `[{"kind":"user","id":"ue","text":"retry","images":[{"kind":"session","file":"/a.jsonl","ref":"flaky"}]}]`))
	settleImages(pRetry, renderOneFrame(t, pRetry, 700, 900))
	if !store.HasCompleted("h1|session:/a.jsonl#flaky") {
		t.Fatal("切换重试时失败项应能恢复并进入 ImageStore")
	}
}

// 文档里的图经 Load 进同一份缓存：留着原始数据、按同一预算淘汰，同一个键同时取只取一次，取失败或 panic 都不留下、可重试。
func TestImageStoreLoad(t *testing.T) {
	small, huge := testPNG(t, 20, 20), testPNG(t, 80, 80) // 像素 1600B、25600B
	store := NewImageStore(4000)
	get := func(data []byte) func() ([]byte, error) { return func() ([]byte, error) { return data, nil } }
	load := func(key string, data []byte) {
		t.Helper()
		if src, err := store.Load(key, get(data)); err != nil || isNilImageSource(src) {
			t.Fatalf("取 %s：%v %v", key, src, err)
		}
	}
	load("doc:1", small)
	load("doc:2", small)
	if !bytes.Equal(store.Original("doc:1"), small) { // 看过的 1 变成最近用的
		t.Fatal("该留着原始数据")
	}
	load("doc:3", small)
	if store.HasCompleted("doc:2") || !store.HasCompleted("doc:1") || !store.HasCompleted("doc:3") {
		t.Fatal("该淘汰最久没用的 2")
	}
	load("doc:huge", huge)
	if store.HasCompleted("doc:huge") || store.Original("doc:huge") != nil || !store.HasCompleted("doc:1") {
		t.Fatal("超预算的图照样能显示，但不进缓存、不挤掉别的")
	}
	if src, err := store.Load("doc:1", func() ([]byte, error) { return nil, errors.New("不该再取") }); err != nil || src == nil {
		t.Fatalf("命中缓存时不该再取：%v", err)
	}

	started, release := make(chan struct{}), make(chan struct{})
	var fetches atomic.Int32
	var wg sync.WaitGroup
	shared := func() {
		defer wg.Done()
		src, err := store.Load("doc:shared", func() ([]byte, error) {
			fetches.Add(1)
			close(started)
			<-release
			return small, nil
		})
		if err != nil || src == nil {
			t.Errorf("同时取同一张图：%v", err)
		}
	}
	wg.Add(2)
	go shared()
	<-started
	go shared()
	close(release)
	wg.Wait()
	if n := fetches.Load(); n != 1 {
		t.Fatalf("同时取同一张图取了 %d 次", n)
	}

	if _, err := store.Load("doc:flaky", func() ([]byte, error) { return nil, errors.New("断线") }); err == nil {
		t.Fatal("取失败该报错")
	}
	panicking, boom := make(chan struct{}), make(chan struct{})
	recovered, waited := make(chan any, 1), make(chan error, 1)
	go func() {
		defer func() { recovered <- recover() }()
		_, _ = store.Load("doc:flaky", func() ([]byte, error) {
			close(panicking)
			<-boom
			panic("坏图")
		})
	}()
	<-panicking
	entry, _, hit := store.acquire("doc:flaky")
	if !hit {
		t.Fatal("正在取的该能等")
	}
	entry.addNotify(func() {
		_, _, _, err := entry.source()
		waited <- err
	})
	close(boom)
	if r := <-recovered; r == nil {
		t.Fatal("panic 该照常往上抛")
	}
	if err := <-waited; err == nil {
		t.Fatal("取图的 panic 了，等着的该收到错误")
	}
	load("doc:flaky", small)

	sizeless := []byte(`<svg xmlns="http://www.w3.org/2000/svg"><path d="M0 0h8v8H0z"/></svg>`)
	if src, err := store.Load("doc:svg", get(sizeless)); err != nil || isNilImageSource(src) {
		t.Fatalf("没写尺寸的 SVG 在文档里照样显示：%v", err)
	}
}

func TestImageStoreCrossSessionScopeIsolationAndReuse(t *testing.T) {
	png := testPNG(t, 24, 24)
	store := NewImageStore(0)

	var mu sync.Mutex
	var calls []string

	imageScope := func(backend, sessionID string) func(items.Image) string {
		return func(im items.Image) string {
			switch im.Kind {
			case items.Session, items.File:
				return backend + "|" + im.CacheKey()
			case items.Inline:
				return backend + "|" + sessionID + "|" + im.CacheKey()
			default:
				return im.CacheKey()
			}
		}
	}

	makeChat := func(backend, sessionID string) *Chat {
		ch := New()
		ch.Images = store
		ch.ImageScope = imageScope(backend, sessionID)
		ch.LoadImage = func(file, ref string, _, _ int) ([]byte, error) {
			mu.Lock()
			calls = append(calls, backend+":session:"+file+"#"+ref)
			mu.Unlock()
			return png, nil
		}
		ch.LoadInlineImage = func(key string) ([]byte, error) {
			mu.Lock()
			calls = append(calls, backend+":"+sessionID+":inline:"+key)
			mu.Unlock()
			return png, nil
		}
		ch.LoadMarkdownImage = func(url string) ([]byte, error) {
			mu.Lock()
			calls = append(calls, backend+":md:"+url)
			mu.Unlock()
			return png, nil
		}
		return ch
	}

	// 1. 会话 s1（主机 box1）：inline:i1 + session + markdown file
	chA1 := makeChat("box1", "s1")
	chA1.SetItems(decodeItems(t, `[
		{"kind":"user","id":"u1","text":"图","images":[{"kind":"inline","key":"i1"},{"kind":"session","file":"/s1.jsonl","ref":"1.0"}]},
		{"kind":"answer","id":"a1","text":"见图 ![pic](/w/a.png)","answer_images":{"text":"见图","groups":[[{"kind":"file","path":"/w/a.png","version":"v1"}]]}}
	]`))
	settleImages(chA1, renderOneFrame(t, chA1, 700, 900))

	// 2. 会话 s2（主机 box1）：同样叫 inline:i1，但属于不同会话，不能串图！
	chB := makeChat("box1", "s2")
	chB.SetItems(decodeItems(t, `[{"kind":"user","id":"u1","text":"B图","images":[{"kind":"inline","key":"i1"}]}]`))
	settleImages(chB, renderOneFrame(t, chB, 700, 900))

	// 3. 主机 box2 的同名 session/file 图不能与 box1 串用
	chHost2 := makeChat("box2", "s1")
	chHost2.SetItems(decodeItems(t, `[{"kind":"user","id":"u1","text":"H2","images":[{"kind":"session","file":"/s1.jsonl","ref":"1.0"}]}]`))
	settleImages(chHost2, renderOneFrame(t, chHost2, 700, 900))

	mu.Lock()
	beforeSwitchBack := len(calls)
	mu.Unlock()
	if beforeSwitchBack != 5 {
		t.Fatalf("期望 5 次隔离取图（box1 3张 + box1/s2 inline 1张 + box2 session 1张），实际 %d: %v", beforeSwitchBack, calls)
	}

	// 4. 切回 box1 的会话 s1（新建 Chat 模拟切走再切回）：0 次重新取图！
	chA2 := makeChat("box1", "s1")
	chA2.SetItems(chA1.Items())
	ttA2 := renderOneFrame(t, chA2, 700, 900)
	settleImages(chA2, ttA2)
	mu.Lock()
	afterSwitchBack := len(calls)
	mu.Unlock()
	if afterSwitchBack != beforeSwitchBack {
		t.Fatalf("切回已缓存会话应 0 次重新取图，实际新增：%v", calls[beforeSwitchBack:])
	}
	if n := len(uitest.ImageBounds(ttA2)); n != 3 {
		t.Fatalf("切回后 3 张缓存图应立即渲染完毕，实际 %d", n)
	}

	// 5. 并发在途去重：同一缓存键在完成前被两个面板同时渲染，只会触发 1 次 fetch
	gate := make(chan struct{})
	var dedupCalls atomic.Int32
	chCon1 := New()
	chCon2 := New()
	for _, ch := range []*Chat{chCon1, chCon2} {
		ch.Images = store
		ch.ImageScope = imageScope("box1", "s-dedup")
		ch.LoadImage = func(file, ref string, _, _ int) ([]byte, error) {
			dedupCalls.Add(1)
			<-gate
			return png, nil
		}
		ch.SetItems(decodeItems(t, `[{"kind":"user","id":"ud","text":"d","images":[{"kind":"session","file":"/d.jsonl","ref":"9.0"}]}]`))
	}
	ttC1 := renderOneFrame(t, chCon1, 700, 900)
	ttC2 := renderOneFrame(t, chCon2, 700, 900)
	close(gate)
	settleImages(chCon1, ttC1)
	settleImages(chCon2, ttC2)
	if got := dedupCalls.Load(); got != 1 {
		t.Fatalf("并发在途同一图期望去重为 1 次拉取，实际 %d", got)
	}
}

func TestToolDetailStoreLRUAndCrossSessionReuse(t *testing.T) {
	oneDiff := &items.Diff{
		Path: "/a.go",
		Hunks: []items.Hunk{{
			Lines: []items.Line{{Kind: items.Added, Text: strings.Repeat("d", 100)}},
		}},
	}
	smallStore := NewToolDetailStore(900) // 每条约 409B，可容纳 2 条、放第 3 条触发 LRU

	k1 := ToolDetailKey{Scope: "h|s1|", StepID: "st1", Locale: "zh-CN", WantDiff: true}
	k2 := ToolDetailKey{Scope: "h|s1|", StepID: "st2", Locale: "zh-CN", WantDiff: true}
	k3 := ToolDetailKey{Scope: "h|s1|", StepID: "st3", Locale: "zh-CN", WantDiff: true}
	if !smallStore.Put(k1, strings.Repeat("a", 80), oneDiff) || !smallStore.Put(k2, strings.Repeat("b", 80), oneDiff) {
		t.Fatal("容量内写入失败")
	}
	// 访问 k1 使其成为 MRU，插入 k3 淘汰 k2
	v1, ok := smallStore.Get(k1)
	if !ok || v1.Diff == nil || v1.Diff.Path != "/a.go" {
		t.Fatalf("Get(k1) 失败：ok=%v v=%+v", ok, v1)
	}
	// 修改返回值里的 Diff 不得污染缓存内部副本
	v1.Diff.Hunks[0].Lines[0].Text = "mutated"
	if v1Again, _ := smallStore.Get(k1); v1Again.Diff.Hunks[0].Lines[0].Text == "mutated" {
		t.Fatal("ToolDetailStore 返回副本必须是不可变隔离的")
	}
	if !smallStore.Put(k3, strings.Repeat("c", 80), oneDiff) {
		t.Fatal("写入 k3 失败")
	}
	if _, ok := smallStore.Get(k2); ok {
		t.Fatal("LRU k2 应已被淘汰")
	}
	if smallStore.Put(ToolDetailKey{Scope: "h|s1|", StepID: "big", Locale: "zh-CN"}, strings.Repeat("z", 2048), nil) {
		t.Fatal("超出总预算的条目不应放入缓存")
	}

	// Chat 跨会话复用与未命名作用域回退验证
	store := NewToolDetailStore(0)
	var mu sync.Mutex
	var calls []string

	newStepChat := func(scope string) *Chat {
		ch := New()
		ch.ToolDetails = store
		ch.ToolDetailScope = func() string { return scope }
		ch.LoadToolDetailFull = func(stepID, locale string, full bool) (ToolDetailValue, error) {
			mu.Lock()
			calls = append(calls, scope+":"+stepID)
			mu.Unlock()
			return ToolDetailValue{
				Text: "详情正文-" + scope + "-" + stepID,
				Diff: &items.Diff{
					Path: "/w/main.go",
					Hunks: []items.Hunk{{
						Lines: []items.Line{{Kind: items.Added, Text: "line-" + stepID}},
					}},
				},
			}, nil
		}
		ch.SetItems(decodeItems(t, `[{"kind":"work","id":"wk1","steps":[
			{"kind":"tool","id":"step-1","name":"Edit","input":{"file_path":"/w/main.go"},"status":"success","has_detail":true,"diff":{"path":"/w/main.go","numbered":true,"deferred":true,"added":1,"line_count":1}}
		]}]`))
		return ch
	}

	expandAndSettle := func(ch *Chat) *ui.Tester {
		tt := renderOneFrame(t, ch, 800, 900)
		ch.editOpen("step-1").Set(true)
		tt.Frame()
		ch.detailPending.Wait()
		tt.Frame()
		return tt
	}

	// 1. 会话 s1 展开 step-1
	ch1 := newStepChat("box|s1|")
	tt1 := expandAndSettle(ch1)
	ch1.ToolDetailScope = func() string {
		t.Fatal("当前会话已命中详情，仍在查询跨会话缓存")
		return ""
	}
	entry := ch1.toolDetails["step-1"]
	if entry == nil {
		t.Fatal("展开后没有缓存详情")
	}
	if _, diff, pending := ch1.asyncStepDetailEntry(entry.id, entry.locale, false, false, true, entry.detailVer); pending || diff == nil {
		t.Fatal("命中的详情不应重新加载")
	}
	if added, ok := tt1.AccessNamed("line-step-1"); !ok || added.Role != ui.RoleInsertion {
		t.Fatalf("初次展开应加载完整 Diff：added=%+v ok=%v texts=%q", added, ok, tt1.Texts())
	}

	// 2. 会话 s2 同样 step-1：Scope 不同不串联
	ch2 := newStepChat("box|s2|")
	expandAndSettle(ch2)

	// 3. 未命名对话（Scope 为 ""）：只缓存在 Chat 本地，不得污染跨会话缓存
	chUnnamed := newStepChat("")
	expandAndSettle(chUnnamed)

	mu.Lock()
	beforeSwitchBack := slices.Clone(calls)
	mu.Unlock()
	if len(beforeSwitchBack) != 3 {
		t.Fatalf("期望 3 次拉取（s1、s2、unnamed），实际 %v", beforeSwitchBack)
	}

	// 4. 新建 Chat 切回 box|s1|：展开时 0 次 LoadToolDetailFull 且首帧直接立即可见！
	ch1Back := newStepChat("box|s1|")
	tt1Back := renderOneFrame(t, ch1Back, 800, 900)
	ch1Back.editOpen("step-1").Set(true)
	tt1Back.Frame()

	mu.Lock()
	afterSwitchBack := slices.Clone(calls)
	mu.Unlock()
	if len(afterSwitchBack) != len(beforeSwitchBack) {
		t.Fatalf("切回 s1 展开工具详情不应再次请求核心，新增：%v", afterSwitchBack[len(beforeSwitchBack):])
	}
	if added, ok := tt1Back.AccessNamed("line-step-1"); !ok || added.Role != ui.RoleInsertion {
		t.Fatalf("切回 s1 应首帧立即呈现缓存的 Diff：added=%+v ok=%v texts=%q", added, ok, tt1Back.Texts())
	}
}

func TestBackgroundMCPNoticeDetailVerInvalidatesToolDetailCache(t *testing.T) {
	store := NewToolDetailStore(1 << 20)
	var mu sync.Mutex
	var calls int
	var curDetail string

	makeChat := func() *Chat {
		ch := New()
		ch.ToolDetails = store
		ch.ToolDetailScope = func() string { return "srv/s-mcp" }
		ch.LoadToolDetailFull = func(stepID, locale string, full bool) (ToolDetailValue, error) {
			mu.Lock()
			calls++
			txt := curDetail
			mu.Unlock()
			return ToolDetailValue{Text: txt}, nil
		}
		return ch
	}

	curDetail = "interim queued report"
	initialStep := items.Step{
		Kind:           items.Tool,
		ID:             "mcp-1",
		Name:           "mcp__srv__run",
		Title:          "Run MCP job",
		Icon:           "terminal",
		Status:         items.ToolSuccess,
		HasDetail:      true,
		ResultInDetail: true,
		DetailVer:      "v1",
	}

	ch1 := makeChat()
	ch1.SetItems([]items.Item{{Kind: items.Work, ID: "w-mcp", Steps: []items.Step{initialStep}}})
	ch1.flag("step:mcp-1", false).Set(true)

	_ = renderOneFrame(t, ch1, 800, 900)
	ch1.detailPending.Wait()
	tt1 := renderOneFrame(t, ch1, 800, 900)
	if !tt1.HasText("interim queued report") {
		t.Fatal("expected interim report rendered")
	}
	mu.Lock()
	c1 := calls
	mu.Unlock()
	if c1 != 1 {
		t.Fatalf("expected 1 LoadToolDetailFull call, got %d", c1)
	}

	// Switching sessions with identical DetailVer="v1" serves from ToolDetailStore (cache hit).
	ch2 := makeChat()
	ch2.SetItems([]items.Item{{Kind: items.Work, ID: "w-mcp", Steps: []items.Step{initialStep}}})
	ch2.flag("step:mcp-1", false).Set(true)
	tt2 := renderOneFrame(t, ch2, 800, 900)
	ch2.detailPending.Wait()
	if !tt2.HasText("interim queued report") {
		t.Fatal("expected cached interim report on ch2")
	}
	mu.Lock()
	c2 := calls
	mu.Unlock()
	if c2 != 1 {
		t.Fatalf("expected cache hit on ch2 with same DetailVer, got calls=%d", c2)
	}

	// Updating tool detail keeps Status=ToolSuccess and ResultInDetail=true, advancing DetailVer to "v2".
	mu.Lock()
	curDetail = "final MCP completion report"
	mu.Unlock()
	updatedStep := initialStep
	updatedStep.DetailVer = "v2"

	// 1) Live update via PatchSteps on ch1 MUST re-fetch and render final report.
	if err := ch1.PatchSteps(0, items.StepPatch{
		ID:      "w-mcp",
		Updates: []items.StepPatchUpdate{{Index: 0, Step: updatedStep}},
	}); err != nil {
		t.Fatalf("PatchSteps: %v", err)
	}
	_ = renderOneFrame(t, ch1, 800, 900)
	ch1.detailPending.Wait()
	tt1After := renderOneFrame(t, ch1, 800, 900)
	if !tt1After.HasText("final MCP completion report") {
		t.Fatal("PatchSteps did not re-fetch final MCP report")
	}

	// 2) Reload / SetItems on ch2 with DetailVer="v2" serves fresh report cleanly.
	ch2.SetItems([]items.Item{{Kind: items.Work, ID: "w-mcp", Steps: []items.Step{updatedStep}}})
	_ = renderOneFrame(t, ch2, 800, 900)
	ch2.detailPending.Wait()
	tt2After := renderOneFrame(t, ch2, 800, 900)
	if !tt2After.HasText("final MCP completion report") {
		t.Fatal("SetItems did not render updated DetailVer report")
	}
}

func TestDeferredDiffRunningPreviewReFetchesAfterCompletion(t *testing.T) {
	for _, tc := range []struct {
		name      string
		runningV  string
		completeV string
		viaSet    bool
	}{
		{name: "patch_steps_with_detail_ver", runningV: "r1", completeV: "d2", viaSet: false},
		{name: "set_items_empty_detail_ver", runningV: "", completeV: "", viaSet: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			store := NewToolDetailStore(1 << 20)
			var mu sync.Mutex
			var calls int
			var curDiff *items.Diff

			ch := New()
			ch.ToolDetails = store
			ch.ToolDetailScope = func() string { return "srv/s-diff" }
			ch.LoadToolDetailFull = func(stepID, locale string, full bool) (ToolDetailValue, error) {
				mu.Lock()
				calls++
				d := curDiff
				mu.Unlock()
				return ToolDetailValue{Diff: d}, nil
			}

			mu.Lock()
			curDiff = &items.Diff{
				Path:     "big.go",
				Numbered: false,
				Added:    1,
				Hunks: []items.Hunk{{
					Lines: []items.Line{{Kind: items.Added, Text: "running preview line"}},
				}},
			}
			mu.Unlock()

			runningStep := items.Step{
				Kind:      items.Tool,
				ID:        "edit-1",
				Name:      "Edit",
				Title:     "Edit big.go",
				Path:      "big.go",
				Icon:      "edit",
				Status:    items.ToolRunning,
				DetailVer: tc.runningV,
				Diff:      &items.Diff{Path: "big.go", Deferred: true, Added: 1},
			}
			ch.SetItems([]items.Item{{Kind: items.Work, ID: "w-edit", Steps: []items.Step{runningStep}}})
			ch.flag("step:edit-1", false).Set(true)
			ch.editOpen("edit-1").Set(true)

			_ = renderOneFrame(t, ch, 800, 900)
			ch.detailPending.Wait()
			_ = renderOneFrame(t, ch, 800, 900)
			vRunning := ch.changes["edit-1"]
			if vRunning == nil || vRunning.change == nil || vRunning.change.Deferred || vRunning.change.Numbered ||
				len(vRunning.change.Hunks) != 1 || vRunning.change.Hunks[0].Lines[0].Text != "running preview line" {
				t.Fatalf("expected hydrated running preview diff in changeView, got %+v", vRunning)
			}
			// Running diff preview MUST NOT pollute cross-session ToolDetailStore.
			if store.Len() != 0 {
				t.Fatalf("running diff preview leaked into ToolDetailStore: len=%d", store.Len())
			}

			// Step finishes with final numbered diff from structuredPatch.
			mu.Lock()
			curDiff = &items.Diff{
				Path:     "big.go",
				Numbered: true,
				Added:    1,
				Hunks: []items.Hunk{{
					Lines: []items.Line{{Kind: items.Added, New: 42, Text: "final numbered line 42"}},
				}},
			}
			mu.Unlock()

			doneStep := runningStep
			doneStep.Status = items.ToolSuccess
			doneStep.DetailVer = tc.completeV
			doneStep.Diff = &items.Diff{Path: "big.go", Deferred: true, Numbered: true, Added: 1}

			if tc.viaSet {
				ch.SetItems([]items.Item{{Kind: items.Work, ID: "w-edit", Steps: []items.Step{doneStep}}})
			} else {
				if err := ch.PatchSteps(0, items.StepPatch{
					ID:      "w-edit",
					Updates: []items.StepPatchUpdate{{Index: 0, Step: doneStep}},
				}); err != nil {
					t.Fatalf("PatchSteps: %v", err)
				}
			}

			_ = renderOneFrame(t, ch, 800, 900)
			ch.detailPending.Wait()
			_ = renderOneFrame(t, ch, 800, 900)
			vDone := ch.changes["edit-1"]
			if vDone == nil || vDone.change == nil || vDone.change.Deferred || !vDone.change.Numbered ||
				len(vDone.change.Hunks) != 1 || vDone.change.Hunks[0].Lines[0].Text != "final numbered line 42" ||
				vDone.change.Hunks[0].Lines[0].New != 42 {
				t.Fatalf("expected final numbered diff after completion, got %+v", vDone)
			}
			mu.Lock()
			gotCalls := calls
			mu.Unlock()
			if gotCalls < 2 {
				t.Fatalf("expected re-fetch after running->success transition, got calls=%d", gotCalls)
			}
			if d, ok := ch.toolDetails["edit-1"].readyDiff(false, tc.completeV); !ok || d == nil || !d.Numbered {
				t.Fatalf("changeview readyDiff stale or missing final numbered diff: d=%+v ok=%v", d, ok)
			}
			if store.Len() != 1 {
				t.Fatalf("expected completed diff cached in ToolDetailStore, got len=%d", store.Len())
			}
		})
	}
}

func TestChatMarkdownImageUsesImageStore(t *testing.T) {
	png := testPNG(t, 20, 20)
	sizelessSVG := []byte(`<svg xmlns="http://www.w3.org/2000/svg"><path d="M0 0h8v8H0z"/></svg>`)
	store := NewImageStore(1 << 20)

	var mu sync.Mutex
	counts := map[string]int{}
	makeChat := func(backend string, autoRemote bool) *Chat {
		ch := New()
		ch.Images = store
		ch.ImageScope = func(im items.Image) string { return backend + "|" + im.CacheKey() }
		ch.AutoLoadRemote = func() bool { return autoRemote }
		ch.LoadMarkdownImage = func(target string) ([]byte, error) {
			mu.Lock()
			counts[backend+":"+target]++
			mu.Unlock()
			if target == "/w/sizeless.svg" {
				return sizelessSVG, nil
			}
			return png, nil
		}
		return ch
	}

	// 1. 正文、思考区与另一个共享 ImageStore 的 Chat 实例复用同一缓存键，只拉一次并保留原始数据。
	ch1 := makeChat("box1", false)
	ch2 := makeChat("box1", false)
	for i, load := range []func(string) (ui.ImageSource, error){
		ch1.answer.LoadImage,
		ch1.thinking.LoadImage,
		ch2.answer.LoadImage,
		ch2.thinking.LoadImage,
	} {
		src, err := load("/w/shared.png")
		if err != nil || isNilImageSource(src) {
			t.Fatalf("第 %d 次加载失败：src=%v err=%v", i+1, src, err)
		}
	}
	sharedKey := "box1|" + (items.Image{Kind: items.File, Path: "/w/shared.png"}).CacheKey()
	if !store.HasCompleted(sharedKey) || !bytes.Equal(store.Original(sharedKey), png) {
		t.Fatalf("Markdown 图片未写入 ImageStore 或未保留原始数据：has=%v origLen=%d", store.HasCompleted(sharedKey), len(store.Original(sharedKey)))
	}
	if store.UsedBytes() <= 0 || store.Len() != 1 {
		t.Fatalf("ImageStore 统计异常：len=%d used=%d", store.Len(), store.UsedBytes())
	}
	mu.Lock()
	sharedCalls := counts["box1:/w/shared.png"]
	mu.Unlock()
	if sharedCalls != 1 {
		t.Fatalf("正文/思考区/跨 Chat 同图应只拉取 1 次，实际 %d", sharedCalls)
	}

	// 不同作用域互相隔离，不会串用。
	chOther := makeChat("box2", false)
	if src, err := chOther.answer.LoadImage("/w/shared.png"); err != nil || isNilImageSource(src) {
		t.Fatalf("另一主机加载失败：src=%v err=%v", src, err)
	}
	mu.Lock()
	otherCalls := counts["box2:/w/shared.png"]
	mu.Unlock()
	if otherCalls != 1 || store.Len() != 2 {
		t.Fatalf("不同作用域应独立拉取：calls=%d len=%d", otherCalls, store.Len())
	}

	// 2. 并发同时请求同一 Markdown 图片时经 ImageStore 在途去重只拉一次。
	started, release := make(chan struct{}), make(chan struct{})
	var dedupCalls atomic.Int32
	var startOnce sync.Once
	chCon1 := New()
	chCon2 := New()
	for _, ch := range []*Chat{chCon1, chCon2} {
		ch.Images = store
		ch.ImageScope = func(im items.Image) string { return "box1|" + im.CacheKey() }
		ch.LoadMarkdownImage = func(string) ([]byte, error) {
			dedupCalls.Add(1)
			startOnce.Do(func() { close(started) })
			<-release
			return png, nil
		}
	}
	var wg sync.WaitGroup
	wg.Add(2)
	go func() {
		defer wg.Done()
		if src, err := chCon1.answer.LoadImage("/w/inflight.png"); err != nil || isNilImageSource(src) {
			t.Errorf("并发请求 1 失败：src=%v err=%v", src, err)
		}
	}()
	<-started
	go func() {
		defer wg.Done()
		if src, err := chCon2.thinking.LoadImage("/w/inflight.png"); err != nil || isNilImageSource(src) {
			t.Errorf("并发请求 2 失败：src=%v err=%v", src, err)
		}
	}()
	close(release)
	wg.Wait()
	if got := dedupCalls.Load(); got != 1 {
		t.Fatalf("并发同图应去重为 1 次拉取，实际 %d", got)
	}

	// 3. 关闭远端自动加载时，不调用 loader 也不进入 ImageStore。
	remoteURL := "https://example.com/blocked.png"
	remoteKey := "box1|" + (items.Image{Kind: items.Remote, URL: remoteURL}).CacheKey()
	if src, err := ch1.answer.LoadImage(remoteURL); !errors.Is(err, errNoLoader) || src != nil {
		t.Fatalf("关闭远端自动加载时应返回 errNoLoader：src=%v err=%v", src, err)
	}
	mu.Lock()
	remoteCalls := counts["box1:"+remoteURL]
	mu.Unlock()
	if remoteCalls != 0 || store.HasCompleted(remoteKey) {
		t.Fatalf("远端被拒时不应调用 loader 或写入缓存：calls=%d cached=%v", remoteCalls, store.HasCompleted(remoteKey))
	}

	// 4. ch.Images == nil 回退路径走有界 fallbackImages，正常解码位图与无尺寸 SVG。
	chNil := New()
	if chNil.fallbackImages == nil || chNil.fallbackImages.BudgetBytes() <= 0 {
		t.Fatalf("fallbackImages 应初始化为有界 ImageStore：%v", chNil.fallbackImages)
	}
	chNil.LoadMarkdownImage = func(target string) ([]byte, error) {
		if target == "/w/sizeless.svg" {
			return sizelessSVG, nil
		}
		return png, nil
	}
	if src, err := chNil.answer.LoadImage("/w/local.png"); err != nil || isNilImageSource(src) {
		t.Fatalf("无 ImageStore 回退解码位图失败：src=%v err=%v", src, err)
	}
	if src, err := chNil.thinking.LoadImage("/w/sizeless.svg"); err != nil || isNilImageSource(src) {
		t.Fatalf("无 ImageStore 回退解码无尺寸 SVG 失败：src=%v err=%v", src, err)
	}
}

func TestImageStoreSizelessSVGDoesNotPolluteChatEntry(t *testing.T) {
	sizelessSVG := []byte(`<svg xmlns="http://www.w3.org/2000/svg" width="0" height="0"><path d="M0 0h8v8H0z"/></svg>`)
	store := NewImageStore(1 << 20)
	key := "box1|file:/w/sizeless.svg"
	var calls atomic.Int32
	fetch := func() ([]byte, error) {
		calls.Add(1)
		return sizelessSVG, nil
	}

	// 1. 首次经 store.Load 加载无尺寸 SVG，应返回可用 *ui.SVG 且进入 LRU 缓存。
	src1, err := store.Load(key, fetch)
	if err != nil {
		t.Fatalf("store.Load 无尺寸 SVG 失败：%v", err)
	}
	svg1, ok := src1.(*ui.SVG)
	if !ok || svg1 == nil {
		t.Fatalf("store.Load 应返回非空 *ui.SVG，实际 %T %v", src1, src1)
	}
	if !store.HasCompleted(key) || store.UsedBytes() <= 0 || store.Len() != 1 {
		t.Fatalf("无尺寸 SVG 应正常入缓存：has=%v len=%d used=%d", store.HasCompleted(key), store.Len(), store.UsedBytes())
	}

	// 2. 同一共享条目的 e.source() 必须保持 src == nil && complexSVG == true，不得被覆写为 0×0 非空图。
	e, _, hit := store.acquire(key)
	if !hit || e == nil {
		t.Fatalf("store.acquire 未命中已缓存的无尺寸 SVG：hit=%v entry=%v", hit, e)
	}
	entrySrc, complexSVG, done, entryErr := e.source()
	if !done || !isNilImageSource(entrySrc) || !complexSVG || entryErr == nil {
		t.Fatalf("共享条目被污染：src=%v complexSVG=%v done=%v err=%v", entrySrc, complexSVG, done, entryErr)
	}

	// 3. 再次经 store.Load 读取应直接命中缓存，不重复 fetch，仍返回可用 *ui.SVG。
	src2, err := store.Load(key, fetch)
	if err != nil {
		t.Fatalf("二次 store.Load 无尺寸 SVG 失败：%v", err)
	}
	if svg2, ok := src2.(*ui.SVG); !ok || svg2 == nil {
		t.Fatalf("二次 store.Load 应返回非空 *ui.SVG，实际 %T %v", src2, src2)
	}
	if got := calls.Load(); got != 1 {
		t.Fatalf("无尺寸 SVG 应命中缓存不重拉：calls=%d want=1", got)
	}
}

func TestToolDetailStoreFullKeyIsolationAndByteBudget(t *testing.T) {
	// 1. 默认预算为 16 MiB，Full=false 与 Full=true 键严格隔离不互相污染。
	defStore := NewToolDetailStore(0)
	if got := defStore.BudgetBytes(); got != 16<<20 {
		t.Fatalf("默认预算 = %d，期望 %d (16 MiB)", got, 16<<20)
	}

	previewKey := ToolDetailKey{Scope: "h|s1|", StepID: "st-read", Locale: "zh-CN", ResultInDetail: true, DetailVer: "v1", Full: false}
	fullKey := ToolDetailKey{Scope: "h|s1|", StepID: "st-read", Locale: "zh-CN", ResultInDetail: true, DetailVer: "v1", Full: true}

	if !defStore.PutDetail(previewKey, ToolDetailValue{Text: "preview-6k", Head: "head-l2", Truncated: true}) {
		t.Fatal("写入 L2 预览失败")
	}
	if _, ok := defStore.Get(fullKey); ok {
		t.Fatal("Full=false 缓存不应命中 Full=true 查询（L2 污染了 L3）")
	}

	fullBody := strings.Repeat("A", 200<<10) // 200 KiB
	if !defStore.PutDetail(fullKey, ToolDetailValue{
		Text:       fullBody,
		Head:       "head-l3",
		Truncated:  true,
		TotalLines: 3200,
		TotalBytes: 310 << 10,
	}) {
		t.Fatal("写入 L3 全量详情失败")
	}
	if defStore.Len() != 2 {
		t.Fatalf("期望 L2 与 L3 各自独立占槽，实际 Len=%d", defStore.Len())
	}
	if used := defStore.UsedBytes(); used < int64(len(fullBody)) {
		t.Fatalf("UsedBytes 未计入 L3 全量正文：used=%d body=%d", used, len(fullBody))
	}

	gotPreview, ok := defStore.Get(previewKey)
	if !ok || gotPreview.Text != "preview-6k" || gotPreview.Head != "head-l2" {
		t.Fatalf("L2 缓存被 L3 污染：ok=%v got=%+v", ok, gotPreview)
	}
	gotFull, ok := defStore.Get(fullKey)
	if !ok || len(gotFull.Text) != len(fullBody) || gotFull.Head != "head-l3" || !gotFull.Truncated || gotFull.TotalLines != 3200 || gotFull.TotalBytes != 310<<10 {
		t.Fatalf("L3 全量缓存字段不完整：ok=%v len=%d meta=%+v", ok, len(gotFull.Text), gotFull)
	}

	// 2. 小预算下，大体积 Full=true 条目按字节准确计费并触发 LRU 淘汰。
	small := NewToolDetailStore(1024)
	kA := ToolDetailKey{Scope: "h|s1|", StepID: "a", Locale: "zh-CN", Full: true}
	kB := ToolDetailKey{Scope: "h|s1|", StepID: "b", Locale: "zh-CN", Full: true}
	kC := ToolDetailKey{Scope: "h|s1|", StepID: "c", Locale: "zh-CN", Full: true}
	if !small.PutDetail(kA, ToolDetailValue{Text: strings.Repeat("a", 300), Head: strings.Repeat("h", 50)}) {
		t.Fatal("写入 kA 失败")
	}
	if !small.PutDetail(kB, ToolDetailValue{Text: strings.Repeat("b", 300), Head: strings.Repeat("h", 50)}) {
		t.Fatal("写入 kB 失败")
	}
	if !small.PutDetail(kC, ToolDetailValue{Text: strings.Repeat("c", 300), Head: strings.Repeat("h", 50)}) {
		t.Fatal("写入 kC 失败")
	}
	if _, ok := small.Get(kA); ok {
		t.Fatal("超预算后最久未用的 Full=true 条目 kA 应被 LRU 淘汰")
	}
	if small.UsedBytes() > 1024 {
		t.Fatalf("淘汰后仍超过预算：used=%d", small.UsedBytes())
	}

	// 3. Chat L2 展开经 LoadToolDetailFull 时显式传 full=false，仅写入 Full=false 槽。
	store := NewToolDetailStore(1 << 20)
	var mu sync.Mutex
	var seenFull []bool
	var seenLocale string
	ch := New()
	ch.ToolDetails = store
	ch.ToolDetailScope = func() string { return "box|s-full|" }
	ch.LoadToolDetailFull = func(stepID, locale string, full bool) (ToolDetailValue, error) {
		mu.Lock()
		seenFull = append(seenFull, full)
		seenLocale = locale
		mu.Unlock()
		return ToolDetailValue{
			Text:   "1→hello world",
			Result: "hello world",
			FileActivityView: &items.FileActivityView{
				Kind:      items.FileActivityRead,
				ReadLines: []items.FileActivityReadLine{{Num: 1, Text: "hello world"}},
			},
			Truncated: false,
		}, nil
	}
	ch.SetItems(decodeItems(t, `[{"kind":"work","id":"wk-r","steps":[
		{"kind":"tool","id":"read-1","name":"Read","title":"读 main.go","icon":"code","path":"/w/main.go","status":"success","has_detail":true,"result_in_detail":true,"detail_ver":"v1","file_activity":{"kind":"read","start_line":1,"end_line":1,"total_lines":1}}
	]}]`))
	ch.flag("step:read-1", false).Set(true)
	_ = renderOneFrame(t, ch, 800, 900)
	ch.detailPending.Wait()
	tt := renderOneFrame(t, ch, 800, 900)
	if !tt.HasText("hello world") {
		t.Fatalf("L2 预览未渲染正文：%q", tt.Texts())
	}
	mu.Lock()
	gotFlags := slices.Clone(seenFull)
	gotLocale := seenLocale
	mu.Unlock()
	if len(gotFlags) != 1 || gotFlags[0] != false {
		t.Fatalf("L2 应仅以 full=false 请求详情，实际：%v", gotFlags)
	}
	l2Key := ToolDetailKey{Scope: "box|s-full|", StepID: "read-1", Locale: gotLocale, ResultInDetail: true, DetailVer: "v1", Full: false}
	l3Key := l2Key
	l3Key.Full = true
	if _, ok := store.Get(l2Key); !ok {
		t.Fatalf("L2 详情应写入 Full=false 缓存槽 (locale=%q)", gotLocale)
	}
	if _, ok := store.Get(l3Key); ok {
		t.Fatal("L2 详情不应写入 Full=true 缓存槽")
	}
}

func TestToolDetailStoreFileActivityViewCloneAndBudget(t *testing.T) {
	store := NewToolDetailStore(1 << 20)
	key := ToolDetailKey{Scope: "h|s-fa|", StepID: "st-fa", Locale: "zh-CN", ResultInDetail: true, Full: true}
	orig := ToolDetailValue{
		Head:   `{"path":"/w/a.go"}`,
		Result: "line-1\nline-2",
		FileActivityView: &items.FileActivityView{
			Kind:        items.FileActivityRead,
			ReadLines:   []items.FileActivityReadLine{{Num: 1, Text: "line-1"}},
			GrepEntries: []items.FileActivityGrepEntry{{Path: "a.go", Line: 1, Text: "hit"}},
			GlobPaths:   []string{"a.go"},
			DirEntries:  []items.FileActivityDirEntry{{Name: "src", IsDir: true}},
			StatFields:  []items.FileActivityStatField{{Key: "Size", Value: "42"}},
		},
	}
	if !store.PutDetail(key, orig) {
		t.Fatal("写入含 FileActivityView 的详情失败")
	}
	wantBytes := int64(128) + int64(len(orig.Head)) + int64(len(orig.Result)) + int64(orig.FileActivityView.EstimateBytes())
	if store.UsedBytes() != wantBytes {
		t.Fatalf("UsedBytes = %d, want %d", store.UsedBytes(), wantBytes)
	}

	// 修改原对象与 Get 返回对象均不得污染缓存内部副本。
	orig.FileActivityView.ReadLines[0].Text = "mutated-orig"
	orig.FileActivityView.GlobPaths[0] = "mutated-orig"
	got, ok := store.Get(key)
	if !ok || got.FileActivityView == nil || got.Result != "line-1\nline-2" {
		t.Fatalf("Get 返回异常：ok=%v got=%+v", ok, got)
	}
	if got.FileActivityView.ReadLines[0].Text != "line-1" || got.FileActivityView.GlobPaths[0] != "a.go" {
		t.Fatalf("PutDetail 未深拷贝 FileActivityView：%#v", got.FileActivityView)
	}
	got.FileActivityView.ReadLines[0].Text = "mutated-get"
	got.FileActivityView.GrepEntries[0].Path = "mutated-get"
	got.FileActivityView.DirEntries[0].Name = "mutated-get"
	got.FileActivityView.StatFields[0].Value = "mutated-get"
	gotAgain, _ := store.Get(key)
	if gotAgain.FileActivityView.ReadLines[0].Text != "line-1" ||
		gotAgain.FileActivityView.GrepEntries[0].Path != "a.go" ||
		gotAgain.FileActivityView.DirEntries[0].Name != "src" ||
		gotAgain.FileActivityView.StatFields[0].Value != "42" {
		t.Fatalf("Get 返回的 FileActivityView 未深拷贝隔离：%#v", gotAgain.FileActivityView)
	}

	// 超大 Result + FileActivityView 计入字节预算，超预算不入池。
	small := NewToolDetailStore(500)
	if small.PutDetail(key, ToolDetailValue{
		Result: strings.Repeat("r", 300),
		FileActivityView: &items.FileActivityView{
			Kind:      items.FileActivityGlob,
			GlobPaths: []string{strings.Repeat("p", 200)},
		},
	}) {
		t.Fatal("Result + FileActivityView 超预算时不应写入缓存")
	}
}

func TestDegradedToolDetailEntryIsRetryableAndNotCached(t *testing.T) {
	store := NewToolDetailStore(1 << 20)
	now := time.Unix(1_700_000_000, 0)
	var mu sync.Mutex
	var calls int
	var degraded atomic.Bool
	degraded.Store(true)

	ch := New()
	ch.ToolDetails = store
	ch.ToolDetailScope = func() string { return "srv/s-deg" }
	ch.Now = func() time.Time { return now }
	ch.LoadToolDetailFull = func(stepID, locale string, full bool) (ToolDetailValue, error) {
		mu.Lock()
		calls++
		mu.Unlock()
		if degraded.Load() {
			return ToolDetailValue{Text: `{"path":"/tmp/x"}`, Degraded: true}, nil
		}
		return ToolDetailValue{Text: "fresh-core-body", Result: "fresh-core-body"}, nil
	}

	var got ToolDetailValue
	var pending bool
	tick := ui.NewSignal(uint64(0))
	tt := tester.New(t, func() {
		ui.Dynamic(func() {
			tick.Get()
			got, pending = ch.asyncStepDetailValue("st-deg", "zh-CN", false, true, false, "v1")
		})
	}, 200, 100)
	tt.Frame()
	ch.detailPending.Wait()
	tester.Refresh(tt)

	key := ToolDetailKey{Scope: "srv/s-deg", StepID: "st-deg", Locale: "zh-CN", ResultInDetail: true, DetailVer: "v1", Full: false}
	if _, ok := store.Get(key); ok {
		t.Fatal("Degraded=true 不应写入 ToolDetailStore")
	}
	if !got.Degraded || pending {
		t.Fatalf("退避期内应返回降级结果且不再 pending：got=%+v pending=%v", got, pending)
	}
	if entry := ch.toolDetails["st-deg"]; entry == nil || !entry.staleWhenUpdated() {
		t.Fatalf("Degraded=true 的 DetailEntry 应标记为 staleWhenUpdated/可重试：entry=%+v", entry)
	}
	mu.Lock()
	c1 := calls
	mu.Unlock()
	if c1 != 1 {
		t.Fatalf("退避期内不应重复发起 RPC，期望 1 次，实际 %d", c1)
	}

	// 会话打开并越过重试退避时间后，重新渲染应拉取新鲜核心详情并写入缓存。
	degraded.Store(false)
	now = now.Add(toolDetailRetryDelay + time.Second)
	tester.Update(tt, func() { tick.Update(func(v uint64) uint64 { return v + 1 }) })
	ch.detailPending.Wait()
	tester.Refresh(tt)

	if got.Degraded || got.Result != "fresh-core-body" {
		t.Fatalf("重试后应拿到新鲜核心详情：got=%+v", got)
	}
	if cached, ok := store.Get(key); !ok || cached.Result != "fresh-core-body" {
		t.Fatalf("新鲜核心详情应写入 ToolDetailStore：ok=%v cached=%+v", ok, cached)
	}
}
