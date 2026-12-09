package accounts

import (
	"testing"
	"time"

	"github.com/dzshzx/Zeta/helper/coreapi"
)

// 账号一行的说明里写套餐的展示名（Ultra 的号订阅类型仍是 max），核心没给时回落到订阅类型。
func TestSummaryShowsPlanName(t *testing.T) {
	t.Parallel()
	now := time.Now()
	cases := []struct {
		account coreapi.Account
		want    string
	}{
		{coreapi.Account{Name: "claude", Organization: "Org A", Subscription: "max", Plan: "Ultra"}, "claude · Org A · Ultra"},
		{coreapi.Account{Name: "claude", Subscription: "max"}, "claude · Max"},
		{coreapi.Account{Name: "claude-b", Subscription: "pro", Plan: "Pro"}, "claude-b · Pro"},
		// 还不知道套餐：按种类码说「套餐未知」，不显示占位名
		{coreapi.Account{Name: "agy-b", Subscription: "antigravity", Plan: "Antigravity", PlanCode: "planUnknown"}, "agy-b · 套餐未知"},
	}
	for _, c := range cases {
		if got := summary(c.account, "zh-Hans", now); got != c.want {
			t.Errorf("%+v：%q，期望 %q", c.account, got, c.want)
		}
	}
}
