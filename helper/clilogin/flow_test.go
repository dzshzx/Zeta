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
