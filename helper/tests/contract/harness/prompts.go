package harness

import "maps"

// RejectWithFeedback 是 TUI 拒绝并写了理由时交给模型的话，后面接用户写的（helper/prompt 的 rejectWithFeedback）。
const RejectWithFeedback = "The user doesn't want to proceed with this tool use. The tool use was rejected (eg. if it was a file edit, the new_string was NOT written to the file). To tell you how to proceed, the user said:\n"

// InitializeWithPerTaskStop 是声明后台任务页有逐个停止按钮的 initialize 请求。
func InitializeWithPerTaskStop() map[string]any {
	return map[string]any{
		"subtype":               "initialize",
		"perTaskStopAffordance": true,
	}
}

// CodeRewindEnv 是打开文件快照的环境变量（-p 模式默认不留快照）。
func CodeRewindEnv() map[string]string {
	return map[string]string{"CLAUDE_CODE_ENABLE_SDK_FILE_CHECKPOINTING": "1"}
}

// Asked 是一个 can_use_tool 请求里测试要看的字段。
type Asked struct {
	RequestID     string
	Request       map[string]any
	ToolName      string
	Input         map[string]any
	Suggestions   []any
	AgentID       string
	ToolUseID     string
	IsPlan        bool
	AsksQuestions bool
}

// AskedOf 读取一行 control_request：是 can_use_tool 时返回它，否则返回 nil。
func AskedOf(event map[string]any) *Asked {
	if Str(event, "type") != "control_request" {
		return nil
	}
	req := Obj(event, "request")
	if req == nil || Str(req, "subtype") != "can_use_tool" {
		return nil
	}
	id := Str(event, "request_id")
	if id == "" {
		return nil
	}
	input := Obj(req, "input")
	if input == nil {
		input = map[string]any{}
	}
	toolName := Str(req, "tool_name")
	return &Asked{
		RequestID:     id,
		Request:       req,
		ToolName:      toolName,
		Input:         input,
		Suggestions:   Arr(req, "permission_suggestions"),
		AgentID:       Str(req, "agent_id"),
		ToolUseID:     Str(req, "tool_use_id"),
		IsPlan:        toolName == "ExitPlanMode",
		AsksQuestions: toolName == "AskUserQuestion",
	}
}

// ElicitationOf 读取一行 control_request：是 elicitation 时返回其 request，否则返回 nil。
func ElicitationOf(event map[string]any) map[string]any {
	if Str(event, "type") != "control_request" {
		return nil
	}
	req := Obj(event, "request")
	if req == nil || Str(req, "subtype") != "elicitation" {
		return nil
	}
	return req
}

// Allow 构造允许一次的应答。
func Allow(asked *Asked) map[string]any {
	return map[string]any{
		"behavior":     "allow",
		"updatedInput": asked.Input,
	}
}

// AllowAlways 构造允许并按建议以后不再问的应答。
func AllowAlways(asked *Asked) map[string]any {
	out := Allow(asked)
	out["updatedPermissions"] = asked.Suggestions
	return out
}

// Deny 构造拒绝应答：无理由时带 interrupt，有理由时拼上 RejectWithFeedback。
func Deny(feedback string) map[string]any {
	if feedback == "" {
		return map[string]any{
			"behavior":  "deny",
			"message":   "User rejected tool use",
			"interrupt": true,
		}
	}
	return map[string]any{
		"behavior": "deny",
		"message":  RejectWithFeedback + feedback,
	}
}

// ApprovePlan 构造批准计划并切换模式的应答。
func ApprovePlan(asked *Asked, mode string) map[string]any {
	return map[string]any{
		"behavior":     "allow",
		"updatedInput": asked.Input,
		"updatedPermissions": []any{
			map[string]any{
				"type":        "setMode",
				"mode":        mode,
				"destination": "session",
			},
		},
	}
}

// AnswerQuestion 构造 AskUserQuestion 单选题的应答（含选项预览与备注）。
func AnswerQuestion(asked *Asked, question, answer, note string) map[string]any {
	var preview string
	if qs := Arr(asked.Input, "questions"); len(qs) > 0 {
		if q0, ok := qs[0].(map[string]any); ok {
			for _, raw := range Arr(q0, "options") {
				if opt, ok := raw.(map[string]any); ok && Str(opt, "label") == answer {
					preview = Str(opt, "preview")
					break
				}
			}
		}
	}
	ann := map[string]any{"notes": note}
	if preview != "" {
		ann["preview"] = preview
	}
	updated := maps.Clone(asked.Input)
	updated["answers"] = map[string]any{question: answer}
	updated["annotations"] = map[string]any{question: ann}
	return map[string]any{
		"behavior":     "allow",
		"updatedInput": updated,
	}
}

// ElicitationReply 构造 elicitation 的应答。
func ElicitationReply(action string, content any) map[string]any {
	out := map[string]any{"action": action}
	if content != nil {
		out["content"] = content
	}
	return out
}

// RewindFiles 构造 rewind_files 控制请求。
func RewindFiles(target string, dryRun bool) map[string]any {
	out := map[string]any{
		"subtype":         "rewind_files",
		"user_message_id": target,
	}
	if dryRun {
		out["dry_run"] = true
	}
	return out
}

// RewindFilesChanged 读取 dry_run 应答里会改动的文件列表；不可还原或为空时返回 nil。
func RewindFilesChanged(response map[string]any) []string {
	if Str(response, "subtype") != "success" {
		return nil
	}
	body := Obj(response, "response")
	if canRewind, ok := Bool(body, "canRewind"); !ok || !canRewind {
		return nil
	}
	var files []string
	for _, raw := range Arr(body, "filesChanged") {
		if s, ok := raw.(string); ok {
			files = append(files, s)
		}
	}
	if len(files) == 0 {
		return nil
	}
	return files
}

// RewindFilesDone 判断真实还原是否成功。
func RewindFilesDone(response map[string]any) bool {
	if Str(response, "subtype") != "success" {
		return false
	}
	canRewind, ok := Bool(Obj(response, "response"), "canRewind")
	return ok && canRewind
}
