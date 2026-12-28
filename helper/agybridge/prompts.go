package agybridge

import (
	"bytes"
	"cmp"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/dzshzx/Zeta/helper/agystore"
	"github.com/dzshzx/Zeta/helper/bridgekit"
	"github.com/dzshzx/Zeta/helper/bridgeproto"
	"github.com/dzshzx/Zeta/helper/harnesscfg"
	"github.com/dzshzx/Zeta/helper/internal/fsutil"
)

type acpPermParams struct {
	SessionID string         `json:"sessionId"`
	ToolCall  acpToolUpdate  `json:"toolCall"`
	Options   []acpPermOpt   `json:"options"`
	Meta      map[string]any `json:"_meta"`
}

type acpPermOpt struct {
	OptionID    string `json:"optionId"`
	Name        string `json:"name"`
	Kind        string `json:"kind"` // allow_once, allow_always, reject_once, reject_always
	Description string `json:"description,omitempty"`
}

type acpElicitParams struct {
	SessionID       string          `json:"sessionId"`
	ToolCallID      string          `json:"toolCallId"`
	ServerName      string          `json:"serverName"`
	Message         string          `json:"message"`
	Mode            string          `json:"mode"`
	URL             string          `json:"url"`
	RequestedSchema json.RawMessage `json:"requestedSchema"`
	Meta            map[string]any  `json:"_meta"`
}

type pendingPrompt struct {
	rpcID           json.RawMessage
	kind            string
	agentID         string
	toolCallID      string
	options         []acpPermOpt
	elicitQuestions *elicitQuestionMap
	origRawInput    json.RawMessage
	normInput       json.RawMessage
}

func (b *bridge) handleACPRequest(rpcID json.RawMessage, method string, params json.RawMessage) {
	switch method {
	case "session/request_permission":
		b.onPermissionRequest(rpcID, params)
	case "elicitation/create":
		b.onElicitationRequest(rpcID, params)
	default:
		_ = b.acp.ReplyError(rpcID, -32601, "Method not found: "+method)
	}
}

func toBridgePermissionOptions(opts []acpPermOpt) []bridgeproto.PermissionOption {
	if len(opts) == 0 {
		return nil
	}
	out := make([]bridgeproto.PermissionOption, 0, len(opts))
	for _, o := range opts {
		out = append(out, bridgeproto.PermissionOption{
			OptionID:    o.OptionID,
			Name:        o.Name,
			Kind:        bridgeproto.PermissionOptionKind(o.Kind),
			Description: o.Description,
		})
	}
	return out
}

func sameToolLocation(a, b bridgeproto.ToolLocation) bool {
	return a.Path == b.Path && sameIntPtr(a.Line, b.Line)
}

func toBridgeLocations(locs []acpToolLocation) []bridgeproto.ToolLocation {
	if len(locs) == 0 {
		return nil
	}
	out := make([]bridgeproto.ToolLocation, 0, len(locs))
	for _, l := range locs {
		p := strings.TrimSpace(l.Path)
		if p == "" {
			continue
		}
		nl := bridgeproto.ToolLocation{Path: p, Line: cloneIntPtr(l.Line)}
		if !slices.ContainsFunc(out, func(cur bridgeproto.ToolLocation) bool { return sameToolLocation(cur, nl) }) {
			out = append(out, nl)
		}
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

func fromBridgeLocations(locs []bridgeproto.ToolLocation) []acpToolLocation {
	if len(locs) == 0 {
		return nil
	}
	out := make([]acpToolLocation, 0, len(locs))
	for _, l := range locs {
		out = append(out, acpToolLocation{Path: l.Path, Line: cloneIntPtr(l.Line)})
	}
	return out
}

func (b *bridge) syncToolFromPermissionLocked(agentID string, tc acpToolUpdate) acpToolUpdate {
	lookupID := strings.TrimSpace(tc.ToolCallID)
	if lookupID == "" {
		return tc
	}
	parentID := agentID
	var tr *trackedTool
	if parentID != "" {
		tr = b.subTools[subToolKey(parentID, lookupID)]
	} else if b.curStream != nil {
		tr = b.curStream.tools[lookupID]
	}
	if tr == nil || !tr.callSent || tr.done {
		return tc
	}
	prevName, prevTitle, prevKind, prevMeta := tr.name, tr.title, tr.kind, tr.meta
	dirty := b.absorbToolUpdate(tr, acpToolUpdate{
		ToolCallID: lookupID,
		Name:       tc.Name,
		Title:      tc.Title,
		Kind:       tc.Kind,
		RawInput:   tc.RawInput,
		Locations:  tc.Locations,
		Meta:       tc.Meta,
	})
	// 审批帧的 _meta 可能仅含 autoReview 等审批专属字段；已有工具原元数据时保留不覆盖。
	if len(prevMeta) > 0 {
		tr.meta = prevMeta
	}
	merged := tc
	merged.ToolCallID = lookupID
	if tr.name != "" && tr.name != "tool" {
		merged.Name = tr.name
	}
	if len(tr.rawInput) > 0 && !hasNonEmptyJSONObject(merged.RawInput) {
		merged.RawInput = slices.Clone(tr.rawInput)
	}
	if strings.TrimSpace(merged.Title) == "" && tr.title != "" {
		merged.Title = tr.title
	}
	if strings.TrimSpace(merged.Kind) == "" && tr.kind != "" {
		merged.Kind = tr.kind
	}
	if len(merged.Locations) == 0 && len(tr.locations) > 0 {
		merged.Locations = fromBridgeLocations(tr.locations)
	}
	if !dirty.input && !dirty.locations && tr.title == prevTitle && tr.name == prevName && tr.kind == prevKind && bytes.Equal(tr.meta, prevMeta) {
		return merged
	}
	b.emitToolUpdate(parentID, lookupID, tr, cmp.Or(tr.status, bridgeproto.ToolInProgress), dirty.locations)
	if parentID != "" {
		b.bumpAsyncProgressFromTool(parentID, tr.name, merged, false)
	}
	return merged
}

func (b *bridge) onPermissionRequest(rpcID json.RawMessage, rawParams json.RawMessage) {
	var p acpPermParams
	if json.Unmarshal(rawParams, &p) != nil {
		_ = b.acp.ReplyError(rpcID, -32602, "Invalid params")
		return
	}
	toolCallID := strings.TrimSpace(p.ToolCall.ToolCallID)
	p.ToolCall.ToolCallID = toolCallID
	aid := b.resolvePromptAgentID(p.SessionID, toolCallID, p.ToolCall.Meta, p.Meta)
	p.ToolCall = b.syncToolFromPermissionLocked(aid, p.ToolCall)
	if !hasNonEmptyJSONObject(p.ToolCall.RawInput) {
		if raw := synthesizePathInput(p.ToolCall.Locations); len(raw) > 0 {
			p.ToolCall.RawInput = raw
		}
	}
	toolName := b.inferToolName(p.ToolCall)
	input := normalizeInputObj(p.ToolCall.RawInput)

	// 本对话全部放行开着时自动批准，和模式无关；提问类（AskUserQuestion、ask_question）与计划审批（ExitPlanMode、exit_plan_mode）照常交给用户；
	// 叠加规则严格按 deny > ask > allow 裁决。
	allowAll := b.allowAll || b.allowAllLocked
	inCache := lazyPermInput{raw: input}
	denied := matchesParsedPermRules(toolName, &inCache, b.deniedTools)
	asked := !denied && matchesParsedPermRules(toolName, &inCache, b.askTools)
	reqID := b.ids.Next("agy-perm-")

	if denied {
		if rejID := pickPermOption(p.Options, "reject_once", "reject_always"); rejID != "" {
			_ = b.acp.Reply(rpcID, map[string]any{"outcome": map[string]any{"outcome": "selected", "optionId": rejID}})
		} else {
			_ = b.acp.Reply(rpcID, map[string]any{"outcome": map[string]any{"outcome": "cancelled"}})
		}
		return
	}

	if !asked && ((allowAll && !isUserDecisionTool(toolName)) || matchesParsedPermRules(toolName, &inCache, b.allowedTools) || b.isUploadedFilesCacheRead(toolName, &inCache)) {
		if allowID := pickPermOption(p.Options, "allow_once", "allow_always"); allowID != "" {
			_ = b.acp.Reply(rpcID, map[string]any{"outcome": map[string]any{"outcome": "selected", "optionId": allowID}})
			return
		}
	}

	agentLabel := ""
	if aid != "" {
		agentLabel = b.resolveSubagentLabel(aid)
	}

	decisionReason := ""
	if reason := formatAutoReviewReason(p.Meta); reason != "" {
		decisionReason = reason
	} else if reason := formatAutoReviewReason(p.ToolCall.Meta); reason != "" {
		decisionReason = reason
	} else if p.ToolCall.Title != "" && p.ToolCall.Title != toolName {
		decisionReason = p.ToolCall.Title
	} else if alwaysOpt := findPermOption(p.Options, "allow_always"); alwaysOpt != nil && alwaysOpt.Name != "" {
		decisionReason = alwaysOpt.Name
	}

	var rawMeta json.RawMessage
	if len(p.Meta) > 0 {
		rawMeta, _ = json.Marshal(p.Meta)
	}

	body := bridgeproto.PermissionRequestBody{
		RequestID:      reqID,
		ToolCallID:     toolCallID,
		ToolName:       toolName,
		Title:          p.ToolCall.Title,
		Kind:           p.ToolCall.Kind,
		Input:          slices.Clone(input),
		Locations:      toBridgeLocations(p.ToolCall.Locations),
		DecisionReason: decisionReason,
		AgentID:        aid,
		AgentLabel:     agentLabel,
		Options:        toBridgePermissionOptions(p.Options),
		Meta:           rawMeta,
	}
	wire := b.encodeBusFrame(bridgeproto.Header{}, body)
	b.prompts.Register(reqID, wire, pendingPrompt{
		rpcID:        rpcID,
		kind:         "permission",
		agentID:      aid,
		toolCallID:   toolCallID,
		options:      p.Options,
		origRawInput: slices.Clone(p.ToolCall.RawInput),
		normInput:    slices.Clone(input),
	})
	b.emitBus(bridgeproto.Header{}, body)
}

func (b *bridge) resolvePromptAgentID(sessionID, toolCallID string, metas ...map[string]any) string {
	for _, meta := range metas {
		if aid := metaAgentID(meta); aid != "" {
			return aid
		}
	}
	if aid, _ := splitSubagentToolCallID(toolCallID); aid != "" {
		return aid
	}
	if sid := strings.TrimSpace(sessionID); sid != "" {
		mainSID := b.SessionID()
		if mainSID != "" && sid != mainSID && agystore.IsSessionID(sid) {
			return sid
		}
	}
	return ""
}

func canonicalPromptToolCallID(agentID, toolCallID string) string {
	if agentID != "" {
		if subID, raw := splitSubagentToolCallID(toolCallID); subID == agentID {
			return raw
		}
	}
	return toolCallID
}

func subToolKey(subagentID, toolCallID string) string {
	raw := canonicalPromptToolCallID(subagentID, toolCallID)
	if subagentID != "" && raw != "" {
		return subagentID + ":" + raw
	}
	return toolCallID
}

// supersedePromptsByToolCallID 清理同作用域（agentID + 归一 toolCallId）上更早挂起、已被后续问答（agy 1.6.4 ask_question）替代的请求，
// 仅向宿主机与会话层补发 prompt_cancel，不向 ACP 回写伪造拒绝应答，也不波及其他并发工具或会话。
func (b *bridge) supersedePromptsByToolCallID(agentID, toolCallID string) {
	if toolCallID == "" {
		return
	}
	wantID := canonicalPromptToolCallID(agentID, toolCallID)
	stale := b.prompts.TakeWhere(func(p pendingPrompt) bool {
		return p.agentID == agentID && canonicalPromptToolCallID(p.agentID, p.toolCallID) == wantID
	})
	for _, reg := range stale {
		b.emitPromptCancel(reg.ReqID, "", reg.Data.agentID)
	}
}

func (b *bridge) onElicitationRequest(rpcID json.RawMessage, rawParams json.RawMessage) {
	var p acpElicitParams
	if json.Unmarshal(rawParams, &p) != nil {
		_ = b.acp.ReplyError(rpcID, -32602, "Invalid params")
		return
	}
	inCache := lazyPermInput{}
	if matchesParsedPermRules("elicitation", &inCache, b.deniedTools) {
		_ = b.acp.Reply(rpcID, map[string]any{"action": "decline"})
		return
	}
	if srv := strings.TrimSpace(p.ServerName); srv != "" && matchesParsedPermRules("mcp__"+srv, &inCache, b.deniedTools) {
		_ = b.acp.Reply(rpcID, map[string]any{"action": "decline"})
		return
	}
	reqID := b.ids.Next("agy-elicit-")
	toolCallID := strings.TrimSpace(p.ToolCallID)
	aid := b.resolvePromptAgentID(p.SessionID, toolCallID, p.Meta)
	agentLabel := ""
	if aid != "" {
		agentLabel = b.resolveSubagentLabel(aid)
	}
	var rawMeta json.RawMessage
	if len(p.Meta) > 0 {
		rawMeta, _ = json.Marshal(p.Meta)
	}

	if askInput, mapped := parseAgyQuestionElicitation(p); mapped != nil {
		b.supersedePromptsByToolCallID(aid, toolCallID)
		rawInput, _ := json.Marshal(askInput)
		body := bridgeproto.PermissionRequestBody{
			RequestID:  reqID,
			ToolCallID: toolCallID,
			ToolName:   "ask_question",
			NoClarify:  true,
			Input:      rawInput,
			AgentID:    aid,
			AgentLabel: agentLabel,
			Meta:       rawMeta,
		}
		wire := b.encodeBusFrame(bridgeproto.Header{}, body)
		b.prompts.Register(reqID, wire, pendingPrompt{
			rpcID:           rpcID,
			kind:            "permission",
			agentID:         aid,
			toolCallID:      toolCallID,
			elicitQuestions: mapped,
		})
		b.emitBus(bridgeproto.Header{}, body)
		return
	}

	body := bridgeproto.ElicitationRequestBody{
		RequestID:       reqID,
		ServerName:      cmp.Or(strings.TrimSpace(p.ServerName), "Antigravity"),
		Message:         p.Message,
		Mode:            p.Mode,
		URL:             p.URL,
		RequestedSchema: slices.Clone(p.RequestedSchema),
		AgentID:         aid,
		AgentLabel:      agentLabel,
		Meta:            rawMeta,
	}
	wire := b.encodeBusFrame(bridgeproto.Header{}, body)
	b.prompts.Register(reqID, wire, pendingPrompt{
		rpcID:      rpcID,
		kind:       "elicitation",
		agentID:    aid,
		toolCallID: toolCallID,
	})
	b.emitBus(bridgeproto.Header{}, body)
}

func (b *bridge) handleElicitationResponse(resp bridgeproto.ElicitationResponseBody) {
	bridgekit.ReplyElicitationResponse(&b.prompts, &b.bus, b.acp, func(pp *pendingPrompt) (json.RawMessage, string) {
		return pp.rpcID, pp.agentID
	}, resp, func(pp *pendingPrompt) {
		if pp.agentID == "" && b.curStream != nil && b.curStream.outOfTurn {
			b.touchOutOfTurnLocked()
		}
	})
}

func (b *bridge) handlePermissionResponse(resp bridgeproto.PermissionResponseBody) {
	reg, ok := b.prompts.Take(resp.RequestID)
	if !ok {
		return
	}
	pp := &reg.Data
	b.emitPromptCancel(resp.RequestID, "", pp.agentID)
	if pp.agentID == "" && b.curStream != nil && b.curStream.outOfTurn {
		b.touchOutOfTurnLocked()
	}
	if pp.elicitQuestions != nil {
		allow := resp.Behavior != "deny" && resp.Outcome != "cancelled" && (resp.Behavior == "allow" || resp.Outcome == "selected")
		if allow {
			content := pp.elicitQuestions.buildContent(resp.UpdatedInput)
			_ = b.acp.Reply(pp.rpcID, map[string]any{"action": "accept", "content": content})
			return
		}
		action := "decline"
		if resp.Interrupt || resp.Outcome == "cancelled" {
			action = "cancel"
		}
		_ = b.acp.Reply(pp.rpcID, map[string]any{"action": action})
		return
	}

	// 动态多选项直接透传 option_id（能力 5）；拒绝应答严禁透传非拒绝类 option_id。
	if resp.Outcome == "cancelled" {
		b.replyPermissionDeny(pp, true, resp.Message)
		return
	}
	if resp.Behavior == "deny" {
		if optID := strings.TrimSpace(resp.OptionID); optID != "" && isRejectACPOption(pp.options, optID) {
			b.replyPermissionWithOptionID(pp, optID, "", nil, resp.Message)
			return
		}
		b.replyPermissionDeny(pp, resp.Interrupt, resp.Message)
		return
	}
	if optID := strings.TrimSpace(resp.OptionID); optID != "" {
		if len(pp.options) > 0 {
			if _, ok := bridgeproto.LookupPermissionOptionKind(toBridgePermissionOptions(pp.options), optID); !ok {
				b.replyPermissionDeny(pp, resp.Interrupt, resp.Message)
				return
			}
		}
		if isRejectACPOption(pp.options, optID) {
			if resp.Behavior == "allow" {
				b.replyPermissionDeny(pp, resp.Interrupt, resp.Message)
				return
			}
			b.replyPermissionWithOptionID(pp, optID, "", nil, resp.Message)
			return
		}
		b.replyPermissionWithOptionID(pp, optID, resp.SetMode, resp.UpdatedInput, resp.Message)
		return
	}
	if resp.Behavior == "allow" {
		hasAllowAlways := resp.Scope == "always" || resp.Scope == "session"
		optID := matchAnswerOption(pp.options, resp.UpdatedInput)
		if optID == "" {
			if hasAllowAlways {
				optID = pickPermOption(pp.options, "allow_always", "allow_once")
			} else {
				optID = pickPermOption(pp.options, "allow_once", "allow_always")
			}
		}
		if optID == "" {
			b.replyPermissionDeny(pp, resp.Interrupt, resp.Message)
			return
		}
		b.replyPermissionWithOptionID(pp, optID, resp.SetMode, resp.UpdatedInput, resp.Message)
		return
	}
	b.replyPermissionDeny(pp, resp.Interrupt, resp.Message)
}

func (b *bridge) replyPermissionWithOptionID(pp *pendingPrompt, optID, setMode string, updatedInput json.RawMessage, message string) {
	reply := map[string]any{"outcome": map[string]any{"outcome": "selected", "optionId": optID}}
	meta := map[string]any{}
	if len(updatedInput) > 0 && string(updatedInput) != "null" {
		wireInput := updatedInput
		if len(pp.origRawInput) > 0 && jsonValueEqual(updatedInput, pp.normInput) {
			wireInput = pp.origRawInput
		}
		meta["updatedInput"] = wireInput
	}
	if msg := strings.TrimSpace(message); msg != "" {
		meta["message"] = msg
	}
	if len(meta) > 0 {
		reply["_meta"] = meta
	}
	if setMode != "" {
		b.PostConfigRPC(func() {
			b.applyPermissionModeRPC(setMode)
			b.RunOnLoop(func() {
				b.emitModeStatus()
				_ = b.acp.Reply(pp.rpcID, reply)
			})
		})
		return
	}
	_ = b.acp.Reply(pp.rpcID, reply)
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
	_ = b.acp.Reply(pp.rpcID, reply)
}

func isRejectACPOption(opts []acpPermOpt, optionID string) bool {
	kind, ok := bridgeproto.LookupPermissionOptionKind(toBridgePermissionOptions(opts), optionID)
	return ok && bridgeproto.IsRejectOptionKind(kind)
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
		id := strings.TrimSpace(o.OptionID)
		if id == "" {
			continue
		}
		if strings.EqualFold(id, ans) || strings.EqualFold(strings.TrimSpace(o.Name), ans) {
			return id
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
	return firstMetaString(meta, "agentId", "agent_id", "subagentId", "subagent_id")
}

func isUserDecisionTool(toolName string) bool {
	switch toolName {
	case "AskUserQuestion", "ask_question", "ExitPlanMode", "exit_plan_mode":
		return true
	}
	return false
}

type permRule struct {
	name       string
	pattern    string
	hasPattern bool
	isAction   bool
}

type lazyPermInput struct {
	raw    json.RawMessage
	parsed bool
	m      map[string]any
}

func (l *lazyPermInput) get() map[string]any {
	if !l.parsed {
		l.parsed = true
		if len(l.raw) > 0 {
			_ = json.Unmarshal(l.raw, &l.m)
		}
	}
	return l.m
}

func parsePermRules(rules []string) []permRule {
	if len(rules) == 0 {
		return nil
	}
	out := make([]permRule, 0, len(rules))
	for _, r := range rules {
		name, pattern, hasPattern, ok := parsePermRule(r)
		if !ok {
			continue
		}
		out = append(out, permRule{
			name:       name,
			pattern:    pattern,
			hasPattern: hasPattern,
			isAction:   hasPattern && isAgyPermAction(name),
		})
	}
	return out
}

func matchesPermRules(toolName string, rawInput json.RawMessage, rules []string) bool {
	if len(rules) == 0 {
		return false
	}
	inCache := lazyPermInput{raw: rawInput}
	return matchesParsedPermRules(toolName, &inCache, parsePermRules(rules))
}

func matchesParsedPermRules(toolName string, inCache *lazyPermInput, rules []permRule) bool {
	for _, rule := range rules {
		if matchParsedPermRule(rule, toolName, inCache) {
			return true
		}
	}
	return false
}

func matchParsedPermRule(rule permRule, toolName string, inCache *lazyPermInput) bool {
	if !rule.hasPattern {
		if toolName == rule.name {
			return true
		}
		if strings.HasPrefix(rule.name, "mcp__") && strings.Count(rule.name, "__") == 1 && strings.HasPrefix(toolName, rule.name+"__") {
			return true
		}
		return false
	}
	if rule.isAction {
		return matchAgyActionRule(rule.name, rule.pattern, toolName, inCache)
	}
	if toolName != rule.name {
		return false
	}
	if rule.pattern == "" || rule.pattern == "*" {
		return true
	}
	return matchToolInputPattern(toolName, rule.pattern, inCache.get())
}

func isAgyPermAction(name string) bool {
	return slices.Contains(harnesscfg.AgyPermActions, name)
}

func matchAgyActionRule(action, target, toolName string, inCache *lazyPermInput) bool {
	target = strings.TrimSpace(target)
	if target == "" {
		return false
	}
	if action == "mcp" {
		return matchMCPActionTarget(target, toolName, inCache.get())
	}
	if !toolMatchesAgyAction(action, toolName, inCache) {
		return false
	}
	if target == "*" {
		return true
	}
	if action == "command" || action == "unsandboxed" {
		return matchCommandPattern(target, extractCommandInput(inCache.get()))
	}
	return matchToolInputPattern(toolName, target, inCache.get())
}

func toolMatchesAgyAction(action, toolName string, inCache *lazyPermInput) bool {
	switch action {
	case "command":
		return isCommandTool(toolName)
	case "read_file":
		return isReadFileTool(toolName)
	case "write_file":
		return isWriteFileTool(toolName)
	case "read_url":
		return isReadURLTool(toolName)
	case "execute_url", "download_url":
		return toolName == action
	case "unsandboxed":
		return toolName == "unsandboxed" || (isCommandTool(toolName) && isUnsandboxedInput(inCache.get()))
	default:
		return false
	}
}

func matchToolInputPattern(toolName, pattern string, input map[string]any) bool {
	switch {
	case isCommandTool(toolName):
		return matchCommandPattern(pattern, extractCommandInput(input))
	case isReadFileTool(toolName) || isWriteFileTool(toolName):
		return matchGlobInput(pattern, extractPathInput(input))
	case isReadURLTool(toolName) || toolName == "execute_url" || toolName == "download_url":
		return matchGlobInput(pattern, extractURLInput(input))
	default:
		return false
	}
}

func isCommandTool(name string) bool {
	return name == "run_command" || name == "Bash"
}

func isReadFileTool(name string) bool {
	switch name {
	case "read_file", "view_file", "view_file_outline", "view_code_item", "list_dir", "find_by_name", "grep_search", "Read", "Glob", "Grep":
		return true
	}
	return false
}

func isWriteFileTool(name string) bool {
	switch name {
	case "write_file", "write_to_file", "edit_file", "multi_edit_file", "replace_file_content", "multi_replace_file_content", "Write", "Edit", "MultiEdit":
		return true
	}
	return false
}

func isReadURLTool(name string) bool {
	switch name {
	case "read_url_content", "read_url", "search_web", "WebFetch", "WebSearch":
		return true
	}
	return false
}

func extractCommandInput(input map[string]any) string {
	return firstMetaString(input, "CommandLine", "command", "cmd")
}

func extractPathInput(input map[string]any) string {
	return firstMetaString(input, "Path", "TargetFile", "AbsolutePath", "File", "file_path", "path", "DirectoryPath", "SearchPath", "SearchDirectory")
}

// isUploadedFilesCacheRead 判断是否为针对 ~/.cache/<ZETA_NAME>/files/ 下已上传附件的只读读取，
// 同时校验真实路径防止通过目录内软链逃逸读取外部敏感文件。
func (b *bridge) isUploadedFilesCacheRead(toolName string, inCache *lazyPermInput) bool {
	if !isReadFileTool(toolName) || isWriteFileTool(toolName) || b.home == "" {
		return false
	}
	target := strings.TrimSpace(extractPathInput(inCache.get()))
	if target == "" {
		return false
	}
	if strings.HasPrefix(target, "~/") {
		target = filepath.Join(b.home, target[2:])
	}
	if !filepath.IsAbs(target) {
		return false
	}
	root := filepath.Clean(filepath.Join(b.home, ".cache", cmp.Or(os.Getenv("ZETA_NAME"), "zeta"), "files"))
	cleanTarget := filepath.Clean(target)
	withinRoot := func(base, p string) bool {
		return p == base || strings.HasPrefix(p, base+string(filepath.Separator))
	}
	if !withinRoot(root, cleanTarget) {
		return false
	}
	realRoot := root
	if resolvedRoot, err := filepath.EvalSymlinks(root); err == nil {
		realRoot = filepath.Clean(resolvedRoot)
	}
	realTarget, err := filepath.EvalSymlinks(cleanTarget)
	if err != nil {
		return false
	}
	return withinRoot(realRoot, filepath.Clean(realTarget))
}

func extractURLInput(input map[string]any) string {
	return firstMetaString(input, "Url", "url", "URL", "query", "Query", "domain")
}

func isUnsandboxedInput(input map[string]any) bool {
	if v, ok := input["unsandboxed"].(bool); ok && v {
		return true
	}
	if v, ok := input["dangerouslyDisableSandbox"].(bool); ok && v {
		return true
	}
	if v, ok := input["sandbox"].(bool); ok && !v {
		return true
	}
	return false
}

func matchMCPActionTarget(target, toolName string, input map[string]any) bool {
	srv, tool, isMCP := extractMCPIdentity(toolName, input)
	if !isMCP {
		return false
	}
	if target == "*" {
		return true
	}
	wantSrv, wantTool, hasSlash := strings.Cut(target, "/")
	if !hasSlash {
		wantTool = "*"
	}
	if srv != "" {
		if !wildcardMatch(wantSrv, srv) {
			return false
		}
		if tool == "" {
			return wantTool == "*"
		}
		return wildcardMatch(wantTool, tool)
	}
	rest, ok := strings.CutPrefix(toolName, "mcp_")
	if !ok {
		return false
	}
	return wildcardMatch(wantSrv+"_"+wantTool, rest)
}

func extractMCPIdentity(toolName string, input map[string]any) (server, tool string, isMCP bool) {
	if rest, ok := strings.CutPrefix(toolName, "mcp__"); ok {
		if srv, tl, hasSep := strings.Cut(rest, "__"); hasSep {
			if srv != "" && tl != "" {
				return srv, tl, true
			}
			if srv != "" {
				return srv, "", true
			}
		} else if rest != "" {
			return rest, "", true
		}
	}
	if srv := firstMetaString(input, "ServerName", "server_name"); srv != "" {
		if tl := firstMetaString(input, "ToolName", "tool_name"); tl != "" {
			return srv, tl, true
		}
		if toolName == "list_resources" || toolName == "read_resource" {
			return srv, toolName, true
		}
	}
	if strings.HasPrefix(toolName, "mcp_") {
		return "", "", true
	}
	return "", "", false
}

func matchCommandPattern(pattern, cmd string) bool {
	pattern = strings.TrimSpace(pattern)
	cmd = strings.TrimSpace(cmd)
	if cmd == "" {
		return false
	}
	if pattern == "" || pattern == "*" {
		return true
	}
	if prefix, ok := strings.CutSuffix(pattern, ":*"); ok {
		prefix = strings.TrimSpace(prefix)
		if prefix == "" {
			return true
		}
		return cmd == prefix || strings.HasPrefix(cmd, prefix+" ") || strings.HasPrefix(cmd, prefix+"\t")
	}
	return wildcardMatch(pattern, cmd)
}

func matchGlobInput(pattern, val string) bool {
	if val == "" {
		return false
	}
	return wildcardMatch(pattern, val)
}

func parsePermRule(rule string) (name, pattern string, hasPattern, ok bool) {
	return harnesscfg.SplitRulePattern(strings.TrimSpace(rule))
}

func wildcardMatch(pattern, s string) bool {
	pi, si := 0, 0
	starIdx, matchIdx := -1, 0
	for si < len(s) {
		switch {
		case pi < len(pattern) && pattern[pi] == '*':
			starIdx = pi
			matchIdx = si
			pi++
		case pi < len(pattern) && pattern[pi] == s[si]:
			pi++
			si++
		case starIdx != -1:
			pi = starIdx + 1
			matchIdx++
			si = matchIdx
		default:
			return false
		}
	}
	for pi < len(pattern) && pattern[pi] == '*' {
		pi++
	}
	return pi == len(pattern)
}

const cancelReasonNewMessage = bridgeproto.CancelReasonNewMessage

func (b *bridge) cancelPendingPrompts(all bool) {
	b.cancelPendingPromptsFor(all, "")
}

func (b *bridge) cancelPendingPromptsFor(all bool, reason string) {
	toCancel := b.prompts.TakeWhere(func(p pendingPrompt) bool {
		return all || p.agentID == ""
	})
	for _, reg := range toCancel {
		pp := reg.Data
		if pp.kind == "elicitation" || pp.elicitQuestions != nil {
			_ = b.acp.Reply(pp.rpcID, map[string]any{"action": "cancel"})
		} else {
			_ = b.acp.Reply(pp.rpcID, map[string]any{"outcome": map[string]any{"outcome": "cancelled"}})
		}
		b.emitPromptCancel(reg.ReqID, reason, pp.agentID)
	}
}

func (b *bridge) hasCoordinatorPendingPrompt() bool {
	return b.prompts.Any(func(p pendingPrompt) bool { return p.agentID == "" })
}

func pickPermOption(opts []acpPermOpt, kinds ...string) string {
	if opt := findPermOption(opts, kinds...); opt != nil {
		return opt.OptionID
	}
	return ""
}

func normalizeInputObj(raw json.RawMessage) json.RawMessage {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || trimmed[0] != '{' {
		return json.RawMessage(`{}`)
	}
	if !bytes.Contains(trimmed, []byte(`"Arguments"`)) {
		return raw
	}
	m, ok := fsutil.ParseObject(trimmed)
	if !ok || m == nil {
		return raw
	}
	argStr, ok := m["Arguments"].(string)
	if !ok {
		return raw
	}
	argTrimmed := bytes.TrimSpace([]byte(argStr))
	if len(argTrimmed) == 0 || argTrimmed[0] != '{' {
		return raw
	}
	argObj, ok := fsutil.ParseObject(argTrimmed)
	if !ok || argObj == nil {
		return raw
	}
	m["Arguments"] = argObj
	out, err := json.Marshal(m)
	if err != nil {
		return raw
	}
	return out
}

func trimJSONSpace(b []byte) []byte {
	return bytes.Trim(b, " \t\n\r")
}

func jsonValueEqual(a, b json.RawMessage) bool {
	if len(a) == 0 || len(b) == 0 {
		return false
	}
	ta := trimJSONSpace(a)
	if bytes.Equal(ta, trimJSONSpace(b)) && json.Valid(ta) {
		return true
	}
	va, okA := fsutil.ParseJSON(a)
	vb, okB := fsutil.ParseJSON(b)
	return okA && okB && fsutil.SameValue(va, vb)
}

func formatAutoReviewReason(meta map[string]any) string {
	ag, _ := meta["antigravity"].(map[string]any)
	ar, _ := ag["autoReview"].(map[string]any)
	if len(ar) == 0 {
		return ""
	}
	mode := firstMetaString(ar, "mode")
	decision := firstMetaString(ar, "decision")
	directReason := firstMetaString(ar, "reason", "message")

	var triggerReason, triggerType, triggerTarget string
	switch trig := ar["trigger"].(type) {
	case string:
		triggerType = strings.TrimSpace(trig)
	case map[string]any:
		triggerReason = firstMetaString(trig, "reason", "message", "detail")
		triggerType = firstMetaString(trig, "type")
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

func firstMetaString(m map[string]any, keys ...string) string {
	for _, k := range keys {
		if s, _ := m[k].(string); strings.TrimSpace(s) != "" {
			return strings.TrimSpace(s)
		}
	}
	return ""
}
