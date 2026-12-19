package coreapi

import (
	"context"
	"encoding/json"
)

// 手机工具中转方法。

// PhoneRegisterParams 是手机提供端向核心登记时的快照（phone.register）。
type PhoneRegisterParams struct {
	Tools        []json.RawMessage
	Instructions string
	Device       string
	DeviceID     string
}

// PhoneToolsResult 是核心当前记着的手机工具清单快照（phone.tools）。
type PhoneToolsResult struct {
	Tools        []json.RawMessage `json:"tools"`
	Instructions string            `json:"instructions"`
	Registered   bool              `json:"registered"`
}

// PhoneCallParams 是独立 MCP 入口向核心发起的手机工具调用（phone.call）。
type PhoneCallParams struct {
	Host      string
	ClientKey string
	Message   json.RawMessage
}

// PhoneCallResult 是手机提供端返回给独立 MCP 入口的原始 JSON-RPC 应答（phone.call）。
type PhoneCallResult struct {
	Response json.RawMessage `json:"response"`
}

// PhoneRegister 将当前连接注册为主机唯一的活跃手机提供端，并原子刷新核心目录下的工具清单缓存。
func (cl *Client) PhoneRegister(ctx context.Context, p PhoneRegisterParams) error {
	tools := p.Tools
	if tools == nil {
		tools = []json.RawMessage{}
	}
	args := params{
		"tools":        tools,
		"instructions": p.Instructions,
	}
	if p.Device != "" {
		args["device"] = p.Device
	}
	if p.DeviceID != "" {
		args["device_id"] = p.DeviceID
	}
	return call(ctx, cl.c, "phone.register", args)
}

// PhoneUnregister 取消当前连接的手机提供端注册，并立即结束该连接上全部在途调用。
func (cl *Client) PhoneUnregister(ctx context.Context) error {
	return call(ctx, cl.c, "phone.unregister", nil)
}

// PhoneTools 读取核心内存或缓存中的手机工具清单与提供端在线状态。
func (cl *Client) PhoneTools(ctx context.Context) (PhoneToolsResult, error) {
	return get[PhoneToolsResult](ctx, cl.c, "phone.tools", nil)
}

// PhoneCall 向当前注册的手机提供端转发一次 MCP tools/call，并等待其经 phone.reply 回复。
func (cl *Client) PhoneCall(ctx context.Context, p PhoneCallParams) (PhoneCallResult, error) {
	args := params{"message": p.Message}
	if p.Host != "" {
		args["host"] = p.Host
	}
	if p.ClientKey != "" {
		args["client_key"] = p.ClientKey
	}
	return get[PhoneCallResult](ctx, cl.c, "phone.call", args)
}

// PhoneReply 是手机提供端对 phone.call 推送的应答。
func (cl *Client) PhoneReply(ctx context.Context, requestID string, response json.RawMessage) error {
	return call(ctx, cl.c, "phone.reply", params{
		"request_id": requestID,
		"response":   response,
	})
}

// PhoneClientClosed 通知手机提供端某个外部独立客户端已退出，便于回收外部胶囊与虚拟屏状态。
func (cl *Client) PhoneClientClosed(ctx context.Context, host, clientKey string) error {
	args := params{"client_key": clientKey}
	if host != "" {
		args["host"] = host
	}
	return call(ctx, cl.c, "phone.client_closed", args)
}
