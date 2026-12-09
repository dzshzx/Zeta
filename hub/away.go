package hub

import (
	"cmp"
	"context"
	"log"
	"time"

	"github.com/dzshzx/Zeta/hub/chat"
)

// defaultAwayParkDelay：退后台后闲置前台对话等待多久才释放远端句柄并关闭空闲连接，避免瞬切/瞥屏冷重连。
const defaultAwayParkDelay = 5 * time.Second

// 界面不在眼前（Android 退到后台）时中枢不留用不着的连接，每条连接在设备那边都是一个常驻的 zeta-helper serve：
// 会话列表订阅断开（列表、问题留着上次的，回来时重新订阅、先收到整份）；给对话用的连接上没有开着、打开中、分支中的对话时关掉，
// 有对话还开着（在跑、等确认、定时任务开的后台对话）的照留，等它关掉再关；要用时（回到眼前、后台要开对话、取账号与额度）再起。
// 仍在跑的对话（且无悬浮胶囊/助理面板观看时）通过 conv.options 告知核心 away 状态，放宽流式推送并暂停实时用量轮询。
// 取大块数据的连接闲一分钟自己关（bulk.go）。桌面版藏进托盘时照旧连着（docs/desktop.md），不调这里。

// Away 报告界面当前是否不在眼前（可在任意 goroutine 调用）。
func (h *Hub) Away() bool { return h.away.Load() }

// Silent 报告设备屏幕当前是否处于息屏静默态（可在任意 goroutine 调用）。
func (h *Hub) Silent() bool { return h.silent.Load() }

// BackgroundWatching 报告当前是否有悬浮胶囊/数字助理面板正在后台观看流式输出。主线程上调用。
func (h *Hub) BackgroundWatching() bool { return h.bgWatching }

// effectiveAway 报告当前是否既不在前台、又没有后台观看者（悬浮胶囊/助理面板）。主线程上调用。
func (h *Hub) effectiveAway() bool { return h.away.Load() && !h.bgWatching }

// SetAway 设界面在不在眼前。主线程上调用。
func (h *Hub) SetAway(away bool) {
	h.SetPresence(away, nil, nil)
}

// SetSilent 设设备是否处于息屏静默态：同步所有活跃对话的 silent 选项，并暂停或恢复额度订阅。主线程上调用。
func (h *Hub) SetSilent(silent bool) {
	h.SetPresence(h.away.Load(), nil, &silent)
}

// SetBackgroundWatching 设当前是否有悬浮胶囊/数字助理正在后台观看对话（away.watching 为真）。主线程上调用。
func (h *Hub) SetBackgroundWatching(watching bool) {
	h.SetPresence(h.away.Load(), &watching, nil)
}

// SetPresence 一次性合并更新 away、watching（可选）与 silent（可选），只执行一次连接/选项/额度同步。主线程上调用。
func (h *Hub) SetPresence(away bool, watching, silent *bool) {
	wasAway := h.away.Load()
	wasEffective := h.effectiveAway()
	wasSilent := h.silent.Load()

	if watching != nil {
		h.bgWatching = *watching
	}
	if silent != nil {
		h.silent.Store(*silent)
	}
	h.away.Store(away)

	if away != wasAway {
		h.Refresh()
		h.closeIdleConnsIfAway()
	}
	if h.effectiveAway() != wasEffective || h.silent.Load() != wasSilent {
		h.syncConvAway()
	}
	if h.silent.Load() != wasSilent {
		h.syncQuotaWatch()
	}
	if h.effectiveAway() {
		h.scheduleAwayParkForeground()
	} else {
		h.stopAwayParkTimer()
		h.reattachAwayForeground()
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
	if !h.effectiveAway() {
		return nil
	}
	e := h.convs.foreground()
	if e == nil || e.status != convReady || e.conv == nil || e.keepAlive || isConvActive(e.conv) {
		return nil
	}
	return e
}

// scheduleAwayParkForeground 在有效退后台且前台对话已闲置时排期延迟释放其远端句柄，
// 以便 closeIdleConnsIfAway 关闭空闲 SSH 连接，同时保留条目元信息供回前台无缝重接。主线程上调用。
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
	conv := e.conv
	st := conv.State()
	e.syncBackgroundState(st)
	e.session.ID = cmp.Or(e.session.ID, conv.Session())
	e.key = cmp.Or(conv.Key(), e.key)
	su, is, cn := conv.AwayRevs()
	e.parkedGen = conv.Gen()
	e.parkedAway = [3]uint64{su, is, cn}
	e.status = convParked
	e.conv = nil
	h.convs.unbindConv(conv)
	h.closeConv(conv, nil)
}

func (h *Hub) reattachAwayForeground() {
	e := h.convs.foreground()
	if e == nil || e.status != convParked {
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

// closeIdleConnsIfAway：界面不在眼前时，关掉没有对话或核心调用在用的对话连接。主线程上调用。
func (h *Hub) closeIdleConnsIfAway() {
	if !h.away.Load() {
		return
	}
	for id, c := range h.conns {
		if !h.connInUse(id, c) {
			h.closeConn(id)
		}
	}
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
