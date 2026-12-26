package transcript

import (
	"cmp"
	"encoding/json"
	"math"
	"regexp"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/dzshzx/Zeta/helper/harnessdef"
	"github.com/dzshzx/Zeta/helper/internal/fsutil"
	"github.com/dzshzx/Zeta/helper/locales"
	"github.com/dzshzx/Zeta/helper/sessionproto"
)

// BrowserTool 是手机浏览器工具去掉前缀后的名字（mcp__zeta-phone-use__browser）。
const BrowserTool = "browser"

// ToolIcon 是工具卡片的图标类别标识，各端按它映射到本平台图标。
type ToolIcon string

const (
	IconTerminal  ToolIcon = "terminal"
	IconFile      ToolIcon = "file"
	IconFolder    ToolIcon = "folder"
	IconImage     ToolIcon = "image"
	IconVideo     ToolIcon = "video"
	IconAudio     ToolIcon = "audio"
	IconCode      ToolIcon = "code"
	IconSheet     ToolIcon = "sheet"
	IconSlide     ToolIcon = "slide"
	IconPdf       ToolIcon = "pdf"
	IconArchive   ToolIcon = "archive"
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
	IconSettings  ToolIcon = "settings"
	IconInfo      ToolIcon = "info"
	IconClipboard ToolIcon = "clipboard"
	IconDelete    ToolIcon = "delete"
	IconWrench    ToolIcon = "wrench"
)

// ToolAct 是工具步骤在时间轴上的大类，相邻的同类步骤合并成一行（合并规则见 hub/chat/items 的 Timeline）。
type ToolAct string

const (
	ActRead    ToolAct = "read"    // 读文件
	ActSearch  ToolAct = "search"  // 搜内容、找文件
	ActRun     ToolAct = "run"     // 在主机上运行命令
	ActEdit    ToolAct = "edit"    // 改文件
	ActWeb     ToolAct = "web"     // 搜网页、打开网页
	ActScreen  ToolAct = "screen"  // 看手机屏幕
	ActPhone   ToolAct = "phone"   // 操作手机
	ActBrowser ToolAct = "browser" // 操作手机上的内置浏览器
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
	// Act 是这一步属于哪类操作（ToolAct），时间轴按它把相邻的同类步骤并成一行；不参与合并的工具为空。
	Act ToolAct `json:"act,omitempty"`
	// Hint 是标题后面的一小段灰字：命令有说明时是命令本身（标题是说明），别的不填，文件路径各端从 Path 取。
	Hint string `json:"hint,omitempty"`
	// Outcome 是结果的一句话（outcome.go）：命令输出的最后一行、失败的原因。精简推送去掉结果原文后仍带着它；没什么可说的不填。
	Outcome string `json:"outcome,omitempty"`
	// Path 是读写文件工具操作的文件路径（Read、Write、Edit、MultiEdit 等），别的不填；客户端据此提供复制路径。
	Path string `json:"path,omitempty"`
	// HasDetail 指示该工具调用是否存在可展开的详情正文（由核心与 Detail 生成规则同口径计算），供精简推送后客户端判断是否可展开。
	HasDetail bool `json:"has_detail,omitempty"`
	// ResultInDetail 表示详情包含最终结果，加载成功后替换预览。
	ResultInDetail bool `json:"result_in_detail,omitempty"`
	// DetailVer 是精简推送下工具详情与延迟 Diff 内容的版本指纹，用于区分同步骤同状态的中间更新与终稿。
	DetailVer string `json:"detail_ver,omitempty"`
	// Swarm：这一步给协同工作板加了成员，客户端在对话里第一次出现的地方留一行记录，点了打开工作板。
	Swarm bool `json:"swarm,omitempty"`
	// LiveOutput 指示这一步此刻可通过 conv.task_output 旁路实时查看尾日志（运行中的主机命令或关联仍在跑的可读后台任务），
	// 由核心统一定好并随状态变化更新，两端直接据此订阅与退订，不再按图标或后台任务列表猜测。
	LiveOutput bool `json:"live_output,omitempty"`
	// ExitCode 是命令非零退出时的退出码；成功、运行中或非命令步骤为 nil。
	ExitCode *int `json:"exit_code,omitempty"`
	// FileActivity 是 5 类只读文件工具（read/grep/glob/list_directory/stat）的轻量计数元数据（<120B）。
	FileActivity *FileActivity `json:"file_activity,omitempty"`
	// GuiNeedsUser 指示 run_gui_task 终态为 needs_user，供精简推送剥离 Result 后客户端仍可展示续跑提示。
	GuiNeedsUser bool `json:"gui_needs_user,omitempty"`
	// GuiStandbyID 与 GuiStandbyName 是 run_gui_task 失败摘要中的备用视觉模型端点，供精简推送剥离 Result 后客户端渲染切换重试按钮。
	GuiStandbyID   string `json:"gui_standby_id,omitempty"`
	GuiStandbyName string `json:"gui_standby_name,omitempty"`
}

// TitleIn 是标题在语言 lang 里怎么说：标题是原文时没有种类码，取字规则见 `locales.Msg.InOr`。
func (l Look) TitleIn(lang string) string {
	return locales.Msg{Key: l.TitleCode, Args: l.TitleArgs}.InOr(lang, l.Title)
}

// ToolPresentation 是一次工具调用在聊天列表里展示所需的全部：样子（Look）和展开后的详情。
// 详情可能是整份参数或整个文件（Write），不随推送下发，客户端要看时另取（docs/core.md）。
type ToolPresentation struct {
	Look
	Detail string `json:"detail,omitempty"`
}

// StepDetail 返回文件路径栏之外的内容。权限确认没有路径栏，仍使用完整 Detail。
func (p ToolPresentation) StepDetail(name string) string {
	if p.Path != "" {
		t, _ := harnessdef.ToolNamed(name)
		switch t.Kind {
		case harnessdef.ToolRead, harnessdef.ToolListDir:
			return ""
		case harnessdef.ToolImageGen:
			return strings.TrimSpace(strings.TrimSuffix(p.Detail, p.Path))
		}
	}
	return p.Detail
}

// isPeerMCPServer 识别跨对话互通 MCP 服务器名（含 Codex 转写后的下划线形式）。
func isPeerMCPServer(name string) bool {
	return name == "zeta-peers" || name == "zeta_peers"
}

// PeerToolSuffix 识别跨对话互通 MCP 工具名，命中时返回去掉前缀后的短工具名。
func PeerToolSuffix(name string) (string, bool) {
	return mcpToolSuffix(name, "mcp__zeta-peers__", "mcp__zeta_peers__")
}

// isPhoneMCPServer 识别手机工具 MCP 服务器名：当前名 zeta-phone-use、Codex 转写后的 zeta_phone_use 与旧历史 phone。
func isPhoneMCPServer(srv string) bool {
	switch srv {
	case "zeta-phone-use", "zeta_phone_use", "phone":
		return true
	}
	return false
}

// PhoneToolSuffix 识别手机工具名（mcp__zeta-phone-use__<工具>、mcp__zeta_phone_use__<工具> 与旧历史 mcp__phone__<工具>），
// 返回去掉前缀后的工具名。Antigravity 的 MCP 工具名是 mcp_<服务器>_<工具>，只凭名字分不出服务器名在哪结束（服务器 phone_x 的工具 y
// 和手机工具 x_y 同名），所以不认这种写法；Antigravity 的工具名由 helper/agystore 按配的服务器名规范成 mcp__<服务器>__<工具> 后才到这里。
func PhoneToolSuffix(name string) (string, bool) {
	return mcpToolSuffix(name, "mcp__zeta-phone-use__", "mcp__zeta_phone_use__", "mcp__phone__")
}

func mcpToolSuffix(name string, prefixes ...string) (string, bool) {
	for _, prefix := range prefixes {
		if rest, ok := strings.CutPrefix(name, prefix); ok && rest != "" {
			return rest, true
		}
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

// IsCommandTool 报告工具名是否属于主机命令工具（Bash、exec_command、run_command 等），排除手机工具 shell。
func IsCommandTool(name string) bool {
	t, ok := harnessdef.ToolNamed(name)
	return ok && t.Kind == harnessdef.ToolCommand
}

// SetStepLiveHint 更新工作组内工具步骤的实时进度提示与 LiveOutput 标志；值变化时递增版本号并返回 true。
func (it *Item) SetStepLiveHint(s *Step, hint string, live bool) bool {
	if it == nil || s == nil || s.Kind != StepTool {
		return false
	}
	if s.Look.Hint == hint && s.Look.LiveOutput == live {
		return false
	}
	s.Look.Hint = hint
	s.Look.LiveOutput = live
	touchStep(it, s)
	return true
}

func (s *Step) derive() {
	if s.Kind != StepTool {
		return
	}
	s.hideTypedSecret()
	live := s.Look.LiveOutput
	in := parseInputObject(s.Input)
	s.Look = PresentLookMap(s.Name, in, "")
	s.Look.LiveOutput = live
	s.deriveResultWith(in)
}

func (s *Step) deriveResult() {
	if s.Kind != StepTool {
		return
	}
	if s.hideTypedSecret() {
		s.derive()
		return
	}
	if s.Status == ToolFailed && len(s.Images) == 0 {
		s.Diff = nil
		s.FileActivityPreview = nil
		s.Outcome, s.ExitCode = s.outcomeAndExitCode()
		s.deriveRunGUITaskLook()
		if toolMayHaveFileActivity(s.Name) {
			s.FileActivity = deriveFileActivity(s, parseInputObject(s.Input))
		} else {
			s.FileActivity = nil
		}
		return
	}
	s.deriveResultWith(parseInputObject(s.Input))
}

func (s *Step) deriveResultWith(in map[string]any) {
	s.Diff = nil
	s.Outcome, s.ExitCode = s.outcomeAndExitCode()
	s.deriveRunGUITaskLook()
	s.FileActivity = deriveFileActivity(s, in)
	s.FileActivityPreview = deriveFileActivityPreview(s)
	if s.Status != ToolFailed {
		s.Diff = diffOf(s.Name, in, s.Patch, s.Clipped)
	}
	if len(s.Images) == 0 {
		return
	}
	path := ""
	if t, ok := harnessdef.ToolNamed(s.Name); ok && t.Image {
		path = firstNonEmpty(in, t.Path...)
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

// PresentLook 按语言 lang 只计算一次工具调用的图标类别与标题，不构造展开细节。
func PresentLook(name string, input json.RawMessage, lang string) Look {
	return PresentLookMap(name, parseInputObject(input), lang)
}

// PresentLookMap 同 PresentLook，直接接收已解码的参数对象，避免重复反序列化与无用的详情拼接。
func PresentLookMap(name string, input map[string]any, lang string) Look {
	return presentToolMap(name, input, lang, false).Look
}

// PresentToolMap 同 PresentTool，直接接收已解码的参数对象，避免重复反序列化。
// 工具调用名按两种工具的表认（harnessdef.ToolNamed），按类别画；表里没有的按 MCP 工具或通用工具画。
func PresentToolMap(name string, input map[string]any, lang string) ToolPresentation {
	return presentToolMap(name, input, lang, true)
}

func presentToolMap(name string, input map[string]any, lang string, needDetail bool) ToolPresentation {
	var (
		formatted      string
		formattedDone  bool
		prettyHasInput bool
	)
	pretty := func() string {
		if !needDetail {
			if len(input) > 0 {
				prettyHasInput = true
			}
			return ""
		}
		if !formattedDone {
			formattedDone = true
			if len(input) > 0 {
				formatted = fsutil.IndentJSON(input)
			}
		}
		return formatted
	}
	var out ToolPresentation
	if t, known := harnessdef.ToolNamed(name); known {
		out = presentKnown(t, input, pretty, lang, needDetail)
		if out.Act == "" {
			out.Act = knownAct(t.Kind)
		}
	} else {
		out = presentMcpOrGenericTool(name, input, pretty, lang, needDetail)
	}
	out.HasDetail = out.HasDetail || prettyHasInput || strings.TrimSpace(out.Detail) != ""
	return out
}

func lookMsgDetail(icon ToolIcon, m locales.Msg, detail string, hasDetail bool, lang string) ToolPresentation {
	p := lookMsg(icon, m, detail, lang)
	p.HasDetail = hasDetail
	return p
}

func lookFileMsgDetail(icon ToolIcon, m locales.Msg, path, detail string, hasDetail bool, lang string) ToolPresentation {
	p := lookFileMsg(icon, m, path, detail, lang)
	p.HasDetail = hasDetail
	return p
}

func lookMsg(icon ToolIcon, m locales.Msg, detail, lang string) ToolPresentation {
	return ToolPresentation{Look: Look{Icon: icon, Title: m.In(lang), TitleCode: m.Key, TitleArgs: m.Args}, Detail: detail}
}

func lookFileMsg(icon ToolIcon, m locales.Msg, path, detail, lang string) ToolPresentation {
	p := lookMsg(icon, m, detail, lang)
	p.Path = path
	return p
}

func lookText(icon ToolIcon, title, detail string) ToolPresentation {
	return ToolPresentation{Look: Look{Icon: icon, Title: title}, Detail: detail}
}

func withDetail(m locales.Msg, detail string) locales.Msg {
	if detail == "" {
		return m
	}
	return locales.M("chatToolTitleWith", "title", m, "detail", detail)
}

func presentKnown(t harnessdef.Tool, in map[string]any, pretty func() string, lang string, needDetail bool) ToolPresentation {
	path, text := firstNonEmpty(in, t.Path...), firstNonEmpty(in, t.Text...)
	switch t.Kind {
	case harnessdef.ToolRead:
		return lookFileMsg(FileIcon(path), locales.M("chatToolRead", "name", baseName(path)), path, path, lang)
	case harnessdef.ToolListDir:
		return lookFileMsg(IconFolder, listDirTitle(path), path, path, lang)
	case harnessdef.ToolWrite:
		detail, hasDetail := writeDetail(path, in, t.Content, needDetail)
		return lookFileMsgDetail(IconEdit, locales.M("chatToolWrite", "name", baseName(path)), path, detail, hasDetail, lang)
	case harnessdef.ToolEdit, harnessdef.ToolMultiEdit:
		detail, hasDetail := editDetail(path, in, t.Edits, t.Chunks, needDetail)
		return lookFileMsgDetail(IconEdit, locales.M("chatToolEdit", "name", baseName(path)), path, detail, hasDetail, lang)
	case harnessdef.ToolDelete:
		detail, hasDetail := writeDetail(path, in, t.Content, needDetail)
		return lookFileMsgDetail(IconEdit, locales.M("chatToolDelete", "name", baseName(path)), path, detail, hasDetail, lang)
	case harnessdef.ToolMove:
		from := firstNonEmpty(in, t.Extra...)
		to := baseName(path)
		if to == baseName(from) {
			to = path
		}
		return lookFileMsg(IconEdit, locales.M("chatToolMove", "from", baseName(from), "to", to), path, from+"\n→ "+path, lang)
	case harnessdef.ToolReview:
		return lookMsg(IconSearch, withDetail(locales.M("chatToolReview"), firstLine(text, 80)), text, lang)
	case harnessdef.ToolImageGen:
		return lookFileMsg(FileIcon(cmp.Or(path, "image.png")), withDetail(locales.M("chatToolImageGen"), firstLine(text, 40)), path,
			strings.TrimSpace(text+"\n"+path), lang)
	case harnessdef.ToolCommand:
		return presentCommandTool(in, t.Label, text, lang)
	case harnessdef.ToolGrep, harnessdef.ToolLookup:
		return lookMsg(IconSearch, locales.M("chatToolGrep", "pattern", firstLine(text, 40)), pretty(), lang)
	case harnessdef.ToolGlob:
		return lookMsg(IconSearch, locales.M("chatToolGlob", "pattern", firstLine(cmp.Or(text, baseName(path)), 40)), pretty(), lang)
	case harnessdef.ToolWebSearch:
		return presentWebSearchTool(text, firstNonEmpty(in, t.Extra...), lang)
	case harnessdef.ToolWebFetch:
		detail, hasDetail := webFetchDetail(text, in, t.Extra, needDetail)
		return lookMsgDetail(IconGlobe, locales.M("chatToolWebFetch", "host", hostOf(text)), detail, hasDetail, lang)
	case harnessdef.ToolSubagent:
		return presentSubagentTool(firstNonEmpty(in, t.Label...), text, pretty, lang)
	case harnessdef.ToolManageSubagent:
		return presentSubagentTool(cmp.Or(firstNonEmpty(in, t.Label...), t.Name), text, pretty, lang)
	case harnessdef.ToolTodos, harnessdef.ToolTaskCreate, harnessdef.ToolTaskUpdate, harnessdef.ToolTaskList, harnessdef.ToolTaskGet:
		return lookMsg(IconChecklist, todoToolTitle(t.Kind, in), pretty(), lang)
	case harnessdef.ToolAsk:
		return lookMsg(IconQuestion, locales.M("chatToolAsk"), pretty(), lang)
	case harnessdef.ToolPlan:
		return lookMsg(IconChecklist, locales.M("chatToolPlan"), textOr(text, pretty), lang)
	case harnessdef.ToolSkill:
		return lookMsg(IconSparkle, locales.M("chatToolSkill", "name", firstLine(text, 80)), pretty(), lang)
	case harnessdef.ToolSteps:
		return presentUpdateStepsTool(in, pretty, lang, needDetail)
	case harnessdef.ToolManageTask:
		return presentManageTaskTool(firstNonEmpty(in, t.Label...), text, pretty, lang)
	case harnessdef.ToolSwarm:
		return presentSwarmTool(in, pretty, lang)
	case harnessdef.ToolPostMessage:
		return presentPostMessageTool(in, pretty, lang, needDetail)
	case harnessdef.ToolReadBoard:
		return presentReadBoardTool(in, pretty, lang)
	case harnessdef.ToolSwarmWait:
		return presentSwarmWaitTool(in, pretty, lang)
	case harnessdef.ToolSchedule:
		return lookMsg(IconTimer, locales.M("chatToolSchedule"), pretty(), lang)
	case harnessdef.ToolSendMessage:
		return lookMsg(IconAgent, locales.M("chatToolSendMessage"), textOr(text, pretty), lang)
	case harnessdef.ToolWorkflow:
		return lookMsg(IconSparkle, locales.M("chatToolWorkflow"), textOr(text, pretty), lang)
	case harnessdef.ToolMcpResource:
		return lookMsg(IconPuzzle, withDetail(locales.M("chatToolMcpResource"), firstLine(firstNonEmpty(in, t.Label...), 80)), pretty(), lang)
	case harnessdef.ToolCallMcp:
		return presentCallMcpTool(in, pretty, lang)
	}
	return presentMcpOrGenericTool(t.Name, in, pretty, lang, needDetail)
}

func writeDetail(path string, in map[string]any, contentKeys []string, needDetail bool) (string, bool) {
	content, _ := firstStrPresent(in, contentKeys...)
	if !needDetail {
		return "", strings.TrimSpace(path) != "" || strings.TrimSpace(content) != ""
	}
	return path + "\n\n" + content, false
}

func editDetail(path string, in map[string]any, edits [][2]string, chunkKeys []string, needDetail bool) (string, bool) {
	if oldText, newText, ok := editPair(in, edits); ok {
		if !needDetail {
			return "", true
		}
		return path + "\n\n- " + oldText + "\n+ " + newText, false
	}
	var chunks []any
	for _, key := range chunkKeys {
		if chunks, _ = in[key].([]any); len(chunks) > 0 {
			break
		}
	}
	if len(chunks) > 0 {
		if !needDetail {
			return "", true
		}
		var parts []string
		for _, elem := range chunks {
			m, ok := elem.(map[string]any)
			if !ok {
				continue
			}
			if oldText, newText, ok := editPair(m, edits); ok {
				parts = append(parts, "- "+oldText+"\n+ "+newText)
			}
		}
		if len(parts) > 0 {
			return path + "\n\n" + strings.Join(parts, "\n\n"), false
		}
	}
	if !needDetail {
		return "", strings.TrimSpace(path) != ""
	}
	return path, false
}

func webFetchDetail(text string, in map[string]any, extraKeys []string, needDetail bool) (string, bool) {
	extra := ""
	if len(extraKeys) > 0 {
		extra = firstNonEmpty(in, extraKeys...)
	}
	if !needDetail {
		return "", strings.TrimSpace(text) != "" || strings.TrimSpace(extra) != ""
	}
	if len(extraKeys) > 0 {
		return text + "\n\n" + extra, false
	}
	return text, false
}

func textOr(text string, pretty func() string) string {
	if text != "" {
		return text
	}
	return pretty()
}

func presentCallMcpTool(in map[string]any, pretty func() string, lang string) ToolPresentation {
	srv := strOf(in, "ServerName")
	tool := strOf(in, "ToolName")
	if isPhoneMCPServer(srv) && tool != "" {
		return presentPhoneTool(tool, in, pretty, lang)
	}
	if isPeerMCPServer(srv) && tool != "" {
		return presentPeerTool(tool, in, pretty, lang)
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

var leadingCd = regexp.MustCompile(`^\s*cd\s+(?:'[^']*'|"[^"]*"|[^\s;&|<>()'"]+)\s*(?:&&|;|\n)\s*`)

func listDirTitle(path string) locales.Msg {
	if name := baseName(path); name != "" {
		return locales.M("chatToolListDir", "name", name)
	}
	return locales.M("chatToolListDirEmpty")
}

func presentCommandTool(in map[string]any, labelKeys []string, command, lang string) ToolPresentation {
	if kind, arg, ok := commandFileAction(in, labelKeys); ok {
		switch kind {
		case FileActivityRead:
			p := lookFileMsg(FileIcon(arg), locales.M("chatToolRead", "name", baseName(arg)), arg, command, lang)
			p.Act = ActRead
			return p
		case FileActivityGrep:
			p := lookMsg(IconSearch, locales.M("chatToolGrep", "pattern", firstLine(arg, 40)), command, lang)
			p.Act = ActSearch
			return p
		case FileActivityListDir:
			p := lookFileMsg(IconFolder, listDirTitle(arg), arg, command, lang)
			p.Act = ActSearch
			return p
		}
	}
	line := firstCommandLine(command, 80)
	title := firstNonEmpty(in, labelKeys...)
	if strings.ContainsAny(title, "\r\n") || (len(title) > 80 && utf8.RuneCountInString(title) > 80) {
		title = firstLine(title, 80)
	}
	if strings.TrimSpace(title) == "" {
		title = line
	}
	if title == "" {
		return lookMsg(IconTerminal, locales.M("chatToolRunCommand"), command, lang)
	}
	p := lookText(IconTerminal, title, command)
	if !strings.Contains(title, line) {
		p.Hint = line
	}
	return p
}

// firstCommandLine 提取折叠态命令行首句：跳过前导空行、# 注释行与前导 cd 目录切换，全部为注释时回退 firstLine。
func firstCommandLine(command string, maxRunes int) string {
	rest := skipCommentLines(command)
	if m := leadingCd.FindString(rest); m != "" {
		rest = skipCommentLines(rest[len(m):])
	}
	if line := firstLine(rest, maxRunes); line != "" {
		return line
	}
	return firstLine(command, maxRunes)
}

func skipCommentLines(s string) string {
	for s != "" {
		nl := strings.IndexByte(s, '\n')
		line := s
		if nl >= 0 {
			line = s[:nl]
		}
		trimmed := strings.TrimSpace(line)
		if trimmed != "" && !strings.HasPrefix(trimmed, "#") {
			return s
		}
		if nl < 0 {
			return ""
		}
		s = s[nl+1:]
	}
	return ""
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

func presentUpdateStepsTool(in map[string]any, pretty func() string, lang string, needDetail bool) ToolPresentation {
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
	title := locales.M("chatToolUpdateStepsCount", "count", len(steps))
	if !needDetail {
		return lookMsgDetail(IconChecklist, title, "", true, lang)
	}
	lines := make([]string, len(steps))
	for i, step := range steps {
		mark := "[ ]"
		switch strings.ToLower(strings.TrimSpace(strOf(step, "status"))) {
		case "done", "completed":
			mark = "[x]"
		case "in_progress", "in-progress", "inprogress":
			mark = "[~]"
		case "skipped", "cancelled", "canceled":
			mark = "[-]"
		case "failed":
			mark = "[!]"
		}
		lines[i] = mark + " " + cmp.Or(strOf(step, "title"), strOf(step, "content"))
	}
	return lookMsg(IconChecklist, title, strings.Join(lines, "\n"), lang)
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
	if summary := firstLine(strings.Join(parts, " "), 80); summary != "" {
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
	look := lookMsg(IconAgent, withDetail(locales.M("chatToolSwarm"), summary), pretty(), lang)
	look.Swarm = strOf(in, "action") == "add"
	return look
}

func presentPostMessageTool(in map[string]any, pretty func() string, lang string, needDetail bool) ToolPresentation {
	channel := strings.TrimSpace(strOf(in, "channel"))
	text := firstNonEmpty(in, "text", "message", "Message")
	suffix := firstLine(text, 40)
	if channel != "" {
		suffix = "#" + firstLine(channel, 30)
	}
	if !needDetail {
		if text == "" {
			pretty()
		}
		return lookMsgDetail(IconAgent, withDetail(locales.M("chatToolPostMessage"), suffix), "", text != "" && (channel != "" || strings.TrimSpace(text) != ""), lang)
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
	n, ok := intArg(m, key)
	return n, ok && n > 0
}

func intArg(m map[string]any, key string) (int64, bool) {
	if m == nil {
		return 0, false
	}
	v, ok := m[key]
	if !ok || v == nil {
		return 0, false
	}
	switch x := v.(type) {
	case float64:
		if math.IsNaN(x) || math.IsInf(x, 0) || math.Trunc(x) != x || x < -0x1p63 || x >= 0x1p63 {
			return 0, false
		}
		return int64(x), true
	case int:
		return int64(x), true
	case int64:
		return x, true
	case json.Number:
		n, err := x.Int64()
		return n, err == nil
	case string:
		n, err := strconv.ParseInt(strings.TrimSpace(x), 10, 64)
		return n, err == nil
	default:
		return 0, false
	}
}

func todoToolTitle(kind harnessdef.ToolKind, in map[string]any) locales.Msg {
	id := firstNonBlank(in, "taskId", "task_id")
	switch kind {
	case harnessdef.ToolTaskCreate:
		return locales.M("chatTodoCreate", "subject", firstLine(firstNonBlank(in, "subject", "title"), 80))
	case harnessdef.ToolTaskUpdate:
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
	case harnessdef.ToolTaskList:
		return locales.M("chatTodoListTool")
	case harnessdef.ToolTaskGet:
		return locales.M("chatTodoGet", "id", id)
	}
	if todos, ok := in["todos"].([]any); ok {
		return locales.M("chatTodoWriteCount", "count", len(todos))
	}
	return locales.M("chatTodoWrite")
}

func presentMcpOrGenericTool(name string, in map[string]any, pretty func() string, lang string, needDetail bool) ToolPresentation {
	if tool, ok := PhoneToolSuffix(name); ok {
		return presentPhoneTool(tool, in, pretty, lang)
	}
	if tool, ok := PeerToolSuffix(name); ok {
		return presentPeerTool(tool, in, pretty, lang)
	}
	if label, ok := sessionproto.McpToolLabel(name); ok {
		return lookText(IconPuzzle, label, pretty())
	}
	// Antigravity 的写法 mcp_<服务器>_<工具>：分得出服务器的已由 helper/agystore 规范成 mcp__ 写法，到这里的分不出，整段作标题
	if rest, ok := strings.CutPrefix(name, "mcp_"); ok {
		return lookText(IconPuzzle, rest, pretty())
	}
	detail := genericFallbackDetail(in, pretty, needDetail)
	if strings.TrimSpace(name) == "" {
		return lookMsg(IconWrench, locales.M("chatToolGeneric"), detail, lang)
	}
	return lookText(IconWrench, name, detail)
}

// genericFallbackDetail 格式化未特化的通用工具参数：顶层存在非空 command 字符串时提炼为 "$ <cmd>" 置顶展示，
// 其余字段（若有）仍以 fsutil.IndentJSON 跟在下方，避免危险命令埋在 JSON 花括号中；MCP 工具保留原始 JSON。
func genericFallbackDetail(in map[string]any, pretty func() string, needDetail bool) string {
	if !needDetail {
		return pretty()
	}
	cmd := strings.TrimSpace(strOf(in, "command"))
	if cmd == "" {
		return pretty()
	}
	if len(in) == 1 {
		return "$ " + cmd
	}
	rest := make(map[string]any, len(in)-1)
	for k, v := range in {
		if k == "command" {
			continue
		}
		rest[k] = v
	}
	if extra := fsutil.IndentJSON(rest); extra != "" {
		return "$ " + cmd + "\n\n" + extra
	}
	return "$ " + cmd
}

func presentPeerTool(tool string, in map[string]any, pretty func() string, lang string) ToolPresentation {
	args, _ := phoneToolArgs(in)
	target := sessionproto.ShortConversationID(strOf(args, "target_session_id"))
	switch tool {
	case "list_conversations":
		return lookMsg(IconAgent, locales.M("toolPeerList"), pretty(), lang)
	case "send_to_conversation":
		detail := strOf(args, "message")
		if detail == "" {
			detail = pretty()
		}
		return lookMsg(IconAgent, locales.M("toolPeerSend", "target", target), detail, lang)
	default:
		return lookText(IconAgent, "zeta-peers · "+tool, pretty())
	}
}

func phoneToolArgs(in map[string]any) (args, nested map[string]any) {
	if a, ok := in["Arguments"].(map[string]any); ok && strOf(in, "ToolName") != "" {
		return a, a
	}
	return in, nil
}

// presentPhoneTool 是手机工具 tool 的展示。in 是这次调用的整份参数：Antigravity 经 call_mcp_tool 调的（名字是 call_mcp_tool，
// 或已规范成 mcp__phone__<工具>）手机工具自己的参数在 Arguments 里，记进 PhoneArgs。
func presentPhoneTool(tool string, in map[string]any, pretty func() string, lang string) ToolPresentation {
	args, nested := phoneToolArgs(in)
	title := phoneToolTitle(tool, args)
	var detail string
	if tool == "shell" {
		detail = strOf(args, "command")
	} else {
		detail = pretty()
	}
	p := lookMsg(phoneToolIcon(tool, args), title, detail, lang)
	p.PhoneTool, p.PhoneArgs, p.Act = tool, nested, phoneAct(tool)
	return p
}

func phoneToolTitle(tool string, args map[string]any) locales.Msg {
	switch tool {
	case "shell":
		return locales.M("chatToolPhoneShell")
	case "release_gui":
		return locales.M("chatToolPhoneReleaseGui")
	case "run_gui_task":
		return withDetail(locales.M("chatToolPhoneRunGuiTask"), firstLine(strOf(args, "task"), 40))
	case "screen":
		return locales.M("chatToolPhoneScreen")
	case "tap":
		return locales.M("chatToolPhoneTap")
	case "long_press":
		return locales.M("chatToolPhoneLongPress")
	case "swipe":
		return locales.M("chatToolPhoneSwipe")
	case "scroll":
		return locales.M("chatToolPhoneScroll")
	case "type_text":
		return locales.M("chatToolPhoneTypeText")
	case "press_key":
		return locales.M("chatToolPhonePressKey")
	case "wait":
		return locales.M("chatToolPhoneWait")
	case "open_app":
		return locales.M("chatToolPhoneOpenApp")
	case "show_to_user":
		return locales.M("chatToolPhoneShowToUser")
	case "screen_record":
		return locales.M("chatToolPhoneScreenRecord")
	case BrowserTool:
		return locales.M("chatToolPhoneBrowser")
	case "clipboard":
		return locales.M("chatToolPhoneClipboard")
	case "find_apps":
		return locales.M("chatToolPhoneFindApps")
	case "device_state":
		return locales.M("chatToolPhoneDeviceState")
	case "media":
		return locales.M("chatToolPhoneMedia")
	case "clock":
		return locales.M("chatToolPhoneClock")
	case "system_setting":
		return locales.M("chatToolPhoneSystemSetting")
	case "app_control":
		return locales.M("chatToolPhoneAppControl")
	case "device_info":
		return locales.M("chatToolPhoneDeviceInfo")
	case "logcat":
		return locales.M("chatToolPhoneLogcat")
	case "app_tools":
		return locales.M("chatToolPhoneAppTools")
	case "app_tool":
		return locales.M("chatToolPhoneAppTool")
	case "edit_note":
		return locales.M("chatToolPhoneEditNote")
	case "search_personal":
		return locales.M("chatToolPhoneSearchPersonal")
	case "view_media":
		return locales.M("chatToolPhoneViewMedia")
	case "edit_calendar":
		return locales.M("chatToolPhoneEditCalendar")
	case "create_scheduled_task":
		return locales.M("chatToolPhoneCreateSchedule")
	case "list_scheduled_tasks":
		return locales.M("chatToolPhoneListSchedules")
	case "update_scheduled_task":
		return locales.M("chatToolPhoneUpdateSchedule")
	case "delete_scheduled_task":
		return locales.M("chatToolPhoneDeleteSchedule")
	case "run_scheduled_task":
		return locales.M("chatToolPhoneRunSchedule")
	case "report_scheduled_run":
		return locales.M("chatToolPhoneReportSchedule")
	}
	return locales.M("chatToolPhone", "tool", tool)
}

func knownAct(kind harnessdef.ToolKind) ToolAct {
	switch kind {
	case harnessdef.ToolRead:
		return ActRead
	case harnessdef.ToolGrep, harnessdef.ToolGlob, harnessdef.ToolListDir, harnessdef.ToolLookup:
		return ActSearch
	case harnessdef.ToolCommand:
		return ActRun
	case harnessdef.ToolWrite, harnessdef.ToolEdit, harnessdef.ToolMultiEdit, harnessdef.ToolDelete, harnessdef.ToolMove:
		return ActEdit
	case harnessdef.ToolWebSearch, harnessdef.ToolWebFetch:
		return ActWeb
	}
	return ""
}

func phoneAct(tool string) ToolAct {
	switch tool {
	case "run_gui_task":
		return ""
	case "screen", "wait":
		return ActScreen
	case BrowserTool:
		return ActBrowser
	}
	return ActPhone
}

func phoneToolIcon(tool string, in map[string]any) ToolIcon {
	switch tool {
	case "run_gui_task":
		return IconSparkle
	case "shell":
		return IconTerminal
	case "tap", "long_press", "press_key":
		return IconTap
	case "swipe", "scroll":
		return IconSwipe
	case "type_text", "edit_note":
		return IconEdit
	case "wait", "clock", "create_scheduled_task", "update_scheduled_task", "run_scheduled_task":
		return IconTimer
	case "open_app":
		if _, hasURI := strPresent(in, "uri"); hasURI {
			return IconLink
		}
		return IconPhone
	case "screen_record":
		return IconVideo
	case BrowserTool:
		return IconGlobe
	case "clipboard":
		return IconClipboard
	case "find_apps", "search_personal":
		return IconSearch
	case "device_state", "system_setting", "app_control":
		return IconSettings
	case "media":
		return IconAudio
	case "device_info":
		return IconInfo
	case "logcat":
		return IconCode
	case "app_tools", "app_tool":
		return IconPuzzle
	case "view_media":
		return IconImage
	case "edit_calendar", "list_scheduled_tasks", "report_scheduled_run":
		return IconChecklist
	case "delete_scheduled_task":
		return IconDelete
	}
	return IconPhone
}

func parseInputObject(raw json.RawMessage) map[string]any {
	if len(raw) == 0 {
		return nil
	}
	m, ok := fsutil.ParseObject(raw)
	if !ok {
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
