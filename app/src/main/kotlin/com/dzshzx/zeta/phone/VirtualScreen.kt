package com.dzshzx.zeta.phone

import android.content.Context
import android.graphics.Bitmap
import android.graphics.Canvas
import android.graphics.ColorSpace
import android.graphics.HardwareRenderer
import android.graphics.Paint
import android.graphics.PixelFormat
import android.graphics.Rect
import android.graphics.RenderNode
import android.hardware.HardwareBuffer
import android.media.Image
import android.media.ImageReader
import android.os.Handler
import android.os.HandlerThread
import android.os.SystemClock
import android.util.Log
import com.dzshzx.zeta.core.AppVariant
import com.dzshzx.zeta.core.RootExec
import com.dzshzx.zeta.core.diag.DiagLog
import com.dzshzx.zeta.core.diag.DiagTopic
import com.dzshzx.zeta.core.exitsWithin
import com.dzshzx.zeta.phone.tools.appProcess
import java.util.ArrayDeque
import java.util.concurrent.ConcurrentHashMap
import java.util.concurrent.CountDownLatch
import java.util.concurrent.LinkedBlockingQueue
import java.util.concurrent.TimeUnit
import java.util.concurrent.atomic.AtomicInteger
import java.util.concurrent.atomic.AtomicReference
import java.util.concurrent.locks.ReentrantLock
import kotlin.concurrent.thread
import kotlin.concurrent.withLock
import kotlin.math.roundToInt
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow

/** 后台屏幕句柄的极窄接口：[VirtualScreen] 是真机实现，单元测试里可以换成内存假屏。 */
interface AgentDisplay {
    val displayId: Int
    val width: Int
    val height: Int
    val alive: Boolean
    val asleep: StateFlow<Boolean>
    var onGone: (() -> Unit)?

    /** 睡下了，或者要醒没醒成、还睡着：不管是谁让它睡的都会调用。在睡和醒的锁里，不在界面线程上。 */
    var onAsleep: (() -> Unit)?

    /** 已经成功醒来（`asleep` 变为 false）：不管是谁唤醒的都会调用。锁和线程同 [onAsleep]。 */
    var onAwake: (() -> Unit)?
        get() = null
        set(_) {}

    /** 在休眠、马上要醒：唤醒之前调用，不管是谁要它醒。锁和线程同 [onAsleep]。 */
    var beforeWake: (() -> Unit)?

    fun wake(): Boolean

    fun sleep()

    /**
     * 尽量非阻塞休眠：若当前无人持命令锁则立即同步休眠并返回 true；否则转交后台守护线程排队休眠并立即返回 false， 供 `release_gui`
     * 无锁抢占路径避免被前序卡住的输入/切屏命令再次阻塞。
     */
    fun sleepIfUncontendedOrAsync(): Boolean {
        sleep()
        return true
    }

    /** 通过辅助进程的 system 身份（IActivityTaskManager）把任务栈移到目标屏幕；不支持时返回 false。 */
    fun moveTaskToDisplay(taskId: Int, targetDisplayId: Int): Boolean = false

    /** 是否支持安全清场后放入回收池复用（仅常驻守护托管的虚拟屏为 true）。 */
    val supportsRecycle: Boolean
        get() = false

    /** 清理本虚拟屏上的全部任务（严禁触碰主屏 0）。返回 true 表示已确认清场干净。 */
    fun clearTasks(): Boolean = false

    /** 通过常驻 system 辅助进程直接注入点击（~2ms）；不支持时返回 [InjectOutcome.UNAVAILABLE] 走回落路径。 */
    fun injectTap(x: Int, y: Int, durationMs: Long = 30L): InjectOutcome = InjectOutcome.UNAVAILABLE

    /** 通过常驻 system 辅助进程直接注入连点；不支持时返回 [InjectOutcome.UNAVAILABLE] 走回落路径。 */
    fun injectMultiTap(
        x: Int,
        y: Int,
        count: Int,
        gapMs: Long = MultiTap.GAP_MS,
        tapMs: Long = MultiTap.TAP_MS,
    ): InjectOutcome = InjectOutcome.UNAVAILABLE

    /** 通过常驻 system 辅助进程直接注入滑动（支持起点按住 [pressMs] 与终点停顿消惯性 [holdMs]）。 */
    fun injectSwipe(
        x1: Int,
        y1: Int,
        x2: Int,
        y2: Int,
        durationMs: Long = 220L,
        pressMs: Long = 0L,
        holdMs: Long = 0L,
    ): InjectOutcome = InjectOutcome.UNAVAILABLE

    /** 通过常驻 system 辅助进程直接注入按键。 */
    fun injectKey(keyCode: Int): InjectOutcome = InjectOutcome.UNAVAILABLE

    /** 通过常驻 system 辅助进程直接注入可见 ASCII 文本；不支持时返回 [InjectOutcome.UNAVAILABLE] 走回落路径。 */
    fun injectTextAscii(text: String): InjectOutcome = InjectOutcome.UNAVAILABLE

    /** 底层 Surface 已收到的累计帧计数（用于事件驱动等待新帧，取代盲睡）。 */
    val frameCount: Long
        get() = 0L

    /**
     * 等待画面自 [afterFrameCount] 之后出现新帧并在 [quietMs] 内稳定（无帧变化超过 [initialWaitMs] 或达 [maxWaitMs] 立即返回）。
     */
    fun awaitFrameStable(
        afterFrameCount: Long,
        quietMs: Long = 100L,
        initialWaitMs: Long = 180L,
        maxWaitMs: Long = 700L,
    ): Boolean = false

    fun close()
}

/**
 * 一块后台屏幕：用户看不见的受信任虚拟屏，代理在上面开应用、点按，不占用主屏。
 *
 * 画面进本进程的 [ImageReader]；虚拟屏本身由 root 辅助进程 [VdHelper] 持有，它的标准输入连着这里， Zeta 退出或调用 [release]
 * 时管道关闭，虚拟屏随之释放。
 *
 * 平时只留着最近一帧（缓冲不取走的话合成会停），截图时才转成 Bitmap； 界面要看实时画面时用 [watch] 登记，按要求的间隔把画面放进 [frames]。
 *
 * 闲置时可以 [sleep]：虚拟屏关掉，屏上的应用像熄屏一样停下，任务和页面都留着；要用之前 [wake]。
 */
class VirtualScreen
internal constructor(
    override val displayId: Int,
    override val width: Int,
    override val height: Int,
    private val reader: ImageReader,
    private val worker: HandlerThread,
    private val handler: Handler,
    private val process: Process? = null,
    private val acquireImage: () -> AcquiredImage? = {
        reader.acquireLatestImage()?.let(::ReaderImage)
    },
    private val daemon: PrivilegedDaemonClient? = null,
    private val gpuDownsampler: GpuDownsampler = HardwareRendererGpuDownsampler(),
) : AgentDisplay {
    internal constructor(
        displayId: Int,
        width: Int,
        height: Int,
        reader: ImageReader,
        worker: HandlerThread,
        handler: Handler,
        process: Process,
    ) : this(
        displayId = displayId,
        width = width,
        height = height,
        reader = reader,
        worker = worker,
        handler = handler,
        process = process,
        acquireImage = { reader.acquireLatestImage()?.let(::ReaderImage) },
        daemon = null,
    )

    internal constructor(
        displayId: Int,
        width: Int,
        height: Int,
        reader: ImageReader,
        worker: HandlerThread,
        handler: Handler,
        process: Process,
        acquireImage: () -> AcquiredImage?,
    ) : this(
        displayId = displayId,
        width = width,
        height = height,
        reader = reader,
        worker = worker,
        handler = handler,
        process = process,
        acquireImage = acquireImage,
        daemon = null,
    )

    /** 进程内 GPU 降采样接口（默认由 [HardwareRendererGpuDownsampler] 实现，单测可注入替身）。 */
    internal interface GpuDownsampler : AutoCloseable {
        fun downsample(
            src: Bitmap,
            srcWidth: Int,
            srcHeight: Int,
            dstWidth: Int,
            dstHeight: Int,
        ): Bitmap?

        override fun close() {}
    }

    /**
     * 基于 `HardwareRenderer` + `RenderNode` 的进程内 GPU 降采样器： 按 `(dstWidth, dstHeight)` 缓存单个小尺寸
     * `ImageReader` 与渲染器，严格在 `try/finally` 内关闭临时 `Image`/`HardwareBuffer`/`Bitmap`，避免反复重建 GL/Vulkan
     * 上下文与 native 内存泄漏。
     */
    internal class HardwareRendererGpuDownsampler : GpuDownsampler {
        private val lock = Any()
        private var cachedW = 0
        private var cachedH = 0
        private var outReader: ImageReader? = null
        private var renderer: HardwareRenderer? = null
        private var node: RenderNode? = null

        private fun ensureSessionLocked(
            dstW: Int,
            dstH: Int,
        ): Triple<ImageReader, HardwareRenderer, RenderNode> {
            val curReader = outReader
            val curRenderer = renderer
            val curNode = node
            if (
                curReader != null &&
                    curRenderer != null &&
                    curNode != null &&
                    cachedW == dstW &&
                    cachedH == dstH
            ) {
                return Triple(curReader, curRenderer, curNode)
            }
            closeLocked()
            val freshReader = ImageReader.newInstance(dstW, dstH, PixelFormat.RGBA_8888, 2)
            val freshRenderer = HardwareRenderer()
            val freshNode = RenderNode("zeta-gpu-downsample")
            try {
                freshRenderer.setSurface(freshReader.surface)
                freshRenderer.setOpaque(true)
            } catch (t: Throwable) {
                runCatching { freshRenderer.destroy() }
                runCatching { freshReader.close() }
                throw t
            }
            outReader = freshReader
            renderer = freshRenderer
            node = freshNode
            cachedW = dstW
            cachedH = dstH
            return Triple(freshReader, freshRenderer, freshNode)
        }

        override fun downsample(
            src: Bitmap,
            srcWidth: Int,
            srcHeight: Int,
            dstWidth: Int,
            dstHeight: Int,
        ): Bitmap? =
            synchronized(lock) {
                var outImage: Image? = null
                var hwBuf: HardwareBuffer? = null
                var wrappedOut: Bitmap? = null
                try {
                    val (reader, hwRenderer, renderNode) = ensureSessionLocked(dstWidth, dstHeight)
                    // 清理可能滞留的旧帧，保证读回的是本次 syncAndDraw 产物
                    while (true) {
                        val stale = runCatching { reader.acquireLatestImage() }.getOrNull() ?: break
                        runCatching { stale.close() }
                    }
                    renderNode.setPosition(0, 0, dstWidth, dstHeight)
                    val canvas = renderNode.beginRecording(dstWidth, dstHeight)
                    try {
                        canvas.drawBitmap(
                            src,
                            Rect(0, 0, srcWidth, srcHeight),
                            Rect(0, 0, dstWidth, dstHeight),
                            Paint(Paint.FILTER_BITMAP_FLAG),
                        )
                    } finally {
                        renderNode.endRecording()
                    }
                    hwRenderer.setContentRoot(renderNode)
                    val syncResult =
                        hwRenderer.createRenderRequest().setWaitForPresent(true).syncAndDraw()
                    if (
                        syncResult != HardwareRenderer.SYNC_OK &&
                            syncResult != HardwareRenderer.SYNC_REDRAW_REQUESTED
                    ) {
                        closeLocked()
                        return null
                    }
                    outImage = reader.acquireLatestImage() ?: return null
                    hwBuf = runCatching { outImage.hardwareBuffer }.getOrNull()
                    if (hwBuf != null) {
                        wrappedOut =
                            runCatching { Bitmap.wrapHardwareBuffer(hwBuf, SRGB) }.getOrNull()
                        if (wrappedOut != null) {
                            return wrappedOut.copy(Bitmap.Config.ARGB_8888, false)
                        }
                    }
                    val copied = copyImagePlanes(outImage, dstWidth, dstHeight, null) ?: return null
                    return if (copied.width == dstWidth && copied.height == dstHeight) {
                        copied
                    } else {
                        try {
                            Bitmap.createBitmap(
                                copied,
                                0,
                                0,
                                minOf(dstWidth, copied.width),
                                minOf(dstHeight, copied.height),
                            )
                        } finally {
                            copied.recycle()
                        }
                    }
                } catch (_: Throwable) {
                    closeLocked()
                    return null
                } finally {
                    wrappedOut?.recycle()
                    runCatching { hwBuf?.close() }
                    runCatching { outImage?.close() }
                }
            }

        private fun closeLocked() {
            cachedW = 0
            cachedH = 0
            runCatching { renderer?.destroy() }
            renderer = null
            runCatching { outReader?.close() }
            outReader = null
            node = null
        }

        override fun close() = synchronized(lock) { closeLocked() }
    }

    @Volatile private var unregisterDaemonDeath: (() -> Unit)? = null

    override val supportsRecycle: Boolean
        get() = daemon != null

    override fun clearTasks(): Boolean {
        val d = daemon ?: return false
        if (!alive || displayId <= 0) return false
        return d.removeTasksOnDisplay(displayId) is RpcResult.Ok
    }

    /** 给界面画的一帧。[bitmap] 可能比画面宽（行尾有对齐用的空白），只画左边 [width] 那一截。 */
    class Frame(val bitmap: Bitmap, val width: Int, val height: Int, val sequence: Long)

    /** 实时帧订阅规格：[intervalMs] 为最短推帧间隔；[maxHeight] 为软件兜底时的降采样上限，0 表示原画质不降采样。 */
    data class WatchSpec(val intervalMs: Long, val maxHeight: Int = 0)

    internal interface AcquiredImage {
        fun wrapHardware(): Bitmap?

        fun closeHardware()

        fun copyFromPlanes(width: Int, height: Int, reuse: Bitmap?): Bitmap?

        fun close()
    }

    private class ReaderImage(private val image: Image) : AcquiredImage {
        private var hardwareBuffer: HardwareBuffer? = null

        override fun wrapHardware(): Bitmap? {
            val buffer = runCatching { image.hardwareBuffer }.getOrNull() ?: return null
            val wrapped =
                runCatching { Bitmap.wrapHardwareBuffer(buffer, SRGB) }.getOrNull()
                    ?: run {
                        runCatching { buffer.close() }
                        return null
                    }
            hardwareBuffer = buffer
            return wrapped
        }

        override fun closeHardware() {
            hardwareBuffer?.let {
                hardwareBuffer = null
                runCatching { it.close() }
            }
        }

        override fun copyFromPlanes(width: Int, height: Int, reuse: Bitmap?): Bitmap? =
            copyImagePlanes(image, width, height, reuse)

        override fun close() {
            closeHardware()
            image.close()
        }
    }

    private class HardwareSlot(
        val image: AcquiredImage,
        val bitmap: Bitmap,
        val frame: Frame,
    ) {
        fun close() {
            runCatching { image.closeHardware() }
            runCatching { image.close() }
        }
    }

    @Volatile
    override var alive = true
        private set

    @Volatile override var onGone: (() -> Unit)? = null

    @Volatile override var onAsleep: (() -> Unit)? = null

    @Volatile override var onAwake: (() -> Unit)? = null

    @Volatile override var beforeWake: (() -> Unit)? = null

    private val lock = Any()
    private var latest: AcquiredImage? = null
    private val hardwareQueue = ArrayDeque<HardwareSlot>()
    private val _frames = MutableStateFlow<Frame?>(null)
    val frames: StateFlow<Frame?> = _frames

    private val _asleep = MutableStateFlow(false)

    /** 在休眠：屏上的应用停着，[frames] 里是休眠前那一帧的缩小版。 */
    override val asleep: StateFlow<Boolean> = _asleep

    private var snapshot: Frame? = null

    /** 无人观察时从最后一张硬件帧冻存的软件兜底帧：释放全部硬件缓冲后仍可立即重新 watch 或 capture；来新帧、休眠或释放时清除。 */
    private var frozenFrame: Frame? = null

    /** 与 [hardwareQueue]/[softwarePool] 生命周期严格同步的已发布帧（仅在 [lock] 内读写）。 */
    private var latestPublished: Frame? = null

    private val commandLock = ReentrantLock()
    private val replies = LinkedBlockingQueue<String>()
    @Volatile private var frameWaiter: CountDownLatch? = null
    private val frameSignal = Object()
    @Volatile private var rawFrameCount = 0L
    @Volatile private var lastFrameAtMs = 0L

    override val frameCount: Long
        get() = rawFrameCount

    private val awakeWatchers = AtomicInteger()
    private var sleepWhenUnwatched = false

    private val watchers = ConcurrentHashMap<Any, WatchSpec>()
    @Volatile private var cachedWatchSpec: WatchSpec? = null
    private val softwarePool = arrayOfNulls<Bitmap>(SOFTWARE_POOL_SIZE)
    private var softwarePoolIndex = 0
    private var sequence = 0L
    private var lastPublished = 0L
    private var publishPending = false
    private val publishRunnable = Runnable {
        publishPending = false
        publish()
    }

    init {
        reader.setOnImageAvailableListener({ onImage() }, handler)
    }

    private fun acquireLatestImageSafe(): AcquiredImage? =
        try {
            acquireImage()
        } catch (_: IllegalStateException) {
            synchronized(lock) {
                if (hardwareQueue.isNotEmpty()) hardwareQueue.removeFirst().close()
            }
            runCatching { acquireImage() }.getOrNull()
        } catch (_: Throwable) {
            null
        }

    internal fun onImage() {
        val image = acquireLatestImageSafe() ?: return
        synchronized(lock) {
            if (!alive) {
                image.close()
                return
            }
            latest?.close()
            latest = image
            snapshot = null
            frozenFrame = null
        }
        synchronized(frameSignal) {
            rawFrameCount++
            lastFrameAtMs = SystemClock.uptimeMillis()
            frameSignal.notifyAll()
        }
        frameWaiter?.countDown()
        schedulePublish()
    }

    private fun schedulePublish() {
        val spec = cachedWatchSpec ?: return
        val wait = lastPublished + spec.intervalMs - SystemClock.uptimeMillis()
        if (wait <= 0) {
            handler.removeCallbacks(publishRunnable)
            publishPending = false
            publish()
        } else if (!publishPending) {
            publishPending = true
            handler.postDelayed(publishRunnable, wait)
        }
    }

    private fun publish() {
        val spec = cachedWatchSpec ?: return
        lastPublished = SystemClock.uptimeMillis()
        val frame =
            synchronized(lock) {
                val image = latest
                val next =
                    if (image == null) {
                        hardwareQueue.peekLast()?.frame ?: frozenFrame ?: snapshot
                    } else {
                        tryPromoteHardwareLocked(image)
                            ?: copySoftwarePoolLocked(image, spec.maxHeight)
                    } ?: return@synchronized null
                latestPublished = next
                next
            } ?: return
        _frames.value = frame
    }

    private fun tryPromoteHardwareLocked(image: AcquiredImage): Frame? {
        val wrapped = image.wrapHardware() ?: return null
        latest = null
        frozenFrame = null
        val frame =
            Frame(wrapped, minOf(width, wrapped.width), minOf(height, wrapped.height), ++sequence)
        hardwareQueue.addLast(HardwareSlot(image, wrapped, frame))
        while (hardwareQueue.size > COOLDOWN_SLOTS) {
            hardwareQueue.removeFirst().close()
        }
        return frame
    }

    private fun copySoftwarePoolLocked(image: AcquiredImage, maxHeight: Int): Frame? {
        val index = softwarePoolIndex
        softwarePoolIndex = (softwarePoolIndex + 1) % softwarePool.size
        val raw =
            image.copyFromPlanes(width, height, if (maxHeight <= 0) softwarePool[index] else null)
                ?: return null
        val shouldDownsample = maxHeight > 0 && raw.height > maxHeight
        val bitmap =
            if (shouldDownsample) {
                downsampleSoftware(raw, maxHeight, softwarePool[index]).also {
                    if (raw !== it) raw.recycle()
                }
            } else {
                raw
            }
        softwarePool[index] = bitmap
        val visibleW = if (shouldDownsample) bitmap.width else minOf(width, bitmap.width)
        return Frame(bitmap, visibleW, bitmap.height, ++sequence)
    }

    private fun downsampleSoftware(raw: Bitmap, maxHeight: Int, reuse: Bitmap?): Bitmap {
        val visibleW = minOf(width, raw.width)
        val scale = (maxHeight.toFloat() / raw.height.toFloat()).coerceAtMost(1f)
        val dstW = maxOf(1, (visibleW * scale).roundToInt())
        val dstH = maxOf(1, (raw.height * scale).roundToInt())
        val target =
            reuse?.takeIf {
                it.width == dstW && it.height == dstH && it.isMutable && !it.isRecycled
            } ?: Bitmap.createBitmap(dstW, dstH, Bitmap.Config.ARGB_8888)
        Canvas(target)
            .drawBitmap(
                raw,
                Rect(0, 0, visibleW, raw.height),
                Rect(0, 0, dstW, dstH),
                Paint(Paint.FILTER_BITMAP_FLAG),
            )
        return target
    }

    /**
     * 在 [lock] 内安全拷贝当前已发布帧为独立软件 `ARGB_8888` 位图，避免录屏线程在 `HardwareSlot.close()` 或 `softwarePool`
     * 复用后绘制失效缓冲。若无新帧或序号等于 [afterSequence] 返回 null。
     */
    internal fun acquireFrameSnapshot(afterSequence: Long = -1L): Frame? =
        synchronized(lock) {
            val current =
                latestPublished
                    ?: hardwareQueue.peekLast()?.frame
                    ?: frozenFrame
                    ?: snapshot
                    ?: return@synchronized null
            if (current.sequence == afterSequence) return@synchronized null
            val src = current.bitmap
            if (src.isRecycled) return@synchronized null
            val visibleW = minOf(current.width, src.width)
            val visibleH = minOf(current.height, src.height)
            if (visibleW <= 0 || visibleH <= 0) return@synchronized null
            val copy =
                runCatching {
                    if (src.config == Bitmap.Config.HARDWARE) {
                        val software =
                            src.copy(Bitmap.Config.ARGB_8888, false) ?: return@runCatching null
                        if (software.width == visibleW && software.height == visibleH) {
                            software
                        } else {
                            try {
                                Bitmap.createBitmap(software, 0, 0, visibleW, visibleH)
                            } finally {
                                software.recycle()
                            }
                        }
                    } else {
                        Bitmap.createBitmap(src, 0, 0, visibleW, visibleH)
                    }
                }
                    .getOrNull() ?: return@synchronized null
            Frame(copy, visibleW, visibleH, current.sequence)
        }

    private fun freezeActiveHardwareLocked() {
        if (!alive || _asleep.value || latest != null) return
        val last = hardwareQueue.peekLast() ?: return
        val copy =
            runCatching { last.bitmap.copy(Bitmap.Config.ARGB_8888, false) }.getOrNull()
                ?: last.image.copyFromPlanes(width, height, null)
                ?: return
        frozenFrame =
            Frame(
                copy,
                minOf(width, copy.width),
                minOf(height, copy.height),
                last.frame.sequence,
            )
    }

    private fun clearHardwareQueueLocked() {
        while (hardwareQueue.isNotEmpty()) {
            hardwareQueue.removeFirst().close()
        }
    }

    /**
     * 要看实时画面：按 [spec] 聚合并推送实时帧（不重建 [ImageReader]，零闪黑）。返回的函数用来取消登记。 没人看的时候释放持帧队列与软件缓冲池。
     *
     * [keepAwake]：看的期间要它醒着（全屏查看、录屏）。在休眠就唤醒，走的时候再让它睡回去； 期间到了闲置时间也推迟到走了再睡。缩略图不用：休眠时它显示休眠前那一帧就够了。
     */
    fun watch(spec: WatchSpec, keepAwake: Boolean = false): () -> Unit {
        val key = Any()
        synchronized(watchers) {
            watchers[key] = spec.copy(intervalMs = spec.intervalMs.coerceAtLeast(1L))
            cachedWatchSpec = aggregateWatchSpecs(watchers.values)
        }
        if (keepAwake && awakeWatchers.incrementAndGet() == 1) wakeForWatchers()
        handler.post {
            lastPublished = 0
            publish()
        }
        return { unwatch(key, keepAwake) }
    }

    fun watch(intervalMs: Long, keepAwake: Boolean = false): () -> Unit =
        watch(WatchSpec(intervalMs), keepAwake)

    private fun wakeForWatchers() = offMain {
        if (awakeWatchers.get() > 0 && _asleep.value && wakeLocked(waitFrame = false))
            sleepWhenUnwatched = true
    }

    private fun unwatch(key: Any, keepAwake: Boolean) {
        val removed: WatchSpec?
        val empty: Boolean
        synchronized(watchers) {
            removed = watchers.remove(key)
            cachedWatchSpec = aggregateWatchSpecs(watchers.values)
            empty = watchers.isEmpty()
        }
        if (removed != null && keepAwake && awakeWatchers.decrementAndGet() == 0)
            offMain {
                if (awakeWatchers.get() == 0 && sleepWhenUnwatched) sleepLocked()
            }
        if (empty)
            handler.post {
                if (watchers.isEmpty()) {
                    handler.removeCallbacks(publishRunnable)
                    publishPending = false
                    synchronized(lock) {
                        freezeActiveHardwareLocked()
                        clearHardwareQueueLocked()
                        softwarePool.fill(null)
                        latestPublished = frozenFrame
                    }
                    _frames.value = null
                }
            }
    }

    private fun offMain(block: () -> Unit) {
        thread(name = "zeta-background-power", isDaemon = true) {
            commandLock.withLock { block() }
        }
    }

    /**
     * 休眠：摘下画面的 Surface，虚拟屏随之关掉，屏上的应用像熄屏一样停下（不再绘制，几乎不耗电），
     * 任务和页面都留在这块屏上。全屏查看开着时推迟到它关掉。已经在睡、或者屏没了时什么也不做。 要等辅助进程回话，不要在界面线程上调用。
     */
    override fun sleep() {
        commandLock.withLock {
            if (awakeWatchers.get() > 0) sleepWhenUnwatched = true else sleepLocked()
        }
    }

    override fun sleepIfUncontendedOrAsync(): Boolean {
        if (commandLock.tryLock()) {
            try {
                if (awakeWatchers.get() > 0) sleepWhenUnwatched = true else sleepLocked()
                return true
            } finally {
                commandLock.unlock()
            }
        }
        thread(name = "zeta-vs-preempt-sleep", isDaemon = true) { sleep() }
        return false
    }

    private fun sleepLocked() {
        sleepWhenUnwatched = false
        if (!alive || _asleep.value) return
        val small = synchronized(lock) { captureSoftwareLocked()?.let(::shrinkBitmap) }
        val slept =
            if (daemon != null) daemon.sleepVirtualDisplay(displayId) is RpcResult.Ok
            else command("sleep") == VdHelper.ASLEEP
        if (!slept) {
            small?.recycle()
            return
        }
        _asleep.value = true
        synchronized(lock) {
            snapshot = small?.let { Frame(it, it.width, it.height, ++sequence) }
            latest?.close()
            latest = null
            frozenFrame = null
            latestPublished = snapshot
            clearHardwareQueueLocked()
            softwarePool.fill(null)
        }
        handler.post { publish() }
        onAsleep?.invoke()
    }

    override fun moveTaskToDisplay(taskId: Int, targetDisplayId: Int): Boolean =
        commandLock.withLock {
            if (!alive) return false
            if (daemon != null) daemon.moveTask(taskId, targetDisplayId) is RpcResult.Ok
            else command("move $taskId $targetDisplayId") == VdHelper.MOVED
        }

    override fun injectTap(x: Int, y: Int, durationMs: Long): InjectOutcome = commandLock.withLock {
        if (!alive || _asleep.value) return InjectOutcome.UNAVAILABLE
        if (daemon != null) return daemon.injectTap(displayId, x, y, durationMs)
        commandOutcome("tap $x $y $durationMs", maxOf(WAKE_TIMEOUT_MS, durationMs + 1_500L))
    }

    override fun injectMultiTap(
        x: Int,
        y: Int,
        count: Int,
        gapMs: Long,
        tapMs: Long,
    ): InjectOutcome = commandLock.withLock {
        if (!alive || _asleep.value) return InjectOutcome.UNAVAILABLE
        if (daemon != null) return daemon.injectMultiTap(displayId, x, y, count, gapMs, tapMs)
        val c = count.coerceIn(1, 10)
        val g = gapMs.coerceIn(10L, 500L)
        val t = tapMs.coerceIn(5L, 500L)
        val estMs = c * t + (c - 1) * g
        commandOutcome("multi_tap $x $y $c $g $t", maxOf(WAKE_TIMEOUT_MS, estMs + 1_500L))
    }

    override fun injectSwipe(
        x1: Int,
        y1: Int,
        x2: Int,
        y2: Int,
        durationMs: Long,
        pressMs: Long,
        holdMs: Long,
    ): InjectOutcome = commandLock.withLock {
        if (!alive || _asleep.value) return InjectOutcome.UNAVAILABLE
        if (daemon != null) {
            return daemon.injectSwipe(displayId, x1, y1, x2, y2, durationMs, pressMs, holdMs)
        }
        val timeout = maxOf(WAKE_TIMEOUT_MS, durationMs + pressMs + holdMs + 1_500L)
        commandOutcome("swipe $x1 $y1 $x2 $y2 $durationMs $pressMs $holdMs", timeout)
    }

    override fun injectKey(keyCode: Int): InjectOutcome = commandLock.withLock {
        if (!alive || _asleep.value) return InjectOutcome.UNAVAILABLE
        if (daemon != null) return daemon.injectKey(displayId, keyCode)
        commandOutcome("key $keyCode")
    }

    override fun injectTextAscii(text: String): InjectOutcome = commandLock.withLock {
        if (!alive || _asleep.value) return InjectOutcome.UNAVAILABLE
        if (text.isEmpty() || text.any { it.code < 32 || it.code > 126 }) {
            return InjectOutcome.UNAVAILABLE
        }
        if (daemon != null) return daemon.injectTextAscii(displayId, text)
        val b64 = PrivilegedDaemon.encodeB64(text)
        commandOutcome("text_ascii $b64", maxOf(WAKE_TIMEOUT_MS, text.length * 15L + 1_500L))
    }

    override fun awaitFrameStable(
        afterFrameCount: Long,
        quietMs: Long,
        initialWaitMs: Long,
        maxWaitMs: Long,
    ): Boolean {
        val start = SystemClock.uptimeMillis()
        val deadline = start + maxWaitMs.coerceAtLeast(0L)
        synchronized(frameSignal) {
            while (alive) {
                val now = SystemClock.uptimeMillis()
                val changed = rawFrameCount > afterFrameCount
                val targetAt =
                    if (!changed) start + initialWaitMs
                    else maxOf(lastFrameAtMs + quietMs, start + quietMs)
                if (now >= targetAt) return changed
                if (now >= deadline) return changed
                val waitMs = minOf(targetAt, deadline) - now
                if (waitMs <= 0L) continue
                try {
                    frameSignal.wait(waitMs)
                } catch (_: InterruptedException) {
                    Thread.currentThread().interrupt()
                    return changed
                }
            }
            return rawFrameCount > afterFrameCount
        }
    }

    /** 唤醒并等到新的一帧（最多约 [WAKE_TIMEOUT_MS]），好让紧接着的截图是当前画面。本来就醒着时立即返回。 返回是否醒着。不要在界面线程上调用。 */
    override fun wake(): Boolean = commandLock.withLock {
        sleepWhenUnwatched = false
        wakeLocked(waitFrame = true)
    }

    private fun wakeLocked(waitFrame: Boolean): Boolean {
        if (!alive) return false
        if (!_asleep.value) return true
        beforeWake?.invoke()
        val start = SystemClock.uptimeMillis()
        val fresh = CountDownLatch(1)
        frameWaiter = fresh
        try {
            val woke =
                if (daemon != null) daemon.wakeVirtualDisplay(displayId) is RpcResult.Ok
                else command("wake") == VdHelper.AWAKE
            if (!woke) {
                onAsleep?.invoke()
                return false
            }
            _asleep.value = false
            onAwake?.invoke()
            if (waitFrame)
                fresh.await(
                    maxOf(0, WAKE_TIMEOUT_MS - (SystemClock.uptimeMillis() - start)),
                    TimeUnit.MILLISECONDS,
                )
            return true
        } finally {
            frameWaiter = null
        }
    }

    private fun command(name: String, timeoutMs: Long = WAKE_TIMEOUT_MS): String? {
        if (!alive) return null
        val proc = process ?: return null
        replies.clear()
        val sent = runCatching {
            proc.outputStream.write("$name\n".toByteArray())
            proc.outputStream.flush()
        }
            .isSuccess
        if (!sent) return null
        return try {
            replies.poll(timeoutMs, TimeUnit.MILLISECONDS)
        } catch (_: InterruptedException) {
            Thread.currentThread().interrupt()
            null
        }
    }

    private fun commandOutcome(name: String, timeoutMs: Long = WAKE_TIMEOUT_MS): InjectOutcome {
        if (!alive) return InjectOutcome.UNAVAILABLE
        val proc = process ?: return InjectOutcome.UNAVAILABLE
        replies.clear()
        val sent = runCatching {
            proc.outputStream.write("$name\n".toByteArray())
            proc.outputStream.flush()
        }
            .isSuccess
        if (!sent) return InjectOutcome.UNAVAILABLE
        val reply =
            try {
                replies.poll(timeoutMs, TimeUnit.MILLISECONDS)
            } catch (_: InterruptedException) {
                Thread.currentThread().interrupt()
                return InjectOutcome.UNCERTAIN
            }
        return when {
            reply == VdHelper.INJECTED -> InjectOutcome.INJECTED
            reply == null -> InjectOutcome.UNCERTAIN
            reply.startsWith(VdHelper.ERROR) -> classifyDaemonError(reply)
            else -> InjectOutcome.UNCERTAIN
        }
    }

    private fun onReply(line: String) {
        if (line.startsWith(VdHelper.ERROR)) Log.w(TAG, "display $displayId: $line")
        if (
            line == VdHelper.ASLEEP ||
                line == VdHelper.AWAKE ||
                line == VdHelper.MOVED ||
                line == VdHelper.INJECTED ||
                line.startsWith(VdHelper.ERROR)
        )
            replies.offer(line)
    }

    private fun shrinkBitmap(raw: Bitmap): Bitmap {
        val visible = minOf(width, raw.width)
        val scale = minOf(1f, SNAPSHOT_EDGE / maxOf(visible, raw.height).toFloat())
        val small =
            Bitmap.createBitmap(
                maxOf(1, (visible * scale).roundToInt()),
                maxOf(1, (raw.height * scale).roundToInt()),
                Bitmap.Config.ARGB_8888,
            )
        Canvas(small)
            .drawBitmap(
                raw,
                Rect(0, 0, visible, raw.height),
                Rect(0, 0, small.width, small.height),
                Paint(Paint.FILTER_BITMAP_FLAG),
            )
        raw.recycle()
        return small
    }

    /**
     * 最近一帧的截图。当 [maxEdge] > 0 且小于画面长边时，优先在 GPU 侧经 [HardwareRenderer] + [RenderNode] 完成降采样，再仅回读小尺寸帧到
     * CPU；硬件路径不可用或失败时自动回退原 CPU 缩放路径。 还没有画面、或在休眠时返回 null。
     */
    fun capture(maxEdge: Int = 0): Bitmap? {
        val wantScale = maxEdge > 0 && maxOf(width, height) > maxEdge
        val (dstW, dstH) =
            if (wantScale) computeScaledSize(width, height, maxEdge) else (width to height)
        val needDownsample = dstW < width || dstH < height
        return synchronized(lock) {
            if (needDownsample) {
                tryGpuDownsampleLocked(dstW, dstH)?.let {
                    return@synchronized it
                }
            }
            val raw = captureSoftwareLocked() ?: return@synchronized null
            val cropped =
                if (raw.width == width && raw.height == height) raw
                else {
                    try {
                        Bitmap.createBitmap(
                            raw,
                            0,
                            0,
                            minOf(width, raw.width),
                            minOf(height, raw.height),
                        )
                    } finally {
                        raw.recycle()
                    }
                }
            if (!needDownsample) {
                cropped
            } else {
                val (scaledW, scaledH) = computeScaledSize(cropped.width, cropped.height, maxEdge)
                if (scaledW < cropped.width || scaledH < cropped.height) {
                    try {
                        Bitmap.createScaledBitmap(cropped, scaledW, scaledH, true).also {
                            if (it !== cropped) cropped.recycle()
                        }
                    } catch (t: Throwable) {
                        cropped.recycle()
                        throw t
                    }
                } else {
                    cropped
                }
            }
        }
    }

    private fun tryGpuDownsampleLocked(dstW: Int, dstH: Int): Bitmap? {
        val latestImg = latest
        if (latestImg != null) {
            val wrapped = runCatching { latestImg.wrapHardware() }.getOrNull()
            if (wrapped != null) {
                return try {
                    val srcW = minOf(width, wrapped.width)
                    val srcH = minOf(height, wrapped.height)
                    runCatching {
                        gpuDownsampler.downsample(wrapped, srcW, srcH, dstW, dstH)
                    }
                        .getOrNull()
                } finally {
                    wrapped.recycle()
                    runCatching { latestImg.closeHardware() }
                }
            }
        }
        hardwareQueue.peekLast()?.let { held ->
            val srcW = minOf(width, held.bitmap.width)
            val srcH = minOf(height, held.bitmap.height)
            return runCatching {
                gpuDownsampler.downsample(held.bitmap, srcW, srcH, dstW, dstH)
            }
                .getOrNull()
        }
        return null
    }

    private fun captureSoftwareLocked(): Bitmap? {
        latest?.let { image ->
            return copySoftware(image)
        }
        hardwareQueue.peekLast()?.let { held ->
            return runCatching { held.bitmap.copy(Bitmap.Config.ARGB_8888, false) }.getOrNull()
        }
        val frozen = frozenFrame ?: return null
        return runCatching { frozen.bitmap.copy(Bitmap.Config.ARGB_8888, false) }.getOrNull()
    }

    private fun copySoftware(image: AcquiredImage): Bitmap? {
        val fromHardware = runCatching {
            val wrapped = image.wrapHardware() ?: return@runCatching null
            try {
                wrapped.copy(Bitmap.Config.ARGB_8888, false)
            } finally {
                wrapped.recycle()
                runCatching { image.closeHardware() }
            }
        }
            .getOrNull()
        return fromHardware ?: image.copyFromPlanes(width, height, null)
    }

    override fun close() = release()

    /** 释放虚拟屏（屏上的应用界面随之销毁）。可以重复调用。 */
    fun release() = release(notifyDaemon = true)

    internal fun release(notifyDaemon: Boolean) {
        synchronized(lock) {
            if (!alive) return
            alive = false
        }
        onGone = null
        unregisterDaemonDeath?.let {
            unregisterDaemonDeath = null
            runCatching(it)
        }
        replies.offer(VdHelper.ERROR + "released")
        frameWaiter?.countDown()
        synchronized(frameSignal) { frameSignal.notifyAll() }
        if (notifyDaemon) {
            daemon?.let { d ->
                runCatching { d.releaseVirtualDisplay(displayId) }
            }
        }
        val proc = process
        if (proc != null) {
            runCatching {
                proc.outputStream.write("release\n".toByteArray())
                proc.outputStream.close()
            }
            if (!runCatching { proc.exitsWithin(2_000) }.getOrDefault(false)) RootExec.kill(proc)
        }
        handler.post {
            synchronized(lock) {
                latest?.close()
                latest = null
                clearHardwareQueueLocked()
                frozenFrame = null
                snapshot = null
                latestPublished = null
                softwarePool.fill(null)
            }
            synchronized(watchers) {
                watchers.clear()
                cachedWatchSpec = null
            }
            _frames.value = null
            runCatching { gpuDownsampler.close() }
            runCatching { reader.close() }
            worker.quitSafely()
        }
    }

    internal fun onHelperExit() {
        val callback = synchronized(lock) { if (alive) onGone else null }
        release(notifyDaemon = false)
        callback?.invoke()
    }

    internal class StartupMonitor(
        private val t0: Long,
        private val nowMs: () -> Long = SystemClock::elapsedRealtime,
    ) {
        val screen = AtomicReference<VirtualScreen?>(null)
        val ready = CountDownLatch(1)
        @Volatile var displayId: Int? = null
        private val output = StringBuilder()
        private val stages = ArrayList<String>()

        fun onLine(line: String) {
            when {
                line.startsWith(VdHelper.READY) -> {
                    displayId = line.removePrefix(VdHelper.READY).trim().toIntOrNull()
                    ready.countDown()
                }
                displayId == null && line.startsWith(VdHelper.STAGE) -> {
                    val mark = line.removePrefix(VdHelper.STAGE).trim() + "@${nowMs() - t0}ms"
                    synchronized(stages) { stages += mark }
                }
                displayId == null -> synchronized(output) { output.appendLine(line) }
                else -> screen.get()?.onReply(line.trim())
            }
        }

        fun stageSummary(): String =
            synchronized(stages) { stages.joinToString("->").ifEmpty { "尚未进入 main" } }

        fun errorDetail(suMs: Long, totalMs: Long, stagesText: String): String {
            val raw = synchronized(output) { output.toString() }
            return raw.lines()
                .firstOrNull { it.startsWith(VdHelper.ERROR) }
                ?.removePrefix(VdHelper.ERROR)
                ?: raw.trim().takeLast(300).ifBlank {
                    "辅助进程 $READY_TIMEOUT_SEC 秒内没有回应（起 su 用了 $suMs 毫秒，共等 $totalMs 毫秒，阶段：$stagesText）"
                }
        }
    }

    companion object {
        private const val HELPER = "com.dzshzx.zeta.phone.VdHelper"
        private const val TAG = "ZetaBackground"

        private const val WAKE_TIMEOUT_MS = 1500L

        /** 等辅助进程报屏号最多这么久，等不到就当建屏失败。debug 包约 92MB 且无 oat，高负载下冷起 app_process 到进 main 可达数秒。 */
        internal const val READY_TIMEOUT_SEC = 20L

        private const val SNAPSHOT_EDGE = 640f

        /**
         * 采集槽位上限：`hardwareQueue` 最多持 [COOLDOWN_SLOTS] 帧 + `latest` 最多持 1 帧 + `acquireLatestImage()`
         * 排空缓冲队列时同时需要 2 个空闲槽位，故至少为 `COOLDOWN_SLOTS + 3 = 6`。
         */
        internal const val MAX_IMAGES = 6

        /** 当前显示帧 + 2 帧冷却队列，保证 GPU 采样期间缓冲不被生产端覆写。 */
        internal const val COOLDOWN_SLOTS = 3

        private const val SOFTWARE_POOL_SIZE = 4

        private val SRGB = ColorSpace.get(ColorSpace.Named.SRGB)

        /** 把一帧拷进 Bitmap（尽量重用 [reuse]）。行跨距可能比画面宽：按跨距建图，画的时候裁掉。 */
        private fun copyImagePlanes(
            image: Image,
            width: Int,
            height: Int,
            reuse: Bitmap?,
        ): Bitmap? = runCatching {
            val plane = image.planes.firstOrNull() ?: return null
            val buffer = plane.buffer ?: return null
            val pixelStride = plane.pixelStride
            val rowStride = plane.rowStride
            if (pixelStride <= 0 || rowStride < pixelStride * width) return null
            val paddedWidth = rowStride / pixelStride
            buffer.rewind()
            // 有的 ROM 最后一行不带行尾空白，缓冲比“跨距×高”短一点：少拷一行也比失败好
            val rows = minOf(height, buffer.remaining() / rowStride)
            if (rows <= 0) return null
            val bitmap =
                reuse?.takeIf {
                    it.width == paddedWidth && it.height == rows && it.isMutable && !it.isRecycled
                } ?: Bitmap.createBitmap(paddedWidth, rows, Bitmap.Config.ARGB_8888)
            buffer.limit(buffer.position() + rowStride * rows)
            bitmap.copyPixelsFromBuffer(buffer)
            bitmap
        }
            .getOrNull()

        /** 聚合多个实时观察者：取最短间隔；只要任一观察者要求全画质（maxHeight <= 0），整体保持全画质不降采样。 */
        internal fun aggregateWatchSpecs(specs: Collection<WatchSpec>): WatchSpec? {
            if (specs.isEmpty()) return null
            val minInterval = specs.minOf { it.intervalMs }.coerceAtLeast(1L)
            val maxHeight = if (specs.any { it.maxHeight <= 0 }) 0 else specs.maxOf { it.maxHeight }
            return WatchSpec(minInterval, maxHeight)
        }

        /**
         * 托管守护路径与 `VdHelper` 回落路径的一次性 Surface token 分配与清理： 回落前必须先注销并重新申请全新 token，避免复用可能已被
         * `VdSurfaceProvider.consume` 消费的旧 token。
         */
        internal fun <T> createWithSurfaceTokens(
            hasDaemon: Boolean,
            register: () -> String,
            unregister: (String) -> Unit,
            tryDaemon: (token: String) -> T?,
            tryFallback: (token: String) -> T,
        ): T {
            val initialToken = register()
            var initialUnregistered = false
            var fallbackToken: String? = null
            try {
                if (hasDaemon) {
                    tryDaemon(initialToken)?.let {
                        return it
                    }
                    initialUnregistered = true
                    unregister(initialToken)
                    val freshToken = register()
                    fallbackToken = freshToken
                    return tryFallback(freshToken)
                }
                return tryFallback(initialToken)
            } finally {
                if (!initialUnregistered) unregister(initialToken)
                fallbackToken?.let(unregister)
            }
        }

        /**
         * 建一块 [width]×[height]、[dpi] 的后台屏幕。失败时抛出异常，message 是给人看的原因。 要 root；会阻塞一两秒（启动 su 和
         * app_process）。
         */
        fun create(context: Context, width: Int, height: Int, dpi: Int): VirtualScreen {
            val worker = HandlerThread("zeta-background-frames").apply { start() }
            val handler = Handler(worker.looper)
            // 纯 GPU 采样用法，严禁混加 USAGE_CPU_READ_OFTEN 以保护 Adreno UBWC 压缩带宽
            val reader = runCatching {
                ImageReader.newInstance(
                    width,
                    height,
                    PixelFormat.RGBA_8888,
                    MAX_IMAGES,
                    HardwareBuffer.USAGE_GPU_SAMPLED_IMAGE,
                )
            }
                .onFailure { err ->
                    DiagLog.warn(
                        DiagTopic.Phone,
                        "5 参数 ImageReader(USAGE_GPU_SAMPLED_IMAGE) 创建失败，回退 4 参数：${err.message ?: err.javaClass.simpleName}",
                    )
                }
                .getOrElse {
                    ImageReader.newInstance(width, height, PixelFormat.RGBA_8888, MAX_IMAGES)
                }
            var process: Process? = null
            try {
                val t0 = SystemClock.elapsedRealtime()
                val daemonClient = runCatching {
                    PrivilegedDaemonClient.forContext(context)
                }
                    .getOrNull()
                return createWithSurfaceTokens(
                    hasDaemon = daemonClient != null,
                    register = { VdSurfaceProvider.register(reader.surface) },
                    unregister = VdSurfaceProvider::unregister,
                    tryDaemon = { daemonToken ->
                        val client = daemonClient ?: return@createWithSurfaceTokens null
                        val vdRes =
                            client.createVirtualDisplay(
                                authority = VdSurfaceProvider.AUTHORITY,
                                token = daemonToken,
                                width = width,
                                height = height,
                                dpi = dpi,
                                displayName = AppVariant.current.virtualDisplayName,
                            )
                        when (vdRes) {
                            is RpcResult.Ok -> {
                                val id = vdRes.payload.trim().toIntOrNull()
                                if (id != null && id > 0) {
                                    val created =
                                        VirtualScreen(
                                            displayId = id,
                                            width = width,
                                            height = height,
                                            reader = reader,
                                            worker = worker,
                                            handler = handler,
                                            process = null,
                                            daemon = client,
                                        )
                                    created.unregisterDaemonDeath = client.addPrimaryDeathListener {
                                        created.onHelperExit()
                                    }
                                    Log.i(
                                        TAG,
                                        "daemon vd ready: display=$id total=${SystemClock.elapsedRealtime() - t0}ms",
                                    )
                                    created
                                } else {
                                    null
                                }
                            }
                            RpcResult.Uncertain -> throw IllegalStateException("创建后台屏幕超时或守护中断")
                            is RpcResult.Err -> {
                                if (
                                    vdRes.code != PrivilegedActions.ERR_UNSUPPORTED &&
                                        vdRes.code != PrivilegedActions.ERR_NO_SERVICE &&
                                        vdRes.code != PrivilegedActions.ERR_PERM
                                ) {
                                    throw IllegalStateException(
                                        vdRes.detail.ifBlank { vdRes.code },
                                    )
                                }
                                Log.w(
                                    TAG,
                                    "daemon create_vd fallback to VdHelper: ${vdRes.code} ${vdRes.detail}",
                                )
                                null
                            }
                            RpcResult.Unavailable -> null
                        }
                    },
                    tryFallback = { fallbackToken ->
                        val script =
                            appProcess(
                                context.applicationInfo.sourceDir,
                                HELPER,
                                listOf(
                                    VdSurfaceProvider.AUTHORITY,
                                    fallbackToken,
                                    "$width",
                                    "$height",
                                    "$dpi",
                                    AppVariant.current.virtualDisplayName,
                                ),
                            )
                        val started = RootExec.start(script)
                        val suMs = SystemClock.elapsedRealtime() - t0
                        process = started
                        val monitor = StartupMonitor(t0)
                        thread(name = "zeta-background-helper", isDaemon = true) {
                            try {
                                started.inputStream.bufferedReader().forEachLine(monitor::onLine)
                            } catch (_: Throwable) {}
                            monitor.ready.countDown()
                            monitor.screen.get()?.onHelperExit()
                        }
                        monitor.ready.await(READY_TIMEOUT_SEC, TimeUnit.SECONDS)
                        val totalMs = SystemClock.elapsedRealtime() - t0
                        val stageSummary = monitor.stageSummary()
                        val id = monitor.displayId
                        if (id == null || id <= 0 || !started.isAlive) {
                            val detail = monitor.errorDetail(suMs, totalMs, stageSummary)
                            Log.w(
                                TAG,
                                "helper not ready: su ${suMs}ms, total ${totalMs}ms, alive ${started.isAlive}, display $id, stages=$stageSummary",
                            )
                            throw IllegalStateException(detail)
                        }
                        Log.i(
                            TAG,
                            "helper ready: display=$id su=${suMs}ms total=${totalMs}ms stages=$stageSummary",
                        )
                        val created =
                            VirtualScreen(id, width, height, reader, worker, handler, started)
                        monitor.screen.set(created)
                        if (!started.isAlive) {
                            created.release()
                            throw IllegalStateException("辅助进程刚建好屏就退出了")
                        }
                        created
                    },
                )
            } catch (error: Throwable) {
                process?.let { RootExec.kill(it) }
                runCatching { reader.close() }
                worker.quitSafely()
                throw error
            }
        }
    }
}
