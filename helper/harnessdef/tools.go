package harnessdef

import (
	"slices"
	"sync"

	"github.com/dzshzx/Zeta/helper/locales"
	"github.com/dzshzx/Zeta/helper/sessionproto"
)

// ToolKind 是一个工具调用名按做的事分的类别。核心按它画工具步骤（helper/transcript 的 PresentTool）、算改文件的对比、
// 认读到的图是哪个文件、写导出里的一行摘要；各类用到 Tool 的哪几样参数键写在各自的说明里。
type ToolKind string

const (
	// ToolCommand 执行命令：Label 是命令说明，Text 是命令。没有说明时按命令做的事写标题：Path 是它读的文件，Extra 是它搜的词。
	ToolCommand ToolKind = "command"
	// ToolRead 读文件或看大纲：Path。Image 为真的读的是图片时结果里带着那张图。
	ToolRead ToolKind = "read"
	// ToolListDir 列出目录内容：Path。
	ToolListDir ToolKind = "list_dir"
	// ToolWrite 整份写文件：Path、Content。
	ToolWrite ToolKind = "write"
	// ToolEdit 改一处：Path、Edits、ReplaceAll；只给新内容（Content）的当作整段加上的（改笔记本的一格）。
	ToolEdit ToolKind = "edit"
	// ToolMultiEdit 改多处：Path、ReplaceAll；Chunks 是改动的列表，列表里每一项按 Edits、ReplaceAll 认。
	ToolMultiEdit ToolKind = "multi_edit"
	// ToolDelete 删除文件：Path、Content（删掉的内容）。
	ToolDelete ToolKind = "delete"
	// ToolMove 改名或移动文件，可同时改内容：Path 是新路径，Extra 是原路径。
	ToolMove ToolKind = "move"
	// ToolGrep 在文件中搜索：Text 是搜索词，Path 是搜索的目录。
	ToolGrep ToolKind = "grep"
	// ToolGlob 按文件名找：Text 是模式，没有时取 Path（搜索的目录）的末段。
	ToolGlob ToolKind = "glob"
	// ToolLookup 工具搜索、语言服务等非文件 grep 检索：Text 是检索词或操作，Path 可选。
	ToolLookup ToolKind = "lookup"
	// ToolWebSearch 网络搜索：Text 是搜索词，Extra 是限定的网站。
	ToolWebSearch ToolKind = "web_search"
	// ToolWebFetch 抓取网页：Text 是网址，Extra 是对网页提的要求。
	ToolWebFetch ToolKind = "web_fetch"
	// ToolSubagent 起子代理：Label 是任务，Text 是交给它的提示词。
	ToolSubagent ToolKind = "subagent"
	// ToolManageSubagent 定义或管理子代理：Label 是名字或操作，没有时用工具名；Text 是说明。
	ToolManageSubagent ToolKind = "manage_subagent"
	// ToolSendMessage 给别的代理发消息：Label 是收件方，Text 是消息。
	ToolSendMessage ToolKind = "send_message"
	// ToolTodos 整份写待办清单，ToolTaskCreate、ToolTaskUpdate、ToolTaskList、ToolTaskGet 是逐条管的待办；只有一种工具有，
	// 参数在认它们的地方读（helper/transcript 的标题、helper/conv 的待办清单）。
	ToolTodos      ToolKind = "todos"
	ToolTaskCreate ToolKind = "task_create"
	ToolTaskUpdate ToolKind = "task_update"
	ToolTaskList   ToolKind = "task_list"
	ToolTaskGet    ToolKind = "task_get"
	// ToolAsk 向用户提问。
	ToolAsk ToolKind = "ask"
	// ToolPlan 提交计划：Text 是计划。
	ToolPlan ToolKind = "plan"
	// ToolReview 开始代码审查：Text 是审查范围。
	ToolReview ToolKind = "review"
	// ToolImageGen 生成图片：Text 是提示词，Path 是存下的图片。Image 为真时结果里带着那张图。
	ToolImageGen ToolKind = "image_gen"
	// ToolSkill 使用 Skill：Text 是 Skill 名。
	ToolSkill ToolKind = "skill"
	// ToolSteps 更新任务步骤（参数 steps）。
	ToolSteps ToolKind = "steps"
	// ToolManageTask 管后台任务或查命令状态：Label 是操作，Text 是任务号。
	ToolManageTask ToolKind = "manage_task"
	// ToolSchedule 定时计划：Text 是到时交给模型的提示词。
	ToolSchedule ToolKind = "schedule"
	// ToolWorkflow 运行工作流：Text 是脚本正文（没有时取脚本路径、名字或说明），Path 是脚本文件。
	ToolWorkflow ToolKind = "workflow"
	// ToolMcpResource 列出或读取 MCP 资源：Label 是服务器或资源地址。
	ToolMcpResource ToolKind = "mcp_resource"
	// ToolCallMcp 经一个通用工具调 MCP 工具（参数 ServerName、ToolName、Arguments）。
	ToolCallMcp ToolKind = "call_mcp"
	// ToolSwarm、ToolPostMessage、ToolReadBoard、ToolSwarmWait 是 /swarm 协同工作板的四个工具，参数见 helper/transcript。
	ToolSwarm       ToolKind = "swarm"
	ToolPostMessage ToolKind = "post_message"
	ToolReadBoard   ToolKind = "read_board"
	ToolSwarmWait   ToolKind = "swarm_wait"
)

// Tool 是一种工具的一个工具调用名：核心怎么认这种调用的参数，Subagent 编辑页怎么叫它。
// 参数键都按先后取第一个有的；哪一类用到哪几样见 ToolKind 的说明。
type Tool struct {
	Name string
	Kind ToolKind
	// Path 是操作的文件或目录。
	Path []string
	// Content 是整份写入的内容。
	Content []string
	// Edits 是一处改动的旧内容键和新内容键，取有旧内容的第一对，新内容没给时是删掉旧内容。
	Edits [][2]string
	// Chunks 是多处改动的列表。
	Chunks []string
	// ReplaceAll 是「替换全部出现的地方」的开关。
	ReplaceAll []string
	// Text 是主参数：命令、搜索词、网址、提示词、消息。
	Text []string
	// Label 是给人看的说明：命令说明、子代理的任务、操作。
	Label []string
	// Extra 是第二个参数：搜索限定的网站、对网页提的要求、命令搜的词、改名前的路径。
	Extra []string
	// Image：结果里带着 Path 那张图（读的是图片时的 ToolRead、ToolImageGen）。
	Image bool

	shown  locales.Msg
	common bool
}

// SummaryKeys 是一行摘要（导出）取的参数，按先后取第一个有的：起子代理、管子代理、发消息、管任务先取说明（Label），
// 其余先取主参数（Text）再取文件或目录（Path）。
func (t Tool) SummaryKeys() []string {
	switch t.Kind {
	case ToolSubagent, ToolManageSubagent, ToolSendMessage, ToolManageTask:
		return slices.Concat(t.Label, t.Text)
	}
	return slices.Concat(t.Text, t.Path)
}

// TracksTask 报告这种工具调用是否会发起后台命令、子代理或工作流任务（host.Tracker 与 tasks.Board 共用）。
func (t Tool) TracksTask() bool {
	switch t.Kind {
	case ToolCommand, ToolSubagent, ToolWorkflow:
		return true
	}
	return false
}

// IsSwarm 报告这种工具调用是否为协同工作板（/swarm）工具。
func (t Tool) IsSwarm() bool {
	switch t.Kind {
	case ToolSwarm, ToolPostMessage, ToolReadBoard, ToolSwarmWait:
		return true
	}
	return false
}

// IsSwarmTool 判断工具名是否为协同工作板（/swarm）工具。
func IsSwarmTool(name string) bool {
	t, ok := ToolNamed(name)
	return ok && t.IsSwarm()
}

// NormalizeCodexCollabToolName 将 Codex 协作工具的驼峰或蛇形名称规范化为标准蛇形名；未知名称原样返回。
func NormalizeCodexCollabToolName(name string) string {
	switch name {
	case "spawnAgent", "spawn_agent":
		return "spawn_agent"
	case "sendInput", "send_input":
		return "send_input"
	case "resumeAgent", "resume_agent":
		return "resume_agent"
	case "wait", "waitAgent", "wait_agent":
		return "wait_agent"
	case "closeAgent", "close_agent":
		return "close_agent"
	case "sendMessage", "send_message":
		return "send_message"
	case "followupTask", "followup_task":
		return "followup_task"
	case "interruptAgent", "interrupt_agent":
		return "interrupt_agent"
	case "listAgents", "list_agents":
		return "list_agents"
	default:
		return name
	}
}

// ToolNamed 是工具调用名 name 在哪种工具的表里、怎么认（各工具的 Tools 合起来查）；都不认识时 ok 为假（MCP 工具、
// 新出的工具）。两种工具的调用名不重名。
func ToolNamed(name string) (Tool, bool) {
	t, ok := toolIndex()[name]
	return t, ok
}

var toolIndex = sync.OnceValue(func() map[string]Tool {
	m := map[string]Tool{}
	for _, h := range All {
		for _, t := range h.Tools() {
			m[t.Name] = t
		}
	}
	return m
})

func infoTools(tools []Tool) []sessionproto.HarnessTool {
	var out []sessionproto.HarnessTool
	for _, t := range tools {
		if t.shown.Key == "" {
			continue
		}
		out = append(out, sessionproto.HarnessTool{Name: t.Name, Label: t.shown.In(""), LabelCode: t.shown.Key, Common: t.common})
	}
	return out
}

func tool(name string, kind ToolKind, keys Tool) Tool {
	keys.Name, keys.Kind = name, kind
	return keys
}

func (t Tool) called(shown locales.Msg, common bool) Tool {
	t.shown, t.common = shown, common
	return t
}

// Tools：Claude Code 的工具调用名。前十个是 Subagent 编辑页上逐个勾选的，按那页的先后。
func (claude) Tools() []Tool { return claudeTools }

var claudeTools = []Tool{
	tool("Read", ToolRead, Tool{Path: []string{"file_path"}, Image: true}).called(locales.M("harnessToolRead"), true),
	tool("Edit", ToolEdit, Tool{Path: []string{"file_path"}, Edits: [][2]string{{"old_string", "new_string"}},
		ReplaceAll: []string{"replace_all"}}).called(locales.M("harnessToolEdit"), true),
	tool("Write", ToolWrite, Tool{Path: []string{"file_path"}, Content: []string{"content"}}).called(locales.M("harnessToolWrite"), true),
	tool("Glob", ToolGlob, Tool{Text: []string{"pattern"}, Path: []string{"path"}}).called(locales.M("harnessToolGlob"), true),
	tool("Grep", ToolGrep, Tool{Text: []string{"pattern"}, Path: []string{"path"}}).called(locales.M("harnessToolGrep"), true),
	tool("Bash", ToolCommand, Tool{Label: []string{"description"}, Text: []string{"command"}}).called(locales.M("harnessToolBash"), true),
	tool("WebFetch", ToolWebFetch, Tool{Text: []string{"url"}, Extra: []string{"prompt"}}).called(locales.M("harnessToolWebFetch"), true),
	tool("WebSearch", ToolWebSearch, Tool{Text: []string{"query"}}).called(locales.M("harnessToolWebSearch"), true),
	tool("NotebookEdit", ToolEdit, Tool{Path: []string{"notebook_path"}, Content: []string{"new_source"},
		Edits: [][2]string{{"old_source", "new_source"}, {"old_string", "new_string"}}}).called(locales.M("harnessToolNotebookEdit"), true),
	tool("Skill", ToolSkill, Tool{Text: []string{"skill", "command"}}).called(locales.M("harnessToolSkill"), true),
	tool("MultiEdit", ToolMultiEdit, Tool{Path: []string{"file_path"}, Chunks: []string{"edits"},
		Edits: [][2]string{{"old_string", "new_string"}}, ReplaceAll: []string{"replace_all"}}),
	tool("Task", ToolSubagent, claudeSubagent),
	tool("Agent", ToolSubagent, claudeSubagent),
	tool("TodoWrite", ToolTodos, Tool{}),
	tool("TaskCreate", ToolTaskCreate, Tool{}),
	tool("TaskUpdate", ToolTaskUpdate, Tool{}),
	tool("TaskList", ToolTaskList, Tool{}),
	tool("TaskGet", ToolTaskGet, Tool{}),
	tool("AskUserQuestion", ToolAsk, Tool{}),
	tool("ExitPlanMode", ToolPlan, Tool{Text: []string{"plan"}}),
	tool("EnterPlanMode", ToolPlan, Tool{}),
	tool("SendMessage", ToolSendMessage, Tool{Label: []string{"to", "recipient"}, Text: []string{"message", "content"}}),
	tool("SendUserMessage", ToolSendMessage, Tool{Text: []string{"message", "content"}}),
	tool("ToolSearch", ToolLookup, Tool{Text: []string{"query"}}),
	tool("TaskStop", ToolManageTask, Tool{Text: []string{"task_id", "shell_id"}}),
	tool("TaskOutput", ToolManageTask, Tool{Text: []string{"task_id"}}),
	tool("ListAgents", ToolManageSubagent, Tool{}),
	tool("ScheduleWakeup", ToolSchedule, Tool{Text: []string{"prompt", "reason"}}),
	tool("CronCreate", ToolSchedule, Tool{Text: []string{"prompt"}}),
	tool("CronDelete", ToolSchedule, Tool{Text: []string{"id"}}),
	tool("CronList", ToolSchedule, Tool{}),
	tool("Monitor", ToolCommand, Tool{Label: []string{"description"}, Text: []string{"command"}}),
	tool("PowerShell", ToolCommand, Tool{Label: []string{"description"}, Text: []string{"command"}}),
	tool("Workflow", ToolWorkflow, Tool{Text: []string{"script", "scriptPath", "name", "description"}, Path: []string{"scriptPath"}}),
	tool("EnterWorktree", ToolManageTask, Tool{Label: []string{"name"}, Text: []string{"path"}}),
	tool("ExitWorktree", ToolManageTask, Tool{Label: []string{"action"}}),
	tool("LSP", ToolLookup, Tool{Text: []string{"operation"}, Path: []string{"filePath"}}),
	tool("RemoteTrigger", ToolManageTask, Tool{Label: []string{"action"}, Text: []string{"trigger_id"}}),
}

var claudeSubagent = Tool{Label: []string{"description", "prompt"}, Text: []string{"prompt"}}

// Tools：Antigravity CLI 的工具调用名。前十个是 Subagent 编辑页上逐个勾选的，按那页的先后；之后有叫法的是只用来起叫法的。
// 读、写、改文件的几个工具参数键不全一样，这里按同一份认（agyPath 等）。
func (agy) Tools() []Tool { return agyTools }

var (
	agyPath  = []string{"Path", "TargetFile", "AbsolutePath", "DirectoryPath", "File", "path", "file_path"}
	agyEdits = [][2]string{{"Target", "Replacement"}, {"TargetContent", "ReplacementContent"}, {"old_string", "new_string"}}
	agyAll   = []string{"ReplaceAll", "AllowMultiple"}
	agyRead  = Tool{Path: agyPath}
	agyImage = Tool{Path: agyPath, Image: true}
	agyWrite = Tool{Path: agyPath, Content: []string{"Content", "CodeContent", "content"}}
	agyEdit  = Tool{Path: agyPath, Chunks: []string{"Edits"}, Edits: agyEdits, ReplaceAll: agyAll}
)

var agyTools = []Tool{
	tool("read_file", ToolRead, agyImage).called(locales.M("harnessToolRead"), true),
	tool("edit_file", ToolEdit, agyEdit).called(locales.M("harnessToolEdit"), true),
	tool("write_file", ToolWrite, agyWrite).called(locales.M("harnessToolWrite"), true),
	tool("find_by_name", ToolGlob, Tool{Text: []string{"Pattern", "pattern"}, Path: []string{"SearchDirectory"}}).called(locales.M("harnessToolGlob"), true),
	tool("grep_search", ToolGrep, Tool{Text: []string{"Query", "query", "pattern"}, Path: []string{"SearchPath"}}).called(locales.M("harnessToolGrep"), true),
	tool("run_command", ToolCommand, Tool{Label: []string{"toolSummary", "description"},
		Text: []string{"CommandLine", "command"}}).called(locales.M("harnessToolBash"), true),
	tool("search_web", ToolWebSearch, Tool{Text: []string{"query", "Query"}, Extra: []string{"domain"}}).called(locales.M("harnessToolWebSearch"), true),
	tool("invoke_subagent", ToolSubagent, Tool{Label: []string{"Role", "description", "TypeName", "Prompt", "prompt"},
		Text: []string{"Prompt", "prompt"}}).called(locales.M("harnessToolSubagent"), true),
	tool("ask_question", ToolAsk, Tool{}).called(locales.M("harnessToolAsk"), true),
	tool("update_steps", ToolSteps, Tool{}).called(locales.M("harnessToolSteps"), true),
	tool("view_file", ToolRead, agyImage).called(locales.M("harnessToolRead"), false),
	tool("view_file_outline", ToolRead, agyRead).called(locales.M("harnessToolOutline"), false),
	tool("view_code_item", ToolRead, agyRead).called(locales.M("harnessToolSymbol"), false),
	tool("replace_file_content", ToolEdit, agyEdit).called(locales.M("harnessToolEdit"), false),
	tool("multi_replace_file_content", ToolMultiEdit, Tool{Path: agyPath, Chunks: []string{"ReplacementChunks", "Edits", "edits"},
		Edits: agyEdits, ReplaceAll: agyAll}).called(locales.M("harnessToolEdit"), false),
	tool("write_to_file", ToolWrite, agyWrite).called(locales.M("harnessToolWrite"), false),
	tool("list_dir", ToolListDir, agyRead).called(locales.M("harnessToolListDir"), false),
	tool("read_url_content", ToolWebFetch, Tool{Text: []string{"Url", "url"}}).called(locales.M("harnessToolWebFetch"), false),
	tool("define_subagent", ToolManageSubagent, agyManageSubagent).called(locales.M("harnessToolDefineSubagent"), false),
	tool("manage_subagents", ToolManageSubagent, agyManageSubagent).called(locales.M("harnessToolManageSubagents"), false),
	tool("send_message", ToolSendMessage, Tool{Label: []string{"Recipient", "target"}, Text: []string{"Message", "message"}}).called(locales.M("harnessToolSendMessage"), false),
	tool("exit_plan_mode", ToolPlan, Tool{Text: []string{"plan"}}).called(locales.M("harnessToolSubmitPlan"), false),
	tool("swarm", ToolSwarm, Tool{}).called(locales.M("harnessToolSwarm"), false),
	tool("manage_task", ToolManageTask, agyManageTask).called(locales.M("harnessToolManageTask"), false),
	tool("command_status", ToolManageTask, agyManageTask).called(locales.M("harnessToolCommandStatus"), false),
	tool("schedule", ToolSchedule, Tool{Text: []string{"Prompt"}}).called(locales.M("harnessToolSchedule"), false),
	tool("run_workflow", ToolWorkflow, Tool{Text: []string{"Description"}, Path: []string{"ScriptPath"}}).called(locales.M("harnessToolWorkflow"), false),
	tool("call_mcp_tool", ToolCallMcp, Tool{}).called(locales.M("harnessToolMcp"), false),
	tool("list_resources", ToolMcpResource, agyMcpResource).called(locales.M("harnessToolListResources"), false),
	tool("read_resource", ToolMcpResource, agyMcpResource).called(locales.M("harnessToolReadResource"), false),
	tool("post_message", ToolPostMessage, Tool{}),
	tool("read_board", ToolReadBoard, Tool{}),
	tool("swarm_wait", ToolSwarmWait, Tool{}),
}

var (
	agyManageSubagent = Tool{Label: []string{"Name", "Action"}, Text: []string{"Description"}}
	agyManageTask     = Tool{Label: []string{"Action"}, Text: []string{"TaskId"}}
	agyMcpResource    = Tool{Label: []string{"ServerName", "Uri"}}
)

// Tools：Codex CLI 的工具调用名。工具名与 Claude Code、Antigravity CLI 互不重复。
func (codex) Tools() []Tool { return codexTools }

var codexTools = []Tool{
	tool("exec_command", ToolCommand, Tool{Label: []string{"description", "justification"}, Text: []string{"cmd", "command"},
		Path: []string{"read_path"}, Extra: []string{"search_query"}}).called(locales.M("harnessToolBash"), true),
	tool("apply_patch", ToolEdit, Tool{Path: []string{"path", "file_path"}, Edits: [][2]string{{"old_string", "new_string"}}}).called(locales.M("harnessToolEdit"), true),
	tool("web_search", ToolWebSearch, Tool{Text: []string{"query"}}).called(locales.M("harnessToolWebSearch"), true),
	tool("view_image", ToolRead, Tool{Path: []string{"path", "file_path"}, Image: true}).called(locales.M("harnessToolRead"), true),
	tool("spawn_agent", ToolSubagent, Tool{Label: []string{"description", "task_name", "agent_type", "prompt"}, Text: []string{"prompt", "message"}}).called(locales.M("harnessToolSubagent"), true),
	tool("exec", ToolCommand, Tool{Text: []string{"input", "command", "cmd"}}).called(locales.M("harnessToolBash"), false),
	tool("shell", ToolCommand, Tool{Label: []string{"description", "justification"}, Text: []string{"command", "cmd"}}).called(locales.M("harnessToolBash"), false),
	tool("shell_command", ToolCommand, Tool{Label: []string{"description", "justification"}, Text: []string{"command", "cmd"}}).called(locales.M("harnessToolBash"), false),
	tool("write_stdin", ToolManageTask, Tool{Label: []string{"chars"}, Text: []string{"session_id"}}).called(locales.M("harnessToolManageTask"), false),
	tool("js_repl", ToolCommand, Tool{Text: []string{"code", "input"}}).called(locales.M("harnessToolBash"), false),
	tool("file_change", ToolEdit, Tool{Path: []string{"path", "file_path"}, Edits: [][2]string{{"old_string", "new_string"}}}).called(locales.M("harnessToolEdit"), false),
	// file_change、file_add、file_delete、file_move 是 helper/codexitem 把一次改动按文件拆开后的步骤名
	tool("file_add", ToolWrite, Tool{Path: []string{"path"}, Content: []string{"content"}}),
	tool("file_delete", ToolDelete, Tool{Path: []string{"path"}, Content: []string{"content"}}),
	tool("file_move", ToolMove, Tool{Path: []string{"path"}, Extra: []string{"from"}}),
	tool("wait_agent", ToolManageSubagent, Tool{Label: []string{"target", "id"}, Text: []string{"timeout_ms"}}).called(locales.M("harnessToolManageSubagents"), false),
	tool("wait", ToolManageTask, Tool{Text: []string{"cell_id", "ids"}}).called(locales.M("harnessToolManageTask"), false),
	tool("list_agents", ToolManageSubagent, Tool{}).called(locales.M("harnessToolManageSubagents"), false),
	tool("followup_task", ToolSendMessage, Tool{Label: []string{"target"}, Text: []string{"message"}}).called(locales.M("harnessToolSendMessage"), false),
	tool("send_input", ToolSendMessage, Tool{Label: []string{"target", "id"}, Text: []string{"message", "input"}}).called(locales.M("harnessToolSendMessage"), false),
	tool("resume_agent", ToolManageSubagent, Tool{Label: []string{"target", "id"}}).called(locales.M("harnessToolManageSubagents"), false),
	tool("close_agent", ToolManageSubagent, Tool{Label: []string{"target", "id"}}).called(locales.M("harnessToolManageSubagents"), false),
	tool("interrupt_agent", ToolManageSubagent, Tool{Label: []string{"target", "id"}}).called(locales.M("harnessToolManageSubagents"), false),
	tool("sleep", ToolSchedule, Tool{Text: []string{"duration", "duration_ms"}}).called(locales.M("harnessToolSchedule"), false),
	tool("request_user_input", ToolAsk, Tool{}).called(locales.M("harnessToolAsk"), false),
	tool("request_user_input_async", ToolAsk, Tool{}).called(locales.M("harnessToolAsk"), false),
	tool("update_plan", ToolSteps, Tool{}).called(locales.M("harnessToolSteps"), false),
	tool("_web_run", ToolWebSearch, Tool{Text: []string{"system2_search_query", "open", "query"}}).called(locales.M("harnessToolWebSearch"), false),
	tool("_fetch", ToolWebFetch, Tool{Text: []string{"url"}}).called(locales.M("harnessToolWebFetch"), false),
	tool("search_contents", ToolGrep, Tool{Text: []string{"query"}}).called(locales.M("harnessToolGrep"), false),
	tool("list_items", ToolRead, Tool{Path: []string{"agent_name", "window_id"}}).called(locales.M("harnessToolListDir"), false),
	tool("list_files_by_prefix", ToolGlob, Tool{Text: []string{"prefix"}}).called(locales.M("harnessToolGlob"), false),
	tool("list_mcp_resources", ToolMcpResource, Tool{Label: []string{"server"}}).called(locales.M("harnessToolListResources"), false),
	tool("read_mcp_resource", ToolMcpResource, Tool{Label: []string{"uri", "server"}}).called(locales.M("harnessToolReadResource"), false),
	tool("image_generation", ToolImageGen, Tool{Path: []string{"savedPath"}, Text: []string{"revisedPrompt", "prompt"}, Image: true}),
	tool("review_mode", ToolReview, Tool{Text: []string{"review"}}),
}
