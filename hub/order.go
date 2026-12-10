package hub

import (
	"cmp"
	"context"
	"slices"
	"strings"

	"github.com/dzshzx/Zeta/client/hostlink"
	"github.com/dzshzx/Zeta/helper/coreapi"
)

// 侧栏全局手动排序（docs/core.md「会话」）：列表固定分「置顶」与「对话」两组，均按核心 sessions.order 记下的位置 Rank 降序排
// （没拖过的会话默认以发起时间 Created 为初始位置，所以新会话自然排在最上面）；Rank 相同时按主机与会话号，先后不跳。
// 任意时刻可直接拖动会话调整顺序：支持同组内换位，也支持跨组拖进置顶区置顶或拖回对话区取消置顶。

// rankGap 是拖到一组的最上面、最下面时比挨着的那行大、小多少。
const rankGap = 1000

// compareRank 是 a、b 的先后：Rank 大的在前，相同时按主机、会话号。
func compareRank(a, b hostlink.Session) int {
	return cmp.Or(cmp.Compare(b.Rank, a.Rank), strings.Compare(a.Backend, b.Backend), strings.Compare(a.ID, b.ID))
}

// rankChange 是挪动时要改位置的一行：会话和它的新位置。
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
// 新位置取落点上下两行 Rank 的中间（首/尾比邻居大/小 rankGap，浮点数分不开时均匀重排）；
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
		h.setPinned(s, targetPinned, false, func() {
			batch.commit(h, failed)
		}, func(err error) {
			batch.revert(h)
			if failed != nil {
				failed(err)
			}
		})
		return true
	}
	batch.commit(h, failed)
	return true
}

// pendingRank 记录在途或刚落盘待 watch 确认的乐观 Rank，防止 sessions.watch 的中间或迟到旧推送把顺序冲回原位。
type pendingRank struct {
	oldRank   float64
	rank      float64
	gen       uint64
	committed bool
}

// rankBatch 是一次排序变动里待持久化与可回滚的会话集合（moved 中的每项保留改动前的旧 Rank）。
type rankBatch struct {
	moved []hostlink.Session
	ranks map[string]float64
	gens  map[string]uint64
}

func (h *Hub) applyRankChanges(changes []rankChange) rankBatch {
	if len(changes) == 0 {
		return rankBatch{}
	}
	b := rankBatch{
		moved: make([]hostlink.Session, 0, len(changes)),
		ranks: make(map[string]float64, len(changes)),
		gens:  make(map[string]uint64, len(changes)),
	}
	for _, c := range changes {
		key := Key(c.s)
		h.rankSeq++
		gen := h.rankSeq
		b.ranks[key] = c.rank
		b.gens[key] = gen
		b.moved = append(b.moved, c.s)
		h.pendingRanks[key] = pendingRank{oldRank: c.s.Rank, rank: c.rank, gen: gen}
		h.patch(c.s, func(x *hostlink.Session) { x.Rank = c.rank })
	}
	return b
}

func (b rankBatch) commit(h *Hub, failed func(error)) {
	h.orderMoved(b.moved, b.ranks, b.gens, failed)
}

func (b rankBatch) revert(h *Hub) {
	for _, m := range b.moved {
		b.revertOne(h, m)
	}
}

func (b rankBatch) revertOne(h *Hub, s hostlink.Session) {
	key := Key(s)
	rank, ok := b.ranks[key]
	if !ok {
		return
	}
	h.clearPendingRank(key, b.gens[key])
	h.revertRank(s, rank, s.Rank)
}

func (h *Hub) reconcilePendingRank(key string, incoming float64) float64 {
	pr, ok := h.pendingRanks[key]
	if !ok {
		return incoming
	}
	if !pr.committed {
		return pr.rank
	}
	if incoming == pr.oldRank && incoming != pr.rank {
		return pr.rank
	}
	delete(h.pendingRanks, key)
	return incoming
}

func (h *Hub) clearPendingRank(key string, gen uint64) {
	if pr, ok := h.pendingRanks[key]; ok && pr.gen == gen {
		delete(h.pendingRanks, key)
	}
}

func (h *Hub) commitPendingRank(key string, gen uint64) {
	if pr, ok := h.pendingRanks[key]; ok && pr.gen == gen {
		pr.committed = true
		h.pendingRanks[key] = pr
	}
}

// entryRankChanges 计算会话 s 进入目标分组（targetPinned 决定置顶区或对话区）开头所需的 Rank 变动：
// 进置顶区放首位；进对话区时，活动会话放首位，已结束会话放最后一个活动会话的下方（无活动会话时即首位）。
// 若当前 Rank 已严格满足落点位置，或目标分组内只有它自己，则返回 nil。
func (h *Hub) entryRankChanges(s hostlink.Session, targetPinned bool) []rankChange {
	return h.batchEntryRankChanges([]hostlink.Session{s}, func(hostlink.Session) bool { return targetPinned })
}

// batchEntryRankChanges 计算一组会话分别进入各自目标分组开头所需的 Rank 变动（同组内保持 list 中的相对顺序）。
func (h *Hub) batchEntryRankChanges(list []hostlink.Session, targetPinned func(hostlink.Session) bool) []rankChange {
	if len(list) == 0 {
		return nil
	}
	v := &h.view
	if !v.fresh {
		v = h.sorted(v.now, v.current)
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

func (h *Hub) orderMoved(moved []hostlink.Session, ranks map[string]float64, gens map[string]uint64, failed func(error)) {
	if len(moved) == 0 {
		return
	}
	h.each(moved, func(ctx context.Context, core *coreapi.Client, s hostlink.Session) error {
		return core.OrderSession(ctx, s.ID, ranks[Key(s)])
	}, func(s hostlink.Session, err error) {
		key := Key(s)
		if err != nil {
			h.clearPendingRank(key, gens[key])
			h.revertRank(s, ranks[key], s.Rank)
			return
		}
		h.commitPendingRank(key, gens[key])
	}, failed)
}

func (h *Hub) revertRank(s hostlink.Session, expected, old float64) {
	h.patch(s, func(x *hostlink.Session) {
		if x.Rank == expected { // 这期间又改过的不动
			x.Rank = old
		}
	})
}

// placement 计算把会话 s 放到目标分组（targetPinned）中 target 上方或下方后的目标组顺序 list、s 在其中的下标 at 与是否跨组。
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

// placeRanks 给 list（挪完的先后）里第 at 行定新位置，返回要改的行：取上下两行的中间，在最上面、最下面时比挨着的大、小 rankGap。
// 算出来分不开（等于邻居）时，从 at 往下挨着的几行在上面那行和再往下第一个分得开的那行之间均匀重排；到底了就在上面那行之下
// 每隔 rankGap 排。一组只有它自己时什么也不改。
func placeRanks(list []hostlink.Session, at int) []rankChange {
	if len(list) < 2 {
		return nil
	}
	var r float64
	switch {
	case at == 0:
		r = list[1].Rank + rankGap
	case at == len(list)-1:
		r = list[at-1].Rank - rankGap
	default:
		r = (list[at-1].Rank + list[at+1].Rank) / 2
	}
	if between(list, at, r) {
		return []rankChange{{list[at], r}}
	}
	return spread(list, at)
}

// between：r 放在 list 的第 at 行，比上面那行小、比下面那行大（没有的那边不算）。
func between(list []hostlink.Session, at int, r float64) bool {
	return (at == 0 || r < list[at-1].Rank) && (at == len(list)-1 || r > list[at+1].Rank)
}

// spread 是 placeRanks 没有余地时的重排：上界 hi 是 at 上面那行（在最上面时是下面那行加 rankGap），从 at 往下一行行加进来，
// 直到在 hi 和下一行（到底了是 hi 往下每行 rankGap）之间均匀排得开。排不开（数太大，加减 rankGap 也分不开）时什么也不改。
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
