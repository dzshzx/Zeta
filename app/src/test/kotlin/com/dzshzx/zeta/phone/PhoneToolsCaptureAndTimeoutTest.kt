package com.dzshzx.zeta.phone

import android.view.accessibility.AccessibilityNodeInfo
import com.dzshzx.zeta.core.bool
import com.dzshzx.zeta.core.obj
import com.dzshzx.zeta.core.str
import java.io.PipedInputStream
import java.io.PipedOutputStream
import java.util.Base64
import java.util.concurrent.CopyOnWriteArrayList
import java.util.concurrent.atomic.AtomicInteger
import java.util.concurrent.atomic.AtomicReference
import kotlin.concurrent.thread
import kotlinx.serialization.json.JsonArray
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.put
import org.junit.Assert.assertArrayEquals
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNotNull
import org.junit.Assert.assertNull
import org.junit.Assert.assertSame
import org.junit.Assert.assertTrue
import org.junit.Test

class PhoneToolsCaptureAndTimeoutTest {
    private class PipedPair : ManagedDaemonProcess {
        val clientToServerIn = PipedInputStream(64 * 1024)
        val clientToServerOut = PipedOutputStream(clientToServerIn)
        val serverToClientIn = PipedInputStream(64 * 1024)
        val serverToClientOut = PipedOutputStream(serverToClientIn)
        @Volatile override var isAlive: Boolean = true

        override val inputStream = serverToClientIn
        override val outputStream = clientToServerOut

        override fun exitsWithin(timeoutMs: Long): Boolean = !isAlive

        override fun forceKill() {
            isAlive = false
            for (c in
                listOf(clientToServerOut, serverToClientOut, clientToServerIn, serverToClientIn)) {
                try {
                    c.close()
                } catch (_: Throwable) {}
            }
        }
    }

    @Test
    fun daemonClientCaptureDisplayZeroCopyParsesGridAndMapsErrors() {
        val wireCommands = CopyOnWriteArrayList<String>()
        val mode = AtomicReference("ok")
        val rawJpegB64 = "/9j/ZERO_COPY_WIRE_SENTINEL=="
        val grid = ByteArray(VisionLuma.GRID_BYTES) { i -> (i * 2).toByte() }
        val pipe = PipedPair()
        val server =
            PrivilegedDaemon.Server(
                input = pipe.clientToServerIn,
                output = pipe.serverToClientOut,
                handler = { lane, op, args ->
                    wireCommands += "$lane $op ${args.joinToString(" ")}"
                    when (mode.get()) {
                        "ok" ->
                            PrivilegedDaemon.CommandResultFrame.Ok(
                                formatCaptureDisplayPayload(
                                    CaptureDisplayResult(
                                        width = 540,
                                        height = 1200,
                                        lumaGrid = grid,
                                        jpegBase64 = rawJpegB64,
                                    ),
                                ),
                            )
                        "secure" ->
                            PrivilegedDaemon.CommandResultFrame.Err(
                                PrivilegedActions.ERR_SECURE,
                                "secure layer",
                            )
                        "perm" ->
                            PrivilegedDaemon.CommandResultFrame.Err(
                                PrivilegedActions.ERR_PERM,
                                "denied",
                            )
                        "bad_payload" -> PrivilegedDaemon.CommandResultFrame.Ok("corrupt payload")
                        else ->
                            PrivilegedDaemon.CommandResultFrame.Err(
                                PrivilegedActions.ERR_RUNTIME,
                                "boom",
                            )
                    }
                },
                pid = 4321,
                uid = PrivilegedActions.SYSTEM_UID,
            )
        val serverThread =
            thread(name = "test-capture-daemon", isDaemon = true) {
                try {
                    server.run()
                } finally {
                    pipe.isAlive = false
                }
            }
        val client = PrivilegedDaemonClient(launcher = { pipe })
        try {
            val ok =
                client.captureDisplay(
                    displayId = 0,
                    maxEdge = 1056,
                    quality = 68,
                    rejectSecure = true,
                    computeGrid = true,
                )
            assertTrue("expected Success, got $ok", ok is CaptureDisplayOutcome.Success)
            val frame = (ok as CaptureDisplayOutcome.Success).result
            assertEquals(540, frame.width)
            assertEquals(1200, frame.height)
            assertEquals(rawJpegB64, frame.jpegBase64)
            assertArrayEquals(grid, frame.lumaGrid)
            assertEquals(listOf("R capture_display 0 1056 68 1 1"), wireCommands)

            mode.set("secure")
            assertSame(
                CaptureDisplayOutcome.Secure,
                client.captureDisplay(0, 1056, 80, rejectSecure = true, computeGrid = false),
            )
            assertEquals("R capture_display 0 1056 80 1 0", wireCommands.last())

            mode.set("perm")
            assertSame(
                CaptureDisplayOutcome.PermDenied,
                client.captureDisplay(0, 1056, 80, rejectSecure = true, computeGrid = false),
            )

            mode.set("bad_payload")
            assertSame(
                CaptureDisplayOutcome.Unavailable,
                client.captureDisplay(0, 1056, 80, rejectSecure = false, computeGrid = false),
            )
            assertEquals("R capture_display 0 1056 80 0 0", wireCommands.last())

            mode.set("runtime")
            assertSame(
                CaptureDisplayOutcome.Unavailable,
                client.captureDisplay(0, 1056, 80, rejectSecure = true, computeGrid = false),
            )
        } finally {
            client.shutdownAll()
            pipe.forceKill()
            serverThread.join(1_000)
        }
    }

    @Test
    fun mainScreenCaptureZeroCopiesJpegAndLumaGridWithoutReencoding() {
        val rawJpegB64 = Base64.getEncoder().encodeToString("NOT_A_REAL_JPEG_BYTES".toByteArray())
        val expectedGrid = ByteArray(VisionLuma.GRID_BYTES) { i -> ((i + 17) % 256).toByte() }
        val events = CopyOnWriteArrayList<String>()
        val rpc =
            FakePrivilegedRpc(
                wmsCaptureExcludeActive = false,
                captureDisplayHandler = { displayId, maxEdge, quality, rejectSecure, computeGrid ->
                    events += "shot:$displayId:$maxEdge:$quality:$rejectSecure:$computeGrid"
                    CaptureDisplayOutcome.Success(
                        CaptureDisplayResult(
                            width = 480,
                            height = 1056,
                            lumaGrid = expectedGrid,
                            jpegBase64 = rawJpegB64,
                        ),
                    )
                },
            )
        val phone =
            testPhoneTools(
                observer =
                    FakeScreenObserver(foregroundByDisplay = mutableMapOf(0 to "com.test.app")),
                privileged = rpc,
                hideOverlaysForCapture = { displayId, block ->
                    events += "hide_enter:$displayId"
                    try {
                        block()
                    } finally {
                        events += "hide_exit:$displayId"
                    }
                },
            )

        val reply =
            phone.handle(
                mcpToolCall(
                    "screen",
                    buildJsonObject {
                        put("display", "main")
                        put("observe_mode", "fast_vision")
                    },
                ),
            )
        assertFalse(toolIsError(reply))
        val content = toolResult(reply)["content"] as JsonArray
        assertEquals(2, content.size)
        val image = content[1] as JsonObject
        assertEquals("image/jpeg", image.str("mimeType"))
        assertEquals(rawJpegB64, image.str("data"))
        assertArrayEquals(expectedGrid, phone.lastVisionGrid)
        assertEquals(
            PhoneTools.ImageBounds(
                imgWidth = 480,
                imgHeight = 1056,
                screenWidth = 1080,
                screenHeight = 2400,
            ),
            phone.lastImageBounds,
        )
        assertEquals(
            listOf("hide_enter:0", "shot:0:1056:68:false:true", "hide_exit:0"),
            events,
        )
    }

    @Test
    fun mainScreenCaptureSkipsOverlayHideWhenWmsExcludeActive() {
        val hideCalls = AtomicInteger(0)
        val rpc =
            FakePrivilegedRpc(
                wmsCaptureExcludeActive = true,
                captureDisplayHandler = { _, _, _, _, _ ->
                    CaptureDisplayOutcome.Success(
                        CaptureDisplayResult(
                            width = 480,
                            height = 1056,
                            lumaGrid = null,
                            jpegBase64 = "ZERO_FLICKER_JPEG",
                        ),
                    )
                },
            )
        val phone =
            testPhoneTools(
                observer = FakeScreenObserver(),
                privileged = rpc,
                hideOverlaysForCapture = { _, block ->
                    hideCalls.incrementAndGet()
                    block()
                },
            )

        val reply =
            phone.handle(
                mcpToolCall(
                    "screen",
                    buildJsonObject {
                        put("display", "main")
                        put("screenshot", true)
                    },
                ),
            )
        assertFalse(toolIsError(reply))
        assertEquals("WMS 排除生效时应跳过 2-VSYNC 隐身钩子", 0, hideCalls.get())
        assertEquals(listOf("capture_display:0:1056:80:false:false"), rpc.captureDisplayCalls)
        val content = toolResult(reply)["content"] as JsonArray
        assertEquals("ZERO_FLICKER_JPEG", (content[1] as JsonObject).str("data"))
    }

    @Test
    fun mainScreenCaptureRequestsSecureLayersAllowedDirectly() {
        val rpc =
            FakePrivilegedRpc(
                captureDisplayHandler = { _, _, _, rejectSecure, _ ->
                    assertFalse("主屏截屏应传 rejectSecure=false 以直截安全页", rejectSecure)
                    CaptureDisplayOutcome.Success(
                        CaptureDisplayResult(
                            width = 480,
                            height = 1056,
                            lumaGrid = null,
                            jpegBase64 = "SECURE_DIRECT_JPEG",
                        ),
                    )
                },
            )
        val observer = FakeScreenObserver()
        val phone = testPhoneTools(observer = observer, privileged = rpc)

        val reply =
            phone.handle(
                mcpToolCall(
                    "screen",
                    buildJsonObject {
                        put("display", "main")
                        put("screenshot", true)
                    },
                ),
            )
        assertFalse(toolIsError(reply))
        val content = toolResult(reply)["content"] as JsonArray
        assertEquals("安全页应直接返回有效图像", 2, content.size)
        assertEquals("SECURE_DIRECT_JPEG", (content[1] as JsonObject).str("data"))
    }

    @Test
    fun mainScreenCapturePermDeniedDegradesOncePerSession() {
        val hideCalls = AtomicInteger(0)
        val rpc =
            FakePrivilegedRpc(
                wmsCaptureExcludeActive = false,
                captureDisplayHandler = { _, _, _, _, _ -> CaptureDisplayOutcome.PermDenied },
            )
        val phone =
            testPhoneTools(
                observer = FakeScreenObserver(),
                privileged = rpc,
                hideOverlaysForCapture = { _, block ->
                    hideCalls.incrementAndGet()
                    block()
                },
            )

        val first =
            phone.handle(
                mcpToolCall(
                    "screen",
                    buildJsonObject {
                        put("display", "main")
                        put("screenshot", true)
                    },
                ),
            )
        assertTrue("无障碍未开时回落应给出提示", "无障碍服务没有开启，截不了图" in toolTextOf(first))
        assertTrue(phone.isRpcPermDenied(PhoneTools.OP_CAPTURE_DISPLAY))
        assertEquals(1, rpc.captureDisplayCalls.size)
        assertEquals(1, hideCalls.get())

        val second =
            phone.handle(
                mcpToolCall(
                    "screen",
                    buildJsonObject {
                        put("display", "main")
                        put("screenshot", true)
                    },
                ),
            )
        assertTrue("无障碍未开时回落应给出提示", "无障碍服务没有开启，截不了图" in toolTextOf(second))
        assertEquals("单会话 ERR_PERM 后不得重复调 capture_display", 1, rpc.captureDisplayCalls.size)
        assertEquals("单会话 ERR_PERM 后不得重复调浮层隐身", 1, hideCalls.get())
    }

    @Test
    fun snapshotTimedOutSkipsBlankRetryClearsOldNodesAndForcesAutoFallback() {
        val slept = CopyOnWriteArrayList<Long>()
        val rpc =
            FakePrivilegedRpc(
                captureDisplayHandler = { _, _, _, _, _ ->
                    CaptureDisplayOutcome.Success(
                        CaptureDisplayResult(
                            width = 540,
                            height = 1200,
                            lumaGrid = null,
                            jpegBase64 = "FALLBACK_VISION_JPEG",
                        ),
                    )
                },
            )
        val liveNode = AccessibilityNodeInfo()
        var currentResult: SnapshotResult =
            SnapshotResult.Ready(
                ScreenSnapshot(
                    found = listOf(PhoneTools.Seen(liveNode, 100, 200, label = "旧按钮")),
                    lines = listOf("[0] 按钮 \"旧按钮\" 可点"),
                    topApp = "com.example.prev",
                ),
            )
        val observer =
            FakeScreenObserver(
                snapshotResultProvider = { _, _, _ -> currentResult },
            )
        val phone =
            testPhoneTools(
                observer = observer,
                privileged = rpc,
                sleep = { slept += it },
            )

        // 1. Ready 状态必须保留活体 Seen.node（Blocker-5）
        phone.handle(mcpToolCall("screen", buildJsonObject { put("display", "main") }))
        assertSame(liveNode, phone.latest.single().node)
        phone.onReply("reply-1")
        assertNotNull(phone.listed(0))

        // 2. TimedOut 在 AUTO 模式下：跳过空壳重试、清旧编号、强制触发视觉 capture() 与 _meta.auto_fallback=true
        currentResult = SnapshotResult.TimedOut(imeShown = true, topPkg = "com.example.anr")
        val callsBefore = observer.snapshotCalls
        val timedOutReply =
            phone.handle(mcpToolCall("screen", buildJsonObject { put("display", "main") }))
        assertFalse(toolIsError(timedOutReply))
        assertEquals("TimedOut 必须跳过空壳重试仅读 1 次", callsBefore + 1, observer.snapshotCalls)
        assertTrue("TimedOut 不得 sleep 等空壳重试", slept.isEmpty())
        assertTrue("旧节点编号应被清空", phone.latest.isEmpty())
        phone.onReply("reply-2")
        assertNull("切回复后旧编号应为 null", phone.listed(0))

        val autoResult = toolResult(timedOutReply)
        val autoContent = autoResult["content"] as JsonArray
        assertEquals("AUTO + TimedOut 必须自动附上视觉截图", 2, autoContent.size)
        assertEquals("FALLBACK_VISION_JPEG", (autoContent[1] as JsonObject).str("data"))
        assertEquals(true, autoResult.obj("_meta")?.bool("auto_fallback"))
        val autoText = toolTextOf(timedOutReply)
        assertTrue("应包含超时前台包名：$autoText", "com.example.anr" in autoText)
        assertTrue("应包含输入法状态：$autoText", "输入法键盘开着" in autoText)
        assertTrue("应包含 auto_fallback 说明：$autoText", "auto_fallback" in autoText)

        // 3. 即使 allowAutoScreenshotFallback=false，observe(AUTO) 遇到 TimedOut 仍强制触发视觉降级
        val forced =
            phone.observe(
                screenshot = false,
                maxNodes = 80,
                allowAutoScreenshotFallback = false,
                observeMode = ObserveMode.AUTO,
            )
        assertEquals(true, forced.obj("_meta")?.bool("auto_fallback"))
        assertEquals(2, (forced["content"] as JsonArray).size)

        // 4. observe_mode=tree 遇 TimedOut 仍绝不附图
        val capturesBeforeTree = rpc.captureDisplayCalls.size
        val treeReply =
            phone.handle(
                mcpToolCall(
                    "screen",
                    buildJsonObject {
                        put("display", "main")
                        put("observe_mode", "tree")
                    },
                ),
            )
        assertEquals(1, (toolResult(treeReply)["content"] as JsonArray).size)
        assertNull(toolResult(treeReply).obj("_meta"))
        assertEquals(capturesBeforeTree, rpc.captureDisplayCalls.size)

        // 5. observe_mode=hybrid 遇 TimedOut 照常附图且不标 auto_fallback
        val hybridReply =
            phone.handle(
                mcpToolCall(
                    "screen",
                    buildJsonObject {
                        put("display", "main")
                        put("observe_mode", "hybrid")
                    },
                ),
            )
        assertEquals(2, (toolResult(hybridReply)["content"] as JsonArray).size)
        assertNull(toolResult(hybridReply).obj("_meta"))

        // 6. 锁屏期间 TimedOut 同样照常附自动截图（不再拦截锁屏截屏）
        observer.mainLocked = true
        val lockedReply =
            phone.handle(mcpToolCall("screen", buildJsonObject { put("display", "main") }))
        assertEquals(
            "锁屏期间 TimedOut 应照常附自动截图",
            2,
            (toolResult(lockedReply)["content"] as JsonArray).size,
        )
        assertEquals(true, toolResult(lockedReply).obj("_meta")?.bool("auto_fallback"))
        observer.mainLocked = false

        // 7. ServiceOff 在 AUTO 模式下仍绝不触发 auto_fallback 截图
        val capturesBeforeOff = rpc.captureDisplayCalls.size
        currentResult = SnapshotResult.ServiceOff
        val offReply =
            phone.handle(mcpToolCall("screen", buildJsonObject { put("display", "main") }))
        val offResult = toolResult(offReply)
        assertEquals("ServiceOff 仍不得触发 auto_fallback", 1, (offResult["content"] as JsonArray).size)
        assertNull(offResult.obj("_meta"))
        assertEquals(capturesBeforeOff, rpc.captureDisplayCalls.size)
    }

    @Test
    fun transitionBlankRetryBudgetConvergesTo450ms() {
        val slept = CopyOnWriteArrayList<Long>()
        val blank = ScreenSnapshot(emptyList(), emptyList(), topApp = "com.example.blank")
        val observer =
            FakeScreenObserver(
                snapshotResultProvider = { _, _, _ -> SnapshotResult.Ready(blank) },
            )
        val phone = testPhoneTools(observer = observer, sleep = { slept += it })

        phone.observe(
            screenshot = false,
            maxNodes = 80,
            allowAutoScreenshotFallback = false,
            observeMode = ObserveMode.TREE,
            retryBlankTransition = true,
        )
        assertEquals(450L, slept.sum())
    }
}
