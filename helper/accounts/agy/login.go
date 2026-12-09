package agy

import (
	"cmp"
	"context"
	"errors"
	"os"
	"os/exec"
	"regexp"
	"strings"
	"syscall"

	"github.com/dzshzx/Zeta/helper/clilogin"
	"github.com/dzshzx/Zeta/helper/harnessdef"
	"github.com/dzshzx/Zeta/helper/locales"
)

// 登录错误代号（与 coreapi.CodeLoginIncomplete / CodeNoLogin 一致）。
const (
	CodeLoginIncomplete = clilogin.CodeIncomplete
	CodeNoLogin         = clilogin.CodeNoLogin
)

// 登录各步的时限；单元测试调短。
var (
	loginURLWait    = clilogin.DefaultURLWait
	loginCodeWait   = clilogin.DefaultCodeWait
	loginLife       = clilogin.DefaultLife
	complaintSettle = clilogin.DefaultComplaintSettle
)

var (
	googleAuthURL = regexp.MustCompile(`https://accounts\.google\.com/\S+`)
	anyHTTPSURL   = regexp.MustCompile(`https://\S+`)
)

// LoginCommandFunc 生成执行 `agy acp --login` 的子进程；单元测试可替换。
var LoginCommandFunc = defaultLoginCommand

func defaultLoginCommand(home string) *exec.Cmd {
	if home == "" {
		home = "/"
	}
	cmd := exec.Command("bash", "-lc", harnessdef.ShellPath+`BROWSER=true exec `+harnessdef.AgyBin+` acp --login`)
	cmd.Dir = home
	env := make([]string, 0, len(os.Environ())+2)
	for _, kv := range os.Environ() {
		if !strings.HasPrefix(kv, "HOME=") && !strings.HasPrefix(kv, "BROWSER=") {
			env = append(env, kv)
		}
	}
	cmd.Env = append(env, "HOME="+home, "BROWSER=true")
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	return cmd
}

// LoginProblem 是带协议错误代号的登录错误。
type LoginProblem = clilogin.Problem

// LoginFlow 管理单个正在进行的 Google OAuth 远程登录流程。
type LoginFlow struct {
	flow clilogin.Flow
}

// Active 判断当前是否有正在等待授权码的登录子进程。
func (f *LoginFlow) Active() bool {
	if f == nil {
		return false
	}
	return f.flow.Active()
}

// Start 归档现有登录并启动 `agy acp --login`，返回 `{url, name}`。
func (f *LoginFlow) Start(ctx context.Context, h *Host) (map[string]string, error) {
	return f.flow.Start(ctx, clilogin.Hooks{
		Prepare: h.PrepareLogin,
		Command: func() *exec.Cmd { return LoginCommandFunc(h.Home) },
		ValidateCode: func(code string) error {
			if code == "" {
				return locales.Err("errAgyLoginCodeEmpty")
			}
			return nil
		},
		ExtractURL: func(text string) string {
			return cmp.Or(googleAuthURL.FindString(text), anyHTTPSURL.FindString(text))
		},
		ScanStderrURL: true,
		ExplainError:  explainAgyLogin,
		Finish:        h.FinishLogin,
		OnAbort:       h.RestorePendingLogin,
	}, clilogin.Timeouts{
		URLWait:         loginURLWait,
		CodeWait:        loginCodeWait,
		Life:            loginLife,
		ComplaintSettle: complaintSettle,
	})
}

// Submit 向等待中的 `agy acp --login` 提交授权码或完整回调 URL，成功后归档为新账号并返回 `{name}`。
func (f *LoginFlow) Submit(ctx context.Context, _ *Host, code string) (map[string]string, error) {
	return f.flow.Submit(ctx, code)
}

// Flow 返回底下的登录状态机（挂收尾回调、读最近一次记下的新号用）。
func (f *LoginFlow) Flow() *clilogin.Flow {
	if f == nil {
		return nil
	}
	return &f.flow
}

// Cancel 终止正在进行的登录流程，并恢复登录前活跃的账号或中转；不等收尾做完。
func (f *LoginFlow) Cancel() {
	if f == nil {
		return
	}
	f.flow.Stop()
}

func explainAgyLogin(line string) error {
	lower := strings.ToLower(line)
	if strings.Contains(lower, "invalid") || strings.Contains(lower, "rejected") {
		return locales.Err("errLoginRejected")
	}
	return errors.New(line)
}
