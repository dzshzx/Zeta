package agybridge

import (
	"cmp"
	"encoding/json"
	"path/filepath"
	"strings"

	"github.com/dzshzx/Zeta/helper/agystore"
	"github.com/dzshzx/Zeta/helper/bridgeproto"
	"github.com/dzshzx/Zeta/helper/internal/fsutil"
)

type unresolvedCommand struct {
	callID string
	tr     *trackedTool
	polls  int
}

func isBackgroundableTaskTool(name string) bool {
	return name == "run_command" || name == "run_workflow" || name == "schedule"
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
			return "Cron: " + strings.TrimSpace(cron)
		}
		if decoded["DurationSeconds"] != nil {
			return "Timer"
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
	if tr.failed || taskID == "" || taskID == tr.backgroundID {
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
		isWorkflow:  tr.name == "run_workflow",
		isSchedule:  tr.name == "schedule",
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
		if st, done := parseManageTaskStatus(resText, t.isWorkflow || t.isSchedule); done {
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
	case tr.name == "schedule":
		b.finishActiveTask(tr.backgroundID, "completed", "")
	}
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
		if !isBackgroundableTaskTool(tr.name) || tr.done || tr.backgroundID != "" || len(tr.rawInput) == 0 {
			continue
		}
		dup := false
		for _, u := range b.unresolvedCommands {
			if u.callID == id && u.tr == tr {
				dup = true
				break
			}
		}
		if !dup {
			b.unresolvedCommands = append(b.unresolvedCommands, &unresolvedCommand{callID: id, tr: tr})
			added = true
		}
	}
	if added {
		b.ensureAsyncWatch()
	}
}

func (b *bridge) pendingCommands(yield func(string, *trackedTool) bool) {
	if b.agyDir == "" {
		return
	}
	var seen map[string]bool
	if b.curStream != nil {
		for id, tr := range b.curStream.tools {
			if isBackgroundableTaskTool(tr.name) && !tr.done && tr.backgroundID == "" && len(tr.rawInput) > 0 {
				if seen == nil {
					seen = map[string]bool{}
				}
				seen[id] = true
				if !yield(id, tr) {
					return
				}
			}
		}
	}
	for _, u := range b.unresolvedCommands {
		if u == nil || u.tr == nil || u.tr.done || u.tr.backgroundID != "" || len(u.tr.rawInput) == 0 {
			continue
		}
		if seen != nil && seen[u.callID] {
			continue
		}
		if !yield(u.callID, u.tr) {
			return
		}
	}
}

func (b *bridge) isTrackedPendingCommandLocked(id string, tr *trackedTool) bool {
	if b.curStream != nil && b.curStream.tools[id] == tr {
		return true
	}
	for _, u := range b.unresolvedCommands {
		if u != nil && u.callID == id && u.tr == tr {
			return true
		}
	}
	return false
}

func (b *bridge) applyDiscoveredCommandsLocked(sid string, pending map[string]*trackedTool, tail *agystore.ToolOutputTail, countPoll bool) {
	if b.SessionID() != sid {
		return
	}
	if tail != nil {
		s := &b.swarmOutputs
		for id, tr := range pending {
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
	if len(b.unresolvedCommands) > 0 {
		kept := b.unresolvedCommands[:0]
		for _, u := range b.unresolvedCommands {
			if u == nil || u.tr == nil || u.tr.done || u.tr.backgroundID != "" {
				continue
			}
			if countPoll {
				u.polls++
				if u.polls >= maxUnresolvedPolls {
					continue
				}
			}
			kept = append(kept, u)
		}
		b.unresolvedCommands = kept
	}
}

func (b *bridge) discoverBackgroundCommands() {
	b.discoverBackgroundCommandsWithPoll(true)
}

func (b *bridge) discoverBackgroundCommandsWithPoll(countPoll bool) {
	var sid string
	var pending map[string]*trackedTool
	if !b.RunOnLoop(func() {
		sid = b.SessionID()
		for id, tr := range b.pendingCommands {
			if pending == nil {
				pending = make(map[string]*trackedTool)
			}
			pending[id] = tr
		}
	}) || len(pending) == 0 {
		return
	}
	tail := agystore.ReadToolOutputTail(b.agyDir, sid)
	b.RunOnLoop(func() {
		b.applyDiscoveredCommandsLocked(sid, pending, tail, countPoll)
	})
}

func (b *bridge) discoverBackgroundCommandsOnLoop() {
	if b.agyDir == "" {
		return
	}
	sid := b.SessionID()
	var pending map[string]*trackedTool
	for id, tr := range b.pendingCommands {
		if pending == nil {
			pending = make(map[string]*trackedTool)
		}
		pending[id] = tr
	}
	if len(pending) == 0 {
		return
	}
	tail := agystore.ReadToolOutputTail(b.agyDir, sid)
	b.applyDiscoveredCommandsLocked(sid, pending, tail, false)
}
