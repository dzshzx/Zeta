package claudecfg

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/dzshzx/Zeta/helper/harnessdef"
	"github.com/dzshzx/Zeta/helper/internal/phonehub"
)

func installFakeClaudeCLI(t *testing.T, home string, failSecondAdd bool) {
	t.Helper()
	binDir := filepath.Join(home, ".local", "bin")
	if err := os.MkdirAll(binDir, 0o755); err != nil {
		t.Fatal(err)
	}
	failFlag := "0"
	if failSecondAdd {
		failFlag = "1"
	}
	// 用纯 Go 编译太慢，用本机已有 python3 或 POSIX sh + jq？仓约束仅限制仓内不新增 Python 文件，测试脚本用 sh + jq 或简单 sh 即可。
	// 这里直接用 bash + awk/sed 或 node/jq；最稳且无外依赖的是用 Go 测试自身不靠外部解释器，直接调用已装的 jq 或用纯 sh 读写 ~/.claude.json。
	// 检查：我们写一段极简 sh，支持 mcp add-json -s user <name> - 与 mcp remove -s user <name>。
	script := `#!/bin/sh
set -e
f="$HOME/.claude.json"
count_file="$HOME/.fake_claude_add_count"
if [ "$1" = "mcp" ] && [ "$2" = "add-json" ]; then
  # add-json -s user <name> -
  name="$5"
  body=$(cat)
  n=0
  [ -f "$count_file" ] && n=$(cat "$count_file")
  n=$((n + 1))
  echo "$n" > "$count_file"
  if [ "` + failFlag + `" = "1" ] && [ "$n" = "2" ]; then
    echo "simulated add failure" >&2
    exit 1
  fi
  printf '{"mcpServers":{"%s":%s}}\n' "$name" "$body" > "$f"
  exit 0
fi
if [ "$1" = "mcp" ] && [ "$2" = "remove" ]; then
  printf '{"mcpServers":{}}\n' > "$f"
  exit 0
fi
exit 1
`
	p := filepath.Join(binDir, "claude")
	if err := os.WriteFile(p, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", binDir+":"+os.Getenv("PATH"))
}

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
	if err := phonehub.WriteCache(phonehub.CachePath(coreDir), phonehub.ToolCache{
		Tools:        []json.RawMessage{json.RawMessage(`{"name":"screen"}`), json.RawMessage(`{"name":"tap"}`)},
		Instructions: "ok",
	}); err != nil {
		t.Fatal(err)
	}
	mustWrite(".codex/config.toml", "model = \"o3\"\n\n[mcp_servers.other]\ncommand = \"/usr/bin/other\"\n", 0o600)
	mustWrite(".gemini/config/mcp_config.json", `{"mcpServers":{"keep":{"command":"/bin/keep"}}}`, 0o600)
	mustWrite(".claude/settings.json", `{"permissions":{"allow":["mcp__phone__screen","mcp__phone"]}}`, 0o600)
	installFakeClaudeCLI(t, home, false)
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
	if idx := slices.IndexFunc(st.Harnesses, func(h PhoneMcpHarnessStatus) bool { return h.Harness == "claude" }); idx < 0 || st.Harnesses[idx].LegacyRulesCount != 2 {
		t.Fatalf("expected 2 legacy rules for claude, got %+v", st.Harnesses)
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

func TestPhoneMcpPartialInstallWhenClaudeMissing(t *testing.T) {
	home := t.TempDir()
	fakeExe := filepath.Join(home, "zeta-helper")
	if err := os.WriteFile(fakeExe, []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	s := NewWithOptions(home, Options{
		ZetaName:  "zeta",
		HelperExe: fakeExe,
		CLIInstalled: func(_ context.Context, h harnessdef.Harness) bool {
			return h != harnessdef.Claude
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
	if byH["claude"].Action != "skipped" || byH["claude"].Configured {
		t.Fatalf("missing claude should be skipped: %+v", byH["claude"])
	}
	for _, h := range []string{"agy", "codex"} {
		if byH[h].Action != "installed" || !byH[h].Configured || !byH[h].UpToDate {
			t.Fatalf("%s should succeed even when claude missing: %+v", h, byH[h])
		}
	}
}

func TestPhoneMcpClaudeRollbackOnReaddFailure(t *testing.T) {
	home := t.TempDir()
	fakeExe := filepath.Join(home, "zeta-helper")
	if err := os.WriteFile(fakeExe, []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	installFakeClaudeCLI(t, home, true)
	s := NewWithOptions(home, Options{
		ZetaName:  "zeta",
		HelperExe: fakeExe,
		CLIInstalled: func(_ context.Context, h harnessdef.Harness) bool {
			return h == harnessdef.Claude
		},
	})
	ctx := context.Background()
	// 第 1 次成功
	st1, err := s.InstallPhoneMcp(ctx, []string{"claude"})
	if err != nil {
		t.Fatalf("first install: %v", err)
	}
	if !st1.Harnesses[0].Configured {
		t.Fatalf("expected configured after first install: %+v", st1)
	}
	// 第 2 次 add 模拟失败，应触发回滚，原有条目仍保留（第 3 次 add 回滚写回）
	st2, err := s.InstallPhoneMcp(ctx, []string{"claude"})
	if err != nil {
		t.Fatalf("second install returned top-level err: %v", err)
	}
	idx := slices.IndexFunc(st2.Harnesses, func(h PhoneMcpHarnessStatus) bool { return h.Harness == "claude" })
	if idx < 0 || st2.Harnesses[idx].Action != "error" || !st2.Harnesses[idx].Configured {
		t.Fatalf("expected error with rollback preserving config: %+v", st2.Harnesses)
	}
}
