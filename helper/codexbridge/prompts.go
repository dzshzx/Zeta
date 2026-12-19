package codexbridge

import (
	"cmp"
	"encoding/json"
	"strings"

	"github.com/dzshzx/Zeta/helper/bridgekit"
	"github.com/dzshzx/Zeta/helper/codexitem"
	"github.com/dzshzx/Zeta/helper/harnessdef"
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
	Meta            struct {
		// ApprovalKind 是 mcp_tool_call 时这不是服务器要用户填的表单，是 Codex 问能不能调这个 MCP 工具
		ApprovalKind string `json:"codex_approval_kind"`
		ToolName     string `json:"tool_name"`
	} `json:"_meta"`
}

type pendingPrompt struct {
	agentID, turnID string
	rpcID           json.RawMessage
	kind            string
	permissions     json.RawMessage
	questions       []userInputQuestion
	async           []codexitem.AsyncQuestion
	itemID          string
}

func (b *bridge) handleServerRequest(rpcID json.RawMessage, method string, params json.RawMessage) {
	if len(b.titleThreads) > 0 {
		if _, ok := b.titleThreads[threadIDFromParams(params)]; ok {
			_ = b.rpc.ReplyError(rpcID, -32601, "interactive request disabled for title generation")
			return
		}
	}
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
		_ = b.rpc.ReplyError(rpcID, -32601, "Method not found: "+method)
	}
}

func (b *bridge) registerPermissionPrompt(rpcID, rawParams json.RawMessage, kind, toolName, itemID, reason string, input map[string]any, suggestAllow bool, perms json.RawMessage) {
	reqID := b.ids.Next("codex-perm-")
	reqBody := map[string]any{
		"subtype":     "can_use_tool",
		"tool_name":   toolName,
		"tool_use_id": itemID,
		"input":       input,
	}
	if suggestAllow {
		reqBody["permission_suggestions"] = []any{
			map[string]any{
				"type":        "addRules",
				"behavior":    "allow",
				"destination": "session",
				"rules":       []any{map[string]any{"toolName": toolName}},
			},
		}
	}
	if strings.TrimSpace(reason) != "" {
		reqBody["decision_reason"] = reason
	}
	b.registerPrompt(reqID, rawParams, reqBody, pendingPrompt{rpcID: rpcID, kind: kind, permissions: perms})
}

func (b *bridge) registerPrompt(reqID string, rawParams json.RawMessage, reqBody map[string]any, pp pendingPrompt) {
	if agent := b.otherThread(rawParams); agent != "" {
		reqBody["agent_id"] = agent
		var ids struct {
			TurnID string `json:"turnId"`
		}
		_ = json.Unmarshal(rawParams, &ids)
		pp.agentID, pp.turnID = agent, ids.TurnID
	}
	b.prompts.Register(reqID, reqBody, pp, b.EmitRaw)
}

func (b *bridge) onCommandApproval(rpcID json.RawMessage, rawParams json.RawMessage) {
	var p cmdApprovalParams
	if json.Unmarshal(rawParams, &p) != nil {
		_ = b.rpc.ReplyError(rpcID, -32602, "Invalid params")
		return
	}
	if isToolDenied("exec_command", b.deniedTools) {
		_ = b.rpc.Reply(rpcID, map[string]any{"decision": "decline"})
		return
	}
	input := map[string]any{"command": codexitem.Unwrap(p.Command)}
	if p.Cwd != "" {
		input["cwd"] = p.Cwd
	}
	b.registerPermissionPrompt(rpcID, rawParams, "command", "exec_command", p.ItemID, p.Reason, input, true, nil)
}

func (b *bridge) onFileChangeApproval(rpcID json.RawMessage, rawParams json.RawMessage) {
	var p fileChangeApprovalParams
	if json.Unmarshal(rawParams, &p) != nil {
		_ = b.rpc.ReplyError(rpcID, -32602, "Invalid params")
		return
	}
	if b.readOnly.Load() || isToolDenied("file_change", b.deniedTools) {
		_ = b.rpc.Reply(rpcID, map[string]any{"decision": "decline"})
		return
	}
	input := map[string]any{}
	if p.GrantRoot != "" {
		input["path"] = p.GrantRoot
	}
	b.registerPermissionPrompt(rpcID, rawParams, "fileChange", "file_change", p.ItemID, p.Reason, input, true, nil)
}

func (b *bridge) onPermissionsApproval(rpcID json.RawMessage, rawParams json.RawMessage) {
	var p permApprovalParams
	if json.Unmarshal(rawParams, &p) != nil {
		_ = b.rpc.ReplyError(rpcID, -32602, "Invalid params")
		return
	}
	if b.readOnly.Load() || isToolDenied("permissions", b.deniedTools) || isToolDenied("exec_command", b.deniedTools) {
		_ = b.rpc.Reply(rpcID, map[string]any{"permissions": map[string]any{}})
		return
	}
	input := map[string]any{"cwd": p.Cwd}
	if len(p.Permissions) > 0 {
		input["permissions"] = p.Permissions
	}
	b.registerPermissionPrompt(rpcID, rawParams, "permissions", "exec_command", p.ItemID, p.Reason, input, false, p.Permissions)
}

func (b *bridge) onRequestUserInput(rpcID json.RawMessage, rawParams json.RawMessage) {
	var p userInputParams
	if json.Unmarshal(rawParams, &p) != nil {
		_ = b.rpc.ReplyError(rpcID, -32602, "Invalid params")
		return
	}
	reqID := b.ids.Next("codex-ask-")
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
		"no_clarify":  true,
		"input":       map[string]any{"questions": qs},
	}
	b.registerPrompt(reqID, rawParams, reqBody, pendingPrompt{rpcID: rpcID, kind: "userInput", questions: p.Questions})
}

func (b *bridge) onElicitationRequest(rpcID json.RawMessage, rawParams json.RawMessage) {
	var p mcpElicitationParams
	if json.Unmarshal(rawParams, &p) != nil {
		_ = b.rpc.ReplyError(rpcID, -32602, "Invalid params")
		return
	}
	if isElicitationDenied(p, b.deniedTools) {
		_ = b.rpc.Reply(rpcID, map[string]any{"action": "decline"})
		return
	}
	if p.Meta.ApprovalKind == "mcp_tool_call" && b.otherThread(rawParams) == "" && !b.readOnly.Load() && b.autoAccept.Load() {
		_ = b.rpc.Reply(rpcID, map[string]any{"action": "accept", "content": map[string]any{}})
		return
	}
	reqID := b.ids.Next("codex-elicit-")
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
	b.registerPrompt(reqID, rawParams, reqBody, pendingPrompt{rpcID: rpcID, kind: "elicitation"})
}

func (b *bridge) handlePromptResponse(reqID string, resp json.RawMessage) {
	reg, ok := b.prompts.Take(reqID)
	if !ok {
		var answer codexitem.AsyncAnswer
		if json.Unmarshal(resp, &answer) == nil && answer.UUID != "" {
			b.cancelAnswer(answer.UUID)
		}
		return
	}
	pp := &reg.Data
	switch pp.kind {
	case "async":
		b.EmitPromptCancel(reqID, "")
		b.steerAnswer(pp.async, resp)
		return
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
		_ = b.rpc.Reply(pp.rpcID, res)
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
	setMode, hasAllowAlways := bridgekit.ParseUpdatedPermissions(perm.UpdatedPermissions)
	if b.readOnly.Load() {
		setMode = ""
		hasAllowAlways = false
	}
	if setMode != "" {
		if mode, ok := harnessdef.NormalizeCodexMode(setMode); ok {
			b.userMode = mode
			b.emitModeStatus()
		}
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
			_ = b.rpc.Reply(pp.rpcID, res)
		} else {
			_ = b.rpc.Reply(pp.rpcID, map[string]any{"permissions": map[string]any{}})
		}
		return
	}

	// command / fileChange
	if perm.Behavior == "allow" {
		decision := "accept"
		if hasAllowAlways {
			decision = "acceptForSession"
		}
		_ = b.rpc.Reply(pp.rpcID, map[string]any{"decision": decision})
		return
	}
	decision := "decline"
	if perm.Interrupt {
		decision = "cancel"
	}
	_ = b.rpc.Reply(pp.rpcID, map[string]any{"decision": decision})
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
			if len(answers) == 0 {
				for k, v := range inp.Answers {
					if v != "" {
						answers[k] = map[string]any{"answers": []string{v}}
					}
				}
			}
		}
	}
	_ = b.rpc.Reply(pp.rpcID, map[string]any{"answers": answers})
}

func (b *bridge) cancelPendingPrompts() {
	b.cancelPrompts(b.prompts.DrainAll())
}

// 子轮和主轮共用同一连接。单独结束一轮只收回对应线程的请求，不能代答另一边的审批。
func (b *bridge) cancelAgentPrompts(agentID, turnID string) {
	b.cancelPrompts(b.prompts.TakeWhere(func(p pendingPrompt) bool {
		return p.agentID == agentID && (turnID == "" || p.turnID == "" || p.turnID == turnID)
	}))
}

func (b *bridge) cancelPrompts(list []bridgekit.RegisteredPrompt[pendingPrompt]) {
	for _, reg := range list {
		pp := reg.Data
		b.EmitPromptCancel(reg.ReqID, "")
		switch pp.kind {
		case "async":
			continue
		case "elicitation":
			_ = b.rpc.Reply(pp.rpcID, map[string]any{"action": "cancel"})
		case "userInput":
			_ = b.rpc.Reply(pp.rpcID, map[string]any{"answers": map[string]any{}})
		case "permissions":
			_ = b.rpc.Reply(pp.rpcID, map[string]any{"permissions": map[string]any{}})
		default:
			_ = b.rpc.Reply(pp.rpcID, map[string]any{"decision": "cancel"})
		}
	}
}

func isElicitationDenied(p mcpElicitationParams, denied []string) bool {
	if len(denied) == 0 {
		return false
	}
	if isToolDenied("elicitation", denied) {
		return true
	}
	srv := strings.TrimSpace(p.ServerName)
	tool := strings.TrimSpace(p.Meta.ToolName)
	if srv != "" {
		mcpPrefix := "mcp__" + srv
		if isToolDenied(mcpPrefix, denied) {
			return true
		}
		if tool != "" && isToolDenied(mcpPrefix+"__"+tool, denied) {
			return true
		}
	}
	return tool != "" && isToolDenied(tool, denied)
}

func isToolDenied(toolName string, denied []string) bool {
	for _, rule := range denied {
		rule = strings.TrimSpace(rule)
		if rule == "" {
			continue
		}
		if rule == toolName || strings.HasPrefix(rule, toolName+"(") {
			return true
		}
		if prefix, ok := strings.CutSuffix(rule, "*"); ok && strings.HasPrefix(toolName, prefix) {
			return true
		}
		if strings.HasPrefix(rule, "mcp__") && strings.HasPrefix(toolName, rule+"__") {
			return true
		}
	}
	return false
}
