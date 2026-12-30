package accounts

import (
	"encoding/json"
	"errors"
	"math"
	"slices"
	"testing"
	"time"

	"github.com/dzshzx/Zeta/helper/coreapi"
)

var now = time.UnixMilli(1_795_000_000_000)

func labels(s Snapshot) []string {
	out := make([]string, 0, len(s.Windows))
	for _, w := range s.Windows {
		out = append(out, w.Label)
	}
	return out
}

func sampleSnapshot() Snapshot {
	w1 := NewPercentWindow("weekly_all", "weekly", "", "seven_day", 10080, 1, 86, time.Date(2026, 11, 21, 17, 0, 0, 685462000, time.UTC))
	w1.Active = true
	w2 := NewPercentWindow("weekly_scoped", "weekly", "Fable", "seven_day_fable", 10080, 1, 78, time.Date(2026, 11, 21, 16, 59, 59, 685664000, time.UTC))
	return Snapshot{
		Subscription: "codex",
		Windows:      []Window{w1, w2},
		Extra:        &Extra{Enabled: false},
		UpdatedAt:    now,
	}
}

func TestWindowConstructionPrecisionAndLabels(t *testing.T) {
	s := sampleSnapshot()
	if got := labels(s); !slices.Equal(got, []string{"每周 · 全部模型", "每周 · Fable"}) {
		t.Fatalf("窗口 %q", got)
	}
	w := s.Windows[0]
	want := time.Date(2026, 11, 21, 17, 0, 0, 685462000, time.UTC)
	if coreapi.FormatPercent(w.Used*100, w.Step) != "86" || w.Severity != Warning || !w.ResetsAt.Equal(want) || !w.Active {
		t.Fatalf("第一个窗口 %+v", w)
	}

	precise := NewPercentWindow("session_scoped", "session", "Gemini", "gemini", 300, 0, 0.00456789, want)
	clampedHigh := NewPercentWindow("weekly_scoped", "weekly", "Gemini", "gemini", 10080, 0, 120.5, want)
	clampedNaN := NewPercentWindow("session", "session", "", "", 0, 1, math.NaN(), time.Time{})
	if math.Abs(precise.Used-0.0000456789) > 1e-12 || precise.Step != 0 || precise.LimitID != "gemini" || precise.WindowMinutes != 300 {
		t.Fatalf("高精度窗口不对：%+v", precise)
	}
	if clampedHigh.Used != 1.0 || clampedHigh.Severity != Critical {
		t.Fatalf("上限钳位不对：%+v", clampedHigh)
	}
	if clampedNaN.Used != 0 || clampedNaN.LimitID != "five_hour" || clampedNaN.WindowMinutes != 300 {
		t.Fatalf("NaN 与默认元数据不对：%+v", clampedNaN)
	}
}

func TestApplyRateLimitUpdatesWindowsAndPreservesRest(t *testing.T) {
	resets5h := time.UnixMilli(1_795_057_510_000).UTC()
	resets7d := time.UnixMilli(1_795_313_110_000).UTC()
	u := RateLimitUpdate{
		Windows: []Window{
			NewPercentWindow("session", "session", "", "five_hour", 300, 1, 25, resets5h),
			NewPercentWindow("weekly_all", "weekly", "", "seven_day", 10080, 1, 40, resets7d),
		},
		Blocked: new(false),
	}
	fromEvent, changed := ApplyRateLimit(nil, u, now)
	if !changed {
		t.Fatal("首次事件应返回 changed=true")
	}
	kinds := func(s Snapshot) []string {
		var out []string
		for _, w := range s.Windows {
			out = append(out, w.Kind)
		}
		return out
	}
	if got := kinds(fromEvent); !slices.Equal(got, []string{"session", "weekly_all"}) || fromEvent.Blocked {
		t.Fatalf("%q %+v", got, fromEvent)
	}
	if !fromEvent.Windows[0].ResetsAt.Equal(resets5h) {
		t.Fatalf("重置时刻 %v", fromEvent.Windows[0].ResetsAt)
	}

	server := sampleSnapshot()
	wWarn := NewPercentWindow("session", "session", "", "five_hour", 300, 1, 90, resets5h)
	wWarn.Severity = Warning
	merged, changed := ApplyRateLimit(&server, RateLimitUpdate{
		Windows: []Window{wWarn, NewPercentWindow("weekly_all", "weekly", "", "seven_day", 10080, 1, 40, resets7d)},
		Blocked: new(false),
	}, now.Add(time.Millisecond))
	if !changed {
		t.Fatal("合并新窗口应返回 changed=true")
	}
	if got := kinds(merged); !slices.Equal(got, []string{"session", "weekly_all", "weekly_scoped"}) {
		t.Fatalf("合并以后 %q", got)
	}
	if merged.Windows[0].Severity != Warning || merged.Windows[1].Used != 0.4 || !merged.Windows[1].Active || merged.Windows[2].Used != 0.78 {
		t.Fatalf("%+v", merged.Windows)
	}
	if len(server.Windows) != 2 {
		t.Fatal("合并不该改原来的")
	}

	rejected, changed := ApplyRateLimit(&merged, RateLimitUpdate{
		Windows:      []Window{NewPercentWindow("session", "session", "", "five_hour", 300, 1, 100, resets5h)},
		Blocked:      new(true),
		BlockedUntil: resets5h,
	}, now.Add(2*time.Millisecond))
	if !changed || !rejected.Blocked || !rejected.BlockedUntil.Equal(resets5h) {
		t.Fatalf("被拒：changed=%v %+v", changed, rejected)
	}
	later := rejected.At(resets5h.Add(time.Millisecond))
	if later.Blocked || later.Windows[0].Used != 0 || !later.Windows[0].ResetsAt.IsZero() {
		t.Fatalf("过了重置时刻：%+v", later)
	}
	if rejected.Windows[0].Used != 1.0 {
		t.Fatal("At 不该改原来的")
	}

	if _, changed := ApplyRateLimit(&merged, RateLimitUpdate{}, now); changed {
		t.Fatal("空事件不算变化")
	}
}

func TestSnapshotAndRateLimitBodyRoundTrips(t *testing.T) {
	s := sampleSnapshot()
	s.Blocked = true
	s.BlockedUntil = time.UnixMilli(1_795_057_510_000).UTC()
	s.Extra = &Extra{
		Enabled:           true,
		UsedMin:           new(1250.0),
		LimitMin:          new(5000.0),
		BalanceMin:        new(3750.0),
		Currency:          "USD",
		Used:              new(0.25),
		DecimalPlaces:     new(2),
		DisabledReason:    "org_level_disabled",
		UserDisabled:      true,
		SpendLimitReached: true,
		Daily:             &ExtraWindow{UsedMin: new(300.0), LimitMin: new(1000.0), Used: new(0.3), ResetsAt: time.Date(2026, 11, 20, 0, 0, 0, 0, time.UTC)},
		Weekly:            &ExtraWindow{UsedMin: new(900.0), LimitMin: new(3000.0), Used: new(0.3), ResetsAt: time.Date(2026, 11, 24, 0, 0, 0, 0, time.UTC)},
	}
	data, err := json.Marshal(s)
	if err != nil {
		t.Fatal(err)
	}
	back, err := UnmarshalSnapshot(data)
	if err != nil {
		t.Fatal(err)
	}
	again, _ := json.Marshal(back)
	if string(again) != string(data) {
		t.Fatalf("Snapshot round-trip 变了：\n%s\n%s", data, again)
	}

	if _, err := UnmarshalSnapshot([]byte(`{"models":[]}`)); !errors.Is(err, ErrNotUsage) {
		t.Fatalf("非额度对象应返回 ErrNotUsage：%v", err)
	}

	u := RateLimitUpdate{
		Windows:      s.Windows,
		Extra:        NewCreditsExtra(48212),
		Plan:         "ChatGPT Pro 200",
		Blocked:      new(true),
		BlockedUntil: s.BlockedUntil,
	}
	body := RateLimitBodyFromUpdate(u)
	if body.IsEmpty() {
		t.Fatal("RateLimitBody 不应为空")
	}
	gotU := RateLimitUpdateFromBody(body)
	if gotU.Plan != u.Plan || gotU.Blocked == nil || !*gotU.Blocked || !gotU.BlockedUntil.Equal(u.BlockedUntil) ||
		!gotU.Extra.Equal(u.Extra) || !slices.EqualFunc(gotU.Windows, u.Windows, Window.Equal) {
		t.Fatalf("RateLimitBody 往返不一致：\ngot  %+v\nwant %+v", gotU, u)
	}
}

func TestApplyRateLimitTimezoneZeroResetAndClearsUnavailable(t *testing.T) {
	prev := Snapshot{
		Windows: []Window{{
			Kind: "session", Group: "session", LimitID: "five_hour", WindowMinutes: 300, Step: 1, Used: 0.29,
			ResetsAt: time.Unix(1_795_057_510, 0).In(time.FixedZone("CST", 8*3600)),
			Severity: Normal, Label: "5 小时", LabelCode: "quotaSession",
		}},
		UpdatedAt: now,
	}
	same := RateLimitUpdate{Windows: []Window{
		NewPercentWindow("session", "session", "", "five_hour", 300, 1, 29, time.Unix(1_795_057_510, 0).UTC()),
	}}
	if _, changed := ApplyRateLimit(&prev, same, now.Add(time.Second)); changed {
		t.Fatal("同值不同时区事件不应算变化")
	}
	zeroReset := RateLimitUpdate{Windows: []Window{
		NewPercentWindow("session", "session", "", "five_hour", 300, 1, 40, time.Time{}),
	}}
	got, changed := ApplyRateLimit(nil, zeroReset, now)
	if !changed || !got.Windows[0].ResetsAt.IsZero() {
		t.Fatalf("零值重置时刻不对：changed=%v win=%+v", changed, got.Windows)
	}
	if at := got.At(now); at.Windows[0].Used != 0.4 {
		t.Fatalf("零值重置时刻不应被 At 归零：%+v", at.Windows)
	}
	unavail := Snapshot{Unavailable: true, UpdatedAt: now}
	recovered, changed := ApplyRateLimit(&unavail, same, now.Add(time.Second))
	if !changed || recovered.Unavailable {
		t.Fatalf("收到有效窗口应清除 Unavailable：changed=%v snap=%+v", changed, recovered)
	}
	exp := Snapshot{Windows: []Window{{Kind: "session", Group: "session", Used: 0.9, ResetsAt: now.Add(time.Minute), Active: true}}}
	if cleared := exp.At(now.Add(2 * time.Minute)); cleared.Windows[0].Used != 0 || cleared.Windows[0].Active {
		t.Fatalf("过期窗口应清零并取消 Active：%+v", cleared.Windows[0])
	}
}

func TestApplyRateLimitMultiBucketAndEmptyBlocked(t *testing.T) {
	t5h := time.Date(2026, 11, 21, 17, 0, 0, 0, time.UTC)
	t7d := time.Date(2026, 11, 28, 17, 0, 0, 0, time.UTC)
	wWeekly := NewPercentWindow("weekly_all", "weekly", "", "codex", 10080, 1, 35, t7d)
	wWeekly.Active = true
	base := Snapshot{
		Subscription: "codex",
		Plan:         "ChatGPT Pro",
		Windows: []Window{
			NewPercentWindow("session", "session", "", "codex", 300, 1, 20, t5h),
			wWeekly,
		},
		UpdatedAt: now,
	}

	sparkW2 := NewPercentWindow("weekly_scoped", "weekly", "GPT-5.3-Codex-Spark", "codex_bengalfox", 10080, 1, 90.5, t7d.Add(time.Hour))
	sparkW2.Active = true
	sparkEv := RateLimitUpdate{
		Windows: []Window{
			NewPercentWindow("session_scoped", "session", "GPT-5.3-Codex-Spark", "codex_bengalfox", 300, 1, 15.25, t5h.Add(time.Hour)),
			sparkW2,
		},
	}
	afterSpark, changed := ApplyRateLimit(&base, sparkEv, now.Add(time.Second))
	if !changed || len(afterSpark.Windows) != 4 {
		t.Fatalf("并入独立桶：changed=%v wins=%+v", changed, afterSpark.Windows)
	}
	if afterSpark.Windows[0].Kind != "session" || afterSpark.Windows[0].Used != 0.2 ||
		afterSpark.Windows[1].Kind != "weekly_all" || afterSpark.Windows[1].Used != 0.35 || !afterSpark.Windows[1].Active {
		t.Fatalf("默认桶被意外改动：%+v", afterSpark.Windows[:2])
	}
	if afterSpark.Windows[2].Scope != "GPT-5.3-Codex-Spark" || afterSpark.Windows[2].Label != "5 小时 · GPT-5.3-Codex-Spark" ||
		afterSpark.Windows[3].Scope != "GPT-5.3-Codex-Spark" || afterSpark.Windows[3].Active || afterSpark.Windows[3].Label != "每周 · GPT-5.3-Codex-Spark" {
		t.Fatalf("独立桶字段或 Active 不符：%+v", afterSpark.Windows[2:])
	}

	if _, changed := ApplyRateLimit(&afterSpark, sparkEv, now.Add(2*time.Second)); changed {
		t.Fatal("同值多桶事件不应触发变更")
	}

	sparkUpdated := RateLimitUpdate{
		Windows: []Window{
			NewPercentWindow("session_scoped", "session", "GPT-5.3-Codex-Spark", "codex_bengalfox", 300, 1, 22.5, t5h.Add(time.Hour)),
		},
	}
	afterSpark2, changed := ApplyRateLimit(&afterSpark, sparkUpdated, now.Add(3*time.Second))
	if !changed || len(afterSpark2.Windows) != 4 || afterSpark2.Windows[2].Used != 0.225 {
		t.Fatalf("独立桶原地更新失败：changed=%v wins=%+v", changed, afterSpark2.Windows)
	}

	blockedPrev := afterSpark2
	blockedPrev.Blocked = true
	blockedPrev.BlockedUntil = now.Add(time.Hour)
	defaultUpdated := RateLimitUpdate{
		Windows: []Window{NewPercentWindow("weekly_all", "weekly", "", "codex", 10080, 1, 40, t7d)},
	}
	afterDefault, changed := ApplyRateLimit(&blockedPrev, defaultUpdated, now.Add(4*time.Second))
	if !changed || !afterDefault.Blocked || !afterDefault.BlockedUntil.Equal(blockedPrev.BlockedUntil) {
		t.Fatalf("Blocked=nil 不应清除既有 Blocked：changed=%v snap=%+v", changed, afterDefault)
	}
	if afterDefault.Windows[1].Used != 0.4 || !afterDefault.Windows[1].Active || afterDefault.Windows[2].Used != 0.225 {
		t.Fatalf("更新默认桶后窗口状态不对：%+v", afterDefault.Windows)
	}

	unavail := Snapshot{Unavailable: true, UpdatedAt: now}
	recovered, changed := ApplyRateLimit(&unavail, defaultUpdated, now.Add(5*time.Second))
	if !changed || recovered.Unavailable || len(recovered.Windows) != 1 {
		t.Fatalf("有效窗口应清除 Unavailable：changed=%v snap=%+v", changed, recovered)
	}
}

func TestParseQuotaPayloadCLIStdinShapesAndErrors(t *testing.T) {
	for _, tc := range []struct {
		name      string
		raw       string
		wantCount int
	}{
		{"typed_snapshot", `{"subscription":"codex","windows":[{"kind":"weekly_all","group":"weekly","limitId":"codex","windowMinutes":10080,"step":1,"used":0.4,"resetsAt":"2026-11-22T02:05:10Z"}]}`, 1},
		{"rate_limit_event", `{"type":"rate_limit_event","rate_limit_info":{"status":"allowed","unifiedWindows":{"seven_day":{"utilization":0.9,"resetsAt":1795313110}}}}`, 1},
		{"bare_info", `{"status":"allowed","unifiedWindows":{"five_hour":{"utilization":0.25,"resetsAt":1795057510},"seven_day":{"utilization":0.4,"resetsAt":1795313110}}}`, 2},
		{"get_usage", `{"rate_limits_available":true,"rate_limits":{"seven_day":{"utilization":40,"utilization_precise":40.3,"resets_at":"2026-11-22T02:05:10Z"}}}`, 1},
		{"unavailable", `{"rate_limits_available":false}`, 0},
		{"status_allowed", `{"status":"allowed"}`, 0},
		{"status_warning", `{"status":"allowed_warning"}`, 0},
		{"status_rejected", `{"status":"rejected","resetsAt":1795057510}`, 0},
	} {
		snap, err := ParseQuotaPayload([]byte(tc.raw), now)
		if err != nil || len(snap.Windows) != tc.wantCount {
			t.Fatalf("%s: snap=%+v err=%v, want %d windows", tc.name, snap, err, tc.wantCount)
		}
	}

	for _, bad := range []string{
		`{"type":"assistant"}`,
		`{"status":"ok"}`,
		`{"type":"assistant","status":"completed"}`,
		`{"status":"SUCCESS","command":{}}`,
		`[1]`,
		`not json`,
		`null`,
		`{}`,
		`{"rate_limit_info":3}`,
		`{"unifiedWindows":null}`,
	} {
		if _, err := ParseQuotaPayload([]byte(bad), now); !errors.Is(err, ErrNotUsage) {
			t.Errorf("%s: err = %v, want ErrNotUsage", bad, err)
		}
	}
}

func TestApplyRateLimitUpgradesLegacyWindowMetadata(t *testing.T) {
	resets := time.Unix(1_795_057_510, 0).UTC()
	legacy := Snapshot{
		Windows: []Window{{
			Kind: "session", Group: "session", Used: 0.29,
			ResetsAt: resets,
			Severity: Normal, Label: "5 小时", LabelCode: "quotaSession",
		}},
		UpdatedAt: now,
	}
	ev := RateLimitUpdate{Windows: []Window{
		NewPercentWindow("session", "session", "", "five_hour", 300, 1, 29, resets),
	}}
	next, changed := ApplyRateLimit(&legacy, ev, now.Add(time.Second))
	if !changed || len(next.Windows) != 1 {
		t.Fatalf("旧缓存升级应返回 changed=true：changed=%v wins=%+v", changed, next.Windows)
	}
	w := next.Windows[0]
	if w.LimitID != "five_hour" || w.WindowMinutes != 300 || w.Step != 1 {
		t.Fatalf("升级后的窗口元数据不对：%+v", w)
	}
	entries := SnapshotReadingEntries("codex", "work", "acct-1", next)
	if len(entries) != 1 || entries[0].Step != 1 || entries[0].LimitID != "five_hour" || entries[0].WindowMinutes != 300 {
		t.Fatalf("读数条目步长不对：%+v", entries)
	}
}

func TestApplyRateLimitUpdatesExtraBalanceIdempotently(t *testing.T) {
	base := Snapshot{
		Subscription: "codex",
		Plan:         "ChatGPT Plus",
		Windows: []Window{
			NewPercentWindow("session", "session", "", "codex", 300, 1, 4, time.Date(2026, 12, 9, 5, 45, 18, 0, time.UTC)),
		},
		Extra:     NewCreditsExtra(48212),
		UpdatedAt: now,
	}
	if base.Extra == nil || base.Extra.BalanceMin == nil || *base.Extra.BalanceMin != 48212 {
		t.Fatalf("初始 Extra 不对：%+v", base.Extra)
	}

	if _, changed := ApplyRateLimit(&base, RateLimitUpdate{Extra: NewCreditsExtra(48212)}, now.Add(time.Second)); changed {
		t.Fatal("同值 extra 事件不应算变化")
	}

	next, changed := ApplyRateLimit(&base, RateLimitUpdate{Extra: NewCreditsExtra(48100)}, now.Add(2*time.Second))
	if !changed || len(next.Windows) != 1 || next.Extra == nil || next.Extra.BalanceMin == nil || *next.Extra.BalanceMin != 48100 {
		t.Fatalf("余额更新失败：changed=%v snap=%+v", changed, next)
	}
}

func TestMergeUsageExtraRetentionAndTransitions(t *testing.T) {
	extraEnabled := NewCreditsExtra(2331)
	extraDisabled := &Extra{Enabled: false}
	win := Window{Kind: "session", Group: "session", Used: 0.2, ResetsAt: now.Add(time.Hour)}

	prevWithWin := Snapshot{Windows: []Window{win}, UpdatedAt: now}
	parsedExtraOnly := Snapshot{Extra: extraEnabled, UpdatedAt: now.Add(time.Minute)}
	merged, fresh := MergeUsage(&prevWithWin, parsedExtraOnly, now.Add(time.Minute))
	if fresh || len(merged.Windows) != 1 || merged.Windows[0].Used != 0.2 ||
		merged.Extra == nil || !merged.Extra.Enabled || *merged.Extra.BalanceMin != 2331 {
		t.Fatalf("没取到窗口时应保留旧窗口并换上新 Extra：fresh=%v snap=%+v", fresh, merged)
	}

	merged, fresh = MergeUsage(&Snapshot{UpdatedAt: now}, parsedExtraOnly, now.Add(time.Minute))
	if !fresh || len(merged.Windows) != 0 || merged.Extra == nil || *merged.Extra.BalanceMin != 2331 {
		t.Fatalf("只有积分的快照应合并为 fresh：fresh=%v snap=%+v", fresh, merged)
	}

	prevExtraOnly := Snapshot{Extra: extraEnabled, UpdatedAt: now}
	emptyParsed := Snapshot{UpdatedAt: now.Add(time.Minute)}
	kept, fresh := MergeUsage(&prevExtraOnly, emptyParsed, now.Add(time.Minute))
	if fresh || kept.Extra == nil || !kept.Extra.Enabled || *kept.Extra.BalanceMin != 2331 {
		t.Fatalf("空快照不应冲掉既有 Extra：fresh=%v snap=%+v", fresh, kept)
	}

	prevBoth := Snapshot{Windows: []Window{win}, Extra: extraEnabled, UpdatedAt: now}
	parsedWinNoExtra := Snapshot{Windows: []Window{{Kind: "session", Group: "session", Used: 0.5, ResetsAt: now.Add(time.Hour)}}, UpdatedAt: now.Add(time.Minute)}
	retained, fresh := MergeUsage(&prevBoth, parsedWinNoExtra, now.Add(time.Minute))
	if !fresh || len(retained.Windows) != 1 || retained.Windows[0].Used != 0.5 ||
		retained.Extra == nil || !retained.Extra.Enabled || *retained.Extra.BalanceMin != 2331 {
		t.Fatalf("新应答缺 Extra 时应保留旧 Extra：fresh=%v snap=%+v", fresh, retained)
	}

	parsedExplicitOff := Snapshot{Windows: []Window{win}, Extra: extraDisabled, UpdatedAt: now.Add(time.Minute)}
	cleared, fresh := MergeUsage(&prevBoth, parsedExplicitOff, now.Add(time.Minute))
	if !fresh || cleared.Extra == nil || cleared.Extra.Enabled {
		t.Fatalf("显式关闭的 Extra 应覆盖旧缓存：fresh=%v snap=%+v", fresh, cleared)
	}

	usd := 1300.0
	dp2 := 2
	prevUSD := Snapshot{Windows: []Window{win}, Extra: &Extra{Enabled: true, LimitMin: &usd, Currency: "USD", DecimalPlaces: &dp2}, UpdatedAt: now}
	dropped, fresh := MergeUsage(&prevUSD, parsedWinNoExtra, now.Add(time.Minute))
	if !fresh || dropped.Extra != nil {
		t.Fatalf("新应答不带金额型 Extra 时不应沿用旧的：fresh=%v snap=%+v", fresh, dropped)
	}
}
