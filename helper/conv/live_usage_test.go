package conv

import (
	"encoding/json"
	"fmt"
	"sync"
	"testing"
	"time"

	"github.com/dzshzx/Zeta/helper/bridgeproto"
	"github.com/dzshzx/Zeta/helper/sessionproto"
	"github.com/dzshzx/Zeta/helper/transcript"
	"github.com/dzshzx/Zeta/helper/usage"
)

func TestAgyLiveUsagePollsSwarmAndDeduplicatesHistory(t *testing.T) {
	const sid = "11111111-1111-1111-1111-111111111111"
	cMain, cBg1, cBg2 := 0.0048, 0.0012, 0.006375
	var (
		mu       sync.Mutex
		reads    int
		curUsage = usage.LedgerSnapshot{
			Model: "gemini-4-neon-high",
			Turns: []usage.Turn{{
				Number:        1,
				TurnID:        "step-0",
				Tokens:        usage.Tokens{Input: 1000, Output: 100, CacheRead: 2000},
				CostUSD:       &cMain,
				CostEstimated: true,
			}},
			Background: &usage.BackgroundUsage{
				Tokens:        usage.Tokens{Input: 500, Output: 50, CacheRead: 1000},
				CostUSD:       &cBg1,
				CostEstimated: true,
			},
		}
	)

	histTracker := usage.New()
	histTracker.SetLedgerMode(true)
	histTracker.SetLedger(curUsage)
	historyRes := HistoryResult{
		Model:     "gemini-4-neon-high",
		FullUsage: histTracker,
		Events: []HistoryEvent{
			{Type: "user", UUID: "step-0", TurnID: "step-0", Message: &transcript.Message{Content: transcript.Content{Blocks: []transcript.Block{{Type: "text", Text: "start"}}}}},
			{
				Type: "assistant",
				Message: &transcript.Message{
					ID:      "a1",
					Model:   "gemini-4-neon-high",
					Content: transcript.Content{Blocks: []transcript.Block{{Type: "text", Text: "ok"}}},
				},
			},
		},
	}

	h := newAgyHarness(t, func(d *Deps) {
		d.Store.History = func(HistoryRequest) (HistoryResult, error) { return historyRes, nil }
		d.Poll.Swarm = 20 * time.Millisecond
		d.Poll.LiveUsage = 15 * time.Millisecond
		agyTool(d).Swarm = func(session string) *sessionproto.SwarmSnapshot {
			return &sessionproto.SwarmSnapshot{
				SwarmID:      session,
				WorkingCount: 1,
				Members:      []sessionproto.SwarmMemberDetail{{Name: "alpha", Status: "working"}},
			}
		}
		agyTool(d).LiveUsage = func(_ string) *usage.LedgerSnapshot {
			mu.Lock()
			defer mu.Unlock()
			reads++
			cp := curUsage
			cp.Turns = append([]usage.Turn(nil), curUsage.Turns...)
			if curUsage.Background != nil {
				bg := *curUsage.Background
				cp.Background = &bg
			}
			return &cp
		}
	})
	readCount := func() int { mu.Lock(); defer mu.Unlock(); return reads }
	current := func() usage.Usage {
		var u usage.Usage
		b, _ := json.Marshal(h.state(1, "usage"))
		_ = json.Unmarshal(b, &u)
		return u
	}
	waitForTotal := func(want usage.Tokens) usage.Usage {
		t.Helper()
		waitFor(t, fmt.Sprintf("用量 total=%+v，现在 %+v", want, current().Total), func() bool { return current().Total == want })
		return current()
	}

	h.call(1, "conv.open", map[string]any{"conv": "a", "session": sid, "file": "/f.jsonl", "cwd": "/w", "harness": "agy"})

	base := waitForTotal(usage.Tokens{Input: 1500, Output: 150, CacheRead: 3000})
	if base.TotalCost == nil || !base.CostEstimated {
		t.Fatalf("历史基线费用异常：%+v", base)
	}

	h.call(1, "conv.send", map[string]any{"conv": "a", "text": "开始"})
	c, l := h.conv(1, "a"), h.link(0)
	h.feed(c, l, initLine(sid), resultOK)
	if h.state(1, "busy") != false {
		t.Fatal("协调者应已答完")
	}
	after := readCount()
	waitFor(t, "答完后接着轮询", func() bool { return readCount() >= after+3 })
	mu.Lock()
	curUsage.Background = &usage.BackgroundUsage{
		Tokens:        usage.Tokens{Input: 1500, Output: 150, CacheRead: 5000},
		CostUSD:       &cBg2,
		CostEstimated: true,
	}
	mu.Unlock()

	updated := waitForTotal(usage.Tokens{Input: 2500, Output: 250, CacheRead: 7000})
	if updated.TotalCost == nil || *updated.TotalCost <= *base.TotalCost {
		t.Fatalf("实时子会话更新后费用应增长：before=%v after=%v", base.TotalCost, updated.TotalCost)
	}
}

func TestAgyLiveUsageRetriesPendingRefreshWhenInFlight(t *testing.T) {
	firstStarted := make(chan struct{})
	releaseFirst := make(chan struct{})
	c1, c2 := 0.00045, 0.00216
	var (
		mu    sync.Mutex
		calls int
		value = usage.LedgerSnapshot{
			Model: "gemini-4-neon-high",
			Turns: []usage.Turn{{
				Number:        1,
				TurnID:        "step-0",
				Tokens:        usage.Tokens{Input: 100, Output: 10, CacheRead: 0},
				CostUSD:       &c1,
				CostEstimated: true,
			}},
		}
	)

	updates := make(chan usage.Usage, 16)
	send := func(_ int, msg any) {
		b, err := json.Marshal(msg)
		if err != nil {
			return
		}
		var env struct {
			Type  string       `json:"type"`
			Usage *usage.Usage `json:"usage"`
		}
		if json.Unmarshal(b, &env) == nil && env.Type == "conv.state" && env.Usage != nil {
			select {
			case updates <- *env.Usage:
			default:
			}
		}
	}

	c := New("c-live-pending", Spec{
		Harness: sessionproto.HarnessAgy,
		Session: "88888888-8888-8888-8888-888888888888",
	}, Deps{
		Harnesses: map[string]*Harness{
			sessionproto.HarnessAgy: {
				LiveUsage: func(_ string) *usage.LedgerSnapshot {
					mu.Lock()
					calls++
					n := calls
					cp := value
					cp.Turns = append([]usage.Turn(nil), value.Turns...)
					mu.Unlock()
					if n == 1 {
						close(firstStarted)
						<-releaseFirst
					}
					return &cp
				},
			},
		},
		Poll:         PollConfig{LiveUsage: time.Hour},
		PublishDelay: 2 * time.Millisecond,
	}, send)
	defer func() {
		c.close()
		c.bg.Wait()
	}()

	if err := c.Hold(1, "w1", Options{}); err != nil {
		t.Fatal(err)
	}

	if _, err := c.Call(func() (any, error) {
		c.refreshLiveUsage()
		return nil, nil
	}); err != nil {
		t.Fatal(err)
	}
	<-firstStarted

	mu.Lock()
	value.Turns[0].Tokens = usage.Tokens{Input: 450, Output: 45, CacheRead: 900}
	value.Turns[0].CostUSD = &c2
	mu.Unlock()
	if _, err := c.Call(func() (any, error) {
		c.refreshLiveUsage()
		return nil, nil
	}); err != nil {
		t.Fatal(err)
	}

	close(releaseFirst)

	want := usage.Tokens{Input: 450, Output: 45, CacheRead: 900}
	deadline := time.After(3 * time.Second)
	var last usage.Usage
	for {
		select {
		case u := <-updates:
			last = u
			if u.Total == want {
				return
			}
		case <-deadline:
			t.Fatalf("等待终态补刷 total=%+v 超时，最后收到 %+v", want, last)
		}
	}
}

func TestProcessStartedIgnoresCompactPercentWhenHarnessLacksAutoCompact(t *testing.T) {
	c := New("c-agy-compact", Spec{
		Harness: sessionproto.HarnessAgy,
	}, Deps{}, nil)
	defer c.close()

	var got usage.Usage
	var reported int64 = 180_000
	if _, err := c.Call(func() (any, error) {
		p := newProcess(sessionproto.HarnessAgy)
		p.link = &fakeLink{}
		c.processStarted(p)
		c.usage.ContextUsageAnsweredBus(bridgeproto.ControlResponseBody{
			OK:     true,
			Result: raw(bridgeproto.ContextUsageResult{MaxTokens: 200000, IsAutoCompactEnabled: true, AutoCompactThreshold: 180000}),
		})
		got = c.usage.SnapshotFor(nil, c.harness)
		return nil, nil
	}); err != nil {
		t.Fatal(err)
	}

	if got.CompactAt == nil || *got.CompactAt != reported {
		t.Fatalf("agy 不支持自动压缩百分比，CompactAt 应保持 %d，实际 %+v", reported, got)
	}
}

func TestCodexUsageStateIncludesRunningTurn(t *testing.T) {
	h := newHarness(t)
	history := usage.New()
	history.ObserveCodex(usage.CodexUsage{TurnID: "one", Model: "gpt-6.3-astra", Total: &usage.Tokens{Input: 100, Output: 10}})
	h.history = HistoryResult{FullUsage: history, Skipped: 6, Anchor: "u0", Events: []HistoryEvent{
		{Type: "user", UUID: "u1", TurnID: "one", Message: &transcript.Message{Content: transcript.Content{Blocks: []transcript.Block{{Type: "text", Text: "旧问题"}}}}},
		histAnswer("m1", "旧回答"),
	}}
	h.call(1, "conv.open", map[string]any{"conv": "a", "session": "s1", "file": "/f.jsonl", "cwd": "/w", "harness": "codex"})
	c := h.conv(1, "a")
	waitFor(t, "加载历史用量", func() bool {
		h.settle(c)
		return h.state(1, "loading_history") == false
	})
	h.call(1, "conv.send", map[string]any{"conv": "a", "text": "继续"})
	l := h.link(0)
	h.feed(c, l, initLineFor("codex", "s1"), turnBound(l, "two"), busOutHdr(bridgeproto.Header{Harness: "codex", TurnID: "two"}, bridgeproto.UsageUpdateBody{
		Model: "gpt-6.3-astra",
		TotalUsage: &bridgeproto.TokenUsage{
			InputTokens:     120,
			CacheReadTokens: 80,
			OutputTokens:    15,
		},
	}))
	readUsage := func() usage.Usage {
		t.Helper()
		var u usage.Usage
		b, _ := json.Marshal(h.state(1, "usage"))
		if err := json.Unmarshal(b, &u); err != nil {
			t.Fatal(err)
		}
		return u
	}
	u := readUsage()
	if len(u.Turns) != 2 || u.Turns[0].TurnID != "one" || u.Turns[0].InFlight || u.Turns[1].TurnID != "two" || !u.Turns[1].InFlight ||
		u.Turns[1].Tokens != (usage.Tokens{Input: 20, CacheRead: 80, Output: 5}) || u.Total.Input != 120 || u.CostPartial {
		t.Fatalf("在途时客户端收到的用量 = %+v", u)
	}
	if got := h.item(1, "user", "旧问题")["turn_id"]; got != "one" {
		t.Fatalf("历史用户消息 turn_id = %v, want one", got)
	}
	if got := h.item(1, "user", "继续")["turn_id"]; got != "two" {
		t.Fatalf("实时用户消息 turn_id = %v, want two", got)
	}
	h.feed(c, l, busOutHdr(bridgeproto.Header{Harness: "codex", TurnID: "two"}, bridgeproto.TurnResultBody{
		Outcome:    bridgeproto.OutcomeCompleted,
		DurationMs: 50,
		StopReason: "cancelled",
		Usage:      &bridgeproto.TokenUsage{InputTokens: 20, OutputTokens: 5},
	}))
	u = readUsage()
	if len(u.Turns) != 2 || u.Turns[1].TurnID != "two" || u.Turns[1].InFlight || u.Turns[1].DurationMs == nil || *u.Turns[1].DurationMs != 50 {
		t.Fatalf("结算后客户端收到的用量 = %+v", u)
	}
}

func TestCodexUsageForkAndEarlier(t *testing.T) {
	h := newHarness(t)
	history := usage.New()
	history.RecordHistoryCompact(nil)
	history.ObserveCodex(usage.CodexUsage{TurnID: "one", Model: "gpt-5.4", Total: &usage.Tokens{Input: 100}})
	h.history = HistoryResult{FullUsage: history, Skipped: 4, Anchor: "u0", Events: []HistoryEvent{histUser("u1", "问题"), histAnswer("m1", "回答")}}
	h.call(1, "conv.open", map[string]any{"conv": "a", "session": "s1", "file": "/f.jsonl", "cwd": "/w", "harness": "codex"})
	parent := h.conv(1, "a")
	waitLoaded(t, h, parent)
	last := h.item(1, "answer", "回答")["id"]
	h.call(1, "conv.fork", map[string]any{"conv": "a", "as": "b", "last": last})
	fork := h.conv(1, "b")
	h.settle(fork)
	check := func(turns int, input int64) {
		t.Helper()
		var u usage.Usage
		b, _ := json.Marshal(h.state(1, "usage"))
		if err := json.Unmarshal(b, &u); err != nil {
			t.Fatal(err)
		}
		if len(u.Turns) != turns || u.Total.Input != input || u.Compactions != 1 {
			t.Fatalf("分支用量 = %s", b)
		}
	}
	check(1, 100)
	h.mu.Lock()
	h.history = HistoryResult{UsageAlreadyCounted: true, Events: []HistoryEvent{
		histUser("u0", "旧问题"), {Type: "system", Subtype: "compact_boundary"},
	}}
	h.mu.Unlock()
	h.call(1, "conv.earlier", map[string]any{"conv": "b"})
	h.settle(fork)
	check(1, 100)
	h.call(1, "conv.send", map[string]any{"conv": "b", "text": "继续"})
	h.feed(fork, h.link(0), initLineFor("codex", "s2"), busOutHdr(bridgeproto.Header{Harness: "codex", TurnID: "two"}, bridgeproto.UsageUpdateBody{
		Model:      "gpt-5.4",
		TotalUsage: &bridgeproto.TokenUsage{InputTokens: 120},
	}))
	check(2, 120)
	v, err := parent.Call(func() (any, error) { return parent.usage.Snapshot(nil), nil })
	if err != nil || v.(usage.Usage).Total.Input != 100 {
		t.Fatalf("分支改动了父会话用量：%v %v", v, err)
	}
}

func TestCodexQueuedTurnDoesNotStealPreviousTurnID(t *testing.T) {
	h := newHarness(t)
	h.call(1, "conv.open", map[string]any{"conv": "a", "cwd": "/w", "harness": "codex"})
	c := h.conv(1, "a")
	h.call(1, "conv.send", map[string]any{"conv": "a", "text": "第一轮"})
	l := h.link(0)
	h.feed(c, l,
		initLineFor("codex", "s1"),
		turnBound(l, "t1"),
		busOutHdr(bridgeproto.Header{Harness: "codex", TurnID: "t1"}, bridgeproto.UsageUpdateBody{
			Model:      "gpt-6.3-astra",
			TotalUsage: &bridgeproto.TokenUsage{InputTokens: 100, OutputTokens: 10},
		}),
	)
	readUsage := func() usage.Usage {
		t.Helper()
		var u usage.Usage
		b, _ := json.Marshal(h.state(1, "usage"))
		if err := json.Unmarshal(b, &u); err != nil {
			t.Fatal(err)
		}
		return u
	}
	if got := h.item(1, "user", "第一轮")["turn_id"]; got != "t1" {
		t.Fatalf("u1 应已绑定 t1，实际 %v", got)
	}
	if u := readUsage(); len(u.Turns) != 1 || !u.Turns[0].InFlight {
		t.Fatalf("第一轮在途状态不对：%+v", u)
	}

	h.call(1, "conv.send", map[string]any{"conv": "a", "text": "第二轮", "busy_mode": "after_turn"})
	h.feed(c, l, busOutHdr(bridgeproto.Header{Harness: "codex", TurnID: "t1"}, bridgeproto.TurnResultBody{Outcome: bridgeproto.OutcomeCompleted, DurationMs: 40}))
	if u := readUsage(); len(u.Turns) != 1 || u.Turns[0].InFlight {
		t.Fatalf("排队切轮后上一轮 InFlight 应已清零：%+v", u)
	}
	if got := h.item(1, "user", "第一轮")["turn_id"]; got != "t1" {
		t.Fatalf("切轮后 u1 应保留 t1，实际 %v", got)
	}
	if got := h.item(1, "user", "第二轮")["turn_id"]; got != nil && got != "" {
		t.Fatalf("切轮后 u2 不应预先绑定 turn_id，实际 %v", got)
	}

	// 第 2 轮的编号确定之前，用量读数与结果都不动消息的轮次标识
	h.feed(c, l,
		busOut("codex", bridgeproto.ContentDeltaBody{MessageID: "m1", BlockKind: "text", Delta: `"codex_usage":"t1"`}),
		busOutHdr(bridgeproto.Header{Harness: "codex", TurnID: "t1"}, bridgeproto.UsageUpdateBody{
			Model:      "gpt-6.3-astra",
			TotalUsage: &bridgeproto.TokenUsage{InputTokens: 100, OutputTokens: 10},
		}),
		busOut("codex", bridgeproto.TurnResultBody{Outcome: bridgeproto.OutcomeCompleted, StopReason: "cancelled"}),
	)
	if got := h.item(1, "user", "第一轮")["turn_id"]; got != "t1" {
		t.Fatalf("噪声事件后 u1 应保留 t1，实际 %v", got)
	}
	if got := h.item(1, "user", "第二轮")["turn_id"]; got != nil && got != "" {
		t.Fatalf("噪声事件不应把 t1 偷绑到 u2，实际 %v", got)
	}

	// 还没有用量就已绑定到 u2，且保留 u1 的 t1
	h.feed(c, l, turnBound(l, "t2"))
	if got := h.item(1, "user", "第一轮")["turn_id"]; got != "t1" {
		t.Fatalf("t2 到达后 u1 应保留 t1，实际 %v", got)
	}
	if got := h.item(1, "user", "第二轮")["turn_id"]; got != "t2" {
		t.Fatalf("t2 到达后 u2 应绑定 t2，实际 %v", got)
	}
}

// turnBound 是 Codex 桥接报最近发出的那条用户消息归入轮次 turnID 的一行。
func turnBound(l *fakeLink, turnID string) string {
	users := l.lines("user")
	return turnBoundTo(users[len(users)-1]["uuid"].(string), turnID)
}

func turnBoundTo(uuid, turnID string) string {
	return busOut("codex", bridgeproto.TurnBoundBody{CommandUUID: uuid, TurnID: turnID})
}

func TestCodexTurnBinding(t *testing.T) {
	open := func(t *testing.T) (*harness, *Conversation, *fakeLink) {
		h := newHarness(t)
		h.call(1, "conv.open", map[string]any{"conv": "a", "cwd": "/w", "harness": "codex"})
		h.call(1, "conv.send", map[string]any{"conv": "a", "text": "一"})
		c, l := h.conv(1, "a"), h.link(0)
		h.feed(c, l, initLine("s1"))
		return h, c, l
	}
	check := func(t *testing.T, h *harness, text, want string) {
		t.Helper()
		if got, _ := h.item(1, "user", text)["turn_id"].(string); got != want {
			t.Fatalf("「%s」的轮次标识 = %q，要 %q", text, got, want)
		}
	}

	t.Run("编号更正", func(t *testing.T) {
		h, c, l := open(t)
		h.feed(c, l, turnBound(l, "inner"), turnBound(l, "outer"))
		check(t, h, "一", "outer")
	})

	t.Run("中途追加的接过轮次标识", func(t *testing.T) {
		h, c, l := open(t)
		h.feed(c, l, turnBound(l, "t1"))
		h.call(1, "conv.send", map[string]any{"conv": "a", "text": "补充"})
		users := l.lines("user")
		uuid := users[len(users)-1]["uuid"].(string)
		check(t, h, "一", "t1")
		h.feed(c, l, lifecycleFor("codex", uuid, "started"), turnBoundTo(uuid, "t1"))
		check(t, h, "一", "")
		check(t, h, "补充", "t1")
	})

	t.Run("打断后换了发送编号的重发", func(t *testing.T) {
		h, c, l := open(t)
		h.feed(c, l, turnBound(l, "t1"))
		h.call(1, "conv.send", map[string]any{"conv": "a", "text": "插话", "busy_mode": "after_step"})
		users := l.lines("user")
		old := users[len(users)-1]["uuid"].(string)
		h.call(1, "conv.steer", map[string]any{"conv": "a"})
		h.feed(c, l, lifecycleFor("codex", old, "cancelled"), busOut("codex", bridgeproto.TurnResultBody{Outcome: bridgeproto.OutcomeCompleted, StopReason: "cancelled"}))
		users = l.lines("user")
		if resent := users[len(users)-1]["uuid"].(string); resent == old {
			t.Fatal("没有换编号重发")
		} else {
			h.feed(c, l, lifecycleFor("codex", resent, "started"), turnBoundTo(resent, "t2"))
		}
		check(t, h, "一", "t1")
		check(t, h, "插话", "t2")
	})

	t.Run("不对应任何消息的轮次不抢已归轮的消息", func(t *testing.T) {
		h, c, l := open(t)
		h.feed(c, l, turnBound(l, "t1"), turnBoundTo("shell-output", "t2"))
		check(t, h, "一", "t1")
	})

	t.Run("接回正在跑的进程", func(t *testing.T) {
		h := newHarness(t)
		h.history = HistoryResult{Events: []HistoryEvent{
			{Type: "user", TurnID: "t1", Message: &transcript.Message{Content: transcript.Content{Blocks: []transcript.Block{{Type: "text", Text: "在跑的"}}}}},
		}}
		h.m.Adopt([]Hosted{{Key: "k1", Session: "s1", File: "/f.jsonl", Cwd: "/w", Harness: "codex", Lines: 3, Busy: true}})
		h.call(1, "conv.open", map[string]any{"conv": "a", "session": "s1", "cwd": "/w"})
		waitFor(t, "接上托管进程", func() bool { return h.state(1, "process") == true })
		c, l := h.conv(1, "a"), h.link(0)
		check(t, h, "在跑的", "t1")
		h.feed(c, l, busOutHdr(bridgeproto.Header{Harness: "codex", TurnID: "t1"}, bridgeproto.TurnResultBody{Outcome: bridgeproto.OutcomeCompleted, DurationMs: 40}))
		h.call(1, "conv.send", map[string]any{"conv": "a", "text": "接着"})
		h.feed(c, l, turnBound(l, "t2"))
		check(t, h, "在跑的", "t1")
		check(t, h, "接着", "t2")
	})
}

func TestAgyLedgerSteerDriftImmunityAndLiveTurnIDBinding(t *testing.T) {
	const sid = "99999999-1111-4999-8999-999999999999"
	c1, c2, c3, c4, bgCost := 1.0, 2.0, 3.0, 4.0, 0.5
	var (
		mu      sync.Mutex
		curSnap = usage.LedgerSnapshot{
			Model: "gemini-4-neon-xhigh",
			Turns: []usage.Turn{
				{Number: 1, TurnID: "step-0", Tokens: usage.Tokens{Input: 1000, Output: 100}, CostUSD: &c1, CostEstimated: true},
				{Number: 2, TurnID: "step-10", Tokens: usage.Tokens{Input: 2000, Output: 200}, CostUSD: &c2, CostEstimated: true},
			},
			Background: &usage.BackgroundUsage{
				Tokens: usage.Tokens{Input: 500, Output: 50}, CostUSD: &bgCost, CostEstimated: true,
			},
		}
	)

	histTracker := usage.New()
	histTracker.SetLedgerMode(true)
	histTracker.SetLedger(curSnap)

	h := newAgyHarness(t, func(d *Deps) {
		d.Store.History = func(req HistoryRequest) (HistoryResult, error) {
			if req.Paging {
				return HistoryResult{
					UsageAlreadyCounted: true,
					Events:              []HistoryEvent{histUser("step-0", "第1轮")},
				}, nil
			}
			return HistoryResult{
				Model:     "gemini-4-neon-xhigh",
				Skipped:   40,
				Anchor:    "step-9",
				FullUsage: histTracker,
				Events: []HistoryEvent{
					{Type: "user", UUID: "step-10", TurnID: "step-10", Message: &transcript.Message{Content: transcript.Content{Blocks: []transcript.Block{{Type: "text", Text: "第2轮"}}}}},
					histAnswer("a2", "答2"),
				},
			}, nil
		}
		d.Poll.LiveUsage = 15 * time.Millisecond
		agyTool(d).LiveUsage = func(string) *usage.LedgerSnapshot {
			mu.Lock()
			defer mu.Unlock()
			cp := curSnap
			cp.Turns = append([]usage.Turn(nil), curSnap.Turns...)
			return &cp
		}
	})
	readUsage := func() usage.Usage {
		t.Helper()
		var u usage.Usage
		b, _ := json.Marshal(h.state(1, "usage"))
		if err := json.Unmarshal(b, &u); err != nil {
			t.Fatal(err)
		}
		return u
	}

	h.call(1, "conv.open", map[string]any{"conv": "a", "session": sid, "file": "/f.jsonl", "cwd": "/w", "harness": "agy"})
	c := h.conv(1, "a")
	waitLoaded(t, h, c)

	u0 := readUsage()
	if u0.Incomplete {
		t.Fatal("全量账本加载后即使 earlier=40，Incomplete 也必须为 false")
	}
	if len(u0.Turns) != 2 || u0.Total.Input != 3500 || u0.Background == nil {
		t.Fatalf("首开账本不对：%+v", u0)
	}

	// 向上翻页不得重复累加用量
	h.call(1, "conv.earlier", map[string]any{"conv": "a"})
	h.settle(c)
	if uAfterEarlier := readUsage(); len(uAfterEarlier.Turns) != 2 || uAfterEarlier.Total != u0.Total {
		t.Fatalf("翻页改动了全量账本：%+v", uAfterEarlier)
	}

	// 发起第 3 轮并中途 steer 第 4 轮：磁盘出现 step-20 与 step-30，而桥接只发一个漂移 TurnResultBody（只报 500 input）
	h.call(1, "conv.send", map[string]any{"conv": "a", "text": "第3轮"})
	l := h.link(0)
	h.feed(c, l, initLine(sid))
	h.call(1, "conv.send", map[string]any{"conv": "a", "text": "第4轮 steer"})
	users := l.lines("user")
	h.feed(c, l, lifecycleFor("agy", users[len(users)-1]["uuid"].(string), "started"))
	mu.Lock()
	curSnap.Turns = append(curSnap.Turns,
		usage.Turn{Number: 3, TurnID: "step-20", Tokens: usage.Tokens{Input: 3000, Output: 300}, CostUSD: &c3, CostEstimated: true},
		usage.Turn{Number: 4, TurnID: "step-30", Tokens: usage.Tokens{Input: 4000, Output: 400}, CostUSD: &c4, CostEstimated: true},
	)
	mu.Unlock()

	waitFor(t, "在途期间实时账本同步到 4 轮", func() bool {
		u := readUsage()
		return len(u.Turns) == 4 && u.Turns[3].InFlight && !u.Turns[2].InFlight
	})

	// 桥接发来漂移的 TurnResultBody
	h.feed(c, l, busOut("agy", bridgeproto.TurnResultBody{
		Outcome:    bridgeproto.OutcomeCompleted,
		DurationMs: 12000,
		Usage:      &bridgeproto.TokenUsage{InputTokens: 500, OutputTokens: 50},
	}))

	waitFor(t, "结束后 InFlight 清零且无漂移残差", func() bool {
		u := readUsage()
		return len(u.Turns) == 4 && !u.Turns[3].InFlight && u.Total.Input == 10500
	})
	if got := h.item(1, "user", "第3轮")["turn_id"]; got != "step-20" {
		t.Fatalf("实时第 3 轮 user turn_id = %v, want step-20", got)
	}
	if got := h.item(1, "user", "第4轮 steer")["turn_id"]; got != "step-30" {
		t.Fatalf("实时第 4 轮 user turn_id = %v, want step-30", got)
	}
}

func TestCodexFullUsageNotMarkedIncompleteWhenEarlierPositive(t *testing.T) {
	h := newHarness(t)
	history := usage.New()
	history.ObserveCodex(usage.CodexUsage{TurnID: "one", Model: "gpt-6.3-astra", Total: &usage.Tokens{Input: 100, Output: 10}})
	h.history = HistoryResult{FullUsage: history, Skipped: 12, Anchor: "u0", Events: []HistoryEvent{
		histUser("u1", "问题"),
		histAnswer("m1", "回答"),
	}}
	h.call(1, "conv.open", map[string]any{"conv": "a", "session": "s1", "file": "/f.jsonl", "cwd": "/w", "harness": "codex"})
	c := h.conv(1, "a")
	waitLoaded(t, h, c)
	var u usage.Usage
	b, _ := json.Marshal(h.state(1, "usage"))
	if err := json.Unmarshal(b, &u); err != nil {
		t.Fatal(err)
	}
	if u.Incomplete {
		t.Fatalf("Codex FullUsage 已有完整用量时不应因 earlier=12 标 Incomplete：%+v", u)
	}
}

func TestSyncLedgerTurnIDsSkipsZeroTokenAndSyntheticTurns(t *testing.T) {
	c := New("c-sync-turnid", Spec{
		Harness: sessionproto.HarnessAgy,
		Session: "77777777-7777-4777-8777-777777777777",
	}, Deps{}, nil)
	defer c.close()

	var (
		u1, u2, u3 *transcript.Item
		changed    bool
	)
	if _, err := c.Call(func() (any, error) {
		u1 = c.r.AddUser("第1轮（已绑定）", nil, nil, "u1")
		u1.SetTurnID("step-5")
		u2 = c.r.AddUser("第2轮（被取消，0 token）", nil, nil, "u2")
		u3 = c.r.AddUser("第3轮（正常完成）", nil, nil, "u3")

		// 账本中：step-1 为早于首条 USER_INPUT 的合成前导轮；step-10 为 0-token 取消轮（不在 Turns 中）；step-20 为第 3 轮。
		// UserTurnIDs 记录全部真实 USER_INPUT：["step-5", "step-10", "step-20"]。
		snap := &usage.LedgerSnapshot{
			UserTurnIDs: []string{"step-5", "step-10", "step-20"},
			Turns: []usage.Turn{
				{Number: 1, TurnID: "step-1", Tokens: usage.Tokens{Input: 100}},
				{Number: 2, TurnID: "step-5", Tokens: usage.Tokens{Input: 500}},
				{Number: 3, TurnID: "step-20", Tokens: usage.Tokens{Input: 800}},
			},
		}
		changed = c.syncLedgerTurnIDs(snap)
		return nil, nil
	}); err != nil {
		t.Fatal(err)
	}
	if !changed {
		t.Fatal("syncLedgerTurnIDs 应返回 true")
	}
	if u2.TurnID != "step-10" || u3.TurnID != "step-20" {
		t.Fatalf("0-token 轮或合成前导轮导致 TurnID 错位：u1=%q u2=%q u3=%q", u1.TurnID, u2.TurnID, u3.TurnID)
	}
}

func TestHistoryReadTypedUsageRoundTripWithLivePrepend(t *testing.T) {
	pre := int64(82500)
	post := int64(12000)
	res := HistoryResult{
		Events: []HistoryEvent{
			{Type: "user", UUID: "u1", TurnID: "step-0", Message: &transcript.Message{Content: transcript.Content{Blocks: []transcript.Block{{Type: "text", Text: "第一轮"}}}}},
			{
				Type:    "assistant",
				Effort:  "high",
				Message: &transcript.Message{ID: "m1", Model: "gemini-4-neon", Content: transcript.Content{Blocks: []transcript.Block{{Type: "text", Text: "答1"}}}},
				Usage: &usage.HistoryStep{
					MessageID:   "m1",
					Model:       "gemini-4-neon",
					Effort:      "high",
					TimestampMs: 1_000_000,
					Timing:      usage.NewTTFTStep(800).Add(usage.NewDecodeStep(2000, 200)),
					Usage:       &usage.APITokens{Input: 2000, CacheRead: 80000, Output: 200, Thought: 60},
				},
			},
			{
				Type:      "subagent_usage",
				ToolUseID: "call-sub-1",
				Models:    []SubagentUsageModel{{Model: "gemini-4-helium", Usage: usage.APITokens{Input: 500, CacheRead: 5000, Output: 100}}},
			},
			{Type: "system", Subtype: "turn_duration", DurationMs: 3200},
			{
				Type:    "system",
				Subtype: "compact_boundary",
				Compaction: &transcript.Compaction{
					Trigger:    "auto",
					PreTokens:  &pre,
					PostTokens: &post,
					Anchor:     "cb-1",
				},
			},
		},
	}

	read := readHistoryWithLedger(res, "/fake/s.jsonl", "", "h", false, nil)
	hist := read.usage()
	hSnap := hist.Snapshot(nil)
	if len(hSnap.Turns) != 1 || hSnap.Compactions != 1 {
		t.Fatalf("历史用量汇总异常: %+v", hSnap)
	}
	if hSnap.Turns[0].TurnID != "step-0" || hSnap.Turns[0].Tokens != (usage.Tokens{Input: 2500, Output: 300, CacheRead: 85000}) {
		t.Fatalf("历史首轮（含子代理）token 不符: %+v", hSnap.Turns[0])
	}
	if hSnap.Turns[0].ThoughtTokens != 60 || hSnap.Turns[0].DurationMs == nil || *hSnap.Turns[0].DurationMs != 3200 {
		t.Fatalf("历史首轮思考/耗时不符: %+v", hSnap.Turns[0])
	}
	if hSnap.ContextTokens == nil || *hSnap.ContextTokens != 12000 || !hSnap.ContextEstimated {
		t.Fatalf("历史压缩后估算上下文不符: %+v", hSnap)
	}

	live := usage.New()
	live.SetLiveTurnID("live-u2")
	live.ObserveBusFrame(
		bridgeproto.Frame{Header: bridgeproto.Header{Harness: bridgeproto.HarnessAgy, TimestampMs: 1_050_000}},
		bridgeproto.UsageUpdateBody{Model: "gemini-4-neon", Effort: "high", ContextUsed: 42000, ContextWindow: 1_000_000},
		1_050_000,
	)
	live.ObserveBusFrame(
		bridgeproto.Frame{Header: bridgeproto.Header{Harness: bridgeproto.HarnessAgy, TimestampMs: 1_055_000}},
		bridgeproto.TurnResultBody{
			Outcome:    bridgeproto.OutcomeCompleted,
			DurationMs: 5000,
			Effort:     "high",
			Usage:      &bridgeproto.TokenUsage{InputTokens: 42000, OutputTokens: 300, ThoughtTokens: 90},
		},
		1_055_000,
	)
	live.PrependHistory(hist)
	merged := live.Snapshot(nil)
	if len(merged.Turns) != 2 || merged.Compactions != 1 || merged.TotalThoughtTokens != 150 {
		t.Fatalf("历史拼接实时异常: %+v", merged)
	}
	if merged.Turns[1].CacheDrop == nil || merged.Turns[1].CacheDrop.Reason != usage.CacheDropCompactReset {
		t.Fatalf("历史压缩边界应传导至实时首轮缓存掉底归因: %+v", merged.Turns[1].CacheDrop)
	}
}
