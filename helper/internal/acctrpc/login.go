package acctrpc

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
	"github.com/dzshzx/Zeta/helper/harnessdef"
	"github.com/dzshzx/Zeta/helper/locales"
)

const (
	CodeLoginIncomplete = clilogin.CodeIncomplete
	CodeNoLogin         = clilogin.CodeNoLogin
)

// ClaudeLoginOptions 是 claude auth login 的可选登录方式参数（对应 --claudeai / --console / --sso / --email）。
type ClaudeLoginOptions struct {
	Method string
	Email  string
}

// ClaudeLoginArgs 把登录选项转成 claude auth 的参数列表（以 "login" 开头）；不支持的方式返回错误。
func ClaudeLoginArgs(opts ClaudeLoginOptions) ([]string, error) {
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

func ClaudeLoginHooks(home string, h *accounts.Host) clilogin.Hooks {
	return ClaudeLoginHooksWithOptions(home, h, ClaudeLoginOptions{})
}

func ClaudeLoginHooksWithOptions(home string, h *accounts.Host, opts ClaudeLoginOptions) clilogin.Hooks {
	args, argsErr := ClaudeLoginArgs(opts)
	return clilogin.Hooks{
		Prepare: func(ctx context.Context) (string, error) {
			if argsErr != nil {
				return "", argsErr
			}
			return h.PrepareLogin(ctx)
		},
		Command: func() *exec.Cmd {
			cmd := claudeAuth(context.Background(), home, args...)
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

func claudeAuth(ctx context.Context, home string, args ...string) *exec.Cmd {
	home = cmp.Or(home, "/")
	argv := append([]string{"-lc", harnessdef.ShellPath + `exec ` + harnessdef.ClaudeBin + ` auth "$@"`, "zeta-claude-auth"}, args...)
	cmd := exec.CommandContext(ctx, "bash", argv...)
	cmd.Dir = home
	cmd.Env = append(os.Environ(), "HOME="+home)
	return cmd
}

var errLoginIncomplete = locales.Err("errLoginIncomplete")

func explainLogin(line string) error {
	switch {
	case strings.Contains(line, "full code"):
		return errLoginIncomplete
	case strings.Contains(line, "wasn't accepted"):
		return locales.Err("errLoginRejected")
	}
	return errors.New(line)
}

// LogoutClaude 在登录 shell 里跑 claude auth logout，退出这台主机上在用的 Claude 账号登录。
func LogoutClaude(ctx context.Context, home string) error {
	if out, err := claudeAuth(ctx, home, "logout").CombinedOutput(); err != nil {
		return locales.Err("errLogout", "detail", cmp.Or(strings.TrimSpace(string(out)), err.Error()))
	}
	return nil
}
