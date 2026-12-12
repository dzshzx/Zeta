package bridgekit

import (
	"cmp"
	"encoding/json"
	"slices"
	"strings"
)

// InboundBlock 是从入站 stream-json user 消息解析出的标准图文块。
type InboundBlock struct {
	Kind      string // "text" | "image"
	Text      string
	MediaType string
	Data      string
}

// ParseInboundUserContent 解析入站 user.message.content（兼容纯字符串与 text/image 块数组），
// 返回标准化块切片与拼接后的纯文本。
func ParseInboundUserContent(raw json.RawMessage) ([]InboundBlock, string) {
	var plain string
	if json.Unmarshal(raw, &plain) == nil {
		return []InboundBlock{{Kind: "text", Text: plain}}, plain
	}
	var list []struct {
		Type   string `json:"type"`
		Text   string `json:"text"`
		Source struct {
			MediaType string `json:"media_type"`
			Data      string `json:"data"`
		} `json:"source"`
	}
	_ = json.Unmarshal(raw, &list)
	var out []InboundBlock
	var texts []string
	for _, blk := range list {
		switch blk.Type {
		case "text":
			out = append(out, InboundBlock{Kind: "text", Text: blk.Text})
			texts = append(texts, blk.Text)
		case "image":
			if blk.Source.Data != "" {
				out = append(out, InboundBlock{
					Kind:      "image",
					MediaType: cmp.Or(blk.Source.MediaType, "image/png"),
					Data:      blk.Source.Data,
				})
			}
		}
	}
	return out, strings.Join(texts, "\n")
}

// QueueEntry 由排队中的入站提示类型实现（通过内嵌 PromptMeta 自动满足）。
type QueueEntry interface {
	PromptUUID() string
	IsClear() bool
}

// PromptMeta 保存入站排队项共用的标识、清空标记与配置屏障通道。
type PromptMeta struct {
	UUID   string
	Clear  bool
	WaitCh <-chan struct{}
}

// PromptUUID 返回排队项的 command_uuid。
func (m PromptMeta) PromptUUID() string { return m.UUID }

// IsClear 报告排队项是否为 /clear。
func (m PromptMeta) IsClear() bool { return m.Clear }

// PromptQueue 管理等待执行的入站用户消息队列，统一实现排队、按 uuid 撤回与 /clear 清空撤回。
// 调用方须在事件循环上串行访问。
type PromptQueue[T QueueEntry] struct {
	items []T
}

// Push 把一条提示加入队尾。
func (q *PromptQueue[T]) Push(item T) {
	q.items = append(q.items, item)
}

// PushFront 把一条提示插回队首（用于插话失败后保持原始顺序）。
func (q *PromptQueue[T]) PushFront(item T) {
	q.items = slices.Insert(q.items, 0, item)
}

// Pop 取出队首提示；队列为空时 ok 为 false。
func (q *PromptQueue[T]) Pop() (T, bool) {
	if len(q.items) == 0 {
		var zero T
		return zero, false
	}
	item := q.items[0]
	q.items = q.items[1:]
	return item, true
}

// Len 返回当前排队长度。
func (q *PromptQueue[T]) Len() int {
	return len(q.items)
}

// HasClear 报告队列中是否排有 /clear。
func (q *PromptQueue[T]) HasClear() bool {
	for _, item := range q.items {
		if item.IsClear() {
			return true
		}
	}
	return false
}

// Cancel 按 uuid 撤回一条排队中的消息，命中时通过 emit 发出 command_lifecycle/cancelled 并返回 true。
func (q *PromptQueue[T]) Cancel(uuid string, emit func(any)) bool {
	if uuid == "" {
		return false
	}
	idx := slices.IndexFunc(q.items, func(item T) bool { return item.PromptUUID() == uuid })
	if idx < 0 {
		return false
	}
	q.items = slices.Delete(q.items, idx, idx+1)
	if emit != nil {
		emit(map[string]any{"type": "command_lifecycle", "command_uuid": uuid, "state": "cancelled"})
	}
	return true
}

// ReplaceWithClear 清空原队列中尚未开始的消息（对所有非 clear 且带 uuid 的项发出 cancelled），
// 然后只保留 clearItem。
func (q *PromptQueue[T]) ReplaceWithClear(clearItem T, emit func(any)) {
	dropped := q.items
	q.items = []T{clearItem}
	if emit == nil {
		return
	}
	for _, item := range dropped {
		if !item.IsClear() && item.PromptUUID() != "" {
			emit(map[string]any{"type": "command_lifecycle", "command_uuid": item.PromptUUID(), "state": "cancelled"})
		}
	}
}

// CancelAll 清空全部尚未开始的排队消息，并对所有带 uuid 的项逐条发出 command_lifecycle/cancelled。
func (q *PromptQueue[T]) CancelAll(emit func(any)) {
	dropped := q.items
	q.items = nil
	if emit == nil {
		return
	}
	for _, item := range dropped {
		if id := item.PromptUUID(); id != "" {
			emit(map[string]any{"type": "command_lifecycle", "command_uuid": id, "state": "cancelled"})
		}
	}
}

// RegisteredPrompt 是挂在 PromptRegistry 中的一条待确认请求。
type RegisteredPrompt[T any] struct {
	ReqID    string
	WireLine json.RawMessage
	Data     T
}

// PromptRegistry 管理挂起的权限/提问/表单确认请求（请求 ID 由调用方从 [IDSource] 取）：发出并缓存 control_request 原始行、
// 按 ID 消费、条件撤回与生成 pending_permission_requests 快照。调用方须在事件循环上串行访问。
type PromptRegistry[T any] struct {
	items []RegisteredPrompt[T]
}

// Pending 返回当前请求的浅副本，供按原顺序更新或撤回。
func (r *PromptRegistry[T]) Pending() []RegisteredPrompt[T] { return slices.Clone(r.items) }

// Register 登记或原位更新同号请求，同时更新重连快照。
func (r *PromptRegistry[T]) Register(reqID string, reqBody map[string]any, data T, emitRaw func([]byte)) {
	wireMap := map[string]any{"type": "control_request", "request_id": reqID, "request": reqBody}
	wireBytes, _ := json.Marshal(wireMap)
	p := RegisteredPrompt[T]{
		ReqID:    reqID,
		WireLine: wireBytes,
		Data:     data,
	}
	if i := slices.IndexFunc(r.items, func(old RegisteredPrompt[T]) bool { return old.ReqID == reqID }); i >= 0 {
		r.items[i] = p
	} else {
		r.items = append(r.items, p)
	}
	if emitRaw != nil {
		emitRaw(wireBytes)
	}
}

// Take 按 reqID 查找并移除对应待确认请求。
func (r *PromptRegistry[T]) Take(reqID string) (RegisteredPrompt[T], bool) {
	idx := slices.IndexFunc(r.items, func(p RegisteredPrompt[T]) bool { return p.ReqID == reqID })
	if idx < 0 {
		var zero RegisteredPrompt[T]
		return zero, false
	}
	p := r.items[idx]
	r.items = slices.Delete(r.items, idx, idx+1)
	return p, true
}

// TakeWhere 移除并返回所有满足 pred 的待确认请求（保持登记顺序）。
func (r *PromptRegistry[T]) TakeWhere(pred func(T) bool) []RegisteredPrompt[T] {
	var kept, removed []RegisteredPrompt[T]
	for _, p := range r.items {
		if pred(p.Data) {
			removed = append(removed, p)
		} else {
			kept = append(kept, p)
		}
	}
	r.items = kept
	return removed
}

// DrainAll 移除并返回全部待确认请求。
func (r *PromptRegistry[T]) DrainAll() []RegisteredPrompt[T] {
	if len(r.items) == 0 {
		return nil
	}
	all := r.items
	r.items = nil
	return all
}

// Any 报告是否存在满足 pred 的待确认请求。
func (r *PromptRegistry[T]) Any(pred func(T) bool) bool {
	for _, p := range r.items {
		if pred(p.Data) {
			return true
		}
	}
	return false
}

// Snapshot 返回全部挂起确认的原始 control_request 帧快照（无挂起项时返回非 nil 空切片）。
func (r *PromptRegistry[T]) Snapshot() []json.RawMessage {
	out := make([]json.RawMessage, 0, len(r.items))
	for _, p := range r.items {
		if len(p.WireLine) > 0 {
			out = append(out, p.WireLine)
		}
	}
	return out
}

// ParseUpdatedPermissions 解析 can_use_tool 应答中的 updatedPermissions：
// 返回附带切换的权限模式（setMode）及是否含会话级永久放行规则。
func ParseUpdatedPermissions(raws []json.RawMessage) (setMode string, hasAllowAlways bool) {
	for _, r := range raws {
		var item struct {
			Type string `json:"type"`
			Mode string `json:"mode"`
		}
		if json.Unmarshal(r, &item) != nil {
			continue
		}
		if item.Type == "setMode" && item.Mode != "" {
			setMode = item.Mode
		} else if item.Type != "" {
			hasAllowAlways = true
		}
	}
	return setMode, hasAllowAlways
}
