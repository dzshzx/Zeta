package main

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// installFakeClaude 在 e 的家目录 ~/.local/bin 放一个假的 claude：--version 报 version 文件里的版本，
// update 把它换成 next（next 为空时说已是最新）。PATH 收窄到系统目录，免得找到本机真的 claude。
func installFakeClaude(t *testing.T, e *env, version, next string) {
	t.Helper()
	t.Setenv("PATH", "/usr/bin:/bin")
	bin := filepath.Join(e.home, ".local/bin")
	if err := os.MkdirAll(bin, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(e.home, "version"), []byte(version), 0o644); err != nil {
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
	if r["ok"] != true || r["before"] != "2.1.330" || r["version"] != "2.1.331" || r["output"] != "Current version: 2.1.330\nSuccessfully updated from 2.1.330 to version 2.1.331" {
		t.Errorf("更新到新版：%v", r)
	}
	installFakeClaude(t, e, "2.1.331", "")
	if r := result(c, "system.claude_update", ""); r["ok"] != true || r["before"] != r["version"] {
		t.Errorf("已是最新：%v", r)
	}
}

func TestSystemCLIInstall(t *testing.T) {
	e, c := startOneShots(t)
	t.Setenv("PATH", "/usr/bin:/bin")
	t.Setenv("NO_PROXY", "127.0.0.1,localhost")
	t.Setenv("no_proxy", "127.0.0.1,localhost")
	t.Setenv("ZETA_AGY_BIN", "")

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
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)

	origAgyURL, origClaudeURL := agyCLI.installURL, claudeCLI.installURL
	t.Cleanup(func() {
		agyCLI.installURL, claudeCLI.installURL = origAgyURL, origClaudeURL
	})

	// 安装脚本退出失败时，ok 为 false 且带回错误输出。
	agyCLI.installURL = srv.URL + "/agy-fail.sh"
	if r := result(c, "system.agy_install", ""); r["ok"] != false || r["version"] != nil || !strings.Contains(asString(r["output"]), "network unreachable") {
		t.Fatalf("agy 安装失败应返回 ok=false 及原因：%v", r)
	}

	// 脚本退出 0 但没装出可用二进制时，不能误报成功，且按连接语言返回提示。
	agyCLI.installURL = srv.URL + "/agy-nobin.sh"
	if r := result(c, "system.agy_install", ""); r["ok"] != false || r["version"] != nil {
		t.Fatalf("agy 装完不可运行不应报成功：%v", r)
	}
	if enRep, err := agyCLI.install(e, "en"); err != nil {
		t.Fatal(err)
	} else if m := enRep.(obj); m["ok"] != false || !strings.Contains(asString(m["output"]), "executable could not be found") {
		t.Fatalf("英文连接应返回英文提示：%v", m)
	}

	// 正常安装后 system.agy 可读出新版本。
	agyCLI.installURL = srv.URL + "/agy-ok.sh"
	if r := result(c, "system.agy_install", ""); r["ok"] != true || r["before"] != nil || r["version"] != "1.5.20" {
		t.Fatalf("system.agy_install = %v", r)
	}
	if v := result(c, "system.agy", ""); v["version"] != "1.5.20" {
		t.Fatalf("安装后 system.agy = %v", v)
	}

	// Claude Code 同样支持远程安装。
	claudeCLI.installURL = srv.URL + "/claude-ok.sh"
	if r := result(c, "system.claude_install", ""); r["ok"] != true || r["before"] != nil || r["version"] != "2.1.333" {
		t.Fatalf("system.claude_install = %v", r)
	}
	if v := result(c, "system.claude", ""); v["version"] != "2.1.333" {
		t.Fatalf("安装后 system.claude = %v", v)
	}
	_ = e
}

func TestSystemCLIInstallTimeoutKillsProcessGroupAndUnlocks(t *testing.T) {
	e := testEnv(t)
	t.Setenv("PATH", "/usr/bin:/bin")
	t.Setenv("NO_PROXY", "127.0.0.1,localhost")
	t.Setenv("no_proxy", "127.0.0.1,localhost")
	t.Setenv("ZETA_AGY_BIN", "")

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

	origURL, origTimeout := agyCLI.installURL, claudeUpdateTimeout
	t.Cleanup(func() {
		agyCLI.installURL, claudeUpdateTimeout = origURL, origTimeout
	})

	agyCLI.installURL = srv.URL + "/hang.sh"
	claudeUpdateTimeout = 200 * time.Millisecond
	start := time.Now()
	if _, err := agyCLI.install(e, "zh-Hans"); err == nil {
		t.Fatal("卡住的安装脚本应触发超时错误")
	}
	if elapsed := time.Since(start); elapsed > 5*time.Second {
		t.Fatalf("超时后进程组未及时终止，耗时 %v", elapsed)
	}

	// 锁必须已释放，紧接着的调用不会报忙。
	agyCLI.installURL = srv.URL + "/fast-fail.sh"
	claudeUpdateTimeout = 5 * time.Second
	rep, err := agyCLI.install(e, "zh-Hans")
	if err != nil {
		t.Fatalf("超时后互斥锁未释放：%v", err)
	}
	if m := rep.(obj); m["ok"] != false {
		t.Fatalf("fast-fail 应返回 ok=false：%v", m)
	}
}
