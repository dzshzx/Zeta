package ui

import (
	"fmt"
	"math"
	"slices"
	"time"

	"github.com/dzshzx/Zeta/client/hostlink"
	"github.com/dzshzx/Zeta/hub"
	"github.com/dzshzx/Zeta/windows/internal/locales"
	"github.com/dzshzx/Zeta/windows/internal/ui/viewstate"
	"github.com/dzshzx/Zeta/windows/internal/ui/widget"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// 侧栏的全局手动排序拖动（与移动端 SessionReorderState 对齐，排法在 hub/order.go）：
// 列表固定分「置顶 / 对话」两组，按 Rank 降序（新会话默认在最上面），常态下用鼠标左键按住一行拖动超过阈值即进入重排：
// 原行在列表里保留透明占位，被拖会话以浮起卡片跟随指针移动；其他行按连续纵坐标实时让位（配合 ListElement.MoveAnimation 平滑过渡），
// 支持同组换位、跨组拖进置顶区或拖回对话区，拖近列表顶/底边缘时自动滚动；松手即按预览位置提交，按 Esc 或取消按下则还原。

const (
	sortPinnedHeaderKey = "group:pinned"
	sortChatsHeaderKey  = "group:chats"

	sortRowMarginY     float32 = 1   // 会话行上下各留的间距
	sortDefaultRowH    float32 = 34  // 会话行最小高度，未测量时也按这个高度估算
	sortDefaultHeaderH float32 = 28  // 首组标题默认高度（sectionTopPadding(true)=6 + 字高 + 4）
	sortHeaderDeltaH   float32 = 4   // 非首组比首组多出的顶部间距
	sortDragThreshold  float32 = 4   // 移动超过 4 DIP 才算拖动，否则视为单击
	sortEdgeScrollZone float32 = 48  // 距列表上下边缘 48 DIP 内触发自动滚动
	sortEdgeScrollMaxV float32 = 420 // 边缘自动滚动最高速度（DIP/s）
	sortEdgeMaxStep    float32 = 18  // 单帧最大自动滚动步长（DIP）
	sortEdgeScrollTick         = 16 * time.Millisecond
	sortDragScale      float32 = 1.02
	sortRowCacheSlack          = 64 // rowHeights 超出当前可见总会话数 + 64 时裁剪陈旧键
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
	chatsHeader   sortRect
	hasChatsHdr   bool
	self          sortRect
	hasSelf       bool
	lastPinned    sortRect
	hasLastPinned bool
	sessions      []sortHit
}

type sidebarSort struct {
	scroll     *ui.ScrollState
	list       ui.Element
	stopScroll func()
	listRect   ui.Rect

	// 实测高度缓存（来自 LayoutBounds().H，不受 MoveAnimation 垂直滑行偏移干扰），
	// 用于在动画滑行期间也能按预览顺序 + scroll.Y 瞬间算出无漂移的稳定槽位坐标。
	rowHeights   map[string]float32
	defaultRowH  float32
	headerFirstH float32
	headerRestH  float32
	hasPrefix    bool    // 当前分组列表顶部是否存在额外行（如 problem 横幅）
	prefixCacheH float32 // 最近实测到的前置行高度（滚出虚拟列表视口后仍保持有效）

	// 当前列表视图范围，起拖时快照到 viewAllHosts/viewBackend，切设备时自动取消拖动。
	latestAllHosts bool
	latestBackend  string
	viewAllHosts   bool
	viewBackend    string

	// pendingKey 是主鼠标键按下且位移尚未超过阈值的行。
	pendingKey string
	pressAt    ui.Point
	pressY     float32 // 按下位置在列表布局中的纵坐标，不包含正在滑行的位移

	// active：已正式进入拖拽重排态。
	active            bool
	session           hostlink.Session
	key               string
	origPinned        bool
	origIndex         int
	curPinned         bool
	curIndex          int
	previewPinned     []hostlink.Session
	previewChats      []hostlink.Session
	previewPinnedKeys []string
	previewChatsKeys  []string
	sourcePinned      []hostlink.Session
	sourceChats       []hostlink.Session
	allKeys           map[string]bool
	syncByKey         map[string]hostlink.Session
	layoutSessions    []sortHit

	pointerY    float32 // 指针相对列表容器顶部的纵坐标
	grabOffsetY float32 // 按下点相对被拖行顶部的纵坐标
	rowHeight   float32 // 被拖行高度
	lastTick    time.Time

	suppressClick string
	// dismissedKey 记录被 Esc 或外部刷新强制取消时仍按住的行 key：
	// 在该物理按压松手或系统取消前忽略其后续移动，松手时拦截误点击。
	dismissedKey string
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

func (s *sidebarSort) recordPrefixHeight(h float32) {
	if h > 0 {
		s.prefixCacheH = h
	}
}

func (s *sidebarSort) prefixHeight() float32 {
	if !s.hasPrefix {
		return 0
	}
	return s.prefixCacheH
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

func sameSessionSlice(a, b []hostlink.Session) bool {
	return len(a) == len(b) && (len(a) == 0 || &a[0] == &b[0])
}

// syncView 统一收口侧栏视图前提（可拖态、设备范围、前置横幅与非空分组）及会话快照同步。
func (s *sidebarSort) syncView(movable, allHosts bool, backend string, hasPrefix bool, groups []hub.SessionGroup) {
	s.latestAllHosts = allHosts
	s.latestBackend = backend
	s.hasPrefix = hasPrefix
	if !hasPrefix {
		s.prefixCacheH = 0
	}
	if !movable || len(groups) == 0 {
		s.sourcePinned = nil
		s.sourceChats = nil
		s.dismiss()
		return
	}
	if s.active && (allHosts != s.viewAllHosts || backend != s.viewBackend) {
		s.dismiss()
	}
	var pinned, chats []hostlink.Session
	for _, g := range groups {
		switch g.Kind {
		case hub.GroupPinned:
			pinned = g.Sessions
		default:
			chats = g.Sessions
		}
	}
	if s.active && sameSessionSlice(s.sourcePinned, pinned) && sameSessionSlice(s.sourceChats, chats) {
		return
	}
	s.sourcePinned = pinned
	s.sourceChats = chats
	if !s.active {
		if len(s.rowHeights) > len(pinned)+len(chats)+sortRowCacheSlack {
			s.pruneRowHeights(pinned, chats)
		}
		return
	}
	// 拖动期间若外部增删会话导致成员集合变化，安全取消拖动并屏蔽本次未松开的按压；仅字段更新则同步快照。
	if len(pinned)+len(chats) != len(s.allKeys) {
		s.dismiss()
		return
	}
	if s.syncByKey == nil {
		s.syncByKey = make(map[string]hostlink.Session, len(s.allKeys))
	} else {
		clear(s.syncByKey)
	}
	for _, list := range [][]hostlink.Session{pinned, chats} {
		for _, item := range list {
			k := hub.Key(item)
			if !s.allKeys[k] {
				s.dismiss()
				return
			}
			s.syncByKey[k] = item
		}
	}
	for _, list := range [][]hostlink.Session{s.previewPinned, s.previewChats} {
		for i, item := range list {
			if latest, ok := s.syncByKey[hub.Key(item)]; ok {
				list[i] = latest
			}
		}
	}
	if latest, ok := s.syncByKey[s.key]; ok {
		s.session = latest
	}
}

func (s *sidebarSort) pruneRowHeights(pinned, chats []hostlink.Session) {
	kept := make(map[string]float32, len(pinned)+len(chats))
	for _, list := range [][]hostlink.Session{pinned, chats} {
		for _, item := range list {
			k := hub.Key(item)
			if h, ok := s.rowHeights[k]; ok {
				kept[k] = h
			}
		}
	}
	s.rowHeights = kept
}

// 拖走最后一条置顶时，保留标题直到松手，避免预览列表整体上移而跳过第一行。
func (s *sidebarSort) showPinnedHeader() bool {
	return len(s.previewPinned) > 0 || s.active && s.origPinned
}

func (s *sidebarSort) displayGroups(source []hub.SessionGroup) []hub.SessionGroup {
	if !s.active {
		return source
	}
	out := make([]hub.SessionGroup, 0, 2)
	if s.showPinnedHeader() {
		out = append(out, hub.SessionGroup{Kind: hub.GroupPinned, Sessions: s.previewPinned})
	}
	if len(s.previewChats) > 0 {
		out = append(out, hub.SessionGroup{Kind: hub.GroupChats, Sessions: s.previewChats})
	}
	return out
}

// trackRow 挂在每条可拖动的会话行上，驱动按下、越阈值起拖、移动、释放与取消的状态流转。
func (s *sidebarSort) trackRow(row ui.Element, item func() sideRow, a *App) {
	key := item().key
	size := row.Size()
	// 项目视图的行更紧凑，不能用来估算平铺列表里尚未进入视口的行高。
	ui.Watch(func() float32 {
		if !item().movable {
			return 0
		}
		return size.Get().Height
	}, func(height, _ float32) { s.recordRowHeight(key, height) })
	ui.OnCleanup(func() {
		if s.key == key || s.pendingKey == key {
			s.cancel()
		}
		if s.dismissedKey == key {
			s.dismissedKey = ""
		}
	})
	row.OnPointer(func(ev ui.PointerEvent) {
		if ev.Button != 0 || !s.list.Valid() {
			return
		}
		s.listRect = s.list.LayoutBounds()
		switch ev.Kind {
		case ui.PointerPress:
			s.suppressClick, s.dismissedKey = "", ""
			it := item()
			if !it.movable || it.session.ID == "" {
				return
			}
			s.pendingKey = key
			s.pressAt = ev.Window
			rb := row.LayoutBounds()
			s.grabOffsetY = clampFloat(ev.Y, 0, rb.H)
			s.pressY = rb.Y - s.listRect.Y + s.grabOffsetY
			s.pointerY = s.pressY
		case ui.PointerMove:
			if s.dismissedKey == key {
				return
			}
			if s.pendingKey == key {
				dx, dy := ev.Window.X-s.pressAt.X, ev.Window.Y-s.pressAt.Y
				if dx*dx+dy*dy < sortDragThreshold*sortDragThreshold {
					return
				}
				it := item()
				if !s.startActive(it.session, it.pinnedGroup, row.LayoutBounds()) {
					s.pendingKey = ""
					return
				}
				a.sideList.MoveAnimation(sidebarMoveAnim)
			}
			if s.key != key {
				return
			}
			s.pointerY = s.pressY + ev.Window.Y - s.pressAt.Y
			s.updatePlacement()
			s.scheduleEdgeScroll()
			viewstate.Refresh()
		case ui.PointerRelease:
			if s.dismissedKey == key {
				s.suppressRelease(key)
				s.dismissedKey = ""
				return
			}
			if s.key == key {
				s.suppressRelease(key)
				s.pointerY = s.pressY + ev.Window.Y - s.pressAt.Y
				s.updatePlacement()
				s.finish(a)
				viewstate.Refresh()
			} else if s.pendingKey == key {
				s.pendingKey = ""
			}
		case ui.PointerCancel:
			if s.pendingKey == key || s.key == key {
				s.cancel()
				viewstate.Refresh()
			}
			s.dismissedKey = ""
		}
	})
}

// mygo 在同一次松手事件里先发 PointerRelease，再决定是否发 OnClick。
func (s *sidebarSort) suppressRelease(key string) {
	s.suppressClick = key
	ui.Current().Post(func() {
		if s.suppressClick == key {
			s.suppressClick = ""
		}
	})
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
	s.pendingKey = ""
	s.active = true
	s.session = item
	s.key = key
	s.origPinned = pinned
	s.origIndex = idx
	s.curPinned = pinned
	s.curIndex = idx
	s.viewAllHosts = s.latestAllHosts
	s.viewBackend = s.latestBackend
	s.previewPinned = slices.Clone(s.sourcePinned)
	s.previewChats = slices.Clone(s.sourceChats)
	s.allKeys = make(map[string]bool, len(s.sourcePinned)+len(s.sourceChats))
	keys := func(group []hostlink.Session) []string {
		out := make([]string, len(group))
		for i, item := range group {
			out[i] = hub.Key(item)
			s.allKeys[out[i]] = true
		}
		return out
	}
	s.previewPinnedKeys = keys(s.previewPinned)
	s.previewChatsKeys = keys(s.previewChats)
	if rb.H > 0 {
		s.rowHeight = rb.H
	}
	s.lastTick = time.Time{}
	return true
}

// dismiss 用于 Esc 或外部状态切换导致的中断：在物理左键松开前屏蔽同一按压，避免重新起拖或松手误点击。
func (s *sidebarSort) dismiss() {
	switch {
	case s.active && s.key != "":
		s.dismissedKey = s.key
	case s.pendingKey != "":
		s.dismissedKey = s.pendingKey
	}
	s.cancel()
}

func (s *sidebarSort) cancel() {
	s.pendingKey = ""
	s.active = false
	s.session = hostlink.Session{}
	s.key = ""
	s.origPinned = false
	s.origIndex = -1
	s.curPinned = false
	s.curIndex = -1
	s.previewPinned = nil
	s.previewChats = nil
	s.previewPinnedKeys = nil
	s.previewChatsKeys = nil
	s.allKeys = nil
	s.syncByKey = nil
	s.layoutSessions = nil
	s.pointerY = 0
	s.grabOffsetY = 0
	s.rowHeight = 0
	s.lastTick = time.Time{}
	if s.stopScroll != nil {
		s.stopScroll()
		s.stopScroll = nil
	}
}

// 拖进列表边缘后继续滚动。退出热区、放开鼠标或卸载侧栏时撤掉下一次回调。
func (s *sidebarSort) scheduleEdgeScroll() {
	if s.edgeScrollDir() == 0 {
		if s.stopScroll != nil {
			s.stopScroll()
			s.stopScroll = nil
		}
		s.lastTick = time.Time{}
		return
	}
	if s.stopScroll != nil {
		return
	}
	s.stopScroll = ui.Current().After(sortEdgeScrollTick, func() {
		s.stopScroll = nil
		if s.stepEdgeScroll() {
			s.updatePlacement()
			viewstate.Refresh()
			s.scheduleEdgeScroll()
		}
	})
}

func (s *sidebarSort) edgeScrollDir() float32 {
	if !s.active || s.scroll == nil || s.listRect.H <= 0 || s.scroll.MaxY() <= 0 {
		return 0
	}
	zone := min(sortEdgeScrollZone, s.listRect.H/3)
	if zone <= 0 {
		return 0
	}
	topGap := zone - s.pointerY
	bottomGap := s.pointerY - (s.listRect.H - zone)
	switch {
	case topGap > 0 && s.scroll.Y() > 0:
		return -clampFloat(topGap/zone, 0, 1)
	case bottomGap > 0 && s.scroll.Y() < s.scroll.MaxY():
		return clampFloat(bottomGap/zone, 0, 1)
	default:
		return 0
	}
}

func (s *sidebarSort) stepEdgeScroll() bool {
	c := ui.Current()
	dir := s.edgeScrollDir()
	if dir == 0 {
		s.lastTick = time.Time{}
		return false
	}
	now := c.Now()
	if !s.lastTick.IsZero() && !now.After(s.lastTick) {
		return false
	}
	dt := float32(1.0 / 60.0)
	if !s.lastTick.IsZero() {
		if elapsed := float32(now.Sub(s.lastTick).Seconds()); elapsed > 0 && elapsed < 0.25 {
			dt = elapsed
		}
	}
	s.lastTick = now
	step := clampFloat(dir*sortEdgeScrollMaxV*dt, -sortEdgeMaxStep, sortEdgeMaxStep)
	nextY := clampFloat(s.scroll.Y()+step, 0, s.scroll.MaxY())
	if math.Abs(float64(nextY-s.scroll.Y())) < 0.25 {
		return false
	}
	s.scroll.ScrollTo(s.scroll.X(), nextY)
	return true
}

func (s *sidebarSort) finish(a *App) {
	active := s.session
	wasPinned, wasIndex := s.origPinned, s.origIndex
	finalPinned, finalIndex := s.curPinned, s.curIndex
	finalGroup := s.previewChats
	if finalPinned {
		finalGroup = s.previewPinned
	}
	s.cancel()
	if finalPinned == wasPinned && finalIndex == wasIndex {
		return
	}
	// 预览列表在 finalIndex 处包含被拖项。首项取后继，其余取前驱。
	failed := a.failed(locales.SessionMoveFailed())
	switch {
	case len(finalGroup) <= 1:
		a.hub.Move(active, nil, finalPinned, false, failed)
	case finalIndex <= 0:
		anchor := finalGroup[1]
		a.hub.Move(active, &anchor, finalPinned, false, failed)
	default:
		anchor := finalGroup[finalIndex-1]
		a.hub.Move(active, &anchor, finalPinned, true, failed)
	}
}

// slotLayout 基于预览列表、scroll.Y 与各行实测高度计算每个槽位的逻辑纵坐标区间，
// 不受 ListElement.MoveAnimation 视觉滑行偏移影响，且复用切片零堆分配。
func (s *sidebarSort) slotLayout() sortLayout {
	s.layoutSessions = s.layoutSessions[:0]
	var layout sortLayout
	y := s.prefixHeight() - s.scroll.Y()
	if s.showPinnedHeader() {
		y += s.headerHeight(true)
		for i, k := range s.previewPinnedKeys {
			h := s.sessionHeight(k)
			r := sortRect{top: y + sortRowMarginY, bottom: y + sortRowMarginY + h}
			s.layoutSessions = append(s.layoutSessions, sortHit{key: k, pinned: true, index: i, rect: r})
			if k == s.key {
				layout.self, layout.hasSelf = r, true
			}
			if i == len(s.previewPinnedKeys)-1 {
				layout.lastPinned, layout.hasLastPinned = r, true
			}
			y += h + 2*sortRowMarginY
		}
	}
	if len(s.previewChatsKeys) > 0 {
		hdrH := s.headerHeight(!s.showPinnedHeader())
		layout.chatsHeader = sortRect{top: y, bottom: y + hdrH}
		layout.hasChatsHdr = true
		y += hdrH
		for i, k := range s.previewChatsKeys {
			h := s.sessionHeight(k)
			r := sortRect{top: y + sortRowMarginY, bottom: y + sortRowMarginY + h}
			s.layoutSessions = append(s.layoutSessions, sortHit{key: k, pinned: false, index: i, rect: r})
			if k == s.key {
				layout.self, layout.hasSelf = r, true
			}
			y += h + 2*sortRowMarginY
		}
	}
	layout.sessions = s.layoutSessions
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
		// 仅剩一条置顶时，在普通组标题中线附近触发取消置顶。
		threshold := float32(0.75)
		if len(s.previewPinned) == 1 {
			threshold = 0.45
		}
		return y > hdr.top+(hdr.bottom-hdr.top)*threshold
	}
	if !layout.hasLastPinned {
		return false
	}
	last := layout.lastPinned
	return y > last.top+(last.bottom-last.top)*1.15
}

func (s *sidebarSort) findHitSession(layout sortLayout, y float32) (sortHit, bool) {
	// 指针正落在被拖项自身占位槽位内，保持当前位置，不抖动。
	if layout.hasSelf && y >= layout.self.top && y <= layout.self.bottom {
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

func (s *sidebarSort) preview(pinned bool) (*[]hostlink.Session, *[]string) {
	if pinned {
		return &s.previewPinned, &s.previewPinnedKeys
	}
	return &s.previewChats, &s.previewChatsKeys
}

func (s *sidebarSort) moveActiveTo(targetPinned bool, targetIndex int) bool {
	src, srcKeys := s.preview(s.curPinned)
	dst, dstKeys := s.preview(targetPinned)
	end := len(*dst)
	if src == dst {
		end--
	}
	clamped := max(0, min(targetIndex, end))
	if src == dst && clamped == s.curIndex {
		return false
	}
	// 当前帧可能还在用原会话列表。键只供拖动布局读取，可直接移动。
	*src = slices.Delete(slices.Clone(*src), s.curIndex, s.curIndex+1)
	*srcKeys = slices.Delete(*srcKeys, s.curIndex, s.curIndex+1)
	if src != dst {
		*dst = slices.Clip(*dst)
	}
	*dst = slices.Insert(*dst, clamped, s.session)
	*dstKeys = slices.Insert(*dstKeys, clamped, s.key)
	s.curPinned, s.curIndex = targetPinned, clamped
	return true
}

func (s *sidebarSort) floatingTopY() float32 {
	top := s.pointerY - s.grabOffsetY
	minTop := sortRowMarginY
	// 列表停在最顶上时，为首组标题（「置顶」或「对话」）留出空间，避免浮起卡片盖住分组标题，
	// 拖进置顶区时可一眼看到「置顶」字样与正下方的浮起卡片（对齐移动端 headerReservePx）。
	if s.scroll.Y() <= 0.5 {
		minTop = max(minTop, s.prefixHeight()+s.headerHeight(true)+sortRowMarginY+2)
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

func (a *App) groupTitle(kind hub.SessionGroupKind, title string, first, movable bool) {
	// 将 first 编入内层节点键，避免置顶组有无切换首帧用上一帧旧规格的 LayoutBounds 污染高度缓存。
	projects := a.hub.Settings().GroupSessionsByProject()
	header := ui.Box().Key(fmt.Sprintf("%s:%t", groupHeaderKey(kind), first)).Style(style.Margin(0, 10), style.Padding(sectionTopPadding(first), 10, 4, 10))
	if projects {
		header.Style(style.Margin(0, 7), style.Padding(7, 8, 6, 8))
	}
	if movable {
		sz := header.Size()
		ui.Watch(sz.Get, func(size, _ ui.Size) { a.sort.recordHeaderHeight(first, size.Height) })
	}
	header.Children(func() {
		expanded := viewstate.Bind(func() bool { return !a.layout.folded[kind] })
		b := ui.ButtonBase().Label(title).Expanded(expanded).KeepFocus().Style(style.Align(style.Center), style.Justify(style.Start), style.Gap(5))
		b.Children(func() {
			heading := widget.SectionHeading(title).Style(style.FontWeight(style.Weight(widget.WeightLabel)))
			if projects {
				heading.Style(style.FontSize(widget.SizeBodyM), style.TextColor(widget.Of().Tertiary))
			}
			ui.DynamicOn(expanded, func(on bool) {
				if projects && on {
					return
				}
				arrow := widget.IconChevronDown
				if !on {
					arrow = widget.IconForward
				}
				ui.Icon(arrow).Style(style.Width(12), style.Height(12), style.TextColor(widget.Of().Tertiary))
			})
		})
		b.OnClick(viewstate.Action(func() {
			if a.layout.folded == nil {
				a.layout.folded = make(map[hub.SessionGroupKind]bool)
			}
			a.layout.folded[kind] = !a.layout.folded[kind]
			a.clearSelection()
		}))
	})
}

func (a *App) draggedSessionOverlay() {
	k := widget.Of()
	look := ui.NewMemo(viewstate.Bind(func() sessionLook { return a.sessionLook(sideRow{key: a.sort.key, session: a.sort.session}) }))
	ui.Box().Key("drag-overlay").Style(style.Position(style.Absolute), style.Left(0), style.Right(0),
		style.Top(viewstate.Bind(func() style.Length { return style.Px(a.sort.floatingTopY()) }))).PassThrough(true).Children(func() {
		card := ui.Row().Key("drag-card").Style(style.Margin(0, 10), style.MinHeight(sortDefaultRowH), style.Padding(4, 8),
			style.Gap(10), style.Align(style.Center), style.Scale(sortDragScale)).PassThrough(true)
		widget.Shadow(widget.Surface{Shape: widget.ShapeRow, Fill: k.Selected, Edge: k.PopupEdge}.Paint(card), k)
		card.Children(func() {
			ui.DynamicOn(look.Get, func(v sessionLook) {
				sessionRowText(v)
				ui.Box().Style(style.Width(v.trailingWidth()), style.Height(24), style.Align(style.Center), style.Justify(style.End)).Children(func() { sessionMark(v) })
			})
		})
	})
}

func clampFloat(v, lo, hi float32) float32 {
	return max(lo, min(v, hi))
}
