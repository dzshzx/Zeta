package com.dzshzx.zeta.ui.chat

import android.graphics.PixelFormat
import android.media.ImageReader
import android.os.HandlerThread
import androidx.activity.ComponentDialog
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.test.SemanticsNodeInteraction
import androidx.compose.ui.test.assertCountEquals
import androidx.compose.ui.test.assertIsDisplayed
import androidx.compose.ui.test.hasContentDescription
import androidx.compose.ui.test.hasStateDescription
import androidx.compose.ui.test.onAllNodesWithText
import androidx.compose.ui.test.onNodeWithContentDescription
import androidx.compose.ui.test.onNodeWithText
import androidx.compose.ui.test.performClick
import androidx.compose.ui.test.performTouchInput
import androidx.compose.ui.test.swipeLeft
import com.dzshzx.zeta.core.CoreImage
import com.dzshzx.zeta.core.ImageStore
import com.dzshzx.zeta.core.TodoEntry
import com.dzshzx.zeta.core.TodoList
import com.dzshzx.zeta.core.TodoStatus
import com.dzshzx.zeta.core.UserItem
import com.dzshzx.zeta.core.conv.BackgroundStatus
import com.dzshzx.zeta.core.conv.ChatAgentTree
import com.dzshzx.zeta.core.conv.ChatAgentTreeRoot
import com.dzshzx.zeta.core.core
import com.dzshzx.zeta.core.hub.InMemoryHubTransport
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.phone.VirtualScreen
import com.dzshzx.zeta.ui.ComposeUiTest
import com.dzshzx.zeta.ui.Fixtures
import com.dzshzx.zeta.ui.Fixtures.showChat
import com.dzshzx.zeta.ui.TestNow
import com.dzshzx.zeta.ui.app.ZetaTheme
import com.dzshzx.zeta.ui.components.ProvideAppModules
import com.dzshzx.zeta.ui.newFakeScreen
import java.util.UUID
import java.util.concurrent.atomic.AtomicInteger
import kotlinx.serialization.json.Json
import org.junit.Assert.assertEquals
import org.junit.Assert.assertTrue
import org.junit.Test
import org.robolectric.shadows.ShadowDialog
import top.yukonga.miuix.kmp.basic.Scaffold

class ViewerAndStatusSheetTransitionTest : ComposeUiTest(motionScale = 1f) {
    private val tag = UUID.randomUUID().toString().take(8)

    private fun awakeWatcherCount(screen: VirtualScreen): Int {
        val field =
            VirtualScreen::class.java.getDeclaredField("awakeWatchers").apply {
                isAccessible = true
            }
        return (field.get(screen) as AtomicInteger).get()
    }

    private fun stepFrame() = advanceUi(16)

    private fun SemanticsNodeInteraction.tapMidExit() {
        performTouchInput {
            down(0, center)
            advanceEventTime(1L)
            up(0)
        }
        compose.waitForIdle()
    }

    @Test
    fun imageViewerSwallowsTouchesDuringFadeOut() {
        val transport =
            InMemoryHubTransport().onCore("conv.image") {
                Json.parseToJsonElement("""{"media_type":"image/png","data":"$PNG"}""")
            }
        val runtime = Fixtures.readyRuntime(app, transport = transport)
        val first = CoreImage(conv = "c-$tag", image = "fade-1-$tag")
        val second = CoreImage(conv = "c-$tag", image = "fade-2-$tag")
        var dismissedCount by mutableIntStateOf(0)
        var dismissedPage by mutableIntStateOf(-1)
        ImageStore.clearMemory()

        compose.setContent {
            ProvideAppModules(runtime) {
                ZetaTheme {
                    ImageViewer(
                        refs = listOf(first, second),
                        start = 0,
                        onDismiss = { page ->
                            dismissedPage = page
                            dismissedCount++
                        },
                    )
                }
            }
        }
        awaitNodes(hasContentDescription(Strings.chatImage()))
        advanceUi(600)
        compose.onNodeWithText("1 / 2").assertIsDisplayed()
        compose.onNode(hasStateDescription(Strings.chatZoomActual())).assertExists()

        // 先确认正常查看态下双击确实会触发 2.5x 缩放，再复原，保证后续退场吞触摸断言非空转
        compose.onNodeWithContentDescription(Strings.chatImage()).performTouchInput {
            down(0, center)
            advanceEventTime(1L)
            up(0)
            advanceEventTime(45L)
            down(0, center)
            advanceEventTime(1L)
            up(0)
        }
        compose.waitForIdle()
        compose.onNode(hasStateDescription(Strings.chatZoomIn("2.5"))).assertExists()
        compose.onNodeWithContentDescription(Strings.chatImage()).performTouchInput {
            down(0, center)
            advanceEventTime(1L)
            up(0)
            advanceEventTime(45L)
            down(0, center)
            advanceEventTime(1L)
            up(0)
        }
        compose.waitForIdle()
        compose.onNode(hasStateDescription(Strings.chatZoomActual())).assertExists()

        // 触发关闭并停在淡出中段（!shown.targetState && !shown.isIdle）
        compose.mainClock.autoAdvance = false
        try {
            compose.onNodeWithContentDescription(Strings.chatBack()).performClick()
            stepFrame()
            assertEquals("淡出首帧尚未完成关闭回调", 0, dismissedCount)

            // 淡出期双指捏合、双击缩放与左右翻页均须在 Initial 阶段被吞掉
            compose.onNodeWithContentDescription(Strings.chatImage()).performTouchInput {
                val p0Start = Offset(center.x - 40f, center.y)
                val p1Start = Offset(center.x + 40f, center.y)
                val p0End = Offset(center.x - 120f, center.y)
                val p1End = Offset(center.x + 120f, center.y)
                down(0, p0Start)
                down(1, p1Start)
                moveTo(0, p0End)
                moveTo(1, p1End)
                up(0)
                up(1)
            }
            compose.waitForIdle()
            compose.onNode(hasStateDescription(Strings.chatZoomActual())).assertExists()

            compose.onNodeWithContentDescription(Strings.chatImage()).performTouchInput {
                down(0, center)
                advanceEventTime(1L)
                up(0)
                advanceEventTime(45L)
                down(0, center)
                advanceEventTime(1L)
                up(0)
            }
            compose.waitForIdle()
            compose.onNode(hasStateDescription(Strings.chatZoomActual())).assertExists()

            compose.onNodeWithContentDescription(Strings.chatImage()).performTouchInput {
                swipeLeft(durationMillis = 32L)
            }
            compose.waitForIdle()
            compose.onNodeWithText("1 / 2").assertExists()
            assertEquals("淡出中途手势未提前触发关闭", 0, dismissedCount)
        } finally {
            compose.mainClock.autoAdvance = true
        }

        advanceUi(800)
        assertEquals("淡出结束后应仅回调一次 onDismiss", 1, dismissedCount)
        assertEquals("淡出期滑动不得改变关闭时的停靠页码", 0, dismissedPage)
    }

    @Test
    fun agentDisplayViewerRetainsScreenStopsKeepAwakeSwallowsTouchesAndGuardsDismissWhenScreenClears() {
        val runtime = Fixtures.readyRuntime(app)
        runtime.showChat("后台屏退场保态", listOf(UserItem("u1", "开始")))
        val conv = runtime.conversations.current
        val worker = HandlerThread("viewer-clear-screen").apply { start() }
        val reader = ImageReader.newInstance(320, 640, PixelFormat.RGBA_8888, 2)
        val screen = newFakeScreen(reader, worker)
        var show by mutableStateOf(true)
        var dismissCount by mutableIntStateOf(0)
        try {
            conv.phone.slot.agentDisplay = screen
            conv.phone.slot.agentDisplayApp = "设置"

            compose.setContent {
                ProvideAppModules(runtime) {
                    ZetaTheme {
                        AgentDisplayViewer(
                            show = show,
                            phone = conv.phone,
                            onDismiss = {
                                dismissCount++
                                show = false
                            },
                        )
                    }
                }
            }
            advanceUi(600)
            compose.onNodeWithText("设置").assertIsDisplayed()
            compose.onNodeWithText(Strings.chatCloseAgentDisplay()).assertIsDisplayed()
            assertEquals("打开期应保持虚拟屏常亮", 1, awakeWatcherCount(screen))

            // 后台屏被外部清空：应保态继续播放淡出、立刻释放 keepAwake、吞掉触摸并守卫 onDismissRequest
            compose.mainClock.autoAdvance = false
            try {
                compose.runOnUiThread {
                    conv.phone.slot.agentDisplay = null
                    conv.phone.slot.agentDisplayApp = null
                }
                stepFrame()
                assertEquals("screen 置空应由 LaunchedEffect 通知一次 dismiss", 1, dismissCount)
                assertEquals("退场首帧应立刻释放 keepAwake", 0, awakeWatcherCount(screen))
                compose.onNodeWithText("设置").assertExists()
                compose.onNodeWithText(Strings.chatCloseAgentDisplay()).assertExists()

                // 淡出期点击按钮与系统返回（Dialog onDismissRequest）均不得再次触发 onDismiss
                compose.onNodeWithText(Strings.chatCloseAgentDisplay()).tapMidExit()
                compose.onNodeWithText(Strings.chatMoveToMain()).tapMidExit()
                compose.onNodeWithContentDescription(Strings.chatCloseView()).tapMidExit()
                compose.runOnUiThread {
                    val dialog = ShadowDialog.getLatestDialog() as? ComponentDialog
                    assertTrue("淡出期全屏 Dialog 仍应挂载", dialog?.isShowing == true)
                    dialog!!.onBackPressedDispatcher.onBackPressed()
                }
                compose.waitForIdle()
                assertEquals("退场期触摸与 onDismissRequest 均不得重入 onDismiss", 1, dismissCount)
            } finally {
                compose.mainClock.autoAdvance = true
            }

            advanceUi(600)
            compose.onAllNodesWithText(Strings.chatCloseAgentDisplay()).assertCountEquals(0)
            compose.onAllNodesWithText("设置").assertCountEquals(0)
        } finally {
            reader.close()
            worker.quitSafely()
        }
    }

    @Test
    fun agentDisplayViewerStopsKeepAwakeSwallowsTouchesAndGuardsDismissWhenHidden() {
        val runtime = Fixtures.readyRuntime(app)
        runtime.showChat("后台屏隐藏退场", listOf(UserItem("u1", "开始")))
        val conv = runtime.conversations.current
        val worker = HandlerThread("viewer-hide-screen").apply { start() }
        val reader = ImageReader.newInstance(320, 640, PixelFormat.RGBA_8888, 2)
        val screen = newFakeScreen(reader, worker)
        var show by mutableStateOf(true)
        var dismissCount by mutableIntStateOf(0)
        try {
            conv.phone.slot.agentDisplay = screen
            conv.phone.slot.agentDisplayApp = "计算器"

            compose.setContent {
                ProvideAppModules(runtime) {
                    ZetaTheme {
                        AgentDisplayViewer(
                            show = show,
                            phone = conv.phone,
                            onDismiss = { dismissCount++ },
                        )
                    }
                }
            }
            advanceUi(600)
            compose.onNodeWithText("计算器").assertIsDisplayed()
            assertEquals(1, awakeWatcherCount(screen))

            compose.mainClock.autoAdvance = false
            try {
                show = false
                stepFrame()
                assertEquals("退场首帧应停止 keepAwake", 0, awakeWatcherCount(screen))
                compose.onNodeWithText(Strings.chatCloseAgentDisplay()).assertExists()

                compose.onNodeWithText(Strings.chatCloseAgentDisplay()).tapMidExit()
                compose.onNodeWithText(Strings.chatMoveToMain()).tapMidExit()
                compose.onNodeWithContentDescription(Strings.chatCloseView()).tapMidExit()
                compose.runOnUiThread {
                    val dialog = ShadowDialog.getLatestDialog() as? ComponentDialog
                    assertTrue("淡出期全屏 Dialog 仍应挂载", dialog?.isShowing == true)
                    dialog!!.onBackPressedDispatcher.onBackPressed()
                }
                compose.waitForIdle()
                assertEquals("退场期任何交互均不得再次派发 onDismiss", 0, dismissCount)
            } finally {
                compose.mainClock.autoAdvance = true
            }

            advanceUi(600)
            compose.onAllNodesWithText(Strings.chatCloseAgentDisplay()).assertCountEquals(0)
        } finally {
            reader.close()
            worker.quitSafely()
        }
    }

    @Test
    fun composerStatusSheetKeepsTabAndPanelDuringExitAndResetsOnReopen() {
        val runtime = Fixtures.readyRuntime(app)
        runtime.showChat("状态表退场保态", listOf(UserItem("u1", "开始")))
        val conv = runtime.conversations.current
        val roots =
            (1..6).map { idx ->
                ChatAgentTreeRoot(
                    id = "active-$idx",
                    role = "运行代理-$idx",
                    label = "运行代理-$idx",
                    statusText = "运行中",
                    ongoing = true,
                    startedAt = TestNow - idx * 1_000L,
                )
            }
        conv.core {
            it.copy(
                busy = true,
                process = true,
                todos =
                    TodoList(
                        listOf(
                            TodoEntry("t1", "待办项一", "正在做待办项一", TodoStatus.InProgress),
                            TodoEntry("t2", "待办项二", "待办项二", TodoStatus.Pending),
                        ),
                    ),
                agentTree =
                    ChatAgentTree(
                        hasNonSwarm = true,
                        totalNodes = roots.size,
                        activeCount = roots.size,
                        roots = roots,
                    ),
                background =
                    BackgroundStatus(
                        active = true,
                        running = roots.size,
                        total = roots.size,
                        hasEntries = true,
                    ),
            )
        }

        var show by mutableStateOf(false)
        var initialTab by mutableStateOf(StatusSheetTab.Todos)
        val opened = mutableListOf<SheetTarget>()

        compose.setContent {
            ProvideAppModules(runtime) {
                ZetaTheme {
                    Scaffold { _ ->
                        ComposerStatusSheet(
                            show = show,
                            initialTab = initialTab,
                            conversation = conv,
                            onOpen = { opened += it },
                            onDismissRequest = { show = false },
                        )
                    }
                }
            }
        }
        advanceUi(400)

        // 首次打开：进入 Todos，切到 Agents 并展开「显示更多」
        show = true
        initialTab = StatusSheetTab.Todos
        advanceUi(800)
        compose.onNodeWithText("正在做待办项一").assertIsDisplayed()

        compose.onNodeWithText(Strings.chatStatusTabAgents(roots.size)).performClick()
        advanceUi(800)
        compose.onNodeWithText("运行代理-1").assertIsDisplayed()
        compose.onAllNodesWithText("运行代理-6").assertCountEquals(0)
        compose.onNodeWithText(Strings.subagentsShowMore()).performClick()
        advanceUi(300)
        compose.onNodeWithText("运行代理-6").assertIsDisplayed()
        compose.onNodeWithText(Strings.chatCollapse()).assertIsDisplayed()

        // 关闭（同时模拟 ChatOverlays 将 initialTab 回退为 Todos）：退场第 0 帧不得闪切回 Todos，也不得重置 panel 分页
        compose.mainClock.autoAdvance = false
        try {
            show = false
            initialTab = StatusSheetTab.Todos
            stepFrame()
            compose.onNodeWithText("运行代理-6").assertExists()
            compose.onAllNodesWithText("正在做待办项一").assertCountEquals(0)
            // 同时验证 show=false 已生效进入退场态（点条目与切页签均被拦截，杜绝未重组假绿）
            compose.onNodeWithText("运行代理-1").tapMidExit()
            compose.onNodeWithText(Strings.chatStatusTabTodos(1, 2)).tapMidExit()
            assertTrue("退场期点子代理行不得触发 onOpen", opened.isEmpty())
            compose.onAllNodesWithText("正在做待办项一").assertCountEquals(0)
        } finally {
            compose.mainClock.autoAdvance = true
        }
        advanceUi(1_000)
        compose.onAllNodesWithText("运行代理-6").assertCountEquals(0)

        // 重新打开（show: false -> true）：openEpoch 递增，panel 恢复默认分页（收起第 6 条），重新回到 initialTab
        show = true
        initialTab = StatusSheetTab.Agents
        advanceUi(800)
        compose.onNodeWithText("运行代理-1").assertIsDisplayed()
        compose.onAllNodesWithText("运行代理-6").assertCountEquals(0)
        compose.onNodeWithText(Strings.subagentsShowMore()).assertIsDisplayed()

        // 再次关闭并以 Todos 重开，确认 selectedTab 按新 openEpoch 重置为 Todos
        show = false
        advanceUi(1_000)
        show = true
        initialTab = StatusSheetTab.Todos
        advanceUi(800)
        compose.onNodeWithText("正在做待办项一").assertIsDisplayed()
        assertTrue("未点击条目时不应误触发 onOpen", opened.isEmpty())
    }

    @Test
    fun composerStatusSheetKeepsAgentsOnlyTitleDuringExit() {
        val runtime = Fixtures.readyRuntime(app)
        runtime.showChat("仅子代理标题保态", listOf(UserItem("u1", "开始")))
        val conv = runtime.conversations.current
        conv.core {
            it.copy(
                busy = true,
                process = true,
                todos = null,
                agentTree =
                    ChatAgentTree(
                        hasNonSwarm = true,
                        totalNodes = 1,
                        activeCount = 1,
                        roots =
                            listOf(
                                ChatAgentTreeRoot(
                                    id = "only-1",
                                    role = "唯一子代理",
                                    statusText = "运行中",
                                    ongoing = true,
                                ),
                            ),
                    ),
                background =
                    BackgroundStatus(
                        active = true,
                        running = 1,
                        total = 1,
                        hasEntries = true,
                        agentsOnly = true,
                    ),
            )
        }

        var show by mutableStateOf(true)
        val opened = mutableListOf<SheetTarget>()
        compose.setContent {
            ProvideAppModules(runtime) {
                ZetaTheme {
                    Scaffold { _ ->
                        ComposerStatusSheet(
                            show = show,
                            initialTab = StatusSheetTab.Agents,
                            conversation = conv,
                            onOpen = { opened += it },
                            onDismissRequest = { show = false },
                        )
                    }
                }
            }
        }
        advanceUi(800)
        compose.onNodeWithText(Strings.chatSubagent()).assertIsDisplayed()
        compose.onAllNodesWithText(Strings.chatStatusTabAgents(1)).assertCountEquals(0)

        compose.mainClock.autoAdvance = false
        try {
            show = false
            stepFrame()
            compose.onNodeWithText(Strings.chatSubagent()).assertExists()
            compose.onAllNodesWithText(Strings.chatStatusTabAgents(1)).assertCountEquals(0)
            compose.onNodeWithText("唯一子代理").tapMidExit()
            assertTrue("退场期点条目不得触发 onOpen（确认 show=false 已重组生效）", opened.isEmpty())
        } finally {
            compose.mainClock.autoAdvance = true
        }
        advanceUi(1_000)
        compose.onAllNodesWithText(Strings.chatSubagent()).assertCountEquals(0)
    }

    private companion object {
        const val PNG =
            "iVBORw0KGgoAAAANSUhEUgAAAAgAAAAICAIAAABLbSncAAAAEklEQVR4nGP4z8CAFWEXHbQSACj/P8Fu7N9hAAAAAElFTkSuQmCC"
    }
}
