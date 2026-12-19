package codexbridge

import (
	"cmp"
	"encoding/json"
	"slices"
	"strings"

	codexacct "github.com/dzshzx/Zeta/helper/accounts/codex"
	"github.com/dzshzx/Zeta/helper/bridgekit"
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
	description string
}

const maxTaskOutputBytes = tasks.MaxOutputBytes

type trackedTool struct {
	inputSent  bool
	done       bool
	outputBuf  strings.Builder
	totalBytes int64
}

func (tr *trackedTool) tailOutput(maxBytes int) (text string, total int64, truncated bool) {
	return tasks.TailUTF8(tr.outputBuf.String(), tr.totalBytes, maxBytes)
}

type turnStream struct {
	*bridgekit.TurnStream
	streamedItems map[string]bool
	tools         map[string]*trackedTool
	timing        usage.StepTimer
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
		TurnStream:    bridgekit.NewTurnStream(b.ids.Next("codex-turn-"), b.Emit, func() string { return t.usage.Model }),
		streamedItems: map[string]bool{},
		tools:         map[string]*trackedTool{},
	}
}

// handleServerNotify 处理 app-server 的通知。Codex 终端界面不显示的通知这里也不管（见 codex-rs/tui/src/chatwidget/protocol.rs）。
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

// otherThread 是通知所属的别的线程，属于主对话时为空。子代理的通知也从同一条连接来，混进来会把它的步骤、回复算到主对话里，
// 还会在它结束时提前结束主对话这一轮。子代理自己的内容由核心读它的会话记录显示。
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

// onSubagentTurnCompleted：子代理出错或被停下时 Codex 不发 subAgentActivity，只有它自己这一轮的结束通知。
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
	b.Emit(map[string]any{"type": "system", "subtype": "compact_boundary", "session_id": t.sid})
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
	// 轮次编号以开轮请求的应答为准，通知只在还不知道时补上：审查时这条通知带的是内部子线程的编号
	if t := b.activeTurn; p.Turn.ID != "" && t.matches(p.Turn.ID) && t.turnID == "" {
		b.setTurnIDLocked(t, p.Turn.ID)
	}
}

// emitTurnBound 报出用户消息 uuid 归入哪一个原生轮次，核心据此标记那条消息。开轮的在轮次编号确定时报（编号更正时再报一次），
// 中途追加的在 Codex 收下时报。
func (b *bridge) emitTurnBound(uuid, turnID string) {
	if turnID != "" {
		b.Emit(map[string]any{"type": "system", "subtype": "turn_bound", "turn_id": turnID, "command_uuid": uuid})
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

// interruptAsync 让 Codex 停下这一轮，不等结果：停下后由 turn/completed 收尾。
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

func (b *bridge) onToolOutputDelta(raw json.RawMessage) {
	var p struct {
		TurnID string `json:"turnId"`
		ItemID string `json:"itemId"`
		Delta  string `json:"delta"`
	}
	if json.Unmarshal(raw, &p) != nil || p.ItemID == "" || p.Delta == "" {
		return
	}
	ts := b.streamFor(p.TurnID)
	if ts == nil {
		return
	}
	if tr := ts.tools[p.ItemID]; tr != nil {
		tr.outputBuf.WriteString(p.Delta)
		tr.totalBytes += int64(len(p.Delta))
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
		b.Emit(map[string]any{"type": "system", "subtype": "status", "status": "compacting", "session_id": b.SessionID()})
	default:
		for _, s := range it.Steps() {
			b.startStep(ts, s)
		}
	}
}

// onUserMessageStarted：Codex 收下了一条用户消息。第一条是开这一轮的，之后的是中途追加的，按发送顺序对上。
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
		b.Emit(map[string]any{"type": "command_lifecycle", "command_uuid": st.q.UUID, "state": "started"})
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
	if ts == nil {
		if it.Type == "commandExecution" {
			for _, s := range it.Steps() {
				b.Emit(stepResult(s, ""))
			}
		}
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
	case "contextCompaction":
		b.Emit(map[string]any{"type": "system", "subtype": "status", "status": nil, "session_id": b.SessionID()})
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
		tr = &trackedTool{}
		ts.tools[s.ID] = tr
		ts.StartToolBlock(s.ID, s.Tool)
	} else if !tr.inputSent {
		ts.BeginToolPrep()
	}
	if !tr.inputSent && !s.Pending {
		tr.inputSent = true
		ts.EmitToolInput(s.ID, s.Tool, s.Input)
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
	if s.Result == "" {
		s.Result = tr.outputBuf.String()
	}
	agentID := ""
	switch {
	case it.Type == "collabAgentToolCall" && !s.IsErr:
		agentID = b.trackCollab(it, s.Tool)
	case it.Type == "subAgentActivity" && it.Kind == "started":
		agentID = it.AgentThreadID
		b.trackSubagentStarted(it.ID, agentID, it.AgentName())
	}
	b.Emit(stepResult(s, agentID))
	ts.AdvanceMsg()
	if !ts.hasRunningTool() {
		ts.timing.MarkRequestStart(b.Now().UnixMilli())
	}
}

func stepResult(s codexitem.Step, agentID string) map[string]any {
	var images []any
	for _, img := range s.Images {
		if mediaType, data, ok := img.Load(); ok {
			images = append(images, bridgekit.ImageBlock(mediaType, data))
		}
	}
	ev := bridgekit.ToolResultEvent("", s.ID, s.IsErr, bridgekit.ResultContent(s.Result, images))
	tur := s.ToolUseResultMap()
	if agentID != "" {
		if tur == nil {
			tur = map[string]any{}
		}
		tur["agentId"] = agentID
	}
	if tur != nil {
		ev["tool_use_result"] = tur
	}
	return ev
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

func (b *bridge) trackSubagentStarted(callID, agentID, desc string) {
	if b.activeTasks == nil {
		b.activeTasks = map[string]*bgTask{}
	}
	if _, exists := b.activeTasks[agentID]; exists {
		return
	}
	b.activeTasks[agentID] = &bgTask{id: agentID, description: desc}
	b.emitBackgroundTasksChanged()
	ev := map[string]any{
		"type":        "system",
		"subtype":     "task_started",
		"task_id":     agentID,
		"tool_use_id": callID,
		"task_type":   "local_agent",
	}
	if desc != "" {
		ev["description"] = desc
	}
	b.Emit(ev)
}

func (b *bridge) finishSubagentTask(agentID, status string) {
	if b.activeTasks == nil {
		return
	}
	if _, ok := b.activeTasks[agentID]; !ok {
		return
	}
	delete(b.activeTasks, agentID)
	b.Emit(map[string]any{
		"type":    "system",
		"subtype": "task_notification",
		"task_id": agentID,
		"status":  status,
	})
	b.emitBackgroundTasksChanged()
}

func (b *bridge) emitBackgroundTasksChanged() {
	list := make([]map[string]any, 0, len(b.activeTasks))
	for _, t := range b.activeTasks {
		item := map[string]any{"task_id": t.id, "task_type": "local_agent"}
		if t.description != "" {
			item["description"] = t.description
		}
		list = append(list, item)
	}
	b.Emit(map[string]any{
		"type":    "system",
		"subtype": "background_tasks_changed",
		"tasks":   list,
	})
}

func (b *bridge) onTurnPlanUpdated(raw json.RawMessage) {
	var p struct {
		TurnID      string               `json:"turnId"`
		Explanation string               `json:"explanation"`
		Plan        []codexitem.PlanStep `json:"plan"`
	}
	if json.Unmarshal(raw, &p) != nil || len(p.Plan) == 0 {
		return
	}
	ts := b.streamFor(p.TurnID)
	if ts == nil {
		return
	}
	b.finishStep(ts, codexitem.Item{}, codexitem.Step{
		ID: b.ids.Next("codex-plan-"), Tool: "update_plan", Input: codexitem.PlanInput(p.Plan),
		Result: cmp.Or(p.Explanation, "plan updated"),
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
	if hasNewOutput && p.TokenUsage.Last != nil && p.TokenUsage.Last.OutputTokens > 0 {
		stepOut = p.TokenUsage.Last.OutputTokens
	}
	if ts := b.curStream; ts != nil && hasNewOutput {
		if timing := ts.timing.Settle(b.Now().UnixMilli(), stepOut); !timing.Empty() {
			t.usage.Timing = &timing
		}
	}
	b.Emit(bridgekit.StreamEvent(map[string]any{
		"type":        "message_delta",
		"usage":       map[string]any{"input_tokens": b.contextTokens},
		"codex_usage": t.usage,
	}))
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
	b.Emit(map[string]any{"type": "system", "subtype": "session_title_changed", "title": title})
}

func (b *bridge) onRateLimitsUpdated(raw json.RawMessage) {
	info, err := codexacct.FormatRateLimitEventInfo(raw)
	if err != nil || len(info) == 0 {
		return
	}
	ev := map[string]any{
		"type":            "rate_limit_event",
		"rate_limit_info": info,
	}
	if sid := b.SessionID(); sid != "" {
		ev["session_id"] = sid
	}
	b.Emit(ev)
}
