package fsutil

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
)

const fileLockChildEnv = "ZETA_FSUTIL_TEST_LOCK_CHILD"

func TestMain(m *testing.M) {
	if lockPath := os.Getenv(fileLockChildEnv); lockPath != "" {
		targetPath := os.Getenv("ZETA_FSUTIL_TEST_TARGET")
		iters, _ := strconv.Atoi(os.Getenv("ZETA_FSUTIL_TEST_ITERS"))
		for range iters {
			if err := WithFileLock(lockPath, func() error {
				raw, err := os.ReadFile(targetPath)
				if err != nil && !os.IsNotExist(err) {
					return err
				}
				n := 0
				if s := strings.TrimSpace(string(raw)); s != "" {
					n, err = strconv.Atoi(s)
					if err != nil {
						return err
					}
				}
				return os.WriteFile(targetPath, []byte(strconv.Itoa(n+1)), 0o600)
			}); err != nil {
				os.Exit(2)
			}
		}
		os.Exit(0)
	}
	os.Exit(m.Run())
}

func TestWithFileLockSerializesGoroutinesAndCleansEntries(t *testing.T) {
	dir := t.TempDir()
	lockPath := filepath.Join(dir, "state", "settings.lock")
	realDir := filepath.Join(dir, "real")
	if err := os.MkdirAll(realDir, 0o755); err != nil {
		t.Fatal(err)
	}
	linkLock := filepath.Join(dir, "link.lock")
	if err := os.Symlink(lockPath, linkLock); err != nil {
		t.Fatal(err)
	}

	const workers = 12
	const loops = 15
	var active atomic.Int32
	var maxActive atomic.Int32
	var total int
	var wg sync.WaitGroup

	for i := range workers {
		wg.Add(1)
		p := lockPath
		if i%2 == 1 {
			p = linkLock
		}
		go func(lp string) {
			defer wg.Done()
			for range loops {
				if err := WithFileLock(lp, func() error {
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
					t.Errorf("WithFileLock(%q): %v", lp, err)
					return
				}
			}
		}(p)
	}
	wg.Wait()

	if maxActive.Load() != 1 {
		t.Fatalf("并发进入临界区个数 = %d, want 1", maxActive.Load())
	}
	if total != workers*loops {
		t.Fatalf("total = %d, want %d", total, workers*loops)
	}
	if _, err := os.Stat(lockPath); err != nil {
		t.Fatalf("lockPath 应存在：%v", err)
	}

	key := RealPath(lockPath)
	fileLocks.mu.Lock()
	_, leftover := fileLocks.m[key]
	fileLocks.mu.Unlock()
	if leftover {
		t.Fatalf("锁释放后仍残留条目：%q", key)
	}
}

func TestWithFileLockSerializesAcrossProcesses(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("windows build uses in-process lock only")
	}
	dir := t.TempDir()
	lockPath := filepath.Join(dir, "shared.lock")
	targetPath := filepath.Join(dir, "counter.txt")

	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}

	const procs = 4
	const iters = 20
	cmds := make([]*exec.Cmd, procs)
	for i := range procs {
		cmd := exec.Command(exe, "-test.run=^$")
		cmd.Env = append(os.Environ(),
			fileLockChildEnv+"="+lockPath,
			"ZETA_FSUTIL_TEST_TARGET="+targetPath,
			"ZETA_FSUTIL_TEST_ITERS="+strconv.Itoa(iters),
		)
		if err := cmd.Start(); err != nil {
			t.Fatalf("start child %d: %v", i, err)
		}
		cmds[i] = cmd
	}
	for i, cmd := range cmds {
		if err := cmd.Wait(); err != nil {
			t.Fatalf("child %d failed: %v", i, err)
		}
	}

	raw, err := os.ReadFile(targetPath)
	if err != nil {
		t.Fatal(err)
	}
	got, err := strconv.Atoi(strings.TrimSpace(string(raw)))
	if err != nil {
		t.Fatal(err)
	}
	if got != procs*iters {
		t.Fatalf("跨进程累加结果 = %d, want %d", got, procs*iters)
	}
}
