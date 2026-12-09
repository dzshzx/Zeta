package agybridge

import (
	"cmp"
	"encoding/json"
	"strings"

	"github.com/dzshzx/Zeta/helper/agystore"
)

func decodeRawToolArgs(raw json.RawMessage) map[string]any {
	if len(raw) == 0 {
		return nil
	}
	var in map[string]any
	if json.Unmarshal(raw, &in) != nil {
		return nil
	}
	return agystore.DecodeToolArgs(in)
}

func runCommandDescription(raw json.RawMessage) string {
	decoded := decodeRawToolArgs(raw)
	if decoded == nil {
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

// registerActiveTask 将任务写入 activeTasks 并统一推送 background_tasks_changed 与 task_started 事件。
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

// settleBackgroundCommand 在 run_command 超时转入异步后台时登记为 local_bash 后台任务，
// 推送 task_started 与 background_tasks_changed 并拉起异步轮询盯住其结束通知。
func (b *bridge) settleBackgroundCommand(callID string, tr *trackedTool, resText string) {
	if tr.failed {
		return
	}
	taskID := agystore.ParseBgCommandID(resText)
	if taskID == "" {
		return
	}
	if _, exists := b.activeTasks[taskID]; exists {
		return
	}
	b.registerActiveTask(&bgTask{
		id:          taskID,
		taskType:    "local_bash",
		description: runCommandDescription(tr.rawInput),
		async:       true,
	}, callID, true)
	b.ensureAsyncWatch()
}

// applyManageTaskUpdate 在 manage_task(kill / status) 完成后同步收尾对应的 local_bash 后台任务。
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
		b.finishActiveTask(taskID, "stopped", "")
	case "status":
		if st, done := parseManageTaskStatus(resText); done {
			b.finishActiveTask(taskID, st, "")
		}
	}
}

func parseManageTaskStatus(out string) (string, bool) {
	for _, line := range strings.Split(out, "\n") {
		rest, ok := strings.CutPrefix(strings.TrimSpace(line), "Status:")
		if !ok {
			continue
		}
		switch strings.ToUpper(strings.TrimSpace(rest)) {
		case "DONE", "COMPLETED":
			return agystore.BgCommandExitStatus(out), true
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
