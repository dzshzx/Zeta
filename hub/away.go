package hub

import (
	"cmp"
	"context"
	"log"
	"time"

	"github.com/dzshzx/Zeta/hub/chat"
	"github.com/dzshzx/Zeta/hub/settings"
)

// defaultAwayParkDelay 是亮屏退后台后闲置前台对话等待停泊的时延。
const defaultAwayParkDelay = 5 * time.Second

// HostLease 是单台主机的传输租约位掩码：只有 leases(hostID) == 0 时才允许关闭该远端主机的 chatConn 与底层传输。
type HostLease uint8

const (
	// LeaseUIView：界面解锁且在前台（或后台浮层观看），驱动 WatchSessions、QuotaWatch 与实时流。
	LeaseUIView HostLease = 1 << iota
	// LeaseGrace：锁屏短宽限期（10s），暂缓拆除 WatchSessions 与空闲 chatConn 以支持误锁 0ms 恢复。
	LeaseGrace
	// LeaseRemoteActive：远端主机存在 KeepAlive 后台任务或普通活跃/打开中对话（等完即断）。
	LeaseRemoteActive
	// LeasePhoneInFlight：存在在途 phone.call 手机工具调用，绝不因锁屏中断。
	LeasePhoneInFlight
	// LeaseRPCInFlight：存在在途 Remote.Core RPC、bulkLink 请求或分支操作。
	LeaseRPCInFlight
	// LeaseLocalDebian：本机 Debian 存在活跃对话或 KeepAlive 任务，与远端锁屏断连完全隔离。
	LeaseLocalDebian
)

// Has 报告租约集合 l 是否包含指定租约 f。
func (l HostLease) Has(f HostLease) bool { return l&f != 0 }

// Away 报告界面当前是否不在眼前（可在任意 goroutine 调用）。
func (h *Hub) Away() bool { return h.away.Load() }

// Silent 报告设备屏幕当前是否处于息屏静默态（可在任意 goroutine 调用）。
func (h *Hub) Silent() bool { return h.silent.Load() }

// Grace 报告当前是否处于锁屏短宽限期（可在任意 goroutine 调用）。
func (h *Hub) Grace() bool { return h.grace.Load() }

// BackgroundWatching 报告当前是否有悬浮胶囊/数字助理面板正在后台观看流式输出。主线程上调用。
func (h *Hub) BackgroundWatching() bool { return h.bgWatching }

// effectiveAway 报告当前是否既不在前台、又没有后台观看者（悬浮胶囊/助理面板）。主线程上调用。
func (h *Hub) effectiveAway() bool { return h.away.Load() && !h.bgWatching }

// shouldWatchHost 报告设备 id 当前是否应当保持 WatchSessions 订阅。主线程上调用。
func (h *Hub) shouldWatchHost(_ string) bool {
	if !h.silent.Load() && !h.away.Load() {
		return true
	}
	return h.grace.Load()
}

// HostLeases 计算设备 id 当前持有的全部传输租约集合。主线程上调用。
func (h *Hub) HostLeases(id string) HostLease {
	var leases HostLease
	if !h.silent.Load() && (!h.away.Load() || h.bgWatching) {
		leases |= LeaseUIView
	}
	if h.grace.Load() {
		leases |= LeaseGrace
	}
	if c := h.conns[id]; c != nil {
		if c.phoneInFlight.Load() > 0 {
			leases |= LeasePhoneInFlight
		}
		if c.remoteInFlight.Load() > 0 {
			leases |= LeaseRPCInFlight
		}
	}
	if h.bulkBusy(id) || h.convs.hasForking(id) {
		leases |= LeaseRPCInFlight
	}
	for _, e := range h.convs.entries {
		if e.backend != id {
			continue
		}
		activeEntry := e.keepAlive || e.status == convOpening || (e.conv != nil && isConvActive(e.conv))
		if !activeEntry {
			continue
		}
		if id == settings.Local {
			leases |= LeaseLocalDebian
		} else {
			leases |= LeaseRemoteActive
		}
	}
	return leases
}

// SetAway 设界面在不在眼前。主线程上调用。
func (h *Hub) SetAway(away bool) {
	h.SetPresence(away, nil, nil, nil)
}

// SetSilent 设设备是否处于息屏静默态：同步所有活跃对话的 silent 选项，并暂停或恢复额度订阅与会话列表订阅。主线程上调用。
func (h *Hub) SetSilent(silent bool) {
	h.SetPresence(h.away.Load(), nil, &silent, nil)
}

// SetBackgroundWatching 设当前是否有悬浮胶囊/数字助理正在后台观看对话（away.watching 为真）。主线程上调用。
func (h *Hub) SetBackgroundWatching(watching bool) {
	h.SetPresence(h.away.Load(), &watching, nil, nil)
}

// SetPresence 一次性合并更新 away、watching（可选）、silent（可选）与 grace（可选），只执行一次连接/选项/额度同步。主线程上调用。
func (h *Hub) SetPresence(away bool, watching, silent, grace *bool) {
	wasAway := h.away.Load()
	wasEffective := h.effectiveAway()
	wasSilent := h.silent.Load()
	wasGrace := h.grace.Load()

	if watching != nil {
		h.bgWatching = *watching
	}
	if silent != nil {
		h.silent.Store(*silent)
	}
	h.away.Store(away)
	if grace != nil {
		h.grace.Store(*grace)
	} else if !away && !h.silent.Load() {
		h.grace.Store(false)
	}

	nowSilent := h.silent.Load()
	nowGrace := h.grace.Load()
	if away != wasAway || nowSilent != wasSilent || nowGrace != wasGrace {
		h.Refresh()
	}
	if h.effectiveAway() != wasEffective || nowSilent != wasSilent {
		h.syncConvAway()
	}
	if nowSilent != wasSilent {
		h.syncQuotaWatch()
	}

	switch {
	case nowGrace:
		h.stopAwayParkTimer()
	case nowSilent && away:
		h.stopAwayParkTimer()
		h.reconcileAllHosts()
	case h.effectiveAway():
		h.reconcileAllHosts()
		h.scheduleAwayParkForeground()
	default:
		h.stopAwayParkTimer()
		if !nowSilent {
			h.reattachParked()
		}
	}
}

func (h *Hub) awayParkWait() time.Duration {
	if h.awayParkDelay > 0 {
		return h.awayParkDelay
	}
	return defaultAwayParkDelay
}

func (h *Hub) stopAwayParkTimer() {
	h.awayParkMu.Lock()
	if h.awayParkTimer != nil {
		h.awayParkTimer.Stop()
		h.awayParkTimer = nil
	}
	h.awayParkMu.Unlock()
}

func (h *Hub) parkableForeground() *convEntry {
	if !h.effectiveAway() || h.grace.Load() {
		return nil
	}
	e := h.convs.foreground()
	if e == nil || e.status != convReady || e.conv == nil || e.keepAlive || isConvActive(e.conv) {
		return nil
	}
	return e
}

// scheduleAwayParkForeground 在有效退后台且前台对话已闲置时排期延迟释放其远端句柄，
// 以便 reconcileAllHosts 关闭空闲连接，同时保留条目元信息供回前台无缝重接。主线程上调用。
func (h *Hub) scheduleAwayParkForeground() {
	h.stopAwayParkTimer()
	if h.parkableForeground() == nil {
		return
	}
	h.awayParkMu.Lock()
	var timer *time.Timer
	timer = time.AfterFunc(h.awayParkWait(), func() {
		h.awayParkMu.Lock()
		if h.awayParkTimer != timer {
			h.awayParkMu.Unlock()
			return
		}
		h.awayParkTimer = nil
		h.awayParkMu.Unlock()
		h.post(h.parkIdleForegroundIfAway)
	})
	h.awayParkTimer = timer
	h.awayParkMu.Unlock()
}

func (h *Hub) parkIdleForegroundIfAway() {
	e := h.parkableForeground()
	if e == nil {
		return
	}
	h.parkEntry(e, true)
}

func isBlankUnstartedConv(conv *chat.Conversation) bool {
	if conv == nil {
		return true
	}
	if conv.Session() != "" {
		return false
	}
	st := conv.State()
	if st.Session != "" || st.Process || st.Busy {
		return false
	}
	return len(conv.Items()) == 0
}

// parkEntry 停泊单条闲置对话：保留元信息、清空未落盘空白对话的远端临时 key，
// 并在该主机已无任何租约时直接关连接由远端 Gone 原子释放句柄；dropIdle 为真时同步回收底层空闲传输。
func (h *Hub) parkEntry(e *convEntry, dropIdle bool) {
	if e == nil || e.status != convReady || e.conv == nil {
		return
	}
	conv := e.conv
	st := conv.State()
	e.syncBackgroundState(st)
	e.session.ID = cmp.Or(e.session.ID, conv.Session())
	if e.session.ID == "" && isBlankUnstartedConv(conv) {
		e.key = ""
	} else {
		e.key = cmp.Or(conv.Key(), e.key)
	}
	su, is, cn := conv.AwayRevs()
	e.parkedGen = conv.Gen()
	e.parkedAway = [3]uint64{su, is, cn}
	e.status = convParked
	e.conv = nil
	e.touchMeta()
	h.convs.unbindConv(conv)

	if h.canDropHostConnOnPark(e.backend, conv) {
		h.closeConn(e.backend)
		h.closeIdleBulk(e.backend)
		if dropIdle && e.backend != settings.Local && h.silent.Load() {
			h.conn.DropIdle(e.backend)
		}
		return
	}
	h.closeConv(conv, nil)
}

// canDropHostConnOnPark 判断停泊 conv 后是否已无其他对话或租约占用设备 id 的连接，从而可直接关连接跳过异步 closeConv。
func (h *Hub) canDropHostConnOnPark(id string, closing *chat.Conversation) bool {
	if h.grace.Load() || (!h.away.Load() && !h.silent.Load()) {
		return false
	}
	if h.HostLeases(id) != 0 {
		return false
	}
	c := h.conns[id]
	if c == nil {
		return false
	}
	for _, other := range c.client.Conversations() {
		if other != closing {
			return false
		}
	}
	for _, other := range h.convs.entries {
		if other.backend != id {
			continue
		}
		if other.conv != nil || other.status == convOpening {
			return false
		}
	}
	return true
}

// reattachParked 恢复全部停泊中的对话条目：前台、KeepAlive 与仍在进行中的 TrackRunning 条目重新打开，其余闲置条目关闭清理。
func (h *Hub) reattachParked() {
	for _, e := range h.convs.list() {
		if e.status != convParked {
			continue
		}
		if e.id == h.convs.foregroundID || e.keepAlive {
			h.reopenEntry(e)
			continue
		}
		if h.trackRunning && e.session.ID != "" &&
			(h.activityInProgress(e.backend, e.session.ID) || inProgress(h.lastKnownActivity[e.backend][e.session.ID])) {
			h.reopenEntry(e)
			continue
		}
		h.closeEntry(e, "idle_parked", nil)
	}
	h.reopenFailedForeground("")
}

// reopenFailedForeground 在前台可见且非息屏静默态下，重试因瞬时断网失败（非手动断开）的前台占位条目。
// backend 非空时仅重试该主机，空串时重试任意可用主机。主线程上调用。
func (h *Hub) reopenFailedForeground(backend string) {
	if h.silent.Load() || h.effectiveAway() {
		return
	}
	e := h.convs.foreground()
	if e == nil || e.status != convFailed || e.problem == nil {
		return
	}
	if backend != "" && e.backend != backend {
		return
	}
	if h.Off(e.backend) || !h.Usable(e.backend) {
		return
	}
	h.reopenEntry(e)
}

// syncConvAway 扫单表把有效后台与静默状态同步到所有活跃对话（含正在打开中的对话）。主线程上调用。
func (h *Hub) syncConvAway() {
	away := h.effectiveAway()
	silent := h.silent.Load()
	for _, e := range h.convs.entries {
		conv := e.activeOrPendingConv()
		if conv == nil {
			continue
		}
		if e.conv == nil {
			// 尚在打开中：记下期望态，finishOpening 会统一 FlushOptions
			conv.SetDesiredPresence(away, silent)
			continue
		}
		h.syncOneConvAway(conv)
	}
}

// syncOneConvAway 在主线程同步更新单条对话的 away/silent 期望态，仅在状态变化或上次未对齐时异步冲刷 conv.options。主线程上调用。
func (h *Hub) syncOneConvAway(c *chat.Conversation) {
	if c == nil {
		return
	}
	away := h.effectiveAway()
	silent := h.silent.Load()
	if !c.SetDesiredPresence(away, silent) {
		return
	}
	h.run(func() {
		ctx, cancel := context.WithTimeout(context.Background(), closeTimeout)
		defer cancel()
		if err := c.FlushOptions(ctx); err != nil {
			log.Printf("zeta: sync conv away=%v silent=%v: %v", away, silent, err)
		}
	})
}

// syncQuotaWatch 按当前息屏静默态暂停或恢复各已连设备的额度订阅。主线程上调用。
func (h *Hub) syncQuotaWatch() {
	for _, conn := range h.conns {
		h.syncConnQuotaWatch(conn)
	}
}

func (h *Hub) syncConnQuotaWatch(c *chatConn) {
	if c == nil {
		return
	}
	h.run(func() {
		ctx, cancel := context.WithTimeout(context.Background(), closeTimeout)
		defer cancel()
		c.syncQuotaWatch(ctx, func() bool { return !h.Silent() })
	})
}

// reconcileAllHosts 逐主机执行租约仲裁：在锁屏离焦无宽限时停泊空闲远端对话，关闭零租约主机的 chatConn/bulkLink，
// 并批量静默回收空闲远端主机的直连 SSH 与 ViaDebian ControlMaster。主线程上调用。
func (h *Hub) reconcileAllHosts() {
	if h.grace.Load() || !h.away.Load() {
		return
	}
	seen := make(map[string]struct{}, len(h.hosts)+len(h.conns)+1)
	for _, x := range h.hosts {
		seen[x.ID] = struct{}{}
	}
	for id := range h.conns {
		seen[id] = struct{}{}
	}
	for id := range h.bulks {
		seen[id] = struct{}{}
	}
	var idleRemote []string
	for id := range seen {
		if h.reconcileHostLocked(id) && id != settings.Local {
			idleRemote = append(idleRemote, id)
		}
	}
	if len(idleRemote) > 0 && h.silent.Load() {
		h.conn.DropIdle(idleRemote...)
	}
}

// reconcileHost 对单台主机 id 执行租约仲裁；若为锁屏离焦无宽限且零租约的远端主机，同时触发静默底层连接回收。主线程上调用。
func (h *Hub) reconcileHost(id string) {
	if h.grace.Load() || !h.away.Load() {
		return
	}
	if h.reconcileHostLocked(id) && id != settings.Local && h.silent.Load() {
		h.conn.DropIdle(id)
	}
}

// reconcileHostLocked 对单台主机执行停泊与连接关闭，返回该主机当前是否处于零租约空闲状态。
func (h *Hub) reconcileHostLocked(id string) bool {
	if h.silent.Load() && id != settings.Local {
		for _, e := range h.convs.forBackend(id) {
			if e.status == convReady && e.conv != nil && !e.keepAlive && !isConvActive(e.conv) {
				h.parkEntry(e, false)
			}
		}
	}
	if h.HostLeases(id) != 0 {
		return false
	}
	if c := h.conns[id]; c != nil {
		if h.connInUse(id, c) {
			return false
		}
		h.closeConn(id)
	}
	h.closeIdleBulk(id)
	return true
}

// connInUse 扫单表判断设备 id 的对话连接 c 是否仍在被核心 RPC、活跃/打开中对话或在途分支使用。
func (h *Hub) connInUse(id string, c *chatConn) bool {
	if c.remoteInFlight.Load() > 0 || c.phoneInFlight.Load() > 0 {
		return true
	}
	if len(c.client.Conversations()) > 0 {
		return true
	}
	if h.convs.hasForking(id) {
		return true
	}
	for _, e := range h.convs.entries {
		if e.backend != id {
			continue
		}
		if e.conv != nil || (e.status == convOpening && (e.opening == nil || e.opening.conn == c)) {
			return true
		}
	}
	return false
}
