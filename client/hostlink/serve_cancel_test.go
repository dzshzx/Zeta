package hostlink

import (
	"context"
	"errors"
	"io"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/dzshzx/Zeta/client/sshlink"
)

// TestServeCloseCancelsInFlightOpen 验证 Serve.Close() 立即取消传递给 opts.Open(ctx) 的 context 并快速结束 loop。
func TestServeCloseCancelsInFlightOpen(t *testing.T) {
	openEntered := make(chan struct{})
	ctxCanceled := make(chan struct{})

	s := StartServe(ServeOptions{
		Name:   "cancel-test",
		HostID: "r-1",
		Open: func(ctx context.Context) (*sshlink.Process, error) {
			close(openEntered)
			<-ctx.Done()
			close(ctxCanceled)
			return nil, ctx.Err()
		},
	})

	<-openEntered
	_ = s.Close()

	select {
	case <-ctxCanceled:
	case <-time.After(2 * time.Second):
		t.Fatal("Serve.Close() did not cancel Open(ctx)")
	}
	select {
	case <-s.loopDone:
	case <-time.After(2 * time.Second):
		t.Fatal("Serve loop did not exit after Close()")
	}
}

// TestKickRemoteAndKickHostsExcludeLocal 验证 KickRemote 与 KickHosts 按主机作用域唤醒，不波及本机 local 或集合外主机。
func TestKickRemoteAndKickHostsExcludeLocal(t *testing.T) {
	var localOpens, remote1Opens, remote2Opens atomic.Int32
	mk := func(hostID string, counter *atomic.Int32) (*Serve, chan struct{}) {
		inBackoff := make(chan struct{}, 4)
		s := StartServe(ServeOptions{
			Name:   "kick-" + hostID,
			HostID: hostID,
			Open: func(ctx context.Context) (*sshlink.Process, error) {
				n := counter.Add(1)
				if n == 1 {
					// 首次成功后再断，使 Serve 进入重连退避循环
					return fakeHelloThenEOF(t), nil
				}
				return nil, errors.New("offline")
			},
			Backoff: func(int) time.Duration {
				select {
				case inBackoff <- struct{}{}:
				default:
				}
				return time.Hour
			},
		})
		return s, inBackoff
	}

	sLocal, localBackoff := mk(LocalBackendID, &localOpens)
	defer sLocal.Close()
	sR1, r1Backoff := mk("r-1", &remote1Opens)
	defer sR1.Close()
	sR2, r2Backoff := mk("r-2", &remote2Opens)
	defer sR2.Close()

	<-localBackoff
	<-r1Backoff
	<-r2Backoff

	// KickHosts 仅唤醒 r-1
	KickHosts(map[string]struct{}{"r-1": {}})
	select {
	case <-r1Backoff:
	case <-time.After(2 * time.Second):
		t.Fatal("KickHosts did not wake r-1")
	}
	if got := localOpens.Load(); got != 1 {
		t.Fatalf("KickHosts(r-1) must not wake local, opens=%d", got)
	}
	if got := remote2Opens.Load(); got != 1 {
		t.Fatalf("KickHosts(r-1) must not wake r-2, opens=%d", got)
	}

	// KickRemote 唤醒 r-1 与 r-2，但绝不唤醒 local
	KickRemote()
	select {
	case <-r1Backoff:
	case <-time.After(2 * time.Second):
		t.Fatal("KickRemote did not wake r-1")
	}
	select {
	case <-r2Backoff:
	case <-time.After(2 * time.Second):
		t.Fatal("KickRemote did not wake r-2")
	}
	if got := localOpens.Load(); got != 1 {
		t.Fatalf("KickRemote must not wake local, opens=%d", got)
	}
}

type nopWriteCloser struct{ io.Writer }

func (nopWriteCloser) Close() error { return nil }

func fakeHelloThenEOF(t *testing.T) *sshlink.Process {
	t.Helper()
	outR := strings.NewReader(`{"type":"zeta_hello","protocol":1,"hostname":"box"}` + "\n")
	errR := strings.NewReader("")
	return sshlink.NewProcess(nopWriteCloser{io.Discard}, outR, errR, func() int { return 0 }, func() {})
}
