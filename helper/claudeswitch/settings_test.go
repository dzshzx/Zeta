package claudeswitch

import (
	"path/filepath"
	"testing"
)

// claude-switch settings 按本进程的环境打该带的设置文件，不该带时什么都不打；都退出 0，读不了 /proc 也不碍事。
func TestSettingsCommandPrintsTheLaunchSettings(t *testing.T) {
	t.Setenv("CLAUDE_CONFIG_DIR", "")
	t.Setenv("ANTHROPIC_BASE_URL", "")
	e := setup(t)
	e.proc = filepath.Join(e.home, "no-proc")
	if out := e.ok("settings"); out != "" {
		t.Errorf("在用账号时打了 %q", out)
	}
	settings := e.target("gateway", gatewaySettings)
	e.writeText(filepath.Join(e.state, "current"), "gateway\n")
	if out := e.ok("settings"); out != settings+"\n" {
		t.Errorf("在用目标时打了 %q", out)
	}
	t.Setenv("ANTHROPIC_BASE_URL", "https://own.example.com")
	if out := e.ok("settings"); out != "" {
		t.Errorf("环境里配了地址时打了 %q", out)
	}
	t.Setenv("ANTHROPIC_BASE_URL", "")
	t.Setenv("CLAUDE_CONFIG_DIR", "~/.claude-other")
	e.writeText(filepath.Join(e.home, ".claude-other/settings.json"), `{"env":{"ANTHROPIC_BASE_URL":"https://own.example.com"}}`)
	if out := e.ok("settings"); out != "" {
		t.Errorf("另设的配置目录里配了地址时打了 %q", out)
	}
	if e.stderr != "" {
		t.Errorf("标准错误：%q", e.stderr)
	}
}

// settings 是子命令，不能当名字。
func TestSettingsIsNotAName(t *testing.T) {
	t.Parallel()
	e := setup(t)
	e.target("settings", gatewaySettings)
	if code := e.run("add", "settings"); code != 2 {
		t.Errorf("add settings 退出 %d", code)
	}
}

func TestCurrentAccountID(t *testing.T) {
	t.Parallel()
	e := setup(t)
	if got := CurrentAccountID(e.home); got != "uuid-a" {
		t.Errorf("CurrentAccountID = %q, want uuid-a", got)
	}
	if got := CurrentAccountID(t.TempDir()); got != "" {
		t.Errorf("未登录目录 CurrentAccountID = %q, want empty", got)
	}
}
