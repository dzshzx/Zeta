package claudecfg

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"os"
	"strings"

	"github.com/dzshzx/Zeta/helper/harnessdef"
	"github.com/dzshzx/Zeta/helper/locales"
)

// runCodexPluginCmd 可在单元测试中替换，避免依赖宿主真实 `codex` 命令。
var runCodexPluginCmd = defaultRunCodexPluginCmd

func defaultRunCodexPluginCmd(ctx context.Context, home string, args ...string) ([]byte, error) {
	const script = harnessdef.ShellPath + `exec ` + harnessdef.CodexBin + ` plugin "$@"`
	extraEnv := []string{"CODEX_HOME=" + codexDir(home)}
	envNames := []string{"CODEX_HOME"}
	if bin := strings.TrimSpace(os.Getenv("ZETA_CODEX_BIN")); bin != "" {
		extraEnv = append(extraEnv, "ZETA_CODEX_BIN="+bin)
		envNames = append(envNames, "ZETA_CODEX_BIN")
	}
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

type codexPluginItem struct {
	PluginID        string `json:"pluginId"`
	Name            string `json:"name"`
	MarketplaceName string `json:"marketplaceName"`
	Version         string `json:"version"`
	Description     string `json:"description"`
	Enabled         bool   `json:"enabled"`
}

func parseCodexPluginList(raw []byte) ([]AgyPlugin, error) {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 {
		return []AgyPlugin{}, nil
	}
	var payload struct {
		Installed []codexPluginItem `json:"installed"`
	}
	if err := json.Unmarshal(trimmed, &payload); err != nil {
		return nil, err
	}
	out := make([]AgyPlugin, 0, len(payload.Installed))
	for _, it := range payload.Installed {
		id := cmp.Or(strings.TrimSpace(it.PluginID), strings.TrimSpace(it.Name))
		if id == "" {
			continue
		}
		source := strings.TrimSpace(it.MarketplaceName)
		if source == "" {
			if _, after, ok := strings.Cut(id, "@"); ok {
				source = after
			}
		}
		out = append(out, AgyPlugin{
			Name:        id,
			Version:     strings.TrimSpace(it.Version),
			Description: strings.TrimSpace(it.Description),
			Enabled:     it.Enabled,
			Source:      source,
		})
	}
	return out, nil
}

func (s *Store) codexListPlugins(ctx context.Context) ([]AgyPlugin, error) {
	out, err := runCodexPluginCmd(ctx, s.Home(), "list", "--json")
	if err != nil {
		return nil, err
	}
	return parseCodexPluginList(out)
}

func (s *Store) codexSetPluginEnabled(ctx context.Context, name string, enabled bool) ([]AgyPlugin, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return nil, locales.Err("cfgPluginNameEmpty")
	}
	_, err := s.updateSettings(func(cfg *object) error {
		plugins, err := childObject(cfg, "plugins", invalidSettingsErr(s.settingsDisplayPath()))
		if err != nil {
			return err
		}
		entry, err := childObject(plugins, name, invalidSettingsErr(s.settingsDisplayPath()))
		if err != nil {
			return err
		}
		entry.set("enabled", enabled)
		return nil
	})
	if err != nil {
		return nil, err
	}
	return s.codexListPlugins(ctx)
}

func (s *Store) codexPluginOp(ctx context.Context, verb, arg string, emptyErr error) ([]AgyPlugin, error) {
	arg = strings.TrimSpace(arg)
	if arg == "" {
		return nil, emptyErr
	}
	switch verb {
	case "install":
		if _, err := runCodexPluginCmd(ctx, s.Home(), "add", arg, "--json"); err != nil {
			return nil, err
		}
	case "uninstall":
		if _, err := runCodexPluginCmd(ctx, s.Home(), "remove", arg, "--json"); err != nil {
			return nil, err
		}
	case "update":
		_, marketplace, ok := strings.Cut(arg, "@")
		if !ok || strings.TrimSpace(marketplace) == "" {
			return nil, rawError("Codex 插件需按 名称@市场名 格式刷新对应市场源")
		}
		if _, err := runCodexPluginCmd(ctx, s.Home(), "marketplace", "upgrade", strings.TrimSpace(marketplace)); err != nil {
			return nil, err
		}
	default:
		return nil, locales.Err("errAgyConfigUnsupported")
	}
	return s.codexListPlugins(ctx)
}
