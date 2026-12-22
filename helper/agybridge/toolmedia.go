package agybridge

import (
	"encoding/json"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/dzshzx/Zeta/helper/agystore"
	"github.com/dzshzx/Zeta/helper/internal/fsutil"
)

// agy 的 ACP 不带工具读到的图片数据：read_file 读一张图片，完成时只推一句「Showing binary file of type image/...」，
// 图存在会话的 logs/media（agy <= 1.6.0）或 .tempmediaStorage（agy 1.6.1+，按内容哈希命名、同一张图会复用文件名）目录里，
// 由会话记录那一步的 media 字段指过去。桥看媒体目录新写入的文件，并对结果文字表明读到图片的调用按步骤号增量扫描记录，
// 找到它属于哪一步、哪次调用，把图的位置补进那次调用的结果。
//
// 「工具完成」的通知和图、记录行写入磁盘没有固定的先后（agy 1.5.21 实测前后只差几毫秒，两种顺序都有），所以不止在收到通知时查：
// 结果里还没有图的调用先记着，过 mediaRecheckDelay 再查（连查 mediaLookupTries 次），之后每个工具完成、这一轮结束时也查；
// 结果已经发出去的调用配上图时，把带图的结果再发一遍（核心按调用号盖掉先前那份）。

const (
	mediaLookupTries  = 3
	mediaRecheckDelay = 100 * time.Millisecond
	mediaAwaitingMax  = 128
)

type awaitingTool struct {
	callID       string
	tr           *trackedTool
	expectsImage bool
	tries        int
}

// toolMedia 记着会话媒体目录里哪些文件已经看过、哪些还没配上调用、已认领的记录步骤号、
// 轮间基线与轮内扫描各自的 transcript 状态缓存，以及哪些调用还可能等到图。只在事件循环上用。
type toolMedia struct {
	seen            map[string]bool
	unclaimed       map[string]int
	minStep         int
	claimed         map[int]bool
	baselineStat    fsutil.FileStat
	hasBaselineStat bool
	scanStat        fsutil.FileStat
	hasScanStat     bool
	awaiting        []awaitingTool
	rechecks        int
	stopRecheck     func() bool
}

// baseline 把目录里现有的文件和此前已落盘的步骤都算作看过：会话建好或接上、还没发出任何一轮时调用，
// 接着用的旧会话里以前的图和步骤不算新写入的。
// 不能等到第一个工具开始时再记：读文件这类工具从开始到写入磁盘只隔几毫秒，轮到处理「开始」的通知时图可能已经在盘上了。
func (m *toolMedia) baseline(names []string, minStep int, stat fsutil.FileStat, hasStat bool) {
	m.reset()
	m.markSeen(names)
	m.advanceMinStep(minStep)
	m.baselineStat, m.hasBaselineStat = stat, hasStat
}

func (m *toolMedia) markSeen(names []string) {
	m.arrived(names)
	clear(m.unclaimed)
}

func (m *toolMedia) advanceMinStep(step int) {
	if step <= m.minStep {
		return
	}
	m.minStep = step
	for k := range m.claimed {
		if k < step {
			delete(m.claimed, k)
		}
	}
}

func (m *toolMedia) reset() {
	m.stopWaiting()
	*m = toolMedia{}
}

func (m *toolMedia) stopWaiting() {
	if m.stopRecheck != nil {
		m.stopRecheck()
	}
	m.awaiting, m.rechecks, m.stopRecheck = nil, 0, nil
}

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

func (m *toolMedia) await(callID string, tr *trackedTool, expectsImage bool) {
	if len(m.awaiting) >= mediaAwaitingMax {
		m.awaiting = slices.Delete(m.awaiting, 0, len(m.awaiting)-mediaAwaitingMax+1)
	}
	m.awaiting = append(m.awaiting, awaitingTool{callID: callID, tr: tr, expectsImage: expectsImage})
}

func (m *toolMedia) isAwaiting(callID string) bool {
	return slices.ContainsFunc(m.awaiting, func(a awaitingTool) bool { return a.callID == callID })
}

func (m *toolMedia) hasExpectedImage(includeExpired bool, skip map[string]bool) bool {
	for _, a := range m.awaiting {
		if skip[a.callID] {
			continue
		}
		if a.expectsImage && (includeExpired || a.tries < mediaLookupTries) {
			return true
		}
	}
	return false
}

func (m *toolMedia) claim(step agystore.MediaStep, skip map[string]bool) (a awaitingTool, ok bool) {
	best, level := -1, agystore.NoMatch
	for i, a := range m.awaiting {
		if skip[a.callID] {
			continue
		}
		switch l := step.Match(a.tr.name, a.callID, a.tr.rawInput); {
		case l > level:
			best, level = i, l
		case l == agystore.NameOnly && level == agystore.NameOnly:
			if a.expectsImage || !m.awaiting[best].expectsImage {
				best = i
			}
		}
	}
	if best < 0 {
		return awaitingTool{}, false
	}
	a = m.awaiting[best]
	m.awaiting = slices.Delete(m.awaiting, best, best+1)
	if m.claimed == nil {
		m.claimed = map[int]bool{}
	}
	m.claimed[step.StepIndex] = true
	for _, img := range step.Images {
		delete(m.unclaimed, img.Ref)
	}
	return a, true
}

func (m *toolMedia) rechecked() {
	for n, tries := range m.unclaimed {
		if tries+1 >= mediaLookupTries {
			delete(m.unclaimed, n)
		} else {
			m.unclaimed[n] = tries + 1
		}
	}
	kept := m.awaiting[:0]
	for _, a := range m.awaiting {
		if a.expectsImage && a.tries < mediaLookupTries {
			a.tries++
		}
		if a.tries >= mediaLookupTries && toolHasOffloadPlaceholder(a.tr) {
			continue
		}
		kept = append(kept, a)
	}
	clear(m.awaiting[len(kept):])
	m.awaiting = kept
}

func toolHasOffloadPlaceholder(tr *trackedTool) bool {
	if tr == nil {
		return false
	}
	for _, txt := range tr.texts {
		if strings.Contains(txt, "[Resource offloaded to ") {
			return true
		}
	}
	return false
}

func toolExpectsDiskImage(outputText string) bool {
	return strings.Contains(outputText, "Showing binary file of type image/") ||
		strings.Contains(outputText, "[Resource offloaded to ")
}

func applyOffloadedImagesToTool(agyDir, sid string, tr *trackedTool, rawText string) (matched bool, hasUnready bool) {
	cleanText, refs, unready := agystore.ExtractOffloadedStepImages(agyDir, sid, rawText)
	if len(refs) == 0 {
		return false, unready
	}
	for _, ref := range refs {
		if !hasToolImage(tr.images, ref, "", "") {
			tr.images = append(tr.images, toolImage{ref: ref})
		}
	}
	if cleanText == "" {
		tr.texts = nil
	} else {
		tr.texts = []string{cleanText}
	}
	tr.textsCleaned = true
	return true, unready
}

// fillToolImagesFromDisk 在工具完成、结果还没发出时调用：ACP 没带图的，这次调用写出的图已经在盘上就把位置补进 tr.images，
// 还不在就记着并排上复查。图不在这里读：结果里只带位置（同会话记录里读出来的工具结果），界面画到时经 sessions.image 取。
func (b *bridge) fillToolImagesFromDisk(callID string, tr *trackedTool, rawOutput json.RawMessage) {
	if len(tr.images) > 0 {
		return
	}
	outputText := toolResultText(tr, rawOutput)
	hasUnready := false
	if strings.Contains(outputText, "[Resource offloaded to ") {
		var matched bool
		matched, hasUnready = applyOffloadedImagesToTool(b.agyDir, b.SessionID(), tr, outputText)
		if matched && !hasUnready {
			return
		}
	}
	expectsImage := toolExpectsDiskImage(outputText)
	b.media.await(callID, tr, expectsImage)
	if hasUnready {
		if len(b.media.awaiting) > 1 {
			b.claimToolMediaWithSkip(expectsImage, callID)
		}
	} else {
		b.claimToolMedia(expectsImage)
	}
	if (len(tr.images) == 0 || hasUnready) && b.media.isAwaiting(callID) {
		b.media.rechecks = mediaLookupTries
		b.scheduleMediaRecheck()
	}
}

func (b *bridge) claimToolMedia(force bool) {
	b.claimToolMediaWithSkip(force, "")
}

func (b *bridge) claimToolMediaWithSkip(force bool, skipOffloadCallID string) {
	m := &b.media
	sid := b.SessionID()
	// 先直接尝试解析仍在等待的 offload 截图占位行（文件刚刷完时无需等 transcript.jsonl 变更）。
	var unreadyOffload map[string]bool
	markUnready := func(id string) {
		if unreadyOffload == nil {
			unreadyOffload = map[string]bool{}
		}
		unreadyOffload[id] = true
	}
	for i := len(m.awaiting) - 1; i >= 0; i-- {
		a := m.awaiting[i]
		if !force && a.callID == skipOffloadCallID {
			markUnready(a.callID)
			continue
		}
		joined := strings.Join(a.tr.texts, "\n")
		if !strings.Contains(joined, "[Resource offloaded to ") {
			continue
		}
		matched, hasUnready := applyOffloadedImagesToTool(b.agyDir, sid, a.tr, joined)
		if hasUnready {
			markUnready(a.callID)
		}
		if matched {
			if !hasUnready {
				m.awaiting = slices.Delete(m.awaiting, i, i+1)
			}
			if a.tr.done {
				b.emitToolResult("", a.callID, a.tr)
			}
		}
	}
	var skipForScan map[string]bool
	if !force {
		if len(m.awaiting) > 0 && len(unreadyOffload) == len(m.awaiting) {
			return
		}
		skipForScan = unreadyOffload
	}
	hasNewFiles := m.arrived(agystore.MediaFiles(b.agyDir, sid))
	wantsStepScan := m.hasExpectedImage(force, skipForScan)
	if !hasNewFiles && !wantsStepScan {
		return
	}
	st := fsutil.StatFile(agystore.TranscriptPath(b.agyDir, sid))
	if !force && !hasNewFiles && m.hasScanStat && st == m.scanStat {
		return
	}
	var refs []string
	if !wantsStepScan {
		refs = slices.Collect(maps.Keys(m.unclaimed))
	}
	steps, complete := agystore.FindMediaStepsAfter(b.agyDir, sid, refs, m.minStep, m.claimed, wantsStepScan)
	for _, step := range steps {
		a, ok := m.claim(step, skipForScan)
		if !ok {
			continue
		}
		if joined := strings.Join(a.tr.texts, "\n"); strings.Contains(joined, "[Resource offloaded to ") {
			if clean, _, _ := agystore.ExtractOffloadedStepImages(b.agyDir, sid, joined); clean != joined {
				if clean == "" {
					a.tr.texts = nil
				} else {
					a.tr.texts = []string{clean}
				}
			}
		}
		for _, img := range step.Images {
			if !hasToolImage(a.tr.images, img.Ref, "", "") {
				a.tr.images = append(a.tr.images, toolImage{ref: img.Ref})
			}
		}
		if a.tr.done {
			b.emitToolResult("", a.callID, a.tr)
		}
	}
	if wantsStepScan && complete {
		m.scanStat, m.hasScanStat = st, true
	}
}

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
	b.claimToolMedia(false)
	m.rechecked()
	if len(m.awaiting) > 0 {
		b.scheduleMediaRecheck()
	}
}

// beginTurnToolMedia 在新的一轮开始、还没把消息交给 agy 时调用：这时没有等着图的调用的话，盘上还没配上调用的图与步骤
// 都是上一轮结束以后才写入磁盘的，不留给这一轮的调用（再读同一个路径时会配错）。抢占前一轮的那种开始、轮外流开始时不调：
// 那时 agy 可能正有工具在跑，它的图也许已经写入磁盘，算作看过会把它丢掉。
func (b *bridge) beginTurnToolMedia() {
	if m := &b.media; len(m.awaiting) == 0 {
		sid := b.SessionID()
		m.markSeen(agystore.MediaFiles(b.agyDir, sid))
		st := fsutil.StatFile(agystore.TranscriptPath(b.agyDir, sid))
		if !m.hasBaselineStat || st != m.baselineStat {
			maxStep := agystore.MaxTranscriptStepIndex(b.agyDir, sid)
			if maxStep >= 0 || !st.Exists || st.Size == 0 {
				m.advanceMinStep(maxStep + 1)
				m.baselineStat, m.hasBaselineStat = st, true
			}
		}
	}
}

func (b *bridge) settleToolMedia() {
	b.claimToolMedia(true)
	b.media.stopWaiting()
}
