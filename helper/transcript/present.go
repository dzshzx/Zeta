package transcript

import (
	"cmp"
	"encoding/json"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/dzshzx/Zeta/helper/locales"
)

// BrowserTool 是手机浏览器工具去掉前缀后的名字（mcp__phone__browser）。
const BrowserTool = "browser"

// ToolIcon 是工具卡片的图标类别标识，各端按它映射到本平台图标。
type ToolIcon string

const (
	IconTerminal  ToolIcon = "terminal"
	IconFile      ToolIcon = "file"
	IconEdit      ToolIcon = "edit"
	IconSearch    ToolIcon = "search"
	IconGlobe     ToolIcon = "globe"
	IconAgent     ToolIcon = "agent"
	IconChecklist ToolIcon = "checklist"
	IconQuestion  ToolIcon = "question"
	IconSparkle   ToolIcon = "sparkle"
	IconTimer     ToolIcon = "timer"
	IconPuzzle    ToolIcon = "puzzle"
	IconPhone     ToolIcon = "phone"
	IconTap       ToolIcon = "tap"
	IconSwipe     ToolIcon = "swipe"
	IconLink      ToolIcon = "link"
	IconWrench    ToolIcon = "wrench"
)

// Look 是一次工具调用在聊天列表里的样子，不含展开后的详情：随 conv.items 的工具步骤（Step）和确认请求（prompt.Prompt）下发，
// 客户端照着画，不认工具名。
type Look struct {
	// Icon 是图标类别，各端换成自己的图标。
	Icon ToolIcon `json:"icon,omitempty"`
	// Title 是一行标题。TitleCode、TitleArgs 是它在核心文字表里的种类码和参数（docs/i18n.md），按别的语言出字用
	// （locales.Msg{Key: TitleCode, Args: TitleArgs}.In）；标题是原文（命令说明、命令行首行、MCP 工具名）时没有种类码。
	Title     string         `json:"title,omitempty"`
	TitleCode string         `json:"title_code,omitempty"`
	TitleArgs map[string]any `json:"title_args,omitempty"`
	// PhoneTool 是手机工具去掉前缀后的名字，不是手机工具时为空；Android 按它从 PhoneToolCatalog 取更具体的标题。
	PhoneTool string `json:"phone_tool,omitempty"`
	// PhoneArgs 是手机工具的参数不在参数顶层时的那份：Antigravity 经 call_mcp_tool 调手机工具，参数包在 Arguments 里。
	// 直接调的手机工具参数就是整份参数，这里为空。
	PhoneArgs map[string]any `json:"phone_args,omitempty"`
}

// TitleIn 是标题在语言 lang 里怎么说：有种类码时从核心的文字表取，标题是原文时就是 Title。
func (l Look) TitleIn(lang string) string {
	if l.TitleCode == "" {
		return l.Title
	}
	return locales.Msg{Key: l.TitleCode, Args: l.TitleArgs}.In(lang)
}

// ToolPresentation 是一次工具调用在聊天列表里展示所需的全部：样子（Look）和展开后的详情。
// 详情可能是整份参数或整个文件（Write），不随推送下发，客户端要看时另取（docs/core.md）。
type ToolPresentation struct {
	Look
	Detail string `json:"detail,omitempty"`
}

// PhoneToolSuffix 识别手机工具名 mcp__phone__<工具>，返回去掉前缀后的工具名。
// Antigravity 的 MCP 工具名是 mcp_<服务器>_<工具>，只凭名字分不出服务器名在哪结束（服务器 phone_x 的工具 y 和手机工具 x_y
// 同名），所以不认这种写法；Antigravity 的工具名由 helper/agystore 按配的服务器名规范成 mcp__<服务器>__<工具> 后才到这里。
func PhoneToolSuffix(name string) (string, bool) {
	if rest, ok := strings.CutPrefix(name, "mcp__phone__"); ok && rest != "" {
		return rest, true
	}
	return "", false
}

// Present 按语言 lang 计算这一步工具调用的展示信息；非工具步骤返回零值。
func (s Step) Present(lang string) ToolPresentation {
	if s.Kind != StepTool {
		return ToolPresentation{}
	}
	return PresentTool(s.Name, s.Input, lang)
}

// derive 按工具名、参数和结果重算这一步上核心算好的几样：样子（源语言）、改文件的对比、读到的图是哪个文件。
// 名字、参数、状态或结果变了以后调。
func (s *Step) derive() {
	if s.Kind != StepTool {
		return
	}
	in := parseInputObject(s.Input)
	s.Look = PresentToolMap(s.Name, in, "").Look
	s.Patch = nil
	if s.Status != ToolFailed {
		s.Patch = patchOf(s.Name, in, s.given, s.Clipped)
	}
	path := ""
	if isReadImageTool(s.Name) {
		path = readPath(in)
	}
	for i := range s.Images {
		s.Images[i].ReadFrom = path
	}
}

// PresentTool 按语言 lang 计算一次工具调用的图标类别、标题与展开细节。
// lang 为空串时使用源语言（简体中文）。
func PresentTool(name string, input json.RawMessage, lang string) ToolPresentation {
	return PresentToolMap(name, parseInputObject(input), lang)
}

// PresentToolMap 同 PresentTool，直接接收已解码的参数对象，避免重复反序列化。
func PresentToolMap(name string, input map[string]any, lang string) ToolPresentation {
	var formatted string
	var formattedDone bool
	pretty := func() string {
		if !formattedDone {
			formattedDone = true
			if len(input) > 0 {
				if b, err := json.MarshalIndent(input, "", "  "); err == nil {
					formatted = string(b)
				}
			}
		}
		return formatted
	}
	if p, ok := presentClaudeTool(name, input, pretty, lang); ok {
		return p
	}
	if p, ok := presentAgyTool(name, input, pretty, lang); ok {
		return p
	}
	return presentMcpOrGenericTool(name, input, pretty, lang)
}

// ToolTitle 返回一次工具调用的一行标题（同 PresentTool(name, input, lang).Title）。
func ToolTitle(name string, input json.RawMessage, lang string) string {
	return PresentTool(name, input, lang).Title
}

// lookMsg 是标题为核心文字表里一句话 m 的展示：Title 按 lang 出字，另带种类码和参数。
func lookMsg(icon ToolIcon, m locales.Msg, detail, lang string) ToolPresentation {
	return ToolPresentation{Look: Look{Icon: icon, Title: m.In(lang), TitleCode: m.Key, TitleArgs: m.Args}, Detail: detail}
}

// lookText 是标题为原文的展示，各种语言一样。
func lookText(icon ToolIcon, title, detail string) ToolPresentation {
	return ToolPresentation{Look: Look{Icon: icon, Title: title}, Detail: detail}
}

// withDetail 是标题 m 后面接「 · detail」（detail 是原文）；detail 为空时就是 m。
func withDetail(m locales.Msg, detail string) locales.Msg {
	if detail == "" {
		return m
	}
	return locales.M("chatToolTitleWith", "title", m, "detail", detail)
}

func presentClaudeTool(name string, in map[string]any, pretty func() string, lang string) (ToolPresentation, bool) {
	switch name {
	case "Bash":
		return presentCommandTool(strOf(in, "description"), strOf(in, "command"), lang), true
	case "Read":
		return presentReadTool(strOf(in, "file_path"), lang), true
	case "Write":
		return presentWriteTool(strOf(in, "file_path"), strOf(in, "content"), lang), true
	case "Edit", "MultiEdit", "NotebookEdit":
		oldText, hasOld := strPresent(in, "old_string")
		return presentEditTool(
			firstNonEmpty(in, "file_path", "notebook_path"),
			oldText, hasOld, strOf(in, "new_string"), lang,
		), true
	case "Grep":
		return lookMsg(IconSearch, locales.M("chatToolGrep", "pattern", firstLine(strOf(in, "pattern"), 40)), pretty(), lang), true
	case "Glob":
		return lookMsg(IconSearch, locales.M("chatToolGlob", "pattern", firstLine(strOf(in, "pattern"), 40)), pretty(), lang), true
	case "WebSearch":
		return presentWebSearchTool(strOf(in, "query"), "", lang), true
	case "WebFetch":
		url := strOf(in, "url")
		return lookMsg(IconGlobe, locales.M("chatToolWebFetch", "host", hostOf(url)), url+"\n\n"+strOf(in, "prompt"), lang), true
	case "Task", "Agent":
		return presentSubagentTool(
			firstNonEmpty(in, "description", "prompt"),
			strOf(in, "prompt"), pretty, lang,
		), true
	case "TodoWrite", "TaskCreate", "TaskUpdate", "TaskList", "TaskGet":
		return lookMsg(IconChecklist, todoToolTitle(name, in), pretty(), lang), true
	case "AskUserQuestion":
		return lookMsg(IconQuestion, locales.M("chatToolAsk"), pretty(), lang), true
	case "ExitPlanMode":
		detail, ok := strPresent(in, "plan")
		if !ok {
			detail = pretty()
		}
		return lookMsg(IconChecklist, locales.M("chatToolPlan"), detail, lang), true
	case "Skill":
		return lookMsg(IconSparkle, locales.M("chatToolSkill", "name", firstNonEmpty(in, "skill", "command")), pretty(), lang), true
	}
	return ToolPresentation{}, false
}

func presentAgyTool(name string, in map[string]any, pretty func() string, lang string) (ToolPresentation, bool) {
	switch name {
	case "run_command":
		return presentCommandTool(
			firstNonEmpty(in, "toolSummary", "description"),
			firstNonEmpty(in, "CommandLine", "command"),
			lang,
		), true
	case "read_file", "view_file", "view_file_outline", "view_code_item", "list_dir":
		return presentReadTool(
			firstNonEmpty(in, "Path", "AbsolutePath", "DirectoryPath", "File", "path", "file_path"),
			lang,
		), true
	case "write_file", "write_to_file":
		return presentWriteTool(
			firstNonEmpty(in, "Path", "TargetFile", "path", "file_path"),
			firstNonEmpty(in, "Content", "CodeContent", "content"),
			lang,
		), true
	case "edit_file", "replace_file_content", "multi_replace_file_content":
		oldText, hasOld := firstStrPresent(in, "Target", "TargetContent", "old_string")
		newText, _ := firstStrPresent(in, "Replacement", "ReplacementContent", "new_string")
		return presentEditTool(
			firstNonEmpty(in, "Path", "TargetFile", "path", "file_path"),
			oldText, hasOld, newText, lang,
		), true
	case "grep_search":
		q := firstNonEmpty(in, "Query", "query", "pattern")
		return lookMsg(IconSearch, locales.M("chatToolGrep", "pattern", firstLine(q, 40)), pretty(), lang), true
	case "find_by_name":
		p := firstNonEmpty(in, "Pattern", "pattern")
		if p == "" {
			p = baseName(strOf(in, "SearchDirectory"))
		}
		return lookMsg(IconSearch, locales.M("chatToolGlob", "pattern", firstLine(p, 40)), pretty(), lang), true
	case "search_web":
		return presentWebSearchTool(firstNonEmpty(in, "query", "Query"), strOf(in, "domain"), lang), true
	case "read_url_content":
		url := firstNonEmpty(in, "Url", "url")
		return lookMsg(IconGlobe, locales.M("chatToolWebFetch", "host", hostOf(url)), url, lang), true
	case "invoke_subagent":
		return presentSubagentTool(
			firstNonEmpty(in, "Role", "description", "TypeName", "Prompt", "prompt"),
			firstNonEmpty(in, "Prompt", "prompt"),
			pretty, lang,
		), true
	}
	return presentAgyAuxTool(name, in, pretty, lang)
}

func presentAgyAuxTool(name string, in map[string]any, pretty func() string, lang string) (ToolPresentation, bool) {
	switch name {
	case "ask_question":
		return lookMsg(IconQuestion, locales.M("chatToolAsk"), pretty(), lang), true
	case "exit_plan_mode":
		detail, ok := strPresent(in, "plan")
		if !ok {
			detail = pretty()
		}
		return lookMsg(IconChecklist, locales.M("chatToolPlan"), detail, lang), true
	case "update_steps":
		return presentUpdateStepsTool(in, pretty, lang), true
	case "manage_task", "command_status":
		return presentManageTaskTool(strOf(in, "Action"), strOf(in, "TaskId"), pretty, lang), true
	case "define_subagent", "manage_subagents":
		label := firstNonEmpty(in, "Name", "Action")
		if label == "" {
			label = name
		}
		return presentSubagentTool(label, strOf(in, "Description"), pretty, lang), true
	case "swarm":
		return presentSwarmTool(in, pretty, lang), true
	case "post_message":
		return presentPostMessageTool(in, pretty, lang), true
	case "read_board":
		return presentReadBoardTool(in, pretty, lang), true
	case "swarm_wait":
		return presentSwarmWaitTool(in, pretty, lang), true
	case "schedule":
		return lookMsg(IconTimer, locales.M("chatToolSchedule"), pretty(), lang), true
	case "send_message":
		detail := firstNonEmpty(in, "Message", "message")
		if detail == "" {
			detail = pretty()
		}
		return lookMsg(IconAgent, locales.M("chatToolSendMessage"), detail, lang), true
	case "run_workflow":
		detail, ok := strPresent(in, "Description")
		if !ok {
			detail = pretty()
		}
		return lookMsg(IconSparkle, locales.M("chatToolWorkflow"), detail, lang), true
	case "list_resources", "read_resource":
		title := withDetail(locales.M("chatToolMcpResource"), firstNonEmpty(in, "ServerName", "Uri"))
		return lookMsg(IconPuzzle, title, pretty(), lang), true
	case "call_mcp_tool":
		return presentCallMcpTool(in, pretty, lang), true
	}
	return ToolPresentation{}, false
}

func presentCallMcpTool(in map[string]any, pretty func() string, lang string) ToolPresentation {
	srv := strOf(in, "ServerName")
	tool := strOf(in, "ToolName")
	if srv == "phone" && tool != "" {
		return presentPhoneTool(tool, in, pretty, lang)
	}
	switch {
	case srv != "" && tool != "":
		return lookText(IconPuzzle, srv+" · "+tool, pretty())
	case tool != "":
		return lookText(IconPuzzle, tool, pretty())
	case srv != "":
		return lookText(IconPuzzle, srv, pretty())
	}
	return lookMsg(IconPuzzle, locales.M("chatToolGeneric"), pretty(), lang)
}

func presentCommandTool(summary, command, lang string) ToolPresentation {
	title := summary
	if strings.TrimSpace(title) == "" {
		title = firstLine(command, 80)
	}
	if title == "" {
		return lookMsg(IconTerminal, locales.M("chatToolRunCommand"), command, lang)
	}
	return lookText(IconTerminal, title, command)
}

func presentReadTool(path, lang string) ToolPresentation {
	return lookMsg(IconFile, locales.M("chatToolRead", "name", baseName(path)), path, lang)
}

func presentWriteTool(path, content, lang string) ToolPresentation {
	return lookMsg(IconEdit, locales.M("chatToolWrite", "name", baseName(path)), path+"\n\n"+content, lang)
}

func presentEditTool(path, oldText string, hasOld bool, newText, lang string) ToolPresentation {
	detail := path
	if hasOld {
		detail += "\n\n- " + oldText + "\n+ " + newText
	}
	return lookMsg(IconEdit, locales.M("chatToolEdit", "name", baseName(path)), detail, lang)
}

func presentWebSearchTool(query, domain, lang string) ToolPresentation {
	var parts []string
	if strings.TrimSpace(query) != "" {
		parts = append(parts, query)
	}
	if strings.TrimSpace(domain) != "" {
		parts = append(parts, domain)
	}
	return lookMsg(IconGlobe, locales.M("chatToolWebSearch", "query", firstLine(query, 50)), strings.Join(parts, "\n"), lang)
}

func presentSubagentTool(label, prompt string, pretty func() string, lang string) ToolPresentation {
	detail := prompt
	if detail == "" {
		detail = pretty()
	}
	return lookMsg(IconAgent, locales.M("chatToolAgent", "task", firstLine(label, 50)), detail, lang)
}

func presentUpdateStepsTool(in map[string]any, pretty func() string, lang string) ToolPresentation {
	rawSteps, _ := in["steps"].([]any)
	var steps []map[string]any
	for _, elem := range rawSteps {
		if obj, ok := elem.(map[string]any); ok {
			steps = append(steps, obj)
		}
	}
	if len(steps) == 0 {
		return lookMsg(IconChecklist, locales.M("chatToolUpdateSteps"), pretty(), lang)
	}
	lines := make([]string, len(steps))
	for i, step := range steps {
		mark := "[ ]"
		switch strOf(step, "status") {
		case "done", "completed":
			mark = "[x]"
		case "in_progress":
			mark = "[~]"
		}
		lines[i] = mark + " " + strOf(step, "title")
	}
	return lookMsg(IconChecklist, locales.M("chatToolUpdateStepsCount", "count", len(steps)), strings.Join(lines, "\n"), lang)
}

func presentManageTaskTool(action, taskID string, pretty func() string, lang string) ToolPresentation {
	var parts []string
	if strings.TrimSpace(action) != "" {
		parts = append(parts, action)
	}
	if strings.TrimSpace(taskID) != "" {
		parts = append(parts, taskID)
	}
	title := locales.M("chatToolManageTask")
	if summary := strings.Join(parts, " "); summary != "" {
		title = locales.M("chatToolManageTaskAction", "action", summary)
	}
	return lookMsg(IconTimer, title, pretty(), lang)
}

func presentSwarmTool(in map[string]any, pretty func() string, lang string) ToolPresentation {
	summary := firstLine(strOf(in, "title"), 40)
	if summary == "" {
		action := strings.TrimSpace(strOf(in, "action"))
		name := strings.TrimSpace(strOf(in, "name"))
		if action != "" && name != "" {
			summary = firstLine(action+" "+name, 40)
		} else {
			summary = firstLine(cmp.Or(name, action), 40)
		}
	}
	return lookMsg(IconAgent, withDetail(locales.M("chatToolSwarm"), summary), pretty(), lang)
}

func presentPostMessageTool(in map[string]any, pretty func() string, lang string) ToolPresentation {
	channel := strings.TrimSpace(strOf(in, "channel"))
	text := firstNonEmpty(in, "text", "message", "Message")
	suffix := firstLine(text, 40)
	if channel != "" {
		suffix = "#" + firstLine(channel, 30)
	}
	detail := text
	if detail != "" && channel != "" {
		detail = "#" + channel + "\n\n" + detail
	}
	if detail == "" {
		detail = pretty()
	}
	return lookMsg(IconAgent, withDetail(locales.M("chatToolPostMessage"), suffix), detail, lang)
}

func presentReadBoardTool(in map[string]any, pretty func() string, lang string) ToolPresentation {
	title := locales.M("chatToolReadBoard")
	if seq, ok := positiveIntArg(in, "since"); ok {
		title = locales.M("chatToolReadBoardSince", "seq", strconv.FormatInt(seq, 10))
	}
	if channel := strings.TrimSpace(strOf(in, "channel")); channel != "" {
		title = withDetail(title, "#"+firstLine(channel, 30))
	}
	return lookMsg(IconAgent, title, pretty(), lang)
}

func presentSwarmWaitTool(in map[string]any, pretty func() string, lang string) ToolPresentation {
	detail := firstLine(firstNonEmpty(in, "reason", "channel"), 40)
	return lookMsg(IconTimer, withDetail(locales.M("chatToolSwarmWait"), detail), pretty(), lang)
}

func positiveIntArg(m map[string]any, key string) (int64, bool) {
	if m == nil {
		return 0, false
	}
	v, ok := m[key]
	if !ok || v == nil {
		return 0, false
	}
	var n int64
	switch x := v.(type) {
	case float64:
		n = int64(x)
	case int:
		n = int64(x)
	case int64:
		n = x
	case json.Number:
		var err error
		if n, err = x.Int64(); err != nil {
			return 0, false
		}
	case string:
		var err error
		if n, err = strconv.ParseInt(strings.TrimSpace(x), 10, 64); err != nil {
			return 0, false
		}
	default:
		return 0, false
	}
	return n, n > 0
}

func todoToolTitle(name string, in map[string]any) locales.Msg {
	id := firstNonBlank(in, "taskId", "task_id")
	switch name {
	case "TaskCreate":
		return locales.M("chatTodoCreate", "subject", firstNonBlank(in, "subject", "title"))
	case "TaskUpdate":
		switch firstNonBlank(in, "status") {
		case "in_progress":
			return locales.M("chatTodoStart", "id", id)
		case "completed":
			return locales.M("chatTodoComplete", "id", id)
		case "deleted":
			return locales.M("chatTodoDelete", "id", id)
		default:
			return locales.M("chatTodoUpdate", "id", id)
		}
	case "TaskList":
		return locales.M("chatTodoListTool")
	case "TaskGet":
		return locales.M("chatTodoGet", "id", id)
	}
	if todos, ok := in["todos"].([]any); ok {
		return locales.M("chatTodoWriteCount", "count", len(todos))
	}
	return locales.M("chatTodoWrite")
}

func presentMcpOrGenericTool(name string, in map[string]any, pretty func() string, lang string) ToolPresentation {
	if tool, ok := PhoneToolSuffix(name); ok {
		return presentPhoneTool(tool, in, pretty, lang)
	}
	if rest, ok := strings.CutPrefix(name, "mcp__"); ok {
		parts := strings.SplitN(rest, "__", 2)
		return lookText(IconPuzzle, strings.Join(parts, " · "), pretty())
	}
	// Antigravity 的写法 mcp_<服务器>_<工具>：分得出服务器的已由 helper/agystore 规范成 mcp__ 写法，到这里的分不出，整段作标题
	if rest, ok := strings.CutPrefix(name, "mcp_"); ok {
		return lookText(IconPuzzle, rest, pretty())
	}
	if strings.TrimSpace(name) == "" {
		return lookMsg(IconWrench, locales.M("chatToolGeneric"), pretty(), lang)
	}
	return lookText(IconWrench, name, pretty())
}

// presentPhoneTool 是手机工具 tool 的展示。in 是这次调用的整份参数：Antigravity 经 call_mcp_tool 调的（名字是 call_mcp_tool，
// 或已规范成 mcp__phone__<工具>）手机工具自己的参数在 Arguments 里，记进 PhoneArgs。
func presentPhoneTool(tool string, in map[string]any, pretty func() string, lang string) ToolPresentation {
	args := in
	var nested map[string]any
	if a, ok := in["Arguments"].(map[string]any); ok && strOf(in, "ToolName") != "" {
		args, nested = a, a
	}
	title := locales.M("chatToolPhone", "tool", tool)
	detail := pretty()
	if tool == "shell" {
		title = locales.M("chatToolPhoneShell")
		detail = strOf(args, "command")
	}
	p := lookMsg(phoneToolIcon(tool, args), title, detail, lang)
	p.PhoneTool, p.PhoneArgs = tool, nested
	return p
}

func phoneToolIcon(tool string, in map[string]any) ToolIcon {
	switch tool {
	case "shell":
		return IconTerminal
	case "tap", "long_press", "swipe":
		return IconTap
	case "scroll":
		return IconSwipe
	case "wait":
		return IconTimer
	case "open_app":
		if _, hasURI := strPresent(in, "uri"); hasURI {
			return IconLink
		}
		return IconPhone
	case BrowserTool:
		return IconGlobe
	}
	return IconPhone
}

func parseInputObject(raw json.RawMessage) map[string]any {
	if len(raw) == 0 {
		return nil
	}
	var m map[string]any
	if json.Unmarshal(raw, &m) != nil {
		return nil
	}
	return m
}

func strOf(m map[string]any, key string) string {
	s, _ := strPresent(m, key)
	return s
}

func strPresent(m map[string]any, key string) (string, bool) {
	if m == nil {
		return "", false
	}
	v, ok := m[key]
	if !ok {
		return "", false
	}
	s, ok := v.(string)
	return s, ok
}

func firstStrPresent(m map[string]any, keys ...string) (string, bool) {
	for _, k := range keys {
		if s, ok := strPresent(m, k); ok {
			return s, true
		}
	}
	return "", false
}

func firstNonEmpty(m map[string]any, keys ...string) string {
	for _, k := range keys {
		if s, ok := strPresent(m, k); ok && s != "" {
			return s
		}
	}
	return ""
}

func firstNonBlank(m map[string]any, keys ...string) string {
	for _, k := range keys {
		if s, ok := strPresent(m, k); ok && strings.TrimSpace(s) != "" {
			return s
		}
	}
	return ""
}

func baseName(p string) string {
	p = strings.TrimRight(p, "/")
	return p[strings.LastIndexByte(p, '/')+1:]
}

func hostOf(url string) string {
	if _, rest, ok := strings.Cut(url, "://"); ok {
		url = rest
	}
	host, _, _ := strings.Cut(url, "/")
	return host
}

func firstLine(text string, limit int) string {
	text = strings.ReplaceAll(text, "\r\n", "\n")
	text = strings.ReplaceAll(text, "\r", "\n")
	for line := range strings.SplitSeq(text, "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		if utf8.RuneCountInString(line) > limit {
			return string([]rune(line)[:limit]) + "…"
		}
		return line
	}
	return ""
}
