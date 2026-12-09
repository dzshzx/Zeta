package agybridge

import (
	"bufio"
	"cmp"
	"encoding/json"
	"os"
	"strings"

	"github.com/dzshzx/Zeta/helper/agystore"
)

const bgTaskIDPrefix = "Tool is running as a background task with task id:"

// parseBackgroundCommandID 从 run_command 的返回文本中识别转入异步后台的任务编号。
func parseBackgroundCommandID(out string) string {
	for _, line := range strings.Split(out, "\n") {
		line = strings.TrimSpace(line)
		rest, ok := strings.CutPrefix(line, bgTaskIDPrefix)
		if !ok {
			continue
		}
		if fields := strings.Fields(rest); len(fields) > 0 {
			return strings.Trim(fields[0], `"',.`)
		}
	}
	return ""
}

func runCommandDescription(raw json.RawMessage) string {
	if len(raw) == 0 {
		return ""
	}
	var in map[string]any
	if json.Unmarshal(raw, &in) != nil {
		return ""
	}
	decoded := agystore.DecodeToolArgs(in)
	if s, _ := decoded["toolSummary"].(string); strings.TrimSpace(s) != "" {
		return strings.TrimSpace(s)
	}
	if cmd, _ := decoded["CommandLine"].(string); strings.TrimSpace(cmd) != "" {
		first, _, _ := strings.Cut(strings.TrimSpace(cmd), "\n")
		return strings.TrimSpace(first)
	}
	return ""
}

// settleBackgroundCommand 在 run_command 超时转入异步后台时登记为 local_bash 后台任务，
// 推送 task_started 与 background_tasks_changed 并拉起异步轮询盯住其结束通知。
func (b *bridge) settleBackgroundCommand(callID string, tr *trackedTool, resText string) {
	if tr.failed {
		return
	}
	taskID := parseBackgroundCommandID(resText)
	if taskID == "" {
		return
	}
	if b.activeTasks == nil {
		b.activeTasks = map[string]*bgTask{}
	}
	if _, exists := b.activeTasks[taskID]; exists {
		return
	}
	desc := runCommandDescription(tr.rawInput)
	b.activeTasks[taskID] = &bgTask{
		id:          taskID,
		taskType:    "local_bash",
		description: desc,
		async:       true,
	}
	b.emitBackgroundTasksChanged()
	ev := map[string]any{
		"type":            "system",
		"subtype":         "task_started",
		"task_id":         taskID,
		"tool_use_id":     callID,
		"task_type":       "local_bash",
		"is_backgrounded": true,
	}
	if desc != "" {
		ev["description"] = desc
	}
	b.Emit(ev)
	b.ensureAsyncWatch()
}

// applyManageTaskUpdate 在 manage_task(kill / status) 完成后同步收尾对应的 local_bash 后台任务。
func (b *bridge) applyManageTaskUpdate(tr *trackedTool, resText string) {
	if tr.failed || tr.name != "manage_task" || len(b.activeTasks) == 0 || len(tr.rawInput) == 0 {
		return
	}
	var raw map[string]any
	if json.Unmarshal(tr.rawInput, &raw) != nil {
		return
	}
	args := agystore.DecodeToolArgs(raw)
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
		line = strings.TrimSpace(line)
		rest, ok := strings.CutPrefix(line, "Status:")
		if !ok {
			continue
		}
		switch strings.ToUpper(strings.TrimSpace(rest)) {
		case "DONE", "COMPLETED":
			if strings.Contains(out, "Command exited with code ") && !strings.Contains(out, "Command exited with code 0") {
				return "failed", true
			}
			return "completed", true
		case "FAILED", "ERROR":
			return "failed", true
		case "KILLED", "STOPPED", "CANCELLED":
			return "stopped", true
		}
	}
	return "", false
}

type bgCommandOutcome struct {
	done   bool
	status string
}

// inspectParentBgCommands 扫描父会话 transcript.jsonl，检查给定后台命令是否已收到完成或全部停止通知。
func inspectParentBgCommands(agyDir, parent string, ids []string) map[string]bgCommandOutcome {
	out := make(map[string]bgCommandOutcome, len(ids))
	if agyDir == "" || !agystore.IsSessionID(parent) || len(ids) == 0 {
		return out
	}
	want := make(map[string]bool, len(ids))
	for _, id := range ids {
		want[id] = true
	}
	f, err := os.Open(agystore.TranscriptPath(agyDir, parent))
	if err != nil {
		return out
	}
	defer f.Close()

	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 64*1024), 4*1024*1024)
	for sc.Scan() {
		line := sc.Bytes()
		if len(line) == 0 {
			continue
		}
		var rec struct {
			Type    string `json:"type"`
			Content string `json:"content"`
		}
		if json.Unmarshal(line, &rec) != nil || rec.Type != "SYSTEM_MESSAGE" || rec.Content == "" {
			continue
		}
		if strings.Contains(rec.Content, "All your subagents and background tasks have been stopped") {
			for id := range want {
				out[id] = bgCommandOutcome{done: true, status: "stopped"}
			}
			continue
		}
		for id := range want {
			if !strings.Contains(rec.Content, id) || !strings.Contains(rec.Content, "finished with result:") {
				continue
			}
			status := "completed"
			if strings.Contains(rec.Content, "Command exited with code ") && !strings.Contains(rec.Content, "Command exited with code 0") {
				status = "failed"
			}
			out[id] = bgCommandOutcome{done: true, status: status}
		}
	}
	return out
}

func activeTaskType(t *bgTask) string {
	return cmp.Or(t.taskType, "local_agent")
}
