package usagestats

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/dzshzx/Zeta/helper/reading"
)

const (
	weekInfo  = `{"unifiedWindows":{"seven_day":{"utilization":0.9,"resetsAt":1795313110}}}`
	weekUsage = `{"rate_limits_available":true,"rate_limits":{"seven_day":{"utilization":40,"resets_at":"2026-11-22T02:05:10Z"}}}`
)

func TestRecordWritesToExplicitAccount(t *testing.T) {
	ctx := newTestContext(t)
	ctx.Args.Account = "agy:agy-a"
	now := time.Unix(1795300000, 0)
	for _, in := range []string{weekInfo, weekInfo, strings.Replace(weekInfo, `"utilization":0.9`, `"utilization":0.91`, 1)} {
		if err := runRecord(ctx.Args, strings.NewReader(in), now); err != nil {
			t.Fatal(err)
		}
	}
	lines, bad, err := reading.ReadLog(ctx.Args.rateLimitLogFor("agy", "agy-a"))
	if err != nil || bad != 0 || len(lines) != 2 {
		t.Fatalf("ReadLog = %+v (bad=%d, err=%v)，期望 2 行", lines, bad, err)
	}
	if lines[0].TS != 1795300000 || lines[0].EffectiveTool() != "agy" || lines[0].EffectiveLimitID() != "seven_day" || lines[0].Used != 90 || lines[0].ResetsAt != 1795313110 {
		t.Errorf("第 1 行读数 = %+v", lines[0])
	}
	if lines[1].Used != 91 || lines[1].ResetsAt != 1795313110 {
		t.Errorf("第 2 行读数 = %+v", lines[1])
	}
}

func TestRecordRequiresExplicitAccount(t *testing.T) {
	ctx := newTestContext(t)
	if err := runRecord(ctx.Args, strings.NewReader(weekUsage), time.Unix(1795300000, 0)); err == nil {
		t.Fatal("未指定 --account 应报错（零 Claude 实时探针回退）")
	}
}

func TestRecordRejectsUnknownInput(t *testing.T) {
	ctx := newTestContext(t)
	ctx.Args.Account = "agy:agy-a"
	if err := runRecord(ctx.Args, strings.NewReader(`{"type":"assistant"}`), time.Now()); !errors.Is(err, reading.ErrNotReading) {
		t.Errorf("err = %v，期望 reading.ErrNotReading", err)
	}
}

func TestRecordedReadingFeedsTheCycleReport(t *testing.T) {
	ctx := newTestContext(t)
	ctx.Args.Account = "claude:claude-a"
	var resets int64 = 1_790_000_000
	for i := int64(1); i <= 6; i++ {
		cycAddEvent(t, ctx, "claude-a", resets-cycWeek+i*1000)
	}
	info := `{"unifiedWindows":{"seven_day":{"utilization":0.3,"resetsAt":1790000000}}}`
	if err := runRecord(ctx.Args, strings.NewReader(info), time.Unix(resets-cycWeek+7000, 0)); err != nil {
		t.Fatal(err)
	}
	if err := accountSource("claude-a").CollectReadings(ctx); err != nil {
		t.Fatal(err)
	}
	rows := mustQuery(t, ctx, "SELECT used_percent, resets_at FROM readings WHERE source='claude-a'")
	if len(rows) != 1 || rows[0].Float("used_percent") != 30 || rows[0].Int("resets_at") != resets {
		t.Fatalf("readings = %v，期望一行 30%%、重置于 %d", rows, resets)
	}
}
