package com.dzshzx.zeta.ui.components

import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.WindowInsetsSides
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.only
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.layout.windowInsetsPadding
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.verticalScroll
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableFloatStateOf
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.layout.layout
import androidx.compose.ui.layout.onGloballyPositioned
import androidx.compose.ui.layout.positionInRoot
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.test.click
import androidx.compose.ui.test.onNodeWithTag
import androidx.compose.ui.test.onNodeWithText
import androidx.compose.ui.test.onRoot
import androidx.compose.ui.test.performTouchInput
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.dp
import androidx.core.graphics.Insets
import androidx.core.view.ViewCompat
import androidx.core.view.WindowInsetsCompat
import com.dzshzx.zeta.ui.ComposeUiTest
import com.dzshzx.zeta.ui.app.ZetaTheme
import com.dzshzx.zeta.ui.chat.DrawerScaledBottomImeInsets
import com.dzshzx.zeta.ui.components.miuix.LongPressMenu
import com.dzshzx.zeta.ui.components.miuix.MenuEntry
import com.dzshzx.zeta.ui.components.miuix.MenuItem
import com.dzshzx.zeta.ui.components.miuix.barSafeInsets
import com.dzshzx.zeta.ui.components.miuix.barSafeWithImeInsets
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Test
import top.yukonga.miuix.kmp.basic.Text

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
            ZetaTheme(darkTheme = false) {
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

    private fun dragStartX(): Float = with(compose.density) { 40.dp.toPx() }

    private fun drag(byPx: Float, startX: Float = dragStartX()) {
        compose.onRoot().performTouchInput {
            down(Offset(startX, center.y))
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

    private fun dragAndHold(byPx: Float, startX: Float = dragStartX()) {
        compose.onRoot().performTouchInput {
            down(Offset(startX, center.y))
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
            ZetaTheme(darkTheme = false) {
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
            ZetaTheme(darkTheme = false) {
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

    @Test
    fun leftEdgeSwipeYieldsToSystemBackWhileInnerClicksAndContentDragWork() {
        var edgeClicks = 0
        visible = false
        compose.mainClock.autoAdvance = false
        compose.setContent {
            ZetaTheme(darkTheme = false) {
                ConversationSidePaneScaffold(
                    visible = visible,
                    backHandlerEnabled = true,
                    onOpen = {
                        opened++
                        visible = true
                    },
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
                        ) {
                            Box(
                                Modifier.size(48.dp).testTag("edge_btn").clickable { edgeClicks++ },
                            )
                        }
                    },
                )
            }
        }
        advanceUi(300)

        // 左缘 0..24dp 内向右滑动应让给系统返回，不拉出抽屉
        val insideEdgePx = with(compose.density) { 10.dp.toPx() }
        drag(paneWidthPx() * 0.7f, startX = insideEdgePx)
        assertEquals("左缘系统返回带内横滑不应打开抽屉", 0, opened)
        assertTrue("左缘横滑后聊天页应保持贴左 (chatLeftPx=$chatLeftPx)", chatLeftPx < 0.5f)

        // 左缘带内的普通点击按钮仍须正常响应
        compose.onNodeWithTag("edge_btn").performTouchInput {
            click(Offset(with(compose.density) { 10.dp.toPx() }, center.y))
        }
        advanceUi(100)
        assertEquals("左缘带内按钮点击不应被拦截", 1, edgeClicks)

        // 系统返回手势区更宽（例如 36dp）时，30dp 处同样让出
        val widerGesturePx = with(compose.density) { 36.dp.toPx().toInt() }
        compose.runOnUiThread {
            val content = compose.activity.findViewById<android.view.View>(android.R.id.content)
            val insets =
                WindowInsetsCompat.Builder()
                    .setInsets(
                        WindowInsetsCompat.Type.systemGestures(),
                        Insets.of(widerGesturePx, 0, 0, 0),
                    )
                    .build()
            ViewCompat.dispatchApplyWindowInsets(content, insets)
        }
        advanceUi(100)
        drag(paneWidthPx() * 0.7f, startX = with(compose.density) { 30.dp.toPx() })
        assertEquals("宽于 24dp 的 systemGestures 左缘区内横滑不应打开抽屉", 0, opened)

        // 超过 systemGestures 左缘区后正常拉出抽屉
        drag(paneWidthPx() * 0.7f, startX = with(compose.density) { 48.dp.toPx() })
        assertEquals("左缘系统返回带外横滑应正常打开抽屉", 1, opened)
    }

    @Test
    fun nonOverflowHorizontalScrollLocksHorizontalDragWithoutBlockingVerticalScroll() {
        visible = false
        val vertical = androidx.compose.foundation.ScrollState(0)
        compose.mainClock.autoAdvance = false
        compose.setContent {
            ZetaTheme(darkTheme = false) {
                ConversationSidePaneScaffold(
                    visible = visible,
                    backHandlerEnabled = true,
                    onOpen = {
                        opened++
                        visible = true
                    },
                    onDismiss = { visible = false },
                    pane = { width, _, modifier ->
                        paneWidth = width
                        Box(modifier.width(width).fillMaxSize())
                    },
                    content = {
                        Column(
                            Modifier.fillMaxSize()
                                .onGloballyPositioned { chatLeftPx = it.positionInRoot().x }
                                .verticalScroll(vertical),
                        ) {
                            Box(
                                Modifier.fillMaxWidth()
                                    .height(220.dp)
                                    .testTag("short_code")
                                    .horizontalScrollOnOverflow(rememberScrollState()),
                            ) {
                                Text("short line")
                            }
                            Box(Modifier.fillMaxWidth().height(1600.dp))
                        }
                    },
                )
            }
        }
        advanceUi(300)

        // 在未溢出的代码块上横向滑动不应误拉出侧栏抽屉
        compose.onNodeWithTag("short_code").performTouchInput {
            down(Offset(with(compose.density) { 60.dp.toPx() }, center.y))
            val dragDist = paneWidthPx() * 0.7f
            repeat(20) { moveBy(Offset(dragDist / 20, 0f), delayMillis = 20) }
            up()
        }
        advanceUi(600)
        assertEquals("短代码块横滑不应触发抽屉打开", 0, opened)
        assertTrue("短代码块横滑后抽屉应保持关闭 (chatLeftPx=$chatLeftPx)", chatLeftPx < 0.5f)

        // 在同一代码块上纵向滑动仍应正常驱动垂直滚动
        compose.onNodeWithTag("short_code").performTouchInput {
            down(Offset(with(compose.density) { 60.dp.toPx() }, bottom - 20f))
            repeat(15) { moveBy(Offset(0f, -20f), delayMillis = 16) }
            up()
        }
        advanceUi(300)
        assertTrue("代码块上纵向滑动应正常透传垂直滚动 (scroll=${vertical.value})", vertical.value > 0)
    }

    @Test
    fun longPressMenuMicroJitterDoesNotHijackDrawerAndSlowTapStillClicks() {
        var clicks = 0
        visible = false
        compose.mainClock.autoAdvance = false
        compose.setContent {
            ZetaTheme(darkTheme = false) {
                ConversationSidePaneScaffold(
                    visible = visible,
                    backHandlerEnabled = true,
                    onOpen = {
                        opened++
                        visible = true
                    },
                    onDismiss = { visible = false },
                    pane = { width, _, modifier ->
                        paneWidth = width
                        Box(modifier.width(width).fillMaxSize())
                    },
                    content = {
                        Box(
                            Modifier.fillMaxSize().onGloballyPositioned {
                                chatLeftPx = it.positionInRoot().x
                            },
                        ) {
                            LongPressMenu(
                                entries = listOf(MenuEntry(listOf(MenuItem("复制消息", onClick = {})))),
                                modifier = Modifier.align(Alignment.Center),
                            ) {
                                Box(
                                    Modifier.size(width = 200.dp, height = 72.dp)
                                        .testTag("bubble")
                                        .clickable { clicks++ },
                                ) {
                                    Text("消息内容")
                                }
                            }
                        }
                    },
                )
            }
        }
        advanceUi(300)

        // 慢速点击（200ms 蓄力期轻微抖动后抬手）仍应触发子控件点击，不误弹菜单也不开抽屉
        compose.onNodeWithTag("bubble").performTouchInput {
            down(center)
            moveBy(Offset.Zero, delayMillis = 160)
            moveBy(Offset(6f, 0f), delayMillis = 40)
            up()
        }
        advanceUi(300)
        assertEquals("蓄力期微抖后短按抬手应照常触发点击", 1, clicks)
        assertEquals("慢速微抖点击不应打开抽屉", 0, opened)

        // 长按蓄力后轻微水平手抖应保持长按并弹出菜单，抽屉不被劫持
        compose.onNodeWithTag("bubble").performTouchInput {
            down(center)
            moveBy(Offset.Zero, delayMillis = 160)
            moveBy(Offset(12f, 0f), delayMillis = 80)
            moveBy(Offset(10f, 0f), delayMillis = 80)
            moveBy(Offset(-4f, 0f), delayMillis = 220)
            up()
        }
        advanceUi(800)
        assertEquals("长按水平微抖应弹出菜单而非被抽屉劫持", 1, placed("复制消息"))
        assertEquals("长按水平微抖不应打开抽屉", 0, opened)
        assertTrue("长按期间抽屉位移应保持为 0 (chatLeftPx=$chatLeftPx)", chatLeftPx < 0.5f)
    }

    @Test
    fun bottomBarConsumesImeProportionallyToContinuousDrawerProgress() {
        var bottomBarBottomPx by mutableFloatStateOf(-1f)
        var rootBottomPx by mutableFloatStateOf(-1f)
        visible = false
        compose.mainClock.autoAdvance = false
        compose.setContent {
            ZetaTheme(darkTheme = false) {
                ConversationSidePaneScaffold(
                    visible = visible,
                    backHandlerEnabled = true,
                    onOpen = { visible = true },
                    onDismiss = { visible = false },
                    pane = { width, _, modifier ->
                        paneWidth = width
                        Box(modifier.width(width).fillMaxSize())
                    },
                    content = {
                        val base = barSafeInsets().only(WindowInsetsSides.Bottom)
                        val withIme = barSafeWithImeInsets().only(WindowInsetsSides.Bottom)
                        val progress = LocalSidePaneProgress.current ?: { 0f }
                        val scaled =
                            remember(base, withIme, progress) {
                                DrawerScaledBottomImeInsets(base, withIme, progress)
                            }
                        Box(
                            Modifier.fillMaxSize().onGloballyPositioned {
                                rootBottomPx = it.positionInRoot().y + it.size.height
                            },
                        ) {
                            Box(
                                Modifier.align(Alignment.BottomCenter)
                                    .windowInsetsPadding(scaled)
                                    .fillMaxWidth()
                                    .height(56.dp)
                                    .onGloballyPositioned {
                                        bottomBarBottomPx = it.positionInRoot().y + it.size.height
                                    },
                            )
                        }
                    },
                )
            }
        }
        advanceUi(300)

        val imePx = with(compose.density) { 300.dp.roundToPx() }
        dispatchWindowInsets(ime = Insets.of(0, 0, 0, imePx), imeVisible = true)
        advanceUi(100)

        val closedInset = rootBottomPx - bottomBarBottomPx
        assertEquals("抽屉关闭时应消费全量 IME 高度", imePx.toFloat(), closedInset, 2f)

        // 拖至约一半：IME 消费应按 1 - progress 连续缩减，而非二值跳变
        dragAndHold(paneWidthPx() * 0.5f)
        val halfInset = rootBottomPx - bottomBarBottomPx
        assertTrue(
            "抽屉半开时 IME 消费应落在 (0, imePx) 中间区间 (halfInset=$halfInset, imePx=$imePx)",
            halfInset > imePx * 0.25f && halfInset < imePx * 0.75f,
        )

        // 继续拖至完全打开并松手：IME 消费平滑归零
        compose.onRoot().performTouchInput {
            val rest = paneWidthPx() * 0.6f
            repeat(10) { moveBy(Offset(rest / 10, 0f), delayMillis = 20) }
            up()
        }
        advanceUi(800)
        val openInset = rootBottomPx - bottomBarBottomPx
        assertEquals("抽屉完全展开时底栏 IME 消费应归零", 0f, openInset, 2f)
    }
}
