package harness

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestLiveCLIEnabledAndSkipMissingDepInCI(t *testing.T) {
	cases := []struct {
		name      string
		ci        string
		require   string
		wantLive  bool
		wantSkipC bool
	}{
		{"local_unset", "", "", false, false},
		{"local_zero", "", "0", false, false},
		{"local_one", "", "1", true, false},
		{"ci_unset", "true", "", false, true},
		{"ci_zero", "true", "0", false, true},
		{"ci_one", "true", "1", true, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("CI", tc.ci)
			t.Setenv(RequireLiveCLIEnv, tc.require)
			if got := LiveCLIEnabled(); got != tc.wantLive {
				t.Fatalf("LiveCLIEnabled() = %v, want %v", got, tc.wantLive)
			}
			if got := skipMissingDepInCI(); got != tc.wantSkipC {
				t.Fatalf("skipMissingDepInCI() = %v, want %v", got, tc.wantSkipC)
			}
		})
	}
}

func TestRequireLiveCLI(t *testing.T) {
	t.Run("skips_locally_when_unset", func(t *testing.T) {
		t.Setenv("CI", "")
		t.Setenv(RequireLiveCLIEnv, "")
		RequireLiveCLI(t, "nonexistent-cli", "")
		t.Fatal("未设 ZETA_REQUIRE_LIVE_CLI=1 时本机也应跳过")
	})

	t.Run("skips_in_ci_when_unset", func(t *testing.T) {
		t.Setenv("CI", "true")
		t.Setenv(RequireLiveCLIEnv, "")
		RequireLiveCLI(t, "nonexistent-cli", "")
		t.Fatal("未设 ZETA_REQUIRE_LIVE_CLI=1 时 CI 应跳过")
	})

	t.Run("returns_binary_when_enabled", func(t *testing.T) {
		dir := t.TempDir()
		fakeBin := filepath.Join(dir, "fake-live-cli")
		WriteFile(t, fakeBin, "#!/bin/sh\nexit 0\n", 0o755)
		t.Setenv("CI", "true")
		t.Setenv("PATH", dir)
		t.Setenv("HOME", dir)
		t.Setenv(RequireLiveCLIEnv, "1")
		if got := RequireLiveCLI(t, "fake-live-cli", "ZETA_FAKE_VERSION"); got != fakeBin {
			t.Fatalf("RequireLiveCLI() = %q, want %q", got, fakeBin)
		}
	})

	t.Run("fails_in_ci_when_enabled_and_missing", func(t *testing.T) {
		dir := t.TempDir()
		cmd := exec.Command(os.Args[0], "-test.run=^TestRequireLiveCLIFatalHelper$")
		cmd.Env = []string{
			"ZETA_HARNESS_FATAL_HELPER=live",
			"CI=true",
			"PATH=" + dir,
			"HOME=" + dir,
			RequireLiveCLIEnv + "=1",
		}
		out, err := cmd.CombinedOutput()
		if err == nil {
			t.Fatalf("开启 %s=1 且缺少命令时期望失败，实际成功：%s", RequireLiveCLIEnv, out)
		}
		if !strings.Contains(string(out), "missing-live-cli CLI") {
			t.Fatalf("失败输出未包含预期依赖名：%s", out)
		}
	})
}

func TestRequire(t *testing.T) {
	t.Run("present_passes", func(t *testing.T) {
		t.Setenv("CI", "")
		t.Setenv(RequireLiveCLIEnv, "")
		Require(t, "sqlite3", true)
	})

	t.Run("missing_skips_in_ci_when_unset", func(t *testing.T) {
		t.Setenv("CI", "true")
		t.Setenv(RequireLiveCLIEnv, "")
		Require(t, "sqlite3", false)
		t.Fatal("CI 上未设 ZETA_REQUIRE_LIVE_CLI=1 且缺依赖时应跳过")
	})

	t.Run("missing_fails_locally", func(t *testing.T) {
		cmd := exec.Command(os.Args[0], "-test.run=^TestRequireLiveCLIFatalHelper$")
		cmd.Env = []string{
			"ZETA_HARNESS_FATAL_HELPER=dep",
			"CI=",
			RequireLiveCLIEnv + "=",
		}
		out, err := cmd.CombinedOutput()
		if err == nil {
			t.Fatalf("本机缺依赖时期望失败，实际成功：%s", out)
		}
		if !strings.Contains(string(out), "sqlite3") {
			t.Fatalf("失败输出未包含预期依赖名：%s", out)
		}
	})
}

func TestRequireLiveCLIFatalHelper(t *testing.T) {
	switch os.Getenv("ZETA_HARNESS_FATAL_HELPER") {
	case "live":
		RequireLiveCLI(t, "missing-live-cli", "")
	case "dep":
		Require(t, "sqlite3", false)
	}
}
