package codex

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"sync"
	"syscall"
	"testing"

	"github.com/dzshzx/Zeta/helper/accounts"
	"github.com/dzshzx/Zeta/helper/locales"
)

// 假 codex login 的回调服务：行为照 codex-cli 0.175 实测，state 不符回 400 且继续等；
// state 相符时通知假进程写入登录文件并以 0 退出。
func TestLoginForwardsPastedCallbackToLocalServer(t *testing.T) {
	home := t.TempDir()
	fifo := filepath.Join(t.TempDir(), "done")
	if err := syscall.Mkfifo(fifo, 0o600); err != nil {
		t.Fatal(err)
	}
	const state = "state-this-login"
	var mu sync.Mutex
	var gotCodes []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/auth/callback" || r.URL.Query().Get("state") != state {
			http.Error(w, "state mismatch", http.StatusBadRequest)
			return
		}
		mu.Lock()
		gotCodes = append(gotCodes, r.URL.Query().Get("code"))
		mu.Unlock()
		f, err := os.OpenFile(fifo, os.O_WRONLY|syscall.O_NONBLOCK, 0)
		if err != nil {
			t.Error(err)
			return
		}
		_, _ = f.WriteString("ok\n")
		_ = f.Close()
		w.WriteHeader(http.StatusFound)
	}))
	t.Cleanup(srv.Close)

	authURL := "https://auth.openai.com/oauth/authorize?" + url.Values{
		"redirect_uri": {srv.URL + "/auth/callback"},
		"state":        {state},
	}.Encode()
	orig := LoginCommandFunc
	t.Cleanup(func() { LoginCommandFunc = orig })
	LoginCommandFunc = func(h string) *exec.Cmd {
		script := `printf 'navigate to this URL to authenticate:\n\n%s\n\n' "$1"; IFS= read -r _ < "$2"; ` +
			`mkdir -p "$HOME/.codex" && printf '{"auth_mode":"chatgpt","tokens":{"access_token":"dummy"}}' > "$HOME/.codex/auth.json"`
		cmd := exec.Command("bash", "-c", script, "_", authURL, fifo)
		cmd.Env = append(os.Environ(), "HOME="+h)
		cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
		return cmd
	}

	host := NewHost(home, "zh-Hans", "zeta-test", accounts.NewGate(), nil, nil)
	t.Cleanup(host.LoginCancel)
	ctx := context.Background()
	res, err := host.LoginStart(ctx)
	if err != nil {
		t.Fatalf("LoginStart: %v", err)
	}
	if m, _ := res.(map[string]string); m["url"] != authURL {
		t.Fatalf("url = %v, want %s", res, authURL)
	}

	_, err = host.LoginSubmit(ctx, "http://localhost:1455/auth/callback?code=old&state=other")
	var p LoginProblem
	if !errors.As(err, &p) || p.Code() != CodeLoginIncomplete {
		t.Fatalf("旧回调网址应以 %s 拒收，得到 %v", CodeLoginIncomplete, err)
	}
	if !host.LoginActive() {
		t.Fatal("state 不符后登录应仍在进行")
	}

	res, err = host.LoginSubmit(ctx, "  code-ok  ")
	if err != nil {
		t.Fatalf("LoginSubmit: %v", err)
	}
	if m, _ := res.(map[string]string); m["name"] == "" {
		t.Fatalf("应归档出账号名，得到 %v", res)
	}
	mu.Lock()
	defer mu.Unlock()
	if len(gotCodes) != 1 || gotCodes[0] != "code-ok" {
		t.Fatalf("回调服务收到的授权码 = %q", gotCodes)
	}
}

func TestDeliverCallbackUsesPastedCodeAndState(t *testing.T) {
	var got url.Values
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got = r.URL.Query()
	}))
	t.Cleanup(srv.Close)
	authURL := "https://auth.openai.com/oauth/authorize?" + url.Values{
		"redirect_uri": {srv.URL + "/auth/callback"},
		"state":        {"s1"},
	}.Encode()
	if err := deliverCallback(context.Background(), authURL, "http://evil.example/auth/callback?code=c2&state=s2#frag"); err != nil {
		t.Fatal(err)
	}
	if got.Get("code") != "c2" || got.Get("state") != "s2" {
		t.Fatalf("query = %v", got)
	}
	var p LoginProblem
	if err := deliverCallback(context.Background(), authURL, "http://127.0.0.1:1455/auth/callback?code=&state=s1"); !errors.As(err, &p) || p.Code() != CodeLoginIncomplete {
		t.Fatalf("缺 code 的网址应以 %s 拒收，得到 %v", CodeLoginIncomplete, err)
	}
	if err := deliverCallback(context.Background(), authURL, "http://127.0.0.1:1455/auth/callback?error=access_denied&error_description=User+denied&scope=a%zz"); err != nil {
		t.Fatal(err)
	}
	if got.Get("error") != "access_denied" || got.Get("error_description") != "User denied" || got.Get("state") != "s1" || got.Has("code") || got.Has("scope") {
		t.Fatalf("query = %v", got)
	}
}

func TestDeliverCallbackOnlyToLoopbackAndRefusedMeansExited(t *testing.T) {
	for redirect, ok := range map[string]bool{
		"http://127.0.0.1:1455/auth/callback":   true,
		"http://localhost:1455/auth/callback":   true,
		"http://[::1]:1455/auth/callback":       true,
		"http://example.com/auth/callback":      false,
		"https://127.0.0.1:1455/auth/callback":  false,
		"http://127.0.0.1.example.com/callback": false,
	} {
		auth := "https://auth.openai.com/oauth/authorize?" + url.Values{"redirect_uri": {redirect}}.Encode()
		if _, _, err := callbackTarget(auth); (err == nil) != ok {
			t.Errorf("callbackTarget(%s) err = %v, 应接受 = %v", redirect, err, ok)
		}
	}
	srv := httptest.NewServer(http.NotFoundHandler())
	gone := "https://auth.openai.com/oauth/authorize?" + url.Values{
		"redirect_uri": {srv.URL + "/auth/callback"}, "state": {"s"},
	}.Encode()
	srv.Close()
	err := deliverCallback(context.Background(), gone, "c")
	var p LoginProblem
	if err == nil || errors.As(err, &p) {
		t.Fatalf("连接被拒应返回普通错误，得到 %v", err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := deliverCallback(ctx, gone, "c"); err != nil {
		t.Fatalf("请求被取消应返回 nil，得到 %v", err)
	}
}

func TestExplainCodexLoginTokenExchangeFailed(t *testing.T) {
	got := explainCodexLogin("Error logging in: Token exchange failed: token endpoint returned status 401 Unauthorized")
	if got.Error() != locales.Err("errLoginRejected").Error() {
		t.Fatalf("explain = %v", got)
	}
}

func TestDefaultLoginCommandsProcessGroupSetup(t *testing.T) {
	home := t.TempDir()
	cmd := defaultLoginCommand(home)
	if cmd.SysProcAttr == nil || !cmd.SysProcAttr.Setpgid {
		t.Fatalf("defaultLoginCommand 必须启用 Setpgid")
	}
	if cmd.Cancel != nil {
		t.Fatalf("defaultLoginCommand 使用无 context 的 exec.Command，不可设置 Cancel")
	}

	apiCmd := defaultAPIKeyLoginCommand(context.Background(), home)
	if apiCmd.SysProcAttr == nil || !apiCmd.SysProcAttr.Setpgid || apiCmd.Cancel == nil {
		t.Fatalf("defaultAPIKeyLoginCommand 必须配置进程组与 Cancel")
	}
}
