package com.dzshzx.zeta.ui.components

import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.WindowInsetsSides
import androidx.compose.foundation.layout.fillMaxHeight
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.only
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.layout.windowInsetsPadding
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.verticalScroll
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableFloatStateOf
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.runtime.snapshots.Snapshot
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.hapticfeedback.HapticFeedback
import androidx.compose.ui.hapticfeedback.HapticFeedbackType
import androidx.compose.ui.layout.layout
import androidx.compose.ui.layout.onGloballyPositioned
import androidx.compose.ui.layout.positionInRoot
import androidx.compose.ui.platform.LocalHapticFeedback
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.test.click
import androidx.compose.ui.test.hasContentDescription
import androidx.compose.ui.test.onNodeWithTag
import androidx.compose.ui.test.onNodeWithText
import androidx.compose.ui.test.onRoot
import androidx.compose.ui.test.performTouchInput
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.dp
import androidx.core.graphics.Insets
import androidx.core.view.ViewCompat
import androidx.core.view.WindowInsetsCompat
import androidx.navigationevent.DirectNavigationEventInput
import androidx.navigationevent.NavigationEvent
import androidx.navigationevent.NavigationEventDispatcher
import androidx.navigationevent.NavigationEventDispatcherOwner
import androidx.navigationevent.compose.LocalNavigationEventDispatcherOwner
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.ui.ComposeUiTest
import com.dzshzx.zeta.ui.app.ZetaTheme
import com.dzshzx.zeta.ui.chat.ChatFindBar
import com.dzshzx.zeta.ui.chat.ChatFindState
import com.dzshzx.zeta.ui.chat.DrawerScaledBottomImeInsets
import com.dzshzx.zeta.ui.components.miuix.LongPressMenu
import com.dzshzx.zeta.ui.components.miuix.MenuEntry
import com.dzshzx.zeta.ui.components.miuix.MenuItem
import com.dzshzx.zeta.ui.components.miuix.barSafeInsets
import com.dzshzx.zeta.ui.components.miuix.barSafeWithImeInsets
import com.dzshzx.zeta.ui.layout.HeightClass
import com.dzshzx.zeta.ui.layout.LocalWindowLayout
import com.dzshzx.zeta.ui.layout.WidthClass
import com.dzshzx.zeta.ui.layout.ZetaWindowLayout
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Test
import org.robolectric.annotation.Config
import top.yukonga.miuix.kmp.basic.Text

class ConversationSidePaneScaffoldTest : ComposeUiTest(motionScale = 1f) {
    private var visible by mutableStateOf(false)
    private var backEnabled by mutableStateOf(true)
    private var opened by mutableIntStateOf(0)
    private var dismissed by mutableIntStateOf(0)
    private var outerBack by mutableIntStateOf(0)
    private var chatLeftPx by mutableFloatStateOf(-1f)
    private var paneWidth: Dp = Dp.Unspecified
    private var revealed = false
    private var closingSeen = false

    private fun createNavInput(): Pair<NavigationEventDispatcherOwner, DirectNavigationEventInput> {
        val dispatcher = NavigationEventDispatcher()
        val input = DirectNavigationEventInput()
        dispatcher.addInput(input)
        val owner =
            object : NavigationEventDispatcherOwner {
                override val navigationEventDispatcher = dispatcher
            }
        return owner to input
    }

    private fun stepFrame(ms: Long = 16L) = advanceUi(ms)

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
                    pane = { width, isRevealed, isClosing, modifier ->
                        paneWidth = width
                        revealed = isRevealed
                        closingSeen = isClosing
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
                        pane = { width, _, _, modifier ->
                            Box(modifier.width(width).fillMaxSize())
                        },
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
                    pane = { width, _, _, modifier ->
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
                    pane = { width, _, _, modifier ->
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
                    pane = { width, _, _, modifier ->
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
                    pane = { width, _, _, modifier ->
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
                    pane = { width, _, _, modifier ->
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

    @Test
    fun predictiveBackMidCloseIsSilentlyAbsorbedWithoutTeleportOrLeak() {
        val (owner, input) = createNavInput()
        var chatClicks = 0
        var paneClicks = 0
        visible = true
        compose.mainClock.autoAdvance = false
        compose.setContent {
            ZetaTheme(darkTheme = false) {
                CompositionLocalProvider(LocalNavigationEventDispatcherOwner provides owner) {
                    BackHandler(enabled = true) { outerBack++ }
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
                        pane = { width, isRevealed, isClosing, modifier ->
                            paneWidth = width
                            revealed = isRevealed
                            closingSeen = isClosing
                            Box(
                                modifier.width(width).fillMaxSize().clickable { paneClicks++ },
                            ) {
                                Text("会话栏")
                            }
                        },
                        content = {
                            Box(
                                Modifier.fillMaxSize().onGloballyPositioned {
                                    chatLeftPx = it.positionInRoot().x
                                },
                            ) {
                                Box(
                                    Modifier.size(80.dp)
                                        .align(Alignment.CenterEnd)
                                        .testTag("chat_btn")
                                        .clickable { chatClicks++ },
                                ) {
                                    Text("聊天页")
                                }
                            }
                        },
                    )
                }
            }
        }
        advanceUi(300)
        val openPos = paneWidthPx()
        val closeGuardPx = with(compose.density) { 4.dp.toPx() }
        assertEquals(openPos, chatLeftPx, 1f)
        assertFalse(closingSeen)

        // 触发关闭动画并推进到中段（offset > 4dp）
        visible = false
        var steps = 0
        while (chatLeftPx > openPos * 0.55f && steps < 40) {
            stepFrame(16L)
            steps++
        }
        assertTrue(
            "应停在关闭动画中段 (chatLeftPx=$chatLeftPx, closeGuardPx=$closeGuardPx, openPos=$openPos)",
            chatLeftPx > closeGuardPx + 20f && chatLeftPx < openPos * 0.75f,
        )
        assertTrue("关闭中段 isClosing 应为真", closingSeen)
        assertTrue(
            "关闭中段不得残留 commonClose 语义",
            compose
                .onAllNodes(hasContentDescription(Strings.commonClose()))
                .fetchSemanticsNodes()
                .isEmpty(),
        )

        // 关闭中段点聊天区与侧栏区均不得穿透触发点击或重复 dismiss
        compose.onRoot().performTouchInput { click(Offset(right - 10f, center.y)) }
        compose.waitForIdle()
        assertEquals("关闭守门期内点聊天页不应穿透点击", 0, chatClicks)
        assertEquals("关闭守门期内点聊天页不应重复 dismiss", 0, dismissed)

        compose.onRoot().performTouchInput { click(Offset(chatLeftPx * 0.5f, center.y)) }
        compose.waitForIdle()
        assertEquals(
            "关闭动画期点侧栏区应被 Initial swallowAll 吞噬 (chatLeftPx=$chatLeftPx, closing=$closingSeen, revealed=$revealed)",
            0,
            paneClicks,
        )

        // 视频原复现路径：关闭中段右缘发起预测性返回并取消/完成，绝不瞬移回 openPos、不卡 Open、不穿透外层
        val beforeBack = chatLeftPx
        compose.runOnUiThread {
            input.backStarted(
                NavigationEvent(swipeEdge = NavigationEvent.EDGE_RIGHT, progress = 0f),
            )
            input.backProgressed(
                NavigationEvent(swipeEdge = NavigationEvent.EDGE_RIGHT, progress = 0.25f),
            )
        }
        stepFrame(16L)
        assertTrue(
            "关闭中段预测性返回不得瞬移回满开位 (before=$beforeBack, now=$chatLeftPx, open=$openPos)",
            chatLeftPx <= beforeBack + 1f,
        )
        compose.runOnUiThread { input.backCancelled() }
        stepFrame(16L)
        assertTrue(
            "关闭中段取消返回不得弹回满开位 (before=$beforeBack, now=$chatLeftPx)",
            chatLeftPx <= beforeBack + 1f,
        )
        assertEquals("关闭中段取消返回不得穿透外层", 0, outerBack)

        if (chatLeftPx > closeGuardPx + 2f) {
            compose.runOnUiThread { input.backCompleted() }
            stepFrame(16L)
            assertEquals("关闭守门期（>4dp）提交返回应被静默吸收不穿透外层", 0, outerBack)
        }

        // 推进至落入 <= 4dp 尾段（仍在 closing / revealed 内或紧贴收尾），聊天页立即放开且侧栏仍屏蔽读屏/触摸
        var sawTailRelease = false
        var tailSteps = 0
        while (chatLeftPx > PaneRestTolerancePx && tailSteps < 120) {
            stepFrame(8L)
            tailSteps++
            if (chatLeftPx <= closeGuardPx && chatLeftPx > PaneRestTolerancePx) {
                sawTailRelease = true
                compose.onNodeWithText("聊天页").assertExists()
                compose.onNodeWithText("会话栏").assertDoesNotExist()
                assertTrue("最后 4dp 尾段侧栏仍应处于 closing", closingSeen)
                compose.onRoot().performTouchInput { click(Offset(1f, center.y)) }
                compose.waitForIdle()
                assertEquals("最后 4dp 尾段点侧栏仍须吞噬零误触", 0, paneClicks)
                compose.onRoot().performTouchInput { click(Offset(right - 10f, center.y)) }
                compose.waitForIdle()
                assertEquals("落入 <=4dp 后聊天页应立刻放开交互", 1, chatClicks)
                break
            }
        }
        assertTrue("应实际经过 (0.5px, 4dp] 尾段以验证单侧放开不双曝", sawTailRelease)

        advanceUi(800)
        assertTrue("最终应彻底收敛关闭 (chatLeftPx=$chatLeftPx)", chatLeftPx < PaneRestTolerancePx)
        assertFalse(revealed)
        assertFalse(closingSeen)
        assertEquals(0, outerBack)
        assertEquals(0, dismissed)
    }

    @Test
    fun predictiveBackMidOpenScrubsLeftFromCurrentOffsetWithoutJumpingToFull() {
        val (owner, input) = createNavInput()
        visible = false
        compose.mainClock.autoAdvance = false
        compose.setContent {
            ZetaTheme(darkTheme = false) {
                CompositionLocalProvider(LocalNavigationEventDispatcherOwner provides owner) {
                    BackHandler(enabled = true) { outerBack++ }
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
                        pane = { width, isRevealed, isClosing, modifier ->
                            paneWidth = width
                            revealed = isRevealed
                            closingSeen = isClosing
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
        advanceUi(300)
        val openPos = paneWidthPx()
        assertTrue(chatLeftPx < 0.5f)

        // 触发展开动画并停在约 0.3 * width 处
        visible = true
        var steps = 0
        while (chatLeftPx < openPos * 0.25f && steps < 40) {
            stepFrame(8L)
            steps++
        }
        val midOpenPos = chatLeftPx
        assertTrue(
            "展开动画应停在约 0.3 * width (midOpenPos=$midOpenPos, openPos=$openPos)",
            midOpenPos in (openPos * 0.2f)..(openPos * 0.5f),
        )

        // 展开中途发起预测性返回：必须锚定当前位向左缩，绝不越界跳满到 openPos
        compose.runOnUiThread {
            input.backStarted(
                NavigationEvent(swipeEdge = NavigationEvent.EDGE_RIGHT, progress = 0f),
            )
            input.backProgressed(
                NavigationEvent(swipeEdge = NavigationEvent.EDGE_RIGHT, progress = 0.05f),
            )
        }
        compose.waitForIdle()
        val at05 = chatLeftPx
        assertTrue(
            "起手 p=0.05 不得越界跳满 (midOpenPos=$midOpenPos, at05=$at05, openPos=$openPos)",
            at05 <= midOpenPos + 1f,
        )

        compose.runOnUiThread {
            input.backProgressed(
                NavigationEvent(swipeEdge = NavigationEvent.EDGE_RIGHT, progress = 0.5f),
            )
        }
        compose.waitForIdle()
        val at50 = chatLeftPx
        assertTrue("拖至 p=0.5 应严格从当前位继续向左缩 (at05=$at05, at50=$at50)", at50 < at05 - 5f)
        assertEquals(
            "p=0.5 位移应按当前锚点比例缩退",
            midOpenPos * (1f - 0.55f * 0.5f),
            at50,
            6f,
        )

        // 取消返回后因意图仍为 Open，应平滑回到满开位
        compose.runOnUiThread { input.backCancelled() }
        advanceUi(800)
        assertEquals("取消返回后应归位到 Open", openPos, chatLeftPx, 1.5f)
        assertEquals(0, dismissed)
        assertEquals(0, outerBack)
    }

    @Test
    fun externalCloseOrDisposeDuringPredictiveBackDoesNotBounceToOpen() {
        val (owner, input) = createNavInput()
        var mounted by mutableStateOf(true)
        visible = true
        compose.mainClock.autoAdvance = false
        compose.setContent {
            ZetaTheme(darkTheme = false) {
                CompositionLocalProvider(LocalNavigationEventDispatcherOwner provides owner) {
                    BackHandler(enabled = true) { outerBack++ }
                    if (mounted) {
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
                            pane = { width, isRevealed, isClosing, modifier ->
                                paneWidth = width
                                revealed = isRevealed
                                closingSeen = isClosing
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
        }
        advanceUi(300)
        val openPos = paneWidthPx()

        // 场景 A：预测性返回途中外部置 visible = false，不得触发 onCancel 弹回 Open
        compose.runOnUiThread {
            input.backStarted(
                NavigationEvent(swipeEdge = NavigationEvent.EDGE_RIGHT, progress = 0f),
            )
            input.backProgressed(
                NavigationEvent(swipeEdge = NavigationEvent.EDGE_RIGHT, progress = 0.5f),
            )
        }
        compose.waitForIdle()
        val scrubbedPos = chatLeftPx
        assertTrue(
            "预测性返回应已向左缩退 (scrubbedPos=$scrubbedPos, openPos=$openPos)",
            scrubbedPos < openPos * 0.85f,
        )

        visible = false
        var maxAfterExternalClose = 0f
        repeat(10) {
            stepFrame(16L)
            maxAfterExternalClose = maxOf(maxAfterExternalClose, chatLeftPx)
        }
        compose.runOnUiThread { input.backCancelled() }
        repeat(10) {
            stepFrame(16L)
            maxAfterExternalClose = maxOf(maxAfterExternalClose, chatLeftPx)
        }
        assertTrue(
            "外部置 visible=false 后绝不得弹回 Open (scrubbed=$scrubbedPos, max=$maxAfterExternalClose)",
            maxAfterExternalClose <= scrubbedPos + 1f,
        )
        advanceUi(800)
        assertTrue("外部关闭后应收敛至 Closed (chatLeftPx=$chatLeftPx)", chatLeftPx < 0.5f)
        assertEquals(0, dismissed)
        assertEquals(0, outerBack)

        // 场景 B：再次打开并进入预测性返回途中移除组件，不得触发 onCancel 弹回或误回调
        visible = true
        advanceUi(800)
        assertEquals(openPos, chatLeftPx, 1.5f)
        compose.runOnUiThread {
            input.backStarted(
                NavigationEvent(swipeEdge = NavigationEvent.EDGE_RIGHT, progress = 0f),
            )
            input.backProgressed(
                NavigationEvent(swipeEdge = NavigationEvent.EDGE_RIGHT, progress = 0.5f),
            )
        }
        compose.waitForIdle()

        mounted = false
        compose.waitForIdle()
        compose.runOnUiThread { input.backCancelled() }
        advanceUi(200)
        assertEquals(0, opened)
        assertEquals(0, dismissed)
        assertEquals(0, outerBack)
    }

    @Test
    fun predictiveBackPast91PercentSurvivesWithoutSelfCancel() {
        val (owner, input) = createNavInput()
        visible = true
        compose.mainClock.autoAdvance = false
        compose.setContent {
            ZetaTheme(darkTheme = false) {
                CompositionLocalProvider(LocalNavigationEventDispatcherOwner provides owner) {
                    BackHandler(enabled = true) { outerBack++ }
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
                        pane = { width, isRevealed, isClosing, modifier ->
                            paneWidth = width
                            revealed = isRevealed
                            closingSeen = isClosing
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
        advanceUi(300)
        val openPos = paneWidthPx()

        compose.runOnUiThread {
            input.backStarted(
                NavigationEvent(swipeEdge = NavigationEvent.EDGE_RIGHT, progress = 0f),
            )
            input.backProgressed(
                NavigationEvent(swipeEdge = NavigationEvent.EDGE_RIGHT, progress = 0.5f),
            )
            input.backProgressed(
                NavigationEvent(swipeEdge = NavigationEvent.EDGE_RIGHT, progress = 0.95f),
            )
        }
        stepFrame(16L)
        assertEquals("拖过 91% 不应提前自杀关闭", 0, dismissed)
        assertFalse("拖过 91% 期间不应进入 closing 相位", closingSeen)
        assertTrue(
            "拖过 91% 应保持跟手缩退而非弹回满开 (chatLeftPx=$chatLeftPx, openPos=$openPos)",
            chatLeftPx in (openPos * 0.35f)..(openPos * 0.60f),
        )
        assertTrue(
            "拖过 91% 期间仍应保留打开态遮罩",
            compose
                .onAllNodes(hasContentDescription(Strings.commonClose()))
                .fetchSemanticsNodes()
                .isNotEmpty(),
        )

        compose.runOnUiThread {
            input.backProgressed(
                NavigationEvent(swipeEdge = NavigationEvent.EDGE_RIGHT, progress = 1.0f),
            )
        }
        stepFrame(16L)
        assertEquals("拖至 100% 抬手前不应自杀", 0, dismissed)
        assertEquals(openPos * (1f - 0.55f), chatLeftPx, 3f)

        // 提交完成正常关闭
        compose.runOnUiThread { input.backCompleted() }
        advanceUi(800)
        assertEquals(1, dismissed)
        assertTrue(chatLeftPx < 0.5f)
        assertEquals(0, outerBack)
    }

    @Test
    fun rightFlingOpenNeverFlickersScrimOrIsClosing() {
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
                    pane = { width, isRevealed, isClosing, modifier ->
                        paneWidth = width
                        revealed = isRevealed
                        closingSeen = isClosing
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
        advanceUi(300)
        val openPos = paneWidthPx()

        // 在未过半处高速向右甩开，验证整个甩动过程绝不闪断遮罩、绝不置 isClosing = true
        val startX = dragStartX()
        compose.onRoot().performTouchInput {
            down(Offset(startX, center.y))
            val totalDx = openPos * 0.35f
            repeat(5) { moveBy(Offset(totalDx / 5f, 0f), delayMillis = 12) }
            up()
        }

        var sawFlingFrame = false
        repeat(60) {
            stepFrame(16L)
            if (chatLeftPx > PaneRestTolerancePx) {
                if (opened == 0) sawFlingFrame = true
                assertFalse(
                    "向右甩开期间绝不应出现 isClosing=true (chatLeftPx=$chatLeftPx, opened=$opened)",
                    closingSeen,
                )
                assertTrue(
                    "向右甩开期间 commonClose 遮罩绝不应闪断 (chatLeftPx=$chatLeftPx, opened=$opened)",
                    compose
                        .onAllNodes(hasContentDescription(Strings.commonClose()))
                        .fetchSemanticsNodes()
                        .isNotEmpty(),
                )
            }
            if (opened == 1 && chatLeftPx >= openPos - 1f) return@repeat
        }
        assertTrue("应实际经历松手后甩开动画帧", sawFlingFrame)
        assertEquals(1, opened)
        assertEquals(0, dismissed)
        assertEquals(openPos, chatLeftPx, 1.5f)
    }

    @Test
    fun leftFlingCloseMidFlightAbsorbsBackWithoutBouncingOpen() {
        val (owner, input) = createNavInput()
        visible = true
        compose.mainClock.autoAdvance = false
        compose.setContent {
            ZetaTheme(darkTheme = false) {
                CompositionLocalProvider(LocalNavigationEventDispatcherOwner provides owner) {
                    BackHandler(enabled = true) { outerBack++ }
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
                        pane = { width, isRevealed, isClosing, modifier ->
                            paneWidth = width
                            revealed = isRevealed
                            closingSeen = isClosing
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
        advanceUi(300)
        val openPos = paneWidthPx()
        val closeGuardPx = with(compose.density) { 4.dp.toPx() }

        // 在未过半处高速向左甩关：松手后 visible 仍为 true，但 flingingTo == Closed
        compose.onRoot().performTouchInput {
            down(Offset(openPos, center.y))
            val totalDx = -openPos * 0.35f
            repeat(5) { moveBy(Offset(totalDx / 5f, 0f), delayMillis = 12) }
            up()
        }
        stepFrame(16L)
        assertTrue(
            "向左甩关中段应处于未收敛中间位 (chatLeftPx=$chatLeftPx, openPos=$openPos)",
            chatLeftPx > closeGuardPx + 10f && chatLeftPx < openPos - 10f,
        )
        assertTrue("向左甩关中段即使 visible 尚未回调也应立即进入 closing", closingSeen)

        val beforeBack = chatLeftPx
        compose.runOnUiThread {
            input.backStarted(
                NavigationEvent(swipeEdge = NavigationEvent.EDGE_RIGHT, progress = 0f),
            )
            input.backProgressed(
                NavigationEvent(swipeEdge = NavigationEvent.EDGE_RIGHT, progress = 0.3f),
            )
            input.backCancelled()
        }
        stepFrame(16L)
        assertTrue(
            "向左甩关中段返回绝不得瞬移或弹回 Open (before=$beforeBack, now=$chatLeftPx)",
            chatLeftPx <= beforeBack + 1f,
        )
        assertEquals("向左甩关中段返回应被静默守门吸收不穿透外层", 0, outerBack)

        advanceUi(800)
        assertTrue("向左甩关最终应停在 Closed (chatLeftPx=$chatLeftPx)", chatLeftPx < 0.5f)
        assertEquals(1, dismissed)
        assertEquals(0, outerBack)
    }

    @Test
    fun scrubBackRescalesProportionallyWhenPaneWidthChangesWithoutSnapping() {
        val (owner, input) = createNavInput()
        var containerWidth by mutableStateOf(300.dp)
        visible = true
        compose.mainClock.autoAdvance = false
        compose.setContent {
            ZetaTheme(darkTheme = false) {
                CompositionLocalProvider(LocalNavigationEventDispatcherOwner provides owner) {
                    Box(Modifier.width(containerWidth).fillMaxHeight()) {
                        ConversationSidePaneScaffold(
                            visible = visible,
                            backHandlerEnabled = true,
                            onOpen = { visible = true },
                            onDismiss = { visible = false },
                            pane = { width, isRevealed, isClosing, modifier ->
                                paneWidth = width
                                revealed = isRevealed
                                closingSeen = isClosing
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
        }
        advanceUi(300)
        val width1 = paneWidthPx()
        assertEquals(width1, chatLeftPx, 1f)

        compose.runOnUiThread {
            input.backStarted(
                NavigationEvent(swipeEdge = NavigationEvent.EDGE_RIGHT, progress = 0f),
            )
            input.backProgressed(
                NavigationEvent(swipeEdge = NavigationEvent.EDGE_RIGHT, progress = 0.5f),
            )
        }
        compose.waitForIdle()
        val ratio1 = chatLeftPx / width1
        assertEquals("p=0.5 比例应为 1 - 0.55*0.5", 1f - 0.55f * 0.5f, ratio1, 0.03f)

        // scrubBack 持锁期间修改容器宽度：不得吸附回满开或零点，必须按比例随新宽度缩放
        containerWidth = 375.dp
        stepFrame(16L)
        stepFrame(16L)
        val width2 = paneWidthPx()
        assertTrue("新侧栏宽度应大于旧宽度 (w1=$width1, w2=$width2)", width2 > width1 + 20f)
        assertEquals(
            "改宽后位移应按原比例缩放而非吸附到满开 (w2=$width2, chatLeftPx=$chatLeftPx)",
            width2 * ratio1,
            chatLeftPx,
            4f,
        )

        compose.runOnUiThread {
            input.backProgressed(
                NavigationEvent(swipeEdge = NavigationEvent.EDGE_RIGHT, progress = 0.8f),
            )
        }
        compose.waitForIdle()
        assertEquals(
            "改宽后继续拖动应基于新宽度平滑缩退",
            width2 * (1f - 0.55f * 0.8f),
            chatLeftPx,
            4f,
        )
    }

    @Test
    fun chatFindBarHasNoLifoStealingAgainstDrawerOpenOrCloseGuard() {
        val (owner, input) = createNavInput()
        val find = ChatFindState().apply { open() }
        visible = true
        compose.mainClock.autoAdvance = false
        compose.setContent {
            ZetaTheme(darkTheme = false) {
                CompositionLocalProvider(LocalNavigationEventDispatcherOwner provides owner) {
                    BackHandler(enabled = true) { outerBack++ }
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
                        pane = { width, isRevealed, isClosing, modifier ->
                            paneWidth = width
                            revealed = isRevealed
                            closingSeen = isClosing
                            Box(modifier.width(width).fillMaxSize()) { Text("会话栏") }
                        },
                        content = {
                            Box(
                                Modifier.fillMaxSize().onGloballyPositioned {
                                    chatLeftPx = it.positionInRoot().x
                                },
                            ) {
                                if (find.active) {
                                    ChatFindBar(
                                        find = find,
                                        earlierLeft = 0,
                                        earlierProblem = null,
                                    )
                                }
                            }
                        },
                    )
                }
            }
        }
        advanceUi(300)
        val closeGuardPx = with(compose.density) { 4.dp.toPx() }

        // 1. 抽屉展开态按返回：由抽屉消费，ChatFindBar 不得抢占
        compose.runOnUiThread { input.backCompleted() }
        stepFrame(16L)
        assertEquals(1, dismissed)
        assertFalse(visible)
        assertTrue("抽屉展开时按返回不应误关 ChatFindBar", find.active)
        assertEquals(0, outerBack)

        // 2. 抽屉关闭动画中段（> 4dp）按返回：由抽屉关闭守门吸收，ChatFindBar 不得按 LIFO 抢占
        assertTrue("应已进入关闭相位", closingSeen)
        assertTrue(
            "应仍处于关闭守门期内 (chatLeftPx=$chatLeftPx, closeGuardPx=$closeGuardPx)",
            chatLeftPx > closeGuardPx + 10f,
        )
        compose.runOnUiThread { input.backCompleted() }
        stepFrame(16L)
        assertEquals("关闭守门期内按返回不应再次触发 onDismiss", 1, dismissed)
        assertTrue("抽屉关闭守门期内 ChatFindBar 不得抢占返回键", find.active)
        assertEquals(0, outerBack)

        // 3. 抽屉关闭结束后按返回：ChatFindBar 立即恢复接管并关闭自身
        advanceUi(800)
        assertTrue(chatLeftPx < 0.5f)
        compose.runOnUiThread { input.backCompleted() }
        stepFrame(16L)
        assertFalse("抽屉关闭后 ChatFindBar 应正常响应返回键并关闭", find.active)
        assertEquals(0, outerBack)

        // 4. 查找栏关闭后再按返回：落到外层
        compose.runOnUiThread { input.backCompleted() }
        stepFrame(16L)
        assertEquals(
            "查找栏关闭后按返回应落到外层 (find=${find.active}, chatLeftPx=$chatLeftPx, closing=$closingSeen, revealed=$revealed, dismissed=$dismissed)",
            1,
            outerBack,
        )
    }

    @Test
    @Config(qualifiers = "w960dp-h720dp-land-320dpi")
    fun permanentDualPaneCollapseKeepsDrawingOnFirstFrameAndImmediatelyIsolatesBack() {
        val (owner, input) = createNavInput()
        val tabletLayout =
            ZetaWindowLayout(
                widthDp = 960.dp,
                heightDp = 720.dp,
                widthClass = WidthClass.Expanded,
                heightClass = HeightClass.Medium,
            )
        var paneBacks = 0
        var paneClicks = 0
        var paneOccluded = true
        var paneNavIsolated = false
        var paneLifecycleState = androidx.lifecycle.Lifecycle.State.INITIALIZED
        var panePlacedWidth = 0
        visible = true
        compose.mainClock.autoAdvance = false
        compose.setContent {
            CompositionLocalProvider(
                LocalWindowLayout provides tabletLayout,
                LocalNavigationEventDispatcherOwner provides owner,
            ) {
                ZetaTheme(darkTheme = false) {
                    BackHandler(enabled = true) { outerBack++ }
                    ConversationSidePaneScaffold(
                        visible = visible,
                        backHandlerEnabled = true,
                        onOpen = { visible = true },
                        onDismiss = { visible = false },
                        pane = { width, isRevealed, isClosing, modifier ->
                            paneWidth = width
                            revealed = isRevealed
                            closingSeen = isClosing
                            paneOccluded = LocalPageOccluded.current
                            paneNavIsolated = LocalPageNavigationIsolated.current
                            paneLifecycleState =
                                androidx.lifecycle.compose.LocalLifecycleOwner.current.lifecycle
                                    .currentState
                            BackHandler(enabled = true) { paneBacks++ }
                            Box(
                                modifier
                                    .testTag("perm_pane")
                                    .onGloballyPositioned { panePlacedWidth = it.size.width }
                                    .clickable { paneClicks++ },
                            ) {
                                Text("常驻侧栏")
                            }
                        },
                        content = { Box(Modifier.fillMaxSize()) { Text("主内容") } },
                    )
                }
            }
        }
        advanceUi(300)
        assertFalse("展开态常驻侧栏不应遮挡", paneOccluded)
        assertFalse("展开态常驻侧栏不应隔离返回键", paneNavIsolated)
        assertFalse("展开态常驻侧栏 isClosing 应为假", closingSeen)
        assertEquals(androidx.lifecycle.Lifecycle.State.RESUMED, paneLifecycleState)
        assertTrue("展开态常驻侧栏应正常排版摆放", panePlacedWidth > 0)

        compose.runOnUiThread { input.backCompleted() }
        stepFrame(16L)
        assertEquals("展开态返回键应命中侧栏内部处理器", 1, paneBacks)
        assertEquals(0, outerBack)

        // 触发收起动画首帧：仍保持非遮挡绘制（防白屏），同时立即隔离返回键并吞掉触摸、透传 isClosing = true
        visible = false
        stepFrame(16L)
        assertTrue(
            "收起动画首帧 isClosing 应为真 (closing=$closingSeen, revealed=$revealed, occluded=$paneOccluded, navIsolated=$paneNavIsolated, width=$panePlacedWidth)",
            closingSeen,
        )
        assertFalse("收起动画首帧 occluded 必须为假以保持绘制防白屏", paneOccluded)
        assertEquals(
            "收起动画首帧生命周期不应提前钳制到 CREATED",
            androidx.lifecycle.Lifecycle.State.RESUMED,
            paneLifecycleState,
        )
        assertTrue("收起动画首帧必须立即隔离侧栏导航事件", paneNavIsolated)

        compose.runOnUiThread { input.backCompleted() }
        stepFrame(16L)
        assertEquals("收起动画首帧侧栏内部 BackHandler 不得再拦截返回键", 1, paneBacks)
        assertEquals("收起动画首帧返回键应落到外层", 1, outerBack)

        compose.onRoot().performTouchInput { click(Offset(20f, center.y)) }
        compose.waitForIdle()
        assertEquals("收起动画期点击常驻侧栏应被 Initial swallowAll 吞噬", 0, paneClicks)

        advanceUi(800)
        compose.onNodeWithText("常驻侧栏").assertDoesNotExist()
    }

    @Test
    fun backDuringRightDragHoldIsSilentlyAbsorbedWithoutLeakingToOuter() {
        val (owner, input) = createNavInput()
        var haptics = 0
        val fakeHaptic =
            object : HapticFeedback {
                override fun performHapticFeedback(hapticFeedbackType: HapticFeedbackType) {
                    haptics++
                }
            }
        visible = false
        compose.mainClock.autoAdvance = false
        compose.setContent {
            ZetaTheme(darkTheme = false) {
                CompositionLocalProvider(
                    LocalNavigationEventDispatcherOwner provides owner,
                    LocalHapticFeedback provides fakeHaptic,
                ) {
                    BackHandler(enabled = true) { outerBack++ }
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
                        pane = { width, isRevealed, isClosing, modifier ->
                            paneWidth = width
                            revealed = isRevealed
                            closingSeen = isClosing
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
        advanceUi(300)
        val openPos = paneWidthPx()

        dragAndHold(openPos * 0.4f)
        assertTrue("向右拖住后抽屉应已露出 (chatLeftPx=$chatLeftPx)", chatLeftPx > 10f)
        assertFalse(visible)
        assertFalse(closingSeen)
        assertEquals(0, haptics)
        val heldPos = chatLeftPx

        compose.runOnUiThread { input.backCompleted() }
        stepFrame(16L)
        assertEquals("向右拖住态按返回不得穿透到外层", 0, outerBack)
        assertEquals("向右拖住态按返回不得触发 onOpen", 0, opened)
        assertEquals("向右拖住态按返回不得触发 onDismiss", 0, dismissed)
        assertEquals("向右拖住态按返回应静默吸收，不得触发 dismiss 震动", 0, haptics)
        assertEquals("向右拖住态静默吸收后位置应保持稳定", heldPos, chatLeftPx, 2f)

        compose.onRoot().performTouchInput {
            moveBy(Offset.Zero, delayMillis = 200)
            up()
        }
        advanceUi(800)
        assertTrue("未过半松手后应归位关闭 (chatLeftPx=$chatLeftPx)", chatLeftPx < PaneRestTolerancePx)
        assertEquals(0, opened)
        assertEquals(0, dismissed)
        assertEquals(0, outerBack)
    }

    @Test
    fun backDuringRightFlingOpenInterruptsAndCollapsesWithoutCallingOnOpen() {
        val (owner, input) = createNavInput()
        visible = false
        compose.mainClock.autoAdvance = false
        compose.setContent {
            ZetaTheme(darkTheme = false) {
                CompositionLocalProvider(LocalNavigationEventDispatcherOwner provides owner) {
                    BackHandler(enabled = true) { outerBack++ }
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
                        pane = { width, isRevealed, isClosing, modifier ->
                            paneWidth = width
                            revealed = isRevealed
                            closingSeen = isClosing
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
        advanceUi(300)
        val openPos = paneWidthPx()
        val closeGuardPx = with(compose.density) { 4.dp.toPx() }

        val startX = dragStartX()
        compose.onRoot().performTouchInput {
            down(Offset(startX, center.y))
            val totalDx = openPos * 0.35f
            repeat(5) { moveBy(Offset(totalDx / 5f, 0f), delayMillis = 12) }
            up()
        }
        stepFrame(16L)
        assertEquals("甩开中段尚未回调 onOpen", 0, opened)
        assertFalse(visible)
        assertFalse(closingSeen)
        assertTrue(
            "向右甩开中段应处于中间位 (chatLeftPx=$chatLeftPx, openPos=$openPos)",
            chatLeftPx > PaneRestTolerancePx && chatLeftPx < openPos - 10f,
        )

        compose.runOnUiThread { input.backCompleted() }
        stepFrame(16L)
        assertEquals("向右甩开中段按返回不得穿透到外层", 0, outerBack)
        if (chatLeftPx > closeGuardPx + 2f) {
            compose.runOnUiThread { input.backCompleted() }
            stepFrame(16L)
            assertEquals("打断后收起守门期内按返回不得穿透到外层", 0, outerBack)
        }

        advanceUi(800)
        assertTrue(
            "向右甩开被返回打断后应平滑收起至 Closed (chatLeftPx=$chatLeftPx)",
            chatLeftPx < PaneRestTolerancePx,
        )
        assertFalse(revealed)
        assertFalse(closingSeen)
        assertFalse(visible)
        assertEquals("向右甩开被返回打断后不得回调 onOpen", 0, opened)
        assertEquals("原 visible 为假，打断收起不应回调 onDismiss", 0, dismissed)
        assertEquals(0, outerBack)
    }

    @Test
    fun externalCloseDuringPredictiveBackEntersClosingAndIsolatesPaneOnSameFrame() {
        val (owner, input) = createNavInput()
        var paneNavIsolated = false
        var paneBackEnabled by mutableStateOf(false)
        var tornFrames = 0
        var paneBacks = 0
        var paneClicks = 0
        var chatClicks = 0
        visible = true
        compose.mainClock.autoAdvance = false
        compose.setContent {
            ZetaTheme(darkTheme = false) {
                CompositionLocalProvider(LocalNavigationEventDispatcherOwner provides owner) {
                    BackHandler(enabled = true) { outerBack++ }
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
                        pane = { width, isRevealed, isClosing, modifier ->
                            paneWidth = width
                            revealed = isRevealed
                            closingSeen = isClosing
                            paneNavIsolated = LocalPageNavigationIsolated.current
                            if (!visible && isRevealed && (!isClosing || !paneNavIsolated)) {
                                tornFrames++
                            }
                            BackHandler(enabled = paneBackEnabled) { paneBacks++ }
                            Box(
                                modifier.width(width).fillMaxSize().clickable { paneClicks++ },
                            ) {
                                Text("会话栏")
                            }
                        },
                        content = {
                            Box(
                                Modifier.fillMaxSize().onGloballyPositioned {
                                    chatLeftPx = it.positionInRoot().x
                                },
                            ) {
                                Box(
                                    Modifier.size(80.dp).align(Alignment.CenterEnd).clickable {
                                        chatClicks++
                                    },
                                ) {
                                    Text("聊天页")
                                }
                            }
                        },
                    )
                }
            }
        }
        advanceUi(300)
        val openPos = paneWidthPx()
        val closeGuardPx = with(compose.density) { 4.dp.toPx() }
        assertEquals(openPos, chatLeftPx, 1f)
        assertFalse(closingSeen)
        assertFalse(paneNavIsolated)

        compose.runOnUiThread {
            input.backStarted(
                NavigationEvent(swipeEdge = NavigationEvent.EDGE_RIGHT, progress = 0f),
            )
            input.backProgressed(
                NavigationEvent(swipeEdge = NavigationEvent.EDGE_RIGHT, progress = 0.5f),
            )
        }
        compose.waitForIdle()
        assertTrue(
            "预测性返回应已缩退并处于守门阈值之上 (chatLeftPx=$chatLeftPx, openPos=$openPos)",
            chatLeftPx < openPos * 0.85f && chatLeftPx > closeGuardPx + 20f,
        )
        assertFalse(closingSeen)
        assertFalse(paneNavIsolated)

        // 外部置 visible = false 后仅推进单帧，验证同帧即进入 closing/closeGuarded，零相位撕裂
        paneBackEnabled = true
        visible = false
        Snapshot.sendApplyNotifications()
        compose.mainClock.advanceTimeByFrame()

        assertEquals("外部置 visible=false 首帧不得出现相位撕裂", 0, tornFrames)
        assertTrue("外部置 visible=false 同帧应立即进入 closing", closingSeen)
        assertTrue("外部置 visible=false 同帧应立即隔离侧栏导航", paneNavIsolated)

        // 同帧内依次结束进行中的预测性返回手势与再次触发返回：均须被守卫/closeGuarded 吸收，不触发侧栏与外层
        compose.runOnUiThread {
            input.backCompleted()
            input.backCompleted()
        }
        assertEquals("首帧结束预测性返回不得触发 onDismiss", 0, dismissed)
        assertEquals("首帧侧栏内部 BackHandler 必须已断电", 0, paneBacks)
        assertEquals("首帧返回键必须由 closeGuarded 吸收不穿透外层", 0, outerBack)

        assertTrue(
            "外部关闭后不得残留 commonClose 语义",
            compose
                .onAllNodes(hasContentDescription(Strings.commonClose()))
                .fetchSemanticsNodes()
                .isEmpty(),
        )
        assertTrue(
            "点击验证时仍应处于守门期内 (chatLeftPx=$chatLeftPx)",
            chatLeftPx > closeGuardPx + 10f,
        )
        compose.onRoot().performTouchInput { click(Offset(chatLeftPx * 0.5f, center.y)) }
        compose.waitForIdle()
        assertEquals("外部关闭后抽屉侧必须立即吞触", 0, paneClicks)

        compose.onRoot().performTouchInput { click(Offset(right - 10f, center.y)) }
        compose.waitForIdle()
        assertEquals("外部关闭守门期内聊天页不得点穿", 0, chatClicks)
        assertEquals("外部关闭守门期内聊天页不得重复 dismiss", 0, dismissed)

        advanceUi(800)
        assertTrue("最终应收敛关闭 (chatLeftPx=$chatLeftPx)", chatLeftPx < PaneRestTolerancePx)
        assertEquals(0, tornFrames)
        assertFalse(revealed)
        assertFalse(closingSeen)
        assertEquals(0, dismissed)
        assertEquals(0, paneBacks)
        assertEquals(0, outerBack)
    }

    @Test
    fun rightSwipeDuringCloseTailReopensDrawer() {
        show(initiallyVisible = true)
        advanceUi(300)
        val openPos = paneWidthPx()
        val closeGuardPx = with(compose.density) { 4.dp.toPx() }
        assertEquals(openPos, chatLeftPx, 1f)

        visible = false
        var sawTail = false
        var steps = 0
        while (chatLeftPx > PaneRestTolerancePx && steps < 160) {
            stepFrame(8L)
            steps++
            if (chatLeftPx <= closeGuardPx && chatLeftPx > PaneRestTolerancePx) {
                sawTail = true
                break
            }
        }
        assertTrue(
            "应实际命中 (0.5px, 4dp] 关闭尾段 (chatLeftPx=$chatLeftPx, closeGuardPx=$closeGuardPx)",
            sawTail,
        )
        assertTrue("关闭尾段内 isClosing 仍应为真", closingSeen)
        assertTrue("关闭尾段内 revealed 仍应为真", revealed)

        drag(openPos * 0.7f, startX = dragStartX())
        assertEquals("关闭尾段 (0.5px, 4dp] 右滑应直接重开抽屉并回调 onOpen", 1, opened)
        assertEquals(0, dismissed)
        assertTrue(visible)
        assertEquals("关闭尾段右滑后应回到满开位", openPos, chatLeftPx, 1.5f)
        assertFalse(closingSeen)
    }

    @Test
    fun rightDragOnChatMidClosePullsDrawerBackOpenWhileBlockingUnderlyingContent() {
        val vertical = androidx.compose.foundation.ScrollState(0)
        var chatClicks = 0
        visible = true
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
                    pane = { width, isRevealed, isClosing, modifier ->
                        paneWidth = width
                        revealed = isRevealed
                        closingSeen = isClosing
                        Box(modifier.width(width).fillMaxSize()) { Text("会话栏") }
                    },
                    content = {
                        Column(
                            Modifier.fillMaxSize()
                                .onGloballyPositioned { chatLeftPx = it.positionInRoot().x }
                                .verticalScroll(vertical),
                        ) {
                            Box(
                                Modifier.fillMaxWidth().height(320.dp).clickable { chatClicks++ },
                            ) {
                                Text("聊天页")
                            }
                            Box(Modifier.fillMaxWidth().height(1600.dp))
                        }
                    },
                )
            }
        }
        advanceUi(300)
        val openPos = paneWidthPx()
        val closeGuardPx = with(compose.density) { 4.dp.toPx() }
        assertEquals(openPos, chatLeftPx, 1f)

        visible = false
        var steps = 0
        while (chatLeftPx > openPos * 0.50f && steps < 40) {
            stepFrame(8L)
            steps++
        }
        assertTrue(
            "应停在关闭动画中段 (chatLeftPx=$chatLeftPx, closeGuardPx=$closeGuardPx, openPos=$openPos)",
            chatLeftPx > closeGuardPx + 20f && chatLeftPx <= openPos * 0.55f,
        )
        assertTrue("关闭中段应处于 closing", closingSeen)

        // 守门期内纵向滑动不得滚穿底层聊天页
        val scrollStartX = chatLeftPx + with(compose.density) { 16.dp.toPx() }
        compose.onRoot().performTouchInput {
            down(Offset(scrollStartX, center.y + 80f))
            repeat(4) { moveBy(Offset(0f, -30f), delayMillis = 8) }
            up()
        }
        compose.waitForIdle()
        assertEquals("关闭守门期内纵向滑动不得滚穿底层聊天页", 0, vertical.value)
        assertEquals("关闭守门期内不得点穿底层聊天页", 0, chatClicks)
        assertEquals("关闭守门期内不得重复 dismiss", 0, dismissed)
        assertTrue(
            "反手右拖前仍应处于守门期中段 (chatLeftPx=$chatLeftPx)",
            chatLeftPx > closeGuardPx + 20f,
        )

        // 聊天区反手向右拖回抽屉，松手后应重开并回调 onOpen
        val dragStart = chatLeftPx + with(compose.density) { 16.dp.toPx() }
        val dragBy = openPos * 0.55f
        compose.onRoot().performTouchInput {
            down(Offset(dragStart, center.y))
            repeat(20) { moveBy(Offset(dragBy / 20f, 0f), delayMillis = 16) }
            up()
        }
        advanceUi(800)
        assertEquals("关闭中段聊天区反手右拖应重开抽屉并回调 onOpen", 1, opened)
        assertEquals(0, dismissed)
        assertTrue(visible)
        assertEquals("反手右拖拉回后应停在满开位", openPos, chatLeftPx, 1.5f)
        assertFalse(closingSeen)
        assertEquals(0, chatClicks)
        assertEquals(0, vertical.value)
    }

    @Test
    fun rightDragOnChatMidLeftFlingPullsDrawerBackOpenWithoutDismiss() {
        var chatClicks = 0
        visible = true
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
                    pane = { width, isRevealed, isClosing, modifier ->
                        paneWidth = width
                        revealed = isRevealed
                        closingSeen = isClosing
                        Box(modifier.width(width).fillMaxSize()) { Text("会话栏") }
                    },
                    content = {
                        Box(
                            Modifier.fillMaxSize().onGloballyPositioned {
                                chatLeftPx = it.positionInRoot().x
                            },
                        ) {
                            Box(
                                Modifier.size(80.dp).align(Alignment.CenterEnd).clickable {
                                    chatClicks++
                                },
                            ) {
                                Text("聊天页")
                            }
                        }
                    },
                )
            }
        }
        advanceUi(300)
        val openPos = paneWidthPx()
        val closeGuardPx = with(compose.density) { 4.dp.toPx() }
        assertEquals(openPos, chatLeftPx, 1f)

        // 高速向左甩关后在半途拦截
        compose.onRoot().performTouchInput {
            down(Offset(openPos, center.y))
            val totalDx = -openPos * 0.35f
            repeat(5) { moveBy(Offset(totalDx / 5f, 0f), delayMillis = 12) }
            up()
        }
        var steps = 0
        while (chatLeftPx > openPos * 0.50f && steps < 40) {
            stepFrame(8L)
            steps++
        }
        assertTrue(
            "向左甩关中段应处于守门阈值之上 (chatLeftPx=$chatLeftPx, closeGuardPx=$closeGuardPx, openPos=$openPos)",
            chatLeftPx > closeGuardPx + 20f && chatLeftPx < openPos * 0.65f,
        )
        assertTrue("向左甩关中段应处于 closing", closingSeen)
        assertTrue("甩关未落定前 visible 仍为真", visible)
        assertEquals(0, dismissed)

        val dragStart = chatLeftPx + with(compose.density) { 16.dp.toPx() }
        val dragBy = openPos * 0.55f
        compose.onRoot().performTouchInput {
            down(Offset(dragStart, center.y))
            repeat(20) { moveBy(Offset(dragBy / 20f, 0f), delayMillis = 16) }
            up()
        }
        advanceUi(800)
        assertEquals("左甩中段反手右拖拉回不得回调 onDismiss", 0, dismissed)
        assertEquals("原 visible 为真，拉回后不应重复回调 onOpen", 0, opened)
        assertTrue(visible)
        assertEquals("左甩中段反手右拖拉回后应回到满开位", openPos, chatLeftPx, 1.5f)
        assertFalse(closingSeen)
        assertEquals(0, chatClicks)
    }
}
