package agybridge

import (
	"cmp"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/dzshzx/Zeta/helper/agystore"
)

type acpUpdateEnvelope struct {
	SessionID string          `json:"sessionId"`
	Update    json.RawMessage `json:"update"`
}

type acpUpdateHeader struct {
	SessionUpdate string `json:"sessionUpdate"`
}

type acpChunkUpdate struct {
	Content struct {
		Type string `json:"type"`
		Text string `json:"text"`
	} `json:"content"`
}

type acpToolUpdate struct {
	ToolCallID string          `json:"toolCallId"`
	Name       string          `json:"name"`
	Title      string          `json:"title"`
	Kind       string          `json:"kind"`
	Status     string          `json:"status"`
	RawInput   json.RawMessage `json:"rawInput"`
	RawOutput  json.RawMessage `json:"rawOutput"`
	Content    []acpToolBlock  `json:"content"`
	Locations  []struct {
		Path string `json:"path"`
	} `json:"locations"`
	Meta map[string]any `json:"_meta"`
}

type acpToolBlock struct {
	Type    string `json:"type"` // "content" | "diff" | "terminal"
	Path    string `json:"path"`
	OldText string `json:"oldText"`
	NewText string `json:"newText"`
	Content struct {
		Type     string `json:"type"`
		Text     string `json:"text"`
		MimeType string `json:"mimeType"`
		Data     string `json:"data"`
	} `json:"content"`
}

type acpUsageUpdate struct {
	Used int64 `json:"used"`
	Size int64 `json:"size"`
}

type acpInfoUpdate struct {
	Title string `json:"title"`
}

type acpCommandsUpdate struct {
	AvailableCommands []struct {
		Name        string `json:"name"`
		Description string `json:"description"`
		Input       *struct {
			Hint string `json:"hint"`
		} `json:"input"`
	} `json:"availableCommands"`
}

type acpConfigUpdate struct {
	ConfigOptions []acpConfigOption `json:"configOptions"`
}

// toolImage 是工具结果里的一张图：ACP 推来的带着数据（mediaType、data），agy 落盘的只有位置 ref（见 fillToolImagesFromDisk）。
type toolImage struct {
	mediaType string
	data      string
	ref       string
}

type bgTask struct {
	id           string
	taskType     string
	description  string
	agentType    string
	async        bool
	idlePolls    int
	lastProgress string
	lastToolUses int
}

type trackedTool struct {
	name            string
	inputSent       bool
	done            bool
	rawInput        json.RawMessage
	patch           map[string]any
	texts           []string
	failed          bool // 完成时报的是失败；done 之后才有意义
	images          []toolImage
	subagentID      string
	subagentDesc    string
	subagentType    string
	subagentRole    string
	subagentPrompt  string
	subagentStarted bool
}

type turnStream struct {
	turnSeq               int
	msgID                 string
	startedMsg            bool
	msgPart               int
	blockIndex            int
	openKind              string // "" | "thinking" | "text"
	openBuf               strings.Builder
	tools                 map[string]*trackedTool
	outOfTurn             bool
	startedAt             time.Time
	idleGen               int
	usedSwarm             bool
	waitingAfterSwarmWait bool
	waitingAfterText      bool
}

func (ts *turnStream) hasRunningTool() bool {
	for _, tr := range ts.tools {
		if !tr.done {
			return true
		}
	}
	return false
}

func (ts *turnStream) isCoordinatorWaiting() bool {
	return !ts.hasRunningTool() && (ts.waitingAfterSwarmWait || ts.waitingAfterText)
}

func newTurnStream(turnSeq int) *turnStream {
	return &turnStream{
		turnSeq: turnSeq,
		msgPart: 1,
		msgID:   fmt.Sprintf("agy-turn-%d-1", turnSeq),
		tools:   map[string]*trackedTool{},
	}
}

func (ts *turnStream) advanceMsg() {
	if !ts.startedMsg {
		return
	}
	ts.startedMsg = false
	ts.msgPart++
	ts.msgID = fmt.Sprintf("agy-turn-%d-%d", ts.turnSeq, ts.msgPart)
	ts.blockIndex = 0
}

func (b *bridge) handleACPNotify(method string, params json.RawMessage) {
	if method != "session/update" {
		return
	}
	var env acpUpdateEnvelope
	if json.Unmarshal(params, &env) != nil || len(env.Update) == 0 {
		return
	}
	var hdr acpUpdateHeader
	if json.Unmarshal(env.Update, &hdr) != nil {
		return
	}
	switch hdr.SessionUpdate {
	case "agent_thought_chunk":
		if b.bufferIfPreempting(params) {
			return
		}
		b.onTextOrThoughtChunk(env.Update, "thinking")
	case "agent_message_chunk":
		if b.bufferIfPreempting(params) {
			return
		}
		b.onTextOrThoughtChunk(env.Update, "text")
	case "tool_call", "tool_call_update":
		if b.preemptedTurn != nil && b.pendingTurn != nil && !isSubagentToolUpdate(env.Update) && b.bufferIfPreempting(params) {
			return
		}
		b.onToolUpdate(env.Update)
	case "plan":
		// ACP plan 通知不会写入 transcript.jsonl，不凭空合成伪 TodoWrite 步骤，避免重开历史后步骤消失。
	case "usage_update":
		b.onUsageUpdate(env.Update)
	case "session_info_update":
		b.onSessionInfoUpdate(env.Update)
	case "available_commands_update":
		b.onCommandsUpdate(env.Update)
	case "config_option_update":
		var cu acpConfigUpdate
		if json.Unmarshal(env.Update, &cu) == nil {
			b.applyConfigOptions(cu.ConfigOptions)
		}
	}
}

func (b *bridge) bufferIfPreempting(params json.RawMessage) bool {
	if b.preemptedTurn == nil || b.pendingTurn == nil {
		return false
	}
	b.pendingUpdates = append(b.pendingUpdates, append(json.RawMessage(nil), params...))
	return true
}

func (b *bridge) ensureActiveStreamLocked() *turnStream {
	if b.curStream != nil {
		return b.curStream
	}
	if b.activeTurn != nil {
		return nil
	}
	return b.startOutOfTurnStreamLocked()
}

func (b *bridge) onTextOrThoughtChunk(raw json.RawMessage, kind string) {
	var u acpChunkUpdate
	if json.Unmarshal(raw, &u) != nil || u.Content.Text == "" {
		return
	}
	ts := b.ensureActiveStreamLocked()
	if ts == nil {
		return
	}
	if kind == "text" {
		ts.waitingAfterText = true
	} else {
		ts.waitingAfterText = false
		ts.waitingAfterSwarmWait = false
	}
	if ts.outOfTurn {
		b.touchOutOfTurnLocked()
	}
	b.ensureStreamMsg(ts)
	if ts.openKind != kind {
		b.closeOpenBlock(ts)
		ts.openKind = kind
		ts.openBuf.Reset()
		block := map[string]any{"type": kind}
		if kind == "thinking" {
			block["thinking"] = ""
			block["fold"] = true
		} else {
			block["text"] = ""
		}
		b.emitStreamEvent(map[string]any{
			"type":          "content_block_start",
			"index":         ts.blockIndex,
			"content_block": block,
		})
	}
	ts.openBuf.WriteString(u.Content.Text)
	delta := map[string]any{"type": "text_delta", "text": u.Content.Text}
	if kind == "thinking" {
		delta = map[string]any{"type": "thinking_delta", "thinking": u.Content.Text}
	}
	b.emitStreamEvent(map[string]any{
		"type":  "content_block_delta",
		"index": ts.blockIndex,
		"delta": delta,
	})
}

func isSubagentToolUpdate(raw json.RawMessage) bool {
	var u struct {
		ToolCallID string `json:"toolCallId"`
	}
	if json.Unmarshal(raw, &u) != nil || u.ToolCallID == "" {
		return false
	}
	subID, _ := splitSubagentToolCallID(u.ToolCallID)
	return subID != ""
}

func (b *bridge) onToolUpdate(raw json.RawMessage) {
	var u acpToolUpdate
	if json.Unmarshal(raw, &u) != nil || u.ToolCallID == "" {
		return
	}
	if subagentID, _ := splitSubagentToolCallID(u.ToolCallID); subagentID != "" {
		toolName, shouldBump := b.onSubagentToolUpdate(subagentID, u)
		if shouldBump {
			b.bumpAsyncProgressFromTool(subagentID, toolName, u)
		}
		return
	}
	ts := b.ensureActiveStreamLocked()
	if ts == nil {
		return
	}
	ts.waitingAfterText = false
	ts.waitingAfterSwarmWait = false
	if ts.outOfTurn {
		b.touchOutOfTurnLocked()
	}
	b.ensureStreamMsg(ts)
	b.closeOpenBlock(ts)

	tr, exists := ts.tools[u.ToolCallID]
	if !exists {
		tr = &trackedTool{name: inferToolName(u)}
		ts.tools[u.ToolCallID] = tr
		idx := ts.blockIndex
		ts.blockIndex++
		b.emitStreamEvent(map[string]any{
			"type":  "content_block_start",
			"index": idx,
			"content_block": map[string]any{
				"type": "tool_use",
				"id":   u.ToolCallID,
				"name": tr.name,
			},
		})
	}
	b.mergeToolFields(ts, u.ToolCallID, tr, u)
}

func (b *bridge) mergeToolFields(ts *turnStream, callID string, tr *trackedTool, u acpToolUpdate) {
	absorbToolUpdate(tr, u)
	if agystore.IsSwarmTool(tr.name) {
		ts.usedSwarm = true
	}
	finished := u.Status == "completed" || u.Status == "failed"
	if !tr.inputSent && (len(tr.rawInput) > 0 || finished) {
		tr.inputSent = true
		b.emitAssistantBlocks(ts.msgID, []any{
			map[string]any{"type": "tool_use", "id": callID, "name": tr.name, "input": normalizeInputObj(tr.rawInput)},
		})
	}
	if tr.name == "invoke_subagent" && finished && !tr.done {
		b.fillSubagentFromTranscript(tr, u)
	} else if agystore.IsSwarmTool(tr.name) && finished && !tr.done {
		b.fillSwarmToolFromTranscript(callID, tr, u)
	}
	if finished && !tr.done {
		b.fillToolImagesFromDisk(callID, tr)
	}
	if tr.name == "invoke_subagent" && tr.subagentID != "" && !tr.subagentStarted {
		b.emitSubagentStarted(callID, tr)
	}
	if !finished || tr.done {
		return
	}
	tr.done = true
	if tr.name == "swarm_wait" {
		ts.waitingAfterSwarmWait = true
	}
	b.emitFinishedToolResult(callID, tr, u)
	b.applySubagentKill(tr, u)
	ts.advanceMsg()
}

func (b *bridge) emitBackgroundTasksChanged() {
	list := make([]map[string]any, 0, len(b.activeTasks))
	for _, t := range b.activeTasks {
		item := map[string]any{
			"task_id":   t.id,
			"task_type": t.taskType,
		}
		if t.description != "" {
			item["description"] = t.description
		}
		if t.agentType != "" {
			item["subagent_type"] = t.agentType
		}
		list = append(list, item)
	}
	b.emit(map[string]any{
		"type":    "system",
		"subtype": "background_tasks_changed",
		"tasks":   list,
	})
}

func (b *bridge) emitSubagentStarted(callID string, tr *trackedTool) {
	tr.subagentStarted = true
	if b.claimedSubagents == nil {
		b.claimedSubagents = map[string]bool{}
	}
	b.claimedSubagents[tr.subagentID] = true
	if b.activeTasks == nil {
		b.activeTasks = map[string]*bgTask{}
	}
	b.activeTasks[tr.subagentID] = &bgTask{
		id:          tr.subagentID,
		taskType:    "local_agent",
		description: tr.subagentDesc,
		agentType:   tr.subagentType,
	}
	b.emitBackgroundTasksChanged()
	ev := map[string]any{
		"type":        "system",
		"subtype":     "task_started",
		"task_id":     tr.subagentID,
		"tool_use_id": callID,
		"task_type":   "local_agent",
	}
	if tr.subagentDesc != "" {
		ev["description"] = tr.subagentDesc
	}
	if tr.subagentType != "" {
		ev["subagent_type"] = tr.subagentType
	}
	b.emit(ev)
}

func absorbToolUpdate(tr *trackedTool, u acpToolUpdate) {
	if hasNonEmptyJSONObject(u.RawInput) {
		tr.rawInput = u.RawInput
		if name := inferToolName(u); name != "" && tr.name == "tool" {
			tr.name = name
		}
	} else if len(tr.rawInput) == 0 && len(u.Locations) > 0 && strings.TrimSpace(u.Locations[0].Path) != "" {
		if raw, err := json.Marshal(map[string]string{"Path": u.Locations[0].Path}); err == nil {
			tr.rawInput = raw
		}
	}
	var blockTexts []string
	for _, blk := range u.Content {
		switch blk.Type {
		case "diff":
			if p := buildToolPatch(blk.OldText, blk.NewText); p != nil {
				tr.patch = p
			}
		case "content":
			if blk.Content.Type == "image" && blk.Content.Data != "" {
				tr.images = append(tr.images, toolImage{
					mediaType: cmp.Or(blk.Content.MimeType, "image/png"),
					data:      blk.Content.Data,
				})
			} else if blk.Content.Text != "" {
				blockTexts = append(blockTexts, blk.Content.Text)
			}
		}
	}
	if len(blockTexts) > 0 {
		tr.texts = blockTexts
	}
	if tr.name == "invoke_subagent" {
		absorbSubagentInfo(tr, u)
	}
}

func absorbSubagentInfo(tr *trackedTool, u acpToolUpdate) {
	if tr.subagentDesc == "" && len(tr.rawInput) > 0 {
		var in struct {
			Role     string `json:"Role"`
			TypeName string `json:"TypeName"`
			Prompt   string `json:"Prompt"`
		}
		if json.Unmarshal(tr.rawInput, &in) == nil {
			tr.subagentRole = strings.TrimSpace(in.Role)
			tr.subagentType = strings.TrimSpace(in.TypeName)
			tr.subagentPrompt = strings.TrimSpace(in.Prompt)
			tr.subagentDesc = cmp.Or(tr.subagentRole, tr.subagentType)
		}
	}
	if tr.subagentID != "" {
		return
	}
	tr.subagentID = findSubagentUUID(u, tr.texts)
}

func findSubagentUUID(u acpToolUpdate, texts []string) string {
	for _, k := range []string{"conversationId", "conversation_id", "sessionId", "session_id", "agentId"} {
		if s, ok := u.Meta[k].(string); ok && agystore.IsSessionID(s) {
			return s
		}
	}
	for _, txt := range texts {
		if id := agystore.FindUUID(txt); id != "" {
			return id
		}
	}
	if len(u.RawOutput) > 0 {
		if id := agystore.FindUUID(string(u.RawOutput)); id != "" {
			return id
		}
	}
	return findUUIDInAny(u.Meta)
}

func findUUIDInAny(v any) string {
	switch x := v.(type) {
	case string:
		return agystore.FindUUID(x)
	case map[string]any:
		for _, val := range x {
			if id := findUUIDInAny(val); id != "" {
				return id
			}
		}
	case []any:
		for _, val := range x {
			if id := findUUIDInAny(val); id != "" {
				return id
			}
		}
	}
	return ""
}

// emitFinishedToolResult 发出刚完成的调用的结果，并把结果的文字和成败记在 tr 上：之后配上图时照着再发一遍（emitToolResult）。
func (b *bridge) emitFinishedToolResult(callID string, tr *trackedTool, u acpToolUpdate) {
	resText := toolResultText(tr, u.RawOutput)
	tr.texts, tr.failed = []string{resText}, u.Status == "failed"
	b.emitToolResult(callID, tr)
	if tr.name != "invoke_subagent" {
		return
	}
	if tr.subagentID == "" {
		if !tr.failed {
			b.deferSubagentCall(callID, tr)
		}
		return
	}
	b.settleSubagentCall(tr, resText)
}

// settleSubagentCall 按 invoke_subagent 的结果文字定已登记的子代理任务：后台派发的交给异步轮询，同步的就此结束。
func (b *bridge) settleSubagentCall(tr *trackedTool, resText string) {
	if isAsyncSubagentLaunch(resText) {
		b.markAsyncSubagent(tr.subagentID)
		return
	}
	status := "completed"
	if tr.failed {
		status = "failed"
	}
	b.finishActiveTask(tr.subagentID, status, "")
}

// emitToolResult 发出已完成的调用 callID 的结果：文字、图（落盘的只带位置）和结构化的改动。同一次调用可以发不止一遍，
// 核心按调用号用后一份盖掉前一份。
func (b *bridge) emitToolResult(callID string, tr *trackedTool) {
	resText := strings.Join(tr.texts, "\n")
	var content any = resText
	if len(tr.images) > 0 {
		blocks := make([]any, 0, len(tr.images)+1)
		if resText != "" {
			blocks = append(blocks, map[string]any{"type": "text", "text": resText})
		}
		for _, img := range tr.images {
			if img.ref != "" {
				blocks = append(blocks, map[string]any{"type": "image", "ref": img.ref})
				continue
			}
			blocks = append(blocks, map[string]any{
				"type":   "image",
				"source": map[string]any{"type": "base64", "media_type": img.mediaType, "data": img.data},
			})
		}
		content = blocks
	}
	ev := toolResultEvent("", callID, tr.failed, content)
	if tr.patch != nil {
		ev["tool_use_result"] = tr.patch
	} else if tr.name == "invoke_subagent" && tr.subagentID != "" {
		ev["tool_use_result"] = map[string]any{"agentId": tr.subagentID}
	}
	b.emit(ev)
}

func isAsyncSubagentLaunch(out string) bool {
	return strings.Contains(out, "Created the following subagent:") ||
		strings.Contains(out, `"conversationId"`)
}

func (b *bridge) onUsageUpdate(raw json.RawMessage) {
	var u acpUsageUpdate
	if json.Unmarshal(raw, &u) != nil {
		return
	}
	if u.Size > 0 {
		b.windowSize = u.Size
	}
	if u.Used > 0 {
		b.contextTokens = u.Used
	}
	used := b.contextTokens

	if used > 0 {
		b.emitStreamEvent(map[string]any{
			"type":  "message_delta",
			"usage": map[string]any{"input_tokens": used},
		})
	}
}

func (b *bridge) onSessionInfoUpdate(raw json.RawMessage) {
	var u acpInfoUpdate
	if json.Unmarshal(raw, &u) != nil {
		return
	}
	title := strings.TrimSpace(u.Title)
	if title == "" {
		return
	}
	sid := b.sessionID
	b.title = title
	if sid != "" {
		agystore.WriteZetaMeta(b.agyDir, sid, agystore.ZetaMeta{Title: title})
	}
	b.emit(map[string]any{"type": "system", "subtype": "session_title_changed", "title": title})
}

func (b *bridge) onCommandsUpdate(raw json.RawMessage) {
	var u acpCommandsUpdate
	if json.Unmarshal(raw, &u) != nil {
		return
	}
	cmds := make([]map[string]any, 0, len(u.AvailableCommands))
	for _, c := range u.AvailableCommands {
		if c.Name == "" || strings.HasPrefix(c.Name, "__") {
			continue
		}
		item := map[string]any{"name": c.Name, "description": c.Description}
		if c.Input != nil && c.Input.Hint != "" {
			item["argumentHint"] = c.Input.Hint
		} else if c.Name == "boost" {
			item["argumentHint"] = "<task>"
		}
		cmds = append(cmds, item)
	}
	data, _ := json.Marshal(cmds)
	b.commands = data
	select {
	case b.commandsReady <- struct{}{}:
	default:
	}
	b.emit(map[string]any{
		"type":     "system",
		"subtype":  "commands_updated",
		"commands": json.RawMessage(data),
	})
}

func (b *bridge) ensureStreamMsg(ts *turnStream) {
	if ts.startedMsg {
		return
	}
	ts.startedMsg = true
	b.emitStreamEvent(map[string]any{
		"type":    "message_start",
		"message": map[string]any{"id": ts.msgID, "model": b.currentModel},
	})
}

func (b *bridge) closeOpenBlock(ts *turnStream) {
	if ts.openKind == "" {
		return
	}
	kind := ts.openKind
	text := ts.openBuf.String()
	idx := ts.blockIndex
	ts.blockIndex++
	ts.openKind = ""
	ts.openBuf.Reset()

	b.emitStreamEvent(map[string]any{"type": "content_block_stop", "index": idx})
	block := map[string]any{"type": kind}
	if kind == "thinking" {
		block["thinking"] = text
		block["fold"] = true
	} else {
		block["text"] = text
	}
	b.emitAssistantBlocks(ts.msgID, []any{block})
}

func (b *bridge) emitStreamEvent(ev map[string]any) {
	b.emit(map[string]any{"type": "stream_event", "event": ev})
}

func (b *bridge) emitAssistantBlocks(msgID string, blocks []any) {
	b.emitAssistantBlocksFor("", msgID, blocks)
}

func (b *bridge) emitAssistantBlocksFor(parentToolUseID, msgID string, blocks []any) {
	ev := map[string]any{
		"type": "assistant",
		"message": map[string]any{
			"id":      msgID,
			"model":   b.currentModel,
			"content": blocks,
		},
	}
	if parentToolUseID != "" {
		ev["parent_tool_use_id"] = parentToolUseID
	}
	b.emit(ev)
}

func toolResultText(tr *trackedTool, rawOutput json.RawMessage) string {
	resText := strings.Join(tr.texts, "\n")
	if resText == "" && len(rawOutput) > 0 && string(rawOutput) != "null" {
		resText = stringifyOutput(rawOutput)
	}
	return resText
}

func toolResultEvent(parentToolUseID, callID string, isError bool, content any) map[string]any {
	ev := map[string]any{
		"type": "user",
		"message": map[string]any{
			"content": []any{
				map[string]any{
					"type":        "tool_result",
					"tool_use_id": callID,
					"is_error":    isError,
					"content":     content,
				},
			},
		},
	}
	if parentToolUseID != "" {
		ev["parent_tool_use_id"] = parentToolUseID
	}
	return ev
}

func inferToolName(u acpToolUpdate) string {
	if s := strings.TrimSpace(u.Name); s != "" {
		return agystore.NormalizeMCPToolName(s)
	}
	for _, k := range []string{"toolName", "name", "tool_name"} {
		if s, ok := u.Meta[k].(string); ok && s != "" {
			return agystore.NormalizeMCPToolName(s)
		}
	}
	var in map[string]any
	_ = json.Unmarshal(u.RawInput, &in)
	if n := inferFromInputKeys(in, u.Kind); n != "" {
		return n
	}
	t := strings.TrimSpace(u.Title)
	if t != "" && !strings.ContainsAny(t, " \t\n/") {
		return agystore.NormalizeMCPToolName(t)
	}
	switch u.Kind {
	case "execute":
		return "run_command"
	case "read":
		return "read_file"
	case "edit":
		return "edit_file"
	case "search":
		return "grep_search"
	case "fetch":
		return "search_web"
	}
	return cmp.Or(t, "tool")
}

func inferFromInputKeys(in map[string]any, kind string) string {
	if len(in) == 0 {
		return ""
	}
	switch {
	case in["questions"] != nil:
		return "AskUserQuestion"
	case in["steps"] != nil:
		return "update_steps"
	case in["plan"] != nil && kind == "other":
		return "exit_plan_mode"
	case in["TypeName"] != nil && in["Prompt"] != nil:
		return "invoke_subagent"
	case in["TaskId"] == nil && isManageSubagentsAction(in["Action"]):
		// manage_task（管后台任务的）也有 Action，它带 TaskId
		return "manage_subagents"
	case in["CommandLine"] != nil:
		return "run_command"
	case in["Target"] != nil && in["Replacement"] != nil:
		return "edit_file"
	case in["Content"] != nil && in["Path"] != nil:
		return "write_file"
	case in["SearchPath"] != nil && in["Query"] != nil:
		return "grep_search"
	case in["SearchDirectory"] != nil && in["Pattern"] != nil:
		return "find_by_name"
	case in["ServerName"] != nil && in["ToolName"] != nil:
		if n := agystore.NormalizeToolName("call_mcp_tool", in); n != "call_mcp_tool" {
			return n
		}
	case in["Path"] != nil && kind == "read":
		return "read_file"
	case in["query"] != nil:
		return "search_web"
	}
	return ""
}

// isManageSubagentsAction 认 manage_subagents 的 Action 参数（list、kill、kill_all；记录里是 JSON 编码过的字符串）。
func isManageSubagentsAction(v any) bool {
	s, _ := v.(string)
	switch strings.Trim(s, `"`) {
	case "list", "kill", "kill_all":
		return true
	}
	return false
}

func hasNonEmptyJSONObject(raw json.RawMessage) bool {
	s := strings.TrimSpace(string(raw))
	return strings.HasPrefix(s, "{") && s != "{}"
}

func stringifyOutput(raw json.RawMessage) string {
	var s string
	if json.Unmarshal(raw, &s) == nil {
		return s
	}
	var m map[string]any
	if json.Unmarshal(raw, &m) == nil {
		for _, k := range []string{"output", "content", "text", "result"} {
			if v, ok := m[k].(string); ok && v != "" {
				return v
			}
		}
	}
	return string(raw)
}

// fillSubagentFromTranscript：invoke_subagent 完成时 ACP 没带子代理 UUID 或结果文字（agy 1.5.20 两样都不带），
// 按调用参数到父会话 transcript.jsonl 里补上；结果文字只在查到的就是这个子代理时采用，后台子代理是「Created the following subagent」回执。
func (b *bridge) fillSubagentFromTranscript(tr *trackedTool, u acpToolUpdate) {
	missingText := toolResultText(tr, u.RawOutput) == ""
	if tr.subagentID != "" && !missingText {
		return
	}
	childID, output := agystore.FindSubagentByCall(b.agyDir, b.sessionID, tr.subagentRole, tr.subagentType, tr.subagentPrompt, b.claimedSubagents)
	if childID == "" || tr.subagentID != "" && tr.subagentID != childID {
		return
	}
	tr.subagentID = childID
	if missingText && output != "" {
		tr.texts = []string{output}
	}
}
