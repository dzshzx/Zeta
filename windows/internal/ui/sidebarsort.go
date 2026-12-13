package ui

import (
	"math"
	"slices"
	"time"

	"github.com/dzshzx/Zeta/client/hostlink"
	"github.com/dzshzx/Zeta/hub"
	"github.com/dzshzx/Zeta/windows/internal/locales"
	"github.com/dzshzx/Zeta/windows/internal/ui/widget"
	"github.com/egoist/mygo/ui"
)

// 侧栏的全局手动排序拖动（与移动端 SessionReorderState 对齐，排法在 hub/order.go）：
// 列表固定分「置顶 / 对话」两组，按 Rank 降序（新会话默认在最上面），常态下用鼠标左键按住一行拖动超过阈值即进入重排：
// 原行在列表里保留透明占位，被拖会话以浮起卡片跟随指针移动；其他行按连续纵坐标实时让位（配合 ListState.MoveAnimation 平滑过渡），
// 支持同组换位、跨组拖进置顶区或拖回对话区，拖近列表顶/底边缘时自动滚动；松手即按预览位置提交，按 Esc 或取消按下则还原。

const (
	sortPinnedHeaderKey = "group:pinned"
	sortChatsHeaderKey  = "group:chats"

	sortRowMarginY     float32 = 2   // sessionRow 上下 Margin(2, 10)
	sortDefaultRowH    float32 = 52  // sessionRow MinHeight(52)
	sortDefaultHeaderH float32 = 28  // 首组标题默认高度（sectionTopPadding(true)=6 + 字高 + 4）
	sortHeaderDeltaH   float32 = 10  // 非首组与首组标题的顶部间距差（16 - 6）
	sortDragThreshold  float32 = 4   // 移动超过 4 DIP 才算拖动，否则视为单击
	sortEdgeScrollZone float32 = 48  // 距列表上下边缘 48 DIP 内触发自动滚动
	sortEdgeScrollMaxV float32 = 420 // 边缘自动滚动最高速度（DIP/s）
	sortEdgeMaxStep    float32 = 18  // 单帧最大自动滚动步长（DIP）
	sortEdgeScrollTick         = 16 * time.Millisecond
	sortDragScale      float32 = 1.02
)

var sidebarMoveAnim = ui.Smooth

type sortRect struct {
	top    float32
	bottom float32
}

type sortHit struct {
	key    string
	pinned bool
	index  int
	rect   sortRect
}

type sortLayout struct {
	chatsHeader sortRect
	hasChatsHdr bool
	sessions    []sortHit
	byKey       map[string]sortRect
}

type sidebarSort struct {
	scroll   ui.ScrollState
	listRect ui.Rect

	// 实测高度缓存（来自 LayoutBounds().H，不受 MoveAnimation 垂直滑行偏移干扰），
	// 用于在动画滑行期间也能按 previewKeys + scroll.Y 瞬间算出无漂移的稳定槽位坐标。
	rowHeights   map[string]float32
	defaultRowH  float32
	headerFirstH float32
	headerRestH  float32
	prefixH      float32 // 列表顶部额外行（如 problem 横幅）的总高度

	// pending：主鼠标键按在某行上但位移尚未超过阈值。
	pending    bool
	pendingKey string
	pendingDX  float32
	pendingDY  float32

	// active：已正式进入拖拽重排态。
	active        bool
	session       hostlink.Session
	key           string
	origPinned    bool
	origIndex     int
	curPinned     bool
	curIndex      int
	previewPinned []hostlink.Session
	previewChats  []hostlink.Session
	sourcePinned  []hostlink.Session
	sourceChats   []hostlink.Session
	allKeys       map[string]bool
	previewKeys   []string
	pinnedIndex   map[string]int
	chatsIndex    map[string]int

	pointerY    float32 // 指针相对列表容器顶部的纵坐标
	grabOffsetY float32 // 按下点相对被拖行顶部的纵坐标
	rowHeight   float32 // 被拖行高度
	lastTick    time.Time

	dragMoved     bool
	finishPending bool
	activeSeen    bool
	suppressClick string
}

func (a *App) canDrag() bool {
	return !a.ops.selecting()
}

func groupHeaderKey(kind hub.SessionGroupKind) string {
	if kind == hub.GroupPinned {
		return sortPinnedHeaderKey
	}
	return sortChatsHeaderKey
}

func (s *sidebarSort) dragging() bool { return s.active }

func (s *sidebarSort) isDragging(key string) bool { return s.active && s.key == key }

func (s *sidebarSort) beginFrame(listRect ui.Rect) {
	s.listRect = listRect
	if s.rowHeights == nil {
		s.rowHeights = map[string]float32{}
	}
	s.prefixH = 0
	s.dragMoved = false
	s.finishPending = false
	s.activeSeen = false
	s.suppressClick = ""
}

func (s *sidebarSort) recordPrefixHeight(h float32) {
	if h > 0 {
		s.prefixH += h
	}
}

func (s *sidebarSort) recordHeaderHeight(first bool, h float32) {
	if h <= 0 {
		return
	}
	if first {
		s.headerFirstH = h
	} else {
		s.headerRestH = h
	}
}

func (s *sidebarSort) recordRowHeight(key string, h float32) {
	if h <= 0 {
		return
	}
	s.rowHeights[key] = h
	if s.defaultRowH <= 0 {
		s.defaultRowH = h
	}
}

func (s *sidebarSort) headerHeight(first bool) float32 {
	if first {
		if s.headerFirstH > 0 {
			return s.headerFirstH
		}
		if s.headerRestH > sortHeaderDeltaH {
			return s.headerRestH - sortHeaderDeltaH
		}
		return sortDefaultHeaderH
	}
	if s.headerRestH > 0 {
		return s.headerRestH
	}
	if s.headerFirstH > 0 {
		return s.headerFirstH + sortHeaderDeltaH
	}
	return sortDefaultHeaderH + sortHeaderDeltaH
}

func (s *sidebarSort) sessionHeight(key string) float32 {
	if h := s.rowHeights[key]; h > 0 {
		return h
	}
	if s.defaultRowH > 0 {
		return s.defaultRowH
	}
	return sortDefaultRowH
}

func (s *sidebarSort) syncGroups(groups []hub.SessionGroup) {
	var pinned, chats []hostlink.Session
	for _, g := range groups {
		switch g.Kind {
		case hub.GroupPinned:
			pinned = g.Sessions
		default:
			chats = g.Sessions
		}
	}
	s.sourcePinned = pinned
	s.sourceChats = chats
	if !s.active {
		return
	}
	// 拖动期间若外部增删会话导致成员集合变化，安全取消拖动避免越界；仅字段更新则同步快照。
	if len(pinned)+len(chats) != len(s.allKeys) {
		s.cancel()
		return
	}
	byKey := make(map[string]hostlink.Session, len(s.allKeys))
	for _, item := range pinned {
		k := hub.Key(item)
		if !s.allKeys[k] {
			s.cancel()
			return
		}
		byKey[k] = item
	}
	for _, item := range chats {
		k := hub.Key(item)
		if !s.allKeys[k] {
			s.cancel()
			return
		}
		byKey[k] = item
	}
	for i, item := range s.previewPinned {
		if latest, ok := byKey[hub.Key(item)]; ok {
			s.previewPinned[i] = latest
		}
	}
	for i, item := range s.previewChats {
		if latest, ok := byKey[hub.Key(item)]; ok {
			s.previewChats[i] = latest
		}
	}
	if latest, ok := byKey[s.key]; ok {
		s.session = latest
	}
}

func (s *sidebarSort) displayGroups(source []hub.SessionGroup) []hub.SessionGroup {
	if !s.active {
		return source
	}
	out := make([]hub.SessionGroup, 0, 2)
	if len(s.previewPinned) > 0 {
		out = append(out, hub.SessionGroup{Kind: hub.GroupPinned, Sessions: s.previewPinned})
	}
	if len(s.previewChats) > 0 {
		out = append(out, hub.SessionGroup{Kind: hub.GroupChats, Sessions: s.previewChats})
	}
	return out
}

// trackRow 挂在每条可拖动的会话行上，驱动按下、越阈值起拖、移动、释放与取消的状态流转。
func (s *sidebarSort) trackRow(row ui.Element, item hostlink.Session, pinned bool) {
	key := hub.Key(item)
	dx, dy, held := row.Dragged()
	canceled := row.PressCanceled()
	rb := row.LayoutBounds()
	s.recordRowHeight(key, rb.H)

	if s.active && s.key == key {
		s.activeSeen = true
		if rb.H > 0 {
			s.rowHeight = rb.H
		}
		switch {
		case canceled:
			s.cancel()
		case held:
			if dy != 0 {
				s.pointerY += dy
				s.dragMoved = true
			}
		default:
			// 松手：屏蔽本帧同一行的 Clicked，并在列表构建完成后提交。
			s.suppressClick = key
			s.finishPending = true
		}
		return
	}

	if s.active {
		return
	}

	if s.pending && s.pendingKey == key {
		s.activeSeen = true
		switch {
		case canceled || !held:
			s.clearPending()
		default:
			s.pendingDX += dx
			s.pendingDY += dy
			if dy != 0 {
				s.pointerY += dy
			}
			if s.pendingDX*s.pendingDX+s.pendingDY*s.pendingDY >= sortDragThreshold*sortDragThreshold {
				if s.startActive(item, pinned, rb) {
					s.dragMoved = true
				} else {
					s.clearPending()
				}
			}
		}
		return
	}

	if !held || s.pending || item.ID == "" {
		return
	}

	// 新按下某一行：根据当前局部指针与本帧位移反推按下瞬间的 grabOffsetY。
	_, py, _ := row.PointerPosition()
	grabY := py - dy
	if rb.H > 0 {
		grabY = clampFloat(grabY, 0, rb.H)
	}
	s.pending = true
	s.pendingKey = key
	s.pendingDX = dx
	s.pendingDY = dy
	s.grabOffsetY = grabY
	s.rowHeight = rb.H
	s.pointerY = (rb.Y - s.listRect.Y) + py
	s.activeSeen = true
	if s.pendingDX*s.pendingDX+s.pendingDY*s.pendingDY >= sortDragThreshold*sortDragThreshold {
		if s.startActive(item, pinned, rb) {
			s.dragMoved = true
		} else {
			s.clearPending()
		}
	}
}

func (s *sidebarSort) startActive(item hostlink.Session, pinned bool, rb ui.Rect) bool {
	group := s.sourceChats
	if pinned {
		group = s.sourcePinned
	}
	key := hub.Key(item)
	idx := slices.IndexFunc(group, func(x hostlink.Session) bool { return hub.Key(x) == key })
	if idx < 0 {
		return false
	}
	s.clearPending()
	s.active = true
	s.session = item
	s.key = key
	s.origPinned = pinned
	s.origIndex = idx
	s.curPinned = pinned
	s.curIndex = idx
	s.previewPinned = slices.Clone(s.sourcePinned)
	s.previewChats = slices.Clone(s.sourceChats)
	s.allKeys = make(map[string]bool, len(s.sourcePinned)+len(s.sourceChats))
	for _, x := range s.sourcePinned {
		s.allKeys[hub.Key(x)] = true
	}
	for _, x := range s.sourceChats {
		s.allKeys[hub.Key(x)] = true
	}
	if rb.H > 0 {
		s.rowHeight = rb.H
	}
	s.lastTick = time.Time{}
	s.rebuildPreviewMeta()
	return true
}

func (s *sidebarSort) clearPending() {
	s.pending = false
	s.pendingKey = ""
	s.pendingDX = 0
	s.pendingDY = 0
}

func (s *sidebarSort) cancel() {
	s.clearPending()
	s.active = false
	s.session = hostlink.Session{}
	s.key = ""
	s.origPinned = false
	s.origIndex = -1
	s.curPinned = false
	s.curIndex = -1
	s.previewPinned = nil
	s.previewChats = nil
	s.allKeys = nil
	s.previewKeys = nil
	s.pinnedIndex = nil
	s.chatsIndex = nil
	s.pointerY = 0
	s.grabOffsetY = 0
	s.rowHeight = 0
	s.lastTick = time.Time{}
	s.dragMoved = false
	s.finishPending = false
}

// afterList 在 ui.List 完成本帧所有可见行构建后执行：处理边缘自动滚动、更新实时槽位、提交释放或清场。
func (s *sidebarSort) afterList(c *ui.Context, a *App) {
	if s.pending && !s.activeSeen {
		s.clearPending()
	}
	if !s.active {
		return
	}
	if !s.activeSeen {
		s.cancel()
		return
	}
	if s.finishPending {
		s.updatePlacement()
		s.finish(a)
		return
	}
	scrolled := s.stepEdgeScroll(c)
	if s.dragMoved || scrolled {
		if s.updatePlacement() {
			c.Invalidate()
		}
	}
}

func (s *sidebarSort) stepEdgeScroll(c *ui.Context) bool {
	if s.listRect.H <= 0 || s.scroll.MaxY <= 0 {
		s.lastTick = time.Time{}
		return false
	}
	zone := min(sortEdgeScrollZone, s.listRect.H/3)
	if zone <= 0 {
		return false
	}
	topGap := zone - s.pointerY
	bottomGap := s.pointerY - (s.listRect.H - zone)
	var dir float32
	switch {
	case topGap > 0 && s.scroll.Y > 0:
		dir = -clampFloat(topGap/zone, 0, 1)
	case bottomGap > 0 && s.scroll.Y < s.scroll.MaxY:
		dir = clampFloat(bottomGap/zone, 0, 1)
	default:
		s.lastTick = time.Time{}
		return false
	}
	now := c.Now()
	dt := float32(1.0 / 60.0)
	if !s.lastTick.IsZero() {
		if elapsed := float32(now.Sub(s.lastTick).Seconds()); elapsed > 0 && elapsed < 0.25 {
			dt = elapsed
		}
	}
	s.lastTick = now
	step := dir * sortEdgeScrollMaxV * dt
	step = clampFloat(step, -sortEdgeMaxStep, sortEdgeMaxStep)
	nextY := clampFloat(s.scroll.Y+step, 0, s.scroll.MaxY)
	if math.Abs(float64(nextY-s.scroll.Y)) < 0.25 {
		return false
	}
	s.scroll.Y = nextY
	c.After(sortEdgeScrollTick)
	return true
}

func (s *sidebarSort) finish(a *App) {
	active := s.session
	wasPinned, wasIndex := s.origPinned, s.origIndex
	finalPinned, finalIndex := s.curPinned, s.curIndex
	var finalGroup []hostlink.Session
	if finalPinned {
		finalGroup = slices.Clone(s.previewPinned)
	} else {
		finalGroup = slices.Clone(s.previewChats)
	}
	s.cancel()
	if finalPinned == wasPinned && finalIndex == wasIndex {
		return
	}
	activeKey := hub.Key(active)
	others := make([]hostlink.Session, 0, len(finalGroup))
	for _, x := range finalGroup {
		if hub.Key(x) != activeKey {
			others = append(others, x)
		}
	}
	failed := a.failed(locales.SessionMoveFailed())
	switch {
	case len(others) == 0:
		a.hub.Move(active, nil, finalPinned, false, failed)
	case finalIndex <= 0:
		anchor := others[0]
		a.hub.Move(active, &anchor, finalPinned, false, failed)
	default:
		anchor := others[min(finalIndex-1, len(others)-1)]
		a.hub.Move(active, &anchor, finalPinned, true, failed)
	}
}

// slotLayout 基于 previewKeys、scroll.Y 与各行实测高度计算每个槽位的逻辑纵坐标区间，
// 不受 ListState.MoveAnimation 视觉滑行偏移影响，高速连续拖曳时零卡顿、零漂移。
func (s *sidebarSort) slotLayout() sortLayout {
	layout := sortLayout{
		sessions: make([]sortHit, 0, len(s.previewPinned)+len(s.previewChats)),
		byKey:    make(map[string]sortRect, len(s.previewKeys)),
	}
	y := s.prefixH - s.scroll.Y
	for _, k := range s.previewKeys {
		switch k {
		case sortPinnedHeaderKey:
			h := s.headerHeight(true)
			layout.byKey[k] = sortRect{top: y, bottom: y + h}
			y += h
		case sortChatsHeaderKey:
			h := s.headerHeight(len(s.previewPinned) == 0)
			r := sortRect{top: y, bottom: y + h}
			layout.chatsHeader = r
			layout.hasChatsHdr = true
			layout.byKey[k] = r
			y += h
		default:
			h := s.sessionHeight(k)
			r := sortRect{top: y + sortRowMarginY, bottom: y + sortRowMarginY + h}
			layout.byKey[k] = r
			if idx, ok := s.pinnedIndex[k]; ok {
				layout.sessions = append(layout.sessions, sortHit{key: k, pinned: true, index: idx, rect: r})
			} else if idx, ok := s.chatsIndex[k]; ok {
				layout.sessions = append(layout.sessions, sortHit{key: k, pinned: false, index: idx, rect: r})
			}
			y += h + 2*sortRowMarginY
		}
	}
	return layout
}

// updatePlacement 根据当前连续指针纵坐标更新实时预览位置，返回是否修改了预览顺序。
func (s *sidebarSort) updatePlacement() bool {
	layout := s.slotLayout()
	y := s.pointerY
	switch {
	case !s.curPinned && s.shouldPinAbove(layout, y):
		return s.moveActiveTo(true, len(s.previewPinned))
	case s.curPinned && s.shouldUnpinBelow(layout, y):
		return s.moveActiveTo(false, 0)
	default:
		hit, ok := s.findHitSession(layout, y)
		if !ok {
			return false
		}
		return s.placeOnHit(hit, y)
	}
}

func (s *sidebarSort) shouldPinAbove(layout sortLayout, y float32) bool {
	if !layout.hasChatsHdr {
		return false
	}
	hdr := layout.chatsHeader
	threshold := float32(0.45)
	if len(s.previewPinned) == 0 {
		threshold = 0.75
	}
	return y < hdr.top+(hdr.bottom-hdr.top)*threshold
}

func (s *sidebarSort) shouldUnpinBelow(layout sortLayout, y float32) bool {
	if len(s.previewChats) > 0 {
		if !layout.hasChatsHdr {
			return false
		}
		hdr := layout.chatsHeader
		return y > hdr.top+(hdr.bottom-hdr.top)*0.75
	}
	if len(s.previewPinned) == 0 {
		return false
	}
	lastKey := hub.Key(s.previewPinned[len(s.previewPinned)-1])
	last, ok := layout.byKey[lastKey]
	if !ok {
		return false
	}
	return y > last.top+(last.bottom-last.top)*1.15
}

func (s *sidebarSort) findHitSession(layout sortLayout, y float32) (sortHit, bool) {
	// 指针正落在被拖项自身占位槽位内，保持当前位置，不抖动。
	if self, ok := layout.byKey[s.key]; ok && y >= self.top && y <= self.bottom {
		return sortHit{}, false
	}
	sessions := layout.sessions
	if len(sessions) == 0 {
		return sortHit{}, false
	}
	for _, hit := range sessions {
		if hit.key != s.key && y >= hit.rect.top && y <= hit.rect.bottom {
			return hit, true
		}
	}
	// 上下边界兜底：拖到首项上方或末项下方时不丢落点。
	if first := sessions[0]; first.key != s.key && y < first.rect.top {
		return first, true
	}
	if last := sessions[len(sessions)-1]; last.key != s.key && y > last.rect.bottom {
		return last, true
	}
	// 落在两行之间的缝隙中：相邻行若含自身占位则保持原位，否则吸附至更近的一行避免丢落点。
	for i := 0; i+1 < len(sessions); i++ {
		above, below := sessions[i], sessions[i+1]
		if y > above.rect.bottom && y < below.rect.top {
			if above.key == s.key || below.key == s.key {
				return sortHit{}, false
			}
			if y-above.rect.bottom <= below.rect.top-y {
				return above, true
			}
			return below, true
		}
	}
	return sortHit{}, false
}

func (s *sidebarSort) placeOnHit(hit sortHit, y float32) bool {
	mid := (hit.rect.top + hit.rect.bottom) / 2
	if hit.pinned == s.curPinned {
		var targetIndex int
		if hit.index > s.curIndex {
			if y >= mid {
				targetIndex = hit.index
			} else {
				targetIndex = hit.index - 1
			}
		} else {
			if y <= mid {
				targetIndex = hit.index
			} else {
				targetIndex = hit.index + 1
			}
		}
		if targetIndex == s.curIndex {
			return false
		}
		return s.moveActiveTo(hit.pinned, targetIndex)
	}
	insertAt := hit.index
	if y >= mid {
		insertAt = hit.index + 1
	}
	return s.moveActiveTo(hit.pinned, insertAt)
}

func (s *sidebarSort) moveActiveTo(targetPinned bool, targetIndex int) bool {
	var dst []hostlink.Session
	if targetPinned {
		dst = slices.Clone(s.previewPinned)
	} else {
		dst = slices.Clone(s.previewChats)
	}
	if s.curPinned == targetPinned {
		dst = removeByKey(dst, s.key)
	} else {
		if s.curPinned {
			s.previewPinned = removeByKey(slices.Clone(s.previewPinned), s.key)
		} else {
			s.previewChats = removeByKey(slices.Clone(s.previewChats), s.key)
		}
	}
	clamped := max(0, min(targetIndex, len(dst)))
	if targetPinned == s.curPinned && clamped == s.curIndex {
		return false
	}
	dst = slices.Insert(dst, clamped, s.session)
	if targetPinned {
		s.previewPinned = dst
	} else {
		s.previewChats = dst
	}
	s.curPinned = targetPinned
	s.curIndex = clamped
	s.rebuildPreviewMeta()
	return true
}

func removeByKey(list []hostlink.Session, key string) []hostlink.Session {
	return slices.DeleteFunc(list, func(x hostlink.Session) bool { return hub.Key(x) == key })
}

func (s *sidebarSort) rebuildPreviewMeta() {
	keys := make([]string, 0, len(s.previewPinned)+len(s.previewChats)+2)
	pinMap := make(map[string]int, len(s.previewPinned))
	if len(s.previewPinned) > 0 {
		keys = append(keys, sortPinnedHeaderKey)
		for i, x := range s.previewPinned {
			k := hub.Key(x)
			keys = append(keys, k)
			pinMap[k] = i
		}
	}
	chatMap := make(map[string]int, len(s.previewChats))
	if len(s.previewChats) > 0 {
		keys = append(keys, sortChatsHeaderKey)
		for i, x := range s.previewChats {
			k := hub.Key(x)
			keys = append(keys, k)
			chatMap[k] = i
		}
	}
	s.previewKeys = keys
	s.pinnedIndex = pinMap
	s.chatsIndex = chatMap
}

func (s *sidebarSort) floatingTopY() float32 {
	top := s.pointerY - s.grabOffsetY
	minTop := sortRowMarginY
	// 列表停在最顶上时，为首组标题（「置顶」或「对话」）留出空间，避免浮起卡片盖住分组标题，
	// 拖进置顶区时可一眼看到「置顶」字样与正下方的浮起卡片（对齐移动端 headerReservePx）。
	if s.scroll.Y <= 0.5 {
		minTop = max(minTop, s.prefixH+s.headerHeight(true)+sortRowMarginY+2)
	}
	if s.listRect.H <= 0 {
		return max(minTop, top)
	}
	rowH := s.rowHeight
	if rowH <= 0 {
		rowH = sortDefaultRowH
	}
	maxTop := max(minTop, s.listRect.H-rowH-sortRowMarginY)
	return clampFloat(top, minTop, maxTop)
}

func (a *App) groupTitle(c *ui.Context, kind hub.SessionGroupKind, title string, first, movable bool) {
	header := ui.Box(c.Key(groupHeaderKey(kind))).Margin(0, 10).Padding(sectionTopPadding(first), 10, 4, 10)
	if movable {
		a.sort.recordHeaderHeight(first, header.LayoutBounds().H)
	}
	header.Children(func() {
		widget.SectionHeading(c, title)
	})
}

func (a *App) draggedSessionOverlay(c *ui.Context) {
	if !a.sort.active {
		return
	}
	k := widget.Of(c)
	s := a.sort.session
	current := a.showing(s)
	st := a.rowStatus(s, current)
	draft, hasDraft := a.chat.RowDraft(s)
	place := a.place(s, false)
	titleWeight := 0
	if current {
		titleWeight = widget.Bold
	}
	overlay := ui.Box(c.Key("drag-overlay")).Absolute().Left(0).Right(0).Top(a.sort.floatingTopY()).PassThrough()
	overlay.Children(func() {
		card := ui.Row(c.Key("drag-card")).Margin(0, 10).MinHeight(52).Padding(7, 8, 7, 10).Gap(10).
			AlignItems(ui.Center).Scale(sortDragScale, sortDragScale).PassThrough()
		widget.Shadow(widget.Surface{Shape: widget.ShapeRow, Fill: k.Selected, Edge: k.PopupEdge}.Paint(card), k)
		card.Children(func() {
			a.sessionRowBody(c, s, "", "", place, draft, hasDraft, titleWeight, st, false, false, false, false, false, false)
		})
	})
}

func clampFloat(v, lo, hi float32) float32 {
	return max(lo, min(v, hi))
}
