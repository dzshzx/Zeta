package codexbridge

import (
	"cmp"
	"encoding/json"
	"slices"
	"strings"

	codexacct "github.com/dzshzx/Zeta/helper/accounts/codex"
	"github.com/dzshzx/Zeta/helper/bridgekit"
	"github.com/dzshzx/Zeta/helper/bridgeproto"
	"github.com/dzshzx/Zeta/helper/codexitem"
	"github.com/dzshzx/Zeta/helper/tasks"
	"github.com/dzshzx/Zeta/helper/usage"
)

type tokenBreakdown struct {
	InputTokens           int64 `json:"inputTokens"`
	CachedInputTokens     int64 `json:"cachedInputTokens"`
	CacheWriteInputTokens int64 `json:"cacheWriteInputTokens"`
	OutputTokens          int64 `json:"outputTokens"`
	ReasoningOutputTokens int64 `json:"reasoningOutputTokens"`
	TotalTokens           int64 `json:"totalTokens"`
}

func (u *tokenBreakdown) tokens() *usage.Tokens {
	if u == nil {
		return nil
	}
	return &usage.Tokens{
		Input: max(u.InputTokens-u.CachedInputTokens, 0), Output: u.OutputTokens,
		CacheRead: u.CachedInputTokens, CacheWrite: u.CacheWriteInputTokens,
	}
}

type bgTask struct {
	turnID      string
	id          string
	taskType    bridgeproto.TaskType
	description string
	tool        *trackedTool
}

const maxTaskOutputBytes = tasks.MaxOutputBytes

type trackedTool struct {
	name         string
	isCommand    bool
	command      string
	callSent     bool
	inputSent    bool
	done         bool
	lastProgress string
	outputBuf    strings.Builder
	totalBytes   int64
}

func (tr *trackedTool) tailOutput(maxBytes int) (text string, total int64, truncated bool) {
	return tasks.TailUTF8(tr.outputBuf.String(), tr.totalBytes, maxBytes)
}

type turnStream struct {
	*bridgekit.StreamEmitter
	streamedItems map[string]bool
	tools         map[string]*trackedTool
	timing        usage.StepTimer
	inReview      bool
}

func (ts *turnStream) hasRunningTool() bool {
	for _, tr := range ts.tools {
		if !tr.done {
			return true
		}
	}
	return false
}

func (b *bridge) newTurnStream() *turnStream {
	t := b.activeTurn
	return &turnStream{
		StreamEmitter: bridgekit.NewStreamEmitter(&b.bus, b.ids.Next("codex-turn-"), func() string { return t.usage.Model }),
		streamedItems: map[string]bool{},
		tools:         map[string]*trackedTool{},
	}
}

// handleServerNotify 处理 app-server 的通知。
func (b *bridge) handleServerNotify(method string, params json.RawMessage) {
	if method == "serverRequest/resolved" {
		b.onRequestResolved(params)
		return
	}
	var tid string
	if len(b.titleThreads) > 0 {
		tid = threadIDFromParams(params)
		if tt, ok := b.titleThreads[tid]; ok {
			b.onTitleThreadNotify(tt, method, params)
			return
		}
	}
	if other := b.otherThreadID(tid, params); other != "" {
		if method == "turn/completed" {
			b.onSubagentTurnCompleted(other, params)
		}
		return
	}
	switch method {
	case "turn/started":
		b.onTurnStarted(params)
	case "turn/completed":
		b.onTurnCompleted(params)
	case "item/agentMessage/delta", "item/plan/delta":
		b.onTextDelta(params, "text")
	case "item/reasoning/textDelta", "item/reasoning/summaryTextDelta":
		b.onTextDelta(params, "thinking")
	case "item/reasoning/summaryPartAdded":
		b.onReasoningPartAdded(params)
	case "item/commandExecution/outputDelta", "item/fileChange/outputDelta":
		b.onToolOutputDelta(params)
	case "item/mcpToolCall/progress":
		b.onMCPToolProgress(params)
	case "item/started":
		b.onItemStarted(params)
	case "item/completed":
		b.onItemCompleted(params)
	case "turn/plan/updated":
		b.onTurnPlanUpdated(params)
	case "thread/tokenUsage/updated":
		b.onTokenUsageUpdated(params)
	case "thread/name/updated":
		b.onThreadNameUpdated(params)
	case "thread/compacted":
		b.compactBoundary(params, "")
	case "account/rateLimits/updated":
		b.onRateLimitsUpdated(params)
	case "skills/changed":
		go b.reloadSkillsAndEmit()
	case "error":
		b.onErrorNotification(params)
	case "warning", "guardianWarning", "configWarning", "model/rerouted", "mcpServer/startupStatus/updated", "hook/completed":
		b.onNoticeNotification(method, params)
	}
}

func (b *bridge) otherThread(params json.RawMessage) string {
	return b.otherThreadID("", params)
}

func (b *bridge) otherThreadID(tid string, params json.RawMessage) string {
	sid := b.SessionID()
	if sid == "" {
		return ""
	}
	if tid == "" {
		tid = threadIDFromParams(params)
	}
	if tid == "" || tid == sid {
		return ""
	}
	return tid
}

func (b *bridge) onSubagentTurnCompleted(threadID string, raw json.RawMessage) {
	var p struct {
		Turn agentTurn `json:"turn"`
	}
	if json.Unmarshal(raw, &p) != nil {
		return
	}
	if task := b.activeTasks[threadID]; task != nil && task.turnID != "" && task.turnID != p.Turn.ID {
		return
	}
	b.cancelAgentPrompts(threadID, p.Turn.ID)
	switch p.Turn.Status {
	case "completed":
		b.finishSubagentTask(threadID, "completed")
	case "failed":
		b.finishSubagentTask(threadID, "failed")
	case "interrupted":
		b.finishSubagentTask(threadID, "stopped")
	}
}

func (b *bridge) compactBoundary(raw json.RawMessage, itemID string) {
	var p struct {
		TurnID string `json:"turnId"`
	}
	t := b.activeTurn
	if json.Unmarshal(raw, &p) != nil || !t.matches(p.TurnID) {
		return
	}
	if t.lastCompactID != "" && (itemID == "" || itemID == t.lastCompactID) {
		return
	}
	if t.lastCompactID == "legacy" && itemID != "" {
		t.lastCompactID = itemID
		return
	}
	t.lastCompactID = cmp.Or(itemID, "legacy")
	b.emitBus(bridgeproto.Header{SessionID: t.sid}, bridgeproto.CompactBoundaryBody{
		Trigger: "auto",
		Anchor:  itemID,
	})
}

func (t *turnState) matches(turnID string) bool {
	return t != nil && !t.finished && t.sid != "" &&
		(turnID == "" || turnID == t.turnID || (t.turnID == "" && turnID != t.prevTurnID))
}

func (b *bridge) onTurnStarted(raw json.RawMessage) {
	var p struct {
		Turn struct {
			ID string `json:"id"`
		} `json:"turn"`
	}
	if json.Unmarshal(raw, &p) != nil {
		return
	}
	if t := b.activeTurn; p.Turn.ID != "" && t.matches(p.Turn.ID) && t.turnID == "" {
		b.setTurnIDLocked(t, p.Turn.ID)
	}
}

func (b *bridge) emitTurnBound(uuid, turnID string) {
	if turnID != "" {
		b.emitBus(bridgeproto.Header{}, bridgeproto.TurnBoundBody{
			TurnID:      turnID,
			CommandUUID: uuid,
		})
	}
}

func (b *bridge) setTurnIDLocked(t *turnState, id string) {
	t.turnID = id
	b.emitTurnBound(t.q.UUID, id)
	sid := b.SessionID()
	switch {
	case t.finished || sid == "":
	case t.interrupted:
		b.interruptAsync(sid, id)
	default:
		b.pumpSteersLocked(t)
	}
}

func (b *bridge) interruptAsync(sid, turnID string) {
	go func() { _, _ = b.rpc.Call("turn/interrupt", map[string]any{"threadId": sid, "turnId": turnID}) }()
}

func (b *bridge) onTurnCompleted(raw json.RawMessage) {
	var p struct {
		Turn struct {
			ID         string `json:"id"`
			Status     string `json:"status"`
			DurationMs int64  `json:"durationMs"`
			Error      *struct {
				Message string `json:"message"`
			} `json:"error"`
		} `json:"turn"`
	}
	if json.Unmarshal(raw, &p) != nil {
		return
	}
	t := b.activeTurn
	if !t.matches(p.Turn.ID) {
		return
	}
	errMsg := ""
	if p.Turn.Error != nil {
		errMsg = p.Turn.Error.Message
	}
	dur := p.Turn.DurationMs
	if dur <= 0 {
		dur = max(int64(0), b.Now().Sub(t.start).Milliseconds())
	}
	b.finishActiveTurnLocked(p.Turn.Status, errMsg, dur)
}

func (b *bridge) onErrorNotification(raw json.RawMessage) {
	var p struct {
		WillRetry bool   `json:"willRetry"`
		TurnID    string `json:"turnId"`
		Error     struct {
			Message string `json:"message"`
		} `json:"error"`
	}
	t := b.activeTurn
	if json.Unmarshal(raw, &p) != nil || !t.matches(p.TurnID) {
		return
	}
	if p.WillRetry {
		b.emitRetrying(p.Error.Message)
		return
	}
	dur := max(int64(0), b.Now().Sub(t.start).Milliseconds())
	b.finishActiveTurnLocked("failed", cmp.Or(p.Error.Message, "codex turn failed"), dur)
}

func (b *bridge) onTextDelta(raw json.RawMessage, kind string) {
	var p struct {
		TurnID string `json:"turnId"`
		ItemID string `json:"itemId"`
		Delta  string `json:"delta"`
	}
	if json.Unmarshal(raw, &p) != nil || p.Delta == "" {
		return
	}
	ts := b.streamFor(p.TurnID)
	if ts == nil {
		return
	}
	if p.ItemID != "" {
		ts.streamedItems[p.ItemID] = true
	}
	ts.timing.RecordToken(b.Now().UnixMilli())
	ts.WriteDelta(kind, p.Delta)
}

func (b *bridge) lookupTool(ts *turnStream, id string) *trackedTool {
	if ts != nil {
		if tr := ts.tools[id]; tr != nil {
			return tr
		}
	}
	if t := b.activeTasks[id]; t != nil && t.tool != nil {
		return t.tool
	}
	return nil
}

func (b *bridge) onToolOutputDelta(raw json.RawMessage) {
	var p struct {
		TurnID string `json:"turnId"`
		ItemID string `json:"itemId"`
		Delta  string `json:"delta"`
	}
	if json.Unmarshal(raw, &p) != nil || p.ItemID == "" || p.Delta == "" {
		return
	}
	if tr := b.lookupTool(b.streamFor(p.TurnID), p.ItemID); tr != nil {
		tr.outputBuf.WriteString(p.Delta)
		tr.totalBytes += int64(len(p.Delta))
		b.emitBus(bridgeproto.Header{}, bridgeproto.ToolUpdateBody{
			ToolCallID: p.ItemID,
			Name:       tr.name,
			Status:     bridgeproto.ToolInProgress,
			Terminals: []bridgeproto.ToolTerminalBlock{{
				TerminalID:  p.ItemID,
				OutputDelta: p.Delta,
				Running:     true,
			}},
		})
	}
}

// onMCPToolProgress 处理 Codex 0.180.0 MCP 长任务进度通知（item/mcpToolCall/progress），
// 就地刷新该步骤的进行中状态，不混入命令终端缓冲，也不重复下发相同文案。
func (b *bridge) onMCPToolProgress(raw json.RawMessage) {
	var p struct {
		TurnID  string `json:"turnId"`
		ItemID  string `json:"itemId"`
		Message string `json:"message"`
	}
	if json.Unmarshal(raw, &p) != nil || p.ItemID == "" {
		return
	}
	ts := b.streamFor(p.TurnID)
	if ts == nil {
		return
	}
	tr := ts.tools[p.ItemID]
	if tr == nil || tr.done {
		return
	}
	msg := strings.TrimSpace(p.Message)
	if msg == "" || msg == tr.lastProgress {
		return
	}
	tr.lastProgress = msg
	b.emitBus(bridgeproto.Header{}, bridgeproto.ToolUpdateBody{
		ToolCallID: p.ItemID,
		Name:       tr.name,
		Status:     bridgeproto.ToolInProgress,
		Content:    []bridgeproto.ToolContentBlock{{Type: "text", Text: msg}},
	})
}

// clearPendingProgressLocked 在轮次结束前清理仍停留瞬时 MCP 进度的未完成步骤（如被打断未发 item/completed）。
func (b *bridge) clearPendingProgressLocked(ts *turnStream, turnStatus string) {
	if ts == nil || len(ts.tools) == 0 {
		return
	}
	var ids []string
	for id, tr := range ts.tools {
		if tr != nil && !tr.done && tr.lastProgress != "" {
			ids = append(ids, id)
		}
	}
	if len(ids) == 0 {
		return
	}
	slices.Sort(ids)
	status := bridgeproto.ToolCompleted
	isErr := false
	switch turnStatus {
	case "interrupted":
		status = bridgeproto.ToolCancelled
		isErr = true
	case "failed":
		status = bridgeproto.ToolFailed
		isErr = true
	}
	for _, id := range ids {
		tr := ts.tools[id]
		tr.done = true
		tr.lastProgress = ""
		b.emitBus(bridgeproto.Header{}, bridgeproto.ToolResultBody{
			ToolCallID: id,
			Name:       tr.name,
			Status:     status,
			IsError:    isErr,
		})
	}
}

func popNextSteerLocked(t *turnState) *queuedSteer {
	for len(t.pendingSteers) > 0 {
		st := t.pendingSteers[0]
		t.pendingSteers = t.pendingSteers[1:]
		if st.cancelled || st.consumed {
			continue
		}
		st.consumed = true
		return st
	}
	return nil
}

func (b *bridge) streamFor(turnID string) *turnStream {
	if !b.activeTurn.matches(turnID) {
		return nil
	}
	return b.curStream
}

func parseItemParams(raw json.RawMessage) (codexitem.Item, string, bool) {
	var env struct {
		TurnID string          `json:"turnId"`
		Item   json.RawMessage `json:"item"`
	}
	if json.Unmarshal(raw, &env) != nil {
		return codexitem.Item{}, "", false
	}
	it, ok := codexitem.Parse(env.Item)
	return it, env.TurnID, ok
}

func (b *bridge) onItemStarted(raw json.RawMessage) {
	it, turnID, ok := parseItemParams(raw)
	if !ok {
		return
	}
	b.endActivity(it)
	ts := b.streamFor(turnID)
	if ts == nil {
		return
	}
	switch it.Type {
	case "userMessage":
		if !b.remoteAnswer(ts, it) {
			b.onUserMessageStarted(ts)
		}
	case "contextCompaction":
		ts.timing.LockEnd(b.Now().UnixMilli())
		ts.timing.ClearRequestStart()
		b.emitBus(bridgeproto.Header{}, bridgeproto.StatusUpdateBody{Status: bridgeproto.StatusCompacting})
	case "enteredReviewMode":
		ts.inReview = true
		for _, s := range it.Steps() {
			b.startStep(ts, s)
		}
	case "exitedReviewMode":
		ts.inReview = false
	default:
		for _, s := range it.Steps() {
			tr := b.startStep(ts, s)
			if it.Type == "commandExecution" {
				tr.isCommand = true
				tr.command = it.Command
			}
		}
	}
}

func (b *bridge) onUserMessageStarted(ts *turnStream) {
	t := b.activeTurn
	if t == nil || t.finished || t.stream != ts {
		return
	}
	if !t.seenInitialUserMsg {
		t.seenInitialUserMsg = true
		return
	}
	st := popNextSteerLocked(t)
	if st == nil {
		return
	}
	t.stream.CloseOpenBlock()
	t.stream.AdvanceMsg()
	if !ts.hasRunningTool() {
		ts.timing.MarkRequestStart(b.Now().UnixMilli())
	}
	if st.q.UUID != "" {
		b.emitCommandLifecycle(st.q.UUID, bridgeproto.LifecycleStarted)
		b.emitTurnBound(st.q.UUID, t.turnID)
	}
}

func (b *bridge) onItemCompleted(raw json.RawMessage) {
	it, turnID, ok := parseItemParams(raw)
	if !ok || it.ID == "" {
		return
	}
	b.endActivity(it)
	ts := b.streamFor(turnID)
	if it.Type == "commandExecution" && (ts == nil || (ts.tools[it.ID] == nil && b.lookupTool(nil, it.ID) != nil)) {
		for _, s := range it.Steps() {
			b.emitCompletedStep(it, s, b.lookupTool(nil, s.ID), "")
		}
		return
	}
	if ts == nil {
		return
	}
	switch it.Type {
	case "agentMessage", "plan":
		if len(it.Questions) > 0 && !b.showAsyncQuestions(raw, it) {
			return
		}
		if !ts.streamedItems[it.ID] && it.Text != "" {
			ts.WriteDelta("text", it.Text)
		}
		ts.timing.LockEnd(b.Now().UnixMilli())
		ts.CloseOpenBlock()
	case "reasoning":
		if !ts.streamedItems[it.ID] && it.Text != "" {
			ts.WriteDelta("thinking", it.Text)
		}
		ts.CloseOpenBlock()
	case "userMessage":
		b.remoteAnswer(ts, it)
	case "enteredReviewMode":
		ts.inReview = true
		for _, s := range it.Steps() {
			b.finishStep(ts, it, s)
		}
	case "exitedReviewMode":
		ts.inReview = false
	case "functionCallOutput":
		if prompt := it.DeliveredPromptText(); prompt != "" && !ts.inReview {
			ts.CloseOpenBlock()
			ts.AdvanceMsg()
			b.emitBus(bridgeproto.Header{CommandUUID: it.ID}, bridgeproto.UserReplayBody{
				Content: prompt,
			})
			if !ts.hasRunningTool() {
				ts.timing.MarkRequestStart(b.Now().UnixMilli())
			}
		}
	case "contextCompaction":
		b.emitBus(bridgeproto.Header{}, bridgeproto.StatusUpdateBody{Status: bridgeproto.StatusIdle})
		b.compactBoundary(raw, it.ID)
		if !ts.hasRunningTool() {
			ts.timing.MarkRequestStart(b.Now().UnixMilli())
		}
	default:
		for _, s := range it.Steps() {
			b.finishStep(ts, it, s)
		}
	}
}

func (b *bridge) startStep(ts *turnStream, s codexitem.Step) *trackedTool {
	tr, exists := ts.tools[s.ID]
	if !exists {
		ts.timing.LockEnd(b.Now().UnixMilli())
		ts.CloseOpenBlock()
		tr = &trackedTool{name: s.Tool}
		ts.tools[s.ID] = tr
	} else {
		ts.CloseOpenBlock()
	}
	if !tr.callSent {
		tr.callSent = true
		var rawIn json.RawMessage
		if !s.Pending && len(s.Input) > 0 {
			tr.inputSent = true
			rawIn, _ = json.Marshal(s.Input)
		}
		b.emitBus(bridgeproto.Header{}, bridgeproto.ToolCallBody{
			ToolCallID: s.ID,
			Name:       s.Tool,
			Status:     bridgeproto.ToolInProgress,
			RawInput:   rawIn,
		})
	} else if !tr.inputSent && !s.Pending {
		tr.inputSent = true
		rawIn, _ := json.Marshal(s.Input)
		b.emitBus(bridgeproto.Header{}, bridgeproto.ToolUpdateBody{
			ToolCallID: s.ID,
			Name:       s.Tool,
			Status:     bridgeproto.ToolInProgress,
			RawInput:   rawIn,
		})
	}
	return tr
}

func (b *bridge) finishStep(ts *turnStream, it codexitem.Item, s codexitem.Step) {
	s.Pending = false
	tr := b.startStep(ts, s)
	if tr.done {
		return
	}
	tr.done = true
	tr.lastProgress = ""
	agentID := ""
	switch {
	case it.Type == "collabAgentToolCall" && !s.IsErr:
		agentID = b.trackCollab(it, s.Tool)
	case it.Type == "subAgentActivity" && it.Kind == "started":
		agentID = it.AgentThreadID
		b.trackSubagentStarted(it.ID, agentID, it.AgentName())
	}
	b.emitCompletedStep(it, s, tr, agentID)
	ts.AdvanceMsg()
	if !ts.hasRunningTool() {
		ts.timing.MarkRequestStart(b.Now().UnixMilli())
	}
}

func (b *bridge) emitCompletedStep(it codexitem.Item, s codexitem.Step, tr *trackedTool, agentID string) {
	if tr != nil && s.Result == "" {
		s.Result = tr.outputBuf.String()
	}
	var terms []bridgeproto.ToolTerminalBlock
	if tr != nil && tr.totalBytes > 0 {
		var exitCode *int
		if s.ExitCode != nil {
			v := *s.ExitCode
			exitCode = &v
		}
		terms = []bridgeproto.ToolTerminalBlock{{
			TerminalID: s.ID,
			Output:     tr.outputBuf.String(),
			Running:    false,
			ExitCode:   exitCode,
		}}
	}
	b.emitStepResult(s, agentID, terms)
	if it.Type == "commandExecution" {
		b.finishBackgroundCommand(s.ID, it.Status, s.IsErr)
	}
}

func (b *bridge) emitStepResult(s codexitem.Step, agentID string, terms []bridgeproto.ToolTerminalBlock) {
	status := bridgeproto.ToolCompleted
	if s.IsErr {
		status = bridgeproto.ToolFailed
	}
	var content []bridgeproto.ToolContentBlock
	if s.Result != "" {
		content = append(content, bridgeproto.ToolContentBlock{Type: "text", Text: s.Result})
	}
	for _, img := range s.Images {
		if mediaType, data, ok := img.Load(); ok {
			content = append(content, bridgeproto.ToolContentBlock{
				Type:      "image",
				MediaType: mediaType,
				Data:      data,
			})
		}
	}
	var diffs []bridgeproto.ToolDiff
	if s.Extra != nil {
		if hunks, ok := s.Extra["structuredPatch"].([]bridgekit.PatchHunk); ok && len(hunks) > 0 {
			protoHunks := make([]bridgeproto.PatchHunk, 0, len(hunks))
			for _, h := range hunks {
				protoHunks = append(protoHunks, bridgeproto.PatchHunk{
					OldStart: h.OldStart,
					OldLines: h.OldLines,
					NewStart: h.NewStart,
					NewLines: h.NewLines,
					Lines:    slices.Clone(h.Lines),
				})
			}
			oldEmpty := ""
			pathStr, _ := s.Input["path"].(string)
			diffs = append(diffs, bridgeproto.ToolDiff{
				Path:    cmp.Or(pathStr, s.Result),
				OldText: &oldEmpty,
				Hunks:   protoHunks,
			})
		}
	}
	var meta json.RawMessage
	if tur := s.ToolUseResultMap(); tur != nil {
		meta, _ = json.Marshal(tur)
	}
	b.emitBus(bridgeproto.Header{}, bridgeproto.ToolResultBody{
		ToolCallID: s.ID,
		Name:       s.Tool,
		Status:     status,
		IsError:    s.IsErr,
		ExitCode:   s.ExitCode,
		Text:       s.Result,
		Content:    content,
		Diffs:      diffs,
		Terminals:  terms,
		SubagentID: agentID,
		Meta:       meta,
	})
}

func (b *bridge) trackCollab(it codexitem.Item, tool string) string {
	ids := slices.DeleteFunc(slices.Clone(it.ReceiverThreadIDs), func(id string) bool { return id == "" })
	if len(ids) == 0 {
		return ""
	}
	switch tool {
	case "spawn_agent":
		for _, id := range ids {
			b.trackSubagentStarted(it.ID, id, cmp.Or(it.Prompt, it.Tool))
		}
		return ids[0]
	case "close_agent", "interrupt_agent":
		for _, id := range ids {
			b.finishSubagentTask(id, "stopped")
		}
	}
	return ""
}

func (b *bridge) endActivity(it codexitem.Item) {
	if it.Type != "subAgentActivity" {
		return
	}
	switch it.Kind {
	case "completed":
		b.finishSubagentTask(it.AgentThreadID, "completed")
	case "interrupted":
		b.finishSubagentTask(it.AgentThreadID, "stopped")
	}
}

func (b *bridge) promoteRunningCommandsLocked(ts *turnStream, turnID string) {
	if ts == nil || len(ts.tools) == 0 {
		return
	}
	var ids []string
	for id, tr := range ts.tools {
		if tr != nil && tr.isCommand && !tr.done {
			ids = append(ids, id)
		}
	}
	if len(ids) == 0 {
		return
	}
	slices.Sort(ids)
	if b.activeTasks == nil {
		b.activeTasks = map[string]*bgTask{}
	}
	var promoted []string
	for _, id := range ids {
		if _, exists := b.activeTasks[id]; exists {
			continue
		}
		tr := ts.tools[id]
		b.activeTasks[id] = &bgTask{
			turnID:      turnID,
			id:          id,
			taskType:    bridgeproto.TaskTypeLocalBash,
			description: tr.command,
			tool:        tr,
		}
		promoted = append(promoted, id)
	}
	if len(promoted) == 0 {
		return
	}
	b.emitBackgroundTasksChanged()
	now := b.Now().UnixMilli()
	for _, id := range promoted {
		t := b.activeTasks[id]
		b.emitBus(bridgeproto.Header{}, bridgeproto.TaskStartedBody{
			TaskID:         id,
			ToolUseID:      id,
			TaskType:       bridgeproto.TaskTypeLocalBash,
			Description:    t.description,
			IsBackgrounded: true,
			StartedAtMs:    now,
		})
	}
}

func (b *bridge) finishBackgroundCommand(id, itemStatus string, isErr bool) {
	t := b.activeTasks[id]
	if t == nil || t.taskType != bridgeproto.TaskTypeLocalBash {
		return
	}
	status := "completed"
	switch itemStatus {
	case "interrupted", "cancelled", "declined":
		status = "stopped"
	case "failed":
		status = "failed"
	default:
		if isErr {
			status = "failed"
		}
	}
	b.finishSubagentTask(id, status)
}

func (b *bridge) trackSubagentStarted(callID, agentID, desc string) {
	if b.activeTasks == nil {
		b.activeTasks = map[string]*bgTask{}
	}
	if _, exists := b.activeTasks[agentID]; exists {
		return
	}
	b.activeTasks[agentID] = &bgTask{id: agentID, taskType: bridgeproto.TaskTypeLocalAgent, description: desc}
	b.emitBackgroundTasksChanged()
	b.emitBus(bridgeproto.Header{}, bridgeproto.TaskStartedBody{
		TaskID:      agentID,
		ToolUseID:   callID,
		TaskType:    bridgeproto.TaskTypeLocalAgent,
		Description: desc,
		StartedAtMs: b.Now().UnixMilli(),
	})
}

func (b *bridge) finishSubagentTask(agentID, status string) {
	if b.activeTasks == nil {
		return
	}
	if _, ok := b.activeTasks[agentID]; !ok {
		return
	}
	delete(b.activeTasks, agentID)
	b.emitBus(bridgeproto.Header{}, bridgeproto.TaskCompletedBody{
		TaskID:    agentID,
		Status:    status,
		EndTimeMs: b.Now().UnixMilli(),
	})
	b.emitBackgroundTasksChanged()
}

func (b *bridge) emitBackgroundTasksChanged() {
	list := make([]bridgeproto.BackgroundTaskSummary, 0, len(b.activeTasks))
	for _, t := range b.activeTasks {
		list = append(list, bridgeproto.BackgroundTaskSummary{
			TaskID:      t.id,
			TaskType:    cmp.Or(t.taskType, bridgeproto.TaskTypeLocalAgent),
			Description: t.description,
			Status:      "running",
		})
	}
	slices.SortFunc(list, func(a, b bridgeproto.BackgroundTaskSummary) int {
		return cmp.Compare(a.TaskID, b.TaskID)
	})
	b.emitBus(bridgeproto.Header{}, bridgeproto.BackgroundTasksChangedBody{Tasks: list})
}

func (b *bridge) onTurnPlanUpdated(raw json.RawMessage) {
	var p struct {
		TurnID      string               `json:"turnId"`
		Explanation string               `json:"explanation"`
		Plan        []codexitem.PlanStep `json:"plan"`
	}
	// 仅忽略缺少 plan 字段或显式 null 的通知；显式空切片 plan: [] 需与 codexstore 重载一致保留以支持清空计划。
	if json.Unmarshal(raw, &p) != nil || p.Plan == nil {
		return
	}
	ts := b.streamFor(p.TurnID)
	if ts == nil {
		return
	}
	explanation := strings.TrimSpace(p.Explanation)
	entries := make([]bridgeproto.PlanEntry, 0, len(p.Plan))
	for _, step := range p.Plan {
		entries = append(entries, bridgeproto.PlanEntry{
			Content: step.Step,
			Status:  bridgeproto.NormalizePlanStatus(step.Status),
		})
	}
	b.emitBus(bridgeproto.Header{TurnID: p.TurnID}, bridgeproto.PlanUpdateBody{
		Explanation: explanation,
		Entries:     entries,
	})
	input := codexitem.NormalizePlanInput(p.Plan, explanation)
	// 与 codexstore 磁盘重载口径对齐：同步发射 update_plan 完成步骤承载 steps、explanation 与结果。
	b.finishStep(ts, codexitem.Item{}, codexitem.Step{
		ID:     b.ids.Next("codex-plan-"),
		Tool:   "update_plan",
		Input:  input,
		Result: codexitem.PlanResultText("", explanation),
	})
}

func (b *bridge) onTokenUsageUpdated(raw json.RawMessage) {
	var p struct {
		TurnID     string `json:"turnId"`
		TokenUsage struct {
			ModelContextWindow int64           `json:"modelContextWindow"`
			Last               *tokenBreakdown `json:"last"`
			Total              *tokenBreakdown `json:"total"`
		} `json:"tokenUsage"`
	}
	t := b.activeTurn
	if json.Unmarshal(raw, &p) != nil || !t.matches(p.TurnID) {
		return
	}
	if p.TokenUsage.ModelContextWindow > 0 {
		b.windowSize = p.TokenUsage.ModelContextWindow
	}
	if p.TokenUsage.Last == nil && p.TokenUsage.Total == nil {
		return
	}
	id := cmp.Or(t.usage.TurnID, p.TurnID, t.turnID)
	if id == "" {
		id = b.ids.Next("codex-usage-")
	}
	if last := p.TokenUsage.Last; last != nil {
		b.contextTokens = cmp.Or(last.InputTokens, last.TotalTokens)
	}
	t.usage.TurnID, t.usage.Window = id, b.windowSize
	t.usage.AtMs = b.Now().UnixMilli()
	t.usage.Last, t.usage.Total = p.TokenUsage.Last.tokens(), p.TokenUsage.Total.tokens()
	t.lastBusUsage = p.TokenUsage.Last.bridgeTokens()
	t.totalBusUsage = p.TokenUsage.Total.bridgeTokens()
	t.usage.Timing = nil
	var hasNewOutput bool
	var stepOut int64
	if total := p.TokenUsage.Total; total != nil {
		if total.OutputTokens > b.lastTotalOut {
			stepOut = total.OutputTokens - b.lastTotalOut
			b.lastTotalOut = total.OutputTokens
			hasNewOutput = true
		}
	} else if last := p.TokenUsage.Last; last != nil && last.OutputTokens > 0 {
		stepOut = last.OutputTokens
		b.lastTotalOut += stepOut
		hasNewOutput = true
	}
	if ts := b.curStream; ts != nil && hasNewOutput {
		if timing := ts.timing.Settle(b.Now().UnixMilli(), stepOut); !timing.Empty() {
			t.usage.Timing = &timing
		}
	}
	b.emitBus(bridgeproto.Header{TurnID: id}, bridgeproto.UsageUpdateBody{
		ContextUsed:   b.contextTokens,
		ContextWindow: b.windowSize,
		LastUsage:     t.lastBusUsage,
		TotalUsage:    t.totalBusUsage,
		Model:         t.usage.Model,
		Effort:        b.effectiveEffort(),
		ServiceTier:   t.usage.Tier,
		Timing:        toBridgeTiming(t.usage.Timing),
	})
}

func (b *bridge) onThreadNameUpdated(raw json.RawMessage) {
	var p struct {
		ThreadID   string `json:"threadId"`
		ThreadName string `json:"threadName"`
		Name       string `json:"name"`
	}
	if json.Unmarshal(raw, &p) != nil || p.ThreadID == "" || p.ThreadID != b.SessionID() {
		return
	}
	b.updateThreadName(cmp.Or(p.ThreadName, p.Name))
}

func (b *bridge) updateThreadName(name string) {
	title := strings.TrimSpace(name)
	if title == "" {
		return
	}
	b.title = title
	b.emitBus(bridgeproto.Header{}, bridgeproto.SessionTitleChangedBody{Title: title})
}

func (b *bridge) onRateLimitsUpdated(raw json.RawMessage) {
	info, err := codexacct.FormatRateLimitEventInfo(raw)
	if err != nil || len(info) == 0 {
		return
	}
	infoRaw, err := json.Marshal(info)
	if err != nil {
		return
	}
	b.emitBus(bridgeproto.Header{}, bridgeproto.RateLimitBody{Info: infoRaw})
}
