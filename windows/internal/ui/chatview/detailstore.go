package chatview

import (
	"sync"

	"github.com/dzshzx/Zeta/hub/chat/items"
)

const defaultToolDetailStoreBudget = 16 << 20 // 16 MiB

// ToolDetailKey 唯一标识跨对话缓存中一条已结束步骤的展开详情。
// Full 隔离 L2 预览（false）与 L3 全量检视（true），避免截断内容与完整内容互相污染。
type ToolDetailKey struct {
	Scope          string
	StepID         string
	Locale         string
	ResultInDetail bool
	WantDiff       bool
	DetailVer      string
	Full           bool
}

// ToolDetailValue 是 ToolDetailStore 中缓存的不可变工具详情副本。
// Degraded 表示该次返回来自降级路径，仅在本次展示使用，不写入持久化缓存。
type ToolDetailValue struct {
	Text             string
	Head             string
	Result           string
	FileActivityView *items.FileActivityView
	Diff             *items.Diff
	Truncated        bool
	TotalLines       int
	TotalBytes       int
	Degraded         bool
}

func (v ToolDetailValue) clone() ToolDetailValue {
	v.Diff = v.Diff.Clone()
	v.FileActivityView = v.FileActivityView.Clone()
	return v
}

// ToolDetailStore 是按字节预算淘汰的跨会话已结束工具详情 LRU 缓存。
type ToolDetailStore struct {
	mu    sync.Mutex
	cache byteLRU[ToolDetailKey, ToolDetailValue]
}

// NewToolDetailStore 创建按字节预算淘汰的工具详情缓存；budgetBytes <= 0 时使用默认 16 MiB。
func NewToolDetailStore(budgetBytes int64) *ToolDetailStore {
	if budgetBytes <= 0 {
		budgetBytes = defaultToolDetailStoreBudget
	}
	return &ToolDetailStore{
		cache: newByteLRU[ToolDetailKey, ToolDetailValue](0, budgetBytes),
	}
}

// BudgetBytes 返回缓存字节预算。
func (s *ToolDetailStore) BudgetBytes() int64 {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.cache.MaxBytes()
}

// UsedBytes 返回当前已缓存工具详情估算字节数。
func (s *ToolDetailStore) UsedBytes() int64 {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.cache.UsedBytes()
}

// Len 返回当前缓存中的条目数。
func (s *ToolDetailStore) Len() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.cache.Len()
}

// Get 查找已缓存的工具详情；命中时提升至 MRU 头部并返回不可变副本。
func (s *ToolDetailStore) Get(key ToolDetailKey) (ToolDetailValue, bool) {
	if s == nil || key.Scope == "" || key.StepID == "" {
		return ToolDetailValue{}, false
	}
	s.mu.Lock()
	v, ok := s.cache.Get(key)
	s.mu.Unlock()
	if !ok {
		return ToolDetailValue{}, false
	}
	return v.clone(), true
}

// Put 将已结束步骤的工具详情写入缓存；单条超出全部预算时跳过而不清空已有缓存。
func (s *ToolDetailStore) Put(key ToolDetailKey, text string, diff *items.Diff) bool {
	return s.PutDetail(key, ToolDetailValue{Text: text, Diff: diff})
}

// PutDetail 将包含完整元信息（含 Head、截断状态与行数字节数）的工具详情写入缓存；
// L2（Full=false）与 L3（Full=true）按字节估算共占 16 MiB 预算并独立按键隔离。
func (s *ToolDetailStore) PutDetail(key ToolDetailKey, val ToolDetailValue) bool {
	if s == nil || key.Scope == "" || key.StepID == "" || val.Degraded {
		return false
	}
	size := estimateToolDetailBytes(val)
	if size > s.cache.MaxBytes() {
		s.mu.Lock()
		s.cache.Delete(key)
		s.mu.Unlock()
		return false
	}
	stored := val.clone()
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.cache.Put(key, stored, size)
}

func estimateToolDetailBytes(val ToolDetailValue) int64 {
	total := int64(128) + int64(len(val.Text)) + int64(len(val.Head)) + int64(len(val.Result)) +
		int64(val.Diff.EstimateBytes()) + int64(val.FileActivityView.EstimateBytes())
	return max(total, 1)
}
