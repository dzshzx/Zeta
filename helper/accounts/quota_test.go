package accounts

import (
	"encoding/json"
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
			Kind: "session", Group: "session", Used: 0.29,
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
