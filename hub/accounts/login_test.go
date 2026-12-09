package accounts

import (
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
