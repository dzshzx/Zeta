package claudecfg

import "context"

// toolConfig 是一种工具的配置在读写上和别的工具不同的那部分：Store 的公开方法照它做，不按名字分支。能力有无的
// （能不能设上下文窗口、单独启停 Skill 等）不在这里，查 harnessdef.Caps。Claude Code 的实现在各功能文件里（claude 开头），
// Antigravity 的在 agy*.go 里。
type toolConfig interface {
	defaults(st *Store, settings *object) Defaults
	setDefaultModel(st *Store, model string) (Defaults, error)
	applyDefaultMode(settings *object, mode string) error
	setDefaultEffort(st *Store, model, level string) (Defaults, error)

	scanMcp(s *Store, cwd string) ([]mcpEntry, error)
	mcpStatus(s *Store, ctx context.Context, cwd string) (McpStatus, error)
	addMcpJSON(s *Store, ctx context.Context, cwd, scope, name string, cfg *object) error
	removeMcp(s *Store, ctx context.Context, scope, name, cwd string) error
	setMcpToken(s *Store, ctx context.Context, scope, name, cwd, token string) error

	memory(s *Store, cwd, project string) Memory
	checkEditable(s *Store, path string) error
	skills(s *Store, cwd string) Skills
	// workspaceRoot 是工作目录 cwd 所在的工作区里另有 Subagent（只读列出）的根，没有时为空。
	workspaceRoot(cwd, home string) string

	permissionsView(s *Store, rs Rules, cwd, server string, tools []string) PermissionsView
	withTool(o *object, tool string, b Behavior) error
	withBulk(o *object, g PermissionGroup, enable bool) error
	ruleProblem(rule string) error
}

type claudeConfig struct{}

func (claudeConfig) defaults(_ *Store, s *object) Defaults { return defaultsOf(s) }
func (claudeConfig) setDefaultModel(st *Store, model string) (Defaults, error) {
	return st.claudeSetDefaultModel(model)
}
func (claudeConfig) applyDefaultMode(s *object, mode string) error { return applyDefaultMode(s, mode) }
func (claudeConfig) setDefaultEffort(st *Store, model, level string) (Defaults, error) {
	return st.claudeSetDefaultEffort(model, level)
}
func (claudeConfig) scanMcp(s *Store, cwd string) ([]mcpEntry, error) { return s.claudeScanMcp(cwd) }
func (claudeConfig) mcpStatus(s *Store, ctx context.Context, cwd string) (McpStatus, error) {
	return s.claudeMcpStatus(ctx, cwd)
}
func (claudeConfig) addMcpJSON(s *Store, ctx context.Context, cwd, scope, name string, cfg *object) error {
	return s.claudeAddJSON(ctx, cwd, scope, name, cfg)
}
func (claudeConfig) removeMcp(s *Store, ctx context.Context, scope, name, cwd string) error {
	return s.claudeRemoveMcp(ctx, scope, name, cwd)
}
func (claudeConfig) setMcpToken(s *Store, ctx context.Context, scope, name, cwd, token string) error {
	return s.claudeSetMcpToken(ctx, scope, name, cwd, token)
}
func (claudeConfig) memory(s *Store, cwd, project string) Memory { return s.claudeMemory(cwd, project) }
func (claudeConfig) checkEditable(s *Store, path string) error   { return s.claudeCheckEditable(path) }
func (claudeConfig) skills(s *Store, cwd string) Skills          { return s.claudeSkills(cwd) }
func (claudeConfig) workspaceRoot(string, string) string         { return "" }
func (claudeConfig) permissionsView(s *Store, rs Rules, cwd, server string, tools []string) PermissionsView {
	return s.claudePermissionsView(rs, cwd, server, tools)
}
func (claudeConfig) withTool(o *object, tool string, b Behavior) error { return withTool(o, tool, b) }
func (claudeConfig) withBulk(o *object, g PermissionGroup, enable bool) error {
	return withBulk(o, g, enable)
}
func (claudeConfig) ruleProblem(rule string) error { return RuleProblem(rule) }

type agyConfig struct{}

func (agyConfig) defaults(st *Store, s *object) Defaults { return st.agyDefaults(s) }

// setDefaultModel、setDefaultEffort：agy 的默认模型和思考强度不分模型存。
func (agyConfig) setDefaultModel(st *Store, model string) (Defaults, error) {
	return st.setAgyDefaultModel(model)
}
func (agyConfig) applyDefaultMode(s *object, mode string) error { return applyAgyDefaultMode(s, mode) }
func (agyConfig) setDefaultEffort(st *Store, _, level string) (Defaults, error) {
	return st.setAgyDefaultEffort(level)
}
func (agyConfig) scanMcp(s *Store, cwd string) ([]mcpEntry, error) { return s.scanAgyMcp(cwd) }
func (agyConfig) mcpStatus(s *Store, ctx context.Context, cwd string) (McpStatus, error) {
	return s.agyMcpStatus(ctx, cwd)
}
func (agyConfig) addMcpJSON(s *Store, _ context.Context, _, scope, name string, cfg *object) error {
	return s.addAgyJSON(scope, name, cfg)
}
func (agyConfig) removeMcp(s *Store, _ context.Context, scope, name, _ string) error {
	return s.removeAgyMcp(scope, name)
}
func (agyConfig) setMcpToken(s *Store, _ context.Context, scope, name, cwd, token string) error {
	return s.setAgyMcpToken(scope, name, cwd, token)
}
func (agyConfig) memory(s *Store, cwd, project string) Memory { return s.agyMemory(cwd, project) }
func (agyConfig) checkEditable(s *Store, path string) error   { return s.checkAgyEditable(path) }
func (agyConfig) skills(s *Store, cwd string) Skills          { return s.agySkills(cwd) }
func (agyConfig) workspaceRoot(cwd, home string) string       { return agyWorkspaceRoot(cwd, home) }
func (agyConfig) permissionsView(s *Store, rs Rules, cwd, server string, tools []string) PermissionsView {
	return s.agyPermissionsView(rs, cwd, server, tools)
}
func (agyConfig) withTool(o *object, tool string, b Behavior) error { return agyWithTool(o, tool, b) }
func (agyConfig) withBulk(o *object, g PermissionGroup, enable bool) error {
	return agyWithBulk(o, g, enable)
}
func (agyConfig) ruleProblem(rule string) error { return agyRuleProblem(rule) }
