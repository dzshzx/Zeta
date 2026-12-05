package codexbridge

import (
	"cmp"
	"encoding/json"
	"slices"
	"strconv"
	"strings"
)

type cmdApprovalParams struct {
	ThreadID string `json:"threadId"`
	TurnID   string `json:"turnId"`
	ItemID   string `json:"itemId"`
	Command  string `json:"command"`
	Cwd      string `json:"cwd"`
	Reason   string `json:"reason"`
}

type fileChangeApprovalParams struct {
	ThreadID  string `json:"threadId"`
	TurnID    string `json:"turnId"`
	ItemID    string `json:"itemId"`
	GrantRoot string `json:"grantRoot"`
	Reason    string `json:"reason"`
}

type permApprovalParams struct {
	ThreadID    string          `json:"threadId"`
	TurnID      string          `json:"turnId"`
	ItemID      string          `json:"itemId"`
	Cwd         string          `json:"cwd"`
	Reason      string          `json:"reason"`
	Permissions json.RawMessage `json:"permissions"`
}

type userInputQuestion struct {
	ID       string `json:"id"`
	Header   string `json:"header"`
	Question string `json:"question"`
	IsOther  bool   `json:"isOther"`
	IsSecret bool   `json:"isSecret"`
	Options  []struct {
		Label       string `json:"label"`
		Description string `json:"description"`
	} `json:"options"`
}

type userInputParams struct {
	ThreadID  string              `json:"threadId"`
	TurnID    string              `json:"turnId"`
	ItemID    string              `json:"itemId"`
	Questions []userInputQuestion `json:"questions"`
}

type mcpElicitationParams struct {
	ServerName      string          `json:"serverName"`
	Message         string          `json:"message"`
	Mode            string          `json:"mode"`
	URL             string          `json:"url"`
	RequestedSchema json.RawMessage `json:"requestedSchema"`
}

type pendingPrompt struct {
	reqID       string
	rpcID       json.RawMessage
	kind        string // "command" | "fileChange" | "permissions" | "userInput" | "elicitation"
	permissions json.RawMessage
	questions   []userInputQuestion
	wireLine    json.RawMessage
}

func (b *bridge) handleServerRequest(rpcID json.RawMessage, method string, params json.RawMessage) {
	switch method {
	case "item/commandExecution/requestApproval":
		b.onCommandApproval(rpcID, params)
	case "item/fileChange/requestApproval":
		b.onFileChangeApproval(rpcID, params)
	case "item/permissions/requestApproval":
		b.onPermissionsApproval(rpcID, params)
	case "item/tool/requestUserInput":
		b.onRequestUserInput(rpcID, params)
	case "mcpServer/elicitation/request":
		b.onElicitationRequest(rpcID, params)
	default:
		_ = b.rpc.replyError(rpcID, -32601, "Method not found: "+method)
	}
}

func (b *bridge) onCommandApproval(rpcID json.RawMessage, rawParams json.RawMessage) {
	var p cmdApprovalParams
	if json.Unmarshal(rawParams, &p) != nil {
		_ = b.rpc.replyError(rpcID, -32602, "Invalid params")
		return
	}
	if isToolDenied("exec_command", b.deniedTools) {
		_ = b.rpc.reply(rpcID, map[string]any{"decision": "decline"})
		return
	}
	b.promptSeq++
	reqID := "codex-perm-" + strconv.Itoa(b.promptSeq)
	input := map[string]any{"command": p.Command}
	if p.Cwd != "" {
		input["cwd"] = p.Cwd
	}
	reqBody := map[string]any{
		"subtype":     "can_use_tool",
		"tool_name":   "exec_command",
		"tool_use_id": p.ItemID,
		"input":       input,
		"permission_suggestions": []any{
			map[string]any{
				"type":        "addRules",
				"behavior":    "allow",
				"destination": "session",
				"rules":       []any{map[string]any{"toolName": "exec_command"}},
			},
		},
	}
	if strings.TrimSpace(p.Reason) != "" {
		reqBody["decision_reason"] = p.Reason
	}
	b.registerPrompt(&pendingPrompt{reqID: reqID, rpcID: rpcID, kind: "command"}, reqBody)
}

func (b *bridge) onFileChangeApproval(rpcID json.RawMessage, rawParams json.RawMessage) {
	var p fileChangeApprovalParams
	if json.Unmarshal(rawParams, &p) != nil {
		_ = b.rpc.replyError(rpcID, -32602, "Invalid params")
		return
	}
	if isToolDenied("file_change", b.deniedTools) {
		_ = b.rpc.reply(rpcID, map[string]any{"decision": "decline"})
		return
	}
	// acceptEdits 模式下文件修改审批自动放行，命令执行仍走交互审批。
	if normalizePermissionMode(b.userMode) == "acceptEdits" {
		_ = b.rpc.reply(rpcID, map[string]any{"decision": "accept"})
		return
	}
	b.promptSeq++
	reqID := "codex-perm-" + strconv.Itoa(b.promptSeq)
	input := map[string]any{}
	if p.GrantRoot != "" {
		input["path"] = p.GrantRoot
	}
	reqBody := map[string]any{
		"subtype":     "can_use_tool",
		"tool_name":   "file_change",
		"tool_use_id": p.ItemID,
		"input":       input,
		"permission_suggestions": []any{
			map[string]any{
				"type":        "addRules",
				"behavior":    "allow",
				"destination": "session",
				"rules":       []any{map[string]any{"toolName": "file_change"}},
			},
		},
	}
	if strings.TrimSpace(p.Reason) != "" {
		reqBody["decision_reason"] = p.Reason
	}
	b.registerPrompt(&pendingPrompt{reqID: reqID, rpcID: rpcID, kind: "fileChange"}, reqBody)
}

func (b *bridge) onPermissionsApproval(rpcID json.RawMessage, rawParams json.RawMessage) {
	var p permApprovalParams
	if json.Unmarshal(rawParams, &p) != nil {
		_ = b.rpc.replyError(rpcID, -32602, "Invalid params")
		return
	}
	b.promptSeq++
	reqID := "codex-perm-" + strconv.Itoa(b.promptSeq)
	input := map[string]any{"cwd": p.Cwd}
	if len(p.Permissions) > 0 {
		input["permissions"] = p.Permissions
	}
	reqBody := map[string]any{
		"subtype":     "can_use_tool",
		"tool_name":   "exec_command",
		"tool_use_id": p.ItemID,
		"input":       input,
	}
	if strings.TrimSpace(p.Reason) != "" {
		reqBody["decision_reason"] = p.Reason
	}
	b.registerPrompt(&pendingPrompt{reqID: reqID, rpcID: rpcID, kind: "permissions", permissions: p.Permissions}, reqBody)
}

func (b *bridge) onRequestUserInput(rpcID json.RawMessage, rawParams json.RawMessage) {
	var p userInputParams
	if json.Unmarshal(rawParams, &p) != nil {
		_ = b.rpc.replyError(rpcID, -32602, "Invalid params")
		return
	}
	b.promptSeq++
	reqID := "codex-ask-" + strconv.Itoa(b.promptSeq)
	qs := make([]map[string]any, 0, len(p.Questions))
	for _, q := range p.Questions {
		opts := make([]map[string]any, 0, len(q.Options))
		for _, o := range q.Options {
			opts = append(opts, map[string]any{
				"label":       o.Label,
				"description": o.Description,
			})
		}
		qs = append(qs, map[string]any{
			"id":          q.ID,
			"header":      q.Header,
			"question":    q.Question,
			"options":     opts,
			"multiSelect": false,
		})
	}
	reqBody := map[string]any{
		"subtype":     "can_use_tool",
		"tool_name":   "AskUserQuestion",
		"tool_use_id": p.ItemID,
		"input":       map[string]any{"questions": qs},
	}
	b.registerPrompt(&pendingPrompt{reqID: reqID, rpcID: rpcID, kind: "userInput", questions: p.Questions}, reqBody)
}

func (b *bridge) onElicitationRequest(rpcID json.RawMessage, rawParams json.RawMessage) {
	var p mcpElicitationParams
	if json.Unmarshal(rawParams, &p) != nil {
		_ = b.rpc.replyError(rpcID, -32602, "Invalid params")
		return
	}
	b.promptSeq++
	reqID := "codex-elicit-" + strconv.Itoa(b.promptSeq)
	reqBody := map[string]any{
		"subtype":         "elicitation",
		"mcp_server_name": cmp.Or(strings.TrimSpace(p.ServerName), "Codex"),
		"message":         p.Message,
		"mode":            p.Mode,
		"url":             p.URL,
	}
	if len(p.RequestedSchema) > 0 {
		reqBody["requested_schema"] = p.RequestedSchema
	}
	b.registerPrompt(&pendingPrompt{reqID: reqID, rpcID: rpcID, kind: "elicitation"}, reqBody)
}

func (b *bridge) registerPrompt(pp *pendingPrompt, reqBody map[string]any) {
	wireMap := map[string]any{"type": "control_request", "request_id": pp.reqID, "request": reqBody}
	wireBytes, _ := json.Marshal(wireMap)
	pp.wireLine = wireBytes
	b.prompts = append(b.prompts, pp)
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
	switch pp.kind {
	case "elicitation":
		var el struct {
			Action  string          `json:"action"`
			Content json.RawMessage `json:"content"`
		}
		_ = json.Unmarshal(resp, &el)
		res := map[string]any{"action": cmp.Or(el.Action, "cancel")}
		if len(el.Content) > 0 {
			res["content"] = el.Content
		}
		_ = b.rpc.reply(pp.rpcID, res)
		return
	case "userInput":
		b.replyUserInput(pp, resp)
		return
	}

	var perm struct {
		Behavior           string            `json:"behavior"`
		UpdatedPermissions []json.RawMessage `json:"updatedPermissions"`
		Interrupt          bool              `json:"interrupt"`
	}
	_ = json.Unmarshal(resp, &perm)
	setMode, hasAllowAlways := parseUpdatedPermissions(perm.UpdatedPermissions)
	if setMode != "" && validPermissionMode(setMode) {
		b.userMode = setMode
		b.emitModeStatus()
	}

	if pp.kind == "permissions" {
		if perm.Behavior == "allow" {
			scope := "turn"
			if hasAllowAlways {
				scope = "session"
			}
			res := map[string]any{"permissions": pp.permissions, "scope": scope}
			if len(pp.permissions) == 0 {
				res["permissions"] = map[string]any{}
			}
			_ = b.rpc.reply(pp.rpcID, res)
		} else {
			_ = b.rpc.reply(pp.rpcID, map[string]any{"permissions": map[string]any{}})
		}
		return
	}

	// command / fileChange
	if perm.Behavior == "allow" {
		decision := "accept"
		if hasAllowAlways {
			decision = "acceptForSession"
		}
		_ = b.rpc.reply(pp.rpcID, map[string]any{"decision": decision})
		return
	}
	decision := "decline"
	if perm.Interrupt {
		decision = "cancel"
	}
	_ = b.rpc.reply(pp.rpcID, map[string]any{"decision": decision})
}

func (b *bridge) replyUserInput(pp *pendingPrompt, resp json.RawMessage) {
	var perm struct {
		Behavior     string          `json:"behavior"`
		UpdatedInput json.RawMessage `json:"updatedInput"`
	}
	_ = json.Unmarshal(resp, &perm)
	answers := map[string]any{}
	if perm.Behavior == "allow" && len(perm.UpdatedInput) > 0 {
		var inp struct {
			Answers map[string]string `json:"answers"`
		}
		if json.Unmarshal(perm.UpdatedInput, &inp) == nil {
			for _, q := range pp.questions {
				val := ""
				if v, ok := inp.Answers[q.ID]; ok {
					val = v
				} else if v, ok := inp.Answers[q.Question]; ok {
					val = v
				}
				if val != "" {
					answers[q.ID] = map[string]any{"answers": []string{val}}
				}
			}
			// 若问答键与问题列表不完全匹配，保留原始键值兜底
			if len(answers) == 0 {
				for k, v := range inp.Answers {
					if v != "" {
						answers[k] = map[string]any{"answers": []string{v}}
					}
				}
			}
		}
	}
	_ = b.rpc.reply(pp.rpcID, map[string]any{"answers": answers})
}

func (b *bridge) cancelPendingPrompts() {
	if len(b.prompts) == 0 {
		return
	}
	list := b.prompts
	b.prompts = nil
	for _, pp := range list {
		b.emit(map[string]any{"type": "control_cancel_request", "request_id": pp.reqID})
		switch pp.kind {
		case "elicitation":
			_ = b.rpc.reply(pp.rpcID, map[string]any{"action": "cancel"})
		case "userInput":
			_ = b.rpc.reply(pp.rpcID, map[string]any{"answers": map[string]any{}})
		case "permissions":
			_ = b.rpc.reply(pp.rpcID, map[string]any{"permissions": map[string]any{}})
		default:
			_ = b.rpc.reply(pp.rpcID, map[string]any{"decision": "cancel"})
		}
	}
}

func (b *bridge) pendingPermissionSnapshot() []json.RawMessage {
	out := make([]json.RawMessage, 0, len(b.prompts))
	for _, pp := range b.prompts {
		if len(pp.wireLine) > 0 {
			out = append(out, pp.wireLine)
		}
	}
	return out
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

func isToolDenied(toolName string, denied []string) bool {
	for _, rule := range denied {
		if rule == toolName || strings.HasPrefix(rule, toolName+"(") {
			return true
		}
	}
	return false
}
