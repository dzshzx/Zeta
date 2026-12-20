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
	"github.com/dzshzx/Zeta/helper/harnessdef"
	"github.com/dzshzx/Zeta/helper/internal/harness"
	"github.com/dzshzx/Zeta/helper/internal/sessions"
	"github.com/dzshzx/Zeta/helper/internal/sysops"
)

func TestSystemCLIInstall(t *testing.T) {
	if testing.Short() {
		t.Skip("起外部安装脚本的测试仅在全量检查执行")
	}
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

	agyCLI, codexCLI := harness.Of(harnessdef.Agy).CLI(), harness.Of(harnessdef.Codex).CLI()
	origAgyURL, origCodexURL := agyCLI.InstallURL, codexCLI.InstallURL
	t.Cleanup(func() {
		agyCLI.InstallURL, codexCLI.InstallURL = origAgyURL, origCodexURL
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
	if enRep, err := agyCLI.Install(context.Background(), e.Tilde(), "en"); err != nil {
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
	if testing.Short() {
		t.Skip("起外部安装脚本超时的测试仅在全量检查执行")
	}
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

	agyCLI := harness.Of(harnessdef.Agy).CLI()
	origURL, origTimeout := agyCLI.InstallURL, sysops.CLIUpdateTimeout
	t.Cleanup(func() {
		agyCLI.InstallURL, sysops.CLIUpdateTimeout = origURL, origTimeout
	})

	agyCLI.InstallURL = srv.URL + "/hang.sh"
	sysops.CLIUpdateTimeout = 200 * time.Millisecond
	start := time.Now()
	if _, err := agyCLI.Install(context.Background(), e.Tilde(), "zh-Hans"); err == nil {
		t.Fatal("卡住的安装脚本应触发超时错误")
	}
	if elapsed := time.Since(start); elapsed > 5*time.Second {
		t.Fatalf("超时后进程组未及时终止，耗时 %v", elapsed)
	}

	// 锁必须已释放，紧接着的调用不会报忙。
	agyCLI.InstallURL = srv.URL + "/fast-fail.sh"
	sysops.CLIUpdateTimeout = 5 * time.Second
	rep, err := agyCLI.Install(context.Background(), e.Tilde(), "zh-Hans")
	if err != nil {
		t.Fatalf("超时后互斥锁未释放：%v", err)
	}
	if m := rep.(obj); m["ok"] != false {
		t.Fatalf("fast-fail 应返回 ok=false：%v", m)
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

	// 1. 客户端断开后应立即取消 system.cli_update 并释放更新锁，让 Mux 恢复空闲。
	conn1, err := net.Dial("unix", sock)
	if err != nil {
		t.Fatal(err)
	}
	if err := core.Handshake(conn1, core.Protocol); err != nil {
		t.Fatal(err)
	}
	if _, err := conn1.Write([]byte("{\"id\":1,\"method\":\"system.cli_update\",\"harness\":\"agy\"}\n")); err != nil {
		t.Fatal(err)
	}
	waitFile(t, startedFile)
	_ = conn1.Close()
	waitFor(t, mux.Idle)

	// 2. Serve 退出 Drain 时应立即取消在途 system.cli_update 而不卡死。
	_ = os.Remove(startedFile)
	conn2, err := net.Dial("unix", sock)
	if err != nil {
		t.Fatal(err)
	}
	defer conn2.Close()
	if err := core.Handshake(conn2, core.Protocol); err != nil {
		t.Fatal(err)
	}
	if _, err := conn2.Write([]byte("{\"id\":2,\"method\":\"system.cli_update\",\"harness\":\"agy\"}\n")); err != nil {
		t.Fatal(err)
	}
	waitFile(t, startedFile)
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
