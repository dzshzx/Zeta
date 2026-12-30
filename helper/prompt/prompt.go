// Package prompt 处理桥接发来的交互确认请求（权限审批、动态多选项审批、提问、结构化 JSON-Schema 征询
// 以及 Zeta 跨对话权限对等扣留），并构造回传给中性总线（helper/bridgeproto）的应答。
package prompt

import (
	"bytes"
	"cmp"
	"encoding/json"
	"maps"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/dzshzx/Zeta/helper/bridgeproto"
	"github.com/dzshzx/Zeta/helper/locales"
	"github.com/dzshzx/Zeta/helper/transcript"
)

// Kind 是请求的种类。
type Kind string

const (
	KindPermission  Kind = "permission"  // can_use_tool：工具确认、计划审批、提问
	KindElicitation Kind = "elicitation" // MCP 服务器的表单或网址
	KindPeerHold    Kind = "peer_hold"   // 另一个对话发来的消息被扣留，待用户放行或丢弃
)

// 几个有专门界面的工具（兼容通用工具名与 Antigravity 工具名）。
func isExitPlanTool(name string) bool    { return name == "ExitPlanMode" || name == "exit_plan_mode" }
func isAskQuestionTool(name string) bool { return name == "AskUserQuestion" || name == "ask_question" }

// Prompt 是一个在等用户回应的请求。两种请求只用到各自那几个字段，没写出的字段是零值。
type Prompt struct {
	Kind      Kind   `json:"kind"`
	RequestID string `json:"request_id"`

	// 下面是 can_use_tool 的。

	ToolName string `json:"tool_name,omitempty"`
	// Input 是工具调用的参数，原样保留，批准时照样交回去；不是对象时为 {}。
	Input json.RawMessage `json:"input,omitempty"`
	// Questions 是 AskUserQuestion 要问的，别的工具没有。
	Questions []Question `json:"questions,omitempty"`
	// Suggestions 是引擎建议的「以后不再问」要做的改动（permission_suggestions），每项原样保留，
	// 选了就原样交回去；空的时候界面不给这个选项。
	Suggestions []json.RawMessage `json:"suggestions,omitempty"`
	// SuggestionLines 是 Suggestions 逐条写成的大白话（源语言）。
	SuggestionLines []string `json:"suggestion_lines,omitempty"`
	// SuggestionMsgs 是同样的几句：核心文字表的种类码和参数（{code, args}），客户端按自己的语言出字（SuggestionLinesIn）。
	SuggestionMsgs []locales.Msg `json:"suggestion_msgs,omitempty"`
	// Reason 说明为什么要问（decision_reason）。
	Reason string `json:"reason,omitempty"`
	// AgentID 是发起它的后台子代理，主对话发起的为空。
	AgentID string `json:"agent_id,omitempty"`
	// AgentLabel 是确认框上这个后台子代理的叫法：发起它的 Agent 调用写的说明（description），找不到时是「后台子代理」。
	// Parse 不填，由对话按它记着的 Agent 调用填（helper/conv）；主对话发起的为空。
	AgentLabel string `json:"agent_label,omitempty"`
	// AgentLabelCode 是 AgentLabel 用了兜底叫法时它的种类码（AgentLabelIn）；用的是 Agent 调用的说明（原文）时为空。
	AgentLabelCode string `json:"agent_label_code,omitempty"`
	// ToolUseID 是要批准的那次工具调用。别的客户端答了以后，看到它的 tool_result 就收起。
	ToolUseID string `json:"tool_use_id,omitempty"`
	// IsPlan：这是计划审批（ExitPlanMode）。
	IsPlan bool `json:"is_plan,omitempty"`
	// RenderedPlan：计划审批正文经主机改写文件链接（保留行号范围）与交互式小网页标记后的展示正文；
	// 不修改 Input（批准时 Input 须原样交回 CLI）；无改写时为空，客户端回退读取 Input.plan。
	RenderedPlan string `json:"rendered_plan,omitempty"`
	// NoClarify：底层协议不支持「暂不回答，先和工具讨论」（如 ACP elicitation 转换来的问答），界面不显示该入口。
	NoClarify bool `json:"no_clarify,omitempty"`
	// 异步问题允许继续输入，跳过时不打断当前轮次。
	AsyncQuestion bool `json:"async_question,omitempty"`
	// Options 是 ACP session/request_permission 下发的动态多选项清单（原样保留 option_id/name/kind/description）。
	Options []bridgeproto.PermissionOption `json:"options,omitempty"`
	// Locations 是工具调用涉及的完整文件位置列表。
	Locations []bridgeproto.ToolLocation `json:"locations,omitempty"`
	// RequestedPerms 是 Codex 权限升级请求载荷。
	RequestedPerms json.RawMessage `json:"requested_perms,omitempty"`
	// Look 是要批准的这次工具调用的样子（图标类别、标题、手机工具），同工具步骤的（helper/transcript 的 Look）：
	// 标题是源语言，另带种类码（TitleIn）。展开后的详情不在这里，客户端要看时另取（docs/core.md）。
	transcript.Look

	// 下面是 elicitation 的。

	Server          string          `json:"server,omitempty"`
	Message         string          `json:"message,omitempty"`
	URL             string          `json:"url,omitempty"`
	Fields          []Field         `json:"fields,omitempty"`
	RequestedSchema json.RawMessage `json:"requested_schema,omitempty"`

	// 下面是 peer_hold 的（Zeta 核心跨对话权限对等扣留）。
	PeerFrom       string `json:"peer_from,omitempty"`
	PeerSession    string `json:"peer_session,omitempty"`
	PeerHarness    string `json:"peer_harness,omitempty"`
	PeerCause      string `json:"peer_cause,omitempty"`
	PeerPreview    string `json:"peer_preview,omitempty"`
	PeerTruncated  bool   `json:"peer_truncated,omitempty"`
	PeerCanDeliver bool   `json:"peer_can_deliver,omitempty"`
	PeerCanAlways  bool   `json:"peer_can_always,omitempty"`

	// 下面是跨工具委派子会话代理审批（独立代理审批路由表经父会话推送至双端，与父会话 c.prompts 隔离）。
	DelegatedTaskID         string `json:"delegated_task_id,omitempty"`
	DelegatedHarness        string `json:"delegated_harness,omitempty"`
	DelegatedSession        string `json:"delegated_session,omitempty"`
	DelegatedRound          int    `json:"delegated_round,omitempty"`
	DelegatedTitle          string `json:"delegated_title,omitempty"`
	DelegatedAccessMode     string `json:"delegated_access_mode,omitempty"`
	DelegatedWorktreePath   string `json:"delegated_worktree_path,omitempty"`
	DelegatedWorktreeBranch string `json:"delegated_worktree_branch,omitempty"`

	// Notice 是通知里的一句：在等什么（源语言）。NoticeCode、NoticeArgs 是它的种类码和参数，
	// 客户端按自己的语言出字（NoticeIn）。
	Notice     string         `json:"notice"`
	NoticeCode string         `json:"notice_code,omitempty"`
	NoticeArgs map[string]any `json:"notice_args,omitempty"`
	// AsksInput：要用户回答（提问、MCP 表单），不只是点允许或拒绝。界面据此说「需要你回答」还是「需要你确认」。
	AsksInput bool `json:"asks_input,omitempty"`
}

// IsDelegated 报告该请求是否来自跨工具委派子会话的代理审批（双端通知不得提供快捷同意/拒绝按钮）。
func (p *Prompt) IsDelegated() bool { return p != nil && p.DelegatedTaskID != "" }

// IsRejectOptionKind 报告动态权限选项种类是否属于拒绝类（供界面端在不直接导入 helper/bridgeproto 时复用）。
func IsRejectOptionKind(kind string) bool {
	return bridgeproto.IsRejectOptionKind(bridgeproto.PermissionOptionKind(kind))
}

// IsAllowAlwaysOptionKind 报告动态权限选项种类是否为永久放行（allow_always）。
func IsAllowAlwaysOptionKind(kind string) bool {
	return bridgeproto.PermissionOptionKind(kind) == bridgeproto.PermissionAllowAlways
}

// Summary 返回待审批/提问请求的简短单行摘要，空白折叠并按 rune 上限截断。
func (p *Prompt) Summary(maxRunes int) string {
	if p == nil {
		return ""
	}
	var body string
	if len(p.Questions) > 0 {
		body = strings.TrimSpace(p.Questions[0].Question)
	}
	if body == "" {
		body = cmp.Or(
			strings.TrimSpace(p.Notice),
			strings.TrimSpace(p.Title),
			strings.TrimSpace(p.ToolName),
			strings.TrimSpace(p.Message),
		)
	}
	prefix := cmp.Or(strings.TrimSpace(p.DelegatedTitle), strings.TrimSpace(p.AgentLabel))
	if prefix != "" && body != "" && !strings.HasPrefix(body, prefix) {
		body = prefix + ": " + body
	} else if body == "" {
		body = prefix
	}
	body = strings.Join(strings.Fields(body), " ")
	if body == "" || maxRunes <= 0 || utf8.RuneCountInString(body) <= maxRunes {
		return body
	}
	return string([]rune(body)[:maxRunes]) + "…"
}

// Clone 返回 Prompt 的深拷贝，不经 JSON 反射编解码。
func (p *Prompt) Clone() *Prompt {
	if p == nil {
		return nil
	}
	cp := *p
	cp.Input = bytes.Clone(p.Input)
	if p.Questions != nil {
		cp.Questions = make([]Question, len(p.Questions))
		for i, q := range p.Questions {
			qc := q
			if q.Options != nil {
				qc.Options = make([]Option, len(q.Options))
				for j, opt := range q.Options {
					oc := opt
					if opt.Preview != nil {
						pv := *opt.Preview
						oc.Preview = &pv
					}
					qc.Options[j] = oc
				}
			}
			cp.Questions[i] = qc
		}
	}
	if p.Suggestions != nil {
		cp.Suggestions = make([]json.RawMessage, len(p.Suggestions))
		for i, s := range p.Suggestions {
			cp.Suggestions[i] = bytes.Clone(s)
		}
	}
	cp.SuggestionLines = slices.Clone(p.SuggestionLines)
	if p.SuggestionMsgs != nil {
		cp.SuggestionMsgs = make([]locales.Msg, len(p.SuggestionMsgs))
		for i, m := range p.SuggestionMsgs {
			mc := m
			mc.Args = maps.Clone(m.Args)
			cp.SuggestionMsgs[i] = mc
		}
	}
	cp.Options = slices.Clone(p.Options)
	if p.Locations != nil {
		cp.Locations = make([]bridgeproto.ToolLocation, len(p.Locations))
		for i, loc := range p.Locations {
			lc := loc
			if loc.Line != nil {
				v := *loc.Line
				lc.Line = &v
			}
			cp.Locations[i] = lc
		}
	}
	cp.RequestedPerms = bytes.Clone(p.RequestedPerms)
	cp.RequestedSchema = bytes.Clone(p.RequestedSchema)
	cp.Look.TitleArgs = maps.Clone(p.Look.TitleArgs)
	cp.Look.PhoneArgs = maps.Clone(p.Look.PhoneArgs)
	if p.Look.ExitCode != nil {
		v := *p.Look.ExitCode
		cp.Look.ExitCode = &v
	}
	if p.Fields != nil {
		cp.Fields = make([]Field, len(p.Fields))
		for i, f := range p.Fields {
			fc := f
			fc.Choices = slices.Clone(f.Choices)
			fc.Default = slices.Clone(f.Default)
			if f.Min != nil {
				v := *f.Min
				fc.Min = &v
			}
			if f.Max != nil {
				v := *f.Max
				fc.Max = &v
			}
			if f.MinLength != nil {
				v := *f.MinLength
				fc.MinLength = &v
			}
			if f.MaxLength != nil {
				v := *f.MaxLength
				fc.MaxLength = &v
			}
			cp.Fields[i] = fc
		}
	}
	cp.NoticeArgs = maps.Clone(p.NoticeArgs)
	return &cp
}

// Question 是 AskUserQuestion 的一个问题。
type Question struct {
	AnswerKey   string   `json:"answer_key,omitempty"`
	Question    string   `json:"question"`
	Header      string   `json:"header"`
	Options     []Option `json:"options"`
	MultiSelect bool     `json:"multi_select,omitempty"`
	// TakesNotes：能给选中的那项写备注。和 TUI 一样，只有单选题、有选项带预览时才能写。
	TakesNotes bool `json:"takes_notes,omitempty"`
}

// Option 是问题的一个选项。Preview 为 nil 是没有预览，和空字符串的预览不同。
// Title、Detail、Recommended 为核心从原始 Label/Description 拆出的展示分层；未拆分时为空，界面直接用 Label/Description。
type Option struct {
	Label       string  `json:"label"`
	Description string  `json:"description"`
	Preview     *string `json:"preview,omitempty"`
	Title       string  `json:"title,omitempty"`
	Detail      string  `json:"detail,omitempty"`
	Recommended bool    `json:"recommended,omitempty"`
}

// FieldKind 是表单里一项的种类，决定用什么输入框、交回去的值是什么类型。
type FieldKind string

const (
	FieldText    FieldKind = "text"    // 文字
	FieldInteger FieldKind = "integer" // 整数
	FieldNumber  FieldKind = "number"  // 数字
	FieldToggle  FieldKind = "toggle"  // 开关
	FieldSingle  FieldKind = "single"  // 单选
	FieldMulti   FieldKind = "multi"   // 多选
)

// Field 是表单里的一项，按 MCP 的 requestedSchema（只有一层、只有基本类型）读出来。
type Field struct {
	Key         string    `json:"key"`
	Title       string    `json:"title"`
	Description string    `json:"description,omitempty"`
	Required    bool      `json:"required,omitempty"`
	Kind        FieldKind `json:"kind"`
	// Choices 是单选、多选的可选值。
	Choices []Choice `json:"choices,omitempty"`
	// Default 是 schema 给的默认值，已经换成输入框里的写法（多选是选中的值，开关是 "true"/"false"）。
	Default []string `json:"default,omitempty"`
	// Min、Max 是数字的范围，多选时是能选几项。
	Min       *float64 `json:"min,omitempty"`
	Max       *float64 `json:"max,omitempty"`
	MinLength *int     `json:"min_length,omitempty"`
	MaxLength *int     `json:"max_length,omitempty"`
	// Format 是 email、uri、date、date-time 之类，只用来换键盘和提示。
	Format string `json:"format,omitempty"`
}

// Choice 是单选、多选的一个可选值：Value 交回去，Label 给人看。
type Choice struct {
	Value string `json:"value"`
	Label string `json:"label"`
}

// Parse 读一行中性总线帧（bus_protocol: 2）或历史控制请求帧，不是要用户回应的返回 nil。
func Parse(line []byte) *Prompt {
	if f, body, err := bridgeproto.DecodeLenientNoPayload(line); err == nil {
		return ParseBusFrame(f, body)
	}
	var event controlRequest
	if !decode(line, &event) || event.Type != "control_request" || event.RequestID == nil || event.Request == nil {
		return nil
	}
	var p *Prompt
	switch r := event.Request; r.Subtype {
	case "can_use_tool":
		p = permission(r)
	case "elicitation":
		p = elicitation(r)
	default:
		return nil
	}
	p.RequestID = *event.RequestID
	notice := p.notice()
	p.Notice, p.NoticeCode, p.NoticeArgs = notice.String(), notice.Key, notice.Args
	return p
}

// ParseBusFrame 将 bridgeproto v2 的权限或征询帧无损转为 Prompt（完整保留动态多选项与结构化 JSON-Schema）。
func ParseBusFrame(f bridgeproto.Frame, body bridgeproto.Body) *Prompt {
	var p *Prompt
	switch b := body.(type) {
	case bridgeproto.PermissionRequestBody:
		p = &Prompt{
			Kind:           KindPermission,
			RequestID:      cmp.Or(b.RequestID, f.RequestID),
			ToolName:       b.ToolName,
			Input:          json.RawMessage("{}"),
			Reason:         b.DecisionReason,
			AgentID:        cmp.Or(b.AgentID, f.PromptAgentID),
			AgentLabel:     strings.TrimSpace(b.AgentLabel),
			ToolUseID:      cmp.Or(b.ToolCallID, f.ToolCallID),
			IsPlan:         isExitPlanTool(b.ToolName),
			NoClarify:      b.NoClarify,
			AsksInput:      isAskQuestionTool(b.ToolName),
			Options:        slices.Clone(b.Options),
			Locations:      slices.Clone(b.Locations),
			RequestedPerms: bytes.Clone(b.RequestedPerms),
		}
		if isObject(b.Input) {
			p.Input = bytes.Clone(b.Input)
		}
		p.Look = transcript.PresentLook(p.ToolName, p.Input, "")
		p.Look.Act, p.Look.Hint = "", ""
		if p.AsksInput {
			p.Questions = parseQuestions(p.Input)
			if len(b.Meta) > 0 && len(p.Questions) > 0 {
				var meta struct {
					AsyncQuestion bool `json:"async_question"`
				}
				if json.Unmarshal(b.Meta, &meta) == nil && meta.AsyncQuestion {
					p.AsyncQuestion = true
				}
			}
		}
	case bridgeproto.ElicitationRequestBody:
		p = &Prompt{
			Kind:            KindElicitation,
			RequestID:       cmp.Or(b.RequestID, f.RequestID),
			Server:          cmp.Or(b.ServerName, f.MCPServer),
			Message:         b.Message,
			AgentID:         cmp.Or(b.AgentID, f.PromptAgentID),
			AgentLabel:      strings.TrimSpace(b.AgentLabel),
			RequestedSchema: bytes.Clone(b.RequestedSchema),
			AsksInput:       true,
		}
		if b.Mode == "url" {
			p.URL = b.URL
		}
		if len(b.RequestedSchema) > 0 {
			var sch schema
			if decode(b.RequestedSchema, &sch) {
				p.Fields = sch.fields(nil)
			}
		}
	default:
		return nil
	}
	if p.RequestID == "" {
		return nil
	}
	notice := p.notice()
	p.Notice, p.NoticeCode, p.NoticeArgs = notice.String(), notice.Key, notice.Args
	return p
}

func permission(r *requestBody) *Prompt {
	p := &Prompt{
		Kind:       KindPermission,
		ToolName:   r.ToolName,
		Input:      json.RawMessage("{}"),
		Reason:     string(r.DecisionReason),
		AgentID:    r.AgentID,
		AgentLabel: strings.TrimSpace(r.AgentLabel),
		ToolUseID:  r.ToolUseID,
		IsPlan:     isExitPlanTool(r.ToolName),
		NoClarify:  r.NoClarify,
		AsksInput:  isAskQuestionTool(r.ToolName),
	}
	if isObject(r.Input) {
		p.Input = r.Input
	}
	p.Look = transcript.PresentLook(p.ToolName, p.Input, "")
	p.Look.Act, p.Look.Hint = "", "" // 只给时间轴用
	if p.AsksInput {
		p.Questions = parseQuestions(p.Input)
		p.AsyncQuestion = r.AsyncQuestion && len(p.Questions) > 0
	}
	// 这类请求 TUI 不给「不再问」那一行（规则会比这次要做的宽）
	if !r.SuppressAlwaysAllowRule {
		p.Suggestions = r.PermissionSuggestions
		p.SuggestionMsgs = describeSuggestions(p.Suggestions)
		for _, m := range p.SuggestionMsgs {
			p.SuggestionLines = append(p.SuggestionLines, m.String())
		}
	}
	return p
}

func parseQuestions(input json.RawMessage) []Question {
	var in struct {
		Questions objects[wireQuestion] `json:"questions"`
	}
	decode(input, &in)
	questions := make([]Question, 0, len(in.Questions))
	for _, w := range in.Questions {
		q := Question{AnswerKey: w.AnswerKey, Question: w.Question, Header: w.Header, MultiSelect: w.MultiSelect || w.IsMultiSelect, Options: []Option{}}
		for _, o := range w.Options {
			title, detail, recommended := parseOptionPresentation(o.Label, o.Description)
			q.Options = append(q.Options, Option{
				Label:       o.Label,
				Description: o.Description,
				Preview:     o.Preview,
				Title:       title,
				Detail:      detail,
				Recommended: recommended,
			})
			if o.Preview != nil {
				q.TakesNotes = !q.MultiSelect
			}
		}
		questions = append(questions, q)
	}
	return questions
}

func elicitation(r *requestBody) *Prompt {
	p := &Prompt{Kind: KindElicitation, Message: r.Message, AsksInput: true}
	if r.DisplayName != nil {
		p.Server = *r.DisplayName
	} else {
		p.Server = r.MCPServerName
	}
	if r.Mode == "url" {
		p.URL = r.URL
	}
	if r.RequestedSchema != nil {
		p.Fields = r.RequestedSchema.fields(texts(r.PropertyOrder))
	}
	return p
}

func (p *Prompt) notice() locales.Msg {
	switch {
	case p.Kind == KindPeerHold:
		return locales.M("promptPeerHold", "peer", p.PeerFrom)
	case p.Kind == KindElicitation && p.URL != "":
		return locales.M("promptMcpUrl", "server", p.Server)
	case p.Kind == KindElicitation:
		return locales.M("promptMcpForm", "server", p.Server)
	case p.IsPlan:
		return locales.M("promptPlan")
	case isAskQuestionTool(p.ToolName):
		return locales.M("promptQuestion")
	default:
		return locales.M("promptTool", "tool", p.ToolName)
	}
}

// PeerHoldParams 是构造 KindPeerHold 确认卡所需的参数。
type PeerHoldParams struct {
	RequestID  string
	From       string
	Session    string
	Harness    string
	Cause      string
	Preview    string
	Truncated  bool
	CanDeliver bool
	CanAlways  bool
}

// NewPeerHold 构造一条跨对话入站扣留确认请求。
func NewPeerHold(in PeerHoldParams) *Prompt {
	from := strings.TrimSpace(in.From)
	if from == "" {
		from = locales.M("peerOtherSession").String()
	}
	p := &Prompt{
		Kind:           KindPeerHold,
		RequestID:      in.RequestID,
		PeerFrom:       from,
		PeerSession:    strings.TrimSpace(in.Session),
		PeerHarness:    strings.TrimSpace(in.Harness),
		PeerCause:      normalizePeerCause(in.Cause),
		PeerPreview:    strings.TrimSpace(in.Preview),
		PeerTruncated:  in.Truncated,
		PeerCanDeliver: in.CanDeliver,
		PeerCanAlways:  in.CanDeliver && in.CanAlways,
	}
	notice := p.notice()
	p.Notice, p.NoticeCode, p.NoticeArgs = notice.String(), notice.Key, notice.Args
	return p
}

func normalizePeerCause(raw string) string {
	switch strings.TrimSpace(raw) {
	case "permission-mismatch", "permissionMismatch":
		return "permissionMismatch"
	case "loop-guard", "loopGuard":
		return "loopGuard"
	default:
		return strings.ReplaceAll(strings.TrimSpace(raw), "-", "_")
	}
}

// NoticeIn 是 Notice 在语言 lang 里怎么说，取字规则见 `locales.Msg.InOr`。
func (p *Prompt) NoticeIn(lang string) string {
	return locales.Msg{Key: p.NoticeCode, Args: p.NoticeArgs}.InOr(lang, p.Notice)
}

// SuggestionLinesIn 是 SuggestionLines 在语言 lang 里怎么说：没有 SuggestionMsgs 时是 SuggestionLines，否则逐条取字规则见 `locales.Msg.InOr`。
func (p *Prompt) SuggestionLinesIn(lang string) []string {
	if len(p.SuggestionMsgs) == 0 {
		return p.SuggestionLines
	}
	lines := make([]string, len(p.SuggestionMsgs))
	for i, m := range p.SuggestionMsgs {
		var said string
		if i < len(p.SuggestionLines) {
			said = p.SuggestionLines[i]
		}
		lines[i] = m.InOr(lang, said)
	}
	return lines
}

// AgentLabelIn 是 AgentLabel 在语言 lang 里怎么说：用了兜底叫法时有种类码，说明原文没有，取字规则见 `locales.Msg.InOr`。
func (p *Prompt) AgentLabelIn(lang string) string {
	return locales.Msg{Key: p.AgentLabelCode}.InOr(lang, p.AgentLabel)
}

func notBlank(s string) bool { return strings.TrimSpace(s) != "" }
