package main

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"syscall"

	"github.com/dzshzx/Zeta/helper/accounts"
	"github.com/dzshzx/Zeta/helper/clilogin"
	"github.com/dzshzx/Zeta/helper/locales"
)

// 在这台主机上登录一个新的 Claude 账号（accounts.login_start、accounts.login_code、accounts.login_cancel，见 docs/core.md
// 「账号与额度」）。`claude auth login` 不要终端：它打印授权网址，再从标准输入读授权码。核心起它、把网址交给客户端，
// 客户端只管打开网址、收用户贴回来的授权码，手机版和桌面版共用这一份。
//
// 实测（Claude Code 2.1.330）：网址在标准输出「If the browser didn't open, visit:」的下一行，之后是不换行的提示
// 「Paste code here if prompted > 」；授权码少了 # 和后半段时它在错误输出报错一句、接着等输入；完整却不对的码让它
// 在错误输出说「Couldn't log in: That code wasn't accepted…」并以 1 退出；对的码以 0 退出，登录状态已经写好。
// 它还会用环境变量 BROWSER 指的程序去打开网页，所以起它时把 BROWSER 设成 true，主机上不弹浏览器。

// 交授权码时认得出的出错代号（客户端据此决定是留在输入框还是回到开始）。
const (
	codeLoginIncomplete = clilogin.CodeIncomplete
	codeNoLogin         = clilogin.CodeNoLogin
)

// claudeLoginOptions 是 claude auth login 的可选登录方式参数（对应 --claudeai / --console / --sso / --email）。
// 零值对应默认的 --claudeai 订阅登录。
type claudeLoginOptions struct {
	Method string
	Email  string
}

// claudeLoginArgs 把登录选项转成 claude auth 的参数列表（以 "login" 开头）；不支持的方式返回错误。
func claudeLoginArgs(opts claudeLoginOptions) ([]string, error) {
	args := []string{"login"}
	switch strings.ToLower(strings.TrimSpace(opts.Method)) {
	case "", "claudeai":
		args = append(args, "--claudeai")
	case "console":
		args = append(args, "--console")
	case "sso":
		args = append(args, "--sso")
	default:
		return nil, fmt.Errorf("不支持的登录方式：%s", opts.Method)
	}
	if email := strings.TrimSpace(opts.Email); email != "" {
		args = append(args, "--email", email)
	}
	return args, nil
}

func claudeLoginHooks(e *env, h *accounts.Host) clilogin.Hooks {
	return claudeLoginHooksWithOptions(e, h, claudeLoginOptions{})
}

func claudeLoginHooksWithOptions(e *env, h *accounts.Host, opts claudeLoginOptions) clilogin.Hooks {
	args, argsErr := claudeLoginArgs(opts)
	return clilogin.Hooks{
		Prepare: func(ctx context.Context) (string, error) {
			if argsErr != nil {
				return "", argsErr
			}
			return h.PrepareLogin(ctx)
		},
		Command: func() *exec.Cmd {
			cmd := claudeAuth(context.Background(), e, args...)
			// BROWSER：claude auth login 用它打开授权网页（实测 2.1.330 认它）。网页要在客户端那边打开，主机上有图形界面时也别弹
			cmd.Env = append(cmd.Env, "BROWSER=true")
			cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
			return cmd
		},
		ValidateCode: func(code string) error {
			if !strings.Contains(code, "#") {
				return errLoginIncomplete
			}
			return nil
		},
		ExplainError: explainLogin,
		Finish:       func(ctx context.Context, _ string) (string, error) { return h.Save(ctx) },
	}
}

// claudeAuth 是在登录 shell 里跑 claude auth <args...> 的命令（同 claudeCommand 的环境）：工作目录和 HOME 是 e 的家目录，
// PATH 补上 ~/.local/bin；ctx 结束时结束它。参数经 "$@" 透传，避免拼接 shell 字符串。
func claudeAuth(ctx context.Context, e *env, args ...string) *exec.Cmd {
	home := cmp.Or(e.home, "/")
	argv := append([]string{"-lc", `PATH="$PATH:$HOME/.local/bin"; exec claude auth "$@"`, "zeta-claude-auth"}, args...)
	cmd := exec.CommandContext(ctx, "bash", argv...)
	cmd.Dir = home
	cmd.Env = append(os.Environ(), "HOME="+home)
	return cmd
}

var errLoginIncomplete = locales.Err("errLoginIncomplete")

// explainLogin 把登录命令几句常见的英文提示换成核心文字表里的话（按客户端的语言出字），别的原样给出。
func explainLogin(line string) error {
	switch {
	case strings.Contains(line, "full code"):
		return errLoginIncomplete
	case strings.Contains(line, "wasn't accepted"):
		return locales.Err("errLoginRejected")
	}
	return errors.New(line)
}

// logoutClaude 在登录 shell 里跑 claude auth logout（claudeAuth），退出这台主机上在用的 Claude 账号登录（accounts.logout）。
func logoutClaude(ctx context.Context, e *env) error {
	if out, err := claudeAuth(ctx, e, "logout").CombinedOutput(); err != nil {
		return locales.Err("errLogout", "detail", cmp.Or(strings.TrimSpace(string(out)), err.Error()))
	}
	return nil
}
