package codexbridge

import (
	"cmp"
	"encoding/json"
	"fmt"
	"strings"

	codexacct "github.com/dzshzx/Zeta/helper/accounts/codex"
	"github.com/dzshzx/Zeta/helper/bridgekit"
	"github.com/dzshzx/Zeta/helper/harnessdef"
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
	name      string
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
	return &turnStream{
		TurnStream:    bridgekit.NewTurnStream(b.ids.Next("codex-turn-"), b.Emit, func() string { return b.currentModel }),
		streamedItems: map[string]bool{},
		tools:         map[string]*trackedTool{},
	}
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
		b.compactBoundary(params, "")
	case "account/rateLimits/updated":
		b.onRateLimitsUpdated(params)
	case "skills/changed":
		go b.reloadSkillsAndEmit()
	case "error":
		b.onErrorNotification(params)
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
	if b.activeTurn.matches(p.ThreadID, p.Turn.ID) && p.Turn.ID != "" {
		first := b.activeTurn.turnID == ""
		b.activeTurn.turnID = p.Turn.ID
		if first && b.activeTurn.interrupted && b.SessionID() != "" && !b.activeTurn.finished {
			sid, tid := b.SessionID(), b.activeTurn.turnID
			go func() { _, _ = b.rpc.Call("turn/interrupt", map[string]any{"threadId": sid, "turnId": tid}) }()
		}
		if first && !b.activeTurn.interrupted && !b.activeTurn.finished {
			b.pumpSteersLocked(b.activeTurn)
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
		WillRetry bool `json:"willRetry"`
		Error     struct {
			Message string `json:"message"`
		} `json:"error"`
	}
	if json.Unmarshal(raw, &p) != nil || p.WillRetry {
		return
	}
	if b.activeTurn != nil && !b.activeTurn.finished {
		dur := max(int64(0), b.Now().Sub(b.activeTurn.start).Milliseconds())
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

func (b *bridge) onItemStarted(raw json.RawMessage) {
	var env struct {
		Item codexItem `json:"item"`
	}
	if json.Unmarshal(raw, &env) != nil {
		return
	}
	ts := b.curStream
	if ts == nil {
		return
	}
	it := env.Item
	if it.Type == "userMessage" {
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
		return
	}
	if it.ID == "" {
		return
	}
	if it.Type == "contextCompaction" {
		b.compactBoundary(raw, it.ID)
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
			ts.WriteDelta("text", it.Text)
		}
		ts.CloseOpenBlock()
		return
	case "reasoning":
		if !ts.streamedItems[it.ID] {
			txt := strings.Join(it.Summary, "\n")
			if txt == "" {
				txt = strings.Join(it.Content, "\n")
			}
			if txt != "" {
				ts.WriteDelta("thinking", txt)
			}
		}
		ts.CloseOpenBlock()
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
	ev := bridgekit.ToolResultEvent("", it.ID, isErr, content)
	if extra := b.buildToolUseResult(it, isErr); extra != nil {
		ev["tool_use_result"] = extra
	}
	b.Emit(ev)
	ts.AdvanceMsg()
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

func (b *bridge) buildToolUseResult(it codexItem, isErr bool) map[string]any {
	switch it.Type {
	case "fileChange":
		return buildFileChangePatch(it.Changes)
	case "collabAgentToolCall":
		if isErr || len(it.ReceiverThreadIDs) == 0 {
			return nil
		}
		switch mapCollabToolName(it.Tool) {
		case "spawn_agent":
			for _, id := range it.ReceiverThreadIDs {
				if id != "" {
					b.trackSubagentStarted(it.ID, id, cmp.Or(it.Prompt, it.Tool))
				}
			}
			return map[string]any{"agentId": it.ReceiverThreadIDs[0]}
		case "close_agent", "interrupt_agent":
			for _, id := range it.ReceiverThreadIDs {
				if id != "" {
					b.finishSubagentTask(id, "stopped")
				}
			}
			return nil
		default:
			return nil
		}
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
	case "failed", "errored":
		b.finishSubagentTask(it.AgentThreadID, "failed")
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

func (b *bridge) startToolBlock(ts *turnStream, callID, toolName string, input map[string]any) *trackedTool {
	tr, exists := ts.tools[callID]
	if !exists {
		tr = &trackedTool{name: toolName}
		ts.tools[callID] = tr
		ts.StartToolBlock(callID, toolName)
	} else {
		ts.BeginToolPrep()
	}
	if !tr.inputSent {
		tr.inputSent = true
		ts.EmitToolInput(callID, tr.name, input)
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
	return cmp.Or(harnessdef.NormalizeCodexCollabToolName(tool), "spawn_agent")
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
	callID := b.ids.Next("codex-plan-")
	tr := b.startToolBlock(ts, callID, "update_plan", map[string]any{"steps": steps})
	tr.done = true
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
	t.usage = usage.CodexUsage{
		TurnID: id, Model: b.currentModel, Window: b.windowSize,
		Last: p.TokenUsage.Last.tokens(), Total: p.TokenUsage.Total.tokens(),
	}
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
