package harnesscfg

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
	if len(byName) != 2 {
		t.Fatalf("只应有 agy 和 codex: %+v", byName)
	}

	// Codex config.toml 必须写入 env_vars 透传 ZETA_HOST 等环境变量，且不应给 zeta-peers 写入 tool_timeout_sec。
	rawCodex, err := os.ReadFile(filepath.Join(home, ".codex", "config.toml"))
	if err != nil {
		t.Fatal(err)
	}
	if string(rawCodex) == "" || !containsAll(string(rawCodex), "zeta-peers", "ZETA_HOST", "ZETA_NAME", "ZETA_CORE_DIR") {
		t.Fatalf("Codex 配置应包含 zeta-peers 及 env_vars: %s", string(rawCodex))
	}
	if containsStr(string(rawCodex), "tool_timeout_sec") {
		t.Fatalf("zeta-peers 不应写入 tool_timeout_sec:\n%s", string(rawCodex))
	}

	// 同一个 config.toml 同时包含 zeta-phone-use（带 tool_timeout_sec=600）与 zeta-peers（无 tool_timeout_sec）时，
	// 两者状态均应准确独立判定，互不误伤。
	if _, err := s.InstallPhoneMcp(ctx, nil); err != nil {
		t.Fatal(err)
	}
	peerStatus, err := s.PeerMcpStatus(ctx)
	if err != nil {
		t.Fatal(err)
	}
	for _, h := range peerStatus.Harnesses {
		if !h.Configured || !h.UpToDate {
			t.Fatalf("无 tool_timeout_sec 的 zeta-peers 在 %s 上应保持 upToDate: %+v", h.Harness, h)
		}
	}
	peerEntry := readCodexMcpServerObject(t, home, PeerMcpServerName)
	if _, hasTimeout := peerEntry.get("tool_timeout_sec"); hasTimeout {
		t.Fatalf("安装 zeta-phone-use 后不应污染 zeta-peers 的 tool_timeout_sec: %#v", peerEntry.vals)
	}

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
