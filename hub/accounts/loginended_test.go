package accounts

import (
	"testing"

	"github.com/dzshzx/Zeta/helper/coreapi"
)

func TestQuotaLoginEnded(t *testing.T) {
	f := newFixture()
	f.serve.quota = snapshotJSON(40)
	f.quota.Refresh(false)
	f.loop.until(t, "取到额度", func() bool { _, ok := f.quota.Snapshot(); return ok && !f.quota.Refreshing() })
	asked := f.src.asked.Load()

	f.serve.loginEnded = true
	f.serve.resetCalls()
	f.quota.Refresh(true)
	f.loop.until(t, "读完", func() bool { return !f.quota.Refreshing() })
	if _, ok := f.quota.Snapshot(); ok || !f.quota.LoginEnded() || !f.quota.Shown() {
		t.Fatalf("登录结束后：额度该丢掉、额度一节还在（只说一句），LoginEnded = %v", f.quota.LoginEnded())
	}
	if got := f.quota.Footnote(f.quota.now()); got != "登录已失效" {
		t.Fatalf("说明：%q", got)
	}
	if f.src.asked.Load() != asked || f.serve.called("quota.usage") {
		t.Fatalf("登录结束后还问了额度：%q", f.serve.calls)
	}

	f.svc.Refresh()
	f.loop.until(t, "读到账号", func() bool { return !f.svc.Reading() })
	st, _ := f.svc.State()
	if st.Current == nil || !st.Current.LoginEnded || !st.Current.Expired(f.quota.now()) {
		t.Fatalf("在用的号：%+v", st.Current)
	}

	f.serve.loginEnded = false
	f.quota.ApplyState(coreapi.QuotaState{Snapshot: &coreapi.QuotaSnapshot{Subscription: "max", UpdatedAt: f.quota.now()}})
	if _, ok := f.quota.Snapshot(); !ok || f.quota.LoginEnded() || f.quota.Footnote(f.quota.now()) == "登录已失效" {
		t.Fatal("重新登录后额度该照常")
	}
}

func TestQuotaLoginEndedRefreshesAccounts(t *testing.T) {
	f := newFixture()
	f.serve.loginEnded = false
	f.svc.Refresh()
	f.loop.until(t, "首次读到账号", func() bool { return !f.svc.Reading() })
	if st, ok := f.svc.State(); !ok || st.Current == nil || st.Current.LoginEnded {
		t.Fatalf("首次账号应未失效：%+v", st.Current)
	}

	f.serve.loginEnded = true
	f.serve.resetCalls()
	f.quota.Refresh(true)
	f.loop.until(t, "额度探测并触发账号重读", func() bool {
		st, ok := f.svc.State()
		return !f.quota.Refreshing() && !f.svc.Reading() && ok && st.Current != nil && st.Current.LoginEnded
	})
	if !f.quota.LoginEnded() {
		t.Fatal("额度应为 LoginEnded")
	}
	if !f.serve.called("accounts.list") {
		t.Fatalf("掉登录后应自动重读账号列表：%q", f.serve.calls)
	}
	// 状态一致后再次 ApplyState 不应重复触发 accounts.list。
	f.serve.resetCalls()
	f.quota.ApplyState(coreapi.QuotaState{LoginEnded: true})
	if f.svc.Reading() || f.serve.called("accounts.list") {
		t.Fatalf("状态一致时不应循环重读账号列表：%q", f.serve.calls)
	}
}
