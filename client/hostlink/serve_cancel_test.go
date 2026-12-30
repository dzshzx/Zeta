package hostlink

import (
	"context"
	"errors"
	"fmt"
	"io"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/dzshzx/Zeta/client/sshlink"
)

func TestServeCloseCancelsInFlightOpen(t *testing.T) {
	openEntered := make(chan struct{})
	ctxCanceled := make(chan struct{})

	s := StartServe(ServeOptions{
		Name: "cancel-test",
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

func TestKickRemoteWakesActiveServes(t *testing.T) {
	var remote1Opens, remote2Opens atomic.Int32
	mk := func(name string, counter *atomic.Int32) (*Serve, chan struct{}) {
		inBackoff := make(chan struct{}, 4)
		s := StartServe(ServeOptions{
			Name: "kick-" + name,
			Open: func(ctx context.Context) (*sshlink.Process, error) {
				n := counter.Add(1)
				if n == 1 {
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

	sR1, r1Backoff := mk("r-1", &remote1Opens)
	t.Cleanup(func() {
		_ = sR1.Close()
		<-sR1.loopDone
	})
	sR2, r2Backoff := mk("r-2", &remote2Opens)
	t.Cleanup(func() {
		_ = sR2.Close()
		<-sR2.loopDone
	})

	<-r1Backoff
	<-r2Backoff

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
}

type nopWriteCloser struct{ io.Writer }

func (nopWriteCloser) Close() error { return nil }

func fakeHelloThenEOF(t *testing.T) *sshlink.Process {
	t.Helper()
	outR := strings.NewReader(fmt.Sprintf(`{"type":"zeta_hello","protocol":%d,"hostname":"box"}`+"\n", Protocol))
	errR := strings.NewReader("")
	return sshlink.NewProcess(nopWriteCloser{io.Discard}, outR, errR, func() int { return 0 }, func() {})
}

func TestServeReportsCoreStartupErrorBeforeReady(t *testing.T) {
	p := fakeHelloThenEOF(t)
	p.Stdout = strings.NewReader("{\"type\":\"zeta_hello\",\"protocol\":0,\"error\":\"无法启动核心：路径过长\"}\n")
	connected := false
	if got, fatal := new(Serve).read(p, make(chan struct{}), &connected); connected || fatal || got != "无法启动核心：路径过长" {
		t.Fatalf("connected=%v fatal=%v problem=%s", connected, fatal, got)
	}
}
