package claudecfg

import (
	"context"

	"github.com/dzshzx/Zeta/helper/harnessdef"
)

// harnessPaths 是一种工具的配置文件位置、格式与 Subagent 扫描规则。
type harnessPaths struct {
	tomlSettings bool
	tomlAgents   bool
	settings     func(home string) string
	agentsDir    func(home string) string
	skillsDir    func(home string) string
	// agentKeys 是 Subagent 定义里认得的键
	agentKeys []string
	// workspaceRoot 是工作目录 cwd 所在的工作区里另有 Subagent（只读列出）的根，没有时为空；nil 是这种工具没有工作区的 Subagent。
	workspaceRoot func(cwd, home string) string
	// workspaceAgentsRel 是工作区根下 Subagent 的相对目录（例如 ".claude/agents"、".agents/agents" 或 ".codex/agents"）。
	workspaceAgentsRel string
}

// harnessDefaults 是一种工具的新对话默认值与本地模型目录读写适配器。
type harnessDefaults struct {
	read              func(ctx context.Context, st *Store, settings *object) Defaults
	setModel          func(ctx context.Context, st *Store, model string) (Defaults, error)
	applyMode         func(settings *object, mode string) error
	setEffort         func(ctx context.Context, st *Store, model, level string) (Defaults, error)
	compactWindowKey  string // 设置文件里上下文窗口的顶层键名（空表示不支持）
	localModelCatalog func(ctx context.Context, st *Store) ModelCatalog
}

// harnessMCP 是一种工具的 MCP 服务器扫描、健康检查与增删改适配器。
type harnessMCP struct {
	scan         func(s *Store, cwd string) ([]mcpEntry, error)
	status       func(s *Store, ctx context.Context, cwd string) (McpStatus, error)
	addJSON      func(s *Store, ctx context.Context, cwd, scope, name string, cfg *object) error
	upsertUser   func(s *Store, ctx context.Context, name string, cfg *object) error
	remove       func(s *Store, ctx context.Context, scope, name, cwd string) error
	setToken     func(s *Store, ctx context.Context, scope, name, cwd, token string) error
	phoneEnvVars []string // 安装 zeta-phone-use 时写入配置以透传的环境变量名列表
}

// harnessMemorySkills 是一种工具的记忆/规则文件与 Skill 适配器。
type harnessMemorySkills struct {
	memory          func(s *Store, cwd, project string) Memory
	checkEditable   func(s *Store, path string) error
	protectedMemory func(home, path, name string) bool
	skills          func(s *Store, cwd string) Skills
	// reservedSkills 是用户的 Skill 不能用的名字
	reservedSkills []string
}

// harnessSpec 是一种工具的配置：名字和能力（harnessdef）加上按职责分组的配置适配器。
// Store 的公开方法照它做，不按名字分支；能力有无查 harnessdef.Caps。
// permissions 为 nil 表示该工具原生不提供工具权限规则表（如 Codex CLI），对应读写一律拒绝。
type harnessSpec struct {
	harnessdef.Harness
	paths        harnessPaths
	defaults     harnessDefaults
	mcp          harnessMCP
	memorySkills harnessMemorySkills
	permissions  *permissionSpec
}

var (
	claudeSpec = harnessSpec{
		Harness: harnessdef.Claude,
		paths: harnessPaths{
			settings:           settingsPath,
			agentsDir:          agentsDir,
			skillsDir:          func(home string) string { return claudeDir(home) + "/skills" },
			agentKeys:          agentKnown,
			workspaceRoot:      claudeWorkspaceRoot,
			workspaceAgentsRel: ".claude/agents",
		},
		defaults: harnessDefaults{
			read: func(_ context.Context, _ *Store, s *object) Defaults { return defaultsOf(s) },
			setModel: func(ctx context.Context, st *Store, model string) (Defaults, error) {
				return st.claudeSetDefaultModel(ctx, model)
			},
			applyMode: applyDefaultMode,
			setEffort: func(ctx context.Context, st *Store, model, level string) (Defaults, error) {
				return st.claudeSetDefaultEffort(ctx, model, level)
			},
			compactWindowKey: "autoCompactWindow",
		},
		mcp: harnessMCP{
			scan:       (*Store).claudeScanMcp,
			status:     (*Store).claudeMcpStatus,
			addJSON:    (*Store).claudeAddJSON,
			upsertUser: (*Store).claudeUpsertUserMcp,
			remove:     (*Store).claudeRemoveMcp,
			setToken:   (*Store).claudeSetMcpToken,
		},
		memorySkills: harnessMemorySkills{
			memory:        (*Store).claudeMemory,
			checkEditable: (*Store).claudeCheckEditable,
			protectedMemory: func(home, path, name string) bool {
				return name == "MEMORY.md" || name == "CLAUDE.md" || name == "CLAUDE.local.md" || path == instructions(home)
			},
			skills:         (*Store).claudeSkills,
			reservedSkills: []string{"synced"},
		},
		permissions: claudePermissions,
	}

	agySpec = harnessSpec{
		Harness: harnessdef.Agy,
		paths: harnessPaths{
			settings:           agySettingsPath,
			agentsDir:          agyAgentsDir,
			skillsDir:          agySkillsDir,
			agentKeys:          agyAgentKnown,
			workspaceRoot:      agyWorkspaceRoot,
			workspaceAgentsRel: ".agents/agents",
		},
		defaults: harnessDefaults{
			read: func(ctx context.Context, st *Store, s *object) Defaults { return st.agyDefaults(ctx, s) },
			setModel: func(ctx context.Context, st *Store, model string) (Defaults, error) {
				return st.setAgyDefaultModel(ctx, model)
			},
			applyMode: applyAgyDefaultMode,
			// agy 的思考强度不分模型存
			setEffort: func(ctx context.Context, st *Store, _, level string) (Defaults, error) {
				return st.setAgyDefaultEffort(ctx, level)
			},
			localModelCatalog: func(ctx context.Context, st *Store) ModelCatalog { return st.agyModelCatalog(ctx) },
		},
		mcp: harnessMCP{
			scan:   (*Store).scanAgyMcp,
			status: (*Store).agyMcpStatus,
			// agy 的 MCP 配置直接改文件，不经命令行，用不到 ctx
			addJSON: func(s *Store, _ context.Context, _, scope, name string, cfg *object) error {
				return s.addAgyJSON(scope, name, cfg)
			},
			upsertUser: func(s *Store, _ context.Context, name string, cfg *object) error {
				return s.addAgyJSON("user", name, cfg)
			},
			remove: func(s *Store, _ context.Context, scope, name, _ string) error { return s.removeAgyMcp(scope, name) },
			setToken: func(s *Store, _ context.Context, scope, name, cwd, token string) error {
				return s.setAgyMcpToken(scope, name, cwd, token)
			},
		},
		memorySkills: harnessMemorySkills{
			memory:        (*Store).agyMemory,
			checkEditable: (*Store).checkAgyEditable,
			protectedMemory: func(home, path, name string) bool {
				return name == "MEMORY.md" || name == "AGENTS.md" || name == "GEMINI.md" || path == instructions(home)
			},
			skills: (*Store).agySkills,
		},
		permissions: agyPermissions,
	}

	codexSpec = harnessSpec{
		Harness: harnessdef.Codex,
		paths: harnessPaths{
			tomlSettings:       true,
			tomlAgents:         true,
			settings:           codexSettingsPath,
			agentsDir:          codexAgentsDir,
			skillsDir:          codexSkillsDir,
			agentKeys:          codexAgentKnown,
			workspaceRoot:      agyWorkspaceRoot,
			workspaceAgentsRel: ".codex/agents",
		},
		defaults: harnessDefaults{
			read: func(_ context.Context, _ *Store, s *object) Defaults { return codexDefaultsOf(s) },
			setModel: func(ctx context.Context, st *Store, model string) (Defaults, error) {
				return st.setCodexDefaultModel(ctx, model)
			},
			applyMode: applyCodexDefaultMode,
			setEffort: func(ctx context.Context, st *Store, _, level string) (Defaults, error) {
				return st.setCodexDefaultEffort(ctx, level)
			},
			compactWindowKey:  "model_context_window",
			localModelCatalog: func(ctx context.Context, st *Store) ModelCatalog { return st.codexModelCatalog(ctx) },
		},
		mcp: harnessMCP{
			scan:   (*Store).scanCodexMcp,
			status: (*Store).codexMcpStatus,
			addJSON: func(s *Store, _ context.Context, _, scope, name string, cfg *object) error {
				return s.addCodexMcpJSON(scope, name, cfg)
			},
			upsertUser: func(s *Store, _ context.Context, name string, cfg *object) error {
				return s.addCodexMcpJSON("user", name, cfg)
			},
			remove: func(s *Store, _ context.Context, scope, name, _ string) error {
				return s.removeCodexMcp(scope, name)
			},
			setToken: func(s *Store, _ context.Context, scope, name, cwd, token string) error {
				return s.setCodexMcpToken(scope, name, cwd, token)
			},
			phoneEnvVars: PhoneMcpEnvVars,
		},
		memorySkills: harnessMemorySkills{
			memory:        (*Store).codexMemory,
			checkEditable: (*Store).checkCodexEditable,
			protectedMemory: func(home, path, name string) bool {
				return name == "AGENTS.md" || path == codexInstructionsPath(home)
			},
			skills: (*Store).codexSkills,
		},
	}
)

// specs 是每种工具的配置，按 harnessdef 里的工具取。
var specs = map[harnessdef.Harness]*harnessSpec{
	harnessdef.Claude: &claudeSpec,
	harnessdef.Agy:    &agySpec,
	harnessdef.Codex:  &codexSpec,
}
