package accounts

import (
	"fmt"
	"math"
	"strings"
	"time"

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

// Money 把最小单位的金额写成「$12.34」「12.34 EUR」或积分单位；不知道金额时为空。
func Money(minor *float64, currency string) string {
	if minor == nil || math.IsNaN(*minor) || math.IsInf(*minor, 0) {
		return ""
	}
	val := *minor / 100
	if math.Abs(val) < 0.005 {
		val = 0
	}
	amount := fmt.Sprintf("%.2f", val)
	if strings.EqualFold(currency, "credits") {
		amount = strings.TrimSuffix(amount, ".00")
		return locales.AccountsCreditsUnit(amount)
	}
	if c := strings.ToUpper(currency); c != "" && c != "USD" {
		return amount + " " + c
	}
	return "$" + amount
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
