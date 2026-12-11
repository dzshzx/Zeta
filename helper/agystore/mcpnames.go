package agystore

import (
	"os"
	"strings"

	"github.com/dzshzx/Zeta/helper/internal/agycfg"
)

// Antigravity 给直接调的 MCP 工具起名是 mcp_<服务器>_<工具>，服务器名照原样拼进去（它的程序里是 "mcp_%s_%s"），
// 服务器名和工具名都可能带下划线，只凭名字分不出服务器名在哪结束。这里按这台主机与工作区里生效的服务器名切：
// 用户级配置 ~/.gemini/config/mcp_config.json、未停用的用户级插件、工作区 .agents/plugins/*/mcp_config.json，加上内置保留的 zeta-phone-use 与旧 phone。

// builtinPhoneServers 同时保留内置 Zeta MCP 服务器名（zeta-phone-use、zeta-peers 与旧历史名 phone），即使已卸载配置，历史日志仍能正确切分。
var builtinPhoneServers = []string{"zeta-phone-use", "zeta-peers", "zeta_peers", "phone"}

// configuredMCPServers 返回家目录 home（为空时取当前用户主目录）与工作区 cwd 下生效的 MCP 服务器名列表。
func configuredMCPServers(home, cwd string) []string {
	if home == "" {
		var err error
		home, err = os.UserHomeDir()
		if err != nil {
			return nil
		}
	}
	return agycfg.MCPServerNames(home, cwd)
}

// mcpNameResolver 惰性加载并在同一次会话/归约循环内复用生效的 MCP 服务器列表，避免每遇到一个工具调用都重复探测路径与配置签名。
type mcpNameResolver struct {
	home    string
	cwd     string
	loaded  bool
	servers []string
}

func (r *mcpNameResolver) configured() []string {
	if !r.loaded {
		r.loaded = true
		r.servers = configuredMCPServers(r.home, r.cwd)
	}
	return r.servers
}

func (r *mcpNameResolver) normalizeMCP(name string) string {
	if rest, ok := strings.CutPrefix(name, "mcp_"); ok {
		if srv, tool, ok := splitMCPName(rest, r.configured()); ok {
			return "mcp__" + srv + "__" + tool
		}
		// 没配的服务器：剩下的部分恰好一个下划线时只有一种分法
		if srv, tool, ok := strings.Cut(rest, "_"); ok && srv != "" && tool != "" && !strings.Contains(tool, "_") {
			return "mcp__" + srv + "__" + tool
		}
	}
	if rest, ok := strings.CutPrefix(name, "zeta-phone-use:"); ok && rest != "" {
		return "mcp__zeta-phone-use__" + rest
	}
	if rest, ok := strings.CutPrefix(name, "zeta-peers:"); ok && rest != "" {
		return "mcp__zeta-peers__" + rest
	}
	if rest, ok := strings.CutPrefix(name, "phone:"); ok && rest != "" {
		return "mcp__phone__" + rest
	}
	return name
}

func (r *mcpNameResolver) normalize(name string, args map[string]any) string {
	if name == "call_mcp_tool" {
		srv, _ := args["ServerName"].(string)
		tl, _ := args["ToolName"].(string)
		if srv != "" && tl != "" {
			return "mcp__" + srv + "__" + tl
		}
	}
	return r.normalizeMCP(name)
}

// splitMCPName 把 mcp_ 之后的部分 rest 按已知的服务器名切成服务器和工具：取对得上的最长服务器名，
// 所以服务器 phone_notes 的工具 search（rest 是 phone_notes_search）不会被当成手机工具 notes_search。
func splitMCPName(rest string, servers []string) (srv, tool string, ok bool) {
	candidates := make([]string, 0, len(builtinPhoneServers)+len(servers))
	candidates = append(candidates, builtinPhoneServers...)
	candidates = append(candidates, servers...)
	for _, s := range candidates {
		if len(s) > len(srv) && len(rest) > len(s)+1 && strings.HasPrefix(rest, s+"_") {
			srv = s
		}
	}
	if srv == "" {
		return "", "", false
	}
	return srv, rest[len(srv)+1:], true
}
