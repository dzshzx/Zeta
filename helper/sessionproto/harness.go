package sessionproto

import (
	"strings"

	"github.com/dzshzx/Zeta/helper/locales"
)

// HarnessInfo 是一种工具（Claude Code、Antigravity CLI）的描述：叫什么、文件在哪、能做什么、各页用的表。
// 核心经 system.harnesses 下发（内容由 helper/harnessdef 给出），中枢按设备缓存，没连上时用自己编进去的那份，
// 各端照它画，不按工具名分支。协议见 docs/core.md「工具描述」。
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
	RuleExample string      `json:"rule_example"`
	Caps        HarnessCaps `json:"caps"`
	// PermissionModes 是对话能用的权限模式（--permission-mode 的值），按菜单里的先后
	PermissionModes []string `json:"permission_modes"`
	// DefaultMode 是没设权限模式时工具用的那个
	DefaultMode string `json:"default_mode"`
	// ToolPermissions 是新对话默认值里「默认工具放行」的几档（Caps.ToolPermission 为真时才有），按菜单里的先后
	ToolPermissions []string `json:"tool_permissions,omitempty"`
	// SubagentModels 是 Subagent 定义里模型（model）的选项，按菜单里的先后；值为空是不写（默认），inherit 是跟随主对话
	SubagentModels []HarnessOption `json:"subagent_models"`
	// Tools 是给 Subagent 定义里的工具（tools）起叫法用的表：Common 为真的是编辑页上逐个勾选的常用工具（按这里的先后），
	// 其余只在列出已选工具时用它的叫法；不在表里的工具照工具名显示
	Tools []HarnessTool `json:"tools"`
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
}

// HarnessFiles 是一种工具的文件和目录，给人看的写法（家目录写成 ~）。
type HarnessFiles struct {
	// Instructions 是项目指令文件名（CLAUDE.md、AGENTS.md）
	Instructions string `json:"instructions"`
	// MemoryIndex 是自动记忆的索引文件名（MEMORY.md），没有自动记忆时为空
	MemoryIndex string `json:"memory_index,omitempty"`
	// ConfigDir、Settings、Agents、Skills：配置目录、用户设置文件、Subagent 目录、Skill 目录
	ConfigDir string `json:"config_dir"`
	Settings  string `json:"settings"`
	Agents    string `json:"agents"`
	Skills    string `json:"skills"`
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
	// ContextWindow：新对话默认值里能设上下文窗口
	ContextWindow bool `json:"context_window,omitempty"`
	// AutoMemory：有自动记忆和它的开关
	AutoMemory bool `json:"auto_memory,omitempty"`
	// RuleFiles：记忆页列的是规则文件（规则目录里的 .md），不是自动记忆
	RuleFiles bool `json:"rule_files,omitempty"`
	// SkillToggle：Skill 能单独启停
	SkillToggle bool `json:"skill_toggle,omitempty"`
	// ToolPermission：新对话默认值里能设默认工具放行
	ToolPermission bool `json:"tool_permission,omitempty"`
	// SubagentEffort：Subagent 定义里能设思考强度（effort）
	SubagentEffort bool `json:"subagent_effort,omitempty"`
	// AutoTitle：新对话一轮答完后请工具起标题（设备设置的自动标题对它起作用）
	AutoTitle bool `json:"auto_title,omitempty"`
	// InProcessQuota：额度由核心在对话进程里问（conv.quota），客户端不自己读账号状态
	InProcessQuota bool `json:"in_process_quota,omitempty"`
	// Effort 是思考强度怎么分档：EffortFixed 是固定的几档（EffortLevels），EffortPerModel 是每个模型各有几档（模型清单里给），
	// 为空是不能设
	Effort string `json:"effort,omitempty"`
	// EffortLevels 是 Effort 为 EffortFixed 时的几档，从低到高
	EffortLevels []string `json:"effort_levels,omitempty"`
	// Pages 是这种工具另有的配置页（PageAgySettings），没有时省略
	Pages []string `json:"pages,omitempty"`
}

// HarnessOption 是表里的一个选项：Value 是写进配置的值，Label 是叫法。LabelCode 不为空时叫法要按界面语言说，
// 是核心文字表（helper/locales）的键，Label 是源语言的那句，给不认识这个码的客户端；为空时 Label 不分语言（模型名）。
type HarnessOption struct {
	Value     string `json:"value"`
	Label     string `json:"label"`
	LabelCode string `json:"label_code,omitempty"`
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

// In 是选项按语言 lang 说好的：有 LabelCode 的换成那句话，没有的照原样。
func (o HarnessOption) In(lang string) HarnessOption {
	o.Label = said(o.LabelCode, o.Label, lang)
	return o
}

// In 同 HarnessOption.In。
func (t HarnessTool) In(lang string) HarnessTool {
	t.Label = said(t.LabelCode, t.Label, lang)
	return t
}

// In 是描述里的叫法都按语言 lang 说好的一份（不改 h）。
func (h HarnessInfo) In(lang string) HarnessInfo {
	h.SubagentModels = mapped(h.SubagentModels, func(o HarnessOption) HarnessOption { return o.In(lang) })
	h.Tools = mapped(h.Tools, func(t HarnessTool) HarnessTool { return t.In(lang) })
	return h
}

// Tool 是工具调用名 name 的那一项，表里没有时 ok 为假。
func (h HarnessInfo) Tool(name string) (HarnessTool, bool) {
	for _, t := range h.Tools {
		if t.Name == name {
			return t, true
		}
	}
	return HarnessTool{}, false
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

// said 是种类码 code 在语言 lang 里的话；没有码，或核心文字表里没有这个码（比自己新的核心加的）时用 text。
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
