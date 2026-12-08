package agybridge

import (
	"maps"
	"slices"
	"time"

	"github.com/dzshzx/Zeta/helper/agystore"
)

// agy 的 ACP 不带工具读到的图片数据：read_file 读一张图片，完成时只推一句「Showing binary file of type image/png」，
// 图存在会话的 logs/media 目录里，由会话记录那一步的 media 字段指过去。桥看那个目录里新写入的文件，到记录里找它属于哪一步、
// 哪次调用，把图的位置补进那次调用的结果。
//
// 「工具完成」的通知和图、记录行写入磁盘没有固定的先后（agy 1.5.21 实测前后只差几毫秒，两种顺序都有），所以不止在收到通知时查：
// 结果里还没有图的调用先记着，过 mediaRecheckDelay 再查（连查 mediaLookupTries 次），之后每个工具完成、这一轮结束时也查；
// 结果已经发出去的调用配上图时，把带图的结果再发一遍（核心按调用号盖掉先前那份）。

const (
	// mediaLookupTries：工具完成后定时复查这么多次；一个新写入的文件复查这么多次还没配上调用，就不再为它读记录。
	mediaLookupTries = 3
	// mediaRecheckDelay：两次定时复查之间隔多久。
	mediaRecheckDelay = 100 * time.Millisecond
	// mediaAwaitingMax：最多记着这么多次还没有图的调用，再多时不再等最早的。
	mediaAwaitingMax = 32
)

// awaitingTool 是一次已经完成（或正在收尾）、结果里还没有图的调用。
type awaitingTool struct {
	callID string
	tr     *trackedTool
}

// toolMedia 记着会话 logs/media 目录里哪些文件已经看过、哪些还没配上调用，和哪些调用还可能等到图。只在事件循环上用。
type toolMedia struct {
	seen        map[string]bool
	unclaimed   map[string]int // 新写入、还没配上调用的文件 -> 定时复查时已经为它查过几次
	awaiting    []awaitingTool // 按完成的先后
	rechecks    int            // 还要定时复查几次
	stopRecheck func() bool    // 排着的那次复查；没排时是 nil
}

// baseline 把目录里现有的文件都算作看过：会话建好或接上、还没发出任何一轮时调用，接着用的旧会话里以前的图不算新写入的。
// 不能等到第一个工具开始时再记：读文件这类工具从开始到写入磁盘只隔几毫秒，轮到处理「开始」的通知时图可能已经在盘上了。
func (m *toolMedia) baseline(names []string) {
	m.reset()
	m.markSeen(names)
}

// markSeen 把 names 都算作看过：其中新出现的也不等着配调用。
func (m *toolMedia) markSeen(names []string) {
	m.arrived(names)
	clear(m.unclaimed)
}

// reset 忘掉全部状态并撤掉排着的复查：会话结束或换了会话时调用。
func (m *toolMedia) reset() {
	m.stopWaiting()
	*m = toolMedia{}
}

// stopWaiting 不再等图：撤掉排着的复查，忘掉等着图的调用。看过哪些文件照旧记着。
func (m *toolMedia) stopWaiting() {
	if m.stopRecheck != nil {
		m.stopRecheck()
	}
	m.awaiting, m.rechecks, m.stopRecheck = nil, 0, nil
}

// arrived 记下 names 里新出现的文件，报告现在有没有还没配上调用的。
func (m *toolMedia) arrived(names []string) bool {
	if m.seen == nil {
		m.seen, m.unclaimed = map[string]bool{}, map[string]int{}
	}
	for _, n := range names {
		if !m.seen[n] {
			m.seen[n], m.unclaimed[n] = true, 0
		}
	}
	return len(m.unclaimed) > 0
}

// await 记下一次结果里还没有图的调用。
func (m *toolMedia) await(callID string, tr *trackedTool) {
	if len(m.awaiting) >= mediaAwaitingMax {
		m.awaiting = slices.Delete(m.awaiting, 0, len(m.awaiting)-mediaAwaitingMax+1)
	}
	m.awaiting = append(m.awaiting, awaitingTool{callID: callID, tr: tr})
}

// claim 把 step 配给等着图的调用里最对得上的一次并返回它；图不再算没配上的。没有对得上的调用时 ok 为假。
// 把握一样时：入参对得上的取最早的一次（几次读同一个路径，图按先后配）；只有工具名对得上的取最近的一次
// （图刚写入磁盘，多半是刚完成的那次调用的）。
func (m *toolMedia) claim(step agystore.MediaStep) (a awaitingTool, ok bool) {
	best, level := -1, agystore.NoMatch
	for i, a := range m.awaiting {
		switch l := step.Match(a.tr.name, a.callID, a.tr.rawInput); {
		case l > level:
			best, level = i, l
		case l == agystore.NameOnly && level == agystore.NameOnly:
			best = i // 只比得了工具名的，取最近的一次
		}
	}
	if best < 0 {
		return awaitingTool{}, false
	}
	a = m.awaiting[best]
	m.awaiting = slices.Delete(m.awaiting, best, best+1)
	for _, img := range step.Images {
		delete(m.unclaimed, img.Name)
	}
	return a, true
}

// rechecked 给还没配上调用的文件各记一次定时复查，查够 mediaLookupTries 次的不再等。
func (m *toolMedia) rechecked() {
	for n, tries := range m.unclaimed {
		if tries+1 >= mediaLookupTries {
			delete(m.unclaimed, n)
		} else {
			m.unclaimed[n] = tries + 1
		}
	}
}

// fillToolImagesFromDisk 在工具完成、结果还没发出时调用：ACP 没带图的，这次调用写出的图已经在盘上就把位置补进 tr.images，
// 还不在就记着并排上复查。图不在这里读：结果里只带位置（同会话记录里读出来的工具结果），界面画到时经 sessions.image 取。
func (b *bridge) fillToolImagesFromDisk(callID string, tr *trackedTool) {
	if len(tr.images) > 0 {
		return
	}
	b.media.await(callID, tr)
	b.claimToolMedia()
	if len(tr.images) == 0 {
		b.media.rechecks = mediaLookupTries
		b.scheduleMediaRecheck()
	}
}

// claimToolMedia 看 logs/media 里有没有新写入的文件，有就到记录里找它们各属于哪一步，配给等着图的调用；
// 配上的调用结果已经发出去时，把带图的结果再发一遍。
func (b *bridge) claimToolMedia() {
	m := &b.media
	sid := b.SessionID()
	if !m.arrived(agystore.MediaFiles(b.agyDir, sid)) {
		return
	}
	names := slices.Sorted(maps.Keys(m.unclaimed))
	for _, step := range agystore.FindMediaSteps(b.agyDir, sid, names) {
		a, ok := m.claim(step)
		if !ok {
			continue
		}
		for _, img := range step.Images {
			a.tr.images = append(a.tr.images, toolImage{ref: img.Ref})
		}
		if a.tr.done {
			b.emitToolResult(a.callID, a.tr)
		}
	}
}

// scheduleMediaRecheck 排一次定时复查；已经排着、或复查次数用完时不排。
func (b *bridge) scheduleMediaRecheck() {
	m := &b.media
	if m.stopRecheck != nil || m.rechecks <= 0 {
		return
	}
	m.stopRecheck = b.afterOnLoop(timerMediaRecheck, mediaRecheckDelay, b.onMediaRecheck)
}

func (b *bridge) onMediaRecheck() {
	m := &b.media
	if m.stopRecheck == nil || b.Closing.Load() {
		return
	}
	m.stopRecheck = nil
	m.rechecks--
	b.claimToolMedia()
	m.rechecked()
	if len(m.awaiting) > 0 {
		b.scheduleMediaRecheck()
	}
}

// beginTurnToolMedia 在新的一轮开始、还没把消息交给 agy 时调用：这时没有等着图的调用的话，盘上还没配上调用的图都是上一轮
// 结束以后才写入磁盘的，不留给这一轮的调用（再读同一个路径时会配错）。抢占前一轮的那种开始、轮外流开始时不调：
// 那时 agy 可能正有工具在跑，它的图也许已经写入磁盘，算作看过会把它丢掉。
func (b *bridge) beginTurnToolMedia() {
	if m := &b.media; len(m.awaiting) == 0 {
		m.markSeen(agystore.MediaFiles(b.agyDir, b.SessionID()))
	}
}

// settleToolMedia 在一轮结束、发 result 之前调用：最后查一次，之后不再等这一轮里的调用。
func (b *bridge) settleToolMedia() {
	b.claimToolMedia()
	b.media.stopWaiting()
}
