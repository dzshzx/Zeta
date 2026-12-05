package claudecfg

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"strings"
	"time"

	"github.com/dzshzx/Zeta/helper/harnessdef"
	"github.com/dzshzx/Zeta/helper/locales"
)

// AgyPlugin 是 `agy plugin list --json` 返回的一条插件摘要。
type AgyPlugin struct {
	Name        string `json:"name"`
	Version     string `json:"version,omitempty"`
	Description string `json:"description,omitempty"`
	Enabled     bool   `json:"enabled"`
	Source      string `json:"source,omitempty"`
}

// runAgyPluginCmd 可在单元测试中替换，避免依赖宿主真实 `agy` 命令。
var runAgyPluginCmd = defaultRunAgyPluginCmd

func defaultRunAgyPluginCmd(ctx context.Context, home string, args ...string) ([]byte, error) {
	if home == "" {
		home = "/"
	}
	const script = `export PATH="$PATH:$HOME/.local/bin"; exec "${ZETA_AGY_BIN:-agy}" plugin "$@"`
	cmd := exec.CommandContext(ctx, "bash", append([]string{"-lc", script, "zeta"}, args...)...)
	env := make([]string, 0, len(os.Environ())+3)
	for _, kv := range os.Environ() {
		if strings.HasPrefix(kv, "HOME=") || strings.HasPrefix(kv, "BROWSER=") || strings.HasPrefix(kv, "ZETA_AGY_BIN=") {
			continue
		}
		env = append(env, kv)
	}
	env = append(env, "HOME="+home, "BROWSER=true")
	if bin := strings.TrimSpace(os.Getenv("ZETA_AGY_BIN")); bin != "" {
		env = append(env, "ZETA_AGY_BIN="+bin)
	}
	cmd.Env = env
	if st, err := os.Stat(home); err == nil && st.IsDir() {
		cmd.Dir = home
	} else {
		cmd.Dir = os.TempDir()
	}
	cmd.WaitDelay = 2 * time.Second
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	err := cmd.Run()
	if err != nil {
		msg := strings.TrimSpace(stderr.String())
		if msg == "" {
			msg = strings.TrimSpace(stdout.String())
		}
		if msg != "" {
			return nil, rawError(msg)
		}
		return nil, err
	}
	return stdout.Bytes(), nil
}

// ListPlugins 按 harness 隔离调用对应 CLI 获取已安装的插件清单。
func (s *Store) ListPlugins(ctx context.Context) ([]AgyPlugin, error) {
	switch s.Harness() {
	case harnessdef.Claude:
		return s.claudeListPlugins(ctx)
	case harnessdef.Agy:
		out, err := runAgyPluginCmd(ctx, s.Home(), "list", "--json")
		if err != nil {
			return nil, err
		}
		return parsePluginList(out)
	default:
		return nil, locales.Err("errAgyConfigUnsupported")
	}
}

// SetPluginEnabled 按 harness 启停插件并返回最新清单。
func (s *Store) SetPluginEnabled(ctx context.Context, name string, enabled bool) ([]AgyPlugin, error) {
	verb := "disable"
	if enabled {
		verb = "enable"
	}
	return s.pluginOp(ctx, verb, name, locales.Err("cfgPluginNameEmpty"))
}

// InstallPlugin 按 harness 安装插件并返回最新清单。
func (s *Store) InstallPlugin(ctx context.Context, target string) ([]AgyPlugin, error) {
	return s.pluginOp(ctx, "install", target, locales.Err("cfgPluginTargetEmpty"))
}

// UninstallPlugin 按 harness 卸载插件并返回最新清单。
func (s *Store) UninstallPlugin(ctx context.Context, name string) ([]AgyPlugin, error) {
	return s.pluginOp(ctx, "uninstall", name, locales.Err("cfgPluginNameEmpty"))
}

// UpdatePlugin 按 harness 更新插件并返回最新清单。
func (s *Store) UpdatePlugin(ctx context.Context, name string) ([]AgyPlugin, error) {
	return s.pluginOp(ctx, "update", name, locales.Err("cfgPluginNameEmpty"))
}

// pluginOp 按 harness 执行 `<cli> plugin <verb> <arg>`，arg 为空时返回 emptyErr，成功后返回最新清单。
func (s *Store) pluginOp(ctx context.Context, verb, arg string, emptyErr error) ([]AgyPlugin, error) {
	switch s.Harness() {
	case harnessdef.Claude:
		return s.claudePluginOp(ctx, verb, arg, emptyErr)
	case harnessdef.Agy:
		arg = strings.TrimSpace(arg)
		if arg == "" {
			return nil, emptyErr
		}
		if _, err := runAgyPluginCmd(ctx, s.Home(), verb, arg); err != nil {
			return nil, err
		}
		return s.ListPlugins(ctx)
	default:
		return nil, locales.Err("errAgyConfigUnsupported")
	}
}

func parsePluginList(raw []byte) ([]AgyPlugin, error) {
	trimmed := bytes.TrimSpace(raw)
	var out []AgyPlugin
	if len(trimmed) > 0 && json.Unmarshal(trimmed, &out) != nil {
		var wrapped struct {
			Plugins []AgyPlugin `json:"plugins"`
		}
		if err := json.Unmarshal(trimmed, &wrapped); err != nil {
			return nil, err
		}
		out = wrapped.Plugins
	}
	if out == nil {
		out = []AgyPlugin{}
	}
	return out, nil
}
