package agybridge

import (
	"cmp"
	"encoding/json"
	"strings"
	"time"

	"github.com/dzshzx/Zeta/helper/agystore"
	"github.com/dzshzx/Zeta/helper/bridgekit"
	"github.com/dzshzx/Zeta/helper/usage"
)

type acpUpdateEnvelope struct {
	SessionID string          `json:"sessionId"`
	Update    json.RawMessage `json:"update"`
}

type acpUpdateHeader struct {
	SessionUpdate string `json:"sessionUpdate"`
}

type acpChunkUpdate struct {
	MessageID string `json:"messageId"`
	Content   struct {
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
	Meta struct {
		Antigravity struct {
			TurnUsage *acpUsage `json:"turnUsage"`
		} `json:"antigravity"`
	} `json:"_meta"`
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

// toolImage 是工具结果里的一张图：ACP 推来的带着数据（mediaType、data），agy 存到磁盘的只有位置 ref（见 fillToolImagesFromDisk）。
type toolImage struct {
	mediaType string
	data      string
	ref       string
}

type bgTask struct {
	id            string
	taskType      string
	description   string
	agentType     string
	async         bool
	idlePolls     int
	failPolls     int
	revivedAt     time.Time
	lastACPUpdate time.Time
	lastProgress  string
	lastToolUses  int
}

type trackedTool struct {
	backgroundID    string
	name            string
	inputSent       bool
	done            bool
	rawInput        json.RawMessage
	patch           map[string]any
	texts           []string
	failed          bool
	images          []toolImage
	subagentID      string
	subagentDesc    string
	subagentType    string
	subagentRole    string
	subagentPrompt  string
	subagentStarted bool
}

type agyStepTimer struct {
	reqStartMs        int64
	firstTokenMs      int64
	lastTokenMs       int64
	streamEndMs       int64
	unsettledDecodeMs int64
	settledTurnOut    int64
}

func (st *agyStepTimer) markRequestStart(now int64) {
	if now <= 0 {
		return
	}
	st.stashActiveDecode(now)
	st.reqStartMs = now
}

func (st *agyStepTimer) recordToken(now int64) usage.StepTiming {
	if now <= 0 {
		return usage.StepTiming{}
	}
	if st.firstTokenMs > 0 && st.streamEndMs > 0 {
		st.stashActiveDecode(now)
	}
	if st.firstTokenMs == 0 {
		st.firstTokenMs = now
		st.lastTokenMs = now
		st.streamEndMs = 0
		if st.reqStartMs > 0 && now >= st.reqStartMs {
			ttft := usage.NewTTFTStep(now - st.reqStartMs)
			st.reqStartMs = 0
			return ttft
		}
		return usage.StepTiming{}
	}
	if now > st.lastTokenMs {
		st.lastTokenMs = now
	}
	return usage.StepTiming{}
}

func (st *agyStepTimer) lockStreamEnd(now int64) {
	if st.firstTokenMs > 0 && st.streamEndMs == 0 && now > 0 {
		st.streamEndMs = max(st.lastTokenMs, now)
	}
}

func (st *agyStepTimer) stashActiveDecode(now int64) {
	if st.firstTokenMs <= 0 {
		return
	}
	end := st.streamEndMs
	if end <= 0 {
		end = max(st.lastTokenMs, now)
	}
	if d := end - st.firstTokenMs; d > 0 {
		st.unsettledDecodeMs += d
	}
	st.firstTokenMs = 0
	st.lastTokenMs = 0
	st.streamEndMs = 0
}

func (st *agyStepTimer) consumeDecodeMs(now int64) int64 {
	st.stashActiveDecode(now)
	d := st.unsettledDecodeMs
	st.unsettledDecodeMs = 0
	return d
}

type turnStream struct {
	*bridgekit.TurnStream
	tools                 map[string]*trackedTool
	outOfTurn             bool
	turnUsage             *acpUsage
	startedAt             time.Time
	idleGen               int
	usedSwarm             bool
	waitingAfterSwarmWait bool
	waitingAfterText      bool
	lastMessageID         string
	timing                agyStepTimer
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

func (b *bridge) newTurnStream() *turnStream {
	return &turnStream{
		TurnStream: bridgekit.NewTurnStream(b.ids.Next("agy-turn-"), b.Emit, func() string { return b.currentModel }),
		tools:      map[string]*trackedTool{},
	}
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
		b.onConfigOptionUpdate(env.Update)
	}
}

func (b *bridge) onConfigOptionUpdate(raw json.RawMessage) {
	var cu acpConfigUpdate
	if json.Unmarshal(raw, &cu) != nil {
		return
	}
	prevMode, prevModel, prevEffort := b.effectiveMode(), b.currentModel, b.currentEffort
	b.applyConfigOptions(cu.ConfigOptions)
	if b.effectiveMode() != prevMode {
		b.emitModeStatus()
	}
	sid := b.SessionID()
	if sid == "" || (b.currentModel == prevModel && b.currentEffort == prevEffort) {
		return
	}
	b.PostConfigRPC(func() {
		var curSID, curModel, curEffort string
		if !b.RunOnLoop(func() {
			if b.Closing.Load() {
				return
			}
			curSID, curModel, curEffort = b.SessionID(), b.currentModel, b.currentEffort
		}) || curSID == "" || curSID != sid {
			return
		}
		b.saveModelEffortMeta(curSID, curModel, curEffort)
	})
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
	if b.activeTurn != nil || b.inFlightTurns > 0 {
		return nil
	}
	return b.startOutOfTurnStreamLocked()
}

func (b *bridge) flushHandedOffStepSteersLocked(ts *turnStream) {
	if b.stepInjectHandedOff && !ts.hasRunningTool() {
		b.flushPendingStepSteersLocked()
	}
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
	if b.stepInjectHandedOff {
		b.flushPendingStepSteersLocked()
	}
	if u.MessageID != "" && !ts.outOfTurn {
		ts.lastMessageID = u.MessageID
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
	if st := ts.timing.recordToken(b.Now().UnixMilli()); !st.Empty() {
		b.Emit(bridgekit.StreamEvent(map[string]any{
			"type":        "step_timing",
			"step_timing": st,
		}))
	}
	ts.WriteDelta(kind, u.Content.Text)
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
	tr, exists := ts.tools[u.ToolCallID]
	if !exists && b.stepInjectHandedOff {
		b.flushPendingStepSteersLocked()
	} else {
		b.flushHandedOffStepSteersLocked(ts)
	}
	ts.waitingAfterText = false
	ts.waitingAfterSwarmWait = false
	if ts.outOfTurn {
		b.touchOutOfTurnLocked()
	}

	if !exists {
		ts.timing.lockStreamEnd(b.Now().UnixMilli())
		tr = &trackedTool{name: b.inferToolName(u)}
		ts.tools[u.ToolCallID] = tr
		ts.StartToolBlock(u.ToolCallID, tr.name)
	} else {
		ts.BeginToolPrep()
	}
	b.mergeToolFields(ts, u.ToolCallID, tr, u)
}

func (b *bridge) mergeToolFields(ts *turnStream, callID string, tr *trackedTool, u acpToolUpdate) {
	b.absorbToolUpdate(tr, u)
	if agystore.IsSwarmTool(tr.name) {
		ts.usedSwarm = true
	}
	finished := u.Status == "completed" || u.Status == "failed"
	if !tr.inputSent && (len(tr.rawInput) > 0 || finished) {
		tr.inputSent = true
		ts.EmitToolInput(callID, tr.name, normalizeInputObj(tr.rawInput))
	}
	if tr.name == "invoke_subagent" && finished && !tr.done {
		b.fillSubagentFromTranscript(tr, u)
	} else if (agystore.IsSwarmTool(tr.name) || tr.name == "manage_task") && finished && !tr.done {
		b.fillSwarmToolFromTranscript(callID, tr, u)
	}
	if finished && !tr.done {
		b.fillToolImagesFromDisk(callID, tr)
		b.claimSwarmOutputs(false)
	}
	if tr.name == "invoke_subagent" && tr.subagentID != "" && !tr.subagentStarted {
		b.emitSubagentStarted(callID, tr)
	}
	if !finished && tr.name == "run_command" && len(tr.rawInput) > 0 && b.agyDir != "" {
		b.ensureAsyncWatch()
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
	if tr.name == "send_message" && !tr.failed {
		b.reviveSubagentOnSendMessage(callID, tr)
	}
	ts.AdvanceMsg()
	if !ts.hasRunningTool() && tr.name != "swarm_wait" {
		ts.timing.markRequestStart(b.Now().UnixMilli())
	}
	b.flushHandedOffStepSteersLocked(ts)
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
	b.Emit(map[string]any{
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
	if b.knownSubagents == nil {
		b.knownSubagents = map[string]knownSubagent{}
	}
	b.knownSubagents[tr.subagentID] = knownSubagent{
		toolUseID:   callID,
		description: tr.subagentDesc,
		agentType:   tr.subagentType,
	}
	b.registerActiveTask(&bgTask{
		id:          tr.subagentID,
		taskType:    "local_agent",
		description: tr.subagentDesc,
		agentType:   tr.subagentType,
	}, callID, false)
}

func (b *bridge) absorbToolUpdate(tr *trackedTool, u acpToolUpdate) {
	if hasNonEmptyJSONObject(u.RawInput) {
		tr.rawInput = u.RawInput
		if tr.name == "tool" || tr.name == "call_mcp_tool" {
			if name := b.inferToolName(u); name != "" {
				tr.name = name
			}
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

func (b *bridge) emitFinishedToolResult(callID string, tr *trackedTool, u acpToolUpdate) {
	resText := toolResultText(tr, u.RawOutput)
	tr.texts, tr.failed = []string{resText}, u.Status == "failed"
	b.emitToolResult("", callID, tr)
	switch tr.name {
	case "run_command":
		b.settleBackgroundCommand(callID, tr, agystore.ParseBgCommandID(resText))
		return
	case "manage_task":
		b.applyManageTaskUpdate(tr, resText)
		return
	case "invoke_subagent":
	default:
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
	if tr.failed {
		b.finishActiveTask(tr.subagentID, "failed", "")
		return
	}
	if isAsyncSubagentLaunch(resText) {
		b.markAsyncSubagent(tr.subagentID)
		return
	}
	b.finishActiveTask(tr.subagentID, "completed", "")
}

func (b *bridge) emitToolResult(parentID, callID string, tr *trackedTool) {
	var images []any
	for _, img := range tr.images {
		if img.ref != "" {
			images = append(images, map[string]any{"type": "image", "ref": img.ref})
		} else {
			images = append(images, bridgekit.ImageBlock(img.mediaType, img.data))
		}
	}
	ev := bridgekit.ToolResultEvent(parentID, callID, tr.failed, bridgekit.ResultContent(strings.Join(tr.texts, "\n"), images))
	if tr.patch != nil {
		ev["tool_use_result"] = tr.patch
	} else if tr.name == "invoke_subagent" && tr.subagentID != "" {
		ev["tool_use_result"] = map[string]any{"agentId": tr.subagentID}
	}
	b.Emit(ev)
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
	var stepTiming usage.StepTiming
	if ts := b.curStream; ts != nil && u.Meta.Antigravity.TurnUsage != nil {
		tu := u.Meta.Antigravity.TurnUsage
		// 轮外唤醒没有 session/prompt 应答。只取最后一次累计值，正常轮次仍只按应答结算。
		if ts.outOfTurn {
			ts.turnUsage = tu
		}
		_, curOut, _, _ := agystore.NormalizeUsage(
			tu.InputTokens, tu.OutputTokens, tu.CachedReadTokens, tu.CachedWriteTokens, tu.ThoughtTokens,
		)
		if stepOut := curOut - ts.timing.settledTurnOut; stepOut > 0 {
			ts.timing.settledTurnOut = curOut
			decMs := ts.timing.consumeDecodeMs(b.Now().UnixMilli())
			stepTiming = usage.NewDecodeStep(decMs, stepOut)
		}
	}
	if u.Size > 0 {
		b.windowSize = u.Size
	}
	if u.Used > 0 {
		b.contextTokens = u.Used
	}
	used := b.contextTokens

	if used > 0 || !stepTiming.Empty() {
		ev := map[string]any{"type": "message_delta"}
		if used > 0 {
			ev["usage"] = map[string]any{"input_tokens": used}
		}
		if !stepTiming.Empty() {
			ev["step_timing"] = stepTiming
		}
		b.Emit(bridgekit.StreamEvent(ev))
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
	sid := b.SessionID()
	b.title = title
	if sid != "" {
		agystore.WriteZetaMeta(b.agyDir, sid, agystore.ZetaMeta{Title: title})
	}
	b.Emit(map[string]any{"type": "system", "subtype": "session_title_changed", "title": title})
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
	b.Emit(map[string]any{
		"type":     "system",
		"subtype":  "commands_updated",
		"commands": json.RawMessage(data),
	})
}

func toolResultText(tr *trackedTool, rawOutput json.RawMessage) string {
	resText := strings.Join(tr.texts, "\n")
	if resText == "" && len(rawOutput) > 0 && string(rawOutput) != "null" {
		resText = stringifyOutput(rawOutput)
	}
	return resText
}

func (b *bridge) inferToolName(u acpToolUpdate) string {
	return inferToolNameFor(u, b.home, b.opts.Cwd)
}

func inferToolName(u acpToolUpdate) string {
	return inferToolNameFor(u, "", "")
}

func inferToolNameFor(u acpToolUpdate, home, cwd string) string {
	var (
		in       map[string]any
		inParsed bool
	)
	parseIn := func() map[string]any {
		if !inParsed {
			inParsed = true
			_ = json.Unmarshal(u.RawInput, &in)
		}
		return in
	}
	normalize := func(raw string) string {
		var args map[string]any
		if raw == "call_mcp_tool" {
			args = parseIn()
		}
		return agystore.NormalizeToolNameFor(raw, args, home, cwd)
	}
	if s := strings.TrimSpace(u.Name); s != "" {
		return normalize(s)
	}
	for _, k := range []string{"toolName", "name", "tool_name"} {
		if s, ok := u.Meta[k].(string); ok && s != "" {
			return normalize(s)
		}
	}
	if n := inferFromInputKeysFor(parseIn(), u.Kind, home, cwd); n != "" {
		return n
	}
	t := strings.TrimSpace(u.Title)
	if t != "" && !strings.ContainsAny(t, " \t\n/") {
		return normalize(t)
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

func inferFromInputKeysFor(in map[string]any, kind, home, cwd string) string {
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
	case in["Recipient"] != nil && in["Message"] != nil:
		return "send_message"
	case in["TaskId"] == nil && isManageSubagentsAction(in["Action"]):
		// manage_task（管后台任务的）也有 Action，它带 TaskId
		return "manage_subagents"
	case in["TaskId"] != nil && in["Action"] != nil:
		return "manage_task"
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
		if n := agystore.NormalizeToolNameFor("call_mcp_tool", in, home, cwd); n != "call_mcp_tool" {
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
	m := agystore.FindSubagentsByCalls(b.agyDir, b.SessionID(), []agystore.SubagentCallArgs{subagentCallArgs(tr)}, b.claimedSubagents)[0]
	if m.ChildID == "" || tr.subagentID != "" && tr.subagentID != m.ChildID {
		return
	}
	tr.subagentID = m.ChildID
	if missingText && m.Output != "" {
		tr.texts = []string{m.Output}
	}
}
