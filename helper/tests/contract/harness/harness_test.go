package harness

import "testing"

func TestSkipLiveCLIInCI(t *testing.T) {
	t.Run("ci_without_require_skips", func(t *testing.T) {
		t.Setenv("CI", "true")
		t.Setenv(RequireLiveCLIEnv, "")
		if !skipLiveCLIInCI() {
			t.Fatal("CI=true 且未设 ZETA_REQUIRE_LIVE_CLI=1 时应跳过真实 CLI 测试")
		}
	})

	t.Run("ci_with_require_runs", func(t *testing.T) {
		t.Setenv("CI", "true")
		t.Setenv(RequireLiveCLIEnv, "1")
		if skipLiveCLIInCI() {
			t.Fatal("CI=true 且 ZETA_REQUIRE_LIVE_CLI=1 时不应跳过真实 CLI 测试")
		}
	})

	t.Run("local_without_ci_runs", func(t *testing.T) {
		t.Setenv("CI", "")
		t.Setenv(RequireLiveCLIEnv, "")
		if skipLiveCLIInCI() {
			t.Fatal("非 CI 本机环境不应触发 CI 跳过")
		}
	})
}
