package transcript

import (
	"cmp"
	"encoding/json"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/dzshzx/Zeta/helper/locales"
)

// BrowserTool 是手机浏览器工具去掉前缀后的名字（mcp__phone__browser / mcp_phone_browser）。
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

// ToolPresentation 是一次工具调用在聊天列表里展示所需的元信息：图标类别、一行标题、展开细节。
// 手机工具会额外填 PhoneTool（去掉前缀后的工具名）；Android 端可优先按它从 PhoneToolCatalog 覆盖标题，
// 查不到或非 Android 端直接使用核心生成的 Title 兜底。
type ToolPresentation struct {
	Icon      ToolIcon `json:"icon"`
	Title     string   `json:"title"`
	Detail    string   `json:"detail,omitempty"`
	PhoneTool string   `json:"phone_tool,omitempty"`
}

// PhoneToolSuffix 识别 mcp__phone__* 与 mcp_phone_* 两种手机工具名前缀，返回去掉前缀后的工具名。
func PhoneToolSuffix(name string) (string, bool) {
	if rest, ok := strings.CutPrefix(name, "mcp__phone__"); ok && rest != "" {
		return rest, true
	}
	if rest, ok := strings.CutPrefix(name, "mcp_phone_"); ok && rest != "" {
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
		return ToolPresentation{
			Icon:   IconSearch,
			Title:  locales.M("chatToolGrep", "pattern", firstLine(strOf(in, "pattern"), 40)).In(lang),
			Detail: pretty(),
		}, true
	case "Glob":
		return ToolPresentation{
			Icon:   IconSearch,
			Title:  locales.M("chatToolGlob", "pattern", firstLine(strOf(in, "pattern"), 40)).In(lang),
			Detail: pretty(),
		}, true
	case "WebSearch":
		return presentWebSearchTool(strOf(in, "query"), "", lang), true
	case "WebFetch":
		url := strOf(in, "url")
		return ToolPresentation{
			Icon:   IconGlobe,
			Title:  locales.M("chatToolWebFetch", "host", hostOf(url)).In(lang),
			Detail: url + "\n\n" + strOf(in, "prompt"),
		}, true
	case "Task", "Agent":
		return presentSubagentTool(
			firstNonEmpty(in, "description", "prompt"),
			strOf(in, "prompt"), pretty, lang,
		), true
	case "TodoWrite", "TaskCreate", "TaskUpdate", "TaskList", "TaskGet":
		return ToolPresentation{
			Icon:   IconChecklist,
			Title:  todoToolTitle(name, in, lang),
			Detail: pretty(),
		}, true
	case "AskUserQuestion":
		return ToolPresentation{Icon: IconQuestion, Title: locales.M("chatToolAsk").In(lang), Detail: pretty()}, true
	case "ExitPlanMode":
		detail, ok := strPresent(in, "plan")
		if !ok {
			detail = pretty()
		}
		return ToolPresentation{Icon: IconChecklist, Title: locales.M("chatToolPlan").In(lang), Detail: detail}, true
	case "Skill":
		return ToolPresentation{
			Icon:   IconSparkle,
			Title:  locales.M("chatToolSkill", "name", firstNonEmpty(in, "skill", "command")).In(lang),
			Detail: pretty(),
		}, true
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
		return ToolPresentation{
			Icon:   IconSearch,
			Title:  locales.M("chatToolGrep", "pattern", firstLine(q, 40)).In(lang),
			Detail: pretty(),
		}, true
	case "find_by_name":
		p := firstNonEmpty(in, "Pattern", "pattern")
		if p == "" {
			p = baseName(strOf(in, "SearchDirectory"))
		}
		return ToolPresentation{
			Icon:   IconSearch,
			Title:  locales.M("chatToolGlob", "pattern", firstLine(p, 40)).In(lang),
			Detail: pretty(),
		}, true
	case "search_web":
		return presentWebSearchTool(firstNonEmpty(in, "query", "Query"), strOf(in, "domain"), lang), true
	case "read_url_content":
		url := firstNonEmpty(in, "Url", "url")
		return ToolPresentation{
			Icon:   IconGlobe,
			Title:  locales.M("chatToolWebFetch", "host", hostOf(url)).In(lang),
			Detail: url,
		}, true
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
		return ToolPresentation{Icon: IconQuestion, Title: locales.M("chatToolAsk").In(lang), Detail: pretty()}, true
	case "exit_plan_mode":
		detail, ok := strPresent(in, "plan")
		if !ok {
			detail = pretty()
		}
		return ToolPresentation{Icon: IconChecklist, Title: locales.M("chatToolPlan").In(lang), Detail: detail}, true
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
		return ToolPresentation{Icon: IconTimer, Title: locales.M("chatToolSchedule").In(lang), Detail: pretty()}, true
	case "send_message":
		detail := firstNonEmpty(in, "Message", "message")
		if detail == "" {
			detail = pretty()
		}
		return ToolPresentation{Icon: IconAgent, Title: locales.M("chatToolSendMessage").In(lang), Detail: detail}, true
	case "run_workflow":
		detail, ok := strPresent(in, "Description")
		if !ok {
			detail = pretty()
		}
		return ToolPresentation{Icon: IconSparkle, Title: locales.M("chatToolWorkflow").In(lang), Detail: detail}, true
	case "list_resources", "read_resource":
		detail := firstNonEmpty(in, "ServerName", "Uri")
		title := locales.M("chatToolMcpResource").In(lang)
		if detail != "" {
			title += " · " + detail
		}
		return ToolPresentation{Icon: IconPuzzle, Title: title, Detail: pretty()}, true
	case "call_mcp_tool":
		return presentCallMcpTool(in, pretty, lang), true
	}
	return ToolPresentation{}, false
}

func presentCallMcpTool(in map[string]any, pretty func() string, lang string) ToolPresentation {
	srv := strOf(in, "ServerName")
	tool := strOf(in, "ToolName")
	if srv == "phone" && tool != "" {
		inner := in
		if args, ok := in["Arguments"].(map[string]any); ok {
			inner = args
		}
		return presentPhoneTool(tool, inner, pretty, lang)
	}
	title := locales.M("chatToolGeneric").In(lang)
	switch {
	case srv != "" && tool != "":
		title = srv + " · " + tool
	case tool != "":
		title = tool
	case srv != "":
		title = srv
	}
	return ToolPresentation{Icon: IconPuzzle, Title: title, Detail: pretty()}
}

func presentCommandTool(summary, command, lang string) ToolPresentation {
	title := summary
	if strings.TrimSpace(title) == "" {
		title = firstLine(command, 80)
	}
	if title == "" {
		title = locales.M("chatToolRunCommand").In(lang)
	}
	return ToolPresentation{Icon: IconTerminal, Title: title, Detail: command}
}

func presentReadTool(path, lang string) ToolPresentation {
	return ToolPresentation{
		Icon:   IconFile,
		Title:  locales.M("chatToolRead", "name", baseName(path)).In(lang),
		Detail: path,
	}
}

func presentWriteTool(path, content, lang string) ToolPresentation {
	return ToolPresentation{
		Icon:   IconEdit,
		Title:  locales.M("chatToolWrite", "name", baseName(path)).In(lang),
		Detail: path + "\n\n" + content,
	}
}

func presentEditTool(path, oldText string, hasOld bool, newText, lang string) ToolPresentation {
	detail := path
	if hasOld {
		detail += "\n\n- " + oldText + "\n+ " + newText
	}
	return ToolPresentation{
		Icon:   IconEdit,
		Title:  locales.M("chatToolEdit", "name", baseName(path)).In(lang),
		Detail: detail,
	}
}

func presentWebSearchTool(query, domain, lang string) ToolPresentation {
	var parts []string
	if strings.TrimSpace(query) != "" {
		parts = append(parts, query)
	}
	if strings.TrimSpace(domain) != "" {
		parts = append(parts, domain)
	}
	return ToolPresentation{
		Icon:   IconGlobe,
		Title:  locales.M("chatToolWebSearch", "query", firstLine(query, 50)).In(lang),
		Detail: strings.Join(parts, "\n"),
	}
}

func presentSubagentTool(label, prompt string, pretty func() string, lang string) ToolPresentation {
	detail := prompt
	if detail == "" {
		detail = pretty()
	}
	return ToolPresentation{
		Icon:   IconAgent,
		Title:  locales.M("chatToolAgent", "task", firstLine(label, 50)).In(lang),
		Detail: detail,
	}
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
		return ToolPresentation{
			Icon:   IconChecklist,
			Title:  locales.M("chatToolUpdateSteps").In(lang),
			Detail: pretty(),
		}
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
	return ToolPresentation{
		Icon:   IconChecklist,
		Title:  locales.M("chatToolUpdateStepsCount", "count", len(steps)).In(lang),
		Detail: strings.Join(lines, "\n"),
	}
}

func presentManageTaskTool(action, taskID string, pretty func() string, lang string) ToolPresentation {
	var parts []string
	if strings.TrimSpace(action) != "" {
		parts = append(parts, action)
	}
	if strings.TrimSpace(taskID) != "" {
		parts = append(parts, taskID)
	}
	summary := strings.Join(parts, " ")
	title := locales.M("chatToolManageTask").In(lang)
	if summary != "" {
		title = locales.M("chatToolManageTaskAction", "action", summary).In(lang)
	}
	return ToolPresentation{Icon: IconTimer, Title: title, Detail: pretty()}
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
	title := locales.M("chatToolSwarm").In(lang)
	if summary != "" {
		title += " · " + summary
	}
	return ToolPresentation{Icon: IconAgent, Title: title, Detail: pretty()}
}

func presentPostMessageTool(in map[string]any, pretty func() string, lang string) ToolPresentation {
	channel := strings.TrimSpace(strOf(in, "channel"))
	text := firstNonEmpty(in, "text", "message", "Message")
	title := locales.M("chatToolPostMessage").In(lang)
	if channel != "" {
		title += " · #" + firstLine(channel, 30)
	} else if summary := firstLine(text, 40); summary != "" {
		title += " · " + summary
	}
	detail := text
	if detail != "" && channel != "" {
		detail = "#" + channel + "\n\n" + detail
	}
	if detail == "" {
		detail = pretty()
	}
	return ToolPresentation{Icon: IconAgent, Title: title, Detail: detail}
}

func presentReadBoardTool(in map[string]any, pretty func() string, lang string) ToolPresentation {
	title := locales.M("chatToolReadBoard").In(lang)
	if seq, ok := positiveIntArg(in, "since"); ok {
		title = locales.M("chatToolReadBoardSince", "seq", strconv.FormatInt(seq, 10)).In(lang)
	}
	if channel := strings.TrimSpace(strOf(in, "channel")); channel != "" {
		title += " · #" + firstLine(channel, 30)
	}
	return ToolPresentation{Icon: IconAgent, Title: title, Detail: pretty()}
}

func presentSwarmWaitTool(in map[string]any, pretty func() string, lang string) ToolPresentation {
	title := locales.M("chatToolSwarmWait").In(lang)
	if detail := firstLine(firstNonEmpty(in, "reason", "channel"), 40); detail != "" {
		title += " · " + detail
	}
	return ToolPresentation{Icon: IconTimer, Title: title, Detail: pretty()}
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

func todoToolTitle(name string, in map[string]any, lang string) string {
	id := firstNonBlank(in, "taskId", "task_id")
	switch name {
	case "TaskCreate":
		return locales.M("chatTodoCreate", "subject", firstNonBlank(in, "subject", "title")).In(lang)
	case "TaskUpdate":
		switch firstNonBlank(in, "status") {
		case "in_progress":
			return locales.M("chatTodoStart", "id", id).In(lang)
		case "completed":
			return locales.M("chatTodoComplete", "id", id).In(lang)
		case "deleted":
			return locales.M("chatTodoDelete", "id", id).In(lang)
		default:
			return locales.M("chatTodoUpdate", "id", id).In(lang)
		}
	case "TaskList":
		return locales.M("chatTodoListTool").In(lang)
	case "TaskGet":
		return locales.M("chatTodoGet", "id", id).In(lang)
	}
	if todos, ok := in["todos"].([]any); ok {
		return locales.M("chatTodoWriteCount", "count", len(todos)).In(lang)
	}
	return locales.M("chatTodoWrite").In(lang)
}

func presentMcpOrGenericTool(name string, in map[string]any, pretty func() string, lang string) ToolPresentation {
	if tool, ok := PhoneToolSuffix(name); ok {
		return presentPhoneTool(tool, in, pretty, lang)
	}
	if rest, ok := strings.CutPrefix(name, "mcp__"); ok {
		parts := strings.SplitN(rest, "__", 2)
		return ToolPresentation{Icon: IconPuzzle, Title: strings.Join(parts, " · "), Detail: pretty()}
	}
	if rest, ok := strings.CutPrefix(name, "mcp_"); ok {
		parts := strings.SplitN(rest, "_", 2)
		return ToolPresentation{Icon: IconPuzzle, Title: strings.Join(parts, " · "), Detail: pretty()}
	}
	title := name
	if strings.TrimSpace(title) == "" {
		title = locales.M("chatToolGeneric").In(lang)
	}
	return ToolPresentation{Icon: IconWrench, Title: title, Detail: pretty()}
}

func presentPhoneTool(tool string, in map[string]any, pretty func() string, lang string) ToolPresentation {
	icon := phoneToolIcon(tool, in)
	title := locales.M("chatToolPhone", "tool", tool).In(lang)
	detail := pretty()
	if tool == "shell" {
		title = locales.M("chatToolPhoneShell").In(lang)
		detail = strOf(in, "command")
	}
	return ToolPresentation{
		Icon:      icon,
		Title:     title,
		Detail:    detail,
		PhoneTool: tool,
	}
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
