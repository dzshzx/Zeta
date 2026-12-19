package claudecfg

import (
	"context"

	"github.com/dzshzx/Zeta/helper/harnessdef"
	"github.com/dzshzx/Zeta/helper/internal/agycfg"
)

type harnessPaths struct {
	tomlSettings   bool
	tomlAgents     bool
	agentToolsList bool // 工具白名单要求 YAML 数组
	settings       func(home string) string
	agentsDir      func(home string) string
	skillsDir      func(home string) string
	agentKeys      []string
	workspaceRoot  func(cwd, home string) string
	// workspaceAgentsRel 是工作区根下 Subagent 的相对目录（例如 ".claude/agents"、".agents/agents" 或 ".codex/agents"）。
	workspaceAgentsRel string
	// editSettings 不为空时 settings 指的文件由它加锁读改写（别的包也写这个文件，共用一把锁）。
	editSettings func(home string, edit func(raw []byte, exists bool) ([]byte, error)) error
}

type harnessDefaults struct {
	read              func(ctx context.Context, st *Store, settings *object) Defaults
	prepare           func(ctx context.Context, st *Store) *Store // 拿账号锁之前先取好慢的数据
	prepareModel      func(ctx context.Context, st *Store) *Store // 同上，setModel 要用的
	setModel          func(ctx context.Context, st *Store, model string) (Defaults, error)
	applyMode         func(settings *object, mode string) error // 逐项设权限的工具没有，改用 applyPermission
	applyPermission   func(settings *object, key, value string)
	setEffort         func(ctx context.Context, st *Store, model, level string) (Defaults, error)
	setWindow         func(context.Context, *Store, int64) (Defaults, error)
	localModelCatalog func(ctx context.Context, st *Store) ModelCatalog
}

type harnessMCP struct {
	scan         func(s *Store, cwd string) ([]mcpEntry, error)
	status       func(s *Store, ctx context.Context, cwd string) (McpStatus, error)
	addJSON      func(s *Store, ctx context.Context, cwd, scope, name string, cfg *object) error
	upsertUser   func(s *Store, ctx context.Context, name string, cfg *object) error
	remove       func(s *Store, ctx context.Context, scope, name, cwd string) error
	setToken     func(s *Store, ctx context.Context, scope, name, cwd, token string) error
	phoneEnvVars []string
}

type harnessMemorySkills struct {
	memory           func(s *Store, cwd, project string) Memory
	checkEditable    func(s *Store, path string) error
	protectedMemory  func(home, path, name string) bool
	skills           func(s *Store, cwd string) Skills
	skillEnabled     func(s *Store, name string) bool
	setSkillEnabled  func(s *Store, sk Skill, enabled bool) error
	cleanSkillConfig func(s *Store, name string) error
	reservedSkills   []string
}

type harnessHooks struct {
	read       func(s *Store, cwd string) (AgyHooksView, error)
	setEnabled func(s *Store, cwd, scope, name string, enabled bool) (AgyHooksView, error)
	save       func(s *Store, cwd string, draft AgyHookDraft) (AgyHooksView, error)
	delete     func(s *Store, cwd, scope, name, rev string) (AgyHooksView, error)
}

type harnessPlugins struct {
	list       func(s *Store, ctx context.Context) ([]AgyPlugin, error)
	setEnabled func(s *Store, ctx context.Context, name string, enabled bool) ([]AgyPlugin, error)
	op         func(s *Store, ctx context.Context, verb, arg string) ([]AgyPlugin, error)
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
	hooks        *harnessHooks
	plugins      *harnessPlugins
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
			setWindow: func(ctx context.Context, st *Store, tokens int64) (Defaults, error) {
				return st.editDefaults(ctx, func(s *object) error { setTokenCount(s, "autoCompactWindow", tokens); return nil })
			},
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
			skills:           (*Store).claudeSkills,
			skillEnabled:     (*Store).claudeSkillEnabled,
			setSkillEnabled:  (*Store).setClaudeSkillEnabled,
			cleanSkillConfig: (*Store).cleanClaudeSkillConfig,
			reservedSkills:   []string{"synced"},
		},
		permissions: claudePermissions,
		hooks: &harnessHooks{
			read:       (*Store).claudeReadHooks,
			setEnabled: (*Store).claudeSetHookEnabled,
			save:       (*Store).claudeSaveHook,
			delete:     (*Store).claudeDeleteHook,
		},
		plugins: &harnessPlugins{
			list:       (*Store).claudeListPlugins,
			setEnabled: (*Store).verbSetPluginEnabled,
			op:         (*Store).claudePluginOp,
		},
	}

	agySpec = harnessSpec{
		Harness: harnessdef.Agy,
		paths: harnessPaths{
			settings:           agycfg.SettingsPath,
			agentsDir:          agyAgentsDir,
			skillsDir:          agySkillsDir,
			agentKeys:          agyAgentKnown,
			agentToolsList:     true,
			workspaceRoot:      agyWorkspaceRoot,
			workspaceAgentsRel: ".agents/agents",
			editSettings:       agycfg.EditSettings,
		},
		defaults: harnessDefaults{
			read:         func(ctx context.Context, st *Store, s *object) Defaults { return st.agyDefaults(ctx, s) },
			prepare:      func(ctx context.Context, st *Store) *Store { return st.prepareAgyCatalog(ctx, false) },
			prepareModel: func(ctx context.Context, st *Store) *Store { return st.prepareAgyCatalog(ctx, true) },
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
		hooks: &harnessHooks{
			read:       (*Store).agyReadHooks,
			setEnabled: (*Store).agySetHookEnabled,
			save:       (*Store).agySaveHook,
			delete:     (*Store).agyDeleteHook,
		},
		plugins: &harnessPlugins{
			list:       (*Store).agyListPlugins,
			setEnabled: (*Store).verbSetPluginEnabled,
			op:         (*Store).agyPluginOp,
		},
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
			read: func(_ context.Context, st *Store, s *object) Defaults {
				return codexDefaultsOf(s, codexModelEntries(st.Home()), st.relayModel)
			},
			setModel: func(ctx context.Context, st *Store, model string) (Defaults, error) {
				return st.setCodexDefaultModel(ctx, model)
			},
			applyPermission: setCodexPermission,
			setEffort: func(ctx context.Context, st *Store, _, level string) (Defaults, error) {
				return st.setCodexDefaultEffort(ctx, level)
			},
			setWindow: func(_ context.Context, st *Store, tokens int64) (Defaults, error) {
				return st.setCodexWindow(tokens)
			},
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
			skills:           (*Store).codexSkills,
			skillEnabled:     (*Store).codexSkillEnabled,
			setSkillEnabled:  (*Store).setCodexSkillEnabled,
			cleanSkillConfig: (*Store).cleanCodexSkillConfig,
		},
		hooks: &harnessHooks{
			read: (*Store).codexReadHooks,
			setEnabled: func(s *Store, cwd, _, name string, enabled bool) (AgyHooksView, error) {
				return s.codexSetHookEnabled(cwd, name, enabled)
			},
			save:   (*Store).codexSaveHook,
			delete: (*Store).codexDeleteHook,
		},
		plugins: &harnessPlugins{
			list:       (*Store).codexListPlugins,
			setEnabled: (*Store).codexSetPluginEnabled,
			op:         (*Store).codexPluginOp,
		},
	}
)

var specs = map[harnessdef.Harness]*harnessSpec{
	harnessdef.Claude: &claudeSpec,
	harnessdef.Agy:    &agySpec,
	harnessdef.Codex:  &codexSpec,
}
