package accounts

import (
	"context"
	"testing"

	"github.com/dzshzx/Zeta/helper/coreapi"
)

var accountC = coreapi.Account{Name: "claude-c", Email: "c@example.com", Subscription: "pro"}

func startLogin(t *testing.T, f *fixture) {
	t.Helper()
	f.svc.StartLogin()
	f.loop.until(t, "拿到授权网址", func() bool { _, ok := f.svc.Login(); return ok && f.svc.Working() == "" })
}

func TestLoginSavedPushFinishesLogin(t *testing.T) {
	f := newFixture()
	startLogin(t, f)
	f.serve.mu.Lock()
	f.serve.accounts = append(f.serve.accounts, accountC)
	f.serve.current = "claude-c"
	f.serve.mu.Unlock()

	f.quota.ApplyState(coreapi.QuotaState{Login: &coreapi.SavedLogin{ID: "boot-7", Name: "claude-c"}})
	f.loop.until(t, "登录结束并读到新号", func() bool {
		_, logging := f.svc.Login()
		return !logging && f.svc.Working() == "" && current(f.svc) == "claude-c"
	})
	if f.svc.LoginSaved() != "claude-c" || f.svc.Problem() != "" {
		t.Fatalf("saved = %q, problem = %q", f.svc.LoginSaved(), f.svc.Problem())
	}
}

func TestLoginSavedPushForOtherLoginIgnored(t *testing.T) {
	f := newFixture()
	startLogin(t, f)
	f.quota.ApplyState(coreapi.QuotaState{Login: &coreapi.SavedLogin{ID: "boot-6", Name: "claude-x"}})
	if _, ok := f.svc.Login(); !ok || f.svc.LoginSaved() != "" {
		t.Fatal("别的登录不该结束这次登录")
	}
}

func TestLoginSavedAfterCode(t *testing.T) {
	f := newFixture()
	startLogin(t, f)
	f.serve.loginCode = "claude-c"
	f.svc.SubmitCode("good#code")
	f.loop.until(t, "交码完成", func() bool { _, logging := f.svc.Login(); return !logging && f.svc.Working() == "" })
	if f.svc.LoginSaved() != "claude-c" {
		t.Fatalf("saved = %q", f.svc.LoginSaved())
	}
	f.svc.Switch(coreapi.Account{Name: "claude-b"})
	f.loop.until(t, "切换完成", func() bool { return f.svc.Working() == "" && current(f.svc) == "claude-b" })
	if f.svc.LoginSaved() != "" {
		t.Fatal("开始下一件事时应清掉")
	}

	startLogin(t, f)
	f.serve.loginCode = "claude-c"
	f.svc.SubmitCode("good#code")
	f.loop.until(t, "再次交码完成", func() bool { _, logging := f.svc.Login(); return !logging && f.svc.Working() == "" })
	if f.svc.LoginSaved() != "claude-c" {
		t.Fatalf("saved = %q", f.svc.LoginSaved())
	}
	if got := f.svc.TakeSaved(); got != "claude-c" {
		t.Fatalf("TakeSaved = %q, want claude-c", got)
	}
	if f.svc.LoginSaved() != "" || f.svc.TakeSaved() != "" {
		t.Fatalf("TakeSaved 后应清掉，got %q", f.svc.LoginSaved())
	}
}

func TestLoginSavedPushDuringIncompleteCode(t *testing.T) {
	f := newFixture()
	startLogin(t, f)
	f.serve.mu.Lock()
	f.serve.loginIncomplete = true
	f.serve.accounts = append(f.serve.accounts, accountC)
	f.serve.current = "claude-c"
	f.serve.mu.Unlock()

	f.svc.SubmitCode("half#")
	f.quota.ApplyState(coreapi.QuotaState{Login: &coreapi.SavedLogin{ID: "boot-7", Name: "claude-c"}})
	if _, ok := f.svc.Login(); !ok {
		t.Fatal("交码中途推来的不该马上结束登录")
	}
	f.loop.until(t, "交码答回后登录结束", func() bool {
		_, logging := f.svc.Login()
		return !logging && f.svc.Working() == "" && current(f.svc) == "claude-c"
	})
	if f.svc.LoginSaved() != "claude-c" {
		t.Fatalf("saved = %q", f.svc.LoginSaved())
	}
}

func hostHasC(f *fixture) {
	f.serve.mu.Lock()
	f.serve.accounts = append(f.serve.accounts, accountC)
	f.serve.current = "claude-c"
	f.serve.mu.Unlock()
}

func TestLoginSavedPushAfterCancel(t *testing.T) {
	f := newFixture()
	startLogin(t, f)
	f.svc.CancelLogin()
	f.loop.until(t, "取消发出", func() bool { return f.serve.called("accounts.login_cancel") })
	hostHasC(f)
	f.quota.ApplyState(coreapi.QuotaState{Login: &coreapi.SavedLogin{ID: "boot-7", Name: "claude-c"}})
	f.loop.until(t, "读到新号", func() bool {
		return f.svc.Working() == "" && current(f.svc) == "claude-c" && f.svc.LoginSaved() == "claude-c"
	})
}

func TestLoginSavedPushAfterCodeTimeout(t *testing.T) {
	f := newFixture()
	startLogin(t, f)
	f.serve.mu.Lock()
	f.serve.loginErr = context.DeadlineExceeded
	f.serve.mu.Unlock()
	f.svc.SubmitCode("good#code")
	f.loop.until(t, "交码报失败", func() bool { return f.svc.Working() == "" && f.svc.Problem() != "" })
	hostHasC(f)
	f.quota.ApplyState(coreapi.QuotaState{Login: &coreapi.SavedLogin{ID: "boot-7", Name: "claude-c"}})
	f.loop.until(t, "改说成功", func() bool {
		return f.svc.Working() == "" && f.svc.Problem() == "" && current(f.svc) == "claude-c" && f.svc.LoginSaved() == "claude-c"
	})
}

func TestLoginSavedPushBeforeStartSettles(t *testing.T) {
	f := newFixture()
	f.svc.StartLogin()
	f.loop.until(t, "拿到授权网址", func() bool { _, ok := f.svc.Login(); return ok })
	if f.svc.Working() == "" {
		t.Fatal("测试前提：开始登录还没收尾")
	}
	hostHasC(f)
	f.quota.ApplyState(coreapi.QuotaState{Login: &coreapi.SavedLogin{ID: "boot-7", Name: "claude-c"}})
	f.loop.until(t, "登录结束并读到新号", func() bool {
		_, logging := f.svc.Login()
		return !logging && f.svc.Working() == "" && current(f.svc) == "claude-c" && f.svc.LoginSaved() == "claude-c"
	})
}

func TestLoginSavedPushAfterCancelThenSwitchIgnored(t *testing.T) {
	f := newFixture()
	startLogin(t, f)
	f.svc.CancelLogin()
	f.loop.until(t, "取消收尾", func() bool { return f.serve.called("accounts.login_cancel") && f.svc.Working() == "" })
	f.svc.Switch(coreapi.Account{Name: "claude-b"})
	f.loop.until(t, "切换完成", func() bool { return f.svc.Working() == "" && current(f.svc) == "claude-b" })
	f.quota.ApplyState(coreapi.QuotaState{Login: &coreapi.SavedLogin{ID: "boot-7", Name: "claude-c"}})
	if f.svc.LoginSaved() != "" || f.svc.Working() != "" {
		t.Fatalf("saved = %q, working = %q：换号之后不该再认取消掉的登录", f.svc.LoginSaved(), f.svc.Working())
	}
}

func TestLoginSavedPushDuringCancelWaits(t *testing.T) {
	f := newFixture()
	startLogin(t, f)
	f.svc.CancelLogin()
	hostHasC(f)
	f.quota.ApplyState(coreapi.QuotaState{Login: &coreapi.SavedLogin{ID: "boot-7", Name: "claude-c"}})
	if f.svc.LoginSaved() != "" || f.svc.Working() == "" {
		t.Fatalf("saved = %q, working = %q：取消收尾前不该认", f.svc.LoginSaved(), f.svc.Working())
	}
	f.loop.until(t, "取消收尾后认领", func() bool {
		return f.svc.Working() == "" && f.svc.LoginSaved() == "claude-c" && current(f.svc) == "claude-c"
	})
}
