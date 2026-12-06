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
// 实时的在 helper/conv 的 observeTask，读历史的在 helper 的 historyReader；两边补的事件都出自 ForkedCommandCall 与 ForkedCommandResult。

// forkedCommandPrefix 是补出来的调用的 id 的开头，后面接子代理 id：同一个会话里同一个命令跑几次也不重。
// 这个 id 用于定位子代理记录，不和 Claude Code 自己挂子代理消息用的 forked-command-<命令名> 同一个开头。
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

// ForkedCommandCall 是补出来的调用（交给 ApplyAssistant 或写进历史事件）。
func ForkedCommandCall(agent, name string) Message {
	id := ForkedCommandID(agent)
	input, _ := json.Marshal(struct {
		Skill string `json:"skill"`
	}{Skill: name})
	return Message{
		ID: id,
		Content: Content{
			Blocks: []Block{{
				Type:  "tool_use",
				ID:    id,
				Name:  "Skill",
				Input: input,
			}},
		},
	}
}

// ForkedCommandResult 是补出来的结果和它带的子代理 id（交给 ApplyUser 或写进历史事件）。
func ForkedCommandResult(agent string, failed bool) (Message, UserOptions) {
	id := ForkedCommandID(agent)
	return Message{
		Content: Content{
			Blocks: []Block{{
				Type:      "tool_result",
				ToolUseID: id,
				IsError:   failed,
			}},
		},
	}, UserOptions{Result: &ToolUseResult{AgentID: agent}}
}
