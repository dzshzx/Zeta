package com.dzshzx.zeta.phone

import com.dzshzx.zeta.core.CommandResult
import com.dzshzx.zeta.core.bool
import com.dzshzx.zeta.core.int
import com.dzshzx.zeta.core.obj
import com.dzshzx.zeta.core.str
import java.util.concurrent.CountDownLatch
import java.util.concurrent.TimeUnit
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.put
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNotNull
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test

class CanvasRouterTest {
    private val settingsApp =
        InstalledApps.Launcher(
            label = "设置",
            packageName = "com.android.settings",
            activity = ".Settings",
        )

    private fun snapOf(vararg items: Triple<String, Int, Int>): ScreenSnapshot =
        ScreenSnapshot(
            found = items.map { (label, x, y) -> PhoneTools.Seen(null, x, y, label) },
            lines =
                items.mapIndexed { i, (label, x, y) ->
                    "[$i] Button \"$label\" ($x,$y) 可点"
                },
            topApp = "com.android.settings",
        )

    @Test
    fun pureRouterMatrixHandlesAutoBackgroundMainAndDisconnectedStates() {
        val awakeScreen = FakeAgentDisplay(displayId = 9, asleep = false)
        val asleepScreen = FakeAgentDisplay(displayId = 9, asleep = true)

        // 1. Unbound + auto：有唤醒态后台屏则附着，休眠或无后台屏则读主屏
        val unboundAutoLive =
            CanvasRouter.routeScreen(CanvasState.Unbound, DisplayRequest.AUTO, true, awakeScreen)
        assertTrue(unboundAutoLive is CanvasRoute.UseBackground)
        assertEquals(9, (unboundAutoLive as CanvasRoute.UseBackground).displayId)
        assertTrue(unboundAutoLive.switchedCanvas)

        val unboundAutoAsleep =
            CanvasRouter.routeScreen(CanvasState.Unbound, DisplayRequest.AUTO, true, asleepScreen)
        assertTrue(unboundAutoAsleep is CanvasRoute.UseMain)

        // 2. Background(9) + auto：屏活着留后台；屏死了立即 Unavailable，绝不回落主屏
        val bgState = CanvasState.Background(displayId = 9, generation = 1L)
        assertTrue(
            CanvasRouter.routeScreen(bgState, DisplayRequest.AUTO, false, awakeScreen)
                is CanvasRoute.UseBackground,
        )
        awakeScreen.crash()
        val bgDead = CanvasRouter.routeScreen(bgState, DisplayRequest.AUTO, false, awakeScreen)
        assertTrue("失联后台屏绝不能回落主屏", bgDead is CanvasRoute.Unavailable)
        assertEquals(9, (bgDead as CanvasRoute.Unavailable).lostDisplayId)

        // 3. BackgroundDisconnected：auto 与 background 均拒绝，仅显式 main 允许切换
        val tomb =
            CanvasState.BackgroundDisconnected(
                lostDisplayId = 9,
                lostGeneration = 1L,
                reason = DisconnectReason.HELPER_EXITED,
            )
        assertTrue(
            CanvasRouter.routeScreen(tomb, DisplayRequest.AUTO, true, null)
                is CanvasRoute.Unavailable,
        )
        assertTrue(
            CanvasRouter.routeScreen(tomb, DisplayRequest.BACKGROUND, true, null)
                is CanvasRoute.Unavailable,
        )
        val tombMain = CanvasRouter.routeScreen(tomb, DisplayRequest.MAIN, true, null)
        assertTrue(tombMain is CanvasRoute.UseMain)
        assertTrue((tombMain as CanvasRoute.UseMain).explicit)
        assertTrue(tombMain.switchedCanvas)

        // 4. 显式主屏 Main(explicit=true) + auto 停留在主屏，不擅自切回后台屏
        val freshBg = FakeAgentDisplay(displayId = 12, asleep = false)
        val explicitMain =
            CanvasRouter.routeScreen(
                CanvasState.Main(explicit = true),
                DisplayRequest.AUTO,
                true,
                freshBg,
            )
        assertTrue(explicitMain is CanvasRoute.UseMain)

        // 5. 非显式主屏 Main(explicit=false) + 显式传 display=auto 可智能切至存活后台屏
        val implicitMainAuto =
            CanvasRouter.routeScreen(
                CanvasState.Main(explicit = false),
                DisplayRequest.AUTO,
                explicitDisplayArg = true,
                aliveScreen = freshBg,
            )
        assertTrue(implicitMainAuto is CanvasRoute.UseBackground)
        assertEquals(12, (implicitMainAuto as CanvasRoute.UseBackground).displayId)
    }

    @Test
    fun displayRequestParsesAutoBackgroundMainAndRejectsInvalid() {
        assertEquals(DisplayRequest.AUTO, DisplayRequest.parse(null).value)
        assertEquals(DisplayRequest.AUTO, DisplayRequest.parse("").value)
        assertEquals(DisplayRequest.AUTO, DisplayRequest.parse("AUTO").value)
        assertEquals(DisplayRequest.BACKGROUND, DisplayRequest.parse("background").value)
        assertEquals(DisplayRequest.MAIN, DisplayRequest.parse(" main ").value)
        assertNull(DisplayRequest.parse("secondary").value)
        assertNotNull(DisplayRequest.parse("secondary").problem)
    }

    @Test
    fun disconnectImmediatelyInvalidatesStaleObservationsAndReturnsDisplayUnavailable() {
        val display = FakeAgentDisplay(displayId = 7)
        val shell = RecordingShell()
        val observer =
            FakeScreenObserver(
                apps = listOf(settingsApp),
                snapshotProvider = { _, _, _ -> snapOf(Triple("提交订单", 300, 500)) },
            )
        val phone =
            testPhoneTools(
                shell = shell,
                observer = observer,
                createDisplay = { display },
            )
        val openReply = phone.handle(mcpToolCall("open_app", buildJsonObject { put("app", "设置") }))
        assertFalse(toolTextOf(openReply), toolIsError(openReply))
        phone.onReply("reply-1")
        assertNotNull("断连前控件 0 存在", phone.listed(0))
        val epochBefore = phone.observationEpoch.get()

        // 模拟后台虚拟屏突然断连
        display.crash()

        // 立刻进入墓碑态且旧观察清空，observationEpoch 递增，onReply 绝不复活旧控件
        assertTrue(phone.canvasState.get() is CanvasState.BackgroundDisconnected)
        assertEquals(
            DisconnectReason.HELPER_EXITED,
            (phone.canvasState.get() as CanvasState.BackgroundDisconnected).reason,
        )
        assertTrue(phone.observationEpoch.get() > epochBefore)
        assertNull("断连后旧控件必须立即作废", phone.listed(0))
        phone.onReply("reply-2")
        assertNull("新回复绝不能复活断连前的旧控件", phone.listed(0))

        val followUps =
            listOf(
                mcpToolCall("screen"),
                mcpToolCall("screen", buildJsonObject { put("display", "auto") }),
                mcpToolCall("screen", buildJsonObject { put("display", "background") }),
                mcpToolCall(
                    "tap",
                    buildJsonObject {
                        put("x", 300)
                        put("y", 500)
                        put("coordinate_space", "screen")
                    },
                ),
                mcpToolCall("tap", buildJsonObject { put("node", 0) }),
                mcpToolCall(
                    "long_press",
                    buildJsonObject {
                        put("x", 300)
                        put("y", 500)
                        put("coordinate_space", "screen")
                    },
                ),
                mcpToolCall(
                    "swipe",
                    buildJsonObject {
                        put("x1", 100)
                        put("y1", 600)
                        put("x2", 100)
                        put("y2", 200)
                        put("coordinate_space", "screen")
                    },
                ),
                mcpToolCall("scroll", buildJsonObject { put("direction", "down") }),
                mcpToolCall("type_text", buildJsonObject { put("text", "hello") }),
                mcpToolCall("press_key", buildJsonObject { put("key", "back") }),
                mcpToolCall("wait", buildJsonObject { put("duration_ms", 200) }),
                mcpToolCall("show_to_user"),
                mcpToolCall("screen_record", buildJsonObject { put("action", "start") }),
            )
        for (req in followUps) {
            shell.commands.clear()
            val reply = phone.handle(req)
            val result = toolResult(reply)
            val text = toolTextOf(reply)
            assertTrue("断连后应报错：$text", toolIsError(reply))
            assertTrue("文案应含 DISPLAY_UNAVAILABLE：$text", "DISPLAY_UNAVAILABLE" in text)
            assertEquals(
                "应返回结构化 error_code",
                CanvasRouter.ERROR_CODE_DISPLAY_UNAVAILABLE,
                result.obj("_meta")?.str("error_code"),
            )
            assertEquals(true, result.obj("_meta")?.bool("stale_observations_cleared"))
            assertEquals(7, result.obj("_meta")?.int("lost_display_id"))
            assertTrue(
                "绝不能向主屏发出任何输入或启动命令：${shell.commands}",
                shell.commands.none { it.startsWith("input ") || it.startsWith("am ") },
            )
        }
    }

    @Test
    fun midActionDisconnectFailsClosedWithoutSendingInputToMainDisplay() {
        val display = FakeAgentDisplay(displayId = 11)
        val shell = RecordingShell()
        var crashOnRoots = false
        val observer =
            FakeScreenObserver(
                apps = listOf(settingsApp),
                snapshotProvider = { _, _, _ -> snapOf(Triple("下一步", 200, 400)) },
                rootsProvider = { _, _, _ ->
                    if (crashOnRoots) display.crash()
                    emptyList()
                },
            )
        val phone =
            testPhoneTools(
                shell = shell,
                observer = observer,
                createDisplay = { display },
            )
        phone.handle(mcpToolCall("open_app", buildJsonObject { put("app", "设置") }))
        shell.commands.clear()

        // 模拟动作执行途中（查 roots 后、发 input 前）虚拟屏突然断连
        crashOnRoots = true
        val typeReply =
            phone.handle(
                mcpToolCall(
                    "type_text",
                    buildJsonObject { put("text", "secret") },
                ),
            )
        assertTrue(toolIsError(typeReply))
        assertEquals(
            CanvasRouter.ERROR_CODE_DISPLAY_UNAVAILABLE,
            toolResult(typeReply).obj("_meta")?.str("error_code"),
        )
        assertTrue(
            "途中失联绝不能把命令发往 display 0 或 -1：${shell.commands}",
            shell.commands.none { it.startsWith("input ") },
        )
    }

    @Test
    fun openAppAutoAfterDisconnectFailsClosedInsteadOfFallingBackToMain() {
        val display = FakeAgentDisplay(displayId = 7)
        var failNextCreate = false
        val shell = RecordingShell { CommandResult(0, "", "") }
        val observer = FakeScreenObserver(apps = listOf(settingsApp))
        val phone =
            testPhoneTools(
                settings = testSettings(mapOf("phoneDisplay" to 0)),
                shell = shell,
                observer = observer,
                createDisplay = {
                    if (failNextCreate) throw IllegalStateException("辅助进程无响应")
                    display
                },
            )
        phone.handle(mcpToolCall("open_app", buildJsonObject { put("app", "设置") }))
        display.crash()
        failNextCreate = true
        shell.commands.clear()

        val retryReply =
            phone.handle(
                mcpToolCall(
                    "open_app",
                    buildJsonObject {
                        put("app", "设置")
                        put("display", "auto")
                    },
                ),
            )
        assertTrue("断连后重建失败必须 fail-closed", toolIsError(retryReply))
        assertEquals(
            CanvasRouter.ERROR_CODE_DISPLAY_UNAVAILABLE,
            toolResult(retryReply).obj("_meta")?.str("error_code"),
        )
        assertTrue(
            "断连后重建失败绝不能静默在主屏启动应用：${shell.commands}",
            shell.commands.none { it.startsWith("am start") },
        )
    }

    @Test
    fun screenDisplayAutoFromMainCanAttachToLiveBackgroundAndExplicitMainRecovers() {
        val display = FakeAgentDisplay(displayId = 15)
        val shell = RecordingShell()
        val observer =
            FakeScreenObserver(
                apps = listOf(settingsApp),
                snapshotProvider = { id, _, _ ->
                    if (id == 15) snapOf(Triple("后台按钮", 100, 200))
                    else snapOf(Triple("主屏按钮", 500, 600))
                },
            )
        val phone =
            testPhoneTools(
                shell = shell,
                observer = observer,
                createDisplay = { display },
            )
        phone.handle(mcpToolCall("open_app", buildJsonObject { put("app", "设置") }))
        // 切回非显式主屏（例如 release_gui(close_background=false) 未关屏，或显式切主屏后）
        phone.transitionCanvas(CanvasState.Main(explicit = false), invalidateObservations = true)

        val autoReply =
            phone.handle(
                mcpToolCall("screen", buildJsonObject { put("display", "auto") }),
            )
        assertFalse(toolTextOf(autoReply), toolIsError(autoReply))
        assertTrue("应路由到存活后台屏：${toolTextOf(autoReply)}", "后台按钮" in toolTextOf(autoReply))
        assertTrue(phone.canvasState.get() is CanvasState.Background)

        // 显式切回主屏应清空后台观察并成功读主屏
        val mainReply =
            phone.handle(
                mcpToolCall("screen", buildJsonObject { put("display", "main") }),
            )
        assertFalse(toolTextOf(mainReply), toolIsError(mainReply))
        assertTrue("主屏按钮" in toolTextOf(mainReply))
        assertEquals(CanvasState.Main(explicit = true), phone.canvasState.get())
    }

    @Test
    fun vdHelperResolvesVariantDisplayNameOrDefaultsToReleaseName() {
        assertEquals(
            VdHelper.NAME,
            VdHelper.resolveDisplayName(arrayOf("auth", "tok", "1080", "2400", "440")),
        )
        assertEquals(
            "zeta-background-dev",
            VdHelper.resolveDisplayName(
                arrayOf("auth", "tok", "1080", "2400", "440", "zeta-background-dev"),
            ),
        )
        assertEquals(
            VdHelper.NAME,
            VdHelper.resolveDisplayName(arrayOf("auth", "tok", "1080", "2400", "440", "   ")),
        )
    }

    @Test
    fun disconnectedBackgroundNeverBlocksOnMainDisplayGateForShowToUserOrGlobalKeys() {
        val display = FakeAgentDisplay(displayId = 7)
        val shell = RecordingShell()
        val observer = FakeScreenObserver(apps = listOf(settingsApp))
        val gate = MainDisplayGate()
        val phone =
            testPhoneTools(
                    shell = shell,
                    observer = observer,
                    createDisplay = { display },
                )
                .also { it.mainDisplayGate = gate }

        phone.handle(mcpToolCall("open_app", buildJsonObject { put("app", "设置") }))
        display.crash()
        val tomb = phone.canvasState.get()
        assertTrue(tomb is CanvasState.BackgroundDisconnected)

        // 纯判定校验
        assertFalse(targetsMainDisplay(tomb, "show_to_user", JsonObject(emptyMap())))
        assertFalse(
            targetsMainDisplay(
                tomb,
                "press_key",
                buildJsonObject { put("key", "notifications") },
            ),
        )
        assertTrue(
            targetsMainDisplay(tomb, "screen", buildJsonObject { put("display", "main") }),
        )

        // 另一线程持主屏闸门期间，断连墓碑态的 show_to_user 与 press_key(notifications) 必须零等待直接返回 DISPLAY_UNAVAILABLE
        val gateHeld = CountDownLatch(1)
        val releaseGate = CountDownLatch(1)
        val holder = Thread {
            gate.withDisplay(onAgentDisplay = false) {
                gateHeld.countDown()
                releaseGate.await(5, TimeUnit.SECONDS)
            }
        }
        holder.start()
        try {
            assertTrue(gateHeld.await(2, TimeUnit.SECONDS))
            val showReply = phone.handle(mcpToolCall("show_to_user"))
            assertTrue(toolIsError(showReply))
            assertEquals(
                CanvasRouter.ERROR_CODE_DISPLAY_UNAVAILABLE,
                toolResult(showReply).obj("_meta")?.str("error_code"),
            )
            val keyReply =
                phone.handle(
                    mcpToolCall("press_key", buildJsonObject { put("key", "notifications") }),
                )
            assertTrue(toolIsError(keyReply))
            assertEquals(
                CanvasRouter.ERROR_CODE_DISPLAY_UNAVAILABLE,
                toolResult(keyReply).obj("_meta")?.str("error_code"),
            )
        } finally {
            releaseGate.countDown()
            holder.join(2_000)
        }
    }

    @Test
    fun midObserveDisconnectStillReturnsStructuredDisplayUnavailable() {
        val display = FakeAgentDisplay(displayId = 18)
        val shell = RecordingShell()
        var crashDuringSnapshot = false
        val observer =
            FakeScreenObserver(
                apps = listOf(settingsApp),
                snapshotProvider = { _, _, _ ->
                    if (crashDuringSnapshot) display.crash()
                    snapOf(Triple("按钮", 100, 200))
                },
            )
        val phone =
            testPhoneTools(
                shell = shell,
                observer = observer,
                createDisplay = { display },
            )
        phone.handle(mcpToolCall("open_app", buildJsonObject { put("app", "设置") }))
        crashDuringSnapshot = true

        val reply = phone.handle(mcpToolCall("screen"))
        assertTrue(toolIsError(reply))
        assertEquals(
            CanvasRouter.ERROR_CODE_DISPLAY_UNAVAILABLE,
            toolResult(reply).obj("_meta")?.str("error_code"),
        )
    }
}
