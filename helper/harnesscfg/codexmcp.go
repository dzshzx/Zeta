package harnesscfg

import (
	"cmp"
	"context"
	"encoding/json"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/dzshzx/Zeta/helper/harnessdef"
	"github.com/dzshzx/Zeta/helper/locales"
)

// scanCodexMcp 扫描 ~/.codex/config.toml 的 [mcp_servers.<name>] 表。
func (s *Store) scanCodexMcp(_ string) ([]mcpEntry, error) {
	data, size, ok := readHead(codexSettingsPath(s.Home()), 4<<20)
	if int64(len(data)) < size {
		return nil, locales.Err("cfgFileTooBig", "mib", 4)
	}
	if !ok || len(data) == 0 {
		return nil, nil
	}
	root, err := parseTOMLObject(data)
	if err != nil {
		return nil, invalidSettingsErr(s.settingsDisplayPath())
	}
	servers := root.obj("mcp_servers")
	if servers == nil {
		return nil, nil
	}
	var found []mcpEntry
	for _, name := range servers.keys {
		cfg := servers.obj(name)
		if cfg == nil {
			continue
		}
		entryCfg := cloneObject(cfg)
		normalizeCodexMcpEntry(entryCfg)
		found = append(found, mcpEntry{name: name, scope: "user", config: entryCfg})
	}
	return found, nil
}

// normalizeCodexMcpEntry 把 Codex 的 http_headers 映射到通用 headers 键（只读展示与 token 检测用），保留原始字段。
func normalizeCodexMcpEntry(cfg *object) {
	if cfg.obj("headers") == nil {
		if hh := cfg.obj("http_headers"); hh != nil {
			cfg.set("headers", cloneObject(hh))
		}
	}
	if _, ok := cfg.str("type"); !ok {
		if _, hasCmd := cfg.get("command"); hasCmd {
			cfg.set("type", "stdio")
		} else if _, hasURL := cfg.get("url"); hasURL {
			cfg.set("type", "http")
		}
	}
}

func (s *Store) updateCodexMcpFile(edit func(servers *object) error) error {
	_, err := s.updateSettings(func(root *object) error {
		servers, err := childObject(root, "mcp_servers", invalidSettingsErr(s.settingsDisplayPath()))
		if err != nil {
			return err
		}
		if err := edit(servers); err != nil {
			return err
		}
		if servers.len() == 0 {
			root.del("mcp_servers")
		}
		return nil
	})
	return err
}

func (s *Store) addCodexMcpJSON(scope, name string, cfg *object) error {
	if scope != "user" {
		return locales.Err("cfgMcpNotEditable")
	}
	clean := cloneObject(cfg)
	clean.del("type")
	// HTTP/SSE 服务器把 Zeta 通用的 headers 写为 Codex 识别的 http_headers。
	if hdrs := clean.obj("headers"); hdrs != nil {
		if _, hasCmd := clean.get("command"); !hasCmd {
			if hdrs.len() > 0 {
				clean.set("http_headers", cloneObject(hdrs))
			} else {
				clean.del("http_headers")
			}
			clean.del("headers")
		}
	}
	return s.updateCodexMcpFile(func(servers *object) error {
		servers.set(name, clean)
		return nil
	})
}

// upsertCodexHostMcp 在 ~/.codex/config.toml 中基于既有条目合并写入主机托管 MCP（如 zeta-phone-use）：
// 保留用户自定义字段（如 env、自定义 env_vars 与已配置且 >= minToolTimeoutSec 的 tool_timeout_sec），
// 更新 command/args、补齐必需 env_vars，并在缺失、非法或低于下限时补齐 tool_timeout_sec。
func (s *Store) upsertCodexHostMcp(name, cmdPath string, requiredEnvVars []string, minToolTimeoutSec int64) error {
	return s.updateCodexMcpFile(func(servers *object) error {
		var entry *object
		if existing := servers.obj(name); existing != nil {
			entry = cloneObject(existing)
		} else {
			entry = newObject()
		}
		entry.del("type")
		entry.set("command", cmdPath)
		entry.set("args", []any{})
		if len(requiredEnvVars) > 0 {
			entry.set("env_vars", mergeStringItems(stringItems(entry.vals["env_vars"]), requiredEnvVars))
		}
		if minToolTimeoutSec > 0 && !toolTimeoutAtLeast(entry, minToolTimeoutSec) {
			entry.set("tool_timeout_sec", json.Number(strconv.FormatInt(minToolTimeoutSec, 10)))
		}
		servers.set(name, entry)
		return nil
	})
}

func (s *Store) removeCodexMcp(scope, name string) error {
	if scope != "user" {
		return locales.Err("cfgMcpNotEditable")
	}
	return s.updateCodexMcpFile(func(servers *object) error {
		if _, ok := servers.get(name); !ok {
			return locales.Err("cfgMcpNotFound")
		}
		servers.del(name)
		return nil
	})
}

func (s *Store) setCodexMcpToken(scope, name, cwd, token string) error {
	if scope != "user" {
		return locales.Err("cfgMcpNotEditable")
	}
	orig, err := s.entry(scope, name, cwd)
	if err != nil {
		return err
	}
	if orig.typ() == "stdio" {
		return locales.Err("cfgMcpStdioNoToken")
	}
	updated := withToken(orig.config, strings.TrimSpace(token))
	return s.addCodexMcpJSON("user", name, updated)
}

func (s *Store) codexMcpStatus(ctx context.Context, cwd string) (McpStatus, error) {
	cwd = cmp.Or(cwd, s.Home())
	entries, err := s.scanCodexMcp(cwd)
	if err != nil {
		return McpStatus{}, err
	}
	st := McpStatus{Servers: map[string]McpState{}}
	if len(entries) == 0 {
		return st, nil
	}
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	const script = `cd -- "$1" 2>/dev/null || cd; ` + harnessdef.ShellPath + `exec ` + harnessdef.CodexBin + ` mcp list`
	text, code, err := run(ctx, s.loginCommand(ctx, script, []string{cwd}, nil), nil)
	if err != nil || code != 0 {
		for _, e := range entries {
			st.Servers[McpStatusKey(e.scope, e.name)] = codexEntryFallbackState(e)
		}
		applyShadowedMcpStates(entries, s.lang, &st)
		return st, nil
	}
	st = parseCodexMcpList(text, entries)
	applyShadowedMcpStates(entries, s.lang, &st)
	return st, nil
}

func codexEntryFallbackState(e mcpEntry) McpState {
	if enabled, ok := e.config.vals["enabled"].(bool); ok && !enabled {
		return McpState{State: "disabled"}
	}
	return McpState{State: "unknown"}
}

func parseCodexMcpList(output string, entries []mcpEntry) McpStatus {
	st := McpStatus{Servers: map[string]McpState{}}
	byName := map[string]string{}
	for _, line := range strings.Split(output, "\n") {
		fields := strings.Fields(line)
		if len(fields) < 2 || strings.EqualFold(fields[0], "NAME") || strings.HasPrefix(fields[0], "-") {
			continue
		}
		name := fields[0]
		state := "unknown"
		for _, f := range fields[1:] {
			lower := strings.ToLower(f)
			switch {
			case lower == "enabled" || lower == "connected" || lower == "ok":
				state = "connected"
			case lower == "disabled":
				state = "disabled"
			case strings.Contains(lower, "auth"):
				state = "auth"
			case strings.Contains(lower, "fail") || strings.Contains(lower, "error"):
				state = "failed"
			}
		}
		if state != "unknown" || !slices.Contains([]string{"", "Name"}, name) {
			byName[name] = state
		}
	}
	for _, e := range entries {
		state := byName[e.name]
		if state == "" || state == "unknown" {
			st.Servers[McpStatusKey(e.scope, e.name)] = codexEntryFallbackState(e)
			continue
		}
		st.Servers[McpStatusKey(e.scope, e.name)] = McpState{State: state}
	}
	return st
}
