package agystore

import (
	"context"
	"database/sql"
	"encoding/binary"
	"math"
	"os"
	"path/filepath"
	"testing"

	"github.com/dzshzx/Zeta/helper/usage"
	_ "modernc.org/sqlite"
)

func protoVarintField(num uint64, val uint64) []byte {
	var out []byte
	out = binary.AppendUvarint(out, num<<3)
	out = binary.AppendUvarint(out, val)
	return out
}

func protoBytesField(num uint64, payload []byte) []byte {
	var out []byte
	out = binary.AppendUvarint(out, (num<<3)|2)
	out = binary.AppendUvarint(out, uint64(len(payload)))
	out = append(out, payload...)
	return out
}

func protoTimestamp(ms int64) []byte {
	sec := uint64(ms / 1000)
	nanos := uint64((ms % 1000) * 1_000_000)
	var out []byte
	out = append(out, protoVarintField(1, sec)...)
	if nanos > 0 {
		out = append(out, protoVarintField(2, nanos)...)
	}
	return out
}

func protoUsage(inTok, outTok, cacheRead, thinking, visible int64) []byte {
	var out []byte
	if inTok > 0 {
		out = append(out, protoVarintField(2, uint64(inTok))...)
	}
	if outTok > 0 {
		out = append(out, protoVarintField(3, uint64(outTok))...)
	}
	if cacheRead > 0 {
		out = append(out, protoVarintField(5, uint64(cacheRead))...)
	}
	if thinking > 0 {
		out = append(out, protoVarintField(9, uint64(thinking))...)
	}
	if visible > 0 {
		out = append(out, protoVarintField(10, uint64(visible))...)
	}
	return out
}

func protoStepMeta(createdMs, firstTokMs, completedMs int64, u []byte, genIdx int64, originID string) []byte {
	var out []byte
	if createdMs > 0 {
		out = append(out, protoBytesField(1, protoTimestamp(createdMs))...)
	}
	if firstTokMs > 0 {
		out = append(out, protoBytesField(6, protoTimestamp(firstTokMs))...)
	}
	if completedMs > 0 {
		out = append(out, protoBytesField(7, protoTimestamp(completedMs))...)
	}
	if len(u) > 0 {
		out = append(out, protoBytesField(9, u)...)
	}
	var link []byte
	if genIdx >= 0 {
		link = append(link, protoVarintField(3, uint64(genIdx))...)
	}
	if originID != "" {
		link = append(link, protoBytesField(4, []byte(originID))...)
	}
	if len(link) > 0 {
		out = append(out, protoBytesField(20, link)...)
	}
	return out
}

func protoGenMeta(respModel, displayLabel string, u []byte) []byte {
	var f1 []byte
	if len(u) > 0 {
		f1 = append(f1, protoBytesField(4, u)...)
	}
	if respModel != "" {
		f1 = append(f1, protoBytesField(19, []byte(respModel))...)
	}
	if displayLabel != "" {
		f1 = append(f1, protoBytesField(21, []byte(displayLabel))...)
	}
	return protoBytesField(1, f1)
}

func writeTestConvTelemetryDB(t *testing.T, agyDir, sid string, gens map[int64][]byte, steps map[int64][]byte) {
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
	if _, err := db.Exec(`CREATE TABLE gen_metadata (idx INTEGER PRIMARY KEY, data BLOB);
		CREATE TABLE steps (idx INTEGER PRIMARY KEY, step_type INTEGER, status INTEGER, step_format INTEGER, metadata BLOB, step_payload BLOB);`); err != nil {
		t.Fatal(err)
	}
	for idx, data := range gens {
		if _, err := db.Exec(`INSERT INTO gen_metadata(idx, data) VALUES (?, ?)`, idx, data); err != nil {
			t.Fatal(err)
		}
	}
	for idx, meta := range steps {
		if _, err := db.Exec(`INSERT INTO steps(idx, step_type, status, step_format, metadata) VALUES (?, 15, 3, 0, ?)`, idx, meta); err != nil {
			t.Fatal(err)
		}
	}
}

func TestConvDBTelemetryEnrichesHistoryAndDeduplicatesFork(t *testing.T) {
	agyDir := t.TempDir()
	parentID := "aaaaaaaa-1111-2222-3333-444444444444"
	childID := "bbbbbbbb-1111-2222-3333-444444444444"

	// step 1 属于分叉克隆自 parentID；step 3 属于本会话（含精确 TTFT 2s、端到端 10s、思考 300、可见 700、真实上游模型 gemini-4-neon）
	writeTestConvTelemetryDB(t, agyDir, childID,
		map[int64][]byte{
			0: protoGenMeta("gemini-4-neon", "Gemini Neon (XHigh)", nil),
		},
		map[int64][]byte{
			1: protoStepMeta(1_700_000_000_000, 1_700_000_001_000, 1_700_000_005_000,
				protoUsage(5000, 200, 50000, 50, 150), 0, parentID),
			3: protoStepMeta(1_700_000_010_000, 1_700_000_012_000, 1_700_000_020_000,
				protoUsage(4000, 1000, 60000, 300, 700), 0, childID),
		},
	)

	trPath := writeTestTranscript(t, agyDir, childID,
		`{"step_index":0,"source":"USER","type":"USER_INPUT","status":"DONE","created_at":"2026-12-20T10:00:00Z","content":"父问题"}`,
		`{"step_index":1,"source":"MODEL","type":"PLANNER_RESPONSE","status":"DONE","created_at":"2026-12-20T10:00:01Z","model":"gemini-4-neon","input_tokens":5000,"cache_read_tokens":50000,"output_tokens":200,"thought_tokens":50,"content":"父答复"}`,
		`{"step_index":2,"source":"USER","type":"USER_INPUT","status":"DONE","created_at":"2026-12-20T10:00:10Z","content":"新分支问题"}`,
		// 故意省略 thought_tokens 和真实模型（写内部 worker 别名），验证由 conv.db 补齐
		`{"step_index":3,"source":"MODEL","type":"PLANNER_RESPONSE","status":"DONE","created_at":"2026-12-20T10:00:10Z","model":"gemini-default","input_tokens":4000,"cache_read_tokens":60000,"cache_write_5m_tokens":150,"output_tokens":1000,"content":"新分支答复"}`,
	)

	// 1. ReadTimeline + usage.Tracker 恢复历史 TTFT、端到端 tok/s、ThoughtTokens 与 CacheWrite
	tl, err := ReadTimeline(trPath)
	if err != nil {
		t.Fatalf("ReadTimeline err: %v", err)
	}
	meter := usage.New()
	for _, ev := range tl.Events {
		if len(ev.Raw) > 0 {
			meter.ObserveHistory(ev.Raw)
		} else if ev.Type == "user" {
			meter.BeginHistoryTurn(ev.UUID)
		}
	}
	meter.FinishHistory()
	snap := meter.Snapshot(nil)
	if len(snap.Turns) != 2 {
		t.Fatalf("len(Turns) = %d, want 2", len(snap.Turns))
	}
	t2 := snap.Turns[1]
	if t2.Model != "gemini-4-neon" {
		t.Fatalf("t2.Model = %q, want gemini-4-neon", t2.Model)
	}
	if t2.ThoughtTokens != 300 || t2.Tokens.CacheWrite != 150 {
		t.Fatalf("t2 thought/cacheWrite = (%d, %d), want (300, 150)", t2.ThoughtTokens, t2.Tokens.CacheWrite)
	}
	if ttft := t2.AvgTTFTMs(); ttft == nil || *ttft != 2000 {
		t.Fatalf("t2 TTFT = %v, want 2000", ttft)
	}
	// 1000 tokens / 10.0s = 100 tok/s
	if tps := t2.TokensPerSecond(); tps == nil || math.Abs(*tps-100.0) > 0.01 {
		t.Fatalf("t2 tok/s = %v, want 100.0", tps)
	}

	// 2. ReadSession（磁盘累计）与 ExtractStepsUsage（全局账单）必须按 originCascadeId 跳过 step 1，避免 fork 重复计费
	su := NewUsageReader().ReadSession(agyDir, childID)
	if su == nil {
		t.Fatal("ReadSession returned nil")
	}
	if su.MainTotal != [3]int64{4000, 1000, 60000} || su.MainCacheWrite != 150 || su.MainThoughtTokens != 300 {
		t.Fatalf("ReadSession fork dedup mismatch: %+v", su)
	}

	res, err := ScanTranscriptUsage(agyDir, trPath, TranscriptUsageState{})
	if err != nil {
		t.Fatalf("ScanTranscriptUsage err: %v", err)
	}
	if len(res.Steps) != 1 || res.Steps[0].StepIndex != 3 {
		t.Fatalf("ScanTranscriptUsage 应过滤克隆父步 step 1，实际: %+v", res.Steps)
	}
	if res.Steps[0].Model != "gemini-4-neon" || res.Steps[0].ReasoningTokens != 300 || res.Steps[0].CacheWrite5mTokens != 150 {
		t.Fatalf("ScanTranscriptUsage 补全不符: %+v", res.Steps[0])
	}
}

func TestConvDBTelemetryCorruptFailOpen(t *testing.T) {
	agyDir := t.TempDir()
	sid := "cccccccc-1111-2222-3333-444444444444"
	dbPath := convDBPath(agyDir, sid)
	if err := os.MkdirAll(filepath.Dir(dbPath), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(dbPath, []byte("not-a-sqlite-db"), 0o600); err != nil {
		t.Fatal(err)
	}
	if got, ok := readConvDBTelemetry(agyDir, sid); got != nil || !ok {
		t.Fatalf("损坏数据库应 fail-open 返回 (nil, true)，实际 (%+v, %v)", got, ok)
	}
}

func TestConvDBTelemetryTransientLockSkipsCacheAndCursorAdvance(t *testing.T) {
	agyDir := t.TempDir()
	parentID := "dddddddd-1111-2222-3333-444444444444"
	childID := "eeeeeeee-1111-2222-3333-444444444444"
	writeTestConvTelemetryDB(t, agyDir, childID, map[int64][]byte{
		1: protoGenMeta("gemini-4-neon", "", nil),
	}, map[int64][]byte{
		1: protoStepMeta(1_700_000_000_000, 1_700_000_001_000, 1_700_000_004_000, protoUsage(5000, 800, 20000, 200, 600), 1, parentID),
		3: protoStepMeta(1_700_000_010_000, 1_700_000_011_500, 1_700_000_015_000, protoUsage(4000, 1000, 60000, 300, 700), 1, ""),
	})
	trPath := TranscriptPath(agyDir, childID)
	if err := os.MkdirAll(filepath.Dir(trPath), 0o755); err != nil {
		t.Fatal(err)
	}
	content := `{"step_index":1,"type":"PLANNER_RESPONSE","model":"gemini-default","input_tokens":5000,"output_tokens":800,"cache_read_tokens":20000,"created_at":"2026-04-01T10:00:00Z"}` + "\n" +
		`{"step_index":3,"type":"PLANNER_RESPONSE","model":"gemini-default","input_tokens":4000,"output_tokens":1000,"cache_read_tokens":60000,"created_at":"2026-04-01T10:00:10Z"}` + "\n"
	if err := os.WriteFile(trPath, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}

	// 持有排他锁模拟 Antigravity 正在写 conv.db 造成 SQLITE_BUSY 瞬时失败。
	lockDB, err := sql.Open("sqlite", convDBPath(agyDir, childID))
	if err != nil {
		t.Fatal(err)
	}
	defer lockDB.Close()
	if _, err := lockDB.Exec(`BEGIN EXCLUSIVE`); err != nil {
		t.Fatal(err)
	}

	ur := NewUsageReader()
	degraded := ur.ReadSession(agyDir, childID)
	if degraded == nil || degraded.MainTotal != [3]int64{9000, 1800, 80000} {
		t.Fatalf("持锁期应返回未去重降级读数，实际 %+v", degraded)
	}
	if _, err := ScanTranscriptUsage(agyDir, trPath, TranscriptUsageState{}); err == nil {
		t.Fatal("持锁期 ScanTranscriptUsage 应返回瞬时错误以阻止推进游标")
	}

	// 释放排他锁后（文件 stat 未变），UsageReader 不得命中降级缓存，ScanTranscriptUsage 可正常去重补齐。
	if _, err := lockDB.Exec(`ROLLBACK`); err != nil {
		t.Fatal(err)
	}
	recovered := ur.ReadSession(agyDir, childID)
	if recovered == nil || recovered.MainTotal != [3]int64{4000, 1000, 60000} || recovered.MainThoughtTokens != 300 {
		t.Fatalf("解锁后 UsageReader 仍命中降级缓存或未去重: %+v", recovered)
	}
	res, err := ScanTranscriptUsage(agyDir, trPath, TranscriptUsageState{})
	if err != nil {
		t.Fatalf("解锁后 ScanTranscriptUsage 应成功，实际 %v", err)
	}
	if len(res.Steps) != 1 || res.Steps[0].StepIndex != 3 || res.Steps[0].ReasoningTokens != 300 || !res.State.Scanned {
		t.Fatalf("解锁后 ScanTranscriptUsage 应去重并推进游标: %+v", res)
	}
}

func TestParseProtoTimestampMsBounds(t *testing.T) {
	if got := parseProtoTimestampMs(append(protoVarintField(1, uint64(math.MaxInt64/1000)+1), protoVarintField(2, 0)...)); got != 0 {
		t.Fatalf("溢出 sec 应返回 0，实际 %d", got)
	}
	if got := parseProtoTimestampMs(append(protoVarintField(1, 1_700_000_000), protoVarintField(2, 1_000_000_000)...)); got != 0 {
		t.Fatalf("越界 nanos 应返回 0，实际 %d", got)
	}
	if got := parseProtoTimestampMs(append(protoVarintField(1, 1_700_000_000), protoVarintField(2, 500_000_000)...)); got != 1_700_000_000_500 {
		t.Fatalf("合法时间戳解析不符: got %d", got)
	}
}

func TestConvDBTelemetryIncrementalHandlesSkippedSteps(t *testing.T) {
	agyDir := t.TempDir()
	sid := "ffffffff-1111-2222-3333-444444444444"
	writeTestConvTelemetryDB(t, agyDir, sid,
		map[int64][]byte{
			0: protoGenMeta("gemini-4-neon", "Gemini Neon (High)", nil),
		},
		map[int64][]byte{
			1:  protoStepMeta(1_700_000_000_000, 1_700_000_001_000, 1_700_000_005_000, protoUsage(1000, 200, 5000, 50, 150), 0, sid),
			2:  nil, // 空 metadata 步（如失败/占位步），不应让后续增量查询退化为全表扫描
			10: protoStepMeta(1_700_000_010_000, 1_700_000_011_000, 1_700_000_015_000, protoUsage(2000, 300, 8000, 80, 220), 0, sid),
		},
	)

	cache := NewSharedCache()
	prev, ok := cache.readConvDBTelemetry(agyDir, sid)
	if !ok || prev == nil {
		t.Fatalf("首读失败: (%+v, %v)", prev, ok)
	}
	if _, skipped := prev.skippedSteps[2]; !skipped {
		t.Fatalf("step 2 应被记录到 skippedSteps: %+v", prev.skippedSteps)
	}

	// 追加新步 step 12（此时 fromIdx=6，空步 step 2 已落在历史区间 idx < 6）。
	dbPath := convDBPath(agyDir, sid)
	db, err := sql.Open("sqlite", dbPath)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO steps(idx, step_type, status, step_format, metadata) VALUES (?, 15, 3, 0, ?)`,
		12, protoStepMeta(1_700_000_020_000, 1_700_000_021_000, 1_700_000_025_000, protoUsage(3000, 400, 9000, 100, 300), 0, sid)); err != nil {
		db.Close()
		t.Fatal(err)
	}
	db.Close()

	// 直接校验增量路径命中（不回退全表扫描）且保留 step 1/10 并合入 step 12。
	_, dbStat, walStat := statConvDBPair(agyDir, sid)
	roDB, err := openConvDBReadOnly(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	defer roDB.Close()
	inc, outcome := loadConvDBTelemetryIncremental(context.Background(), roDB, sid, prev, dbStat, walStat)
	if outcome != convDBTelemetryOK || inc == nil {
		t.Fatalf("含历史空步的增量查询不应回退全表扫描: inc=%+v outcome=%v", inc, outcome)
	}
	if st12, ok := inc.Step(12); !ok || st12.InputTokens != 3000 || st12.ThinkingTokens != 100 {
		t.Fatalf("step 12 未正确增量合入: %+v ok=%v", st12, ok)
	}
	if st1, ok := inc.Step(1); !ok || st1.InputTokens != 1000 {
		t.Fatalf("历史 step 1 丢失: %+v ok=%v", st1, ok)
	}
	if _, skipped := inc.skippedSteps[2]; !skipped {
		t.Fatalf("历史空步 step 2 应在 skippedSteps 中保留: %+v", inc.skippedSteps)
	}

	// 1. 历史区间（idx=2 < fromIdx=8）的空步原地补写完整 metadata：增量路径必须感知长度变化并回退全表重读。
	wdb, err := sql.Open("sqlite", dbPath)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := wdb.Exec(`UPDATE steps SET metadata = ? WHERE idx = 2`,
		protoStepMeta(1_700_000_002_000, 1_700_000_003_000, 1_700_000_006_000, protoUsage(4444, 555, 6666, 77, 478), 0, sid)); err != nil {
		wdb.Close()
		t.Fatal(err)
	}
	wdb.Close()

	_, dbStat2, walStat2 := statConvDBPair(agyDir, sid)
	roDB2, err := openConvDBReadOnly(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	if inc2, out2 := loadConvDBTelemetryIncremental(context.Background(), roDB2, sid, inc, dbStat2, walStat2); out2 != convDBTelemetryOK || inc2 != nil {
		roDB2.Close()
		t.Fatalf("历史空步原地更新后增量路径应返回 (nil, OK) 触发全表回退: inc2=%+v out2=%v", inc2, out2)
	}
	roDB2.Close()

	fullAfterStepUpdate, ok := cache.readConvDBTelemetry(agyDir, sid)
	if !ok || fullAfterStepUpdate == nil {
		t.Fatalf("历史步更新后读缓存失败: (%+v, %v)", fullAfterStepUpdate, ok)
	}
	if st2, ok := fullAfterStepUpdate.Step(2); !ok || st2.InputTokens != 4444 || st2.ThinkingTokens != 77 {
		t.Fatalf("历史步原地补写未被全表回退读出: %+v ok=%v", st2, ok)
	}

	// 2. gen_metadata 中 idx <= prev.maxGenIdx（如 idx=0）原地补写新模型：同样必须回退全表扫描。
	wdb2, err := sql.Open("sqlite", dbPath)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := wdb2.Exec(`UPDATE gen_metadata SET data = ? WHERE idx = 0`,
		protoGenMeta("gemini-4-carbon-high-updated", "Gemini Carbon (High)", nil)); err != nil {
		wdb2.Close()
		t.Fatal(err)
	}
	wdb2.Close()

	_, dbStat3, walStat3 := statConvDBPair(agyDir, sid)
	roDB3, err := openConvDBReadOnly(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	if inc3, out3 := loadConvDBTelemetryIncremental(context.Background(), roDB3, sid, fullAfterStepUpdate, dbStat3, walStat3); out3 != convDBTelemetryOK || inc3 != nil {
		roDB3.Close()
		t.Fatalf("gen_metadata 原地更新后增量路径应触发全表回退: inc3=%+v out3=%v", inc3, out3)
	}
	roDB3.Close()

	fullAfterGenUpdate, ok := cache.readConvDBTelemetry(agyDir, sid)
	if !ok || fullAfterGenUpdate == nil {
		t.Fatalf("gen_metadata 更新后读缓存失败: (%+v, %v)", fullAfterGenUpdate, ok)
	}
	if st1, ok := fullAfterGenUpdate.Step(1); !ok || st1.ResponseModel != "gemini-4-carbon-high-updated" {
		t.Fatalf("gen_metadata 原地更新未刷新 ResponseModel: %+v ok=%v", st1, ok)
	}
}
