package coreapi

import (
	"context"

	"github.com/dzshzx/Zeta/helper/sessionproto"
)

// conv.agent_tree 与 conv.agent_tree_message 的方法名及推送事件名。
const (
	MethodConvAgentTree        = "conv.agent_tree"
	MethodConvAgentTreeMessage = "conv.agent_tree_message"
	EventConvAgentTree         = "conv.agent_tree"
)

// 多代理执行树协议类型与 helper/sessionproto 共用。
type (
	AgentFailure            = sessionproto.AgentFailure
	AgentTreeAlert          = sessionproto.AgentTreeAlert
	AgentTreeNode           = sessionproto.AgentTreeNode
	AgentTreeMessage        = sessionproto.AgentTreeMessage
	AgentTreeRootSummary    = sessionproto.AgentTreeRootSummary
	AgentTreeState          = sessionproto.AgentTreeState
	WorkflowRunSummary      = sessionproto.WorkflowRunSummary
	Workflow                = sessionproto.Workflow
	WorkflowPhase           = sessionproto.WorkflowPhase
	AgentTreePush           = sessionproto.AgentTreePush
	AgentTreeMessageContent = sessionproto.AgentTreeMessageContent
)

// WatchAgentTree 开始（watch 为真）或停止给这个客户端推多代理执行树实时状态（conv.agent_tree）。
func (v Conv) WatchAgentTree(ctx context.Context, watch bool) error {
	return call(ctx, v.c, "conv.agent_tree", v.p(params{"watch": watch}))
}

// ConvAgentTreeMessage 按对话 key 免持对话读取执行树内指定节点的一条消息全文（conv.agent_tree_message）。
func (cl *Client) ConvAgentTreeMessage(ctx context.Context, convKey, nodeID, messageID string) (AgentTreeMessageContent, error) {
	return get[AgentTreeMessageContent](ctx, cl.c, "conv.agent_tree_message", params{
		"key":        convKey,
		"node_id":    nodeID,
		"message_id": messageID,
	})
}
