package hub

import (
	"context"
	"time"

	"github.com/dzshzx/Zeta/helper/coreapi"
	"github.com/dzshzx/Zeta/hub/chat"
	"github.com/dzshzx/Zeta/hub/locales"
)

const agentTreeMessageTimeout = 15 * time.Second

// AgentTreeMessageCaller 是按需从设备核心拉取单条执行树消息全文（conv.agent_tree_message）的调用函数。
// 须在 Hub 主线程构造（绑定 bulkCall 连接与 conv），之后可在后台 goroutine 并发安全调用。
type AgentTreeMessageCaller func(ctx context.Context, nodeID, messageID string) (coreapi.AgentTreeMessageContent, error)

// AgentTreeMessageCaller 返回对会话 conv 调用 conv.agent_tree_message 的线程安全函数；conv 为空时返回 nil。
func (h *Hub) AgentTreeMessageCaller(backend string, conv *chat.Conversation) AgentTreeMessageCaller {
	if conv == nil {
		return nil
	}
	core := h.bulkCall(backend)
	return func(ctx context.Context, nodeID, messageID string) (coreapi.AgentTreeMessageContent, error) {
		key := conv.Key()
		if key == "" {
			return coreapi.AgentTreeMessageContent{}, locales.Err(locales.MobileChatNotOpen)
		}
		return core.ConvAgentTreeMessage(ctx, key, nodeID, messageID)
	}
}

// AgentTreeMessageLoader 返回在后台按节点 ID 与消息 ID 拉取消息全文的函数（供桌面端看板使用）。
func (h *Hub) AgentTreeMessageLoader(backend string, conv *chat.Conversation) func(nodeID, messageID string) (coreapi.AgentTreeMessageContent, error) {
	caller := h.AgentTreeMessageCaller(backend, conv)
	if caller == nil {
		return nil
	}
	return func(nodeID, messageID string) (coreapi.AgentTreeMessageContent, error) {
		ctx, cancel := context.WithTimeout(context.Background(), agentTreeMessageTimeout)
		defer cancel()
		return caller(ctx, nodeID, messageID)
	}
}
