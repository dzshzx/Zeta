package claudecfg

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"strings"

	"github.com/dzshzx/Zeta/helper/harnessdef"
	"github.com/dzshzx/Zeta/helper/locales"
)

// AgyPlugin 是插件列表接口返回的一条插件摘要。
type AgyPlugin struct {
	Name        string `json:"name"`
	Version     string `json:"version,omitempty"`
	Description string `json:"description,omitempty"`
	Enabled     bool   `json:"enabled"`
	Source      string `json:"source,omitempty"`
}

// runAgyPluginCmd 可在单元测试中替换，避免依赖宿主真实 `agy` 命令。
var runAgyPluginCmd = defaultRunAgyPluginCmd

// runPluginShellCmd 经登录 shell 执行各工具的 plugin 子命令，捕获 stdout 并在失败时优先返回 stderr/stdout 原文。
func runPluginShellCmd(ctx context.Context, home, script string, args, extraEnv, envNames []string) ([]byte, error) {
	cmd := loginShellCommand(ctx, home, script, args, extraEnv, envNames)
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

func defaultRunAgyPluginCmd(ctx context.Context, home string, args ...string) ([]byte, error) {
	const script = harnessdef.ShellPath + `exec ` + harnessdef.AgyBin + ` plugin "$@"`
	extraEnv := []string{"BROWSER=true"}
	if bin := strings.TrimSpace(os.Getenv("ZETA_AGY_BIN")); bin != "" {
		extraEnv = append(extraEnv, "ZETA_AGY_BIN="+bin)
	}
	return runPluginShellCmd(ctx, home, script, args, extraEnv, []string{"BROWSER", "ZETA_AGY_BIN"})
}

func (s *Store) agyListPlugins(ctx context.Context) ([]AgyPlugin, error) {
	out, err := runAgyPluginCmd(ctx, s.Home(), "list", "--json")
	if err != nil {
		return nil, err
	}
	return parsePluginList(out)
}

func (s *Store) agyPluginOp(ctx context.Context, verb, arg string, emptyErr error) ([]AgyPlugin, error) {
	arg = strings.TrimSpace(arg)
	if arg == "" {
		return nil, emptyErr
	}
	if _, err := runAgyPluginCmd(ctx, s.Home(), verb, arg); err != nil {
		return nil, err
	}
	return s.agyListPlugins(ctx)
}

func (s *Store) verbSetPluginEnabled(ctx context.Context, name string, enabled bool) ([]AgyPlugin, error) {
	verb := "disable"
	if enabled {
		verb = "enable"
	}
	return s.pluginOp(ctx, verb, name, locales.Err("cfgPluginNameEmpty"))
}

// ListPlugins 按 harnessSpec 获取已安装的插件清单。
func (s *Store) ListPlugins(ctx context.Context) ([]AgyPlugin, error) {
	if s.spec.plugins == nil {
		return nil, locales.Err("errAgyConfigUnsupported")
	}
	return s.spec.plugins.list(s, ctx)
}

// SetPluginEnabled 按 harnessSpec 启停插件并返回最新清单。
func (s *Store) SetPluginEnabled(ctx context.Context, name string, enabled bool) ([]AgyPlugin, error) {
	if s.spec.plugins == nil {
		return nil, locales.Err("errAgyConfigUnsupported")
	}
	return s.spec.plugins.setEnabled(s, ctx, name, enabled)
}

// InstallPlugin 按 harnessSpec 安装插件并返回最新清单。
func (s *Store) InstallPlugin(ctx context.Context, target string) ([]AgyPlugin, error) {
	return s.pluginOp(ctx, "install", target, locales.Err("cfgPluginTargetEmpty"))
}

// UninstallPlugin 按 harnessSpec 卸载插件并返回最新清单。
func (s *Store) UninstallPlugin(ctx context.Context, name string) ([]AgyPlugin, error) {
	return s.pluginOp(ctx, "uninstall", name, locales.Err("cfgPluginNameEmpty"))
}

// UpdatePlugin 按 harnessSpec 更新插件并返回最新清单。
func (s *Store) UpdatePlugin(ctx context.Context, name string) ([]AgyPlugin, error) {
	return s.pluginOp(ctx, "update", name, locales.Err("cfgPluginNameEmpty"))
}

// pluginOp 按 harnessSpec 执行插件变更操作，arg 为空时返回 emptyErr，成功后返回最新清单。
func (s *Store) pluginOp(ctx context.Context, verb, arg string, emptyErr error) ([]AgyPlugin, error) {
	if s.spec.plugins == nil {
		return nil, locales.Err("errAgyConfigUnsupported")
	}
	return s.spec.plugins.op(s, ctx, verb, arg, emptyErr)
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
