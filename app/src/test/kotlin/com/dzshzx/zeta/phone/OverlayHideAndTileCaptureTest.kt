package com.dzshzx.zeta.phone

import android.accessibilityservice.AccessibilityService
import android.view.Display
import android.view.accessibility.AccessibilityEvent
import com.dzshzx.zeta.ui.overlay.CaptureFrameScheduler
import com.dzshzx.zeta.ui.overlay.CaptureOverlayHandle
import com.dzshzx.zeta.ui.overlay.DismissTargetOverlay
import com.dzshzx.zeta.ui.overlay.OverlayCaptureCoordinator
import com.dzshzx.zeta.ui.overlay.OverlayCaptureRegistry
import com.dzshzx.zeta.ui.overlay.ResultCardHost
import java.util.concurrent.CopyOnWriteArrayList
import java.util.concurrent.LinkedBlockingQueue
import java.util.concurrent.TimeUnit
import java.util.concurrent.atomic.AtomicBoolean
import java.util.concurrent.atomic.AtomicInteger
import java.util.concurrent.atomic.AtomicReference
import kotlin.concurrent.thread
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNotNull
import org.junit.Assert.assertNull
import org.junit.Assert.assertSame
import org.junit.Assert.assertTrue
import org.junit.Test

class OverlayHideAndTileCaptureTest {
    private class FakeOverlay(
        override val title: String,
        override val displayId: Int = Display.DEFAULT_DISPLAY,
        override val isMainDisplay: Boolean = true,
        override var isAttached: Boolean = true,
        initialAlpha: Float = 1f,
        private val events: MutableList<String>,
    ) : CaptureOverlayHandle {
        override var windowAlpha: Float = initialAlpha
        var applyCount: Int = 0

        override fun applyWindowAlpha() {
            applyCount++
            events.add("apply:$title:$windowAlpha")
        }
    }

    private class FakeMainAndVsyncScheduler(
        private val events: MutableList<String>,
    ) : CaptureFrameScheduler {
        private val mainQueue = LinkedBlockingQueue<Runnable>()
        private val frameQueue = LinkedBlockingQueue<() -> Unit>()
        @Volatile private var running = true
        private var mainThread: Thread? = null
        val postMainCount = AtomicInteger(0)
        val vsyncRegisterCount = AtomicInteger(0)
        private val started = AtomicBoolean(false)

        fun startMainLoop() {
            if (!started.compareAndSet(false, true)) return
            mainThread =
                thread(name = "fake-main-looper", isDaemon = true) {
                    while (running) {
                        val task = mainQueue.poll(10, TimeUnit.MILLISECONDS) ?: continue
                        task.run()
                    }
                }
        }

        fun fireNextVsync(label: String): Boolean {
            val deadline = System.nanoTime() + TimeUnit.SECONDS.toNanos(2)
            while (System.nanoTime() < deadline) {
                val cb = frameQueue.poll(10, TimeUnit.MILLISECONDS)
                if (cb != null) {
                    events.add(label)
                    postOnMain(Runnable { cb() })
                    return true
                }
            }
            return false
        }

        fun stop() {
            running = false
            mainThread?.join(1_000)
        }

        override fun isMainThread(): Boolean = Thread.currentThread() === mainThread

        override fun postOnMain(task: Runnable) {
            postMainCount.incrementAndGet()
            mainQueue.offer(task)
        }

        override fun postNextFrame(callback: () -> Unit) {
            val n = vsyncRegisterCount.incrementAndGet()
            events.add("vsync_reg:$n")
            frameQueue.offer(callback)
        }
    }

    private class DirectScheduler : CaptureFrameScheduler {
        val postMainCount = AtomicInteger(0)
        val vsyncCount = AtomicInteger(0)

        override fun isMainThread(): Boolean = false

        override fun postOnMain(task: Runnable) {
            postMainCount.incrementAndGet()
            task.run()
        }

        override fun postNextFrame(callback: () -> Unit) {
            vsyncCount.incrementAndGet()
            callback()
        }
    }

    @Test
    fun knownWindowTitlesCoverAllFourOverlayCategories() {
        assertEquals(
            setOf("ZetaCapsule", "ZetaMaterialize", "ZetaResultCard", "ZetaDragTargets"),
            OverlayCaptureRegistry.KNOWN_WINDOW_TITLES,
        )
        assertEquals(OverlayCaptureRegistry.TITLE_RESULT_CARD, ResultCardHost.WINDOW_TITLE)
        assertEquals(OverlayCaptureRegistry.TITLE_DRAG_TARGETS, DismissTargetOverlay.WINDOW_TITLE)
    }

    @Test
    fun prepareShowRacingWithReleaseHideStillUpdatesViewLayoutAndNeverWritesUnderLock() {
        val events = CopyOnWriteArrayList<String>()
        val scheduler = FakeMainAndVsyncScheduler(events)
        scheduler.startMainLoop()
        val coordinator = OverlayCaptureCoordinator(scheduler)
        try {
            // 1) prepareShow -> 后台 releaseHide -> 主线程 registerPreparedShow：必须恢复 alpha=1f 且
            // applyCount==1
            val hideHandle = coordinator.hideOverlaysForPendingCapture(Display.DEFAULT_DISPLAY)
            val lateWindow =
                FakeOverlay(title = OverlayCaptureRegistry.TITLE_RESULT_CARD, events = events)
            coordinator.prepareShow(lateWindow)
            assertEquals(0f, lateWindow.windowAlpha, 0f)
            assertEquals(0, lateWindow.applyCount)

            val releaser =
                thread(name = "release-during-addview", isDaemon = true) { hideHandle.close() }
            releaser.join(1_000)
            assertFalse(releaser.isAlive)
            // 后台 releaseHide 绝不得提前清掉 savedAlphas 或跨线程写 windowAlpha
            assertEquals(0f, lateWindow.windowAlpha, 0f)
            assertEquals(0, lateWindow.applyCount)

            val regDone =
                thread(name = "register-after-release", isDaemon = true) {
                    coordinator.registerPreparedShow(lateWindow)
                }
            regDone.join(1_000)
            // 等待主线程任务落地 applyWindowAlpha
            val deadline = System.nanoTime() + TimeUnit.SECONDS.toNanos(1)
            while (lateWindow.applyCount < 1 && System.nanoTime() < deadline) {
                Thread.sleep(5)
            }
            assertEquals(1f, lateWindow.windowAlpha, 0f)
            assertEquals(
                "registerPreparedShow 必须补发 updateViewLayout 恢复 1f",
                1,
                lateWindow.applyCount,
            )

            // 2) prepareShow -> 后台 releaseHide -> 主线程 cancelPreparedShow：复位 alpha=1f 且不调
            // updateViewLayout
            val hideHandle2 = coordinator.hideOverlaysForPendingCapture(Display.DEFAULT_DISPLAY)
            val failedWindow =
                FakeOverlay(title = OverlayCaptureRegistry.TITLE_DRAG_TARGETS, events = events)
            coordinator.prepareShow(failedWindow)
            assertEquals(0f, failedWindow.windowAlpha, 0f)
            val releaser2 =
                thread(name = "release-during-failed-addview", isDaemon = true) {
                    hideHandle2.close()
                }
            releaser2.join(1_000)
            assertEquals(0f, failedWindow.windowAlpha, 0f)
            coordinator.cancelPreparedShow(failedWindow)
            assertEquals(1f, failedWindow.windowAlpha, 0f)
            assertEquals(0, failedWindow.applyCount)
            assertFalse(OverlayCaptureRegistry.TITLE_DRAG_TARGETS in coordinator.mountedTitles(0))
        } finally {
            scheduler.stop()
        }
    }

    @Test
    fun withOverlaysHiddenAcquiresTargetSnapshotAtomicallyWithoutToctou() {
        val events = mutableListOf<String>()
        val scheduler = DirectScheduler()
        val coordinator = OverlayCaptureCoordinator(scheduler)
        val mainOnly = FakeOverlay(title = OverlayCaptureRegistry.TITLE_CAPSULE, events = events)
        // 未登记时零主线程、零 VSYNC 直通
        assertEquals("empty", coordinator.withOverlaysHiddenForCapture(0) { "empty" })
        assertEquals(0, scheduler.postMainCount.get())
        assertEquals(0, scheduler.vsyncCount.get())

        // 登记后单次 acquireHide 同时完成计数与目标快照，必走 2-VSYNC 并还原
        coordinator.register(mainOnly)
        assertEquals("with-overlay", coordinator.withOverlaysHiddenForCapture(0) { "with-overlay" })
        assertEquals(2, scheduler.vsyncCount.get())
        assertEquals(1f, mainOnly.windowAlpha, 0f)
        assertEquals(2, mainOnly.applyCount)
    }

    @Test
    fun withOverlaysHiddenPassesThroughWithoutWaitingWhenNoMainOverlayMounted() {
        val scheduler = DirectScheduler()
        val coordinator = OverlayCaptureCoordinator(scheduler)
        val events = mutableListOf<String>()
        val secondaryOnly =
            FakeOverlay(
                title = OverlayCaptureRegistry.TITLE_CAPSULE,
                displayId = 2,
                isMainDisplay = false,
                events = events,
            )
        coordinator.register(secondaryOnly)

        assertFalse(coordinator.hasMountedMainOverlays())
        assertTrue(coordinator.hasMountedOverlays(2))

        val result = coordinator.withOverlaysHiddenForCapture { "direct-ok" }

        assertEquals("direct-ok", result)
        assertEquals(0, scheduler.postMainCount.get())
        assertEquals(0, scheduler.vsyncCount.get())
        assertEquals(1f, secondaryOnly.windowAlpha, 0f)
        assertEquals(0, secondaryOnly.applyCount)
    }

    @Test
    fun withOverlaysHiddenFollowsStrictTwoVsyncSequenceAndRestoresAllFourOverlays() {
        val events = CopyOnWriteArrayList<String>()
        val scheduler = FakeMainAndVsyncScheduler(events)
        scheduler.startMainLoop()
        val coordinator = OverlayCaptureCoordinator(scheduler, vsyncTimeoutMs = 2_000L)
        val overlays =
            OverlayCaptureRegistry.KNOWN_WINDOW_TITLES.map { title ->
                FakeOverlay(title = title, displayId = 0, isMainDisplay = true, events = events)
            }
        val secondaryOverlay =
            FakeOverlay(
                title = "OtherDisplayOverlay",
                displayId = 7,
                isMainDisplay = false,
                events = events,
            )
        overlays.forEach(coordinator::register)
        coordinator.register(secondaryOverlay)

        try {
            val workerResult = AtomicReference<String?>(null)
            val workerError = AtomicReference<Throwable?>(null)
            val worker =
                thread(name = "capture-worker", isDaemon = true) {
                    try {
                        workerResult.set(
                            coordinator.withOverlaysHiddenForCapture {
                                assertTrue(overlays.all { it.windowAlpha == 0f })
                                assertEquals(1f, secondaryOverlay.windowAlpha, 0f)
                                events.add("capture")
                                "captured"
                            },
                        )
                    } catch (t: Throwable) {
                        workerError.set(t)
                    }
                }

            assertTrue("VSYNC #1 必须先被注册并触发", scheduler.fireNextVsync("vsync_fire:1"))
            assertFalse("单帧 VSYNC 后不得提前执行截屏", "capture" in events)
            assertTrue("VSYNC #2 必须在 #1 回调内嵌套注册并触发", scheduler.fireNextVsync("vsync_fire:2"))
            worker.join(2_000)
            assertFalse("截屏线程应在 2-VSYNC 后完成", worker.isAlive)
            assertNull(workerError.get())
            assertEquals("captured", workerResult.get())

            // 验证严格时序：全部置 0f -> 注册 #1 -> 触发 #1 -> 注册 #2 -> 触发 #2 -> capture -> 全部还原 1f
            val firstHideIdx = events.indexOfFirst { it.endsWith(":0.0") }
            val reg1Idx = events.indexOf("vsync_reg:1")
            val fire1Idx = events.indexOf("vsync_fire:1")
            val reg2Idx = events.indexOf("vsync_reg:2")
            val fire2Idx = events.indexOf("vsync_fire:2")
            val captureIdx = events.indexOf("capture")
            val firstRestoreIdx = events.indexOfFirst { it.endsWith(":1.0") }

            assertTrue("events=$events", firstHideIdx in 0 until reg1Idx)
            assertTrue("events=$events", reg1Idx < fire1Idx)
            assertTrue("events=$events", fire1Idx < reg2Idx)
            assertTrue("events=$events", reg2Idx < fire2Idx)
            assertTrue("events=$events", fire2Idx < captureIdx)
            assertTrue("events=$events", captureIdx < firstRestoreIdx)

            assertEquals(4, events.count { it.endsWith(":0.0") })
            assertEquals(4, events.count { it.endsWith(":1.0") })
            assertTrue(overlays.all { it.windowAlpha == 1f && it.applyCount == 2 })
            assertEquals(1f, secondaryOverlay.windowAlpha, 0f)
            assertEquals(0, secondaryOverlay.applyCount)
        } finally {
            scheduler.stop()
        }
    }

    @Test
    fun withOverlaysHiddenRestoresAlphaWhenBlockThrows() {
        val events = mutableListOf<String>()
        val scheduler = DirectScheduler()
        val coordinator = OverlayCaptureCoordinator(scheduler)
        val capsule = FakeOverlay(title = OverlayCaptureRegistry.TITLE_CAPSULE, events = events)
        val resultCard =
            FakeOverlay(title = OverlayCaptureRegistry.TITLE_RESULT_CARD, events = events)
        coordinator.register(capsule)
        coordinator.register(resultCard)

        var thrown: IllegalStateException? = null
        try {
            coordinator.withOverlaysHiddenForCapture<Unit> {
                assertEquals(0f, capsule.windowAlpha, 0f)
                assertEquals(0f, resultCard.windowAlpha, 0f)
                events.add("capture_throw")
                throw IllegalStateException("boom")
            }
        } catch (e: IllegalStateException) {
            thrown = e
        }

        assertNotNull(thrown)
        assertEquals("boom", thrown?.message)
        assertEquals(2, scheduler.vsyncCount.get())
        assertEquals(1f, capsule.windowAlpha, 0f)
        assertEquals(1f, resultCard.windowAlpha, 0f)
        assertEquals(2, capsule.applyCount)
        assertEquals(2, resultCard.applyCount)
        assertTrue(events.indexOf("capture_throw") < events.indexOfLast { it.endsWith(":1.0") })
    }

    @Test
    fun nestedHideAndShowDuringHidePreserveAlphaRestoration() {
        val events = mutableListOf<String>()
        val scheduler = DirectScheduler()
        val coordinator = OverlayCaptureCoordinator(scheduler)
        val existing = FakeOverlay(title = OverlayCaptureRegistry.TITLE_CAPSULE, events = events)
        coordinator.register(existing)

        val outer = coordinator.hideOverlaysForPendingCapture(Display.DEFAULT_DISPLAY)
        assertEquals(0f, existing.windowAlpha, 0f)

        val inner = coordinator.hideOverlaysForPendingCapture(Display.DEFAULT_DISPLAY)
        inner.close()
        // 重复 close 幂等，且外层仍在时不得提前恢复
        inner.close()
        assertEquals(0f, existing.windowAlpha, 0f)

        // 隐藏期间新挂载浮层：prepareShow 直接预置 0f 避免首帧闪入，外层 close 后一并还原为 1f
        val lateOverlay =
            FakeOverlay(title = OverlayCaptureRegistry.TITLE_RESULT_CARD, events = events)
        coordinator.prepareShow(lateOverlay)
        assertEquals(0f, lateOverlay.windowAlpha, 0f)
        coordinator.registerPreparedShow(lateOverlay)
        assertEquals(0f, lateOverlay.windowAlpha, 0f)

        // addView 失败的浮层应回滚 alpha 且不登记
        val failedOverlay =
            FakeOverlay(title = OverlayCaptureRegistry.TITLE_DRAG_TARGETS, events = events)
        coordinator.prepareShow(failedOverlay)
        assertEquals(0f, failedOverlay.windowAlpha, 0f)
        coordinator.cancelPreparedShow(failedOverlay)
        assertEquals(1f, failedOverlay.windowAlpha, 0f)
        assertFalse(OverlayCaptureRegistry.TITLE_DRAG_TARGETS in coordinator.mountedTitles(0))

        // 隐藏期间销毁的浮层：unregister 清理并复位 alpha 供实例复用
        val reusable =
            FakeOverlay(title = OverlayCaptureRegistry.TITLE_MATERIALIZE, events = events)
        coordinator.register(reusable)
        assertEquals(0f, reusable.windowAlpha, 0f)
        coordinator.unregister(reusable)
        assertEquals(1f, reusable.windowAlpha, 0f)

        outer.close()
        assertEquals(1f, existing.windowAlpha, 0f)
        assertEquals(1f, lateOverlay.windowAlpha, 0f)
    }

    @Test
    fun displayShotRetryPolicyOnlyRetriesIntervalTooShort() {
        assertTrue(
            shouldRetryDisplayShot(
                DisplayShotAttempt.Failed(
                    AccessibilityService.ERROR_TAKE_SCREENSHOT_INTERVAL_TIME_SHORT,
                ),
            ),
        )
        val nonRetryableCodes =
            listOf(
                AccessibilityService.ERROR_TAKE_SCREENSHOT_INTERNAL_ERROR,
                AccessibilityService.ERROR_TAKE_SCREENSHOT_NO_ACCESSIBILITY_ACCESS,
                AccessibilityService.ERROR_TAKE_SCREENSHOT_INVALID_DISPLAY,
                AccessibilityService.ERROR_TAKE_SCREENSHOT_INVALID_WINDOW,
                AccessibilityService.ERROR_TAKE_SCREENSHOT_SECURE_WINDOW,
                null,
            )
        for (code in nonRetryableCodes) {
            assertFalse(
                "错误码 $code 不得盲睡重试",
                shouldRetryDisplayShot(DisplayShotAttempt.Failed(code, timedOut = code == null)),
            )
        }

        // 限流错误：短等 1 次后重试并成功
        val shortSlept = mutableListOf<Long>()
        var shortCalls = 0
        val recovered =
            displayShotWithRetry(
                maxAttempts = 2,
                retryDelayMs = 450L,
                sleep = shortSlept::add,
                attemptShot = {
                    shortCalls++
                    if (shortCalls == 1) {
                        DisplayShotAttempt.Failed(
                            AccessibilityService.ERROR_TAKE_SCREENSHOT_INTERVAL_TIME_SHORT,
                        )
                    } else {
                        DisplayShotAttempt.Ok("ok-frame")
                    }
                },
            )
        assertEquals("ok-frame", recovered)
        assertEquals(2, shortCalls)
        assertEquals(listOf(450L), shortSlept)

        // 非限流错误：立即中止，0 次 sleep、仅尝试 1 次
        for (fatal in
            listOf(
                AccessibilityService.ERROR_TAKE_SCREENSHOT_INTERNAL_ERROR,
                AccessibilityService.ERROR_TAKE_SCREENSHOT_NO_ACCESSIBILITY_ACCESS,
                AccessibilityService.ERROR_TAKE_SCREENSHOT_INVALID_DISPLAY,
            )) {
            val slept = mutableListOf<Long>()
            var calls = 0
            val res =
                displayShotWithRetry<String>(
                    maxAttempts = 2,
                    retryDelayMs = 450L,
                    sleep = slept::add,
                    attemptShot = {
                        calls++
                        DisplayShotAttempt.Failed(fatal)
                    },
                )
            assertNull("错误码 $fatal 应立即返回 null", res)
            assertEquals("错误码 $fatal 仅应尝试 1 次", 1, calls)
            assertTrue("错误码 $fatal 不得 sleep：$slept", slept.isEmpty())
        }
    }

    @Test
    fun accessibilityWindowQueryThrottlingSkipsRedundantMainThreadIpcs() {
        assertFalse(
            shouldQueryWindowsForForeground(
                eventType = AccessibilityEvent.TYPE_WINDOWS_CHANGED,
                windowId = 1,
                packageName = "com.example.other",
                className = "MainActivity",
                currentForegroundPackage = "com.example.cur",
            ),
        )
        assertFalse(
            shouldQueryWindowsForForeground(
                eventType = AccessibilityEvent.TYPE_WINDOW_STATE_CHANGED,
                windowId = 1,
                packageName = "com.example.cur",
                className = "DetailActivity",
                currentForegroundPackage = "com.example.cur",
            ),
        )
        assertFalse(
            shouldQueryWindowsForForeground(
                eventType = AccessibilityEvent.TYPE_WINDOW_STATE_CHANGED,
                windowId = -1,
                packageName = "com.example.other",
                className = "Dialog",
                currentForegroundPackage = "com.example.cur",
            ),
        )
        for (cls in listOf("InputMethod", "SoftInputWindow", "Toast", "VolumeDialog")) {
            assertFalse(
                shouldQueryWindowsForForeground(
                    eventType = AccessibilityEvent.TYPE_WINDOW_STATE_CHANGED,
                    windowId = 5,
                    packageName = "com.example.other",
                    className = "android.widget.$cls",
                    currentForegroundPackage = "com.example.cur",
                ),
            )
        }
        assertTrue(
            shouldQueryWindowsForForeground(
                eventType = AccessibilityEvent.TYPE_WINDOW_STATE_CHANGED,
                windowId = 5,
                packageName = "com.example.other",
                className = "com.example.other.MainActivity",
                currentForegroundPackage = "com.example.cur",
            ),
        )

        // TYPE_WINDOWS_CHANGED 仅在主屏确有需求时才触发刷新
        assertFalse(
            shouldHandleMainWindowsChanged(
                eventDisplayId = 2,
                rawDisplayId = 2,
                mainDisplayId = 0,
                needsMainWindows = true,
            ),
        )
        assertFalse(
            shouldHandleMainWindowsChanged(
                eventDisplayId = 0,
                rawDisplayId = 0,
                mainDisplayId = 0,
                needsMainWindows = false,
            ),
        )
        assertTrue(
            shouldHandleMainWindowsChanged(
                eventDisplayId = 0,
                rawDisplayId = 0,
                mainDisplayId = 0,
                needsMainWindows = true,
            ),
        )
        assertTrue(
            shouldHandleMainWindowsChanged(
                eventDisplayId = 0,
                rawDisplayId = Display.INVALID_DISPLAY,
                mainDisplayId = 0,
                needsMainWindows = true,
            ),
        )
    }

    @Test
    fun parseCaptureDisplayPayloadParsesHeaderAndPreservesBase64Tail() {
        val frame = ScreenCapture.parseCaptureDisplayPayload("1080 2400 - /9j/4AAQSkZJRg==")
        assertEquals(DaemonJpegFrame(1080, 2400, "/9j/4AAQSkZJRg=="), frame)

        assertNull(ScreenCapture.parseCaptureDisplayPayload(""))
        assertNull(ScreenCapture.parseCaptureDisplayPayload("1080 2400 -"))
        assertNull(ScreenCapture.parseCaptureDisplayPayload("0 2400 - ABCD"))
        assertNull(ScreenCapture.parseCaptureDisplayPayload("1080 -1 - ABCD"))
        assertNull(ScreenCapture.parseCaptureDisplayPayload("bad 2400 - ABCD"))
        assertNull(ScreenCapture.parseCaptureDisplayPayload("1080 2400 -   "))
        assertNull(ScreenCapture.parseCaptureDisplayPayload("1080 2400 - QUJD EXTRA"))
        assertNull(ScreenCapture.parseCaptureDisplayPayload("1080 2400 - QU\tJD"))
        assertNull(ScreenCapture.parseCaptureDisplayPayload("1080 2400 - QU\nJD"))
        assertNull(ScreenCapture.parseCaptureDisplayPayload("1080 2400 - QU\rJD"))
        assertNull(ScreenCapture.parseCaptureDisplayPayload("1080 2400 -  QUJD"))
    }

    private class RecordingTileBackend(
        private val events: MutableList<String>,
        var collapseOk: Boolean = true,
        var daemonShot: DaemonJpegFrame? = DaemonJpegFrame(1080, 1568, "QUJD"),
        var throwOnCapture: RuntimeException? = null,
        var daemonStartOk: Boolean = true,
    ) : TileCaptureBackend {
        override fun hideOverlays(displayId: Int): AutoCloseable {
            events.add("hide:$displayId")
            return AutoCloseable { events.add("restore:$displayId") }
        }

        override fun daemonStatusBarCollapse(): Boolean {
            events.add("daemon_collapse:$collapseOk")
            return collapseOk
        }

        override fun shellCollapsePanels(settleMs: Long) {
            events.add("shell_collapse:$settleMs")
        }

        override fun sleepMs(ms: Long) {
            events.add("sleep:$ms")
        }

        override fun daemonCaptureDisplay(
            displayId: Int,
            maxEdge: Int,
            quality: Int,
            rejectSecure: Boolean,
        ): DaemonJpegFrame? {
            events.add("daemon_capture:$displayId:$maxEdge:$quality:$rejectSecure")
            throwOnCapture?.let { throw it }
            return daemonShot
        }

        override fun fallbackAccessibilityScreenshot(displayId: Int): android.graphics.Bitmap? {
            events.add("a11y_shot:$displayId")
            return null
        }

        override fun fallbackRootScreencap(): android.graphics.Bitmap? {
            events.add("root_screencap")
            return null
        }

        override fun daemonStartActivity(targetDisplay: Int, component: String): Boolean {
            events.add("daemon_start:$targetDisplay:$component:$daemonStartOk")
            return daemonStartOk
        }

        override fun shellStartActivity(targetDisplay: Int, component: String) {
            events.add("shell_start:$targetDisplay:$component")
        }
    }

    @Test
    fun tileCaptureHidesBeforeCollapseUsesDaemonFastPathAndAlwaysRestores() {
        val events = mutableListOf<String>()
        val backend = RecordingTileBackend(events)

        val shot = ScreenCapture.captureForTile(display = 0, backend = backend)
        assertTrue(shot is TileCaptureResult.Jpeg)
        assertEquals(DaemonJpegFrame(1080, 1568, "QUJD"), (shot as TileCaptureResult.Jpeg).frame)
        assertEquals(
            listOf(
                "hide:0",
                "daemon_collapse:true",
                "sleep:350",
                "daemon_capture:0:1568:85:false",
                "restore:0",
            ),
            events,
        )

        // 守护不可用时优雅回落 shell collapse -> displayShot -> root screencap，且始终在 hide/restore 内
        val fallbackEvents = mutableListOf<String>()
        val fallbackBackend =
            RecordingTileBackend(
                events = fallbackEvents,
                collapseOk = false,
                daemonShot = null,
            )
        assertNull(ScreenCapture.captureForTile(display = 0, backend = fallbackBackend))
        assertEquals(
            listOf(
                "hide:0",
                "daemon_collapse:false",
                "shell_collapse:350",
                "daemon_capture:0:1568:85:false",
                "a11y_shot:0",
                "root_screencap",
                "restore:0",
            ),
            fallbackEvents,
        )

        // 截屏抛异常时 finally 仍必还原浮层
        val errEvents = mutableListOf<String>()
        val errBackend =
            RecordingTileBackend(
                events = errEvents,
                throwOnCapture = IllegalStateException("ipc crash"),
            )
        var thrown: IllegalStateException? = null
        try {
            ScreenCapture.captureForTile(display = 0, backend = errBackend)
        } catch (e: IllegalStateException) {
            thrown = e
        }
        assertSame(errBackend.throwOnCapture, thrown)
        assertEquals("hide:0", errEvents.first())
        assertEquals("restore:0", errEvents.last())

        // 拉起目标 Activity：优先守护，失败回落 shell
        val startOkEvents = mutableListOf<String>()
        ScreenCapture.openForTile(
            targetDisplay = 0,
            component = "pkg/.MainActivity",
            backend = RecordingTileBackend(startOkEvents, daemonStartOk = true),
        )
        assertEquals(listOf("daemon_start:0:pkg/.MainActivity:true"), startOkEvents)

        val startFallbackEvents = mutableListOf<String>()
        ScreenCapture.openForTile(
            targetDisplay = 2,
            component = "pkg/.MainActivity",
            backend = RecordingTileBackend(startFallbackEvents, daemonStartOk = false),
        )
        assertEquals(
            listOf(
                "daemon_start:2:pkg/.MainActivity:false",
                "shell_start:2:pkg/.MainActivity",
            ),
            startFallbackEvents,
        )
    }
}
