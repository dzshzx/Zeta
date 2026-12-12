package codexbridge

import (
	"cmp"
	"encoding/json"
	"path"
	"slices"
	"strings"

	codexacct "github.com/dzshzx/Zeta/helper/accounts/codex"
	"github.com/dzshzx/Zeta/helper/bridgekit"
	"github.com/dzshzx/Zeta/helper/codexitem"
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
	id          string
	description string
}

type trackedTool struct {
	inputSent bool
	done      bool
	outputBuf strings.Builder
}

type turnStream struct {
	*bridgekit.TurnStream
	streamedItems map[string]bool
	tools         map[string]*trackedTool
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
		// 按确认的编号对应，子代理的确认也是弹给用户的
		b.onRequestResolved(params)
		return
	}
	if other := b.otherThread(params); other != "" {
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
	case "item/agentMessage/delta":
		b.onTextDelta(params, "text")
	case "item/reasoning/textDelta", "item/reasoning/summaryTextDelta":
		b.onTextDelta(params, "thinking")
	case "item/reasoning/summaryPartAdded":
		b.onReasoningPartAdded(params)
	case "item/plan/delta":
		b.onTextDelta(params, "text")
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
	var p struct {
		ThreadID string `json:"threadId"`
	}
	sid := b.SessionID()
	if json.Unmarshal(params, &p) != nil || sid == "" || p.ThreadID == sid {
		return ""
	}
	return p.ThreadID
}

// onSubagentTurnCompleted：子代理出错或被停下时 Codex 不发 subAgentActivity，只有它自己这一轮的结束通知。
func (b *bridge) onSubagentTurnCompleted(threadID string, raw json.RawMessage) {
	var p struct {
		Turn struct {
			Status string `json:"status"`
		} `json:"turn"`
	}
	if json.Unmarshal(raw, &p) != nil {
		return
	}
	switch p.Turn.Status {
	case "failed":
		b.finishSubagentTask(threadID, "failed")
	case "interrupted":
		b.finishSubagentTask(threadID, "stopped")
	}
}

func (b *bridge) compactBoundary(raw json.RawMessage, itemID string) {
	var p struct {
		ThreadID string `json:"threadId"`
		TurnID   string `json:"turnId"`
	}
	t := b.activeTurn
	if json.Unmarshal(raw, &p) != nil || !t.matches(p.ThreadID, p.TurnID) {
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

func (t *turnState) matches(threadID, turnID string) bool {
	return t != nil && !t.finished && t.sid != "" && (threadID == "" || threadID == t.sid) &&
		(turnID == "" || t.turnID == "" || turnID == t.turnID)
}

func (b *bridge) onTurnStarted(raw json.RawMessage) {
	var p struct {
		ThreadID string `json:"threadId"`
		Turn     struct {
			ID string `json:"id"`
		} `json:"turn"`
	}
	if json.Unmarshal(raw, &p) != nil {
		return
	}
	// 轮次编号以开轮请求的应答为准，通知只在还不知道时补上：审查时这条通知带的是内部子线程的编号
	if t := b.activeTurn; p.Turn.ID != "" && t.matches(p.ThreadID, p.Turn.ID) && t.turnID == "" {
		b.setTurnIDLocked(t, p.Turn.ID)
	}
}

// setTurnIDLocked 记下轮次编号，并补做等着它的事：中断、发出中途追加的消息。
func (b *bridge) setTurnIDLocked(t *turnState, id string) {
	t.turnID = id
	sid := b.SessionID()
	switch {
	case t.finished || sid == "":
	case t.interrupted:
		go func() { _, _ = b.rpc.Call("turn/interrupt", map[string]any{"threadId": sid, "turnId": id}) }()
	default:
		b.pumpSteersLocked(t)
	}
}

func (b *bridge) onTurnCompleted(raw json.RawMessage) {
	var p struct {
		ThreadID string `json:"threadId"`
		Turn     struct {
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
	if !t.matches(p.ThreadID, p.Turn.ID) {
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
	if json.Unmarshal(raw, &p) != nil {
		return
	}
	if p.WillRetry {
		b.emitRetrying(p.Error.Message)
		return
	}
	if t := b.activeTurn; t != nil && !t.finished && (p.TurnID == "" || t.turnID == "" || p.TurnID == t.turnID) {
		dur := max(int64(0), b.Now().Sub(t.start).Milliseconds())
		b.finishActiveTurnLocked("failed", cmp.Or(p.Error.Message, "codex turn failed"), dur)
	}
}

func (b *bridge) onTextDelta(raw json.RawMessage, kind string) {
	var p struct {
		ItemID string `json:"itemId"`
		Delta  string `json:"delta"`
	}
	if json.Unmarshal(raw, &p) != nil || p.Delta == "" {
		return
	}
	ts := b.curStream
	if ts == nil {
		return
	}
	if p.ItemID != "" {
		ts.streamedItems[p.ItemID] = true
	}
	ts.WriteDelta(kind, p.Delta)
}

func (b *bridge) onToolOutputDelta(raw json.RawMessage) {
	var p struct {
		ItemID string `json:"itemId"`
		Delta  string `json:"delta"`
	}
	if json.Unmarshal(raw, &p) != nil || p.ItemID == "" || p.Delta == "" {
		return
	}
	ts := b.curStream
	if ts == nil {
		return
	}
	if tr := ts.tools[p.ItemID]; tr != nil {
		tr.outputBuf.WriteString(p.Delta)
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

func parseItemParams(raw json.RawMessage) (codexitem.Item, bool) {
	var env struct {
		Item json.RawMessage `json:"item"`
	}
	if json.Unmarshal(raw, &env) != nil {
		return codexitem.Item{}, false
	}
	return codexitem.Parse(env.Item)
}

func (b *bridge) onItemStarted(raw json.RawMessage) {
	it, ok := parseItemParams(raw)
	if !ok {
		return
	}
	b.endActivity(it)
	ts := b.curStream
	if ts == nil {
		return
	}
	switch it.Type {
	case "userMessage":
		b.onUserMessageStarted(ts)
	case "contextCompaction":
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
	if t.interrupted {
		return
	}
	st := popNextSteerLocked(t)
	if st == nil {
		return
	}
	t.stream.CloseOpenBlock()
	t.stream.AdvanceMsg()
	if st.q.UUID != "" {
		b.Emit(map[string]any{"type": "command_lifecycle", "command_uuid": st.q.UUID, "state": "started"})
	}
}

func (b *bridge) onItemCompleted(raw json.RawMessage) {
	it, ok := parseItemParams(raw)
	if !ok || it.ID == "" {
		return
	}
	b.endActivity(it)
	ts := b.curStream
	if ts == nil {
		return
	}
	switch it.Type {
	case "agentMessage", "plan":
		if !ts.streamedItems[it.ID] && it.Text != "" {
			ts.WriteDelta("text", it.Text)
		}
		ts.CloseOpenBlock()
	case "reasoning":
		if !ts.streamedItems[it.ID] && it.Text != "" {
			ts.WriteDelta("thinking", it.Text)
		}
		ts.CloseOpenBlock()
	case "contextCompaction":
		b.Emit(map[string]any{"type": "system", "subtype": "status", "status": nil, "session_id": b.SessionID()})
		b.compactBoundary(raw, it.ID)
	default:
		for _, s := range it.Steps() {
			b.finishStep(ts, it, s)
		}
	}
}

// startStep 把一条步骤作为工具调用发出去；参数还不知道时先只开卡片。
func (b *bridge) startStep(ts *turnStream, s codexitem.Step) *trackedTool {
	tr, exists := ts.tools[s.ID]
	if !exists {
		tr = &trackedTool{}
		ts.tools[s.ID] = tr
		ts.StartToolBlock(s.ID, s.Tool)
	} else if !tr.inputSent {
		ts.BeginToolPrep()
	}
	if !tr.inputSent && !s.Pending {
		tr.inputSent = true
		// 工具名可能和开卡片时不同：联网搜索做完才知道是搜索还是打开网页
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
	ev := bridgekit.ToolResultEvent("", s.ID, s.IsErr, toolResultContent(s))
	if s.Extra != nil {
		ev["tool_use_result"] = s.Extra
	}
	agentID := ""
	switch {
	case it.Type == "collabAgentToolCall" && !s.IsErr:
		agentID = b.trackCollab(it, s.Tool)
	case it.Type == "subAgentActivity" && it.Kind == "started":
		agentID = it.AgentThreadID
		b.trackSubagentStarted(it.ID, agentID, path.Base(it.AgentPath))
	}
	if agentID != "" {
		ev["tool_use_result"] = map[string]any{"agentId": agentID}
	}
	b.Emit(ev)
	ts.AdvanceMsg()
}

// toolResultContent 是工具结果的内容：没有图片时就是文字，有图片时是内容块。
func toolResultContent(s codexitem.Step) any {
	var blocks []any
	for _, img := range s.Images {
		if mediaType, data, ok := img.Load(); ok {
			blocks = append(blocks, map[string]any{
				"type":   "image",
				"source": map[string]any{"type": "base64", "media_type": mediaType, "data": data},
			})
		}
	}
	if len(blocks) == 0 {
		return s.Result
	}
	if s.Result != "" {
		blocks = append([]any{map[string]any{"type": "text", "text": s.Result}}, blocks...)
	}
	return blocks
}

// trackCollab 按协作工具的结果更新在跑的子代理；派出了新的子代理时返回它的会话 ID。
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

// endActivity 收尾做完或被停下的子代理；子代理可能在主对话这一轮结束之后才做完。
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
		Explanation string               `json:"explanation"`
		Plan        []codexitem.PlanStep `json:"plan"`
	}
	if json.Unmarshal(raw, &p) != nil || len(p.Plan) == 0 {
		return
	}
	ts := b.curStream
	if ts == nil {
		return
	}
	callID := b.ids.Next("codex-plan-")
	b.startStep(ts, codexitem.Step{ID: callID, Tool: "update_plan", Input: codexitem.PlanInput(p.Plan)}).done = true
	b.Emit(bridgekit.ToolResultEvent("", callID, false, cmp.Or(p.Explanation, "plan updated")))
	ts.AdvanceMsg()
}

func (b *bridge) onTokenUsageUpdated(raw json.RawMessage) {
	var p struct {
		ThreadID   string `json:"threadId"`
		TurnID     string `json:"turnId"`
		TokenUsage struct {
			ModelContextWindow int64           `json:"modelContextWindow"`
			Last               *tokenBreakdown `json:"last"`
			Total              *tokenBreakdown `json:"total"`
		} `json:"tokenUsage"`
	}
	t := b.activeTurn
	if json.Unmarshal(raw, &p) != nil || !t.matches(p.ThreadID, p.TurnID) {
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
	t.usage.Last, t.usage.Total = p.TokenUsage.Last.tokens(), p.TokenUsage.Total.tokens()
	b.Emit(bridgekit.StreamEvent(map[string]any{
		"type":        "message_delta",
		"usage":       map[string]any{"input_tokens": b.contextTokens},
		"codex_usage": t.usage,
	}))
}

func (b *bridge) onThreadNameUpdated(raw json.RawMessage) {
	var p struct {
		ThreadName string `json:"threadName"`
		Name       string `json:"name"`
	}
	if json.Unmarshal(raw, &p) != nil {
		return
	}
	title := strings.TrimSpace(cmp.Or(p.ThreadName, p.Name))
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
