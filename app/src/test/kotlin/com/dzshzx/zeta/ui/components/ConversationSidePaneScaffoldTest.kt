package com.dzshzx.zeta.ui.components

import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.width
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableFloatStateOf
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import androidx.compose.ui.Modifier
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.layout.layout
import androidx.compose.ui.layout.onGloballyPositioned
import androidx.compose.ui.layout.positionInRoot
import androidx.compose.ui.test.click
import androidx.compose.ui.test.onNodeWithText
import androidx.compose.ui.test.onRoot
import androidx.compose.ui.test.performTouchInput
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.dp
import com.dzshzx.zeta.ui.ComposeUiTest
import com.dzshzx.zeta.ui.app.ZetaTheme
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Test
import top.yukonga.miuix.kmp.basic.Text

/** 聊天页侧栏抽屉经公开接口的行为：首帧位置、拖动打开与回弹、点遮罩和返回键收起、读屏屏蔽。 */
class ConversationSidePaneScaffoldTest : ComposeUiTest() {
    private var visible by mutableStateOf(false)
    private var backEnabled by mutableStateOf(true)
    private var opened by mutableIntStateOf(0)
    private var dismissed by mutableIntStateOf(0)
    private var outerBack by mutableIntStateOf(0)
    private var chatLeftPx by mutableFloatStateOf(-1f)
    private var paneWidth: Dp = Dp.Unspecified
    private var revealed = false

    private fun show(initiallyVisible: Boolean) {
        visible = initiallyVisible
        compose.mainClock.autoAdvance = false
        compose.setContent {
            ZetaTheme(darkTheme = false, windowBackdrop = false) {
                BackHandler(enabled = true) { outerBack++ }
                ConversationSidePaneScaffold(
                    visible = visible,
                    backHandlerEnabled = backEnabled,
                    onOpen = {
                        opened++
                        visible = true
                    },
                    onDismiss = {
                        dismissed++
                        visible = false
                    },
                    pane = { width, isRevealed, modifier ->
                        paneWidth = width
                        revealed = isRevealed
                        Box(modifier.width(width).fillMaxSize()) { Text("会话栏") }
                    },
                    content = {
                        Box(
                            Modifier.fillMaxSize().onGloballyPositioned {
                                chatLeftPx = it.positionInRoot().x
                            },
                        ) {
                            Text("聊天页")
                        }
                    },
                )
            }
        }
    }

    private fun paneWidthPx(): Float = with(compose.density) { paneWidth.toPx() }

    private fun drag(byPx: Float) {
        compose.onRoot().performTouchInput {
            down(Offset(40f, center.y))
            // 分小步慢慢拖，松手时速度低于甩动阈值，只看位置
            val steps = 40
            repeat(steps) {
                moveBy(Offset(byPx / steps, 0f), delayMillis = 50)
            }
            up()
        }
        advanceUi(800)
    }

    @Test
    fun dragPastHalfOpensAndCallsOnOpenOnce() {
        show(initiallyVisible = false)
        advanceUi(300)
        assertTrue(chatLeftPx < 0.5f)
        drag(paneWidthPx() * 0.7f)
        assertEquals(1, opened)
        assertEquals(0, dismissed)
        assertEquals(paneWidthPx(), chatLeftPx, 1f)
    }

    @Test
    fun shortDragSettlesBackWithoutCallbacks() {
        show(initiallyVisible = false)
        advanceUi(300)
        drag(paneWidthPx() * 0.3f)
        assertTrue(chatLeftPx < 0.5f)
        assertFalse(revealed)
        assertEquals(0, opened + dismissed)
    }

    @Test
    fun tapOnChatClosesPane() {
        show(initiallyVisible = true)
        advanceUi(300)
        compose.onRoot().performTouchInput { click(Offset(right - 10f, center.y)) }
        advanceUi(800)
        assertEquals(1, dismissed)
        assertTrue(chatLeftPx < 0.5f)
        assertFalse(revealed)
    }

    @Test
    fun backClosesPaneOnlyWhenEnabled() {
        show(initiallyVisible = true)
        advanceUi(300)
        backEnabled = false
        advanceUi(300)
        compose.runOnIdle { compose.activity.onBackPressedDispatcher.onBackPressed() }
        advanceUi(300)
        assertEquals(1, outerBack)
        assertEquals(0, dismissed)
        backEnabled = true
        advanceUi(300)
        compose.runOnIdle { compose.activity.onBackPressedDispatcher.onBackPressed() }
        advanceUi(800)
        assertEquals(1, dismissed)
        assertTrue(chatLeftPx < 0.5f)
    }

    /** 按下拖出 [byPx] 后不抬手。 */
    private fun dragAndHold(byPx: Float) {
        compose.onRoot().performTouchInput {
            down(Offset(40f, center.y))
            val steps = 20
            repeat(steps) { moveBy(Offset(byPx / steps, 0f), delayMillis = 30) }
        }
        compose.mainClock.advanceTimeByFrame()
        compose.waitForIdle()
    }

    @Test
    fun disablingDragBeforeHalfWithoutLiftingSettlesBack() {
        show(initiallyVisible = false)
        advanceUi(300)
        dragAndHold(paneWidthPx() * 0.3f)
        assertTrue(chatLeftPx > 10f)
        backEnabled = false
        advanceUi(800)
        assertTrue("不抬手也要归位 (chatLeftPx=$chatLeftPx)", chatLeftPx < 0.5f)
        compose.onRoot().performTouchInput { up() }
        advanceUi(800)
        assertTrue(chatLeftPx < 0.5f)
        assertEquals(0, opened + dismissed)
    }

    @Test
    fun zeroWidthPaneDoesNotDismissAnOpenPane() {
        visible = true
        compose.mainClock.autoAdvance = false
        compose.setContent {
            ZetaTheme(darkTheme = false, windowBackdrop = false) {
                Box(Modifier.width(0.dp).fillMaxSize()) {
                    ConversationSidePaneScaffold(
                        visible = visible,
                        backHandlerEnabled = true,
                        onOpen = { opened++ },
                        onDismiss = { dismissed++ },
                        pane = { width, _, modifier -> Box(modifier.width(width).fillMaxSize()) },
                        content = { Box(Modifier.fillMaxSize()) },
                    )
                }
            }
        }
        advanceUi(800)
        assertEquals(0, opened + dismissed)
    }

    @Test
    fun hiddenSlotIsSkippedByScreenReaders() {
        show(initiallyVisible = true)
        advanceUi(300)
        compose.onNodeWithText("会话栏").assertExists()
        compose.onNodeWithText("聊天页").assertDoesNotExist()
        visible = false
        advanceUi(800)
        compose.onNodeWithText("聊天页").assertExists()
        compose.onNodeWithText("会话栏").assertDoesNotExist()
    }

    @Test
    fun collapsedPaneSkipsIdleMeasurementAndMountsWhenRevealed() {
        var paneTick by mutableIntStateOf(0)
        var paneMeasures = 0
        visible = false
        compose.mainClock.autoAdvance = false
        compose.setContent {
            ZetaTheme(darkTheme = false, windowBackdrop = false) {
                ConversationSidePaneScaffold(
                    visible = visible,
                    backHandlerEnabled = backEnabled,
                    onOpen = { visible = true },
                    onDismiss = { visible = false },
                    pane = { width, _, modifier ->
                        Box(
                            modifier.width(width).fillMaxSize().layout { measurable, constraints ->
                                val tickRead = paneTick
                                paneMeasures++
                                val placeable = measurable.measure(constraints)
                                layout(placeable.width + (tickRead and 0), placeable.height) {
                                    placeable.place(0, 0)
                                }
                            },
                        ) {
                            Text("会话栏")
                        }
                    },
                    content = { Box(Modifier.fillMaxSize()) { Text("聊天页") } },
                )
            }
        }
        advanceUi(300)
        paneMeasures = 0
        repeat(3) {
            paneTick++
            advanceUi(50)
        }
        assertEquals("侧栏完全收起时后台状态变化不应触发测量空转", 0, paneMeasures)

        visible = true
        advanceUi(400)
        assertTrue("侧栏展开时应挂载并测量侧栏内容", paneMeasures > 0)

        visible = false
        advanceUi(800)
        paneMeasures = 0
        repeat(3) {
            paneTick++
            advanceUi(50)
        }
        assertEquals("侧栏再次收起静止后应停止后台测量", 0, paneMeasures)
    }
}
