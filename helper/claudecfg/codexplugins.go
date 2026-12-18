package claudecfg

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/dzshzx/Zeta/helper/harnessdef"
	"github.com/dzshzx/Zeta/helper/locales"
)

var runCodexPluginCmd = defaultRunCodexPluginCmd

func defaultRunCodexPluginCmd(ctx context.Context, home string, args ...string) ([]byte, error) {
	const script = harnessdef.ShellPath + `exec ` + harnessdef.CodexBin + ` plugin "$@"`
	extraEnv := []string{"CODEX_HOME=" + codexDir(home)}
	envNames := []string{"CODEX_HOME"}
	if bin := strings.TrimSpace(os.Getenv("ZETA_CODEX_BIN")); bin != "" {
		extraEnv = append(extraEnv, "ZETA_CODEX_BIN="+bin)
		envNames = append(envNames, "ZETA_CODEX_BIN")
	}
	return runPluginShellCmd(ctx, home, script, args, extraEnv, envNames)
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

func splitCodexPluginID(id string) (pluginName, marketplace string, ok bool) {
	i := strings.LastIndexByte(id, '@')
	if i <= 0 || i >= len(id)-1 {
		return "", "", false
	}
	pluginName = strings.TrimSpace(id[:i])
	marketplace = strings.TrimSpace(id[i+1:])
	if pluginName == "" || marketplace == "" {
		return "", "", false
	}
	return pluginName, marketplace, true
}

func isSafePathSegment(seg string) bool {
	return seg != "" && seg != "." && seg != ".." && !strings.ContainsAny(seg, "/\\") && !hasControl(seg)
}

func parseVersionSegments(name string) ([]int, bool) {
	s := strings.TrimPrefix(strings.TrimSpace(name), "v")
	if s == "" {
		return nil, false
	}
	parts := strings.Split(s, ".")
	nums := make([]int, len(parts))
	for i, p := range parts {
		if p == "" {
			return nil, false
		}
		n, err := strconv.Atoi(p)
		if err != nil || n < 0 {
			return nil, false
		}
		nums[i] = n
	}
	return nums, true
}

func compareVersionDirNames(a, b string) int {
	if va, okA := parseVersionSegments(a); okA {
		if vb, okB := parseVersionSegments(b); okB {
			for i := 0; i < max(len(va), len(vb)); i++ {
				var na, nb int
				if i < len(va) {
					na = va[i]
				}
				if i < len(vb) {
					nb = vb[i]
				}
				if c := cmp.Compare(na, nb); c != 0 {
					return c
				}
			}
		}
	}
	return cmp.Compare(a, b)
}

func readCodexCachedPluginMeta(cacheDir string) (version, description string) {
	entries, err := os.ReadDir(cacheDir)
	if err != nil {
		return "", ""
	}
	type candidate struct {
		dirName     string
		modTime     time.Time
		version     string
		description string
		valid       bool
	}
	var best candidate
	for _, e := range entries {
		verDir := filepath.Join(cacheDir, e.Name())
		dirStat, err := os.Stat(verDir)
		if err != nil || !dirStat.IsDir() {
			continue
		}
		manifestPath := filepath.Join(verDir, ".codex-plugin", "plugin.json")
		data, _, ok := readHead(manifestPath, MaxText)
		if !ok {
			continue
		}
		var manifest struct {
			Version     string `json:"version"`
			Description string `json:"description"`
			Interface   *struct {
				ShortDescription string `json:"shortDescription"`
			} `json:"interface"`
		}
		if json.Unmarshal(data, &manifest) != nil {
			continue
		}
		modTime := dirStat.ModTime()
		if mst, err := os.Stat(manifestPath); err == nil && mst.ModTime().After(modTime) {
			modTime = mst.ModTime()
		}
		ifaceDesc := ""
		if manifest.Interface != nil {
			ifaceDesc = strings.TrimSpace(manifest.Interface.ShortDescription)
		}
		cand := candidate{
			dirName:     e.Name(),
			modTime:     modTime,
			version:     strings.TrimSpace(manifest.Version),
			description: cmp.Or(ifaceDesc, strings.TrimSpace(manifest.Description)),
			valid:       true,
		}
		if !best.valid || cand.modTime.After(best.modTime) ||
			(cand.modTime.Equal(best.modTime) && compareVersionDirNames(cand.dirName, best.dirName) > 0) {
			best = cand
		}
	}
	return best.version, best.description
}

// codexListPlugins 直接从本地 config.toml 与插件缓存目录读取已安装插件，避免触发 codex plugin list 的远端市场同步。
func (s *Store) codexListPlugins(_ context.Context) ([]AgyPlugin, error) {
	cfg, err := s.readSettings()
	if err != nil {
		return nil, err
	}
	plugins := cfg.obj("plugins")
	if plugins == nil {
		return []AgyPlugin{}, nil
	}
	out := make([]AgyPlugin, 0, len(plugins.keys))
	cacheBase := filepath.Join(codexDir(s.Home()), "plugins", "cache")
	for _, rawID := range plugins.keys {
		id := strings.TrimSpace(rawID)
		if id == "" {
			continue
		}
		entry := plugins.obj(rawID)
		if entry == nil {
			continue
		}
		enabled, _ := entry.vals["enabled"].(bool)
		item := AgyPlugin{
			Name:    id,
			Enabled: enabled,
		}
		if pluginName, marketplace, ok := splitCodexPluginID(id); ok {
			item.Source = marketplace
			if isSafePathSegment(marketplace) && isSafePathSegment(pluginName) {
				ver, desc := readCodexCachedPluginMeta(filepath.Join(cacheBase, marketplace, pluginName))
				item.Version = ver
				item.Description = desc
			}
		}
		out = append(out, item)
	}
	slices.SortStableFunc(out, func(a, b AgyPlugin) int { return cmp.Compare(a.Name, b.Name) })
	return out, nil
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
		_, marketplace, ok := splitCodexPluginID(arg)
		if !ok {
			return nil, locales.Err("cfgCodexPluginNeedMarketplace")
		}
		cfg, err := s.readSettings()
		if err != nil {
			return nil, err
		}
		sourceType := ""
		if marketplaces := cfg.obj("marketplaces"); marketplaces != nil {
			if mp := marketplaces.obj(marketplace); mp != nil {
				sourceType, _ = mp.str("source_type")
			}
		}
		if strings.EqualFold(strings.TrimSpace(sourceType), "git") {
			if _, err := runCodexPluginCmd(ctx, s.Home(), "marketplace", "upgrade", marketplace); err != nil {
				return nil, err
			}
		}
		wasDisabled := false
		if plugins := cfg.obj("plugins"); plugins != nil {
			if entry := plugins.obj(arg); entry != nil {
				if enabled, has := entry.vals["enabled"].(bool); has && !enabled {
					wasDisabled = true
				}
			}
		}
		if _, err := runCodexPluginCmd(ctx, s.Home(), "remove", arg, "--json"); err != nil {
			return nil, err
		}
		if _, err := runCodexPluginCmd(ctx, s.Home(), "add", arg, "--json"); err != nil {
			return nil, err
		}
		if wasDisabled {
			if _, err := s.updateSettings(func(cfg *object) error {
				plugins, err := childObject(cfg, "plugins", invalidSettingsErr(s.settingsDisplayPath()))
				if err != nil {
					return err
				}
				entry, err := childObject(plugins, arg, invalidSettingsErr(s.settingsDisplayPath()))
				if err != nil {
					return err
				}
				entry.set("enabled", false)
				return nil
			}); err != nil {
				return nil, err
			}
		}
	default:
		return nil, locales.Err("errAgyConfigUnsupported")
	}
	return s.codexListPlugins(ctx)
}
