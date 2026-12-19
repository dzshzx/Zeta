package agybridge

import (
	"bytes"
	"cmp"
	"encoding/json"
	"slices"
	"strings"

	"github.com/dzshzx/Zeta/helper/bridgekit"
	"github.com/dzshzx/Zeta/helper/claudecfg"
	"github.com/dzshzx/Zeta/helper/internal/fsutil"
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
	rpcID           json.RawMessage
	kind            string
	agentID         string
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

func (b *bridge) onPermissionRequest(rpcID json.RawMessage, rawParams json.RawMessage) {
	var p acpPermParams
	if json.Unmarshal(rawParams, &p) != nil {
		_ = b.acp.ReplyError(rpcID, -32602, "Invalid params")
		return
	}
	if !hasNonEmptyJSONObject(p.ToolCall.RawInput) && len(p.ToolCall.Locations) > 0 && strings.TrimSpace(p.ToolCall.Locations[0].Path) != "" {
		if raw, err := json.Marshal(map[string]string{"Path": p.ToolCall.Locations[0].Path}); err == nil {
			p.ToolCall.RawInput = raw
		}
	}
	toolName := b.inferToolName(p.ToolCall)
	input := normalizeInputObj(p.ToolCall.RawInput)

	// 本对话全部放行开着时自动批准，和模式无关；提问类（AskUserQuestion、ask_question）与计划审批（ExitPlanMode、exit_plan_mode）照常交给用户
	allowAll := b.allowAll || b.allowAllLocked
	inCache := lazyPermInput{raw: input}
	denied := matchesParsedPermRules(toolName, &inCache, b.deniedTools)
	reqID := b.ids.Next("agy-perm-")

	if denied {
		if rejID := pickPermOption(p.Options, "reject_once", "reject_always"); rejID != "" {
			_ = b.acp.Reply(rpcID, map[string]any{"outcome": map[string]any{"outcome": "selected", "optionId": rejID}})
		} else {
			_ = b.acp.Reply(rpcID, map[string]any{"outcome": map[string]any{"outcome": "cancelled"}})
		}
		return
	}

	if (allowAll && !isUserDecisionTool(toolName)) || matchesParsedPermRules(toolName, &inCache, b.allowedTools) {
		if allowID := pickPermOption(p.Options, "allow_once", "allow_always"); allowID != "" {
			_ = b.acp.Reply(rpcID, map[string]any{"outcome": map[string]any{"outcome": "selected", "optionId": allowID}})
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
	b.prompts.Register(reqID, reqBody, pendingPrompt{
		rpcID:        rpcID,
		kind:         "permission",
		agentID:      aid,
		options:      p.Options,
		origRawInput: slices.Clone(p.ToolCall.RawInput),
		normInput:    slices.Clone(input),
	}, b.EmitRaw)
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

	if askInput, mapped := parseAgyQuestionElicitation(p); mapped != nil {
		reqBody := map[string]any{
			"subtype":    "can_use_tool",
			"tool_name":  "ask_question",
			"no_clarify": true,
			"input":      askInput,
		}
		b.registerPromptWithElicitMap(reqID, "permission", rpcID, nil, mapped, reqBody)
		return
	}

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
	b.registerPromptWithElicitMap(reqID, kind, rpcID, opts, nil, reqBody)
}

func (b *bridge) registerPromptWithElicitMap(reqID, kind string, rpcID json.RawMessage, opts []acpPermOpt, mapped *elicitQuestionMap, reqBody map[string]any) {
	aid, _ := reqBody["agent_id"].(string)
	b.prompts.Register(reqID, reqBody, pendingPrompt{
		rpcID:           rpcID,
		kind:            kind,
		agentID:         aid,
		options:         opts,
		elicitQuestions: mapped,
	}, b.EmitRaw)
}

func (b *bridge) handlePromptResponse(reqID string, resp json.RawMessage) {
	reg, ok := b.prompts.Take(reqID)
	if !ok {
		return
	}
	pp := &reg.Data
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
		_ = b.acp.Reply(pp.rpcID, res)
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
	if pp.elicitQuestions != nil {
		if perm.Behavior == "allow" {
			content := pp.elicitQuestions.buildContent(perm.UpdatedInput)
			_ = b.acp.Reply(pp.rpcID, map[string]any{"action": "accept", "content": content})
			return
		}
		action := "decline"
		if perm.Interrupt {
			action = "cancel"
		}
		_ = b.acp.Reply(pp.rpcID, map[string]any{"action": action})
		return
	}
	if perm.Behavior == "allow" {
		b.replyPermissionAllow(pp, perm.UpdatedPermissions, perm.UpdatedInput)
		return
	}
	b.replyPermissionDeny(pp, perm.Interrupt, perm.Message)
}

func (b *bridge) replyPermissionAllow(pp *pendingPrompt, updatedPerms []json.RawMessage, updatedInput json.RawMessage) {
	setMode, hasAllowAlways := bridgekit.ParseUpdatedPermissions(updatedPerms)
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
		wireInput := updatedInput
		if len(pp.origRawInput) > 0 && jsonValueEqual(updatedInput, pp.normInput) {
			wireInput = pp.origRawInput
		}
		reply["_meta"] = map[string]any{"updatedInput": wireInput}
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
	return firstMetaString(meta, "agentId", "agent_id", "subagentId", "subagent_id")
}

// isUserDecisionTool：提问与计划审批必须交由用户决定，本对话全部放行（allowAll）时也照常弹出。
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

// matchesPermRules 判断某次工具调用是否命中权限规则表（支持裸工具名、Tool(参数模式) 与 agy 原生 action(target) 语法）。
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
		// MCP 服务器级简写（mcp__<server>）匹配该服务器下的全部工具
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
	return slices.Contains(claudecfg.AgyPermActions, name)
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
		return wildcardMatch(wantSrv, srv) && wildcardMatch(wantTool, tool)
	}
	// 未经服务器列表归一化成双下划线的 mcp_<server>_<tool> 兜底按通配匹配
	rest, ok := strings.CutPrefix(toolName, "mcp_")
	if !ok {
		return false
	}
	return wildcardMatch(wantSrv+"_"+wantTool, rest)
}

func extractMCPIdentity(toolName string, input map[string]any) (server, tool string, isMCP bool) {
	if rest, ok := strings.CutPrefix(toolName, "mcp__"); ok {
		if srv, tl, ok := strings.Cut(rest, "__"); ok && srv != "" && tl != "" {
			return srv, tl, true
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

// parsePermRule 解析权限规则：Tool 或 Tool(pattern)，括号未配对或格式非法时返回 ok=false。
func parsePermRule(rule string) (name, pattern string, hasPattern, ok bool) {
	return claudecfg.SplitRulePattern(strings.TrimSpace(rule))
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

const cancelReasonNewMessage = "new_message"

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
		b.EmitPromptCancel(reg.ReqID, reason)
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

func jsonValueEqual(a, b json.RawMessage) bool {
	if len(a) == 0 || len(b) == 0 {
		return false
	}
	va, okA := fsutil.ParseJSON(a)
	vb, okB := fsutil.ParseJSON(b)
	return okA && okB && fsutil.SameValue(va, vb)
}

// formatAutoReviewReason 从 agy 1.5.25+ 的 _meta.antigravity.autoReview 中提取升级确认原因。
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
