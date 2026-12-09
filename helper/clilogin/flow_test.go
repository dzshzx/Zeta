package clilogin

import (
	"context"
	"errors"
	"os/exec"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestFlowAbortCalledOnceUnderConcurrentCancelAndTimeout(t *testing.T) {
	var aborts atomic.Int32
	var f Flow
	_, err := f.Start(context.Background(), Hooks{
		Prepare: func(context.Context) (string, error) { return "acct-b", nil },
		Command: func() *exec.Cmd {
			return exec.Command("bash", "-c", `printf "https://example.com/auth\n> "; IFS= read -r _`)
		},
		OnAbort: func() { aborts.Add(1) },
	}, Timeouts{
		URLWait:  5 * time.Second,
		CodeWait: 5 * time.Second,
		Life:     40 * time.Millisecond,
	})
	if err != nil {
		t.Fatalf("Start: %v", err)
	}
	var wg sync.WaitGroup
	for range 4 {
		wg.Go(func() { f.Cancel() })
	}
	wg.Wait()
	// 等超过 Life 时限，确认定时器和并发 Cancel 合计最多触发一次 OnAbort。
	time.Sleep(80 * time.Millisecond)
	if got := aborts.Load(); got != 1 {
		t.Fatalf("OnAbort called %d times, want 1", got)
	}
	if f.Active() {
		t.Fatal("flow should not be active after cancel")
	}
}

func TestFlowZeroValueSafe(t *testing.T) {
	var f *Flow
	if f.Active() {
		t.Fatal("nil Flow.Active should be false")
	}
	f.Cancel()

	var zero Flow
	if zero.Active() {
		t.Fatal("zero Flow.Active should be false")
	}
	zero.Cancel()
	if _, err := zero.Submit(context.Background(), "code"); err == nil {
		t.Fatal("Submit on idle flow should fail")
	} else {
		var p Problem
		if !errors.As(err, &p) || p.Code() != CodeNoLogin {
			t.Fatalf("err = %v, want code %s", err, CodeNoLogin)
		}
	}
}

func TestFlowPreservesURLWithPortAndNestedColon(t *testing.T) {
	const want = "https://accounts.google.com:8443/o/oauth2/auth?redirect_uri=http://localhost:12345/cb"
	var f Flow
	defer f.Cancel()
	res, err := f.Start(context.Background(), Hooks{
		Prepare: func(context.Context) (string, error) { return "acct-port", nil },
		Command: func() *exec.Cmd {
			return exec.Command("bash", "-c", `printf "Open %s\n" "$1"; IFS= read -r _`, "_", want)
		},
	}, Timeouts{URLWait: 5 * time.Second, CodeWait: 5 * time.Second, Life: time.Minute})
	if err != nil {
		t.Fatalf("Start: %v", err)
	}
	if res["url"] != want {
		t.Fatalf("url = %q, want %q", res["url"], want)
	}
}

// loginProbe 记下 Finish 与 OnAbort 的调用，供登录收尾的测试断言。
type loginProbe struct {
	finished atomic.Int32
	aborts   atomic.Int32
	name     atomic.Value
}

func (p *loginProbe) hooks(script string) Hooks {
	return Hooks{
		Prepare: func(context.Context) (string, error) { return "acct-b", nil },
		Command: func() *exec.Cmd { return exec.Command("bash", "-c", script) },
		Finish: func(_ context.Context, name string) (string, error) {
			p.finished.Add(1)
			p.name.Store(name)
			return name + "-saved", nil
		},
		OnAbort: func() { p.aborts.Add(1) },
	}
}

func waitUntil(t *testing.T, what string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for !cond() {
		if time.Now().After(deadline) {
			t.Fatalf("等不到：%s", what)
		}
		time.Sleep(5 * time.Millisecond)
	}
}

// 浏览器把回调直接送到本机登录进程时，进程自己完成登录退出，用户不会贴回授权码：这时也要保存新账号。
func TestFlowFinishesWhenLoginExitsOnItsOwn(t *testing.T) {
	var p loginProbe
	var f Flow
	_, err := f.Start(context.Background(), p.hooks(`printf "https://example.com/auth\n"; sleep 0.05`),
		Timeouts{URLWait: 5 * time.Second, CodeWait: 5 * time.Second, Life: time.Minute})
	if err != nil {
		t.Fatalf("Start: %v", err)
	}
	waitUntil(t, "Finish 被调用", func() bool { return p.finished.Load() == 1 })
	if got := p.name.Load(); got != "acct-b" {
		t.Fatalf("Finish name = %v, want acct-b", got)
	}
	waitUntil(t, "登录结束", func() bool { return !f.Active() })
	// 登录完成后用户才把回调网址贴回来：答那次保存的结果，不报登录已结束。
	res, err := f.Submit(context.Background(), "http://localhost:1455/auth/callback?code=x")
	if err != nil {
		t.Fatalf("Submit after self-finish: %v", err)
	}
	if res["name"] != "acct-b-saved" {
		t.Fatalf("name = %q, want acct-b-saved", res["name"])
	}
	if p.finished.Load() != 1 || p.aborts.Load() != 0 {
		t.Fatalf("finished=%d aborts=%d, want 1 and 0", p.finished.Load(), p.aborts.Load())
	}
	// 结果只答一次，再交码说没有在等的登录。
	_, err = f.Submit(context.Background(), "again")
	var pr Problem
	if !errors.As(err, &pr) || pr.Code() != CodeNoLogin {
		t.Fatalf("second Submit err = %v, want code %s", err, CodeNoLogin)
	}
}

func TestFlowSubmitFinishesOnce(t *testing.T) {
	var p loginProbe
	var f Flow
	_, err := f.Start(context.Background(), p.hooks(`printf "https://example.com/auth\n"; IFS= read -r code; [ "$code" = ok ]`),
		Timeouts{URLWait: 5 * time.Second, CodeWait: 5 * time.Second, Life: time.Minute})
	if err != nil {
		t.Fatalf("Start: %v", err)
	}
	res, err := f.Submit(context.Background(), "ok")
	if err != nil {
		t.Fatalf("Submit: %v", err)
	}
	if res["name"] != "acct-b-saved" {
		t.Fatalf("name = %q, want acct-b-saved", res["name"])
	}
	if p.finished.Load() != 1 || p.aborts.Load() != 0 || f.Active() {
		t.Fatalf("finished=%d aborts=%d active=%v", p.finished.Load(), p.aborts.Load(), f.Active())
	}
}

func TestFlowAbortsWhenLoginFailsOnItsOwn(t *testing.T) {
	var p loginProbe
	var f Flow
	_, err := f.Start(context.Background(), p.hooks(`printf "https://example.com/auth\n"; sleep 0.05; exit 1`),
		Timeouts{URLWait: 5 * time.Second, CodeWait: 5 * time.Second, Life: time.Minute})
	if err != nil {
		t.Fatalf("Start: %v", err)
	}
	waitUntil(t, "OnAbort 被调用", func() bool { return p.aborts.Load() == 1 })
	if p.finished.Load() != 0 {
		t.Fatalf("Finish called %d times, want 0", p.finished.Load())
	}
	_, err = f.Submit(context.Background(), "code")
	var pr Problem
	if !errors.As(err, &pr) || pr.Code() != CodeNoLogin {
		t.Fatalf("err = %v, want code %s", err, CodeNoLogin)
	}
}
