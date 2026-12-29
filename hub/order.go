package hub

import (
	"context"
	"math"
	"slices"
	"strings"

	"github.com/dzshzx/Zeta/client/hostlink"
	"github.com/dzshzx/Zeta/helper/coreapi"
	"github.com/dzshzx/Zeta/helper/sessionproto"
)

const rankGap = 1000

func compareRank(a, b hostlink.Session) int {
	return sessionproto.ComparePosition(a.Rank, b.Rank, a.Backend, b.Backend, a.ID, b.ID)
}

type rankChange struct {
	s    hostlink.Session
	rank float64
}

// CanMove：把会话 s 移到目标分组（targetPinned 决定是否置顶）里 target 的上方或下方是否有效：
// 同组内挪完顺序变了，或跨组改变了置顶状态。target 为 nil 时仅允许跨组（例如拖入原本为空的置顶区，或拖到目标组首/尾）。
// 使用上一次 Groups 计算的分组快照。
func (h *Hub) CanMove(s hostlink.Session, target *hostlink.Session, targetPinned, below bool) bool {
	_, _, _, ok := h.placement(s, target, targetPinned, below)
	return ok
}

// Move 同 CanMove 那样把会话 s 移到目标分组与位置，返回是否执行了移动：
// 新位置取落点上下两行 Rank 的中间（首位取下一个整数前的空隙，末位减 rankGap，浮点数分不开时均匀重排）；
// 跨组时一并变更置顶状态（sessions.pin）并同步写入新位置（sessions.order）。
// 界面先乐观更新，失败时回滚并将原因交给 failed（主线程上）。
func (h *Hub) Move(s hostlink.Session, target *hostlink.Session, targetPinned, below bool, failed func(error)) bool {
	list, at, crossGroup, ok := h.placement(s, target, targetPinned, below)
	if !ok {
		return false
	}
	changes := placeRanks(list, at)
	if !crossGroup && len(changes) == 0 {
		return false
	}
	batch := h.applyRankChanges(changes)
	if crossGroup {
		batch.setPinned(h, s, targetPinned, false, failed)
		return true
	}
	batch.commit(h, failed)
	return true
}

type pendingRank struct {
	base float64
	rev  uint64
	last *rankWrite
}

// rankPin 是这次跨组操作和等它完成的组内拖动所依赖的置顶结果。
type rankPin struct{ rejected bool }

type rankWrite struct {
	pin      *rankPin
	rank     float64
	rev      uint64
	position *pendingRank
	prev     *rankWrite
	next     func()
	settled  bool
}

// 每次手势登记时就排在上一次之后。置顶或取消归档完成前，后续拖动可以预览，但不能抢先落盘。
func (w *rankWrite) afterPrevious(f func()) {
	if w.prev != nil && !w.prev.settled {
		w.prev.next = f
		return
	}
	f()
}

type rankBatch struct {
	moved  []hostlink.Session
	writes map[string]*rankWrite
}

func (h *Hub) applyRankChanges(changes []rankChange) rankBatch {
	if len(changes) == 0 {
		return rankBatch{}
	}
	b := rankBatch{
		moved:  make([]hostlink.Session, 0, len(changes)),
		writes: make(map[string]*rankWrite, len(changes)),
	}
	for _, c := range changes {
		key := Key(c.s)
		pr := h.pendingRanks[key]
		if pr == nil {
			base := c.s
			if cur, found := h.Session(c.s.Backend, c.s.ID); found {
				base = cur
			}
			pr = &pendingRank{base: base.Rank, rev: base.RankRev}
			h.pendingRanks[key] = pr
		}
		w := &rankWrite{rank: c.rank, position: pr, prev: pr.last}
		if w.prev != nil && w.prev.pin != nil && !w.prev.pin.rejected {
			w.pin = w.prev.pin
		}
		pr.last = w
		b.writes[key] = w
		b.moved = append(b.moved, c.s)
		h.patch(c.s, func(x *hostlink.Session) { x.Rank = c.rank })
	}
	return b
}

func (b rankBatch) setPinned(h *Hub, s hostlink.Session, pinned, unarchive bool, failed func(error)) {
	pin := &rankPin{}
	if w := b.writes[Key(s)]; w != nil {
		w.pin = pin
	}
	h.setPinned(s, pinned, unarchive, func() {
		b.commit(h, failed)
	}, func(err error) {
		pin.rejected = true
		b.revert(h)
		if failed != nil {
			failed(err)
		}
	})
}

func (b rankBatch) commit(h *Hub, failed func(error)) {
	h.orderMoved(b.moved, b.writes, failed)
}

func (b rankBatch) revert(h *Hub) {
	for _, m := range b.moved {
		b.revertOne(h, m)
	}
}

func (b rankBatch) revertOne(h *Hub, s hostlink.Session) {
	key := Key(s)
	if w := b.writes[key]; w != nil {
		w.afterPrevious(func() { h.finishRank(s, w, false) })
	}
}

// 推送可能先于写入应答。手势期间只遮住位置，其余字段照常合并。
// 保存见过的最新权威位置，即使别的设备把它拖回原值也能按版本识别。
func (h *Hub) reconcilePendingRank(key string, incoming *hostlink.Session, prev hostlink.Session) {
	if pr, ok := h.pendingRanks[key]; ok {
		if incoming.RankRev >= pr.rev {
			pr.base, pr.rev = incoming.Rank, incoming.RankRev
		}
		incoming.Rank, incoming.RankRev = pr.last.rank, pr.rev
	} else if incoming.RankRev < prev.RankRev {
		incoming.Rank, incoming.RankRev = prev.Rank, prev.RankRev
	}
}

func (h *Hub) finishRank(s hostlink.Session, w *rankWrite, success bool) {
	if w.settled {
		return
	}
	w.settled = true
	w.prev = nil
	if next := w.next; next != nil {
		w.next = nil
		defer next()
	}
	key := Key(s)
	pr := h.pendingRanks[key]
	if pr != w.position {
		return
	}
	if success && w.rev >= pr.rev {
		pr.base, pr.rev = w.rank, w.rev
	}
	if pr.last != w {
		return
	}
	delete(h.pendingRanks, key)
	// 只确认版本时同步数据，无需重绘。
	h.updateCopies(s, func(x *hostlink.Session) { x.Rank, x.RankRev = pr.base, pr.rev }, pr.base != w.rank)
}

func (h *Hub) entryRankChanges(s hostlink.Session, targetPinned bool) []rankChange {
	return h.batchEntryRankChanges([]hostlink.Session{s}, func(hostlink.Session) bool { return targetPinned })
}

func (h *Hub) batchEntryRankChanges(list []hostlink.Session, targetPinned func(hostlink.Session) bool) []rankChange {
	if len(list) == 0 {
		return nil
	}
	v := &h.view
	if !v.fresh {
		v = h.sorted(v.now, v.current)
	}
	cloned := false
	for i := range list {
		if list[i].Rank != 0 || list[i].RankRev != 0 {
			continue
		}
		if at := slices.IndexFunc(v.ordered, func(x hostlink.Session) bool { return sameSession(x, list[i]) }); at >= 0 {
			if !cloned {
				list = slices.Clone(list)
				cloned = true
			}
			list[i].Rank = v.ordered[at].Rank
		}
	}
	movingKeys := make(map[string]bool, len(list))
	for _, s := range list {
		movingKeys[Key(s)] = true
	}
	pinned := excludeSessionKeys(v.groups.Pinned, movingKeys)
	chats := excludeSessionKeys(v.groups.Chats, movingKeys)
	pinEnter, chatLive, chatEnded := partitionEntrySessions(list, targetPinned)

	var tracker entryRankTracker
	tracker.insertAll(&pinned, pinEnter, 0)
	tracker.insertAll(&chats, chatLive, 0)
	if len(chatEnded) > 0 {
		tracker.insertAll(&chats, chatEnded, lastLiveIndex(chats)+1)
	}
	return tracker.changes()
}

func excludeSessionKeys(src []hostlink.Session, drop map[string]bool) []hostlink.Session {
	out := make([]hostlink.Session, 0, len(src))
	for _, x := range src {
		if !drop[Key(x)] {
			out = append(out, x)
		}
	}
	return out
}

func partitionEntrySessions(list []hostlink.Session, targetPinned func(hostlink.Session) bool) (pinEnter, chatLive, chatEnded []hostlink.Session) {
	for _, s := range list {
		switch {
		case targetPinned(s):
			pinEnter = append(pinEnter, s)
		case !s.Ended:
			chatLive = append(chatLive, s)
		default:
			chatEnded = append(chatEnded, s)
		}
	}
	return pinEnter, chatLive, chatEnded
}

type entryRankTracker struct {
	orig      map[string]hostlink.Session
	finalRank map[string]float64
}

func (t *entryRankTracker) insertAll(dst *[]hostlink.Session, items []hostlink.Session, at int) {
	for i := len(items) - 1; i >= 0; i-- {
		t.insertOne(dst, items[i], at)
	}
}

func (t *entryRankTracker) insertOne(dst *[]hostlink.Session, s hostlink.Session, at int) {
	next := slices.Insert(*dst, at, s)
	if len(next) >= 2 && !between(next, at, s.Rank) {
		changes := placeRanks(next, at)
		t.record(changes)
		applyRanksToSlice(next[at:], changes)
	}
	*dst = next
}

func (t *entryRankTracker) record(changes []rankChange) {
	if len(changes) == 0 {
		return
	}
	if t.orig == nil {
		t.orig = map[string]hostlink.Session{}
		t.finalRank = map[string]float64{}
	}
	for _, c := range changes {
		k := Key(c.s)
		if _, ok := t.orig[k]; !ok {
			t.orig[k] = c.s
		}
		t.finalRank[k] = c.rank
	}
}

func (t *entryRankTracker) changes() []rankChange {
	if len(t.finalRank) == 0 {
		return nil
	}
	out := make([]rankChange, 0, len(t.finalRank))
	for k, r := range t.finalRank {
		if orig := t.orig[k]; r != orig.Rank {
			out = append(out, rankChange{s: orig, rank: r})
		}
	}
	slices.SortFunc(out, func(a, b rankChange) int { return strings.Compare(Key(a.s), Key(b.s)) })
	return out
}

func applyRanksToSlice(list []hostlink.Session, changes []rankChange) {
	for _, c := range changes {
		for i := range list {
			if sameSession(list[i], c.s) {
				list[i].Rank = c.rank
				break
			}
		}
	}
}

func lastLiveIndex(list []hostlink.Session) int {
	for i := len(list) - 1; i >= 0; i-- {
		if !list[i].Ended {
			return i
		}
	}
	return -1
}

func (h *Hub) orderMoved(moved []hostlink.Session, writes map[string]*rankWrite, failed func(error)) {
	// 在主线程等上一批回执结算，避免把排队时间算进本次 RPC 的超时。
	remaining := len(moved)
	ready := func() {
		remaining--
		if remaining == 0 {
			h.writeRanks(moved, writes, failed)
		}
	}
	for _, s := range moved {
		writes[Key(s)].afterPrevious(ready)
	}
}

func (h *Hub) writeRanks(moved []hostlink.Session, writes map[string]*rankWrite, failed func(error)) {
	moved = slices.DeleteFunc(slices.Clone(moved), func(s hostlink.Session) bool {
		key := Key(s)
		w := writes[key]
		if h.pendingRanks[key] == w.position && (w.pin == nil || !w.pin.rejected) {
			return false
		}
		// 排队时会话被删、设备换了目标，或落点所属的置顶操作失败。
		h.finishRank(s, w, false)
		return true
	})
	if len(moved) == 0 {
		return
	}
	h.each(moved, func(ctx context.Context, core *coreapi.Client, s hostlink.Session) error {
		w := writes[Key(s)]
		var err error
		w.rev, err = core.OrderSession(ctx, s.ID, w.rank)
		return err
	}, func(s hostlink.Session, err error) {
		h.finishRank(s, writes[Key(s)], err == nil)
	}, failed)
}

func (h *Hub) placement(s hostlink.Session, target *hostlink.Session, targetPinned, below bool) (list []hostlink.Session, at int, crossGroup, ok bool) {
	if s.ID == "" {
		return nil, 0, false, false
	}
	v := &h.view
	if !v.fresh {
		v = h.sorted(v.now, v.current)
	}
	srcPinned, from := findInGroups(v.groups, s)
	if from < 0 {
		return nil, 0, false, false
	}
	srcGroup := groupSlice(v.groups, srcPinned)
	moving := srcGroup[from]
	if target != nil && sameSession(s, *target) {
		return nil, 0, false, false
	}
	crossGroup = srcPinned != targetPinned
	if !crossGroup && target == nil {
		return nil, 0, false, false
	}
	dstGroup := slices.Clone(groupSlice(v.groups, targetPinned))
	if !crossGroup {
		dstGroup = slices.Delete(dstGroup, from, from+1)
	}
	to, found := insertIndex(dstGroup, target, below)
	if !found || (!crossGroup && to == from) {
		return nil, 0, false, false
	}
	return slices.Insert(dstGroup, to, moving), to, crossGroup, true
}

func insertIndex(list []hostlink.Session, target *hostlink.Session, below bool) (int, bool) {
	if target == nil {
		if below {
			return len(list), true
		}
		return 0, true
	}
	to := slices.IndexFunc(list, func(x hostlink.Session) bool { return sameSession(x, *target) })
	if to < 0 {
		return 0, false
	}
	if below {
		to++
	}
	return to, true
}

func findInGroups(g Groups, s hostlink.Session) (pinned bool, index int) {
	if i := slices.IndexFunc(g.Pinned, func(x hostlink.Session) bool { return sameSession(x, s) }); i >= 0 {
		return true, i
	}
	if i := slices.IndexFunc(g.Chats, func(x hostlink.Session) bool { return sameSession(x, s) }); i >= 0 {
		return false, i
	}
	return false, -1
}

func groupSlice(g Groups, pinned bool) []hostlink.Session {
	if pinned {
		return g.Pinned
	}
	return g.Chats
}

func placeRanks(list []hostlink.Session, at int) []rankChange {
	if len(list) < 2 {
		return nil
	}
	var r float64
	switch {
	case at == 0:
		// 位置使用毫秒时间轴。拖到首位不预支一整秒，给另一台主机紧接着的续聊留出位置。
		top := list[1].Rank
		r = top + (math.Floor(top)+1-top)/2
		if r <= top {
			r = math.Nextafter(top, math.Inf(1))
		}
	case at == len(list)-1:
		r = list[at-1].Rank - rankGap
	default:
		r = (list[at-1].Rank + list[at+1].Rank) / 2
	}
	if !math.IsInf(r, 0) && between(list, at, r) {
		return []rankChange{{list[at], r}}
	}
	return spread(list, at)
}

func between(list []hostlink.Session, at int, r float64) bool {
	return (at == 0 || r < list[at-1].Rank) && (at == len(list)-1 || r > list[at+1].Rank)
}

func spread(list []hostlink.Session, at int) []rankChange {
	var hi float64
	if at == 0 {
		hi = list[1].Rank + rankGap
	} else {
		hi = list[at-1].Rank
	}
	for end := at + 1; end <= len(list); end++ {
		n := end - at
		lo := hi - rankGap*float64(n+1)
		if end < len(list) {
			lo = list[end].Rank
		}
		step := (hi - lo) / float64(n+1)
		changes := make([]rankChange, n)
		prev, ok := hi, true
		for i := range n {
			r := hi - step*float64(i+1)
			if !(r < prev && r > lo) {
				ok = false
				break
			}
			changes[i], prev = rankChange{list[at+i], r}, r
		}
		if ok {
			return slices.DeleteFunc(changes, func(c rankChange) bool { return c.rank == c.s.Rank })
		}
	}
	return nil
}
