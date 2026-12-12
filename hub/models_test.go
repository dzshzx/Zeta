package hub

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/dzshzx/Zeta/helper/coreapi"
	"github.com/dzshzx/Zeta/helper/sessionproto"
	"github.com/dzshzx/Zeta/hub/accounts"
	"github.com/dzshzx/Zeta/hub/chat"
	"github.com/dzshzx/Zeta/hub/hubtest"
	"github.com/dzshzx/Zeta/hub/settings"
)

// modelsFixture：这台的对话连接上，conv.prepare 由 prepared 推来要推的（拿到这次的对话名），别的方法照常答空；记下发来的方法。
func modelsFixture(t *testing.T, prepared func(conv string) string) (*chatFixture, *[]string) {
	t.Helper()
	f := newChatFixture(t)
	var methods []string
	r := f.hub.Remote(f.id)
	if r == nil {
		t.Fatal("没有这台")
	}
	f.link().OnCall(func(c hubtest.Call) (json.RawMessage, error) {
		methods = append(methods, c.Method)
		switch c.Method {
		case "conv.open":
			pushAll(f.link(), hubtest.Recorded("open", c.Conv()))
		case "conv.prepare":
			f.link().Push(prepared(c.Conv()))
		}
		return nil, nil
	})
	return f, &methods
}

// 要到清单：在默认工作目录上开对话，不带会话号；之后结束进程、放开对话，连接上不再留着它。
func TestRemoteModels(t *testing.T) {
	f, methods := modelsFixture(t, func(conv string) string {
		return `{"type":"conv.state","conv":"` + conv + `","models":[{"value":"opus","resolvedModel":"claude-opus-5-5"}]}`
	})
	models, err := f.hub.Remote(f.id).ModelsFor(context.Background(), "/home/box/web", "")
	if err != nil || len(models) != 1 || models[0].ResolvedModel != "claude-opus-5-5" {
		t.Fatalf("清单：%+v %v", models, err)
	}
	if want := []string{"conv.open", "conv.prepare", "conv.end", "conv.close"}; !slices.Equal(*methods, want) {
		t.Fatalf("发的：%q，要 %q", *methods, want)
	}
	for _, c := range f.link().Took() {
		if c.Method == "conv.open" && (c.Str("cwd") != "/home/box/web" || c.Str("session") != "") {
			t.Errorf("conv.open：%s", c.JSON())
		}
	}
	if n := len(f.hub.chatConn(f.id).client.Conversations()); n != 0 {
		t.Fatalf("连接上还留着 %d 个对话", n)
	}
}

// 假连接对 conv.prepare 什么都不推时自己补一条「启动失败」（hubtest.ChatLink.Call），要清单的立刻拿到原因：界面测试打开设备页
// 都靠它不去等 modelsTimeout（一分钟）。这条补的提示和 Models 认的对不上时，每个打开设备页的界面测试都白等一分钟，所以在这里
// 用几秒的时限固定：到期的话报的是 context.DeadlineExceeded，不是启动失败。
func TestFakeLinkAnswersModelsWithStartFailure(t *testing.T) {
	f := newChatFixture(t)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_, err := f.hub.Remote(f.id).ModelsFor(ctx, "/home/box", "")
	if err == nil || !strings.HasPrefix(err.Error(), "启动失败：") {
		t.Fatalf("假连接没让 Models 立刻拿到启动失败的原因：%v", err)
	}
}

// 起不来时核心在条目里加「启动失败」：不等到超时，把它当原因交回去，照样放开对话。
func TestRemoteModelsStartFailure(t *testing.T) {
	f, methods := modelsFixture(t, func(conv string) string {
		return `{"type":"conv.items","conv":"` + conv + `","full":true,"items":[{"kind":"notice","id":"n1","text":"启动失败：没有 claude","code":"noticeStartFailed","args":{"reason":"没有 claude"}}]}`
	})
	_, err := f.hub.Remote(f.id).ModelsFor(context.Background(), "/home/box", "")
	if err == nil || err.Error() != "启动失败：没有 claude" {
		t.Fatalf("原因：%v", err)
	}
	if !slices.Contains(*methods, "conv.close") {
		t.Fatalf("没放开对话：%q", *methods)
	}

	// 一直不报：到期返回 ctx 的错误
	f2, _ := modelsFixture(t, func(conv string) string { return `{"type":"conv.state","conv":"` + conv + `","busy":false}` })
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := f2.hub.Remote(f2.id).ModelsFor(ctx, "/home/box", ""); !errors.Is(err, context.Canceled) {
		t.Fatalf("到期：%v", err)
	}
}

func newModelCacheHub(t *testing.T, run, post func(func())) (*Hub, *hubtest.Devices) {
	t.Helper()
	s, err := settings.Load(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	d := hubtest.NewDevices()
	d.OnChat = func(l *hubtest.ChatLink) { l.Connect() }
	h := New(s, testPorts(d), run, post)
	h.Start()
	return h, d
}

// 切换中转或编辑中转后 ModelRevision 递增，必须重建 ModelSource；晚到的旧回包只能落到旧对象，不能污染当前来源或别的设备。
func TestModelSourceLateCatalogCannotReplaceCurrent(t *testing.T) {
	var apply []func()
	deferPost := false
	h, d := newModelCacheHub(t, func(fn func()) { fn() }, func(fn func()) {
		if deferPost {
			apply = append(apply, fn)
			return
		}
		fn()
	})
	x, err := h.AddHost("box", "", d.Found("box"))
	if err != nil {
		t.Fatal(err)
	}
	y, err := h.AddHost("lab", "", d.Found("lab"))
	if err != nil {
		t.Fatal(err)
	}
	r := h.Remote(x.ID)
	otherRemote := h.Remote(y.ID)
	catalog := `{"relay":"before"}`
	d.Chat(x.ID).OnCall(func(c hubtest.Call) (json.RawMessage, error) {
		switch c.Method {
		case "config.models.read":
			return json.RawMessage(catalog), nil
		case "accounts.list":
			return json.RawMessage(`{}`), nil
		case "accounts.switch":
			catalog = `{"relay":"after"}`
		case "accounts.relay_save":
			catalog = `{"relay":"after","models":[{"id":"new-id"}]}`
		}
		return nil, nil
	})
	d.Chat(y.ID).OnCall(func(hubtest.Call) (json.RawMessage, error) {
		return json.RawMessage(`{"relay":"other"}`), nil
	})

	deferPost = true
	old := h.ModelSourceFor(x.ID, "", r, false)
	other := h.ModelSourceFor(y.ID, "", otherRemote, false)
	deferPost = false
	r.AccountsFor("").SwitchRelay(coreapi.Relay{Name: "after"})
	deferPost = true
	switched := h.ModelSourceFor(x.ID, "", r, false)
	deferPost = false
	r.AccountsFor("").SaveRelay(accounts.EditRelayDraftFor("", coreapi.Relay{Name: "after", BaseURL: "https://example.com"}), nil)
	deferPost = true
	current := h.ModelSourceFor(x.ID, "", r, false)

	if len(apply) != 4 {
		t.Fatalf("切换和编辑应该各启动一次新请求，两台设备共四个回包，拿到 %d 个", len(apply))
	}
	for i := len(apply) - 1; i >= 0; i-- {
		apply[i]()
	}
	if old.Catalog().Relay != "before" || switched.Catalog().Relay != "after" {
		t.Fatalf("测试没有收到新旧中转的回包：old=%+v switched=%+v", old.Catalog(), switched.Catalog())
	}
	if got := h.ModelSourceFor(y.ID, "", otherRemote, false); got != other || got.Catalog().Relay != "other" {
		t.Fatal("另一台设备的中转回包被覆盖")
	}
	if got := h.ModelSourceFor(x.ID, "", r, false); got != current || len(got.Catalog().Models) != 1 || got.Catalog().Models[0].ID != "new-id" {
		t.Fatalf("过时的中转回包污染了当前模型清单：%+v", got.Catalog())
	}
}

// RPC 失败时不能当成已就绪；常规刷新在重试间隔内不重复请求，reopen 或到期后重试。
func TestModelSourceFailedCatalogRetriesOnReopenAndRetryTTL(t *testing.T) {
	syncFn := func(fn func()) { fn() }
	h, d := newModelCacheHub(t, syncFn, syncFn)
	clock := time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)
	h.Now = func() time.Time { return clock }
	x, err := h.AddHost("box", "", d.Found("box"))
	if err != nil {
		t.Fatal(err)
	}
	r := h.Remote(x.ID)
	calls := 0
	d.Chat(x.ID).OnCall(func(c hubtest.Call) (json.RawMessage, error) {
		if c.Method != "config.models.read" {
			t.Errorf("意外调用：%s", c.Method)
			return nil, nil
		}
		calls++
		if calls <= 2 {
			return nil, errors.New("temporary")
		}
		return json.RawMessage(`{"relay":"gw"}`), nil
	})

	if s := h.ModelSourceFor(x.ID, "", r, false); s.Ready() {
		t.Fatal("RPC 失败时不能标为就绪")
	}
	if s := h.ModelSourceFor(x.ID, "", r, false); s.Ready() || calls != 1 {
		t.Fatalf("重试间隔内不应重复请求：ready=%v calls=%d", s.Ready(), calls)
	}
	// 到 ModelsRetry 后自动重试
	clock = clock.Add(ModelsRetry)
	if s := h.ModelSourceFor(x.ID, "", r, false); s.Ready() || calls != 2 {
		t.Fatalf("到期后应重试一次：ready=%v calls=%d", s.Ready(), calls)
	}
	// reopen 立即重试
	if s := h.ModelSourceFor(x.ID, "", r, true); !s.Ready() || s.Catalog().Relay != "gw" || calls != 3 {
		t.Fatalf("重开时应重试读取模型来源：ready=%v relay=%q calls=%d", s.Ready(), s.Catalog().Relay, calls)
	}
}

// 模型目录到期后原地更新（不换 ModelSource 指针）；中转切回订阅时换新 ModelHarness 防止旧对话清单回写；
// 订阅原地续期时保留同一 ModelHarness。
func TestModelSourceExpiresInPlaceAndHarnessTokenIsolation(t *testing.T) {
	syncFn := func(fn func()) { fn() }
	h, d := newModelCacheHub(t, syncFn, syncFn)
	clock := time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)
	h.Now = func() time.Time { return clock }
	x, err := h.AddHost("box", "", d.Found("box"))
	if err != nil {
		t.Fatal(err)
	}
	r := h.Remote(x.ID)
	calls := 0
	relayOn := true
	d.Chat(x.ID).OnCall(func(hubtest.Call) (json.RawMessage, error) {
		calls++
		if relayOn {
			return json.RawMessage(fmt.Sprintf(`{"relay":"gw","models":[{"id":"model-%d"}]}`, calls)), nil
		}
		return json.RawMessage(`{"relay":"","models":[]}`), nil
	})

	first := h.ModelSourceFor(x.ID, "", r, false)
	var oldConvToken *ModelHarness
	first.ObserveConversation(&oldConvToken, "", []chat.ModelOption{{Value: "stale"}})
	if len(first.HarnessModels()) != 0 {
		t.Fatalf("中转生效时不应采纳对话自报清单：%+v", first.HarnessModels())
	}

	clock = clock.Add(ModelsTTL - time.Nanosecond)
	if got := h.ModelSourceFor(x.ID, "", r, false); got != first || calls != 1 {
		t.Fatalf("未过期不应重查：same=%v calls=%d", got == first, calls)
	}

	clock = clock.Add(time.Nanosecond)
	second := h.ModelSourceFor(x.ID, "", r, false)
	if second != first || calls != 2 || len(second.Catalog().Models) != 1 || second.Catalog().Models[0].ID != "model-2" {
		t.Fatalf("到期应原地更新：same=%v calls=%d catalog=%+v", second == first, calls, second.Catalog())
	}

	// 从中转回到订阅（reopen=true 触发重读）：换新 ModelHarness，旧对话 token 不能写入
	relayOn = false
	third := h.ModelSourceFor(x.ID, "", r, true)
	if third != first || third.Catalog().Relay != "" {
		t.Fatalf("回到订阅应原地更新：same=%v catalog=%+v", third == first, third.Catalog())
	}
	third.ObserveConversation(&oldConvToken, "", []chat.ModelOption{{Value: "stale"}})
	if len(third.HarnessModels()) != 0 {
		t.Fatalf("切过中转后旧对话清单不应写回：%+v", third.HarnessModels())
	}

	// 新对话绑定当前订阅来源的 ModelHarness；订阅到期重查后仍保持同一实例
	var newConvToken *ModelHarness
	third.ObserveConversation(&newConvToken, "", nil)
	clock = clock.Add(ModelsTTL)
	fourth := h.ModelSourceFor(x.ID, "", r, false)
	if fourth != third || calls != 4 {
		t.Fatalf("订阅到期重查应原地更新：same=%v calls=%d", fourth == third, calls)
	}
	fourth.ObserveConversation(&newConvToken, "", []chat.ModelOption{{Value: "opus", ResolvedModel: "claude-opus-5-5"}})
	if got := fourth.HarnessModels(); len(got) != 1 || got[0].Value != "opus" {
		t.Fatalf("订阅原地重查后应仍接受活跃对话的清单：%+v", got)
	}
}

// 工具描述声明目录即工具清单（caps.catalog_models）且无中转时，设备清单以目录为准，之前有过的清单也换成目录的（relay 写 empty 表示目录为空，保留已有清单）；
// 中转与其他工具不动。
func TestModelSourceCatalogStandsInForHarnessModels(t *testing.T) {
	reported := []chat.ModelOption{{Value: "gemini-4-flash", DisplayName: "Gemini 4 Flash"}}
	for _, c := range []struct {
		tool, relay string
		had         []chat.ModelOption
		want        []string
	}{
		{sessionproto.HarnessAgy, "", nil, []string{"gemini-4-neon"}},
		{sessionproto.HarnessAgy, "r", nil, nil},
		{sessionproto.HarnessAgy, "", reported, []string{"gemini-4-neon"}},
		{sessionproto.HarnessAgy, "empty", reported, []string{"gemini-4-flash"}},
		{sessionproto.HarnessClaude, "", nil, nil},
	} {
		s := &ModelSource{tool: c.tool, harness: &ModelHarness{list: c.had}}
		catalog := coreapi.ModelCatalog{Relay: c.relay, Models: []coreapi.RelayModel{{ID: "gemini-4-neon", DisplayName: "Gemini 4 Neon"}}}
		if c.relay == "empty" {
			catalog = coreapi.ModelCatalog{}
		}
		s.setCatalog(catalog, nil, time.Now())
		var got []string
		for _, m := range s.HarnessModels() {
			got = append(got, m.Value)
		}
		if !slices.Equal(got, c.want) {
			t.Errorf("%s relay=%q had=%v: got %v, want %v", c.tool, c.relay, c.had, got, c.want)
		}
	}

	// 中转模型下拉保留原 ID 与显示名
	s := &ModelSource{tool: sessionproto.HarnessClaude, harness: &ModelHarness{}}
	s.setCatalog(coreapi.ModelCatalog{Relay: "r", Models: []coreapi.RelayModel{
		{ID: "gpt-x", DisplayName: "GPT X"}, {ID: "claude-opus-5-5", DisplayName: "Opus"},
	}}, nil, time.Now())
	var got []string
	for _, m := range s.BuildChoices() {
		got = append(got, m.Value+"/"+m.ID+"/"+m.Label)
	}
	if want := []string{"gpt-x/gpt-x/GPT X", "claude-opus-5-5/claude-opus-5-5/Opus"}; !slices.Equal(got, want) {
		t.Fatalf("BuildChoices = %v, want %v", got, want)
	}
}

// ForgetModels 丢掉指定设备下所有工具的模型缓存，不动别的设备；SetDefaultModel 只在连接与版本匹配且值变化时更新并递增 Gen；
// ModelLists 按对话清单→缓存工具清单→目录清单顺序返回且不触发网络请求。
func TestModelSourceForgetSetDefaultAndModelLists(t *testing.T) {
	syncFn := func(fn func()) { fn() }
	h, d := newModelCacheHub(t, syncFn, syncFn)
	x, err := h.AddHost("box", "", d.Found("box"))
	if err != nil {
		t.Fatal(err)
	}
	y, err := h.AddHost("lab", "", d.Found("lab"))
	if err != nil {
		t.Fatal(err)
	}
	rx, ry := h.Remote(x.ID), h.Remote(y.ID)
	d.Chat(x.ID).OnCall(func(c hubtest.Call) (json.RawMessage, error) {
		if c.Method == "config.models.read" {
			return json.RawMessage(`{"relay":"gw","model":"m1","models":[{"id":"m1","displayName":"Model One"}]}`), nil
		}
		return nil, nil
	})
	d.Chat(y.ID).OnCall(func(c hubtest.Call) (json.RawMessage, error) {
		if c.Method == "config.models.read" {
			return json.RawMessage(`{"relay":"","model":"","models":[]}`), nil
		}
		return nil, nil
	})

	sxClaude := h.ModelSourceFor(x.ID, sessionproto.HarnessClaude, rx, false)
	h.ModelSourceFor(x.ID, sessionproto.HarnessAgy, rx, false)
	syClaude := h.ModelSourceFor(y.ID, sessionproto.HarnessClaude, ry, false)

	genBefore := sxClaude.Gen()
	h.SetDefaultModel(x.ID, sessionproto.HarnessClaude, rx, "m1")
	if sxClaude.Gen() != genBefore {
		t.Fatal("默认值未变不应递增 Gen")
	}
	h.SetDefaultModel(x.ID, sessionproto.HarnessClaude, rx, "m2")
	if sxClaude.Catalog().Model != "m2" || sxClaude.Gen() != genBefore+1 {
		t.Fatalf("SetDefaultModel 未更新：model=%q gen=%d", sxClaude.Catalog().Model, sxClaude.Gen())
	}
	// 用错 Remote 不生效
	h.SetDefaultModel(x.ID, sessionproto.HarnessClaude, ry, "m3")
	if sxClaude.Catalog().Model != "m2" {
		t.Fatal("不匹配的 Remote 不应修改默认模型")
	}

	// ModelLists 不触发 RPC，按优先级拼出清单
	lists := h.ModelLists(x.ID, sessionproto.HarnessClaude, []chat.ModelOption{{Value: "conv-m", DisplayName: "Conv M"}})
	if len(lists) != 2 || lists[0][0].Value != "conv-m" || lists[1][0].Value != "m1" {
		t.Fatalf("ModelLists = %+v", lists)
	}

	h.ForgetModels(x.ID)
	if h.CachedModelSource(x.ID, sessionproto.HarnessClaude) != nil || h.CachedModelSource(x.ID, sessionproto.HarnessAgy) != nil {
		t.Fatal("ForgetModels 应清掉该设备全部工具缓存")
	}
	if h.CachedModelSource(y.ID, sessionproto.HarnessClaude) != syClaude {
		t.Fatal("ForgetModels 不应影响别的设备")
	}
}

// Probe 通过临时 conv.prepare 探测工具模型清单，同时并发调用去重共用同一完成通道，探测成功后更新 HarnessModels 与 Gen。
func TestModelSourceProbeDeduplicatesAndUpdatesHarness(t *testing.T) {
	// 用独立主循环 goroutine 模拟真实并发调度（同 mobile.Core / 桌面窗口）
	loop := hubtest.NewLoop(t)
	do := loop.Do
	h, d := newModelCacheHub(t, func(fn func()) { go fn() }, loop.Post)

	var xID string
	var r *Remote
	do(func() {
		x, err := h.AddHost("box", "", d.Found("box"))
		if err != nil {
			t.Fatal(err)
		}
		xID = x.ID
		r = h.Remote(xID)
	})

	prepareGate := make(chan struct{})
	var prepareCalls atomic.Int32
	d.Chat(xID).OnCall(func(c hubtest.Call) (json.RawMessage, error) {
		switch c.Method {
		case "config.models.read":
			return json.RawMessage(`{"relay":"","model":"","models":[]}`), nil
		case "conv.open":
			pushAll(d.Chat(xID), hubtest.Recorded("open", c.Conv()))
		case "conv.prepare":
			prepareCalls.Add(1)
			<-prepareGate
			d.Chat(xID).Push(`{"type":"conv.state","conv":"` + c.Conv() + `","models":[{"value":"opus","resolvedModel":"claude-opus-5-5"}]}`)
		}
		return nil, nil
	})

	// 先并发拉取模型目录并等待 CatalogDone
	var wg sync.WaitGroup
	var s *ModelSource
	var catWait <-chan struct{}
	do(func() {
		s = h.ModelSourceFor(xID, sessionproto.HarnessClaude, r, true)
		catWait = s.CatalogDone()
	})
	if catWait != nil {
		<-catWait
	}

	// 连续两次 Probe 复用同一个在途探测通道
	var w1, w2 <-chan struct{}
	do(func() {
		w1 = s.Probe("/home/box")
		w2 = s.Probe("/home/box")
	})
	if w1 == nil || w1 != w2 {
		t.Fatalf("并发 Probe 应共用同一完成通道：w1=%v w2=%v", w1, w2)
	}
	// 同时多个阻塞调用方等待探测结束
	for range 4 {
		wg.Go(func() { <-w1 })
	}
	close(prepareGate)
	wg.Wait()

	var got []chat.ModelOption
	var probing bool
	var probeAgain <-chan struct{}
	do(func() {
		got = s.HarnessModels()
		probing = s.Probing()
		probeAgain = s.Probe("/home/box")
	})
	if probing || len(got) != 1 || got[0].Value != "opus" {
		t.Fatalf("探测完成后状态不对：probing=%v models=%+v", probing, got)
	}
	if probeAgain != nil {
		t.Fatal("已有工具模型清单后不应再次探测")
	}
	if n := prepareCalls.Load(); n != 1 {
		t.Fatalf("conv.prepare 应只调用一次，实际 %d 次", n)
	}
}

func TestModelSourceSetHarnessDetectsSupportsEffortChange(t *testing.T) {
	h, d := newModelCacheHub(t, func(fn func()) { fn() }, func(fn func()) { fn() })
	x, err := h.AddHost("dev", "", d.Found("dev"))
	if err != nil {
		t.Fatal(err)
	}
	r := h.Remote(x.ID)
	d.Chat(x.ID).OnCall(func(c hubtest.Call) (json.RawMessage, error) {
		if c.Method == "config.models.read" {
			return json.RawMessage(`{"relay":""}`), nil
		}
		return nil, nil
	})
	s := h.ModelSourceFor(x.ID, sessionproto.HarnessAgy, r, true)
	if wait := s.CatalogDone(); wait != nil {
		<-wait
	}

	// 首次记录未声明 SupportsEffort 的模型项，随后更新为显式不可调（SupportsEffort=false, SupportedEffortLevels=nil）
	var token *ModelHarness
	s.ObserveConversation(&token, sessionproto.HarnessAgy, []chat.ModelOption{
		{Value: "gpt-oss-120b-medium", DisplayName: "GPT-OSS 120B (Medium)"},
	})
	gen1 := s.Gen()

	f := false
	s.ObserveConversation(&token, sessionproto.HarnessAgy, []chat.ModelOption{
		{Value: "gpt-oss-120b-medium", DisplayName: "GPT-OSS 120B (Medium)", SupportsEffort: &f},
	})
	if s.Gen() == gen1 {
		t.Fatal("SupportsEffort 从 nil 变为 false 时 ModelSource.Gen 未递增")
	}
	got := s.HarnessModels()
	if len(got) != 1 || got[0].SupportsEffort == nil || *got[0].SupportsEffort {
		t.Fatalf("ModelSource 未更新 SupportsEffort=false：%+v", got)
	}
}

// 账号换了套餐：模型一样、只有能用的速度档变了，也算清单变了。
func TestModelListKeyCoversSpeedTiers(t *testing.T) {
	pro, plus := []chat.ModelOption{{Value: "gpt-6.2-sol", SpeedTiers: []string{"priority", "ultrafast"}}}, []chat.ModelOption{{Value: "gpt-6.2-sol", SpeedTiers: []string{"priority"}}}
	if modelSetKey(pro) == modelSetKey(plus) {
		t.Fatal("速度档不同的两份清单认成了同一份")
	}
	s := &ModelSource{harness: &ModelHarness{}}
	s.setHarness(plus)
	gen := s.Gen()
	s.setHarness(pro)
	if s.Gen() == gen || !slices.Equal(s.HarnessModels()[0].SpeedTiers, []string{"priority", "ultrafast"}) {
		t.Fatalf("速度档变了没更新：%+v", s.HarnessModels())
	}
}

// 目录即工具清单的工具：开场时拿到旧清单的对话不能把设备清单改成它的；它报的和目录对不上时重读一次目录，
// 同一份清单（几个旧对话轮流上报时也一样）不反复重读；对话自己的输入栏列它自己报的，设置页与还没报清单的对话列目录的。
func TestModelSourceCatalogListIgnoresConversationReport(t *testing.T) {
	syncFn := func(fn func()) { fn() }
	h, d := newModelCacheHub(t, syncFn, syncFn)
	x, err := h.AddHost("box", "", d.Found("box"))
	if err != nil {
		t.Fatal(err)
	}
	r := h.Remote(x.ID)
	catalogs := []string{
		`{"relay":"","models":[{"id":"gemini-4-neon","displayName":"Gemini 4 Neon"},{"id":"gemini-4-carbon","displayName":"Gemini 4 Carbon"}]}`,
		`{"relay":"","models":[{"id":"gemini-4-neon","displayName":"Gemini 4 Neon"},{"id":"gemini-4-carbon","displayName":"Gemini 4 Carbon"},{"id":"gemini-4-hydrogen","displayName":"Gemini 4 Hydrogen"}]}`,
	}
	calls := 0
	d.Chat(x.ID).OnCall(func(hubtest.Call) (json.RawMessage, error) {
		calls++
		return json.RawMessage(catalogs[min(calls, len(catalogs))-1]), nil
	})
	values := func(list []chat.ModelOption) []string {
		var out []string
		for _, m := range list {
			out = append(out, m.Value)
		}
		return out
	}

	s := h.ModelSourceFor(x.ID, sessionproto.HarnessAgy, r, false)
	if got := values(s.HarnessModels()); !slices.Equal(got, []string{"gemini-4-neon", "gemini-4-carbon"}) || calls != 1 {
		t.Fatalf("设备清单应取目录：%v calls=%d", got, calls)
	}

	stale := []chat.ModelOption{{Value: "gemini-4-hydrogen", DisplayName: "Gemini 4 Hydrogen"}}
	var token *ModelHarness
	s.ObserveConversation(&token, sessionproto.HarnessAgy, stale)
	want := []string{"gemini-4-neon", "gemini-4-carbon", "gemini-4-hydrogen"}
	if got := values(s.HarnessModels()); !slices.Equal(got, want) || calls != 2 {
		t.Fatalf("对话清单和目录不同应重读目录、设备清单仍取目录：%v calls=%d", got, calls)
	}
	s.ObserveConversation(&token, sessionproto.HarnessAgy, stale)
	if calls != 2 {
		t.Fatalf("同一份对话清单不应反复重读：calls=%d", calls)
	}
	other := []chat.ModelOption{{Value: "gemini-4-neon", DisplayName: "Gemini 4 Neon"}}
	var otherToken *ModelHarness
	s.ObserveConversation(&otherToken, sessionproto.HarnessAgy, other)
	if calls != 3 {
		t.Fatalf("另一份对不上的对话清单应重读一次：calls=%d", calls)
	}
	for range 3 {
		s.ObserveConversation(&token, sessionproto.HarnessAgy, stale)
		s.ObserveConversation(&otherToken, sessionproto.HarnessAgy, other)
	}
	if calls != 3 {
		t.Fatalf("两个旧对话轮流上报不应来回重读：calls=%d", calls)
	}
	var choices []string
	for _, c := range s.BuildChoices() {
		choices = append(choices, c.Value)
	}
	if !slices.Equal(choices, want) {
		t.Fatalf("设置页下拉应列目录：%v", choices)
	}

	menuValues := func(state chat.State) []string {
		var out []string
		for _, c := range s.BuildMenu(sessionproto.HarnessAgy, state).Latest {
			out = append(out, c.Value)
		}
		return out
	}
	if got := menuValues(chat.State{Models: stale}); !slices.Equal(got, []string{"gemini-4-hydrogen"}) {
		t.Fatalf("对话输入栏应列它自己报的清单：%v", got)
	}
	if got := menuValues(chat.State{}); !slices.Equal(got, want) {
		t.Fatalf("还没报清单的对话应列目录：%v", got)
	}
}

// 不是目录即清单的工具也一样：对话报过清单时，它的输入栏列它自己的，不列别的对话写进设备清单的；显示名仍可从设备清单查。
func TestModelSourceMenuUsesConversationOwnModels(t *testing.T) {
	s := &ModelSource{tool: sessionproto.HarnessClaude, ready: true, harness: &ModelHarness{
		list: []chat.ModelOption{{Value: "claude-opus-5-5", DisplayName: "Opus 5.5"}},
	}}
	var got []string
	for _, c := range s.BuildMenu(sessionproto.HarnessClaude, chat.State{
		Models: []chat.ModelOption{{Value: "claude-sonnet-5-5", DisplayName: "Sonnet 5.5"}},
	}).Latest {
		got = append(got, c.Value)
	}
	if !slices.Equal(got, []string{"claude-sonnet-5-5"}) {
		t.Fatalf("输入栏应列对话自己报的清单：%v", got)
	}
	mine := "my-model"
	s.harness.list = append(s.harness.list, chat.ModelOption{Value: mine, DisplayName: "我的模型"})
	spec := s.BuildMenu(sessionproto.HarnessClaude, chat.State{
		Model:  &mine,
		Models: []chat.ModelOption{{Value: "claude-sonnet-5-5", DisplayName: "Sonnet 5.5"}},
	})
	if spec.ChosenName != "我的模型" {
		t.Fatalf("对话清单里没有的模型应从设备清单解析显示名：%q", spec.ChosenName)
	}
}

// 目录即清单的工具：对不上触发的重读失败时留着已有目录，来源仍可用；只是排序不同的清单不算对不上；
// 目录为空时退回采纳对话报的清单。
func TestModelSourceCatalogRereadEdges(t *testing.T) {
	syncFn := func(fn func()) { fn() }
	h, d := newModelCacheHub(t, syncFn, syncFn)
	x, err := h.AddHost("box", "", d.Found("box"))
	if err != nil {
		t.Fatal(err)
	}
	r := h.Remote(x.ID)
	calls := 0
	failRead := false
	catalog := `{"relay":"","models":[{"id":"gemini-4-neon","displayName":"Gemini 4 Neon"},{"id":"gemini-4-carbon","displayName":"Gemini 4 Carbon"}]}`
	d.Chat(x.ID).OnCall(func(hubtest.Call) (json.RawMessage, error) {
		calls++
		if failRead {
			return nil, errors.New("超时")
		}
		return json.RawMessage(catalog), nil
	})
	s := h.ModelSourceFor(x.ID, sessionproto.HarnessAgy, r, false)

	reordered := []chat.ModelOption{{Value: "gemini-4-carbon"}, {Value: "gemini-4-neon"}}
	s.ObserveConversation(nil, sessionproto.HarnessAgy, reordered)
	if calls != 1 {
		t.Fatalf("只是排序不同不应重读：calls=%d", calls)
	}

	failRead = true
	s.ObserveConversation(nil, sessionproto.HarnessAgy, []chat.ModelOption{{Value: "gemini-4-hydrogen"}})
	if calls != 2 || !s.Ready() || s.Pending() || len(s.BuildChoices()) != 2 {
		t.Fatalf("重读失败应留着已有目录：calls=%d ready=%v pending=%v choices=%d",
			calls, s.Ready(), s.Pending(), len(s.BuildChoices()))
	}

	empty := &ModelSource{tool: sessionproto.HarnessAgy, ready: true, harness: &ModelHarness{}}
	empty.ObserveConversation(nil, sessionproto.HarnessAgy, []chat.ModelOption{{Value: "gemini-4-hydrogen"}})
	if got := empty.HarnessModels(); len(got) != 1 || got[0].Value != "gemini-4-hydrogen" {
		t.Fatalf("目录为空时应采纳对话报的清单：%+v", got)
	}
}
