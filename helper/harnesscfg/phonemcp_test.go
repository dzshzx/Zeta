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
	if !strings.Contains(string(agyRaw), `"keep"`) || strings.Contains(string(agyRaw), `"type"`) || strings.Contains(string(agyRaw), `"tool_timeout_sec"`) {
		t.Fatalf("unexpected agy mcp_config.json: %s", agyRaw)
	}
	codexRaw, err := os.ReadFile(filepath.Join(home, ".codex", "config.toml"))
	if err != nil {
		t.Fatal(err)
	}
	codexStr := string(codexRaw)
	for _, want := range []string{`model = 'o3'`, `other`, `ZETA_HOST`, `ZETA_NAME`, `ZETA_CORE_DIR`, `tool_timeout_sec = 600`} {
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
	if idx := slices.IndexFunc(st.Harnesses, func(h PhoneMcpHarnessStatus) bool { return h.Harness == "agy" }); idx < 0 {
		t.Fatalf("expected agy harness status, got %+v", st.Harnesses)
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

func phoneHarnessStatusByName(st PhoneMcpStatus) map[string]PhoneMcpHarnessStatus {
	out := make(map[string]PhoneMcpHarnessStatus, len(st.Harnesses))
	for _, hs := range st.Harnesses {
		out[hs.Harness] = hs
	}
	return out
}

func readCodexMcpServerObject(t *testing.T, home, serverName string) *object {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join(home, ".codex", "config.toml"))
	if err != nil {
		t.Fatalf("read codex config.toml: %v", err)
	}
	root, err := parseTOMLObject(raw)
	if err != nil {
		t.Fatalf("parse codex config.toml: %v\n%s", err, raw)
	}
	servers := root.obj("mcp_servers")
	if servers == nil {
		t.Fatalf("missing mcp_servers table:\n%s", raw)
	}
	entry := servers.obj(serverName)
	if entry == nil {
		t.Fatalf("missing mcp_servers.%s table:\n%s", serverName, raw)
	}
	return entry
}

func TestPhoneMcpCodexMergePreservesCustomFieldsAndLargerTimeout(t *testing.T) {
	newStore := func(t *testing.T, codexToml string) (*Store, string, string) {
		t.Helper()
		home := t.TempDir()
		fakeExe := filepath.Join(home, ".cache", "zeta", "bin", "zeta-helper-abc")
		if err := os.MkdirAll(filepath.Dir(fakeExe), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(fakeExe, []byte("#!/bin/sh\n"), 0o755); err != nil {
			t.Fatal(err)
		}
		wantCmd := filepath.Join(home, ".cache", "zeta", "bin", PhoneMcpServerName)
		codexPath := filepath.Join(home, ".codex", "config.toml")
		if err := os.MkdirAll(filepath.Dir(codexPath), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(codexPath, []byte(strings.ReplaceAll(codexToml, "__CMD__", wantCmd)), 0o600); err != nil {
			t.Fatal(err)
		}
		agyPath := filepath.Join(home, ".gemini", "config", "mcp_config.json")
		if err := os.MkdirAll(filepath.Dir(agyPath), 0o755); err != nil {
			t.Fatal(err)
		}
		agyBody, _ := json.Marshal(map[string]any{
			"mcpServers": map[string]any{
				PhoneMcpServerName: map[string]any{
					"command": wantCmd,
					"args":    []string{},
				},
			},
		})
		if err := os.WriteFile(agyPath, agyBody, 0o600); err != nil {
			t.Fatal(err)
		}
		s := NewWithOptions(home, Options{
			ZetaName:     "zeta",
			HelperExe:    fakeExe,
			CLIInstalled: func(context.Context, harnessdef.Harness) bool { return true },
		})
		return s, home, wantCmd
	}

	t.Run("missing timeout marks codex outdated without touching agy or mutating on status, and explicit update merges", func(t *testing.T) {
		initial := `model = "gpt-5"

[mcp_servers.zeta-phone-use]
command = "__CMD__"
args = []
env_vars = ["CUSTOM_VAR", "ZETA_HOST", "ZETA_NAME", "ZETA_CORE_DIR"]
startup_timeout_sec = 45
enabled = true

[mcp_servers.zeta-phone-use.env]
MY_SECRET = "keep-value"
DEBUG = "1"
`
		s, home, wantCmd := newStore(t, initial)
		ctx := context.Background()

		// 存量配置只读状态检查：Codex 因缺 tool_timeout_sec 报可更新（不自动写盘），Agy 保持最新。
		codexBefore, _ := os.ReadFile(filepath.Join(home, ".codex", "config.toml"))
		st, err := s.PhoneMcpStatus(ctx)
		if err != nil {
			t.Fatal(err)
		}
		byH := phoneHarnessStatusByName(st)
		if !byH["codex"].Configured || byH["codex"].UpToDate {
			t.Fatalf("codex without tool_timeout_sec should be configured but not upToDate: %+v", byH["codex"])
		}
		if !byH["agy"].Configured || !byH["agy"].UpToDate {
			t.Fatalf("agy without tool_timeout_sec should stay upToDate: %+v", byH["agy"])
		}
		codexAfterStatus, _ := os.ReadFile(filepath.Join(home, ".codex", "config.toml"))
		if string(codexBefore) != string(codexAfterStatus) {
			t.Fatal("PhoneMcpStatus must be read-only and not mutate config.toml")
		}

		// 用户显式点击「更新」：基于既有条目合并，补齐 tool_timeout_sec = 600，保留 env 与其余自定义字段。
		st2, err := s.InstallPhoneMcp(ctx, []string{"codex"})
		if err != nil {
			t.Fatal(err)
		}
		byH2 := phoneHarnessStatusByName(st2)
		if !byH2["codex"].Configured || !byH2["codex"].UpToDate || byH2["codex"].Action != "installed" {
			t.Fatalf("codex after explicit update: %+v", byH2["codex"])
		}
		entry := readCodexMcpServerObject(t, home, PhoneMcpServerName)
		if cmd, _ := entry.str("command"); cmd != wantCmd {
			t.Fatalf("command = %q, want %q", cmd, wantCmd)
		}
		if got, ok := entry.vals["tool_timeout_sec"].(json.Number); !ok || got.String() != "600" {
			t.Fatalf("tool_timeout_sec = %#v, want 600", entry.vals["tool_timeout_sec"])
		}
		if got, ok := entry.vals["startup_timeout_sec"].(json.Number); !ok || got.String() != "45" {
			t.Fatalf("startup_timeout_sec lost: %#v", entry.vals["startup_timeout_sec"])
		}
		if got, ok := entry.vals["enabled"].(bool); !ok || !got {
			t.Fatalf("enabled lost: %#v", entry.vals["enabled"])
		}
		env := entry.obj("env")
		if env == nil {
			t.Fatal("custom env table was dropped")
		}
		if v, _ := env.str("MY_SECRET"); v != "keep-value" {
			t.Fatalf("env.MY_SECRET = %q, want keep-value", v)
		}
		if v, _ := env.str("DEBUG"); v != "1" {
			t.Fatalf("env.DEBUG = %q, want 1", v)
		}
		gotEnvVars := stringItems(entry.vals["env_vars"])
		for _, wantVar := range []string{"CUSTOM_VAR", "ZETA_HOST", "ZETA_NAME", "ZETA_CORE_DIR"} {
			if !slices.Contains(gotEnvVars, wantVar) {
				t.Fatalf("env_vars = %v, missing %q", gotEnvVars, wantVar)
			}
		}
	})

	t.Run("smaller timeout upgraded to 600 while preserving env", func(t *testing.T) {
		initial := `[mcp_servers.zeta-phone-use]
command = "__CMD__"
args = []
env_vars = ["ZETA_HOST", "ZETA_NAME", "ZETA_CORE_DIR"]
tool_timeout_sec = 120

[mcp_servers.zeta-phone-use.env]
KEEP = "yes"
`
		s, home, _ := newStore(t, initial)
		ctx := context.Background()
		st, err := s.PhoneMcpStatus(ctx)
		if err != nil {
			t.Fatal(err)
		}
		if phoneHarnessStatusByName(st)["codex"].UpToDate {
			t.Fatal("tool_timeout_sec=120 must not be upToDate")
		}
		st2, err := s.InstallPhoneMcp(ctx, []string{"codex"})
		if err != nil {
			t.Fatal(err)
		}
		if !phoneHarnessStatusByName(st2)["codex"].UpToDate {
			t.Fatalf("codex should be upToDate after upgrade: %+v", st2)
		}
		entry := readCodexMcpServerObject(t, home, PhoneMcpServerName)
		if got, ok := entry.vals["tool_timeout_sec"].(json.Number); !ok || got.String() != "600" {
			t.Fatalf("tool_timeout_sec = %#v, want 600", entry.vals["tool_timeout_sec"])
		}
		if env := entry.obj("env"); env == nil {
			t.Fatal("env dropped on timeout upgrade")
		} else if v, _ := env.str("KEEP"); v != "yes" {
			t.Fatalf("env.KEEP = %q, want yes", v)
		}
	})

	t.Run("larger timeout preserved even when command updated", func(t *testing.T) {
		initial := `[mcp_servers.zeta-phone-use]
command = "/old/path/zeta-phone-use"
args = ["--stale"]
env_vars = ["ZETA_HOST"]
tool_timeout_sec = 900

[mcp_servers.zeta-phone-use.env]
CUSTOM = "keep"
`
		s, home, wantCmd := newStore(t, initial)
		ctx := context.Background()
		st, err := s.InstallPhoneMcp(ctx, []string{"codex"})
		if err != nil {
			t.Fatal(err)
		}
		if !phoneHarnessStatusByName(st)["codex"].UpToDate {
			t.Fatalf("codex should be upToDate after update: %+v", st)
		}
		entry := readCodexMcpServerObject(t, home, PhoneMcpServerName)
		if cmd, _ := entry.str("command"); cmd != wantCmd {
			t.Fatalf("command = %q, want %q", cmd, wantCmd)
		}
		if args := stringItems(entry.vals["args"]); len(args) != 0 {
			t.Fatalf("stale args should be reset to empty, got %v", args)
		}
		if got, ok := entry.vals["tool_timeout_sec"].(json.Number); !ok || got.String() != "900" {
			t.Fatalf("larger tool_timeout_sec should be preserved as 900, got %#v", entry.vals["tool_timeout_sec"])
		}
		if env := entry.obj("env"); env == nil {
			t.Fatal("env dropped")
		} else if v, _ := env.str("CUSTOM"); v != "keep" {
			t.Fatalf("env.CUSTOM = %q, want keep", v)
		}
	})

	t.Run("float and invalid timeout values handled accurately", func(t *testing.T) {
		// Float >= 600 is upToDate and preserved.
		sHigh, homeHigh, _ := newStore(t, `[mcp_servers.zeta-phone-use]
command = "__CMD__"
args = []
env_vars = ["ZETA_HOST", "ZETA_NAME", "ZETA_CORE_DIR"]
tool_timeout_sec = 750.5
`)
		stHigh, err := sHigh.PhoneMcpStatus(context.Background())
		if err != nil {
			t.Fatal(err)
		}
		if !phoneHarnessStatusByName(stHigh)["codex"].UpToDate {
			t.Fatal("float 750.5 should be upToDate")
		}
		if _, err := sHigh.InstallPhoneMcp(context.Background(), []string{"codex"}); err != nil {
			t.Fatal(err)
		}
		entryHigh := readCodexMcpServerObject(t, homeHigh, PhoneMcpServerName)
		if got, ok := entryHigh.vals["tool_timeout_sec"].(json.Number); !ok || got.String() != "750.5" {
			t.Fatalf("float 750.5 should be preserved, got %#v", entryHigh.vals["tool_timeout_sec"])
		}

		// Float < 600 and non-numeric string are outdated and normalized to 600.
		for _, badVal := range []string{"599.5", `"900"`} {
			sBad, homeBad, _ := newStore(t, `[mcp_servers.zeta-phone-use]
command = "__CMD__"
args = []
env_vars = ["ZETA_HOST", "ZETA_NAME", "ZETA_CORE_DIR"]
tool_timeout_sec = `+badVal+"\n")
			stBad, err := sBad.PhoneMcpStatus(context.Background())
			if err != nil {
				t.Fatal(err)
			}
			if phoneHarnessStatusByName(stBad)["codex"].UpToDate {
				t.Fatalf("tool_timeout_sec=%s must not be upToDate", badVal)
			}
			if _, err := sBad.InstallPhoneMcp(context.Background(), []string{"codex"}); err != nil {
				t.Fatal(err)
			}
			entryBad := readCodexMcpServerObject(t, homeBad, PhoneMcpServerName)
			if got, ok := entryBad.vals["tool_timeout_sec"].(json.Number); !ok || got.String() != "600" {
				t.Fatalf("bad tool_timeout_sec=%s should become 600, got %#v", badVal, entryBad.vals["tool_timeout_sec"])
			}
		}
	})
}
