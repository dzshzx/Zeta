package com.dzshzx.zeta.phone

import android.os.SystemClock
import android.view.accessibility.AccessibilityEvent
import java.util.concurrent.ConcurrentHashMap
import java.util.concurrent.atomic.AtomicInteger

/** 一次 `TYPE_VIEW_SCROLLED` 事件的轻量采样，仅在显式滚动追踪窗口内采集。 */
internal data class ScrollEventSample(
    val bounds: Box?,
    val deltaX: Int,
    val deltaY: Int,
)

/** [UiSettleEngine.awaitSettle] 的唤醒原因。 */
internal enum class SettleOutcome {
    QUIET,
    TIMEOUT,
    CANCELLED,
    DISCONNECTED,
}

/** 一次动作开始前捕获的基线快照，供动作完成后等待界面静默。 */
internal data class SettleToken(
    val displayId: Int,
    val startedAt: Long,
    val eventSeq: Long,
    val windowChangeAt: Long,
    val cancelSeq: Long,
    val disconnectSeq: Long,
)

/** 一次 `ScreenControls.scroll()` 期间激活的瞬态滚动追踪句柄。 */
internal class ScrollTrackingSession(
    val displayId: Int,
    val settleToken: SettleToken,
    internal val id: Long,
)

/**
 * 无障碍事件静默期追踪器（纯叶子锁设计）：
 * - 按 `displayId` 隔离状态，主屏与后台虚拟屏互不串扰；
 * - 过滤本包事件与非前台 `com.android.systemui` 状态栏自激；
 * - 25ms 高频内容变更节流（`TYPE_WINDOW_STATE_CHANGED` 不被节流，并延长窗口切换静默期）；
 * - 4 路唤醒：静默达标 / 超时 / `cancel(displayId)`（`release_gui`）/ 无障碍断开；
 * - 活跃期按需扩增事件掩码（`timeout=50ms`），空闲 10s 自动回落 `200ms` 轻量掩码；
 * - 严守锁序：本类 [lock] 为最底层叶子锁，绝不回调 `PhoneTools.lock` / `ControlGate` / `setServiceInfo()`。
 */
internal class UiSettleEngine(
    private val clock: () -> Long = SystemClock::uptimeMillis,
    private val waitOnLock: (Any, Long) -> Unit = DEFAULT_WAIT,
) {
    private class DisplayState {
        var foregroundPackage: String? = null
        var lastEventAt: Long = 0L
        var lastRecordedAt: Long = Long.MIN_VALUE / 2
        var lastWindowChangeAt: Long = 0L
        var eventSeq: Long = 0L
        var cancelSeq: Long = 0L
        var waiters: Int = 0
    }

    private class ScrollSessionState(
        val id: Long,
        val events: ArrayList<ScrollEventSample> = ArrayList(),
    )

    private val lock = Any()
    private val displays = HashMap<Int, DisplayState>()
    private val scrollSessions = ConcurrentHashMap<Int, ScrollSessionState>()
    private val scrollActiveCount = AtomicInteger(0)

    @Volatile private var attachedFlag = false
    @Volatile private var lifecycleManaged = false
    @Volatile private var selfPackage: String? = null

    private var disconnectSeq = 0L
    private var activeWaiters = 0
    private var expanded = false
    private var lastActiveAt = 0L
    private var nextScrollSessionId = 1L

    private var applyMaskCallback: ((active: Boolean) -> Unit)? = null
    private var scheduleIdleCallback: ((delayMs: Long, task: Runnable) -> Unit)? = null
    private var cancelIdleCallback: ((task: Runnable) -> Unit)? = null

    private val idleFallbackRunnable = Runnable { onIdleTimerFired() }

    val isAttached: Boolean
        get() = attachedFlag

    internal val isMaskExpanded: Boolean
        get() = synchronized(lock) { expanded }

    /** O(1) 读取事件流缓存的某屏前台应用包名（零无障碍 Binder IPC）。 */
    fun foregroundPackage(displayId: Int): String? =
        synchronized(lock) { displays[displayId]?.foregroundPackage }

    /** O(1) 无锁判断当前是否处于该屏的瞬态滚动事件追踪窗口（仅此时允许读取 `event.source` 边界）。 */
    fun isScrollTrackingActive(displayId: Int): Boolean =
        scrollActiveCount.get() > 0 && scrollSessions.containsKey(displayId)

    /** 无障碍服务连接后挂接回调；不在持锁期间调用任何外部回调。 */
    fun onConnected(
        packageName: String,
        applyMask: (active: Boolean) -> Unit,
        scheduleIdle: (delayMs: Long, task: Runnable) -> Unit,
        cancelIdle: (task: Runnable) -> Unit,
    ) {
        val oldCancel: ((Runnable) -> Unit)?
        synchronized(lock) {
            oldCancel = cancelIdleCallback
            selfPackage = packageName
            applyMaskCallback = applyMask
            scheduleIdleCallback = scheduleIdle
            cancelIdleCallback = cancelIdle
            lifecycleManaged = true
            attachedFlag = true
            expanded = false
            lastActiveAt = 0L
        }
        oldCancel?.invoke(idleFallbackRunnable)
    }

    /** 无障碍服务断开：立即唤醒所有等待线程，清空瞬态滚动追踪与空闲回落定时。 */
    @Suppress("PLATFORM_CLASS_MAPPED_TO_KOTLIN")
    fun onDisconnected() {
        val cancelIdle: ((Runnable) -> Unit)?
        synchronized(lock) {
            attachedFlag = false
            expanded = false
            disconnectSeq++
            cancelIdle = cancelIdleCallback
            applyMaskCallback = null
            scheduleIdleCallback = null
            cancelIdleCallback = null
            scrollSessions.clear()
            scrollActiveCount.set(0)
            displays.clear()
            (lock as java.lang.Object).notifyAll()
        }
        cancelIdle?.invoke(idleFallbackRunnable)
    }

    /** 主动取消某块屏上的静默等待（如 `release_gui` 释放界面前调用，无需先持 `PhoneTools.lock`）。 */
    @Suppress("PLATFORM_CLASS_MAPPED_TO_KOTLIN")
    fun cancel(displayId: Int) {
        synchronized(lock) {
            val state = displays.getOrPut(displayId) { DisplayState() }
            state.cancelSeq++
            if (state.waiters > 0) (lock as java.lang.Object).notifyAll()
        }
    }

    /** 动作执行前调用：标记活跃期（按需在锁外扩增事件掩码并刷新 10s 空闲回落定时），并记录当前屏事件基线。 */
    fun beginAction(displayId: Int): SettleToken {
        val now = clock()
        var needExpand = false
        var maskFn: ((Boolean) -> Unit)? = null
        var cancelFn: ((Runnable) -> Unit)? = null
        var scheduleFn: ((Long, Runnable) -> Unit)? = null
        val token =
            synchronized(lock) {
                val state = displays.getOrPut(displayId) { DisplayState() }
                if (attachedFlag) {
                    lastActiveAt = now
                    if (!expanded) {
                        expanded = true
                        needExpand = true
                        maskFn = applyMaskCallback
                    }
                    cancelFn = cancelIdleCallback
                    scheduleFn = scheduleIdleCallback
                }
                SettleToken(
                    displayId = displayId,
                    startedAt = now,
                    eventSeq = state.eventSeq,
                    windowChangeAt = state.lastWindowChangeAt,
                    cancelSeq = state.cancelSeq,
                    disconnectSeq = disconnectSeq,
                )
            }
        cancelFn?.invoke(idleFallbackRunnable)
        scheduleFn?.invoke(IDLE_FALLBACK_MS, idleFallbackRunnable)
        if (needExpand) maskFn?.invoke(true)
        return token
    }

    /** 开启一次显式滚动追踪瞬态窗口；必须在 `finally` 中配对调用 [endScrollTracking]。 */
    fun beginScrollTracking(displayId: Int): ScrollTrackingSession {
        val token = beginAction(displayId)
        val id =
            synchronized(lock) {
                val nextId = nextScrollSessionId++
                val previous = scrollSessions.put(displayId, ScrollSessionState(nextId))
                if (previous == null) scrollActiveCount.incrementAndGet()
                nextId
            }
        return ScrollTrackingSession(displayId, token, id)
    }

    /** 取出当前滚动追踪期间采集到的 `TYPE_VIEW_SCROLLED` 采样副本。 */
    fun snapshotScrollEvents(session: ScrollTrackingSession): List<ScrollEventSample> =
        synchronized(lock) {
            val current = scrollSessions[session.displayId]
            if (current != null && current.id == session.id) current.events.toList()
            else emptyList()
        }

    /** 结束滚动追踪瞬态窗口。 */
    fun endScrollTracking(session: ScrollTrackingSession) {
        synchronized(lock) {
            val current = scrollSessions[session.displayId]
            if (current != null && current.id == session.id) {
                scrollSessions.remove(session.displayId)
                scrollActiveCount.decrementAndGet()
            }
        }
    }

    /** 无障碍回调入口（O(1)，绝不访问 `event.source`）。 返回 true 表示事件被接受并计入静默期追踪，false 表示被过滤或节流。 */
    @Suppress("PLATFORM_CLASS_MAPPED_TO_KOTLIN")
    fun onEvent(
        displayId: Int,
        eventType: Int,
        packageName: String?,
        nowUptimeMs: Long = clock(),
        isImeWindow: Boolean = false,
        updatesForeground: Boolean = !isImeWindow,
    ): Boolean {
        val isWindowState = eventType == AccessibilityEvent.TYPE_WINDOW_STATE_CHANGED
        synchronized(lock) {
            if (lifecycleManaged && !attachedFlag) return false
            val own = selfPackage
            if (own != null && packageName == own) {
                if (isWindowState && updatesForeground) {
                    displays.getOrPut(displayId) { DisplayState() }.foregroundPackage = own
                }
                return false
            }
            val state = displays.getOrPut(displayId) { DisplayState() }
            if (
                packageName == SYSTEM_UI_PACKAGE &&
                    !isWindowState &&
                    state.foregroundPackage != SYSTEM_UI_PACKAGE
            ) {
                return false
            }
            if (isWindowState && updatesForeground && !packageName.isNullOrEmpty()) {
                state.foregroundPackage = packageName
            }
            if (!isWindowState && nowUptimeMs - state.lastRecordedAt < THROTTLE_MS) {
                return false
            }
            state.lastRecordedAt = nowUptimeMs
            state.lastEventAt = nowUptimeMs
            state.eventSeq++
            if (isWindowState) {
                state.lastWindowChangeAt = nowUptimeMs
            }
            if (state.waiters > 0) (lock as java.lang.Object).notifyAll()
            return true
        }
    }

    /** 仅在 `isScrollTrackingActive(displayId)` 为 true 时由无障碍回调记录 `TYPE_VIEW_SCROLLED` 边界与增量。 */
    fun onScrollEvent(
        displayId: Int,
        packageName: String?,
        bounds: Box?,
        deltaX: Int,
        deltaY: Int,
    ) {
        val own = selfPackage
        if (own != null && packageName == own) return
        synchronized(lock) {
            val state = displays[displayId]
            if (packageName == SYSTEM_UI_PACKAGE && state?.foregroundPackage != SYSTEM_UI_PACKAGE) {
                return
            }
            val session = scrollSessions[displayId] ?: return
            if (session.events.size < MAX_SCROLL_SAMPLES) {
                session.events.add(ScrollEventSample(bounds, deltaX, deltaY))
            }
        }
    }

    /**
     * 等待目标屏幕在动作完成后进入静默期。
     * - 无事件到达：等待 [initialQuietMs] 后快速返回 [SettleOutcome.QUIET]；
     * - 有内容/滚动事件：等待末次事件后静默满 [quietMs] 返回 [SettleOutcome.QUIET]；
     * - 有窗口切换事件：静默期延长至末次窗口切换后 [windowChangeQuietMs]；
     * - 持续事件不断：至 [maxWaitMs] 返回 [SettleOutcome.TIMEOUT]；
     * - [cancel] 或 [onDisconnected]：立即唤醒返回对应终态。
     */
    fun awaitSettle(
        token: SettleToken,
        initialQuietMs: Long = DEFAULT_INITIAL_QUIET_MS,
        quietMs: Long = DEFAULT_QUIET_MS,
        windowChangeQuietMs: Long = DEFAULT_WINDOW_CHANGE_QUIET_MS,
        maxWaitMs: Long = DEFAULT_MAX_WAIT_MS,
    ): SettleOutcome {
        val waitStartedAt = clock()
        val deadline = waitStartedAt + maxWaitMs.coerceAtLeast(0L)
        var outcome: SettleOutcome
        var cancelFn: ((Runnable) -> Unit)? = null
        var scheduleFn: ((Long, Runnable) -> Unit)? = null

        synchronized(lock) {
            val state = displays.getOrPut(token.displayId) { DisplayState() }
            activeWaiters++
            state.waiters++
            try {
                while (true) {
                    if (!attachedFlag || disconnectSeq != token.disconnectSeq) {
                        outcome = SettleOutcome.DISCONNECTED
                        break
                    }
                    if (state.cancelSeq != token.cancelSeq) {
                        outcome = SettleOutcome.CANCELLED
                        break
                    }
                    val now = clock()
                    val hasEvents = state.eventSeq != token.eventSeq
                    val hasWindowChange = state.lastWindowChangeAt > token.windowChangeAt
                    val targetReadyAt =
                        if (!hasEvents) {
                            waitStartedAt + initialQuietMs
                        } else {
                            val contentReady = state.lastEventAt + quietMs
                            val windowReady =
                                if (hasWindowChange) {
                                    state.lastWindowChangeAt + windowChangeQuietMs
                                } else {
                                    0L
                                }
                            maxOf(contentReady, windowReady)
                        }
                    if (now >= targetReadyAt) {
                        outcome = SettleOutcome.QUIET
                        break
                    }
                    if (now >= deadline) {
                        outcome = SettleOutcome.TIMEOUT
                        break
                    }
                    val waitMs = minOf(targetReadyAt, deadline) - now
                    if (waitMs <= 0L) continue
                    try {
                        waitOnLock(lock, waitMs)
                    } catch (_: InterruptedException) {
                        Thread.currentThread().interrupt()
                        outcome = SettleOutcome.CANCELLED
                        break
                    }
                }
            } finally {
                state.waiters--
                activeWaiters--
                if (attachedFlag) {
                    lastActiveAt = clock()
                    cancelFn = cancelIdleCallback
                    scheduleFn = scheduleIdleCallback
                }
            }
        }
        // 在锁外刷新空闲回落计时
        cancelFn?.invoke(idleFallbackRunnable)
        scheduleFn?.invoke(IDLE_FALLBACK_MS, idleFallbackRunnable)
        return outcome
    }

    private fun onIdleTimerFired() {
        var needCollapse = false
        var rescheduleDelay = 0L
        var maskFn: ((Boolean) -> Unit)? = null
        var scheduleFn: ((Long, Runnable) -> Unit)? = null

        synchronized(lock) {
            if (!attachedFlag || !expanded) return
            if (activeWaiters > 0 || scrollActiveCount.get() > 0) {
                rescheduleDelay = IDLE_FALLBACK_MS
                scheduleFn = scheduleIdleCallback
            } else {
                val elapsed = clock() - lastActiveAt
                if (elapsed < IDLE_FALLBACK_MS) {
                    rescheduleDelay = (IDLE_FALLBACK_MS - elapsed).coerceAtLeast(1L)
                    scheduleFn = scheduleIdleCallback
                } else {
                    expanded = false
                    needCollapse = true
                    maskFn = applyMaskCallback
                }
            }
        }
        if (needCollapse) {
            maskFn?.invoke(false)
        } else if (rescheduleDelay > 0L) {
            scheduleFn?.invoke(rescheduleDelay, idleFallbackRunnable)
        }
    }

    companion object {
        const val LIGHTWEIGHT_EVENT_TYPES =
            AccessibilityEvent.TYPE_WINDOW_STATE_CHANGED or AccessibilityEvent.TYPE_WINDOWS_CHANGED

        const val ACTIVE_EVENT_TYPES =
            LIGHTWEIGHT_EVENT_TYPES or
                AccessibilityEvent.TYPE_WINDOW_CONTENT_CHANGED or
                AccessibilityEvent.TYPE_VIEW_SCROLLED

        const val LIGHTWEIGHT_TIMEOUT_MS = 200L
        const val ACTIVE_TIMEOUT_MS = 50L
        const val IDLE_FALLBACK_MS = 10_000L
        const val THROTTLE_MS = 25L

        const val DEFAULT_INITIAL_QUIET_MS = 180L
        const val DEFAULT_QUIET_MS = 180L
        const val DEFAULT_WINDOW_CHANGE_QUIET_MS = 380L
        const val DEFAULT_MAX_WAIT_MS = 1_400L

        const val SCROLL_INITIAL_QUIET_MS = 240L
        const val SCROLL_QUIET_MS = 160L
        const val SCROLL_WINDOW_CHANGE_QUIET_MS = 320L
        const val SCROLL_MAX_WAIT_MS = 1_600L

        private const val SYSTEM_UI_PACKAGE = "com.android.systemui"
        private const val MAX_SCROLL_SAMPLES = 64

        @Suppress("PLATFORM_CLASS_MAPPED_TO_KOTLIN")
        internal val DEFAULT_WAIT: (Any, Long) -> Unit = { monitor, ms ->
            (monitor as java.lang.Object).wait(ms)
        }
    }
}

/** 全局单例追踪器，连接 [ZetaAccessibilityService]、[PhoneTools] 与 [ScreenControls]。 */
internal object UiSettleTracker {
    private val engine = UiSettleEngine()

    const val LIGHTWEIGHT_EVENT_TYPES = UiSettleEngine.LIGHTWEIGHT_EVENT_TYPES
    const val ACTIVE_EVENT_TYPES = UiSettleEngine.ACTIVE_EVENT_TYPES
    const val LIGHTWEIGHT_TIMEOUT_MS = UiSettleEngine.LIGHTWEIGHT_TIMEOUT_MS
    const val ACTIVE_TIMEOUT_MS = UiSettleEngine.ACTIVE_TIMEOUT_MS
    const val IDLE_FALLBACK_MS = UiSettleEngine.IDLE_FALLBACK_MS

    val isAttached: Boolean
        get() = engine.isAttached

    val isMaskExpanded: Boolean
        get() = engine.isMaskExpanded

    fun foregroundPackage(displayId: Int): String? = engine.foregroundPackage(displayId)

    fun isScrollTrackingActive(displayId: Int): Boolean = engine.isScrollTrackingActive(displayId)

    fun onConnected(
        packageName: String,
        applyMask: (active: Boolean) -> Unit,
        scheduleIdle: (delayMs: Long, task: Runnable) -> Unit,
        cancelIdle: (task: Runnable) -> Unit,
    ) = engine.onConnected(packageName, applyMask, scheduleIdle, cancelIdle)

    fun onDisconnected() = engine.onDisconnected()

    fun cancel(displayId: Int) = engine.cancel(displayId)

    fun beginAction(displayId: Int): SettleToken = engine.beginAction(displayId)

    fun beginScrollTracking(displayId: Int): ScrollTrackingSession =
        engine.beginScrollTracking(displayId)

    fun snapshotScrollEvents(session: ScrollTrackingSession): List<ScrollEventSample> =
        engine.snapshotScrollEvents(session)

    fun endScrollTracking(session: ScrollTrackingSession) = engine.endScrollTracking(session)

    fun onEvent(
        displayId: Int,
        eventType: Int,
        packageName: String?,
        isImeWindow: Boolean = false,
        updatesForeground: Boolean = !isImeWindow,
    ): Boolean =
        engine.onEvent(
            displayId,
            eventType,
            packageName,
            isImeWindow = isImeWindow,
            updatesForeground = updatesForeground,
        )

    fun onScrollEvent(
        displayId: Int,
        packageName: String?,
        bounds: Box?,
        deltaX: Int,
        deltaY: Int,
    ) = engine.onScrollEvent(displayId, packageName, bounds, deltaX, deltaY)

    fun awaitSettle(
        token: SettleToken,
        initialQuietMs: Long = UiSettleEngine.DEFAULT_INITIAL_QUIET_MS,
        quietMs: Long = UiSettleEngine.DEFAULT_QUIET_MS,
        windowChangeQuietMs: Long = UiSettleEngine.DEFAULT_WINDOW_CHANGE_QUIET_MS,
        maxWaitMs: Long = UiSettleEngine.DEFAULT_MAX_WAIT_MS,
    ): SettleOutcome =
        engine.awaitSettle(
            token = token,
            initialQuietMs = initialQuietMs,
            quietMs = quietMs,
            windowChangeQuietMs = windowChangeQuietMs,
            maxWaitMs = maxWaitMs,
        )
}
