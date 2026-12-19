package agybridge

import (
	"cmp"
	"encoding/json"
	"path/filepath"
	"strings"

	"github.com/dzshzx/Zeta/helper/agystore"
	"github.com/dzshzx/Zeta/helper/internal/fsutil"
)

func isBackgroundableTaskTool(name string) bool {
	return name == "run_command" || name == "run_workflow"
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
	ev := map[string]any{
		"type":        "system",
		"subtype":     "task_started",
		"task_id":     task.id,
		"tool_use_id": toolUseID,
		"task_type":   activeTaskType(task),
	}
	if isBackgrounded {
		ev["is_backgrounded"] = true
	}
	if task.description != "" {
		ev["description"] = task.description
	}
	if task.agentType != "" {
		ev["subagent_type"] = task.agentType
	}
	b.Emit(ev)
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
		if st, done := parseManageTaskStatus(resText, t.isWorkflow); done {
			b.finishActiveTask(taskID, st, "")
		}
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

// ACP 有时只在进程结束时发送 run_command/run_workflow 的终态，转后台的回执先写在会话记录中。
func (b *bridge) pendingCommands(yield func(string, *trackedTool) bool) {
	if b.curStream == nil || b.agyDir == "" {
		return
	}
	for id, tr := range b.curStream.tools {
		if isBackgroundableTaskTool(tr.name) && !tr.done && tr.backgroundID == "" && len(tr.rawInput) > 0 {
			if !yield(id, tr) {
				return
			}
		}
	}
}

func (b *bridge) discoverBackgroundCommands() {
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
	if tail == nil {
		return
	}
	b.RunOnLoop(func() {
		if b.SessionID() != sid || b.curStream == nil {
			return
		}
		for id, tr := range pending {
			if b.curStream.tools[id] != tr || tr.done || tr.backgroundID != "" {
				continue
			}
			s := &b.swarmOutputs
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
	})
}
