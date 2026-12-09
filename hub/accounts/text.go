package accounts

import (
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

// Money 把最小单位的金额写成「$12.34」「12.34 EUR」；不知道金额时为空。
func Money(minor *float64, currency string) string {
	return formatMoney(minor, currency, nil)
}

func formatMoney(minor *float64, currency string, decimalPlaces *int) string {
	if minor == nil || math.IsNaN(*minor) || math.IsInf(*minor, 0) {
		return ""
	}
	if strings.EqualFold(strings.TrimSpace(currency), "credits") {
		val := *minor
		if decimalPlaces == nil {
			val /= 100
		} else if dp := clampDecimalPlaces(*decimalPlaces); dp > 0 {
			val /= math.Pow10(dp)
		}
		if math.IsNaN(val) || math.IsInf(val, 0) {
			return ""
		}
		rounded := math.Round(val)
		if math.Abs(rounded) < 0.5 {
			rounded = 0
		}
		return locales.AccountsCreditsUnit(formatIntWithCommas(int64(rounded)))
	}
	places := 2
	if decimalPlaces != nil {
		places = clampDecimalPlaces(*decimalPlaces)
	}
	val := *minor / math.Pow10(places)
	if math.IsNaN(val) || math.IsInf(val, 0) {
		return ""
	}
	halfUnit := 0.5 / math.Pow10(places)
	if math.Abs(val) < halfUnit {
		val = 0
	}
	amount := fmt.Sprintf("%.*f", places, val)
	if c := strings.ToUpper(strings.TrimSpace(currency)); c != "" && c != "USD" {
		return amount + " " + c
	}
	return "$" + amount
}

func clampDecimalPlaces(dp int) int {
	if dp < 0 {
		return 0
	}
	if dp > 6 {
		return 6
	}
	return dp
}

func formatIntWithCommas(n int64) string {
	neg := n < 0
	if neg {
		n = -n
	}
	s := strconv.FormatInt(n, 10)
	if len(s) <= 3 {
		if neg {
			return "-" + s
		}
		return s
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

// ExtraAmount 把额外用量的已用与上限金额拼成「$12.34 / $50.00」（缺一项时只留有值的一项，都缺时为空）。
func ExtraAmount(usedMinor, limitMinor *float64, currency string) string {
	var amounts []string
	for _, m := range []string{Money(usedMinor, currency), Money(limitMinor, currency)} {
		if m != "" {
			amounts = append(amounts, m)
		}
	}
	return strings.Join(amounts, " / ")
}

// ExtraDisplay 是额外付费额度在界面上的一行展示内容，由中枢按当前语言统一生成。
type ExtraDisplay struct {
	Label  string
	Value  string
	Detail string
	Used   *float64
}

// FormatExtra 将各家 Agent 的额外付费额度统一整理为突出剩余额度的展示行。
func FormatExtra(e coreapi.QuotaExtra, subscription string) ExtraDisplay {
	if strings.EqualFold(strings.TrimSpace(e.Currency), "credits") {
		return formatCreditsExtra(e, subscription)
	}
	if e.Unlimited {
		return ExtraDisplay{
			Label: locales.AccountsExtraUsage(),
			Value: locales.AccountsExtraUnlimited(),
		}
	}
	return formatMonetaryExtra(e)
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
	bal := e.BalanceMin
	if bal == nil {
		bal = e.LimitMin // 兼容旧缓存中曾用 limitMinor 存放剩余积分的情况
	}
	if s := formatMoney(bal, e.Currency, e.DecimalPlaces); s != "" {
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
