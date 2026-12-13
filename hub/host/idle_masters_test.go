package host

import (
	"context"
	"errors"
	"io"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/dzshzx/Zeta/client/hostlink"
	"github.com/dzshzx/Zeta/client/sshlink"
)

func TestCloseIdleDebianMastersSilentWithoutKick(t *testing.T) {
	var mu sync.Mutex
	var closedTargets []string

	d := &Devices{
		Local: &hostlink.DebianEnv{},
		closeMastersFn: func(_ *hostlink.DebianEnv, targets []string) {
			mu.Lock()
			closedTargets = append(closedTargets, targets...)
			mu.Unlock()
		},
	}
	defer d.Close()

	d.trackDebianTarget("r-idle", "idle-box")
	d.trackDebianTarget("r-busy", "busy-box")

	var opens atomic.Int32
	inBackoff := make(chan struct{}, 4)
	s := hostlink.StartServe(hostlink.ServeOptions{
		Name:   "backoff-remote",
		HostID: "r-idle",
		Open: func(ctx context.Context) (*sshlink.Process, error) {
			if opens.Add(1) == 1 {
				return sshlink.NewProcess(
					nopWriteCloser{io.Discard},
					strings.NewReader(`{"type":"zeta_hello","protocol":3,"hostname":"box"}`+"\n"),
					strings.NewReader(""),
					func() int { return 0 },
					func() {},
				), nil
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
	defer s.Close()

	select {
	case <-inBackoff:
	case <-time.After(2 * time.Second):
		t.Fatal("Serve did not enter backoff after initial EOF")
	}

	d.CloseIdleDebianMasters([]string{"r-idle"})
	d.WaitCleanup()

	mu.Lock()
	got := slices.Clone(closedTargets)
	mu.Unlock()
	if !slices.Equal(got, []string{"idle-box"}) {
		t.Fatalf("CloseIdleDebianMasters expected [idle-box], got %v", got)
	}
	if opens.Load() != 1 {
		t.Fatalf("CloseIdleDebianMasters must not wake Serve, opens=%d", opens.Load())
	}

	hostlink.KickRemote()
	select {
	case <-inBackoff:
	case <-time.After(2 * time.Second):
		t.Fatal("KickRemote did not wake backoff Serve")
	}
	if opens.Load() != 2 {
		t.Fatalf("expected 2 opens after KickRemote, got %d", opens.Load())
	}
}

type nopWriteCloser struct{ io.Writer }

func (nopWriteCloser) Close() error { return nil }
