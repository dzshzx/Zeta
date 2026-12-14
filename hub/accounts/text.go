package accounts

import (
	"cmp"
	"fmt"
	"math"
	"strconv"
	"strings"
	"time"

	"github.com/dzshzx/Zeta/helper/coreapi"
	"github.com/dzshzx/Zeta/hub/locales"
)

// ResetText 是「45 分钟后重置」「2 小时 5 分钟后重置」「周六 01:00 重置」；不知道重置时刻时为空。
func ResetText(at, now time.Time) string {
	if at.IsZero() {
		return ""
	}
	left := at.Sub(now)
	if left <= 0 {
		return locales.AccountsResetDone()
	}
	if left < 24*time.Hour {
		minutes := int((left + time.Minute - 1) / time.Minute)
		switch {
		case minutes < 60:
			return locales.AccountsResetInMinutes(minutes)
		case minutes < 24*60 && minutes%60 == 0:
			return locales.AccountsResetInHours(minutes / 60)
		case minutes < 24*60:
			return locales.AccountsResetInHoursMinutes(minutes/60, minutes%60)
		}
	}
	local := at.In(now.Location())
	if days := int(left / (24 * time.Hour)); days >= 7 {
		return locales.AccountsResetAtFar(local, days)
	}
	return locales.AccountsResetAt(local)
}

// AgeText 是「刚刚」「3 分钟前」「2 小时前」「1 天前」。
func AgeText(at, now time.Time) string {
	minutes := int(now.Sub(at) / time.Minute)
	switch {
	case minutes < 1:
		return locales.AccountsAgeJustNow()
	case minutes < 60:
		return locales.AccountsAgeMinutes(minutes)
	case minutes < 24*60:
		return locales.AccountsAgeHours(minutes / 60)
	}
	return locales.AccountsAgeDays(minutes / (24 * 60))
}

func formatMoney(minor *float64, currency string, decimalPlaces *int) string {
	if minor == nil || math.IsNaN(*minor) || math.IsInf(*minor, 0) {
		return ""
	}
	// 未显式带 decimalPlaces 时默认 2 位小数：法币按分存；没写 decimalPlaces 的积分是 v0.8.1 之前的 zeta-helper 按值 × 100 存的。
	// 各主机的 zeta-helper 都到 v0.8.1 及以上、积分缓存都刷新过一次后，积分这一半兼容可删（法币的 2 位默认保留）。
	places := 2
	if decimalPlaces != nil {
		places = min(max(*decimalPlaces, 0), 6)
	}
	scale := math.Pow10(places)
	val := *minor / scale
	if isCredits(currency) {
		rounded := math.Round(val)
		if math.Abs(rounded) < 0.5 {
			rounded = 0
		}
		digits := strconv.FormatFloat(rounded, 'f', 0, 64)
		return locales.AccountsCreditsUnit(formatDigitsWithCommas(digits))
	}
	if math.Abs(val) < 0.5/scale {
		val = 0
	}
	amount := fmt.Sprintf("%.*f", places, val)
	if c := strings.ToUpper(strings.TrimSpace(currency)); c != "" && c != "USD" {
		return amount + " " + c
	}
	return "$" + amount
}

func formatDigitsWithCommas(s string) string {
	neg := strings.HasPrefix(s, "-")
	if neg {
		s = s[1:]
	}
	var b strings.Builder
	if neg {
		b.WriteByte('-')
	}
	rem := len(s) % 3
	if rem == 0 {
		rem = 3
	}
	b.WriteString(s[:rem])
	for i := rem; i < len(s); i += 3 {
		b.WriteByte(',')
		b.WriteString(s[i : i+3])
	}
	return b.String()
}

// ExtraDisplay 是额外付费额度在界面上的一行展示内容，由中枢按当前语言统一生成。
type ExtraDisplay struct {
	Label  string
	Value  string
	Detail string
	Used   *float64
}

// FormatExtra 将各家 Agent 的额外付费额度统一整理为突出剩余额度的展示行；知道已用比例时副行带上已用百分比。
func FormatExtra(e coreapi.QuotaExtra, subscription string) ExtraDisplay {
	if isCredits(e.Currency) {
		return formatCreditsExtra(e, subscription)
	}
	if e.Unlimited {
		return ExtraDisplay{
			Label: locales.AccountsExtraUsage(),
			Value: locales.AccountsExtraUnlimited(),
		}
	}
	return withUsedPercent(formatMonetaryExtra(e))
}

// WindowLabel 给出窗口读数。次数为零时仍显示次数，不换算成比例。
func WindowLabel(w coreapi.QuotaWindow) string {
	if w.Unavailable {
		return locales.AccountsQuotaMissing()
	}
	if w.Remaining != nil {
		return locales.AccountsQuotaCount(strconv.FormatInt(*w.Remaining, 10))
	}
	return locales.AccountsPercent(w.PercentText())
}

// WindowUsageLabel 为额度明细的百分比标明已用，按次数展示的窗口仍显示剩余次数。
func WindowUsageLabel(w coreapi.QuotaWindow) string {
	label := WindowLabel(w)
	if w.Ratio() != nil {
		return locales.AccountsExtraUsedPercent(label)
	}
	return label
}

func withUsedPercent(d ExtraDisplay) ExtraDisplay {
	if d.Used == nil || math.IsNaN(*d.Used) || math.IsInf(*d.Used, 0) {
		return d
	}
	pct := locales.AccountsPercent(coreapi.FormatPercent(*d.Used*100, 0))
	if d.Detail == "" {
		d.Detail = locales.AccountsExtraUsedPercent(pct)
	} else {
		d.Detail = locales.AccountsExtraDetailPercent(d.Detail, pct)
	}
	return d
}

func creditTitle(subscription string) string {
	if strings.EqualFold(strings.TrimSpace(subscription), "antigravity") {
		return "AI Credits"
	}
	return locales.AccountsExtraCreditsTitle()
}

func formatCreditsExtra(e coreapi.QuotaExtra, subscription string) ExtraDisplay {
	label := creditTitle(subscription)
	if e.Unlimited {
		return ExtraDisplay{Label: label, Value: locales.AccountsExtraUnlimited()}
	}
	// 兼容 v0.8.1 之前的 zeta-helper 放在 limitMinor 的积分余额；各主机都升到 v0.8.1 及以上后可删 LimitMin 这一项。
	if s := formatMoney(cmp.Or(e.BalanceMin, e.LimitMin), e.Currency, e.DecimalPlaces); s != "" {
		return ExtraDisplay{Label: label, Value: locales.AccountsExtraRemaining(s)}
	}
	return ExtraDisplay{Label: label, Value: locales.AccountsExtraAvailable()}
}

func formatMonetaryExtra(e coreapi.QuotaExtra) ExtraDisplay {
	usedStr := formatMoney(e.UsedMin, e.Currency, e.DecimalPlaces)
	limitStr := formatMoney(e.LimitMin, e.Currency, e.DecimalPlaces)
	if balStr := formatMoney(e.BalanceMin, e.Currency, e.DecimalPlaces); balStr != "" {
		detail := ""
		switch {
		case usedStr != "" && limitStr != "":
			detail = locales.AccountsExtraMonthlyUsedOfLimit(usedStr, limitStr)
		case usedStr != "":
			detail = locales.AccountsExtraMonthlyUsed(usedStr)
		}
		return ExtraDisplay{
			Label:  locales.AccountsExtraUsage(),
			Value:  locales.AccountsExtraRemaining(balStr),
			Detail: detail,
			Used:   e.Used,
		}
	}
	label := locales.AccountsExtraUsageMonthly()
	if limitStr != "" {
		if usedStr != "" {
			rem := max(0.0, *e.LimitMin-*e.UsedMin)
			used := e.Used
			if used == nil && *e.LimitMin > 0 {
				v := *e.UsedMin / *e.LimitMin
				used = &v
			}
			return ExtraDisplay{
				Label:  label,
				Value:  locales.AccountsExtraRemaining(formatMoney(&rem, e.Currency, e.DecimalPlaces)),
				Detail: locales.AccountsExtraUsedOfLimit(usedStr, limitStr),
				Used:   used,
			}
		}
		return ExtraDisplay{
			Label: label,
			Value: locales.AccountsExtraLimit(limitStr),
			Used:  e.Used,
		}
	}
	if usedStr != "" {
		return ExtraDisplay{
			Label:  label,
			Value:  locales.AccountsExtraUsed(usedStr),
			Detail: locales.AccountsExtraNoMonthlyLimit(),
		}
	}
	return ExtraDisplay{
		Label: label,
		Value: locales.AccountsExtraOn(),
		Used:  e.Used,
	}
}

func isCredits(currency string) bool {
	return strings.EqualFold(strings.TrimSpace(currency), "credits")
}
