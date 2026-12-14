package chatview

import (
	"container/list"
	"sync"

	"github.com/egoist/mygo/ui"
)

const defaultImageStoreBudget = 64 << 20 // 64 MiB

type imageStoreItem struct {
	key   string
	entry *imageEntry
	bytes int64
	elem  *list.Element
}

// ImageStore 是按解码后位图像素字节预算淘汰的跨会话 LRU 图片缓存（对齐 Android ImageStore）。
// 进行中的加载项在同一缓存键下共享且不会被 LRU 淘汰；加载失败的项不占缓存预算，切换回来时可重试。
type ImageStore struct {
	mu      sync.Mutex
	budget  int64
	used    int64
	entries map[string]*imageStoreItem
	order   *list.List // Front=MRU, Back=LRU
}

// NewImageStore 创建按字节预算淘汰的跨会话图片缓存；budgetBytes <= 0 时使用默认 64 MiB。
func NewImageStore(budgetBytes int64) *ImageStore {
	if budgetBytes <= 0 {
		budgetBytes = defaultImageStoreBudget
	}
	return &ImageStore{
		budget:  budgetBytes,
		entries: map[string]*imageStoreItem{},
		order:   list.New(),
	}
}

// BudgetBytes 返回当前图片缓存的字节预算。
func (s *ImageStore) BudgetBytes() int64 {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.budget
}

// UsedBytes 返回当前已缓存已完成位图占用的总字节数。
func (s *ImageStore) UsedBytes() int64 {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.used
}

// Len 返回缓存中当前记录的条目数（含已完成与进行中）。
func (s *ImageStore) Len() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.entries)
}

// HasCompleted 报告 key 是否已有解码成功的可用缓存图像。
func (s *ImageStore) HasCompleted(key string) bool {
	if s == nil || key == "" {
		return false
	}
	s.mu.Lock()
	it := s.entries[key]
	s.mu.Unlock()
	if it == nil {
		return false
	}
	src, _, done, err := it.entry.source()
	return done && err == nil && !isNilImageSource(src)
}

// Clear 清空缓存中的已完成位图（正在加载的项不受影响）。
func (s *ImageStore) Clear() {
	if s == nil {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	for k, it := range s.entries {
		if it.elem != nil {
			s.order.Remove(it.elem)
			it.elem = nil
			delete(s.entries, k)
		}
	}
	s.used = 0
}

func (s *ImageStore) acquire(key string) (entry *imageEntry, storeItem *imageStoreItem, hit bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if it, ok := s.entries[key]; ok {
		src, _, done, err := it.entry.source()
		if !done {
			return it.entry, it, true
		}
		if err == nil && !isNilImageSource(src) {
			if it.elem != nil {
				s.order.MoveToFront(it.elem)
			}
			return it.entry, it, true
		}
		s.removeLocked(it)
	}
	entry = &imageEntry{}
	storeItem = &imageStoreItem{key: key, entry: entry}
	s.entries[key] = storeItem
	return entry, storeItem, false
}

func (s *ImageStore) finish(it *imageStoreItem, src ui.ImageSource, rawBytes int64, err error) {
	if s == nil || it == nil {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.entries[it.key] != it {
		return
	}
	if err != nil || isNilImageSource(src) {
		s.removeLocked(it)
		return
	}
	var sz int64
	switch v := src.(type) {
	case *ui.Bitmap:
		w, h := v.Size()
		sz = max(int64(w)*int64(h)*4, 1)
	case *ui.SVG:
		sz = max(rawBytes*4, 4096)
	default:
		sz = max(rawBytes, 4096)
	}
	if sz > s.budget {
		s.removeLocked(it)
		return
	}
	it.bytes = sz
	it.elem = s.order.PushFront(it)
	s.used += sz
	for s.used > s.budget && s.order.Len() > 0 {
		back := s.order.Back()
		victim := back.Value.(*imageStoreItem)
		s.removeLocked(victim)
	}
}

func (s *ImageStore) removeLocked(it *imageStoreItem) {
	if it == nil {
		return
	}
	if s.entries[it.key] == it {
		delete(s.entries, it.key)
	}
	if it.elem != nil {
		s.order.Remove(it.elem)
		it.elem = nil
		s.used -= it.bytes
		if s.used < 0 {
			s.used = 0
		}
	}
}
