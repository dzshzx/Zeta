package composer

import (
	"log"
	"maps"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/dzshzx/Zeta/client/drafts"
	"github.com/dzshzx/Zeta/client/hostlink"
	"github.com/dzshzx/Zeta/helper/coreapi"
	"github.com/dzshzx/Zeta/hub/settings"
)

// DraftSnapshot 是离开对话时收起的内存态输入栏快照。
type DraftSnapshot struct {
	Text string
	Att  AttachmentSnapshot
	// Editor 只随内存快照保留界面端的格式和选区，写盘仍使用 Text。
	Editor any
}

// DraftBookOptions 配置草稿簿的持久化存储、异步调度与防抖策略。
type DraftBookOptions struct {
	Store  *settings.Drafts
	Runner Runner
	// Delay 是防抖写盘间隔；非正值时默认使用 DraftSaveDelay。
	Delay time.Duration
	// AutoTimer 为真时，草稿变更自动启动定时器并在到期后回主循环写盘（移动端）；
	// 为假时由调用方按帧调用 PollSave 推进防抖（桌面端）。
	AutoTimer bool
}

// RestoreOptions 配置从内存或磁盘恢复草稿时的行为。
type RestoreOptions struct {
	// RestoreEditor 在恢复内存快照时同步还原输入框。
	RestoreEditor func(DraftSnapshot)
	// SyncImages 为真时同步读取盘上图片字节（无位图解码开销）；
	// 为假时在后台读图并计入 Attachments.Loading，完成后回主循环写回。
	SyncImages bool
	BuildThumb func(coreapi.Image) any
	CheckPath  func(string) (hostlink.PathKind, error)
	// StillValid 是后台恢复回调落回主循环时的额外有效性检查（已内置 Attachments.Gen 校验）。
	StillValid func() bool
}

type trackedFile struct {
	file  *QueuedFile
	entry string
	name  string
}

type trackedDraft struct {
	valid  bool
	key    string
	text   string
	images []*InlineImage
	files  []trackedFile
}

func (t *trackedDraft) reset() {
	t.valid = false
	t.key = ""
	t.text = ""
	clear(t.images)
	t.images = t.images[:0]
	clear(t.files)
	t.files = t.files[:0]
}

func (t *trackedDraft) matches(key, text string, images []*InlineImage, files []*QueuedFile) bool {
	if !t.valid || t.key != key || t.text != text || len(t.images) != len(images) || len(t.files) != len(files) {
		return false
	}
	for i, im := range images {
		if t.images[i] != im {
			return false
		}
	}
	for i, f := range files {
		if t.files[i].file != f || t.files[i].entry != f.Entry || t.files[i].name != f.Name {
			return false
		}
	}
	return true
}

func (t *trackedDraft) set(key, text string, images []*InlineImage, files []*QueuedFile) {
	t.valid = true
	t.key = key
	t.text = text
	clear(t.images)
	t.images = append(t.images[:0], images...)
	clear(t.files)
	t.files = t.files[:0]
	for _, f := range files {
		t.files = append(t.files, trackedFile{file: f, entry: f.Entry, name: f.Name})
	}
}

type draftWrite struct {
	gen    int
	list   []drafts.Draft
	images map[string][]byte
}

type pendingImage struct {
	data []byte
	gen  int
}

// DraftBook 保管各对话的草稿（内存快照、防抖写盘、图片内容同步、rekey 与 forget）。
// 内存状态只在主循环读写；写盘队列由内部互斥锁串行合并并在后台执行，Wait 可在任意 goroutine 上调用。
type DraftBook struct {
	store     *settings.Drafts
	runner    Runner
	delay     time.Duration
	autoTimer bool
	after     func(time.Duration, func())

	records           map[string]drafts.Draft
	images            map[string][]byte
	live              map[string]DraftSnapshot
	liveOn            map[string]string
	key, sig, dropped string
	tracked           trackedDraft

	pendingRestoreKey    string
	pendingRestoreGen    int
	pendingRestoreImages []drafts.Image

	changed    bool
	due        time.Time
	timerArmed bool
	timerGen   uint64

	mu      sync.Mutex
	idle    *sync.Cond
	writing bool
	gen     int
	queued  *draftWrite
	pending map[string]pendingImage
}

// NewDraftBook 创建草稿簿并加载 store 中已有的草稿记录。
func NewDraftBook(opts DraftBookOptions) *DraftBook {
	delay := opts.Delay
	if delay <= 0 {
		delay = DraftSaveDelay
	}
	b := &DraftBook{
		store:     opts.Store,
		runner:    opts.Runner,
		delay:     delay,
		autoTimer: opts.AutoTimer,
		after:     func(d time.Duration, fn func()) { time.AfterFunc(d, fn) },
		records:   map[string]drafts.Draft{},
		images:    map[string][]byte{},
		live:      map[string]DraftSnapshot{},
		liveOn:    map[string]string{},
	}
	b.idle = sync.NewCond(&b.mu)
	if b.store != nil {
		for _, r := range b.store.Load() {
			b.records[r.Key] = r
		}
	}
	return b
}

// Store 返回底层草稿存储（用于直接读图或测试检查）。
func (b *DraftBook) Store() *settings.Drafts { return b.store }

func (b *DraftBook) Record(key string) (drafts.Draft, bool) {
	r, ok := b.records[key]
	return r, ok
}

// List 返回按上限裁切后的草稿快照及各非新对话的侧栏预览。
func (b *DraftBook) List() ([]drafts.Draft, map[string]string) {
	kept := drafts.Fit(slices.Collect(maps.Values(b.records)))
	if kept == nil {
		kept = []drafts.Draft{}
	}
	previews := make(map[string]string, len(kept))
	for _, r := range kept {
		if r.Key != drafts.NewKey {
			if line := drafts.Preview(r); line != "" {
				previews[r.Key] = line
			}
		}
	}
	return kept, previews
}

// RowPreview 返回会话列表行尾的草稿单行预览；当前活跃会话不重复展示。
func (b *DraftBook) RowPreview(sessionID string) (string, bool) {
	return RowDraftPreview(b.records, b.key, sessionID)
}

// Dirty 报告是否存在尚未提交后台写盘的草稿变更。
func (b *DraftBook) Dirty() bool {
	return b.changed || !b.due.IsZero() || b.timerArmed
}

// Track 跟踪当前对话的草稿内容：键变化时丢掉旧键并按新键重记；内容变化时更新记录并触发防抖。
func (b *DraftBook) Track(key, text string, images []*InlineImage, files []*QueuedFile, now time.Time) {
	if key != "" && key == b.dropped {
		return
	}
	if b.tracked.valid && b.tracked.key == b.key && b.tracked.matches(key, text, images, files) {
		return
	}
	if key != b.key {
		if old := b.key; old != "" {
			if _, stored := b.records[old]; stored {
				b.markDirty()
			}
			delete(b.records, old)
			delete(b.live, old)
			delete(b.liveOn, old)
		}
		b.key, b.sig = key, "\x00"
		if b.pendingRestoreKey != "" {
			if key != "" {
				b.pendingRestoreKey = key
			} else {
				b.clearPendingRestore()
			}
		}
	}
	b.tracked.set(key, text, images, files)
	if key == "" {
		b.pruneImages()
		return
	}
	sig := AttachmentsSignature(text, images, files)
	if sig == b.sig {
		return
	}
	b.sig = sig
	b.recordDraft(key, text, images, files, now)
}

// UpdateInactive 把异步结果写回已经离开的对话，不改变当前输入框的跟踪状态。
// 没有对应快照时（例如会话已删除），或同名草稿属于另一台设备时，不再写回。
func (b *DraftBook) UpdateInactive(key, backend string, now time.Time, update func(DraftSnapshot) DraftSnapshot) {
	snap, ok := b.live[key]
	if !ok || key == "" || b.key == key || b.liveOn[key] != backend {
		return
	}
	snap = update(snap)
	b.live[key] = snap
	b.recordDraft(key, snap.Text, snap.Att.Images, snap.Att.Files, now)
	b.FlushAsync(nil)
}

func (b *DraftBook) recordDraft(key, text string, images []*InlineImage, files []*QueuedFile, now time.Time) {
	r := BuildAttachmentsDraft(key, text, now, images, files)
	if key == b.pendingRestoreKey && len(b.pendingRestoreImages) > 0 {
		r.Images = mergeDraftImages(b.pendingRestoreImages, r.Images)
	}
	if r.Empty() {
		delete(b.records, key)
	} else {
		b.records[key] = r
		for _, im := range images {
			b.images[im.ContentHash()] = im.Image.Data
		}
	}
	b.pruneImages()
	b.markDirty()
}

func (b *DraftBook) clearPendingRestore() {
	b.pendingRestoreKey = ""
	b.pendingRestoreGen = 0
	b.pendingRestoreImages = nil
}

func mergeDraftImages(pending, current []drafts.Image) []drafts.Image {
	out := make([]drafts.Image, 0, len(pending)+len(current))
	seen := make(map[string]struct{}, len(pending)+len(current))
	for _, im := range pending {
		if _, ok := seen[im.ID]; !ok {
			seen[im.ID] = struct{}{}
			out = append(out, im)
		}
	}
	for _, im := range current {
		if _, ok := seen[im.ID]; !ok {
			seen[im.ID] = struct{}{}
			out = append(out, im)
		}
	}
	return out
}

// Enter 切入对话 key 时把它的内存快照或盘上草稿恢复到 att，并返回恢复后的正文及是否发生过恢复。
func (b *DraftBook) Enter(key, backend string, att *Attachments, opts RestoreOptions) (text string, restored bool) {
	b.dropped = ""
	b.key = key
	b.tracked.reset()
	b.clearPendingRestore()
	if liveSnap, hasLive := b.live[key]; hasLive {
		if b.liveOn[key] != backend {
			liveSnap.Att.Files = nil
		}
		att.RestoreSnapshot(liveSnap.Att)
		if opts.RestoreEditor != nil {
			opts.RestoreEditor(liveSnap)
		}
		text, restored = liveSnap.Text, true
	} else if rec, hasRec := b.records[key]; hasRec {
		text, restored = rec.Text, true
		b.restoreFromDisk(key, att, rec, opts)
	}
	sig := ""
	if key != "" {
		sig = AttachmentsSignature(text, att.Images, att.Files)
	}
	b.sig = sig
	b.tracked.set(key, text, att.Images, att.Files)
	return text, restored
}

func (b *DraftBook) restoreFromDisk(key string, att *Attachments, r drafts.Draft, opts RestoreOptions) {
	var uploaded []string
	for _, f := range r.Files {
		att.EntryFile(f.Entry, f.Label)
		if !strings.HasPrefix(f.Entry, "@") {
			uploaded = append(uploaded, f.Entry)
		}
	}
	if opts.SyncImages {
		b.restoreSyncImages(key, att, r.Images, uploaded, opts)
		return
	}
	b.restoreAsync(key, att, r.Images, uploaded, opts)
}

func (b *DraftBook) restoreSyncImages(key string, att *Attachments, images []drafts.Image, uploaded []string, opts RestoreOptions) {
	for _, d := range loadRestoredImages(b.store, images, opts.BuildThumb) {
		att.AddImage(d.Image, d.ContentHash(), d.Thumb)
		b.images[d.ContentHash()] = d.Image.Data
	}
	if len(uploaded) == 0 || opts.CheckPath == nil {
		return
	}
	gen := att.Gen()
	check, stillValid := opts.CheckPath, opts.StillValid
	b.runner.run(func() {
		missing := checkMissingPaths(uploaded, check)
		b.runner.post(func() {
			b.applyRestored(key, att, gen, nil, missing, stillValid)
		})
	})
}

func (b *DraftBook) restoreAsync(key string, att *Attachments, rawImages []drafts.Image, uploaded []string, opts RestoreOptions) {
	if len(rawImages) == 0 && (len(uploaded) == 0 || opts.CheckPath == nil) {
		return
	}
	images := slices.Clone(rawImages)
	gen := att.Gen()
	att.Loading += len(images)
	if len(images) > 0 {
		b.pendingRestoreKey = key
		b.pendingRestoreGen = gen
		b.pendingRestoreImages = slices.Clone(images)
	}
	store, check, buildThumb, stillValid := b.store, opts.CheckPath, opts.BuildThumb, opts.StillValid
	b.runner.run(func() {
		restored := loadRestoredImages(store, images, buildThumb)
		var missing map[string]bool
		if len(uploaded) > 0 && check != nil {
			missing = checkMissingPaths(uploaded, check)
		}
		b.runner.post(func() {
			att.Loading -= len(images)
			b.applyRestored(key, att, gen, restored, missing, stillValid)
		})
	})
}

func (b *DraftBook) applyRestored(key string, att *Attachments, gen int, restored []*InlineImage, missing map[string]bool, stillValid func() bool) {
	if b.pendingRestoreKey == key && b.pendingRestoreGen == gen {
		b.clearPendingRestore()
	}
	if att.Gen() != gen || (stillValid != nil && !stillValid()) {
		return
	}
	for _, d := range restored {
		att.AddImage(d.Image, d.ContentHash(), d.Thumb)
		b.images[d.ContentHash()] = d.Image.Data
	}
	if len(missing) > 0 {
		att.RemoveWhereFiles(func(f *QueuedFile) bool { return missing[f.Entry] })
	}
	if b.key == key && len(restored) > 0 && len(missing) == 0 {
		b.sig = AttachmentsSignature(b.tracked.text, att.Images, att.Files)
		b.tracked.set(key, b.tracked.text, att.Images, att.Files)
	}
}

func loadRestoredImages(store *settings.Drafts, images []drafts.Image, buildThumb func(coreapi.Image) any) []*InlineImage {
	if store == nil || len(images) == 0 {
		return nil
	}
	out := make([]*InlineImage, 0, len(images))
	for _, im := range images {
		data, err := store.Image(im.ID)
		if err != nil {
			continue
		}
		out = append(out, NewInlineImage(coreapi.Image{MediaType: im.Type, Data: data}, im.ID, buildThumb))
	}
	return out
}

func checkMissingPaths(paths []string, check func(string) (hostlink.PathKind, error)) map[string]bool {
	missing := map[string]bool{}
	if len(paths) == 0 {
		return missing
	}
	if len(paths) == 1 {
		if kind, err := check(paths[0]); err == nil && kind == hostlink.PathMissing {
			missing[paths[0]] = true
		}
		return missing
	}
	const maxCheckConcurrency = 4
	sem := make(chan struct{}, min(maxCheckConcurrency, len(paths)))
	found := make([]bool, len(paths))
	var wg sync.WaitGroup
	for i, entry := range paths {
		sem <- struct{}{}
		wg.Add(1)
		go func(idx int, p string) {
			defer func() {
				<-sem
				wg.Done()
			}()
			if kind, err := check(p); err == nil && kind == hostlink.PathMissing {
				found[idx] = true
			}
		}(i, entry)
	}
	wg.Wait()
	for i, isMissing := range found {
		if isMissing {
			missing[paths[i]] = true
		}
	}
	return missing
}

// Leave 离开对话时收起内存快照并立即排盘写下尚未保存的变更。
func (b *DraftBook) Leave(key, backend string, snap DraftSnapshot, now time.Time) {
	if key != "" && key == b.dropped {
		b.dropped = ""
		b.tracked.reset()
		return
	}
	b.Track(key, snap.Text, snap.Att.Images, snap.Att.Files, now)
	if b.key != "" {
		if b.key == b.pendingRestoreKey && len(b.pendingRestoreImages) > 0 {
			delete(b.live, b.key)
			delete(b.liveOn, b.key)
		} else {
			b.live[b.key], b.liveOn[b.key] = snap, backend
		}
		b.key = ""
		b.tracked.reset()
		b.clearPendingRestore()
	}
	if b.Dirty() {
		b.FlushAsync(nil)
	}
}

// PollSave 供帧驱动的界面（桌面端）在每帧末尾推进防抖：尚未到期返回还需等待的时长，到期则排一次后台写盘并返回 0。
func (b *DraftBook) PollSave(now time.Time) time.Duration {
	if b.changed {
		b.changed, b.due = false, now.Add(b.delay)
	}
	if b.due.IsZero() {
		return 0
	}
	if wait := b.due.Sub(now); wait > 0 {
		return wait
	}
	b.FlushAsync(nil)
	return 0
}

// SaveRecord 直接写入或清空一条草稿记录并立即排后台写盘（供界面经 drafts.save 交草稿时使用）。
func (b *DraftBook) SaveRecord(rec drafts.Draft, extra map[string][]byte) (wait func()) {
	if rec.Key == "" {
		return nil
	}
	if b.dropped == rec.Key {
		b.dropped = ""
	}
	if rec.Empty() {
		delete(b.records, rec.Key)
		delete(b.live, rec.Key)
		delete(b.liveOn, rec.Key)
		if b.pendingRestoreKey == rec.Key {
			b.clearPendingRestore()
		}
		if b.key == rec.Key {
			b.key, b.sig = "", ""
			b.tracked.reset()
		}
	} else {
		b.records[rec.Key] = rec
	}
	b.pruneImages()
	return b.FlushAsync(extra)
}

// Rekey 把 from 对应的草稿改记到 to 下；有存盘记录迁移时立即排后台写盘并返回等待函数。
func (b *DraftBook) Rekey(from, to string) (wait func()) {
	if from == "" || to == "" || from == to {
		return nil
	}
	if b.dropped == to {
		b.dropped = ""
	}
	if rec, ok := b.records[from]; ok {
		delete(b.records, from)
		rec.Key = to
		b.records[to] = rec
		b.pruneImages()
		wait = b.FlushAsync(nil)
	}
	if snap, ok := b.live[from]; ok {
		delete(b.live, from)
		b.live[to] = snap
		if on, ok := b.liveOn[from]; ok {
			delete(b.liveOn, from)
			b.liveOn[to] = on
		}
	}
	if b.pendingRestoreKey == from {
		b.pendingRestoreKey = to
	}
	if b.key == from {
		b.key = to
		b.tracked.reset()
	}
	return wait
}

// Forget 丢掉 keys 在内存与盘上的草稿；当前正打开的键被删时会记入 dropped 防止离开时写回。
// 若盘上草稿有变化，排一次后台写盘并返回等待写完的函数；否则返回 nil。
func (b *DraftBook) Forget(keys []string) (wait func()) {
	if len(keys) == 0 {
		return nil
	}
	changed := false
	for _, id := range keys {
		if id == "" {
			continue
		}
		if _, ok := b.records[id]; ok {
			delete(b.records, id)
			changed = true
		}
		delete(b.live, id)
		delete(b.liveOn, id)
		if b.pendingRestoreKey == id {
			b.clearPendingRestore()
		}
		if b.key == id {
			b.key, b.sig, b.dropped = "", "", id
			b.tracked.reset()
		} else if b.tracked.key == id {
			b.tracked.reset()
		}
	}
	if !changed {
		return nil
	}
	b.pruneImages()
	return b.FlushAsync(nil)
}

// FlushAsync 立即把当前全部草稿及额外图片字节 extra 排进后台写盘队列，返回等待写盘完成的函数。
func (b *DraftBook) FlushAsync(extra map[string][]byte) (wait func()) {
	b.clearSchedule()
	if b.scheduleSave(extra) {
		b.runner.run(b.writeQueued)
	}
	return b.Wait
}

// FlushSync 立即写完当前草稿并阻塞直到写入磁盘结束（关窗退出时调用）。
func (b *DraftBook) FlushSync() {
	b.clearSchedule()
	if b.scheduleSave(nil) {
		b.writeQueued()
	} else {
		b.Wait()
	}
}

// Wait 阻塞直到当前所有已排队的写盘全部完成；可在任意 goroutine 调用。
func (b *DraftBook) Wait() {
	b.mu.Lock()
	for b.writing {
		b.idle.Wait()
	}
	b.mu.Unlock()
}

func (b *DraftBook) markDirty() {
	b.changed = true
	if !b.autoTimer || b.timerArmed {
		return
	}
	b.timerArmed = true
	b.timerGen++
	gen := b.timerGen
	b.after(b.delay, func() {
		b.runner.post(func() {
			if b.timerArmed && b.timerGen == gen {
				b.timerArmed = false
				if b.changed || !b.due.IsZero() {
					b.FlushAsync(nil)
				}
			}
		})
	})
}

func (b *DraftBook) clearSchedule() {
	b.changed = false
	b.due = time.Time{}
	b.timerArmed = false
	b.timerGen++
}

func (b *DraftBook) pruneImages() {
	if len(b.images) == 0 {
		return
	}
	keep := map[string]bool{}
	for _, r := range b.records {
		for _, im := range r.Images {
			keep[im.ID] = true
		}
	}
	for id := range b.images {
		if !keep[id] {
			delete(b.images, id)
		}
	}
}

func (b *DraftBook) scheduleSave(extra map[string][]byte) bool {
	list := slices.Collect(maps.Values(b.records))
	images := maps.Clone(b.images)
	b.mu.Lock()
	b.gen++
	for id, data := range extra {
		if b.pending == nil {
			b.pending = map[string]pendingImage{}
		}
		b.pending[id] = pendingImage{data: data, gen: b.gen}
	}
	b.queued = &draftWrite{gen: b.gen, list: list, images: images}
	start := !b.writing
	b.writing = true
	b.mu.Unlock()
	return start
}

func (b *DraftBook) writeQueued() {
	b.mu.Lock()
	for b.queued != nil {
		w := b.queued
		b.queued = nil
		pending := maps.Clone(b.pending)
		b.mu.Unlock()
		var err error
		if b.store != nil {
			err = b.store.Save(w.list, func(id string) []byte {
				if data := w.images[id]; data != nil {
					return data
				}
				return pending[id].data
			})
		}
		b.mu.Lock()
		if err != nil {
			log.Printf("zeta: 存草稿：%v", err)
		} else {
			maps.DeleteFunc(b.pending, func(_ string, p pendingImage) bool { return p.gen <= w.gen })
		}
	}
	b.writing = false
	b.idle.Broadcast()
	b.mu.Unlock()
}
