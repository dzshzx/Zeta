package fsutil

import (
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/dzshzx/Zeta/helper/filelock"
)

func TestWithFileLockSharesMutexWithPublicFilelock(t *testing.T) {
	lockPath := filepath.Join(t.TempDir(), "shared.lock")
	const workers = 8
	const loops = 15
	var active atomic.Int32
	var maxActive atomic.Int32
	var total int
	var wg sync.WaitGroup

	for i := range workers {
		wg.Add(1)
		usePublic := i%2 == 1
		go func() {
			defer wg.Done()
			lockFn := WithFileLock
			if usePublic {
				lockFn = filelock.WithFileLock
			}
			for range loops {
				if err := lockFn(lockPath, func() error {
					cur := active.Add(1)
					for {
						prev := maxActive.Load()
						if cur <= prev || maxActive.CompareAndSwap(prev, cur) {
							break
						}
					}
					total++
					active.Add(-1)
					return nil
				}); err != nil {
					t.Errorf("lockFn(%q): %v", lockPath, err)
					return
				}
			}
		}()
	}
	wg.Wait()

	if maxActive.Load() != 1 {
		t.Fatalf("并发进入临界区个数 = %d, want 1", maxActive.Load())
	}
	if total != workers*loops {
		t.Fatalf("total = %d, want %d", total, workers*loops)
	}
}
