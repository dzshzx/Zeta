package transcript

import (
	"encoding/json"
	"strings"
)

// 用户直接输入、在子代理里跑的斜杠命令（比如 /code-review）。Claude Code 2.1.333 起这种命令不经 Skill 调用：输出流只报
// system/task_started（task_type 为 local_agent，没有 tool_use_id，task_id 是子代理 id，description 是「/命令名」），
// 子代理的消息带 parent_tool_use_id「forked-command-<命令名>」，结局是 task_notification，结果写进记录时是 local_command。
// 聊天里于是没有那一步，点不进子代理查看页。核心照模型调的、在子代理里跑的技能那样补一个 Skill 调用和带子代理 id 的结果，
// 往下走同一条路（MarkSubagent、结果里的 agentId）。实时的在 helper/conv 的 observeTask，读历史的在 helper 的 historyReader。

// forkedCommandPrefix 是补出来的调用的 id 的开头，后面接子代理 id：同一个会话里同一个命令跑几次也不重。
const forkedCommandPrefix = "forked-command:"

// ForkedCommandID 是子代理 agent 补出来的调用的 id。
func ForkedCommandID(agent string) string { return forkedCommandPrefix + agent }

// IsForkedCommand：id 是补出来的调用。
func IsForkedCommand(id string) bool { return strings.HasPrefix(id, forkedCommandPrefix) }

// ForkedCommandName 是 task_started 的 description（「/命令名」）里的命令名；不是斜杠命令时 ok 为假。
func ForkedCommandName(description string) (name string, ok bool) {
	name, ok = strings.CutPrefix(strings.TrimSpace(description), "/")
	name, _, _ = strings.Cut(name, " ")
	return name, ok && name != ""
}

// ForkedCommandInput 是补出来的 Skill 调用的参数。
func ForkedCommandInput(name string) json.RawMessage {
	input, _ := json.Marshal(map[string]string{"skill": name})
	return input
}

// ForkedCommandCall 是补出来的 Skill 调用（一条 assistant 消息）。
func ForkedCommandCall(id, name string) Message {
	return Message{ID: id, Content: Content{Blocks: []Block{{Type: "tool_use", ID: id, Name: "Skill", Input: ForkedCommandInput(name)}}}}
}

// ForkedCommandResult 是补出来的调用的结果（一条 user 消息），交给 ApplyUser 时 Result 带上子代理 id。
func ForkedCommandResult(id string, failed bool) Message {
	return Message{Content: Content{Blocks: []Block{{Type: "tool_result", ToolUseID: id, IsError: failed}}}}
}
