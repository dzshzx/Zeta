package hub

import (
	"cmp"
	"context"
	"slices"
	"strconv"
	"sync"
	"sync/atomic"

	"github.com/dzshzx/Zeta/client/hostlink"
	"github.com/dzshzx/Zeta/helper/prompt"
	"github.com/dzshzx/Zeta/helper/sessionproto"
	"github.com/dzshzx/Zeta/hub/chat"
	"github.com/dzshzx/Zeta/hub/locales"
)

// convStatus 是 convTable 中一条活跃对话的生命周期状态。
type convStatus int

const (
	// convOpening：正在进行 conv.open（尚无就绪的 *chat.Conversation）。
	convOpening convStatus = iota
	// convReady：已打开就绪，持有 *chat.Conversation。
	convReady
	// convFailed：打开失败或设备离线时的前台占位条目，离焦即移除。
	convFailed
	// convParked：退后台闲置后已释放远端句柄以关闭空闲连接的前台条目，回前台或访问时沿用同 convID 无缝重接。
	convParked
)

// openAttempt 标识一次在途 conv.open 请求，与 convEntry 解耦以便重开或切连接时单独作废旧尝试。
type openAttempt struct {
	entry     *convEntry
	conn      *chatConn
	conv      atomic.Pointer[chat.Conversation]
	abandoned bool
}

// readyWaiter 是等待对话就绪的一次 WaitReady 登记；取消与唤醒均在主循环串行执行，严格原子互斥。
type readyWaiter struct {
	ctx  context.Context
	done func(conv *chat.Conversation, err error)
	stop func() bool
}

// convEntry 是 convTable 中按稳定 convID 索引的唯一对话记录，统一持有生命周期状态、元数据与等待者队列。
type convEntry struct {
	id            string
	backend       string
	session       hostlink.Session
	key           string
	keyOnly       bool
	checkCwd      bool
	status        convStatus
	conv          *chat.Conversation
	opening       *openAttempt
	keepAlive     bool
	closeWhenIdle bool
	fromActivity  bool
	unattended    *Unattended
	handoff       Handoff
	problem       error
	cwdProblem    error
	lastIdent     string
	lastPrompts   []string
	parkedGen     uint64    // convParked 时缓存释放前的 Conv.Gen()，保持 AwayUrgentHash 稳定避免后台误唤醒
	parkedAway    [3]uint64 // convParked 时缓存释放前的 Conv.AwayRevs()
	metaRev       uint64
	urgentRev     uint64
	openWaiters   []func(conv *chat.Conversation, convID string, err error)
	readyWaiters  []*readyWaiter
}

func (e *convEntry) touchMeta() {
	e.metaRev++
}

func (e *convEntry) touchUrgent(t *convTable) {
	e.metaRev++
	e.urgentRev++
	if t != nil {
		t.urgentRev++
	}
}

func (e *convEntry) sessionID() string {
	if e.conv != nil {
		if sid := e.conv.Session(); sid != "" {
			return sid
		}
	}
	if e.opening != nil {
		if conv := e.opening.conv.Load(); conv != nil {
			if sid := conv.Session(); sid != "" {
				return sid
			}
		}
	}
	return e.session.ID
}

func (e *convEntry) coreKey() string {
	if e.conv != nil {
		if k := e.conv.Key(); k != "" {
			return k
		}
	}
	if e.opening != nil {
		if conv := e.opening.conv.Load(); conv != nil {
			if k := conv.Key(); k != "" {
				return k
			}
		}
	}
	return e.key
}

func (e *convEntry) activeOrPendingConv() *chat.Conversation {
	if e.conv != nil {
		return e.conv
	}
	if e.opening != nil {
		return e.opening.conv.Load()
	}
	return nil
}

func (e *convEntry) harness() string {
	if e.conv != nil {
		if h := e.conv.State().Harness; h != "" {
			return sessionproto.NormalizeHarness(h)
		}
	}
	return sessionproto.NormalizeHarness(e.session.Harness)
}

func (e *convEntry) matchesIdentity(backend, sessionID, key string) bool {
	if e.backend != backend {
		return false
	}
	if sessionID != "" {
		return e.sessionID() == sessionID || holds(e.session, e.conv, sessionID)
	}
	return key != "" && e.coreKey() == key
}

func (e *convEntry) setUnattended(u *Unattended) {
	if u != nil {
		e.unattended = cloneUnattended(u)
	}
}

func (e *convEntry) syncBackgroundState(next chat.State) {
	changed := false
	if next.Session != "" && e.session.ID != next.Session {
		e.session.ID = next.Session
		changed = true
	}
	if next.Title != "" && e.session.Title != next.Title {
		e.session.Title = next.Title
		changed = true
	}
	if next.Preview != "" && e.session.Preview != next.Preview {
		e.session.Preview = next.Preview
		changed = true
	}
	if next.Cwd != "" && e.session.Cwd != next.Cwd {
		e.session.Cwd = next.Cwd
		changed = true
	}
	if next.Harness != "" {
		nh := sessionproto.NormalizeHarness(next.Harness)
		if e.session.Harness != nh {
			e.session.Harness = nh
			changed = true
		}
	}
	if next.Key != "" && e.key != next.Key {
		e.key = next.Key
		changed = true
	}
	if changed {
		e.metaRev++
	}
}

func (e *convEntry) snapshot(foreground bool) *Chat {
	if e == nil {
		return nil
	}
	return &Chat{
		ConvID:     e.id,
		Backend:    e.backend,
		Session:    e.session,
		Conv:       e.conv,
		Opening:    e.status == convOpening,
		Parked:     e.status == convParked,
		Problem:    e.problem,
		CwdProblem: e.cwdProblem,
		Handoff:    e.handoff,
		Unattended: cloneUnattended(e.unattended),
		KeepAlive:  e.keepAlive,
		Foreground: foreground,
		MetaRev:    e.metaRev,
	}
}

const maxConvTombstones = 256

type convTombstone struct {
	seq    uint64
	convID string
}

// convTable 是 Hub 唯一的活跃对话注册表：以稳定 convID 为主键，解耦视图焦点（foregroundID）与保活策略（keepAlive），
// 统一管理打开中、已就绪与失败占位对话的索引、焦点代次、有界墓碑日志、就绪等待者及全量遍历。
type convTable struct {
	mu           sync.Mutex                        // 保护 seq 与 byConv（BeforeOpen/BeforeFork 在后台 goroutine 写入）
	seq          uint64                            // 已分配的 convID 计数
	entries      map[string]*convEntry             // 稳定 convID -> 活跃对话条目（仅主线程读写）
	byConv       map[*chat.Conversation]*convEntry // 反向索引（mu 保护）
	foregroundID string                            // 当前聊天窗格看着的 convID（仅主线程读写）
	focusGen     uint64                            // 焦点变更代次，防在途 fork 抢切（仅主线程读写）
	forking      map[string]int                    // 各 backend 在途 fork 数量（供 connInUse 判断，仅主线程读写）
	urgentRev    uint64                            // 对话集合或关键元信息变更版本号（供退后台唤醒判定）
	tombSeq      uint64                            // 墓碑日志单调头序号
	tombBase     uint64                            // 墓碑日志最小可增量序号下限
	tombstones   []convTombstone                   // 有界移除墓碑日志
}

func newConvTable() *convTable {
	return &convTable{
		entries: map[string]*convEntry{},
		byConv:  map[*chat.Conversation]*convEntry{},
		forking: map[string]int{},
	}
}

func (t *convTable) allocID(backend string) string {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.seq++
	return backend + "/" + strconv.FormatUint(t.seq, 10)
}

func (t *convTable) get(id string) *convEntry {
	if id == "" {
		return nil
	}
	return t.entries[id]
}

func (t *convTable) resolveID(convID string) string {
	if convID != "" {
		return convID
	}
	return t.foregroundID
}

func (t *convTable) resolve(convID string) *convEntry {
	return t.get(t.resolveID(convID))
}

func (t *convTable) foreground() *convEntry {
	return t.get(t.foregroundID)
}

func (t *convTable) setForeground(id string) bool {
	if t.foregroundID == id {
		return false
	}
	t.foregroundID = id
	t.focusGen++
	return true
}

func (t *convTable) add(e *convEntry) {
	t.entries[e.id] = e
	e.touchUrgent(t)
	if e.conv != nil {
		t.bindConv(e.conv, e)
	}
}

func (t *convTable) remove(id string) (removed *convEntry, fgCleared bool) {
	e := t.entries[id]
	if e == nil {
		return nil, false
	}
	delete(t.entries, id)
	t.urgentRev++
	t.tombSeq++
	t.tombstones = append(t.tombstones, convTombstone{seq: t.tombSeq, convID: id})
	if len(t.tombstones) > maxConvTombstones {
		drop := len(t.tombstones) - maxConvTombstones
		t.tombBase = t.tombstones[drop-1].seq
		t.tombstones = slices.Clone(t.tombstones[drop:])
	}
	if t.foregroundID == id {
		t.foregroundID = ""
		t.focusGen++
		fgCleared = true
	}
	return e, fgCleared
}

func (t *convTable) removedSince(since uint64) (ids []string, head uint64, ok bool) {
	if since < t.tombBase || since > t.tombSeq {
		return nil, t.tombSeq, false
	}
	if since == t.tombSeq {
		return nil, t.tombSeq, true
	}
	var out []string
	for _, tb := range t.tombstones {
		if tb.seq <= since {
			continue
		}
		if _, alive := t.entries[tb.convID]; alive {
			continue
		}
		if !slices.Contains(out, tb.convID) {
			out = append(out, tb.convID)
		}
	}
	slices.Sort(out)
	return out, t.tombSeq, true
}

func (t *convTable) bindConv(conv *chat.Conversation, e *convEntry) {
	if conv == nil || e == nil {
		return
	}
	t.mu.Lock()
	t.byConv[conv] = e
	t.mu.Unlock()
}

func (t *convTable) findByConv(conv *chat.Conversation) *convEntry {
	if conv == nil {
		return nil
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.byConv[conv]
}

// ensureTracked 查找 conv 对应的条目；若尚未登记（测试直接注入或外部对话）则按当前状态补登一条元数据。
func (t *convTable) ensureTracked(backend string, conv *chat.Conversation, ident string, prompts []prompt.Prompt) *convEntry {
	if conv == nil {
		return nil
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	if e := t.byConv[conv]; e != nil {
		return e
	}
	t.seq++
	e := &convEntry{
		id:          backend + "/" + strconv.FormatUint(t.seq, 10),
		backend:     backend,
		status:      convReady,
		conv:        conv,
		lastIdent:   ident,
		lastPrompts: promptSignature(prompts),
	}
	t.byConv[conv] = e
	return e
}

// unbindConv 摘除 conv 的反向索引并抢占其关闭事件资格（防换对象或失败作废时误发关闭事件）。
func (t *convTable) unbindConv(conv *chat.Conversation) (convID string, u *Unattended) {
	if conv == nil {
		return "", nil
	}
	conv.ClaimCloseNotify()
	t.mu.Lock()
	defer t.mu.Unlock()
	if e := t.byConv[conv]; e != nil {
		convID = e.id
		u = cloneUnattended(e.unattended)
		delete(t.byConv, conv)
	}
	return convID, u
}

// takeClosedMeta 消费 conv 在反向索引中的记录，供 emitConvClosed 发出关闭事件后清理。
func (t *convTable) takeClosedMeta(conv *chat.Conversation) (convID string, u *Unattended, lastIdent string) {
	if conv == nil {
		return "", nil, ""
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	if e := t.byConv[conv]; e != nil {
		convID = e.id
		u = cloneUnattended(e.unattended)
		lastIdent = e.lastIdent
		delete(t.byConv, conv)
	}
	return convID, u, lastIdent
}

func (t *convTable) findByIdentity(backend, sessionID, key string, allowFailedOffline bool) *convEntry {
	if sessionID == "" && key == "" {
		return nil
	}
	// 优先命中前台条目，其次命中其他就绪或打开中的条目。
	if fg := t.foreground(); fg != nil && fg.matchesIdentity(backend, sessionID, key) {
		if fg.status != convFailed || allowFailedOffline {
			return fg
		}
	}
	var match *convEntry
	for _, e := range t.entries {
		if e.id == t.foregroundID || !e.matchesIdentity(backend, sessionID, key) {
			continue
		}
		if e.status == convFailed {
			continue
		}
		if match == nil || cmp.Compare(e.id, match.id) < 0 {
			match = e
		}
	}
	return match
}

func (t *convTable) list() []*convEntry {
	out := make([]*convEntry, 0, len(t.entries))
	for _, e := range t.entries {
		out = append(out, e)
	}
	slices.SortFunc(out, func(a, b *convEntry) int { return cmp.Compare(a.id, b.id) })
	return out
}

func (t *convTable) forBackend(backend string) []*convEntry {
	var out []*convEntry
	for _, e := range t.entries {
		if e.backend == backend {
			out = append(out, e)
		}
	}
	slices.SortFunc(out, func(a, b *convEntry) int { return cmp.Compare(a.id, b.id) })
	return out
}

func (t *convTable) addForking(backend string) {
	t.forking[backend]++
}

func (t *convTable) doneForking(backend string) {
	if t.forking[backend] <= 1 {
		delete(t.forking, backend)
		return
	}
	t.forking[backend]--
}

func (t *convTable) hasForking(backend string) bool {
	return t.forking[backend] > 0
}

// notifyReadyWaiters 在主循环内按当前上下文状态通知全部就绪等待者：
// 若等待者 ctx 在就绪瞬间已取消/超时，则以 ctx.Err() 回报且绝不交付 conv（保证超时与启动执行严格原子互斥）。
func notifyReadyWaiters(e *convEntry, conv *chat.Conversation, err error) {
	if len(e.readyWaiters) == 0 {
		return
	}
	list := e.readyWaiters
	e.readyWaiters = nil
	for _, w := range list {
		if w.stop != nil {
			w.stop()
			w.stop = nil
		}
		fn := w.done
		w.done = nil
		if fn == nil {
			continue
		}
		if err == nil && w.ctx != nil && w.ctx.Err() != nil {
			fn(nil, w.ctx.Err())
			continue
		}
		fn(conv, err)
	}
}

func notifyOpenWaiters(e *convEntry, conv *chat.Conversation, convID string, err error) {
	if len(e.openWaiters) == 0 {
		return
	}
	list := e.openWaiters
	e.openWaiters = nil
	for _, w := range list {
		w(conv, convID, err)
	}
}

func (h *Hub) registerReadyWaiter(e *convEntry, ctx context.Context, done func(conv *chat.Conversation, err error)) {
	if ctx != nil && ctx.Err() != nil {
		done(nil, ctx.Err())
		return
	}
	w := &readyWaiter{ctx: ctx, done: done}
	e.readyWaiters = append(e.readyWaiters, w)
	if ctx != nil && ctx.Done() != nil {
		w.stop = context.AfterFunc(ctx, func() {
			h.post(func() { h.cancelReadyWaiter(e, w) })
		})
	}
}

func (h *Hub) cancelReadyWaiter(e *convEntry, w *readyWaiter) {
	fn := w.done
	if fn == nil {
		return
	}
	w.done = nil
	w.stop = nil
	e.readyWaiters = slices.DeleteFunc(e.readyWaiters, func(item *readyWaiter) bool { return item == w })
	err := context.Canceled
	if w.ctx != nil && w.ctx.Err() != nil {
		err = w.ctx.Err()
	}
	fn(nil, err)
}

func chatNotOpenErr() error { return locales.Err(locales.MobileChatNotOpen) }
