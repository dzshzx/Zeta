package chatpage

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
	comp "github.com/dzshzx/Zeta/hub/composer"
	"github.com/dzshzx/Zeta/hub/settings"
	"github.com/egoist/mygo/ui"
)

// draftSaveDelay 是输入栏停下多久才存盘（复用 hub/composer.DraftSaveDelay）。
const draftSaveDelay = comp.DraftSaveDelay

// draftBook 保管各对话的草稿。内存状态由 Page.draftsMu 保护（供主线程与删会话的 gone 回调安全并发访问），
// 后台写盘队列由 mu 保护（加锁顺序固定为 draftsMu → mu，实际写盘与等待都在释放 draftsMu 后进行）。
type draftBook struct {
	store   *settings.Drafts
	records map[string]drafts.Draft // 存盘的那份，按 key
	images  map[string][]byte       // 待写盘图片内容（按内容编号），供写盘快照安全读取而不碰 chatPane
	// live 是离开了的对话输入栏里的（按 key），liveOn 是它在哪台设备上。
	live   map[string]composerSnapshot
	liveOn map[string]string
	// key 是正显示的那个对话的草稿记在哪（空是不存），sig 是上次记下时它的样子；
	// dropped 是刚被删会话且当时正开着的键，防止下一帧离开该窗格时把已删草稿写回去。
	key, sig, dropped string
	// tracked 缓存上次已跟踪的输入栏只读快照，内容未变时跳过签名分配。
	tracked trackedDraft
	// changed：这一帧记下了新的样子，due 从现在起重新算；due 是有没存的改动时该存盘的时刻（零值是没有）。
	changed bool
	due     time.Time

	mu      sync.Mutex
	idle    *sync.Cond // 写完了（writing 变假）
	writing bool
	queued  *draftWrite
}

type trackedFile struct {
	file  *draftFile
	entry string
	name  string
}

type trackedDraft struct {
	valid  bool
	key    string
	text   string
	images []*draftImage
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

func (t *trackedDraft) matches(key, text string, images []*draftImage, files []*draftFile) bool {
	if !t.valid || t.key != key || t.text != text || len(t.images) != len(images) || len(t.files) != len(files) {
		return false
	}
	for i, im := range images {
		if t.images[i] != im {
			return false
		}
	}
	for i, f := range files {
		if t.files[i].file != f || t.files[i].entry != f.entry || t.files[i].name != f.name {
			return false
		}
	}
	return true
}

func (t *trackedDraft) set(key, text string, images []*draftImage, files []*draftFile) {
	t.valid = true
	t.key = key
	t.text = text
	clear(t.images)
	t.images = append(t.images[:0], images...)
	clear(t.files)
	t.files = t.files[:0]
	for _, f := range files {
		t.files = append(t.files, trackedFile{file: f, entry: f.entry, name: f.name})
	}
}

// draftWrite 是一次写盘：整份草稿，和各张图的内容（按内容编号）。
type draftWrite struct {
	list   []drafts.Draft
	images map[string][]byte
}

// draftBookLocked 在已持有 a.draftsMu 时取窗口草稿簿，头一次用时从设置目录读出来。
func (a *Page) draftBookLocked() *draftBook {
	if a.drafts == nil {
		store, err := settings.OpenDrafts(a.hub.Settings().DraftsDir())
		if err != nil {
			log.Printf("zeta: 读草稿：%v", err)
		}
		b := &draftBook{
			store:   store,
			records: map[string]drafts.Draft{},
			images:  map[string][]byte{},
			live:    map[string]composerSnapshot{},
			liveOn:  map[string]string{},
		}
		b.idle = sync.NewCond(&b.mu)
		for _, r := range store.Load() {
			b.records[r.Key] = r
		}
		a.drafts = b
	}
	return a.drafts
}

// draftBook 取窗口的草稿，头一次用时从设置目录读出来。
func (a *Page) draftBook() *draftBook {
	a.draftsMu.Lock()
	defer a.draftsMu.Unlock()
	return a.draftBookLocked()
}

// draftKey 是窗格 p 的草稿记在哪（复用 hub/composer.DraftKey）。
func draftKey(p *chatPane) string {
	return comp.DraftKey(p.src.Session.ID, p.state.Session, len(p.list.Items()))
}

// draftView 返回输入栏里算作草稿的只读视图（不做切片克隆）：编辑消息时是开始编辑前的，编辑中的字不当草稿。
func (p *chatPane) draftView() (text string, images []*draftImage, files []*draftFile) {
	if e := p.acts.editing; e != nil {
		return e.saved.text, e.saved.att.images, e.saved.att.files
	}
	return p.draft, p.att.images, p.att.files
}

// leaveDraft 在聊天窗格离开对话 p 之前收起它的草稿（正在编辑的消息不要了，输入栏放回编辑前的样子），有没存的改动马上存盘。
func (a *Page) leaveDraft(p *chatPane) {
	if p == nil {
		return
	}
	p.cancelEdit()
	key := draftKey(p)
	snap := p.snapshot()
	now := a.now()

	a.draftsMu.Lock()
	b := a.draftBookLocked()
	if key != "" && key == b.dropped {
		b.dropped = ""
		b.tracked.reset()
		a.draftsMu.Unlock()
		return
	}
	b.trackLocked(key, snap.text, snap.att.images, snap.att.files, now)
	if b.key != "" {
		b.live[b.key], b.liveOn[b.key] = snap, p.src.Backend
		b.key = ""
		b.tracked.reset()
	}
	var start bool
	if b.changed || !b.due.IsZero() {
		start = b.scheduleSaveLocked()
	}
	a.draftsMu.Unlock()
	if start {
		a.run(b.writeQueued)
	}
}

// enterDraft 把对话 p 的草稿放回它的输入栏（窗格刚建好、还是空的时候调）。
func (a *Page) enterDraft(p *chatPane) {
	key := draftKey(p)
	a.draftsMu.Lock()
	b := a.draftBookLocked()
	b.dropped = ""
	b.key = key
	b.tracked.reset()
	liveSnap, hasLive := b.live[key]
	liveBackend := b.liveOn[key]
	rec, hasRec := b.records[key]
	store := b.store
	a.draftsMu.Unlock()

	if hasLive {
		if liveBackend != p.src.Backend {
			liveSnap.att.files = nil // 新对话换了设备：传到上一台、引用上一台路径的附件不能带过去
		}
		p.restore(liveSnap)
	} else if hasRec {
		a.restoreDraft(p, store, rec)
	}
	text, images, files := p.draftView()
	sig := ""
	if key != "" {
		sig = draftSignature(text, images, files)
	}
	a.draftsMu.Lock()
	if a.drafts == b && b.key == key {
		b.sig = sig
		b.tracked.set(key, text, images, files)
	}
	a.draftsMu.Unlock()
}

// restoreDraft 从存盘的那份恢复：字和附件说明马上放回去，图片在后台读回来，传上去的文件在后台核对还在不在。
func (a *Page) restoreDraft(p *chatPane, store *settings.Drafts, r drafts.Draft) {
	p.draft = r.Text
	var uploaded []string
	for _, f := range r.Files {
		p.att.files = append(p.att.files, p.att.newEntryFile(f.Entry, f.Label))
		if !strings.HasPrefix(f.Entry, "@") {
			uploaded = append(uploaded, f.Entry)
		}
	}
	images := r.Images
	check := a.hub.PathChecker(p.src.Backend)
	p.att.loading += len(images)
	a.async(func() func() {
		var restored []*draftImage
		for _, im := range images {
			data, err := store.Image(im.ID)
			if err != nil {
				continue
			}
			d := newDraftImage(coreapi.Image{MediaType: im.Type, Data: data})
			d.hash = im.ID // 编号沿用存着的，不重算
			restored = append(restored, d)
		}
		// 查不成（连不上）时当作都还在
		missing := map[string]bool{}
		for _, entry := range uploaded {
			if kind, err := check(entry); err == nil && kind == hostlink.PathMissing {
				missing[entry] = true
			}
		}
		return func() {
			p.att.loading -= len(images)
			for _, d := range restored {
				d.id = p.att.id()
				p.att.images = append(p.att.images, d)
			}
			p.att.files = removeWhere(p.att.files, func(f *draftFile) bool { return missing[f.entry] })
		}
	})
}

// trackDraft 每一帧看一眼正显示的对话 p 的草稿：记的地方换了（新对话拿到了会话号）就挪过去，样子变了就记下、等着存盘。
func (a *Page) trackDraft(p *chatPane) {
	key := draftKey(p)
	text, images, files := p.draftView()
	now := a.now()
	a.draftsMu.Lock()
	a.draftBookLocked().trackLocked(key, text, images, files, now)
	a.draftsMu.Unlock()
}

func (b *draftBook) trackLocked(key, text string, images []*draftImage, files []*draftFile, now time.Time) {
	if key != "" && key == b.dropped {
		return
	}
	if b.tracked.valid && b.tracked.key == b.key && b.tracked.matches(key, text, images, files) {
		return
	}
	if key != b.key {
		if b.key != "" {
			delete(b.records, b.key)
			delete(b.live, b.key)
			delete(b.liveOn, b.key)
		}
		b.key, b.sig = key, "\x00" // 挪到了新地方，照样写一次
	}
	b.tracked.set(key, text, images, files)
	if key == "" {
		return
	}
	sig := draftSignature(text, images, files)
	if sig == b.sig {
		return
	}
	b.sig = sig
	if r := draftRecord(key, text, images, files, now); r.Empty() {
		delete(b.records, key)
	} else {
		b.records[key] = r
		for _, d := range images {
			b.images[d.contentHash()] = d.image.Data
		}
	}
	b.pruneImagesLocked()
	b.changed = true
}

func (b *draftBook) pruneImagesLocked() {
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

func (b *draftBook) forgetKeysLocked(ids []string) bool {
	changed := false
	for _, id := range ids {
		if id == "" {
			continue
		}
		if _, ok := b.records[id]; ok {
			delete(b.records, id)
			changed = true
		}
		delete(b.live, id)
		delete(b.liveOn, id)
		if b.key == id {
			b.key, b.sig, b.dropped = "", "", id
			b.tracked.reset()
		} else if b.tracked.key == id {
			b.tracked.reset()
		}
	}
	return changed
}

// ForgetDrafts 清掉已删除会话 ids 在内存与盘上的草稿（删会话成功后的 gone 回调，线程安全）。
// 若盘上草稿有变化，排一次后台写盘并返回等待写完的函数；否则返回 nil。
func (a *Page) ForgetDrafts(ids []string) (wait func()) {
	if len(ids) == 0 {
		return nil
	}
	a.draftsMu.Lock()
	b := a.draftBookLocked()
	if !b.forgetKeysLocked(ids) {
		a.draftsMu.Unlock()
		return nil
	}
	b.pruneImagesLocked()
	start := b.scheduleSaveLocked()
	a.draftsMu.Unlock()
	if start {
		a.run(b.writeQueued)
	}
	return b.waitWritten
}

// SaveDraftsWhenDue 在每一帧末尾看草稿该不该存盘：样子变了以后停下 draftSaveDelay 才存，还没到时到点再画一帧。
func (a *Page) SaveDraftsWhenDue(c *ui.Context) {
	now := c.Now()
	a.draftsMu.Lock()
	b := a.drafts
	if b == nil {
		a.draftsMu.Unlock()
		return
	}
	if b.changed {
		b.changed, b.due = false, now.Add(draftSaveDelay)
	}
	if b.due.IsZero() {
		a.draftsMu.Unlock()
		return
	}
	if wait := b.due.Sub(now); wait > 0 {
		a.draftsMu.Unlock()
		c.After(wait)
		return
	}
	start := b.scheduleSaveLocked()
	a.draftsMu.Unlock()
	if start {
		a.run(b.writeQueued)
	}
}

// SaveDrafts 马上把正显示的对话的草稿存盘，等写完才返回（关窗口时）。
func (a *Page) SaveDrafts() {
	a.draftsMu.Lock()
	has := a.drafts != nil
	a.draftsMu.Unlock()
	if !has {
		return
	}
	if a.pane != nil {
		a.trackDraft(a.pane)
	}
	a.draftsMu.Lock()
	b := a.drafts
	if b == nil {
		a.draftsMu.Unlock()
		return
	}
	start := b.scheduleSaveLocked()
	a.draftsMu.Unlock()
	if start {
		b.writeQueued()
	} else {
		b.waitWritten()
	}
}

// scheduleSaveLocked 在已持有 Page.draftsMu 时生成写盘快照并排进写盘队列；返回是否需要启动写盘循环。
func (b *draftBook) scheduleSaveLocked() bool {
	b.changed, b.due = false, time.Time{}
	w := &draftWrite{
		list:   slices.Collect(maps.Values(b.records)),
		images: maps.Clone(b.images),
	}
	b.mu.Lock()
	b.queued = w
	start := !b.writing
	b.writing = true
	b.mu.Unlock()
	return start
}

func (b *draftBook) waitWritten() {
	b.mu.Lock()
	for b.writing {
		b.idle.Wait()
	}
	b.mu.Unlock()
}

// writeQueued 把攒着的写盘，直到没有新的。
func (b *draftBook) writeQueued() {
	b.mu.Lock()
	for b.queued != nil {
		w := b.queued
		b.queued = nil
		b.mu.Unlock()
		if err := b.store.Save(w.list, w.image); err != nil {
			log.Printf("zeta: 存草稿：%v", err)
		}
		b.mu.Lock()
	}
	b.writing = false
	b.idle.Broadcast()
	b.mu.Unlock()
}

// image 是要补写的图片 id 的内容；不在这次的输入栏里的（早就写过了）是 nil。
func (w *draftWrite) image(id string) []byte { return w.images[id] }

// draftSignature 是输入栏的这个样子（字、图、传好了的文件），变了才存。
func draftSignature(text string, images []*draftImage, files []*draftFile) string {
	imageHashes := make([]string, 0, len(images))
	for _, d := range images {
		imageHashes = append(imageHashes, d.contentHash())
	}
	fileEntries := make([]string, 0, len(files))
	for _, f := range files {
		if f.entry != "" {
			fileEntries = append(fileEntries, f.entry)
		}
	}
	return comp.DraftSignature(text, imageHashes, fileEntries)
}

// draftRecord 是这个样子要存盘的那份：还在传、没传成的文件不存。
func draftRecord(key, text string, images []*draftImage, files []*draftFile, at time.Time) drafts.Draft {
	var imgs []drafts.Image
	for _, d := range images {
		imgs = append(imgs, drafts.Image{ID: d.contentHash(), Type: d.image.MediaType, Bytes: int64(len(d.image.Data))})
	}
	var fs []drafts.File
	for _, f := range files {
		if f.entry != "" {
			fs = append(fs, drafts.File{Entry: f.entry, Label: f.name})
		}
	}
	return comp.BuildDraftRecord(key, text, at, imgs, fs)
}

// RowDraft 是侧栏会话 s 没发出的草稿的一行预览（复用 hub/composer.RowDraftPreview）。
func (a *Page) RowDraft(s hostlink.Session) (preview string, ok bool) {
	a.draftsMu.Lock()
	defer a.draftsMu.Unlock()
	b := a.draftBookLocked()
	return comp.RowDraftPreview(b.records, b.key, s.ID)
}
