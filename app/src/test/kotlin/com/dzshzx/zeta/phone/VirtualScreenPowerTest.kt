package com.dzshzx.zeta.phone

import android.graphics.Bitmap
import android.graphics.Color
import android.graphics.PixelFormat
import android.media.ImageReader
import android.os.Handler
import android.os.HandlerThread
import com.dzshzx.zeta.RobolectricTests
import com.dzshzx.zeta.core.joinThreadsNamed
import java.io.ByteArrayOutputStream
import java.io.InputStream
import java.io.OutputStream
import java.time.Duration
import java.util.ArrayDeque
import java.util.concurrent.CopyOnWriteArrayList
import java.util.concurrent.CountDownLatch
import java.util.concurrent.TimeUnit
import java.util.concurrent.atomic.AtomicInteger
import org.junit.After
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNotNull
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test
import org.junit.experimental.categories.Category
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.annotation.Config
import org.robolectric.shadows.ShadowSystemClock

/** 真的 [VirtualScreen] 配一个假的辅助进程：睡和醒的每条路都要按先后通知到，包括绕过 [AgentDisplaySlot] 的全屏查看。 */
@RunWith(RobolectricTestRunner::class)
@Category(RobolectricTests::class)
@Config(sdk = [37])
class VirtualScreenPowerTest {
    /** 按先后记下发给辅助进程的命令和两个通知。 */
    private val log = CopyOnWriteArrayList<String>()
    private val monitor = VirtualScreen.StartupMonitor(t0 = 0, nowMs = { 0 })
    private val replies =
        hashMapOf(
            "sleep" to VdHelper.ASLEEP,
            "wake" to VdHelper.AWAKE,
            "move 42 0" to VdHelper.MOVED,
            "release" to "",
        )
    private val worker = HandlerThread("test-frames").apply { start() }
    private val screen =
        VirtualScreen(
                displayId = 7,
                width = 100,
                height = 200,
                reader =
                    ImageReader.newInstance(
                        100,
                        200,
                        PixelFormat.RGBA_8888,
                        VirtualScreen.MAX_IMAGES,
                    ),
                worker = worker,
                handler = Handler(worker.looper),
                process = HelperProcess(),
            )
            .also {
                monitor.displayId = 7
                monitor.screen.set(it)
                it.beforeWake = { log += "beforeWake" }
                it.onAsleep = { log += "onAsleep(${it.asleep.value})" }
            }

    private inner class HelperProcess : Process() {
        private val input =
            object : OutputStream() {
                private val line = ByteArrayOutputStream()

                override fun write(b: Int) {
                    if (b != '\n'.code) return line.write(b)
                    val command = line.toString().also { line.reset() }
                    log += command
                    monitor.onLine(replies.getValue(command))
                }
            }

        override fun getOutputStream(): OutputStream = input

        override fun getInputStream(): InputStream = InputStream.nullInputStream()

        override fun getErrorStream(): InputStream = InputStream.nullInputStream()

        override fun waitFor(): Int = 0

        override fun exitValue(): Int = 0

        override fun destroy() = Unit
    }

    @After
    fun tearDown() {
        screen.release()
    }

    @Test
    fun tellsOnceAsleepAndBeforeWaking() {
        screen.sleep()
        assertEquals(listOf("sleep", "onAsleep(true)"), log)
        screen.sleep()
        assertEquals("已经睡着就不再通知", 2, log.size)

        log.clear()
        assertTrue(screen.wake())
        assertFalse(screen.asleep.value)
        assertEquals(listOf("beforeWake", "wake"), log)
        assertTrue(screen.wake())
        assertEquals("本来就醒着不通知", 2, log.size)
    }

    @Test
    fun unconfirmedSleepDoesNotCount() {
        replies["sleep"] = VdHelper.ERROR + "boom"
        screen.sleep()
        assertEquals(listOf("sleep"), log)
        assertFalse(screen.asleep.value)
    }

    @Test
    fun failedWakeCountsAsStillAsleep() {
        screen.sleep()
        log.clear()
        replies["wake"] = VdHelper.ERROR + "boom"
        assertFalse(screen.wake())
        assertEquals(listOf("beforeWake", "wake", "onAsleep(true)"), log)
    }

    @Test
    fun fullScreenViewingWakesAndSleepsThroughTheSameSteps() {
        screen.sleep()
        log.clear()

        val stop = screen.watch(intervalMs = 100, keepAwake = true)
        joinThreadsNamed("zeta-background-power")
        assertFalse("全屏查看把它唤醒了", screen.asleep.value)
        assertEquals(listOf("beforeWake", "wake"), log)

        log.clear()
        stop()
        joinThreadsNamed("zeta-background-power")
        assertTrue("看完睡回去了", screen.asleep.value)
        assertEquals(listOf("sleep", "onAsleep(true)"), log)
    }

    @Test
    fun watchSpecAggregationPreservesFullResolutionAndFastestInterval() {
        val mini = VirtualScreen.WatchSpec(intervalMs = 200L, maxHeight = 640)
        val live = VirtualScreen.WatchSpec(intervalMs = 33L, maxHeight = 0)
        val recorder = VirtualScreen.WatchSpec(intervalMs = 66L, maxHeight = 0)

        assertEquals(null, VirtualScreen.aggregateWatchSpecs(emptyList()))
        assertEquals(mini, VirtualScreen.aggregateWatchSpecs(listOf(mini)))
        assertEquals(
            VirtualScreen.WatchSpec(intervalMs = 33L, maxHeight = 0),
            VirtualScreen.aggregateWatchSpecs(listOf(mini, live)),
        )
        assertEquals(
            VirtualScreen.WatchSpec(intervalMs = 66L, maxHeight = 0),
            VirtualScreen.aggregateWatchSpecs(listOf(mini, recorder)),
        )
        assertEquals(
            VirtualScreen.WatchSpec(intervalMs = 33L, maxHeight = 0),
            VirtualScreen.aggregateWatchSpecs(listOf(mini, live, recorder)),
        )
    }

    @Test
    fun moveTaskToDisplayDelegatesToVdHelperAtmCommand() {
        assertTrue(screen.moveTaskToDisplay(42, 0))
        assertEquals(listOf("move 42 0"), log)

        log.clear()
        replies["move 42 0"] = VdHelper.ERROR + "not found"
        assertFalse(screen.moveTaskToDisplay(42, 0))
        assertEquals(listOf("move 42 0"), log)
    }

    @Test
    fun bufferBudgetLeavesHeadroomForAcquireLatestDrain() {
        assertTrue(
            "MAX_IMAGES(${VirtualScreen.MAX_IMAGES}) 必须满足 COOLDOWN_SLOTS(${VirtualScreen.COOLDOWN_SLOTS}) + latest(1) + acquireLatestImage 排空(2)",
            VirtualScreen.COOLDOWN_SLOTS + 1 + 2 <= VirtualScreen.MAX_IMAGES,
        )
        val harness = HardwareHarness(maxImages = VirtualScreen.MAX_IMAGES)
        try {
            val stop = harness.screen.watch(intervalMs = 10L)
            harness.flush()

            // 先填满 COOLDOWN_SLOTS 个硬件冷却槽位
            repeat(VirtualScreen.COOLDOWN_SLOTS) { idx ->
                ShadowSystemClock.advanceBy(Duration.ofMillis(20))
                harness.deliver(queued = 1, color = Color.rgb(10 + idx, 0, 0))
            }
            assertEquals(VirtualScreen.COOLDOWN_SLOTS, harness.openImages.get())
            assertEquals(VirtualScreen.COOLDOWN_SLOTS, harness.openBuffers.get())

            // 不推进时钟：下一帧因限频停留在 latest，此时共持有 COOLDOWN_SLOTS + 1 个缓冲
            harness.deliver(queued = 1, color = Color.GREEN)
            assertEquals(VirtualScreen.COOLDOWN_SLOTS + 1, harness.openImages.get())

            // 模拟队列堆积 3 帧时调用 acquireLatestImage()：同时持有 prev + next 仍不得触发 maxImages 耗尽
            harness.deliver(queued = 3, color = Color.BLUE)
            assertEquals("acquireLatestImage 排空不应触发 maxImages 耗尽", 0, harness.exhausted.get())
            assertTrue(
                "峰值持帧数 ${harness.peakImages.get()} 超出 MAX_IMAGES=${VirtualScreen.MAX_IMAGES}",
                harness.peakImages.get() <= VirtualScreen.MAX_IMAGES,
            )

            stop()
            harness.flush()
            assertEquals(0, harness.openBuffers.get())
        } finally {
            harness.close()
        }
        assertEquals(0, harness.openImages.get())
        assertEquals(0, harness.openBuffers.get())
    }

    @Test
    fun unwatchClosesHardwareBuffersAndPreservesStaticFrameForRewatchAndCapture() {
        val harness = HardwareHarness(maxImages = VirtualScreen.MAX_IMAGES)
        try {
            val stop1 = harness.screen.watch(intervalMs = 10L)
            harness.flush()
            ShadowSystemClock.advanceBy(Duration.ofMillis(20))
            harness.deliver(queued = 1, color = Color.RED)

            val liveFrame = harness.screen.frames.value
            assertNotNull("首次观看应收到硬件帧", liveFrame)
            assertEquals(Color.RED, liveFrame!!.bitmap.getPixel(0, 0))
            assertEquals(1, harness.openImages.get())
            assertEquals(1, harness.openBuffers.get())

            // 无人观察时必须释放全部 ImageReader / HardwareBuffer 槽位，同时保留静态帧供后续恢复
            stop1()
            harness.flush()
            assertNull("无人观察时 frames 应置空", harness.screen.frames.value)
            assertEquals("unwatch 后不应残留任何 ImageReader 缓冲", 0, harness.openImages.get())
            assertEquals("unwatch 后不应残留任何 HardwareBuffer", 0, harness.openBuffers.get())

            val captured = harness.screen.capture()
            assertNotNull("静态屏 unwatch 后 capture() 仍应成功", captured)
            assertEquals(100, captured!!.width)
            assertEquals(200, captured.height)
            assertEquals(Color.RED, captured.getPixel(0, 0))
            captured.recycle()

            // 重新 watch（如 EdgePeek -> SideMini）应立即出帧，无需等待应用重绘
            val stop2 = harness.screen.watch(intervalMs = 200L)
            harness.flush()
            val restored = harness.screen.frames.value
            assertNotNull("重新 watch 静态屏应立即恢复画面", restored)
            assertEquals(100, restored!!.width)
            assertEquals(200, restored.height)
            assertEquals(Color.RED, restored.bitmap.getPixel(0, 0))
            assertEquals(0, harness.openImages.get())

            // 再次 unwatch -> re-watch 仍保持可用
            stop2()
            harness.flush()
            assertNull(harness.screen.frames.value)
            val stop3 = harness.screen.watch(intervalMs = 10L)
            harness.flush()
            assertNotNull("多次 unwatch/watch 后静态帧仍应可用", harness.screen.frames.value)
            assertEquals(Color.RED, harness.screen.frames.value!!.bitmap.getPixel(0, 0))

            // 新硬件帧到来后应立即替换静态兜底帧
            ShadowSystemClock.advanceBy(Duration.ofMillis(20))
            harness.deliver(queued = 1, color = Color.BLUE)
            val next = harness.screen.frames.value
            assertNotNull(next)
            assertEquals(Color.BLUE, next!!.bitmap.getPixel(0, 0))
            assertTrue("新帧序号应递增", next.sequence > restored.sequence)
            assertEquals(1, harness.openImages.get())
            assertEquals(1, harness.openBuffers.get())

            stop3()
            harness.flush()
            assertEquals(0, harness.openImages.get())
            assertEquals(0, harness.openBuffers.get())
        } finally {
            harness.close()
        }
    }

    @Test
    fun sleepAndReleaseClearFrozenFrameAndLeakZeroHardwareBuffers() {
        val harness = HardwareHarness(maxImages = VirtualScreen.MAX_IMAGES)
        try {
            val stop = harness.screen.watch(intervalMs = 10L)
            harness.flush()
            ShadowSystemClock.advanceBy(Duration.ofMillis(20))
            harness.deliver(queued = 1, color = Color.GREEN)
            stop()
            harness.flush()
            assertEquals(0, harness.openImages.get())
            assertEquals(0, harness.openBuffers.get())

            // 休眠：从冻存帧生成缩略 snapshot，同时清除冻存帧使休眠期 capture() 返回 null
            harness.screen.sleep()
            assertTrue(harness.screen.asleep.value)
            assertNull("休眠时 capture() 应返回 null", harness.screen.capture())

            val stopThumb = harness.screen.watch(intervalMs = 200L, keepAwake = false)
            harness.flush()
            assertNotNull("休眠时缩略观察仍应显示休眠前快照", harness.screen.frames.value)
            assertEquals(0, harness.openImages.get())
            assertEquals(0, harness.openBuffers.get())
            stopThumb()
            harness.flush()

            // 唤醒后再送入硬件帧并直接 release，确保不泄漏任何缓冲
            assertTrue(harness.screen.wake())
            val stopLive = harness.screen.watch(intervalMs = 10L)
            harness.flush()
            ShadowSystemClock.advanceBy(Duration.ofMillis(20))
            harness.deliver(queued = 1, color = Color.YELLOW)
            assertEquals(1, harness.openImages.get())
            assertEquals(1, harness.openBuffers.get())
            stopLive()
        } finally {
            harness.close()
        }
        assertEquals("release 后不应残留 Image", 0, harness.openImages.get())
        assertEquals("release 后不应残留 HardwareBuffer", 0, harness.openBuffers.get())
        assertNull("release 后 capture() 应为 null", harness.screen.capture())
        assertNull("release 后 frames 应为 null", harness.screen.frames.value)
    }

    private inner class HardwareHarness(private val maxImages: Int) {
        val openImages = AtomicInteger()
        val openBuffers = AtomicInteger()
        val peakImages = AtomicInteger()
        val exhausted = AtomicInteger()

        private val pending = ArrayDeque<FakeImage>()
        private val hwWorker = HandlerThread("test-hw-frames").apply { start() }
        private val hwHandler = Handler(hwWorker.looper)
        private val hwMonitor = VirtualScreen.StartupMonitor(t0 = 0, nowMs = { 0 })
        private val hwProcess =
            object : Process() {
                private val input =
                    object : OutputStream() {
                        private val line = ByteArrayOutputStream()

                        override fun write(b: Int) {
                            if (b != '\n'.code) return line.write(b)
                            val command = line.toString().also { line.reset() }
                            hwMonitor.onLine(replies.getValue(command))
                        }
                    }

                override fun getOutputStream(): OutputStream = input

                override fun getInputStream(): InputStream = InputStream.nullInputStream()

                override fun getErrorStream(): InputStream = InputStream.nullInputStream()

                override fun waitFor(): Int = 0

                override fun exitValue(): Int = 0

                override fun destroy() = Unit
            }

        val screen =
            VirtualScreen(
                    displayId = 9,
                    width = 100,
                    height = 200,
                    reader =
                        ImageReader.newInstance(
                            100,
                            200,
                            PixelFormat.RGBA_8888,
                            maxImages,
                        ),
                    worker = hwWorker,
                    handler = hwHandler,
                    process = hwProcess,
                    acquireImage = ::acquireLatestSimulated,
                )
                .also {
                    hwMonitor.displayId = 9
                    hwMonitor.screen.set(it)
                }

        private fun acquireNextSimulated(throwOnMax: Boolean): FakeImage? {
            if (pending.isEmpty()) return null
            if (openImages.get() >= maxImages) {
                exhausted.incrementAndGet()
                if (throwOnMax) throw IllegalStateException("maxImages=$maxImages reached")
                return null
            }
            val next = pending.removeFirst()
            val cur = openImages.incrementAndGet()
            peakImages.accumulateAndGet(cur, ::maxOf)
            return next
        }

        /** 与 AOSP ImageReader.acquireLatestImage() 同构：先取 prev，再在持 prev 时尝试取 next 排空。 */
        private fun acquireLatestSimulated(): VirtualScreen.AcquiredImage? {
            var current = acquireNextSimulated(throwOnMax = true) ?: return null
            while (true) {
                val next = acquireNextSimulated(throwOnMax = false) ?: return current
                current.close()
                current = next
            }
        }

        fun deliver(queued: Int, color: Int) {
            val done = CountDownLatch(1)
            hwHandler.post {
                repeat(queued) { pending.addLast(FakeImage(color)) }
                screen.onImage()
                done.countDown()
            }
            assertTrue("deliver 超时", done.await(5, TimeUnit.SECONDS))
        }

        fun flush() {
            val done = CountDownLatch(1)
            hwHandler.post { done.countDown() }
            assertTrue("worker flush 超时", done.await(5, TimeUnit.SECONDS))
        }

        fun close() {
            screen.release()
            hwWorker.join(5_000)
        }

        private inner class FakeImage(val color: Int) : VirtualScreen.AcquiredImage {
            private var closed = false
            private var bufferOpen = false

            override fun wrapHardware(): Bitmap {
                val bmp = Bitmap.createBitmap(100, 200, Bitmap.Config.ARGB_8888)
                bmp.eraseColor(color)
                bufferOpen = true
                openBuffers.incrementAndGet()
                return bmp
            }

            override fun closeHardware() {
                if (bufferOpen) {
                    bufferOpen = false
                    openBuffers.decrementAndGet()
                }
            }

            override fun copyFromPlanes(width: Int, height: Int, reuse: Bitmap?): Bitmap? = null

            override fun close() {
                closeHardware()
                if (!closed) {
                    closed = true
                    openImages.decrementAndGet()
                }
            }
        }
    }
}
