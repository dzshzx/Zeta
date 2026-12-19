package sessionproto

import (
	"cmp"
	"slices"
	"strings"

	"github.com/dzshzx/Zeta/helper/locales"
)

// HarnessInfo 是一种工具（Claude Code、Antigravity CLI）的描述：叫什么、文件在哪、能做什么、各页用的表。
// 核心经 system.harnesses 下发（内容由 helper/harnessdef 给出），中枢按设备缓存，没连上时用自己编进去的那份，
// 各端照它画，不按工具名分支。
//
// 前后兼容：客户端会一直连着比自己新的核心。字段只加不改；客户端忽略不认识的字段，认识的字段缺了按零值（能力为假、表为空）；
// harnesses 里名字（Name）不认识的那一项整项忽略。
type HarnessInfo struct {
	// Name 是协议里的工具名（HarnessClaude、HarnessAgy）
	Name  string       `json:"name"`
	Names HarnessNames `json:"names"`
	Files HarnessFiles `json:"files"`
	// Login 是登录时粘贴的东西的格式：LoginCodeWithState 或 LoginCodeOrURL
	Login string       `json:"login"`
	Relay HarnessRelay `json:"relay"`
	// RuleExample 是工具权限规则的写法举例（Bash(npm run test:*)、command(git status)）
	RuleExample string `json:"rule_example"`
	// EffortCommand 是终端中保存默认思考强度的斜杠命令（如 Claude Code 的 "/effort"）；没有对应命令时为空
	EffortCommand string      `json:"effort_command,omitempty"`
	Caps          HarnessCaps `json:"caps"`
	// PermissionModeOptions 是带叫法、说明与风险等级的结构化权限模式清单，按菜单顺序排列
	PermissionModeOptions []HarnessOption `json:"permission_mode_options,omitempty"`
	// DefaultMode 是没设权限模式时工具用的那个
	DefaultMode string `json:"default_mode"`
	// ModeAliases 是这种工具还认的别的模式名（旧版本的、别的工具的）现在算哪种；客户端存着旧名字时照它换
	ModeAliases map[string]string `json:"mode_aliases,omitempty"`
	// ModeUnset 是还没选权限模式、进程也还没报时输入栏模式按钮上的叫法（Value 为空）
	ModeUnset HarnessOption `json:"mode_unset"`
	// ToolPermissionOptions 是带本地化叫法的默认工具放行选项清单，按菜单顺序排列
	ToolPermissionOptions []HarnessOption `json:"tool_permission_options,omitempty"`
	// ArtifactReviewPolicies 是 Antigravity 高级设置「产物审查策略」（artifactReviewPolicy）的非空选项；空串表示跟随默认
	ArtifactReviewPolicies []HarnessOption `json:"artifact_review_policies,omitempty"`
	// AutoCompactLimitScopes 是新对话默认值里「自动压缩计数范围」的非空选项（Caps.AutoCompactLimit 为真时才有）；空串表示清除恢复默认
	AutoCompactLimitScopes []HarnessOption `json:"auto_compact_limit_scopes,omitempty"`
	// PermissionFields 是设置页上逐项选的权限设置（Codex 的审批策略、审批方、沙箱），有它时代替默认权限模式那一行
	PermissionFields []HarnessField `json:"permission_fields,omitempty"`
	// FallbackModels 是工具还没报模型清单、模型目录也不是清单（Caps.CatalogModels 为假）时，输入栏和设备设置的模型菜单列的
	// 模型（别名），按菜单里的先后；没有时省略，菜单要等工具报了清单
	FallbackModels []HarnessOption `json:"fallback_models,omitempty"`
	// ModelEfforts 是模型清单没说某个模型有哪几档思考强度时，按模型 ID 认的限定：ID（不分大小写）含 Match 的模型只有 Levels
	// 这几档；都对不上的照 Caps.EffortLevels
	ModelEfforts []HarnessModelEffort `json:"model_efforts,omitempty"`
	// EffortMenu 是工具级的思考强度菜单：还不知道是哪个模型、或模型没声明档位又不按模型分时列的几档（Subagent 的思考强度、
	// 设备设置里没选具体模型时的默认思考强度），从低到高；不能设思考强度时省略。由 harnessdef 按 EffortLevelsFor("") 算好下发，各端照着列，不自己兜底
	EffortMenu []string `json:"effort_menu,omitempty"`
	// SubagentModels 是子代理模型菜单的固定项。空值省略 model，支持 inherit 的工具另列显式继承。
	SubagentModels []HarnessOption `json:"subagent_models"`
	// Tools 是给 Subagent 定义里的工具（tools）起叫法用的表：Common 为真的是编辑页上逐个勾选的常用工具（按这里的先后），
	// 其余只在列出已选工具时用它的叫法；不在表里的工具照工具名显示
	Tools []HarnessTool `json:"tools"`
	// HookEvents 是钩子页（Caps.Pages 的 agy_hooks）支持的生命周期事件清单，按界面选择顺序；不支持钩子页时省略
	HookEvents []string `json:"hook_events,omitempty"`
}

// HarnessNames 是一种工具的几种叫法，都不分语言。
type HarnessNames struct {
	// Title 是界面上的名字（Claude Code、Antigravity）
	Title string `json:"title"`
	// Short 是位置紧时的短名（Claude、Antigravity）
	Short string `json:"short"`
	// CLI 是说命令行工具本身时的名字（Claude Code、Antigravity CLI）
	CLI string `json:"cli"`
	// Command 是终端里的命令（claude、agy）
	Command string `json:"command"`
	// Site 是账号的网站（claude.ai）：账号同步来的 Skill、账号的 MCP 连接器在那里管；没有时省略
	Site string `json:"site,omitempty"`
	// Provider 是登录用的账号是哪家的（Google）：登录页说「使用 Google 账号登录」；为空时只说「要添加的账号」
	Provider string `json:"provider,omitempty"`
}

// HarnessFiles 是一种工具的文件和目录，给人看的写法（家目录写成 ~，工作区里的写相对路径）。
type HarnessFiles struct {
	// Instructions 是项目指令文件名（CLAUDE.md、AGENTS.md）；InstructionsAlt 是也认的另一个名字（GEMINI.md），没有时省略
	Instructions    string `json:"instructions"`
	InstructionsAlt string `json:"instructions_alt,omitempty"`
	// GlobalRules 是所有项目通用的用户级指令或规则文件（~/.claude/CLAUDE.md、~/.gemini/config/rules/AGENTS.md）
	GlobalRules string `json:"global_rules"`
	// RulesDir 是工作区里放规则文件（.md）的目录（.agents/rules），没有时省略
	RulesDir string `json:"rules_dir,omitempty"`
	// MemoryIndex 是自动记忆的索引文件名（MEMORY.md），没有自动记忆时为空
	MemoryIndex string `json:"memory_index,omitempty"`
	// ConfigDir、Settings、Agents、Skills：配置目录、用户设置文件、Subagent 目录、Skill 目录
	ConfigDir string `json:"config_dir"`
	Settings  string `json:"settings"`
	Agents    string `json:"agents"`
	Skills    string `json:"skills"`
	// ReadonlySkills 是 Skills 之外这种工具也加载、Zeta 只读的 Skill 目录（.agents/skills、~/.agents/skills），没有时省略
	ReadonlySkills []string `json:"readonly_skills,omitempty"`
	// Hooks、ProjectHooks 是钩子页（Caps.Pages 的 agy_hooks）的用户级、项目级钩子文件；Sidecars 是 Sidecars 页
	// （agy_sidecars）启停服务写的配置文件。没有这些页时省略
	Hooks        string `json:"hooks,omitempty"`
	ProjectHooks string `json:"project_hooks,omitempty"`
	Sidecars     string `json:"sidecars,omitempty"`
}

// HarnessRelay 是这种工具接中转时的样子。
type HarnessRelay struct {
	// Protocol 是中转要讲的接口（Anthropic Messages、Gemini API）
	Protocol string `json:"protocol"`
	// KeyHint 是密钥输入框的占位（sk-…、AIza…）
	KeyHint string `json:"key_hint"`
	// URLOptional：中转地址可以不填（不填时用官方地址）
	URLOptional bool `json:"url_optional,omitempty"`
}

// HarnessCaps 是一种工具能做的事，界面按它决定显示哪些入口。为假时省略。协同工作板不在这里：各端看对话状态里有没有 swarm。
type HarnessCaps struct {
	// MCPPanel：对话里能看和改 MCP 服务器（conv.mcp_*）
	MCPPanel bool `json:"mcp_panel,omitempty"`
	// Sandbox：起进程时能选沙箱（conv.set_sandbox）
	Sandbox bool `json:"sandbox,omitempty"`
	// AllowAll：有「本对话全部放行」（conv.set_allow_all）
	AllowAll bool `json:"allow_all,omitempty"`
	// AutoCompact：有自动压缩，设备设置里的自动压缩和压缩时机对它起作用
	AutoCompact bool `json:"auto_compact,omitempty"`
	// AutoCompactLimit：新对话默认值里能设自动压缩阈值（如 Codex 的 model_auto_compact_token_limit）
	AutoCompactLimit bool `json:"auto_compact_limit,omitempty"`
	// ContextWindow：新对话默认值里能设上下文窗口
	ContextWindow bool `json:"context_window,omitempty"`
	// AutoMemory：有自动记忆和它的开关
	AutoMemory bool `json:"auto_memory,omitempty"`
	// RuleFiles：记忆页列的是规则文件（规则目录里的 .md），不是自动记忆
	RuleFiles bool `json:"rule_files,omitempty"`
	// SkillToggle：Skill 能单独启停
	SkillToggle bool `json:"skill_toggle,omitempty"`
	// DollarSkillTrigger：输入栏与消息扫描支持以 $ 触发技能（与 / 并列，仅匹配 kind=="skill"）
	DollarSkillTrigger bool `json:"dollar_skill_trigger,omitempty"`
	// ToolPermission：新对话默认值里能设默认工具放行
	ToolPermission bool `json:"tool_permission,omitempty"`
	// PermissionRules：有工具权限规则表（settings 的 permissions.allow/ask/deny，配置页「工具权限」与 /permissions 入口）
	PermissionRules bool `json:"permission_rules,omitempty"`
	// PermissionExtras：工具权限页支持高级扩展配置（autoMode 规则集、额外工作目录、禁用跳过权限模式）
	PermissionExtras bool `json:"permission_extras,omitempty"`
	// SubagentEffort：Subagent 定义里能设思考强度（effort）
	SubagentEffort bool `json:"subagent_effort,omitempty"`
	// 子代理可在固定项之外选择设备模型，或在定义里指定工具白名单。
	SubagentDeviceModels bool `json:"subagent_device_models,omitempty"`
	SubagentTools        bool `json:"subagent_tools,omitempty"`
	// SubagentRawModel：子代理面板直接展示远程返回的完整模型名/ID，不按输入栏精简规则折叠（如 Antigravity 的 gemini-4-hydrogen-tiered-high）。
	SubagentRawModel bool `json:"subagent_raw_model,omitempty"`
	// AutoTitle：新对话一轮答完后请工具起标题（设备设置的自动标题对它起作用）
	AutoTitle bool `json:"auto_title,omitempty"`
	// Ultracode：有 Claude Code 的 Ultracode（每个任务都用 Workflow 工具编排多个子代理），对话里能开关（conv.ultracode）
	Ultracode bool `json:"ultracode,omitempty"`
	// Speed：模型清单里给了速度档（RelayModel.SpeedTiers）的模型，对话里能选快慢（conv.speed），新对话默认值里也能设
	Speed bool `json:"speed,omitempty"`
	// InProcessQuota：额度由核心在对话进程里问（conv.quota），客户端不自己读账号状态
	InProcessQuota bool `json:"in_process_quota,omitempty"`
	// CatalogModels：模型目录（config.models.read）就是工具自己的模型清单：设备设置与还没报清单的对话都用它，对话报的清单只用在该对话自己的输入栏
	CatalogModels bool `json:"catalog_models,omitempty"`
	// Effort 是思考强度怎么分档：EffortFixed 是固定的几档（EffortLevels），EffortPerModel 是每个模型各有几档（模型清单里给），
	// 为空是不能设
	Effort string `json:"effort,omitempty"`
	// EffortLevels 是 Effort 为 EffortFixed 时的几档，从低到高
	EffortLevels []string `json:"effort_levels,omitempty"`
	// EffortStandalone 表示 EffortPerModel 工具的默认思考强度独立于默认模型存储（如 Codex 的 model_reasoning_effort），
	// 未选具体模型、走中转或模型清单尚未声明档位时仍可配置，并支持清回工具内置默认。
	EffortStandalone bool `json:"effort_standalone,omitempty"`
	// HookToggle 是钩子页的启停粒度：HookTogglePerEntry（单条钩子独立开关）或 HookToggleGlobal（仅全局开关 name="*"）
	HookToggle string `json:"hook_toggle,omitempty"`
	// Pages 是这种工具另有的配置页（PageAgySettings），没有时省略
	Pages []string `json:"pages,omitempty"`
}

// HarnessOption 是表里的一个选项：Value 是写进配置的值，Label 是叫法。LabelCode 不为空时叫法要按界面语言说，
// 是核心文字表（helper/locales）的键，Label 是源语言的那句，给不认识这个码的客户端；为空时 Label 不分语言（模型名）。
// Description/DescriptionCode 同理用于补充说明；Risk 用于权限模式风险分级与图标着色。
type HarnessOption struct {
	Value           string `json:"value"`
	Label           string `json:"label"`
	LabelCode       string `json:"label_code,omitempty"`
	Description     string `json:"description,omitempty"`
	DescriptionCode string `json:"description_code,omitempty"`
	Risk            string `json:"risk,omitempty"`
}

// HarnessOption.Risk 的取值（权限模式风险等级与语义图标/色调）：
const (
	RiskSafe   = "safe"   // 安全确认（逐项确认 / 按需询问 / 仅按规则放行）
	RiskPlan   = "plan"   // 只读规划（安全，不修改文件）
	RiskEdits  = "edits"  // 自动放行文件编辑（改文件不问，命令仍需确认）
	RiskAuto   = "auto"   // 自动放行（模型自动判断或工作区沙箱内免审批）
	RiskDanger = "danger" // 完全放行（跳过确认与沙箱限制，高风险红色警示）
)

// HarnessModelEffort 是一类模型的思考强度档位（HarnessInfo.ModelEfforts）。
type HarnessModelEffort struct {
	Match  string   `json:"match"`
	Levels []string `json:"levels"`
}

// HarnessTool 是一个工具调用名（Read、run_command）的叫法；叫法的规矩同 HarnessOption。
type HarnessTool struct {
	Name      string `json:"name"`
	Label     string `json:"label"`
	LabelCode string `json:"label_code,omitempty"`
	// Common：Subagent 编辑页上逐个勾选的常用工具
	Common bool `json:"common,omitempty"`
}

// HarnessInfo.Login 的取值。
const (
	// LoginCodeWithState：粘贴浏览器里给的授权码，码里带着 #（后半是 state）
	LoginCodeWithState = "code_with_state"
	// LoginCodeOrURL：粘贴授权后跳转到的网址，或其中的授权码
	LoginCodeOrURL = "code_or_url"
)

// HarnessCaps.Effort 的取值。
const (
	EffortFixed    = "fixed"
	EffortPerModel = "per_model"
)

// HarnessCaps.HookToggle 的取值。
const (
	// HookTogglePerEntry：支持按单条钩子独立启停（如 Antigravity）
	HookTogglePerEntry = "per_entry"
	// HookToggleGlobal：仅支持全局启停（调用 name="*"，如 Claude Code、Codex）
	HookToggleGlobal = "global"
)

// 各工具支持的钩子生命周期事件清单（供 harnessdef 下发与 claudecfg 校验共用）。
var (
	AgyHookEvents = []string{
		"SessionStart",
		"PreInvocation",
		"PreToolUse",
		"PostToolUse",
		"PostInvocation",
		"Stop",
	}
	ClaudeHookEvents = []string{
		"PreToolUse",
		"PostToolUse",
		"PostToolUseFailure",
		"PermissionRequest",
		"Notification",
		"UserPromptSubmit",
		"Stop",
		"StopFailure",
		"SubagentStart",
		"SubagentStop",
		"PreCompact",
		"PostCompact",
		"SessionStart",
		"SessionEnd",
		"Setup",
		"TeammateIdle",
		"TaskCompleted",
		"ConfigChange",
		"InstructionsLoaded",
		"WorktreeCreate",
		"WorktreeRemove",
		"Elicitation",
		"ElicitationResult",
		"CwdChanged",
		"FileChanged",
	}
	CodexHookEvents = []string{
		"PreToolUse",
		"PostToolUse",
		"PermissionRequest",
		"UserPromptSubmit",
		"Stop",
		"Interrupt",
		"SessionStart",
		"SessionEnd",
		"SubagentStart",
		"SubagentStop",
		"PreCompact",
		"PostCompact",
		"PreModelRequest",
		"PostModelRequest",
	}
)

// HarnessCaps.Pages 的取值。
const (
	// Antigravity 的高级设置（config.agy.settings.*）、插件（config.plugins.*）、钩子（config.hooks.*）、Sidecars（config.sidecars.*）
	PageAgySettings = "agy_settings"
	PageAgyPlugins  = "agy_plugins"
	PageAgyHooks    = "agy_hooks"
	PageAgySidecars = "agy_sidecars"
)

// HarnessesReply 是 system.harnesses 的结果。
type HarnessesReply struct {
	Harnesses []HarnessInfo `json:"harnesses"`
}

// In 是选项按语言 lang 说好的：有 LabelCode / DescriptionCode 的换成那句话，没有的照原样。
func (o HarnessOption) In(lang string) HarnessOption {
	o.Label = said(o.LabelCode, o.Label, lang)
	o.Description = said(o.DescriptionCode, o.Description, lang)
	return o
}

// HarnessField 是一项有几个固定选项的设置：Key 是配置里的键。
type HarnessField struct {
	Key       string          `json:"key"`
	Label     string          `json:"label"`
	LabelCode string          `json:"label_code,omitempty"`
	Options   []HarnessOption `json:"options"`
	// Custom 是配置里写成选项之外的结构（如按类别细分的审批策略）时报的值和叫法，只显示、不能选；没有这种写法的为 nil
	Custom *HarnessOption `json:"custom,omitempty"`
}

// In 同 HarnessOption.In。
func (f HarnessField) In(lang string) HarnessField {
	f.Label = said(f.LabelCode, f.Label, lang)
	if f.Custom != nil {
		custom := f.Custom.In(lang)
		f.Custom = &custom
	}
	f.Options = mapped(f.Options, func(o HarnessOption) HarnessOption { return o.In(lang) })
	return f
}

// In 同 HarnessOption.In。
func (t HarnessTool) In(lang string) HarnessTool {
	t.Label = said(t.LabelCode, t.Label, lang)
	return t
}

// In 是描述里的叫法都按语言 lang 说好的一份（不改 h）。
func (h HarnessInfo) In(lang string) HarnessInfo {
	optIn := func(o HarnessOption) HarnessOption { return o.In(lang) }
	h.PermissionModeOptions = mapped(h.PermissionModeOptions, optIn)
	h.ToolPermissionOptions = mapped(h.ToolPermissionOptions, optIn)
	h.ArtifactReviewPolicies = mapped(h.ArtifactReviewPolicies, optIn)
	h.AutoCompactLimitScopes = mapped(h.AutoCompactLimitScopes, optIn)
	h.PermissionFields = mapped(h.PermissionFields, func(f HarnessField) HarnessField { return f.In(lang) })
	h.SubagentModels = mapped(h.SubagentModels, optIn)
	h.ModeUnset = h.ModeUnset.In(lang)
	h.FallbackModels = mapped(h.FallbackModels, optIn)
	h.Tools = mapped(h.Tools, func(t HarnessTool) HarnessTool { return t.In(lang) })
	return h
}

// PermissionModeOption 按值查找结构化权限模式选项；未找到时 ok 为假。
func (h HarnessInfo) PermissionModeOption(value string) (HarnessOption, bool) {
	for _, opt := range h.PermissionModeOptions {
		if opt.Value == value {
			return opt, true
		}
	}
	picks, ok := h.PermissionPicks(value)
	if !ok {
		return HarnessOption{}, false
	}
	var labels []string
	risk := RiskAuto
	for _, f := range h.PermissionFields {
		for _, o := range f.Options {
			if o.Value == picks[f.Key] {
				labels = append(labels, o.Label)
				risk = cmp.Or(o.Risk, risk)
			}
		}
	}
	return HarnessOption{Value: value, Label: strings.Join(labels, " · "), Risk: risk}, true
}

// PermissionPicks 解开对话里逐项选的权限：模式写成「键=值,键=值」（按 PermissionFields 的先后），没写的项照设置。
// 不是这种写法，或有不认识的键和值时 ok 为假。
func (h HarnessInfo) PermissionPicks(mode string) (picks map[string]string, ok bool) {
	picks = map[string]string{}
	for pair := range strings.SplitSeq(mode, ",") {
		key, value, _ := strings.Cut(pair, "=")
		if !h.HasPermission(key, value) {
			return nil, false
		}
		picks[key] = value
	}
	return picks, true
}

// HasPermission 说逐项权限 key 有没有 value 这个选项。
func (h HarnessInfo) HasPermission(key, value string) bool {
	return slices.ContainsFunc(h.PermissionFields, func(f HarnessField) bool {
		return f.Key == key && slices.ContainsFunc(f.Options, func(o HarnessOption) bool { return o.Value == value })
	})
}

// TogglePermission 是在模式 mode 上选中 key 的 value 之后的模式；已经选中的再选一次是取消，一项都不剩时是 DefaultMode（照设置）。
func (h HarnessInfo) TogglePermission(mode, key, value string) string {
	picks, _ := h.PermissionPicks(mode)
	if picks[key] == value {
		value = ""
	}
	var pairs []string
	for _, f := range h.PermissionFields {
		v := picks[f.Key]
		if f.Key == key {
			v = value
		}
		if v != "" {
			pairs = append(pairs, f.Key+"="+v)
		}
	}
	return cmp.Or(strings.Join(pairs, ","), h.DefaultMode)
}

// PermissionModeRisk 返回权限模式 value 的风险等级（RiskSafe..RiskDanger）；未找到时返回空串。
func (h HarnessInfo) PermissionModeRisk(value string) string {
	if opt, ok := h.PermissionModeOption(value); ok {
		return opt.Risk
	}
	return ""
}

// FindHarness 是 list 里名字为 name 的那一项，没有时 ok 为假。不认识的名字不归成默认工具（比自己新的核心下发的工具也找得到），
// 只是大小写和首尾空白不算（同 NormalizeHarness）；空串（旧数据里没写工具）是默认工具。
func FindHarness(list []HarnessInfo, name string) (HarnessInfo, bool) {
	if name = strings.ToLower(strings.TrimSpace(name)); name == "" {
		name = HarnessClaude
	}
	for _, h := range list {
		if h.Name == name {
			return h, true
		}
	}
	return HarnessInfo{}, false
}

func said(code, text, lang string) string { return locales.Msg{Key: code}.InOr(lang, text) }

func mapped[T any](in []T, f func(T) T) []T {
	if in == nil {
		return nil
	}
	out := make([]T, len(in))
	for i, v := range in {
		out[i] = f(v)
	}
	return out
}

// McpToolLabel 是规范化的 MCP 工具名（mcp__服务器__工具，或整个服务器 mcp__服务器）给人看的叫法：「服务器 · 工具」或「服务器」。
// 不是这种写法时 ok 为假。核心把各工具的 MCP 工具名都规范成这种写法（Antigravity 的见 helper/agystore 的 NormalizeMCPToolNameFor）。
func McpToolLabel(name string) (label string, ok bool) {
	rest, ok := strings.CutPrefix(name, "mcp__")
	if !ok || rest == "" {
		return "", false
	}
	return strings.Join(strings.SplitN(rest, "__", 2), " · "), true
}

// ToolLabel 是工具调用名 tool 在这种工具里给人看的叫法：Tools 里有的用它的叫法，MCP 工具照 McpToolLabel，都不是照名字。
func (h HarnessInfo) ToolLabel(tool string) string {
	for _, t := range h.Tools {
		if t.Name == tool {
			return t.Label
		}
	}
	if label, ok := McpToolLabel(tool); ok {
		return label
	}
	return tool
}

// AutoCompactChoice 是目标主机按 Codex 上下文窗口换算的压缩档位。
type AutoCompactChoice struct {
	Percent int   `json:"percent"`
	Tokens  int64 `json:"tokens"`
}
