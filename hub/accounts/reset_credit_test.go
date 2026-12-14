package accounts

import (
	"context"
	"encoding/json"
	"strings"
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
	account             string
}

func (c *resetCaller) Call(ctx context.Context, method string, p map[string]any) (json.RawMessage, error) {
	if p["harness"] != "codex" {
		c.t.Fatal("发到了别的工具")
	}
	switch method {
	case "quota.get":
		return json.Marshal(coreapi.QuotaState{Snapshot: &coreapi.QuotaSnapshot{AccountKey: c.account}})
	case "accounts.list":
		return json.Marshal(coreapi.AccountList{Current: &coreapi.Account{Name: c.account, AccountKey: c.account}})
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
		return json.RawMessage(`{"fresh":true,"snapshot":{"subscription":"codex","accountKey":"a","resetCredits":1,"resetKey":"next","windows":[{"used":0,"resetsAt":"2099-01-01T00:00:00Z"}]}}`), nil
	default:
		c.t.Fatal(method)
		return nil, nil
	}
}

func TestFirstQuotaReadCannotUndoRemoteSwitch(t *testing.T) {
	c := &resetCaller{t: t, account: "a"}
	var posts []func()
	loop := Loop{Run: func(f func()) { f() }, Post: func(f func()) { posts = append(posts, f) }}
	q := NewQuota(coreapi.New(c).WithHarness("codex"), nil, loop, nil)
	s := NewServiceFor("codex", q.core, nil, q, loop)
	s.setState(coreapi.AccountList{Current: &coreapi.Account{AccountKey: "a"}})
	q.Refresh(false)
	c.account = "b"
	q.ApplyState(coreapi.QuotaState{Snapshot: &coreapi.QuotaSnapshot{AccountKey: "b"}})
	if len(posts) != 2 {
		t.Fatalf("应收到额度和换号后的账号回执，得到 %d 个", len(posts))
	}
	posts[1]()
	posts[0]()
	st, _ := s.State()
	if got, ok := q.Snapshot(); !ok || got.AccountKey != "b" || q.Refreshing() || st.Current.AccountKey != "b" || s.Reading() {
		t.Fatalf("首次读取覆盖了推送，账号 %s 额度 %s", st.Current.AccountKey, got.AccountKey)
	}
}

func TestResetCreditFollowsRemoteAccountSwitch(t *testing.T) {
	c := &resetCaller{t: t, outcome: "reset", account: "a"}
	var runs, posts []func()
	loop := Loop{Run: func(f func()) { runs = append(runs, f) }, Post: func(f func()) { posts = append(posts, f) }}
	q := NewQuota(coreapi.New(c).WithHarness("codex"), nil, loop, nil)
	s := NewServiceFor("codex", q.core, nil, q, loop)
	s.setState(coreapi.AccountList{Current: &coreapi.Account{Name: "a", AccountKey: "a"}})
	n := 2
	push := func(account, key string) {
		q.ApplyState(coreapi.QuotaState{Snapshot: &coreapi.QuotaSnapshot{AccountKey: account, ResetCredits: &n, ResetKey: key}})
	}
	push("a", "first")
	q.ConsumeResetCredit("first")
	s.Refresh()
	runs[0]()
	runs[1]()
	c.account = "b"
	push("b", "second")
	if q.Refreshing() || q.ResetCredit().Key != "" || q.ResetCredit().Note != "" {
		t.Fatal("换号后仍在沿用旧确认或开放了未核实账号的操作")
	}
	q.ConsumeResetCredit("second")
	if len(runs) != 3 {
		t.Fatalf("换号后应只重读账号，任务数 %d", len(runs))
	}
	runs[2]()
	posts[2]()
	posts[0]()
	posts[1]()
	st, _ := s.State()
	if v := q.ResetCredit(); st.Current.Name != "b" || v.Key != "second" || v.Note != "" || !strings.Contains(v.Confirm, "b") || c.consumed != 1 {
		t.Fatalf("旧回执覆盖了新账号 %+v", v)
	}
	push("", "unknown")
	if q.ResetCredit().Key != "" {
		t.Fatal("未知归属的读数可以消费")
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
				NewServiceFor("codex", q.core, nil, q, loop).setState(coreapi.AccountList{Current: &coreapi.Account{AccountKey: "a", Name: "a"}})
				n := 2
				q.ApplyState(coreapi.QuotaState{Snapshot: &coreapi.QuotaSnapshot{Subscription: "codex", AccountKey: "a", ResetCredits: &n, ResetKey: "first", Windows: []coreapi.QuotaWindow{{Used: 1}}}})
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
