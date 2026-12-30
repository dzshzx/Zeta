package hostlink

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"log"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/dzshzx/Zeta/client/sshlink"
)

type lockedBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *lockedBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *lockedBuffer) Lines() []string {
	b.mu.Lock()
	defer b.mu.Unlock()
	raw := strings.TrimSpace(b.buf.String())
	if raw == "" {
		return nil
	}
	return strings.Split(raw, "\n")
}

func TestServeLogsLifecycleAsInfoAndSuppressesRepeatedOfflineSpam(t *testing.T) {
	var logs lockedBuffer
	prevOut := log.Writer()
	prevFlags := log.Flags()
	log.SetFlags(0)
	log.SetOutput(&logs)
	t.Cleanup(func() {
		log.SetOutput(prevOut)
		log.SetFlags(prevFlags)
	})

	var dials atomic.Int32
	var sawConnected atomic.Bool
	fourthTried := make(chan struct{})
	reasonChanged := make(chan struct{})
	allowConnect := make(chan struct{})
	var connectedOnce atomic.Bool
	connectedReady := make(chan struct{})
	dropRemote := make(chan struct{})
	afterDropFailed := make(chan struct{})
	signal := func(ch chan struct{}) {
		select {
		case <-ch:
		default:
			close(ch)
		}
	}

	srv := StartServe(ServeOptions{
		Name:         "sessions:r-test",
		RetryInitial: true,
		Ping:         time.Hour,
		Backoff: func(int) time.Duration {
			return 2 * time.Millisecond
		},
		Open: func(context.Context) (*sshlink.Process, error) {
			n := dials.Add(1)
			switch {
			case n <= 4:
				return nil, errors.New("connection refused")
			case n == 5:
				return nil, errors.New("network unreachable")
			}
			select {
			case <-allowConnect:
			default:
				return nil, errors.New("network unreachable")
			}
			if !connectedOnce.CompareAndSwap(false, true) {
				return nil, errors.New("network unreachable")
			}
			inR, inW := io.Pipe()
			outR, outW := io.Pipe()
			errR, errW := io.Pipe()
			go func() {
				_, _ = io.Copy(io.Discard, inR)
			}()
			go func() {
				_, _ = fmt.Fprintf(outW, `{"type":"zeta_hello","protocol":%d,"hostname":"box"}`+"\n", Protocol)
				<-dropRemote
				_ = outW.Close()
				_ = errW.Close()
				_ = inR.Close()
			}()
			return sshlink.NewProcess(inW, outR, errR, func() int {
				<-dropRemote
				return 1
			}, func() {
				_ = inW.Close()
				_ = outW.Close()
				_ = errW.Close()
			}), nil
		},
		Hello: func(Hello) {
			sawConnected.Store(true)
			signal(connectedReady)
		},
		Problem: func(why string) {
			if why == "" {
				return
			}
			n := dials.Load()
			switch {
			case n >= 4 && why == "connection refused":
				signal(fourthTried)
			case !sawConnected.Load() && n >= 5 && why == "network unreachable":
				signal(reasonChanged)
			case sawConnected.Load() && why == "network unreachable":
				signal(afterDropFailed)
			}
		},
	})
	t.Cleanup(func() {
		_ = srv.Close()
		<-srv.loopDone
	})

	waitConnected(t, fourthTried, 3*time.Second, "timed out waiting for repeated offline dials")
	waitConnected(t, reasonChanged, 3*time.Second, "timed out waiting for reason-change dial")

	close(allowConnect)
	waitConnected(t, connectedReady, 3*time.Second, "timed out waiting for connection recovery")

	close(dropRemote)
	waitConnected(t, afterDropFailed, 3*time.Second, "timed out waiting for post-drop dial")
	_ = srv.Close()
	<-srv.loopDone

	lines := logs.Lines()
	countPrefix := func(sub string) int {
		n := 0
		for _, line := range lines {
			if strings.Contains(line, sub) {
				n++
			}
		}
		return n
	}

	if got := countPrefix("open failed"); got != 0 {
		t.Fatalf("expected redundant open failed log removed, got %d in:\n%s", got, strings.Join(lines, "\n"))
	}
	if got := countPrefix("host: serve[sessions:r-test] disconnected connected=false fatal=false why=connection refused"); got != 1 {
		t.Fatalf("repeated identical offline errors should log once, got %d in:\n%s", got, strings.Join(lines, "\n"))
	}
	if got := countPrefix("host: serve[sessions:r-test] disconnected connected=false fatal=false why=network unreachable"); got != 2 {
		t.Fatalf("expected reason change + post-drop failure to log once each (2 total), got %d in:\n%s", got, strings.Join(lines, "\n"))
	}
	if got := countPrefix("host: serve[sessions:r-test] disconnected connected=true"); got != 1 {
		t.Fatalf("expected live connection drop to log as warning once, got %d in:\n%s", got, strings.Join(lines, "\n"))
	}
	if got := countPrefix(`host info: serve[sessions:r-test] connected hostname="box"`); got != 1 {
		t.Fatalf("expected connected event logged as host info, got %d in:\n%s", got, strings.Join(lines, "\n"))
	}
	for _, line := range lines {
		if strings.HasPrefix(line, "host: ") && !strings.Contains(line, "disconnected") {
			t.Fatalf("unexpected host warning line (normal lifecycle must use host info): %q", line)
		}
	}
}
