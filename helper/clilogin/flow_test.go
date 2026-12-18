package clilogin

import (
	"context"
	"errors"
	"io"
	"os/exec"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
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
		Life:     time.Minute,
	})
	if err != nil {
		t.Fatalf("Start: %v", err)
	}
	f.mu.Lock()
	run := f.cur
	f.mu.Unlock()
	start := make(chan struct{})
	var wg sync.WaitGroup
	for range 4 {
		wg.Go(func() { <-start; f.Cancel() })
	}
	wg.Go(func() { <-start; f.stop(run) })
	close(start)
	wg.Wait()
	if got := aborts.Load(); got != 1 {
		t.Fatalf("OnAbort called %d times, want 1", got)
	}
	if f.Active() {
		t.Fatal("flow should not be active after cancel")
	}
}

func TestFlowLifeEndsAbandonedLogin(t *testing.T) {
	var aborts atomic.Int32
	var f Flow
	defer f.Cancel()
	if _, err := f.Start(context.Background(), Hooks{
		Prepare: func(context.Context) (string, error) { return "acct-b", nil },
		Command: func() *exec.Cmd {
			return exec.Command("bash", "-c", `printf "https://example.com/auth\n> "; IFS= read -r _`)
		},
		OnAbort: func() { aborts.Add(1) },
	}, Timeouts{URLWait: 10 * time.Second, Life: 10 * time.Millisecond}); err != nil {
		t.Fatalf("Start: %v", err)
	}
	run := f.last
	awaitLogin(t, run.settled)
	if f.Active() || aborts.Load() != 1 {
		t.Fatalf("过了 Life：还在等 %v，中止了 %d 次", f.Active(), aborts.Load())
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

func awaitLogin(t *testing.T, done <-chan struct{}) {
	t.Helper()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("登录未到达预期阶段")
	}
}

func TestWaitURLPrefersURLOverExitAndTimeout(t *testing.T) {
	const url = "https://example.com/auth"
	for _, exit := range []bool{false, true} {
		run := &loginRun{url: make(chan string, 1), done: make(chan struct{})}
		run.url <- url
		if exit {
			close(run.url)
			close(run.done)
		}
		if u, err := run.urlAtDeadline(); err != nil || u != url {
			t.Fatalf("退出=%v，网址=%q，错误=%v", exit, u, err)
		}
	}
}

func TestWaitURLCancelsBeforeDeadline(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ctx, cancel := context.WithCancel(t.Context())
		run := &loginRun{url: make(chan string), done: make(chan struct{}), timeouts: Timeouts{URLWait: time.Minute}}
		defer close(run.url)
		result := make(chan error, 1)
		go func() { _, err := run.waitURL(ctx); result <- err }()
		synctest.Wait()
		cancel()
		synctest.Wait()
		select {
		case <-result:
			t.Error("取消没有等待子进程退出")
		default:
		}
		close(run.done)
		synctest.Wait()
		select {
		case err := <-result:
			if !errors.Is(err, context.Canceled) {
				t.Fatalf("取消后错误 %v", err)
			}
		default:
			t.Error("取消后仍在等网址")
		}
	})
}

func TestURLTimeoutJoinsReaders(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r, w := io.Pipe()
		defer w.Close()
		run := &loginRun{url: make(chan string, 1), done: make(chan struct{}), output: [2]io.ReadCloser{r, nil}, timeouts: Timeouts{URLWait: time.Minute}}
		release := make(chan struct{})
		go func() { _, _ = io.Copy(io.Discard, r); <-release; close(run.done) }()
		result := make(chan error, 1)
		go func() { _, err := run.waitURL(t.Context()); result <- err }()
		time.Sleep(time.Minute)
		synctest.Wait()
		select {
		case <-result:
			t.Error("未等读取协程退出就返回了超时")
		default:
		}
		if _, err := w.Write([]byte("x")); err != io.ErrClosedPipe {
			t.Error("超时后仍有读取协程在等输出")
		}
		close(release)
		synctest.Wait()
		select {
		case err := <-result:
			if err == nil {
				t.Error("未报告网址超时")
			}
		default:
			t.Fatal("读取已结束，仍未返回超时")
		}
	})
}

func TestLoginURLBeforeExit(t *testing.T) {
	for _, script := range []string{`printf "https://example.com/auth\n"`, "exit 1"} {
		var p loginProbe
		r, err := startRun("test", p.hooks(script), Timeouts{}.withDefaults())
		if err != nil {
			t.Fatal(err)
		}
		awaitLogin(t, r.done)
		if script != "exit 1" {
			select {
			case u := <-r.url:
				if u != "https://example.com/auth" {
					t.Fatalf("网址 %q", u)
				}
			default:
				t.Fatal("缺少网址")
			}
		}
		select {
		case _, ok := <-r.url:
			if ok {
				t.Fatal("多余的网址")
			}
		default:
			t.Fatal("退出后没有关闭网址通道")
		}
	}
}

// 浏览器把回调直接送到本机登录进程时，进程自己完成登录退出，用户不会贴回授权码：这时也要保存新账号。
func TestFlowFinishesWhenLoginExitsOnItsOwn(t *testing.T) {
	var p loginProbe
	var f Flow
	_, err := f.Start(context.Background(), p.hooks(`printf "https://example.com/auth\n"`),
		Timeouts{URLWait: 5 * time.Second, CodeWait: 5 * time.Second, Life: time.Minute})
	if err != nil {
		t.Fatalf("Start: %v", err)
	}
	awaitLogin(t, f.last.settled)
	if got := p.name.Load(); got != "acct-b" {
		t.Fatalf("Finish name = %v, want acct-b", got)
	}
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
	_, err := f.Start(context.Background(), p.hooks(`printf "https://example.com/auth\n"; exit 1`),
		Timeouts{URLWait: 5 * time.Second, CodeWait: 5 * time.Second, Life: time.Minute})
	if err != nil {
		t.Fatalf("Start: %v", err)
	}
	awaitLogin(t, f.last.settled)
	if p.finished.Load() != 0 {
		t.Fatalf("Finish called %d times, want 0", p.finished.Load())
	}
	_, err = f.Submit(context.Background(), "code")
	var pr Problem
	if err == nil || errors.As(err, &pr) {
		t.Fatalf("err = %v, want 登录失败 without code", err)
	}
	_, err = f.Submit(context.Background(), "code")
	if !errors.As(err, &pr) || pr.Code() != CodeNoLogin {
		t.Fatalf("second err = %v, want code %s", err, CodeNoLogin)
	}
}

func TestFlowSubmitWaitsForSlowFinishAfterComplaint(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		run := &loginRun{
			timeouts:   Timeouts{}.withDefaults(),
			complaints: make(chan string, 1),
			done:       make(chan struct{}),
			settled:    make(chan struct{}),
		}
		run.complaints <- "warning: something"
		var f Flow
		var res map[string]string
		var err error
		answered := false
		go func() { res, err = f.waitResult(t.Context(), run); answered = true }()
		synctest.Wait()
		close(run.done)
		time.Sleep(10 * run.timeouts.ComplaintSettle)
		synctest.Wait()
		if answered {
			t.Fatalf("还在保存就答了：%v %v", res, err)
		}
		run.saved = "acct-b-saved"
		close(run.settled)
		synctest.Wait()
		if !answered || err != nil || res["name"] != "acct-b-saved" {
			t.Fatalf("answered=%v name=%q err=%v, want acct-b-saved", answered, res["name"], err)
		}
	})
}

func TestFlowLastResultKeepsFinishError(t *testing.T) {
	var p loginProbe
	var f Flow
	saveErr := errors.New("存档失败")
	hooks := p.hooks(`printf "https://example.com/auth\n"`)
	hooks.Finish = func(context.Context, string) (string, error) { return "", saveErr }
	_, err := f.Start(context.Background(), hooks,
		Timeouts{URLWait: 5 * time.Second, CodeWait: 5 * time.Second, Life: time.Minute})
	if err != nil {
		t.Fatalf("Start: %v", err)
	}
	awaitLogin(t, f.last.settled)
	if _, err := f.Submit(context.Background(), "late"); !errors.Is(err, saveErr) {
		t.Fatalf("err = %v, want %v", err, saveErr)
	}
}

func TestFlowStartWaitsForPreviousFinish(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		release := make(chan struct{})
		f := Flow{last: &loginRun{settled: release}}
		prepared := false
		stop := errors.New("准备完成")
		var err error
		go func() {
			_, err = f.Start(t.Context(), Hooks{Prepare: func(context.Context) (string, error) { prepared = true; return "", stop }}, Timeouts{})
		}()
		synctest.Wait()
		if prepared {
			t.Error("上一个登录还在保存时就 Prepare 了")
		}
		close(release)
		synctest.Wait()
		if !prepared || !errors.Is(err, stop) {
			t.Fatalf("收尾后未继续准备：%v", err)
		}
	})
}

func TestFlowOnAbortedAfterOnAbort(t *testing.T) {
	var p loginProbe
	var f Flow
	var aborted atomic.Int32
	var afterRestore atomic.Bool
	f.OnAborted(func() {
		afterRestore.Store(p.aborts.Load() == 1)
		aborted.Add(1)
	})
	if _, err := f.Start(context.Background(), p.hooks(`printf "https://example.com/auth\n"; exit 3`), Timeouts{URLWait: 5 * time.Second, Life: time.Minute}); err != nil {
		t.Fatalf("Start: %v", err)
	}
	awaitLogin(t, f.last.settled)
	f.Cancel()
	if !afterRestore.Load() {
		t.Fatal("OnAborted 在 OnAbort 之前调了")
	}
	if got := aborted.Load(); got != 1 {
		t.Fatalf("OnAborted 调了 %d 次，want 1", got)
	}
}

func TestFlowExclusiveWaitsForStart(t *testing.T) {
	var p loginProbe
	var f Flow
	prepared := make(chan struct{})
	hooks := p.hooks(`printf "https://example.com/auth\n"; IFS= read -r _`)
	release := make(chan struct{})
	hooks.Prepare = func(context.Context) (string, error) { close(prepared); <-release; return "acct-b", nil }
	started := make(chan error, 1)
	go func() {
		_, err := f.Start(context.Background(), hooks, Timeouts{URLWait: 5 * time.Second, Life: time.Minute})
		started <- err
	}()
	awaitLogin(t, prepared)
	// 互斥锁等待不能用 synctest.Wait 判静止。在两个临界区内各核实同一把锁。
	checkLocked := func() {
		if f.starting.TryLock() {
			f.starting.Unlock()
			t.Error("登录操作未持有串行锁")
		}
	}
	checkLocked()
	close(release)
	var abortsSeen int32 = -1
	f.Exclusive(func() { checkLocked(); abortsSeen = p.aborts.Load() })
	if err := <-started; err != nil {
		t.Fatalf("Start: %v", err)
	}
	if abortsSeen != 1 {
		t.Fatalf("fn 跑时中止了 %d 次，want 1（先等开始登录拿到网址再结束它）", abortsSeen)
	}
	if f.Active() {
		t.Fatal("Exclusive 之后不该还有在等的登录")
	}
}

func TestFlowStopDoesNotWaitForFinish(t *testing.T) {
	var f Flow
	release := make(chan struct{})
	defer close(release)
	finishing := make(chan struct{})
	_, err := f.Start(context.Background(), Hooks{
		Prepare: func(context.Context) (string, error) { return "acct-b", nil },
		Command: func() *exec.Cmd { return exec.Command("bash", "-c", `printf "https://example.com/auth\n"`) },
		Finish: func(context.Context, string) (string, error) {
			close(finishing)
			<-release
			return "acct-b", nil
		},
	}, Timeouts{URLWait: 5 * time.Second, Life: time.Minute})
	if err != nil {
		t.Fatalf("Start: %v", err)
	}
	awaitLogin(t, finishing)
	stopped := make(chan struct{})
	go func() { f.Stop(); close(stopped) }()
	select {
	case <-stopped:
	case <-time.After(2 * time.Second):
		t.Fatal("Stop 在等上一个登录保存完")
	}
}

func TestFlowStartSkipsPrepareAfterDeadline(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		release := make(chan struct{})
		f := Flow{last: &loginRun{settled: release}}
		ctx, cancel := context.WithTimeout(t.Context(), time.Second)
		defer cancel()
		go func() { <-ctx.Done(); close(release) }()
		_, err := f.Start(ctx, Hooks{Prepare: func(context.Context) (string, error) { t.Fatal("请求超时后仍 Prepare 了"); return "", nil }}, Timeouts{})
		if !errors.Is(err, context.DeadlineExceeded) {
			t.Fatalf("err = %v, want DeadlineExceeded", err)
		}
	})
}

func TestFlowResultAnsweredOnce(t *testing.T) {
	var p loginProbe
	var f Flow
	_, err := f.Start(context.Background(), p.hooks(`printf "https://example.com/auth\n"; IFS= read -r code; [ "$code" = ok ]`),
		Timeouts{URLWait: 5 * time.Second, CodeWait: 5 * time.Second, Life: time.Minute})
	if err != nil {
		t.Fatalf("Start: %v", err)
	}
	results := make(chan error, 2)
	for range 2 {
		go func() {
			_, err := f.Submit(context.Background(), "ok")
			results <- err
		}()
	}
	var ok, noLogin int
	for range 2 {
		err := <-results
		var pr Problem
		switch {
		case err == nil:
			ok++
		case errors.As(err, &pr) && pr.Code() == CodeNoLogin:
			noLogin++
		default:
			t.Fatalf("unexpected err: %v", err)
		}
	}
	if ok != 1 || noLogin != 1 {
		t.Fatalf("ok=%d noLogin=%d, want 1 and 1", ok, noLogin)
	}
}

func TestFlowConcurrentStartsSerialize(t *testing.T) {
	var aborts, prepares atomic.Int32
	var f Flow
	defer f.Cancel()
	hooks := Hooks{
		Prepare: func(context.Context) (string, error) { prepares.Add(1); return "acct-b", nil },
		Command: func() *exec.Cmd {
			return exec.Command("bash", "-c", `printf "https://example.com/auth\n"; IFS= read -r _`)
		},
		OnAbort: func() { aborts.Add(1) },
	}
	var wg sync.WaitGroup
	for range 2 {
		wg.Go(func() {
			if _, err := f.Start(context.Background(), hooks, Timeouts{URLWait: 5 * time.Second, Life: time.Minute}); err != nil {
				t.Errorf("Start: %v", err)
			}
		})
	}
	wg.Wait()
	if prepares.Load() != 2 || aborts.Load() != 1 || !f.Active() {
		t.Fatalf("prepares=%d aborts=%d active=%v, want 2, 1, true", prepares.Load(), aborts.Load(), f.Active())
	}
}

func TestFlowOnSavedReportsStartID(t *testing.T) {
	var f Flow
	got := make(chan Saved, 4)
	f.OnSaved(func(s Saved) { got <- s })
	if s := f.LastSaved(); s.ID != "" {
		t.Fatalf("LastSaved before any login = %+v", s)
	}

	var failed loginProbe
	if _, err := f.Start(context.Background(), failed.hooks(`printf "https://example.com/auth\n"; exit 1`),
		Timeouts{URLWait: 5 * time.Second, Life: time.Minute}); err != nil {
		t.Fatalf("Start: %v", err)
	}
	awaitLogin(t, f.last.settled)

	var p loginProbe
	res, err := f.Start(WithBefore(context.Background(), func() string { return "acct-a" }), p.hooks(`printf "https://example.com/auth\n"`),
		Timeouts{URLWait: 5 * time.Second, Life: time.Minute})
	if err != nil {
		t.Fatalf("Start: %v", err)
	}
	id := res["id"]
	if id == "" || !strings.Contains(id, "-") {
		t.Fatalf("id = %q, want <随机段>-<序号>", id)
	}
	select {
	case s := <-got:
		if s != (Saved{ID: id, Name: "acct-b-saved", Before: "acct-a"}) {
			t.Fatalf("OnSaved = %+v", s)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("等不到 OnSaved")
	}
	if s := f.LastSaved(); s.ID != id || s.Name != "acct-b-saved" {
		t.Fatalf("LastSaved = %+v", s)
	}
	if len(got) != 0 {
		t.Fatalf("OnSaved 多调了 %d 次", len(got))
	}
}

func TestFlowRecord(t *testing.T) {
	var f Flow
	var got []Saved
	f.OnSaved(func(s Saved) { got = append(got, s) })
	f.Record("", "acct-a")
	f.Record("acct-k", "acct-a")
	if len(got) != 1 || got[0].Name != "acct-k" || got[0].Before != "acct-a" || got[0].ID == "" {
		t.Fatalf("OnSaved = %+v", got)
	}
	if f.LastSaved() != got[0] {
		t.Fatalf("LastSaved = %+v", f.LastSaved())
	}
	f.Record("acct-l", "acct-k")
	if len(got) != 2 || got[1].ID == got[0].ID {
		t.Fatalf("两次的编号应不同：%+v", got)
	}
}

func TestFlowBeforeReadAfterPreviousRestored(t *testing.T) {
	var f Flow
	var mu sync.Mutex
	current := ""
	read := func() string { mu.Lock(); defer mu.Unlock(); return current }
	got := make(chan Saved, 1)
	f.OnSaved(func(s Saved) { got <- s })
	first := Hooks{
		Prepare: func(context.Context) (string, error) { return "acct-b", nil },
		Command: func() *exec.Cmd {
			return exec.Command("bash", "-c", `printf "https://example.com/auth\n"; IFS= read -r _`)
		},
		OnAbort: func() { mu.Lock(); current = "acct-a"; mu.Unlock() },
	}
	if _, err := f.Start(WithBefore(context.Background(), read), first, Timeouts{URLWait: 5 * time.Second, Life: time.Minute}); err != nil {
		t.Fatalf("Start: %v", err)
	}
	var p loginProbe
	if _, err := f.Start(WithBefore(context.Background(), read), p.hooks(`printf "https://example.com/auth\n"`),
		Timeouts{URLWait: 5 * time.Second, Life: time.Minute}); err != nil {
		t.Fatalf("second Start: %v", err)
	}
	select {
	case s := <-got:
		if s.Before != "acct-a" {
			t.Fatalf("Before = %q, want acct-a", s.Before)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("等不到 OnSaved")
	}
}

func TestFlowStopDuringStartRestoresAccount(t *testing.T) {
	var f Flow
	var aborts atomic.Int32
	started := make(chan struct{})
	result := make(chan error, 1)
	go func() {
		_, err := f.Start(context.Background(), Hooks{
			Prepare: func(context.Context) (string, error) { return "acct-b", nil },
			Command: func() *exec.Cmd {
				close(started)
				return exec.Command("bash", "-c", `IFS= read -r _; printf "https://example.com/auth\n"`)
			},
			OnAbort: func() { aborts.Add(1) },
		}, Timeouts{URLWait: time.Minute})
		result <- err
	}()
	awaitLogin(t, started)
	f.Stop()
	if aborts.Load() != 1 || f.Active() {
		t.Fatalf("Stop 返回时应已恢复登录前的号：中止 %d 次，还在等 %v", aborts.Load(), f.Active())
	}
	select {
	case err := <-result:
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("Start = %v, want context.Canceled", err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("Start 没有返回")
	}
}
