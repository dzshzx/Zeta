package claudecfg

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/dzshzx/Zeta/helper/harnessdef"
)

func TestPeerMcpInstallAndUninstallAgyAndCodex(t *testing.T) {
	home := t.TempDir()
	fakeExe := filepath.Join(home, "zeta-helper-fake")
	if err := os.WriteFile(fakeExe, []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	s := NewWithOptions(home, Options{
		ZetaName:  "zeta-test",
		HelperExe: fakeExe,
		CLIInstalled: func(_ context.Context, h harnessdef.Harness) bool {
			return h == harnessdef.Agy || h == harnessdef.Codex
		},
	})

	ctx := context.Background()
	st, err := s.InstallPeerMcp(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	if !st.BinaryReady {
		t.Fatalf("软链接应就绪: %+v", st)
	}
	wantCmd := filepath.Join(home, ".cache", "zeta-test", "bin", PeerMcpServerName)
	byName := map[string]PeerMcpHarnessStatus{}
	for _, h := range st.Harnesses {
		byName[h.Harness] = h
	}
	for _, name := range []string{"agy", "codex"} {
		h := byName[name]
		if !h.Configured || !h.UpToDate || h.Command != wantCmd || h.Action != "installed" {
			t.Fatalf("%s 安装状态不符: %+v", name, h)
		}
	}
	if byName["claude"].Action != "skipped" {
		t.Fatalf("未安装 claude 时应跳过: %+v", byName["claude"])
	}

	// Codex config.toml 必须写入 env_vars 透传 ZETA_HOST 等环境变量
	rawCodex, err := os.ReadFile(filepath.Join(home, ".codex", "config.toml"))
	if err != nil {
		t.Fatal(err)
	}
	if string(rawCodex) == "" || !containsAll(string(rawCodex), "zeta-peers", "ZETA_HOST", "ZETA_NAME", "ZETA_CORE_DIR") {
		t.Fatalf("Codex 配置应包含 zeta-peers 及 env_vars: %s", string(rawCodex))
	}

	// 卸载应幂等移除
	st2, err := s.UninstallPeerMcp(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, h := range st2.Harnesses {
		if h.Configured {
			t.Fatalf("卸载后 %s 不应仍为已配置: %+v", h.Harness, h)
		}
	}
}

func containsAll(s string, subs ...string) bool {
	for _, sub := range subs {
		if !containsStr(s, sub) {
			return false
		}
	}
	return true
}

func containsStr(s, sub string) bool {
	for i := 0; i+len(sub) <= len(s); i++ {
		if s[i:i+len(sub)] == sub {
			return true
		}
	}
	return false
}
