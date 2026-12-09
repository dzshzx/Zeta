package codex

import (
	"cmp"
	"context"
	"errors"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"regexp"
	"strings"
	"syscall"
	"time"

	"github.com/dzshzx/Zeta/helper/clilogin"
	"github.com/dzshzx/Zeta/helper/harnessdef"
	"github.com/dzshzx/Zeta/helper/locales"
)

const (
	CodeLoginIncomplete = clilogin.CodeIncomplete
	CodeNoLogin         = clilogin.CodeNoLogin
)

var (
	loginURLWait    = clilogin.DefaultURLWait
	loginCodeWait   = clilogin.DefaultCodeWait
	loginLife       = clilogin.DefaultLife
	complaintSettle = clilogin.DefaultComplaintSettle
)

var (
	openaiAuthURL = regexp.MustCompile(`https://auth\.openai\.com/\S+`)
	anyHTTPSURL   = regexp.MustCompile(`https://\S+`)
)

// LoginCommandFunc 生成执行 `codex login` 的子进程；单元测试可替换。
var LoginCommandFunc = defaultLoginCommand

func defaultLoginCommand(home string) *exec.Cmd {
	if home == "" {
		home = "/"
	}
	// codex login 在本机起回调服务并打印授权网址；用户在任意设备上登录后把跳转到的回调网址贴回，
	// 由 deliverCallback 在本机请求该回调服务完成登录。
	cmd := exec.Command("bash", "-lc", harnessdef.ShellPath+`BROWSER=true exec `+harnessdef.CodexBin+` login`)
	cmd.Dir = home
	env := make([]string, 0, len(os.Environ())+3)
	for _, kv := range os.Environ() {
		if !strings.HasPrefix(kv, "HOME=") && !strings.HasPrefix(kv, "CODEX_HOME=") && !strings.HasPrefix(kv, "BROWSER=") {
			env = append(env, kv)
		}
	}
	cmd.Env = append(env, "HOME="+home, "CODEX_HOME="+CodexDir(home), "BROWSER=true")
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	return cmd
}

// APIKeyLoginCommandFunc 生成执行 `codex login --with-api-key` 的子进程；单元测试可替换。
var APIKeyLoginCommandFunc = defaultAPIKeyLoginCommand

func defaultAPIKeyLoginCommand(ctx context.Context, home string) *exec.Cmd {
	if home == "" {
		home = "/"
	}
	cmd := exec.CommandContext(ctx, "bash", "-lc", harnessdef.ShellPath+`exec `+harnessdef.CodexBin+` login --with-api-key`)
	cmd.Dir = home
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error {
		if cmd.Process != nil {
			return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
		}
		return nil
	}
	cmd.WaitDelay = time.Second
	env := make([]string, 0, len(os.Environ())+2)
	for _, kv := range os.Environ() {
		if !strings.HasPrefix(kv, "HOME=") && !strings.HasPrefix(kv, "CODEX_HOME=") {
			env = append(env, kv)
		}
	}
	cmd.Env = append(env, "HOME="+home, "CODEX_HOME="+CodexDir(home))
	return cmd
}

// LoginProblem 是带协议错误代号的登录错误。
type LoginProblem = clilogin.Problem

// LoginFlow 管理单个正在进行的 Codex 远程登录流程。
type LoginFlow struct {
	flow clilogin.Flow
}

// Active 判断当前是否有正在等待输入的登录子进程。
func (f *LoginFlow) Active() bool {
	if f == nil {
		return false
	}
	return f.flow.Active()
}

// Start 归档现有登录并启动 `codex login`，返回 `{url, name}`。
func (f *LoginFlow) Start(ctx context.Context, h *Host) (map[string]string, error) {
	return f.flow.Start(ctx, clilogin.Hooks{
		Prepare: h.PrepareLogin,
		Command: func() *exec.Cmd { return LoginCommandFunc(h.Home) },
		ValidateCode: func(code string) error {
			if code == "" {
				return locales.Err("errCodexLoginCodeEmpty")
			}
			return nil
		},
		Deliver: deliverCallback,
		ExtractURL: func(text string) string {
			return cmp.Or(openaiAuthURL.FindString(text), anyHTTPSURL.FindString(text))
		},
		ScanStderrURL: true,
		ExplainError:  explainCodexLogin,
		Finish:        h.FinishLogin,
		OnAbort:       h.RestorePendingLogin,
	}, clilogin.Timeouts{
		URLWait:         loginURLWait,
		CodeWait:        loginCodeWait,
		Life:            loginLife,
		ComplaintSettle: complaintSettle,
	})
}

// Submit 向等待中的登录流程提交授权码、回调地址或 OpenAI API Key（sk- 开头走 --with-api-key），
// 成功后归档为新账号并返回 `{name}`。
func (f *LoginFlow) Submit(ctx context.Context, h *Host, code string) (map[string]string, error) {
	trimmed := strings.TrimSpace(code)
	if strings.HasPrefix(trimmed, "sk-") && h != nil {
		return f.submitAPIKey(ctx, h, trimmed)
	}
	return f.flow.Submit(ctx, code)
}

func (f *LoginFlow) submitAPIKey(ctx context.Context, h *Host, apiKey string) (map[string]string, error) {
	if strings.ContainsAny(apiKey, "\r\n") {
		return nil, locales.Err("errLoginRejected")
	}
	f.Cancel()
	name, err := h.PrepareLogin(ctx)
	if err != nil {
		return nil, err
	}
	runCtx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	cmd := APIKeyLoginCommandFunc(runCtx, h.Home)
	cmd.Stdin = strings.NewReader(apiKey + "\n")
	if err := cmd.Run(); err != nil {
		h.RestorePendingLogin()
		return nil, locales.Err("errLoginRejected")
	}
	saved, err := h.FinishLogin(ctx, name)
	if err != nil {
		h.RestorePendingLogin()
		return nil, err
	}
	return map[string]string{"name": saved}, nil
}

// Cancel 终止正在进行的登录流程，并恢复登录前活跃的账号或中转。
func (f *LoginFlow) Cancel() {
	if f == nil {
		return
	}
	f.flow.Cancel()
}

// callbackClient 请求本机 codex login 的回调服务；不跟随跳转，回调处理完成即返回。
var callbackClient = &http.Client{
	Timeout:       30 * time.Second,
	CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
}

// deliverCallback 把用户贴回的回调网址或授权码转给本机 codex login 的回调服务。
// 回调地址与缺省的 state 取自本次授权网址，不用贴回网址里的主机，只转发其中的 code 与 state。
func deliverCallback(ctx context.Context, authURL, input string) error {
	auth, err := url.Parse(authURL)
	if err != nil {
		return err
	}
	aq := auth.Query()
	redirect := aq.Get("redirect_uri")
	if redirect == "" {
		return errors.New("authorization URL has no redirect_uri")
	}
	code, state := input, aq.Get("state")
	if strings.Contains(input, "code=") {
		raw := input
		if _, after, ok := strings.Cut(raw, "?"); ok {
			raw = after
		}
		raw, _, _ = strings.Cut(raw, "#")
		q, err := url.ParseQuery(raw)
		if err != nil || q.Get("code") == "" {
			return LoginProblem{ErrCode: CodeLoginIncomplete, Err: locales.Err("errCodexLoginCodeEmpty")}
		}
		code, state = q.Get("code"), cmp.Or(q.Get("state"), state)
	}
	target := redirect + "?" + url.Values{"code": {code}, "state": {state}}.Encode()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, target, nil)
	if err != nil {
		return err
	}
	resp, err := callbackClient.Do(req)
	if err != nil {
		return err
	}
	_ = resp.Body.Close()
	// 回调服务对 state 不符的请求回 400 并继续等待：多半贴了旧一次登录的网址。
	if resp.StatusCode == http.StatusBadRequest {
		return LoginProblem{ErrCode: CodeLoginIncomplete, Err: locales.Err("errCodexLoginStateMismatch")}
	}
	return nil
}

func explainCodexLogin(line string) error {
	lower := strings.ToLower(line)
	if strings.Contains(lower, "invalid") || strings.Contains(lower, "rejected") || strings.Contains(lower, "token exchange failed") {
		return locales.Err("errLoginRejected")
	}
	return errors.New(line)
}
