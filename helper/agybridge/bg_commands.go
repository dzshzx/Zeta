package agybridge

import (
	"cmp"
	"encoding/json"
	"maps"
	"path/filepath"
	"slices"
	"strings"

	"github.com/dzshzx/Zeta/helper/agystore"
	"github.com/dzshzx/Zeta/helper/bridgeproto"
	"github.com/dzshzx/Zeta/helper/internal/fsutil"
)

type unresolvedCommand struct {
	tr    *trackedTool
	polls int
}

func isBackgroundableTaskTool(name string) bool {
	return name == "run_command" || name == "run_workflow" || name == "schedule"
}

func isPendingCommand(tr *trackedTool) bool {
	return tr != nil && isBackgroundableTaskTool(tr.name) && !tr.done && tr.backgroundID == "" && len(tr.rawInput) > 0
}

func decodeRawToolArgs(raw json.RawMessage) map[string]any {
	if len(raw) == 0 {
		return nil
	}
	in, ok := fsutil.ParseObject(raw)
	if !ok {
		return nil
	}
	return agystore.DecodeToolArgs(in)
}

func bgTaskDescription(name string, raw json.RawMessage) string {
	decoded := decodeRawToolArgs(raw)
	if decoded == nil {
		return ""
	}
	if name == "run_workflow" {
		if d, _ := decoded["Description"].(string); strings.TrimSpace(d) != "" {
			first, _, _ := strings.Cut(strings.TrimSpace(d), "\n")
			return strings.TrimSpace(first)
		}
		if sp, _ := decoded["ScriptPath"].(string); strings.TrimSpace(sp) != "" {
			return filepath.Base(strings.TrimSpace(sp))
		}
		return ""
	}
	if name == "schedule" {
		if p, _ := decoded["Prompt"].(string); strings.TrimSpace(p) != "" {
			first, _, _ := strings.Cut(strings.TrimSpace(p), "\n")
			return strings.TrimSpace(first)
		}
		if cron, _ := decoded["CronExpression"].(string); strings.TrimSpace(cron) != "" {
			return strings.TrimSpace(cron)
		}
		return ""
	}
	if s, _ := decoded["toolSummary"].(string); strings.TrimSpace(s) != "" {
		return strings.TrimSpace(s)
	}
	if cmd, _ := decoded["CommandLine"].(string); strings.TrimSpace(cmd) != "" {
		first, _, _ := strings.Cut(strings.TrimSpace(cmd), "\n")
		return strings.TrimSpace(first)
	}
	return ""
}

func (b *bridge) registerActiveTask(task *bgTask, toolUseID string, isBackgrounded bool) {
	if b.activeTasks == nil {
		b.activeTasks = map[string]*bgTask{}
	}
	b.activeTasks[task.id] = task
	b.emitBackgroundTasksChanged()
	b.emitBus(bridgeproto.Header{}, bridgeproto.TaskStartedBody{
		TaskID:         task.id,
		ToolUseID:      toolUseID,
		TaskType:       bridgeproto.TaskType(activeTaskType(task)),
		Description:    task.description,
		SubagentType:   task.agentType,
		IsBackgrounded: isBackgrounded,
		StartedAtMs:    b.Now().UnixMilli(),
	})
}

func (b *bridge) settleBackgroundCommand(callID string, tr *trackedTool, taskID string) {
	if tr.failed || tr.status == bridgeproto.ToolCancelled || taskID == "" || taskID == tr.backgroundID {
		return
	}
	// 已结束的任务号可被新调用明确复用，仍在运行的任务不能重复登记。
	s := &b.swarmOutputs
	if b.activeTasks[taskID] != nil {
		return
	}
	if s.commandIDs == nil {
		s.commandIDs = map[string]bool{}
	}
	s.commandIDs[taskID] = true
	tr.backgroundID = taskID
	b.registerActiveTask(&bgTask{
		id:          taskID,
		taskType:    "local_bash",
		noExitCode:  tr.name == "run_workflow" || tr.name == "schedule",
		description: bgTaskDescription(tr.name, tr.rawInput),
		async:       true,
	}, callID, true)
	b.ensureAsyncWatch()
}

func (b *bridge) applyManageTaskUpdate(tr *trackedTool, resText string) {
	if tr.failed || tr.name != "manage_task" || len(b.activeTasks) == 0 {
		return
	}
	args := decodeRawToolArgs(tr.rawInput)
	if args == nil {
		return
	}
	action, _ := args["Action"].(string)
	taskID, _ := args["TaskId"].(string)
	taskID = strings.TrimSpace(taskID)
	if taskID == "" {
		return
	}
	t := b.activeTasks[taskID]
	if t == nil || t.taskType != "local_bash" {
		return
	}
	switch strings.ToLower(strings.TrimSpace(action)) {
	case "kill":
		// ACP 的 completed 只说明调用成功。跳过停止时，DONE 也可能对应非零退出码。
		if agystore.BgCommandCancelled(taskID, resText) {
			b.finishActiveTask(taskID, "stopped", "")
		}
	case "status":
		if st, done := parseManageTaskStatus(resText, t.noExitCode); done {
			b.finishActiveTask(taskID, st, "")
		}
	}
}

func (b *bridge) finishCommandFromToolResult(tr *trackedTool, resText string) {
	if tr.backgroundID == "" || b.activeTasks[tr.backgroundID] == nil {
		return
	}
	if st := agystore.BgCommandExitStatus(resText); st != "" {
		b.finishActiveTask(tr.backgroundID, st, "")
		return
	}
	switch {
	case tr.status == bridgeproto.ToolCancelled:
		b.finishActiveTask(tr.backgroundID, "stopped", "")
	case tr.failed:
		b.finishActiveTask(tr.backgroundID, "failed", "")
	}
}

func (b *bridge) emitBackgroundableToolResult(callID string, tr *trackedTool, resText string) {
	taskID := agystore.ParseBgCommandID(resText)
	if taskID != "" {
		b.settleBackgroundCommand(callID, tr, taskID)
	}
	b.emitToolResult("", callID, tr)
	if taskID == "" && tr.backgroundID != "" {
		b.finishCommandFromToolResult(tr, resText)
	}
}

func (b *bridge) invalidateBgDiscoverLocked() {
	b.hasBgDiscoverStat = false
	b.bgDiscoverGen++
}

func parseManageTaskStatus(out string, isWorkflow bool) (string, bool) {
	for _, line := range strings.Split(out, "\n") {
		line = strings.TrimSpace(line)
		if line == "Output:" || line == "Command output:" {
			break
		}
		rest, ok := strings.CutPrefix(line, "Status:")
		if !ok {
			continue
		}
		switch strings.ToUpper(strings.TrimSpace(rest)) {
		case "DONE", "COMPLETED":
			if st := agystore.BgCommandExitStatus(out); st != "" {
				return st, true
			}
			if isWorkflow {
				return "completed", true
			}
			return "", false
		case "FAILED", "ERROR":
			return "failed", true
		case "KILLED", "STOPPED", "CANCELLED":
			return "stopped", true
		default:
			return "", false
		}
	}
	return "", false
}

func activeTaskType(t *bgTask) string {
	return cmp.Or(t.taskType, "local_agent")
}

// ACP 有时只在进程结束时发送 run_command/run_workflow/schedule 的终态，转后台的回执先写在会话记录中。
func (b *bridge) deferPendingCommandsLocked(ts *turnStream) {
	if ts == nil || b.agyDir == "" {
		return
	}
	added := false
	for id, tr := range ts.tools {
		if !isPendingCommand(tr) {
			continue
		}
		if b.unresolvedCommands == nil {
			b.unresolvedCommands = map[string]*unresolvedCommand{}
		}
		if prev := b.unresolvedCommands[id]; prev == nil || prev.tr != tr {
			b.unresolvedCommands[id] = &unresolvedCommand{tr: tr}
			added = true
		}
	}
	if added {
		b.invalidateBgDiscoverLocked()
		b.ensureAsyncWatch()
	}
}

func (b *bridge) pendingCommands(yield func(string, *trackedTool) bool) {
	if b.agyDir == "" {
		return
	}
	if b.curStream != nil {
		for id, tr := range b.curStream.tools {
			if isPendingCommand(tr) {
				if !yield(id, tr) {
					return
				}
			}
		}
	}
	for id, u := range b.unresolvedCommands {
		if u == nil || !isPendingCommand(u.tr) {
			continue
		}
		if b.curStream != nil && b.curStream.tools[id] == u.tr {
			continue
		}
		if !yield(id, u.tr) {
			return
		}
	}
}

func (b *bridge) collectPendingCommandsLocked() (string, map[string]*trackedTool) {
	sid := b.SessionID()
	var pending map[string]*trackedTool
	for id, tr := range b.pendingCommands {
		if pending == nil {
			pending = make(map[string]*trackedTool)
		}
		pending[id] = tr
	}
	return sid, pending
}

func (b *bridge) isTrackedPendingCommandLocked(id string, tr *trackedTool) bool {
	if b.curStream != nil && b.curStream.tools[id] == tr {
		return true
	}
	if u := b.unresolvedCommands[id]; u != nil && u.tr == tr {
		return true
	}
	return false
}

func (b *bridge) applyDiscoveredCommandsLocked(sid string, pending map[string]*trackedTool, tail *agystore.ToolOutputTail, countPoll bool) {
	if b.SessionID() != sid {
		return
	}
	if tail != nil {
		s := &b.swarmOutputs
		for _, id := range slices.Sorted(maps.Keys(pending)) {
			tr := pending[id]
			if !b.isTrackedPendingCommandLocked(id, tr) || tr.done || tr.backgroundID != "" {
				continue
			}
			out, step, ok := tail.FindAfter(tr.name, id, tr.rawInput, s.minStep, s.claimed)
			if !ok {
				continue
			}
			if taskID := agystore.ParseBgCommandID(out); strings.HasPrefix(taskID, sid+"/task-") {
				if s.commandIDs[taskID] {
					// 已经从实时流登记过的回执可能刚落盘。仅按参数匹配时不能再认领。
					if _, exact, found := tail.FindAfter("", id, nil, s.minStep, s.claimed); !found || exact != step {
						s.claimStep(step)
						continue
					}
				}
				s.claimStep(step)
				b.settleBackgroundCommand(id, tr, taskID)
			}
		}
	}
	for id, u := range b.unresolvedCommands {
		if u == nil || !isPendingCommand(u.tr) {
			delete(b.unresolvedCommands, id)
			continue
		}
		if countPoll {
			if _, checked := pending[id]; checked {
				u.polls++
				if u.polls >= maxUnresolvedPolls {
					delete(b.unresolvedCommands, id)
				}
			}
		}
	}
}

func (b *bridge) discoverBackgroundCommands() {
	b.discoverBackgroundCommandsWithPoll(true)
}

func (b *bridge) discoverBackgroundCommandsWithPoll(countPoll bool) {
	var sid string
	var pending map[string]*trackedTool
	var lastStat fsutil.FileStat
	var hasLastStat bool
	var gen uint64
	if !b.RunOnLoop(func() {
		sid, pending = b.collectPendingCommandsLocked()
		gen = b.bgDiscoverGen
		if b.hasBgDiscoverStat && b.bgDiscoverSID == sid {
			lastStat, hasLastStat = b.bgDiscoverStat, true
		}
	}) || len(pending) == 0 {
		return
	}
	st := fsutil.StatFile(agystore.TranscriptPath(b.agyDir, sid))
	var tail *agystore.ToolOutputTail
	if !hasLastStat || st != lastStat {
		tail = agystore.ReadToolOutputTail(b.agyDir, sid)
	}
	b.RunOnLoop(func() {
		if b.SessionID() == sid && b.bgDiscoverGen == gen && tail != nil {
			b.bgDiscoverSID, b.bgDiscoverStat, b.hasBgDiscoverStat = sid, st, true
		}
		b.applyDiscoveredCommandsLocked(sid, pending, tail, countPoll)
	})
}

func (b *bridge) discoverBackgroundCommandsOnLoop() {
	if b.agyDir == "" {
		return
	}
	sid, pending := b.collectPendingCommandsLocked()
	if len(pending) == 0 {
		return
	}
	st := fsutil.StatFile(agystore.TranscriptPath(b.agyDir, sid))
	var tail *agystore.ToolOutputTail
	if !b.hasBgDiscoverStat || b.bgDiscoverSID != sid || st != b.bgDiscoverStat {
		tail = agystore.ReadToolOutputTail(b.agyDir, sid)
		if tail != nil {
			b.bgDiscoverSID, b.bgDiscoverStat, b.hasBgDiscoverStat = sid, st, true
		}
	}
	b.applyDiscoveredCommandsLocked(sid, pending, tail, false)
}
