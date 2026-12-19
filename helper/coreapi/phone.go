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
	DeviceID     string            `json:"device_id,omitempty"`
	Device       string            `json:"device,omitempty"`
	Tools        []json.RawMessage `json:"tools"`
	Instructions string            `json:"instructions"`
	Registered   bool              `json:"registered"`
}

// PhoneCallParams 是独立 MCP 入口向核心发起的手机工具调用（phone.call）。
type PhoneCallParams struct {
	Host      string
	ClientKey string
	DeviceID  string
	Message   json.RawMessage
}

// PhoneCallResult 是手机提供端返回给独立 MCP 入口的原始 JSON-RPC 应答（phone.call）。
type PhoneCallResult struct {
	Response json.RawMessage `json:"response"`
}

// PhoneNotificationItem 是手机端同步到主机的单条完整通知记录（phone.sync_notifications）。
type PhoneNotificationItem struct {
	Seq      int64  `json:"seq"`
	DedupKey string `json:"dedup_key"`
	SbnKey   string `json:"sbn_key"`
	Pkg      string `json:"pkg"`
	PostTime int64  `json:"post_time"`
	Title    string `json:"title"`
	Body     string `json:"body"`
	Ongoing  bool   `json:"ongoing"`
	Category string `json:"category"`
}

// PhoneSyncNotificationsParams 是 phone.sync_notifications 的请求参数。
type PhoneSyncNotificationsParams struct {
	DeviceID  string                  `json:"device_id,omitempty"`
	Device    string                  `json:"device,omitempty"`
	ArchiveID string                  `json:"archive_id,omitempty"`
	Items     []PhoneNotificationItem `json:"items"`
}

// PhoneSyncNotificationsResult 是 phone.sync_notifications 的应答。
type PhoneSyncNotificationsResult struct {
	AckedMaxSeq int64 `json:"acked_max_seq"`
	Accepted    int   `json:"accepted"`
	Deduped     int   `json:"deduped"`
}

// PhoneRegister 将当前连接按 device_id 注册为手机提供端，并原子刷新按设备分槽与兼容指针的工具清单缓存。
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
	if p.DeviceID != "" {
		args["device_id"] = p.DeviceID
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

// PhoneSyncNotifications 将手机端一批完整通知同步到主机核心本地存储（phone.sync_notifications）。
func (cl *Client) PhoneSyncNotifications(ctx context.Context, p PhoneSyncNotificationsParams) (PhoneSyncNotificationsResult, error) {
	items := p.Items
	if items == nil {
		items = []PhoneNotificationItem{}
	}
	args := params{"items": items}
	if p.DeviceID != "" {
		args["device_id"] = p.DeviceID
	}
	if p.Device != "" {
		args["device"] = p.Device
	}
	if p.ArchiveID != "" {
		args["archive_id"] = p.ArchiveID
	}
	return get[PhoneSyncNotificationsResult](ctx, cl.c, "phone.sync_notifications", args)
}
