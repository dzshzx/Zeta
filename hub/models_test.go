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
			f.link().PushAll(hubtest.OpenEmpty(c))
		case "conv.prepare":
			f.link().Push(prepared(c.Conv()))
		}
		return nil, nil
	})
	return f, &methods
}

func TestRemoteModels(t *testing.T) {
	f, methods := modelsFixture(t, func(conv string) string {
		return `{"type":"conv.state","conv":"` + conv + `","models":[{"value":"opus","resolvedModel":"claude-opus-5-5"}]}`
	})
	models, err := f.hub.Remote(f.id).ModelsFor(context.Background(), "/home/box/web", sessionproto.HarnessAgy)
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

func TestFakeLinkAnswersModelsWithStartFailure(t *testing.T) {
	f := newChatFixture(t)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_, err := f.hub.Remote(f.id).ModelsFor(ctx, "/home/box", sessionproto.HarnessAgy)
	if err == nil || !strings.HasPrefix(err.Error(), "启动失败：") {
		t.Fatalf("假连接没让 Models 立刻拿到启动失败的原因：%v", err)
	}
}

func TestRemoteModelsStartFailure(t *testing.T) {
	f, methods := modelsFixture(t, func(conv string) string {
		return `{"type":"conv.items","conv":"` + conv + `","full":true,"items":[{"kind":"notice","id":"n1","text":"启动失败：没有 agy","code":"noticeStartFailed","args":{"reason":"没有 agy"}}]}`
	})
	_, err := f.hub.Remote(f.id).ModelsFor(context.Background(), "/home/box", sessionproto.HarnessAgy)
	if err == nil || err.Error() != "启动失败：没有 agy" {
		t.Fatalf("原因：%v", err)
	}
	if !slices.Contains(*methods, "conv.close") {
		t.Fatalf("没放开对话：%q", *methods)
	}

	f2, _ := modelsFixture(t, func(conv string) string { return `{"type":"conv.state","conv":"` + conv + `","busy":false}` })
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := f2.hub.Remote(f2.id).ModelsFor(ctx, "/home/box", sessionproto.HarnessAgy); !errors.Is(err, context.Canceled) {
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

func TestRemoteSourceChangesExpireModelCatalog(t *testing.T) {
	inline := func(f func()) { f() }
	h, d := newModelCacheHub(t, inline, inline)
	x, err := h.AddHost("box", "", d.Found("box"))
	if err != nil {
		t.Fatal(err)
	}
	r := h.Remote(x.ID)
	current := "a"
	relay := ""
	reads := 0
	d.Chat(x.ID).OnCall(func(c hubtest.Call) (json.RawMessage, error) {
		switch c.Method {
		case "accounts.list":
			return json.Marshal(coreapi.AccountList{Current: &coreapi.Account{AccountKey: current}})
		case "config.models.read":
			reads++
			return json.Marshal(coreapi.ModelCatalog{Relay: relay})
		}
		return nil, nil
	})
	const tool = sessionproto.HarnessCodex
	s := r.AccountsFor(tool)
	s.Refresh()
	a := h.ModelSourceFor(x.ID, tool, r, false)
	s.Refresh()
	if h.ModelSourceFor(x.ID, tool, r, false) != a || reads != 1 {
		t.Fatal("账号没变时应复用目录")
	}
	current = "b"
	s.Refresh()
	b := h.ModelSourceFor(x.ID, tool, r, false)
	if b == a || reads != 2 {
		t.Error("另一端换号后复用了旧目录")
	}
	push := h.quotaUpdater(x.ID, r.conn)
	relay = "gateway"
	rev := h.revs.Models
	push(coreapi.QuotaState{Harness: tool, Relay: relay})
	if h.revs.Models == rev || h.CachedModelSource(x.ID, tool) != nil {
		t.Error("中转推送没有让菜单更新")
	}
	gw := h.ModelSourceFor(x.ID, tool, r, true)
	if gw == b || gw.Catalog().Relay != relay {
		t.Fatalf("切至中转后仍使用订阅模型 %+v", gw.Catalog())
	}
	rev = h.revs.Models
	push(coreapi.QuotaState{Harness: tool, Relay: relay})
	if h.revs.Models != rev || h.ModelSourceFor(x.ID, tool, r, false) != gw {
		t.Fatal("相同中转的重复推送丢掉了当前目录")
	}
	relay = ""
	push(coreapi.QuotaState{Harness: tool, Snapshot: &coreapi.QuotaSnapshot{AccountKey: "b"}})
	if got := h.ModelSourceFor(x.ID, tool, r, false); got == gw || got.Catalog().Relay != "" {
		t.Fatal("切回订阅后仍使用中转目录")
	}
}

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

	const tool = sessionproto.HarnessCodex
	deferPost = true
	old := h.ModelSourceFor(x.ID, tool, r, false)
	other := h.ModelSourceFor(y.ID, tool, otherRemote, false)
	deferPost = false
	r.AccountsFor(tool).SwitchRelay(coreapi.Relay{Name: "after"})
	deferPost = true
	switched := h.ModelSourceFor(x.ID, tool, r, false)
	deferPost = false
	r.AccountsFor(tool).SaveRelay(accounts.EditRelayDraftFor(tool, coreapi.Relay{Name: "after", BaseURL: "https://example.com"}), nil)
	deferPost = true
	current := h.ModelSourceFor(x.ID, tool, r, false)

	if len(apply) != 4 {
		t.Fatalf("切换和编辑应该各启动一次新请求，两台设备共四个回包，拿到 %d 个", len(apply))
	}
	for i := len(apply) - 1; i >= 0; i-- {
		apply[i]()
	}
	if old.Catalog().Relay != "before" || switched.Catalog().Relay != "after" {
		t.Fatalf("测试没有收到新旧中转的回包：old=%+v switched=%+v", old.Catalog(), switched.Catalog())
	}
	if got := h.ModelSourceFor(y.ID, tool, otherRemote, false); got != other || got.Catalog().Relay != "other" {
		t.Fatal("另一台设备的中转回包被覆盖")
	}
	if got := h.ModelSourceFor(x.ID, tool, r, false); got != current || len(got.Catalog().Models) != 1 || got.Catalog().Models[0].ID != "new-id" {
		t.Fatalf("过时的中转回包污染了当前模型清单：%+v", got.Catalog())
	}
}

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

	const tool = sessionproto.HarnessCodex
	if s := h.ModelSourceFor(x.ID, tool, r, false); s.Ready() {
		t.Fatal("RPC 失败时不能标为就绪")
	}
	if s := h.ModelSourceFor(x.ID, tool, r, false); s.Ready() || calls != 1 {
		t.Fatalf("重试间隔内不应重复请求：ready=%v calls=%d", s.Ready(), calls)
	}
	clock = clock.Add(ModelsRetry)
	if s := h.ModelSourceFor(x.ID, tool, r, false); s.Ready() || calls != 2 {
		t.Fatalf("到期后应重试一次：ready=%v calls=%d", s.Ready(), calls)
	}
	if s := h.ModelSourceFor(x.ID, tool, r, true); !s.Ready() || s.Catalog().Relay != "gw" || calls != 3 {
		t.Fatalf("重开时应重试读取模型来源：ready=%v relay=%q calls=%d", s.Ready(), s.Catalog().Relay, calls)
	}
}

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

	const tool = sessionproto.HarnessCodex
	first := h.ModelSourceFor(x.ID, tool, r, false)
	var oldConvToken *ModelHarness
	first.ObserveConversation(&oldConvToken, tool, []chat.ModelOption{{Value: "stale"}})
	if len(first.HarnessModels()) != 0 {
		t.Fatalf("中转生效时不应采纳对话自报清单：%+v", first.HarnessModels())
	}

	clock = clock.Add(ModelsTTL - time.Nanosecond)
	if got := h.ModelSourceFor(x.ID, tool, r, false); got != first || calls != 1 {
		t.Fatalf("未过期不应重查：same=%v calls=%d", got == first, calls)
	}

	clock = clock.Add(time.Nanosecond)
	second := h.ModelSourceFor(x.ID, tool, r, false)
	if second != first || calls != 2 || len(second.Catalog().Models) != 1 || second.Catalog().Models[0].ID != "model-2" {
		t.Fatalf("到期应原地更新：same=%v calls=%d catalog=%+v", second == first, calls, second.Catalog())
	}

	relayOn = false
	third := h.ModelSourceFor(x.ID, tool, r, true)
	if third != first || third.Catalog().Relay != "" {
		t.Fatalf("回到订阅应原地更新：same=%v catalog=%+v", third == first, third.Catalog())
	}
	third.ObserveConversation(&oldConvToken, tool, []chat.ModelOption{{Value: "stale"}})
	if len(third.HarnessModels()) != 0 {
		t.Fatalf("切过中转后旧对话清单不应写回：%+v", third.HarnessModels())
	}

	var newConvToken *ModelHarness
	third.ObserveConversation(&newConvToken, tool, nil)
	clock = clock.Add(ModelsTTL)
	fourth := h.ModelSourceFor(x.ID, tool, r, false)
	if fourth != third || calls != 4 {
		t.Fatalf("订阅到期重查应原地更新：same=%v calls=%d", fourth == third, calls)
	}
	fourth.ObserveConversation(&newConvToken, tool, []chat.ModelOption{{Value: "opus", ResolvedModel: "claude-opus-5-5"}})
	if got := fourth.HarnessModels(); len(got) != 1 || got[0].Value != "opus" {
		t.Fatalf("订阅原地重查后应仍接受活跃对话的清单：%+v", got)
	}
}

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
		{sessionproto.HarnessCodex, "", nil, []string{"gemini-4-neon"}},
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

	s := &ModelSource{tool: sessionproto.HarnessCodex, harness: &ModelHarness{}}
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

	sxCodex := h.ModelSourceFor(x.ID, sessionproto.HarnessCodex, rx, false)
	h.ModelSourceFor(x.ID, sessionproto.HarnessAgy, rx, false)
	syCodex := h.ModelSourceFor(y.ID, sessionproto.HarnessCodex, ry, false)

	genBefore := sxCodex.Gen()
	h.SyncDefaults(x.ID, sessionproto.HarnessCodex, rx, coreapi.Defaults{Model: "m1"}, false)
	if sxCodex.Gen() != genBefore {
		t.Fatal("默认值未变不应递增 Gen")
	}
	h.SyncDefaults(x.ID, sessionproto.HarnessCodex, rx, coreapi.Defaults{Model: "m2"}, false)
	if sxCodex.Catalog().Model != "m2" || sxCodex.Gen() != genBefore+1 {
		t.Fatalf("SyncDefaults 未更新模型：model=%q gen=%d", sxCodex.Catalog().Model, sxCodex.Gen())
	}
	h.SyncDefaults(x.ID, sessionproto.HarnessCodex, rx, coreapi.Defaults{Model: "m2", Effort: "xhigh"}, false)
	if sxCodex.Catalog().Effort != "xhigh" || sxCodex.Gen() != genBefore+2 {
		t.Fatalf("SyncDefaults 未更新默认思考强度：effort=%q gen=%d", sxCodex.Catalog().Effort, sxCodex.Gen())
	}
	h.SyncDefaults(x.ID, sessionproto.HarnessCodex, ry, coreapi.Defaults{Model: "m3"}, false)
	if sxCodex.Catalog().Model != "m2" {
		t.Fatal("不匹配的 Remote 不应修改默认模型")
	}

	// Antigravity 非中转默认项同步：改强度、切不可调模型清空旧强度、清空默认模型触发重读目录；未清空默认模型时改无关项不重读目录。
	var agyCatalogReads atomic.Int32
	d.Chat(y.ID).OnCall(func(c hubtest.Call) (json.RawMessage, error) {
		if c.Method == "config.models.read" {
			agyCatalogReads.Add(1)
			return json.RawMessage(`{"relay":"","model":"gemini-4-neon","models":[{"id":"gemini-4-neon","displayName":"Gemini Neon","defaultEffort":"high","supportsEffort":true,"supportedEffortLevels":["low","medium","high","xhigh"]},{"id":"gemini-pro-orchestrator-neon","displayName":"Orchestrator (Neon)","supportsEffort":false,"supportedEffortLevels":[]}]}`), nil
		}
		return nil, nil
	})
	syAgy := h.ModelSourceFor(y.ID, sessionproto.HarnessAgy, ry, false)
	if ch := syAgy.CatalogDone(); ch != nil {
		<-ch
	}
	readsAfterInit := agyCatalogReads.Load()
	h.SyncDefaults(y.ID, sessionproto.HarnessAgy, ry, coreapi.Defaults{Model: "", Effort: "medium"}, false)
	if agyCatalogReads.Load() != readsAfterInit {
		t.Fatalf("未清空默认模型时改默认强度不应触发慢 RPC 重读目录：reads=%d->%d", readsAfterInit, agyCatalogReads.Load())
	}
	if syAgy.Catalog().Model != "gemini-4-neon" || syAgy.Catalog().Effort != "medium" || syAgy.Catalog().ModelEfforts["gemini-4-neon"] != "medium" {
		t.Fatalf("未清空默认模型时应保留内置默认模型并更新强度：cat=%+v", syAgy.Catalog())
	}
	agyGen := syAgy.Gen()
	h.SyncDefaults(y.ID, sessionproto.HarnessAgy, ry, coreapi.Defaults{Model: "gemini-4-neon", Effort: "xhigh"}, false)
	if syAgy.Catalog().Effort != "xhigh" || syAgy.Catalog().ModelEfforts["gemini-4-neon"] != "xhigh" || syAgy.Gen() != agyGen+1 {
		t.Fatalf("SyncDefaults 未同步 agy 默认思考强度：cat=%+v gen=%d", syAgy.Catalog(), syAgy.Gen())
	}
	h.SyncDefaults(y.ID, sessionproto.HarnessAgy, ry, coreapi.Defaults{Model: "gemini-pro-orchestrator-neon"}, false)
	if syAgy.Catalog().Model != "gemini-pro-orchestrator-neon" || syAgy.Catalog().Effort != "" || len(syAgy.Catalog().ModelEfforts) != 0 {
		t.Fatalf("切到不可调模型后应清空旧默认思考强度：cat=%+v", syAgy.Catalog())
	}
	readsBeforeClear := agyCatalogReads.Load()
	h.SyncDefaults(y.ID, sessionproto.HarnessAgy, ry, coreapi.Defaults{Model: ""}, true)
	if ch := syAgy.CatalogDone(); ch != nil {
		<-ch
	}
	if agyCatalogReads.Load() <= readsBeforeClear || syAgy.Catalog().Model != "gemini-4-neon" {
		t.Fatalf("清空默认模型后应重读目录回填内置默认：reads=%d->%d model=%q", readsBeforeClear, agyCatalogReads.Load(), syAgy.Catalog().Model)
	}

	lists := h.ModelLists(x.ID, sessionproto.HarnessCodex, []chat.ModelOption{{Value: "conv-m", DisplayName: "Conv M"}})
	if len(lists) != 2 || lists[0][0].Value != "conv-m" || lists[1][0].Value != "m1" {
		t.Fatalf("ModelLists = %+v", lists)
	}

	h.ForgetModels(x.ID)
	if h.CachedModelSource(x.ID, sessionproto.HarnessCodex) != nil || h.CachedModelSource(x.ID, sessionproto.HarnessAgy) != nil {
		t.Fatal("ForgetModels 应清掉该设备全部工具缓存")
	}
	if h.CachedModelSource(y.ID, sessionproto.HarnessCodex) != syCodex {
		t.Fatal("ForgetModels 不应影响别的设备")
	}
}

func TestModelSourceProbeDeduplicatesAndUpdatesHarness(t *testing.T) {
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
			d.Chat(xID).PushAll(hubtest.OpenEmpty(c))
		case "conv.prepare":
			prepareCalls.Add(1)
			<-prepareGate
			d.Chat(xID).Push(`{"type":"conv.state","conv":"` + c.Conv() + `","models":[{"value":"opus","resolvedModel":"claude-opus-5-5"}]}`)
		}
		return nil, nil
	})

	var wg sync.WaitGroup
	var s *ModelSource
	var catWait <-chan struct{}
	do(func() {
		s = h.ModelSourceFor(xID, sessionproto.HarnessCodex, r, true)
		catWait = s.CatalogDone()
	})
	if catWait != nil {
		<-catWait
	}

	var w1, w2 <-chan struct{}
	do(func() {
		w1 = s.Probe("/home/box")
		w2 = s.Probe("/home/box")
	})
	if w1 == nil || w1 != w2 {
		t.Fatalf("并发 Probe 应共用同一完成通道：w1=%v w2=%v", w1, w2)
	}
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

func TestModelSourceMenuUsesConversationOwnModels(t *testing.T) {
	s := &ModelSource{tool: sessionproto.HarnessCodex, ready: true, harness: &ModelHarness{
		list: []chat.ModelOption{{Value: "claude-opus-5-5", DisplayName: "Opus 5.5"}},
	}}
	var got []string
	for _, c := range s.BuildMenu(sessionproto.HarnessCodex, chat.State{
		Models: []chat.ModelOption{{Value: "claude-sonnet-5-5", DisplayName: "Sonnet 5.5"}},
	}).Latest {
		got = append(got, c.Value)
	}
	if !slices.Equal(got, []string{"claude-sonnet-5-5"}) {
		t.Fatalf("输入栏应列对话自己报的清单：%v", got)
	}
	mine := "my-model"
	s.harness.list = append(s.harness.list, chat.ModelOption{Value: mine, DisplayName: "我的模型"})
	spec := s.BuildMenu(sessionproto.HarnessCodex, chat.State{
		Model:  &mine,
		Models: []chat.ModelOption{{Value: "claude-sonnet-5-5", DisplayName: "Sonnet 5.5"}},
	})
	if spec.ChosenName != "我的模型" {
		t.Fatalf("对话清单里没有的模型应从设备清单解析显示名：%q", spec.ChosenName)
	}
}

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

func TestSyncDefaultsClearModelResetsImmediatelyAndRereadPendingKeepsCatalogDone(t *testing.T) {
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

	gate1 := make(chan struct{})
	gate2 := make(chan struct{})
	var calls atomic.Int32
	d.Chat(xID).OnCall(func(c hubtest.Call) (json.RawMessage, error) {
		if c.Method != "config.models.read" {
			return nil, nil
		}
		n := calls.Add(1)
		switch n {
		case 1:
			return json.RawMessage(`{"relay":"","model":"claude-opus-5-5","models":[]}`), nil
		case 2:
			<-gate1
			return json.RawMessage(`{"relay":"","model":"claude-opus-5-5","models":[]}`), nil
		default:
			<-gate2
			return json.RawMessage(`{"relay":"","model":"gpt-5.4","models":[]}`), nil
		}
	})

	var s *ModelSource
	var done <-chan struct{}
	do(func() {
		s = h.ModelSourceFor(xID, sessionproto.HarnessCodex, r, false)
		done = s.CatalogDone()
	})
	<-done

	// 1) 非中转清空默认模型：在重读返回前应立即清掉旧显式模型。
	var doneClear <-chan struct{}
	var midModel string
	do(func() {
		h.SyncDefaults(xID, sessionproto.HarnessCodex, r, coreapi.Defaults{Model: ""}, true)
		midModel = s.Catalog().Model
		doneClear = s.CatalogDone()
	})
	if midModel != "" {
		t.Fatalf("非中转清空默认模型后在目录返回前不应保留旧显式模型，实际 %q", midModel)
	}

	// 2) 重读在途期间再次清空（rereadPending）：首包陈旧结果不应提前唤醒 doneClear 或回写旧模型。
	do(func() {
		h.SyncDefaults(xID, sessionproto.HarnessCodex, r, coreapi.Defaults{Model: ""}, true)
	})
	close(gate1)
	// 等第 3 次（补读）RPC 真正发出，确认第 2 次回包已被主循环处理完毕。
	deadline := time.Now().Add(3 * time.Second)
	for calls.Load() < 3 && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
	}
	if calls.Load() != 3 {
		t.Fatalf("rereadPending 应触发第 3 次补读，实际 calls=%d", calls.Load())
	}
	select {
	case <-doneClear:
		t.Fatal("首包陈旧回包不应在 rereadPending 补读完成前关闭 CatalogDone")
	default:
	}
	var duringReread string
	do(func() { duringReread = s.Catalog().Model })
	if duringReread != "" {
		t.Fatalf("首包陈旧回包不应把已清空的模型写回缓存，实际 %q", duringReread)
	}

	close(gate2)
	<-doneClear
	var finalModel string
	do(func() { finalModel = s.Catalog().Model })
	if finalModel != "gpt-5.4" {
		t.Fatalf("补读完成后应落入最新内置默认模型，实际 %q", finalModel)
	}
}
