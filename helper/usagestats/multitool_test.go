package usagestats

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/dzshzx/Zeta/helper/accounts/slotstore"
	"github.com/dzshzx/Zeta/helper/acctlog"
	"github.com/dzshzx/Zeta/helper/reading"
	"github.com/klauspost/compress/zstd"
)

func writeZstFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	enc, err := zstd.NewWriter(nil)
	if err != nil {
		t.Fatal(err)
	}
	defer enc.Close()
	if err := os.WriteFile(path, enc.EncodeAll([]byte(content), nil), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestCodexAstraRepriceOnce(t *testing.T) {
	ctx := newTestContext(t)
	src := toolSource(acctlog.ToolCodex, "codex-a")
	cases := []struct {
		key, model, tier string
		source           Source
		old, want        float64
	}{
		{"astra62", "gpt-6.2-astra-2026-11-17", "ultrafast", src, 8.64, 7.20},
		{"astra63", "GPT-6.3 Astra", "fast", src, 0.96, 0.88},
		{"sol", "gpt-6.2-sol", "standard", src, 0.20, 0.20},
		{"api", "gpt-6.2-astra", "standard", codexTargetSrc, 0.80, 0.80},
	}
	for _, tc := range cases {
		ev := Event{Ukey: tc.key, Model: strp(tc.model), Tier: tc.tier, Ts: 1797291900, FreshInputTokens: 100_000}
		if tc.source == codexTargetSrc {
			ev.AccountID = "apikey:test"
		}
		if _, err := ctx.AddEvent(tc.source, &ev); err != nil {
			t.Fatal(err)
		}
		if _, err := ctx.DB.Exec("UPDATE events SET cost=? WHERE ukey=?", tc.old, tc.key); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := ctx.DB.Exec("DELETE FROM meta WHERE key=?", codexAstraRepriceMetaKey); err != nil {
		t.Fatal(err)
	}
	if err := repriceCodexAstraOnce(ctx.DB); err != nil {
		t.Fatal(err)
	}
	for _, tc := range cases {
		row := mustQuery(t, ctx, "SELECT cost FROM events WHERE ukey=?", tc.key)[0]
		if row.IsNull("cost") != (tc.old != tc.want) {
			t.Fatalf("%s 旧金额清理范围错误：%v", tc.key, row)
		}
	}
	if _, err := alignPrices(ctx.DB, ctx, src, false); err != nil {
		t.Fatal(err)
	}
	if err := repriceCodexAstraOnce(ctx.DB); err != nil {
		t.Fatal(err)
	}
	for _, tc := range cases {
		row := mustQuery(t, ctx, "SELECT cost, fresh_input_tokens FROM events WHERE ukey=?", tc.key)[0]
		if row.Int("fresh_input_tokens") != 100_000 || row.IsNull("cost") || !approx(row.Float("cost"), tc.want) {
			t.Fatalf("%s 重算后为 %v，期望 %v", tc.key, row, tc.want)
		}
	}
}

func TestCodexUpgradeReplaysInheritedServiceTier(t *testing.T) {
	ctx := newTestContext(t)
	const sid = "11111111-1111-4111-8111-111111111111"
	path := filepath.Join(ctx.Args.CodexHome, "archived_sessions", "rollout-2026-12-06T08-00-00-"+sid+".jsonl.zst")
	tokens := func(total int) string {
		return fmt.Sprintf(`{"timestamp":"2026-12-06T08:00:05Z","type":"event_msg","payload":{"type":"token_count","info":{"total_token_usage":{"input_tokens":%d,"total_tokens":%d},"last_token_usage":{"input_tokens":1000,"total_tokens":1000}}}}`, total, total)
	}
	writeZstFile(t, path, strings.Join([]string{
		`{"timestamp":"2026-12-06T08:00:00Z","type":"session_meta","payload":{"id":"` + sid + `","session_id":"` + sid + `","thread_source":"user"}}`,
		`{"timestamp":"2026-12-06T08:00:01Z","type":"event_msg","payload":{"type":"thread_settings_applied","thread_settings":{"model":"gpt-6.2-sol","service_tier":"ultrafast"}}}`,
		tokens(1000),
		`{"timestamp":"2026-12-06T08:00:06Z","type":"event_msg","payload":{"type":"thread_settings_applied","thread_settings":{"model":"gpt-6.2-sol"}}}`,
		tokens(2000),
	}, "\n")+"\n")
	syncFiles := func() SyncStats {
		t.Helper()
		stats, err := syncCodexSource(ctx)
		if err != nil {
			t.Fatal(err)
		}
		return stats
	}
	syncFiles()
	query := "SELECT * FROM events WHERE tool='codex' ORDER BY id"
	initial := mustQuery(t, ctx, query)
	if len(initial) != 2 || initial[1].Float("cost") <= 0 {
		t.Fatal("缺少可重算的两步请求")
	}
	// 模拟旧版保留的已读游标与错误档位，两条事件的计数和唯一键都未改变。
	if _, err := ctx.DB.Exec("UPDATE events SET tier='ultrafast', cost=1 WHERE tool='codex'"); err != nil {
		t.Fatal(err)
	}
	if _, err := ctx.DB.Exec("DELETE FROM meta WHERE key=?", ultrafastRepriceMetaKey); err != nil {
		t.Fatal(err)
	}
	if err := repriceUltrafastOnce(ctx.DB); err != nil {
		t.Fatal(err)
	}
	syncFiles()
	if err := ctx.RepriceMissing(toolSource(acctlog.ToolCodex, initial[0].Str("account"))); err != nil {
		t.Fatal(err)
	}
	got := mustQuery(t, ctx, query)
	if len(got) != 2 || got[0].Str("tier") != "ultrafast" || got[1].Str("tier") != "standard" || got[1].Int("seq") <= initial[1].Int("seq") ||
		!approx(got[1].Float("cost"), initial[1].Float("cost")) || !approx(got[0].Float("cost"), 6*got[1].Float("cost")) {
		t.Fatalf("未按原始日志纠正档位、金额和同步序号 %v", got)
	}
	if err := repriceUltrafastOnce(ctx.DB); err != nil {
		t.Fatal(err)
	}
	if next := syncFiles(); next.FilesRead != 0 || next.EventsAdded != 0 {
		t.Fatalf("修复后不应重复扫描 %+v", next)
	}

	// 验证子代理 /subagents/ 游标重置与原始日志已删时的存量 ultrafast 金额重算
	const childSID = "22222222-2222-4222-8222-222222222222"
	childPath := filepath.Join(ctx.Args.CodexHome, "archived_sessions", "rollout-2026-12-06T09-00-00-"+childSID+".jsonl.zst")
	writeZstFile(t, childPath, strings.Join([]string{
		`{"timestamp":"2026-12-06T09:00:00Z","type":"session_meta","payload":{"id":"` + childSID + `","session_id":"` + sid + `","parent_thread_id":"` + sid + `","thread_source":"subagent"}}`,
		`{"timestamp":"2026-12-06T09:00:01Z","type":"event_msg","payload":{"type":"thread_settings_applied","thread_settings":{"model":"gpt-6.2-sol","service_tier":"priority"}}}`,
		tokens(1000),
		`{"timestamp":"2026-12-06T09:00:06Z","type":"event_msg","payload":{"type":"thread_settings_applied","thread_settings":{"model":"gpt-6.2-sol"}}}`,
		tokens(2000),
	}, "\n")+"\n")
	syncFiles()
	// 删掉主会话原始日志，模拟旧库里主会话 ultrafast 按 1× 错价且子代理第二条误继承为 fast
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if _, err := ctx.DB.Exec("UPDATE events SET cost=0.001 WHERE ukey=?", got[0].Str("ukey")); err != nil {
		t.Fatal(err)
	}
	if _, err := ctx.DB.Exec("UPDATE events SET tier='fast', cost=99 WHERE file LIKE '%/subagents/%'"); err != nil {
		t.Fatal(err)
	}
	if _, err := ctx.DB.Exec("UPDATE files SET state='{}' WHERE name=?", filepath.Base(childPath)); err != nil {
		t.Fatal(err)
	}
	if _, err := ctx.DB.Exec("DELETE FROM meta WHERE key=?", ultrafastRepriceMetaKey); err != nil {
		t.Fatal(err)
	}
	if err := repriceUltrafastOnce(ctx.DB); err != nil {
		t.Fatal(err)
	}
	syncFiles()
	if err := ctx.RepriceMissing(toolSource(acctlog.ToolCodex, initial[0].Str("account"))); err != nil {
		t.Fatal(err)
	}
	repairedMain := mustQuery(t, ctx, "SELECT cost FROM events WHERE ukey=?", got[0].Str("ukey"))
	if len(repairedMain) != 1 || !approx(repairedMain[0].Float("cost"), got[0].Float("cost")) {
		t.Fatalf("原始日志已删的存量 ultrafast 未按 6× 重算：%v vs %v", repairedMain, got[0].Float("cost"))
	}
	repairedSub := mustQuery(t, ctx, "SELECT tier FROM events WHERE file LIKE '%/subagents/%' ORDER BY id")
	if len(repairedSub) != 2 || repairedSub[0].Str("tier") != "fast" || repairedSub[1].Str("tier") != "standard" {
		t.Fatalf("子代理游标未重置纠正档位：%v", repairedSub)
	}
}

func TestCodexSyncedTierCorrectionRequiresNewerSequence(t *testing.T) {
	ctx := newTestContext(t)
	origin, model := "peer", "gpt-6.2-sol"
	ev := Event{Tool: "codex", Source: codexPrimary.name, Account: codexDefaultAccount, Ukey: "test-tier", File: "sample", Ts: 1, Origin: &origin, Model: &model, Tier: "ultrafast", Seq: 3, FreshInputTokens: 1000}
	write := func(seq int64, tier string, want int) {
		t.Helper()
		ev.Seq, ev.Tier = seq, tier
		if n, err := ctx.writeEvents([]*Event{&ev}, true); err != nil || n != want {
			t.Fatalf("同步序号 %d 改写 %d 条，期望 %d，%v", seq, n, want, err)
		}
	}
	write(3, "ultrafast", 1)
	write(4, "standard", 1)
	write(3, "ultrafast", 0)
	if row := mustQuery(t, ctx, "SELECT tier,seq FROM events WHERE ukey='test-tier'")[0]; row.Str("tier") != "standard" || row.Int("seq") != 4 {
		t.Fatal(row)
	}
}

func TestCodexIngestZstPricingPoolsAndMultiAccount(t *testing.T) {
	ctx := newTestContext(t)
	sidMain := "11111111-1111-4111-8111-111111111111"
	sidWork := "22222222-2222-4222-8222-222222222222"
	sidSpark := "33333333-3333-4333-8333-333333333333"
	sidAuto := "44444444-4444-4444-8444-444444444444"

	tsBase := mustParseTs(t, "2026-12-05T10:00:00Z")
	if err := acctlog.AppendSession(ctx.Args.DataDir, acctlog.SessionEntry{
		TS: tsBase - 60, Tool: acctlog.ToolCodex, SessionID: sidWork, Account: "work", AccountID: "codex-id-work",
	}, time.Time{}); err != nil {
		t.Fatal(err)
	}

	mainPath := filepath.Join(ctx.Args.CodexHome, "sessions", "2026", "12", "05", "rollout-2026-12-05T10-00-00-"+sidMain+".jsonl")
	writeFile(t, mainPath, strings.Join([]string{
		`{"timestamp":"2026-12-05T10:00:00Z","type":"session_meta","payload":{"id":"` + sidMain + `","session_id":"` + sidMain + `","thread_source":"user"}}`,
		`{"timestamp":"2026-12-05T10:00:01Z","type":"turn_context","payload":{"model":"gpt-6-astra","effort":"high"}}`,
		`{"timestamp":"2026-12-05T10:00:02Z","type":"event_msg","payload":{"type":"thread_settings_applied","thread_settings":{"service_tier":"fast"}}}`,
		`{"timestamp":"2026-12-05T10:00:05Z","type":"event_msg","payload":{"type":"token_count","info":{"total_token_usage":{"input_tokens":300000,"cached_input_tokens":200000,"output_tokens":10000,"reasoning_output_tokens":4000,"total_tokens":310000},"last_token_usage":{"input_tokens":300000,"cached_input_tokens":200000,"output_tokens":10000,"reasoning_output_tokens":4000,"total_tokens":310000}}}}`,
	}, "\n")+"\n")

	workPath := filepath.Join(ctx.Args.CodexHome, "archived_sessions", "rollout-2026-12-05T10-01-00-"+sidWork+".jsonl.zst")
	writeZstFile(t, workPath, strings.Join([]string{
		`{"timestamp":"2026-12-05T10:01:00Z","type":"session_meta","payload":{"id":"` + sidWork + `","session_id":"` + sidWork + `","thread_source":"user"}}`,
		`{"timestamp":"2026-12-05T10:01:01Z","type":"turn_context","payload":{"model":"gpt-5.4","effort":"medium"}}`,
		`{"timestamp":"2026-12-05T10:01:05Z","type":"event_msg","payload":{"type":"token_count","info":{"total_token_usage":{"input_tokens":100000,"cached_input_tokens":0,"output_tokens":10000,"total_tokens":110000}}}}`,
	}, "\n")+"\n")

	sparkPath := filepath.Join(ctx.Args.CodexHome, "sessions", "2026", "12", "05", "rollout-2026-12-05T10-02-00-"+sidSpark+".jsonl")
	writeFile(t, sparkPath, strings.Join([]string{
		`{"timestamp":"2026-12-05T10:02:00Z","type":"session_meta","payload":{"id":"` + sidSpark + `","session_id":"` + sidSpark + `","thread_source":"user"}}`,
		`{"timestamp":"2026-12-05T10:02:01Z","type":"turn_context","payload":{"model":"gpt-5.3-codex-spark"}}`,
		`{"timestamp":"2026-12-05T10:02:05Z","type":"event_msg","payload":{"type":"token_count","info":{"total_token_usage":{"input_tokens":100000,"cached_input_tokens":0,"output_tokens":10000,"total_tokens":110000}}}}`,
	}, "\n")+"\n")

	autoPath := filepath.Join(ctx.Args.CodexHome, "sessions", "2026", "12", "05", "rollout-2026-12-05T10-03-00-"+sidAuto+".jsonl")
	writeFile(t, autoPath, strings.Join([]string{
		`{"timestamp":"2026-12-05T10:03:00Z","type":"session_meta","payload":{"id":"` + sidAuto + `","session_id":"` + sidAuto + `","thread_source":"guardian_review"}}`,
		`{"timestamp":"2026-12-05T10:03:01Z","type":"turn_context","payload":{"model":"gpt-5.4"}}`,
		`{"timestamp":"2026-12-05T10:03:05Z","type":"event_msg","payload":{"type":"token_count","info":{"total_token_usage":{"input_tokens":100000,"cached_input_tokens":0,"output_tokens":10000,"total_tokens":110000}}}}`,
	}, "\n")+"\n")

	if _, err := codexPrimary.Sync(ctx); err != nil {
		t.Fatal(err)
	}

	rows := mustQuery(t, ctx, "SELECT source, account_id, model, tier, fresh_input_tokens, cached_input_tokens, output_tokens, reasoning_tokens, auto_approved, limit_id, cost FROM events WHERE tool='codex' ORDER BY ts")
	if len(rows) != 4 {
		t.Fatalf("codex 事件数 = %d，期望 4: %+v", len(rows), rows)
	}
	r0 := rows[0]
	if r0.Str("source") != "codex:codex-a" || r0.Str("tier") != "fast" || r0.Str("limit_id") != "codex" ||
		r0.Int("fresh_input_tokens") != 100000 || r0.Int("cached_input_tokens") != 200000 ||
		r0.Int("output_tokens") != 10000 || r0.Int("reasoning_tokens") != 4000 {
		t.Errorf("GPT-6 Astra fast 事件不符: %+v", r0)
	}
	stdBook, _ := ctx.Book(codexPrimary, false)
	stdEv := eventFromRow(mustQuery(t, ctx, "SELECT * FROM events WHERE tool='codex' ORDER BY ts LIMIT 1")[0])
	stdEv.Tier = "standard"
	stdCost, _ := stdBook.Cost(stdEv)
	if stdCost == nil || !approx(*stdCost, 1.70) || !approx(r0.Float("cost"), 4.25) {
		t.Errorf("GPT-6 Astra fast cost=%v, standard=%v（期望 4.25 / 1.70）", r0.Float("cost"), stdCost)
	}
	r1 := rows[1]
	if r1.Str("source") != "codex:work" || r1.Str("account_id") != "codex-id-work" || r1.Str("limit_id") != "codex" || r1.Float("cost") <= 0 {
		t.Errorf("Codex zst work 事件不符: %+v", r1)
	}
	r2 := rows[2]
	if r2.Str("limit_id") != "codex_bengalfox" {
		t.Errorf("Spark limit_id = %q，期望 codex_bengalfox", r2.Str("limit_id"))
	}
	r3 := rows[3]
	if r3.Int("auto_approved") != 1 || r3.Float("cost") != 0 {
		t.Errorf("自动审批应免费: auto_approved=%d cost=%v", r3.Int("auto_approved"), r3.Float("cost"))
	}

	moved := filepath.Join(ctx.Args.CodexHome, "archived_sessions", filepath.Base(mainPath))
	if err := os.Rename(mainPath, moved); err != nil {
		t.Fatal(err)
	}
	if _, err := codexPrimary.Sync(ctx); err != nil {
		t.Fatal(err)
	}
	if n := count(t, ctx, "events", "tool='codex'"); n != 4 {
		t.Errorf("归档移动后重复入库: %d 条，期望 4", n)
	}
}

func TestAgyIngestSubagentsSwarmCarbonDateAndPools(t *testing.T) {
	ctx := newTestContext(t)
	rootID := "aaaa1111-1111-4111-8111-111111111111"
	subID := "bbbb2222-2222-4222-8222-222222222222"
	swarmID := "cccc3333-3333-4333-8333-333333333333"
	claudeGPTID := "dddd4444-4444-4444-8444-444444444444"

	tsRoot := mustParseTs(t, "2026-11-30T10:00:00Z")
	if err := acctlog.AppendSession(ctx.Args.DataDir, acctlog.SessionEntry{
		TS: tsRoot - 10, Tool: acctlog.ToolAgy, SessionID: rootID, Account: "work", AccountID: "agy-id-work",
	}, time.Time{}); err != nil {
		t.Fatal(err)
	}

	writeAgy := func(sid string, lines ...string) {
		p := filepath.Join(ctx.Args.AgyHome, "brain", sid, ".system_generated", "logs", "transcript.jsonl")
		writeFile(t, p, strings.Join(lines, "\n")+"\n")
	}
	writeAgy(rootID,
		`{"step_index":0,"source":"MODEL","type":"PLANNER_RESPONSE","status":"DONE","created_at":"2026-11-30T10:00:00Z","model":"gemini-4-carbon-high","input_tokens":100000,"cache_read_tokens":0,"output_tokens":10000,"thought_tokens":3000,"tool_calls":[{"id":"c1","name":"invoke_subagent","args":{"TypeName":"\"research\""}}]}`,
		`{"step_index":1,"source":"MODEL","type":"GENERIC","status":"DONE","created_at":"2026-11-30T10:00:05Z","content":"conversationId: `+subID+`"}`,
	)
	writeAgy(subID,
		`{"step_index":0,"source":"MODEL","type":"PLANNER_RESPONSE","status":"DONE","created_at":"2026-12-01T10:00:00Z","model":"gemini-4-carbon-high","input_tokens":100000,"cache_read_tokens":0,"output_tokens":10000,"thought_tokens":3000}`,
	)
	writeAgy(swarmID,
		`{"step_index":0,"source":"MODEL","type":"PLANNER_RESPONSE","status":"DONE","created_at":"2026-12-01T10:05:00Z","model":"gemini-4-hydrogen-low","input_tokens":50000,"cache_read_tokens":0,"output_tokens":0,"thought_tokens":5000}`,
	)
	writeFile(t, filepath.Join(ctx.Args.AgyHome, "brain", rootID, ".system_generated", "swarm", "members.json"),
		`{"title":"Demo","members":{"coordinator":{"name":"coordinator","conversation_id":"`+rootID+`"},"worker":{"name":"worker","conversation_id":"`+swarmID+`"}}}`)
	writeAgy(claudeGPTID,
		`{"step_index":0,"source":"MODEL","type":"PLANNER_RESPONSE","status":"DONE","created_at":"2026-12-02T10:00:00Z","model":"claude-sonnet-5-5","input_tokens":100000,"cache_read_tokens":0,"output_tokens":10000}`,
	)

	if _, err := agyPrimary.Sync(ctx); err != nil {
		t.Fatal(err)
	}
	rows := mustQuery(t, ctx, "SELECT source, account_id, model, output_tokens, reasoning_tokens, limit_id, cost, agent FROM events WHERE tool='agy' ORDER BY ts")
	if len(rows) != 4 {
		t.Fatalf("agy 事件数 = %d，期望 4: %+v", len(rows), rows)
	}
	rBefore, rAfter := rows[0], rows[1]
	if rBefore.Str("source") != "agy:work" || rAfter.Str("source") != "agy:work" || rBefore.Str("limit_id") != "gemini" {
		t.Errorf("根与子代理归属不符: before=%+v after=%+v", rBefore, rAfter)
	}
	if rBefore.Int("output_tokens") != 10000 || rBefore.Int("reasoning_tokens") != 3000 {
		t.Errorf("OutputTokens 不应重复叠加 ThoughtTokens: %+v", rBefore)
	}
	if !approx(rAfter.Float("cost"), rBefore.Float("cost")*2.0) {
		t.Errorf("Carbon 2026-12-01 (3x) cost=%v 应为 2026-11-30 (1.5x) cost=%v 的 2 倍", rAfter.Float("cost"), rBefore.Float("cost"))
	}
	rSwarm := rows[2]
	if rSwarm.Str("source") != "agy:work" || rSwarm.Int("output_tokens") != 5000 || rSwarm.Int("reasoning_tokens") != 5000 {
		t.Errorf("/swarm 成员不符: %+v", rSwarm)
	}
	rCG := rows[3]
	if rCG.Str("source") != "agy:agy-a" || rCG.Str("limit_id") != "claude_gpt" {
		t.Errorf("claude_gpt 池不符: %+v", rCG)
	}
}

func TestAgyOrchestratorWorkerModelBilling(t *testing.T) {
	ctx := newTestContext(t)
	carbonSID := "aaaa1111-2222-4333-8444-555555555555"
	neonSID := "bbbb1111-2222-4333-8444-666666666666"

	writeAgy := func(sid string, lines ...string) {
		p := filepath.Join(ctx.Args.AgyHome, "brain", sid, ".system_generated", "logs", "transcript.jsonl")
		writeFile(t, p, strings.Join(lines, "\n")+"\n")
	}
	writeAgy(carbonSID,
		`{"step_index":0,"source":"MODEL","type":"PLANNER_RESPONSE","status":"DONE","created_at":"2026-12-10T10:00:00Z","model":"gemini-pro-orchestrator","input_tokens":1000000,"cache_read_tokens":0,"output_tokens":0}`,
		`{"step_index":1,"source":"MODEL","type":"PLANNER_RESPONSE","status":"DONE","created_at":"2026-12-10T10:01:00Z","model":"gemini-flash-worker-agy","input_tokens":1000000,"cache_read_tokens":0,"output_tokens":0}`,
	)
	writeAgy(neonSID,
		`{"step_index":0,"source":"MODEL","type":"PLANNER_RESPONSE","status":"DONE","created_at":"2026-12-10T10:02:00Z","model":"gemini-pro-orchestrator-neon","input_tokens":1000000,"cache_read_tokens":0,"output_tokens":0}`,
		`{"step_index":1,"source":"MODEL","type":"PLANNER_RESPONSE","status":"DONE","created_at":"2026-12-10T10:03:00Z","model":"gemini-flash-worker-agy","input_tokens":1000000,"cache_read_tokens":0,"output_tokens":0}`,
	)

	if _, err := agyPrimary.Sync(ctx); err != nil {
		t.Fatal(err)
	}
	rows := mustQuery(t, ctx, "SELECT ukey, model, limit_id, cost FROM events WHERE tool='agy' ORDER BY ts")
	if len(rows) != 4 {
		t.Fatalf("agy 事件数 = %d，期望 4: %+v", len(rows), rows)
	}
	want := []struct {
		model string
		cost  float64
	}{
		{"gemini-pro-orchestrator", 12.0},
		{"gemini-flash-worker-agy", 1.5},
		{"gemini-pro-orchestrator-neon", 3.0},
		{"gemini-flash-worker-agy", 1.5},
	}
	for i, w := range want {
		if rows[i].Str("model") != w.model || rows[i].Str("limit_id") != "gemini" || !approx(rows[i].Float("cost"), w.cost) {
			t.Errorf("row[%d] = model=%q limit_id=%q cost=%v，期望 model=%q limit_id=gemini cost=%v",
				i, rows[i].Str("model"), rows[i].Str("limit_id"), rows[i].Float("cost"), w.model, w.cost)
		}
	}
}

func TestAgyOrchestratorWorkerModelRepairAndSync(t *testing.T) {
	ctx := newTestContext(t)
	sid := "cccc1111-2222-4333-8444-777777777777"
	p := filepath.Join(ctx.Args.AgyHome, "brain", sid, ".system_generated", "logs", "transcript.jsonl")
	content := strings.Join([]string{
		`{"step_index":0,"source":"MODEL","type":"PLANNER_RESPONSE","status":"DONE","created_at":"2026-12-10T10:00:00Z","model":"gemini-pro-orchestrator","input_tokens":1000000,"cache_read_tokens":0,"output_tokens":0}`,
		`{"step_index":1,"source":"MODEL","type":"PLANNER_RESPONSE","status":"DONE","created_at":"2026-12-10T10:01:00Z","model":"gemini-flash-worker-agy","input_tokens":1000000,"cache_read_tokens":0,"output_tokens":0}`,
	}, "\n") + "\n"
	writeFile(t, p, content)

	if _, err := agyPrimary.Sync(ctx); err != nil {
		t.Fatal(err)
	}
	workerKey := "agy:" + sid + ":1"
	if _, err := ctx.DB.Exec("UPDATE events SET model='gemini-pro-orchestrator', cost=12.0 WHERE ukey=?", workerKey); err != nil {
		t.Fatal(err)
	}
	if _, err := ctx.DB.Exec("DELETE FROM meta WHERE key=?", agyWorkerModelRepairMetaKey); err != nil {
		t.Fatal(err)
	}
	oldSeq := mustQuery(t, ctx, "SELECT seq FROM events WHERE ukey=?", workerKey)[0].Int("seq")

	if _, err := agyPrimary.Sync(ctx); err != nil {
		t.Fatal(err)
	}
	repaired := mustQuery(t, ctx, "SELECT model, cost, seq FROM events WHERE ukey=?", workerKey)[0]
	if repaired.Str("model") != "gemini-flash-worker-agy" || !approx(repaired.Float("cost"), 1.5) {
		t.Fatalf("修复后记录不符: %+v", repaired)
	}
	if repaired.Int("seq") <= oldSeq {
		t.Errorf("修复后 seq=%d 应大于修复前 %d 以便跨机同步", repaired.Int("seq"), oldSeq)
	}

	if _, err := agyPrimary.Sync(ctx); err != nil {
		t.Fatal(err)
	}
	afterSecond := mustQuery(t, ctx, "SELECT seq FROM events WHERE ukey=?", workerKey)[0].Int("seq")
	if afterSecond != repaired.Int("seq") {
		t.Errorf("二次同步 seq 变动: %d -> %d，期望幂等不变", repaired.Int("seq"), afterSecond)
	}

	peer := newTestContext(t)
	remoteOrigin := "peer-origin-1"
	oldEv := &Event{
		Source: "agy:agy-a", Tool: "agy", Account: "agy-a", Ukey: workerKey,
		Ts: mustParseTs(t, "2026-12-10T10:01:00Z"), File: sid + "/transcript.jsonl",
		Model: strp("gemini-pro-orchestrator"), Tier: "standard",
		FreshInputTokens: 1_000_000, LimitID: strp("gemini"), Cost: floatp(12.0),
		Origin: &remoteOrigin, Seq: oldSeq,
	}
	if _, err := peer.writeEvents([]*Event{oldEv}, true); err != nil {
		t.Fatal(err)
	}
	newEv := *oldEv
	newEv.Model = strp("gemini-flash-worker-agy")
	newEv.Cost = floatp(1.5)
	newEv.Seq = repaired.Int("seq")
	if _, err := peer.writeEvents([]*Event{&newEv}, true); err != nil {
		t.Fatal(err)
	}
	peerRow := mustQuery(t, peer, "SELECT model, cost, seq FROM events WHERE ukey=?", workerKey)[0]
	if peerRow.Str("model") != "gemini-flash-worker-agy" || !approx(peerRow.Float("cost"), 1.5) || peerRow.Int("seq") != repaired.Int("seq") {
		t.Fatalf("对端同步更新不符: %+v", peerRow)
	}
}

func TestClaudeMultipliersAndFastExtraUsageIsolation(t *testing.T) {
	ctx := newTestContext(t)
	var resets int64 = 1_790_000_000
	begin := resets - cycWeek
	ts := isoOf(float64(begin + 3600))

	projects := filepath.Join(ctx.Args.ClaudeHome, "projects", "proj")
	mkMsg := func(id, model, speed string, in, cached, out int64) obj {
		return obj{
			"type": "assistant", "timestamp": ts,
			"message": obj{
				"id": id, "model": model,
				"usage": obj{"input_tokens": in, "cache_read_input_tokens": cached, "output_tokens": out, "speed": speed},
			},
		}
	}
	writeJSONL(t, filepath.Join(projects, "s.jsonl"),
		mkMsg("m_opus55", "claude-opus-5-5", "standard", 1_000_000, 1_000_000, 0),
		mkMsg("m_sonnet55", "claude-sonnet-5-5", "standard", 1_000_000, 0, 0),
		mkMsg("m_fable52", "claude-fable-5-2", "standard", 1_000_000, 0, 0),
		mkMsg("m_fast", "claude-opus-5-5", "fast", 1_000_000, 0, 0),
	)
	mustSync(t, ctx, "claude")

	costs := map[string]float64{}
	limits := map[string]string{}
	for _, r := range mustQuery(t, ctx, "SELECT ukey, limit_id, cost FROM events") {
		costs[r.Str("ukey")] = r.Float("cost")
		limits[r.Str("ukey")] = r.Str("limit_id")
	}
	if !approx(costs["m_opus55"], 4.20) || !approx(costs["m_sonnet55"], 2.70) ||
		!approx(costs["m_fable52"], 20.80) || !approx(costs["m_fast"], 8.00) {
		t.Fatalf("Claude 订阅等值美元不符: %+v", costs)
	}
	if limits["m_fast"] != "extra_usage" || limits["m_opus55"] != "seven_day" {
		t.Fatalf("额度池标记不符: %+v", limits)
	}

	claudeA := accountSource("claude-a")
	if _, err := ctx.AddReadingFull("claude-a", "claude", "claude-a", "", "seven_day", weekMinutes, float64(begin+7200), 20.0, 0.1, resets, nil); err != nil {
		t.Fatal(err)
	}
	cycles, err := listCycles(ctx.DB, claudeA)
	if err != nil {
		t.Fatal(err)
	}
	if len(cycles) != 1 || cycles[0].LimitID != "seven_day" {
		t.Fatalf("cycles 应只有 seven_day（不含 extra_usage）: %+v", cycles)
	}
	rep := cycReport(t, ctx, claudeA, cycles[0], false, false)
	if !approx(rep.Cost, 27.70) {
		t.Errorf("seven_day 周期金额 = %v，期望 27.70（排除 fast $8.00）", rep.Cost)
	}
	if rep.QuotaEstimate == nil || len(rep.QuotaEstimate.RatioRange) != 2 || !approx(rep.QuotaEstimate.RatioRange[0], 137.81) {
		t.Errorf("0.1%% 整数点 RatioRange 不符: %+v（期望低端 27.70/20.1*100≈137.81）", rep.QuotaEstimate)
	}
	book, _ := ctx.Book(claudeA, false)
	segs, err := segmentsReport(ctx.DB, book, claudeA, []float64{float64(begin), float64(resets)})
	if err != nil || len(segs) != 1 || !approx(segs[0].Cost, 35.70) {
		t.Errorf("segments 应包含 fast 请求总额 35.70，实际 %+v (%v)", segs, err)
	}
}

func TestQuotaCalibrationSubPoolsThirdPartyAndAgyLegacyLimits(t *testing.T) {
	ctx := newTestContext(t)
	var resets int64 = 1_790_000_000
	begin := resets - cycWeek
	ts := isoOf(float64(begin + 3600))

	projects := filepath.Join(ctx.Args.ClaudeHome, "projects", "proj")
	mkMsg := func(id, model string, in int64) obj {
		return obj{
			"type": "assistant", "timestamp": ts,
			"message": obj{
				"id": id, "model": model,
				"usage": obj{"input_tokens": in, "cache_read_input_tokens": 0, "output_tokens": 0},
			},
		}
	}
	writeJSONL(t, filepath.Join(projects, "s.jsonl"),
		mkMsg("m_opus", "claude-opus-5-5", 1_000_000),
		mkMsg("m_fable", "claude-fable-5-2", 1_000_000),
	)
	mustSync(t, ctx, "claude")
	claudeA := accountSource("claude-a")
	if _, err := ctx.AddReadingFull("claude-a", "claude", "claude-a", "", "seven_day", weekMinutes, float64(begin+1800), 10.0, 0.1, resets, nil); err != nil {
		t.Fatal(err)
	}
	if _, err := ctx.AddReadingFull("claude-a", "claude", "claude-a", "", "seven_day", weekMinutes, float64(begin+7200), 50.0, 0.1, resets, nil); err != nil {
		t.Fatal(err)
	}
	if _, err := ctx.AddReadingFull("claude-a", "claude", "claude-a", "", "seven_day_fable", weekMinutes, float64(begin+1800), 10.0, 0.1, resets, nil); err != nil {
		t.Fatal(err)
	}
	if _, err := ctx.AddReadingFull("claude-a", "claude", "claude-a", "", "seven_day_fable", weekMinutes, float64(begin+7200), 80.0, 0.1, resets, nil); err != nil {
		t.Fatal(err)
	}
	blk := &SourceBlock{}
	if err := addCycles(blk, ctx.DB, ctx, claudeA, false); err != nil {
		t.Fatal(err)
	}
	var mainRep, fableRep *CycleReport
	for _, c := range blk.Cycles {
		switch c.LimitID {
		case "seven_day":
			mainRep = c
		case "seven_day_fable":
			fableRep = c
		}
	}
	if mainRep == nil || fableRep == nil {
		t.Fatalf("缺少 seven_day 或 seven_day_fable 报告: %+v", blk.Cycles)
	}
	if !approx(mainRep.Cost, 24.80) || mainRep.Requests != 2 {
		t.Errorf("seven_day = cost=%v req=%d，期望 24.80 / 2", mainRep.Cost, mainRep.Requests)
	}
	if !approx(fableRep.Cost, 20.80) || fableRep.Requests != 1 || len(fableRep.Models) != 1 {
		t.Errorf("seven_day_fable = cost=%v req=%d models=%d，期望 20.80 / 1 / 1", fableRep.Cost, fableRep.Requests, len(fableRep.Models))
	}
	if blk.QuotaReference == nil || blk.QuotaReference.Cycles != 1 || !approx(blk.QuotaReference.Median, 49.60) {
		t.Errorf("QuotaReference 不应被 seven_day_fable 拉偏: %+v", blk.QuotaReference)
	}

	codexFile := filepath.Join(ctx.Args.CodexHome, "sessions", "2026", "12", "10", "rollout-2026-12-10T10-00-00-11111111-1111-4111-8111-111111111111.jsonl")
	writeJSONL(t, codexFile,
		obj{"timestamp": ts, "type": "session_meta", "payload": obj{"id": "11111111-1111-4111-8111-111111111111"}},
		obj{"timestamp": ts, "type": "turn_context", "payload": obj{"model": "anthropic/claude-opus-5-5"}},
		obj{"timestamp": ts, "type": "event_msg", "payload": obj{
			"type": "token_count",
			"info": obj{"last_token_usage": obj{"input_tokens": 10000, "cached_input_tokens": 0, "output_tokens": 1000}},
		}},
	)
	if _, err := codexPrimary.Sync(ctx); err != nil {
		t.Fatal(err)
	}
	if n := len(mustQuery(t, ctx, "SELECT 1 FROM events WHERE source='codex:codex-a' AND model='anthropic/claude-opus-5-5'")); n != 0 {
		t.Errorf("第三方中转模型不应归入 codex:codex-a，找到 %d 条", n)
	}
	if n := len(mustQuery(t, ctx, "SELECT 1 FROM events WHERE source='@target:codex' AND model='anthropic/claude-opus-5-5'")); n != 1 {
		t.Errorf("第三方中转模型应归入 @target:codex，找到 %d 条", n)
	}

	agyLog := ctx.Args.rateLimitLogFor(acctlog.ToolAgy, "agy-a")
	writeJSONL(t, agyLog,
		obj{"ts": float64(begin + 600), "used_percentage": 12.5, "resets_at": resets, "limit_id": "seven_day_gemini", "window_minutes": weekMinutes},
		obj{"ts": float64(begin + 600), "used_percentage": 1.3, "resets_at": resets, "limit_id": "seven_day_claude_gpt", "window_minutes": weekMinutes},
	)
	if err := collectReadingsFor(ctx, toolSource(acctlog.ToolAgy, "agy-a")); err != nil {
		t.Fatal(err)
	}
	lids := mustQuery(t, ctx, "SELECT DISTINCT limit_id FROM readings WHERE source='agy:agy-a' ORDER BY limit_id")
	if len(lids) != 2 || lids[0].Str("limit_id") != "claude_gpt" || lids[1].Str("limit_id") != "gemini" {
		t.Errorf("agy 旧读数键未归一: %+v", lids)
	}
}

func TestReviewFixesPlaceholderSyncJitterAndMonotonicUpsert(t *testing.T) {
	ctx := newTestContext(t)
	var resets int64 = 1_790_000_000
	begin := resets - cycWeek

	sid := "dddd1111-2222-4333-8444-888888888888"
	p := filepath.Join(ctx.Args.AgyHome, "brain", sid, ".system_generated", "logs", "transcript.jsonl")
	writeFile(t, p, strings.Join([]string{
		`{"step_index":0,"source":"MODEL","type":"PLANNER_RESPONSE","status":"DONE","created_at":"2026-12-10T10:00:00Z","model":"gemini-pro-orchestrator","effort":"high","input_tokens":1000000,"cache_read_tokens":0,"output_tokens":0}`,
		`{"step_index":1,"source":"MODEL","type":"PLANNER_RESPONSE","status":"DONE","created_at":"2026-12-10T10:01:00Z","model":"MODEL_PLACEHOLDER_M26","input_tokens":1000000,"cache_read_tokens":0,"output_tokens":0}`,
		`{"step_index":2,"source":"MODEL","type":"PLANNER_RESPONSE","status":"DONE","created_at":"2026-12-10T10:02:00Z","model":"gemini-flash-worker-agy","input_tokens":1000000,"cache_read_tokens":0,"output_tokens":0}`,
	}, "\n")+"\n")
	if _, err := agyPrimary.Sync(ctx); err != nil {
		t.Fatal(err)
	}
	rows := mustQuery(t, ctx, "SELECT ukey, model, effort, cost FROM events WHERE tool='agy' ORDER BY ts")
	if len(rows) != 3 {
		t.Fatalf("agy 事件数 = %d，期望 3: %+v", len(rows), rows)
	}
	if rows[1].Str("model") != "gemini-pro-orchestrator" || !approx(rows[1].Float("cost"), 12.0) {
		t.Errorf("MODEL_PLACEHOLDER_* 应回退 RealModel 计价: %+v", rows[1])
	}
	if rows[2].Str("model") != "gemini-flash-worker-agy" || !approx(rows[2].Float("cost"), 1.5) || rows[2].Str("effort") != "" {
		t.Errorf("gemini-flash-worker-agy 应独立计价且不继承规划器 effort: %+v", rows[2])
	}

	peerOrigin := "peer-old-1"
	fixedEv := &Event{
		Source: "agy:agy-a", Tool: "agy", Account: "agy-a", Ukey: "agy:mono:1",
		Ts: float64(begin + 100), File: "mono/transcript.jsonl",
		Model: strp("gemini-flash-worker-agy"), Tier: "standard",
		FreshInputTokens: 1_000_000, LimitID: strp("gemini"), Cost: floatp(1.5),
		Origin: &peerOrigin, Seq: 200,
	}
	if _, err := ctx.writeEvents([]*Event{fixedEv}, true); err != nil {
		t.Fatal(err)
	}
	staleEv := *fixedEv
	staleEv.Model = strp("gemini-pro-orchestrator")
	staleEv.Cost = floatp(12.0)
	staleEv.Seq = 100
	if _, err := ctx.writeEvents([]*Event{&staleEv}, true); err != nil {
		t.Fatal(err)
	}
	monoRow := mustQuery(t, ctx, "SELECT model, cost, seq FROM events WHERE ukey='agy:mono:1'")[0]
	if monoRow.Str("model") != "gemini-flash-worker-agy" || !approx(monoRow.Float("cost"), 1.5) || monoRow.Int("seq") != 200 {
		t.Errorf("远端旧 seq 不得倒退覆盖已修模型: %+v", monoRow)
	}

	mapper, err := newAccountMapper(ctx, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	in := &importer{
		ctx:      ctx,
		own:      "local-own-id",
		mapper:   mapper,
		existing: -1,
		seen:     map[string]int64{},
		accounts: map[string]bool{},
		stats:    &importStats{From: peerOrigin},
	}
	if err := in.reading(acctlog.ToolAgy, "agy-a", "", "seven_day_gemini", weekMinutes, float64(begin+500), 10.0, 0, resets, nil, &peerOrigin, 300); err != nil {
		t.Fatal(err)
	}
	if err := in.event(&Event{
		Tool: acctlog.ToolCodex, Account: "codex-a", Ukey: "codex:remote-3p:1",
		Ts: float64(begin + 600), File: "r.jsonl", Model: strp("anthropic/claude-opus-5-5"),
		Tier: "standard", FreshInputTokens: 1000, LimitID: strp("codex"), Origin: &peerOrigin, Seq: 301,
	}); err != nil {
		t.Fatal(err)
	}
	if err := in.flush(); err != nil {
		t.Fatal(err)
	}
	if n := len(mustQuery(t, ctx, "SELECT 1 FROM readings WHERE limit_id='seven_day_gemini'")); n != 0 {
		t.Errorf("跨机导入旧 seven_day_gemini 未归一，找到 %d 条", n)
	}
	if n := len(mustQuery(t, ctx, "SELECT 1 FROM events WHERE source='codex:codex-a' AND ukey='codex:remote-3p:1'")); n != 0 {
		t.Errorf("跨机导入 Codex 第三方中转模型不应进入 codex:codex-a，找到 %d 条", n)
	}

	if _, err := ctx.DB.Exec(
		"INSERT INTO events (source, tool, account, ukey, ts, file, model, tier, fresh_input_tokens, cached_input_tokens, cache_write_5m_tokens, cache_write_1h_tokens, output_tokens, reasoning_tokens, auto_approved, limit_id, cost, seq) "+
			"VALUES ('claude-a', 'claude', 'claude-a', 'm_mythos_old', ?, 's.jsonl', 'claude-mythos-5-2', 'standard', 1000000, 0, 0, 0, 0, 0, 0, 'seven_day', 8.0, 1)",
		float64(begin+1000),
	); err != nil {
		t.Fatal(err)
	}
	if _, err := ctx.DB.Exec(
		"INSERT INTO readings (source, tool, account, limit_id, window_minutes, ts, used_percent, step, resets_at, seq) VALUES "+
			"('agy:agy-b', 'agy', 'agy-b', 'gemini', ?, ?, 20.0, 0, ?, 1), "+
			"('agy:agy-b', 'agy', 'agy-b', 'seven_day_gemini', ?, ?, 15.0, 0, ?, 2)",
		weekMinutes, float64(begin+1200), resets+2,
		weekMinutes, float64(begin+900), resets,
	); err != nil {
		t.Fatal(err)
	}
	if _, err := ctx.DB.Exec("DELETE FROM meta WHERE key=?", usageCalibrationRepairMetaKey); err != nil {
		t.Fatal(err)
	}
	if err := runCalibrationRepairsOnce(ctx.DB); err != nil {
		t.Fatal(err)
	}
	mythosCost := mustQuery(t, ctx, "SELECT cost FROM events WHERE ukey='m_mythos_old'")[0]
	if mythosCost["cost"] != nil {
		t.Errorf("claude-mythos-5-2 存量金额应清空待重算，实际 %v", mythosCost["cost"])
	}
	resetsRows := mustQuery(t, ctx, "SELECT DISTINCT resets_at FROM readings WHERE source='agy:agy-b' AND limit_id='gemini'")
	if len(resetsRows) != 1 {
		t.Errorf("seven_day_gemini 与 gemini 2 秒抖动应归并到同一 resets_at，实际 %+v", resetsRows)
	}

	if _, err := ctx.DB.Exec(
		"INSERT INTO events (source, tool, account, ukey, ts, file, model, tier, fresh_input_tokens, cached_input_tokens, cache_write_5m_tokens, cache_write_1h_tokens, output_tokens, reasoning_tokens, auto_approved, limit_id, cost, seq) VALUES "+
			"('codex:codex-a', 'codex', 'codex-a', 'm_ultrafast_old', ?, 's.jsonl', 'gpt-6.2-sol', 'ultrafast', 1000, 0, 0, 0, 0, 0, 0, 'codex', 1.0, 20), "+
			"('codex:codex-a', 'codex', 'codex-a', 'm_fast_old', ?, 's.jsonl', 'gpt-6.2-sol', 'fast', 1000, 0, 0, 0, 0, 0, 0, 'codex', 1.0, 21)",
		float64(begin+1300), float64(begin+1400),
	); err != nil {
		t.Fatal(err)
	}
	if _, err := ctx.DB.Exec("DELETE FROM meta WHERE key=?", ultrafastRepriceMetaKey); err != nil {
		t.Fatal(err)
	}
	if err := repriceUltrafastOnce(ctx.DB); err != nil {
		t.Fatal(err)
	}
	if got := mustQuery(t, ctx, "SELECT ukey FROM events WHERE ukey IN ('m_ultrafast_old', 'm_fast_old') AND cost IS NULL"); len(got) != 1 || got[0]["ukey"] != "m_ultrafast_old" {
		t.Errorf("应只清空 Ultrafast 的金额，实际 %v", got)
	}
	if _, err := ctx.DB.Exec("DELETE FROM events WHERE ukey IN ('m_ultrafast_old', 'm_fast_old')"); err != nil {
		t.Fatal(err)
	}

	if _, err := ctx.DB.Exec(
		"INSERT INTO events (source, tool, account, ukey, ts, file, model, tier, fresh_input_tokens, cached_input_tokens, cache_write_5m_tokens, cache_write_1h_tokens, output_tokens, reasoning_tokens, auto_approved, limit_id, cost, seq) VALUES "+
			"('claude-a', 'claude', 'claude-a', 'm_fable_disp', ?, 's.jsonl', 'Claude Fable 5.2', 'standard', 1000, 0, 0, 0, 0, 0, 0, 'seven_day', 5.0, 10), "+
			"('claude-a', 'claude', 'claude-a', 'm_sonnet35', ?, 's.jsonl', 'claude-3-5-sonnet-20241022', 'standard', 1000, 0, 0, 0, 0, 0, 0, 'seven_day', 3.0, 11)",
		float64(begin+1500), float64(begin+1600),
	); err != nil {
		t.Fatal(err)
	}
	claudeA := accountSource("claude-a")
	fableQ, err := loadCycleQuota(ctx.DB, claudeA, Cycle{LimitID: "seven_day_fable", Begin: float64(begin), End: float64(resets), ResetsAt: resets})
	if err != nil {
		t.Fatal(err)
	}
	if len(fableQ.events) != 2 {
		t.Errorf("seven_day_fable 应命中 claude-mythos-5-2 与 Claude Fable 5.2 共 2 条，实际 %d", len(fableQ.events))
	}
	sonnetQ, err := loadCycleQuota(ctx.DB, claudeA, Cycle{LimitID: "seven_day_sonnet", Begin: float64(begin), End: float64(resets), ResetsAt: resets})
	if err != nil {
		t.Fatal(err)
	}
	if len(sonnetQ.events) != 1 || !approx(sonnetQ.total, 3.0) {
		t.Errorf("seven_day_sonnet 应命中 claude-3-5-sonnet-20241022（$3.0），实际 len=%d total=%v", len(sonnetQ.events), sonnetQ.total)
	}
}

func TestWeeklyReadingsFilter5hWindowAndContinuousStep(t *testing.T) {
	ctx := newTestContext(t)
	nowT := time.Unix(1790000100, 0)
	for _, entry := range []reading.Entry{
		{Tool: acctlog.ToolAgy, Account: "agy", LimitID: "gemini", WindowMinutes: 300, Used: 50, ResetsAt: 1790018000, Step: 0},
		{Tool: acctlog.ToolAgy, Account: "agy", LimitID: "gemini", WindowMinutes: 10080, Used: 20, ResetsAt: 1790442000, Step: 0},
	} {
		if _, err := reading.Append(ctx.Args.DataDir, entry, nowT); err != nil {
			t.Fatal(err)
		}
	}
	src := toolSource(acctlog.ToolAgy, "agy")
	if err := src.CollectReadings(ctx); err != nil {
		t.Fatal(err)
	}
	rows := mustQuery(t, ctx, "SELECT limit_id, window_minutes, used_percent, step FROM readings WHERE source='agy:agy'")
	if len(rows) != 1 || rows[0].Int("window_minutes") != 10080 || rows[0].Float("step") != 0 {
		t.Fatalf("应仅入库周限读数且保留 step=0，实际 %+v", rows)
	}
	mustAddEvent(t, ctx, src, testEvent("agy_e1", 1790000050, "f", "gemini-4-neon-high", "gemini", 1_000_000))
	cycles, err := listCycles(ctx.DB, src)
	if err != nil || len(cycles) != 1 {
		t.Fatalf("cycles = %+v (%v)", cycles, err)
	}
	rep := cycReport(t, ctx, src, cycles[0], false, false)
	if rep.QuotaEstimate == nil || rep.QuotaEstimate.RatioRange != nil {
		t.Errorf("连续精度 step=0 落在整数点不应出 RatioRange: %+v", rep.QuotaEstimate)
	}
}

func TestSyncV5RejectsV4AndAlignsCrossMachineAccountIDs(t *testing.T) {
	a := newTestContext(t)
	b := newTestContext(t)

	var v4 bytes.Buffer
	fw := newFrameWriter(&v4)
	_ = writeJSONLine(fw, map[string]any{"t": "hello", "format": syncFormat, "version": 4, "instance": "old", "vector": map[string]int64{}})
	_ = fw.end()
	if _, _, err := readMessage(b, newFrameReader(&v4)); err == nil || !strings.Contains(err.Error(), "同步格式版本 4") {
		t.Fatalf("应拒绝 syncVersion=4，实际 err=%v", err)
	}

	if err := acctlog.AppendSwitch(a.Args.DataDir, acctlog.SwitchEntry{
		TS: 1790000000, Tool: acctlog.ToolCodex, Account: "work", AccountID: "k-shared", Action: "switch",
	}, time.Time{}); err != nil {
		t.Fatal(err)
	}
	if err := acctlog.AppendSwitch(b.Args.DataDir, acctlog.SwitchEntry{
		TS: 1790000000, Tool: acctlog.ToolCodex, Account: "codex-b", AccountID: "k-shared", Action: "switch",
	}, time.Time{}); err != nil {
		t.Fatal(err)
	}
	ev := testEvent("codex:m1", 1790000010, "r.jsonl", "gpt-5.4", "codex", 50000)
	ev.AccountID = "k-shared"
	mustAddEvent(t, a, toolSource(acctlog.ToolCodex, "work"), ev)
	if _, err := a.AddReadingFull("codex:work", acctlog.ToolCodex, "work", "k-shared", "codex", weekMinutes, 1790000100, 15, 1, 1790442000, nil); err != nil {
		t.Fatal(err)
	}

	data, _ := syncMessage(t, a, map[string]int64{})
	stats := syncImport(t, b, data.Bytes())
	if stats.EventsAdded != 1 || stats.ReadingsAdded != 1 {
		t.Fatalf("跨机导入失败: %+v", stats)
	}
	evRows := mustQuery(t, b, "SELECT source, account, account_id, limit_id FROM events WHERE ukey='codex:m1'")
	if len(evRows) != 1 || evRows[0].Str("source") != "codex:codex-b" || evRows[0].Str("account") != "codex-b" || evRows[0].Str("account_id") != "k-shared" {
		t.Errorf("跨机事件未按 AccountID 对齐到本机槽位 codex:codex-b: %+v", evRows)
	}
	rdRows := mustQuery(t, b, "SELECT source, account, limit_id, step FROM readings WHERE tool='codex'")
	if len(rdRows) != 1 || rdRows[0].Str("source") != "codex:codex-b" || rdRows[0].Float("step") != 1 {
		t.Errorf("跨机读数未对齐或丢失 step: %+v", rdRows)
	}

	c := newTestContext(t)
	if err := acctlog.AppendSwitch(c.Args.DataDir, acctlog.SwitchEntry{
		TS: 1790000000, Tool: acctlog.ToolCodex, Account: "work", AccountID: "k-other", Action: "switch",
	}, time.Time{}); err != nil {
		t.Fatal(err)
	}
	if _, _, err := readMessage(c, newFrameReader(bytes.NewReader(data.Bytes()))); err == nil {
		t.Fatalf("同名异号应拒绝导入，实际成功")
	}
	if n := count(t, c, "events", "tool='codex'"); n != 0 {
		t.Errorf("拒绝导入后不应写入任何事件，实际 %d", n)
	}
}

func TestRecordIrrelevantStatusJSONReturnsErrNotReading(t *testing.T) {
	ctx := newTestContext(t)
	args := &Args{DataDir: ctx.Args.DataDir, Account: "claude"}
	if err := runRecord(args, strings.NewReader(`{"status":"ok"}`), time.Unix(1790000000, 0)); !errors.Is(err, reading.ErrNotReading) {
		t.Fatalf("非额度 status JSON 应返回 reading.ErrNotReading，实际 %v", err)
	}
}

func TestCodexCreatorAccountIDUsesSlotstoreShortHashAndSyncs(t *testing.T) {
	a := newTestContext(t)
	b := newTestContext(t)

	const rawCreatorID = "acct_raw_codex_creator_9f8e7d6c"
	wantKey := slotstore.AccountKey(rawCreatorID, "")
	sid := "55555555-5555-4555-8555-555555555555"
	rolloutPath := filepath.Join(a.Args.CodexHome, "sessions", "2026", "12", "05", "rollout-2026-12-05T11-00-00-"+sid+".jsonl")
	writeFile(t, rolloutPath, strings.Join([]string{
		`{"timestamp":"2026-12-05T11:00:00Z","type":"session_meta","payload":{"id":"` + sid + `","session_id":"` + sid + `","creator_account_id":"` + rawCreatorID + `","thread_source":"user"}}`,
		`{"timestamp":"2026-12-05T11:00:01Z","type":"turn_context","payload":{"model":"gpt-5.4"}}`,
		`{"timestamp":"2026-12-05T11:00:05Z","type":"event_msg","payload":{"type":"token_count","info":{"total_token_usage":{"input_tokens":50000,"cached_input_tokens":0,"output_tokens":5000,"total_tokens":55000}}}}`,
	}, "\n")+"\n")

	if _, err := codexPrimary.Sync(a); err != nil {
		t.Fatal(err)
	}
	rows := mustQuery(t, a, "SELECT source, account_id FROM events WHERE tool='codex'")
	if len(rows) != 1 || rows[0].Str("source") != "codex:codex-a" || rows[0].Str("account_id") != wantKey {
		t.Fatalf("CreatorAccountID 未按 slotstore.AccountKey 归一: %+v (want %q)", rows, wantKey)
	}

	if err := acctlog.AppendSwitch(b.Args.DataDir, acctlog.SwitchEntry{
		TS: 1790000000, Tool: acctlog.ToolCodex, Account: "work", AccountID: wantKey, Action: "switch",
	}, time.Time{}); err != nil {
		t.Fatal(err)
	}
	data, _ := syncMessage(t, a, map[string]int64{})
	stats := syncImport(t, b, data.Bytes())
	if stats.EventsAdded != 1 {
		t.Fatalf("跨机导入失败: %+v", stats)
	}
	bRows := mustQuery(t, b, "SELECT source, account, account_id FROM events WHERE tool='codex'")
	if len(bRows) != 1 || bRows[0].Str("source") != "codex:work" || bRows[0].Str("account_id") != wantKey {
		t.Fatalf("跨机导入后未对齐到 codex:work: %+v", bRows)
	}
}

func TestCodexCreatorAccountIDMapsKnownSlotAndAvoidsConflict(t *testing.T) {
	ctx := newTestContext(t)
	idA := slotstore.AccountKey("raw-codex-a", "")
	idB := slotstore.AccountKey("raw-codex-b", "")
	idUnknown := slotstore.AccountKey("raw-codex-unknown", "")

	if err := acctlog.AppendSwitch(ctx.Args.DataDir, acctlog.SwitchEntry{
		TS: 1797000000, Tool: acctlog.ToolCodex, Account: "codex-a", AccountID: idA, Action: "switch",
	}, time.Time{}); err != nil {
		t.Fatal(err)
	}
	if err := acctlog.AppendSwitch(ctx.Args.DataDir, acctlog.SwitchEntry{
		TS: 1797000010, Tool: acctlog.ToolCodex, Account: "codex-b", AccountID: idB, Action: "switch",
	}, time.Time{}); err != nil {
		t.Fatal(err)
	}

	writeRollout := func(sid, rawCreator string) {
		p := filepath.Join(ctx.Args.CodexHome, "sessions", "2026", "12", "01", "rollout-2026-12-01T10-00-00-"+sid+".jsonl")
		writeFile(t, p, strings.Join([]string{
			`{"timestamp":"2026-12-01T10:00:00Z","type":"session_meta","payload":{"id":"` + sid + `","session_id":"` + sid + `","creator_account_id":"` + rawCreator + `","thread_source":"user"}}`,
			`{"timestamp":"2026-12-01T10:00:01Z","type":"turn_context","payload":{"model":"gpt-5.4"}}`,
			`{"timestamp":"2026-12-01T10:00:05Z","type":"event_msg","payload":{"type":"token_count","info":{"total_token_usage":{"input_tokens":10000,"cached_input_tokens":0,"output_tokens":1000,"total_tokens":11000}}}}`,
		}, "\n")+"\n")
	}
	writeRollout("66666666-6666-4666-8666-666666666661", "raw-codex-b")
	writeRollout("66666666-6666-4666-8666-666666666662", "raw-codex-unknown")

	if _, err := codexPrimary.Sync(ctx); err != nil {
		t.Fatal(err)
	}
	rows := mustQuery(t, ctx, "SELECT source, account, COALESCE(account_id, '') AS account_id FROM events WHERE tool='codex' ORDER BY source")
	if len(rows) != 2 {
		t.Fatalf("期望 2 条事件，实际 %+v", rows)
	}
	if rows[0].Str("source") != "codex:codex-a" || rows[0].Str("account_id") != "" {
		t.Fatalf("冲突未归档号不应把 %q 写入 codex:codex-a：%v", idUnknown, rows[0])
	}
	if rows[1].Str("source") != "codex:codex-b" || rows[1].Str("account_id") != idB {
		t.Fatalf("已知 account_id 应反查归入 codex:codex-b：%v", rows[1])
	}
}

func TestCodexSingleSyncPreventsMultiAccountCollisionAndSwitchFallbackMisattribution(t *testing.T) {
	ctx1 := newTestContext(t)
	id1 := slotstore.AccountKey("raw-first", "")
	writeRollout := func(ctx *Context, day, sid, rawCreator string) {
		p := filepath.Join(ctx.Args.CodexHome, "sessions", "2026", "12", day, "rollout-2026-12-"+day+"T10-00-00-"+sid+".jsonl")
		writeFile(t, p, strings.Join([]string{
			`{"timestamp":"2026-12-` + day + `T10:00:00Z","type":"session_meta","payload":{"id":"` + sid + `","session_id":"` + sid + `","creator_account_id":"` + rawCreator + `","thread_source":"user"}}`,
			`{"timestamp":"2026-12-` + day + `T10:00:01Z","type":"turn_context","payload":{"model":"gpt-5.4"}}`,
			`{"timestamp":"2026-12-` + day + `T10:00:05Z","type":"event_msg","payload":{"type":"token_count","info":{"total_token_usage":{"input_tokens":10000,"cached_input_tokens":0,"output_tokens":1000,"total_tokens":11000}}}}`,
		}, "\n")+"\n")
	}
	writeRollout(ctx1, "01", "77777777-7777-4777-8777-777777777701", "raw-first")
	writeRollout(ctx1, "02", "77777777-7777-4777-8777-777777777702", "raw-second")
	if _, err := codexPrimary.Sync(ctx1); err != nil {
		t.Fatal(err)
	}
	ids := mustQuery(t, ctx1, "SELECT DISTINCT COALESCE(account_id, '') AS account_id FROM events WHERE source='codex:codex-a' ORDER BY account_id")
	if len(ids) != 2 || ids[0].Str("account_id") != "" || ids[1].Str("account_id") != id1 {
		t.Fatalf("单轮多账号 rollout 不应向 codex:codex-a 写入两个不同 account_id：%v", ids)
	}

	ctx2 := newTestContext(t)
	idA := slotstore.AccountKey("raw-old-a", "")
	idB := slotstore.AccountKey("raw-known-b", "")
	if err := acctlog.AppendSwitch(ctx2.Args.DataDir, acctlog.SwitchEntry{
		TS: 1790000000, Tool: acctlog.ToolCodex, Account: "codex-b", AccountID: idB, Action: "switch",
	}, time.Time{}); err != nil {
		t.Fatal(err)
	}
	if err := acctlog.AppendSwitch(ctx2.Args.DataDir, acctlog.SwitchEntry{
		TS: 1790000010, Tool: acctlog.ToolCodex, Account: "codex-a", AccountID: idA, Action: "switch",
	}, time.Time{}); err != nil {
		t.Fatal(err)
	}
	writeRollout(ctx2, "05", "77777777-7777-4777-8777-777777777703", "raw-known-b")
	writeRollout(ctx2, "06", "77777777-7777-4777-8777-777777777704", "raw-unsaved-c")
	if _, err := codexPrimary.Sync(ctx2); err != nil {
		t.Fatal(err)
	}
	rows := mustQuery(t, ctx2, "SELECT source, COALESCE(account_id, '') AS account_id FROM events WHERE tool='codex' ORDER BY source")
	if len(rows) != 2 {
		t.Fatalf("期望 2 条事件，实际 %v", rows)
	}
	if rows[0].Str("source") != "codex:codex-a" || rows[0].Str("account_id") != "" {
		t.Fatalf("未归档新号不应被 switches 兜底错记为旧号 idA：%v", rows[0])
	}
	if rows[1].Str("source") != "codex:codex-b" || rows[1].Str("account_id") != idB {
		t.Fatalf("已知号 rollout 应优先按 creator_account_id 反查到 codex:codex-b：%v", rows[1])
	}
}

func TestMultiToolJSONAndTextReportConsistency(t *testing.T) {
	ctx := newTestContext(t)
	var resets int64 = 1_790_000_000
	begin := resets - cycWeek

	mustAddEvent(t, ctx, toolSource(acctlog.ToolClaude, "claude-a"), testEvent("c1", float64(begin+1000), "c.jsonl", "claude-opus-5-5", "seven_day", 1_000_000))
	mustAddEvent(t, ctx, toolSource(acctlog.ToolCodex, "codex-a"), testEvent("x1", float64(begin+1000), "x.jsonl", "gpt-5.4", "codex", 1_000_000))
	mustAddEvent(t, ctx, toolSource(acctlog.ToolAgy, "agy-a"), testEvent("a1", float64(begin+1000), "a.jsonl", "gemini-4-neon-high", "gemini", 1_000_000))
	if _, err := ctx.AddReadingFull("claude-a", "claude", "claude-a", "", "seven_day", weekMinutes, float64(begin+2000), 10, 0.1, resets, nil); err != nil {
		t.Fatal(err)
	}
	if _, err := ctx.AddReadingFull("codex:codex-a", "codex", "codex-a", "", "codex", weekMinutes, float64(begin+2000), 20, 1, resets, nil); err != nil {
		t.Fatal(err)
	}
	if _, err := ctx.AddReadingFull("agy:agy-a", "agy", "agy-a", "", "gemini", weekMinutes, float64(begin+2000), 25, 0, resets, nil); err != nil {
		t.Fatal(err)
	}
	if err := ctx.DB.Close(); err != nil {
		t.Fatal(err)
	}

	baseArgs := append([]string{"history", "--offline", "--no-sync"}, cliPathArgs(ctx)...)
	var jsonOut, textOut, errBuf bytes.Buffer
	if code := run(baseArgs, &jsonOut, &errBuf); code != 0 {
		t.Fatalf("JSON history 退出 %d: %s", code, errBuf.String())
	}
	errBuf.Reset()
	if code := run(append(baseArgs, "--text"), &textOut, &errBuf); code != 0 {
		t.Fatalf("text history 退出 %d: %s", code, errBuf.String())
	}
	var parsed Result
	if err := json.Unmarshal(jsonOut.Bytes(), &parsed); err != nil {
		t.Fatalf("JSON 解析失败: %v", err)
	}
	text := textOut.String()
	for _, want := range []string{"━━ claude-a (USD)", "━━ codex:codex-a (USD)", "━━ agy:agy-a (USD)", "seven_day", "codex", "gemini"} {
		if !strings.Contains(text, want) {
			t.Errorf("--text 缺少 %q:\n%s", want, text)
		}
	}
	if len(parsed.Sources) != 3 {
		t.Errorf("JSON sources = %d，期望 3", len(parsed.Sources))
	}
	for _, key := range []string{"claude-a", "codex:codex-a", "agy:agy-a"} {
		if b := parsed.Sources[key]; b == nil || len(b.Cycles) != 1 || b.Cycles[0].Cost <= 0 {
			t.Errorf("JSON source %s 周期异常: %+v", key, b)
		}
	}
}

func TestCodexRolloutReadingsDedupeAndDetectDrop(t *testing.T) {
	ctx := newTestContext(t)
	var resets int64 = 1_795_000_000
	sessionDir := filepath.Join(ctx.Args.CodexHome, "sessions", "2026", "12", "07")
	rollout := filepath.Join(sessionDir, "rollout-2026-12-07T10-00-00-11111111-1111-1111-1111-111111111111.jsonl")

	writeLines := []string{
		`{"timestamp":"2026-12-07T02:00:00Z","type":"session_meta","payload":{"id":"11111111-1111-1111-1111-111111111111","model_provider":"openai"}}`,
		`{"timestamp":"2026-12-07T02:00:01Z","type":"turn_context","payload":{"model":"gpt-5.4"}}`,
		fmt.Sprintf(`{"timestamp":"2026-12-07T02:01:00Z","type":"event_msg","payload":{"type":"token_count","info":{"total_token_usage":{"input_tokens":1000,"cached_input_tokens":0,"output_tokens":100,"reasoning_output_tokens":0,"total_tokens":1100}},"rate_limits":{"limit_id":"codex","secondary":{"used_percent":40,"window_minutes":10080,"resets_at":%d}}}}`, resets),
		fmt.Sprintf(`{"timestamp":"2026-12-07T02:02:00Z","type":"event_msg","payload":{"type":"token_count","info":{"total_token_usage":{"input_tokens":2000,"cached_input_tokens":0,"output_tokens":200,"reasoning_output_tokens":0,"total_tokens":2200}},"rate_limits":{"limit_id":"codex","secondary":{"used_percent":40,"window_minutes":10080,"resets_at":%d}}}}`, resets),
		fmt.Sprintf(`{"timestamp":"2026-12-07T02:03:00Z","type":"event_msg","payload":{"type":"token_count","info":{"total_token_usage":{"input_tokens":3000,"cached_input_tokens":0,"output_tokens":300,"reasoning_output_tokens":0,"total_tokens":3300}},"rate_limits":{"limit_id":"codex","secondary":{"used_percent":5,"window_minutes":10080,"resets_at":%d}}}}`, resets),
		fmt.Sprintf(`{"timestamp":"2026-12-07T02:04:00Z","type":"event_msg","payload":{"type":"token_count","info":{"total_token_usage":{"input_tokens":4000,"cached_input_tokens":0,"output_tokens":400,"reasoning_output_tokens":0,"total_tokens":4400}},"rate_limits":{"limit_id":"codex","secondary":{"used_percent":15,"window_minutes":10080,"resets_at":%d}}}}`, resets),
	}
	if err := os.MkdirAll(sessionDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(rollout, []byte(strings.Join(writeLines, "\n")+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	if _, err := codexPrimary.Sync(ctx); err != nil {
		t.Fatalf("codex sync: %v", err)
	}
	rows, err := ctx.DB.Query("SELECT used_percent, dropped_from FROM readings WHERE source='codex:codex-a' AND limit_id='codex' ORDER BY ts")
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 3 {
		t.Fatalf("期望去重后共 3 条读数（40, 5<-40, 15），实际 %d 条: %+v", len(rows), rows)
	}
	if rows[0].Float("used_percent") != 40 || !rows[0].IsNull("dropped_from") {
		t.Errorf("第 1 条异常: %+v", rows[0])
	}
	if rows[1].Float("used_percent") != 5 || rows[1].IsNull("dropped_from") || rows[1].Float("dropped_from") != 40 {
		t.Errorf("第 2 条应记 dropped_from=40: %+v", rows[1])
	}
	if rows[2].Float("used_percent") != 15 || !rows[2].IsNull("dropped_from") {
		t.Errorf("第 3 条异常: %+v", rows[2])
	}
}

func TestOpenDBRebuildsCorruptAndKeepsLocked(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	dbPath := filepath.Join(dir, "usage.db")
	if err := os.WriteFile(dbPath, []byte("not a sqlite file"), 0o600); err != nil {
		t.Fatal(err)
	}
	db, err := openDB(dir)
	if err != nil {
		t.Fatalf("损坏文件应自动重建: %v", err)
	}
	ver, err := db.userVersion()
	db.Close()
	if err != nil || ver != schemaVersion {
		t.Fatalf("重建后 user_version = %d (err=%v), want %d", ver, err, schemaVersion)
	}
	if isCorruptSQLiteErr(errors.New("database is locked (SQLITE_BUSY)")) {
		t.Errorf("SQLITE_BUSY 不应被判为损坏")
	}
	if !isCorruptSQLiteErr(errors.New("file is not a database")) {
		t.Errorf("file is not a database 应被判为损坏")
	}
}

func TestCodexSyncSplitsSubscriptionAPIKeyAndUnprefixedRelay(t *testing.T) {
	ctx := newTestContext(t)
	writeRollout := func(day, sid, metaExtra string) {
		p := filepath.Join(ctx.Args.CodexHome, "sessions", "2026", "12", day, "rollout-2026-12-"+day+"T10-00-00-"+sid+".jsonl")
		writeFile(t, p, strings.Join([]string{
			`{"timestamp":"2026-12-` + day + `T10:00:00Z","type":"session_meta","payload":{"id":"` + sid + `","session_id":"` + sid + `"` + metaExtra + `}}`,
			`{"timestamp":"2026-12-` + day + `T10:00:01Z","type":"turn_context","payload":{"model":"gpt-6.2-astra"}}`,
			`{"timestamp":"2026-12-` + day + `T10:00:05Z","type":"event_msg","payload":{"type":"token_count","info":{"total_token_usage":{"input_tokens":100000,"cached_input_tokens":0,"output_tokens":0,"total_tokens":100000}}}}`,
		}, "\n")+"\n")
	}

	const (
		sidSub      = "88888888-8888-4888-8888-888888888801"
		sidAPI      = "88888888-8888-4888-8888-888888888802"
		sidProvider = "88888888-8888-4888-8888-888888888803"
		sidRelay    = "88888888-8888-4888-8888-888888888804"
		sidReLogin  = "88888888-8888-4888-8888-888888888805"
	)

	// 1. 正常 ChatGPT 订阅（creator_account_id 非空）-> codex:codex-a，按 1.5x 计 $1.20
	writeRollout("01", sidSub, `,"account_scoped":true,"creator_account_id":"acct-sub-1","model_provider":"openai"`)
	// 2. 终端 API Key 会话（account_scoped=true 且无 creator_account_id）-> @target:codex，按官方 API 1.0x 计 $0.80
	writeRollout("02", sidAPI, `,"account_scoped":true,"model_provider":"openai"`)
	// 3. 自定义 model_provider 无前缀模型 -> @target:codex，不估价（cost IS NULL）
	writeRollout("03", sidProvider, `,"account_scoped":true,"creator_account_id":"acct-sub-1","model_provider":"cpa"`)
	// 4. 经会话归属日志登记的第三方无前缀中转 -> @target:codex，不估价（cost IS NULL）
	if err := acctlog.AppendSession(ctx.Args.DataDir, acctlog.SessionEntry{
		TS: 1796000000, Tool: acctlog.ToolCodex, SessionID: sidRelay, Account: "cpa-relay", Target: true,
	}, time.Time{}); err != nil {
		t.Fatal(err)
	}
	writeRollout("04", sidRelay, `,"account_scoped":true,"model_provider":"openai"`)
	// 5. 曾切过中转但后续外部重新 codex login（带 creator_account_id）-> 按 creator_account_id 回到 codex:codex-a，计 $1.20
	if err := acctlog.AppendSwitch(ctx.Args.DataDir, acctlog.SwitchEntry{
		TS: 1796300000, Tool: acctlog.ToolCodex, Account: "cpa-relay", Action: "switch", Target: true,
	}, time.Time{}); err != nil {
		t.Fatal(err)
	}
	writeRollout("10", sidReLogin, `,"account_scoped":true,"creator_account_id":"acct-sub-1","model_provider":"openai"`)

	if _, err := codexPrimary.Sync(ctx); err != nil {
		t.Fatalf("codex sync: %v", err)
	}

	rows := mustQuery(t, ctx, "SELECT file, source, COALESCE(account_id, '') AS account_id, cost FROM events WHERE tool='codex' ORDER BY file")
	if len(rows) != 5 {
		t.Fatalf("期望 5 条事件，实际 %v", rows)
	}
	checkRow := func(r Row, wantSource, wantPrefix string, wantCost *float64) {
		t.Helper()
		if r.Str("source") != wantSource {
			t.Fatalf("%s source = %q, want %q (%v)", r.Str("file"), r.Str("source"), wantSource, r)
		}
		if wantPrefix == "" && r.Str("account_id") != "" {
			t.Fatalf("%s account_id = %q, want empty", r.Str("file"), r.Str("account_id"))
		}
		if wantPrefix != "" && !strings.HasPrefix(r.Str("account_id"), wantPrefix) {
			t.Fatalf("%s account_id = %q, want prefix %q", r.Str("file"), r.Str("account_id"), wantPrefix)
		}
		if wantCost == nil {
			if !r.IsNull("cost") {
				t.Fatalf("%s cost = %v, want NULL", r.Str("file"), r["cost"])
			}
		} else if r.IsNull("cost") || math.Abs(r.Float("cost")-*wantCost) > 1e-9 {
			t.Fatalf("%s cost = %v, want %v", r.Str("file"), r["cost"], *wantCost)
		}
	}
	subID := slotstore.AccountKey("acct-sub-1", "")
	subCost, apiCost := 1.20, 0.80
	checkRow(rows[0], "codex:codex-a", subID, &subCost)
	checkRow(rows[1], "@target:codex", "apikey:", &apiCost)
	checkRow(rows[2], "@target:codex", "", nil)
	checkRow(rows[3], "@target:codex", "", nil)
	checkRow(rows[4], "codex:codex-a", subID, &subCost)

	// segmentReport 对 @target:codex 的 CostParts 拆分必须按官方 API 1.0x 计算，与总花费一致
	book, err := ctx.Book(codexTargetSrc, false)
	if err != nil {
		t.Fatal(err)
	}
	seg, err := segmentReport(ctx.DB, book, codexTargetSrc, 0, 2e9)
	if err != nil {
		t.Fatal(err)
	}
	if math.Abs(seg.Cost-0.80) > 1e-9 || math.Abs(seg.CostParts.FreshInput-0.80) > 1e-9 {
		t.Fatalf("target segmentReport cost=%v parts=%+v, want 0.80", seg.Cost, seg.CostParts)
	}

	// 即使默认槽位 codex-a 是已归档 API Key 槽位，携带 creator_account_id 的其他订阅槽位会话也应正常反查回 codex-b
	ctxSlot := newTestContext(t)
	homeSlot := filepath.Dir(filepath.Clean(ctxSlot.Args.CodexHome))
	writeFile(t, filepath.Join(homeSlot, ".local/state/zeta-codex-accounts/auths/codex-a.json"), `{"auth_mode":"apikey","OPENAI_API_KEY":"sk-slot-a"}`)
	subBID := slotstore.AccountKey("acct-sub-b", "")
	if err := acctlog.AppendSwitch(ctxSlot.Args.DataDir, acctlog.SwitchEntry{
		TS: 1796500000, Tool: acctlog.ToolCodex, Account: "codex-b", AccountID: subBID, Action: "switch",
	}, time.Time{}); err != nil {
		t.Fatal(err)
	}
	pSubB := filepath.Join(ctxSlot.Args.CodexHome, "sessions", "2026", "12", "01", "rollout-2026-12-01T10-00-00-88888888-8888-4888-8888-888888888806.jsonl")
	writeFile(t, pSubB, strings.Join([]string{
		`{"timestamp":"2026-12-01T10:00:00Z","type":"session_meta","payload":{"id":"88888888-8888-4888-8888-888888888806","session_id":"88888888-8888-4888-8888-888888888806","account_scoped":true,"creator_account_id":"acct-sub-b","model_provider":"openai"}}`,
		`{"timestamp":"2026-12-01T10:00:01Z","type":"turn_context","payload":{"model":"gpt-6.2-astra"}}`,
		`{"timestamp":"2026-12-01T10:00:05Z","type":"event_msg","payload":{"type":"token_count","info":{"total_token_usage":{"input_tokens":100000,"output_tokens":0,"total_tokens":100000}}}}`,
	}, "\n")+"\n")
	if _, err := codexPrimary.Sync(ctxSlot); err != nil {
		t.Fatal(err)
	}
	slotRows := mustQuery(t, ctxSlot, "SELECT file, source, COALESCE(account_id, '') AS account_id, cost FROM events WHERE tool='codex'")
	if len(slotRows) != 1 {
		t.Fatalf("期望 1 条事件，实际 %v", slotRows)
	}
	checkRow(slotRows[0], "codex:codex-b", subBID, &subCost)
}
