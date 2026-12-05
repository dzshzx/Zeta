package agybridge

import (
	"cmp"
	"encoding/json"
	"slices"
	"strconv"
	"strings"
)

type acpPermParams struct {
	SessionID string         `json:"sessionId"`
	ToolCall  acpToolUpdate  `json:"toolCall"`
	Options   []acpPermOpt   `json:"options"`
	Meta      map[string]any `json:"_meta"`
}

type acpPermOpt struct {
	OptionID string `json:"optionId"`
	Name     string `json:"name"`
	Kind     string `json:"kind"` // allow_once, allow_always, reject_once, reject_always
}

type acpElicitParams struct {
	ServerName      string          `json:"serverName"`
	Message         string          `json:"message"`
	Mode            string          `json:"mode"`
	URL             string          `json:"url"`
	RequestedSchema json.RawMessage `json:"requestedSchema"`
}

type pendingPrompt struct {
	reqID    string
	rpcID    json.RawMessage
	kind     string // "permission" | "elicitation"
	agentID  string
	options  []acpPermOpt
	wireLine json.RawMessage
}

func (b *bridge) handleACPRequest(rpcID json.RawMessage, method string, params json.RawMessage) {
	switch method {
	case "session/request_permission":
		b.onPermissionRequest(rpcID, params)
	case "elicitation/create":
		b.onElicitationRequest(rpcID, params)
	default:
		_ = b.acp.replyError(rpcID, -32601, "Method not found: "+method)
	}
}

func (b *bridge) onPermissionRequest(rpcID json.RawMessage, rawParams json.RawMessage) {
	var p acpPermParams
	if json.Unmarshal(rawParams, &p) != nil {
		_ = b.acp.replyError(rpcID, -32602, "Invalid params")
		return
	}
	toolName := inferToolName(p.ToolCall)
	input := normalizeInputObj(p.ToolCall.RawInput)

	// 本对话全部放行开着时自动批准，和模式无关；提问类（AskUserQuestion、ask_question）照常交给用户
	allowAll := b.allowAll || b.allowAllLocked
	denied := isToolDenied(toolName, b.deniedTools)
	b.promptSeq++
	reqID := "agy-perm-" + strconv.Itoa(b.promptSeq)

	if denied {
		if rejID := pickPermOption(p.Options, "reject_once", "reject_always"); rejID != "" {
			_ = b.acp.reply(rpcID, map[string]any{"outcome": map[string]any{"outcome": "selected", "optionId": rejID}})
		} else {
			_ = b.acp.reply(rpcID, map[string]any{"outcome": map[string]any{"outcome": "cancelled"}})
		}
		return
	}

	if allowAll && toolName != "AskUserQuestion" && toolName != "ask_question" {
		if allowID := pickPermOption(p.Options, "allow_once", "allow_always"); allowID != "" {
			_ = b.acp.reply(rpcID, map[string]any{"outcome": map[string]any{"outcome": "selected", "optionId": allowID}})
			return
		}
	}

	reqBody := map[string]any{
		"subtype":     "can_use_tool",
		"tool_name":   toolName,
		"tool_use_id": p.ToolCall.ToolCallID,
		"input":       input,
	}
	aid := metaAgentID(p.ToolCall.Meta)
	if aid == "" {
		aid, _ = splitSubagentToolCallID(p.ToolCall.ToolCallID)
	}
	if aid != "" {
		reqBody["agent_id"] = aid
		if label := b.resolveSubagentLabel(aid); label != "" {
			reqBody["agent_label"] = label
		}
	}
	if reason := formatAutoReviewReason(p.Meta); reason != "" {
		reqBody["decision_reason"] = reason
	} else if reason := formatAutoReviewReason(p.ToolCall.Meta); reason != "" {
		reqBody["decision_reason"] = reason
	} else if p.ToolCall.Title != "" && p.ToolCall.Title != toolName {
		reqBody["decision_reason"] = p.ToolCall.Title
	}
	if alwaysOpt := findPermOption(p.Options, "allow_always"); alwaysOpt != nil {
		if _, hasReason := reqBody["decision_reason"]; !hasReason && alwaysOpt.Name != "" {
			reqBody["decision_reason"] = alwaysOpt.Name
		}
		reqBody["permission_suggestions"] = []any{
			map[string]any{
				"type":        "addRules",
				"behavior":    "allow",
				"destination": "session",
				"rules":       []any{map[string]any{"toolName": toolName}},
			},
		}
	}
	b.registerPrompt(reqID, "permission", rpcID, p.Options, reqBody)
}

func (b *bridge) onElicitationRequest(rpcID json.RawMessage, rawParams json.RawMessage) {
	var p acpElicitParams
	if json.Unmarshal(rawParams, &p) != nil {
		_ = b.acp.replyError(rpcID, -32602, "Invalid params")
		return
	}
	b.promptSeq++
	reqID := "agy-elicit-" + strconv.Itoa(b.promptSeq)

	reqBody := map[string]any{
		"subtype":         "elicitation",
		"mcp_server_name": cmp.Or(strings.TrimSpace(p.ServerName), "Antigravity"),
		"message":         p.Message,
		"mode":            p.Mode,
		"url":             p.URL,
	}
	if len(p.RequestedSchema) > 0 {
		reqBody["requested_schema"] = p.RequestedSchema
	}
	b.registerPrompt(reqID, "elicitation", rpcID, nil, reqBody)
}

func (b *bridge) registerPrompt(reqID, kind string, rpcID json.RawMessage, opts []acpPermOpt, reqBody map[string]any) {
	aid, _ := reqBody["agent_id"].(string)
	wireMap := map[string]any{"type": "control_request", "request_id": reqID, "request": reqBody}
	wireBytes, _ := json.Marshal(wireMap)
	b.prompts = append(b.prompts, &pendingPrompt{reqID: reqID, rpcID: rpcID, kind: kind, agentID: aid, options: opts, wireLine: wireBytes})
	b.emitRaw(wireBytes)
}

func (b *bridge) handlePromptResponse(reqID string, resp json.RawMessage) {
	var pp *pendingPrompt
	if idx := slices.IndexFunc(b.prompts, func(p *pendingPrompt) bool { return p.reqID == reqID }); idx >= 0 {
		pp = b.prompts[idx]
		b.prompts = slices.Delete(b.prompts, idx, idx+1)
	}
	if pp == nil {
		return
	}
	if pp.agentID == "" && b.curStream != nil && b.curStream.outOfTurn {
		b.touchOutOfTurnLocked()
	}
	if pp.kind == "elicitation" {
		var el struct {
			Action  string          `json:"action"`
			Content json.RawMessage `json:"content"`
		}
		_ = json.Unmarshal(resp, &el)
		res := map[string]any{"action": cmp.Or(el.Action, "cancel")}
		if len(el.Content) > 0 {
			res["content"] = el.Content
		}
		_ = b.acp.reply(pp.rpcID, res)
		return
	}

	var perm struct {
		Behavior           string            `json:"behavior"`
		UpdatedPermissions []json.RawMessage `json:"updatedPermissions"`
		UpdatedInput       json.RawMessage   `json:"updatedInput"`
		Message            string            `json:"message"`
		Interrupt          bool              `json:"interrupt"`
	}
	_ = json.Unmarshal(resp, &perm)
	if perm.Behavior == "allow" {
		b.replyPermissionAllow(pp, perm.UpdatedPermissions, perm.UpdatedInput)
		return
	}
	b.replyPermissionDeny(pp, perm.Interrupt, perm.Message)
}

func (b *bridge) replyPermissionAllow(pp *pendingPrompt, updatedPerms []json.RawMessage, updatedInput json.RawMessage) {
	setMode, hasAllowAlways := parseUpdatedPermissions(updatedPerms)
	optID := matchAnswerOption(pp.options, updatedInput)
	if optID == "" {
		if hasAllowAlways {
			optID = pickPermOption(pp.options, "allow_always", "allow_once")
		} else {
			optID = pickPermOption(pp.options, "allow_once", "allow_always")
		}
	}
	if optID == "" && len(pp.options) > 0 {
		optID = pp.options[0].OptionID
	}
	reply := map[string]any{"outcome": map[string]any{"outcome": "selected", "optionId": optID}}
	if len(updatedInput) > 0 && string(updatedInput) != "null" {
		reply["_meta"] = map[string]any{"updatedInput": updatedInput}
	}
	if setMode != "" {
		b.postConfigRPC(func() {
			b.applyPermissionModeRPC(setMode)
			b.runOnLoop(func() {
				b.emitModeStatus()
				_ = b.acp.reply(pp.rpcID, reply)
			})
		})
		return
	}
	_ = b.acp.reply(pp.rpcID, reply)
}

func (b *bridge) replyPermissionDeny(pp *pendingPrompt, interrupt bool, message string) {
	var outcome map[string]any
	if interrupt {
		outcome = map[string]any{"outcome": "cancelled"}
	} else if rejID := pickPermOption(pp.options, "reject_once", "reject_always"); rejID != "" {
		outcome = map[string]any{"outcome": "selected", "optionId": rejID}
	} else {
		outcome = map[string]any{"outcome": "cancelled"}
	}
	reply := map[string]any{"outcome": outcome}
	if msg := strings.TrimSpace(message); msg != "" {
		reply["_meta"] = map[string]any{"message": msg}
	}
	_ = b.acp.reply(pp.rpcID, reply)
}

func parseUpdatedPermissions(raws []json.RawMessage) (setMode string, hasAllowAlways bool) {
	for _, r := range raws {
		var item struct {
			Type string `json:"type"`
			Mode string `json:"mode"`
		}
		if json.Unmarshal(r, &item) != nil {
			continue
		}
		if item.Type == "setMode" && item.Mode != "" {
			setMode = item.Mode
		} else if item.Type != "" {
			hasAllowAlways = true
		}
	}
	return setMode, hasAllowAlways
}

func matchAnswerOption(opts []acpPermOpt, updatedInput json.RawMessage) string {
	if len(opts) == 0 || len(updatedInput) == 0 {
		return ""
	}
	var inp struct {
		Answers map[string]string `json:"answers"`
	}
	if json.Unmarshal(updatedInput, &inp) != nil || len(inp.Answers) != 1 {
		return ""
	}
	var ans string
	for _, v := range inp.Answers {
		ans = strings.TrimSpace(v)
	}
	if ans == "" {
		return ""
	}
	for _, o := range opts {
		if strings.EqualFold(o.OptionID, ans) || strings.EqualFold(strings.TrimSpace(o.Name), ans) {
			return o.OptionID
		}
	}
	return ""
}

func findPermOption(opts []acpPermOpt, kinds ...string) *acpPermOpt {
	for _, want := range kinds {
		for i := range opts {
			if opts[i].Kind == want && opts[i].OptionID != "" {
				return &opts[i]
			}
		}
	}
	return nil
}

func metaAgentID(meta map[string]any) string {
	for _, k := range []string{"agentId", "agent_id", "subagentId", "subagent_id"} {
		if s, ok := meta[k].(string); ok && strings.TrimSpace(s) != "" {
			return strings.TrimSpace(s)
		}
	}
	return ""
}

func isToolDenied(toolName string, denied []string) bool {
	for _, rule := range denied {
		if rule == toolName || strings.HasPrefix(rule, toolName+"(") {
			return true
		}
	}
	return false
}

// cancelReasonNewMessage 是撤回确认时 control_cancel_request 带的 reason（同 conv.CancelReasonNewMessage）：用户发了新消息。
const cancelReasonNewMessage = "new_message"

func (b *bridge) cancelPendingPrompts(all bool) {
	b.cancelPendingPromptsFor(all, "")
}

// cancelPendingPromptsFor 撤回挂着的确认：all 为假时只撤协调者自己的（子代理发起的留着）；reason 非空时随撤回通知带上。
func (b *bridge) cancelPendingPromptsFor(all bool, reason string) {
	var kept []*pendingPrompt
	var toCancel []*pendingPrompt
	for _, pp := range b.prompts {
		if all || pp.agentID == "" {
			toCancel = append(toCancel, pp)
		} else {
			kept = append(kept, pp)
		}
	}
	b.prompts = kept

	for _, pp := range toCancel {
		if pp.kind == "elicitation" {
			_ = b.acp.reply(pp.rpcID, map[string]any{"action": "cancel"})
		} else {
			_ = b.acp.reply(pp.rpcID, map[string]any{"outcome": map[string]any{"outcome": "cancelled"}})
		}
		ev := map[string]any{"type": "control_cancel_request", "request_id": pp.reqID}
		if reason != "" {
			ev["reason"] = reason
		}
		b.emit(ev)
	}
}

func (b *bridge) hasCoordinatorPendingPrompt() bool {
	for _, pp := range b.prompts {
		if pp.agentID == "" {
			return true
		}
	}
	return false
}

func (b *bridge) pendingPermissionSnapshot() []json.RawMessage {
	out := []json.RawMessage{}
	for _, pp := range b.prompts {
		out = append(out, pp.wireLine)
	}
	return out
}

func pickPermOption(opts []acpPermOpt, kinds ...string) string {
	if opt := findPermOption(opts, kinds...); opt != nil {
		return opt.OptionID
	}
	return ""
}

func normalizeInputObj(raw json.RawMessage) json.RawMessage {
	trimmed := strings.TrimSpace(string(raw))
	if strings.HasPrefix(trimmed, "{") {
		return raw
	}
	return json.RawMessage(`{}`)
}

// formatAutoReviewReason 从 agy 1.5.25+ 的 _meta.antigravity.autoReview 中提取升级确认原因。
func formatAutoReviewReason(meta map[string]any) string {
	ag, _ := meta["antigravity"].(map[string]any)
	ar, _ := ag["autoReview"].(map[string]any)
	if len(ar) == 0 {
		return ""
	}
	mode := trimmedMetaString(ar, "mode")
	decision := trimmedMetaString(ar, "decision")
	directReason := firstMetaString(ar, "reason", "message")

	var triggerReason, triggerType, triggerTarget string
	switch trig := ar["trigger"].(type) {
	case string:
		triggerType = strings.TrimSpace(trig)
	case map[string]any:
		triggerReason = firstMetaString(trig, "reason", "message", "detail")
		triggerType = trimmedMetaString(trig, "type")
		triggerTarget = firstMetaString(trig, "rule", "path", "command", "tool")
	}

	var detail string
	switch {
	case triggerReason != "":
		detail = triggerReason
	case directReason != "":
		detail = directReason
	case triggerType != "":
		detail = strings.ReplaceAll(triggerType, "_", " ")
		if triggerTarget != "" {
			detail += " (" + triggerTarget + ")"
		}
	case decision != "":
		detail = decision
	default:
		return ""
	}
	if mode != "" && !strings.Contains(detail, mode) {
		return mode + ": " + detail
	}
	return detail
}

func trimmedMetaString(m map[string]any, key string) string {
	s, _ := m[key].(string)
	return strings.TrimSpace(s)
}

func firstMetaString(m map[string]any, keys ...string) string {
	for _, k := range keys {
		if s := trimmedMetaString(m, k); s != "" {
			return s
		}
	}
	return ""
}
