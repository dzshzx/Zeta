package conv

import (
	"encoding/json"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/dzshzx/Zeta/helper/bridgeproto"
	"github.com/dzshzx/Zeta/helper/host"
	"github.com/dzshzx/Zeta/helper/sessionproto"
)

func onJoinEffortLevel(opts host.StartOptions, existing host.Meta) (present bool, value any) {
	lines := slices.Clone(opts.OnJoin)
	if opts.OnJoinFor != nil {
		lines = append(lines, opts.OnJoinFor(existing)...)
	}
	for _, raw := range lines {
		_, body, err := bridgeproto.DecodeLenient(raw)
		if err != nil {
			continue
		}
		if req, ok := body.(bridgeproto.ControlRequestBody); ok && req.Action == bridgeproto.ControlApplyFlagSettings && req.EffortLevel != nil {
			if *req.EffortLevel == "" {
				return true, nil
			}
			return true, *req.EffortLevel
		}
	}
	return false, nil
}

func appliedEffortOf(h *harness, client int) string {
	u, _ := h.state(client, "usage").(map[string]any)
	s, _ := u["applied_effort"].(string)
	return s
}

func TestHistoryDefaultEffortNotSolidifiedOnReopenOrJoin(t *testing.T) {
	storePath := filepath.Join(t.TempDir(), "session-efforts.json")
	store, err := LoadEffortStore(storePath)
	if err != nil {
		t.Fatal(err)
	}
	h := newHarness(t)
	h.m.deps.Store.Efforts = store
	h.history = HistoryResult{
		Model:  "gpt-5.4",
		Effort: "xhigh",
		Events: []HistoryEvent{
			histUser("u1", "旧问题"),
			histAnswer("m1", "旧回答"),
		},
	}

	h.call(1, "conv.open", map[string]any{"conv": "a", "session": "s-default", "file": "/s.jsonl", "cwd": "/w", "harness": "codex"})
	c := h.conv(1, "a")
	waitLoaded(t, h, c)
	h.settle(c)

	if got := h.state(1, "effort"); got != nil {
		t.Fatalf("未显式覆盖的历史会话不应设置 state.effort，实际 %v", got)
	}
	if got := appliedEffortOf(h, 1); got != "xhigh" {
		t.Fatalf("历史默认思考强度应作为 usage.applied_effort 预览：got=%q want=xhigh", got)
	}

	h.call(1, "conv.send", map[string]any{"conv": "a", "text": "继续"})
	h.settle(c)
	if slices.Contains(h.starts[0].Args, "--effort") {
		t.Fatalf("未显式覆盖时启动参数不应包含 --effort：%v", h.starts[0].Args)
	}
	if present, val := onJoinEffortLevel(h.starts[0], host.Meta{}); present {
		t.Fatalf("未显式覆盖且托管进程无旧覆盖时 OnJoin 不应携带 effortLevel，实际 %v", val)
	}

	l := h.link(0)
	_, id := lastRequest(t, l, "get_settings")
	h.respond(c, l, id, `{"effort":"medium"}`, "")
	if got := appliedEffortOf(h, 1); got != "medium" {
		t.Fatalf("get_settings 应答后 applied_effort 应更新为 medium，实际 %q", got)
	}
	if got := store.Get("s-default"); got != "" {
		t.Fatalf("默认思考强度不应写入显式覆盖存储：%q", got)
	}
}

func TestExplicitEffortPersistsAcrossReopenAndClearsOnDetachedReset(t *testing.T) {
	storePath := filepath.Join(t.TempDir(), "session-efforts.json")
	store1, err := LoadEffortStore(storePath)
	if err != nil {
		t.Fatal(err)
	}
	var patches []host.MetaPatch
	h1 := newHarness(t)
	h1.m.deps.Store.Efforts = store1
	h1.m.deps.Host.UpdateMeta = func(_ string, p host.MetaPatch) error {
		patches = append(patches, p)
		return nil
	}

	h1.call(1, "conv.open", map[string]any{"conv": "a", "cwd": "/w"})
	h1.call(1, "conv.effort", map[string]any{"conv": "a", "value": "low"})
	h1.call(1, "conv.send", map[string]any{"conv": "a", "text": "hi"})
	c1, l1 := h1.conv(1, "a"), h1.link(0)
	h1.feed(c1, l1, initLine("s-explicit"))
	h1.feed(c1, l1, resultOK)
	h1.settle(c1)

	if got := store1.Get("s-explicit"); got != "low" {
		t.Fatalf("首轮拿到会话号后应持久化显式覆盖 low，实际 %q", got)
	}
	hasLowMeta := false
	for _, p := range patches {
		if p.UserEffort != nil && *p.UserEffort == "low" {
			hasLowMeta = true
		}
	}
	if !hasLowMeta {
		t.Fatalf("syncHostMeta 应同步 user_effort=low，实际 %+v", patches)
	}

	store2, err := LoadEffortStore(storePath)
	if err != nil {
		t.Fatal(err)
	}
	h2 := newHarness(t)
	h2.m.deps.Store.Efforts = store2
	h2.history = HistoryResult{
		Model:  "claude-opus-5-5",
		Effort: "high",
		Events: []HistoryEvent{histUser("u1", "hi"), histAnswer("m1", "ok")},
	}
	h2.call(1, "conv.open", map[string]any{"conv": "a", "session": "s-explicit", "file": "/s.jsonl", "cwd": "/w"})
	c2 := h2.conv(1, "a")
	waitLoaded(t, h2, c2)
	h2.settle(c2)

	if got := h2.state(1, "effort"); got != "low" {
		t.Fatalf("重开后应恢复显式覆盖 low，实际 %v", got)
	}
	h2.call(1, "conv.send", map[string]any{"conv": "a", "text": "继续"})
	h2.settle(c2)
	if args := strings.Join(h2.starts[0].Args, " "); !strings.Contains(args, "--effort low") {
		t.Fatalf("显式覆盖重开后应带 --effort low：%s", args)
	}
	if present, val := onJoinEffortLevel(h2.starts[0], host.Meta{}); !present || val != "low" {
		t.Fatalf("显式覆盖重开后 OnJoin 应携带 effortLevel=low：present=%v val=%v", present, val)
	}

	store3, err := LoadEffortStore(storePath)
	if err != nil {
		t.Fatal(err)
	}
	var resetPatches []host.MetaPatch
	h3 := newHarness(t)
	h3.m.deps.Store.Efforts = store3
	h3.m.deps.Host.UpdateMeta = func(_ string, p host.MetaPatch) error {
		resetPatches = append(resetPatches, p)
		return nil
	}
	h3.history = HistoryResult{
		Model:  "claude-opus-5-5",
		Effort: "low",
		Events: []HistoryEvent{histUser("u1", "hi"), histAnswer("m1", "ok")},
	}
	h3.call(1, "conv.open", map[string]any{"conv": "a", "session": "s-explicit", "file": "/s.jsonl", "cwd": "/w"})
	c3 := h3.conv(1, "a")
	waitLoaded(t, h3, c3)
	h3.settle(c3)

	h3.call(1, "conv.effort", map[string]any{"conv": "a", "value": nil})
	h3.settle(c3)
	if got := h3.state(1, "effort"); got != nil {
		t.Fatalf("切回默认后 state.effort 应为 nil，实际 %v", got)
	}
	if got := appliedEffortOf(h3, 1); got != "" {
		t.Fatalf("由显式覆盖切回默认后不应残留旧的 applied_effort：%q", got)
	}
	if got := store3.Get("s-explicit"); got != "" {
		t.Fatalf("切回默认后应从 EffortStore 删除记录，实际 %q", got)
	}

	h3.call(1, "conv.send", map[string]any{"conv": "a", "text": "默认跑"})
	h3.settle(c3)
	if slices.Contains(h3.starts[0].Args, "--effort") {
		t.Fatalf("切回默认后冷启动不应带 --effort：%v", h3.starts[0].Args)
	}
	if present, val := onJoinEffortLevel(h3.starts[0], host.Meta{UserEffort: "low"}); !present || val != nil {
		t.Fatalf("脱离状态下切回默认，接回带旧覆盖的空闲进程应发 effortLevel: null，实际 present=%v val=%v", present, val)
	}
	if present, val := onJoinEffortLevel(h3.starts[0], host.Meta{}); present {
		t.Fatalf("接回本就无显式覆盖的空闲进程不应下发 effortLevel，实际 %v", val)
	}
	clearedMeta := false
	for _, p := range resetPatches {
		if p.UserEffort != nil && *p.UserEffort == "" {
			clearedMeta = true
		}
	}
	if !clearedMeta {
		t.Fatalf("接回后 syncHostMeta 应清空 meta.json 的 user_effort，实际 %+v", resetPatches)
	}
}

func TestAdoptRestoresExplicitUserEffortAndKeepsDefaultPreview(t *testing.T) {
	h := newHarness(t)
	h.history = HistoryResult{
		Model:  "claude-opus-5-5",
		Effort: "high",
		Events: []HistoryEvent{histUser("u1", "跑着")},
	}
	h.m.Adopt([]Hosted{
		{Key: "k-explicit", Session: "s-exp", File: "/exp.jsonl", Harness: "agy", Cwd: "/w", Lines: 2, Busy: true, UserEffort: "low"},
		{Key: "k-default", Session: "s-def", File: "/def.jsonl", Harness: "agy", Cwd: "/w", Lines: 2, Busy: true},
	})
	waitAttachCount(t, h, 2)

	h.call(1, "conv.open", map[string]any{"conv": "exp", "session": "s-exp", "cwd": "/w"})
	cExp := h.conv(1, "exp")
	h.settle(cExp)
	if got := h.clientState(1, "exp")["effort"]; got != "low" {
		t.Fatalf("Adopt 应恢复托管元信息的显式 UserEffort=low，实际 %v", got)
	}

	h.call(1, "conv.open", map[string]any{"conv": "def", "session": "s-def", "cwd": "/w"})
	cDef := h.conv(1, "def")
	h.settle(cDef)
	if got := h.clientState(1, "def")["effort"]; got != nil {
		t.Fatalf("无 UserEffort 时 Adopt 不应设置 state.effort，实际 %v", got)
	}
	if u, _ := h.clientState(1, "def")["usage"].(map[string]any); u["applied_effort"] != "high" {
		t.Fatalf("无 UserEffort 时 Adopt 应先以历史档位占位 applied_effort=high，实际 %v", u)
	}
}

func TestReloadHistoryAfterTerminalTurnsClearsStaleExplicitEffort(t *testing.T) {
	storePath := filepath.Join(t.TempDir(), "session-efforts.json")
	store, err := LoadEffortStore(storePath)
	if err != nil {
		t.Fatal(err)
	}
	h := newHarness(t)
	h.m.deps.Store.Efforts = store
	file := reloadRecord(t, h)
	h.m.deps.Coord.Handoff = func(string) sessionproto.Handoff { return sessionproto.Handoff{Handed: true} }

	h.call(1, "conv.open", map[string]any{"conv": "a", "cwd": "/w"})
	h.call(1, "conv.effort", map[string]any{"conv": "a", "value": "low"})
	h.call(1, "conv.send", map[string]any{"conv": "a", "text": "一"})
	c, l := h.conv(1, "a"), h.link(0)
	h.feed(c, l, initLine("s1"))
	h.feed(c, l, answerLines("m1", "答一")...)
	h.feed(c, l, resultOK)
	l.emit(host.Exit{Reason: host.ReasonReleased})
	waitFor(t, "终端接走后锁上", func() bool { return h.state(1, "blocked") == true })

	growRecord(t, h, file)
	h.mu.Lock()
	h.history.Effort = "high"
	h.mu.Unlock()

	h.call(1, "conv.handoff", map[string]any{"conv": "a"})
	h.settle(c)

	if got := h.state(1, "effort"); got != nil {
		t.Fatalf("终端改写记录后重读应清除旧的显式覆盖，实际 %v", got)
	}
	if got := appliedEffortOf(h, 1); got != "high" {
		t.Fatalf("重读历史后 applied_effort 应为终端实际档位 high，实际 %q", got)
	}
	if got := store.Get("s1"); got != "" {
		t.Fatalf("EffortStore 应清除旧覆盖，实际 %q", got)
	}
}

func TestChooseModelWhileDetachedClearsHistoryEffortAndSetsReset(t *testing.T) {
	storePath := filepath.Join(t.TempDir(), "session-efforts.json")
	store, err := LoadEffortStore(storePath)
	if err != nil {
		t.Fatal(err)
	}
	_ = store.Set("s-agy", "xhigh")

	h := newHarness(t)
	h.m.deps.Store.Efforts = store
	h.m.deps.Harnesses = map[string]*Harness{
		"agy": {
			CachedModels: func() json.RawMessage {
				return json.RawMessage(`[
					{"value":"gemini-4-neon","displayName":"Gemini 4 Neon","supportsEffort":true,"supportedEffortLevels":["low","medium","high","xhigh"]},
					{"value":"claude-opus-5-5","displayName":"Claude Opus 5.5","supportsEffort":true,"supportedEffortLevels":["low","medium","high"]}
				]`)
			},
		},
	}
	h.history = HistoryResult{
		Model:  "gemini-4-neon",
		Effort: "xhigh",
		Events: []HistoryEvent{histUser("u1", "hi"), histAnswer("m1", "ok")},
	}

	h.call(1, "conv.open", map[string]any{"conv": "a", "session": "s-agy", "file": "/s.jsonl", "cwd": "/w", "harness": "agy"})
	c := h.conv(1, "a")
	waitLoaded(t, h, c)
	h.settle(c)
	if h.state(1, "effort") != "xhigh" {
		t.Fatalf("应先恢复显式覆盖 xhigh，实际 %v", h.state(1, "effort"))
	}

	h.call(1, "conv.model", map[string]any{"conv": "a", "value": "claude-opus-5-5"})
	h.settle(c)
	if h.state(1, "effort") != nil {
		t.Fatalf("切到不支持 xhigh 的模型后应清空 effort，实际 %v", h.state(1, "effort"))
	}
	if store.Get("s-agy") != "" {
		t.Fatalf("不兼容覆盖清空后应同步删除 EffortStore 记录，实际 %q", store.Get("s-agy"))
	}
	h.call(1, "conv.send", map[string]any{"conv": "a", "text": "用新模型"})
	h.settle(c)
	if present, val := onJoinEffortLevel(h.starts[0], host.Meta{UserEffort: "xhigh"}); !present || val != nil {
		t.Fatalf("未连接进程因换模型清空覆盖后，接回带旧覆盖的进程应下发 effortLevel: null，实际 present=%v val=%v", present, val)
	}
}

func TestForkDefaultEffortKeepsPreviewAndForgetSessionEffort(t *testing.T) {
	storePath := filepath.Join(t.TempDir(), "session-efforts.json")
	store, err := LoadEffortStore(storePath)
	if err != nil {
		t.Fatal(err)
	}
	_ = store.Set("s-del", "high")
	_ = store.Set("s-keep", "low")

	h, c, l := twoTurns(t)
	h.m.deps.Store.Efforts = store
	_, id := lastRequest(t, l, "get_settings")
	h.respond(c, l, id, `{"effort":"medium"}`, "")

	b := h.forkFrom(h.item(1, "answer", "回答一")["id"])
	h.settle(b)
	st := h.clientState(1, "b")
	if st["effort"] != nil {
		t.Fatalf("分支默认对话不应固化 effort：%v", st["effort"])
	}
	if u, _ := st["usage"].(map[string]any); u["applied_effort"] != "medium" {
		t.Fatalf("分支默认对话应带走 applied_effort=medium 预览：%v", u)
	}

	h.m.ForgetSessionEffort("s-del")
	reloaded, err := LoadEffortStore(storePath)
	if err != nil {
		t.Fatal(err)
	}
	if reloaded.Get("s-del") != "" || reloaded.Get("s-keep") != "low" {
		t.Fatalf("ForgetSessionEffort 后状态不对：s-del=%q s-keep=%q", reloaded.Get("s-del"), reloaded.Get("s-keep"))
	}
}

func TestResetEffortBeforeHistoryLoadsDoesNotReseed(t *testing.T) {
	storePath := filepath.Join(t.TempDir(), "session-efforts.json")
	store, err := LoadEffortStore(storePath)
	if err != nil {
		t.Fatal(err)
	}
	_ = store.Set("s-race", "high")

	h := newHarness(t)
	h.m.deps.Store.Efforts = store
	gate := make(chan struct{})
	h.m.deps.Store.History = func(HistoryRequest) (HistoryResult, error) {
		<-gate
		return HistoryResult{
			Model:  "claude-opus-5-5",
			Effort: "high",
			Events: []HistoryEvent{histUser("u1", "问"), histAnswer("m1", "答")},
		}, nil
	}

	h.call(1, "conv.open", map[string]any{"conv": "a", "session": "s-race", "file": "/s.jsonl", "cwd": "/w"})
	c := h.conv(1, "a")
	h.settle(c)
	if h.state(1, "effort") != "high" {
		t.Fatalf("打开后应先恢复显式覆盖 high，实际 %v", h.state(1, "effort"))
	}

	h.call(1, "conv.effort", map[string]any{"conv": "a", "value": ""})
	h.settle(c)
	close(gate)
	waitLoaded(t, h, c)
	h.settle(c)

	if h.state(1, "effort") != nil {
		t.Fatalf("重置回默认后 effort 应保持 nil，实际 %v", h.state(1, "effort"))
	}
	if got := appliedEffortOf(h, 1); got != "" {
		t.Fatalf("历史返回后不应把旧档位回填为 applied_effort，实际 %q", got)
	}
	h.call(1, "conv.send", map[string]any{"conv": "a", "text": "继续"})
	h.settle(c)
	if present, val := onJoinEffortLevel(h.starts[0], host.Meta{UserEffort: "high"}); !present || val != nil {
		t.Fatalf("重置回默认后接回带旧覆盖的托管进程应下发 effortLevel: null，实际 present=%v val=%v", present, val)
	}
}

func TestAdoptResetEffortDuringHistoryLoadSyncsAttachedProcess(t *testing.T) {
	storePath := filepath.Join(t.TempDir(), "session-efforts.json")
	store, err := LoadEffortStore(storePath)
	if err != nil {
		t.Fatal(err)
	}
	_ = store.Set("s-adopt-race", "low")

	h := newHarness(t)
	h.m.deps.Store.Efforts = store
	gate := make(chan struct{})
	h.m.deps.Store.History = func(HistoryRequest) (HistoryResult, error) {
		<-gate
		return HistoryResult{
			Model:  "claude-opus-5-5",
			Effort: "low",
			Events: []HistoryEvent{histUser("u1", "跑着")},
		}, nil
	}
	h.m.Adopt([]Hosted{{
		Key: "k-adopt-race", Session: "s-adopt-race", File: "/s.jsonl", Cwd: "/w",
		Busy: true, Lines: 5, UserEffort: "low",
	}})
	h.call(1, "conv.open", map[string]any{"conv": "a", "session": "s-adopt-race", "file": "/s.jsonl", "cwd": "/w"})
	c := h.conv(1, "a")
	h.settle(c)
	if h.state(1, "effort") != "low" {
		t.Fatalf("Adopt 后应先恢复 UserEffort=low，实际 %v", h.state(1, "effort"))
	}

	h.call(1, "conv.effort", map[string]any{"conv": "a", "value": nil})
	h.settle(c)
	close(gate)
	waitLoaded(t, h, c)
	h.settle(c)

	if h.state(1, "effort") != nil {
		t.Fatalf("清空后 effort 应保持 nil，实际 %v", h.state(1, "effort"))
	}
	if got := appliedEffortOf(h, 1); got != "" {
		t.Fatalf("Adopt 历史返回后不应回填旧档位 applied_effort，实际 %q", got)
	}
	l := h.link(0)
	reqs := l.lines("control_request/apply_flag_settings")
	if len(reqs) != 1 {
		t.Fatalf("附着已运行进程后应补发 1 条 apply_flag_settings，实际 %d 条：%v", len(reqs), reqs)
	}
	req, _ := reqs[0]["request"].(map[string]any)
	if val, ok := req["effort_level"]; !ok || val != "" {
		t.Fatalf("附着已运行进程后应补发 effort_level=\"\"，实际 req=%v", req)
	}
}

func TestCodexModesReopen(t *testing.T) {
	for _, mode := range []string{"ultra", "persistent"} {
		t.Run(mode, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "session-efforts.json")
			store, err := LoadEffortStore(path)
			if err != nil {
				t.Fatal(err)
			}
			h := newHarness(t)
			h.m.deps.Store.Efforts = store
			h.history = HistoryResult{Model: "astra", Effort: mode, Events: []HistoryEvent{histUser("u", "旧问题"), histAnswer("a", "回答")}}
			open := map[string]any{"conv": "a", "session": "s1", "file": "/s.jsonl", "cwd": "/w", "harness": "codex"}
			h.call(1, "conv.open", open)
			c := h.conv(1, "a")
			waitLoaded(t, h, c)
			h.settle(c)
			if h.state(1, "effort") != nil || appliedEffortOf(h, 1) != mode {
				t.Fatal("应继承历史模式")
			}
			h.call(1, "conv.effort", map[string]any{"conv": "a", "value": mode})
			h.settle(c)
			reloaded, err := LoadEffortStore(path)
			if err != nil {
				t.Fatal(err)
			}
			for _, tool := range []string{"codex", "agy"} {
				next := newHarness(t)
				next.m.deps.Store.Efforts = reloaded
				open["harness"] = tool
				next.call(1, "conv.open", open)
				conv := next.conv(1, "a")
				waitLoaded(t, next, conv)
				next.settle(conv)
				if tool != "codex" {
					if got := next.state(1, "effort"); got != nil {
						t.Fatal(tool, got)
					}
					continue
				}
				if got := next.state(1, "effort"); got != mode {
					t.Fatal(got)
				}
				next.call(1, "conv.send", map[string]any{"conv": "a", "text": "继续"})
				next.settle(conv)
				if !strings.Contains(strings.Join(next.starts[0].Args, " "), "--effort "+mode) {
					t.Fatal(next.starts[0].Args)
				}
			}
		})
	}
}

func TestCodexModesBeforeFirstTurn(t *testing.T) {
	h := newHarness(t)
	toolOf(&h.m.deps, sessionproto.HarnessCodex).CachedModels = func() json.RawMessage {
		return json.RawMessage(`[
 {"value":"astra","supportedEffortLevels":["low","ultra","persistent"]},
 {"value":"sol","supportedEffortLevels":["low","ultra"]}]`)
	}
	h.call(1, "conv.open", map[string]any{"conv": "a", "cwd": "/w", "harness": "codex"})
	c := h.conv(1, "a")
	for _, step := range []struct {
		op, value string
		want      any
	}{
		{"model", "astra", nil}, {"effort", "persistent", "persistent"}, {"model", "sol", nil}, {"effort", "persistent", nil}, {"effort", "ultra", "ultra"}, {"model", "astra", "ultra"}, {"effort", "low", "low"},
	} {
		h.call(1, "conv."+step.op, map[string]any{"conv": "a", "value": step.value})
		h.settle(c)
		if got := h.state(1, "effort"); got != step.want {
			t.Fatalf("%s %s 后强度为 %v，期望 %v", step.op, step.value, got, step.want)
		}
	}

	// 模型清单缺失或切回默认模型（known=false, matched=false）时，不应静默清空 ultra/persistent。
	hNoCat := newHarness(t)
	hNoCat.call(1, "conv.open", map[string]any{"conv": "a", "cwd": "/w", "harness": "codex"})
	cNoCat := hNoCat.conv(1, "a")
	hNoCat.call(1, "conv.effort", map[string]any{"conv": "a", "value": "persistent"})
	hNoCat.call(1, "conv.model", map[string]any{"conv": "a", "value": "astra"})
	hNoCat.settle(cNoCat)
	if got := hNoCat.state(1, "effort"); got != "persistent" {
		t.Fatalf("无模型清单时切模型不应清空 persistent，实际 %v", got)
	}
	hNoCat.call(1, "conv.model", map[string]any{"conv": "a", "value": ""})
	hNoCat.settle(cNoCat)
	if got := hNoCat.state(1, "effort"); got != "persistent" {
		t.Fatalf("切回默认模型时不应清空 persistent，实际 %v", got)
	}
}

func TestSetConfigOptionSyncsCoreModelEffortAndMode(t *testing.T) {
	storePath := filepath.Join(t.TempDir(), "session-efforts.json")
	store, err := LoadEffortStore(storePath)
	if err != nil {
		t.Fatal(err)
	}
	h := newHarness(t)
	h.m.deps.Store.Efforts = store
	h.call(1, "conv.open", map[string]any{"conv": "a", "cwd": "/w", "harness": "agy"})
	h.call(1, "conv.send", map[string]any{"conv": "a", "text": "hi"})
	c, l := h.conv(1, "a"), h.link(0)
	h.feed(c, l, initLine("s-cfg"))
	h.settle(c)

	// 1) thought_level 同步 c.effort 与 EffortStore
	doneEffort := make(chan error, 1)
	go func() {
		_, e := h.m.Request(1, "conv.set_config_option", raw(map[string]any{"conv": "a", "config_id": "thought_level", "value": "low"}))
		doneEffort <- e
	}()
	waitFor(t, "set_config_option thought_level", func() bool { return len(l.lines("control_request/set_config_option")) == 1 })
	_, reqID := lastRequest(t, l, "set_config_option")
	h.respond(c, l, reqID, `{"current_model":"gemini-4-neon","current_effort":"low"}`, "")
	if err := <-doneEffort; err != nil {
		t.Fatalf("set_config_option thought_level err=%v", err)
	}
	h.settle(c)
	if got := h.state(1, "effort"); got != "low" {
		t.Fatalf("set_config_option 后 state.effort = %v，应为 low", got)
	}
	if got := store.Get("s-cfg"); got != "low" {
		t.Fatalf("set_config_option 后 EffortStore = %q，应为 low", got)
	}

	// 2) mode 同步 c.modes.user
	doneMode := make(chan error, 1)
	go func() {
		_, e := h.m.Request(1, "conv.set_config_option", raw(map[string]any{"conv": "a", "config_id": "mode", "value": "accept-edits"}))
		doneMode <- e
	}()
	waitFor(t, "set_config_option mode", func() bool { return len(l.lines("control_request/set_config_option")) == 2 })
	_, reqID = lastRequest(t, l, "set_config_option")
	h.respond(c, l, reqID, `{"mode":{"canonical":"acceptEdits","native":"accept-edits"}}`, "")
	if err := <-doneMode; err != nil {
		t.Fatalf("set_config_option mode err=%v", err)
	}
	h.settle(c)
	if mode, _ := h.state(1, "mode").(map[string]any); mode["user"] != "acceptEdits" {
		t.Fatalf("set_config_option mode 后 mode.user = %v，应为 acceptEdits", mode)
	}

	// 3) model 同步 c.model、清理不兼容 effort 并请求 queryUsage
	doneModel := make(chan error, 1)
	go func() {
		_, e := h.m.Request(1, "conv.set_config_option", raw(map[string]any{"conv": "a", "config_id": "model", "value": "gemini-pro-orchestrator-neon"}))
		doneModel <- e
	}()
	waitFor(t, "set_config_option model", func() bool { return len(l.lines("control_request/set_config_option")) == 3 })
	_, reqID = lastRequest(t, l, "set_config_option")
	h.respond(c, l, reqID, `{"current_model":"gemini-pro-orchestrator-neon"}`, "")
	if err := <-doneModel; err != nil {
		t.Fatalf("set_config_option model err=%v", err)
	}
	h.settle(c)
	if got := h.state(1, "model"); got != "gemini-pro-orchestrator-neon" {
		t.Fatalf("set_config_option model 后 state.model = %v", got)
	}
	if got := h.state(1, "effort"); got != nil || store.Get("s-cfg") != "" {
		t.Fatalf("切到 Orchestrator 后应清空 effort 和 EffortStore：state=%v store=%q", got, store.Get("s-cfg"))
	}
}

func TestConfigOptionsUpdatedAndEffortTouchedAppliedEffort(t *testing.T) {
	h := newHarness(t)
	h.call(1, "conv.open", map[string]any{"conv": "a", "cwd": "/w", "harness": "agy"})
	// 未起进程前调整过思考强度再选回默认（effortTouched=true），不应阻塞后续实时进程回报。
	h.call(1, "conv.effort", map[string]any{"conv": "a", "value": "low"})
	h.call(1, "conv.effort", map[string]any{"conv": "a", "value": ""})
	h.call(1, "conv.send", map[string]any{"conv": "a", "text": "hi"})
	c, l := h.conv(1, "a"), h.link(0)
	h.feed(c, l, busOutHdr(bridgeproto.Header{Harness: "agy", SessionID: "s-live"}, bridgeproto.SessionInitBody{
		SessionID: "s-live", Model: "gemini-4-neon", Effort: "xhigh", Mode: bridgeproto.ModeState{Canonical: "auto"},
	}))
	h.settle(c)
	if got := appliedEffortOf(h, 1); got != "xhigh" {
		t.Fatalf("实时 SessionInit 应更新 applied_effort 为 xhigh，实际 %q", got)
	}
	// config_options_updated 切到新档位应覆写旧值
	h.feed(c, l, busOut("agy", bridgeproto.ConfigOptionsUpdatedBody{
		CurrentModel: "gemini-4-carbon", CurrentEffort: "medium",
		ConfigOptions: []bridgeproto.ConfigOption{{ID: "model", CurrentValue: "gemini-4-carbon"}, {ID: "thought_level", CurrentValue: "medium"}},
	}))
	h.settle(c)
	if got := appliedEffortOf(h, 1); got != "medium" {
		t.Fatalf("config_options_updated 应覆写 applied_effort 为 medium，实际 %q", got)
	}
	// 切到不可调模型（configOptions 含 model 但无 thought_level）应清空 applied_effort
	h.feed(c, l, busOut("agy", bridgeproto.ConfigOptionsUpdatedBody{
		CurrentModel:  "gemini-pro-orchestrator-neon",
		ConfigOptions: []bridgeproto.ConfigOption{{ID: "model", CurrentValue: "gemini-pro-orchestrator-neon"}},
	}))
	h.settle(c)
	if got := appliedEffortOf(h, 1); got != "" {
		t.Fatalf("切到不可调模型后应清空 applied_effort，实际 %q", got)
	}
}
