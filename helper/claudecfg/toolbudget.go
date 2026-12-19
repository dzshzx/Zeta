package claudecfg

import (
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/dzshzx/Zeta/helper/atomicfile"
	"github.com/dzshzx/Zeta/helper/harnessdef"
	"github.com/dzshzx/Zeta/helper/internal/phonehub"
)

const (
	// CodexToolLimit 是 Codex CLI 的工具总数硬上限。
	CodexToolLimit = 128
	// CodexToolCautionAt 是提示注意的阈值。
	CodexToolCautionAt = 96
	// CodexToolWarningAt 是高危告警的阈值。
	CodexToolWarningAt = 115
)

// McpServerBudget 是单个 MCP 服务器对当前工具数预算的贡献。
type McpServerBudget struct {
	Name           string `json:"name"`
	Scope          string `json:"scope"`
	Enabled        bool   `json:"enabled"`
	RawCount       int    `json:"rawCount"`
	EffectiveCount int    `json:"effectiveCount"`
	Known          bool   `json:"known"`
	Source         string `json:"source"` // "phone_cache", "cache", "probe", "enabled_tools", "disabled", "unknown"
	Error          string `json:"error,omitempty"`
}

// McpToolBudget 是当前工具（尤其 Codex 的 128 上限）下各 MCP 服务器工具总数的预算统计。
type McpToolBudget struct {
	Harness        string            `json:"harness"`
	Limit          int               `json:"limit"`     // 128 for codex, 0 otherwise
	CautionAt      int               `json:"cautionAt"` // 96
	WarningAt      int               `json:"warningAt"` // 115
	TotalTools     int               `json:"totalTools"`
	UnknownServers int               `json:"unknownServers"`
	Level          string            `json:"level"` // "ok", "caution" (>=96), "warning" (>=115), "exceeded" (>=128)
	Servers        []McpServerBudget `json:"servers"`
}

type mcpToolCountCacheEntry struct {
	Fingerprint string   `json:"fingerprint"`
	Tools       []string `json:"tools"`
	UpdatedAt   int64    `json:"updated_at"`
}

type mcpToolCountCache struct {
	Version int                               `json:"version"`
	Entries map[string]mcpToolCountCacheEntry `json:"entries"`
}

func (s *Store) mcpToolCountsCachePath() string {
	if dir := strings.TrimSpace(s.opts.CoreDir); dir != "" {
		clean := filepath.Clean(dir)
		if filepath.Base(clean) == "core" {
			return filepath.Join(filepath.Dir(clean), "mcp-tool-counts.json")
		}
	}
	return filepath.Join(s.Home(), ".cache", s.zetaName(), "mcp-tool-counts.json")
}

func mcpToolCountCacheKey(harness, scope, name string) string {
	return harness + ":" + scope + "/" + name
}

func (s *Store) loadMcpToolCountCache() mcpToolCountCache {
	cache := mcpToolCountCache{Version: 1, Entries: map[string]mcpToolCountCacheEntry{}}
	b, err := os.ReadFile(s.mcpToolCountsCachePath())
	if err != nil {
		return cache
	}
	if err := json.Unmarshal(b, &cache); err != nil {
		return mcpToolCountCache{Version: 1, Entries: map[string]mcpToolCountCacheEntry{}}
	}
	if cache.Entries == nil {
		cache.Entries = map[string]mcpToolCountCacheEntry{}
	}
	return cache
}

// recordMcpToolsCache 把一次成功探测到的服务器工具名列表连同配置指纹写入本地缓存（不含任何密钥原文）。
func (s *Store) recordMcpToolsCache(e mcpEntry, tools []McpTool) {
	path := s.mcpToolCountsCachePath()
	key := mcpToolCountCacheKey(s.Harness().Name(), e.scope, e.name)
	fp := mcpServerFingerprint(s.Harness().Name(), e)
	names := mcpToolNames(tools)
	_ = withConfigLock(s.Home(), path, func() error {
		cache := s.loadMcpToolCountCache()
		cache.Version = 1
		cache.Entries[key] = mcpToolCountCacheEntry{
			Fingerprint: fp,
			Tools:       names,
			UpdatedAt:   time.Now().UnixMilli(),
		}
		data, err := json.Marshal(cache)
		if err != nil {
			return err
		}
		return atomicfile.Write(path, append(data, '\n'), 0o600)
	})
}

func mcpToolNames(tools []McpTool) []string {
	out := make([]string, 0, len(tools))
	for _, t := range tools {
		if t.Name != "" {
			out = append(out, t.Name)
		}
	}
	return out
}

func mcpServerFingerprint(harness string, e mcpEntry) string {
	type kv struct {
		K string `json:"k"`
		V string `json:"v"`
	}
	collectMap := func(o *object) []kv {
		if o == nil || len(o.keys) == 0 {
			return nil
		}
		keys := slices.Clone(o.keys)
		slices.Sort(keys)
		out := make([]kv, 0, len(keys))
		for _, k := range keys {
			if v, ok := o.str(k); ok {
				out = append(out, kv{K: k, V: v})
			} else {
				out = append(out, kv{K: k, V: compactJSON(o.vals[k])})
			}
		}
		return out
	}
	u, _ := e.config.str("url")
	cmd, _ := e.config.str("command")
	payload := struct {
		Harness     string   `json:"harness"`
		Scope       string   `json:"scope"`
		Name        string   `json:"name"`
		Type        string   `json:"type"`
		URL         string   `json:"url"`
		Command     string   `json:"command"`
		Args        []string `json:"args"`
		Env         []kv     `json:"env"`
		Headers     []kv     `json:"headers"`
		HTTPHeaders []kv     `json:"http_headers"`
		OAuth       bool     `json:"oauth"`
	}{
		Harness:     harness,
		Scope:       e.scope,
		Name:        e.name,
		Type:        e.typ(),
		URL:         u,
		Command:     cmd,
		Args:        argStrings(e.config),
		Env:         collectMap(e.config.obj("env")),
		Headers:     collectMap(e.config.obj("headers")),
		HTTPHeaders: collectMap(e.config.obj("http_headers")),
		OAuth:       e.config.obj("oauth") != nil,
	}
	b, _ := json.Marshal(payload)
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}

func applyToolFilters(names, enabledTools, disabledTools []string) int {
	disabled := make(map[string]bool, len(disabledTools))
	for _, n := range disabledTools {
		disabled[n] = true
	}
	var enabled map[string]bool
	if len(enabledTools) > 0 {
		enabled = make(map[string]bool, len(enabledTools))
		for _, n := range enabledTools {
			enabled[n] = true
		}
	}
	seen := make(map[string]bool, len(names))
	count := 0
	for _, n := range names {
		if n == "" || seen[n] {
			continue
		}
		seen[n] = true
		if disabled[n] {
			continue
		}
		if enabled != nil && !enabled[n] {
			continue
		}
		count++
	}
	return count
}

func effectiveEnabledToolsCount(enabledTools, disabledTools []string) int {
	disabled := make(map[string]bool, len(disabledTools))
	for _, n := range disabledTools {
		disabled[n] = true
	}
	seen := make(map[string]bool, len(enabledTools))
	count := 0
	for _, n := range enabledTools {
		if n == "" || seen[n] || disabled[n] {
			continue
		}
		seen[n] = true
		count++
	}
	return count
}

func readPhoneCacheToolNames(cachePath string) ([]string, bool) {
	c, err := phonehub.ReadCache(cachePath)
	if err != nil {
		return nil, false
	}
	out := make([]string, 0, len(c.Tools))
	for _, raw := range c.Tools {
		var head struct {
			Name string `json:"name"`
		}
		if json.Unmarshal(raw, &head) == nil && head.Name != "" {
			out = append(out, head.Name)
		}
	}
	return out, true
}

// McpToolBudget 汇总当前工具下已配置 MCP 服务器的工具数预算。
// 默认 includeProject 为 false，跳过项目级 .mcp.json 服务器，避免被动加载时拉起不可信项目脚本；
// refresh 为 false 时仅读取手机缓存与指纹缓存（不启动外部 stdio/HTTP 服务器），refresh 为 true 时按需探测并刷新指纹缓存。
func (s *Store) McpToolBudget(ctx context.Context, cwd string, refresh, includeProject bool) (McpToolBudget, error) {
	cwd = cmp.Or(cwd, s.Home())
	entries, err := s.scanMcp(cwd)
	if err != nil {
		return McpToolBudget{}, err
	}

	harness := s.Harness().Name()
	limit := 0
	if s.Harness() == harnessdef.Codex {
		limit = CodexToolLimit
	}
	budget := McpToolBudget{
		Harness:   harness,
		Limit:     limit,
		CautionAt: CodexToolCautionAt,
		WarningAt: CodexToolWarningAt,
		Level:     "ok",
		Servers:   []McpServerBudget{},
	}

	cache := s.loadMcpToolCountCache()

	for _, e := range entries {
		if w := mcpWinner(entries, e.name); w != nil && w.scope != e.scope {
			continue
		}
		if e.scope == "project" && !includeProject {
			continue
		}

		disabled := e.disabled
		if en, ok := e.config.vals["enabled"].(bool); ok && !en {
			disabled = true
		}
		if disabled {
			budget.Servers = append(budget.Servers, McpServerBudget{
				Name:           e.name,
				Scope:          e.scope,
				Enabled:        false,
				EffectiveCount: 0,
				Known:          true,
				Source:         "disabled",
			})
			continue
		}

		enabledTools := stringItems(e.config.vals["enabled_tools"])
		disabledTools := stringItems(e.config.vals["disabled_tools"])

		if e.name == PhoneMcpServerName {
			if names, ok := readPhoneCacheToolNames(s.phoneCachePath()); ok {
				eff := applyToolFilters(names, enabledTools, disabledTools)
				budget.Servers = append(budget.Servers, McpServerBudget{
					Name:           e.name,
					Scope:          e.scope,
					Enabled:        true,
					RawCount:       len(names),
					EffectiveCount: eff,
					Known:          true,
					Source:         "phone_cache",
				})
				budget.TotalTools += eff
				continue
			}
			if len(enabledTools) > 0 {
				eff := effectiveEnabledToolsCount(enabledTools, disabledTools)
				budget.Servers = append(budget.Servers, McpServerBudget{
					Name:           e.name,
					Scope:          e.scope,
					Enabled:        true,
					EffectiveCount: eff,
					Known:          true,
					Source:         "enabled_tools",
				})
				budget.TotalTools += eff
				continue
			}
			budget.Servers = append(budget.Servers, McpServerBudget{
				Name:    e.name,
				Scope:   e.scope,
				Enabled: true,
				Known:   false,
				Source:  "unknown",
			})
			budget.UnknownServers++
			continue
		}

		key := mcpToolCountCacheKey(harness, e.scope, e.name)
		fp := mcpServerFingerprint(harness, e)

		if !refresh {
			if ce, ok := cache.Entries[key]; ok && ce.Fingerprint == fp {
				eff := applyToolFilters(ce.Tools, enabledTools, disabledTools)
				budget.Servers = append(budget.Servers, McpServerBudget{
					Name:           e.name,
					Scope:          e.scope,
					Enabled:        true,
					RawCount:       len(ce.Tools),
					EffectiveCount: eff,
					Known:          true,
					Source:         "cache",
				})
				budget.TotalTools += eff
				continue
			}
			if len(enabledTools) > 0 {
				eff := effectiveEnabledToolsCount(enabledTools, disabledTools)
				budget.Servers = append(budget.Servers, McpServerBudget{
					Name:           e.name,
					Scope:          e.scope,
					Enabled:        true,
					EffectiveCount: eff,
					Known:          true,
					Source:         "enabled_tools",
				})
				budget.TotalTools += eff
				continue
			}
			budget.Servers = append(budget.Servers, McpServerBudget{
				Name:    e.name,
				Scope:   e.scope,
				Enabled: true,
				Known:   false,
				Source:  "unknown",
			})
			budget.UnknownServers++
			continue
		}

		tools, err := s.McpTools(ctx, e.scope, e.name, cwd)
		if err == nil {
			names := mcpToolNames(tools)
			eff := applyToolFilters(names, enabledTools, disabledTools)
			budget.Servers = append(budget.Servers, McpServerBudget{
				Name:           e.name,
				Scope:          e.scope,
				Enabled:        true,
				RawCount:       len(names),
				EffectiveCount: eff,
				Known:          true,
				Source:         "probe",
			})
			budget.TotalTools += eff
			continue
		}

		if len(enabledTools) > 0 {
			eff := effectiveEnabledToolsCount(enabledTools, disabledTools)
			budget.Servers = append(budget.Servers, McpServerBudget{
				Name:           e.name,
				Scope:          e.scope,
				Enabled:        true,
				EffectiveCount: eff,
				Known:          true,
				Source:         "enabled_tools",
				Error:          err.Error(),
			})
			budget.TotalTools += eff
			continue
		}
		budget.Servers = append(budget.Servers, McpServerBudget{
			Name:    e.name,
			Scope:   e.scope,
			Enabled: true,
			Known:   false,
			Source:  "unknown",
			Error:   err.Error(),
		})
		budget.UnknownServers++
	}

	if budget.Limit > 0 {
		switch {
		case budget.TotalTools >= budget.Limit:
			budget.Level = "exceeded"
		case budget.TotalTools >= budget.WarningAt:
			budget.Level = "warning"
		case budget.TotalTools >= budget.CautionAt:
			budget.Level = "caution"
		default:
			budget.Level = "ok"
		}
	}
	return budget, nil
}
