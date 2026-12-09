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

// 登录命令自己完成了登录（浏览器回调直达主机）：核心推来的额度带着这次登录，中枢不等用户贴码就结束登录、重读账号。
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

// 推来的是别的登录（编号对不上）或旧核心（开始登录时没给编号）：不动正在进行的登录。
func TestLoginSavedPushForOtherLoginIgnored(t *testing.T) {
	f := newFixture()
	startLogin(t, f)
	f.quota.ApplyState(coreapi.QuotaState{Login: &coreapi.SavedLogin{ID: "boot-6", Name: "claude-x"}})
	if _, ok := f.svc.Login(); !ok || f.svc.LoginSaved() != "" {
		t.Fatal("别的登录不该结束这次登录")
	}

	f.svc.login.id = "" // 旧核心
	f.quota.ApplyState(coreapi.QuotaState{Login: &coreapi.SavedLogin{ID: "boot-7", Name: "claude-c"}})
	if _, ok := f.svc.Login(); !ok {
		t.Fatal("旧核心时登录不该被结束")
	}
}

// 用户贴码完成登录：同样记下新号名，界面说登录成功；开始下一件事（这里是切换）时清掉。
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
}

// 交码的这会儿登录命令自己完成了登录：推送因为在交码被搁下，交码答「码不完整」后再认一次，登录照样结束。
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

// hostHasC 让主机上已经存下并切到 claude-c（核心收尾保存完的样子）。
func hostHasC(f *fixture) {
	f.serve.mu.Lock()
	f.serve.accounts = append(f.serve.accounts, accountC)
	f.serve.current = "claude-c"
	f.serve.mu.Unlock()
}

// 取消时登录命令其实已自己完成、核心正在保存：取消不等保存完，之后推来的这次登录照样当成功收尾，账号重读。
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

// 交码等到时限先报了失败，核心随后才保存完：推来的这次登录改说成功，错误清掉，账号重读。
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

// 开始登录还没收尾（拿到网址、账号还在重读）时推来这次登录：先记着，收尾后再认，登录照样结束。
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

// 取消登录后接着做了别的事（这里是换号）：之后才推来的那次登录不再当成登录成功盖掉这件事。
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

// 取消还没收尾时推来这次登录：先记着（不另起一次收尾和取消的收尾交错），取消收尾后再认，照样说登录成功。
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
