package agystore

import (
	"database/sql"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/dzshzx/Zeta/helper/usage"
	_ "modernc.org/sqlite"
)

type testConvDBStepRow struct {
	stepType int
	meta     []byte
}

func writeTestConvTelemetryDBTyped(t *testing.T, agyDir, sid string, gens map[int64][]byte, steps map[int64]testConvDBStepRow) {
	t.Helper()
	dbPath := convDBPath(agyDir, sid)
	if err := os.MkdirAll(filepath.Dir(dbPath), 0o755); err != nil {
		t.Fatal(err)
	}
	db, err := sql.Open("sqlite", dbPath)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.Exec(`CREATE TABLE IF NOT EXISTS gen_metadata (idx INTEGER PRIMARY KEY, data BLOB);
		CREATE TABLE IF NOT EXISTS steps (idx INTEGER PRIMARY KEY, step_type INTEGER, status INTEGER, step_format INTEGER, metadata BLOB, step_payload BLOB);`); err != nil {
		t.Fatal(err)
	}
	for idx, data := range gens {
		if _, err := db.Exec(`INSERT OR REPLACE INTO gen_metadata(idx, data) VALUES (?, ?)`, idx, data); err != nil {
			t.Fatal(err)
		}
	}
	for idx, row := range steps {
		if _, err := db.Exec(`INSERT OR REPLACE INTO steps(idx, step_type, status, step_format, metadata) VALUES (?, ?, 3, 0, ?)`, idx, row.stepType, row.meta); err != nil {
			t.Fatal(err)
		}
	}
}

func assertLedgerCostNear(t *testing.T, label string, got, want float64) {
	t.Helper()
	if math.Abs(got-want) > 1e-6 {
		t.Fatalf("%s = %.8f, want %.8f (diff=%.8f)", label, got, want, math.Abs(got-want))
	}
}

func assertSnapshotTotalInvariant(t *testing.T, snap *usage.LedgerSnapshot) usage.Usage {
	t.Helper()
	tr := usage.New()
	tr.SetLedgerMode(true)
	tr.SetLedger(*snap)
	u := tr.SnapshotFor(nil, "agy")
	var sumTok usage.Tokens
	var sumThought int64
	var sumCost float64
	for _, trn := range u.Turns {
		sumTok = sumTok.Add(trn.Tokens)
		sumThought += trn.ThoughtTokens
		if trn.CostUSD != nil {
			sumCost += *trn.CostUSD
		}
	}
	if u.Background != nil {
		sumTok = sumTok.Add(u.Background.Tokens)
		sumThought += u.Background.ThoughtTokens
		if u.Background.CostUSD != nil {
			sumCost += *u.Background.CostUSD
		}
	}
	if u.Total != sumTok {
		t.Fatalf("Total=%+v != sum(Turns)+Background=%+v", u.Total, sumTok)
	}
	if u.TotalThoughtTokens != sumThought {
		t.Fatalf("TotalThoughtTokens=%d != sum=%d", u.TotalThoughtTokens, sumThought)
	}
	if u.TotalCost == nil {
		t.Fatal("TotalCost is nil")
	}
	assertLedgerCostNear(t, "TotalCost invariant", *u.TotalCost, sumCost)
	return u
}

func TestSessionLedgerFullConversationExceedingPageLimit(t *testing.T) {
	agyDir := t.TempDir()
	rootID := "11111111-aaaa-4111-8111-111111111111"
	carbonSubID := "22222222-aaaa-4222-8222-222222222222"
	nestedSubID := "33333333-aaaa-4333-8333-333333333333"
	regSubID := "44444444-aaaa-4444-8444-444444444444"
	swarmAlphaID := "55555555-aaaa-4555-8555-555555555555"

	// 子代理 1（挂在早期的第 2 轮 invoke_subagent 上）：使用 gemini-4-carbon-high（2026-12-01 起按 3× 订阅倍率计价）
	// 且它嵌套派出了 nestedSubID（gemini-helium-tiered-high，按 1× 计价）
	writeTestTranscript(t, agyDir, nestedSubID,
		`{"step_index":0,"source":"MODEL","type":"PLANNER_RESPONSE","status":"DONE","created_at":"2026-12-23T05:00:10Z","model":"gemini-helium-tiered-high","input_tokens":20000,"cache_read_tokens":100000,"output_tokens":2000,"thought_tokens":500}`,
	)
	writeTestTranscript(t, agyDir, carbonSubID,
		`{"step_index":0,"source":"MODEL","type":"PLANNER_RESPONSE","status":"DONE","created_at":"2026-12-23T05:00:05Z","model":"gemini-4-carbon-high","input_tokens":100000,"cache_read_tokens":500000,"output_tokens":10000,"thought_tokens":3000,"tool_calls":[{"id":"call-nested","name":"invoke_subagent","args":{"TypeName":"\"explore\""}}]}`,
		`{"step_index":1,"source":"MODEL","type":"GENERIC","status":"DONE","created_at":"2026-12-23T05:00:12Z","content":"conversationId: `+nestedSubID+`"}`,
	)

	// 子代理 2（仅在 subagents/*.json 登记了 spawnStepIndex，未配对到 GENERIC）：归入所属的第 5 轮
	writeTestTranscript(t, agyDir, regSubID,
		`{"step_index":0,"source":"MODEL","type":"PLANNER_RESPONSE","status":"DONE","created_at":"2026-12-23T05:05:05Z","model":"gemini-helium-tiered-high","input_tokens":50000,"cache_read_tokens":200000,"output_tokens":5000,"thought_tokens":1000}`,
	)

	// 跨多轮常驻 /swarm 成员：不归属于单个父轮，应进入 Background
	writeTestTranscript(t, agyDir, swarmAlphaID,
		`{"step_index":0,"source":"MODEL","type":"PLANNER_RESPONSE","status":"DONE","created_at":"2026-12-23T05:10:00Z","model":"gemini-4-neon-high","input_tokens":30000,"cache_read_tokens":300000,"output_tokens":3000,"thought_tokens":800}`,
	)
	writeTestFile(t, filepath.Join(swarmDirPath(agyDir, rootID), "members.json"),
		`{"title":"Demo","members":{"coordinator":{"name":"coordinator","conversation_id":"`+rootID+`"},"alpha":{"name":"alpha","conversation_id":"`+swarmAlphaID+`"}}}`)

	// 构造 56 轮主会话：
	// - 第 2 轮（turnIdx=1）发起 invoke_subagent → carbonSubID（含 nestedSubID）
	// - 第 5 轮（turnIdx=4）经 subagents/<regSubID>.json 的 spawnStepIndex 关联 regSubID，并含一次 CHECKPOINT（step_type=23）和 1 步 flash-worker
	const totalTurns = 56
	var lines []string
	convSteps := map[int64]testConvDBStepRow{}
	turnUserStep := make([]int, totalTurns)
	stepIdx := 0
	regSpawnStep := -1
	baseTime := time.Date(2026, 12, 23, 5, 0, 0, 0, time.UTC)

	for ti := 0; ti < totalTurns; ti++ {
		tStart := baseTime.Add(time.Duration(ti) * time.Minute)
		turnUserStep[ti] = stepIdx
		lines = append(lines, fmt.Sprintf(
			`{"step_index":%d,"source":"USER_EXPLICIT","type":"USER_INPUT","status":"DONE","created_at":"%s","content":"<USER_REQUEST>\n第 %d 轮\n</USER_REQUEST>"}`,
			stepIdx, tStart.Format(time.RFC3339), ti+1))
		stepIdx++

		switch ti {
		case 1:
			// 第 2 轮：发起 carbonSubID
			pStep := stepIdx
			pTime := tStart.Add(2 * time.Second)
			lines = append(lines, fmt.Sprintf(
				`{"step_index":%d,"source":"MODEL","type":"PLANNER_RESPONSE","status":"DONE","created_at":"%s","model":"gemini-4-neon-xhigh","input_tokens":10000,"cache_read_tokens":50000,"output_tokens":1000,"tool_calls":[{"id":"call-carbon","name":"invoke_subagent","args":{"TypeName":"\"revise\""}}]}`,
				pStep, pTime.Format(time.RFC3339)))
			convSteps[int64(pStep)] = testConvDBStepRow{
				stepType: 15,
				meta:     protoStepMeta(pTime.UnixMilli(), pTime.UnixMilli()+1500, pTime.UnixMilli()+5000, protoUsage(10000, 1000, 50000, 400, 600), 0, rootID),
			}
			stepIdx++
			lines = append(lines, fmt.Sprintf(
				`{"step_index":%d,"source":"MODEL","type":"GENERIC","status":"DONE","created_at":"%s","content":"conversationId: %s"}`,
				stepIdx, pTime.Add(15*time.Second).Format(time.RFC3339), carbonSubID))
			stepIdx++
		case 4:
			// 第 5 轮：含 CHECKPOINT + flash-worker + subagents registry spawnStepIndex
			pStep := stepIdx
			regSpawnStep = pStep
			pTime := tStart.Add(1 * time.Second)
			lines = append(lines, fmt.Sprintf(
				`{"step_index":%d,"source":"MODEL","type":"PLANNER_RESPONSE","status":"DONE","created_at":"%s","model":"gemini-flash-worker-agy","input_tokens":4000,"cache_read_tokens":20000,"output_tokens":500}`,
				pStep, pTime.Format(time.RFC3339)))
			stepIdx++
			cpStep := stepIdx
			cpTime := tStart.Add(5 * time.Second)
			lines = append(lines, fmt.Sprintf(
				`{"step_index":%d,"source":"SYSTEM","type":"CHECKPOINT","status":"DONE","created_at":"%s","input_tokens":8000,"cache_read_tokens":400000,"output_tokens":6000,"content":"# Resuming"}`,
				cpStep, cpTime.Format(time.RFC3339)))
			convSteps[int64(cpStep)] = testConvDBStepRow{
				stepType: 23,
				meta:     protoStepMeta(cpTime.UnixMilli(), 0, cpTime.UnixMilli()+4000, protoUsage(8000, 6000, 400000, 200, 5800), 0, rootID),
			}
			stepIdx++
			p2Step := stepIdx
			p2Time := tStart.Add(10 * time.Second)
			lines = append(lines, fmt.Sprintf(
				`{"step_index":%d,"source":"MODEL","type":"PLANNER_RESPONSE","status":"DONE","created_at":"%s","model":"gemini-4-neon-xhigh","input_tokens":5000,"cache_read_tokens":60000,"output_tokens":800,"content":"ok"}`,
				p2Step, p2Time.Format(time.RFC3339)))
			convSteps[int64(p2Step)] = testConvDBStepRow{
				stepType: 15,
				meta:     protoStepMeta(p2Time.UnixMilli(), p2Time.UnixMilli()+2000, p2Time.UnixMilli()+6000, protoUsage(5000, 800, 60000, 300, 500), 0, rootID),
			}
			stepIdx++
		default:
			pStep := stepIdx
			pTime := tStart.Add(2 * time.Second)
			lines = append(lines, fmt.Sprintf(
				`{"step_index":%d,"source":"MODEL","type":"PLANNER_RESPONSE","status":"DONE","created_at":"%s","model":"gemini-4-neon-xhigh","input_tokens":2000,"cache_read_tokens":40000,"output_tokens":300,"content":"done %d"}`,
				pStep, pTime.Format(time.RFC3339), ti+1))
			convSteps[int64(pStep)] = testConvDBStepRow{
				stepType: 15,
				meta:     protoStepMeta(pTime.UnixMilli(), pTime.UnixMilli()+1000, pTime.UnixMilli()+4000, protoUsage(2000, 300, 40000, 100, 200), 0, rootID),
			}
			stepIdx++
		}
	}

	rootPath := writeTestTranscript(t, agyDir, rootID, lines...)
	writeTestConvTelemetryDBTyped(t, agyDir, rootID, map[int64][]byte{
		0: protoGenMeta("gemini-4-neon", "Gemini Neon (XHigh)", nil),
	}, convSteps)
	writeTestFile(t, filepath.Join(subagentsDirPath(agyDir, rootID), regSubID+".json"),
		fmt.Sprintf(`{"conversationId":%q,"subagentDescriptor":{"typeName":"explore","role":"Audit"},"state":"SUBAGENT_STATE_ALIVE","spawnStepIndex":%d}`, regSubID, regSpawnStep))

	reader := NewSessionLedgerReader()
	snap := reader.ReadSession(agyDir, rootID)
	if snap == nil {
		t.Fatal("ReadSession 返回 nil")
	}

	// 1. 完整 56 轮 + 稳定 TurnID + 真实 1-based 序号
	if len(snap.Turns) != totalTurns {
		t.Fatalf("len(Turns) = %d, want %d", len(snap.Turns), totalTurns)
	}
	for i, trn := range snap.Turns {
		if trn.Number != i+1 {
			t.Fatalf("Turns[%d].Number = %d, want %d", i, trn.Number, i+1)
		}
		wantID := FormatStepID(turnUserStep[i])
		if trn.TurnID != wantID {
			t.Fatalf("Turns[%d].TurnID = %q, want %q", i, trn.TurnID, wantID)
		}
	}

	// 2. 第 2 轮包含主会话 + carbonSubID（按 3× 订阅价）+ nestedSubID（按 1× 订阅价）
	t2 := snap.Turns[1]
	wantT2Tok := usage.Tokens{
		Input:     10000 + 100000 + 20000,
		CacheRead: 50000 + 500000 + 100000,
		Output:    1000 + 10000 + 2000,
	}
	if t2.Tokens != wantT2Tok {
		t.Fatalf("第 2 轮 Tokens = %+v, want %+v", t2.Tokens, wantT2Tok)
	}
	if t2.ThoughtTokens != 400+3000+500 {
		t.Fatalf("第 2 轮 ThoughtTokens = %d, want %d", t2.ThoughtTokens, 3900)
	}
	// 验证订阅倍率（2026-12-23，Carbon 为 3×）
	at := time.Date(2026, 12, 23, 5, 0, 0, 0, time.UTC)
	cMain2, _ := usage.EstimateSubscriptionCost("agy", "gemini-4-neon-xhigh", "standard", usage.TokenCounts{FreshInput: 10000, CachedInput: 50000, Output: 1000}, at, false)
	cCarb, _ := usage.EstimateSubscriptionCost("agy", "gemini-4-carbon-high", "standard", usage.TokenCounts{FreshInput: 100000, CachedInput: 500000, Output: 10000}, at, false)
	cNest, _ := usage.EstimateSubscriptionCost("agy", "gemini-helium-tiered-high", "standard", usage.TokenCounts{FreshInput: 20000, CachedInput: 100000, Output: 2000}, at, false)
	if t2.CostUSD == nil {
		t.Fatal("第 2 轮 CostUSD 为 nil")
	}
	assertLedgerCostNear(t, "第 2 轮订阅等值美元（含 Carbon 3x）", *t2.CostUSD, cMain2+cCarb+cNest)

	// 3. 第 5 轮包含 flash-worker（独立按 Hydrogen 计价）+ CHECKPOINT（含思考 200）+ 主步 + regSubID（按 spawnStepIndex 归属）
	t5 := snap.Turns[4]
	wantT5Tok := usage.Tokens{
		Input:     4000 + 8000 + 5000 + 50000,
		CacheRead: 20000 + 400000 + 60000 + 200000,
		Output:    500 + 6000 + 800 + 5000,
	}
	if t5.Tokens != wantT5Tok {
		t.Fatalf("第 5 轮 Tokens = %+v, want %+v", t5.Tokens, wantT5Tok)
	}
	if t5.ThoughtTokens != 200+300+1000 {
		t.Fatalf("第 5 轮 ThoughtTokens = %d, want 1500", t5.ThoughtTokens)
	}
	cWorker, _ := usage.EstimateSubscriptionCost("agy", "gemini-flash-worker-agy", "standard", usage.TokenCounts{FreshInput: 4000, CachedInput: 20000, Output: 500}, at, false)
	cCP, _ := usage.EstimateSubscriptionCost("agy", "gemini-4-neon", "standard", usage.TokenCounts{FreshInput: 8000, CachedInput: 400000, Output: 6000}, at, false)
	cMain5, _ := usage.EstimateSubscriptionCost("agy", "gemini-4-neon-xhigh", "standard", usage.TokenCounts{FreshInput: 5000, CachedInput: 60000, Output: 800}, at, false)
	cReg, _ := usage.EstimateSubscriptionCost("agy", "gemini-helium-tiered-high", "standard", usage.TokenCounts{FreshInput: 50000, CachedInput: 200000, Output: 5000}, at, false)
	if t5.CostUSD == nil {
		t.Fatal("第 5 轮 CostUSD 为 nil")
	}
	assertLedgerCostNear(t, "第 5 轮订阅等值美元（含 CHECKPOINT + flash-worker + spawnStepIndex 子代理）", *t5.CostUSD, cWorker+cCP+cMain5+cReg)
	if snap.Compactions != 1 {
		t.Fatalf("Compactions = %d, want 1", snap.Compactions)
	}

	// 4. 跨多轮 /swarm 成员落在 Background，不污染第 56 轮
	if snap.Background == nil {
		t.Fatal("swarm 成员应落在 Background，不应为空")
	}
	wantBgTok := usage.Tokens{Input: 30000, CacheRead: 300000, Output: 3000}
	if snap.Background.Tokens != wantBgTok || snap.Background.ThoughtTokens != 800 {
		t.Fatalf("Background = %+v, want tokens=%+v thought=800", snap.Background, wantBgTok)
	}
	cSwarm, _ := usage.EstimateSubscriptionCost("agy", "gemini-4-neon-high", "standard", usage.TokenCounts{FreshInput: 30000, CachedInput: 300000, Output: 3000}, at, false)
	assertLedgerCostNear(t, "Background 费用", *snap.Background.CostUSD, cSwarm)
	if snap.Turns[totalTurns-1].Tokens.Input != 2000 {
		t.Fatalf("第 56 轮不应混入 swarm 成员用量：%+v", snap.Turns[totalTurns-1].Tokens)
	}

	// 5. 强不变量：Total == sum(Turns) + Background，且与 ScanTranscriptUsage（usagestats）同口径一致
	u := assertSnapshotTotalInvariant(t, snap)

	// 验证 ScanTranscriptUsage 也纳入了 CHECKPOINT，且全树步金额总和 == u.TotalCost
	var scanCost float64
	for _, cid := range []string{rootID, carbonSubID, nestedSubID, regSubID, swarmAlphaID} {
		res, err := ScanTranscriptUsage(agyDir, TranscriptPath(agyDir, cid), TranscriptUsageState{})
		if err != nil {
			t.Fatalf("ScanTranscriptUsage(%s): %v", cid, err)
		}
		for _, st := range res.Steps {
			bm := st.Model
			if st.IsWorkerModel && st.RawModel == "gemini-flash-worker-agy" {
				bm = st.RawModel
			}
			usd, ok := usage.EstimateSubscriptionCost("agy", bm, "standard", usage.TokenCounts{
				FreshInput:   st.FreshInputTokens,
				CachedInput:  st.CachedInputTokens,
				CacheWrite5m: st.CacheWrite5mTokens,
				CacheWrite1h: st.CacheWrite1hTokens,
				Output:       st.OutputTokens,
			}, time.UnixMicro(int64(st.Ts*1e6)), false)
			if !ok {
				t.Fatalf("unpriced step model %q", bm)
			}
			scanCost += usd
		}
	}
	assertLedgerCostNear(t, "SessionLedger 与 ScanTranscriptUsage 全树总费用必须一分不差", *u.TotalCost, scanCost)

	// 6. 与 ReadTimeline().SessionLedger / ConversationUsage 结果完全一致
	tl, err := ReadTimeline(rootPath)
	if err != nil {
		t.Fatal(err)
	}
	snapFromTL := tl.SessionLedger(agyDir, rootPath)
	if snapFromTL == nil || len(snapFromTL.Turns) != len(snap.Turns) {
		t.Fatalf("Timeline.SessionLedger 轮数不一致：%+v", snapFromTL)
	}
	uTL := assertSnapshotTotalInvariant(t, snapFromTL)
	if uTL.Total != u.Total || uTL.TotalThoughtTokens != u.TotalThoughtTokens {
		t.Fatalf("Timeline.SessionLedger 与 ReadSession 不一致：tl=%+v live=%+v", uTL.Total, u.Total)
	}

	snapConv, histConv := tl.ConversationUsage(agyDir, rootPath)
	histRef := tl.HistoryUsage(agyDir, rootPath)
	if snapConv == nil || len(snapConv.Turns) != len(snap.Turns) {
		t.Fatalf("Timeline.ConversationUsage 轮数不一致：%+v", snapConv)
	}
	if histConv.MainTotal != histRef.MainTotal || histConv.MainCacheWrite != histRef.MainCacheWrite || histConv.MainThought != histRef.MainThought || histConv.ChildThought != histRef.ChildThought {
		t.Fatalf("ConversationUsage 与 HistoryUsage 主/子汇总不一致：got=%+v want=%+v", histConv, histRef)
	}
	if len(histConv.ByCall) != len(histRef.ByCall) || len(histConv.ChildModels) != len(histRef.ChildModels) {
		t.Fatalf("ConversationUsage 与 HistoryUsage 模型映射不一致：got=%+v want=%+v", histConv, histRef)
	}
}

func TestSessionLedgerIncrementalScanAndSteerSplit(t *testing.T) {
	agyDir := t.TempDir()
	sid := "66666666-bbbb-4666-8666-666666666666"
	t0 := time.Date(2026, 12, 23, 12, 54, 27, 0, time.UTC)

	trPath := writeTestTranscript(t, agyDir, sid,
		fmt.Sprintf(`{"step_index":0,"source":"USER_EXPLICIT","type":"USER_INPUT","status":"DONE","created_at":"%s","content":"<USER_REQUEST>\nT1\n</USER_REQUEST>"}`, t0.Format(time.RFC3339)),
		fmt.Sprintf(`{"step_index":1,"source":"MODEL","type":"PLANNER_RESPONSE","status":"DONE","created_at":"%s","model":"gemini-4-neon-xhigh","input_tokens":15000,"cache_read_tokens":470000,"output_tokens":7000}`, t0.Add(5*time.Second).Format(time.RFC3339)),
	)
	writeTestConvTelemetryDBTyped(t, agyDir, sid, map[int64][]byte{
		0: protoGenMeta("gemini-4-neon", "Gemini Neon (XHigh)", nil),
	}, map[int64]testConvDBStepRow{
		1: {stepType: 15, meta: protoStepMeta(t0.Add(5*time.Second).UnixMilli(), t0.Add(7*time.Second).UnixMilli(), t0.Add(15*time.Second).UnixMilli(), protoUsage(15000, 7000, 470000, 3000, 4000), 0, sid)},
	})

	reader := NewSessionLedgerReader()
	s1 := reader.ReadSession(agyDir, sid)
	if s1 == nil || len(s1.Turns) != 1 || s1.Turns[0].Tokens.Input != 15000 || s1.Turns[0].ThoughtTokens != 3000 {
		t.Fatalf("首读账本异常：%+v", s1)
	}

	// 追加 steer 注入的 T2 与 T3（同时向 conv.db 增量写新步）
	t1 := t0.Add(74 * time.Second)
	t2 := t0.Add(376 * time.Second)
	f, err := os.OpenFile(trPath, os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		t.Fatal(err)
	}
	_, err = f.WriteString("\n" +
		fmt.Sprintf(`{"step_index":2,"source":"USER_EXPLICIT","type":"USER_INPUT","status":"DONE","created_at":"%s","content":"<USER_REQUEST>\nT2 steer\n</USER_REQUEST>"}`, t1.Format(time.RFC3339)) + "\n" +
		fmt.Sprintf(`{"step_index":3,"source":"MODEL","type":"PLANNER_RESPONSE","status":"DONE","created_at":"%s","model":"gemini-4-neon-xhigh","input_tokens":142000,"cache_read_tokens":1350000,"output_tokens":18000}`, t1.Add(30*time.Second).Format(time.RFC3339)) + "\n" +
		fmt.Sprintf(`{"step_index":4,"source":"USER_EXPLICIT","type":"USER_INPUT","status":"DONE","created_at":"%s","content":"<USER_REQUEST>\nT3 steer\n</USER_REQUEST>"}`, t2.Format(time.RFC3339)) + "\n" +
		fmt.Sprintf(`{"step_index":5,"source":"MODEL","type":"PLANNER_RESPONSE","status":"DONE","created_at":"%s","model":"gemini-4-neon-xhigh","input_tokens":126000,"cache_read_tokens":5190000,"output_tokens":52000}`, t2.Add(8*time.Second).Format(time.RFC3339)) + "\n")
	_ = f.Close()
	if err != nil {
		t.Fatal(err)
	}
	writeTestConvTelemetryDBTyped(t, agyDir, sid, map[int64][]byte{
		0: protoGenMeta("gemini-4-neon", "Gemini Neon (XHigh)", nil),
	}, map[int64]testConvDBStepRow{
		3: {stepType: 15, meta: protoStepMeta(t1.Add(30*time.Second).UnixMilli(), t1.Add(34*time.Second).UnixMilli(), t1.Add(60*time.Second).UnixMilli(), protoUsage(142000, 18000, 1350000, 9000, 9000), 0, sid)},
		5: {stepType: 15, meta: protoStepMeta(t2.Add(8*time.Second).UnixMilli(), t2.Add(16*time.Second).UnixMilli(), t2.Add(68*time.Second).UnixMilli(), protoUsage(126000, 52000, 5190000, 35000, 17000), 0, sid)},
	})

	s2 := reader.ReadSession(agyDir, sid)
	if s2 == nil || len(s2.Turns) != 3 {
		t.Fatalf("增量追加 steer 后应精确拆为 3 轮，实际 %+v", s2)
	}
	if s2.Turns[0].Tokens.Input != 15000 || s2.Turns[1].Tokens.Input != 142000 || s2.Turns[2].Tokens.Input != 126000 {
		t.Fatalf("三轮输入 token 拆分错误：%+v", s2.Turns)
	}
	if s2.Turns[0].TurnID != "step-0" || s2.Turns[1].TurnID != "step-2" || s2.Turns[2].TurnID != "step-4" {
		t.Fatalf("TurnID 绑定错误：%+v", s2.Turns)
	}
	if s2.Turns[2].DurationMs == nil || *s2.Turns[2].DurationMs <= 0 {
		t.Fatalf("应由磁盘时间戳派生单轮耗时：%+v", s2.Turns[2])
	}
	assertSnapshotTotalInvariant(t, s2)
}

func TestSessionLedgerForkClonedStepsDeduped(t *testing.T) {
	agyDir := t.TempDir()
	parentID := "77777777-cccc-4777-8777-777777777777"
	childID := "88888888-cccc-4888-8888-888888888888"

	// step 1（普通回答）与 step 2（CHECKPOINT）均来自 parentID 分叉克隆，应全部跳过；仅保留 step 4
	writeTestConvTelemetryDBTyped(t, agyDir, childID, map[int64][]byte{
		0: protoGenMeta("gemini-4-neon", "Gemini Neon (XHigh)", nil),
	}, map[int64]testConvDBStepRow{
		1: {stepType: 15, meta: protoStepMeta(1_700_000_000_000, 1_700_000_001_000, 1_700_000_005_000, protoUsage(5000, 200, 50000, 50, 150), 0, parentID)},
		2: {stepType: 23, meta: protoStepMeta(1_700_000_006_000, 0, 1_700_000_009_000, protoUsage(9000, 3000, 400000, 100, 2900), 0, parentID)},
		4: {stepType: 15, meta: protoStepMeta(1_700_000_010_000, 1_700_000_012_000, 1_700_000_020_000, protoUsage(4000, 1000, 60000, 300, 700), 0, childID)},
	})
	trPath := writeTestTranscript(t, agyDir, childID,
		`{"step_index":0,"source":"USER_EXPLICIT","type":"USER_INPUT","status":"DONE","created_at":"2026-12-23T10:00:00Z","content":"<USER_REQUEST>\n父问题\n</USER_REQUEST>"}`,
		`{"step_index":1,"source":"MODEL","type":"PLANNER_RESPONSE","status":"DONE","created_at":"2026-12-23T10:00:01Z","model":"gemini-4-neon","input_tokens":5000,"cache_read_tokens":50000,"output_tokens":200}`,
		`{"step_index":2,"source":"SYSTEM","type":"CHECKPOINT","status":"DONE","created_at":"2026-12-23T10:00:06Z","input_tokens":9000,"cache_read_tokens":400000,"output_tokens":3000}`,
		`{"step_index":3,"source":"USER_EXPLICIT","type":"USER_INPUT","status":"DONE","created_at":"2026-12-23T10:00:10Z","content":"<USER_REQUEST>\n分支问题\n</USER_REQUEST>"}`,
		`{"step_index":4,"source":"MODEL","type":"PLANNER_RESPONSE","status":"DONE","created_at":"2026-12-23T10:00:10Z","model":"gemini-4-neon","input_tokens":4000,"cache_read_tokens":60000,"output_tokens":1000}`,
	)

	snap := NewSessionLedgerReader().ReadSession(agyDir, childID)
	if snap == nil || len(snap.Turns) != 1 || snap.Turns[0].TurnID != "step-3" {
		t.Fatalf("分支账本应跳过克隆自父会话的步骤和 CHECKPOINT，实际 %+v", snap)
	}
	if snap.Turns[0].Tokens != (usage.Tokens{Input: 4000, CacheRead: 60000, Output: 1000}) || snap.Turns[0].ThoughtTokens != 300 {
		t.Fatalf("分支账本 token 不符：%+v", snap.Turns[0])
	}
	if snap.Compactions != 0 {
		t.Fatalf("克隆自父会话的 CHECKPOINT 不应计入分支 Compactions，实际 %d", snap.Compactions)
	}

	res, err := ScanTranscriptUsage(agyDir, trPath, TranscriptUsageState{})
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Steps) != 1 || res.Steps[0].StepIndex != 4 {
		t.Fatalf("ScanTranscriptUsage 也应跳过克隆的 CHECKPOINT，实际 %+v", res.Steps)
	}
}
