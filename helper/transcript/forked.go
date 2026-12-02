package transcript

import (
	"encoding/json"
	"strings"
)

// 用户直接输入、在子代理里跑的斜杠命令（比如 /code-review）。Claude Code 2.1.333 起这种命令不经 Skill 调用：输出流只报
// system/task_started（task_type 为 local_agent，没有 tool_use_id，task_id 是子代理 id，description 是「/命令名」），
// 子代理的消息带 parent_tool_use_id「forked-command-<命令名>」（ForkedCommandParent），结局是 task_notification，
// 结果写进记录时是 local_command。聊天里于是没有那一步，点不进子代理查看页。核心照模型调的、在子代理里跑的技能那样补一个
// Skill 调用和带子代理 id 的结果，往下走同一条路（MarkSubagent、结果里的 agentId）。
// 实时的在 helper/conv 的 observeTask，读历史的在 helper 的 historyReader；两边补的事件都出自 ForkedCommandEvents。

// forkedCommandPrefix 是补出来的调用的 id 的开头，后面接子代理 id：同一个会话里同一个命令跑几次也不重。
// 这个 id 会作为参数交给 zeta-helper 读子代理记录，只能用字母、数字、_、-（helper 的 subagentArgPattern）；
// 也不和 Claude Code 自己挂子代理消息用的 forked-command-<命令名> 同一个开头。
const forkedCommandPrefix = "zeta-fork-"

// ForkedCommandID 是子代理 agent 补出来的调用的 id。
func ForkedCommandID(agent string) string { return forkedCommandPrefix + agent }

// IsForkedCommand：id 是补出来的调用。
func IsForkedCommand(id string) bool { return strings.HasPrefix(id, forkedCommandPrefix) }

// ForkedCommandParent 是 Claude Code 给命令 name 的子代理消息挂的 parent_tool_use_id。
func ForkedCommandParent(name string) string { return "forked-command-" + name }

// ForkedCommandName 是 task_started 的 description、用户消息里「/命令名 参数」的命令名；不是斜杠命令时 ok 为假。
func ForkedCommandName(text string) (name string, ok bool) {
	name, ok = strings.CutPrefix(strings.TrimSpace(text), "/")
	name, _, _ = strings.Cut(name, " ")
	return name, ok && name != ""
}

// ForkedCommandEvents 是子代理 agent（命令 name）补出来的调用和结果，形状同输出流与读历史的 assistant、user 事件：
// 读历史直接输出它们，实时的经 ForkedCommandCall、ForkedCommandResult 解成消息。
func ForkedCommandEvents(agent, name string, failed bool) (call, result map[string]any) {
	id := ForkedCommandID(agent)
	call = map[string]any{"type": "assistant", "message": map[string]any{"id": id, "content": []any{
		map[string]any{"type": "tool_use", "id": id, "name": "Skill", "input": map[string]any{"skill": name}}}}}
	result = map[string]any{"type": "user", "message": map[string]any{"content": []any{
		map[string]any{"type": "tool_result", "tool_use_id": id, "content": "", "is_error": failed}}},
		"tool_use_result": map[string]any{"agentId": agent}}
	return call, result
}

// forkedEvent 是 ForkedCommandEvents 的一行解出来要用的部分。
type forkedEvent struct {
	Message       Message        `json:"message"`
	ToolUseResult *ToolUseResult `json:"tool_use_result"`
}

func decodeForked(event map[string]any) forkedEvent {
	var e forkedEvent
	data, _ := json.Marshal(event)
	_ = json.Unmarshal(data, &e)
	return e
}

// ForkedCommandCall 是补出来的调用（交给 ApplyAssistant）。
func ForkedCommandCall(agent, name string) Message {
	call, _ := ForkedCommandEvents(agent, name, false)
	return decodeForked(call).Message
}

// ForkedCommandResult 是补出来的结果和它带的子代理 id（交给 ApplyUser）。
func ForkedCommandResult(agent string, failed bool) (Message, UserOptions) {
	_, result := ForkedCommandEvents(agent, "", failed)
	e := decodeForked(result)
	return e.Message, UserOptions{Result: e.ToolUseResult}
}
