package agyparse

import (
	"cmp"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
)

const (
	maxConfigJSONBytes = 512 << 10
	maxMCPJSONBytes    = 4 << 20
	maxMCPCacheEntries = 32
)

// ConfigDir 返回家目录 home 下 agy 的全局定制目录 ~/.gemini/config。
func ConfigDir(home string) string {
	return filepath.Join(cmp.Or(home, "/"), ".gemini", "config")
}

// MCPConfigPath 是 agy 用户级 MCP 配置 mcp_config.json 的路径。
func MCPConfigPath(home string) string {
	return filepath.Join(ConfigDir(home), "mcp_config.json")
}

type pluginConfigState struct {
	Enabled           *bool `json:"enabled"`
	DisabledForReview bool  `json:"disabledForReview"`
}

func readPluginConfigs(home string) map[string]pluginConfigState {
	data, _, ok := ReadHead(filepath.Join(ConfigDir(home), "config.json"), maxConfigJSONBytes)
	if !ok {
		return nil
	}
	var cfg struct {
		Plugins map[string]pluginConfigState `json:"plugins"`
	}
	if json.Unmarshal(StripUTF8BOM(data), &cfg) != nil {
		return nil
	}
	return cfg.Plugins
}

// DisabledPlugins 读取 ~/.gemini/config/config.json 里显式停用（enabled=false）或待审查停用（disabledForReview=true）的插件名集合。
func DisabledPlugins(home string) map[string]bool {
	out := map[string]bool{}
	for name, p := range readPluginConfigs(home) {
		if (p.Enabled != nil && !*p.Enabled) || p.DisabledForReview {
			out[name] = true
		}
	}
	return out
}

// ExplicitlyDisabledPlugins 读取 ~/.gemini/config/config.json 里仅由用户显式停用（enabled=false 且非 disabledForReview）的插件名集合。
func ExplicitlyDisabledPlugins(home string) map[string]bool {
	out := map[string]bool{}
	for name, p := range readPluginConfigs(home) {
		if p.Enabled != nil && !*p.Enabled && !p.DisabledForReview {
			out[name] = true
		}
	}
	return out
}

// PluginDisabledState 读取 ~/.gemini/config/config.json 中插件 name 的停用状态：
// explicit 表示用户显式停用（enabled=false 且非 disabledForReview）；
// pendingReview 表示待审查停用（disabledForReview=true）。
func PluginDisabledState(home, name string) (explicit, pendingReview bool) {
	p, ok := readPluginConfigs(home)[name]
	if !ok {
		return false, false
	}
	explicit = p.Enabled != nil && !*p.Enabled && !p.DisabledForReview
	return explicit, p.DisabledForReview
}

// MCPConfigFile 描述一份待扫描的 Antigravity MCP 配置文件及其作用域。
type MCPConfigFile struct {
	Path  string
	Scope string // "user" | "plugin"
}

// MCPConfigFiles 列出家目录 home 和工作区 cwd 下应生效的 MCP 配置文件：
// 用户级 ~/.gemini/config/mcp_config.json、未停用的用户级插件、以及工作区 <wsRoot>/.agents/plugins/*/mcp_config.json（不受停用名单过滤）。
func MCPConfigFiles(home, cwd string) []MCPConfigFile {
	return mcpConfigFiles(home, resolvedWorkspaceRoot(home, cwd))
}

func resolvedWorkspaceRoot(home, cwd string) string {
	if strings.TrimSpace(cwd) == "" {
		return ""
	}
	return WorkspaceRoot(cwd, home)
}

func mcpConfigFiles(home, wsRoot string) []MCPConfigFile {
	files := []MCPConfigFile{{Path: MCPConfigPath(home), Scope: "user"}}
	disabled := DisabledPlugins(home)
	files = appendPluginMCPFiles(files, filepath.Join(ConfigDir(home), "plugins", "*", "mcp_config.json"), disabled)
	if wsRoot != "" {
		files = appendPluginMCPFiles(files, filepath.Join(wsRoot, ".agents", "plugins", "*", "mcp_config.json"), nil)
	}
	return files
}

func appendPluginMCPFiles(dst []MCPConfigFile, pattern string, skip map[string]bool) []MCPConfigFile {
	paths, _ := filepath.Glob(pattern)
	slices.Sort(paths)
	for _, p := range paths {
		if skip[filepath.Base(filepath.Dir(p))] {
			continue
		}
		dst = append(dst, MCPConfigFile{Path: p, Scope: "plugin"})
	}
	return dst
}

type mcpCacheKey struct {
	home   string
	wsRoot string
}

type pathSig struct {
	path    string
	exists  bool
	modNano int64
	size    int64
}

type mcpCacheEntry struct {
	sigs  []pathSig
	names []string
}

var mcpServerCache struct {
	mu      sync.Mutex
	entries map[mcpCacheKey]mcpCacheEntry
}

// MCPServerNames 返回家目录 home 和工作区 cwd 下全部生效的 MCP 服务器名（已排序去重），并按多文件 stat 签名缓存。
func MCPServerNames(home, cwd string) []string {
	wsRoot := resolvedWorkspaceRoot(home, cwd)
	before := collectMCPSigs(home, wsRoot)
	key := mcpCacheKey{home: home, wsRoot: wsRoot}

	mcpServerCache.mu.Lock()
	if c, ok := mcpServerCache.entries[key]; ok && slices.Equal(c.sigs, before) {
		names := slices.Clone(c.names)
		mcpServerCache.mu.Unlock()
		return names
	}
	mcpServerCache.mu.Unlock()

	names := readMCPServerNames(home, wsRoot)
	after := collectMCPSigs(home, wsRoot)

	// 仅在读取前后签名完全一致时回填缓存，防止读取期间并发变更导致 TOCTOU 缓存投毒。
	if slices.Equal(before, after) {
		mcpServerCache.mu.Lock()
		if mcpServerCache.entries == nil {
			mcpServerCache.entries = map[mcpCacheKey]mcpCacheEntry{}
		} else if len(mcpServerCache.entries) >= maxMCPCacheEntries {
			clear(mcpServerCache.entries)
		}
		mcpServerCache.entries[key] = mcpCacheEntry{sigs: after, names: names}
		mcpServerCache.mu.Unlock()
	}
	return slices.Clone(names)
}

func readMCPServerNames(home, wsRoot string) []string {
	seen := map[string]bool{}
	for _, f := range mcpConfigFiles(home, wsRoot) {
		data, _, ok := ReadHead(f.Path, maxMCPJSONBytes)
		if !ok {
			continue
		}
		var cfg struct {
			Servers map[string]json.RawMessage `json:"mcpServers"`
		}
		if json.Unmarshal(NormalizeJSONC(data), &cfg) != nil {
			continue
		}
		for name := range cfg.Servers {
			if name != "" {
				seen[name] = true
			}
		}
	}
	if len(seen) == 0 {
		return nil
	}
	out := make([]string, 0, len(seen))
	for name := range seen {
		out = append(out, name)
	}
	slices.Sort(out)
	return out
}

func collectMCPSigs(home, wsRoot string) []pathSig {
	var sigs []pathSig
	sigs = append(sigs, statPath(MCPConfigPath(home)))
	sigs = append(sigs, statPath(filepath.Join(ConfigDir(home), "config.json")))
	sigs = appendPluginDirSigs(sigs, filepath.Join(ConfigDir(home), "plugins"))
	if wsRoot != "" {
		sigs = appendPluginDirSigs(sigs, filepath.Join(wsRoot, ".agents", "plugins"))
	}
	return sigs
}

func appendPluginDirSigs(dst []pathSig, pluginsDir string) []pathSig {
	dst = append(dst, statPath(pluginsDir))
	entries, err := os.ReadDir(pluginsDir)
	if err != nil {
		return dst
	}
	names := make([]string, 0, len(entries))
	for _, e := range entries {
		names = append(names, e.Name())
	}
	slices.Sort(names)
	for _, name := range names {
		sub := filepath.Join(pluginsDir, name)
		dst = append(dst, statPath(sub), statPath(filepath.Join(sub, "mcp_config.json")))
	}
	return dst
}

func statPath(path string) pathSig {
	fi, err := os.Stat(path)
	if err != nil {
		return pathSig{path: path}
	}
	return pathSig{
		path:    path,
		exists:  true,
		modNano: fi.ModTime().UnixNano(),
		size:    fi.Size(),
	}
}
