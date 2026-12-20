package filelock

import (
	"context"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

const (
	fileLockChildEnv     = "ZETA_FILELOCK_TEST_CHILD"
	fileLockHoldChildEnv = "ZETA_FILELOCK_TEST_HOLD"
)

func TestMain(m *testing.M) {
	if lockPath := os.Getenv(fileLockHoldChildEnv); lockPath != "" {
		unlock, err := LockFile(lockPath)
		if err != nil {
			os.Exit(3)
		}
		_, _ = os.Stdout.WriteString("locked\n")
		_, _ = io.ReadAll(os.Stdin)
		unlock()
		os.Exit(0)
	}
	if lockPath := os.Getenv(fileLockChildEnv); lockPath != "" {
		targetPath := os.Getenv("ZETA_FILELOCK_TEST_TARGET")
		iters, _ := strconv.Atoi(os.Getenv("ZETA_FILELOCK_TEST_ITERS"))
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

func TestLockFileRejectsEmptyPath(t *testing.T) {
	if _, err := LockFile(""); !errors.Is(err, os.ErrInvalid) {
		t.Fatalf("LockFile(\"\") err = %v, want os.ErrInvalid", err)
	}
}

func TestResolveWritePathHandlesSymlinksAndLoops(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("symlink creation requires elevated privilege on windows")
	}
	dir := t.TempDir()
	target := filepath.Join(dir, "nested", "real.lock")
	link := filepath.Join(dir, "alias.lock")
	if err := os.Symlink(target, link); err != nil {
		t.Fatal(err)
	}
	got, err := ResolveWritePath(link)
	if err != nil {
		t.Fatalf("ResolveWritePath(link) err = %v", err)
	}
	want, err := ResolveWritePath(target)
	if err != nil {
		t.Fatalf("ResolveWritePath(target) err = %v", err)
	}
	if got != want {
		t.Fatalf("ResolveWritePath(link) = %q, want %q", got, want)
	}

	loopA := filepath.Join(dir, "loopA")
	loopB := filepath.Join(dir, "loopB")
	if err := os.Symlink(loopB, loopA); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(loopA, loopB); err != nil {
		t.Fatal(err)
	}
	if _, err := ResolveWritePath(loopA); err == nil {
		t.Fatal("ResolveWritePath(loopA) = nil, want error")
	}
	if _, err := ResolveWritePath(filepath.Join(loopA, "child.lock")); err == nil {
		t.Fatal("ResolveWritePath(loopA/child.lock) = nil, want error")
	}
}

func TestWithFileLockSerializesGoroutinesAndCleansEntries(t *testing.T) {
	dir := t.TempDir()
	lockPath := filepath.Join(dir, "state", "settings.lock")
	altPath := lockPath
	if runtime.GOOS != "windows" {
		linkDir := filepath.Join(dir, "link-state")
		if err := os.Symlink(filepath.Dir(lockPath), linkDir); err != nil {
			t.Fatal(err)
		}
		altPath = filepath.Join(linkDir, "settings.lock")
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
			p = altPath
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

	key, err := ResolveWritePath(lockPath)
	if err != nil {
		t.Fatal(err)
	}
	fileLocks.mu.Lock()
	_, leftover := fileLocks.m[key]
	fileLocks.mu.Unlock()
	if leftover {
		t.Fatalf("锁释放后仍残留条目：%q", key)
	}
}

func TestWithFileLockSerializesAcrossProcesses(t *testing.T) {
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
			"ZETA_FILELOCK_TEST_TARGET="+targetPath,
			"ZETA_FILELOCK_TEST_ITERS="+strconv.Itoa(iters),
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

func TestTryLockInProcessAndCleanup(t *testing.T) {
	if _, err := TryLock(""); !errors.Is(err, os.ErrInvalid) {
		t.Fatalf("TryLock(\"\") err = %v, want os.ErrInvalid", err)
	}

	dir := t.TempDir()
	lockPath := filepath.Join(dir, "try.lock")
	unlock, err := TryLock(lockPath)
	if err != nil {
		t.Fatalf("TryLock first: %v", err)
	}
	if _, err := TryLock(lockPath); !errors.Is(err, ErrBusy) {
		t.Fatalf("TryLock while held err = %v, want ErrBusy", err)
	}
	unlock()

	key, err := ResolveWritePath(lockPath)
	if err != nil {
		t.Fatal(err)
	}
	fileLocks.mu.Lock()
	_, leftover := fileLocks.m[key]
	fileLocks.mu.Unlock()
	if leftover {
		t.Fatalf("TryLock 释放后仍残留条目：%q", key)
	}

	unlock2, err := TryLock(lockPath)
	if err != nil {
		t.Fatalf("TryLock after unlock: %v", err)
	}
	unlock2()
}

func TestTryLockAcrossProcesses(t *testing.T) {
	dir := t.TempDir()
	lockPath := filepath.Join(dir, "cross.lock")

	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(exe, "-test.run=^$")
	cmd.Env = append(os.Environ(), fileLockHoldChildEnv+"="+lockPath)
	stdin, err := cmd.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	buf := make([]byte, len("locked\n"))
	if _, err := io.ReadFull(stdout, buf); err != nil {
		_ = stdin.Close()
		_ = cmd.Wait()
		t.Fatalf("read child ready: %v", err)
	}

	if _, err := TryLock(lockPath); !errors.Is(err, ErrBusy) {
		_ = stdin.Close()
		_ = cmd.Wait()
		t.Fatalf("TryLock while child holds lock err = %v, want ErrBusy", err)
	}

	if err := stdin.Close(); err != nil {
		t.Fatal(err)
	}
	if err := cmd.Wait(); err != nil {
		t.Fatalf("child failed: %v", err)
	}

	unlock, err := TryLock(lockPath)
	if err != nil {
		t.Fatalf("TryLock after child exit: %v", err)
	}
	unlock()
}

func TestWithFileLockContextAndTimeout(t *testing.T) {
	dir := t.TempDir()
	lockPath := filepath.Join(dir, "ctx.lock")

	unlock, err := TryLock(lockPath)
	if err != nil {
		t.Fatal(err)
	}

	ctx, cancel := context.WithCancel(context.Background())
	go func() {
		time.Sleep(25 * time.Millisecond)
		cancel()
	}()
	if err := WithFileLockContext(ctx, lockPath, func() error {
		t.Error("ctx 取消后不应进入临界区")
		return nil
	}); !errors.Is(err, context.Canceled) {
		unlock()
		t.Fatalf("WithFileLockContext err = %v, want context.Canceled", err)
	}

	if err := WithFileLockTimeout(lockPath, 30*time.Millisecond, func() error {
		t.Error("超时后不应进入临界区")
		return nil
	}); !errors.Is(err, context.DeadlineExceeded) {
		unlock()
		t.Fatalf("WithFileLockTimeout err = %v, want context.DeadlineExceeded", err)
	}

	unlock()

	ran := false
	if err := WithFileLockTimeout(lockPath, time.Second, func() error {
		ran = true
		return nil
	}); err != nil {
		t.Fatalf("WithFileLockTimeout after unlock: %v", err)
	}
	if !ran {
		t.Fatal("解锁后 WithFileLockTimeout 未执行回调")
	}
}

func startLockHoldChild(t *testing.T, lockPath string) (release func()) {
	t.Helper()
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(exe, "-test.run=^$")
	cmd.Env = append(os.Environ(), fileLockHoldChildEnv+"="+lockPath)
	stdin, err := cmd.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	buf := make([]byte, len("locked\n"))
	if _, err := io.ReadFull(stdout, buf); err != nil {
		_ = stdin.Close()
		_ = cmd.Wait()
		t.Fatalf("read child ready: %v", err)
	}
	var once sync.Once
	done := func() {
		once.Do(func() {
			_ = stdin.Close()
			if err := cmd.Wait(); err != nil {
				t.Errorf("lock holder child failed: %v", err)
			}
		})
	}
	t.Cleanup(done)
	return done
}

func TestWithFileLockContextAcrossProcesses(t *testing.T) {
	dir := t.TempDir()
	lockPath := filepath.Join(dir, "ctx-cross.lock")
	release := startLockHoldChild(t, lockPath)

	// 取消
	ctx, cancel := context.WithCancel(context.Background())
	go func() {
		time.Sleep(25 * time.Millisecond)
		cancel()
	}()
	if err := WithFileLockContext(ctx, lockPath, func() error {
		t.Error("跨进程持锁期间 ctx 取消不应进入临界区")
		return nil
	}); !errors.Is(err, context.Canceled) {
		t.Fatalf("跨进程取消 err = %v, want context.Canceled", err)
	}

	// 超时
	if err := WithFileLockTimeout(lockPath, 30*time.Millisecond, func() error {
		t.Error("跨进程持锁期间超时不应进入临界区")
		return nil
	}); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("跨进程超时 err = %v, want context.DeadlineExceeded", err)
	}

	// 释放后成功拿锁
	entered := make(chan struct{}, 1)
	done := make(chan error, 1)
	go func() {
		done <- WithFileLockTimeout(lockPath, 2*time.Second, func() error {
			entered <- struct{}{}
			return nil
		})
	}()
	time.Sleep(25 * time.Millisecond)
	release()
	if err := <-done; err != nil {
		t.Fatalf("子进程释放后 WithFileLockTimeout 失败: %v", err)
	}
	select {
	case <-entered:
	default:
		t.Fatal("子进程释放后未进入临界区")
	}
}

func TestLockFileContextOpenFailureCleansEntryAndMutex(t *testing.T) {
	dir := t.TempDir()
	dirAsLock := filepath.Join(dir, "is-a-dir.lock")
	if err := os.Mkdir(dirAsLock, 0o700); err != nil {
		t.Fatal(err)
	}
	key, err := ResolveWritePath(dirAsLock)
	if err != nil {
		t.Fatal(err)
	}

	// 不持额外引用：失败后 fileLocks.m 应彻底清除该键。
	if err := WithFileLockContext(context.Background(), dirAsLock, func() error {
		t.Error("lockPath 是目录时不应进入临界区")
		return nil
	}); err == nil {
		t.Fatal("lockPath 是目录时应返回错误")
	}
	fileLocks.mu.Lock()
	_, leftover := fileLocks.m[key]
	fileLocks.mu.Unlock()
	if leftover {
		t.Fatalf("OpenFile 失败后 fileLocks.m 仍残留条目: %q", key)
	}

	// 持有额外引用验证 entry.mu 已解锁。
	entry := acquireEntry(key)
	if err := WithFileLockContext(context.Background(), dirAsLock, func() error { return nil }); err == nil {
		entry.mu.Unlock()
		releaseEntryRef(key, entry)
		t.Fatal("lockPath 是目录时应返回错误")
	}
	if !entry.mu.TryLock() {
		releaseEntryRef(key, entry)
		t.Fatal("OpenFile 失败后 entry.mu 未解锁")
	}
	entry.mu.Unlock()
	releaseEntryRef(key, entry)
}

func TestWithFileLockContextUnlinkRecreateMutex(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("unlink while locked requires Unix")
	}
	dir := t.TempDir()
	lockPath := filepath.Join(dir, "recreate.lock")

	release1 := startLockHoldChild(t, lockPath)

	entered := make(chan struct{}, 1)
	done := make(chan error, 1)
	go func() {
		done <- WithFileLockTimeout(lockPath, 3*time.Second, func() error {
			entered <- struct{}{}
			return nil
		})
	}()
	// 等待至少一次 ErrBusy 退避循环发生
	time.Sleep(25 * time.Millisecond)

	// 先由第二个子进程在新文件上持锁，再原子 rename 覆盖 lockPath，
	// 消除 unlink 与子进程启动之间的空窗期，确保新 inode 始终处于被锁状态。
	newLockPath := filepath.Join(dir, "recreate-new.lock")
	release2 := startLockHoldChild(t, newLockPath)
	if err := os.Rename(newLockPath, lockPath); err != nil {
		t.Fatalf("rename newLockPath -> lockPath: %v", err)
	}

	// 释放第一个子进程；若父协程仍持旧 inode，则会违规与第二个子进程同时进入临界区
	release1()
	time.Sleep(90 * time.Millisecond)
	select {
	case <-entered:
		release2()
		t.Fatal("锁文件 unlink+recreate 后父协程误锁旧 inode，破坏互斥")
	default:
	}

	release2()
	if err := <-done; err != nil {
		t.Fatalf("第二个子进程释放后父协程未拿到锁: %v", err)
	}
	select {
	case <-entered:
	default:
		t.Fatal("第二个子进程释放后未进入临界区")
	}
}

func TestResolveWritePathPreservesBackslashOnUnix(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("backslash is a path separator on windows")
	}
	dir := t.TempDir()
	weird := filepath.Join(dir, `a\b.lock`)
	got, err := ResolveWritePath(weird)
	if err != nil {
		t.Fatalf("ResolveWritePath(%q): %v", weird, err)
	}
	if !strings.HasSuffix(got, `/a\b.lock`) {
		t.Fatalf("Unix 含反斜杠文件名不应被拆分: got %q, want suffix /a\\b.lock", got)
	}
}

func TestSymlinkParentDirLockWorks(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("symlink creation requires elevated privilege on windows")
	}
	dir := t.TempDir()
	realDir := filepath.Join(dir, "real-state")
	if err := os.MkdirAll(realDir, 0o700); err != nil {
		t.Fatal(err)
	}
	aliasDir := filepath.Join(dir, "alias-state")
	if err := os.Symlink(realDir, aliasDir); err != nil {
		t.Fatal(err)
	}
	realLock := filepath.Join(realDir, "app.lock")
	aliasLock := filepath.Join(aliasDir, "app.lock")

	unlock, err := LockFile(aliasLock)
	if err != nil {
		t.Fatalf("LockFile(aliasLock) err = %v", err)
	}
	if _, err := TryLock(realLock); !errors.Is(err, ErrBusy) {
		unlock()
		t.Fatalf("TryLock(realLock) while aliasLock held err = %v, want ErrBusy", err)
	}
	unlock()

	if err := WithFileLockContext(context.Background(), aliasLock, func() error { return nil }); err != nil {
		t.Fatalf("WithFileLockContext(aliasLock) err = %v", err)
	}

	// 符号链接父目录指向尚不存在的真实目录时，应创建真实目录并正常加锁。
	missingRealDir := filepath.Join(dir, "missing-real-state")
	missingAliasDir := filepath.Join(dir, "missing-alias-state")
	if err := os.Symlink(missingRealDir, missingAliasDir); err != nil {
		t.Fatal(err)
	}
	if err := WithFileLock(filepath.Join(missingAliasDir, "new.lock"), func() error { return nil }); err != nil {
		t.Fatalf("WithFileLock(missingAliasDir/new.lock) err = %v", err)
	}
	if _, err := os.Stat(filepath.Join(missingRealDir, "new.lock")); err != nil {
		t.Fatalf("真实父目录下的锁文件应已创建：%v", err)
	}

	key, err := prepareLockTarget(realLock)
	if err != nil {
		t.Fatal(err)
	}
	fileLocks.mu.Lock()
	_, leftover := fileLocks.m[key]
	fileLocks.mu.Unlock()
	if leftover {
		t.Fatalf("符号链接父目录锁释放后仍残留条目：%q", key)
	}
}

func TestLockRejectsSymlinkLockFileAndCleansState(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("O_NOFOLLOW symlink rejection is Unix-only")
	}
	dir := t.TempDir()
	existingTarget := filepath.Join(dir, "target.txt")
	if err := os.WriteFile(existingTarget, []byte("keep"), 0o600); err != nil {
		t.Fatal(err)
	}
	existingLink := filepath.Join(dir, "existing.lock")
	if err := os.Symlink(existingTarget, existingLink); err != nil {
		t.Fatal(err)
	}

	missingTargetDir := filepath.Join(dir, "missing-dir")
	danglingTarget := filepath.Join(missingTargetDir, "created.lock")
	danglingLink := filepath.Join(dir, "dangling.lock")
	if err := os.Symlink(danglingTarget, danglingLink); err != nil {
		t.Fatal(err)
	}

	realDir := filepath.Join(dir, "real-dir")
	if err := os.Mkdir(realDir, 0o700); err != nil {
		t.Fatal(err)
	}
	dirLink := filepath.Join(dir, "dir-link")
	if err := os.Symlink(realDir, dirLink); err != nil {
		t.Fatal(err)
	}

	apis := []struct {
		name string
		fn   func(string) error
	}{
		{"LockFile", func(p string) error {
			u, err := LockFile(p)
			if err == nil {
				u()
			}
			return err
		}},
		{"TryLock", func(p string) error {
			u, err := TryLock(p)
			if err == nil {
				u()
			}
			return err
		}},
		{"WithFileLock", func(p string) error {
			return WithFileLock(p, func() error { return nil })
		}},
		{"WithFileLockContext", func(p string) error {
			return WithFileLockContext(context.Background(), p, func() error { return nil })
		}},
	}

	for _, tc := range []struct {
		name string
		path string
	}{
		{"existing_target_symlink", existingLink},
		{"dangling_symlink", danglingLink},
		{"dir_symlink", dirLink},
	} {
		t.Run(tc.name, func(t *testing.T) {
			key, err := prepareLockTarget(tc.path)
			if err != nil {
				t.Fatalf("prepareLockTarget(%q) err = %v", tc.path, err)
			}
			for _, api := range apis {
				if err := api.fn(tc.path); !errors.Is(err, lockLoopErr) {
					t.Errorf("%s(%q) err = %v, want %v", api.name, tc.path, err, lockLoopErr)
				}
				fileLocks.mu.Lock()
				_, leftover := fileLocks.m[key]
				fileLocks.mu.Unlock()
				if leftover {
					t.Errorf("%s(%q) 失败后 fileLocks.m 仍残留条目：%q", api.name, tc.path, key)
				}

				entry := acquireEntry(key)
				if err := api.fn(tc.path); !errors.Is(err, lockLoopErr) {
					t.Errorf("%s(%q) with extra ref err = %v, want %v", api.name, tc.path, err, lockLoopErr)
				}
				if !entry.mu.TryLock() {
					releaseEntryRef(key, entry)
					t.Fatalf("%s(%q) 失败后 entry.mu 未解锁", api.name, tc.path)
				}
				entry.mu.Unlock()
				releaseEntryRef(key, entry)
			}
		})
	}

	if _, err := os.Lstat(danglingTarget); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("悬空符号链接目标不应被创建：err = %v", err)
	}
	if _, err := os.Lstat(missingTargetDir); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("悬空符号链接目标父目录不应被创建：err = %v", err)
	}
	if got, err := os.ReadFile(existingTarget); err != nil || string(got) != "keep" {
		t.Fatalf("已存在符号链接目标内容不应被改动：got=%q err=%v", got, err)
	}
}

func TestSymlinkParentWithDotDotResolvesBeforeClean(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("symlink creation requires elevated privilege on windows")
	}
	root := t.TempDir()
	dDir := filepath.Join(root, "d")
	otherDir := filepath.Join(root, "other")
	subDir := filepath.Join(otherDir, "sub")
	if err := os.MkdirAll(dDir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(subDir, 0o700); err != nil {
		t.Fatal(err)
	}
	linkPath := filepath.Join(dDir, "link")
	if err := os.Symlink(subDir, linkPath); err != nil {
		t.Fatal(err)
	}

	// 手工拼接保留 link/..，避免 filepath.Join 提前词法折叠。
	viaLink := linkPath + string(filepath.Separator) + ".." + string(filepath.Separator) + "app.lock"
	realLock := filepath.Join(otherDir, "app.lock")

	gotViaLink, err := prepareLockTarget(viaLink)
	if err != nil {
		t.Fatalf("prepareLockTarget(%q) err = %v", viaLink, err)
	}
	gotReal, err := prepareLockTarget(realLock)
	if err != nil {
		t.Fatalf("prepareLockTarget(%q) err = %v", realLock, err)
	}
	if gotViaLink != gotReal {
		t.Fatalf("符号链接后接 .. 应解析到同一锁文件: viaLink=%q real=%q", gotViaLink, gotReal)
	}

	// 正向互斥
	unlock, err := LockFile(viaLink)
	if err != nil {
		t.Fatalf("LockFile(%q) err = %v", viaLink, err)
	}
	if _, err := TryLock(realLock); !errors.Is(err, ErrBusy) {
		unlock()
		t.Fatalf("TryLock(%q) while %q held err = %v, want ErrBusy", realLock, viaLink, err)
	}
	unlock()

	// 反向互斥
	unlock2, err := LockFile(realLock)
	if err != nil {
		t.Fatalf("LockFile(%q) err = %v", realLock, err)
	}
	if _, err := TryLock(viaLink); !errors.Is(err, ErrBusy) {
		unlock2()
		t.Fatalf("TryLock(%q) while %q held err = %v, want ErrBusy", viaLink, realLock, err)
	}
	unlock2()

	// 相对路径形式也必须先解引符号链接再处理 ..
	t.Chdir(dDir)
	relViaLink := "link/../app.lock"
	gotRel, err := prepareLockTarget(relViaLink)
	if err != nil {
		t.Fatalf("prepareLockTarget(%q) err = %v", relViaLink, err)
	}
	if gotRel != gotReal {
		t.Fatalf("相对路径符号链接后接 .. 应解析到同一锁文件: rel=%q real=%q", gotRel, gotReal)
	}
	unlock3, err := LockFile(relViaLink)
	if err != nil {
		t.Fatalf("LockFile(%q) err = %v", relViaLink, err)
	}
	if _, err := TryLock(realLock); !errors.Is(err, ErrBusy) {
		unlock3()
		t.Fatalf("TryLock(%q) while %q held err = %v, want ErrBusy", realLock, relViaLink, err)
	}
	unlock3()

	fileLocks.mu.Lock()
	_, leftover := fileLocks.m[gotReal]
	fileLocks.mu.Unlock()
	if leftover {
		t.Fatalf("锁释放后 fileLocks.m 仍残留条目：%q", gotReal)
	}
}

func TestLockFileRejectsDirectoryBasenames(t *testing.T) {
	dir := t.TempDir()
	cases := []string{
		string(filepath.Separator),
		".",
		"..",
		dir + string(filepath.Separator) + ".",
		dir + string(filepath.Separator) + "..",
		dir + string(filepath.Separator) + "." + string(filepath.Separator),
		dir + string(filepath.Separator) + ".." + string(filepath.Separator),
		dir + string(filepath.Separator),
		filepath.Join(dir, "sub") + string(filepath.Separator),
	}
	for _, p := range cases {
		if _, err := LockFile(p); !errors.Is(err, os.ErrInvalid) {
			t.Errorf("LockFile(%q) err = %v, want os.ErrInvalid", p, err)
		}
	}
}
