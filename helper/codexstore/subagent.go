package codexstore

import (
	"bytes"
	"cmp"
	"encoding/json"
	"io"
	"regexp"
	"strings"

	"github.com/dzshzx/Zeta/helper/conv"
	"github.com/dzshzx/Zeta/helper/harnessdef"
)

var anyUUIDRe = regexp.MustCompile(`[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}`)

// SubagentFound 是找到的一个 Codex 子代理线程 rollout。
type SubagentFound struct {
	Path string
	Meta conv.SubagentMeta
}

type subagentCallSpec struct {
	agentType   string
	description string
	model       string
}

type subagentCallRecord struct {
	callID  string
	childID string
	spec    subagentCallSpec
}

func isSubagentToolName(name string) bool {
	return harnessdef.NormalizeCodexCollabToolName(name) == "spawn_agent"
}

func extractSpawnSpec(name string, in map[string]any) subagentCallSpec {
	str := func(keys ...string) string {
		for _, k := range keys {
			if s, ok := in[k].(string); ok && strings.TrimSpace(s) != "" {
				return strings.TrimSpace(s)
			}
		}
		return ""
	}
	return subagentCallSpec{
		agentType:   str("agent_type", "agentType", "role"),
		description: str("description", "nickname", "agent_nickname", "prompt", "message"),
		model:       str("model"),
	}
}

func extractChildThreadID(codexDir, output string) string {
	trimmed := strings.TrimSpace(output)
	if trimmed == "" {
		return ""
	}
	if strings.HasPrefix(trimmed, "{") {
		var obj struct {
			AgentID           string   `json:"agent_id"`
			AgentIDCamel      string   `json:"agentId"`
			ThreadID          string   `json:"thread_id"`
			ThreadIDCamel     string   `json:"threadId"`
			ReceiverThreadIDs []string `json:"receiver_thread_ids"`
			ReceiverCamel     []string `json:"receiverThreadIds"`
		}
		if json.Unmarshal([]byte(trimmed), &obj) == nil {
			for _, cand := range []string{obj.AgentID, obj.AgentIDCamel, obj.ThreadID, obj.ThreadIDCamel} {
				if IsSessionID(cand) {
					return cand
				}
			}
			for _, list := range [][]string{obj.ReceiverThreadIDs, obj.ReceiverCamel} {
				for _, cand := range list {
					if IsSessionID(cand) {
						return cand
					}
				}
			}
		}
	}
	if codexDir != "" {
		for _, cand := range anyUUIDRe.FindAllString(trimmed, -1) {
			if HasRecordNamed(codexDir, cand) {
				return cand
			}
		}
	}
	return ""
}

// FindSubagent 按发起它的调用 toolUse 或已知子线程 ID（hint / toolUse）在父会话 sessions 及其多层后代树中定位 Codex 子线程 rollout 文件与元信息。
func FindSubagent(codexDir, toolUse, hint string, sessions []string) (SubagentFound, bool) {
	return defaultAgentTreeReader.FindSubagent(codexDir, toolUse, hint, sessions)
}

func buildSubagentFound(codexDir, id, path string, spec subagentCallSpec) SubagentFound {
	meta := inspectChildRollout(codexDir, id, path)
	if meta.AgentType == "" {
		meta.AgentType = spec.agentType
	}
	if meta.Description == "" {
		meta.Description = spec.description
	}
	if meta.Model == "" {
		meta.Model = spec.model
	}
	if meta.Description == "" {
		meta.Description = ReadTitle(codexDir, id)
	}
	return SubagentFound{Path: path, Meta: meta}
}

func inspectChildRollout(codexDir, id, path string) conv.SubagentMeta {
	meta := conv.SubagentMeta{AgentID: id}
	rr, err := openRollout(path)
	if err != nil {
		return meta
	}
	defer rr.Close()

	state := codexMetaScan{pendingTools: map[string]bool{}}
	for {
		raw, rerr := rr.nextLine()
		if rerr != nil {
			break
		}
		var rl rolloutLine
		if json.Unmarshal(raw, &rl) != nil {
			continue
		}
		state.apply(&meta, rl)
	}
	if isActiveCodexHolder(id) {
		meta.Finished = false
	}
	return meta
}

func isActiveCodexHolder(id string) bool {
	for _, h := range ActiveHolders() {
		if strings.EqualFold(h.Session, id) {
			return true
		}
	}
	return false
}

type codexMetaScan struct {
	inTurn       bool
	pendingTools map[string]bool
}

func (s *codexMetaScan) apply(meta *conv.SubagentMeta, rl rolloutLine) {
	switch rl.Type {
	case "session_meta":
		var sm sessionMetaPayload
		if json.Unmarshal(rl.Payload, &sm) == nil {
			role, nick := parseSubagentSource(sm.Source)
			meta.AgentType = cmp.Or(meta.AgentType, role, sm.AgentRole)
			meta.Description = cmp.Or(meta.Description, nick, sm.AgentNickname)
		}
	case "turn_context":
		var tc turnContextPayload
		if json.Unmarshal(rl.Payload, &tc) == nil {
			if tc.Model != "" {
				meta.Model = tc.Model
			}
			if tc.Effort != "" {
				meta.Effort = tc.Effort
			}
		}
	case "event_msg":
		s.applyEventMsg(meta, rl.Payload)
	case "response_item":
		s.applyResponseItem(meta, rl.Payload)
	}
}

func (s *codexMetaScan) applyEventMsg(meta *conv.SubagentMeta, payload json.RawMessage) {
	var ev codexTreeEventPayload
	if json.Unmarshal(payload, &ev) != nil {
		return
	}
	switch ev.Type {
	case "task_started":
		s.inTurn = true
		clearCodexMetaOutcome(meta)
	case "user_message":
		clearCodexMetaOutcome(meta)
	case "task_complete":
		s.inTurn = false
		meta.Finished, meta.Stopped, meta.Failed = true, false, false
	case "turn_aborted":
		s.inTurn = false
		meta.Finished, meta.Stopped, meta.Failed = false, true, false
	case "error":
		if ev.WillRetry {
			return
		}
		s.inTurn = false
		meta.Finished, meta.Stopped, meta.Failed = false, false, true
	case "turn_failed", "task_failed":
		s.inTurn = false
		meta.Finished, meta.Stopped, meta.Failed = false, false, true
	}
}

func (s *codexMetaScan) applyResponseItem(meta *conv.SubagentMeta, payload json.RawMessage) {
	var ri responseItemPayload
	if json.Unmarshal(payload, &ri) != nil {
		return
	}
	switch ri.Type {
	case "function_call", "custom_tool_call":
		if ri.CallID != "" {
			s.pendingTools[ri.CallID] = true
		}
		clearCodexMetaOutcome(meta)
	case "function_call_output", "custom_tool_call_output":
		delete(s.pendingTools, ri.CallID)
	case "web_search_call", "local_shell_call", "image_generation_call", "mcp_call", "mcp_tool_call":
		clearCodexMetaOutcome(meta)
	case "message":
		if ri.Role == "user" && !isInternalUserContext(extractContentText(ri.Content)) {
			clearCodexMetaOutcome(meta)
		} else if ri.Role == "assistant" && extractContentText(ri.Content) != "" {
			meta.Failed = false
			if !s.inTurn && len(s.pendingTools) == 0 {
				meta.Finished = true
			}
		}
	}
}

func clearCodexMetaOutcome(meta *conv.SubagentMeta) {
	meta.Finished = false
	meta.Stopped = false
	meta.Failed = false
}

func parseSubagentSource(raw json.RawMessage) (role, nickname string) {
	if len(raw) == 0 || !bytes.HasPrefix(bytes.TrimSpace(raw), []byte("{")) {
		return "", ""
	}
	var src struct {
		Subagent struct {
			ThreadSpawn struct {
				AgentNickname string `json:"agent_nickname"`
				AgentRole     string `json:"agent_role"`
			} `json:"thread_spawn"`
		} `json:"subagent"`
	}
	if json.Unmarshal(raw, &src) != nil {
		return "", ""
	}
	return src.Subagent.ThreadSpawn.AgentRole, src.Subagent.ThreadSpawn.AgentNickname
}

// ReadSubagentZst 解压读取 .jsonl.zst 格式的 Codex 子线程 rollout 全文。
func ReadSubagentZst(path string) ([]byte, error) {
	rr, err := openRollout(path)
	if err != nil {
		return nil, err
	}
	defer rr.Close()
	return io.ReadAll(rr.r)
}

// SubagentChunkEvents 将读取到的 Codex 子线程 rollout 整行块解析为强类型 SubagentEvent 流；
// 当 startLine > 0 时先从 path 前序行恢复当前模型、思考强度与首条指令状态。
func SubagentChunkEvents(path string, data []byte, startLine int64) ([]conv.SubagentEvent, int64) {
	codexDir, sid, _ := ParseTranscriptPath(path)
	b := &timelineBuilder{
		tl:       &Timeline{codexDir: codexDir, sessionID: sid},
		codexDir: codexDir,
	}
	hasPrompt := false
	if startLine > 0 && path != "" {
		hasPrompt = seedSubagentState(b, path, startLine)
	}
	b.tl.Events = nil
	b.tl.Owners = nil

	line := startLine
	for len(data) > 0 {
		nl := bytes.IndexByte(data, '\n')
		var raw []byte
		if nl >= 0 {
			raw, data = data[:nl], data[nl+1:]
		} else {
			raw, data = data, nil
		}
		line++
		raw = bytes.TrimSpace(raw)
		if len(raw) == 0 {
			continue
		}
		var rl rolloutLine
		if json.Unmarshal(raw, &rl) == nil {
			b.consumeLine(rl)
		}
	}
	events := make([]conv.SubagentEvent, 0, len(b.tl.Events))
	for _, he := range b.tl.Events {
		ev := conv.SubagentEvent{
			Type:          he.Type,
			Effort:        he.Effort,
			Timestamp:     he.Timestamp,
			ToolUseResult: he.ToolUseResult,
		}
		if he.Message != nil {
			ev.Message = *he.Message
		}
		if !hasPrompt && isUserPromptEvent(he) {
			ev.Prompt = true
			hasPrompt = true
		}
		events = append(events, ev)
	}
	return events, line
}

func isUserPromptEvent(he conv.HistoryEvent) bool {
	if he.Type != "user" || he.Message == nil {
		return false
	}
	for _, blk := range he.Message.Content.Blocks {
		if blk.Type == "tool_result" {
			return false
		}
		if blk.Type == "text" && strings.TrimSpace(blk.Text) != "" {
			return true
		}
	}
	return false
}

func seedSubagentState(b *timelineBuilder, path string, stopLine int64) bool {
	rr, err := openRollout(path)
	if err != nil {
		return false
	}
	defer rr.Close()
	hasPrompt := false
	for i := int64(0); i < stopLine; i++ {
		raw, rerr := rr.nextLine()
		if rerr != nil {
			break
		}
		before := len(b.tl.Events)
		var rl rolloutLine
		if json.Unmarshal(raw, &rl) == nil {
			b.consumeLine(rl)
		}
		if !hasPrompt {
			for _, he := range b.tl.Events[before:] {
				if isUserPromptEvent(he) {
					hasPrompt = true
					break
				}
			}
		}
	}
	return hasPrompt
}

// HistoryUsage 统计父会话历史回放所需的 Codex 子线程用量。
func HistoryUsage(codexDir, parentPath string) conv.SessionHistoryUsage {
	tl, err := ReadTimeline(parentPath)
	if err != nil {
		return emptyHistoryUsage()
	}
	return tl.HistoryUsage(codexDir, parentPath)
}

// HistoryUsage 复用 ReadTimeline 已读解的父会话信息统计子线程用量。
func (tl *Timeline) HistoryUsage(codexDir, parentPath string) conv.SessionHistoryUsage {
	if tl == nil {
		return HistoryUsage(codexDir, parentPath)
	}
	if codexDir == "" {
		codexDir = tl.codexDir
	}
	out := emptyHistoryUsage()
	out.MainTotal = tl.mainTokens
	if codexDir == "" || len(tl.subagentCalls) == 0 {
		return out
	}
	claimed := map[string]bool{tl.sessionID: true}
	for _, call := range tl.subagentCalls {
		if claimed[call.childID] {
			continue
		}
		totals := sumSubagentTreeUsage(codexDir, call.childID, claimed)
		if len(totals) > 0 {
			out.ByCall[call.callID] = totals
			mergeModelTokens(out.ChildModels, totals)
		}
	}
	return out
}

func emptyHistoryUsage() conv.SessionHistoryUsage {
	return conv.SessionHistoryUsage{
		ByCall:      map[string]map[string][3]int64{},
		Unmatched:   map[string][3]int64{},
		ChildModels: map[string][3]int64{},
	}
}

func sumSubagentTreeUsage(codexDir, rootID string, seen map[string]bool) map[string][3]int64 {
	totals := map[string][3]int64{}
	queue := []string{rootID}
	seen[rootID] = true
	for len(queue) > 0 {
		cid := queue[0]
		queue = queue[1:]
		files := RecordsNamed(codexDir, cid)
		if len(files) == 0 {
			continue
		}
		byModel, children := summarizeRolloutUsage(codexDir, files[0])
		mergeModelTokens(totals, byModel)
		for _, ch := range children {
			if IsSessionID(ch) && !seen[ch] {
				seen[ch] = true
				queue = append(queue, ch)
			}
		}
	}
	return totals
}

type rolloutUsageAcc struct {
	codexDir  string
	byModel   map[string][3]int64
	pending   map[string]bool
	children  []string
	model     string
	prevTotal [3]int64
	hasPrev   bool
}

func (a *rolloutUsageAcc) consume(rl rolloutLine) {
	switch rl.Type {
	case "turn_context":
		var tc turnContextPayload
		if json.Unmarshal(rl.Payload, &tc) == nil && tc.Model != "" {
			a.model = tc.Model
		}
	case "event_msg":
		a.consumeTokenCount(rl.Payload)
	case "response_item":
		a.consumeResponseItem(rl.Payload)
	}
}

func (a *rolloutUsageAcc) consumeTokenCount(payload json.RawMessage) {
	var ev eventMsgPayload
	if json.Unmarshal(payload, &ev) != nil || ev.Type != "token_count" || ev.Info == nil {
		return
	}
	var delta [3]int64
	if ev.Info.TotalTokenUsage != nil {
		cur := normalizeCodexTokens(ev.Info.TotalTokenUsage)
		delta = tokenDelta(cur, a.prevTotal, a.hasPrev)
		a.prevTotal, a.hasPrev = cur, true
	} else if ev.Info.LastTokenUsage != nil {
		delta = normalizeCodexTokens(ev.Info.LastTokenUsage)
	}
	if delta != [3]int64{} && a.model != "" {
		a.byModel[a.model] = addTriplet(a.byModel[a.model], delta)
	}
}

func (a *rolloutUsageAcc) consumeResponseItem(payload json.RawMessage) {
	var ri responseItemPayload
	if json.Unmarshal(payload, &ri) != nil {
		return
	}
	switch ri.Type {
	case "function_call", "custom_tool_call":
		if isSubagentToolName(ri.Name) && ri.CallID != "" {
			a.pending[ri.CallID] = true
		}
	case "function_call_output", "custom_tool_call_output":
		if a.pending[ri.CallID] {
			delete(a.pending, ri.CallID)
			if cid := extractChildThreadID(a.codexDir, decodeToolOutput(ri.Output)); cid != "" {
				a.children = append(a.children, cid)
			}
		}
	}
}

func summarizeRolloutUsage(codexDir, path string) (map[string][3]int64, []string) {
	rr, err := openRollout(path)
	if err != nil {
		return nil, nil
	}
	defer rr.Close()

	acc := &rolloutUsageAcc{
		codexDir: codexDir,
		byModel:  map[string][3]int64{},
		pending:  map[string]bool{},
	}
	for {
		raw, rerr := rr.nextLine()
		if rerr != nil {
			break
		}
		var rl rolloutLine
		if json.Unmarshal(raw, &rl) == nil {
			acc.consume(rl)
		}
	}
	return acc.byModel, acc.children
}

func normalizeCodexTokens(tu *tokenUsageFields) [3]int64 {
	return [3]int64{
		max(tu.InputTokens-tu.CachedInputTokens, 0),
		max(tu.OutputTokens, 0),
		max(tu.CachedInputTokens, 0),
	}
}

func tokenDelta(cur, prev [3]int64, hasPrev bool) [3]int64 {
	if !hasPrev {
		return cur
	}
	return [3]int64{
		max(cur[0]-prev[0], 0),
		max(cur[1]-prev[1], 0),
		max(cur[2]-prev[2], 0),
	}
}

func addTriplet(a, b [3]int64) [3]int64 {
	return [3]int64{a[0] + b[0], a[1] + b[1], a[2] + b[2]}
}

func mergeModelTokens(dst, src map[string][3]int64) {
	for m, v := range src {
		dst[m] = addTriplet(dst[m], v)
	}
}
