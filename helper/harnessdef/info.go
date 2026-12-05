package harnessdef

import (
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
	return sessionproto.HarnessInfo{
		Name:  c.Name(),
		Names: sessionproto.HarnessNames{Title: c.DisplayName(), Short: "Claude", CLI: "Claude Code", Command: "claude", Site: "claude.ai"},
		Files: sessionproto.HarnessFiles{Instructions: "CLAUDE.md", GlobalRules: "~/.claude/CLAUDE.md", MemoryIndex: "MEMORY.md",
			ConfigDir: "~/.claude", Settings: "~/.claude/settings.json", Agents: "~/.claude/agents", Skills: "~/.claude/skills"},
		Login:           sessionproto.LoginCodeWithState,
		Relay:           sessionproto.HarnessRelay{Protocol: "Anthropic Messages", KeyHint: "sk-…"},
		RuleExample:     "Bash(npm run test:*)",
		Caps:            c.Caps().HarnessCaps,
		PermissionModes: []string{"default", "acceptEdits", "plan", "auto", "dontAsk", "bypassPermissions"},
		DefaultMode:     "default",
		ModeUnset:       option("", locales.M("harnessModeUnsetPermissions")),
		FallbackModels:  []sessionproto.HarnessOption{fixed("fable", "Fable"), fixed("opus", "Opus"), fixed("sonnet", "Sonnet"), fixed("haiku", "Haiku")},
		ModelEfforts:    []sessionproto.HarnessModelEffort{{Match: "haiku", Levels: []string{"low", "medium", "high", "xhigh", "max"}}},
		SubagentModels: append(subagentModelsHead(), fixed("sonnet", "Sonnet"), fixed("opus", "Opus"),
			fixed("haiku", "Haiku"), fixed("fable", "Fable")),
		Tools: infoTools(c.Tools()),
	}
})

// Info 同 claude.Info。
func (agy) Info() sessionproto.HarnessInfo { return agyInfo() }

var agyInfo = sync.OnceValue(func() sessionproto.HarnessInfo {
	a := agy{}
	return sessionproto.HarnessInfo{
		Name:  a.Name(),
		Names: sessionproto.HarnessNames{Title: a.DisplayName(), Short: "Antigravity", CLI: "Antigravity CLI", Command: "agy", Provider: "Google"},
		Files: sessionproto.HarnessFiles{Instructions: "AGENTS.md", InstructionsAlt: "GEMINI.md", GlobalRules: "~/.gemini/config/rules/AGENTS.md",
			RulesDir: ".agents/rules", ConfigDir: "~/.gemini", Settings: "~/.gemini/antigravity-cli/settings.json",
			Agents: "~/.gemini/config/agents", Skills: "~/.gemini/config/skills", ReadonlySkills: []string{".agents/skills", "~/.agents/skills"},
			Hooks: "~/.gemini/config/hooks.json", ProjectHooks: ".agents/hooks.json", Sidecars: "~/.gemini/config/config.json"},
		Login:           sessionproto.LoginCodeOrURL,
		Relay:           sessionproto.HarnessRelay{Protocol: "Gemini API", KeyHint: "AIza…", URLOptional: true},
		RuleExample:     "command(git status)",
		Caps:            a.Caps().HarnessCaps,
		PermissionModes: []string{"default", "acceptEdits", "plan", "auto"},
		DefaultMode:     "auto",
		ModeUnset:       option("", locales.M("harnessModeUnsetMode")),
		ToolPermissions: []string{AgyToolRequestReview, AgyToolProceedInSandbox, AgyToolAlwaysProceed, AgyToolStrict},
		SubagentModels: append(subagentModelsHead(), fixed("flash_lite", "Flash Lite"), fixed("flash", "Flash"),
			fixed("pro", "Pro")),
		Tools: infoTools(a.Tools()),
	}
})

// Antigravity 的默认工具放行（settings.json 的 toolPermission）取值，描述里的 ToolPermissions 按配置页的顺序列它们。
const (
	AgyToolRequestReview    = "request-review"
	AgyToolProceedInSandbox = "proceed-in-sandbox"
	AgyToolAlwaysProceed    = "always-proceed"
	AgyToolStrict           = "strict"
)

// Info 同 claude.Info。
func (codex) Info() sessionproto.HarnessInfo { return codexInfo() }

var codexInfo = sync.OnceValue(func() sessionproto.HarnessInfo {
	c := codex{}
	return sessionproto.HarnessInfo{
		Name:  c.Name(),
		Names: sessionproto.HarnessNames{Title: c.DisplayName(), Short: "Codex", CLI: "Codex CLI", Command: "codex", Provider: "OpenAI"},
		Files: sessionproto.HarnessFiles{Instructions: "AGENTS.md", GlobalRules: "~/.codex/AGENTS.md",
			ConfigDir: "~/.codex", Settings: "~/.codex/config.toml",
			Agents: "~/.codex/agents", Skills: "~/.codex/skills", ReadonlySkills: []string{".agents/skills", "~/.agents/skills"}},
		Login:           sessionproto.LoginCodeOrURL,
		Relay:           sessionproto.HarnessRelay{Protocol: "OpenAI Responses", KeyHint: "sk-…", URLOptional: true},
		RuleExample:     "exec_command(git status)",
		Caps:            c.Caps().HarnessCaps,
		PermissionModes: []string{"default", "acceptEdits", "plan", "auto", "bypassPermissions"},
		DefaultMode:     "default",
		ModeUnset:       option("", locales.M("harnessModeUnsetPermissions")),
		FallbackModels: []sessionproto.HarnessOption{
			fixed("gpt-5.4", "GPT-5.4"),
			fixed("gpt-5.3-codex", "GPT-5.3 Codex"),
			fixed("gpt-5.2-codex", "GPT-5.2 Codex"),
		},
		ModelEfforts: []sessionproto.HarnessModelEffort{{Match: "mini", Levels: []string{"low", "medium", "high"}}},
		SubagentModels: append(subagentModelsHead(),
			fixed("gpt-5.4", "GPT-5.4"),
			fixed("gpt-5.3-codex", "GPT-5.3 Codex")),
		Tools: infoTools(c.Tools()),
	}
})

// Infos 是全部工具的描述，顺序同 All（默认工具在最前）：system.harnesses 的结果，也是中枢编进去的那份。
func Infos() []sessionproto.HarnessInfo {
	out := make([]sessionproto.HarnessInfo, len(All))
	for i, h := range All {
		out[i] = h.Info()
	}
	return out
}
