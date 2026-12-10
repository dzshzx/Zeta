package main

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/dzshzx/Zeta/helper/accounts"
	"github.com/dzshzx/Zeta/helper/acctlog"
	"github.com/dzshzx/Zeta/helper/clilogin"
	"github.com/dzshzx/Zeta/helper/internal/acctrpc"
	"github.com/dzshzx/Zeta/helper/internal/harness"
)

// fakeLoginClaude 在 e 的家目录 ~/.local/bin 放一个假的 claude，auth login 照实测的样子说话（见 accountslogin.go 开头）：
// 要求 BROWSER 是 true（主机上不弹浏览器），打印网址和不换行的提示，逐行读授权码：没有 # 时在错误输出报错、接着读；「good#code」登录成 uuid-b 并以 0 退出；
// 别的码说没被接受、以 1 退出。PATH 收窄到系统目录，免得找到本机真的 claude。
func fakeLoginClaude(t *testing.T, e *env) {
	t.Helper()
	t.Setenv("PATH", "/usr/bin:/bin")
	bin := filepath.Join(e.Home, ".local/bin")
	if err := os.MkdirAll(bin, 0o755); err != nil {
		t.Fatal(err)
	}
	script := `#!/bin/bash
[ "$1 $2" = "auth login" ] || exit 2
[ "$BROWSER" = true ] || { echo "BROWSER 没设成 true：$BROWSER" >&2; exit 3; }
echo "Opening browser to sign in…"
echo "If the browser didn't open, visit:"
echo "https://claude.ai/oauth/authorize?code=true&state=fake"
printf "Paste code here if prompted > "
while read -r code; do
  case $code in
  *#*) ;;
  *) echo "That doesn't look like the full code. Copy all of it, including the # in the middle." >&2; continue ;;
  esac
  if [ "$code" = "good#code" ]; then
    echo '{"oauthAccount":{"accountUuid":"uuid-b","emailAddress":"b@example.com"}}' > "$HOME/.claude.json"
    echo '{"claudeAiOauth":{"accessToken":"fake-uuid-b","refreshToken":"fake-r-uuid-b","subscriptionType":"max"}}' > "$HOME/.claude/.credentials.json"
    echo "Login successful."
    exit 0
  fi
  echo "Couldn't log in: That code wasn't accepted. It may be incomplete, expired, already used, or from an earlier sign-in attempt. Sign in again to get a new code." >&2
  exit 1
done
`
	if err := os.WriteFile(filepath.Join(bin, "claude"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
}

func loginCode(t *testing.T, err error) string {
	t.Helper()
	var coded interface{ Code() string }
	if !errors.As(err, &coded) {
		return ""
	}
	return coded.Code()
}

func TestAccountsLogin(t *testing.T) {
	e := accountsHome(t)
	fakeLoginClaude(t, e)
	t.Cleanup(e.ClaudeLogin.Cancel)

	if !(acctrpc.Handler{}).Idle() {
		t.Fatal("零值 accountsHandler 应视为空闲")
	}

	start := mustAccounts(t, e, "accounts.login_start", ``)
	if start["url"] != "https://claude.ai/oauth/authorize?code=true&state=fake" || start["name"] != "claude-b" {
		t.Fatalf("开始登录：%v", start)
	}
	if !e.ClaudeLogin.Active() || (acctrpc.Handler{Resolver: harness.AccountsResolver(e)}).Idle() {
		t.Fatal("等授权码时核心不算闲着")
	}
	// 在用的号已经存档并退出登录
	if list := mustAccounts(t, e, "accounts.list", ``); list["current"] != nil {
		t.Fatalf("开始登录后还登录着：%v", list)
	}

	// 没有 #：核心直接退回，不交给登录命令
	_, err := callAccounts(t, e, "accounts.login_code", `{"code":"abc"}`)
	if loginCode(t, err) != acctrpc.CodeLoginIncomplete {
		t.Fatalf("没有 # 的码：%v", err)
	}
	// 交成功
	got := mustAccounts(t, e, "accounts.login_code", `{"code":" good#code \n"}`)
	if got["name"] != "claude-b" {
		t.Fatalf("登录成功：%v", got)
	}
	if e.ClaudeLogin.Active() || !(acctrpc.Handler{Resolver: harness.AccountsResolver(e)}).Idle() {
		t.Fatal("登录完了还挂着")
	}
	list := mustAccounts(t, e, "accounts.list", ``)
	if currentName(list) != "claude-b" || len(list["accounts"].([]any)) != 2 {
		t.Fatalf("登录后的账号：%v", list)
	}
	if _, err := callAccounts(t, e, "accounts.login_code", `{"code":"good#code"}`); loginCode(t, err) != acctrpc.CodeNoLogin {
		t.Fatalf("登录结束后再交码：%v", err)
	}
}

func TestAccountsLoginRejected(t *testing.T) {
	e := accountsHome(t)
	fakeLoginClaude(t, e)
	t.Cleanup(e.ClaudeLogin.Cancel)

	mustAccounts(t, e, "accounts.login_start", ``)
	_, err := callAccounts(t, e, "accounts.login_code", `{"code":"bad#code"}`)
	if code := loginCode(t, err); err == nil || code == acctrpc.CodeLoginIncomplete || code == acctrpc.CodeNoLogin || !strings.Contains(err.Error(), "未被接受") {
		t.Fatalf("码不对：%v", err)
	}
	if e.ClaudeLogin.Active() {
		t.Fatal("登录命令退出后还挂着")
	}

	// 取消：登录命令结束，再交码时说登录已经结束
	mustAccounts(t, e, "accounts.login_start", ``)
	mustAccounts(t, e, "accounts.login_cancel", ``)
	if e.ClaudeLogin.Active() {
		t.Fatal("取消后还挂着")
	}
	if _, err := callAccounts(t, e, "accounts.login_code", `{"code":"good#code"}`); loginCode(t, err) != acctrpc.CodeNoLogin {
		t.Fatalf("取消后交码：%v", err)
	}
}

// accounts.logout 在登录 shell 里跑 claude auth logout；它失败时出错带着它说的话。
func TestAccountsLogout(t *testing.T) {
	e := accountsHome(t)
	t.Setenv("PATH", "/usr/bin:/bin")
	bin := filepath.Join(e.Home, ".local/bin")
	if err := os.MkdirAll(bin, 0o755); err != nil {
		t.Fatal(err)
	}
	fake := func(script string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(bin, "claude"), []byte("#!/bin/bash\n"+script), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	creds := filepath.Join(e.Home, ".claude", ".credentials.json")
	fake(`[ "$1 $2" = "auth logout" ] || { echo "参数不对：$*" >&2; exit 2; }
rm -f "$HOME/.claude/.credentials.json"
echo "Successfully logged out from your Anthropic account."
`)
	mustAccounts(t, e, "accounts.logout", ``)
	if _, err := os.Stat(creds); !os.IsNotExist(err) {
		t.Fatalf("退出登录后凭据还在：%v", err)
	}
	fake(`echo "Failed to log out: disk full" >&2; exit 1
`)
	if _, err := callAccounts(t, e, "accounts.logout", ``); err == nil || !strings.Contains(err.Error(), "disk full") {
		t.Fatalf("没退成时的出错：%v", err)
	}
}

func TestClaudeLoginArgsAndOptions(t *testing.T) {
	for _, tc := range []struct {
		name    string
		opts    acctrpc.ClaudeLoginOptions
		want    []string
		wantErr bool
	}{
		{"默认走 claudeai", acctrpc.ClaudeLoginOptions{}, []string{"login", "--claudeai"}, false},
		{"显式 claudeai", acctrpc.ClaudeLoginOptions{Method: "claudeai"}, []string{"login", "--claudeai"}, false},
		{"console 登录", acctrpc.ClaudeLoginOptions{Method: "console"}, []string{"login", "--console"}, false},
		{"sso 登录", acctrpc.ClaudeLoginOptions{Method: "SSO"}, []string{"login", "--sso"}, false},
		{"附带邮箱", acctrpc.ClaudeLoginOptions{Method: "sso", Email: "user@example.com"}, []string{"login", "--sso", "--email", "user@example.com"}, false},
		{"仅指定邮箱仍走默认 claudeai", acctrpc.ClaudeLoginOptions{Email: "user@example.com"}, []string{"login", "--claudeai", "--email", "user@example.com"}, false},
		{"不支持的方式", acctrpc.ClaudeLoginOptions{Method: "unknown"}, nil, true},
	} {
		got, err := acctrpc.ClaudeLoginArgs(tc.opts)
		if (err != nil) != tc.wantErr {
			t.Errorf("%s: err = %v, wantErr = %v", tc.name, err, tc.wantErr)
			continue
		}
		if !slices.Equal(got, tc.want) {
			t.Errorf("%s: got %v, want %v", tc.name, got, tc.want)
		}
	}

	// 验证透传给假 claude 的真实参数，且非法方式在 Prepare 阶段即拦截、不动在用登录
	e := accountsHome(t)
	t.Setenv("PATH", "/usr/bin:/bin")
	bin := filepath.Join(e.Home, ".local/bin")
	if err := os.MkdirAll(bin, 0o755); err != nil {
		t.Fatal(err)
	}
	argsLog := filepath.Join(e.Home, "login.args")
	script := `#!/bin/bash
printf '%s\n' "$@" > "$HOME/login.args"
echo "https://console.anthropic.com/oauth/authorize?state=fake"
printf "Paste code here if prompted > "
read -r _
exit 0
`
	if err := os.WriteFile(filepath.Join(bin, "claude"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}

	host := &accounts.Host{Home: e.Tilde(), Gate: e.AccountGate}
	badHooks := acctrpc.ClaudeLoginHooksWithOptions(e.Home, host, acctrpc.ClaudeLoginOptions{Method: "invalid"})
	if _, err := badHooks.Prepare(context.Background()); err == nil {
		t.Fatal("不支持的登录方式应在 Prepare 报错")
	}

	t.Cleanup(e.ClaudeLogin.Cancel)
	hooks := acctrpc.ClaudeLoginHooksWithOptions(e.Home, host, acctrpc.ClaudeLoginOptions{Method: "console", Email: "dev@example.com"})
	res, err := e.ClaudeLogin.Start(context.Background(), hooks, clilogin.Timeouts{})
	if err != nil {
		t.Fatalf("启动 console 登录失败：%v", err)
	}
	if !strings.Contains(res["url"], "console.anthropic.com") {
		t.Fatalf("授权网址不对：%s", res["url"])
	}
	rawArgs, err := os.ReadFile(argsLog)
	if err != nil {
		t.Fatal(err)
	}
	gotArgs := strings.Split(strings.TrimSpace(string(rawArgs)), "\n")
	wantArgs := []string{"auth", "login", "--console", "--email", "dev@example.com"}
	if !slices.Equal(gotArgs, wantArgs) {
		t.Fatalf("传给 claude 的参数 = %v，期望 %v", gotArgs, wantArgs)
	}
}

// 登录收尾记下新号时：核心经 harness.WatchLogins 记一条 login 切换日志（before 是开始登录前在用的号）、
// 通知额度推送，推送里的 login 报的是 accounts.login_start 结果里那次登录的 id。
func TestAccountsLoginSavedNotifiesAndLogs(t *testing.T) {
	e := accountsHome(t)
	fakeLoginClaude(t, e)
	t.Cleanup(e.ClaudeLogin.Cancel)
	changed := make(chan string, 4)
	harness.WatchLogins(e, func(h string) { changed <- h })

	start := mustAccounts(t, e, "accounts.login_start", ``)
	id, _ := start["id"].(string)
	if id == "" {
		t.Fatalf("开始登录的结果没有 id：%v", start)
	}
	if got := mustAccounts(t, e, "accounts.login_code", `{"code":"good#code"}`); got["name"] != "claude-b" {
		t.Fatalf("登录成功：%v", got)
	}
	select {
	case h := <-changed:
		if h != "claude" {
			t.Fatalf("通知的工具 = %q", h)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("登录收尾后没通知额度推送")
	}
	var last clilogin.Saved
	for _, b := range harness.QuotaBackends(e) {
		if b.Harness == "claude" {
			last = b.LastLogin()
		}
	}
	if last.ID != id || last.Name != "claude-b" {
		t.Fatalf("额度推送里的登录 = %+v, want id %s claude-b", last, id)
	}
	w := acctrpc.NewQuotaWatch(harness.QuotaBackends(e), func(name string) string { return harness.For(name).Name() })
	if push := w.Snapshot("claude"); push.Login == nil || *push.Login != last {
		t.Fatalf("额度推送 = %+v", push)
	}
	entries, _, err := acctlog.ReadSwitches(acctlog.DataDir(e.Home), acctlog.ToolClaude)
	if err != nil {
		t.Fatal(err)
	}
	var logins []acctlog.SwitchEntry
	for _, s := range entries {
		if s.Action == "login" {
			logins = append(logins, s)
		}
	}
	if len(logins) != 1 || logins[0].Account != "claude-b" || logins[0].Before != "claude-a" {
		t.Fatalf("切换日志里的登录：%+v", logins)
	}
}
