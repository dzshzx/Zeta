package claudecfg

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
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

type agyPluginMeta struct {
	AgyPlugin
	Path string `json:"path,omitempty"`
}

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

func (s *Store) agyListPluginsRaw(ctx context.Context) ([]agyPluginMeta, error) {
	out, err := runAgyPluginCmd(ctx, s.Home(), "list", "--json")
	if err != nil {
		return nil, err
	}
	return parsePluginListMeta(out)
}

func (s *Store) agyPluginOp(ctx context.Context, verb, arg string, emptyErr error) ([]AgyPlugin, error) {
	arg = strings.TrimSpace(arg)
	if arg == "" {
		return nil, emptyErr
	}
	if verb == "update" {
		return s.agyUpdatePlugin(ctx, arg)
	}
	if _, err := runAgyPluginCmd(ctx, s.Home(), verb, arg); err != nil {
		return nil, err
	}
	return s.agyListPlugins(ctx)
}

// agyUpdatePlugin 通过解析插件目录中的 Git origin 远端地址，先卸载再重装以实现 Antigravity 插件更新；
// 若无法解析远端地址（例如纯手工本地插件），在卸载前直接拒绝并返回本地化错误。
func (s *Store) agyUpdatePlugin(ctx context.Context, name string) ([]AgyPlugin, error) {
	items, err := s.agyListPluginsRaw(ctx)
	if err != nil {
		return nil, err
	}
	var pluginDir string
	var wasDisabled bool
	found := false
	for _, it := range items {
		if it.Name == name {
			found = true
			pluginDir = strings.TrimSpace(it.Path)
			wasDisabled = !it.Enabled
			break
		}
	}
	if !found {
		wasDisabled = s.agyDisabledPlugins()[name]
	}
	if pluginDir == "" {
		if !isSafePathSegment(name) {
			return nil, locales.Err("cfgPluginNoRemote", "name", name)
		}
		pluginDir = filepath.Join(agyConfigDir(s.Home()), "plugins", name)
	} else if rest, ok := strings.CutPrefix(pluginDir, "~/"); ok {
		pluginDir = resolve(s.Home(), rest)
	}
	remoteURL := readGitOriginURL(pluginDir)
	if remoteURL == "" {
		return nil, locales.Err("cfgPluginNoRemote", "name", name)
	}
	if _, err := runAgyPluginCmd(ctx, s.Home(), "uninstall", name); err != nil {
		return nil, err
	}
	if _, err := runAgyPluginCmd(ctx, s.Home(), "install", remoteURL); err != nil {
		return nil, err
	}
	if wasDisabled {
		if _, err := runAgyPluginCmd(ctx, s.Home(), "disable", name); err != nil {
			return nil, err
		}
	}
	return s.agyListPlugins(ctx)
}

func readGitOriginURL(pluginDir string) string {
	cfgPath := resolveGitConfigPath(pluginDir)
	if cfgPath == "" {
		return ""
	}
	data, _, ok := readHead(cfgPath, MaxText)
	if !ok {
		return ""
	}
	return parseGitOriginURL(data)
}

func resolveGitConfigPath(dir string) string {
	if strings.TrimSpace(dir) == "" {
		return ""
	}
	dotGit := filepath.Join(dir, ".git")
	st, err := os.Stat(dotGit)
	if err != nil {
		return ""
	}
	if st.IsDir() {
		return filepath.Join(dotGit, "config")
	}
	if !st.Mode().IsRegular() {
		return ""
	}
	raw, _, ok := readHead(dotGit, 4096)
	if !ok {
		return ""
	}
	firstLine, _, _ := strings.Cut(string(raw), "\n")
	firstLine = strings.TrimSpace(firstLine)
	if len(firstLine) < len("gitdir:") || !strings.EqualFold(firstLine[:len("gitdir:")], "gitdir:") {
		return ""
	}
	target := strings.TrimSpace(firstLine[len("gitdir:"):])
	if target == "" {
		return ""
	}
	if !filepath.IsAbs(target) {
		target = filepath.Join(dir, target)
	}
	gitDir := filepath.Clean(target)
	cfg := filepath.Join(gitDir, "config")
	if _, _, ok := readHead(cfg, 1); ok {
		return cfg
	}
	if commonRaw, _, ok := readHead(filepath.Join(gitDir, "commondir"), 4096); ok {
		commonLine, _, _ := strings.Cut(string(commonRaw), "\n")
		commonDir := strings.TrimSpace(commonLine)
		if commonDir != "" {
			if !filepath.IsAbs(commonDir) {
				commonDir = filepath.Join(gitDir, commonDir)
			}
			return filepath.Join(filepath.Clean(commonDir), "config")
		}
	}
	return cfg
}

func parseGitOriginURL(data []byte) string {
	inOrigin := false
	for _, rawLine := range strings.Split(string(data), "\n") {
		line := strings.TrimSpace(rawLine)
		if line == "" || strings.HasPrefix(line, "#") || strings.HasPrefix(line, ";") {
			continue
		}
		if strings.HasPrefix(line, "[") {
			sec, sub, rest, ok := parseGitSectionHeader(line)
			if !ok {
				inOrigin = false
				continue
			}
			inOrigin = strings.EqualFold(sec, "remote") && sub == "origin"
			if inOrigin && rest != "" {
				if url := parseGitOriginURLKeyValue(rest); url != "" {
					return url
				}
			}
			continue
		}
		if inOrigin {
			if url := parseGitOriginURLKeyValue(line); url != "" {
				return url
			}
		}
	}
	return ""
}

func parseGitSectionHeader(line string) (section, subsection, rest string, ok bool) {
	inQuotes := false
	escaped := false
	end := -1
	for i := 1; i < len(line); i++ {
		ch := line[i]
		if escaped {
			escaped = false
			continue
		}
		if inQuotes {
			if ch == '\\' {
				escaped = true
			} else if ch == '"' {
				inQuotes = false
			}
			continue
		}
		if ch == '"' {
			inQuotes = true
		} else if ch == ']' {
			end = i
			break
		}
	}
	if end < 0 {
		return "", "", "", false
	}
	inside := strings.TrimSpace(line[1:end])
	rest = strings.TrimSpace(line[end+1:])
	if inside == "" {
		return "", "", "", false
	}
	sp := strings.IndexAny(inside, " \t")
	if sp < 0 {
		return inside, "", rest, true
	}
	section = inside[:sp]
	subPart := strings.TrimSpace(inside[sp+1:])
	if subPart == "" {
		return section, "", rest, true
	}
	if !strings.HasPrefix(subPart, `"`) || !strings.HasSuffix(subPart, `"`) || len(subPart) < 2 {
		return "", "", "", false
	}
	var b strings.Builder
	for i := 1; i < len(subPart)-1; i++ {
		if subPart[i] == '\\' && i+1 < len(subPart)-1 {
			i++
		}
		b.WriteByte(subPart[i])
	}
	return section, b.String(), rest, true
}

func parseGitOriginURLKeyValue(line string) string {
	k, v, ok := strings.Cut(line, "=")
	if !ok || !strings.EqualFold(strings.TrimSpace(k), "url") {
		return ""
	}
	val := stripGitConfigComment(v)
	val = strings.TrimSpace(val)
	if len(val) >= 2 && strings.HasPrefix(val, `"`) && strings.HasSuffix(val, `"`) {
		var b strings.Builder
		for i := 1; i < len(val)-1; i++ {
			if val[i] == '\\' && i+1 < len(val)-1 {
				i++
			}
			b.WriteByte(val[i])
		}
		val = strings.TrimSpace(b.String())
	}
	if val == "" || hasControl(val) {
		return ""
	}
	return val
}

func stripGitConfigComment(s string) string {
	inQuotes := false
	escaped := false
	for i := 0; i < len(s); i++ {
		ch := s[i]
		if escaped {
			escaped = false
			continue
		}
		if inQuotes {
			if ch == '\\' {
				escaped = true
			} else if ch == '"' {
				inQuotes = false
			}
			continue
		}
		if ch == '"' {
			inQuotes = true
		} else if ch == '#' || ch == ';' {
			return s[:i]
		}
	}
	return s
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

func (s *Store) pluginOp(ctx context.Context, verb, arg string, emptyErr error) ([]AgyPlugin, error) {
	if s.spec.plugins == nil {
		return nil, locales.Err("errAgyConfigUnsupported")
	}
	return s.spec.plugins.op(s, ctx, verb, arg, emptyErr)
}

func parsePluginList(raw []byte) ([]AgyPlugin, error) {
	meta, err := parsePluginListMeta(raw)
	if err != nil {
		return nil, err
	}
	out := make([]AgyPlugin, len(meta))
	for i, m := range meta {
		out[i] = m.AgyPlugin
	}
	return out, nil
}

func parsePluginListMeta(raw []byte) ([]agyPluginMeta, error) {
	trimmed := bytes.TrimSpace(raw)
	var out []agyPluginMeta
	if len(trimmed) > 0 && json.Unmarshal(trimmed, &out) != nil {
		var wrapped struct {
			Plugins []agyPluginMeta `json:"plugins"`
		}
		if err := json.Unmarshal(trimmed, &wrapped); err != nil {
			return nil, err
		}
		out = wrapped.Plugins
	}
	if out == nil {
		out = []agyPluginMeta{}
	}
	return out, nil
}
