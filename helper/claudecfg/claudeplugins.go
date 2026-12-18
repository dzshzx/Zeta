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

var runClaudePluginCmd = defaultRunClaudePluginCmd

func defaultRunClaudePluginCmd(ctx context.Context, home string, args ...string) ([]byte, error) {
	const script = harnessdef.ShellPath + `exec ` + harnessdef.ClaudeBin + ` plugin "$@"`
	var extraEnv []string
	if bin := strings.TrimSpace(os.Getenv("ZETA_CLAUDE_BIN")); bin != "" {
		extraEnv = append(extraEnv, "ZETA_CLAUDE_BIN="+bin)
	}
	return runPluginShellCmd(ctx, home, script, args, extraEnv, []string{"ZETA_CLAUDE_BIN"})
}

type claudePluginRaw struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Version     string `json:"version"`
	Description string `json:"description"`
	Summary     string `json:"summary"`
	DisplayName string `json:"displayName"`
	Enabled     bool   `json:"enabled"`
	Source      string `json:"source"`
	Scope       string `json:"scope"`
}

func claudePluginUpdateTarget(arg string) (marketplace string, ok bool) {
	if !isValidPluginCLIArg(arg) {
		return "", false
	}
	if i := strings.LastIndexByte(arg, '@'); i >= 0 {
		marketplace = arg[i+1:]
		if strings.TrimSpace(marketplace) != marketplace || !isValidPluginCLIArg(marketplace) {
			return "", false
		}
	}
	return marketplace, true
}

func parseClaudePluginList(raw []byte) ([]AgyPlugin, error) {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 {
		return []AgyPlugin{}, nil
	}
	var items []claudePluginRaw
	if json.Unmarshal(trimmed, &items) != nil {
		var wrapped struct {
			Plugins []claudePluginRaw `json:"plugins"`
		}
		if err := json.Unmarshal(trimmed, &wrapped); err != nil {
			return nil, err
		}
		items = wrapped.Plugins
	}
	out := make([]AgyPlugin, 0, len(items))
	for _, it := range items {
		name := cmp.Or(strings.TrimSpace(it.ID), strings.TrimSpace(it.Name))
		if name == "" {
			continue
		}
		source := strings.TrimSpace(it.Source)
		if source == "" {
			if _, after, ok := strings.Cut(name, "@"); ok && after != "" {
				source = after
			} else {
				source = strings.TrimSpace(it.Scope)
			}
		}
		_, updatable := claudePluginUpdateTarget(name)
		out = append(out, AgyPlugin{
			Name:        name,
			Version:     strings.TrimSpace(it.Version),
			Description: cmp.Or(strings.TrimSpace(it.Description), strings.TrimSpace(it.Summary), strings.TrimSpace(it.DisplayName)),
			Enabled:     it.Enabled,
			Source:      source,
			Updatable:   updatable,
		})
	}
	return out, nil
}

func (s *Store) claudeListPlugins(ctx context.Context) ([]AgyPlugin, error) {
	out, err := runClaudePluginCmd(ctx, s.Home(), "list", "--json")
	if err != nil {
		return nil, err
	}
	return parseClaudePluginList(out)
}

func (s *Store) claudePluginOp(ctx context.Context, verb, arg string, emptyErr error) ([]AgyPlugin, error) {
	arg = strings.TrimSpace(arg)
	if arg == "" {
		return nil, emptyErr
	}
	if !isValidPluginCLIArg(arg) {
		return nil, locales.Err("cfgSkillBadName")
	}
	if verb == "update" {
		marketplace, ok := claudePluginUpdateTarget(arg)
		if !ok {
			return nil, locales.Err("cfgSkillBadName")
		}
		// 内置市场无需也不支持远端刷新；其余市场刷新失败时不阻断后续 plugin update（本地/离线市场仍可直接更新）。
		if marketplace != "" && !strings.EqualFold(marketplace, "builtin") {
			_, _ = runClaudePluginCmd(ctx, s.Home(), "marketplace", "update", marketplace)
		}
		if _, err := runClaudePluginCmd(ctx, s.Home(), "update", "--yes", arg); err != nil {
			return nil, err
		}
		return s.claudeListPlugins(ctx)
	}
	if _, err := runClaudePluginCmd(ctx, s.Home(), verb, arg); err != nil {
		return nil, err
	}
	return s.claudeListPlugins(ctx)
}
