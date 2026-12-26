package com.dzshzx.zeta.phone

import java.util.concurrent.CountDownLatch
import java.util.concurrent.ExecutorService
import java.util.concurrent.LinkedBlockingQueue
import java.util.concurrent.ThreadFactory
import java.util.concurrent.ThreadPoolExecutor
import java.util.concurrent.TimeUnit
import java.util.concurrent.atomic.AtomicInteger

/**
 * 屏幕无障碍控件快照三态结果：
 * - [Ready]：700ms 预算内读到最新快照，保留活体 `Seen.node` 供持锁单线程动作（如 `ACTION_SET_TEXT` / `clickNode`）使用；
 * - [ServiceOff]：无障碍服务未开启或未就绪；
 * - [TimedOut]：目标屏无障碍 IPC 超时、在途单飞快败或处于超时冷却期，携带轻量元数据供调用方直接走视觉截图降级。
 */
internal sealed class SnapshotResult {
    data class Ready(val snapshot: ScreenSnapshot) : SnapshotResult()

    data object ServiceOff : SnapshotResult()

    data class TimedOut(val imeShown: Boolean, val topPkg: String?) : SnapshotResult()
}

/**
 * 单次有界无障碍读操作的结果：
 * - [Success]：在预算内完成并返回结果；
 * - [TimedOut]：超过等待预算立即返回，后台迟到结果绝不写回调用方；
 * - [SkippedInFlight]：同一 `displayId` 尚有在途任务未结束，0ms 立即快败，绝不派发第 2 条工作线程；
 * - [SkippedCooldown]：该 `displayId` 刚发生超时且处于冷却窗口内，0ms 立即快败；
 * - [Cancelled]：调用线程已中断或在等待期间被中断（如 `release_gui` / MCP cancel），保留中断标志立即返回。
 */
internal sealed class A11yReadOutcome<out T> {
    data class Success<out T>(val value: T) : A11yReadOutcome<T>()

    data object TimedOut : A11yReadOutcome<Nothing>()

    data object SkippedInFlight : A11yReadOutcome<Nothing>()

    data object SkippedCooldown : A11yReadOutcome<Nothing>()

    data object Cancelled : A11yReadOutcome<Nothing>()
}

internal fun <T> A11yReadOutcome<T>.valueOrNull(): T? = (this as? A11yReadOutcome.Success)?.value

/**
 * 有界无障碍读执行器：防单屏应用 ANR / Binder IPC 5s 级联卡死。
 * - **进程级固定 3 线程守护池（永不回收线程）**：规避 AOSP `AccessibilityInteractionClient.sClients` 按线程 ID 永久缓存 native
 *   `BBinder` 导致的泄漏；工作线程内捕获全部异常，防止线程池销毁并重建线程。
 * - **按 `displayId` 严格单飞（Single-Flight）**：同一块屏在途任务未结束前，后续同屏请求 0ms 立即返回
 *   [A11yReadOutcome.SkippedInFlight]，绝不向卡死屏派发第 2 条线程，且不影响其他 `displayId` 并发读取。
 * - **超时冷却 + 切包即刻清零**：仅在发生超时时，于等待超时当下及阻塞任务最终结束时记录 [cooldownMs] 冷却窗口； [onPackageChanged]
 *   立即清零对应屏冷却，但不破坏仍在途任务的单飞保护。
 * - **即时响应中断**：等待期间遇 [InterruptedException] 立即恢复线程中断标志并返回 [A11yReadOutcome.Cancelled]，零死锁。
 * - **锁序保证**：内部 [lock] 为纯叶子锁，绝不持锁执行外部 `block`、队列提交或阻塞等待。
 */
internal class A11yReadExecutor(
    private val clockMs: () -> Long = DEFAULT_CLOCK_MS,
    private val defaultTimeoutMs: Long = DEFAULT_TIMEOUT_MS,
    private val cooldownMs: Long = COOLDOWN_MS,
    private val workerPool: ExecutorService = sharedPool,
) {
    init {
        require(defaultTimeoutMs > 0L) { "defaultTimeoutMs must be > 0, got $defaultTimeoutMs" }
        require(cooldownMs >= 0L) { "cooldownMs must be >= 0, got $cooldownMs" }
    }

    private enum class FlightPhase {
        QUEUED,
        RUNNING,
        FINISHED,
    }

    private class Flight<T>(val deadlineNs: Long) {
        val done = CountDownLatch(1)
        val settledOrTimedOut = CountDownLatch(1)
        var phase: FlightPhase = FlightPhase.QUEUED
        var abandoned: Boolean = false
        var timedOut: Boolean = false
        var packageChanged: Boolean = false
        var hasResult: Boolean = false
        var result: Any? = null
        var failure: Throwable? = null
    }

    private class DisplayState {
        var inFlight: Flight<*>? = null
        var cooldownUntilMs: Long? = null
    }

    private val lock = Any()
    private val displays = HashMap<Int, DisplayState>()

    /**
     * 在固定守护池上对 [displayId] 执行有界读操作，最多等待 [timeoutMs] 毫秒。 若 [block]
     * 在预算内抛出异常，则在调用线程原样重新抛出，且工作线程保持存活不重建； 若在超时或取消后才完成或抛错，后台迟到结果与异常均静默丢弃，绝不写回调用方。
     */
    fun <T> execute(
        displayId: Int,
        timeoutMs: Long = defaultTimeoutMs,
        block: () -> T,
    ): A11yReadOutcome<T> {
        require(timeoutMs > 0L) { "timeoutMs must be > 0, got $timeoutMs" }
        if (Thread.currentThread().isInterrupted) {
            return A11yReadOutcome.Cancelled
        }

        val callerDeadlineNs = System.nanoTime() + TimeUnit.MILLISECONDS.toNanos(timeoutMs)
        var claimed: Flight<T>? = null
        var waitTarget: Flight<*>? = null
        var waitNs = 0L
        while (claimed == null) {
            synchronized(lock) {
                if (Thread.currentThread().isInterrupted) {
                    return A11yReadOutcome.Cancelled
                }
                val now = clockMs()
                val nowNs = System.nanoTime()
                pruneExpiredDisplaysLocked(now)
                val existing = displays[displayId]
                val active = existing?.inFlight
                if (active != null) {
                    if (active.timedOut) {
                        return A11yReadOutcome.SkippedInFlight
                    }
                    val flightRemNs = active.deadlineNs - nowNs
                    if (flightRemNs <= 0L) {
                        if (active.abandoned) {
                            active.timedOut = true
                            if (cooldownMs > 0L && !active.packageChanged) {
                                existing.cooldownUntilMs = now + cooldownMs
                            }
                            active.settledOrTimedOut.countDown()
                        }
                        return A11yReadOutcome.SkippedInFlight
                    }
                    val callerRemNs = callerDeadlineNs - nowNs
                    if (callerRemNs <= 0L) {
                        return A11yReadOutcome.SkippedInFlight
                    }
                    waitTarget = active
                    waitNs = minOf(callerRemNs, flightRemNs)
                } else {
                    if (existing != null) {
                        val until = existing.cooldownUntilMs
                        if (until != null) {
                            if (until - now > 0L) {
                                return A11yReadOutcome.SkippedCooldown
                            }
                            existing.cooldownUntilMs = null
                        }
                    }
                    val remainingNs = callerDeadlineNs - nowNs
                    if (remainingNs <= 0L) {
                        return A11yReadOutcome.TimedOut
                    }
                    val state = existing ?: DisplayState().also { displays[displayId] = it }
                    val fresh = Flight<T>(deadlineNs = callerDeadlineNs)
                    state.inFlight = fresh
                    claimed = fresh
                }
            }
            val toWait = waitTarget
            if (toWait != null) {
                waitTarget = null
                try {
                    toWait.settledOrTimedOut.await(waitNs, TimeUnit.NANOSECONDS)
                } catch (_: InterruptedException) {
                    Thread.currentThread().interrupt()
                    return A11yReadOutcome.Cancelled
                }
            }
        }
        val flight = claimed

        val runnable = Runnable { runFlight(displayId, flight, block) }
        try {
            workerPool.execute(runnable)
        } catch (t: Throwable) {
            synchronized(lock) {
                flight.phase = FlightPhase.FINISHED
                flight.abandoned = true
                val state = displays[displayId]
                if (state != null) {
                    if (state.inFlight === flight) state.inFlight = null
                    pruneIfIdleLocked(displayId, state)
                }
            }
            flight.done.countDown()
            flight.settledOrTimedOut.countDown()
            throw t
        }

        val remainingWaitNs = callerDeadlineNs - System.nanoTime()
        val completed =
            if (remainingWaitNs <= 0L) {
                false
            } else {
                try {
                    flight.done.await(remainingWaitNs, TimeUnit.NANOSECONDS)
                } catch (_: InterruptedException) {
                    onCallerInterrupted(displayId, flight, runnable)
                    Thread.currentThread().interrupt()
                    return A11yReadOutcome.Cancelled
                }
            }

        if (!completed) {
            onCallerTimedOut(displayId, flight, runnable)
            return A11yReadOutcome.TimedOut
        }

        val outcomeResult: Any?
        val outcomeFailure: Throwable?
        synchronized(lock) {
            outcomeFailure = flight.failure
            outcomeResult = flight.result
            flight.result = null
        }
        if (outcomeFailure != null) throw outcomeFailure
        @Suppress("UNCHECKED_CAST")
        return A11yReadOutcome.Success(outcomeResult as T)
    }

    /**
     * 执行有界屏幕快照读取并映射为三态 [SnapshotResult]：
     * - [serviceAvailable] 为 false 或 [read] 返回 null 时返回 [SnapshotResult.ServiceOff]；
     * - 超时 / 在途单飞快败 / 冷却快败返回 [SnapshotResult.TimedOut]，触发调用方走视觉降级；
     * - 调用线程被中断时保留中断标志并立即返回，不触发额外回调。
     */
    fun readSnapshot(
        displayId: Int,
        serviceAvailable: Boolean = true,
        timeoutMs: Long = defaultTimeoutMs,
        imeShownOnTimeout: () -> Boolean = { false },
        topPkgOnTimeout: () -> String? = { null },
        read: () -> ScreenSnapshot?,
    ): SnapshotResult {
        if (!serviceAvailable) return SnapshotResult.ServiceOff
        return when (val outcome = execute(displayId, timeoutMs, read)) {
            is A11yReadOutcome.Success ->
                outcome.value?.let(SnapshotResult::Ready) ?: SnapshotResult.ServiceOff
            A11yReadOutcome.TimedOut,
            A11yReadOutcome.SkippedInFlight,
            A11yReadOutcome.SkippedCooldown ->
                SnapshotResult.TimedOut(
                    imeShown = runCatching(imeShownOnTimeout).getOrDefault(false),
                    topPkg = runCatching(topPkgOnTimeout).getOrNull(),
                )
            A11yReadOutcome.Cancelled -> SnapshotResult.TimedOut(imeShown = false, topPkg = null)
        }
    }

    /** 前台包切换通知：立即清零对应 [displayId] 的超时冷却窗口，绝不清除仍在途任务的单飞保护；若旧包阻塞任务在切包后才结束，也不再向新包施加过期冷却。 */
    fun onPackageChanged(displayId: Int) {
        synchronized(lock) {
            val state = displays[displayId] ?: return
            state.cooldownUntilMs = null
            state.inFlight?.packageChanged = true
            pruneIfIdleLocked(displayId, state)
        }
    }

    /** 查询指定 [displayId] 当前是否仍有在途读任务。 */
    fun isInFlight(displayId: Int): Boolean =
        synchronized(lock) { displays[displayId]?.inFlight != null }

    /** 查询指定 [displayId] 剩余冷却毫秒数（无冷却或已过期返回 0）。 */
    fun remainingCooldownMs(displayId: Int): Long =
        synchronized(lock) {
            val state = displays[displayId] ?: return 0L
            val until = state.cooldownUntilMs ?: return 0L
            val remaining = until - clockMs()
            if (remaining > 0L) {
                remaining
            } else {
                state.cooldownUntilMs = null
                pruneIfIdleLocked(displayId, state)
                0L
            }
        }

    /** 仅供单元测试确定性等待某屏在途任务完整收尾（包含 `inFlight` 清理与冷却窗口写入）。 */
    internal fun awaitInFlightForTest(displayId: Int, timeoutMs: Long = 2_000L): Boolean {
        val latch = synchronized(lock) { displays[displayId]?.inFlight?.done } ?: return true
        return latch.await(timeoutMs, TimeUnit.MILLISECONDS)
    }

    private fun <T> runFlight(displayId: Int, flight: Flight<T>, block: () -> T) {
        val shouldRun =
            synchronized(lock) {
                if (flight.phase != FlightPhase.QUEUED) {
                    false
                } else {
                    flight.phase = FlightPhase.RUNNING
                    true
                }
            }
        if (!shouldRun) {
            flight.done.countDown()
            flight.settledOrTimedOut.countDown()
            return
        }

        var value: Any? = null
        var hasValue = false
        var failure: Throwable? = null
        try {
            value = block()
            hasValue = true
        } catch (t: Throwable) {
            failure = t
        } finally {
            // 清理工作线程可能残留的中断位，确保固定池常驻线程处于干净状态
            Thread.interrupted()
            synchronized(lock) {
                flight.phase = FlightPhase.FINISHED
                if (!flight.abandoned) {
                    if (hasValue) {
                        flight.result = value
                        flight.hasResult = true
                    } else {
                        flight.failure = failure
                    }
                }
                val state = displays[displayId]
                if (state != null) {
                    if (state.inFlight === flight) {
                        state.inFlight = null
                    }
                    if (flight.timedOut && cooldownMs > 0L && !flight.packageChanged) {
                        state.cooldownUntilMs = clockMs() + cooldownMs
                    }
                    pruneIfIdleLocked(displayId, state)
                }
            }
            flight.done.countDown()
            flight.settledOrTimedOut.countDown()
        }
    }

    private fun onCallerTimedOut(displayId: Int, flight: Flight<*>, runnable: Runnable) {
        var removeFromQueue = false
        synchronized(lock) {
            flight.timedOut = true
            flight.abandoned = true
            flight.result = null
            flight.hasResult = false
            val existing = displays[displayId]
            if (flight.phase == FlightPhase.QUEUED) {
                flight.phase = FlightPhase.FINISHED
                if (existing?.inFlight === flight) {
                    existing.inFlight = null
                }
                removeFromQueue = true
            }
            if (cooldownMs > 0L && !flight.packageChanged) {
                if (existing == null || existing.inFlight == null || existing.inFlight === flight) {
                    val state = existing ?: DisplayState().also { displays[displayId] = it }
                    state.cooldownUntilMs = clockMs() + cooldownMs
                }
            } else if (existing != null) {
                pruneIfIdleLocked(displayId, existing)
            }
        }
        if (removeFromQueue) {
            (workerPool as? ThreadPoolExecutor)?.remove(runnable)
        }
        flight.settledOrTimedOut.countDown()
    }

    private fun onCallerInterrupted(displayId: Int, flight: Flight<*>, runnable: Runnable) {
        var removeFromQueue = false
        synchronized(lock) {
            flight.abandoned = true
            flight.result = null
            flight.hasResult = false
            val state = displays[displayId]
            if (state != null) {
                if (flight.phase == FlightPhase.QUEUED) {
                    flight.phase = FlightPhase.FINISHED
                    if (state.inFlight === flight) {
                        state.inFlight = null
                    }
                    removeFromQueue = true
                }
                pruneIfIdleLocked(displayId, state)
            }
        }
        if (removeFromQueue) {
            (workerPool as? ThreadPoolExecutor)?.remove(runnable)
            flight.settledOrTimedOut.countDown()
        }
    }

    private fun pruneIfIdleLocked(displayId: Int, state: DisplayState) {
        if (state.inFlight == null && state.cooldownUntilMs == null) {
            displays.remove(displayId)
        }
    }

    private fun pruneExpiredDisplaysLocked(now: Long) {
        if (displays.size <= MAX_TRACKED_DISPLAYS) return
        val it = displays.entries.iterator()
        while (it.hasNext()) {
            val state = it.next().value
            if (state.inFlight != null) continue
            val until = state.cooldownUntilMs
            if (until == null || until - now <= 0L) {
                it.remove()
            }
        }
    }

    companion object {
        /** 默认单次无障碍读总预算（毫秒）。 */
        const val DEFAULT_TIMEOUT_MS = 700L

        /** 超时后同屏冷却时长（毫秒）。 */
        const val COOLDOWN_MS = 1_500L

        /** 进程级固定常驻工作线程数，永不回收以防 `AccessibilityInteractionClient` 按线程泄漏 `BBinder`。 */
        const val WORKER_POOL_SIZE = 3

        private const val THREAD_NAME_PREFIX = "zeta-a11y-read-"
        private const val MAX_TRACKED_DISPLAYS = 16

        private val DEFAULT_CLOCK_MS: () -> Long = {
            Math.floorDiv(System.nanoTime(), 1_000_000L)
        }

        /** 进程级固定 3 线程守护池（永不回收核心线程）。 */
        internal val sharedPool: ThreadPoolExecutor by lazy { createFixedWorkerPool() }

        /** 进程级默认无障碍读执行器单例。 */
        internal val shared: A11yReadExecutor by lazy { A11yReadExecutor() }

        internal fun createFixedWorkerPool(
            poolSize: Int = WORKER_POOL_SIZE,
            threadNamePrefix: String = THREAD_NAME_PREFIX,
        ): ThreadPoolExecutor {
            require(poolSize >= 1) { "poolSize must be >= 1, got $poolSize" }
            val seq = AtomicInteger(0)
            val factory = ThreadFactory { runnable ->
                Thread(runnable, "$threadNamePrefix${seq.incrementAndGet()}").apply {
                    isDaemon = true
                }
            }
            return ThreadPoolExecutor(
                    poolSize,
                    poolSize,
                    0L,
                    TimeUnit.MILLISECONDS,
                    LinkedBlockingQueue(),
                    factory,
                )
                .apply { allowCoreThreadTimeOut(false) }
        }
    }
}

/**
 * 慢/自绘 App 无障碍探树记忆（纯 JVM 可测）： 记录 `(displayId, pkg)` 连续 [FAILURE_THRESHOLD] 次无障碍超时或空壳（无有效交互节点）， 自动启用
 * [FAST_VISION_TTL_MS]（60s）`fast_vision` 快速通道跳过 700ms 探树； 切包、读到有效控件树或调用方显式指定 `observe_mode="tree"`
 * 时立即失效。
 */
internal class SlowA11yAppMemory(
    private val clockMs: () -> Long = { Math.floorDiv(System.nanoTime(), 1_000_000L) },
    private val failureThreshold: Int = FAILURE_THRESHOLD,
    private val ttlMs: Long = FAST_VISION_TTL_MS,
) {
    private data class Key(val displayId: Int, val pkg: String)

    private class Entry(var consecutiveFailures: Int = 0, var fastVisionUntilMs: Long = 0L)

    private val lock = Any()
    private val entries = HashMap<Key, Entry>()
    private val activePkgByDisplay = HashMap<Int, String>()

    /** 检查当前 `(displayId, pkg)` 是否应跳过探树直接走 `fast_vision`。切包时自动失效旧包记录。 */
    fun shouldUseFastVision(displayId: Int, pkg: String?): Boolean {
        if (pkg.isNullOrBlank()) return false
        synchronized(lock) {
            syncPackageLocked(displayId, pkg)
            val entry = entries[Key(displayId, pkg)] ?: return false
            val until = entry.fastVisionUntilMs
            if (until == 0L) return false
            if (until - clockMs() > 0L) return true
            entry.fastVisionUntilMs = 0L
            entry.consecutiveFailures = 0
            return false
        }
    }

    /** 记录一次无障碍超时或空壳；返回是否刚达到阈值并开启 `fast_vision` 快速通道。 */
    fun recordFailure(displayId: Int, pkg: String?): Boolean {
        if (pkg.isNullOrBlank()) return false
        synchronized(lock) {
            syncPackageLocked(displayId, pkg)
            val entry = entries.getOrPut(Key(displayId, pkg)) { Entry() }
            entry.consecutiveFailures++
            if (entry.consecutiveFailures >= failureThreshold) {
                entry.fastVisionUntilMs = clockMs() + ttlMs
                return true
            }
            return false
        }
    }

    /** 记录一次健康控件树读取，立即清零失败计数与快速通道。 */
    fun recordHealthy(displayId: Int, pkg: String?) {
        if (pkg.isNullOrBlank()) return
        synchronized(lock) {
            syncPackageLocked(displayId, pkg)
            entries.remove(Key(displayId, pkg))
        }
    }

    /** 显式失效指定 `(displayId, pkg)` 或该屏全部记忆（例如 `observe_mode="tree"`）。 */
    fun invalidate(displayId: Int, pkg: String? = null) {
        synchronized(lock) {
            if (pkg != null) {
                entries.remove(Key(displayId, pkg))
                if (activePkgByDisplay[displayId] == pkg) activePkgByDisplay.remove(displayId)
            } else {
                entries.keys.removeAll { it.displayId == displayId }
                activePkgByDisplay.remove(displayId)
            }
        }
    }

    /** 切包通知：离开前台的旧包快速通道记忆立即失效。 */
    fun onPackageChanged(displayId: Int, newPkg: String?) {
        synchronized(lock) {
            val prev = activePkgByDisplay[displayId]
            if (prev != null && prev != newPkg) {
                entries.remove(Key(displayId, prev))
            }
            if (newPkg.isNullOrBlank()) {
                activePkgByDisplay.remove(displayId)
            } else {
                activePkgByDisplay[displayId] = newPkg
            }
        }
    }

    private fun syncPackageLocked(displayId: Int, pkg: String) {
        val prev = activePkgByDisplay[displayId]
        if (prev != null && prev != pkg) {
            entries.remove(Key(displayId, prev))
        }
        activePkgByDisplay[displayId] = pkg
    }

    companion object {
        const val FAILURE_THRESHOLD = 2
        const val FAST_VISION_TTL_MS = 60_000L
    }
}
