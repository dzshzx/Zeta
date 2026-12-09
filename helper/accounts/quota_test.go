package accounts

import (
	"encoding/json"
	"errors"
	"math"
	"slices"
	"testing"
	"time"
)

var now = time.UnixMilli(1_795_000_000_000)

// usageAnswer 是 get_usage 的应答，结构照 Claude Code 2.1.328 在真账号上的实测（数改过，多余的键删了一些）。
const usageAnswer = `{"session":{"total_cost_usd":0},"subscription_type":"max","rate_limits_available":true,
 "rate_limits":{"five_hour":null,
   "seven_day":{"utilization":86,"resets_at":"2026-11-21T17:00:00.685462+00:00","limit_dollars":null},
   "seven_day_opus":null,"seven_day_sonnet":null,
   "extra_usage":{"is_enabled":false,"monthly_limit":null,"used_credits":null,"utilization":null,"currency":null},
   "limits":[
     {"kind":"weekly_all","group":"weekly","percent":86,"severity":"warning","resets_at":"2026-11-21T17:00:00.685462+00:00","scope":null,"is_active":true},
     {"kind":"weekly_scoped","group":"weekly","percent":78,"severity":"warning","resets_at":"2026-11-21T16:59:59.685664+00:00",
      "scope":{"model":{"id":null,"display_name":"Fable"},"surface":null},"is_active":false}
   ],
   "model_scoped":[{"display_name":"Fable","utilization":78,"resets_at":"2026-11-21T16:59:59.685664+00:00"}]},
 "behaviors":null}`

func labels(s Snapshot) []string {
	var out []string
	for _, w := range s.Windows {
		out = append(out, w.Label)
	}
	return out
}

func TestServerRowsAreShownAsSent(t *testing.T) {
	s, err := ParseUsage([]byte(usageAnswer), now)
	if err != nil {
		t.Fatal(err)
	}
	if got := labels(s); !slices.Equal(got, []string{"每周 · 全部模型", "每周 · Fable"}) {
		t.Fatalf("窗口 %q", got)
	}
	w := s.Windows[0]
	want := time.Date(2026, 11, 21, 17, 0, 0, 685462000, time.UTC)
	if w.Percent() != 86 || w.Severity != Warning || !w.ResetsAt.Equal(want) || !w.Active {
		t.Fatalf("第一个窗口 %+v", w)
	}
	if s.Subscription != "max" || s.Extra == nil || s.Extra.Enabled || s.Unavailable {
		t.Fatalf("%+v", s)
	}
}

func TestFixedKeysWhenNoServerRows(t *testing.T) {
	s, err := ParseUsage([]byte(`{"subscription_type":"max","rate_limits_available":true,"rate_limits":{
	   "five_hour":{"utilization":25,"resets_at":"2026-11-19T03:05:10.000Z"},
	   "seven_day":{"utilization":40,"resets_at":"2026-11-22T02:05:10.000Z"},
	   "seven_day_sonnet":{"utilization":5,"resets_at":"2026-11-22T02:05:10.000Z"},
	   "model_scoped":[{"display_name":"Fable","utilization":10,"resets_at":null}]}}`), now)
	if err != nil {
		t.Fatal(err)
	}
	if got := labels(s); !slices.Equal(got, []string{"5 小时", "每周 · 全部模型", "每周 · Sonnet", "每周 · Fable"}) {
		t.Fatalf("窗口 %q", got)
	}
	if s.Windows[0].Used != 0.25 || !s.Windows[3].ResetsAt.IsZero() {
		t.Fatalf("%+v", s.Windows)
	}
}

func TestNotAUsageAnswerOrNoPlan(t *testing.T) {
	if _, err := ParseUsage([]byte(`{"models":[]}`), now); err != ErrNotUsage {
		t.Fatalf("别的应答：%v", err)
	}
	none, err := ParseUsage([]byte(`{"subscription_type":null,"rate_limits_available":false,"rate_limits":null}`), now)
	if err != nil || !none.Unavailable || len(none.Windows) != 0 {
		t.Fatalf("没有订阅额度：%+v %v", none, err)
	}
	empty, err := ParseUsage([]byte(`{"subscription_type":"max","rate_limits_available":true,"rate_limits":null}`), now)
	if err != nil || empty.Unavailable || len(empty.Windows) != 0 {
		t.Fatalf("没取到数：%+v %v", empty, err)
	}
}

// event 是 rate_limit_event 的 rate_limit_info，照 2.1.328 实测的结构。
func event(five float64, status, fiveStatus string) []byte {
	b, _ := json.Marshal(map[string]any{
		"status": status, "resetsAt": 1795057510, "rateLimitType": "five_hour", "isUsingOverage": false,
		"unifiedWindows": map[string]any{
			"five_hour": map[string]any{"utilization": five, "resetsAt": 1795057510, "status": fiveStatus},
			"seven_day": map[string]any{"utilization": 0.4, "resetsAt": 1795313110, "status": "allowed"},
		},
	})
	return b
}

func TestEventsUpdateTheirWindowsAndKeepTheRest(t *testing.T) {
	fromEvent, changed, err := ApplyEvent(nil, event(0.25, "allowed", "allowed"), now)
	if err != nil || !changed {
		t.Fatal(changed, err)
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
	if !fromEvent.Windows[0].ResetsAt.Equal(time.UnixMilli(1_795_057_510_000)) {
		t.Fatalf("重置时刻 %v", fromEvent.Windows[0].ResetsAt)
	}

	server, _ := ParseUsage([]byte(usageAnswer), now)
	merged, _, _ := ApplyEvent(&server, event(0.9, "allowed", "allowed_warning"), now.Add(time.Millisecond))
	// 5 小时窗口是新出现的，放在最前；每周的被事件的数替换，服务器挑的头条标记留着；按模型分的那行不动
	if got := kinds(merged); !slices.Equal(got, []string{"session", "weekly_all", "weekly_scoped"}) {
		t.Fatalf("合并以后 %q", got)
	}
	if merged.Windows[0].Severity != Warning || merged.Windows[1].Used != 0.4 || !merged.Windows[1].Active || merged.Windows[2].Used != 0.78 {
		t.Fatalf("%+v", merged.Windows)
	}
	if len(server.Windows) != 2 {
		t.Fatal("合并不该改原来的")
	}

	rejected, _, _ := ApplyEvent(&merged, event(1.0, "rejected", "rejected"), now.Add(2*time.Millisecond))
	if !rejected.Blocked || !rejected.BlockedUntil.Equal(time.UnixMilli(1_795_057_510_000)) {
		t.Fatalf("被拒：%+v", rejected)
	}
	// 过了解除时刻：不再算被拒，5 小时窗口从零开始
	later := rejected.At(time.UnixMilli(1_795_057_510_001))
	if later.Blocked || later.Windows[0].Used != 0 || !later.Windows[0].ResetsAt.IsZero() {
		t.Fatalf("过了重置时刻：%+v", later)
	}
	if rejected.Windows[0].Used != 1.0 {
		t.Fatal("At 不该改原来的")
	}

	if _, changed, _ := ApplyEvent(&merged, []byte(`{}`), now); changed {
		t.Fatal("空事件不算变化")
	}
}

func TestSnapshotRoundTrips(t *testing.T) {
	s, _ := ParseUsage([]byte(usageAnswer), now)
	s, _, _ = ApplyEvent(&s, event(1.0, "rejected", "rejected"), now)
	data, err := json.Marshal(s)
	if err != nil {
		t.Fatal(err)
	}
	var back Snapshot
	if err := json.Unmarshal(data, &back); err != nil {
		t.Fatal(err)
	}
	again, _ := json.Marshal(back)
	if string(again) != string(data) {
		t.Fatalf("存了再读变了：\n%s\n%s", data, again)
	}
}

func TestWindowPercentRoundingAndGuards(t *testing.T) {
	for _, tc := range []struct {
		used float64
		want int
	}{
		{0.29, 29},
		{0.57, 57},
		{0.58, 58},
		{-0.1, 0},
		{math.NaN(), 0},
	} {
		if got := (Window{Used: tc.used}).Percent(); got != tc.want {
			t.Errorf("Percent(%v) = %d, want %d", tc.used, got, tc.want)
		}
	}
}

func TestApplyEventTimezoneZeroResetAndClearsUnavailable(t *testing.T) {
	// ParseUsage 产出 UTC 时间，随后同值 rate_limit_event 不因时区 Location 不同误判 changed=true
	prev := Snapshot{
		Windows: []Window{{
			Kind: "session", Group: "session", LimitID: "five_hour", WindowMinutes: 300, Step: 1, Used: 0.29,
			ResetsAt: time.Unix(1_795_057_510, 0).In(time.FixedZone("CST", 8*3600)),
			Severity: Normal, Label: "5 小时", LabelCode: "quotaSession",
		}},
		UpdatedAt: now,
	}
	same := []byte(`{"unifiedWindows":{"five_hour":{"utilization":0.29,"resetsAt":1795057510}}}`)
	if _, changed, err := ApplyEvent(&prev, same, now.Add(time.Second)); err != nil || changed {
		t.Fatalf("同值不同时区事件不应算变化：changed=%v err=%v", changed, err)
	}
	// resetsAt <= 0 视作未知（零值时间），不被 At(now) 立即清零
	zeroReset := []byte(`{"unifiedWindows":{"five_hour":{"utilization":0.4,"resetsAt":0}}}`)
	got, changed, err := ApplyEvent(nil, zeroReset, now)
	if err != nil || !changed || !got.Windows[0].ResetsAt.IsZero() {
		t.Fatalf("resetsAt=0 应为零值时间：changed=%v err=%v win=%+v", changed, err, got.Windows)
	}
	if at := got.At(now); at.Windows[0].Used != 0.4 {
		t.Fatalf("零值重置时刻不应被 At 归零：%+v", at.Windows)
	}
	// 收到有效窗口时应清除旧的 Unavailable 标记
	unavail := Snapshot{Unavailable: true, UpdatedAt: now}
	recovered, changed, err := ApplyEvent(&unavail, same, now.Add(time.Second))
	if err != nil || !changed || recovered.Unavailable {
		t.Fatalf("收到有效窗口应清除 Unavailable：changed=%v err=%v snap=%+v", changed, err, recovered)
	}
	// 窗口过期后 At 同步清掉 Active，避免归零窗口继续被当作头条
	exp := Snapshot{Windows: []Window{{Kind: "session", Group: "session", Used: 0.9, ResetsAt: now.Add(time.Minute), Active: true}}}
	if cleared := exp.At(now.Add(2 * time.Minute)); cleared.Windows[0].Used != 0 || cleared.Windows[0].Active {
		t.Fatalf("过期窗口应清零并取消 Active：%+v", cleared.Windows[0])
	}
}

func TestExtraUsageExtendedFields(t *testing.T) {
	raw := `{
		"subscription_type": "max",
		"rate_limits_available": true,
		"rate_limits": {
			"limits": [
				{"kind": "weekly_all", "group": "weekly", "percent": 50, "severity": "normal", "resets_at": "2026-11-21T17:00:00Z", "is_active": true}
			],
			"extra_usage": {
				"is_enabled": true,
				"monthly_limit": 5000,
				"used_credits": 1250,
				"utilization": 25,
				"currency": "USD",
				"decimal_places": 2,
				"disabled_reason": "org_level_disabled",
				"user_disabled": true,
				"spend_limit_reached": true,
				"daily": {"used_credits": 300, "limit": 1000, "utilization": 30, "resets_at": "2026-11-20T00:00:00Z"},
				"weekly": {"used_credits": 900, "limit": 3000, "utilization": 30, "resets_at": "2026-11-24T00:00:00Z"}
			}
		}
	}`
	s, err := ParseUsage([]byte(raw), now)
	if err != nil {
		t.Fatal(err)
	}
	ex := s.Extra
	if ex == nil || !ex.Enabled || ex.Currency != "USD" || ex.DecimalPlaces == nil || *ex.DecimalPlaces != 2 {
		t.Fatalf("extra 基础字段不对：%+v", ex)
	}
	if ex.DisabledReason != "org_level_disabled" || !ex.UserDisabled || !ex.SpendLimitReached {
		t.Fatalf("extra 状态标记不对：%+v", ex)
	}
	if ex.Daily == nil || ex.Daily.UsedMin == nil || *ex.Daily.UsedMin != 300 || ex.Daily.LimitMin == nil || *ex.Daily.LimitMin != 1000 || ex.Daily.Used == nil || *ex.Daily.Used != 0.3 {
		t.Fatalf("extra.daily 不对：%+v", ex.Daily)
	}
	if !ex.Daily.ResetsAt.Equal(time.Date(2026, 11, 20, 0, 0, 0, 0, time.UTC)) {
		t.Fatalf("extra.daily.resetsAt = %v", ex.Daily.ResetsAt)
	}
	if ex.Weekly == nil || ex.Weekly.UsedMin == nil || *ex.Weekly.UsedMin != 900 || ex.Weekly.LimitMin == nil || *ex.Weekly.LimitMin != 3000 || ex.Weekly.Used == nil || *ex.Weekly.Used != 0.3 {
		t.Fatalf("extra.weekly 不对：%+v", ex.Weekly)
	}
	if !ex.Weekly.ResetsAt.Equal(time.Date(2026, 11, 24, 0, 0, 0, 0, time.UTC)) {
		t.Fatalf("extra.weekly.resetsAt = %v", ex.Weekly.ResetsAt)
	}

	// JSON round-trip 无损保留所有新增字段
	data, err := json.Marshal(s)
	if err != nil {
		t.Fatal(err)
	}
	var back Snapshot
	if err := json.Unmarshal(data, &back); err != nil {
		t.Fatal(err)
	}
	again, _ := json.Marshal(back)
	if string(again) != string(data) {
		t.Fatalf("extra 扩展字段 round-trip 变了：\n%s\n%s", data, again)
	}
}

func TestParseUsagePrefersPreciseReadings(t *testing.T) {
	t.Run("limits 优先取 percent_precise 且保留完整精度", func(t *testing.T) {
		raw := `{
			"subscription_type": "max",
			"rate_limits_available": true,
			"rate_limits": {
				"limits": [
					{"kind": "session", "group": "session", "percent": 12, "percent_precise": 12.345679, "severity": "normal", "resets_at": "2026-11-21T17:00:00Z"},
					{"kind": "weekly_all", "group": "weekly", "percent": 86, "percent_precise": 86.4, "severity": "warning", "resets_at": "2026-11-21T17:00:00Z", "is_active": true}
				]
			}
		}`
		s, err := ParseUsage([]byte(raw), now)
		if err != nil || len(s.Windows) != 2 {
			t.Fatalf("ParseUsage = %+v (%v)", s, err)
		}
		if math.Abs(s.Windows[0].Used-0.12345679) > 1e-12 {
			t.Fatalf("session Used = %.12f, want 0.12345679", s.Windows[0].Used)
		}
		if math.Abs(s.Windows[1].Used-0.864) > 1e-12 {
			t.Fatalf("weekly_all Used = %.12f, want 0.864", s.Windows[1].Used)
		}
	})

	t.Run("固定窗口优先取 utilization_precise", func(t *testing.T) {
		raw := `{
			"subscription_type": "max",
			"rate_limits_available": true,
			"rate_limits": {
				"five_hour": {"utilization": 25, "utilization_precise": 25.3, "resets_at": "2026-11-19T03:05:10Z"},
				"seven_day": {"utilization": 40, "utilization_precise": 40.75, "resets_at": "2026-11-22T02:05:10Z"},
				"model_scoped": [{"display_name": "Fable", "utilization": 10, "utilization_precise": 10.125, "resets_at": "2026-11-22T02:05:10Z"}]
			}
		}`
		s, err := ParseUsage([]byte(raw), now)
		if err != nil || len(s.Windows) != 3 {
			t.Fatalf("ParseUsage = %+v (%v)", s, err)
		}
		if math.Abs(s.Windows[0].Used-0.253) > 1e-12 ||
			math.Abs(s.Windows[1].Used-0.4075) > 1e-12 ||
			math.Abs(s.Windows[2].Used-0.10125) > 1e-12 {
			t.Fatalf("fixed windows Used 不符：%+v", s.Windows)
		}
	})

	t.Run("共用 UsageRow 构造与序列化保留原始浮点精度", func(t *testing.T) {
		rows := []UsageRow{
			NewUsageRow("session_scoped", "session", "Gemini", 18000, 0.00456789, "2026-11-21T17:00:00Z"),
			NewUsageRow("weekly_scoped", "weekly", "Gemini", 604800, 120.5, "2026-11-28T17:00:00Z"),
			NewUsageRow("session", "session", "", 18000, math.NaN(), ""),
		}
		raw, err := MarshalUsagePayload("antigravity", "", rows, nil)
		if err != nil {
			t.Fatal(err)
		}
		s, err := ParseUsage(raw, now)
		if err != nil || len(s.Windows) != 3 {
			t.Fatalf("ParseUsage = %+v (%v)", s, err)
		}
		if math.Abs(s.Windows[0].Used-0.0000456789) > 1e-12 {
			t.Fatalf("高精度读数被截断：%.12f", s.Windows[0].Used)
		}
		if s.Windows[1].Used != 1.0 || s.Windows[2].Used != 0 {
			t.Fatalf("钳位结果不对：%+v", s.Windows)
		}
	})
}

func TestApplyEventMultiBucketLimitsAndEmptyStatus(t *testing.T) {
	initialRaw, err := MarshalUsagePayload("codex", "ChatGPT Pro", []UsageRow{
		NewUsageRow("session", "session", "", 18000, 20, "2026-11-21T17:00:00Z"),
		{Kind: "weekly_all", Group: "weekly", WindowSeconds: 604800, Percent: 35, ResetsAt: "2026-11-28T17:00:00Z", Active: true},
	}, nil)
	if err != nil {
		t.Fatal(err)
	}
	base, err := ParseUsage(initialRaw, now)
	if err != nil {
		t.Fatal(err)
	}

	// 空外层 status 携带独立模型桶 limits：应新增桶窗口且不覆盖默认桶、不抢占 Active
	sparkEvent := []byte(`{"limits":[
		{"kind":"session_scoped","group":"session","percent":15.25,"resets_at":"2026-11-21T18:00:00Z","scope":{"model":{"display_name":"GPT-5.3-Codex-Spark"}}},
		{"kind":"weekly_scoped","group":"weekly","percent":90.5,"resets_at":"2026-11-28T18:00:00Z","is_active":true,"scope":{"model":{"display_name":"GPT-5.3-Codex-Spark"}}}
	]}`)
	afterSpark, changed, err := ApplyEvent(&base, sparkEvent, now.Add(time.Second))
	if err != nil || !changed || len(afterSpark.Windows) != 4 {
		t.Fatalf("并入独立桶：changed=%v err=%v wins=%+v", changed, err, afterSpark.Windows)
	}
	if afterSpark.Windows[0].Kind != "session" || afterSpark.Windows[0].Used != 0.2 ||
		afterSpark.Windows[1].Kind != "weekly_all" || afterSpark.Windows[1].Used != 0.35 || !afterSpark.Windows[1].Active {
		t.Fatalf("默认桶被意外改动：%+v", afterSpark.Windows[:2])
	}
	if afterSpark.Windows[2].Scope != "GPT-5.3-Codex-Spark" || afterSpark.Windows[2].Label != "5 小时 · GPT-5.3-Codex-Spark" ||
		afterSpark.Windows[3].Scope != "GPT-5.3-Codex-Spark" || afterSpark.Windows[3].Active || afterSpark.Windows[3].Label != "每周 · GPT-5.3-Codex-Spark" {
		t.Fatalf("独立桶字段或 Active 不符：%+v", afterSpark.Windows[2:])
	}

	// 同值重复事件：空外层 status 且窗口未变时 changed 应为 false
	if _, changed, err := ApplyEvent(&afterSpark, sparkEvent, now.Add(2*time.Second)); err != nil || changed {
		t.Fatalf("同值多桶事件不应触发变更：changed=%v err=%v", changed, err)
	}

	// 再次更新独立桶：原地更新，不产生重复窗口，不改动默认桶
	sparkUpdated := []byte(`{"limits":[
		{"kind":"session_scoped","group":"session","percent":22.5,"resets_at":"2026-11-21T18:00:00Z","scope":{"model":{"display_name":"GPT-5.3-Codex-Spark"}}}
	]}`)
	afterSpark2, changed, err := ApplyEvent(&afterSpark, sparkUpdated, now.Add(3*time.Second))
	if err != nil || !changed || len(afterSpark2.Windows) != 4 || afterSpark2.Windows[2].Used != 0.225 {
		t.Fatalf("独立桶原地更新失败：changed=%v err=%v wins=%+v", changed, err, afterSpark2.Windows)
	}

	// 空外层 status 更新窗口时，不得误清已有的 Blocked 状态
	blockedPrev := afterSpark2
	blockedPrev.Blocked = true
	blockedPrev.BlockedUntil = now.Add(time.Hour)
	defaultUpdated := []byte(`{"limits":[
		{"kind":"weekly_all","group":"weekly","percent":40,"resets_at":"2026-11-28T17:00:00Z"}
	]}`)
	afterDefault, changed, err := ApplyEvent(&blockedPrev, defaultUpdated, now.Add(4*time.Second))
	if err != nil || !changed || !afterDefault.Blocked || !afterDefault.BlockedUntil.Equal(blockedPrev.BlockedUntil) {
		t.Fatalf("空外层 status 不应清除既有 Blocked：changed=%v err=%v snap=%+v", changed, err, afterDefault)
	}
	if afterDefault.Windows[1].Used != 0.4 || !afterDefault.Windows[1].Active || afterDefault.Windows[2].Used != 0.225 {
		t.Fatalf("更新默认桶后窗口状态不对：%+v", afterDefault.Windows)
	}

	// 收到有效 limits 窗口且外层 status 为空时，应清除旧的 Unavailable
	unavail := Snapshot{Unavailable: true, UpdatedAt: now}
	recovered, changed, err := ApplyEvent(&unavail, defaultUpdated, now.Add(5*time.Second))
	if err != nil || !changed || recovered.Unavailable || len(recovered.Windows) != 1 {
		t.Fatalf("空 status 有效 limits 应清除 Unavailable：changed=%v err=%v snap=%+v", changed, err, recovered)
	}
}

func TestWindowMetadataAndExplicitStep(t *testing.T) {
	// 1. Claude fixedWindows：utilization_precise 即使恰为整数 40.0 也标为步长 0.1；普通 utilization 标为 1。
	raw := []byte(`{
		"subscription_type": "max",
		"rate_limits_available": true,
		"rate_limits": {
			"five_hour": {"utilization": 25, "resets_at": "2026-11-19T03:05:10Z"},
			"seven_day": {"utilization": 40, "utilization_precise": 40.0, "resets_at": "2026-11-22T02:05:10Z"},
			"seven_day_opus": {"utilization": 10, "resets_at": "2026-11-22T02:05:10Z"}
		}
	}`)
	s, err := ParseUsage(raw, now)
	if err != nil || len(s.Windows) != 3 {
		t.Fatalf("ParseUsage = %+v (%v)", s, err)
	}
	if s.Windows[0].LimitID != "five_hour" || s.Windows[0].WindowMinutes != 300 || s.Windows[0].Step != 1 {
		t.Fatalf("five_hour 元数据不对：%+v", s.Windows[0])
	}
	if s.Windows[1].LimitID != "seven_day" || s.Windows[1].WindowMinutes != 10080 || s.Windows[1].Step != 0.1 {
		t.Fatalf("seven_day 元数据不对：%+v", s.Windows[1])
	}
	if s.Windows[2].LimitID != "seven_day_opus" || s.Windows[2].WindowMinutes != 10080 || s.Windows[2].Step != 1 {
		t.Fatalf("seven_day_opus 元数据不对：%+v", s.Windows[2])
	}

	// 2. UsageRow.WithMeta 显式透传 limit_id 与 step=0（连续浮点）
	rowsRaw, err := MarshalUsagePayload("antigravity", "", []UsageRow{
		NewUsageRow("weekly_scoped", "weekly", "Gemini", 604800, 40, "2026-11-22T02:05:10Z").WithMeta("gemini", 0),
	}, nil)
	if err != nil {
		t.Fatal(err)
	}
	s2, err := ParseUsage(rowsRaw, now)
	if err != nil || len(s2.Windows) != 1 {
		t.Fatalf("ParseUsage(agy) = %+v (%v)", s2, err)
	}
	if s2.Windows[0].LimitID != "gemini" || s2.Windows[0].WindowMinutes != 10080 || s2.Windows[0].Step != 0 {
		t.Fatalf("显式 step=0 透传失败：%+v", s2.Windows[0])
	}
}

func TestParseQuotaPayloadShapesAndErrors(t *testing.T) {
	for _, tc := range []struct {
		name      string
		raw       string
		wantCount int
	}{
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

func TestApplyEventUpgradesLegacyWindowMetadata(t *testing.T) {
	// 磁盘残留旧缓存缺少 limit_id / window_minutes / step（反序列化后 Step=0）；
	// 收到同值 rate_limit_event 时应视为变更并补全 Step=1，避免读数日志误写 step=0。
	legacy := Snapshot{
		Windows: []Window{{
			Kind: "session", Group: "session", Used: 0.29,
			ResetsAt: time.Unix(1_795_057_510, 0).UTC(),
			Severity: Normal, Label: "5 小时", LabelCode: "quotaSession",
		}},
		UpdatedAt: now,
	}
	ev := []byte(`{"unifiedWindows":{"five_hour":{"utilization":0.29,"resetsAt":1795057510}}}`)
	next, changed, err := ApplyEvent(&legacy, ev, now.Add(time.Second))
	if err != nil || !changed || len(next.Windows) != 1 {
		t.Fatalf("旧缓存升级应返回 changed=true：changed=%v err=%v wins=%+v", changed, err, next.Windows)
	}
	w := next.Windows[0]
	if w.LimitID != "five_hour" || w.WindowMinutes != 300 || w.Step != 1 {
		t.Fatalf("升级后的窗口元数据不对：%+v", w)
	}
	entries := SnapshotReadingEntries("claude", "work", "acct-1", next)
	if len(entries) != 1 || entries[0].Step != 1 || entries[0].LimitID != "five_hour" || entries[0].WindowMinutes != 300 {
		t.Fatalf("读数条目步长不对：%+v", entries)
	}
}

func TestParseUsageMergesSpendBalanceAndLimit(t *testing.T) {
	t.Run("spend.balance 补齐预付余额与精度", func(t *testing.T) {
		raw := `{
			"subscription_type": "max",
			"rate_limits_available": true,
			"rate_limits": {
				"limits": [
					{"kind": "weekly_all", "group": "weekly", "percent": 99, "severity": "critical", "resets_at": "2026-12-09T04:00:00Z", "is_active": true}
				],
				"extra_usage": {
					"is_enabled": true,
					"monthly_limit": null,
					"used_credits": 750,
					"utilization": null,
					"currency": "USD",
					"decimal_places": 2
				},
				"spend": {
					"used": {"amount_minor": 750, "currency": "USD", "exponent": 2},
					"limit": {"amount_minor": 5000, "currency": "USD", "exponent": 2},
					"balance": {"amount_minor": 4250, "currency": "USD", "exponent": 2},
					"percent": 15,
					"enabled": true
				}
			}
		}`
		s, err := ParseUsage([]byte(raw), now)
		if err != nil {
			t.Fatal(err)
		}
		ex := s.Extra
		if ex == nil || !ex.Enabled || ex.Currency != "USD" || ex.DecimalPlaces == nil || *ex.DecimalPlaces != 2 {
			t.Fatalf("extra 基础字段不对：%+v", ex)
		}
		if ex.UsedMin == nil || *ex.UsedMin != 750 || ex.LimitMin == nil || *ex.LimitMin != 5000 ||
			ex.BalanceMin == nil || *ex.BalanceMin != 4250 || ex.Used == nil || math.Abs(*ex.Used-0.15) > 1e-9 {
			t.Fatalf("spend 合并结果不对：%+v", ex)
		}
	})

	t.Run("仅 spend 存在且无上限时不生成误导性 Used 比例", func(t *testing.T) {
		raw := `{
			"subscription_type": "max",
			"rate_limits_available": true,
			"rate_limits": {
				"limits": [],
				"spend": {
					"used": {"amount_minor": 0, "currency": "USD", "exponent": 2},
					"limit": null,
					"cap": null,
					"balance": {"amount_minor": 1800, "currency": "USD", "exponent": 2},
					"percent": 0,
					"enabled": true
				}
			}
		}`
		s, err := ParseUsage([]byte(raw), now)
		if err != nil {
			t.Fatal(err)
		}
		ex := s.Extra
		if ex == nil || !ex.Enabled || ex.BalanceMin == nil || *ex.BalanceMin != 1800 || ex.Used != nil || ex.LimitMin != nil {
			t.Fatalf("纯 spend 余额解析不对：%+v", ex)
		}
	})
}

func TestApplyEventUpdatesExtraBalanceIdempotently(t *testing.T) {
	dp := 0
	bal1 := 48212.0
	raw, err := MarshalUsagePayload("codex", "ChatGPT Plus", []UsageRow{
		NewUsageRow("session", "session", "", 18000, 4, "2026-12-09T05:45:18Z").WithMeta("codex", 1),
	}, &UsageExtra{
		Enabled:        true,
		BalanceCredits: &bal1,
		Currency:       "credits",
		DecimalPlaces:  &dp,
	})
	if err != nil {
		t.Fatal(err)
	}
	base, err := ParseUsage(raw, now)
	if err != nil || base.Extra == nil || base.Extra.BalanceMin == nil || *base.Extra.BalanceMin != 48212 {
		t.Fatalf("初始解析不对：%+v (%v)", base, err)
	}

	// 同值 extra_usage 事件不触发变化
	sameEv := []byte(`{"extra_usage":{"is_enabled":true,"balance_credits":48212,"currency":"credits","decimal_places":0}}`)
	if _, changed, err := ApplyEvent(&base, sameEv, now.Add(time.Second)); err != nil || changed {
		t.Fatalf("同值 extra 事件不应算变化：changed=%v err=%v", changed, err)
	}

	// 余额扣减后触发变化并保留既有窗口
	decEv := []byte(`{"extra_usage":{"is_enabled":true,"balance_credits":48100,"currency":"credits","decimal_places":0}}`)
	next, changed, err := ApplyEvent(&base, decEv, now.Add(2*time.Second))
	if err != nil || !changed || len(next.Windows) != 1 || next.Extra == nil || next.Extra.BalanceMin == nil || *next.Extra.BalanceMin != 48100 {
		t.Fatalf("余额更新失败：changed=%v err=%v snap=%+v", changed, err, next)
	}

	// ParseQuotaPayload 接受纯 extra_usage 事件
	if snap, err := ParseQuotaPayload(decEv, now); err != nil || snap.Extra == nil || snap.Extra.BalanceMin == nil || *snap.Extra.BalanceMin != 48100 {
		t.Fatalf("ParseQuotaPayload(extra) = %+v (%v)", snap, err)
	}
}

func TestMergeUsageExtraRetentionAndTransitions(t *testing.T) {
	dp0 := 0
	bal := 2331.0
	extraEnabled := &Extra{Enabled: true, BalanceMin: &bal, Currency: "credits", DecimalPlaces: &dp0}
	extraDisabled := &Extra{Enabled: false}
	win := Window{Kind: "session", Group: "session", Used: 0.2, ResetsAt: now.Add(time.Hour)}

	// 1. prev 有窗口，新快照无窗口只带 Extra（这次没取到窗口）：窗口留着旧的、换上新 Extra，fresh=false
	prevWithWin := Snapshot{Windows: []Window{win}, UpdatedAt: now}
	parsedExtraOnly := Snapshot{Extra: extraEnabled, UpdatedAt: now.Add(time.Minute)}
	merged, fresh := MergeUsage(&prevWithWin, parsedExtraOnly, now.Add(time.Minute))
	if fresh || len(merged.Windows) != 1 || merged.Windows[0].Used != 0.2 ||
		merged.Extra == nil || !merged.Extra.Enabled || *merged.Extra.BalanceMin != 2331 {
		t.Fatalf("没取到窗口时应保留旧窗口并换上新 Extra：fresh=%v snap=%+v", fresh, merged)
	}

	// 1b. prev 没有窗口，新快照只带 Extra（只有积分的账号）：照常合并为 fresh
	merged, fresh = MergeUsage(&Snapshot{UpdatedAt: now}, parsedExtraOnly, now.Add(time.Minute))
	if !fresh || len(merged.Windows) != 0 || merged.Extra == nil || *merged.Extra.BalanceMin != 2331 {
		t.Fatalf("只有积分的快照应合并为 fresh：fresh=%v snap=%+v", fresh, merged)
	}

	// 2. prev 只有 Extra，新快照既无窗口也无启用 Extra：保留 prev（fresh=false）
	prevExtraOnly := Snapshot{Extra: extraEnabled, UpdatedAt: now}
	emptyParsed := Snapshot{UpdatedAt: now.Add(time.Minute)}
	kept, fresh := MergeUsage(&prevExtraOnly, emptyParsed, now.Add(time.Minute))
	if fresh || kept.Extra == nil || !kept.Extra.Enabled || *kept.Extra.BalanceMin != 2331 {
		t.Fatalf("空快照不应冲掉既有 Extra：fresh=%v snap=%+v", fresh, kept)
	}

	// 3. prev 有 Extra，新快照带窗口但 Extra 为 nil（如积分探测偶发失败）：沿用 prev.Extra
	prevBoth := Snapshot{Windows: []Window{win}, Extra: extraEnabled, UpdatedAt: now}
	parsedWinNoExtra := Snapshot{Windows: []Window{{Kind: "session", Group: "session", Used: 0.5, ResetsAt: now.Add(time.Hour)}}, UpdatedAt: now.Add(time.Minute)}
	retained, fresh := MergeUsage(&prevBoth, parsedWinNoExtra, now.Add(time.Minute))
	if !fresh || len(retained.Windows) != 1 || retained.Windows[0].Used != 0.5 ||
		retained.Extra == nil || !retained.Extra.Enabled || *retained.Extra.BalanceMin != 2331 {
		t.Fatalf("新应答缺 Extra 时应保留旧 Extra：fresh=%v snap=%+v", fresh, retained)
	}

	// 4. 新快照显式上报 Extra.Enabled=false：覆盖旧 Extra（不再沿用旧余额）
	parsedExplicitOff := Snapshot{Windows: []Window{win}, Extra: extraDisabled, UpdatedAt: now.Add(time.Minute)}
	cleared, fresh := MergeUsage(&prevBoth, parsedExplicitOff, now.Add(time.Minute))
	if !fresh || cleared.Extra == nil || cleared.Extra.Enabled {
		t.Fatalf("显式关闭的 Extra 应覆盖旧缓存：fresh=%v snap=%+v", fresh, cleared)
	}

	// 5. 金额型 Extra（Claude 的额外用量）跟着每次应答走：新应答不带时不沿用旧的
	usd := 1300.0
	dp2 := 2
	prevUSD := Snapshot{Windows: []Window{win}, Extra: &Extra{Enabled: true, LimitMin: &usd, Currency: "USD", DecimalPlaces: &dp2}, UpdatedAt: now}
	dropped, fresh := MergeUsage(&prevUSD, parsedWinNoExtra, now.Add(time.Minute))
	if !fresh || dropped.Extra != nil {
		t.Fatalf("新应答不带金额型 Extra 时不应沿用旧的：fresh=%v snap=%+v", fresh, dropped)
	}
}
