package accounts

import (
	"testing"

	"github.com/dzshzx/Zeta/helper/coreapi"
)

// 在用的登录已经结束（核心报 loginEnded）：额度丢掉、只说「登录已失效」，不再问 Claude Code；账号列表里的在用号
// 同样带着它，额度跟着知道。重新登录后（推来的没有 loginEnded）额度照常。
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

	// 账号列表里在用的号带着 loginEnded，Expired 为真
	f.svc.Refresh()
	f.loop.until(t, "读到账号", func() bool { return !f.svc.Reading() })
	st, _ := f.svc.State()
	if st.Current == nil || !st.Current.LoginEnded || !st.Current.Expired(f.quota.now()) {
		t.Fatalf("在用的号：%+v", st.Current)
	}

	// 重新登录：推来普通的额度
	f.serve.loginEnded = false
	f.quota.ApplyState(coreapi.QuotaState{Snapshot: &coreapi.QuotaSnapshot{Subscription: "max", UpdatedAt: f.quota.now()}})
	if _, ok := f.quota.Snapshot(); !ok || f.quota.LoginEnded() || f.quota.Footnote(f.quota.now()) == "登录已失效" {
		t.Fatal("重新登录后额度该照常")
	}
}
