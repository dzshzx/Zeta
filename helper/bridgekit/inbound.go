package bridgekit

import (
	"slices"
)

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
