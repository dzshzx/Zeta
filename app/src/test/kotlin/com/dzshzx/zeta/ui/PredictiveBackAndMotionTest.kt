package com.dzshzx.zeta.ui

import android.os.Looper
import android.window.BackEvent
import androidx.activity.BackEventCompat
import androidx.compose.foundation.background
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.LazyListState
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.lazy.rememberLazyListState
import androidx.compose.foundation.text.input.TextFieldState
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableFloatStateOf
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.drawBehind
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.layout.onGloballyPositioned
import androidx.compose.ui.layout.positionInRoot
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.test.getBoundsInRoot
import androidx.compose.ui.test.hasContentDescription
import androidx.compose.ui.test.onNodeWithTag
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.dp
import androidx.navigationevent.NavigationEvent
import com.dzshzx.zeta.assistant.AssistantScreen
import com.dzshzx.zeta.assistant.ScreenChip
import com.dzshzx.zeta.core.SessionSummary
import com.dzshzx.zeta.ui.app.ZetaTheme
import com.dzshzx.zeta.ui.components.BackHandler
import com.dzshzx.zeta.ui.components.ConversationSidePaneScaffold
import com.dzshzx.zeta.ui.components.PredictiveBackHandler
import com.dzshzx.zeta.ui.components.ProvidePageOcclusion
import com.dzshzx.zeta.ui.components.ZetaMotion
import com.dzshzx.zeta.ui.overlay.overlayBackAnimationCallback
import com.dzshzx.zeta.ui.pane.DraggedSessionOverlay
import com.dzshzx.zeta.ui.pane.SessionReorderState
import com.dzshzx.zeta.ui.pane.rememberSessionReorderState
import kotlin.math.abs
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNotNull
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test
import org.robolectric.Shadows.shadowOf
import org.robolectric.annotation.GraphicsMode

@GraphicsMode(GraphicsMode.Mode.NATIVE)
class PredictiveBackAndMotionTest : ComposeUiTest(motionScale = 1f) {
    private fun step(ms: Long) {
        compose.waitForIdle()
        compose.mainClock.advanceTimeBy(ms)
        shadowOf(Looper.getMainLooper()).idle()
        compose.waitForIdle()
    }

    private fun backEvent(progress: Float, edge: Int = BackEventCompat.EDGE_LEFT): BackEventCompat =
        BackEventCompat(0f, 120f, progress, edge)

    @Test
    fun predictiveBackHandlerReportsProgressCancelAndComplete() {
        val seenProgress = mutableListOf<Float>()
        var seenEdge = -1
        var cancels = 0
        var completes = 0
        compose.setContent {
            PredictiveBackHandler(
                enabled = true,
                onProgress = { progress, edge ->
                    seenProgress += progress
                    seenEdge = edge
                },
                onCancel = { cancels++ },
                onBack = { completes++ },
            )
        }
        compose.waitForIdle()

        compose.runOnUiThread {
            compose.activity.onBackPressedDispatcher.dispatchOnBackStarted(backEvent(0.1f))
            compose.activity.onBackPressedDispatcher.dispatchOnBackProgressed(backEvent(0.55f))
        }
        compose.waitForIdle()
        assertTrue("应持续上报返回手势进度 (seen=$seenProgress)", seenProgress.any { it >= 0.5f })
        assertEquals(NavigationEvent.EDGE_LEFT, seenEdge)
        assertEquals(0, cancels)
        assertEquals(0, completes)

        compose.runOnUiThread { compose.activity.onBackPressedDispatcher.dispatchOnBackCancelled() }
        compose.waitForIdle()
        assertEquals(1, cancels)
        assertEquals(0, completes)

        compose.runOnUiThread {
            compose.activity.onBackPressedDispatcher.dispatchOnBackStarted(backEvent(0.2f))
            compose.activity.onBackPressedDispatcher.dispatchOnBackProgressed(backEvent(0.8f))
            compose.activity.onBackPressedDispatcher.onBackPressed()
        }
        compose.waitForIdle()
        assertEquals(1, cancels)
        assertEquals(1, completes)
    }

    @Test
    fun slideInPageStackPredictiveBackRevealsUnderlyingPageAndPreservesExitGuard() {
        val stack = PageStack()
        var underlyingDraws = 0
        var underlyingBackHits = 0
        var counter by mutableIntStateOf(0)
        compose.mainClock.autoAdvance = false
        compose.setContent {
            ZetaTheme(darkTheme = false) {
                Box(Modifier.fillMaxSize()) {
                    ProvidePageOcclusion(
                        occluded = { stack.occludesUnderlying },
                        isolateNavigation = { stack.hasVisiblePages },
                    ) {
                        BackHandler { underlyingBackHits++ }
                        Box(
                            Modifier.fillMaxSize().drawBehind {
                                counter
                                underlyingDraws++
                            },
                        )
                    }
                    BackHandler(enabled = stack.hasVisiblePages) { if (stack.any) stack.pop() }
                    PageStackHost(stack) { page ->
                        Box(
                            Modifier.fillMaxSize()
                                .background(Color.White)
                                .testTag("page-${page::class.simpleName}"),
                        )
                    }
                }
            }
        }
        step(100)
        compose.runOnIdle { stack.open(AppPage.Settings) }
        step(600)
        assertTrue("进场静止后应遮挡底层", stack.occludesUnderlying)

        val drawsBeforeScrub = underlyingDraws
        compose.runOnUiThread {
            compose.activity.onBackPressedDispatcher.dispatchOnBackStarted(backEvent(0.1f))
            compose.activity.onBackPressedDispatcher.dispatchOnBackProgressed(backEvent(0.5f))
        }
        step(32)
        assertFalse("预测性返回拖动期间必须立即解除底层遮挡以露出底页", stack.occludesUnderlying)
        compose.runOnIdle { counter++ }
        step(32)
        assertTrue("露出底层后底层应恢复绘制", underlyingDraws > drawsBeforeScrub)

        val scrubbedLeft = compose.onNodeWithTag("page-Settings").getBoundsInRoot().left
        assertTrue("顶页应随手势进度向右跟手平移 (left=$scrubbedLeft)", scrubbedLeft > 40.dp)

        // 取消手势：弹簧归零，页面保持打开并重新恢复底层遮挡
        compose.runOnUiThread { compose.activity.onBackPressedDispatcher.dispatchOnBackCancelled() }
        step(600)
        assertEquals(listOf<AppPage>(AppPage.Settings), stack.pages)
        val restoredLeft = compose.onNodeWithTag("page-Settings").getBoundsInRoot().left
        assertTrue("取消回弹后顶页应归位到左缘 (left=$restoredLeft)", restoredLeft < 1.dp)
        assertTrue("取消回弹归位后应重新恢复底层遮挡", stack.occludesUnderlying)
        assertEquals(0, underlyingBackHits)

        // 再次跟手拖动并提交返回：应从当前偏移续播退场，同时退场中段连按 Back 被 SC-02 守门拦截
        compose.runOnUiThread {
            compose.activity.onBackPressedDispatcher.dispatchOnBackStarted(backEvent(0.2f))
            compose.activity.onBackPressedDispatcher.dispatchOnBackProgressed(backEvent(0.6f))
        }
        step(32)
        val preCommitLeft = compose.onNodeWithTag("page-Settings").getBoundsInRoot().left
        compose.runOnUiThread { compose.activity.onBackPressedDispatcher.onBackPressed() }
        step(32)
        assertEquals(emptyList<AppPage>(), stack.pages)
        assertTrue("退场初期页面仍留在 shown 并受退出守门保护", stack.hasExitingPages)
        val midExitLeft = compose.onNodeWithTag("page-Settings").getBoundsInRoot().left
        assertTrue(
            "提交返回后应从已拖动偏移续播退场而非跳回 0 (pre=$preCommitLeft, mid=$midExitLeft)",
            midExitLeft >= preCommitLeft - 1.dp,
        )

        compose.runOnUiThread { compose.activity.onBackPressedDispatcher.onBackPressed() }
        step(50)
        assertEquals("退场动画中段连按 Back 不得穿透到底层处理器", 0, underlyingBackHits)

        step(600)
        assertFalse(stack.hasVisiblePages)
        compose.runOnUiThread { compose.activity.onBackPressedDispatcher.onBackPressed() }
        step(50)
        assertEquals("退场彻底完成后返回权归还底层", 1, underlyingBackHits)
    }

    @Test
    fun paneDrawerPredictiveBackScrubsCancelsAndCommitsSmoothly() {
        var visible by mutableStateOf(true)
        var dismissed = 0
        var chatLeftPx by mutableFloatStateOf(-1f)
        var paneWidth: Dp = Dp.Unspecified
        compose.mainClock.autoAdvance = false
        compose.setContent {
            ZetaTheme(darkTheme = false) {
                ConversationSidePaneScaffold(
                    visible = visible,
                    backHandlerEnabled = true,
                    onOpen = { visible = true },
                    onDismiss = {
                        dismissed++
                        visible = false
                    },
                    pane = { width, _, modifier ->
                        paneWidth = width
                        Box(modifier.width(width).fillMaxSize())
                    },
                    content = {
                        Box(
                            Modifier.fillMaxSize().onGloballyPositioned {
                                chatLeftPx = it.positionInRoot().x
                            },
                        )
                    },
                )
            }
        }
        step(200)
        val widthPx = with(compose.density) { paneWidth.toPx() }
        assertEquals(widthPx, chatLeftPx, 1f)

        compose.runOnUiThread {
            compose.activity.onBackPressedDispatcher.dispatchOnBackStarted(backEvent(0.1f))
            compose.activity.onBackPressedDispatcher.dispatchOnBackProgressed(backEvent(0.6f))
        }
        step(32)
        assertTrue(
            "预测性返回拖曳应平滑左推抽屉 (chatLeftPx=$chatLeftPx, width=$widthPx)",
            chatLeftPx < widthPx * 0.8f && chatLeftPx > widthPx * 0.4f,
        )
        assertEquals(0, dismissed)

        compose.runOnUiThread { compose.activity.onBackPressedDispatcher.dispatchOnBackCancelled() }
        step(700)
        assertEquals("取消返回后抽屉应弹簧回弹至全开位置", widthPx, chatLeftPx, 2f)
        assertEquals(0, dismissed)

        compose.runOnUiThread {
            compose.activity.onBackPressedDispatcher.dispatchOnBackStarted(backEvent(0.2f))
            compose.activity.onBackPressedDispatcher.dispatchOnBackProgressed(backEvent(0.6f))
        }
        step(32)
        val scrubbedX = chatLeftPx
        compose.runOnUiThread { compose.activity.onBackPressedDispatcher.onBackPressed() }
        step(32)
        assertEquals(1, dismissed)
        assertTrue(
            "提交返回后应从当前左推位置接力收起，不得回弹跳回全开 (scrubbed=$scrubbedX, after=$chatLeftPx)",
            chatLeftPx <= scrubbedX + 2f,
        )

        step(700)
        assertTrue("收起动画完成后应停在 0 (chatLeftPx=$chatLeftPx)", chatLeftPx < 1f)
    }

    @Test
    fun assistantScreenPredictiveBackScrubsCancelsAndDismisses() {
        var dismissed = 0
        compose.mainClock.autoAdvance = false
        compose.setContent {
            ZetaTheme(darkTheme = false) {
                AssistantScreen(
                    screen = ScreenChip("设置", null, removed = false),
                    reply = null,
                    draft = remember { TextFieldState() },
                    suggestions = listOf("总结要点"),
                    sending = false,
                    problem = null,
                    visible = true,
                    onSend = {},
                    onToggleScreen = {},
                    onOpen = {},
                    onDismiss = { dismissed++ },
                )
            }
        }
        step(500)
        val sendNode = compose.onNode(hasContentDescription("发送"))
        val restTop = sendNode.getBoundsInRoot().top

        compose.runOnUiThread {
            compose.activity.onBackPressedDispatcher.dispatchOnBackStarted(backEvent(0.15f))
            compose.activity.onBackPressedDispatcher.dispatchOnBackProgressed(backEvent(0.7f))
        }
        step(32)
        val scrubbedTop = sendNode.getBoundsInRoot().top
        assertTrue(
            "预测性返回拖曳应令助理面板向下跟手移动 (rest=$restTop, scrubbed=$scrubbedTop)",
            scrubbedTop > restTop + 4.dp,
        )
        assertEquals(0, dismissed)

        compose.runOnUiThread { compose.activity.onBackPressedDispatcher.dispatchOnBackCancelled() }
        step(600)
        val restoredTop = sendNode.getBoundsInRoot().top
        assertTrue(
            "取消后助理面板应弹簧回弹归位 (rest=$restTop, restored=$restoredTop)",
            abs(restoredTop.value - restTop.value) < 1.5f,
        )
        assertEquals(0, dismissed)

        compose.runOnUiThread {
            compose.activity.onBackPressedDispatcher.dispatchOnBackStarted(backEvent(0.2f))
            compose.activity.onBackPressedDispatcher.dispatchOnBackProgressed(backEvent(0.6f))
            compose.activity.onBackPressedDispatcher.onBackPressed()
        }
        step(64)
        assertEquals(1, dismissed)
    }

    @Test
    fun sessionReorderFinishSettlesWithSpringAndPreemptsOnNewDrag() {
        val sessions =
            listOf(
                SessionSummary("s1", "/tmp/1", "/w", "会话一", "", 100L, backend = "b"),
                SessionSummary("s2", "/tmp/2", "/w", "会话二", "", 90L, backend = "b"),
                SessionSummary("s3", "/tmp/3", "/w", "会话三", "", 80L, backend = "b"),
            )
        lateinit var reorder: SessionReorderState
        lateinit var listState: LazyListState
        val drafts = Fixtures.readyRuntime(app).drafts
        compose.mainClock.autoAdvance = false
        compose.setContent {
            ZetaTheme(darkTheme = false) {
                val ls = rememberLazyListState()
                listState = ls
                val st = rememberSessionReorderState(ls) { _, _, _, _ -> }
                reorder = st
                LaunchedEffect(sessions) { st.syncGroups(emptyList(), sessions) }
                Box(Modifier.fillMaxSize()) {
                    LazyColumn(state = ls, modifier = Modifier.fillMaxSize()) {
                        items(sessions, key = { it.pinKey }) { item ->
                            Box(Modifier.fillMaxWidth().height(64.dp))
                        }
                    }
                    DraggedSessionOverlay(
                        state = st,
                        minTopPx = 0,
                        currentSessionId = null,
                        statusOf = { null },
                        drafts = drafts,
                    )
                }
            }
        }
        step(100)
        val first = sessions.first()
        compose.runOnIdle {
            assertTrue(reorder.start(first, pinned = false, grabY = 20f))
            reorder.dragBy(36f, first.pinKey)
            reorder.finish(first.pinKey)
        }
        assertNull("松手后 draggingSession 立即清空", reorder.draggingSession)
        assertNotNull("松手后应进入物理弹簧落位态", reorder.settling)
        assertTrue("落位动画期间底层槽位保持隐藏防双影", reorder.isHiddenInList(first.pinKey))

        // 落位中段开始新一轮拖动应立即抢占取消旧落位
        val second = sessions[1]
        compose.runOnIdle { assertTrue(reorder.start(second, pinned = false, grabY = 16f)) }
        assertNull("新拖动开始时必须抢占取消未完成的落位态", reorder.settling)
        assertEquals(second.pinKey, reorder.draggingKey)

        // 再次松手并推进到弹簧收敛结束
        compose.runOnIdle {
            reorder.dragBy(24f, second.pinKey)
            reorder.finish(second.pinKey)
        }
        assertNotNull(reorder.settling)
        step(600)
        assertNull("落位弹簧收敛后 settling 应自动清零", reorder.settling)
        assertFalse("落位完成后底层槽位恢复可见", reorder.isHiddenInList(second.pinKey))
        assertNotNull(listState)
    }

    @Test
    fun overlayBackAnimationCallbackForwardsProgressCancelAndInvoke() {
        val seen = mutableListOf<Float>()
        var cancels = 0
        var invokes = 0
        val callback =
            overlayBackAnimationCallback(
                onProgress = { seen += it },
                onCancel = { cancels++ },
                onBack = { invokes++ },
            )
        callback.onBackStarted(BackEvent(0f, 100f, 0.15f, BackEvent.EDGE_LEFT))
        callback.onBackProgressed(BackEvent(0f, 100f, 0.65f, BackEvent.EDGE_LEFT))
        callback.onBackCancelled()
        callback.onBackInvoked()
        assertEquals(listOf(0.15f, 0.65f), seen)
        assertEquals(1, cancels)
        assertEquals(1, invokes)
    }

    @Test
    fun zetaMotionTokensRespectCriticalDampingForEffects() {
        assertEquals(1.0f, ZetaMotion.EffectsStandardDamping, 0.0001f)
        assertEquals(1.0f, ZetaMotion.EffectsFastDamping, 0.0001f)
        assertTrue(ZetaMotion.SpatialStandardDamping in 0.85f..1.0f)
        assertTrue(ZetaMotion.SpatialSnappyDamping in 0.85f..1.0f)
    }
}

class PredictiveBackZeroMotionTest : ComposeUiTest(motionScale = 0f) {
    @Test
    fun sessionReorderZeroMotionScaleSettlesWithoutTailFrames() {
        val sessions =
            listOf(
                SessionSummary("s1", "/tmp/1", "/w", "会话一", "", 100L, backend = "b"),
                SessionSummary("s2", "/tmp/2", "/w", "会话二", "", 90L, backend = "b"),
            )
        lateinit var reorder: SessionReorderState
        val drafts = Fixtures.readyRuntime(app).drafts
        compose.setContent {
            ZetaTheme(darkTheme = false) {
                val ls = rememberLazyListState()
                val st = rememberSessionReorderState(ls) { _, _, _, _ -> }
                reorder = st
                LaunchedEffect(sessions) { st.syncGroups(emptyList(), sessions) }
                Box(Modifier.fillMaxSize()) {
                    LazyColumn(state = ls, modifier = Modifier.fillMaxSize()) {
                        items(sessions, key = { it.pinKey }) { _ ->
                            Box(Modifier.fillMaxWidth().height(64.dp))
                        }
                    }
                    DraggedSessionOverlay(
                        state = st,
                        minTopPx = 0,
                        currentSessionId = null,
                        statusOf = { null },
                        drafts = drafts,
                    )
                }
            }
        }
        compose.waitForIdle()
        val first = sessions.first()
        compose.runOnIdle {
            assertTrue(reorder.start(first, pinned = false, grabY = 20f))
            reorder.dragBy(30f, first.pinKey)
            reorder.finish(first.pinKey)
        }
        compose.waitForIdle()
        assertNull("0x 动画缩放下松手落位必须零尾帧直接结束", reorder.settling)
        assertFalse(reorder.isHiddenInList(first.pinKey))
    }
}
