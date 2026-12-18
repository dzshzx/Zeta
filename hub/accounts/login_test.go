package accounts

import (
	"context"
	"encoding/json"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/dzshzx/Zeta/helper/coreapi"
	"github.com/dzshzx/Zeta/hub/locales"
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

type interceptedCaller struct {
	base *fakeServe
	call func(ctx context.Context, method string, p map[string]any, next func() (json.RawMessage, error)) (json.RawMessage, error)
}

func (c *interceptedCaller) Call(ctx context.Context, method string, p map[string]any) (json.RawMessage, error) {
	next := func() (json.RawMessage, error) { return c.base.Call(ctx, method, p) }
	if c.call != nil {
		return c.call(ctx, method, p, next)
	}
	return next()
}

func awaitEvent(t *testing.T, l *loop, what string, ch <-chan struct{}) {
	t.Helper()
	deadline := time.After(10 * time.Second)
	for {
		select {
		case <-ch:
			return
		case f := <-l.ch:
			f()
		case <-deadline:
			t.Fatalf("等不到%s", what)
		}
	}
}

func newInterceptedFixture(call func(ctx context.Context, method string, p map[string]any, next func() (json.RawMessage, error)) (json.RawMessage, error)) *fixture {
	serve := newServe()
	convs := &fakeConvs{}
	src := &source{serve: serve}
	l := newLoop()
	caller := &interceptedCaller{base: serve, call: call}
	quota := NewQuota(coreapi.New(caller), src, l.accounts(), nil)
	svc := NewServiceFor("", coreapi.New(caller), convs, quota, l.accounts())
	return &fixture{serve: serve, convs: convs, src: src, loop: l, quota: quota, svc: svc}
}

func TestCancelLoginBeforeURLLateReply(t *testing.T) {
	started := make(chan struct{})
	release := make(chan struct{})
	var mu sync.Mutex
	var startCtx context.Context
	var loginStarts atomic.Int32
	var f *fixture
	f = newInterceptedFixture(func(ctx context.Context, method string, _ map[string]any, next func() (json.RawMessage, error)) (json.RawMessage, error) {
		switch method {
		case "accounts.login_start":
			if loginStarts.Add(1) == 1 {
				f.serve.mu.Lock()
				f.serve.current = ""
				f.serve.mu.Unlock()
				mu.Lock()
				startCtx = ctx
				mu.Unlock()
				close(started)
				<-release
				return next()
			}
		case "accounts.login_cancel":
			f.serve.mu.Lock()
			f.serve.current = "claude"
			f.serve.mu.Unlock()
		}
		return next()
	})

	f.svc.StartLogin()
	awaitEvent(t, f.loop, "进入 LoginStart", started)
	if _, ok := f.svc.Login(); ok || !f.svc.PreparingLogin() || f.svc.Working() != locales.AccountsPreparingLogin() {
		t.Fatalf("准备登录状态不对：working=%q preparing=%v", f.svc.Working(), f.svc.PreparingLogin())
	}

	f.svc.CancelLogin()
	mu.Lock()
	ctx := startCtx
	mu.Unlock()
	select {
	case <-ctx.Done():
	default:
		t.Fatal("未拿到网址前取消应立即 cancel LoginStart 的 ctx")
	}
	if _, ok := f.svc.Login(); ok || f.svc.PreparingLogin() || f.svc.Working() != locales.AccountsCancellingLogin() {
		t.Fatalf("取消中状态不对：working=%q preparing=%v", f.svc.Working(), f.svc.PreparingLogin())
	}
	f.svc.CancelLogin()

	close(release)
	f.loop.until(t, "晚到 LoginStart 返回并取消收尾", func() bool {
		return f.svc.Working() == "" && f.serve.called("accounts.login_cancel")
	})
	if _, ok := f.svc.Login(); ok {
		t.Fatal("晚到的授权网址不应写入 Login")
	}
	if f.svc.Problem() != "" || current(f.svc) != "claude" || f.src.asked.Load() != 0 {
		t.Fatalf("取消后状态不对：problem=%q current=%q asked=%d", f.svc.Problem(), current(f.svc), f.src.asked.Load())
	}

	startLogin(t, f)
	if l, ok := f.svc.Login(); !ok || l.URL == "" {
		t.Fatalf("取消后重新登录失败：ok=%v login=%+v", ok, l)
	}
}

func TestCancelLoginBeforeURLAbortsByContext(t *testing.T) {
	started := make(chan struct{})
	var loginStarts atomic.Int32
	f := newInterceptedFixture(func(ctx context.Context, method string, _ map[string]any, next func() (json.RawMessage, error)) (json.RawMessage, error) {
		if method == "accounts.login_start" && loginStarts.Add(1) == 1 {
			close(started)
			<-ctx.Done()
			return nil, ctx.Err()
		}
		return next()
	})

	f.svc.StartLogin()
	awaitEvent(t, f.loop, "进入 LoginStart", started)
	f.svc.CancelLogin()
	f.loop.until(t, "ctx 取消后收尾", func() bool {
		return f.svc.Working() == "" && f.serve.called("accounts.login_cancel")
	})
	if _, ok := f.svc.Login(); ok || f.svc.Problem() != "" {
		t.Fatalf("取消后不应报错或进入登录：problem=%q", f.svc.Problem())
	}

	startLogin(t, f)
	if l, ok := f.svc.Login(); !ok || l.URL == "" {
		t.Fatalf("取消后重新登录失败：ok=%v login=%+v", ok, l)
	}
}

func TestCancelLoginDuringPrecheckSkipsLoginStart(t *testing.T) {
	for _, ignoreCtx := range []bool{false, true} {
		checking := make(chan struct{})
		release := make(chan struct{})
		var lists atomic.Int32
		f := newInterceptedFixture(func(ctx context.Context, method string, _ map[string]any, next func() (json.RawMessage, error)) (json.RawMessage, error) {
			if method == "accounts.list" && lists.Add(1) == 1 {
				close(checking)
				if ignoreCtx {
					<-release
					return next()
				}
				<-ctx.Done()
				return nil, ctx.Err()
			}
			return next()
		})

		f.svc.StartLogin()
		awaitEvent(t, f.loop, "进入预检", checking)
		f.svc.CancelLogin()
		if ignoreCtx {
			close(release)
		}
		f.loop.until(t, "预检阶段取消收尾", func() bool {
			return f.svc.Working() == "" && !f.svc.PreparingLogin()
		})
		if f.serve.called("accounts.login_start") || f.serve.called("accounts.login_cancel") || f.convs.closed != 0 {
			t.Fatalf("预检阶段取消不应继续发起或取消登录：calls=%v closed=%d", f.serve.calls, f.convs.closed)
		}
		if _, ok := f.svc.Login(); ok || f.svc.Problem() != "" {
			t.Fatalf("预检阶段取消后状态异常：problem=%q", f.svc.Problem())
		}

		startLogin(t, f)
	}
}

func TestCancelLoginAfterURLBeforeStartFinishSettles(t *testing.T) {
	finishing := make(chan struct{})
	release := make(chan struct{})
	var lists atomic.Int32
	var f *fixture
	f = newInterceptedFixture(func(_ context.Context, method string, _ map[string]any, next func() (json.RawMessage, error)) (json.RawMessage, error) {
		switch method {
		case "accounts.login_start":
			f.serve.mu.Lock()
			f.serve.current = ""
			f.serve.mu.Unlock()
		case "accounts.login_cancel":
			f.serve.mu.Lock()
			f.serve.current = "claude"
			f.serve.mu.Unlock()
		case "accounts.list":
			if lists.Add(1) == 2 {
				close(finishing)
				<-release
			}
		}
		return next()
	})

	f.svc.StartLogin()
	f.loop.until(t, "拿到授权网址", func() bool { _, ok := f.svc.Login(); return ok })
	awaitEvent(t, f.loop, "收尾读账号", finishing)
	if f.svc.Working() == "" {
		t.Fatal("测试前提：StartLogin 收尾尚在进行")
	}

	f.svc.CancelLogin()
	if _, ok := f.svc.Login(); ok || f.svc.Working() != locales.AccountsCancellingLogin() {
		t.Fatalf("取消后状态不对：working=%q", f.svc.Working())
	}

	close(release)
	f.loop.until(t, "取消收尾完成", func() bool {
		return f.svc.Working() == "" && f.serve.called("accounts.login_cancel")
	})
	if _, ok := f.svc.Login(); ok || f.svc.Problem() != "" || current(f.svc) != "claude" || f.src.asked.Load() != 0 {
		t.Fatalf("旧 StartLogin 收尾污染了取消状态：problem=%q current=%q asked=%d", f.svc.Problem(), current(f.svc), f.src.asked.Load())
	}
}
