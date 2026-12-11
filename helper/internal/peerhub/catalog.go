// Package peerhub 实现 zeta-helper core 内的单机跨对话互通路由器（peer.*）：
// 服务独立 stdio MCP 进程 zeta-peers，按 ZETA_HOST 反查发信对话身份，
// 提供可互通对话列表（对已有原生同 CLI 互通的在线对话去重）与异步跨对话投递（含待打开排队、
// 权限对等扣留与防死循环）。
package peerhub

import "encoding/json"

// ServerName 是独立跨对话互通 MCP 服务器的固定名称，同时也是软链接入口名。
const ServerName = "zeta-peers"

// Instructions 告诉模型如何与本机其他对话协作，并明确不重复使用已有的原生同 CLI 通道。
const Instructions = "Use zeta-peers to discover and coordinate with other Zeta-managed conversations on this host across CLIs (Claude Code, Antigravity CLI, Codex CLI) or within CLIs that lack native cross-conversation messaging. " +
	"If you are running inside Claude Code and want to reach another live Claude Code session on this machine, prefer Claude Code's built-in ListAgents and SendMessage tools; use zeta-peers for cross-CLI targets (Antigravity, Codex) or offline Zeta sessions. " +
	"send_to_conversation is asynchronous and returns immediately with status delivered, queued, queued_for_open, held_for_approval, or blocked_elsewhere; do not spin in a tight loop waiting for replies."

// ToolDefinitions 返回 zeta-peers 暴露的两个固定工具（不含读取其他对话记录的工具）。
func ToolDefinitions() []json.RawMessage {
	return []json.RawMessage{
		json.RawMessage(`{
			"name": "list_conversations",
			"description": "List conversations on this host that you can coordinate with via Zeta. Excludes the calling conversation itself. When called from Claude Code, live Claude sessions reachable via Claude's native ListAgents/SendMessage are omitted by default unless include_native_claude is true.",
			"inputSchema": {
				"type": "object",
				"properties": {
					"harness": {"type": "string", "description": "Optional filter by CLI harness: claude, agy, or codex."},
					"include_offline": {"type": "boolean", "description": "Include idle/offline saved conversations whose messages will be queued until opened (default true)."},
					"include_native_claude": {"type": "boolean", "description": "When called from Claude Code, also include live Claude sessions that already have native peer sockets (default false)."},
					"limit": {"type": "integer", "description": "Maximum conversations to return (default 20, max 50)."}
				}
			}
		}`),
		json.RawMessage(`{
			"name": "send_to_conversation",
			"description": "Asynchronously deliver a message to another Zeta conversation on this host (same CLI or cross-CLI). Returns immediately with status: delivered, queued, queued_for_open, held_for_approval, or blocked_elsewhere.",
			"inputSchema": {
				"type": "object",
				"required": ["target_session_id", "message"],
				"properties": {
					"target_session_id": {"type": "string", "description": "Target conversation session ID from list_conversations."},
					"message": {"type": "string", "description": "Message body to send to the target conversation."},
					"busy_mode": {"type": "string", "enum": ["after_turn", "after_step"], "description": "When target is busy, queue after current turn (default after_turn) or after current step (after_step)."}
				}
			}
		}`),
	}
}
