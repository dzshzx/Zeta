package codexbridge

import (
	"cmp"
	"encoding/json"
	"fmt"
	"strings"
)

type tokenBreakdown struct {
	InputTokens           int64 `json:"inputTokens"`
	CachedInputTokens     int64 `json:"cachedInputTokens"`
	CacheWriteInputTokens int64 `json:"cacheWriteInputTokens"`
	OutputTokens          int64 `json:"outputTokens"`
	ReasoningOutputTokens int64 `json:"reasoningOutputTokens"`
	TotalTokens           int64 `json:"totalTokens"`
}

type bgTask struct {
	id          string
	description string
}

type trackedTool struct {
	name      string
	inputSent bool
	done      bool
	outputBuf strings.Builder
}

type turnStream struct {
	turnSeq       int
	msgID         string
	startedMsg    bool
	msgPart       int
	blockIndex    int
	openKind      string // "" | "thinking" | "text"
	openBuf       strings.Builder
	streamedItems map[string]bool
	tools         map[string]*trackedTool
}

func newTurnStream(turnSeq int) *turnStream {
	return &turnStream{
		turnSeq:       turnSeq,
		msgPart:       1,
		msgID:         fmt.Sprintf("codex-turn-%d-1", turnSeq),
		streamedItems: map[string]bool{},
		tools:         map[string]*trackedTool{},
	}
}

func (ts *turnStream) advanceMsg() {
	if !ts.startedMsg {
		return
	}
	ts.startedMsg = false
	ts.msgPart++
	ts.msgID = fmt.Sprintf("codex-turn-%d-%d", ts.turnSeq, ts.msgPart)
	ts.blockIndex = 0
}

func (b *bridge) handleServerNotify(method string, params json.RawMessage) {
	switch method {
	case "turn/started":
		b.onTurnStarted(params)
	case "turn/completed":
		b.onTurnCompleted(params)
	case "item/agentMessage/delta":
		b.onTextDelta(params, "text")
	case "item/reasoning/textDelta", "item/reasoning/summaryTextDelta":
		b.onTextDelta(params, "thinking")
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
		b.emit(map[string]any{"type": "system", "subtype": "compact_boundary", "session_id": b.sessionID})
	case "error":
		b.onErrorNotification(params)
	}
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
	if b.activeTurn != nil && p.Turn.ID != "" {
		first := b.activeTurn.turnID == ""
		b.activeTurn.turnID = p.Turn.ID
		if first && b.activeTurn.interrupted && b.sessionID != "" && !b.activeTurn.finished {
			sid, tid := b.sessionID, b.activeTurn.turnID
			go func() { _, _ = b.rpc.call("turn/interrupt", map[string]any{"threadId": sid, "turnId": tid}) }()
		}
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
	if t == nil {
		return
	}
	if p.Turn.ID != "" && t.turnID != "" && p.Turn.ID != t.turnID {
		return
	}
	errMsg := ""
	if p.Turn.Error != nil {
		errMsg = p.Turn.Error.Message
	}
	dur := p.Turn.DurationMs
	if dur <= 0 {
		dur = max(int64(0), b.now().Sub(t.start).Milliseconds())
	}
	b.finishActiveTurnLocked(p.Turn.Status, errMsg, dur)
}

func (b *bridge) onErrorNotification(raw json.RawMessage) {
	var p struct {
		WillRetry bool `json:"willRetry"`
		Error     struct {
			Message string `json:"message"`
		} `json:"error"`
	}
	if json.Unmarshal(raw, &p) != nil || p.WillRetry {
		return
	}
	if b.activeTurn != nil && !b.activeTurn.finished {
		dur := max(int64(0), b.now().Sub(b.activeTurn.start).Milliseconds())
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
	b.emitTextOrThinkingDelta(ts, kind, p.Delta)
}

func (b *bridge) emitTextOrThinkingDelta(ts *turnStream, kind, text string) {
	if text == "" {
		return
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
	ts.openBuf.WriteString(text)
	delta := map[string]any{"type": "text_delta", "text": text}
	if kind == "thinking" {
		delta = map[string]any{"type": "thinking_delta", "thinking": text}
	}
	b.emitStreamEvent(map[string]any{
		"type":  "content_block_delta",
		"index": ts.blockIndex,
		"delta": delta,
	})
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

type codexItem struct {
	Type string `json:"type"`
	ID   string `json:"id"`

	// agentMessage / plan
	Text string `json:"text"`

	// reasoning
	Summary []string `json:"summary"`
	Content []string `json:"content"`

	// commandExecution
	Command          string `json:"command"`
	Cwd              string `json:"cwd"`
	Status           string `json:"status"`
	ExitCode         *int   `json:"exitCode"`
	AggregatedOutput string `json:"aggregatedOutput"`

	// fileChange
	Changes []fileChangeEntry `json:"changes"`

	// mcpToolCall
	Server    string          `json:"server"`
	Tool      string          `json:"tool"`
	Arguments json.RawMessage `json:"arguments"`
	Result    json.RawMessage `json:"result"`
	Error     json.RawMessage `json:"error"`

	// webSearch
	Query   string          `json:"query"`
	Action  json.RawMessage `json:"action"`
	Results json.RawMessage `json:"results"`

	// collabAgentToolCall
	Prompt            string          `json:"prompt"`
	ReceiverThreadIDs []string        `json:"receiverThreadIds"`
	AgentsStates      json.RawMessage `json:"agentsStates"`

	// dynamicToolCall
	Namespace    string          `json:"namespace"`
	ContentItems json.RawMessage `json:"contentItems"`
	Success      *bool           `json:"success"`

	// imageGeneration
	RevisedPrompt string `json:"revisedPrompt"`
	SavedPath     string `json:"savedPath"`
	Failure       string `json:"failure"`

	// sleep
	DurationMs int64 `json:"durationMs"`

	// enteredReviewMode / exitedReviewMode
	Review string `json:"review"`

	// subAgentActivity
	Kind          string `json:"kind"`
	AgentPath     string `json:"agentPath"`
	AgentThreadID string `json:"agentThreadId"`
	Model         string `json:"model"`

	// imageView
	Path string `json:"path"`
}

func (b *bridge) onItemStarted(raw json.RawMessage) {
	var env struct {
		Item codexItem `json:"item"`
	}
	if json.Unmarshal(raw, &env) != nil || env.Item.ID == "" {
		return
	}
	ts := b.curStream
	if ts == nil {
		return
	}
	it := env.Item
	if it.Type == "contextCompaction" {
		b.emit(map[string]any{"type": "system", "subtype": "compact_boundary", "session_id": b.sessionID})
		return
	}
	toolName, input := mapItemToTool(it)
	if toolName == "" {
		return
	}
	b.startToolBlock(ts, it.ID, toolName, input)
}

func (b *bridge) onItemCompleted(raw json.RawMessage) {
	var env struct {
		Item codexItem `json:"item"`
	}
	if json.Unmarshal(raw, &env) != nil || env.Item.ID == "" {
		return
	}
	ts := b.curStream
	if ts == nil {
		return
	}
	it := env.Item
	switch it.Type {
	case "agentMessage", "plan":
		if !ts.streamedItems[it.ID] && it.Text != "" {
			b.emitTextOrThinkingDelta(ts, "text", it.Text)
		}
		b.closeOpenBlock(ts)
		return
	case "reasoning":
		if !ts.streamedItems[it.ID] {
			txt := strings.Join(it.Summary, "\n")
			if txt == "" {
				txt = strings.Join(it.Content, "\n")
			}
			if txt != "" {
				b.emitTextOrThinkingDelta(ts, "thinking", txt)
			}
		}
		b.closeOpenBlock(ts)
		return
	case "contextCompaction", "userMessage":
		return
	case "subAgentActivity":
		b.onSubAgentActivity(it)
		return
	}

	toolName, input := mapItemToTool(it)
	if toolName == "" {
		return
	}
	tr := b.startToolBlock(ts, it.ID, toolName, input)
	if tr.done {
		return
	}
	tr.done = true
	resText, isErr := formatItemResult(it, tr.outputBuf.String())
	content := buildToolResultContent(it, resText)
	ev := map[string]any{
		"type": "user",
		"message": map[string]any{
			"content": []any{
				map[string]any{
					"type":        "tool_result",
					"tool_use_id": it.ID,
					"is_error":    isErr,
					"content":     content,
				},
			},
		},
	}
	if extra := b.buildToolUseResult(it); extra != nil {
		ev["tool_use_result"] = extra
	}
	b.emit(ev)
	ts.advanceMsg()
}

func buildToolResultContent(it codexItem, resText string) any {
	var imgPath string
	switch it.Type {
	case "imageGeneration":
		imgPath = it.SavedPath
	case "imageView":
		imgPath = it.Path
	}
	imgBlk := readImageToolBlock(imgPath)
	if imgBlk == nil {
		return resText
	}
	blocks := make([]any, 0, 2)
	if resText != "" {
		blocks = append(blocks, map[string]any{"type": "text", "text": resText})
	}
	blocks = append(blocks, imgBlk)
	return blocks
}

func (b *bridge) buildToolUseResult(it codexItem) map[string]any {
	switch it.Type {
	case "fileChange":
		return buildFileChangePatch(it.Changes)
	case "collabAgentToolCall":
		if len(it.ReceiverThreadIDs) == 0 {
			return nil
		}
		for _, id := range it.ReceiverThreadIDs {
			if id != "" {
				b.trackSubagentStarted(it.ID, id, cmp.Or(it.Prompt, it.Tool))
			}
		}
		return map[string]any{"agentId": it.ReceiverThreadIDs[0]}
	default:
		return nil
	}
}

func (b *bridge) onSubAgentActivity(it codexItem) {
	if it.AgentThreadID == "" {
		return
	}
	switch it.Kind {
	case "started":
		b.trackSubagentStarted(it.ID, it.AgentThreadID, cmp.Or(it.AgentPath, it.Model))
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
	b.emit(ev)
}

func (b *bridge) finishSubagentTask(agentID, status string) {
	if b.activeTasks == nil {
		return
	}
	if _, ok := b.activeTasks[agentID]; !ok {
		return
	}
	delete(b.activeTasks, agentID)
	b.emit(map[string]any{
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
	b.emit(map[string]any{
		"type":    "system",
		"subtype": "background_tasks_changed",
		"tasks":   list,
	})
}

func (b *bridge) startToolBlock(ts *turnStream, callID, toolName string, input map[string]any) *trackedTool {
	b.ensureStreamMsg(ts)
	b.closeOpenBlock(ts)

	tr, exists := ts.tools[callID]
	if !exists {
		tr = &trackedTool{name: toolName}
		ts.tools[callID] = tr
		idx := ts.blockIndex
		ts.blockIndex++
		b.emitStreamEvent(map[string]any{
			"type":  "content_block_start",
			"index": idx,
			"content_block": map[string]any{
				"type": "tool_use",
				"id":   callID,
				"name": toolName,
			},
		})
	}
	if !tr.inputSent {
		tr.inputSent = true
		if input == nil {
			input = map[string]any{}
		}
		b.emitAssistantBlocks(ts.msgID, []any{
			map[string]any{"type": "tool_use", "id": callID, "name": tr.name, "input": input},
		})
	}
	return tr
}

func mapItemToTool(it codexItem) (string, map[string]any) {
	switch it.Type {
	case "commandExecution":
		in := map[string]any{"command": it.Command}
		if it.Cwd != "" {
			in["cwd"] = it.Cwd
		}
		return "exec_command", in
	case "fileChange":
		return "file_change", mapFileChangeInput(it)
	case "mcpToolCall":
		return mapNamedToolInput(it.Server, it.Tool, "mcp_tool", it.Arguments)
	case "webSearch":
		return mapWebSearchTool(it)
	case "collabAgentToolCall":
		return mapCollabAgentTool(it)
	case "dynamicToolCall":
		return mapNamedToolInput(it.Namespace, it.Tool, "dynamic_tool", it.Arguments)
	case "imageGeneration":
		return "image_generation", mapImageGenInput(it)
	case "sleep":
		return "sleep", map[string]any{"duration_ms": fmt.Sprintf("%dms", it.DurationMs)}
	case "enteredReviewMode", "exitedReviewMode":
		return "review_mode", map[string]any{"review": cmp.Or(it.Review, it.Type)}
	case "imageView":
		return "view_image", map[string]any{"path": it.Path}
	default:
		return "", nil
	}
}

func mapFileChangeInput(it codexItem) map[string]any {
	in := map[string]any{}
	if len(it.Changes) == 0 {
		return in
	}
	in["path"] = it.Changes[0].Path
	if len(it.Changes) > 1 {
		paths := make([]string, 0, len(it.Changes))
		for _, ch := range it.Changes {
			paths = append(paths, ch.Path)
		}
		in["paths"] = paths
	}
	return in
}

func mapNamedToolInput(ns, tool, fallback string, rawArgs json.RawMessage) (string, map[string]any) {
	name := tool
	if ns != "" && tool != "" {
		name = "mcp__" + ns + "__" + tool
	}
	var in map[string]any
	if len(rawArgs) > 0 {
		_ = json.Unmarshal(rawArgs, &in)
	}
	return cmp.Or(name, fallback), in
}

func mapWebSearchTool(it codexItem) (string, map[string]any) {
	var act struct {
		Type    string `json:"type"`
		URL     string `json:"url"`
		Pattern string `json:"pattern"`
		Query   string `json:"query"`
	}
	if len(it.Action) > 0 {
		_ = json.Unmarshal(it.Action, &act)
	}
	switch act.Type {
	case "openPage":
		return "_fetch", map[string]any{"url": cmp.Or(act.URL, it.Query)}
	case "findInPage":
		in := map[string]any{"query": cmp.Or(act.Pattern, it.Query)}
		if act.URL != "" {
			in["url"] = act.URL
		}
		if act.Pattern != "" {
			in["pattern"] = act.Pattern
		}
		return "web_search", in
	default:
		return "web_search", map[string]any{"query": cmp.Or(it.Query, act.Query)}
	}
}

func mapCollabAgentTool(it codexItem) (string, map[string]any) {
	toolName := mapCollabToolName(it.Tool)
	in := map[string]any{}
	if it.Prompt != "" {
		in["prompt"] = it.Prompt
		in["message"] = it.Prompt
	}
	if len(it.ReceiverThreadIDs) > 0 {
		in["target"] = it.ReceiverThreadIDs[0]
		in["id"] = it.ReceiverThreadIDs[0]
	}
	if toolName == "spawn_agent" {
		in["description"] = cmp.Or(it.Tool, "subagent")
	}
	return toolName, in
}

func mapImageGenInput(it codexItem) map[string]any {
	in := map[string]any{}
	if it.Prompt != "" {
		in["prompt"] = it.Prompt
	}
	if it.RevisedPrompt != "" {
		in["revisedPrompt"] = it.RevisedPrompt
	}
	if it.SavedPath != "" {
		in["savedPath"] = it.SavedPath
	}
	return in
}

func mapCollabToolName(tool string) string {
	switch tool {
	case "spawnAgent", "spawn_agent":
		return "spawn_agent"
	case "sendInput", "send_input":
		return "send_input"
	case "resumeAgent", "resume_agent":
		return "resume_agent"
	case "wait", "waitAgent", "wait_agent":
		return "wait_agent"
	case "closeAgent", "close_agent":
		return "close_agent"
	case "sendMessage", "send_message":
		return "send_message"
	case "followupTask", "followup_task":
		return "followup_task"
	case "interruptAgent", "interrupt_agent":
		return "interrupt_agent"
	case "listAgents", "list_agents":
		return "list_agents"
	default:
		return cmp.Or(tool, "spawn_agent")
	}
}

func formatItemResult(it codexItem, streamedOut string) (string, bool) {
	failed := it.Status == "failed" || it.Status == "declined"
	switch it.Type {
	case "commandExecution":
		return formatCommandResult(it, streamedOut, failed)
	case "fileChange":
		return formatFileChangeResult(it, streamedOut), failed
	case "mcpToolCall":
		if nonNullRaw(it.Error) {
			return stringifyRaw(it.Error), true
		}
		return stringifyRaw(it.Result), failed
	case "webSearch":
		if nonNullRaw(it.Results) {
			return stringifyRaw(it.Results), failed
		}
		return it.Query, failed
	case "collabAgentToolCall":
		if nonNullRaw(it.AgentsStates) {
			return stringifyRaw(it.AgentsStates), failed
		}
		return strings.Join(it.ReceiverThreadIDs, ", "), failed
	case "dynamicToolCall":
		return formatDynamicToolResult(it, failed)
	case "imageGeneration":
		if it.Failure != "" {
			return it.Failure, true
		}
		return cmp.Or(it.SavedPath, it.RevisedPrompt), failed
	case "sleep":
		return fmt.Sprintf("slept %dms", it.DurationMs), failed
	case "enteredReviewMode", "exitedReviewMode":
		return cmp.Or(it.Review, it.Type), failed
	default:
		return streamedOut, failed
	}
}

func nonNullRaw(b json.RawMessage) bool {
	return len(b) > 0 && string(b) != "null"
}

func formatCommandResult(it codexItem, streamedOut string, failed bool) (string, bool) {
	out := cmp.Or(it.AggregatedOutput, streamedOut)
	if it.ExitCode != nil && *it.ExitCode != 0 {
		failed = true
		if out == "" {
			out = fmt.Sprintf("exit code %d", *it.ExitCode)
		}
	}
	return out, failed
}

func formatFileChangeResult(it codexItem, streamedOut string) string {
	if len(it.Changes) == 0 {
		return streamedOut
	}
	var sb strings.Builder
	for i, ch := range it.Changes {
		if i > 0 {
			sb.WriteByte('\n')
		}
		sb.WriteString(ch.Path)
		if ch.Diff != "" {
			sb.WriteByte('\n')
			sb.WriteString(ch.Diff)
		}
	}
	return sb.String()
}

func formatDynamicToolResult(it codexItem, failed bool) (string, bool) {
	if it.Success != nil && !*it.Success {
		failed = true
	}
	if nonNullRaw(it.ContentItems) {
		return stringifyRaw(it.ContentItems), failed
	}
	return stringifyRaw(it.Result), failed
}

func stringifyRaw(raw json.RawMessage) string {
	if len(raw) == 0 || string(raw) == "null" {
		return ""
	}
	var s string
	if json.Unmarshal(raw, &s) == nil {
		return s
	}
	return string(raw)
}

func (b *bridge) onTurnPlanUpdated(raw json.RawMessage) {
	var p struct {
		TurnID      string `json:"turnId"`
		Explanation string `json:"explanation"`
		Plan        []struct {
			Step   string `json:"step"`
			Status string `json:"status"`
		} `json:"plan"`
	}
	if json.Unmarshal(raw, &p) != nil || len(p.Plan) == 0 {
		return
	}
	ts := b.curStream
	if ts == nil {
		return
	}
	steps := make([]map[string]any, 0, len(p.Plan))
	for _, s := range p.Plan {
		st := s.Status
		if st == "inProgress" {
			st = "in_progress"
		}
		steps = append(steps, map[string]any{"title": s.Step, "status": st})
	}
	b.planSeq++
	callID := fmt.Sprintf("codex-plan-%d", b.planSeq)
	tr := b.startToolBlock(ts, callID, "update_plan", map[string]any{"steps": steps})
	tr.done = true
	b.emit(map[string]any{
		"type": "user",
		"message": map[string]any{
			"content": []any{
				map[string]any{
					"type":        "tool_result",
					"tool_use_id": callID,
					"is_error":    false,
					"content":     cmp.Or(p.Explanation, "plan updated"),
				},
			},
		},
	})
	ts.advanceMsg()
}

func (b *bridge) onTokenUsageUpdated(raw json.RawMessage) {
	var p struct {
		TokenUsage struct {
			ModelContextWindow int64           `json:"modelContextWindow"`
			Last               *tokenBreakdown `json:"last"`
			Total              *tokenBreakdown `json:"total"`
		} `json:"tokenUsage"`
	}
	if json.Unmarshal(raw, &p) != nil {
		return
	}
	if p.TokenUsage.ModelContextWindow > 0 {
		b.windowSize = p.TokenUsage.ModelContextWindow
	}
	if p.TokenUsage.Last != nil {
		b.lastUsage = p.TokenUsage.Last
		used := p.TokenUsage.Last.InputTokens
		if used <= 0 {
			used = p.TokenUsage.Last.TotalTokens
		}
		if used > 0 {
			b.contextTokens = used
			b.emitStreamEvent(map[string]any{
				"type":  "message_delta",
				"usage": map[string]any{"input_tokens": used},
			})
		}
	}
	if p.TokenUsage.Total != nil {
		b.totalUsage = p.TokenUsage.Total
	}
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
	b.emit(map[string]any{"type": "system", "subtype": "session_title_changed", "title": title})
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
	b.emit(map[string]any{
		"type": "assistant",
		"message": map[string]any{
			"id":      msgID,
			"model":   b.currentModel,
			"content": blocks,
		},
	})
}
