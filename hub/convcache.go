package hub

import (
	"container/list"
	"sync"

	"github.com/dzshzx/Zeta/hub/chat"
	"github.com/dzshzx/Zeta/hub/chat/items"
)

const defaultConvCacheBudget = 32 << 20 // 32 MiB

func (h *Hub) snapshotCache() *convSnapshotCache {
	budget := h.convCacheBudget
	if h.convCache == nil || (budget > 0 && h.convCache.BudgetBytes() != budget) {
		h.convCache = newConvSnapshotCache(budget)
	}
	return h.convCache
}

func (h *Hub) syncSnapshotCache(backend, sid string, conv *chat.Conversation) {
	if backend == "" || sid == "" || conv == nil || !conv.Opened() {
		return
	}
	if snap, ok := conv.Snapshot(); ok {
		h.snapshotCache().Put(backend, sid, snap)
	} else if !conv.State().LoadingHistory && !conv.HasItems() {
		h.snapshotCache().Delete(backend, sid)
	}
}

type convCacheKey struct {
	backend   string
	sessionID string
}

type convCacheEntry struct {
	key   convCacheKey
	snap  chat.Snapshot
	bytes int
}

// convSnapshotCache 是按字节预算淘汰的跨会话 LRU 快照缓存（供切走再切回时的 SWR 瞬时显示与条件校验）。
type convSnapshotCache struct {
	mu      sync.Mutex
	budget  int
	used    int
	entries map[convCacheKey]*list.Element
	order   *list.List // Front=MRU, Back=LRU
}

func newConvSnapshotCache(budget int) *convSnapshotCache {
	if budget <= 0 {
		budget = defaultConvCacheBudget
	}
	return &convSnapshotCache{
		budget:  budget,
		entries: map[convCacheKey]*list.Element{},
		order:   list.New(),
	}
}

func (c *convSnapshotCache) Put(backend, sessionID string, snap chat.Snapshot) bool {
	if backend == "" || sessionID == "" {
		return false
	}
	size := estimateSnapshotBytes(snap)
	key := convCacheKey{backend: backend, sessionID: sessionID}

	c.mu.Lock()
	defer c.mu.Unlock()
	if size > c.budget {
		if old, ok := c.entries[key]; ok {
			c.removeElementLocked(old)
		}
		return false
	}
	if el, ok := c.entries[key]; ok {
		ent := el.Value.(*convCacheEntry)
		c.used -= ent.bytes
		ent.snap = snap
		ent.bytes = size
		c.used += size
		c.order.MoveToFront(el)
	} else {
		ent := &convCacheEntry{key: key, snap: snap, bytes: size}
		el := c.order.PushFront(ent)
		c.entries[key] = el
		c.used += size
	}
	for c.used > c.budget && c.order.Len() > 0 {
		c.removeElementLocked(c.order.Back())
	}
	return true
}

func (c *convSnapshotCache) Get(backend, sessionID string) (chat.Snapshot, bool) {
	if backend == "" || sessionID == "" {
		return chat.Snapshot{}, false
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	el, ok := c.entries[convCacheKey{backend: backend, sessionID: sessionID}]
	if !ok {
		return chat.Snapshot{}, false
	}
	c.order.MoveToFront(el)
	return el.Value.(*convCacheEntry).snap, true
}

func (c *convSnapshotCache) Delete(backend, sessionID string) {
	if backend == "" || sessionID == "" {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if el, ok := c.entries[convCacheKey{backend: backend, sessionID: sessionID}]; ok {
		c.removeElementLocked(el)
	}
}

func (c *convSnapshotCache) DeleteBackend(backend string) {
	if backend == "" {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	for k, el := range c.entries {
		if k.backend == backend {
			c.removeElementLocked(el)
		}
	}
}

func (c *convSnapshotCache) Len() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.order.Len()
}

func (c *convSnapshotCache) UsedBytes() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.used
}

func (c *convSnapshotCache) BudgetBytes() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.budget
}

func (c *convSnapshotCache) removeElementLocked(el *list.Element) {
	ent := el.Value.(*convCacheEntry)
	c.used -= ent.bytes
	delete(c.entries, ent.key)
	c.order.Remove(el)
}

func estimateSnapshotBytes(snap chat.Snapshot) int {
	total := 256
	st := snap.State
	total += len(st.Session) + len(st.Title) + len(st.Preview) + len(st.Cwd) + len(st.Harness)
	total += len(st.ReportedModel) + len(st.Key) + len(st.Mode.User) + len(st.Mode.Process) + len(st.Mode.Shown)
	total += len(snap.Cursor.Epoch) + len(snap.Cursor.Digest) + len(snap.Cursor.PrevDigest)
	if st.Model != nil {
		total += len(*st.Model) + 16
	}
	if st.Effort != nil {
		total += len(*st.Effort) + 16
	}
	if st.Agent != nil {
		total += len(*st.Agent) + 16
	}
	if st.Speed != nil {
		total += len(*st.Speed) + 16
	}
	for _, d := range st.ExtraDirs {
		total += len(d) + 16
	}
	for _, a := range st.Artifacts {
		total += len(a.Name) + len(a.Path) + len(a.Kind) + len(a.Group) + len(a.Summary) + len(a.Preview) + 64
	}
	for _, cmd := range st.Commands {
		total += len(cmd.Name) + len(cmd.Description) + len(cmd.ArgumentHint) + len(cmd.Kind) + 32
	}
	for _, m := range st.Models {
		total += len(m.Value) + len(m.DisplayName) + len(m.Description) + len(m.ResolvedModel) + 64
	}
	for _, td := range st.Todos {
		total += len(td.Key) + len(td.Content) + len(td.ActiveForm) + len(td.Status) + len(td.ContentCode) + 48
	}
	for _, it := range snap.Items {
		total += estimateItemBytes(it)
	}
	return max(total, 1)
}

func estimateImageListBytes(imgs []items.Image) int {
	n := 0
	for _, im := range imgs {
		n += len(im.Kind) + len(im.Key) + len(im.Data) + len(im.File) + len(im.Ref) +
			len(im.Path) + len(im.URL) + len(im.Version) + len(im.Original) + len(im.ReadFrom) + 64
	}
	return n
}

func estimateItemBytes(it items.Item) int {
	n := 128 + len(it.Kind) + len(it.ID) + len(it.Text) + len(it.UUID) +
		len(it.Peer) + len(it.PeerSession) + len(it.PeerHarness) +
		len(it.RoundLast) + len(it.Code) + len(it.RenderedText)
	n += estimateImageListBytes(it.Images)
	for _, f := range it.Files {
		n += len(f) + 16
	}
	for _, lk := range it.ConversationLinks {
		n += len(lk.ID) + len(lk.Label) + 32
	}
	if it.Compaction != nil {
		n += 64 + len(it.Compaction.Trigger)
	}
	if it.AnswerImages != nil {
		n += len(it.AnswerImages.Text) + 32
		for _, g := range it.AnswerImages.Groups {
			n += estimateImageListBytes(g)
		}
	}
	for _, s := range it.Steps {
		n += 128 + len(s.Kind) + len(s.ID) + len(s.Text) + len(s.Name) + len(s.Status) +
			len(s.Result) + len(s.ResultCode) + len(s.Icon) + len(s.Title) + len(s.TitleCode) +
			len(s.PhoneTool) + len(s.Path) + len(s.DetailVer) + len(s.GuiStandbyID) + len(s.GuiStandbyName)
		if s.FileActivity != nil {
			n += 64 + len(s.FileActivity.Kind)
		}
		n += s.FileActivityPreview.EstimateBytes()
		n += estimateImageListBytes(s.Images)
		n += len(s.Input)
		n += s.Diff.EstimateBytes()
	}
	return n
}
