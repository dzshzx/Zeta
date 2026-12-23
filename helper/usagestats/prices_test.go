package usagestats

import (
	"testing"

	"github.com/dzshzx/Zeta/helper/acctlog"
)

func TestAgyClaudeModelStaticPricing(t *testing.T) {
	ctx := newTestContext(t)
	agySrc := toolSource(acctlog.ToolAgy, "agy-a")
	book, err := ctx.Book(agySrc, false)
	if err != nil {
		t.Fatal(err)
	}
	ev := &Event{
		Tool:               acctlog.ToolAgy,
		Model:              strp("claude-opus-5-5"),
		Tier:               "standard",
		Ts:                 1797660000,
		FreshInputTokens:   1_000_000,
		CachedInputTokens:  1_000_000,
		CacheWrite1hTokens: 0,
		OutputTokens:       0,
	}
	cost, pid := book.Cost(ev)
	if cost == nil || *cost <= 0 || pid != nil {
		t.Fatalf("Antigravity Claude Opus 5.5 静态计价异常: cost=%v pid=%v", cost, pid)
	}
}

func TestBuiltInPricingCacheAndStreamingReprice(t *testing.T) {
	ctx := newTestContext(t)
	agySrc := toolSource(acctlog.ToolAgy, "agy-a")
	book1, err := ctx.Book(agySrc, false)
	if err != nil {
		t.Fatal(err)
	}
	if name, exact := book1.Resolve(strp("gemini-helium-tiered-xhigh")); name == nil || *name != "gemini-helium-tiered" || !exact {
		t.Fatalf("Resolve(gemini-helium-tiered-xhigh) = (%v, %v), want (gemini-helium-tiered, true)", name, exact)
	}
	if got := book1.normModel[[2]string{acctlog.ToolAgy, "gemini-helium-tiered-xhigh"}]; got != "gemini-helium-tiered" {
		t.Fatalf("Resolve 应复用并填充 normModel 缓存，实际 %q", got)
	}

	// 写入混合事件：可补算的 Helium、无价未知模型、model 为 NULL，再清空 cost 验证流式 RepriceMissing
	for _, ev := range []*Event{
		{Tool: acctlog.ToolAgy, Ukey: "agy:helium", Ts: 1797660000, Model: strp("gemini-helium-tiered-xhigh"), Tier: "standard", FreshInputTokens: 1_000_000},
		{Tool: acctlog.ToolAgy, Ukey: "agy:unknown", Ts: 1797660001, Model: strp("gemini-3.8-flash-low"), Tier: "standard", FreshInputTokens: 1_000_000},
		{Tool: acctlog.ToolAgy, Ukey: "agy:nil-model", Ts: 1797660002, Model: nil, Tier: "standard", FreshInputTokens: 1_000_000},
	} {
		if _, err := ctx.AddEvent(agySrc, ev); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := ctx.DB.Exec("UPDATE events SET cost=NULL, price_id=NULL WHERE source=?", agySrc.Name()); err != nil {
		t.Fatal(err)
	}
	if err := ctx.RepriceMissing(agySrc); err != nil {
		t.Fatal(err)
	}
	book2, err := ctx.Book(agySrc, false)
	if err != nil {
		t.Fatal(err)
	}
	if book2 != book1 {
		t.Fatal("内建定价来源在 RepriceMissing 后应复用原有 PriceBook 实例与缓存")
	}
	rows := mustQuery(t, ctx, "SELECT ukey, cost FROM events WHERE source=? ORDER BY ukey", agySrc.Name())
	if len(rows) != 3 {
		t.Fatalf("事件数 = %d, want 3", len(rows))
	}
	if rows[0].Str("ukey") != "agy:helium" || rows[0].IsNull("cost") || !approx(rows[0].Float("cost"), 1.5) {
		t.Errorf("agy:helium 补算结果 = %v, want 1.5", rows[0])
	}
	if rows[1].Str("ukey") != "agy:nil-model" || !rows[1].IsNull("cost") {
		t.Errorf("agy:nil-model 应保持 cost NULL，实际 %v", rows[1])
	}
	if rows[2].Str("ukey") != "agy:unknown" || !rows[2].IsNull("cost") {
		t.Errorf("agy:unknown 应保持 cost NULL，实际 %v", rows[2])
	}

	// 验证 @target:codex 在流式 RepriceMissing 中保持 API Key 与第三方中转隔离（依赖 ev.Source 与 ev.AccountID）
	for _, ev := range []*Event{
		{Tool: acctlog.ToolCodex, AccountID: "apikey:test", Ukey: "codex:api", Ts: 1797660010, Model: strp("gpt-6.2-astra"), Tier: "standard", FreshInputTokens: 100_000},
		{Tool: acctlog.ToolCodex, AccountID: "", Ukey: "codex:relay", Ts: 1797660011, Model: strp("gpt-6.2-astra"), Tier: "standard", FreshInputTokens: 100_000},
	} {
		if _, err := ctx.AddEvent(codexTargetSrc, ev); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := ctx.DB.Exec("UPDATE events SET cost=NULL, price_id=NULL WHERE source=?", codexTargetSrc.Name()); err != nil {
		t.Fatal(err)
	}
	if err := ctx.RepriceMissing(codexTargetSrc); err != nil {
		t.Fatal(err)
	}
	targetRows := mustQuery(t, ctx, "SELECT ukey, cost FROM events WHERE source=? ORDER BY ukey", codexTargetSrc.Name())
	if len(targetRows) != 2 {
		t.Fatalf("target 事件数 = %d, want 2", len(targetRows))
	}
	if targetRows[0].Str("ukey") != "codex:api" || targetRows[0].IsNull("cost") || !approx(targetRows[0].Float("cost"), 0.80) {
		t.Errorf("codex:api 应按官方 API 1x 补算为 0.80，实际 %v", targetRows[0])
	}
	if targetRows[1].Str("ukey") != "codex:relay" || !targetRows[1].IsNull("cost") {
		t.Errorf("codex:relay 应保持 cost NULL，实际 %v", targetRows[1])
	}
}
