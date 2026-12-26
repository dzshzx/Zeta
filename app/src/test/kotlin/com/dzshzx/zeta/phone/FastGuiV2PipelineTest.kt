package com.dzshzx.zeta.phone

import android.app.Application
import android.graphics.Bitmap
import android.graphics.Canvas
import android.graphics.Color
import android.graphics.PixelFormat
import android.media.ImageReader
import android.os.Handler
import android.os.HandlerThread
import android.os.Looper
import android.view.accessibility.AccessibilityNodeInfo
import androidx.test.core.app.ApplicationProvider
import com.dzshzx.zeta.RobolectricTests
import com.dzshzx.zeta.core.PhoneHost
import com.dzshzx.zeta.core.Settings
import com.dzshzx.zeta.core.ZetaRuntime
import com.dzshzx.zeta.core.hub.InMemoryHubTransport
import com.dzshzx.zeta.core.joinThreadsNamed
import com.dzshzx.zeta.core.testRuntime
import java.io.InputStream
import java.io.OutputStream
import java.time.Duration
import java.util.concurrent.CopyOnWriteArrayList
import java.util.concurrent.atomic.AtomicInteger
import kotlinx.serialization.json.JsonArray
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.addJsonObject
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.put
import kotlinx.serialization.json.putJsonArray
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNotNull
import org.junit.Assert.assertSame
import org.junit.Assert.assertTrue
import org.junit.Test
import org.junit.experimental.categories.Category
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.Shadows.shadowOf
import org.robolectric.annotation.Config

/** Wave 2 Robolectric 单元测试：GPU 降采样、慢 App 记忆、等待去重、滚动合树、stickyVision、run_steps 与回收池集成。 */
@RunWith(RobolectricTestRunner::class)
@Category(RobolectricTests::class)
@Config(sdk = [37])
class FastGuiV2PipelineTest {
    private val app: Application
        get() = ApplicationProvider.getApplicationContext()

    private fun snapOf(vararg items: Triple<String, Int, Int>): ScreenSnapshot =
        ScreenSnapshot(
            found =
                items.map { (label, x, y) ->
                    PhoneTools.Seen(node = null, centerX = x, centerY = y, label = label)
                },
            lines = items.mapIndexed { idx, (label, _, _) -> "[$idx] 按钮 \"$label\" 可点" },
        )

    private class NoopProcess : Process() {
        override fun getOutputStream(): OutputStream = OutputStream.nullOutputStream()

        override fun getInputStream(): InputStream = InputStream.nullInputStream()

        override fun getErrorStream(): InputStream = InputStream.nullInputStream()

        override fun waitFor(): Int = 0

        override fun exitValue(): Int = 0

        override fun destroy() = Unit
    }

    private class FakeHardwareImage(
        private val width: Int,
        private val height: Int,
        private val wrapResult: Bitmap?,
        private val fallbackColor: Int = Color.BLUE,
    ) : VirtualScreen.AcquiredImage {
        val closeHardwareCalls = AtomicInteger(0)
        val closeCalls = AtomicInteger(0)

        override fun wrapHardware(): Bitmap? = wrapResult

        override fun closeHardware() {
            closeHardwareCalls.incrementAndGet()
        }

        override fun copyFromPlanes(width: Int, height: Int, reuse: Bitmap?): Bitmap {
            val bmp = Bitmap.createBitmap(this.width, this.height, Bitmap.Config.ARGB_8888)
            Canvas(bmp).drawColor(fallbackColor)
            return bmp
        }

        override fun close() {
            closeHardware()
            closeCalls.incrementAndGet()
        }
    }

    @Test
    fun virtualScreenCaptureMaxEdgeUsesGpuDownsamplerAndFallsBackSafely() {
        val worker = HandlerThread("test-gpu-ds").apply { start() }
        val reader =
            ImageReader.newInstance(1000, 2000, PixelFormat.RGBA_8888, VirtualScreen.MAX_IMAGES)
        val gpuCalls = CopyOnWriteArrayList<Pair<Int, Int>>()
        val gpuClosed = java.util.concurrent.CountDownLatch(1)
        var gpuMode = "ok"
        var currentImage: FakeHardwareImage? = null

        val screen =
            VirtualScreen(
                displayId = 15,
                width = 1000,
                height = 2000,
                reader = reader,
                worker = worker,
                handler = Handler(worker.looper),
                process = NoopProcess(),
                acquireImage = { currentImage },
                gpuDownsampler =
                    object : VirtualScreen.GpuDownsampler {
                        override fun downsample(
                            src: Bitmap,
                            srcWidth: Int,
                            srcHeight: Int,
                            dstWidth: Int,
                            dstHeight: Int,
                        ): Bitmap? {
                            gpuCalls += dstWidth to dstHeight
                            return when (gpuMode) {
                                "ok" ->
                                    Bitmap.createBitmap(
                                            dstWidth,
                                            dstHeight,
                                            Bitmap.Config.ARGB_8888,
                                        )
                                        .also { Canvas(it).drawColor(Color.GREEN) }
                                "null" -> null
                                else -> throw RuntimeException("gpu boom")
                            }
                        }

                        override fun close() {
                            gpuClosed.countDown()
                        }
                    },
            )
        try {
            // 1. 硬件帧命中 GPU 降采样，且关闭硬件缓冲
            val fakeHwBmp = Bitmap.createBitmap(1000, 2000, Bitmap.Config.ARGB_8888)
            val img1 = FakeHardwareImage(1000, 2000, wrapResult = fakeHwBmp)
            currentImage = img1
            screen.onImage()
            val shot1 = screen.capture(maxEdge = 1000)
            assertNotNull(shot1)
            assertEquals(500, shot1!!.width)
            assertEquals(1000, shot1.height)
            assertEquals(listOf(500 to 1000), gpuCalls.toList())
            assertTrue("HardwareBuffer 必须在 try/finally 中关闭", img1.closeHardwareCalls.get() >= 1)
            shot1.recycle()

            // 2. maxEdge >= 长边时跳过降采样
            gpuCalls.clear()
            val shotFull = screen.capture(maxEdge = 2500)
            assertNotNull(shotFull)
            assertEquals(1000, shotFull!!.width)
            assertEquals(2000, shotFull.height)
            assertTrue(gpuCalls.isEmpty())
            shotFull.recycle()

            // 3. GPU 降采样返回 null 时安全回退 CPU 缩放
            gpuMode = "null"
            val shotNull = screen.capture(maxEdge = 500)
            assertNotNull(shotNull)
            assertEquals(250, shotNull!!.width)
            assertEquals(500, shotNull.height)
            shotNull.recycle()

            // 4. GPU 降采样抛异常时安全回退 CPU 缩放
            gpuMode = "throw"
            val shotThrow = screen.capture(maxEdge = 500)
            assertNotNull(shotThrow)
            assertEquals(250, shotThrow!!.width)
            assertEquals(500, shotThrow.height)
            shotThrow.recycle()
        } finally {
            screen.release()
        }
        assertTrue(
            "release() 必须关闭 GPU 降采样器资源",
            gpuClosed.await(2, java.util.concurrent.TimeUnit.SECONDS),
        )
    }

    @Test
    fun slowA11yAppMemoryActivatesAfterTwoFailuresExpiresAndInvalidates() {
        var now = 10_000L
        val mem = SlowA11yAppMemory(clockMs = { now })

        assertFalse(mem.shouldUseFastVision(0, "com.game.app"))
        assertFalse(mem.recordFailure(0, "com.game.app"))
        assertFalse("仅 1 次失败不得开启 fast_vision", mem.shouldUseFastVision(0, "com.game.app"))
        assertTrue("连续 2 次失败应启用 60s fast_vision", mem.recordFailure(0, "com.game.app"))
        assertTrue(mem.shouldUseFastVision(0, "com.game.app"))

        // 切包立即失效
        mem.onPackageChanged(0, "com.other.app")
        assertFalse(mem.shouldUseFastVision(0, "com.game.app"))

        // 再次触发并验证 60s TTL 过期
        mem.recordFailure(7, "com.canvas.app")
        mem.recordFailure(7, "com.canvas.app")
        assertTrue(mem.shouldUseFastVision(7, "com.canvas.app"))
        now += 59_999L
        assertTrue(mem.shouldUseFastVision(7, "com.canvas.app"))
        now += 1L
        assertFalse("60s 到期后必须恢复正常探测", mem.shouldUseFastVision(7, "com.canvas.app"))

        // 显式失效
        mem.recordFailure(7, "com.canvas.app")
        mem.recordFailure(7, "com.canvas.app")
        assertTrue(mem.shouldUseFastVision(7, "com.canvas.app"))
        mem.invalidate(7, "com.canvas.app")
        assertFalse(mem.shouldUseFastVision(7, "com.canvas.app"))

        // observe() 集成：连续 2 次超时后第 3 次 AUTO 跳过探树直接走 fast_vision；显式 tree 立即失效
        val observer =
            FakeScreenObserver(
                foregroundByDisplay = mutableMapOf(0 to "com.slow.app"),
                snapshotResultProvider = { _, _, _ ->
                    SnapshotResult.TimedOut(imeShown = false, topPkg = "com.slow.app")
                },
                fakeScreenshotBase64 = "ZmFrZS1qcGVn",
            )
        val slowMem = SlowA11yAppMemory(clockMs = { now })
        val phone = testPhoneTools(context = app, observer = observer, slowAppMemory = slowMem)
        phone.handle(mcpToolCall("screen"))
        assertEquals(1, observer.snapshotCalls)
        phone.handle(mcpToolCall("screen"))
        assertEquals(2, observer.snapshotCalls)
        val fastReply = phone.handle(mcpToolCall("screen"))
        assertEquals("启用快速通道后 AUTO 应跳过无障碍探树", 2, observer.snapshotCalls)
        assertEquals(2, ((fastReply["result"] as JsonObject)["content"] as JsonArray).size)

        // 显式 observe_mode=tree 立即失效并重新探树
        phone.handle(mcpToolCall("screen", buildJsonObject { put("observe_mode", "tree") }))
        assertEquals(3, observer.snapshotCalls)
        assertFalse(slowMem.shouldUseFastVision(0, "com.slow.app"))
    }

    @Test
    fun openAppWaitOpenReadySkipsSecondBlindWaitAfterSingleFrame() {
        val awaitCalls = CopyOnWriteArrayList<Long>()
        val fakeBg =
            object : FakeAgentDisplay(displayId = 9) {
                override var frameCount: Long = 5L
                    private set

                override fun awaitFrameStable(
                    afterFrameCount: Long,
                    quietMs: Long,
                    initialWaitMs: Long,
                    maxWaitMs: Long,
                ): Boolean {
                    awaitCalls += maxWaitMs
                    frameCount = afterFrameCount + 1L
                    return true
                }
            }
        val phone = testPhoneTools(context = app, createDisplay = { fakeBg })
        phone.waitOpenReady(
            screen = fakeBg,
            targetDisplay = fakeBg.displayId,
            expectedPackage = "com.example.app",
            frameBefore = 5L,
            settleToken = UiSettleTracker.beginAction(fakeBg.displayId),
        )
        assertEquals("后台虚拟屏仅出 1 帧时不得二次盲等 450-700ms", 1, awaitCalls.size)
    }

    @Test
    fun stickyVisionPersistsAcrossPressKeyAndTypeTextInSameApp() {
        val mainInjector = FakeDisplayInputInjector()
        val observer =
            FakeScreenObserver(
                mainSize = PhoneTools.Screen(1080, 2400),
                foregroundByDisplay = mutableMapOf(0 to "com.example.canvas"),
                imeOpen = true,
                snapshotProvider = { _, _, _ -> snapOf(Triple("内容", 500, 500)) },
                rootsProvider = { _, _, _ -> emptyList() },
                fakeScreenshotBase64 = "ZmFrZS1qcGVn",
            )
        val phone = testPhoneTools(context = app, observer = observer, mainInput = mainInjector)
        phone.handle(mcpToolCall("screen", buildJsonObject { put("observe_mode", "fast_vision") }))
        assertEquals(0, observer.snapshotCalls)

        val keyReply =
            phone.handle(mcpToolCall("press_key", buildJsonObject { put("key", "back") }))
        assertFalse(toolTextOf(keyReply), toolIsError(keyReply))
        assertEquals("press_key 在纯视觉流内不应退回读树", 0, observer.snapshotCalls)
        assertEquals(2, ((keyReply["result"] as JsonObject)["content"] as JsonArray).size)

        val typeReply =
            phone.handle(mcpToolCall("type_text", buildJsonObject { put("text", "hi") }))
        assertFalse(toolTextOf(typeReply), toolIsError(typeReply))
        assertEquals("无目标 type_text 在纯视觉流内不应退回读树", 0, observer.snapshotCalls)
        assertEquals(2, ((typeReply["result"] as JsonObject)["content"] as JsonArray).size)

        // 切包后自动退出 stickyVision
        observer.foregroundByDisplay[0] = "com.example.other"
        phone.handle(mcpToolCall("press_key", buildJsonObject { put("key", "back") }))
        assertEquals("切包后必须恢复读树", 1, observer.snapshotCalls)
    }

    @Test
    fun runStepsSupportsConditionalWaitAndShortLocateGrace() {
        var now = 0L
        val dynamicLabel = java.util.concurrent.atomic.AtomicReference<String?>(null)
        val rootsReadCount = AtomicInteger(0)
        val observer =
            FakeScreenObserver(
                mainSize = PhoneTools.Screen(1080, 2400),
                foregroundByDisplay = mutableMapOf(0 to "com.example.flow"),
                rootsProvider = { _, _, _ ->
                    val count = rootsReadCount.incrementAndGet()
                    // 第 3 次读树时“下一步”按钮出现（模拟页面切换动画结束）
                    if (count == 3 && dynamicLabel.get() == null) {
                        dynamicLabel.set("下一步")
                    }
                    val label = dynamicLabel.get()
                    if (label == null) {
                        emptyList()
                    } else {
                        listOf(
                            AccessibilityNodeInfo.obtain().apply {
                                className = "android.widget.Button"
                                text = label
                                isClickable = true
                                isVisibleToUser = true
                                isEnabled = true
                                setBoundsInScreen(android.graphics.Rect(100, 100, 400, 200))
                            },
                        )
                    }
                },
                snapshotProvider = { _, _, _ -> snapOf(Triple("完成", 300, 300)) },
            )
        val phone =
            testPhoneTools(
                context = app,
                observer = observer,
                clock = { now },
                sleep = { ms -> now += ms },
            )

        // 1. tap(match="下一步") 首次未命中，在 450ms 短轮询宽限内命中并执行
        val tapBatch =
            phone.handle(
                mcpToolCall(
                    "run_steps",
                    buildJsonObject {
                        putJsonArray("steps") {
                            addJsonObject {
                                put("op", "tap")
                                put("match", "下一步")
                            }
                        }
                    },
                ),
            )
        assertFalse("短轮询命中应成功：${toolTextOf(tapBatch)}", toolIsError(tapBatch))
        assertTrue("应在宽限内多次轮询", rootsReadCount.get() >= 3)

        // 2. tap(match="不存在按钮") 超出 450ms 后中止并报 Missing
        dynamicLabel.set(null)
        rootsReadCount.set(0)
        val startMs = now
        val missBatch =
            phone.handle(
                mcpToolCall(
                    "run_steps",
                    buildJsonObject {
                        putJsonArray("steps") {
                            addJsonObject {
                                put("op", "tap")
                                put("match", "不存在按钮")
                            }
                        }
                    },
                ),
            )
        assertTrue("超时未命中应报错中止", toolIsError(missBatch))
        assertTrue("应等待约 450ms 宽限期，实际 ${now - startMs}ms", now - startMs >= 450L)

        // 3. op="wait" 支持 match / id / app / timeout_ms 条件等待
        var waitPolls = 0
        val waitObserver =
            FakeScreenObserver(
                mainSize = PhoneTools.Screen(1080, 2400),
                foregroundByDisplay = mutableMapOf(0 to "com.example.wait"),
                rootsProvider = { _, _, _ ->
                    waitPolls++
                    if (waitPolls >= 2) {
                        listOf(
                            AccessibilityNodeInfo.obtain().apply {
                                className = "android.widget.TextView"
                                text = "已加载"
                                isVisibleToUser = true
                                isEnabled = true
                                setBoundsInScreen(android.graphics.Rect(10, 10, 200, 80))
                            },
                        )
                    } else emptyList()
                },
                snapshotProvider = { _, _, _ -> snapOf(Triple("已加载", 100, 50)) },
            )
        val waitPhone =
            testPhoneTools(
                context = app,
                observer = waitObserver,
                clock = { now },
                sleep = { ms -> now += ms },
            )
        val waitOk =
            waitPhone.handle(
                mcpToolCall(
                    "run_steps",
                    buildJsonObject {
                        putJsonArray("steps") {
                            addJsonObject {
                                put("op", "wait")
                                put("match", "已加载")
                                put("timeout_ms", 1000)
                            }
                        }
                    },
                ),
            )
        assertFalse("条件 wait 命中应成功：${toolTextOf(waitOk)}", toolIsError(waitOk))

        val waitTimeout =
            waitPhone.handle(
                mcpToolCall(
                    "run_steps",
                    buildJsonObject {
                        putJsonArray("steps") {
                            addJsonObject {
                                put("op", "wait")
                                put("match", "永远不出现")
                                put("timeout_ms", 500)
                            }
                        }
                    },
                ),
            )
        assertTrue("条件 wait 超时应报错中止", toolIsError(waitTimeout))
    }

    @Test
    fun imeFallbackGraceIs180Ms() {
        assertEquals(180L, PhoneToolsInputConstants.IME_FALLBACK_GRACE_MS)
    }

    @Test
    fun backgroundTreeScrollReusesPostScrollRootsAndSkipsHeavySettle() {
        val awaitCalls = AtomicInteger(0)
        val fakeBg =
            object : FakeAgentDisplay(displayId = 21) {
                override var frameCount: Long = 1L
                    private set

                override fun awaitFrameStable(
                    afterFrameCount: Long,
                    quietMs: Long,
                    initialWaitMs: Long,
                    maxWaitMs: Long,
                ): Boolean {
                    awaitCalls.incrementAndGet()
                    frameCount = afterFrameCount + 1L
                    return true
                }
            }
        val reusedSnapshots = AtomicInteger(0)
        val roots =
            listOf(
                AccessibilityNodeInfo.obtain().apply {
                    className = "android.widget.TextView"
                    text = "列表项"
                    isVisibleToUser = true
                    isEnabled = true
                    setBoundsInScreen(android.graphics.Rect(50, 100, 500, 200))
                },
            )
        val observer =
            object :
                FakeScreenObserver(
                    mainSize = PhoneTools.Screen(1080, 2400),
                    foregroundByDisplay = mutableMapOf(21 to "com.example.list"),
                    rootsProvider = { _, _, _ -> roots },
                    snapshotProvider = { _, _, _ -> snapOf(Triple("列表项", 200, 150)) },
                ) {
                override fun snapshotFromRoots(
                    displayId: Int,
                    screen: PhoneTools.Screen,
                    maxNodes: Int,
                    roots: List<AccessibilityNodeInfo>,
                ): ScreenSnapshot {
                    reusedSnapshots.incrementAndGet()
                    return snapOf(Triple("列表项", 200, 150))
                }
            }
        val phone = testPhoneTools(context = app, observer = observer, createDisplay = { fakeBg })
        synchronized(phone.lock) { phone.slot.ensure { null } }
        phone.onAgentDisplay = true

        val reply =
            phone.handle(
                mcpToolCall(
                    "scroll",
                    buildJsonObject {
                        put("direction", "down")
                        put("observe_mode", "tree")
                    },
                ),
            )
        assertFalse(toolTextOf(reply), toolIsError(reply))
        assertTrue("后台虚拟屏树模式滚动应改用 awaitFrameStable", awaitCalls.get() >= 1)
        assertEquals("滚后应复用已采 roots，避免第二次 dropCache + 遍历", 1, reusedSnapshots.get())
        assertEquals("复用 roots 后不应再调用 snapshot()", 0, observer.snapshotCalls)
    }

    @Test
    fun phoneHostRecyclesHealthyRemoteBridgeScreenAndClearsBeforeReuse() {
        val app = ApplicationProvider.getApplicationContext<Application>()
        var now = 1_000_000L
        val screens = AtomicInteger(50)
        val events = CopyOnWriteArrayList<String>()
        val opened = CopyOnWriteArrayList<FakeAgentDisplay>()
        val transport = InMemoryHubTransport().installDefaultConvHandlers()
        lateinit var rt: ZetaRuntime
        val host =
            PhoneHost(app, Settings.of(app), { rt.conversations }, poolClockMs = { now }) {
                backend,
                beforeCreate,
                onScreenGone,
                isBusy,
                onChanged,
                _ ->
                testPhoneTools(
                    context = app,
                    backend = backend,
                    clock = { now },
                    main = MainThread.android(),
                    beforeCreate = beforeCreate,
                    onScreenGone = onScreenGone,
                    isBusy = isBusy,
                    onChanged = onChanged,
                    createDisplay = {
                        FakeAgentDisplay(
                                displayId = screens.incrementAndGet(),
                                supportsRecycle = true,
                                log = events,
                            )
                            .also { opened += it }
                    },
                )
            }
        rt = testRuntime(app, transport, syncInitialSnapshot = false, phoneRegistry = host)
        try {
            rt.bridge.start()
            rt.bridge.flush()
            shadowOf(Looper.getMainLooper()).idle()

            val r1 = host.openBridged("c-1", "r-1") { false }
            val s1 = synchronized(r1.lock) { r1.slot.ensure { null } } as FakeAgentDisplay
            r1.onAgentDisplay = true
            host.onBridgeClosed("c-1", "r-1")
            joinThreadsNamed("zeta-phone-stop")
            joinThreadsNamed("zeta-vd-pool")
            shadowOf(Looper.getMainLooper()).idle()

            assertEquals("健康远程桥接屏应休眠入池而非销毁", 0, s1.closeCalls)
            assertTrue("入池后应休眠", s1.asleep.value)

            // 新任务领用应复用 s1，先 clearTasks 再 wake
            events.clear()
            val r2 = host.openBridged("c-2", "r-1") { false }
            val s2 = synchronized(r2.lock) { r2.slot.ensure { null } } as FakeAgentDisplay
            assertSame("应复用回收池中的同一块屏", s1, s2)
            assertFalse(s2.asleep.value)
            val clearIdx = events.indexOf("clearTasks")
            val wakeIdx = events.indexOf("wake")
            assertTrue("领用前必须先清场再唤醒：$events", clearIdx in 0 until wakeIdx)

            // TTL 4 分钟后自动销毁
            host.onBridgeClosed("c-2", "r-1")
            joinThreadsNamed("zeta-phone-stop")
            joinThreadsNamed("zeta-vd-pool")
            shadowOf(Looper.getMainLooper()).idle()
            now += PhoneHost.POOL_TTL_MS
            shadowOf(Looper.getMainLooper()).idleFor(Duration.ofMillis(PhoneHost.POOL_TTL_MS))
            assertEquals("到达回收池 TTL 应销毁", 1, s1.closeCalls)
        } finally {
            rt.host.shutdown()
        }
    }

    @Test
    fun daemonHostedVirtualScreenOnHelperExitNeverSendsReleaseVdAndKillsPooledZombie() {
        val commands = CopyOnWriteArrayList<String>()
        val procRef = java.util.concurrent.atomic.AtomicReference<PipedDaemonProcessForTest>()
        val client =
            PrivilegedDaemonClient(
                launcher = {
                    PipedDaemonProcessForTest(
                            pid = 8100,
                            uid = PrivilegedActions.SYSTEM_UID,
                            handler = { _, op, args ->
                                commands += "$op ${args.joinToString(" ")}".trim()
                                PrivilegedDaemon.CommandResultFrame.Ok("ok")
                            },
                        )
                        .also { procRef.set(it) }
                },
            )
        val worker = HandlerThread("test-vs-exit").apply { start() }
        val reader =
            ImageReader.newInstance(1080, 2400, PixelFormat.RGBA_8888, VirtualScreen.MAX_IMAGES)
        val gpuClosed = java.util.concurrent.CountDownLatch(1)
        val screen =
            VirtualScreen(
                displayId = 31,
                width = 1080,
                height = 2400,
                reader = reader,
                worker = worker,
                handler = Handler(worker.looper),
                process = null,
                daemon = client,
                gpuDownsampler =
                    object : VirtualScreen.GpuDownsampler {
                        override fun downsample(
                            src: Bitmap,
                            srcWidth: Int,
                            srcHeight: Int,
                            dstWidth: Int,
                            dstHeight: Int,
                        ): Bitmap? = null

                        override fun close() {
                            gpuClosed.countDown()
                        }
                    },
            )
        try {
            assertTrue(client.ping())
            // 模拟回收池中的屏：onGone 已被清空为 null
            screen.onGone = null
            val pool =
                VirtualDisplayPool(
                    maxScreens = 3,
                    ttlMs = 60_000L,
                    schedule = { _, _ -> },
                    cancel = { _ -> },
                    runOffMain = { it() },
                )
            // 先挂入主守护死亡监听
            val unregister = client.addPrimaryDeathListener { screen.onHelperExit() }
            assertTrue(pool.offer(screen, activeCount = 0))
            assertEquals(1, pool.size)

            // 模拟主守护崩溃
            commands.clear()
            procRef.get()!!.crash()
            assertTrue(
                "回收池内屏遭遇主守护死亡也必须关闭 GPU 资源",
                gpuClosed.await(2, java.util.concurrent.TimeUnit.SECONDS),
            )
            assertFalse("回收池内屏遭遇主守护死亡必须置 alive=false", screen.alive)
            assertTrue(
                "onHelperExit 不得向已死守护回发 release_vd：$commands",
                commands.none { it.startsWith("release_vd") },
            )
            assertEquals(
                "僵尸屏不得被 claim() 领出",
                null,
                pool.claim(),
            )
            unregister()
        } finally {
            screen.release()
            client.shutdownAll()
        }
    }

    @Test
    fun runStepsClearsPendingScrollRootsBeforeNextStepAndOnExit() {
        val fakeBg =
            object : FakeAgentDisplay(displayId = 25) {
                override var frameCount: Long = 1L
                    private set

                override fun awaitFrameStable(
                    afterFrameCount: Long,
                    quietMs: Long,
                    initialWaitMs: Long,
                    maxWaitMs: Long,
                ): Boolean {
                    frameCount = afterFrameCount + 1L
                    return true
                }
            }
        val reusedSnapshots = AtomicInteger(0)
        val freshSnapshots = AtomicInteger(0)
        val roots =
            listOf(
                AccessibilityNodeInfo.obtain().apply {
                    className = "android.widget.Button"
                    text = "确定"
                    isClickable = true
                    isVisibleToUser = true
                    isEnabled = true
                    setBoundsInScreen(android.graphics.Rect(100, 100, 400, 200))
                },
            )
        val observer =
            object :
                FakeScreenObserver(
                    mainSize = PhoneTools.Screen(1080, 2400),
                    foregroundByDisplay = mutableMapOf(25 to "com.example.list"),
                    rootsProvider = { _, _, _ -> roots },
                    snapshotProvider = { _, _, _ ->
                        freshSnapshots.incrementAndGet()
                        snapOf(Triple("确定", 250, 150))
                    },
                ) {
                override fun snapshotFromRoots(
                    displayId: Int,
                    screen: PhoneTools.Screen,
                    maxNodes: Int,
                    roots: List<AccessibilityNodeInfo>,
                ): ScreenSnapshot {
                    reusedSnapshots.incrementAndGet()
                    return snapOf(Triple("过期按钮", 250, 150))
                }
            }
        var now = 0L
        val phone =
            testPhoneTools(
                context = app,
                observer = observer,
                createDisplay = { fakeBg },
                clock = { now },
                sleep = { ms -> now += ms },
            )
        synchronized(phone.lock) { phone.slot.ensure { null } }
        phone.onAgentDisplay = true

        // 1. [scroll, tap] 不得复用第 0 步 scroll 写入的过期控件树
        val reply =
            phone.handle(
                mcpToolCall(
                    "run_steps",
                    buildJsonObject {
                        put("observe_mode", "tree")
                        putJsonArray("steps") {
                            addJsonObject {
                                put("op", "scroll")
                                put("direction", "down")
                            }
                            addJsonObject {
                                put("op", "tap")
                                put("x", 250)
                                put("y", 150)
                                put("coordinate_space", "normalized")
                            }
                        }
                    },
                ),
            )
        assertFalse(toolTextOf(reply), toolIsError(reply))
        assertEquals("[scroll, tap] 不得复用第 0 步过期 roots", 0, reusedSnapshots.get())
        assertTrue("[scroll, tap] 末尾 observe() 必须重新采集新树", freshSnapshots.get() >= 1)
        val freshAfterTapBatch = freshSnapshots.get()
        val afterTapScreen =
            phone.handle(
                mcpToolCall(
                    "screen",
                    buildJsonObject { put("observe_mode", "tree") },
                ),
            )
        assertFalse(toolTextOf(afterTapScreen), toolIsError(afterTapScreen))
        assertEquals("[scroll, tap] 后的 screen 不得复用过期 roots", 0, reusedSnapshots.get())
        assertTrue(
            "[scroll, tap] 后的 screen 必须重新采集新树",
            freshSnapshots.get() > freshAfterTapBatch,
        )

        // 2. [scroll, tap(missing)] 失败中止后，后续 screen 也不得复用过期 roots
        val missReply =
            phone.handle(
                mcpToolCall(
                    "run_steps",
                    buildJsonObject {
                        put("observe_mode", "tree")
                        putJsonArray("steps") {
                            addJsonObject {
                                put("op", "scroll")
                                put("direction", "down")
                            }
                            addJsonObject {
                                put("op", "tap")
                                put("match", "不存在按钮")
                            }
                        }
                    },
                ),
            )
        assertTrue(toolIsError(missReply))
        val freshAfterMissBatch = freshSnapshots.get()
        val afterMissScreen =
            phone.handle(
                mcpToolCall(
                    "screen",
                    buildJsonObject { put("observe_mode", "tree") },
                ),
            )
        assertFalse(toolTextOf(afterMissScreen), toolIsError(afterMissScreen))
        assertEquals(
            "[scroll, tap(missing)] 后的 screen 不得复用过期 roots",
            0,
            reusedSnapshots.get(),
        )
        assertTrue(
            "[scroll, tap(missing)] 后的 screen 必须重新采集新树",
            freshSnapshots.get() > freshAfterMissBatch,
        )

        // 3. [scroll, release_gui] 提前返回后，后续 screen 也不得复用过期 roots
        val relReply =
            phone.handle(
                mcpToolCall(
                    "run_steps",
                    buildJsonObject {
                        put("observe_mode", "tree")
                        putJsonArray("steps") {
                            addJsonObject {
                                put("op", "scroll")
                                put("direction", "down")
                            }
                            addJsonObject {
                                put("op", "release_gui")
                            }
                        }
                    },
                ),
            )
        assertFalse(toolTextOf(relReply), toolIsError(relReply))
        val freshAfterRelBatch = freshSnapshots.get()
        val afterRelScreen =
            phone.handle(
                mcpToolCall(
                    "screen",
                    buildJsonObject {
                        put("display", "background")
                        put("observe_mode", "tree")
                    },
                ),
            )
        assertFalse(toolTextOf(afterRelScreen), toolIsError(afterRelScreen))
        assertEquals(
            "[scroll, release_gui] 后的 screen 不得复用过期 roots",
            0,
            reusedSnapshots.get(),
        )
        assertTrue(
            "[scroll, release_gui] 后的 screen 必须重新采集新树",
            freshSnapshots.get() > freshAfterRelBatch,
        )
    }

    @Test
    fun vdHelperAttributionPackageMatchesUid() {
        assertEquals(
            "android",
            VdHelper.attributionPackageForUid(android.os.Process.SYSTEM_UID),
        )
        assertEquals(
            "root",
            VdHelper.attributionPackageForUid(android.os.Process.ROOT_UID),
        )
    }

    @Test
    fun virtualScreenCreateWithSurfaceTokensReissuesTokenOnFallbackAndCleansUp() {
        // 1. 守护路径成功：只注册一次，finally 注销，不走回落
        val seq = AtomicInteger(0)
        val registered = CopyOnWriteArrayList<String>()
        val unregistered = CopyOnWriteArrayList<String>()
        val res1 =
            VirtualScreen.createWithSurfaceTokens(
                hasDaemon = true,
                register = { "tok-${seq.incrementAndGet()}".also { registered += it } },
                unregister = { unregistered += it },
                tryDaemon = { "daemon:$it" },
                tryFallback = { error("不应回落：$it") },
            )
        assertEquals("daemon:tok-1", res1)
        assertEquals(listOf("tok-1"), registered.toList())
        assertEquals(listOf("tok-1"), unregistered.toList())

        // 2. 守护失败回落：先注销旧 token，再申请全新 fallbackToken，最后统一注销
        registered.clear()
        unregistered.clear()
        val events = CopyOnWriteArrayList<String>()
        val res2 =
            VirtualScreen.createWithSurfaceTokens(
                hasDaemon = true,
                register = {
                    val t = "tok-${seq.incrementAndGet()}"
                    registered += t
                    events += "reg:$t"
                    t
                },
                unregister = {
                    unregistered += it
                    events += "unreg:$it"
                },
                tryDaemon = {
                    events += "daemon:$it"
                    null
                },
                tryFallback = {
                    events += "fallback:$it"
                    "fb:$it"
                },
            )
        assertEquals("fb:tok-3", res2)
        assertEquals(listOf("tok-2", "tok-3"), registered.toList())
        assertEquals(listOf("tok-2", "tok-3"), unregistered.toList())
        assertEquals(
            listOf(
                "reg:tok-2",
                "daemon:tok-2",
                "unreg:tok-2",
                "reg:tok-3",
                "fallback:tok-3",
                "unreg:tok-3",
            ),
            events.toList(),
        )

        // 3. 守护抛异常：不回落，finally 仍注销 token
        registered.clear()
        unregistered.clear()
        val thrown1 = runCatching {
            VirtualScreen.createWithSurfaceTokens<String>(
                hasDaemon = true,
                register = { "tok-${seq.incrementAndGet()}".also { registered += it } },
                unregister = { unregistered += it },
                tryDaemon = { throw IllegalStateException("boom") },
                tryFallback = { error("不应回落") },
            )
        }
            .exceptionOrNull()
        assertTrue(thrown1 is IllegalStateException)
        assertEquals(listOf("tok-4"), registered.toList())
        assertEquals(listOf("tok-4"), unregistered.toList())

        // 4. 无守护：只注册一次并清理
        registered.clear()
        unregistered.clear()
        val res4 =
            VirtualScreen.createWithSurfaceTokens(
                hasDaemon = false,
                register = { "tok-${seq.incrementAndGet()}".also { registered += it } },
                unregister = { unregistered += it },
                tryDaemon = { error("无守护不应调 tryDaemon") },
                tryFallback = { "fb:$it" },
            )
        assertEquals("fb:tok-5", res4)
        assertEquals(listOf("tok-5"), registered.toList())
        assertEquals(listOf("tok-5"), unregistered.toList())
    }

    @Test
    fun daemonHostedVirtualScreenNormalOnHelperExitCallsOnGoneWithoutReleaseVd() {
        val commands = CopyOnWriteArrayList<String>()
        val client =
            PrivilegedDaemonClient(
                launcher = {
                    PipedDaemonProcessForTest(
                        pid = 8200,
                        uid = PrivilegedActions.SYSTEM_UID,
                        handler = { _, op, args ->
                            commands += "$op ${args.joinToString(" ")}".trim()
                            PrivilegedDaemon.CommandResultFrame.Ok("ok")
                        },
                    )
                },
            )
        val worker = HandlerThread("test-vs-normal-exit").apply { start() }
        val reader =
            ImageReader.newInstance(1080, 2400, PixelFormat.RGBA_8888, VirtualScreen.MAX_IMAGES)
        val screen =
            VirtualScreen(
                displayId = 32,
                width = 1080,
                height = 2400,
                reader = reader,
                worker = worker,
                handler = Handler(worker.looper),
                process = null,
                daemon = client,
            )
        try {
            assertTrue(client.ping())
            commands.clear()
            val goneCount = AtomicInteger(0)
            screen.onGone = { goneCount.incrementAndGet() }
            screen.onHelperExit()
            assertFalse(screen.alive)
            assertEquals(1, goneCount.get())
            assertTrue(
                "onHelperExit 不得发 release_vd：$commands",
                commands.none { it.startsWith("release_vd") },
            )
        } finally {
            screen.release()
            client.shutdownAll()
        }
    }

    private class PipedDaemonProcessForTest(
        val pid: Int,
        val uid: Int,
        handler: PrivilegedDaemon.CommandHandler,
    ) : ManagedDaemonProcess {
        private val c2sIn = java.io.PipedInputStream(64 * 1024)
        private val c2sOut = java.io.PipedOutputStream(c2sIn)
        private val s2cIn = java.io.PipedInputStream(64 * 1024)
        private val s2cOut = java.io.PipedOutputStream(s2cIn)
        private val alive = java.util.concurrent.atomic.AtomicBoolean(true)
        private val exited = java.util.concurrent.CountDownLatch(1)
        private val serverThread =
            Thread(
                    {
                        try {
                            PrivilegedDaemon.Server(
                                    input = c2sIn,
                                    output = s2cOut,
                                    handler = handler,
                                    pid = pid,
                                    uid = uid,
                                )
                                .run()
                        } catch (_: Throwable) {} finally {
                            runCatching { s2cOut.close() }
                            runCatching { c2sIn.close() }
                            alive.set(false)
                            exited.countDown()
                        }
                    },
                    "test-pipeline-daemon-$pid",
                )
                .apply {
                    isDaemon = true
                    start()
                }

        override val inputStream: InputStream
            get() = s2cIn

        override val outputStream: OutputStream = c2sOut

        override val isAlive: Boolean
            get() = alive.get()

        override fun exitsWithin(timeoutMs: Long): Boolean =
            exited.await(timeoutMs, java.util.concurrent.TimeUnit.MILLISECONDS)

        fun crash() {
            runCatching { s2cOut.close() }
            runCatching { c2sIn.close() }
            serverThread.interrupt()
        }

        override fun forceKill() {
            runCatching { c2sOut.close() }
            runCatching { c2sIn.close() }
            runCatching { s2cOut.close() }
            runCatching { s2cIn.close() }
            serverThread.interrupt()
            exited.await(1_000L, java.util.concurrent.TimeUnit.MILLISECONDS)
        }
    }
}
