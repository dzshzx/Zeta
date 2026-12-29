package hostlink

import (
	"bytes"
	"context"
	"errors"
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
	fourthTried := make(chan struct{})
	reasonChanged := make(chan struct{})
	allowConnect := make(chan struct{})
	var connectedOnce atomic.Bool
	connectedReady := make(chan struct{})
	dropRemote := make(chan struct{})
	afterDropFailed := make(chan struct{})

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
				if n == 4 {
					select {
					case <-fourthTried:
					default:
						close(fourthTried)
					}
				}
				return nil, errors.New("connection refused")
			case n == 5:
				select {
				case <-reasonChanged:
				default:
					close(reasonChanged)
				}
				return nil, errors.New("network unreachable")
			}
			select {
			case <-allowConnect:
			default:
				return nil, errors.New("network unreachable")
			}
			if !connectedOnce.CompareAndSwap(false, true) {
				select {
				case <-afterDropFailed:
				default:
					close(afterDropFailed)
				}
				return nil, errors.New("network unreachable")
			}
			inR, inW := io.Pipe()
			outR, outW := io.Pipe()
			errR, errW := io.Pipe()
			go func() {
				_, _ = io.Copy(io.Discard, inR)
			}()
			go func() {
				_, _ = outW.Write([]byte(`{"type":"zeta_hello","protocol":11,"hostname":"box"}` + "\n"))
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
			select {
			case <-connectedReady:
			default:
				close(connectedReady)
			}
		},
	})
	defer func() { _ = srv.Close() }()

	select {
	case <-fourthTried:
	case <-time.After(3 * time.Second):
		t.Fatal("timed out waiting for repeated offline dials")
	}
	select {
	case <-reasonChanged:
	case <-time.After(3 * time.Second):
		t.Fatal("timed out waiting for reason-change dial")
	}

	close(allowConnect)
	select {
	case <-connectedReady:
	case <-time.After(3 * time.Second):
		t.Fatal("timed out waiting for connection recovery")
	}

	close(dropRemote)
	select {
	case <-afterDropFailed:
	case <-time.After(3 * time.Second):
		t.Fatal("timed out waiting for post-drop dial")
	}
	_ = srv.Close()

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
