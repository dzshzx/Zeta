package main

import (
	"context"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"syscall"
	"testing"
	"time"

	"github.com/dzshzx/Zeta/helper/internal/fsutil"
	"github.com/dzshzx/Zeta/helper/internal/harness"
	"github.com/dzshzx/Zeta/helper/internal/storage"
)

const storageOldAge = 72 * time.Hour

func TestSafeChildOnlyAcceptsTheExpectedLayer(t *testing.T) {
	root := t.TempDir()
	writeFile(t, root+"/file", "x")
	writeFile(t, root+"/dir/inner", "x")
	mustSymlink(t, root+"/dir", root+"/linkdir")
	mustSymlink(t, root, root+"-link")
	cases := []struct {
		root, name string
		dir, ok    bool
	}{
		{root, "file", false, true},
		{root, "dir", true, true},
		{root, "file", true, false},
		{root, "dir", false, false},
		{root, "linkdir", true, false},
		{root + "-link", "dir", true, false},
		{root, "..", true, false},
		{root, "dir/inner", false, false},
		{root, "", true, false},
		{root, "missing", false, false},
	}
	for _, c := range cases {
		if _, ok := fsutil.SafeChild(c.root, c.name, c.dir); ok != c.ok {
			t.Errorf("SafeChild(%s, %q, %v) = %v", filepath.Base(c.root), c.name, c.dir, ok)
		}
	}
}

func TestStorageTmpKeepsInUseRecentOrSpecial(t *testing.T) {
	e := testEnv(t)
	outside := t.TempDir()
	writeFile(t, outside+"/keep.txt", "keep")
	tmp := e.TmpDir
	uid := os.Getuid()

	writeFile(t, tmp+"/old.txt", "x")
	writeFile(t, tmp+"/old-dir/a/b.txt", "x")
	mustSymlink(t, outside, tmp+"/old-dir-with-link/escape")
	writeFile(t, tmp+"/old-dir-with-link/c.txt", "x")
	mustSymlink(t, outside, tmp+"/link-to-outside")
	writeFile(t, fmt.Sprintf("%s/tmux-%d/x", tmp, uid), "x")
	if err := os.MkdirAll(tmp+"/with-fifo", 0o755); err != nil {
		t.Fatal(err)
	}
	if err := syscall.Mkfifo(tmp+"/with-fifo/pipe", 0o600); err != nil {
		t.Fatal(err)
	}
	writeFile(t, tmp+"/busy/work.txt", "x")
	ageTree(t, tmp, storageOldAge)

	// 有进程把工作目录指在 busy 里：不删
	startWaitProc(t, e.Home+"/bin", "sleeper", tmp+"/busy", e.Home)
	writeFile(t, tmp+"/new.txt", "x")

	cleaned, _ := storage.CleanContext(context.Background(), e.StorageHostPaths(), harness.StorageProviders(), "tmp", nil)
	if cleaned.Removed != 3 || cleaned.Failed != 0 {
		t.Fatalf("clean tmp = %+v, want removed=3", cleaned)
	}
	for _, rel := range []string{"old.txt", "old-dir", "old-dir-with-link"} {
		if lexists(filepath.Join(tmp, rel)) {
			t.Errorf("%s should be removed", rel)
		}
	}
	for _, rel := range []string{"new.txt", fmt.Sprintf("tmux-%d/x", uid), "with-fifo/pipe", "busy/work.txt"} {
		if !lexists(filepath.Join(tmp, rel)) {
			t.Errorf("%s should be kept", rel)
		}
	}
	if st, err := os.Lstat(tmp + "/link-to-outside"); err != nil || st.Mode()&fs.ModeSymlink == 0 {
		t.Errorf("link-to-outside symlink should be kept")
	}
	if !lexists(outside + "/keep.txt") {
		t.Error("outside/keep.txt was touched")
	}
}

func TestStoragePackageCachesSkipRunningTool(t *testing.T) {
	e := testEnv(t)
	writeFile(t, e.Home+"/.npm/_cacache/content-v2/sha512/aa", "x")
	writeFile(t, e.Home+"/.npm/_logs/debug.log", "x")
	writeFile(t, e.Home+"/.npm/_npx/123/node_modules/server/index.js", "x")
	writeFile(t, e.Home+"/.cache/pip/http-v2/a/b", "x")
	writeFile(t, e.Home+"/.cache/pip/wheels/c.whl", "x")
	ageTree(t, e.Home, storageOldAge)

	if c, _ := storage.CleanContext(context.Background(), e.StorageHostPaths(), harness.StorageProviders(), "pip", nil); c.Removed != 2 {
		t.Fatalf("pip clean = %+v", c)
	}
	if lexists(e.Home + "/.cache/pip/http-v2") {
		t.Error("pip cache not removed")
	}

	// 同 HOME 刚启动的 npm 整类不清
	_, stopNpm := startWaitProc(t, e.Home+"/bin", "npm", "", e.Home)
	busy, _ := storage.CleanContext(context.Background(), e.StorageHostPaths(), harness.StorageProviders(), "npm", nil)
	if busy.Busy == nil || *busy.Busy != "npm" {
		t.Fatalf("expected busy=npm, got %+v", busy)
	}
	if !lexists(e.Home + "/.npm/_cacache/content-v2/sha512/aa") {
		t.Error("npm cache deleted while busy")
	}
	stopNpm()

	// 别的 HOME 下刚启动的 npm 用的不是这份缓存，不拦着
	otherHome := t.TempDir()
	startWaitProc(t, e.Home+"/bin", "npm", "", otherHome)
	if c, _ := storage.CleanContext(context.Background(), e.StorageHostPaths(), harness.StorageProviders(), "npm", nil); c.Removed != 2 {
		t.Fatalf("npm clean = %+v", c)
	}
	if !lexists(e.Home + "/.npm/_npx/123/node_modules/server/index.js") {
		t.Error("_npx should not be removed")
	}
}

func ageTree(t *testing.T, root string, ago time.Duration) {
	t.Helper()
	when := time.Now().Add(-ago)
	var dirs []string
	err := filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.Type()&fs.ModeSymlink != 0 {
			return exec.Command("touch", "-h", "-d", fmt.Sprintf("@%d", when.Unix()), p).Run()
		}
		if d.IsDir() {
			dirs = append(dirs, p)
			return nil
		}
		return os.Chtimes(p, when, when)
	})
	if err != nil {
		t.Fatal(err)
	}
	for i := len(dirs) - 1; i >= 0; i-- {
		if err := os.Chtimes(dirs[i], when, when); err != nil {
			t.Fatal(err)
		}
	}
}

func mustSymlink(t *testing.T, target, link string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(link), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(target, link); err != nil {
		t.Fatal(err)
	}
}

func startWaitProc(t *testing.T, binDir, name, cwd, home string) (int, func()) {
	t.Helper()
	if err := os.MkdirAll(binDir, 0o755); err != nil {
		t.Fatal(err)
	}
	bin := filepath.Join(binDir, name)
	if err := os.WriteFile(bin, []byte("#!/bin/sh\nsleep 60\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(bin)
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	if cwd != "" {
		cmd.Dir = cwd
	}
	cmd.Env = []string{"HOME=" + home, "PATH=/usr/bin:/bin"}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	stopped := false
	stop := func() {
		if stopped {
			return
		}
		stopped = true
		_ = syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
		_ = cmd.Wait()
	}
	t.Cleanup(stop)
	return cmd.Process.Pid, stop
}
