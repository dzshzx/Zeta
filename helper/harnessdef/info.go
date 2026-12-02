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

// commonTool 是 Subagent 编辑页上逐个勾选的工具，otherTool 是只用来起叫法的。
func commonTool(name string, said locales.Msg) sessionproto.HarnessTool {
	t := otherTool(name, said)
	t.Common = true
	return t
}

func otherTool(name string, said locales.Msg) sessionproto.HarnessTool {
	return sessionproto.HarnessTool{Name: name, Label: said.In(""), LabelCode: said.Key}
}

// capsInfo 是 Caps 在描述里的样子；effort、pages 由各工具补。
func capsInfo(c Caps) sessionproto.HarnessCaps {
	return sessionproto.HarnessCaps{MCPPanel: c.MCPControl, Sandbox: c.Sandbox, AllowAll: c.AllowAll, AutoCompact: c.AutoCompact,
		ContextWindow: c.ContextWindow, AutoMemory: c.AutoMemory, SkillToggle: c.SkillToggle, ToolPermission: c.ToolPermission,
		AutoTitle: c.AutoTitle, InProcessQuota: c.InProcessQuota, RuleFiles: c.RuleFiles, SubagentEffort: c.SubagentEffort}
}

// subagentModelsHead 是两种工具模型菜单都有的前两项：不写、跟随主对话。
func subagentModelsHead() []sessionproto.HarnessOption {
	return []sessionproto.HarnessOption{option("", locales.M("harnessModelDefault")), option("inherit", locales.M("harnessModelInherit"))}
}

// Info 只算一次（claudeInfo），之后给同一份：结果只读。
func (claude) Info() sessionproto.HarnessInfo { return claudeInfo() }

var claudeInfo = sync.OnceValue(func() sessionproto.HarnessInfo {
	c := claude{}
	caps := capsInfo(c.Caps())
	caps.Effort, caps.EffortLevels = sessionproto.EffortFixed, sessionproto.EffortLevels
	return sessionproto.HarnessInfo{
		Name:  c.Name(),
		Names: sessionproto.HarnessNames{Title: c.DisplayName(), Short: "Claude", CLI: "Claude Code", Command: "claude"},
		Files: sessionproto.HarnessFiles{Instructions: "CLAUDE.md", MemoryIndex: "MEMORY.md", ConfigDir: "~/.claude",
			Settings: "~/.claude/settings.json", Agents: "~/.claude/agents", Skills: "~/.claude/skills"},
		Login:           sessionproto.LoginCodeWithState,
		Relay:           sessionproto.HarnessRelay{Protocol: "Anthropic Messages", KeyHint: "sk-…"},
		RuleExample:     "Bash(npm run test:*)",
		Caps:            caps,
		PermissionModes: []string{"default", "acceptEdits", "plan", "auto", "bypassPermissions"},
		DefaultMode:     "default",
		SubagentModels: append(subagentModelsHead(), fixed("sonnet", "Sonnet"), fixed("opus", "Opus"),
			fixed("haiku", "Haiku"), fixed("fable", "Fable")),
		Tools: []sessionproto.HarnessTool{
			commonTool("Read", locales.M("harnessToolRead")), commonTool("Edit", locales.M("harnessToolEdit")), commonTool("Write", locales.M("harnessToolWrite")),
			commonTool("Glob", locales.M("harnessToolGlob")), commonTool("Grep", locales.M("harnessToolGrep")), commonTool("Bash", locales.M("harnessToolBash")),
			commonTool("WebFetch", locales.M("harnessToolWebFetch")), commonTool("WebSearch", locales.M("harnessToolWebSearch")),
			commonTool("NotebookEdit", locales.M("harnessToolNotebookEdit")), commonTool("Skill", locales.M("harnessToolSkill")),
		},
	}
})

// Info 同 claude.Info。
func (agy) Info() sessionproto.HarnessInfo { return agyInfo() }

var agyInfo = sync.OnceValue(func() sessionproto.HarnessInfo {
	a := agy{}
	caps := capsInfo(a.Caps())
	caps.Effort = sessionproto.EffortPerModel
	caps.Pages = []string{sessionproto.PageAgySettings, sessionproto.PageAgyPlugins, sessionproto.PageAgyHooks,
		sessionproto.PageAgySidecars}
	return sessionproto.HarnessInfo{
		Name:  a.Name(),
		Names: sessionproto.HarnessNames{Title: a.DisplayName(), Short: "Antigravity", CLI: "Antigravity CLI", Command: "agy"},
		Files: sessionproto.HarnessFiles{Instructions: "AGENTS.md", ConfigDir: "~/.gemini",
			Settings: "~/.gemini/antigravity-cli/settings.json", Agents: "~/.gemini/config/agents", Skills: "~/.gemini/config/skills"},
		Login:           sessionproto.LoginCodeOrURL,
		Relay:           sessionproto.HarnessRelay{Protocol: "Gemini API", KeyHint: "AIza…", URLOptional: true},
		RuleExample:     "command(git status)",
		Caps:            caps,
		PermissionModes: []string{"default", "acceptEdits", "plan", "auto"},
		DefaultMode:     "auto",
		ToolPermissions: []string{"request-review", "proceed-in-sandbox", "always-proceed", "strict"},
		SubagentModels: append(subagentModelsHead(), fixed("flash_lite", "Flash Lite"), fixed("flash", "Flash"),
			fixed("pro", "Pro")),
		Tools: []sessionproto.HarnessTool{
			commonTool("read_file", locales.M("harnessToolRead")), commonTool("edit_file", locales.M("harnessToolEdit")),
			commonTool("write_file", locales.M("harnessToolWrite")), commonTool("find_by_name", locales.M("harnessToolGlob")),
			commonTool("grep_search", locales.M("harnessToolGrep")), commonTool("run_command", locales.M("harnessToolBash")),
			commonTool("search_web", locales.M("harnessToolWebSearch")), commonTool("invoke_subagent", locales.M("harnessToolSubagent")),
			commonTool("ask_question", locales.M("harnessToolAsk")), commonTool("update_steps", locales.M("harnessToolSteps")),
			otherTool("view_file", locales.M("harnessToolRead")), otherTool("view_file_outline", locales.M("harnessToolOutline")),
			otherTool("view_code_item", locales.M("harnessToolSymbol")), otherTool("replace_file_content", locales.M("harnessToolEdit")),
			otherTool("multi_replace_file_content", locales.M("harnessToolEdit")), otherTool("write_to_file", locales.M("harnessToolWrite")),
			otherTool("list_dir", locales.M("harnessToolListDir")), otherTool("read_url_content", locales.M("harnessToolWebFetch")),
			otherTool("define_subagent", locales.M("harnessToolDefineSubagent")), otherTool("manage_subagents", locales.M("harnessToolManageSubagents")),
			otherTool("send_message", locales.M("harnessToolSendMessage")), otherTool("exit_plan_mode", locales.M("harnessToolSubmitPlan")),
			otherTool("swarm", locales.M("harnessToolSwarm")), otherTool("manage_task", locales.M("harnessToolManageTask")),
			otherTool("command_status", locales.M("harnessToolCommandStatus")), otherTool("schedule", locales.M("harnessToolSchedule")),
			otherTool("run_workflow", locales.M("harnessToolWorkflow")), otherTool("call_mcp_tool", locales.M("harnessToolMcp")),
			otherTool("list_resources", locales.M("harnessToolListResources")), otherTool("read_resource", locales.M("harnessToolReadResource")),
		},
	}
})
