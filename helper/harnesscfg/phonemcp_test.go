package harnesscfg

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/dzshzx/Zeta/helper/harnessdef"
)

func seedPhoneMcpTestHome(t *testing.T) (home, coreDir, fakeExe string) {
	t.Helper()
	home = t.TempDir()
	coreDir = filepath.Join(home, ".cache", "zeta-dev", "core")
	fakeExe = filepath.Join(home, ".cache", "zeta-dev", "bin", "zeta-helper-deadbeef")
	mustWrite := func(rel, body string, mode os.FileMode) {
		t.Helper()
		p := filepath.Join(home, rel)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), mode); err != nil {
			t.Fatal(err)
		}
	}
	mustWrite(".cache/zeta-dev/bin/zeta-helper-deadbeef", "#!/bin/sh\n", 0o755)
	writePhoneToolsCache(t, coreDir, []json.RawMessage{
		json.RawMessage(`{"name":"screen"}`),
		json.RawMessage(`{"name":"tap"}`),
	})
	mustWrite(".codex/config.toml", "model = \"o3\"\n\n[mcp_servers.other]\ncommand = \"/usr/bin/other\"\n", 0o600)
	mustWrite(".gemini/config/mcp_config.json", `{"mcpServers":{"keep":{"command":"/bin/keep"}}}`, 0o600)
	mustWrite(".gemini/antigravity-cli/settings.json", `{"permissions":{"allow":["mcp(phone/screen)","mcp(phone)"]}}`, 0o600)
	return home, coreDir, fakeExe
}

func assertInstalledPhoneMcpFiles(t *testing.T, home, wantCmd string, st PhoneMcpStatus) {
	t.Helper()
	if !st.BinaryReady {
		t.Fatal("expected symlink to be ready after install")
	}
	if target, err := os.Readlink(wantCmd); err != nil || target != "zeta-helper-deadbeef" {
		t.Fatalf("unexpected symlink target %q err=%v", target, err)
	}
	for _, hs := range st.Harnesses {
		if !hs.Configured || !hs.UpToDate || hs.Action != "installed" || hs.Command != wantCmd {
			t.Fatalf("harness %s not properly installed: %+v", hs.Harness, hs)
		}
	}
	agyRaw, err := os.ReadFile(filepath.Join(home, ".gemini", "config", "mcp_config.json"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(agyRaw), `"keep"`) || strings.Contains(string(agyRaw), `"type"`) {
		t.Fatalf("unexpected agy mcp_config.json: %s", agyRaw)
	}
	codexRaw, err := os.ReadFile(filepath.Join(home, ".codex", "config.toml"))
	if err != nil {
		t.Fatal(err)
	}
	codexStr := string(codexRaw)
	for _, want := range []string{`model = 'o3'`, `other`, `ZETA_HOST`, `ZETA_NAME`, `ZETA_CORE_DIR`} {
		if !strings.Contains(codexStr, want) && !strings.Contains(codexStr, strings.ReplaceAll(want, "'", `"`)) {
			t.Fatalf("codex config.toml missing %q:\n%s", want, codexStr)
		}
	}
}

func assertHarnessesAction(t *testing.T, st PhoneMcpStatus, wantAction string, wantConfigured bool) {
	t.Helper()
	for _, hs := range st.Harnesses {
		if hs.Action != wantAction || hs.Configured != wantConfigured {
			t.Fatalf("harness %s got action=%q configured=%v, want %q/%v", hs.Harness, hs.Action, hs.Configured, wantAction, wantConfigured)
		}
	}
}

func TestPhoneMcpInstallStatusUninstallAndPreservesOtherKeys(t *testing.T) {
	home, coreDir, fakeExe := seedPhoneMcpTestHome(t)
	s := NewWithOptions(home, Options{
		ZetaName:     "zeta-dev",
		HelperExe:    fakeExe,
		CoreDir:      coreDir,
		CLIInstalled: func(context.Context, harnessdef.Harness) bool { return true },
	})

	ctx := context.Background()
	st, err := s.PhoneMcpStatus(ctx)
	if err != nil {
		t.Fatalf("PhoneMcpStatus: %v", err)
	}
	wantCmd := filepath.Join(home, ".cache", "zeta-dev", "bin", PhoneMcpServerName)
	if st.Command != wantCmd || st.BinaryReady || st.CachedTools != 2 {
		t.Fatalf("unexpected initial status: %+v", st)
	}
	if idx := slices.IndexFunc(st.Harnesses, func(h PhoneMcpHarnessStatus) bool { return h.Harness == "agy" }); idx < 0 || st.Harnesses[idx].LegacyRulesCount != 2 {
		t.Fatalf("expected 2 legacy rules for agy, got %+v", st.Harnesses)
	}

	st, err = s.InstallPhoneMcp(ctx, nil)
	if err != nil {
		t.Fatalf("InstallPhoneMcp: %v", err)
	}
	assertInstalledPhoneMcpFiles(t, home, wantCmd, st)

	st2, err := s.InstallPhoneMcp(ctx, nil)
	if err != nil {
		t.Fatalf("second InstallPhoneMcp: %v", err)
	}
	assertHarnessesAction(t, st2, "installed", true)

	st3, err := s.UninstallPhoneMcp(ctx, nil)
	if err != nil {
		t.Fatalf("UninstallPhoneMcp: %v", err)
	}
	assertHarnessesAction(t, st3, "uninstalled", false)

	st4, err := s.UninstallPhoneMcp(ctx, nil)
	if err != nil {
		t.Fatalf("second UninstallPhoneMcp: %v", err)
	}
	assertHarnessesAction(t, st4, "skipped", false)
}

func TestPhoneMcpPartialInstallWhenOneCLIMissing(t *testing.T) {
	home := t.TempDir()
	fakeExe := filepath.Join(home, "zeta-helper")
	if err := os.WriteFile(fakeExe, []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	s := NewWithOptions(home, Options{
		ZetaName:  "zeta",
		HelperExe: fakeExe,
		CLIInstalled: func(_ context.Context, h harnessdef.Harness) bool {
			return h != harnessdef.Codex
		},
	})
	st, err := s.InstallPhoneMcp(context.Background(), nil)
	if err != nil {
		t.Fatalf("InstallPhoneMcp: %v", err)
	}
	byH := map[string]PhoneMcpHarnessStatus{}
	for _, hs := range st.Harnesses {
		byH[hs.Harness] = hs
	}
	if byH["codex"].Action != "skipped" || byH["codex"].Configured {
		t.Fatalf("missing codex should be skipped: %+v", byH["codex"])
	}
	if byH["agy"].Action != "installed" || !byH["agy"].Configured || !byH["agy"].UpToDate {
		t.Fatalf("agy should succeed even when codex missing: %+v", byH["agy"])
	}
}
