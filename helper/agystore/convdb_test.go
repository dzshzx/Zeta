package agystore

import (
	"database/sql"
	"encoding/binary"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/dzshzx/Zeta/helper/internal/fsutil"
	"github.com/dzshzx/Zeta/helper/sessionproto"
)

func pbTag(fieldNum uint64, wireType uint64) []byte {
	var buf [binary.MaxVarintLen64]byte
	n := binary.PutUvarint(buf[:], (fieldNum<<3)|wireType)
	return buf[:n]
}

func pbBytes(fieldNum uint64, data []byte) []byte {
	var out []byte
	out = append(out, pbTag(fieldNum, 2)...)
	var buf [binary.MaxVarintLen64]byte
	n := binary.PutUvarint(buf[:], uint64(len(data)))
	out = append(out, buf[:n]...)
	out = append(out, data...)
	return out
}

func pbString(fieldNum uint64, s string) []byte {
	return pbBytes(fieldNum, []byte(s))
}

func buildPlannerPayload(thinking, response string, tools ...liveToolCall) []byte {
	var body []byte
	if response != "" {
		body = append(body, pbString(1, response)...)
	}
	if thinking != "" {
		body = append(body, pbString(3, thinking)...)
	}
	for _, tc := range tools {
		var tb []byte
		if tc.id != "" {
			tb = append(tb, pbString(1, tc.id)...)
		}
		if tc.name != "" {
			tb = append(tb, pbString(2, tc.name)...)
		}
		if tc.args != "" {
			tb = append(tb, pbString(3, tc.args)...)
		}
		body = append(body, pbBytes(7, tb)...)
	}
	var top []byte
	top = append(top, pbTag(1, 0)...)
	top = append(top, 42) // 无关 varint 字段
	top = append(top, pbBytes(20, body)...)
	return top
}

func openTestConvWAL(t *testing.T, dbPath string) *sql.DB {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(dbPath), 0o755); err != nil {
		t.Fatal(err)
	}
	db, err := sql.Open("sqlite", "file:"+filepath.ToSlash(dbPath)+"?_pragma=journal_mode(WAL)&_pragma=synchronous(NORMAL)")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	_, err = db.Exec(`CREATE TABLE IF NOT EXISTS steps (idx INTEGER PRIMARY KEY, step_type INTEGER, status INTEGER, step_format INTEGER, step_payload BLOB)`)
	if err != nil {
		t.Fatal(err)
	}
	return db
}

func insertConvStep(t *testing.T, db *sql.DB, idx, stepType, status, stepFormat int64, payload []byte) {
	t.Helper()
	_, err := db.Exec(
		`INSERT OR REPLACE INTO steps (idx, step_type, status, step_format, step_payload) VALUES (?, ?, ?, ?, ?)`,
		idx, stepType, status, stepFormat, payload,
	)
	if err != nil {
		t.Fatal(err)
	}
}

func TestParseLivePlannerStepAndFailOpen(t *testing.T) {
	t.Run("正常解析 thinking/response/toolCalls 与非法 UTF-8 容错", func(t *testing.T) {
		raw := buildPlannerPayload(
			"正在核对索引边界\xff",
			"准备汇总结论",
			liveToolCall{id: "tc-1", name: "read_file", args: `{"Path":"/repo/helper/agystore/convdb.go"}`},
		)
		step, ok := parseLivePlannerStep(raw)
		if !ok {
			t.Fatal("parseLivePlannerStep returned false")
		}
		if !strings.HasPrefix(step.thinking, "正在核对索引边界") || !utf8.ValidString(step.thinking) {
			t.Fatalf("unexpected thinking: %q", step.thinking)
		}
		if step.response != "准备汇总结论" {
			t.Fatalf("unexpected response: %q", step.response)
		}
		if len(step.toolCalls) != 1 || step.toolCalls[0].id != "tc-1" || step.toolCalls[0].name != "read_file" {
			t.Fatalf("unexpected toolCalls: %+v", step.toolCalls)
		}
	})

	t.Run("畸形与未知 wire type 静默 fail-open 且不 panic", func(t *testing.T) {
		cases := [][]byte{
			nil,
			{},
			{0xff, 0xff}, // 截断 varint
			{0x03},       // wire type 3 (deprecated group)
			{0x04},       // wire type 4
			{0x06},       // invalid wire type 6
			{0x00, 0x01}, // field num 0
			append(pbTag(20, 2), 0xff, 0xff, 0xff, 0xff, 0x0f), // 超大 length-delimited
			append(pbTag(20, 2), 5, 'a', 'b'),                  // 长度越界
			pbString(99, "no field 20"),                        // 缺顶层 field 20
			pbBytes(20, []byte{0x12, 0x7f}),                    // field 20 内长度越界
			pbBytes(20, pbBytes(7, []byte{0x0a, 0x7f})),        // ToolCall 内长度越界
		}
		for i, c := range cases {
			if _, ok := parseLivePlannerStep(c); ok {
				t.Fatalf("case %d unexpectedly succeeded for %x", i, c)
			}
		}
	})
}

func TestConvDBWALOverlayCacheAndStall(t *testing.T) {
	const convID = "81000000-0000-4000-8000-000000000001"
	agyDir := t.TempDir()
	dbPath := convDBPath(agyDir, convID)
	trPath := TranscriptPath(agyDir, convID)

	base := time.Date(2026, 12, 21, 5, 0, 0, 0, time.UTC)
	writeTestFile(t, trPath, `{"step_index":0,"type":"USER_INPUT","status":"DONE","created_at":"2026-12-21T04:59:00Z","content":"run"}`+"\n")
	oldTime := base.Add(-2 * time.Minute)
	if err := os.Chtimes(trPath, oldTime, oldTime); err != nil {
		t.Fatal(err)
	}

	writer := openTestConvWAL(t, dbPath)
	insertConvStep(t, writer, 3, convDBStepTypePlanner, convDBStepStatusActive, convDBStepFormatProto,
		buildPlannerPayload("正在排查缓存穿透路径", ""))
	if err := os.Chtimes(dbPath, base, base); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(dbPath + "-wal"); err == nil {
		_ = os.Chtimes(dbPath+"-wal", base, base)
	}

	cache := NewSharedCache()
	orig, _ := cache.ReadTranscriptSummary(agyDir, convID)
	if orig == nil {
		t.Fatal("expected transcript summary")
	}
	origActivity := orig.Activity
	origMtime := orig.MtimeNs

	trStat := fsutil.StatFile(trPath)
	// 1. 首次叠加：显示思考预览，返回 20s 唤醒时间，且不修改缓存中的 orig。
	got, nextAt := cache.overlayLiveConvDB(agyDir, convID, orig, trStat, base, nil)
	if got == orig {
		t.Fatal("overlayLiveConvDB must copy transcriptSummary, not mutate in place")
	}
	if orig.Activity != origActivity || orig.MtimeNs != origMtime {
		t.Fatalf("cached transcriptSummary was mutated: %+v", orig)
	}
	if got.Activity != "正在排查缓存穿透路径" || got.ActivityKind != "thinking" || got.Steps != 4 || got.Idle {
		t.Fatalf("unexpected overlaid summary: %+v", got)
	}
	if !nextAt.Equal(base.Add(convDBThinkingStallAfter)) {
		t.Fatalf("nextAt = %v, want %v", nextAt, base.Add(convDBThinkingStallAfter))
	}

	// 2. 停涨 19s：仍显示思考句，保留唤醒时间。
	got19, next19 := cache.overlayLiveConvDB(agyDir, convID, orig, trStat, base.Add(19*time.Second), nil)
	if got19.Activity != "正在排查缓存穿透路径" || !next19.Equal(base.Add(convDBThinkingStallAfter)) {
		t.Fatalf("at 19s got=%+v next=%v", got19, next19)
	}

	// 3. 停涨 >=20s：切换为本地化「整理结果中」/「Preparing output」。
	got20, next20 := cache.overlayLiveConvDB(agyDir, convID, orig, trStat, base.Add(20*time.Second), nil)
	if got20.Activity != "整理结果中" || got20.ActivityMsg == nil || got20.ActivityMsg.In("en") != "Preparing output" {
		t.Fatalf("at 20s unexpected stall text: activity=%q msg=%+v", got20.Activity, got20.ActivityMsg)
	}
	if !next20.IsZero() {
		t.Fatalf("at 20s expected zero nextAt, got %v", next20)
	}

	// 4. db mtime 变化但内容签名未推进：contentChangedAt 不漂移（避免假活掩盖真卡住 >10m）。
	later := base.Add(11 * time.Minute)
	if err := os.Chtimes(dbPath, later, later); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(dbPath + "-wal"); err == nil {
		_ = os.Chtimes(dbPath+"-wal", later, later)
	}
	gotSameSig, _ := cache.overlayLiveConvDB(agyDir, convID, orig, trStat, later, nil)
	if gotSameSig.MtimeNs != base.UnixNano() {
		t.Fatalf("unchanged WAL signature must not advance MtimeNs: got=%d want=%d", gotSameSig.MtimeNs, base.UnixNano())
	}

	// 5. 内容签名推进（思考变长）：MtimeNs 更新且重新回到思考句 + 新 20s 唤醒。
	insertConvStep(t, writer, 3, convDBStepTypePlanner, convDBStepStatusActive, convDBStepFormatProto,
		buildPlannerPayload("正在排查缓存穿透路径，继续核对 WAL 门控", ""))
	gotGrown, nextGrown := cache.overlayLiveConvDB(agyDir, convID, orig, trStat, later, nil)
	if gotGrown.MtimeNs != later.UnixNano() {
		t.Fatalf("advanced WAL signature should update MtimeNs: got=%d want=%d", gotGrown.MtimeNs, later.UnixNano())
	}
	if !strings.Contains(gotGrown.Activity, "继续核对 WAL 门控") || gotGrown.ActivityMsg != nil {
		t.Fatalf("unexpected grown activity: %+v", gotGrown)
	}
	if !nextGrown.Equal(later.Add(convDBThinkingStallAfter)) {
		t.Fatalf("nextGrown = %v, want %v", nextGrown, later.Add(convDBThinkingStallAfter))
	}

	// 6. 优先级：ToolCalls > Response > Thinking。
	insertConvStep(t, writer, 3, convDBStepTypePlanner, convDBStepStatusActive, convDBStepFormatProto,
		buildPlannerPayload("thinking", "这是正在输出的回复摘要"))
	gotResp, _ := cache.overlayLiveConvDB(agyDir, convID, orig, trStat, later.Add(time.Second), nil)
	if gotResp.Activity != "这是正在输出的回复摘要" || gotResp.ActivityKind != "responding" {
		t.Fatalf("expected response activity, got %+v", gotResp)
	}

	insertConvStep(t, writer, 3, convDBStepTypePlanner, convDBStepStatusActive, convDBStepFormatProto,
		buildPlannerPayload("thinking", "resp", liveToolCall{id: "1", name: "read_file", args: `{"Path":"/a/b/main.go"}`}))
	gotTool, _ := cache.overlayLiveConvDB(agyDir, convID, orig, trStat, later.Add(2*time.Second), nil)
	if gotTool.Activity != "Read main.go" || gotTool.ActivityKind != "tool" {
		t.Fatalf("expected tool activity, got %+v", gotTool)
	}

	// 7. 非 planner / 非运行态 / 未知 format / NULL payload / 坏库均 fail-open 且绝不置 Unreadable。
	insertConvStep(t, writer, 4, 10, convDBStepStatusActive, convDBStepFormatProto, buildPlannerPayload("ignore", ""))
	if g, _ := cache.overlayLiveConvDB(agyDir, convID, orig, trStat, later.Add(3*time.Second), nil); g != orig || g.Unreadable {
		t.Fatalf("non-planner step should fail-open: %+v", g)
	}
	insertConvStep(t, writer, 5, convDBStepTypePlanner, 3, convDBStepFormatProto, buildPlannerPayload("ignore", ""))
	if g, _ := cache.overlayLiveConvDB(agyDir, convID, orig, trStat, later.Add(4*time.Second), nil); g != orig || g.Unreadable {
		t.Fatalf("non-active step should fail-open: %+v", g)
	}
	insertConvStep(t, writer, 6, convDBStepTypePlanner, convDBStepStatusActive, 1, buildPlannerPayload("ignore", ""))
	if g, _ := cache.overlayLiveConvDB(agyDir, convID, orig, trStat, later.Add(5*time.Second), nil); g != orig || g.Unreadable {
		t.Fatalf("unknown step_format should fail-open: %+v", g)
	}
	insertConvStep(t, writer, 7, convDBStepTypePlanner, convDBStepStatusActive, convDBStepFormatProto, nil)
	if g, _ := cache.overlayLiveConvDB(agyDir, convID, orig, trStat, later.Add(6*time.Second), nil); g != orig || g.Unreadable {
		t.Fatalf("null payload should fail-open: %+v", g)
	}

	// 8. DeleteTranscript 联动清理 convDBs 缓存。
	cache.DeleteTranscript(trPath)
	cache.convDBMu.Lock()
	_, stillCached := cache.convDBs[dbPath]
	cache.convDBMu.Unlock()
	if stillCached {
		t.Fatal("DeleteTranscript should evict convDB cache entry")
	}

	// 9. 损坏的 db 文件 fail-open。
	badID := "81000000-0000-4000-8000-000000000002"
	badPath := convDBPath(agyDir, badID)
	writeTestFile(t, badPath, "not a sqlite database")
	if g, _ := cache.overlayLiveConvDB(agyDir, badID, orig, fsutil.FileStat{}, later, nil); g != orig || g.Unreadable {
		t.Fatalf("corrupt db should fail-open: %+v", g)
	}
}

func FuzzParseLivePlannerStep(f *testing.F) {
	f.Add(buildPlannerPayload("thinking", "response", liveToolCall{id: "1", name: "read_file", args: `{"Path":"a.go"}`}))
	f.Add([]byte{})
	f.Add([]byte{0xa2, 0x01, 0x02, 0x1a, 0x00})
	f.Add([]byte{0xa2, 0x01, 0xff, 0xff, 0xff, 0xff, 0xff})
	f.Fuzz(func(t *testing.T, data []byte) {
		step, ok := parseLivePlannerStep(data)
		if !ok {
			return
		}
		if !utf8.ValidString(step.thinking) || !utf8.ValidString(step.response) {
			t.Fatalf("invalid UTF-8 returned from parseLivePlannerStep")
		}
		for _, tc := range step.toolCalls {
			if !utf8.ValidString(tc.id) || !utf8.ValidString(tc.name) || !utf8.ValidString(tc.args) {
				t.Fatalf("invalid UTF-8 in toolCall")
			}
		}
	})
}

func TestAgentTreeLiveConvDBPenetratesSnapCacheAndWakesAt20s(t *testing.T) {
	const (
		rootID  = "82000000-0000-4000-8000-000000000001"
		childID = "82000000-0000-4000-8000-000000000002"
	)
	agyDir := t.TempDir()
	now := time.Date(2026, 12, 21, 5, 10, 0, 0, time.UTC)
	clk := &fakeClock{now: now}

	writeSubagentReg(t, agyDir, rootID, childID, "DeepCoder", "Live Worker", "SUBAGENT_STATE_ALIVE", 1)
	trPath := TranscriptPath(agyDir, childID)
	writeTestFile(t, trPath, `{"step_index":0,"type":"USER_INPUT","status":"DONE","created_at":"2026-12-21T05:09:00Z","content":"start"}`+"\n")
	old := now.Add(-time.Minute)
	if err := os.Chtimes(trPath, old, old); err != nil {
		t.Fatal(err)
	}

	r := NewAgentTreeReader(NewSharedCache(), clk.Now)
	snap1 := r.ReadSummary(agyDir, rootID)
	n1, ok := snap1.NodeByID(childID)
	if !ok || n1.Status != sessionproto.AgentNodeRunning || n1.Activity != "" {
		t.Fatalf("initial node unexpected: ok=%v node=%+v", ok, n1)
	}

	// 新建 conversations/<childID>.db（含未 checkpoint WAL）应穿透 canReuseSnap。
	dbPath := convDBPath(agyDir, childID)
	writer := openTestConvWAL(t, dbPath)
	insertConvStep(t, writer, 2, convDBStepTypePlanner, convDBStepStatusActive, convDBStepFormatProto,
		buildPlannerPayload("正在分析 SQLite 索引计划", ""))
	if err := os.Chtimes(dbPath, now, now); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(dbPath + "-wal"); err == nil {
		_ = os.Chtimes(dbPath+"-wal", now, now)
	}

	snap2 := r.ReadSummary(agyDir, rootID)
	n2, _ := snap2.NodeByID(childID)
	if n2.Activity != "正在分析 SQLite 索引计划" || n2.ActivityKind != "thinking" {
		t.Fatalf("WAL update should penetrate snap cache: %+v", n2)
	}

	// 推进 20 秒触发 nextAlertAt 唤醒，切换为本地化文案。
	clk.Advance(20 * time.Second)
	snap3 := r.ReadSummary(agyDir, rootID)
	n3, _ := snap3.NodeByID(childID)
	if n3.Activity != "整理结果中" || n3.ActivityIn("en") != "Preparing output" {
		t.Fatalf("expected 20s stall hint, got activity=%q en=%q", n3.Activity, n3.ActivityIn("en"))
	}

	// 已完成（终态）节点不叠加实时 WAL。
	writeSubagentReg(t, agyDir, rootID, childID, "DeepCoder", "Live Worker", "SUBAGENT_STATE_KILLED", 1)
	snap4 := r.ReadSummary(agyDir, rootID)
	n4, _ := snap4.NodeByID(childID)
	if n4.Status != sessionproto.AgentNodeKilled || n4.Activity != "" {
		t.Fatalf("killed node must not overlay convDB: %+v", n4)
	}
}
