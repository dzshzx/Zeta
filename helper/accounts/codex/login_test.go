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
		// 非阻塞打开：假进程已不在读时立刻失败，不让请求挂住整个测试。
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

	// 贴了别次登录的回调网址：回调服务拒收，登录仍在等。
	_, err = host.LoginSubmit(ctx, "http://localhost:1455/auth/callback?code=old&state=other")
	var p LoginProblem
	if !errors.As(err, &p) || p.Code() != CodeLoginIncomplete {
		t.Fatalf("旧回调网址应以 %s 拒收，得到 %v", CodeLoginIncomplete, err)
	}
	if !host.LoginActive() {
		t.Fatal("state 不符后登录应仍在进行")
	}

	// 只贴授权码：用本次授权网址里的 state 补全后转给回调服务。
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
	// 贴回网址的主机不被请求，只取其中的 code 与 state。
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
	// 用户拒绝授权的回调网址把 error 转给回调服务，由 codex login 报出原因；其他参数的编码错误不影响。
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
	// 回调服务已随登录进程退出：连接被拒，按普通错误交给登录流程结束本次登录。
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
	// 提交请求被取消：回调可能已送达，不结束登录，交给登录进程的退出结果决定。
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := deliverCallback(ctx, gone, "c"); err != nil {
		t.Fatalf("请求被取消应返回 nil，得到 %v", err)
	}
}

func TestExplainCodexLoginTokenExchangeFailed(t *testing.T) {
	// codex-cli 0.175 授权码无效时打印的原文。
	got := explainCodexLogin("Error logging in: Token exchange failed: token endpoint returned status 401 Unauthorized")
	if got.Error() != locales.Err("errLoginRejected").Error() {
		t.Fatalf("explain = %v", got)
	}
}
