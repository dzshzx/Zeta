package agybridge

import (
	"cmp"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/dzshzx/Zeta/helper/agystore"
)

const (
	defaultAsyncPollInterval = 1500 * time.Millisecond
	asyncIdleConfirmPolls    = 2
)

// splitSubagentToolCallID 解析 agy acp 透传的子代理工具调用标识（格式为 "<subagentUUID>:<callID>"）。
func splitSubagentToolCallID(toolCallID string) (subagentID, rawCallID string) {
	if prefix, rest, ok := strings.Cut(toolCallID, ":"); ok && rest != "" && agystore.IsSessionID(prefix) {
		return prefix, rest
	}
	return "", toolCallID
}

func (b *bridge) resolveSubagentLabel(agentID string) string {
	b.mu.Lock()
	if t := b.activeTasks[agentID]; t != nil {
		if lbl := cmp.Or(strings.TrimSpace(t.description), strings.TrimSpace(t.agentType)); lbl != "" {
			b.mu.Unlock()
			return lbl
		}
	}
	roots := make([]string, 0, len(b.activeTasks)+1)
	if b.sessionID != "" {
		roots = append(roots, b.sessionID)
	}
	for tid := range b.activeTasks {
		roots = append(roots, tid)
	}
	agyDir := b.agyDir
	b.mu.Unlock()
	if agyDir != "" {
		return agystore.FindSubagentLabel(agyDir, agentID, roots...)
	}
	return ""
}

func (b *bridge) findActiveTaskIDForSubagent(subagentID string) string {
	b.mu.Lock()
	if b.activeTasks[subagentID] != nil {
		b.mu.Unlock()
		return subagentID
	}
	if cached := b.subagentTask[subagentID]; cached != "" && b.activeTasks[cached] != nil {
		b.mu.Unlock()
		return cached
	}
	activeIDs := make([]string, 0, len(b.activeTasks))
	for id := range b.activeTasks {
		activeIDs = append(activeIDs, id)
	}
	agyDir := b.agyDir
	b.mu.Unlock()

	if len(activeIDs) == 0 {
		return ""
	}
	if len(activeIDs) == 1 {
		return activeIDs[0]
	}
	if agyDir == "" {
		return ""
	}
	tid := agystore.FindAncestorTask(agyDir, subagentID, activeIDs)
	if tid != "" {
		b.mu.Lock()
		if b.subagentTask == nil {
			b.subagentTask = map[string]string{}
		}
		b.subagentTask[subagentID] = tid
		b.mu.Unlock()
	}
	return tid
}

// onSubagentToolUpdate 把子代理前缀工具调用（<subagentUUID>:<callID>）按独立子代理标识路由：
// 既不污染主对话工作组，也不混入父级子代理的查看页，同时刷新所属后台任务的实时进展并保证权限确认可随 tool_result 收起。
func (b *bridge) onSubagentToolUpdate(subagentID string, u acpToolUpdate) {
	if b.subTools == nil {
		b.subTools = map[string]*trackedTool{}
	}
	tr, exists := b.subTools[u.ToolCallID]
	if !exists {
		tr = &trackedTool{name: inferToolName(u)}
		b.subTools[u.ToolCallID] = tr
	}
	absorbToolUpdate(tr, u)
	finished := u.Status == "completed" || u.Status == "failed"

	if !tr.inputSent && (len(tr.rawInput) > 0 || finished) {
		tr.inputSent = true
		b.mu.Lock()
		model := b.currentModel
		b.mu.Unlock()
		b.emit(map[string]any{
			"type":               "assistant",
			"parent_tool_use_id": subagentID,
			"message": map[string]any{
				"id":      fmt.Sprintf("agy-sub-%s-%s", subagentID, u.ToolCallID),
				"model":   model,
				"content": []any{map[string]any{"type": "tool_use", "id": u.ToolCallID, "name": tr.name, "input": normalizeInputObj(tr.rawInput)}},
			},
		})
		b.bumpAsyncProgressFromTool(subagentID, tr.name, u)
	}
	if !finished || tr.done {
		return
	}
	tr.done = true
	resText := strings.Join(tr.texts, "\n")
	if resText == "" && len(u.RawOutput) > 0 && string(u.RawOutput) != "null" {
		resText = stringifyOutput(u.RawOutput)
	}
	b.emit(map[string]any{
		"type":               "user",
		"parent_tool_use_id": subagentID,
		"message": map[string]any{
			"content": []any{
				map[string]any{
					"type":        "tool_result",
					"tool_use_id": u.ToolCallID,
					"is_error":    u.Status == "failed",
					"content":     resText,
				},
			},
		},
	})
}

func (b *bridge) bumpAsyncProgressFromTool(subagentID, toolName string, u acpToolUpdate) {
	tid := b.findActiveTaskIDForSubagent(subagentID)
	if tid == "" {
		return
	}
	label := b.resolveSubagentLabel(subagentID)
	action := toolSummaryForProgress(toolName, u)
	progress := action
	if label != "" && action != "" && label != action {
		progress = label + " · " + action
	} else if label != "" {
		progress = label
	}
	if progress == "" {
		return
	}

	b.mu.Lock()
	target := b.activeTasks[tid]
	if target == nil {
		b.mu.Unlock()
		return
	}
	target.idlePolls = 0
	target.lastToolUses++
	target.lastProgress = progress
	toolUses := target.lastToolUses
	b.mu.Unlock()
	b.emitTaskProgress(tid, progress, toolUses)
}

func toolSummaryForProgress(toolName string, u acpToolUpdate) string {
	if toolName == "run_command" && len(u.RawInput) > 0 {
		var in struct {
			ToolSummary string `json:"toolSummary"`
		}
		if json.Unmarshal(u.RawInput, &in) == nil && strings.TrimSpace(in.ToolSummary) != "" {
			return strings.TrimSpace(in.ToolSummary)
		}
	}
	return cmp.Or(strings.TrimSpace(toolName), strings.TrimSpace(u.Title))
}

func (b *bridge) emitTaskProgress(taskID, description string, toolUses int) {
	ev := map[string]any{
		"type":        "system",
		"subtype":     "task_progress",
		"task_id":     taskID,
		"description": description,
	}
	if toolUses > 0 {
		ev["usage"] = map[string]any{"tool_uses": toolUses}
	}
	b.emit(ev)
}

func (b *bridge) markAsyncSubagent(id string) {
	b.mu.Lock()
	t := b.activeTasks[id]
	if t == nil {
		b.mu.Unlock()
		return
	}
	t.async = true
	start := !b.asyncWatchRunning
	if start {
		b.asyncWatchRunning = true
	}
	b.mu.Unlock()
	if start {
		go b.watchAsyncSubagents()
	}
}

func (b *bridge) watchAsyncSubagents() {
	interval := b.asyncPollInterval
	if interval <= 0 {
		interval = defaultAsyncPollInterval
	}
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		var doneCh <-chan struct{}
		if b.acp != nil {
			doneCh = b.acp.done
		}
		select {
		case <-doneCh:
			b.mu.Lock()
			b.asyncWatchRunning = false
			b.mu.Unlock()
			return
		case <-ticker.C:
			if b.closing.Load() {
				b.mu.Lock()
				b.asyncWatchRunning = false
				b.mu.Unlock()
				return
			}
			b.pollAsyncTasks()
			if b.finishWatcherIfIdle() {
				return
			}
		}
	}
}

func (b *bridge) finishWatcherIfIdle() bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	if !b.closing.Load() {
		for _, t := range b.activeTasks {
			if t.async {
				return false
			}
		}
	}
	b.asyncWatchRunning = false
	return true
}

// pollAsyncTasks 轮询所有异步子代理的进度与完成状态。
func (b *bridge) pollAsyncTasks() {
	b.mu.Lock()
	var ids []string
	for id, t := range b.activeTasks {
		if t.async {
			ids = append(ids, id)
		}
	}
	agyDir := b.agyDir
	b.mu.Unlock()
	if len(ids) == 0 || agyDir == "" {
		return
	}
	for _, id := range ids {
		prog := agystore.InspectSubagentProgress(agyDir, id)
		if !prog.Known {
			continue
		}
		b.applyPolledProgress(id, prog)
	}
}

func (b *bridge) applyPolledProgress(id string, prog agystore.SubagentProgress) {
	b.mu.Lock()
	t := b.activeTasks[id]
	if t == nil {
		b.mu.Unlock()
		return
	}
	if !prog.Running {
		t.idlePolls++
		done := t.idlePolls >= asyncIdleConfirmPolls
		b.mu.Unlock()
		if done {
			b.finishActiveTask(id, "completed", prog.Summary)
		}
		return
	}
	t.idlePolls = 0
	changed := false
	if prog.Progress != "" && prog.Progress != t.lastProgress {
		t.lastProgress = prog.Progress
		changed = true
	}
	if prog.ToolUses > t.lastToolUses {
		t.lastToolUses = prog.ToolUses
		changed = true
	}
	progress, toolUses := t.lastProgress, t.lastToolUses
	b.mu.Unlock()
	if changed {
		b.emitTaskProgress(id, progress, toolUses)
	}
}

func (b *bridge) finishActiveTask(id, status, summary string) {
	b.mu.Lock()
	if _, ok := b.activeTasks[id]; !ok {
		b.mu.Unlock()
		return
	}
	delete(b.activeTasks, id)
	for subID, tid := range b.subagentTask {
		if tid == id {
			delete(b.subagentTask, subID)
		}
	}
	b.mu.Unlock()

	ev := map[string]any{
		"type":    "system",
		"subtype": "task_notification",
		"task_id": id,
		"status":  status,
	}
	if s := strings.TrimSpace(summary); s != "" {
		ev["summary"] = s
	}
	b.emit(ev)
	b.emitBackgroundTasksChanged()
}

type activeTaskSnap struct {
	id    string
	async bool
}

// reconcileActiveTasksAfterTurn 在 session/prompt 结束后收口仍停留在 activeTasks 中的子代理任务，
// 防止 /boost 等异步子代理完成后后台任务条与会话活跃状态永久卡在运行中；
// 对刚派发尚未落盘或仍在后台运行的异步子代理保持跟踪，由异步轮询负责收口。
func (b *bridge) reconcileActiveTasksAfterTurn(stopReason string, turnErr error) {
	b.mu.Lock()
	snaps := make([]activeTaskSnap, 0, len(b.activeTasks))
	for id, t := range b.activeTasks {
		snaps = append(snaps, activeTaskSnap{id: id, async: t.async})
	}
	agyDir := b.agyDir
	b.mu.Unlock()
	if len(snaps) == 0 {
		return
	}

	status := "completed"
	if stopReason == "cancelled" {
		status = "stopped"
	} else if turnErr != nil {
		status = "failed"
	}

	for _, snap := range snaps {
		var summary string
		if status == "completed" && agyDir != "" {
			prog := agystore.InspectSubagentProgress(agyDir, snap.id)
			if prog.Running || (snap.async && !prog.Known) {
				continue
			}
			summary = prog.Summary
		}
		b.finishActiveTask(snap.id, status, summary)
	}
}

func (b *bridge) stopAllActiveTasks() {
	b.mu.Lock()
	ids := make([]string, 0, len(b.activeTasks))
	for id := range b.activeTasks {
		ids = append(ids, id)
	}
	b.mu.Unlock()
	for _, id := range ids {
		b.finishActiveTask(id, "stopped", "")
	}
}
