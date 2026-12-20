package prompt

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/dzshzx/Zeta/helper/bridgeproto"
)

// ReplyKind 是用户对 can_use_tool 的哪种回应。
type ReplyKind string

const (
	// ReplyAllow 允许这一次。
	ReplyAllow ReplyKind = "allow"
	// ReplyAllowAlways 允许，并照 Claude Code 的建议以后不再问（TUI 的 “Yes, and don't ask again …”）。
	ReplyAllowAlways ReplyKind = "allow_always"
	// ReplyDeny 拒绝。没写理由时和 TUI 按 Esc 一样：这一轮停下等用户；写了理由（TUI 的 “No, and tell Claude
	// what to do differently”）就把它交给 Claude，它接着做。计划审批的「不批准、继续完善」也走这里，理由必填。
	ReplyDeny ReplyKind = "deny"
	// ReplyApprovePlan 批准计划，之后按 Mode 跑（acceptEdits 是自动接受改动，default 是逐项确认）。
	ReplyApprovePlan ReplyKind = "approve_plan"
	// ReplyAnswer 回答 AskUserQuestion。
	ReplyAnswer ReplyKind = "answer"
	// ReplyClarify 先不回答，想和助手聊聊这些问题，带上已经选了、写了的。
	ReplyClarify ReplyKind = "clarify"
	// ReplySelectOption 直接选中动态多选项权限审批（ACP session/request_permission）中的某个 option_id。
	ReplySelectOption ReplyKind = "select_option"
)

// Reply 是客户端对权限确认的回应，即 conv.answer 的 reply。
type Reply struct {
	Kind     ReplyKind `json:"kind"`
	OptionID string    `json:"option_id,omitempty"` // select_option：动态多选项的 option_id
	Feedback string    `json:"feedback,omitempty"`  // deny：拒绝的理由
	Mode     string    `json:"mode,omitempty"`      // approve_plan：批准后的权限模式
	// Answers 按题目的 AnswerKey 索引，没有编号时按题干索引。多选用 ", " 连起来。
	Answers map[string]string `json:"answers,omitempty"`
	// Notes 是问题 → 备注（answer、clarify）。
	Notes map[string]string `json:"notes,omitempty"`
}

// StopsTurn：这次回应等于叫停这一轮（不写理由的拒绝，和终端里按 Esc 一样），这一轮的结局记为已停止，不算出错。
func (r Reply) StopsTurn() bool {
	return r.Kind == ReplyDeny && !notBlank(r.Feedback)
}

// OptionKindByID 按 optionID（忽略首尾空白）查找 p.Options 中对应的权限选项类别；
// 若 p.Options 中存在重复 option_id 且 Kind 冲突，按 fail-closed 返回 ("", false)。
func (p *Prompt) OptionKindByID(optionID string) (bridgeproto.PermissionOptionKind, bool) {
	if p == nil {
		return "", false
	}
	return bridgeproto.LookupPermissionOptionKind(p.Options, optionID)
}

// SelectedOptionKind 返回回应 r 在 p.Options 中选中的权限选项类别；
// 仅当 r.Kind 为 ReplySelectOption、option_id 非空且无冲突地命中 p.Options 时 ok 为 true。
func (p *Prompt) SelectedOptionKind(r Reply) (bridgeproto.PermissionOptionKind, bool) {
	if r.Kind != ReplySelectOption {
		return "", false
	}
	return p.OptionKindByID(r.OptionID)
}

// StopsTurn 判断回应 r 对当前权限请求 p 是否等于叫停这一轮：
// 不写理由的 ReplyDeny，或 ReplySelectOption 选中 reject_once / reject_always 且未写理由。
func (p *Prompt) StopsTurn(r Reply) bool {
	if notBlank(r.Feedback) {
		return false
	}
	if r.Kind == ReplyDeny {
		return true
	}
	kind, ok := p.SelectedOptionKind(r)
	return ok && bridgeproto.IsRejectOptionKind(kind)
}

// Response 是 can_use_tool 应答里的 response（behavior 那一层）。
type Response struct {
	Behavior               string            `json:"behavior"` // allow 或 deny
	UpdatedInput           json.RawMessage   `json:"updatedInput,omitempty"`
	UpdatedPermissions     []json.RawMessage `json:"updatedPermissions,omitempty"`
	Message                string            `json:"message,omitempty"`
	Interrupt              bool              `json:"interrupt,omitempty"`
	DecisionClassification string            `json:"decisionClassification,omitempty"`
}

// RejectNoFeedback 是未填写理由直接拒绝工具调用时的默认说明。
const RejectNoFeedback = "User rejected tool use"

// RejectWithFeedback 是 TUI 拒绝并写了理由时交给模型的话，后面接用户写的。
const RejectWithFeedback = "The user doesn't want to proceed with this tool use. The tool use was rejected (eg. if it was a file edit, the new_string was NOT written to the file). To tell you how to proceed, the user said:\n"

// Respond 把用户的回应拼成和 TUI 一样的 response。p 不是 can_use_tool、回应的种类认不出时返回错误。
func (p *Prompt) Respond(r Reply) (Response, error) {
	if p.Kind != KindPermission {
		return Response{}, errors.New("这个请求不是工具确认，不能这样回应")
	}
	switch r.Kind {
	case ReplyAllow:
		return allow(p.Input, "user_temporary"), nil
	case ReplyAllowAlways:
		resp := allow(p.Input, "user_permanent")
		resp.UpdatedPermissions = p.Suggestions
		return resp, nil
	case ReplyApprovePlan:
		return approvePlan(p.Input, r.Mode)
	case ReplyAnswer:
		input, err := p.answered(r.Answers, r.Notes)
		return allow(input, "user_temporary"), err
	case ReplyDeny:
		feedback := strings.TrimSpace(r.Feedback)
		if feedback == "" {
			// 带 interrupt 时 Claude Code 用它自己的那句（STOP … wait for the user），message 不交给模型
			return Response{Behavior: "deny", Message: RejectNoFeedback, Interrupt: true, DecisionClassification: "user_reject"}, nil
		}
		return Response{Behavior: "deny", Message: RejectWithFeedback + feedback, DecisionClassification: "user_reject"}, nil
	case ReplyClarify:
		return Response{Behavior: "deny", Message: RejectWithFeedback + clarifyText(p.Questions, r.Answers, r.Notes), DecisionClassification: "user_reject"}, nil
	default:
		return Response{}, fmt.Errorf("认不出的回应 %q", r.Kind)
	}
}

// RespondBus 将用户回应编码为中性总线 bridgeproto.PermissionResponseBody（完整支持动态多选项 option_id 与 Codex 权限授予）。
func (p *Prompt) RespondBus(r Reply) (bridgeproto.PermissionResponseBody, error) {
	if p.Kind != KindPermission {
		return bridgeproto.PermissionResponseBody{}, errors.New("这个请求不是工具确认，不能这样回应")
	}
	base := bridgeproto.PermissionResponseBody{RequestID: p.RequestID}
	switch r.Kind {
	case ReplySelectOption:
		optID := strings.TrimSpace(r.OptionID)
		if optID == "" {
			return bridgeproto.PermissionResponseBody{}, errors.New("option_id is required for select_option")
		}
		base.Outcome = "selected"
		base.OptionID = optID
		base.Behavior = "allow"
		if kind, ok := p.OptionKindByID(optID); ok {
			switch kind {
			case bridgeproto.PermissionAllowAlways:
				base.Scope = "always"
				base.UpdatedInput = p.Input
			case bridgeproto.PermissionAllowOnce:
				base.Scope = "once"
				base.UpdatedInput = p.Input
			case bridgeproto.PermissionRejectOnce, bridgeproto.PermissionRejectAlways:
				base.Behavior = "deny"
				base.UpdatedInput = nil
				if feedback := strings.TrimSpace(r.Feedback); feedback == "" {
					base.Interrupt = true
					base.Message = RejectNoFeedback
				} else {
					base.Message = RejectWithFeedback + feedback
				}
			default:
				base.UpdatedInput = p.Input
			}
		} else if len(p.Options) > 0 {
			return bridgeproto.PermissionResponseBody{}, fmt.Errorf("unknown or conflicting option_id %q", optID)
		} else {
			base.UpdatedInput = p.Input
		}
		return base, nil
	case ReplyAllow:
		optID, err := p.validatedAllowOptionID(r.OptionID)
		if err != nil {
			return bridgeproto.PermissionResponseBody{}, err
		}
		base.Outcome = "selected"
		base.Behavior = "allow"
		base.Scope = "once"
		if optID != "" {
			base.OptionID = optID
		} else {
			base.OptionID = pickBusPermOption(p.Options, bridgeproto.PermissionAllowOnce, bridgeproto.PermissionAllowAlways)
		}
		base.UpdatedInput = p.Input
		base.GrantedPermissions = p.RequestedPerms
		return base, nil
	case ReplyAllowAlways:
		optID, err := p.validatedAllowOptionID(r.OptionID)
		if err != nil {
			return bridgeproto.PermissionResponseBody{}, err
		}
		base.Outcome = "selected"
		base.Behavior = "allow"
		base.Scope = "session"
		if optID != "" {
			base.OptionID = optID
		} else {
			base.OptionID = pickBusPermOption(p.Options, bridgeproto.PermissionAllowAlways, bridgeproto.PermissionAllowOnce)
		}
		base.UpdatedInput = p.Input
		base.GrantedPermissions = p.RequestedPerms
		return base, nil
	case ReplyApprovePlan:
		if r.Mode == "" {
			return bridgeproto.PermissionResponseBody{}, errors.New("批准计划要带 mode")
		}
		optID, err := p.validatedAllowOptionID(r.OptionID)
		if err != nil {
			return bridgeproto.PermissionResponseBody{}, err
		}
		base.Outcome = "selected"
		base.Behavior = "allow"
		base.Scope = "session"
		base.SetMode = r.Mode
		if optID != "" {
			base.OptionID = optID
		} else {
			base.OptionID = pickBusPermOption(p.Options, bridgeproto.PermissionAllowAlways, bridgeproto.PermissionAllowOnce)
		}
		base.UpdatedInput = p.Input
		return base, nil
	case ReplyAnswer:
		input, err := p.answered(r.Answers, r.Notes)
		if err != nil {
			return bridgeproto.PermissionResponseBody{}, err
		}
		base.Outcome = "selected"
		base.Behavior = "allow"
		base.Scope = "once"
		base.UpdatedInput = input
		return base, nil
	case ReplyDeny:
		feedback := strings.TrimSpace(r.Feedback)
		base.Behavior = "deny"
		optID, err := p.validatedDenyOptionID(r.OptionID)
		if err != nil {
			return bridgeproto.PermissionResponseBody{}, err
		}
		if feedback == "" {
			if optID != "" {
				base.Outcome = "selected"
				base.OptionID = optID
			} else {
				base.Outcome = "cancelled"
			}
			base.Interrupt = true
			base.Message = RejectNoFeedback
		} else {
			p.applyDenyOption(&base, optID)
			base.Message = RejectWithFeedback + feedback
		}
		return base, nil
	case ReplyClarify:
		base.Behavior = "deny"
		optID, err := p.validatedDenyOptionID(r.OptionID)
		if err != nil {
			return bridgeproto.PermissionResponseBody{}, err
		}
		p.applyDenyOption(&base, optID)
		base.Message = RejectWithFeedback + clarifyText(p.Questions, r.Answers, r.Notes)
		return base, nil
	default:
		return bridgeproto.PermissionResponseBody{}, fmt.Errorf("认不出的回应 %q", r.Kind)
	}
}

func (p *Prompt) applyDenyOption(base *bridgeproto.PermissionResponseBody, optID string) {
	if optID != "" {
		base.Outcome = "selected"
		base.OptionID = optID
	} else if rejID := pickBusPermOption(p.Options, bridgeproto.PermissionRejectOnce, bridgeproto.PermissionRejectAlways); rejID != "" {
		base.Outcome = "selected"
		base.OptionID = rejID
	} else {
		base.Outcome = "cancelled"
	}
}

func (p *Prompt) validatedAllowOptionID(rawOptID string) (string, error) {
	optID := strings.TrimSpace(rawOptID)
	if optID == "" || len(p.Options) == 0 {
		return optID, nil
	}
	kind, ok := p.OptionKindByID(optID)
	if !ok {
		return "", fmt.Errorf("unknown or conflicting option_id %q", optID)
	}
	if bridgeproto.IsRejectOptionKind(kind) {
		return "", fmt.Errorf("allow reply cannot select reject option_id %q", optID)
	}
	return optID, nil
}

func (p *Prompt) validatedDenyOptionID(rawOptID string) (string, error) {
	optID := strings.TrimSpace(rawOptID)
	if optID == "" {
		return "", nil
	}
	kind, ok := p.OptionKindByID(optID)
	if !ok || !bridgeproto.IsRejectOptionKind(kind) {
		return "", fmt.Errorf("deny reply cannot select non-reject option_id %q", optID)
	}
	return optID, nil
}

func pickBusPermOption(opts []bridgeproto.PermissionOption, kinds ...bridgeproto.PermissionOptionKind) string {
	for _, want := range kinds {
		for _, o := range opts {
			if o.Kind == want && o.OptionID != "" {
				return o.OptionID
			}
		}
	}
	return ""
}

func allow(input json.RawMessage, classification string) Response {
	return Response{Behavior: "allow", UpdatedInput: input, DecisionClassification: classification}
}

func approvePlan(input json.RawMessage, mode string) (Response, error) {
	if mode == "" {
		return Response{}, errors.New("批准计划要带 mode")
	}
	setMode, err := json.Marshal(struct {
		Type        string `json:"type"`
		Mode        string `json:"mode"`
		Destination string `json:"destination"`
	}{"setMode", mode, "session"})
	resp := allow(input, "user_permanent")
	resp.UpdatedPermissions = []json.RawMessage{setMode}
	return resp, err
}

// annotation 是 AskUserQuestion 应答里一个问题的附注：选中那项的预览、用户写的备注。
type annotation struct {
	Preview *string `json:"preview,omitempty"`
	Notes   string  `json:"notes,omitempty"`
}

// answered 是原来的参数加上 answers 和 annotations，和 TUI 交回去的一样。
func (p *Prompt) answered(answers, notes map[string]string) (json.RawMessage, error) {
	var annotations object
	for _, q := range p.Questions {
		a := annotation{Preview: q.preview(answers), Notes: q.note(notes)}
		if a.Preview == nil && a.Notes == "" {
			continue
		}
		raw, err := json.Marshal(a)
		if err != nil {
			return nil, err
		}
		annotations.set(q.Question, raw)
	}
	if answers == nil {
		answers = map[string]string{}
	}
	answersRaw, err := json.Marshal(answers)
	if err != nil {
		return nil, err
	}
	var input object
	decode(p.Input, &input)
	input.set("answers", answersRaw)
	if len(annotations) > 0 {
		raw, err := json.Marshal(annotations)
		if err != nil {
			return nil, err
		}
		input.set("annotations", raw)
	}
	return json.Marshal(input)
}

func (q *Question) preview(answers map[string]string) *string {
	answer, ok := answers[q.Question]
	if q.MultiSelect || !ok {
		return nil
	}
	for _, o := range q.Options {
		if o.Label == answer {
			return o.Preview
		}
	}
	return nil
}

func (q *Question) note(notes map[string]string) string {
	if !q.TakesNotes {
		return ""
	}
	return strings.TrimSpace(notes[q.Question])
}

// clarifyText 是 TUI 的 “Chat about this” 交给模型的说明，连同已经选了的回答和备注。
func clarifyText(questions []Question, answers, notes map[string]string) string {
	var b strings.Builder
	b.WriteString("The user wants to clarify these questions.\n")
	b.WriteString("    This means they may have additional information, context or questions for you.\n")
	b.WriteString("    Take their response into account and then reformulate the questions if appropriate.\n")
	b.WriteString("    Start by asking them what they would like to clarify.\n")
	b.WriteString("    Questions asked:\n")
	for i, q := range questions {
		if i > 0 {
			b.WriteByte('\n')
		}
		b.WriteString(`- "` + q.Question + `"`)
		if answer := answers[q.Question]; notBlank(answer) {
			b.WriteString("\n  Answer: " + answer)
		} else {
			b.WriteString("\n  (No answer provided)")
		}
		if note := q.note(notes); note != "" {
			b.WriteString("\n  User notes: " + note)
		}
	}
	return b.String()
}
