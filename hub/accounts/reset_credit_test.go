package accounts

import (
	"context"
	"encoding/json"
	"testing"
	"testing/synctest"
	"time"

	"github.com/dzshzx/Zeta/helper/coreapi"
	"github.com/dzshzx/Zeta/hub/locales"
)

type resetCaller struct {
	t                   *testing.T
	outcome             string
	consumed, refreshed int
}

func (c *resetCaller) Call(ctx context.Context, method string, p map[string]any) (json.RawMessage, error) {
	if p["harness"] != "codex" {
		c.t.Fatal("发到了别的工具")
	}
	switch method {
	case "quota.consumeResetCredit":
		if p["key"] != "first" {
			c.t.Fatalf("确认键不符")
		}
		c.consumed++
		if c.outcome == "" {
			<-ctx.Done()
			return nil, ctx.Err()
		}
		return json.Marshal(c.outcome)
	case "quota.usage":
		if ctx.Err() != nil {
			c.t.Fatal("额度刷新复用了已超时的消费请求")
		}
		c.refreshed++
		return json.RawMessage(`{"fresh":true,"snapshot":{"subscription":"codex","resetCredits":1,"resetKey":"next","windows":[{"used":0,"resetsAt":"2099-01-01T00:00:00Z"}]}}`), nil
	default:
		c.t.Fatal(method)
		return nil, nil
	}
}

func TestResetCreditRequiresConfirmationAndRefreshes(t *testing.T) {
	for outcome, note := range map[string]string{
		"reset": locales.ResetCreditSuccess(), "nothingToReset": locales.ResetCreditUnused(),
		"noCredit": locales.ResetCreditNone(), "alreadyRedeemed": locales.ResetCreditRedeemed(),
		"": locales.ResetCreditUnknown(),
	} {
		t.Run(outcome, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				c := &resetCaller{t: t, outcome: outcome}
				var run func()
				loop := Loop{Run: func(f func()) { run = f }, Post: func(f func()) { f() }}
				q := NewQuota(coreapi.New(c).WithHarness("codex"), nil, loop, nil)
				n := 2
				q.ApplyState(coreapi.QuotaState{Snapshot: &coreapi.QuotaSnapshot{Subscription: "codex", ResetCredits: &n, ResetKey: "first", Windows: []coreapi.QuotaWindow{{Used: 1}}}})
				q.lastAsked = time.Now()
				q.ConsumeResetCredit("stale")
				if run != nil {
					t.Fatal("提交了过期确认")
				}
				q.ConsumeResetCredit(q.ResetCredit().Key)
				if run == nil || q.ResetCredit().Key != "" || !q.Refreshing() {
					t.Fatal("未锁定使用按钮")
				}
				q.ConsumeResetCredit("first")
				q.Refresh(true)
				run()
				q.ConsumeResetCredit("first")
				v := q.ResetCredit()
				s, _ := q.Snapshot()
				if c.consumed != 1 || c.refreshed != 1 || v.Note != note || v.Key != "next" || *s.ResetCredits != 1 || s.Windows[0].Used != 0 || s.Windows[0].ResetsAt.IsZero() {
					t.Fatalf("刷新后：%+v %+v", v, c)
				}
				q.ApplyState(coreapi.QuotaState{Relay: "relay"})
				if q.ResetCredit() != nil {
					t.Fatal("中转仍显示重置卡")
				}
			})
		})
	}
}
