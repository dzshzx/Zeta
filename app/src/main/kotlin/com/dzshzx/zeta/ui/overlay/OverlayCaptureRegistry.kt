package com.dzshzx.zeta.ui.overlay

import android.os.Handler
import android.os.Looper
import android.view.Choreographer
import com.dzshzx.zeta.core.diag.DiagLog
import com.dzshzx.zeta.core.diag.DiagTopic
import java.util.concurrent.CountDownLatch
import java.util.concurrent.TimeUnit
import java.util.concurrent.atomic.AtomicBoolean

/** 受截屏隐身协调器追踪的单个 `TYPE_ACCESSIBILITY_OVERLAY` 窗口句柄。 */
internal interface CaptureOverlayHandle {
    val title: String
    val displayId: Int
    val isMainDisplay: Boolean
    val isAttached: Boolean
    var windowAlpha: Float

    fun applyWindowAlpha()
}

/** 可注入的主线程调度与 VSYNC 帧回调接口，供纯 JVM 单元测试验证严格 2-VSYNC 时序。 */
internal interface CaptureFrameScheduler {
    fun isMainThread(): Boolean

    fun postOnMain(task: Runnable)

    fun postNextFrame(callback: () -> Unit)
}

/**
 * 本进程 `TYPE_ACCESSIBILITY_OVERLAY` 浮层的统一登记与无 LSPosed 截屏隐身协调器：
 * - 追踪全部 4 类浮层（`ZetaCapsule`、`ZetaMaterialize`、`ZetaResultCard`、`ZetaDragTargets`）及任何其余
 *   [OverlayWindow]；
 * - 无已挂载浮层时 0ms 直通（0 次主线程切换、0 次 VSYNC 等待）；
 * - 有已挂载浮层时在主线程置 `params.alpha = 0f` 并 `updateViewLayout`，严格等待连续 2 个 VSYNC（双层嵌套
 *   `Choreographer.postFrameCallback`）后执行截屏，在 `finally` 中必将 `alpha` 立即还原为原值（默认 `1f`）；
 * - 支持磁贴在 `collapsePanels()` 前显式调用 [hideOverlaysForPendingCapture]，与通知栏收起等待完全重叠。
 */
internal class OverlayCaptureCoordinator(
    private val scheduler: CaptureFrameScheduler,
    private val vsyncTimeoutMs: Long = DEFAULT_VSYNC_TIMEOUT_MS,
    private val mainOpTimeoutMs: Long = DEFAULT_MAIN_OP_TIMEOUT_MS,
) {
    private val lock = Any()
    private val registered = LinkedHashSet<CaptureOverlayHandle>()
    private val preparing = HashSet<CaptureOverlayHandle>()
    private val savedAlphas = HashMap<CaptureOverlayHandle, Float>()
    private var allMainHiddenDepth = 0
    private val hiddenDepthByDisplay = HashMap<Int, Int>()

    /** 主屏当前是否存在已挂载浮层。 */
    fun hasMountedMainOverlays(): Boolean =
        synchronized(lock) { registered.any { it.isMainDisplay && it.isAttached } }

    /** 指定屏幕当前是否存在已挂载浮层。 */
    fun hasMountedOverlays(displayId: Int): Boolean =
        synchronized(lock) { registered.any { it.displayId == displayId && it.isAttached } }

    /** 当前已登记浮层标题快照（诊断与单测用）。 */
    fun mountedTitles(displayId: Int? = null): List<String> =
        synchronized(lock) { targetsLocked(displayId).map { it.title } }

    /** `addView` 前调用：若当前正处于截屏隐身态，登记为 `preparing` 并预置 `alpha = 0f` 避免首帧闪入画面。 */
    fun prepareShow(handle: CaptureOverlayHandle) {
        val shouldHide =
            synchronized(lock) {
                if (isHiddenLocked(handle)) {
                    preparing.add(handle)
                    if (handle !in savedAlphas) {
                        savedAlphas[handle] = positiveOrDefault(handle.windowAlpha)
                    }
                    true
                } else {
                    false
                }
            }
        if (shouldHide) {
            handle.windowAlpha = 0f
        }
    }

    /** `addView` 成功后调用：移出 `preparing`、登记句柄并同步对齐当前隐身/可见态（消除 `addView` 窗口期竞态）。 */
    fun registerPreparedShow(handle: CaptureOverlayHandle) {
        var applyAlpha: Float? = null
        synchronized(lock) {
            preparing.remove(handle)
            registered.add(handle)
            if (isHiddenLocked(handle)) {
                if (handle !in savedAlphas) {
                    savedAlphas[handle] = positiveOrDefault(handle.windowAlpha)
                }
                applyAlpha = 0f
            } else {
                val restored = savedAlphas.remove(handle)
                if (restored != null) {
                    applyAlpha = restored
                }
            }
        }
        val next = applyAlpha ?: return
        runOrPostOnMain {
            val stillMatches =
                synchronized(lock) {
                    if (next == 0f) {
                        handle in registered && isHiddenLocked(handle)
                    } else {
                        handle in registered && !isHiddenLocked(handle)
                    }
                }
            if (stillMatches && handle.isAttached) {
                handle.windowAlpha = next
                handle.applyWindowAlpha()
            }
        }
    }

    /** `addView` 失败或被放弃时调用：移出 `preparing` 并撤回 `prepareShow` 期间暂存的 `alpha = 0f`。 */
    fun cancelPreparedShow(handle: CaptureOverlayHandle) {
        val restore =
            synchronized(lock) {
                preparing.remove(handle)
                if (handle in registered) null else savedAlphas.remove(handle)
            }
        if (restore != null) {
            handle.windowAlpha = restore
        }
    }

    /** 直接登记一个已经挂载的句柄（供纯 JVM 单测或非 [prepareShow] 流程使用）。 */
    fun register(handle: CaptureOverlayHandle) {
        registerPreparedShow(handle)
    }

    /** 窗口移除前注销：清理登记并还原 `params.alpha`（供复用同一实例时重新展示）。 */
    fun unregister(handle: CaptureOverlayHandle) {
        val restore =
            synchronized(lock) {
                preparing.remove(handle)
                registered.remove(handle)
                savedAlphas.remove(handle)
            }
        if (restore != null) {
            handle.windowAlpha = restore
        }
    }

    private class HideAcquisition(
        val handle: ReleaseHandle,
        val toHide: List<CaptureOverlayHandle>,
    )

    private fun acquireHide(displayId: Int?): HideAcquisition =
        synchronized(lock) {
            incrementDepthLocked(displayId)
            val targets = targetsLocked(displayId)
            for (h in targets) {
                if (h !in savedAlphas) {
                    savedAlphas[h] = positiveOrDefault(h.windowAlpha)
                }
            }
            HideAcquisition(ReleaseHandle(displayId), targets)
        }

    private fun hideTargetsOnMain(toHide: List<CaptureOverlayHandle>) {
        runOnMainAndWait(allowInterruptSkip = false) {
            for (h in toHide) {
                val active = synchronized(lock) { h in registered && isHiddenLocked(h) }
                if (active && h.isAttached) {
                    h.windowAlpha = 0f
                    h.applyWindowAlpha()
                }
            }
        }
    }

    /**
     * 立即在主线程将目标屏当前已挂载浮层置 `alpha = 0f` 并提交 `updateViewLayout`，返回幂等的还原句柄。 若当前无已挂载浮层，则 0ms
     * 返回（不派发主线程任务），但仍持引用计数保护执行窗口期新挂载浮层首帧隐身。
     */
    fun hideOverlaysForPendingCapture(displayId: Int? = null): AutoCloseable {
        val acquired = acquireHide(displayId)
        if (acquired.toHide.isEmpty()) {
            return acquired.handle
        }
        try {
            hideTargetsOnMain(acquired.toHide)
        } catch (t: Throwable) {
            val wasInterrupted = t is InterruptedException
            acquired.handle.close()
            if (wasInterrupted) Thread.currentThread().interrupt()
            throw t
        }
        return acquired.handle
    }

    /**
     * 在隐身保护下执行 [block]（单次加锁完成判定与隐身计数，杜绝 TOCTOU 漏等 2-VSYNC）：
     * - 无已挂载浮层时 0ms 直通（0 次主线程切换、0 次 VSYNC 等待）；
     * - 有已挂载浮层且在后台线程时，置 `alpha = 0f` -> 等待连续 2 个 VSYNC -> 执行 [block] -> `finally` 立即还原；
     * - 主线程调用时跳过同步 VSYNC 阻塞以防死锁。
     */
    fun <T> withOverlaysHiddenForCapture(displayId: Int? = null, block: () -> T): T {
        if (scheduler.isMainThread()) {
            val hasOverlays = synchronized(lock) { targetsLocked(displayId).isNotEmpty() }
            if (hasOverlays) {
                DiagLog.warn(DiagTopic.Phone, "主线程调用 withOverlaysHiddenForCapture，跳过同步 VSYNC 等待")
            }
            return block()
        }
        val acquired = acquireHide(displayId)
        if (acquired.toHide.isEmpty()) {
            return acquired.handle.use { block() }
        }
        try {
            hideTargetsOnMain(acquired.toHide)
            awaitTwoVsyncs()
            return block()
        } finally {
            acquired.handle.close()
        }
    }

    private fun awaitTwoVsyncs() {
        val done = CountDownLatch(1)
        scheduler.postOnMain {
            // 双层嵌套 postFrameCallback：确保 alpha=0f 经布局提交与 SurfaceFlinger 至少 2 个 VSYNC 锁存
            scheduler.postNextFrame { scheduler.postNextFrame { done.countDown() } }
        }
        if (!done.await(vsyncTimeoutMs, TimeUnit.MILLISECONDS)) {
            DiagLog.warn(DiagTopic.Phone, "等待浮层隐身 2 个 VSYNC 超时（${vsyncTimeoutMs}ms），继续执行")
        }
    }

    private fun releaseHide(displayId: Int?) {
        val toRestore = ArrayList<Pair<CaptureOverlayHandle, Float>>()
        val toResetAlphaOnly = ArrayList<Pair<CaptureOverlayHandle, Float>>()
        synchronized(lock) {
            decrementDepthLocked(displayId)
            val iterator = savedAlphas.entries.iterator()
            while (iterator.hasNext()) {
                val (h, alpha) = iterator.next()
                if (!isHiddenLocked(h)) {
                    when {
                        h in registered -> {
                            iterator.remove()
                            toRestore.add(h to alpha)
                        }
                        // 正处于 addView 窗口期：保留 savedAlphas 交由紧随其后的主线程
                        // registerPreparedShow/cancelPreparedShow 统一收尾并刷 updateViewLayout
                        h in preparing -> Unit
                        else -> {
                            iterator.remove()
                            toResetAlphaOnly.add(h to alpha)
                        }
                    }
                }
            }
        }
        if (toRestore.isEmpty() && toResetAlphaOnly.isEmpty()) return
        runOnMainAndWait(allowInterruptSkip = true) {
            for ((h, alpha) in toResetAlphaOnly) {
                val stillOrphan =
                    synchronized(lock) {
                        h !in registered && h !in preparing && !isHiddenLocked(h)
                    }
                if (stillOrphan) {
                    h.windowAlpha = alpha
                }
            }
            for ((h, alpha) in toRestore) {
                val shouldRestore = synchronized(lock) { h in registered && !isHiddenLocked(h) }
                if (shouldRestore && h.isAttached) {
                    h.windowAlpha = alpha
                    h.applyWindowAlpha()
                }
            }
        }
    }

    private fun runOrPostOnMain(action: () -> Unit) {
        if (scheduler.isMainThread()) {
            action()
        } else {
            scheduler.postOnMain(Runnable { action() })
        }
    }

    /**
     * 在主线程执行 [action] 并尽量等待完成；[allowInterruptSkip] 为 true（用于 `finally` 还原）时，
     * 即使调用线程已中断也仍必投递任务到主线程且绝不吞中断标志。
     */
    private fun runOnMainAndWait(allowInterruptSkip: Boolean, action: () -> Unit) {
        if (scheduler.isMainThread()) {
            action()
            return
        }
        val done = CountDownLatch(1)
        scheduler.postOnMain(
            Runnable {
                try {
                    action()
                } finally {
                    done.countDown()
                }
            },
        )
        if (allowInterruptSkip && Thread.currentThread().isInterrupted) {
            return
        }
        try {
            if (!done.await(mainOpTimeoutMs, TimeUnit.MILLISECONDS)) {
                DiagLog.warn(DiagTopic.Phone, "等待主线程更新浮层透明度超时（${mainOpTimeoutMs}ms）")
            }
        } catch (e: InterruptedException) {
            Thread.currentThread().interrupt()
            if (!allowInterruptSkip) throw e
        }
    }

    private fun targetsLocked(displayId: Int?): List<CaptureOverlayHandle> = registered.filter {
        val matchesDisplay = if (displayId == null) it.isMainDisplay else it.displayId == displayId
        matchesDisplay && it.isAttached
    }

    private fun isHiddenLocked(handle: CaptureOverlayHandle): Boolean =
        (allMainHiddenDepth > 0 && handle.isMainDisplay) ||
            (hiddenDepthByDisplay[handle.displayId] ?: 0) > 0

    private fun incrementDepthLocked(displayId: Int?) {
        if (displayId == null) {
            allMainHiddenDepth++
        } else {
            hiddenDepthByDisplay[displayId] = (hiddenDepthByDisplay[displayId] ?: 0) + 1
        }
    }

    private fun decrementDepthLocked(displayId: Int?) {
        if (displayId == null) {
            allMainHiddenDepth = (allMainHiddenDepth - 1).coerceAtLeast(0)
        } else {
            val next = (hiddenDepthByDisplay[displayId] ?: 0) - 1
            if (next <= 0) {
                hiddenDepthByDisplay.remove(displayId)
            } else {
                hiddenDepthByDisplay[displayId] = next
            }
        }
    }

    private fun positiveOrDefault(alpha: Float): Float =
        if (alpha.isFinite() && alpha > 0f) alpha else DEFAULT_ALPHA

    private inner class ReleaseHandle(private val displayId: Int?) : AutoCloseable {
        private val closed = AtomicBoolean(false)

        override fun close() {
            if (closed.compareAndSet(false, true)) {
                releaseHide(displayId)
            }
        }
    }

    companion object {
        const val DEFAULT_ALPHA = 1f
        const val DEFAULT_VSYNC_TIMEOUT_MS = 500L
        const val DEFAULT_MAIN_OP_TIMEOUT_MS = 500L
    }
}

private object AndroidCaptureFrameScheduler : CaptureFrameScheduler {
    private val mainHandler = Handler(Looper.getMainLooper())

    override fun isMainThread(): Boolean = Looper.myLooper() == Looper.getMainLooper()

    override fun postOnMain(task: Runnable) {
        mainHandler.post(task)
    }

    override fun postNextFrame(callback: () -> Unit) {
        Choreographer.getInstance().postFrameCallback { callback() }
    }
}

/** 进程级浮层登记与截屏隐身注册表。 */
internal object OverlayCaptureRegistry {
    const val TITLE_CAPSULE = "ZetaCapsule"
    const val TITLE_MATERIALIZE = "ZetaMaterialize"
    const val TITLE_RESULT_CARD = "ZetaResultCard"
    const val TITLE_DRAG_TARGETS = "ZetaDragTargets"

    val KNOWN_WINDOW_TITLES: Set<String> =
        setOf(TITLE_CAPSULE, TITLE_MATERIALIZE, TITLE_RESULT_CARD, TITLE_DRAG_TARGETS)

    private val coordinator = OverlayCaptureCoordinator(AndroidCaptureFrameScheduler)

    fun hasMountedMainOverlays(): Boolean = coordinator.hasMountedMainOverlays()

    fun hasMountedOverlays(displayId: Int): Boolean = coordinator.hasMountedOverlays(displayId)

    fun mountedTitles(displayId: Int? = null): List<String> = coordinator.mountedTitles(displayId)

    fun prepareShow(handle: CaptureOverlayHandle) = coordinator.prepareShow(handle)

    fun registerPreparedShow(handle: CaptureOverlayHandle) =
        coordinator.registerPreparedShow(handle)

    fun cancelPreparedShow(handle: CaptureOverlayHandle) = coordinator.cancelPreparedShow(handle)

    fun unregister(handle: CaptureOverlayHandle) = coordinator.unregister(handle)

    fun hideOverlaysForPendingCapture(displayId: Int? = null): AutoCloseable =
        coordinator.hideOverlaysForPendingCapture(displayId)

    fun <T> withOverlaysHiddenForCapture(displayId: Int? = null, block: () -> T): T =
        coordinator.withOverlaysHiddenForCapture(displayId, block)
}
