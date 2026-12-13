package chatview

import (
	"container/list"
	"slices"
	"sync"

	"github.com/dzshzx/Zeta/hub/chat/items"
)

const defaultToolDetailStoreBudget = 16 << 20 // 16 MiB

// ToolDetailKey 唯一标识跨对话缓存中一条已结束步骤的展开详情。
type ToolDetailKey struct {
	Scope          string
	StepID         string
	Locale         string
	ResultInDetail bool
	WantDiff       bool
	DetailVer      string
}

// ToolDetailValue 是 ToolDetailStore 中缓存的不可变工具详情副本。
type ToolDetailValue struct {
	Text string
	Diff *items.Diff
}

type toolDetailStoreItem struct {
	key   ToolDetailKey
	val   ToolDetailValue
	bytes int64
}

// ToolDetailStore 是按字节预算淘汰的跨会话已结束工具详情 LRU 缓存。
type ToolDetailStore struct {
	mu      sync.Mutex
	budget  int64
	used    int64
	entries map[ToolDetailKey]*list.Element
	order   *list.List // Front=MRU, Back=LRU
}

// NewToolDetailStore 创建按字节预算淘汰的工具详情缓存；budgetBytes <= 0 时使用默认 16 MiB。
func NewToolDetailStore(budgetBytes int64) *ToolDetailStore {
	if budgetBytes <= 0 {
		budgetBytes = defaultToolDetailStoreBudget
	}
	return &ToolDetailStore{
		budget:  budgetBytes,
		entries: map[ToolDetailKey]*list.Element{},
		order:   list.New(),
	}
}

// BudgetBytes 返回缓存字节预算。
func (s *ToolDetailStore) BudgetBytes() int64 {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.budget
}

// UsedBytes 返回当前已缓存工具详情估算字节数。
func (s *ToolDetailStore) UsedBytes() int64 {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.used
}

// Len 返回当前缓存中的条目数。
func (s *ToolDetailStore) Len() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.order.Len()
}

// Get 查找已缓存的工具详情；命中时提升至 MRU 头部并返回不可变副本。
func (s *ToolDetailStore) Get(key ToolDetailKey) (ToolDetailValue, bool) {
	if s == nil || key.Scope == "" || key.StepID == "" {
		return ToolDetailValue{}, false
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	el, ok := s.entries[key]
	if !ok {
		return ToolDetailValue{}, false
	}
	s.order.MoveToFront(el)
	v := el.Value.(*toolDetailStoreItem).val
	return ToolDetailValue{
		Text: v.Text,
		Diff: cloneToolDiff(v.Diff),
	}, true
}

// Put 将已结束步骤的工具详情写入缓存；单条超出全部预算时跳过而不清空已有缓存。
func (s *ToolDetailStore) Put(key ToolDetailKey, text string, diff *items.Diff) bool {
	if s == nil || key.Scope == "" || key.StepID == "" {
		return false
	}
	cloned := cloneToolDiff(diff)
	size := estimateToolDetailBytes(text, cloned)

	s.mu.Lock()
	defer s.mu.Unlock()
	if size > s.budget {
		if old, ok := s.entries[key]; ok {
			s.removeLocked(old)
		}
		return false
	}
	val := ToolDetailValue{Text: text, Diff: cloned}
	if el, ok := s.entries[key]; ok {
		it := el.Value.(*toolDetailStoreItem)
		s.used -= it.bytes
		it.val = val
		it.bytes = size
		s.used += size
		s.order.MoveToFront(el)
	} else {
		it := &toolDetailStoreItem{key: key, val: val, bytes: size}
		el := s.order.PushFront(it)
		s.entries[key] = el
		s.used += size
	}
	for s.used > s.budget && s.order.Len() > 0 {
		s.removeLocked(s.order.Back())
	}
	return true
}

func (s *ToolDetailStore) removeLocked(el *list.Element) {
	it := el.Value.(*toolDetailStoreItem)
	s.used -= it.bytes
	if s.used < 0 {
		s.used = 0
	}
	delete(s.entries, it.key)
	s.order.Remove(el)
}

func cloneToolDiff(d *items.Diff) *items.Diff {
	if d == nil {
		return nil
	}
	cp := *d
	if len(d.Hunks) > 0 {
		hunks := make([]items.Hunk, len(d.Hunks))
		for i, hk := range d.Hunks {
			hk.Lines = slices.Clone(hk.Lines)
			hunks[i] = hk
		}
		cp.Hunks = hunks
	}
	return &cp
}

func estimateToolDetailBytes(text string, diff *items.Diff) int64 {
	total := int64(128) + int64(len(text))
	if diff != nil {
		total += int64(len(diff.Path)) + 64
		for _, hk := range diff.Hunks {
			for _, ln := range hk.Lines {
				total += int64(len(ln.Text)) + 32
			}
		}
	}
	return max(total, 1)
}
