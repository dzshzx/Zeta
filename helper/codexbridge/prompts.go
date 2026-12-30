package codexbridge

import (
	"cmp"
	"encoding/json"
	"slices"
	"strings"

	"github.com/dzshzx/Zeta/helper/bridgekit"
	"github.com/dzshzx/Zeta/helper/bridgeproto"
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
	inRaw, _ := json.Marshal(input)
	var opts []bridgeproto.PermissionOption
	if suggestAllow {
		opts = []bridgeproto.PermissionOption{
			{OptionID: "accept", Name: "Allow once", Kind: bridgeproto.PermissionAllowOnce},
			{OptionID: "acceptForSession", Name: "Allow for session", Kind: bridgeproto.PermissionAllowAlways},
			{OptionID: "decline", Name: "Decline", Kind: bridgeproto.PermissionRejectOnce},
		}
	}
	body := bridgeproto.PermissionRequestBody{
		RequestID:      reqID,
		ToolCallID:     itemID,
		ToolName:       toolName,
		Input:          inRaw,
		DecisionReason: strings.TrimSpace(reason),
		Options:        opts,
		RequestedPerms: slices.Clone(perms),
	}
	pp := pendingPrompt{rpcID: rpcID, kind: kind, permissions: perms}
	if agent := b.otherThread(rawParams); agent != "" {
		body.AgentID = agent
		var ids struct {
			TurnID string `json:"turnId"`
		}
		_ = json.Unmarshal(rawParams, &ids)
		pp.agentID, pp.turnID = agent, ids.TurnID
	}
	wire := b.encodeBusFrame(bridgeproto.Header{}, body)
	b.prompts.Register(reqID, wire, pp)
	b.emitBus(bridgeproto.Header{}, body)
}

func (b *bridge) onCommandApproval(rpcID json.RawMessage, rawParams json.RawMessage) {
	var p cmdApprovalParams
	if json.Unmarshal(rawParams, &p) != nil {
		_ = b.rpc.ReplyError(rpcID, -32602, "Invalid params")
		return
	}
	input := map[string]any{"command": codexitem.Unwrap(p.Command)}
	if p.Cwd != "" {
		input["cwd"] = p.Cwd
	}
	if bridgekit.MatchToolRule("exec_command", input, b.deniedTools) {
		_ = b.rpc.Reply(rpcID, map[string]any{"decision": "decline"})
		return
	}
	b.registerPermissionPrompt(rpcID, rawParams, "command", "exec_command", p.ItemID, p.Reason, input, true, nil)
}

func (b *bridge) onFileChangeApproval(rpcID json.RawMessage, rawParams json.RawMessage) {
	var p fileChangeApprovalParams
	if json.Unmarshal(rawParams, &p) != nil {
		_ = b.rpc.ReplyError(rpcID, -32602, "Invalid params")
		return
	}
	input := map[string]any{}
	if p.GrantRoot != "" {
		input["path"] = p.GrantRoot
	}
	if b.readOnly.Load() || bridgekit.MatchToolRule("file_change", input, b.deniedTools) {
		_ = b.rpc.Reply(rpcID, map[string]any{"decision": "decline"})
		return
	}
	if b.opts.WorktreeRoot != "" && strings.TrimSpace(p.GrantRoot) != "" &&
		!bridgekit.ResolveWithinRoot(b.opts.WorktreeRoot, b.opts.Cwd, p.GrantRoot) {
		_ = b.rpc.Reply(rpcID, map[string]any{"decision": "decline"})
		return
	}
	b.registerPermissionPrompt(rpcID, rawParams, "fileChange", "file_change", p.ItemID, p.Reason, input, true, nil)
}

func (b *bridge) onPermissionsApproval(rpcID json.RawMessage, rawParams json.RawMessage) {
	var p permApprovalParams
	if json.Unmarshal(rawParams, &p) != nil {
		_ = b.rpc.ReplyError(rpcID, -32602, "Invalid params")
		return
	}
	input := map[string]any{"cwd": p.Cwd}
	if len(p.Permissions) > 0 {
		input["permissions"] = p.Permissions
	}
	if b.readOnly.Load() ||
		bridgekit.MatchToolRule("permissions", input, b.deniedTools) ||
		bridgekit.MatchToolRule("exec_command", input, b.deniedTools) {
		_ = b.rpc.Reply(rpcID, map[string]any{"permissions": map[string]any{}})
		return
	}
	if b.opts.WorktreeRoot != "" && permissionsExceedWorktreeRoot(p.Permissions, b.opts.WorktreeRoot, cmp.Or(p.Cwd, b.opts.Cwd)) {
		_ = b.rpc.Reply(rpcID, map[string]any{"permissions": map[string]any{}})
		return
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
	inRaw, _ := json.Marshal(map[string]any{"questions": qs})
	body := bridgeproto.PermissionRequestBody{
		RequestID:  reqID,
		ToolCallID: p.ItemID,
		ToolName:   "AskUserQuestion",
		NoClarify:  true,
		Input:      inRaw,
	}
	pp := pendingPrompt{rpcID: rpcID, kind: "userInput", questions: p.Questions}
	if agent := b.otherThread(rawParams); agent != "" {
		body.AgentID = agent
		var ids struct {
			TurnID string `json:"turnId"`
		}
		_ = json.Unmarshal(rawParams, &ids)
		pp.agentID, pp.turnID = agent, ids.TurnID
	}
	wire := b.encodeBusFrame(bridgeproto.Header{}, body)
	b.prompts.Register(reqID, wire, pp)
	b.emitBus(bridgeproto.Header{}, body)
}

func (b *bridge) onElicitationRequest(rpcID json.RawMessage, rawParams json.RawMessage) {
	var p mcpElicitationParams
	if json.Unmarshal(rawParams, &p) != nil {
		_ = b.rpc.ReplyError(rpcID, -32602, "Invalid params")
		return
	}
	if bridgekit.MatchElicitationRule(p.ServerName, p.Meta.ToolName, p.Mode, p.URL, b.deniedTools) {
		_ = b.rpc.Reply(rpcID, map[string]any{"action": "decline"})
		return
	}
	if p.Meta.ApprovalKind == "mcp_tool_call" && b.otherThread(rawParams) == "" && !b.readOnly.Load() && b.autoAccept.Load() {
		_ = b.rpc.Reply(rpcID, map[string]any{"action": "accept", "content": map[string]any{}})
		return
	}
	reqID := b.ids.Next("codex-elicit-")
	body := bridgeproto.ElicitationRequestBody{
		RequestID:       reqID,
		ServerName:      cmp.Or(strings.TrimSpace(p.ServerName), "Codex"),
		Message:         p.Message,
		Mode:            p.Mode,
		URL:             p.URL,
		RequestedSchema: slices.Clone(p.RequestedSchema),
		ApprovalKind:    p.Meta.ApprovalKind,
		ToolName:        p.Meta.ToolName,
	}
	pp := pendingPrompt{rpcID: rpcID, kind: "elicitation"}
	if agent := b.otherThread(rawParams); agent != "" {
		body.AgentID = agent
		var ids struct {
			TurnID string `json:"turnId"`
		}
		_ = json.Unmarshal(rawParams, &ids)
		pp.agentID, pp.turnID = agent, ids.TurnID
	}
	wire := b.encodeBusFrame(bridgeproto.Header{}, body)
	b.prompts.Register(reqID, wire, pp)
	b.emitBus(bridgeproto.Header{}, body)
}

func (b *bridge) handleElicitationResponse(resp bridgeproto.ElicitationResponseBody) {
	bridgekit.ReplyElicitationResponse(&b.prompts, &b.bus, b.rpc, func(pp *pendingPrompt) (json.RawMessage, string) {
		return pp.rpcID, pp.agentID
	}, resp, nil)
}

func (b *bridge) handlePermissionResponse(resp bridgeproto.PermissionResponseBody) {
	reg, ok := b.prompts.Take(resp.RequestID)
	if !ok {
		if len(resp.UpdatedInput) > 0 {
			var answer codexitem.AsyncAnswer
			if json.Unmarshal(resp.UpdatedInput, &answer) == nil && answer.UUID != "" {
				b.cancelAnswer(answer.UUID)
			}
		}
		return
	}
	pp := &reg.Data
	b.emitPromptCancel(resp.RequestID, "", pp.agentID)
	switch pp.kind {
	case "async":
		b.steerAnswer(pp.async, resp.UpdatedInput)
		return
	case "userInput":
		b.replyUserInput(pp, resp)
		return
	}

	setMode := resp.SetMode
	hasAllowAlways := resp.Scope == "always" || resp.Scope == "session" || resp.OptionID == "acceptForSession"
	allow := resp.Behavior == "allow" || resp.OptionID == "accept" || resp.OptionID == "acceptForSession"
	if resp.Outcome == "cancelled" || resp.OptionID == "decline" || resp.OptionID == "cancel" {
		allow = false
	}
	if resp.Behavior == "deny" {
		allow = false
		hasAllowAlways = false
	}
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
		if allow {
			scope := "turn"
			if hasAllowAlways {
				scope = "session"
			}
			perms := pp.permissions
			if len(resp.GrantedPermissions) > 0 && string(resp.GrantedPermissions) != "null" {
				perms = resp.GrantedPermissions
			}
			res := map[string]any{"permissions": perms, "scope": scope}
			if len(perms) == 0 {
				res["permissions"] = map[string]any{}
			}
			_ = b.rpc.Reply(pp.rpcID, res)
		} else {
			_ = b.rpc.Reply(pp.rpcID, map[string]any{"permissions": map[string]any{}})
		}
		return
	}

	// command / fileChange
	if allow {
		decision := "accept"
		if hasAllowAlways {
			decision = "acceptForSession"
		}
		_ = b.rpc.Reply(pp.rpcID, map[string]any{"decision": decision})
		return
	}
	decision := "decline"
	if resp.Interrupt || resp.Outcome == "cancelled" || resp.OptionID == "cancel" {
		decision = "cancel"
	}
	_ = b.rpc.Reply(pp.rpcID, map[string]any{"decision": decision})
}

func (b *bridge) replyUserInput(pp *pendingPrompt, resp bridgeproto.PermissionResponseBody) {
	answers := map[string]any{}
	allow := resp.Behavior != "deny" && resp.Outcome != "cancelled" && (resp.Behavior == "allow" || resp.Outcome == "selected")
	if allow && len(resp.UpdatedInput) > 0 {
		var inp struct {
			Answers map[string]string `json:"answers"`
		}
		if json.Unmarshal(resp.UpdatedInput, &inp) == nil {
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

func (b *bridge) cancelAgentPrompts(agentID, turnID string) {
	b.cancelPrompts(b.prompts.TakeWhere(func(p pendingPrompt) bool {
		return p.agentID == agentID && (turnID == "" || p.turnID == "" || p.turnID == turnID)
	}))
}

func (b *bridge) cancelPrompts(list []bridgekit.PromptEntry[pendingPrompt]) {
	for _, reg := range list {
		pp := reg.Data
		b.emitPromptCancel(reg.ReqID, "", pp.agentID)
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

// permissionsExceedWorktreeRoot 判断权限申请载荷中是否包含越出 root 的文件系统写路径。
func permissionsExceedWorktreeRoot(raw json.RawMessage, root, cwd string) bool {
	if len(raw) == 0 {
		return false
	}
	var obj map[string]any
	if err := json.Unmarshal(raw, &obj); err != nil {
		return true
	}
	checkWriteVal := func(v any) bool {
		switch x := v.(type) {
		case nil:
			return false
		case bool:
			return x
		case string:
			return !bridgekit.ResolveWithinRoot(root, cwd, x)
		case []any:
			for _, elem := range x {
				s, ok := elem.(string)
				if !ok || !bridgekit.ResolveWithinRoot(root, cwd, s) {
					return true
				}
			}
			return false
		default:
			return true
		}
	}
	for _, key := range []string{"writableRoots", "writable_roots", "writePaths", "write_paths"} {
		if v, ok := obj[key]; ok && checkWriteVal(v) {
			return true
		}
	}
	for _, fsKey := range []string{"fileSystem", "file_system"} {
		rawFS, ok := obj[fsKey]
		if !ok || rawFS == nil {
			continue
		}
		switch fsVal := rawFS.(type) {
		case bool:
			if fsVal {
				return true
			}
		case map[string]any:
			for _, wk := range []string{"write", "writePaths", "write_paths", "writableRoots", "writable_roots"} {
				if v, exists := fsVal[wk]; exists && checkWriteVal(v) {
					return true
				}
			}
		default:
			return true
		}
	}
	return false
}
