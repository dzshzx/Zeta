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

// ImageStore 是按图片占的内存（像素加原始数据）淘汰的跨会话 LRU 图片缓存（对齐 Android ImageStore），聊天里的图与文档里的图
// （Load）共用一份预算。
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
	src, done, err := it.entry.loadSource()
	return done && err == nil && !isNilImageSource(src)
}

// Load 取 key 的图：有缓存时直接给，别人正在取时等它取完，都没有时用 fetch 取来解码。阻塞，在后台 goroutine 上调。
// 给不经 Chat 画图的地方用（文档里的图），原始数据一并留着（见 Original）；key 不能与 Chat 的重（Chat.ImageScope）。
func (s *ImageStore) Load(key string, fetch func() ([]byte, error)) (ui.ImageSource, error) {
	e, it, hit := s.acquire(key)
	if !hit {
		s.fill(e, it, fetch)
		src, _, err := e.loadSource()
		return src, err
	}
	if src, done, err := e.loadSource(); done {
		return src, err
	}
	done := make(chan struct{})
	e.addNotify(func() { close(done) })
	<-done
	src, _, err := e.loadSource()
	return src, err
}

func storeFinishArgs(im loadedImage, err error) (ui.ImageSource, error) {
	if isNilImageSource(im.src) && im.svg != nil {
		// 无尺寸 SVG 不覆写共享条目的 im.src/err，但仍作为可用 SVG 计入 LRU 缓存。
		return im.svg, nil
	}
	return im.src, err
}

func (s *ImageStore) fill(e *imageEntry, it *imageStoreItem, fetch func() ([]byte, error)) {
	var (
		data []byte
		im   loadedImage
		err  = errLoadAborted // fetch 或解码 panic 时，等着的别处也要放行
	)
	defer func() {
		im.original = data
		notify := e.publish(im, err, nil)
		finishSrc, finishErr := storeFinishArgs(im, err)
		s.finish(it, finishSrc, int64(len(data)), finishErr)
		notify()
	}()
	if data, err = fetch(); err == nil {
		err = errLoadAborted
		im, err = decodeLoaded(data)
	}
}

// Original 是经 Load 取到、还在缓存里的图的原始数据；没有时为空。
func (s *ImageStore) Original(key string) []byte {
	s.mu.Lock()
	defer s.mu.Unlock()
	it := s.entries[key]
	if it == nil || it.elem == nil {
		return nil
	}
	s.order.MoveToFront(it.elem)
	it.entry.mu.Lock()
	defer it.entry.mu.Unlock()
	return it.entry.original
}

// Forget 从缓存里去掉键符合 match 的图，不等它们按用得最少淘汰。
func (s *ImageStore) Forget(match func(key string) bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for k, it := range s.entries {
		if it.elem != nil && match(k) {
			s.removeLocked(it)
		}
	}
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
		src, done, err := it.entry.loadSource()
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
		sz = max(int64(w)*int64(h)*4+rawBytes, 1) // 位图自己留着原始数据（ui.DecodeBitmap）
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
