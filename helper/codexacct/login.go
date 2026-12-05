package codexacct

import (
	"cmp"
	"context"
	"errors"
	"os"
	"os/exec"
	"regexp"
	"strings"
	"syscall"
	"time"

	"github.com/dzshzx/Zeta/helper/clilogin"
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

// LoginCommandFunc 生成执行 `codex login` 的子进程；单测可替换。
var LoginCommandFunc = defaultLoginCommand

func defaultLoginCommand(home string) *exec.Cmd {
	if home == "" {
		home = "/"
	}
	// 无浏览器/远程主机使用 --device-auth 设备码授权流，避免卡在 localhost 回调服务器。
	cmd := exec.Command("bash", "-lc", `export PATH="$PATH:$HOME/.local/bin"; BROWSER=true exec "${ZETA_CODEX_BIN:-codex}" login --device-auth`)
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

// APIKeyLoginCommandFunc 生成执行 `codex login --with-api-key` 的子进程；单测可替换。
var APIKeyLoginCommandFunc = defaultAPIKeyLoginCommand

func defaultAPIKeyLoginCommand(ctx context.Context, home string) *exec.Cmd {
	if home == "" {
		home = "/"
	}
	cmd := exec.CommandContext(ctx, "bash", "-lc", `export PATH="$PATH:$HOME/.local/bin"; exec "${ZETA_CODEX_BIN:-codex}" login --with-api-key`)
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
		ExtractURL: func(text string) string {
			return cmp.Or(openaiAuthURL.FindString(text), anyHTTPSURL.FindString(text))
		},
		ScanStderrURL: true,
		ExplainError:  explainCodexLogin,
		Finish:        func(_ context.Context, name string) (string, error) { return h.finishLogin(name) },
		OnAbort:       h.restorePendingLogin,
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
		h.restorePendingLogin()
		return nil, locales.Err("errLoginRejected")
	}
	saved, err := h.finishLogin(name)
	if err != nil {
		h.restorePendingLogin()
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

func explainCodexLogin(line string) error {
	lower := strings.ToLower(line)
	if strings.Contains(lower, "invalid") || strings.Contains(lower, "rejected") {
		return locales.Err("errLoginRejected")
	}
	return errors.New(line)
}
