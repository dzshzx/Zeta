package claudecfg

import (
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
	"github.com/dzshzx/Zeta/helper/internal/fsutil"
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

func splitCodexPluginID(id string) (pluginName, marketplace string, ok bool) {
	i := strings.LastIndexByte(id, '@')
	if i <= 0 || i >= len(id)-1 {
		return "", "", false
	}
	pluginName = id[:i]
	marketplace = id[i+1:]
	if pluginName == "" || marketplace == "" ||
		strings.TrimSpace(pluginName) != pluginName ||
		strings.TrimSpace(marketplace) != marketplace {
		return "", "", false
	}
	return pluginName, marketplace, true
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
	va, okA := parseVersionSegments(a)
	vb, okB := parseVersionSegments(b)
	if okA != okB {
		if okA {
			return 1
		}
		return -1
	}
	if okA && okB {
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
	return cmp.Compare(a, b)
}

func readCodexCachedPluginMeta(cacheDir string) (version, description string) {
	entries, err := os.ReadDir(cacheDir)
	if err != nil {
		return "", ""
	}
	type candidate struct {
		dirName      string
		manifestPath string
		modTime      time.Time
	}
	candidates := make([]candidate, 0, len(entries))
	for _, e := range entries {
		verDir := filepath.Join(cacheDir, e.Name())
		var dirMod time.Time
		if e.IsDir() {
			if info, err := e.Info(); err == nil {
				dirMod = info.ModTime()
			}
		} else if e.Type()&os.ModeSymlink != 0 {
			if st, err := os.Stat(verDir); err == nil && st.IsDir() {
				dirMod = st.ModTime()
			} else {
				continue
			}
		} else {
			continue
		}
		manifestPath := filepath.Join(verDir, ".codex-plugin", "plugin.json")
		mst, err := os.Stat(manifestPath)
		if err != nil || !mst.Mode().IsRegular() {
			continue
		}
		modTime := dirMod
		if mst.ModTime().After(modTime) {
			modTime = mst.ModTime()
		}
		candidates = append(candidates, candidate{
			dirName:      e.Name(),
			manifestPath: manifestPath,
			modTime:      modTime,
		})
	}
	slices.SortStableFunc(candidates, func(a, b candidate) int {
		if a.modTime.After(b.modTime) {
			return -1
		}
		if b.modTime.After(a.modTime) {
			return 1
		}
		return compareVersionDirNames(b.dirName, a.dirName)
	})
	for _, cand := range candidates {
		data, _, ok := readHead(cand.manifestPath, MaxText)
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
		ifaceDesc := ""
		if manifest.Interface != nil {
			ifaceDesc = strings.TrimSpace(manifest.Interface.ShortDescription)
		}
		return strings.TrimSpace(manifest.Version), cmp.Or(ifaceDesc, strings.TrimSpace(manifest.Description))
	}
	return "", ""
}

// codexListPlugins 直接从本地 config.toml 与插件缓存目录读取已安装插件，避免触发 codex plugin list 的远端市场同步。
func (s *Store) codexListPlugins(_ context.Context) ([]AgyPlugin, error) {
	cfg, err := s.readSettings()
	if err != nil {
		return nil, err
	}
	return s.codexListPluginsFromConfig(cfg), nil
}

func (s *Store) codexListPluginsFromConfig(cfg *object) []AgyPlugin {
	plugins := cfg.obj("plugins")
	if plugins == nil {
		return []AgyPlugin{}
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
			item.Updatable = isValidPluginCLIArg(id) && isValidPluginCLIArg(marketplace)
			if fsutil.IsSafePathSegment(marketplace) && !hasControl(marketplace) &&
				fsutil.IsSafePathSegment(pluginName) && !hasControl(pluginName) {
				ver, desc := readCodexCachedPluginMeta(filepath.Join(cacheBase, marketplace, pluginName))
				item.Version = ver
				item.Description = desc
			}
		}
		out = append(out, item)
	}
	slices.SortStableFunc(out, func(a, b AgyPlugin) int { return cmp.Compare(a.Name, b.Name) })
	return out
}

func (s *Store) writeCodexPluginEnabled(name string, enabled bool) (*object, error) {
	return s.updateSettings(func(cfg *object) error {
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
}

func (s *Store) codexSetPluginEnabled(_ context.Context, name string, enabled bool) ([]AgyPlugin, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return nil, locales.Err("cfgPluginNameEmpty")
	}
	cfg, err := s.writeCodexPluginEnabled(name, enabled)
	if err != nil {
		return nil, err
	}
	return s.codexListPluginsFromConfig(cfg), nil
}

func (s *Store) codexUpdatePlugin(ctx context.Context, arg string) ([]AgyPlugin, error) {
	_, marketplace, ok := splitCodexPluginID(arg)
	if !ok {
		return nil, locales.Err("cfgCodexPluginNeedMarketplace")
	}
	if !isValidPluginCLIArg(marketplace) {
		return nil, locales.Err("cfgSkillBadName")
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
		updated, err := s.writeCodexPluginEnabled(arg, false)
		if err != nil {
			return nil, err
		}
		return s.codexListPluginsFromConfig(updated), nil
	}
	return s.codexListPlugins(ctx)
}

func (s *Store) codexPluginOp(ctx context.Context, verb, arg string, emptyErr error) ([]AgyPlugin, error) {
	arg = strings.TrimSpace(arg)
	if arg == "" {
		return nil, emptyErr
	}
	if !isValidPluginCLIArg(arg) {
		return nil, locales.Err("cfgSkillBadName")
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
		return s.codexUpdatePlugin(ctx, arg)
	default:
		return nil, locales.Err("errAgyConfigUnsupported")
	}
	return s.codexListPlugins(ctx)
}
