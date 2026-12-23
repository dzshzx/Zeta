package usage

import (
	"math"
	"testing"

	"github.com/dzshzx/Zeta/helper/bridgeproto"
)

func assertFloatNear(t *testing.T, label string, got, want float64) {
	t.Helper()
	if math.Abs(got-want) > 1e-6 {
		t.Fatalf("%s = %.8f, want %.8f (diff=%.8f)", label, got, want, math.Abs(got-want))
	}
}

func assertUsageLedgerInvariant(t *testing.T, u Usage) {
	t.Helper()
	var sumTok Tokens
	var sumThought int64
	var sumCost float64
	hasCost := false
	partial := false
	for _, tr := range u.Turns {
		sumTok = sumTok.Add(tr.Tokens)
		sumThought += tr.ThoughtTokens
		if tr.CostUSD == nil {
			partial = true
		} else {
			sumCost += *tr.CostUSD
			hasCost = true
		}
	}
	if u.Background != nil {
		sumTok = sumTok.Add(u.Background.Tokens)
		sumThought += u.Background.ThoughtTokens
		if u.Background.CostUSD == nil {
			partial = true
		} else {
			sumCost += *u.Background.CostUSD
			hasCost = true
		}
	}
	if u.Total != sumTok {
		t.Fatalf("Total=%+v != sum(Turns)+Background=%+v", u.Total, sumTok)
	}
	if u.TotalThoughtTokens != sumThought {
		t.Fatalf("TotalThoughtTokens=%d != sum(Turns)+Background=%d", u.TotalThoughtTokens, sumThought)
	}
	if u.CostPartial != partial {
		t.Fatalf("CostPartial=%v, want %v", u.CostPartial, partial)
	}
	if !hasCost {
		if u.TotalCost != nil {
			t.Fatalf("TotalCost=%v, want nil", *u.TotalCost)
		}
		return
	}
	if u.TotalCost == nil {
		t.Fatalf("TotalCost=nil, want %.6f", sumCost)
	}
	assertFloatNear(t, "TotalCost", *u.TotalCost, sumCost)
}

func TestUsageLedgerTotalsInvariant(t *testing.T) {
	c1, c2, bgCost := 1.25, 2.50, 0.75
	tr := New()
	tr.SetLedgerMode(true)
	changed := tr.SetLedger(LedgerSnapshot{
		Model: "gemini-4-neon-xhigh",
		Turns: []Turn{
			{
				Number:        1,
				TurnID:        "step-0",
				Tokens:        Tokens{Input: 1000, CacheRead: 5000, Output: 200},
				ThoughtTokens: 80,
				CostUSD:       &c1,
				CostEstimated: true,
			},
			{
				Number:        2,
				TurnID:        "step-4",
				Tokens:        Tokens{Input: 2000, CacheRead: 8000, CacheWrite: 300, Output: 400},
				ThoughtTokens: 120,
				CostUSD:       &c2,
				CostEstimated: true,
			},
		},
		Background: &BackgroundUsage{
			Tokens:        Tokens{Input: 500, CacheRead: 3000, Output: 100},
			ThoughtTokens: 40,
			CostUSD:       &bgCost,
			CostEstimated: true,
		},
		Compactions:   2,
		ContextTokens: ptr(int64(10700)),
	})
	if !changed {
		t.Fatal("首次 SetLedger 应返回 changed=true")
	}
	// 相同快照幂等
	if tr.SetLedger(LedgerSnapshot{
		Model: "gemini-4-neon-xhigh",
		Turns: []Turn{
			{
				Number:        1,
				TurnID:        "step-0",
				Tokens:        Tokens{Input: 1000, CacheRead: 5000, Output: 200},
				ThoughtTokens: 80,
				CostUSD:       &c1,
				CostEstimated: true,
			},
			{
				Number:        2,
				TurnID:        "step-4",
				Tokens:        Tokens{Input: 2000, CacheRead: 8000, CacheWrite: 300, Output: 400},
				ThoughtTokens: 120,
				CostUSD:       &c2,
				CostEstimated: true,
			},
		},
		Background: &BackgroundUsage{
			Tokens:        Tokens{Input: 500, CacheRead: 3000, Output: 100},
			ThoughtTokens: 40,
			CostUSD:       &bgCost,
			CostEstimated: true,
		},
		Compactions:   2,
		ContextTokens: ptr(int64(10700)),
	}) {
		t.Fatal("相同快照再次 SetLedger 应返回 changed=false")
	}

	u := tr.SnapshotFor(nil, "agy")
	assertUsageLedgerInvariant(t, u)
	if u.Incomplete {
		t.Fatal("完整账本下 Incomplete 应为 false")
	}
	if u.Compactions != 2 {
		t.Fatalf("Compactions = %d, want 2", u.Compactions)
	}
	if u.ContextTokens == nil || *u.ContextTokens != 10700 || u.ContextEstimated {
		t.Fatalf("实时流未报时应回落到账本 ContextTokens=10700，实际 %+v", u)
	}
	if len(u.Turns) != 2 || u.Turns[0].Number != 1 || u.Turns[1].Number != 2 {
		t.Fatalf("轮次序号未保留：%+v", u.Turns)
	}
}

func TestTrackerLedgerModeIsAuthoritativeOverTurnResult(t *testing.T) {
	c1, c2, c3 := 1.0, 2.0, 3.0
	tr := New()
	tr.SetLedgerMode(true)
	tr.SetLedger(LedgerSnapshot{
		Model: "gemini-4-neon-xhigh",
		Turns: []Turn{
			{Number: 1, TurnID: "step-0", Tokens: Tokens{Input: 1000, Output: 100}, CostUSD: &c1, CostEstimated: true},
		},
		ContextTokens: ptr(int64(1100)),
	})

	// 实时流上下文读数应优先于账本兜底值
	if !tr.ObserveBusFrame(bridgeproto.Frame{Header: bridgeproto.Header{Harness: bridgeproto.HarnessAgy}}, bridgeproto.UsageUpdateBody{
		Model:         "gemini-4-neon-xhigh",
		ContextUsed:   42000,
		ContextWindow: 512000,
		Effort:        "xhigh",
	}, 0) {
		t.Fatal("UsageUpdateBody 应更新实时上下文读数")
	}
	u := tr.SnapshotFor(nil, "agy")
	if u.ContextTokens == nil || *u.ContextTokens != 42000 || u.ContextWindow == nil || *u.ContextWindow != 512000 {
		t.Fatalf("实时上下文读数未生效：%+v", u)
	}

	// 开启第 2 轮（记录已结算轮次基线=1）
	tr.BeginLedgerTurn()
	// 磁盘尚未写入第 2 轮时，第 1 轮不得误标 InFlight
	if u := tr.SnapshotFor(nil, "agy"); u.Turns[0].InFlight {
		t.Fatalf("新轮尚未落盘时旧轮不应标 InFlight：%+v", u.Turns)
	}

	// 第 2 轮在磁盘上出现 → 标 InFlight=true
	tr.SetLedger(LedgerSnapshot{
		Model: "gemini-4-neon-xhigh",
		Turns: []Turn{
			{Number: 1, TurnID: "step-0", Tokens: Tokens{Input: 1000, Output: 100}, CostUSD: &c1, CostEstimated: true},
			{Number: 2, TurnID: "step-4", Tokens: Tokens{Input: 2000, Output: 200}, CostUSD: &c2, CostEstimated: true},
		},
	})
	u = tr.SnapshotFor(nil, "agy")
	assertUsageLedgerInvariant(t, u)
	if len(u.Turns) != 2 || u.Turns[0].InFlight || !u.Turns[1].InFlight {
		t.Fatalf("第 2 轮在途状态错误：%+v", u.Turns)
	}

	// Steer 注入第 3 轮并落盘：第 2 轮自动结算，第 3 轮成为 InFlight
	tr.SetLedger(LedgerSnapshot{
		Model: "gemini-4-neon-xhigh",
		Turns: []Turn{
			{Number: 1, TurnID: "step-0", Tokens: Tokens{Input: 1000, Output: 100}, CostUSD: &c1, CostEstimated: true},
			{Number: 2, TurnID: "step-4", Tokens: Tokens{Input: 2000, Output: 200}, CostUSD: &c2, CostEstimated: true},
			{Number: 3, TurnID: "step-8", Tokens: Tokens{Input: 3000, Output: 300}, CostUSD: &c3, CostEstimated: true},
		},
	})
	u = tr.SnapshotFor(nil, "agy")
	assertUsageLedgerInvariant(t, u)
	if len(u.Turns) != 3 || u.Turns[0].InFlight || u.Turns[1].InFlight || !u.Turns[2].InFlight {
		t.Fatalf("steer 后在途状态应转移至第 3 轮：%+v", u.Turns)
	}

	// 桥接发来一个漂移的 TurnResultBody（只报 500 token）：账本模式下不得制造重复轮次或改写 Total
	tr.ObserveBusFrame(bridgeproto.Frame{Header: bridgeproto.Header{Harness: bridgeproto.HarnessAgy}}, bridgeproto.TurnResultBody{
		Outcome:    bridgeproto.OutcomeCompleted,
		DurationMs: 9000,
		Usage:      &bridgeproto.TokenUsage{InputTokens: 500, OutputTokens: 50},
	}, 0)
	tr.FinishLiveTurn()

	u = tr.SnapshotFor(nil, "agy")
	assertUsageLedgerInvariant(t, u)
	if len(u.Turns) != 3 {
		t.Fatalf("账本模式下 TurnResultBody 不得追加轮次，实际 %d 轮：%+v", len(u.Turns), u.Turns)
	}
	if u.Turns[2].InFlight {
		t.Fatalf("FinishLiveTurn 后 InFlight 应清零：%+v", u.Turns[2])
	}
	if u.Total.Input != 6000 || u.Total.Output != 600 {
		t.Fatalf("Total 不得被漂移 TurnResultBody 污染：%+v", u.Total)
	}
}

func TestTrackerLedgerAdoptMarksLatestTurnInFlight(t *testing.T) {
	c1 := 1.5
	tr := New()
	tr.SetLedgerMode(true)
	tr.SetLedgerBusy(true)
	tr.SetLedger(LedgerSnapshot{
		Model: "gemini-4-neon-xhigh",
		Turns: []Turn{
			{Number: 1, TurnID: "step-0", Tokens: Tokens{Input: 1000, Output: 100}, CostUSD: &c1, CostEstimated: true},
		},
	})
	u := tr.SnapshotFor(nil, "agy")
	if len(u.Turns) != 1 || !u.Turns[0].InFlight {
		t.Fatalf("接管运行中进程时最新落盘轮次应标 InFlight：%+v", u.Turns)
	}
	tr.FinishLiveTurn()
	if u := tr.SnapshotFor(nil, "agy"); u.Turns[0].InFlight {
		t.Fatalf("FinishLiveTurn 后应清掉 InFlight：%+v", u.Turns)
	}
}

func TestTrackerBeginLedgerTurnIdempotentWhileBusyAndAdopt(t *testing.T) {
	c1, c2 := 1.0, 2.0
	tr := New()
	tr.SetLedgerMode(true)
	tr.SetLedger(LedgerSnapshot{
		Model: "gemini-4-neon-xhigh",
		Turns: []Turn{
			{Number: 1, TurnID: "step-0", Tokens: Tokens{Input: 1000, Output: 100}, CostUSD: &c1, CostEstimated: true},
		},
	})

	// 1. 正常开轮后磁盘已落第 2 轮，此时收到重复 startTurn/BeginLedgerTurn 不得清掉 InFlight
	tr.BeginLedgerTurn()
	tr.SetLedger(LedgerSnapshot{
		Model: "gemini-4-neon-xhigh",
		Turns: []Turn{
			{Number: 1, TurnID: "step-0", Tokens: Tokens{Input: 1000, Output: 100}, CostUSD: &c1, CostEstimated: true},
			{Number: 2, TurnID: "step-4", Tokens: Tokens{Input: 2000, Output: 200}, CostUSD: &c2, CostEstimated: true},
		},
	})
	tr.BeginLedgerTurn() // 模拟重复 LifecycleStarted / SessionInit / StatusRunning
	if u := tr.SnapshotFor(nil, "agy"); !u.Turns[1].InFlight {
		t.Fatalf("重复 BeginLedgerTurn 误清了当前在途轮 InFlight：%+v", u.Turns)
	}

	// 2. FinishLiveTurn 后紧接着排队下一轮，BeginLedgerTurn 必须正常抬升基线到 2
	tr.FinishLiveTurn()
	tr.BeginLedgerTurn()
	if u := tr.SnapshotFor(nil, "agy"); u.Turns[1].InFlight {
		t.Fatalf("FinishLiveTurn 后下一轮尚未落盘，第 2 轮不应标 InFlight：%+v", u.Turns)
	}

	// 3. adopt（SetLedgerBusy(true)）后若再收到 SessionInit/StatusRunning 触发 BeginLedgerTurn，必须保持 ledgerSettledBase=0
	adopted := New()
	adopted.SetLedgerMode(true)
	adopted.SetLedgerBusy(true)
	adopted.SetLedger(LedgerSnapshot{
		Model: "gemini-4-neon-xhigh",
		Turns: []Turn{
			{Number: 1, TurnID: "step-0", Tokens: Tokens{Input: 1000, Output: 100}, CostUSD: &c1, CostEstimated: true},
		},
	})
	adopted.BeginLedgerTurn()
	if u := adopted.SnapshotFor(nil, "agy"); !u.Turns[0].InFlight {
		t.Fatalf("adopt 后收到 BeginLedgerTurn 误清了在途轮 InFlight：%+v", u.Turns)
	}
}

func TestTrackerLedgerModeExtractsWindowAndModelFromTurnResult(t *testing.T) {
	tr := New()
	tr.SetLedgerMode(true)
	changed := tr.ObserveBusFrame(bridgeproto.Frame{Header: bridgeproto.Header{Harness: bridgeproto.HarnessAgy}}, bridgeproto.TurnResultBody{
		Outcome: bridgeproto.OutcomeCompleted,
		ModelUsage: map[string]bridgeproto.ModelUsageEntry{
			"gemini-4-neon-xhigh": {ContextWindow: 1_048_576},
		},
	}, 0)
	if !changed {
		t.Fatal("账本模式收到含 ContextWindow/Model 的 TurnResultBody 应标记变更")
	}
	u := tr.SnapshotFor(nil, "agy")
	if u.Model != "gemini-4-neon-xhigh" || u.ContextWindow == nil || *u.ContextWindow != 1_048_576 {
		t.Fatalf("账本模式未提取 TurnResultBody 的模型与上下文窗口：%+v", u)
	}
	if len(u.Turns) != 0 {
		t.Fatalf("账本模式 TurnResultBody 不得写入轮次：%+v", u.Turns)
	}
	if lm, lw, ok := tr.LearnedWindow(); !ok || lm != "gemini-4-neon-xhigh" || lw != 1_048_576 {
		t.Fatalf("LearnedWindow = (%q, %d, %v), want (gemini-4-neon-xhigh, 1048576, true)", lm, lw, ok)
	}
}

func TestTrackerIncompleteFlagDecoupledFromPagination(t *testing.T) {
	tr := New()
	tr.SetIncomplete(true)
	if !tr.Snapshot(nil).Incomplete {
		t.Fatal("SetIncomplete(true) 后 Incomplete 应为 true")
	}
	tr.SetIncomplete(false)
	if tr.Snapshot(nil).Incomplete {
		t.Fatal("SetIncomplete(false) 后 Incomplete 应为 false")
	}
}
