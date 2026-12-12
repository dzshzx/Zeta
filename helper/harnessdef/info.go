package harnessdef

import (
	"cmp"
	"slices"
	"strings"
	"sync"

	"github.com/dzshzx/Zeta/helper/locales"
	"github.com/dzshzx/Zeta/helper/sessionproto"
)

// 工具描述（sessionproto.HarnessInfo）的内容：核心经 system.harnesses 下发，中枢没连上核心时用编进自己的这一份。
// 能力从 Caps 来，其余是这种工具不依赖主机的事实。叫法按源语言写、带种类码，中枢按界面语言重说（HarnessInfo.In）。

// option 是要按界面语言说的选项；fixed 是不分语言的（模型名）。
func option(value string, said locales.Msg) sessionproto.HarnessOption {
	return sessionproto.HarnessOption{Value: value, Label: said.In(""), LabelCode: said.Key}
}

func modeOption(value string, said locales.Msg, risk string) sessionproto.HarnessOption {
	return sessionproto.HarnessOption{Value: value, Label: said.In(""), LabelCode: said.Key, Risk: risk}
}

func optionValues(opts []sessionproto.HarnessOption) []string {
	out := make([]string, len(opts))
	for i, o := range opts {
		out[i] = o.Value
	}
	return out
}

func fixed(value, label string) sessionproto.HarnessOption {
	return sessionproto.HarnessOption{Value: value, Label: label}
}

// subagentModelsHead 是两种工具模型菜单都有的前两项：不写、跟随主对话。
func subagentModelsHead() []sessionproto.HarnessOption {
	return []sessionproto.HarnessOption{option("", locales.M("harnessModelDefault")), option("inherit", locales.M("harnessModelInherit"))}
}

// Info 只算一次（claudeInfo），之后给同一份：结果只读。
func (claude) Info() sessionproto.HarnessInfo { return claudeInfo() }

var claudeInfo = sync.OnceValue(func() sessionproto.HarnessInfo {
	c := claude{}
	modeOpts := []sessionproto.HarnessOption{
		modeOption("default", locales.M("harnessModeDefault"), sessionproto.RiskSafe),
		modeOption("acceptEdits", locales.M("harnessModeAcceptEdits"), sessionproto.RiskEdits),
		modeOption("plan", locales.M("harnessModePlan"), sessionproto.RiskPlan),
		modeOption("auto", locales.M("harnessModeAuto"), sessionproto.RiskAuto),
		modeOption("dontAsk", locales.M("harnessModeDontAsk"), sessionproto.RiskSafe),
		modeOption("bypassPermissions", locales.M("harnessModeBypass"), sessionproto.RiskDanger),
	}
	return withEffortMenu(sessionproto.HarnessInfo{
		Name:  c.Name(),
		Names: sessionproto.HarnessNames{Title: c.DisplayName(), Short: "Claude", CLI: "Claude Code", Command: "claude", Site: "claude.ai"},
		Files: sessionproto.HarnessFiles{Instructions: "CLAUDE.md", GlobalRules: "~/.claude/CLAUDE.md", MemoryIndex: "MEMORY.md",
			ConfigDir: "~/.claude", Settings: "~/.claude/settings.json", Agents: "~/.claude/agents", Skills: "~/.claude/skills",
			Hooks: "~/.claude/settings.json", ProjectHooks: ".claude/settings.json"},
		Login:                 sessionproto.LoginCodeWithState,
		Relay:                 sessionproto.HarnessRelay{Protocol: "Anthropic Messages", KeyHint: "sk-…"},
		RuleExample:           "Bash(npm run test:*)",
		EffortCommand:         "/effort",
		Caps:                  c.Caps().HarnessCaps,
		PermissionModes:       optionValues(modeOpts),
		PermissionModeOptions: modeOpts,
		DefaultMode:           "default",
		ModeUnset:             option("", locales.M("harnessModeUnsetPermissions")),
		FallbackModels:        []sessionproto.HarnessOption{fixed("fable", "Fable"), fixed("opus", "Opus"), fixed("sonnet", "Sonnet"), fixed("haiku", "Haiku")},
		ModelEfforts:          []sessionproto.HarnessModelEffort{{Match: "haiku", Levels: []string{"low", "medium", "high", "xhigh", "max"}}},
		SubagentModels: append(subagentModelsHead(), fixed("sonnet", "Sonnet"), fixed("opus", "Opus"),
			fixed("haiku", "Haiku"), fixed("fable", "Fable")),
		Tools:      infoTools(c.Tools()),
		HookEvents: sessionproto.ClaudeHookEvents,
	})
})

// Info 同 claude.Info。
func (agy) Info() sessionproto.HarnessInfo { return agyInfo() }

var agyInfo = sync.OnceValue(func() sessionproto.HarnessInfo {
	a := agy{}
	modeOpts := []sessionproto.HarnessOption{
		modeOption("default", locales.M("harnessModeDefault"), sessionproto.RiskSafe),
		modeOption("acceptEdits", locales.M("harnessModeAcceptEdits"), sessionproto.RiskEdits),
		modeOption("plan", locales.M("harnessModePlan"), sessionproto.RiskPlan),
		modeOption("auto", locales.M("harnessModeAuto"), sessionproto.RiskAuto),
	}
	toolPermOpts := []sessionproto.HarnessOption{
		option(AgyToolRequestReview, locales.M("harnessAgyToolPermRequestReview")),
		option(AgyToolProceedInSandbox, locales.M("harnessAgyToolPermProceedInSandbox")),
		option(AgyToolAlwaysProceed, locales.M("harnessAgyToolPermAlwaysProceed")),
		option(AgyToolStrict, locales.M("harnessAgyToolPermStrict")),
	}
	artifactReviewPols := []sessionproto.HarnessOption{
		option(AgyReviewAsk, locales.M("harnessAgyReviewAsk")),
		option(AgyReviewAgent, locales.M("harnessAgyReviewAgent")),
		option(AgyReviewProceed, locales.M("harnessAgyReviewProceed")),
	}
	return withEffortMenu(sessionproto.HarnessInfo{
		Name:  a.Name(),
		Names: sessionproto.HarnessNames{Title: a.DisplayName(), Short: "Antigravity", CLI: "Antigravity CLI", Command: "agy", Provider: "Google"},
		Files: sessionproto.HarnessFiles{Instructions: "AGENTS.md", InstructionsAlt: "GEMINI.md", GlobalRules: "~/.gemini/config/rules/AGENTS.md",
			RulesDir: ".agents/rules", ConfigDir: "~/.gemini", Settings: "~/.gemini/antigravity-cli/settings.json",
			Agents: "~/.gemini/config/agents", Skills: "~/.gemini/config/skills", ReadonlySkills: []string{".agents/skills", "~/.agents/skills"},
			Hooks: "~/.gemini/config/hooks.json", ProjectHooks: ".agents/hooks.json", Sidecars: "~/.gemini/config/config.json"},
		Login:                  sessionproto.LoginCodeOrURL,
		Relay:                  sessionproto.HarnessRelay{Protocol: "Gemini API", KeyHint: "AIza…", URLOptional: true},
		RuleExample:            "command(git status)",
		Caps:                   a.Caps().HarnessCaps,
		PermissionModes:        optionValues(modeOpts),
		PermissionModeOptions:  modeOpts,
		DefaultMode:            "auto",
		ModeUnset:              option("", locales.M("harnessModeUnsetMode")),
		ToolPermissions:        optionValues(toolPermOpts),
		ToolPermissionOptions:  toolPermOpts,
		ArtifactReviewPolicies: artifactReviewPols,
		ModelEfforts:           []sessionproto.HarnessModelEffort{{Match: "", Levels: []string{"low", "medium", "high", "xhigh"}}},
		SubagentModels: append(subagentModelsHead(), fixed("flash_lite", "Flash Lite"), fixed("flash", "Flash"),
			fixed("pro", "Pro")),
		Tools:      infoTools(a.Tools()),
		HookEvents: sessionproto.AgyHookEvents,
	})
})

// Antigravity 的默认工具放行（settings.json 的 toolPermission）取值，描述里的 ToolPermissionOptions 按配置页的顺序列它们。
const (
	AgyToolRequestReview    = "request-review"
	AgyToolProceedInSandbox = "proceed-in-sandbox"
	AgyToolAlwaysProceed    = "always-proceed"
	AgyToolStrict           = "strict"
)

// Antigravity 的产物审查策略（settings.json 的 artifactReviewPolicy）非空取值。
const (
	AgyReviewAsk     = "asks-for-review"
	AgyReviewAgent   = "agent-decides"
	AgyReviewProceed = "always-proceed"
)

// Codex 的自动压缩计数范围（config.toml 的 model_auto_compact_token_limit_scope）非空取值。
const (
	CodexCompactScopeTotal           = "total"
	CodexCompactScopeBodyAfterPrefix = "body_after_prefix"
)

// Info 同 claude.Info。
func (codex) Info() sessionproto.HarnessInfo { return codexInfo() }

// IsAutoApproveMode 按工具各自声明的 PermissionModeOptions 判断 mode 是否属于免逐项人工审批模式（RiskAuto / RiskDanger）；
// mode 为空时回退该工具的 DefaultMode。
func IsAutoApproveMode(h Harness, mode string) bool {
	if h == nil {
		return false
	}
	info := h.Info()
	m := strings.TrimSpace(mode)
	if m == "" {
		m = info.DefaultMode
	}
	for _, opt := range info.PermissionModeOptions {
		if opt.Value == m {
			return opt.Risk == sessionproto.RiskAuto || opt.Risk == sessionproto.RiskDanger
		}
	}
	return false
}

var codexInfo = sync.OnceValue(func() sessionproto.HarnessInfo {
	c := codex{}
	modeOpts := []sessionproto.HarnessOption{
		modeOption(CodexModeOnRequest, locales.M("harnessModeCodexOnRequest"), sessionproto.RiskSafe),
		modeOption(CodexModeAutoReview, locales.M("harnessModeCodexAutoReview"), sessionproto.RiskAuto),
		modeOption(CodexModeNever, locales.M("harnessModeCodexNever"), sessionproto.RiskDanger),
	}
	approvalPolicies := []sessionproto.HarnessOption{
		option(CodexApprovalOnRequest, locales.M("harnessCodexApprovalOnRequest")),
		option(CodexApprovalNever, locales.M("harnessCodexApprovalNever")),
	}
	approvalsReviewers := []sessionproto.HarnessOption{
		option(CodexReviewerUser, locales.M("harnessCodexReviewerUser")),
		option(CodexReviewerAuto, locales.M("harnessCodexReviewerAuto")),
	}
	sandboxModes := []sessionproto.HarnessOption{
		option(CodexSandboxReadOnly, locales.M("harnessCodexSandboxReadOnly")),
		option(CodexSandboxWorkspaceWrite, locales.M("harnessCodexSandboxWorkspaceWrite")),
		option(CodexSandboxDangerFullAccess, locales.M("harnessCodexSandboxDangerFullAccess")),
	}
	autoCompactLimitScopes := []sessionproto.HarnessOption{
		option(CodexCompactScopeTotal, locales.M("harnessCodexCompactScopeTotal")),
		option(CodexCompactScopeBodyAfterPrefix, locales.M("harnessCodexCompactScopeBodyAfterPrefix")),
	}
	return withEffortMenu(sessionproto.HarnessInfo{
		Name:  c.Name(),
		Names: sessionproto.HarnessNames{Title: c.DisplayName(), Short: "Codex", CLI: "Codex CLI", Command: "codex", Provider: "OpenAI"},
		Files: sessionproto.HarnessFiles{Instructions: "AGENTS.md", GlobalRules: "~/.codex/AGENTS.md",
			ConfigDir: "~/.codex", Settings: "~/.codex/config.toml",
			Agents: "~/.codex/agents", Skills: "~/.codex/skills", ReadonlySkills: []string{".agents/skills", "~/.agents/skills"},
			Hooks: "~/.codex/hooks.json", ProjectHooks: ".codex/hooks.json"},
		Login:                  sessionproto.LoginCodeOrURL,
		Relay:                  sessionproto.HarnessRelay{Protocol: "OpenAI Responses", KeyHint: "sk-…", URLOptional: true},
		Caps:                   c.Caps().HarnessCaps,
		PermissionModes:        optionValues(modeOpts),
		PermissionModeOptions:  modeOpts,
		DefaultMode:            CodexModeOnRequest,
		ModeUnset:              option("", locales.M("harnessModeUnsetPermissions")),
		AutoCompactLimitScopes: autoCompactLimitScopes,
		ApprovalPolicies:       approvalPolicies,
		ApprovalsReviewers:     approvalsReviewers,
		SandboxModes:           sandboxModes,
		FallbackModels: []sessionproto.HarnessOption{
			fixed("gpt-5.4", "GPT-5.4"),
			fixed("gpt-5.3-codex", "GPT-5.3 Codex"),
			fixed("gpt-5.2-codex", "GPT-5.2 Codex"),
		},
		ModelEfforts: []sessionproto.HarnessModelEffort{{Match: "mini", Levels: []string{"low", "medium", "high"}}},
		SubagentModels: append(subagentModelsHead(),
			fixed("gpt-5.4", "GPT-5.4"),
			fixed("gpt-5.3-codex", "GPT-5.3 Codex")),
		Tools:      infoTools(c.Tools()),
		HookEvents: sessionproto.CodexHookEvents,
	})
})

// withEffortMenu 填上按描述算出的工具级思考强度菜单（HarnessInfo.EffortMenu）；三种工具的描述在只算一次的 OnceValue 里经它交出去。
func withEffortMenu(info sessionproto.HarnessInfo) sessionproto.HarnessInfo {
	info.EffortMenu = info.EffortLevelsFor("")
	return info
}

// Infos 是全部工具的描述：system.harnesses 的结果，也是中枢编进去的那份（harnesses.json，手机版打进包里）。按界面名
// （源语言的 Names.Title，不分大小写）字母序排，各端列工具都照这个先后，规则只在这里；All 的先后另有用处（谁先认领钩子
// 输入、探测后推荐哪个当默认），不跟着排。
func Infos() []sessionproto.HarnessInfo {
	out := make([]sessionproto.HarnessInfo, len(All))
	for i, h := range All {
		out[i] = h.Info()
	}
	slices.SortStableFunc(out, func(a, b sessionproto.HarnessInfo) int {
		return cmp.Compare(strings.ToLower(a.Names.Title), strings.ToLower(b.Names.Title))
	})
	return out
}
