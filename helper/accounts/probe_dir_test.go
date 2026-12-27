package accounts

import (
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"testing"
)

func TestEnsureQuotaProbeDirNormalAndIdempotent(t *testing.T) {
	home := t.TempDir()
	want := filepath.Join(home, ".cache", "zeta-quota-probe")

	got := EnsureQuotaProbeDir(home + string(os.PathSeparator))
	if got != want {
		t.Fatalf("EnsureQuotaProbeDir(%q) = %q, want %q", home+"/", got, want)
	}
	info, err := os.Lstat(got)
	if err != nil {
		t.Fatalf("Lstat(%q): %v", got, err)
	}
	if !info.Mode().IsDir() || info.Mode().Perm() != 0o700 {
		t.Fatalf("mode = %v, want drwx------", info.Mode())
	}
	if entries, err := os.ReadDir(got); err != nil || len(entries) != 0 {
		t.Fatalf("probe dir should be empty: len=%d err=%v", len(entries), err)
	}
	// 不触碰 ~/.cache/zeta-quota 目录。
	if _, err := os.Stat(filepath.Join(home, ".cache", "zeta-quota")); !os.IsNotExist(err) {
		t.Fatalf("不应创建或污染 .cache/zeta-quota: err=%v", err)
	}

	// 已有过宽权限的目录应被收紧到 0700。
	if err := os.Chmod(got, 0o755); err != nil {
		t.Fatal(err)
	}
	if got2 := EnsureQuotaProbeDir(home); got2 != want {
		t.Fatalf("第二次调用 = %q, want %q", got2, want)
	}
	info, err = os.Lstat(got)
	if err != nil || info.Mode().Perm() != 0o700 {
		t.Fatalf("过宽权限未收紧为 0700: mode=%v err=%v", info.Mode(), err)
	}
}

func TestEnsureQuotaProbeDirConcurrent(t *testing.T) {
	home := t.TempDir()
	want := filepath.Join(home, ".cache", "zeta-quota-probe")

	const n = 16
	results := make([]string, n)
	var wg sync.WaitGroup
	wg.Add(n)
	for i := range n {
		go func(idx int) {
			defer wg.Done()
			results[idx] = EnsureQuotaProbeDir(home)
		}(i)
	}
	wg.Wait()

	for i, got := range results {
		if got != want {
			t.Fatalf("goroutine[%d] = %q, want %q", i, got, want)
		}
	}
	info, err := os.Lstat(want)
	if err != nil || !info.Mode().IsDir() || info.Mode().Perm() != 0o700 {
		t.Fatalf("并发创建后目录状态异常: info=%v err=%v", info, err)
	}
}

func TestEnsureQuotaProbeDirFallbackBoundaries(t *testing.T) {
	tmpRoot := t.TempDir()
	t.Setenv("TMPDIR", tmpRoot)
	wantFallback := filepath.Join(tmpRoot, fmt.Sprintf("zeta-quota-probe-%d", os.Getuid()))

	nonExistent := filepath.Join(t.TempDir(), "missing-home")
	for _, tc := range []struct {
		name string
		home string
	}{
		{"empty", ""},
		{"root", "/"},
		{"relative", "relative/home"},
		{"non_existent", nonExistent},
		{"temp_root", tmpRoot},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := EnsureQuotaProbeDir(tc.home)
			if got != wantFallback {
				t.Fatalf("EnsureQuotaProbeDir(%q) = %q, want %q", tc.home, got, wantFallback)
			}
			info, err := os.Lstat(got)
			if err != nil || !info.Mode().IsDir() || info.Mode().Perm() != 0o700 {
				t.Fatalf("回退目录状态异常: info=%v err=%v", info, err)
			}
		})
	}
	if _, err := os.Stat(nonExistent); !os.IsNotExist(err) {
		t.Fatalf("不应为不存在的 home 创建目录树: err=%v", err)
	}
	if _, err := os.Stat(filepath.Join(tmpRoot, ".cache")); !os.IsNotExist(err) {
		t.Fatalf("home==os.TempDir() 时不应在临时根下建 .cache: err=%v", err)
	}
}

func TestEnsureQuotaProbeDirRejectsSymlinkAndFile(t *testing.T) {
	tmpRoot := t.TempDir()
	t.Setenv("TMPDIR", tmpRoot)
	wantFallback := filepath.Join(tmpRoot, fmt.Sprintf("zeta-quota-probe-%d", os.Getuid()))

	t.Run("primary_symlink_falls_back", func(t *testing.T) {
		home := t.TempDir()
		target := t.TempDir()
		cacheDir := filepath.Join(home, ".cache")
		if err := os.MkdirAll(cacheDir, 0o700); err != nil {
			t.Fatal(err)
		}
		link := filepath.Join(cacheDir, "zeta-quota-probe")
		if err := os.Symlink(target, link); err != nil {
			t.Fatal(err)
		}
		if got := EnsureQuotaProbeDir(home); got != wantFallback {
			t.Fatalf("主路径为符号链接时应回退至 %q, got %q", wantFallback, got)
		}
	})

	t.Run("primary_regular_file_falls_back", func(t *testing.T) {
		home := t.TempDir()
		cacheDir := filepath.Join(home, ".cache")
		if err := os.MkdirAll(cacheDir, 0o700); err != nil {
			t.Fatal(err)
		}
		file := filepath.Join(cacheDir, "zeta-quota-probe")
		if err := os.WriteFile(file, []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
		if got := EnsureQuotaProbeDir(home); got != wantFallback {
			t.Fatalf("主路径为普通文件时应回退至 %q, got %q", wantFallback, got)
		}
	})

	t.Run("primary_and_fallback_blocked_falls_back_to_tempdir", func(t *testing.T) {
		blockedTmp := t.TempDir()
		t.Setenv("TMPDIR", blockedTmp)
		fallbackPath := filepath.Join(blockedTmp, fmt.Sprintf("zeta-quota-probe-%d", os.Getuid()))
		if err := os.Symlink(t.TempDir(), fallbackPath); err != nil {
			t.Fatal(err)
		}
		if got := EnsureQuotaProbeDir(""); got != blockedTmp {
			t.Fatalf("主路径与回退路径均不可用时应回退到 os.TempDir()=%q, got %q", blockedTmp, got)
		}
	})

	t.Run("readonly_home_falls_back", func(t *testing.T) {
		if os.Geteuid() == 0 {
			t.Skip("root ignores directory permissions")
		}
		roHome := t.TempDir()
		if err := os.Chmod(roHome, 0o500); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = os.Chmod(roHome, 0o700) })
		if got := EnsureQuotaProbeDir(roHome); got != wantFallback {
			t.Fatalf("只读 home 应回退至 %q, got %q", wantFallback, got)
		}
	})
}
