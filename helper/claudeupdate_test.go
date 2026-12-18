package main

import (
	"context"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/dzshzx/Zeta/helper/core"
	"github.com/dzshzx/Zeta/helper/internal/harness"
	"github.com/dzshzx/Zeta/helper/internal/sessions"
	"github.com/dzshzx/Zeta/helper/internal/sysops"
)

// installFakeClaude 在 e 的家目录 ~/.local/bin 放一个假的 claude：--version 报 version 文件里的版本，
// update 把它换成 next（next 为空时说已是最新）。PATH 收窄到系统目录，免得找到本机真的 claude。
func installFakeClaude(t *testing.T, e *env, version, next string) {
	t.Helper()
	t.Setenv("PATH", "/usr/bin:/bin")
	bin := filepath.Join(e.Home, ".local/bin")
	if err := os.MkdirAll(bin, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(e.Home, "version"), []byte(version), 0o644); err != nil {
		t.Fatal(err)
	}
	script := `#!/bin/bash
v=$(cat "$HOME/version")
case $1 in
--version) echo "$v (Claude Code)" ;;
update)
  echo "Current version: $v"
  if [ -n "` + next + `" ]; then echo "` + next + `" > "$HOME/version"; echo "Successfully updated from $v to version ` + next + `"
  else echo "Claude Code is up to date ($v)"; fi ;;
esac
`
	if err := os.WriteFile(filepath.Join(bin, "claude"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
}

func TestSystemClaude(t *testing.T) {
	e, c := startOneShots(t)
	t.Setenv("PATH", "/usr/bin:/bin")
	if v := result(c, "system.claude", ""); v["version"] != nil {
		t.Errorf("没装时版本是 null：%v", v)
	}
	if r := result(c, "system.claude_update", ""); r["ok"] != false || r["before"] != nil || r["version"] != nil {
		t.Errorf("没装时更新不成：%v", r)
	}
	installFakeClaude(t, e, "2.1.330", "2.1.331")
	if v := result(c, "system.claude", ""); v["version"] != "2.1.330" {
		t.Errorf("版本：%v", v)
	}
	r := result(c, "system.claude_update", "")
	if r["ok"] != true || r["before"] != "2.1.330" || r["version"] != "2.1.331" ||
		r["output"] != "Current version: 2.1.330\nSuccessfully updated from 2.1.330 to version 2.1.331" ||
		r["note"] != "已从 2.1.330 更新到 2.1.331" {
		t.Errorf("更新到新版：%v", r)
	}
	installFakeClaude(t, e, "2.1.331", "")
	if r := result(c, "system.claude_update", ""); r["ok"] != true || r["before"] != r["version"] || r["note"] != "已是最新" {
		t.Errorf("已是最新：%v", r)
	}
	broken := "#!/bin/bash\ncase $1 in\n--version) echo \"2.1.331 (Claude Code)\" ;;\nupdate) rm -f \"$0\" ;;\nesac\n"
	if err := os.WriteFile(filepath.Join(e.Home, ".local/bin/claude"), []byte(broken), 0o755); err != nil {
		t.Fatal(err)
	}
	if r := result(c, "system.claude_update", ""); r["ok"] != false || r["before"] != "2.1.331" || r["version"] != nil {
		t.Errorf("更新后丢失可执行文件不应报成功：%v", r)
	}
}

func TestSystemCLIInstall(t *testing.T) {
	e, c := startOneShots(t)
	t.Setenv("PATH", "/usr/bin:/bin")
	t.Setenv("NO_PROXY", "127.0.0.1,localhost")
	t.Setenv("no_proxy", "127.0.0.1,localhost")
	t.Setenv("ZETA_AGY_BIN", "")
	t.Setenv("ZETA_CODEX_BIN", "")

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/agy-ok.sh":
			_, _ = w.Write([]byte(`#!/bin/bash
set -e
mkdir -p "$HOME/.local/bin"
cat > "$HOME/.local/bin/agy" <<'EOF'
#!/bin/bash
if [ "$1" = "--version" ]; then echo "agy version 1.5.20"; fi
EOF
chmod +x "$HOME/.local/bin/agy"
echo "Installed agy 1.5.20"
`))
		case "/agy-fail.sh":
			_, _ = w.Write([]byte("#!/bin/bash\necho 'network unreachable' >&2\nexit 1\n"))
		case "/agy-nobin.sh":
			_, _ = w.Write([]byte("#!/bin/bash\necho 'done without binary'\n"))
		case "/claude-ok.sh":
			_, _ = w.Write([]byte(`#!/bin/bash
set -e
mkdir -p "$HOME/.local/bin"
cat > "$HOME/.local/bin/claude" <<'EOF'
#!/bin/bash
if [ "$1" = "--version" ]; then echo "2.1.333 (Claude Code)"; fi
EOF
chmod +x "$HOME/.local/bin/claude"
echo "Installed claude 2.1.333"
`))
		case "/codex-ok.sh":
			_, _ = w.Write([]byte(`#!/bin/bash
set -e
if [ "${CODEX_NON_INTERACTIVE:-}" != "1" ]; then
  echo "expected CODEX_NON_INTERACTIVE=1" >&2
  exit 1
fi
mkdir -p "$HOME/.local/bin"
cat > "$HOME/.local/bin/codex" <<'EOF'
#!/bin/bash
v=$(cat "$HOME/codex-version" 2>/dev/null || echo "0.173.0")
case $1 in
--version) echo "codex-cli $v" ;;
update)
  echo "0.174.0" > "$HOME/codex-version"
  echo "Codex CLI 0.174.0 installed successfully."
  ;;
esac
EOF
chmod +x "$HOME/.local/bin/codex"
echo "Installed codex 0.173.0"
`))
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)

	agyCLI, claudeCLI, codexCLI := harness.For("agy").CLI(), harness.For("claude").CLI(), harness.For("codex").CLI()
	origAgyURL, origClaudeURL, origCodexURL := agyCLI.InstallURL, claudeCLI.InstallURL, codexCLI.InstallURL
	t.Cleanup(func() {
		agyCLI.InstallURL, claudeCLI.InstallURL, codexCLI.InstallURL = origAgyURL, origClaudeURL, origCodexURL
	})

	agyCLI.InstallURL = srv.URL + "/agy-fail.sh"
	if r := result(c, "system.agy_install", ""); r["ok"] != false || r["version"] != nil || !strings.Contains(asString(r["output"]), "network unreachable") {
		t.Fatalf("agy 安装失败应返回 ok=false 及原因：%v", r)
	}
	agySettings := filepath.Join(e.Home, ".gemini", "antigravity-cli", "settings.json")
	if _, err := os.Stat(agySettings); !os.IsNotExist(err) {
		t.Fatalf("agy 安装失败不应写入 settings.json：%v", err)
	}

	agyCLI.InstallURL = srv.URL + "/agy-nobin.sh"
	if r := result(c, "system.agy_install", ""); r["ok"] != false || r["version"] != nil {
		t.Fatalf("agy 装完不可运行不应报成功：%v", r)
	}
	if enRep, err := agyCLI.Install(e.Tilde(), "en"); err != nil {
		t.Fatal(err)
	} else if m := enRep.(obj); m["ok"] != false || !strings.Contains(asString(m["output"]), "executable could not be found") {
		t.Fatalf("英文连接应返回英文提示：%v", m)
	}
	if _, err := os.Stat(agySettings); !os.IsNotExist(err) {
		t.Fatalf("agy 装完不可运行不应写入 settings.json：%v", err)
	}

	agyCLI.InstallURL = srv.URL + "/agy-ok.sh"
	if r := result(c, "system.agy_install", ""); r["ok"] != true || r["before"] != nil || r["version"] != "1.5.20" {
		t.Fatalf("system.agy_install = %v", r)
	}
	if v := result(c, "system.agy", ""); v["version"] != "1.5.20" {
		t.Fatalf("安装后 system.agy = %v", v)
	}
	if raw, err := os.ReadFile(agySettings); err != nil {
		t.Fatalf("安装后应合并 SessionStart hook 到 settings.json：%v", err)
	} else if s := string(raw); !strings.Contains(s, "SessionStart") || !strings.Contains(s, "zeta-helper") || !strings.Contains(s, "session-start") {
		t.Fatalf("settings.json 缺少 SessionStart hook：%s", s)
	}

	// 用户手动清掉 hook 后，普通 update 不应强行写回。
	if err := os.WriteFile(agySettings, []byte(`{"model":"Gemini 4 Neon"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if r := result(c, "system.agy_update", ""); r["ok"] != true {
		t.Fatalf("system.agy_update = %v", r)
	}
	if raw, err := os.ReadFile(agySettings); err != nil {
		t.Fatal(err)
	} else if strings.Contains(string(raw), "SessionStart") {
		t.Fatalf("system.agy_update 不应重新注入 SessionStart hook：%s", raw)
	}

	// Claude Code 同样支持远程安装。
	claudeCLI.InstallURL = srv.URL + "/claude-ok.sh"
	if r := result(c, "system.claude_install", ""); r["ok"] != true || r["before"] != nil || r["version"] != "2.1.333" {
		t.Fatalf("system.claude_install = %v", r)
	}
	if v := result(c, "system.claude", ""); v["version"] != "2.1.333" {
		t.Fatalf("安装后 system.claude = %v", v)
	}

	// Codex 走官方独立版安装脚本（非交互模式）和 codex update 自更新。
	codexCLI.InstallURL = srv.URL + "/codex-ok.sh"
	if r := result(c, "system.cli_install", `"harness":"codex"`); r["ok"] != true || r["before"] != nil || r["version"] != "0.173.0" {
		t.Fatalf("system.cli_install(codex) = %v", r)
	}
	if r := result(c, "system.cli_update", `"harness":"codex"`); r["ok"] != true || r["before"] != "0.173.0" || r["version"] != "0.174.0" {
		t.Fatalf("system.cli_update(codex) = %v", r)
	}
}

func TestSystemCLIInstallTimeoutKillsProcessGroupAndUnlocks(t *testing.T) {
	e := testEnv(t)
	t.Setenv("PATH", "/usr/bin:/bin")
	t.Setenv("NO_PROXY", "127.0.0.1,localhost")
	t.Setenv("no_proxy", "127.0.0.1,localhost")
	t.Setenv("ZETA_AGY_BIN", "")
	t.Setenv("ZETA_CODEX_BIN", "")

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/hang.sh":
			_, _ = w.Write([]byte("#!/bin/bash\nsleep 30 &\nwait\n"))
		case "/fast-fail.sh":
			_, _ = w.Write([]byte("#!/bin/bash\nexit 1\n"))
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)

	agyCLI := harness.For("agy").CLI()
	origURL, origTimeout := agyCLI.InstallURL, sysops.CLIUpdateTimeout
	t.Cleanup(func() {
		agyCLI.InstallURL, sysops.CLIUpdateTimeout = origURL, origTimeout
	})

	agyCLI.InstallURL = srv.URL + "/hang.sh"
	sysops.CLIUpdateTimeout = 200 * time.Millisecond
	start := time.Now()
	if _, err := agyCLI.Install(e.Tilde(), "zh-Hans"); err == nil {
		t.Fatal("卡住的安装脚本应触发超时错误")
	}
	if elapsed := time.Since(start); elapsed > 5*time.Second {
		t.Fatalf("超时后进程组未及时终止，耗时 %v", elapsed)
	}

	// 锁必须已释放，紧接着的调用不会报忙。
	agyCLI.InstallURL = srv.URL + "/fast-fail.sh"
	sysops.CLIUpdateTimeout = 5 * time.Second
	rep, err := agyCLI.Install(e.Tilde(), "zh-Hans")
	if err != nil {
		t.Fatalf("超时后互斥锁未释放：%v", err)
	}
	if m := rep.(obj); m["ok"] != false {
		t.Fatalf("fast-fail 应返回 ok=false：%v", m)
	}
}

func TestSystemClaudeStatusMetadata(t *testing.T) {
	e, c := startOneShots(t)
	installFakeClaude(t, e, "2.1.337", "")

	v := result(c, "system.claude", "")
	if v["version"] != "2.1.337" {
		t.Fatalf("version = %v", v["version"])
	}
	for _, k := range []string{"installMethod", "autoUpdatesChannel", "lastUpdateResult"} {
		if _, exists := v[k]; exists {
			t.Errorf("缺文件时不应出现 %s：%v", k, v)
		}
	}

	claudeDir := filepath.Join(e.Home, ".claude")
	if err := os.MkdirAll(claudeDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(e.Home, ".claude.json"), []byte(`{"installMethod":"native"}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(claudeDir, "settings.json"), []byte(`{"autoUpdatesChannel":"latest"}`), 0o644); err != nil {
		t.Fatal(err)
	}
	lastJSON := `{"timestamp":"2026-12-05T10:00:00Z","path":"native","outcome":"success","status":"updated","version_from":"2.1.336","version_to":"2.1.337","error_code":null}`
	if err := os.WriteFile(filepath.Join(claudeDir, ".last-update-result.json"), []byte(lastJSON), 0o644); err != nil {
		t.Fatal(err)
	}

	v = result(c, "system.claude", "")
	if v["version"] != "2.1.337" || v["installMethod"] != "native" || v["autoUpdatesChannel"] != "latest" {
		t.Fatalf("状态元数据不对：%v", v)
	}
	last, ok := v["lastUpdateResult"].(map[string]any)
	if !ok || last["outcome"] != "success" || last["version_from"] != "2.1.336" || last["version_to"] != "2.1.337" {
		t.Fatalf("lastUpdateResult = %#v", v["lastUpdateResult"])
	}

	if err := os.WriteFile(filepath.Join(claudeDir, "settings.json"), []byte(`{bad json`), 0o644); err != nil {
		t.Fatal(err)
	}
	v = result(c, "system.claude", "")
	if v["version"] != "2.1.337" || v["installMethod"] != "native" {
		t.Fatalf("损坏配置不应影响版本与其他字段：%v", v)
	}
	if _, exists := v["autoUpdatesChannel"]; exists {
		t.Errorf("损坏的 settings.json 不应输出 autoUpdatesChannel：%v", v)
	}
}

func TestOneShotCLIUpdateCancelsOnClientGoneAndDrain(t *testing.T) {
	e := testEnv(t)
	startedFile := filepath.Join(e.Home, "update-started")
	fakeBin := filepath.Join(e.Home, "slow-agy")
	script := "#!/bin/bash\n" +
		"if [ \"$1\" = \"--version\" ]; then echo 'agy version 1.5.20'; exit 0; fi\n" +
		"touch '" + startedFile + "'\n" +
		"sleep 30\n"
	if err := os.WriteFile(fakeBin, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("ZETA_AGY_BIN", fakeBin)

	var mux core.Mux
	mux.HandleAsync("system.", sessions.OneShotHandler{Env: e})

	sock := filepath.Join(t.TempDir(), "core.sock")
	srv, err := core.Listen(core.Paths{Socket: sock, Lock: sock + ".lock"}, core.Info{})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancelSrv := context.WithCancel(context.Background())
	defer cancelSrv()
	srvDone := make(chan error, 1)
	go func() { srvDone <- srv.Serve(ctx, &mux, time.Hour) }()

	waitFile := func(path string) {
		t.Helper()
		deadline := time.Now().Add(3 * time.Second)
		for time.Now().Before(deadline) {
			if _, err := os.Stat(path); err == nil {
				return
			}
			time.Sleep(15 * time.Millisecond)
		}
		t.Fatalf("等待 %s 超时", path)
	}

	// 1. 客户端断开后应立即取消 system.cli_update 并释放更新锁，让 Mux 恢复空闲。
	conn1, err := net.Dial("unix", sock)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := conn1.Write([]byte("{\"id\":1,\"method\":\"system.cli_update\",\"harness\":\"agy\"}\n")); err != nil {
		t.Fatal(err)
	}
	waitFile(startedFile)
	_ = conn1.Close()

	deadline := time.Now().Add(3 * time.Second)
	for !mux.Idle() && time.Now().Before(deadline) {
		time.Sleep(15 * time.Millisecond)
	}
	if !mux.Idle() {
		t.Fatal("客户端断开后 OneShotHandler 在途 system.cli_update 未取消退出")
	}

	// 2. Serve 退出 Drain 时应立即取消在途 system.cli_update 而不卡死。
	_ = os.Remove(startedFile)
	conn2, err := net.Dial("unix", sock)
	if err != nil {
		t.Fatal(err)
	}
	defer conn2.Close()
	if _, err := conn2.Write([]byte("{\"id\":2,\"method\":\"system.cli_update\",\"harness\":\"agy\"}\n")); err != nil {
		t.Fatal(err)
	}
	waitFile(startedFile)
	cancelSrv()
	select {
	case err := <-srvDone:
		if err != nil {
			t.Fatalf("Serve 返回错误：%v", err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("Drain 未能及时取消在途 OneShotHandler 请求")
	}
}
