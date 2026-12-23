package accounts

import (
	"testing"
	"time"

	"github.com/dzshzx/Zeta/helper/coreapi"
)

func TestSummaryShowsPlanName(t *testing.T) {
	t.Parallel()
	now := time.Now()
	cases := []struct {
		account coreapi.Account
		want    string
	}{
		{coreapi.Account{Name: "agy", Organization: "Org A", Subscription: "max", Plan: "Ultra"}, "agy · Org A · Ultra"},
		{coreapi.Account{Name: "agy", Subscription: "max"}, "agy · Max"},
		{coreapi.Account{Name: "agy-b", Subscription: "pro", Plan: "Pro"}, "agy-b · Pro"},
		// 还不知道套餐：按种类码说「套餐未知」，不显示占位名
		{coreapi.Account{Name: "agy-b", Subscription: "antigravity", Plan: "Antigravity", PlanCode: "planUnknown"}, "agy-b · 套餐未知"},
	}
	for _, c := range cases {
		if got := summary(c.account, "zh-Hans", now); got != c.want {
			t.Errorf("%+v：%q，期望 %q", c.account, got, c.want)
		}
	}
}
