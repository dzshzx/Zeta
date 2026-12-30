package bridgekit

import (
	"slices"
	"strings"

	"github.com/dzshzx/Zeta/helper/harnesscfg"
)

// PermRule 是一条解析后的工具/表单权限规则。
type PermRule struct {
	Raw        string
	name       string
	pattern    string
	hasPattern bool
	isAction   bool
}

// ParsePermRules 将原始权限规则字符串切片解析为结构化 PermRule 列表，自动忽略空串与畸形规则。
func ParsePermRules(raw []string) []PermRule {
	if len(raw) == 0 {
		return nil
	}
	out := make([]PermRule, 0, len(raw))
	for _, r := range raw {
		trimmed := strings.TrimSpace(r)
		if trimmed == "" {
			continue
		}
		name, pattern, hasPattern, ok := harnesscfg.SplitRulePattern(trimmed)
		if !ok {
			continue
		}
		out = append(out, PermRule{
			Raw:        trimmed,
			name:       name,
			pattern:    pattern,
			hasPattern: hasPattern,
			isAction:   hasPattern && isPermAction(name),
		})
	}
	return out
}

// MergePermRules 按原始规则文本去重合并多组权限规则，保留首次出现的顺序。
func MergePermRules(groups ...[]PermRule) []PermRule {
	var total int
	for _, g := range groups {
		total += len(g)
	}
	if total == 0 {
		return nil
	}
	seen := make(map[string]struct{}, total)
	out := make([]PermRule, 0, total)
	for _, g := range groups {
		for _, r := range g {
			if _, ok := seen[r.Raw]; ok {
				continue
			}
			seen[r.Raw] = struct{}{}
			out = append(out, r)
		}
	}
	return out
}

// MatchToolRule 判断指定工具调用（工具名 + 输入参数）是否命中任意一条权限规则。
func MatchToolRule(toolName string, input map[string]any, rules []PermRule) bool {
	for _, rule := range rules {
		if matchPermRule(rule, toolName, input) {
			return true
		}
	}
	return false
}

// MatchElicitationRule 判断 MCP/通用表单 elicitation 请求是否命中任意一条权限规则。
func MatchElicitationRule(serverName, toolName, mode, url string, rules []PermRule) bool {
	if len(rules) == 0 {
		return false
	}
	elicitInput := map[string]any{}
	if m := strings.TrimSpace(mode); m != "" {
		elicitInput["mode"] = m
	}
	if u := strings.TrimSpace(url); u != "" {
		elicitInput["url"] = u
	}
	if MatchToolRule("elicitation", elicitInput, rules) {
		return true
	}
	srv := strings.TrimSpace(serverName)
	tool := strings.TrimSpace(toolName)
	if srv != "" {
		mcpTool := "mcp__" + srv
		mcpInput := map[string]any{"server_name": srv}
		if tool != "" {
			mcpTool += "__" + tool
			mcpInput["tool_name"] = tool
		}
		if MatchToolRule(mcpTool, mcpInput, rules) {
			return true
		}
	}
	return tool != "" && MatchToolRule(tool, elicitInput, rules)
}

func matchPermRule(rule PermRule, toolName string, input map[string]any) bool {
	if !rule.hasPattern {
		if toolName == rule.name {
			return true
		}
		if strings.ContainsRune(rule.name, '*') && wildcardMatch(rule.name, toolName) {
			return true
		}
		if strings.HasPrefix(rule.name, "mcp__") && strings.Count(rule.name, "__") == 1 &&
			!strings.ContainsRune(rule.name, '*') && strings.HasPrefix(toolName, rule.name+"__") {
			return true
		}
		return false
	}
	if rule.isAction {
		return matchActionRule(rule.name, rule.pattern, toolName, input)
	}
	if toolName != rule.name {
		return false
	}
	if strings.TrimSpace(rule.pattern) == "" {
		return false
	}
	if rule.pattern == "*" {
		return true
	}
	return matchToolInputPattern(toolName, rule.pattern, input)
}

func isPermAction(name string) bool {
	return slices.Contains(harnesscfg.AgyPermActions, name)
}

func matchActionRule(action, target, toolName string, input map[string]any) bool {
	target = strings.TrimSpace(target)
	if target == "" {
		return false
	}
	if action == "mcp" {
		return matchMCPActionTarget(target, toolName, input)
	}
	if !toolMatchesAction(action, toolName, input) {
		return false
	}
	if target == "*" {
		return true
	}
	if action == "command" || action == "unsandboxed" {
		return matchCommandPattern(target, extractCommandInput(input))
	}
	return matchToolInputPattern(toolName, target, input)
}

func toolMatchesAction(action, toolName string, input map[string]any) bool {
	switch action {
	case "command":
		return IsCommandTool(toolName)
	case "read_file":
		return IsReadFileTool(toolName)
	case "write_file":
		return IsWriteFileTool(toolName)
	case "read_url":
		return IsReadURLTool(toolName)
	case "execute_url", "download_url":
		return toolName == action
	case "unsandboxed":
		return toolName == "unsandboxed" || (IsCommandTool(toolName) && isUnsandboxedInput(input))
	default:
		return false
	}
}

func matchToolInputPattern(toolName, pattern string, input map[string]any) bool {
	switch {
	case IsCommandTool(toolName):
		return matchCommandPattern(pattern, extractCommandInput(input))
	case IsReadFileTool(toolName) || IsWriteFileTool(toolName):
		return matchGlobInput(pattern, ExtractPathInput(input))
	case IsReadURLTool(toolName) || toolName == "execute_url" || toolName == "download_url":
		return matchGlobInput(pattern, extractURLInput(input))
	case toolName == "elicitation":
		if u := firstString(input, "url", "URL", "Url"); u != "" && matchGlobInput(pattern, u) {
			return true
		}
		if m := firstString(input, "mode"); m != "" && wildcardMatch(pattern, m) {
			return true
		}
		return false
	default:
		return false
	}
}

// IsCommandTool 判断工具名是否属于命令执行类工具。
func IsCommandTool(name string) bool {
	switch name {
	case "run_command", "Bash", "exec_command", "shell":
		return true
	}
	return false
}

// IsReadFileTool 判断工具名是否属于文件只读/搜索类工具。
func IsReadFileTool(name string) bool {
	switch name {
	case "read_file", "view_file", "view_file_outline", "view_code_item", "list_dir", "find_by_name", "grep_search", "Read", "Glob", "Grep":
		return true
	}
	return false
}

// IsWriteFileTool 判断工具名是否属于文件写入/修改类工具。
func IsWriteFileTool(name string) bool {
	switch name {
	case "write_file", "write_to_file", "edit_file", "multi_edit_file", "replace_file_content", "multi_replace_file_content", "Write", "Edit", "MultiEdit", "file_change", "apply_patch":
		return true
	}
	return false
}

// IsReadURLTool 判断工具名是否属于网络读取/搜索类工具。
func IsReadURLTool(name string) bool {
	switch name {
	case "read_url_content", "read_url", "search_web", "WebFetch", "WebSearch":
		return true
	}
	return false
}

// ExtractPathInput 从工具输入参数中提取首个非空路径字段。
func ExtractPathInput(input map[string]any) string {
	return firstString(input, "Path", "TargetFile", "AbsolutePath", "File", "file_path", "path", "grantRoot", "GrantRoot", "DirectoryPath", "SearchPath", "SearchDirectory")
}

func extractCommandInput(input map[string]any) string {
	return firstString(input, "CommandLine", "command", "cmd")
}

func extractURLInput(input map[string]any) string {
	return firstString(input, "Url", "url", "URL", "query", "Query", "domain")
}

func isUnsandboxedInput(input map[string]any) bool {
	if v, ok := input["unsandboxed"].(bool); ok && v {
		return true
	}
	if v, ok := input["dangerouslyDisableSandbox"].(bool); ok && v {
		return true
	}
	if v, ok := input["sandbox"].(bool); ok && !v {
		return true
	}
	return false
}

// matchMCPActionTarget 解析 mcp(<target>) 规则目标，兼容：
//   - *
//   - <server>
//   - <server>/*
//   - <server>/<tool>
//   - <server>:<tool>
//   - <server>__<tool>
func matchMCPActionTarget(target, toolName string, input map[string]any) bool {
	srv, tool, isMCP := extractMCPIdentity(toolName, input)
	if !isMCP {
		return false
	}
	if target == "*" {
		return true
	}
	wantSrv, wantTool := splitMCPTarget(target)
	if wantSrv == "" || wantTool == "" {
		return false
	}
	if srv != "" {
		if !wildcardMatch(wantSrv, srv) {
			return false
		}
		if tool == "" {
			return wantTool == "*"
		}
		return wildcardMatch(wantTool, tool)
	}
	rest, ok := strings.CutPrefix(toolName, "mcp_")
	if !ok {
		return false
	}
	return wildcardMatch(wantSrv+"_"+wantTool, rest)
}

func splitMCPTarget(target string) (server, tool string) {
	for _, sep := range []string{"/", ":", "__"} {
		if srv, tl, ok := strings.Cut(target, sep); ok {
			return srv, tl
		}
	}
	return target, "*"
}

func extractMCPIdentity(toolName string, input map[string]any) (server, tool string, isMCP bool) {
	if rest, ok := strings.CutPrefix(toolName, "mcp__"); ok {
		if srv, tl, hasSep := strings.Cut(rest, "__"); hasSep {
			if srv != "" && tl != "" {
				return srv, tl, true
			}
			if srv != "" {
				return srv, "", true
			}
		} else if rest != "" {
			return rest, "", true
		}
	}
	if srv := firstString(input, "ServerName", "server_name"); srv != "" {
		if tl := firstString(input, "ToolName", "tool_name"); tl != "" {
			return srv, tl, true
		}
		if toolName == "list_resources" || toolName == "read_resource" {
			return srv, toolName, true
		}
	}
	if strings.HasPrefix(toolName, "mcp_") {
		return "", "", true
	}
	return "", "", false
}

func matchCommandPattern(pattern, cmd string) bool {
	pattern = strings.TrimSpace(pattern)
	cmd = strings.TrimSpace(cmd)
	if cmd == "" {
		return false
	}
	if pattern == "" || pattern == "*" {
		return true
	}
	if prefix, ok := strings.CutSuffix(pattern, ":*"); ok {
		prefix = strings.TrimSpace(prefix)
		if prefix == "" {
			return true
		}
		return cmd == prefix || strings.HasPrefix(cmd, prefix+" ") || strings.HasPrefix(cmd, prefix+"\t")
	}
	return wildcardMatch(pattern, cmd)
}

func matchGlobInput(pattern, val string) bool {
	if val == "" {
		return false
	}
	return wildcardMatch(pattern, val)
}

func wildcardMatch(pattern, s string) bool {
	pi, si := 0, 0
	starIdx, matchIdx := -1, 0
	for si < len(s) {
		switch {
		case pi < len(pattern) && pattern[pi] == '*':
			starIdx = pi
			matchIdx = si
			pi++
		case pi < len(pattern) && pattern[pi] == s[si]:
			pi++
			si++
		case starIdx != -1:
			pi = starIdx + 1
			matchIdx++
			si = matchIdx
		default:
			return false
		}
	}
	for pi < len(pattern) && pattern[pi] == '*' {
		pi++
	}
	return pi == len(pattern)
}

func firstString(m map[string]any, keys ...string) string {
	for _, k := range keys {
		if s, _ := m[k].(string); strings.TrimSpace(s) != "" {
			return strings.TrimSpace(s)
		}
	}
	return ""
}
