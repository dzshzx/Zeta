package accounts

import (
	"testing"
	"time"

	"github.com/dzshzx/Zeta/helper/coreapi"
	"github.com/egoist/mygo/i18n"
)

var now = time.UnixMilli(1_795_000_000_000)

func TestTexts(t *testing.T) {
	zone := time.FixedZone("CST", 8*3600)
	at := now.In(zone)
	cases := []struct{ got, want string }{
		{ResetText(at.Add(45*time.Minute-10*time.Millisecond), at), "45 分钟后重置"},
		{ResetText(at.Add(125*time.Minute), at), "2 小时 5 分钟后重置"},
		{ResetText(at.Add(180*time.Minute), at), "3 小时后重置"},
		{ResetText(time.Date(2026, 11, 22, 1, 0, 0, 0, zone), at), "周日 01:00 重置"},
		{ResetText(at.Add(8*24*time.Hour), at), [...]string{"周日", "周一", "周二", "周三", "周四", "周五", "周六"}[at.Add(8*24*time.Hour).Weekday()] + at.Format(" 15:04") + " 重置（8 天后）"},
		{ResetText(at.Add(-time.Millisecond), at), "已重置"},
		{ResetText(time.Time{}, at), ""},
		{AgeText(now.Add(-30*time.Second), now), "刚刚"},
		{AgeText(now.Add(-5*time.Minute), now), "5 分钟前"},
		{AgeText(now.Add(-3*time.Hour), now), "3 小时前"},
		{AgeText(now.Add(-50*time.Hour), now), "2 天前"},
		{formatMoney(new(1234.0), "USD", nil), "$12.34"},
		{formatMoney(new(-0.001), "USD", nil), "$0.00"},
		{formatMoney(new(500.0), "eur", nil), "5.00 EUR"},
		{formatMoney(nil, "USD", nil), ""},
		{ResetText(at.Add(500*time.Microsecond), at), "1 分钟后重置"},
	}
	for i, c := range cases {
		if c.got != c.want {
			t.Errorf("第 %d 项：%q，要 %q", i, c.got, c.want)
		}
	}
}

// 英文里重置时刻按英文写，天数分单复数。
func TestTextsInEnglish(t *testing.T) {
	i18n.SetLocaleFunc(func() string { return "en" })
	defer i18n.SetLocaleFunc(nil)
	zone := time.FixedZone("CST", 8*3600)
	at := now.In(zone)
	cases := []struct{ got, want string }{
		{ResetText(at.Add(125*time.Minute), at), "Resets in 2 hr 5 min"},
		{ResetText(time.Date(2026, 11, 22, 1, 0, 0, 0, zone), at), "Resets Sun 1:00 AM"},
		{ResetText(time.Date(2026, 11, 30, 13, 0, 0, 0, zone), at), "Resets Mon 1:00 PM (in 11 days)"},
		{AgeText(now.Add(-26*time.Hour), now), "1 day ago"},
	}
	for i, c := range cases {
		if c.got != c.want {
			t.Errorf("第 %d 项：%q，要 %q", i, c.got, c.want)
		}
	}
}

func TestFormatExtraAcrossAgents(t *testing.T) {
	dp0 := 0
	dp2 := 2

	t.Run("中文文案覆盖三家额外额度", func(t *testing.T) {
		agy := FormatExtra(coreapi.QuotaExtra{
			Enabled: true, BalanceMin: new(2331.0), Currency: "credits", DecimalPlaces: &dp0,
		}, "antigravity")
		if agy.Label != "AI Credits" || agy.Value != "剩余 2,331 积分" || agy.Detail != "" || agy.Used != nil {
			t.Fatalf("agy = %+v", agy)
		}

		codex := FormatExtra(coreapi.QuotaExtra{
			Enabled: true, BalanceMin: new(48212.0), Currency: "credits", DecimalPlaces: &dp0,
		}, "codex")
		if codex.Label != "额外积分" || codex.Value != "剩余 48,212 积分" || codex.Detail != "" || codex.Used != nil {
			t.Fatalf("codex = %+v", codex)
		}

		codexUnlimited := FormatExtra(coreapi.QuotaExtra{
			Enabled: true, Unlimited: true, Currency: "credits",
		}, "codex")
		if codexUnlimited.Label != "额外积分" || codexUnlimited.Value != "无上限" {
			t.Fatalf("codex unlimited = %+v", codexUnlimited)
		}

		claudeMonthly := FormatExtra(coreapi.QuotaExtra{
			Enabled: true, UsedMin: new(767.0), LimitMin: new(1000.0), Currency: "USD", DecimalPlaces: &dp2, Used: new(0.767),
		}, "max")
		if claudeMonthly.Label != "额外用量（本月）" || claudeMonthly.Value != "剩余 $2.33" ||
			claudeMonthly.Detail != "已用 $7.67 / $10.00（76.7%）" || claudeMonthly.Used == nil || *claudeMonthly.Used != 0.767 {
			t.Fatalf("claude monthly = %+v", claudeMonthly)
		}

		claudePrepaid := FormatExtra(coreapi.QuotaExtra{
			Enabled: true, UsedMin: new(750.0), BalanceMin: new(4250.0), Currency: "USD", DecimalPlaces: &dp2,
		}, "max")
		if claudePrepaid.Label != "额外用量" || claudePrepaid.Value != "剩余 $42.50" || claudePrepaid.Detail != "本月已用 $7.50" {
			t.Fatalf("claude prepaid = %+v", claudePrepaid)
		}

		claudeNoLimit := FormatExtra(coreapi.QuotaExtra{
			Enabled: true, UsedMin: new(0.0), Currency: "USD", DecimalPlaces: &dp2,
		}, "max")
		if claudeNoLimit.Label != "额外用量（本月）" || claudeNoLimit.Value != "已用 $0.00" || claudeNoLimit.Detail != "无月度上限" || claudeNoLimit.Used != nil {
			t.Fatalf("claude no limit = %+v", claudeNoLimit)
		}

		// 只有余额、没有副行说明但知道已用比例时，副行单独写已用百分比（连续浮点最多 2 位小数）。
		claudeBalanceOnly := FormatExtra(coreapi.QuotaExtra{
			Enabled: true, BalanceMin: new(4250.0), Currency: "USD", DecimalPlaces: &dp2, Used: new(0.123456),
		}, "max")
		if claudeBalanceOnly.Value != "剩余 $42.50" || claudeBalanceOnly.Detail != "已用 12.35%" {
			t.Fatalf("claude balance only = %+v", claudeBalanceOnly)
		}
	})

	t.Run("英文文案对齐", func(t *testing.T) {
		i18n.SetLocaleFunc(func() string { return "en" })
		defer i18n.SetLocaleFunc(nil)

		agy := FormatExtra(coreapi.QuotaExtra{
			Enabled: true, BalanceMin: new(2331.0), Currency: "credits", DecimalPlaces: &dp0,
		}, "antigravity")
		if agy.Label != "AI Credits" || agy.Value != "2,331 credits left" {
			t.Fatalf("en agy = %+v", agy)
		}
		codex := FormatExtra(coreapi.QuotaExtra{
			Enabled: true, BalanceMin: new(48212.0), Currency: "credits", DecimalPlaces: &dp0,
		}, "codex")
		if codex.Label != "Credits" || codex.Value != "48,212 credits left" {
			t.Fatalf("en codex = %+v", codex)
		}
		claude := FormatExtra(coreapi.QuotaExtra{
			Enabled: true, UsedMin: new(700.0), LimitMin: new(2000.0), Currency: "USD", DecimalPlaces: &dp2,
		}, "max")
		if claude.Label != "Extra usage (this month)" || claude.Value != "$13.00 left" || claude.Detail != "Used $7.00 / $20.00 (35%)" {
			t.Fatalf("en claude = %+v", claude)
		}
	})
}

func TestFormatExtraLegacyAndLargeCredits(t *testing.T) {
	dp0 := 0
	// 兼容远端旧版 zeta-helper 发出的 limitMinor + decimalPlaces=nil 积分格式
	legacyAgy := FormatExtra(coreapi.QuotaExtra{
		Enabled: true, LimitMin: new(233100.0), Currency: "credits", DecimalPlaces: nil,
	}, "antigravity")
	if legacyAgy.Label != "AI Credits" || legacyAgy.Value != "剩余 2,331 积分" {
		t.Fatalf("legacy agy = %+v", legacyAgy)
	}
	// 超大积分值不发生 int64 溢出，负零不输出 -0
	hugeCredits := FormatExtra(coreapi.QuotaExtra{
		Enabled: true, BalanceMin: new(1e20), Currency: "credits", DecimalPlaces: &dp0,
	}, "codex")
	if hugeCredits.Value != "剩余 100,000,000,000,000,000,000 积分" {
		t.Fatalf("huge credits = %+v", hugeCredits)
	}
	negZeroCredits := FormatExtra(coreapi.QuotaExtra{
		Enabled: true, BalanceMin: new(-0.1), Currency: "credits", DecimalPlaces: &dp0,
	}, "codex")
	if negZeroCredits.Value != "剩余 0 积分" {
		t.Fatalf("negZero credits = %+v", negZeroCredits)
	}
}

func TestQuotaKinds(t *testing.T) {
	windows := []coreapi.QuotaWindow{{Unavailable: true, Scope: "Gemini", Group: "weekly"}, {Remaining: new(int64(0)), Active: true}, {Remaining: new(int64(9))}, {Used: 0.75}}
	for i, want := range []string{"额度数据不可用", "剩余 0 次", "剩余 9 次", "75%"} {
		if got := WindowLabel(windows[i]); got != want || (windows[i].Ratio() != nil) != (i == 3) {
			t.Fatalf("%d: %q", i, got)
		}
	}
	h, ok := (coreapi.QuotaSnapshot{Windows: windows}).Headline()
	if !ok || h.Remaining == nil || *h.Remaining != 0 {
		t.Fatal("无读数的周窗口不应遮住零次余额")
	}
}
