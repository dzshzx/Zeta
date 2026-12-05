package claudecfg

import (
	"context"

	"github.com/dzshzx/Zeta/helper/harnessdef"
)

// harnessSpec 是一种工具的配置：名字和能力（harnessdef）、文件在哪、各页用到的表，和读写上与别的工具不同的那部分。
// Store 的公开方法照它做，不按名字分支。能力有无的（能不能设上下文窗口、单独启停 Skill 等）查 harnessdef.Caps。
// Claude Code 的读写函数在各功能文件里（claude 开头），Antigravity 的在 agy*.go 里。
type harnessSpec struct {
	harnessdef.Harness
	tomlSettings    bool
	settingsPath    func(home string) string
	agentsDir       func(home string) string
	skillsDir       func(home string) string
	commonTools     []ToolInfo
	otherTools      []ToolInfo
	builtinGroup    func() PermissionGroup
	protectedMemory func(home, path, name string) bool
	// agentKeys 是 Subagent 定义里认得的键
	agentKeys []string
	// reservedSkills 是用户的 Skill 不能用的名字
	reservedSkills []string
	// workspaceRoot 是工作目录 cwd 所在的工作区里另有 Subagent（只读列出）的根，没有时为空；nil 是这种工具没有工作区的 Subagent。
	workspaceRoot func(cwd, home string) string
	// workspaceAgentsRel 是工作区根下 Subagent 的相对目录（例如 ".claude/agents" 或 ".agents/agents"）。
	workspaceAgentsRel string

	defaults          func(ctx context.Context, st *Store, settings *object) Defaults
	setDefaultModel   func(ctx context.Context, st *Store, model string) (Defaults, error)
	applyDefaultMode  func(settings *object, mode string) error
	setDefaultEffort  func(ctx context.Context, st *Store, model, level string) (Defaults, error)
	localModelCatalog func(ctx context.Context, st *Store) ModelCatalog

	scanMcp     func(s *Store, cwd string) ([]mcpEntry, error)
	mcpStatus   func(s *Store, ctx context.Context, cwd string) (McpStatus, error)
	addMcpJSON  func(s *Store, ctx context.Context, cwd, scope, name string, cfg *object) error
	removeMcp   func(s *Store, ctx context.Context, scope, name, cwd string) error
	setMcpToken func(s *Store, ctx context.Context, scope, name, cwd, token string) error

	memory        func(s *Store, cwd, project string) Memory
	checkEditable func(s *Store, path string) error
	skills        func(s *Store, cwd string) Skills

	permissionsView func(s *Store, rs Rules, cwd, server string, tools []string) PermissionsView
	withTool        func(o *object, tool string, b Behavior) error
	withBulk        func(o *object, g PermissionGroup, enable bool) error
	ruleProblem     func(rule string) error
}

var (
	claudeSpec = harnessSpec{
		Harness:      harnessdef.Claude,
		settingsPath: settingsPath,
		agentsDir:    agentsDir,
		skillsDir:    func(home string) string { return claudeDir(home) + "/skills" },
		commonTools:  CommonTools,
		otherTools:   OtherTools,
		builtinGroup: BuiltinGroup,
		protectedMemory: func(home, path, name string) bool {
			return name == "MEMORY.md" || name == "CLAUDE.md" || name == "CLAUDE.local.md" || path == instructions(home)
		},
		agentKeys:          agentKnown,
		reservedSkills:     []string{"synced"},
		workspaceRoot:      claudeWorkspaceRoot,
		workspaceAgentsRel: ".claude/agents",

		defaults: func(_ context.Context, _ *Store, s *object) Defaults { return defaultsOf(s) },
		setDefaultModel: func(ctx context.Context, st *Store, model string) (Defaults, error) {
			return st.claudeSetDefaultModel(ctx, model)
		},
		applyDefaultMode: applyDefaultMode,
		setDefaultEffort: func(ctx context.Context, st *Store, model, level string) (Defaults, error) {
			return st.claudeSetDefaultEffort(ctx, model, level)
		},

		scanMcp:     (*Store).claudeScanMcp,
		mcpStatus:   (*Store).claudeMcpStatus,
		addMcpJSON:  (*Store).claudeAddJSON,
		removeMcp:   (*Store).claudeRemoveMcp,
		setMcpToken: (*Store).claudeSetMcpToken,

		memory:        (*Store).claudeMemory,
		checkEditable: (*Store).claudeCheckEditable,
		skills:        (*Store).claudeSkills,

		permissionsView: (*Store).claudePermissionsView,
		withTool:        withTool,
		withBulk:        withBulk,
		ruleProblem:     RuleProblem,
	}
	agySpec = harnessSpec{
		Harness:      harnessdef.Agy,
		settingsPath: agySettingsPath,
		agentsDir:    agyAgentsDir,
		skillsDir:    agySkillsDir,
		commonTools:  AgyCommonTools,
		otherTools:   AgyOtherTools,
		builtinGroup: AgyBuiltinGroup,
		protectedMemory: func(home, path, name string) bool {
			return name == "MEMORY.md" || name == "AGENTS.md" || name == "GEMINI.md" || path == instructions(home)
		},
		agentKeys:          agyAgentKnown,
		workspaceRoot:      agyWorkspaceRoot,
		workspaceAgentsRel: ".agents/agents",

		defaults: func(ctx context.Context, st *Store, s *object) Defaults { return st.agyDefaults(ctx, s) },
		setDefaultModel: func(ctx context.Context, st *Store, model string) (Defaults, error) {
			return st.setAgyDefaultModel(ctx, model)
		},
		applyDefaultMode: applyAgyDefaultMode,
		// agy 的思考强度不分模型存
		setDefaultEffort: func(ctx context.Context, st *Store, _, level string) (Defaults, error) {
			return st.setAgyDefaultEffort(ctx, level)
		},
		localModelCatalog: func(ctx context.Context, st *Store) ModelCatalog { return st.agyModelCatalog(ctx) },

		scanMcp:   (*Store).scanAgyMcp,
		mcpStatus: (*Store).agyMcpStatus,
		// agy 的 MCP 配置直接改文件，不经命令行，用不到 ctx
		addMcpJSON: func(s *Store, _ context.Context, _, scope, name string, cfg *object) error {
			return s.addAgyJSON(scope, name, cfg)
		},
		removeMcp: func(s *Store, _ context.Context, scope, name, _ string) error { return s.removeAgyMcp(scope, name) },
		setMcpToken: func(s *Store, _ context.Context, scope, name, cwd, token string) error {
			return s.setAgyMcpToken(scope, name, cwd, token)
		},

		memory:        (*Store).agyMemory,
		checkEditable: (*Store).checkAgyEditable,
		skills:        (*Store).agySkills,

		permissionsView: (*Store).agyPermissionsView,
		withTool:        agyWithTool,
		withBulk:        agyWithBulk,
		ruleProblem:     agyRuleProblem,
	}
	codexSpec = harnessSpec{
		Harness:      harnessdef.Codex,
		tomlSettings: true,
		settingsPath: codexSettingsPath,
		agentsDir:    codexAgentsDir,
		skillsDir:    codexSkillsDir,
		commonTools:  CodexCommonTools,
		otherTools:   CodexOtherTools,
		builtinGroup: CodexBuiltinGroup,
		protectedMemory: func(home, path, name string) bool {
			return name == "AGENTS.md" || path == codexInstructionsPath(home)
		},
		agentKeys:     codexAgentKnown,
		workspaceRoot: agyWorkspaceRoot,

		defaults: func(_ context.Context, _ *Store, s *object) Defaults { return codexDefaultsOf(s) },
		setDefaultModel: func(ctx context.Context, st *Store, model string) (Defaults, error) {
			return st.setCodexDefaultModel(ctx, model)
		},
		applyDefaultMode: applyCodexDefaultMode,
		setDefaultEffort: func(ctx context.Context, st *Store, _, level string) (Defaults, error) {
			return st.setCodexDefaultEffort(ctx, level)
		},
		localModelCatalog: func(ctx context.Context, st *Store) ModelCatalog { return st.codexModelCatalog(ctx) },

		scanMcp:   (*Store).scanCodexMcp,
		mcpStatus: (*Store).codexMcpStatus,
		addMcpJSON: func(s *Store, _ context.Context, _, scope, name string, cfg *object) error {
			return s.addCodexMcpJSON(scope, name, cfg)
		},
		removeMcp: func(s *Store, _ context.Context, scope, name, _ string) error {
			return s.removeCodexMcp(scope, name)
		},
		setMcpToken: func(s *Store, _ context.Context, scope, name, cwd, token string) error {
			return s.setCodexMcpToken(scope, name, cwd, token)
		},

		memory:        (*Store).codexMemory,
		checkEditable: (*Store).checkCodexEditable,
		skills:        (*Store).codexSkills,

		permissionsView: (*Store).agyPermissionsView,
		withTool:        agyWithTool,
		withBulk:        agyWithBulk,
		ruleProblem:     agyRuleProblem,
	}
)

// specs 是每种工具的配置，按 harnessdef 里的工具取。
var specs = map[harnessdef.Harness]*harnessSpec{
	harnessdef.Claude: &claudeSpec,
	harnessdef.Agy:    &agySpec,
	harnessdef.Codex:  &codexSpec,
}
