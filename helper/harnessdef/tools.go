package harnessdef

import (
	"sync"

	"github.com/dzshzx/Zeta/helper/locales"
	"github.com/dzshzx/Zeta/helper/sessionproto"
)

// ToolKind 是一个工具调用名按做的事分的类别。核心按它画工具步骤（helper/transcript 的 PresentTool）、算改文件的对比、
// 认读到的图是哪个文件、写导出里的一行摘要；各类用到 Tool 的哪几样参数键写在各自的说明里。
type ToolKind string

const (
	// ToolCommand 执行命令：Label 是命令说明，Text 是命令。
	ToolCommand ToolKind = "command"
	// ToolRead 读文件、看大纲或列目录：Path。Image 为真的读的是图片时结果里带着那张图。
	ToolRead ToolKind = "read"
	// ToolWrite 整份写文件：Path、Content。
	ToolWrite ToolKind = "write"
	// ToolEdit 改一处：Path、Edits、ReplaceAll；只给新内容（Content）的当作整段加上的（改笔记本的一格）。
	ToolEdit ToolKind = "edit"
	// ToolMultiEdit 改多处：Path、ReplaceAll；Chunks 是改动的列表，列表里每一项按 Edits、ReplaceAll 认。
	ToolMultiEdit ToolKind = "multi_edit"
	// ToolGrep 在文件中搜索：Text 是搜索词，Path 是搜索的目录。
	ToolGrep ToolKind = "grep"
	// ToolGlob 按文件名找：Text 是模式，没有时取 Path（搜索的目录）的末段。
	ToolGlob ToolKind = "glob"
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
	// ToolTodos 整份写待办清单（参数 todos），ToolTaskCreate、ToolTaskUpdate、ToolTaskList、ToolTaskGet 是逐条管的待办。
	ToolTodos      ToolKind = "todos"
	ToolTaskCreate ToolKind = "task_create"
	ToolTaskUpdate ToolKind = "task_update"
	ToolTaskList   ToolKind = "task_list"
	ToolTaskGet    ToolKind = "task_get"
	// ToolAsk 向用户提问。
	ToolAsk ToolKind = "ask"
	// ToolPlan 提交计划：Text 是计划。
	ToolPlan ToolKind = "plan"
	// ToolSkill 使用 Skill：Text 是 Skill 名。
	ToolSkill ToolKind = "skill"
	// ToolSteps 更新任务步骤（参数 steps）。
	ToolSteps ToolKind = "steps"
	// ToolManageTask 管后台任务或查命令状态：Label 是操作，Text 是任务号。
	ToolManageTask ToolKind = "manage_task"
	// ToolSchedule 定时计划：Text 是到时交给模型的提示词。
	ToolSchedule ToolKind = "schedule"
	// ToolWorkflow 运行工作流：Text 是说明，Path 是脚本。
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
	// Edits 是一处改动的旧内容键和新内容键，取两样都有的第一对。
	Edits [][2]string
	// Chunks 是多处改动的列表。
	Chunks []string
	// ReplaceAll 是「替换全部出现的地方」的开关。
	ReplaceAll []string
	// Text 是主参数：命令、搜索词、网址、提示词、消息。
	Text []string
	// Label 是给人看的说明：命令说明、子代理的任务、操作。
	Label []string
	// Extra 是第二个参数：搜索限定的网站、对网页提的要求。
	Extra []string
	// Image：读的是图片时结果里带着那张图（ToolRead）。
	Image bool

	// said 是 Subagent 编辑页上的叫法（工具描述的 Tools），为空的不列进描述；common 的是那页上逐个勾选的常用工具。
	said   locales.Msg
	common bool
}

// SummaryKeys 是一行摘要（导出）取的参数，按先后取第一个有的：起子代理、管子代理、发消息、管任务先取说明（Label），
// 其余先取主参数（Text）再取文件或目录（Path）。
func (t Tool) SummaryKeys() []string {
	switch t.Kind {
	case ToolSubagent, ToolManageSubagent, ToolSendMessage, ToolManageTask:
		return concat(t.Label, t.Text)
	}
	return concat(t.Text, t.Path)
}

func concat(a, b []string) []string {
	return append(append([]string(nil), a...), b...)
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

// infoTools 是表 tools 里有叫法的那些，按表里的先后：工具描述的 Tools。
func infoTools(tools []Tool) []sessionproto.HarnessTool {
	var out []sessionproto.HarnessTool
	for _, t := range tools {
		if t.said.Key == "" {
			continue
		}
		out = append(out, sessionproto.HarnessTool{Name: t.Name, Label: t.said.In(""), LabelCode: t.said.Key, Common: t.common})
	}
	return out
}

// tool 是表里的一行；named、common 补上叫法。
func tool(name string, kind ToolKind, keys Tool) Tool {
	keys.Name, keys.Kind = name, kind
	return keys
}

func (t Tool) named(said locales.Msg) Tool {
	t.said = said
	return t
}

func (t Tool) asCommon(said locales.Msg) Tool {
	t = t.named(said)
	t.common = true
	return t
}

// Tools：Claude Code 的工具调用名。前十个是 Subagent 编辑页上逐个勾选的，按那页的先后。
func (claude) Tools() []Tool { return claudeTools }

var claudeTools = []Tool{
	tool("Read", ToolRead, Tool{Path: []string{"file_path"}, Image: true}).asCommon(locales.M("harnessToolRead")),
	tool("Edit", ToolEdit, Tool{Path: []string{"file_path"}, Edits: [][2]string{{"old_string", "new_string"}},
		ReplaceAll: []string{"replace_all"}}).asCommon(locales.M("harnessToolEdit")),
	tool("Write", ToolWrite, Tool{Path: []string{"file_path"}, Content: []string{"content"}}).asCommon(locales.M("harnessToolWrite")),
	tool("Glob", ToolGlob, Tool{Text: []string{"pattern"}}).asCommon(locales.M("harnessToolGlob")),
	tool("Grep", ToolGrep, Tool{Text: []string{"pattern"}}).asCommon(locales.M("harnessToolGrep")),
	tool("Bash", ToolCommand, Tool{Label: []string{"description"}, Text: []string{"command"}}).asCommon(locales.M("harnessToolBash")),
	tool("WebFetch", ToolWebFetch, Tool{Text: []string{"url"}, Extra: []string{"prompt"}}).asCommon(locales.M("harnessToolWebFetch")),
	tool("WebSearch", ToolWebSearch, Tool{Text: []string{"query"}}).asCommon(locales.M("harnessToolWebSearch")),
	tool("NotebookEdit", ToolEdit, Tool{Path: []string{"notebook_path"}, Content: []string{"new_source"},
		Edits: [][2]string{{"old_source", "new_source"}, {"old_string", "new_string"}}}).asCommon(locales.M("harnessToolNotebookEdit")),
	tool("Skill", ToolSkill, Tool{Text: []string{"skill", "command"}}).asCommon(locales.M("harnessToolSkill")),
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
	agyEdit  = Tool{Path: agyPath, Edits: agyEdits, ReplaceAll: agyAll}
)

var agyTools = []Tool{
	tool("read_file", ToolRead, agyImage).asCommon(locales.M("harnessToolRead")),
	tool("edit_file", ToolEdit, agyEdit).asCommon(locales.M("harnessToolEdit")),
	tool("write_file", ToolWrite, agyWrite).asCommon(locales.M("harnessToolWrite")),
	tool("find_by_name", ToolGlob, Tool{Text: []string{"Pattern", "pattern"}, Path: []string{"SearchDirectory"}}).asCommon(locales.M("harnessToolGlob")),
	tool("grep_search", ToolGrep, Tool{Text: []string{"Query", "query", "pattern"}, Path: []string{"SearchPath"}}).asCommon(locales.M("harnessToolGrep")),
	tool("run_command", ToolCommand, Tool{Label: []string{"toolSummary", "description"},
		Text: []string{"CommandLine", "command"}}).asCommon(locales.M("harnessToolBash")),
	tool("search_web", ToolWebSearch, Tool{Text: []string{"query", "Query"}, Extra: []string{"domain"}}).asCommon(locales.M("harnessToolWebSearch")),
	tool("invoke_subagent", ToolSubagent, Tool{Label: []string{"Role", "description", "TypeName", "Prompt", "prompt"},
		Text: []string{"Prompt", "prompt"}}).asCommon(locales.M("harnessToolSubagent")),
	tool("ask_question", ToolAsk, Tool{}).asCommon(locales.M("harnessToolAsk")),
	tool("update_steps", ToolSteps, Tool{}).asCommon(locales.M("harnessToolSteps")),
	tool("view_file", ToolRead, agyImage).named(locales.M("harnessToolRead")),
	tool("view_file_outline", ToolRead, agyRead).named(locales.M("harnessToolOutline")),
	tool("view_code_item", ToolRead, agyRead).named(locales.M("harnessToolSymbol")),
	tool("replace_file_content", ToolEdit, agyEdit).named(locales.M("harnessToolEdit")),
	tool("multi_replace_file_content", ToolMultiEdit, Tool{Path: agyPath, Chunks: []string{"ReplacementChunks", "edits"},
		Edits: agyEdits, ReplaceAll: agyAll}).named(locales.M("harnessToolEdit")),
	tool("write_to_file", ToolWrite, agyWrite).named(locales.M("harnessToolWrite")),
	tool("list_dir", ToolRead, agyRead).named(locales.M("harnessToolListDir")),
	tool("read_url_content", ToolWebFetch, Tool{Text: []string{"Url", "url"}}).named(locales.M("harnessToolWebFetch")),
	tool("define_subagent", ToolManageSubagent, agyManageSubagent).named(locales.M("harnessToolDefineSubagent")),
	tool("manage_subagents", ToolManageSubagent, agyManageSubagent).named(locales.M("harnessToolManageSubagents")),
	tool("send_message", ToolSendMessage, Tool{Label: []string{"Recipient"}, Text: []string{"Message", "message"}}).named(locales.M("harnessToolSendMessage")),
	tool("exit_plan_mode", ToolPlan, Tool{Text: []string{"plan"}}).named(locales.M("harnessToolSubmitPlan")),
	tool("swarm", ToolSwarm, Tool{}).named(locales.M("harnessToolSwarm")),
	tool("manage_task", ToolManageTask, agyManageTask).named(locales.M("harnessToolManageTask")),
	tool("command_status", ToolManageTask, agyManageTask).named(locales.M("harnessToolCommandStatus")),
	tool("schedule", ToolSchedule, Tool{Text: []string{"Prompt"}}).named(locales.M("harnessToolSchedule")),
	tool("run_workflow", ToolWorkflow, Tool{Text: []string{"Description"}, Path: []string{"ScriptPath"}}).named(locales.M("harnessToolWorkflow")),
	tool("call_mcp_tool", ToolCallMcp, Tool{}).named(locales.M("harnessToolMcp")),
	tool("list_resources", ToolMcpResource, agyMcpResource).named(locales.M("harnessToolListResources")),
	tool("read_resource", ToolMcpResource, agyMcpResource).named(locales.M("harnessToolReadResource")),
	tool("post_message", ToolPostMessage, Tool{}),
	tool("read_board", ToolReadBoard, Tool{}),
	tool("swarm_wait", ToolSwarmWait, Tool{}),
}

var (
	agyManageSubagent = Tool{Label: []string{"Name", "Action"}, Text: []string{"Description"}}
	agyManageTask     = Tool{Label: []string{"Action"}, Text: []string{"TaskId"}}
	agyMcpResource    = Tool{Label: []string{"ServerName", "Uri"}}
)
