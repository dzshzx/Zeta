package com.dzshzx.zeta.ui.components

import android.app.Application
import android.content.ComponentName
import android.os.Looper
import androidx.activity.ComponentActivity
import androidx.compose.animation.core.MutableTransitionState
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.text.BasicTextField
import androidx.compose.foundation.text.input.TextFieldState
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import androidx.compose.runtime.snapshots.Snapshot
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.test.assertIsFocused
import androidx.compose.ui.test.assertIsNotFocused
import androidx.compose.ui.test.getUnclippedBoundsInRoot
import androidx.compose.ui.test.junit4.v2.createAndroidComposeRule
import androidx.compose.ui.test.onNodeWithTag
import androidx.compose.ui.test.onRoot
import androidx.compose.ui.test.performClick
import androidx.compose.ui.unit.dp
import androidx.navigationevent.DirectNavigationEventInput
import androidx.navigationevent.NavigationEvent
import androidx.navigationevent.NavigationEventDispatcher
import androidx.navigationevent.NavigationEventDispatcherOwner
import androidx.navigationevent.compose.LocalNavigationEventDispatcherOwner
import androidx.test.core.app.ApplicationProvider
import com.dzshzx.zeta.RobolectricTests
import com.dzshzx.zeta.ui.app.ZetaTheme
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Rule
import org.junit.Test
import org.junit.experimental.categories.Category
import org.junit.rules.ExternalResource
import org.junit.rules.RuleChain
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.Shadows
import org.robolectric.annotation.Config

@RunWith(RobolectricTestRunner::class)
@Category(RobolectricTests::class)
@Config(sdk = [37])
class SlideInPageLeavingTest {
    private val register =
        object : ExternalResource() {
            override fun before() {
                val app = ApplicationProvider.getApplicationContext<Application>()
                Shadows.shadowOf(app.packageManager)
                    .addActivityIfNotPresent(ComponentName(app, ComponentActivity::class.java))
            }
        }
    private val compose = createAndroidComposeRule<ComponentActivity>()

    @get:Rule val rules: RuleChain = RuleChain.outerRule(register).around(compose)

    private var visible by mutableStateOf(true)
    private var clicks = 0
    private val leavingSeen = mutableListOf<Boolean>()

    private fun show() {
        compose.setContent {
            SlideInPage(visible = visible) {
                leavingSeen += LocalPageLeaving.current
                Column {
                    Box(Modifier.size(100.dp).testTag("button").clickable { clicks++ })
                    BasicTextField(TextFieldState("字"), Modifier.testTag("field"))
                }
            }
        }
        compose.waitForIdle()
    }

    private fun frame() {
        compose.mainClock.advanceTimeByFrame()
        compose.waitForIdle()
    }

    private fun step(ms: Long = 16L) {
        compose.waitForIdle()
        Shadows.shadowOf(Looper.getMainLooper()).idle()
        compose.mainClock.advanceTimeBy(ms)
        Shadows.shadowOf(Looper.getMainLooper()).idle()
        compose.waitForIdle()
    }

    @Test
    fun tapsDuringTheExitDoNothing() {
        show()
        compose.onNodeWithTag("button").performClick()
        assertEquals("打开时能点", 1, clicks)
        compose.mainClock.autoAdvance = false
        visible = false
        frame()
        compose.onNodeWithTag("button").performClick()
        frame()
        assertEquals("退场途中点了不算", 1, clicks)
        assertEquals(true, leavingSeen.last())
    }

    @Test
    fun theExitClearsFocusInsideThePage() {
        show()
        compose.onNodeWithTag("field").performClick()
        compose.onNodeWithTag("field").assertIsFocused()
        compose.mainClock.autoAdvance = false
        visible = false
        frame()
        frame()
        compose.onNodeWithTag("field").assertIsNotFocused()
    }

    @Test
    fun reopeningMidExitTakesInputAgain() {
        show()
        compose.mainClock.autoAdvance = false
        visible = false
        frame()
        visible = true
        frame()
        compose.onNodeWithTag("button").performClick()
        frame()
        assertEquals(1, clicks)
        assertEquals(false, leavingSeen.last())
    }

    @Test
    fun freshTouchPassivelySelfHealsStuckPredictiveBackWithoutSwallowingClick() {
        val dispatcher = NavigationEventDispatcher()
        val input = DirectNavigationEventInput()
        dispatcher.addInput(input)
        val owner =
            object : NavigationEventDispatcherOwner {
                override val navigationEventDispatcher = dispatcher
            }
        var scrubbing = false
        val pageState = MutableTransitionState(true)
        compose.setContent {
            ZetaTheme {
                CompositionLocalProvider(LocalNavigationEventDispatcherOwner provides owner) {
                    SlideInPage(
                        state = pageState,
                        onBack = {},
                        onBackScrubChange = { scrubbing = it },
                    ) {
                        Box(Modifier.size(100.dp).testTag("button").clickable { clicks++ })
                    }
                }
            }
        }
        compose.waitForIdle()

        // 模拟 HyperOS 预测性返回中途丢 onBackCancelled，页面停在 progress=0.75
        compose.runOnUiThread {
            input.backStarted(
                NavigationEvent(swipeEdge = NavigationEvent.EDGE_RIGHT, progress = 0f),
            )
            input.backProgressed(
                NavigationEvent(swipeEdge = NavigationEvent.EDGE_RIGHT, progress = 0.75f),
            )
        }
        compose.waitForIdle()
        assertTrue("拖曳中途应处于缩小态", scrubbing)

        // 用户直接点/滑页面内容时：不吞点击，同时被动自愈回到全屏（scrubbing -> false）
        compose.onNodeWithTag("button").performClick()
        compose.mainClock.advanceTimeBy(600)
        compose.waitForIdle()
        assertEquals("被动自愈不得吞掉页面正常点击", 1, clicks)
        assertFalse("收到页面新按下事件后应自愈退出缩小态", scrubbing)
    }

    @Test
    fun bidirectionalPredictiveBackShiftsWithFingerAndStaysInsideViewport() {
        val dispatcher = NavigationEventDispatcher()
        val input = DirectNavigationEventInput()
        dispatcher.addInput(input)
        val owner =
            object : NavigationEventDispatcherOwner {
                override val navigationEventDispatcher = dispatcher
            }
        val pageState = MutableTransitionState(true)
        compose.setContent {
            ZetaTheme {
                CompositionLocalProvider(LocalNavigationEventDispatcherOwner provides owner) {
                    SlideInPage(state = pageState, onBack = {}) {
                        Box(Modifier.size(100.dp).testTag("content"))
                    }
                }
            }
        }
        compose.waitForIdle()
        val root = compose.onRoot().getUnclippedBoundsInRoot()
        val idle = compose.onNodeWithTag("content").getUnclippedBoundsInRoot()

        // 1. 左缘右拉：卡片向右偏，且纵向跟随 touchY 往下浮移
        compose.runOnUiThread {
            input.backStarted(
                NavigationEvent(
                    swipeEdge = NavigationEvent.EDGE_LEFT,
                    progress = 0f,
                    touchY = 400f,
                ),
            )
            input.backProgressed(
                NavigationEvent(
                    swipeEdge = NavigationEvent.EDGE_LEFT,
                    progress = 1f,
                    touchY = 650f,
                ),
            )
        }
        compose.waitForIdle()
        val leftSwipe = compose.onNodeWithTag("content").getUnclippedBoundsInRoot()
        assertTrue(
            "左缘右拖应向右移：idle=${idle.left} leftSwipe=${leftSwipe.left}",
            leftSwipe.left > idle.left,
        )
        assertTrue(
            "手指下移应带动卡片轻微下移：idle=${idle.top} leftSwipe=${leftSwipe.top}",
            leftSwipe.top > idle.top,
        )
        assertTrue(
            "卡片右缘不得越出屏外：right=${leftSwipe.right} root=${root.right}",
            leftSwipe.right <= root.right,
        )

        compose.runOnUiThread { input.backCancelled() }
        compose.mainClock.advanceTimeBy(600)
        compose.waitForIdle()

        // 2. 右缘左拉：卡片向左偏（顺手），对侧仍保留屏内安全边距
        compose.runOnUiThread {
            input.backStarted(
                NavigationEvent(
                    swipeEdge = NavigationEvent.EDGE_RIGHT,
                    progress = 0f,
                    touchY = 500f,
                ),
            )
            input.backProgressed(
                NavigationEvent(
                    swipeEdge = NavigationEvent.EDGE_RIGHT,
                    progress = 1f,
                    touchY = 500f,
                ),
            )
        }
        compose.waitForIdle()
        val rightSwipe = compose.onNodeWithTag("content").getUnclippedBoundsInRoot()
        assertTrue(
            "右缘左拖应比左缘右拖明显偏左：rightSwipe=${rightSwipe.left} leftSwipe=${leftSwipe.left}",
            rightSwipe.left < leftSwipe.left,
        )
        assertTrue("卡片左缘应保留在屏内：left=${rightSwipe.left}", rightSwipe.left >= 0.dp)

        compose.runOnUiThread { input.backCancelled() }
        compose.mainClock.advanceTimeBy(600)
        compose.waitForIdle()

        // 3. 触发手势位置偏置：高位触发（无纵拖）应明显高于低位触发，且四角均留在屏内
        val rootHeightPx = with(compose.density) { root.bottom.toPx() }
        compose.runOnUiThread {
            input.backStarted(
                NavigationEvent(
                    swipeEdge = NavigationEvent.EDGE_RIGHT,
                    progress = 0f,
                    touchY = rootHeightPx * 0.2f,
                ),
            )
            input.backProgressed(
                NavigationEvent(
                    swipeEdge = NavigationEvent.EDGE_RIGHT,
                    progress = 1f,
                    touchY = rootHeightPx * 0.2f,
                ),
            )
        }
        compose.waitForIdle()
        val topTrigger = compose.onNodeWithTag("content").getUnclippedBoundsInRoot()

        compose.runOnUiThread { input.backCancelled() }
        compose.mainClock.advanceTimeBy(600)
        compose.waitForIdle()

        compose.runOnUiThread {
            input.backStarted(
                NavigationEvent(
                    swipeEdge = NavigationEvent.EDGE_RIGHT,
                    progress = 0f,
                    touchY = rootHeightPx * 0.8f,
                ),
            )
            input.backProgressed(
                NavigationEvent(
                    swipeEdge = NavigationEvent.EDGE_RIGHT,
                    progress = 1f,
                    touchY = rootHeightPx * 0.8f,
                ),
            )
        }
        compose.waitForIdle()
        val bottomTrigger = compose.onNodeWithTag("content").getUnclippedBoundsInRoot()
        assertTrue(
            "低位触发卡片应明显低于高位触发：topTrigger=${topTrigger.top} bottomTrigger=${bottomTrigger.top}",
            bottomTrigger.top - topTrigger.top > 20.dp,
        )
        assertTrue("高位触发卡片顶缘不得越出屏外：top=${topTrigger.top}", topTrigger.top >= 0.dp)
        assertTrue(
            "低位触发卡片底缘不得越出屏外：bottom=${bottomTrigger.bottom} root=${root.bottom}",
            bottomTrigger.bottom <= root.bottom,
        )
    }

    @Test
    fun predictiveBackDuringEnterDoesNotFlashScrubCardAndStillCloses() {
        val dispatcher = NavigationEventDispatcher()
        val input = DirectNavigationEventInput()
        dispatcher.addInput(input)
        val owner =
            object : NavigationEventDispatcherOwner {
                override val navigationEventDispatcher = dispatcher
            }
        val pageState = MutableTransitionState(false)
        val scrubEvents = mutableListOf<Boolean>()
        var backCalls = 0
        compose.mainClock.autoAdvance = false
        compose.setContent {
            ZetaTheme {
                CompositionLocalProvider(LocalNavigationEventDispatcherOwner provides owner) {
                    SlideInPage(
                        state = pageState,
                        onBack = {
                            backCalls++
                            pageState.targetState = false
                        },
                        onBackScrubChange = { scrubEvents += it },
                    ) {
                        Box(Modifier.fillMaxSize().testTag("content"))
                    }
                }
            }
        }
        step(16)
        val root = compose.onRoot().getUnclippedBoundsInRoot()

        // 开始进场动画并在尚未落定（currentState == false）时发起预测性返回
        compose.runOnUiThread { pageState.targetState = true }
        step(32)
        assertFalse("进场动画中段 currentState 应仍为 false", pageState.currentState)
        assertTrue("进场动画中段 targetState 应为 true", pageState.targetState)
        compose.onNodeWithTag("content").assertExists()

        compose.runOnUiThread {
            input.backStarted(
                NavigationEvent(swipeEdge = NavigationEvent.EDGE_RIGHT, progress = 0f),
            )
            input.backProgressed(
                NavigationEvent(swipeEdge = NavigationEvent.EDGE_RIGHT, progress = 0.7f),
            )
        }
        step(16)

        val duringEnter = compose.onNodeWithTag("content").getUnclippedBoundsInRoot()
        assertTrue(
            "进场未落定起手势不得触发 onBackScrubChange(true)：events=$scrubEvents",
            scrubEvents.none { it },
        )
        assertEquals(
            "进场未落定起手势不得闪出缩卡（顶缘不得出现纵向缩放缩进）",
            root.top.value,
            duringEnter.top.value,
            0.5f,
        )

        // 即使进场动画在手势中途落定，起点锁存的 scrubAllowed=false 仍应保持不闪出缩卡
        step(600)
        assertTrue("进场动画现已落定", pageState.currentState)
        compose.runOnUiThread {
            input.backProgressed(
                NavigationEvent(swipeEdge = NavigationEvent.EDGE_RIGHT, progress = 0.85f),
            )
        }
        step(16)
        val afterEnterSettledMidGesture =
            compose.onNodeWithTag("content").getUnclippedBoundsInRoot()
        assertTrue("同一手势中途落定也不得突变为缩卡：events=$scrubEvents", scrubEvents.none { it })
        assertEquals(
            "同一手势中途落定顶缘应保持满屏无缩进",
            root.top.value,
            afterEnterSettledMidGesture.top.value,
            0.5f,
        )

        // 提交手势仍可正常触发 onBack 关闭页面
        compose.runOnUiThread { input.backCompleted() }
        step(16)
        assertEquals("进场中提交返回手势仍须触发 onBack", 1, backCalls)
        assertFalse("onBack 应已将页面切为退场", pageState.targetState)

        // 正向对照：重开并等待进场完全落定后，新一轮手势应正常触发缩卡与 onBackScrubChange(true)
        compose.runOnUiThread { pageState.targetState = true }
        step(600)
        assertTrue("重开后进场应已落定", pageState.currentState)
        compose.runOnUiThread {
            input.backStarted(
                NavigationEvent(swipeEdge = NavigationEvent.EDGE_RIGHT, progress = 0f),
            )
            input.backProgressed(
                NavigationEvent(swipeEdge = NavigationEvent.EDGE_RIGHT, progress = 0.7f),
            )
        }
        step(16)
        val settledSwipe = compose.onNodeWithTag("content").getUnclippedBoundsInRoot()
        assertTrue("落定后新一轮手势应触发 onBackScrubChange(true)：events=$scrubEvents", scrubEvents.last())
        assertTrue(
            "落定后新一轮手势应出现明显纵向缩卡：top=${settledSwipe.top} root.top=${root.top}",
            settledSwipe.top > root.top + 5.dp,
        )
        compose.runOnUiThread { input.backCancelled() }
        step(600)
    }

    @Test
    fun reopenMidExitReboundsSmoothlyAndNextNormalCloseExitsRight() {
        val dispatcher = NavigationEventDispatcher()
        val input = DirectNavigationEventInput()
        dispatcher.addInput(input)
        val owner =
            object : NavigationEventDispatcherOwner {
                override val navigationEventDispatcher = dispatcher
            }
        val pageState = MutableTransitionState(true)
        var scrubbing = false
        compose.mainClock.autoAdvance = false
        compose.setContent {
            ZetaTheme {
                CompositionLocalProvider(LocalNavigationEventDispatcherOwner provides owner) {
                    SlideInPage(
                        state = pageState,
                        onBack = { pageState.targetState = false },
                        onBackScrubChange = { scrubbing = it },
                    ) {
                        Box(Modifier.fillMaxSize().testTag("content"))
                    }
                }
            }
        }
        step(16)
        val idle = compose.onNodeWithTag("content").getUnclippedBoundsInRoot()

        // 1. 右缘预测性返回提交：卡片左滑退场
        compose.runOnUiThread {
            input.backStarted(
                NavigationEvent(swipeEdge = NavigationEvent.EDGE_RIGHT, progress = 0f),
            )
            input.backProgressed(
                NavigationEvent(swipeEdge = NavigationEvent.EDGE_RIGHT, progress = 0.8f),
            )
        }
        step(16)
        val scrubBounds = compose.onNodeWithTag("content").getUnclippedBoundsInRoot()
        assertTrue("右缘拖曳后应进入缩放态", scrubbing)
        assertTrue(
            "右缘拖曳后顶缘应出现明显缩卡缩进：top=${scrubBounds.top} idle.top=${idle.top}",
            scrubBounds.top > idle.top + 10.dp,
        )
        compose.runOnUiThread { input.backCompleted() }
        step(48)
        assertFalse(pageState.targetState)
        val exitingLeft = compose.onNodeWithTag("content").getUnclippedBoundsInRoot()
        assertTrue(
            "右缘返回提交后应向左滑出：idle.left=${idle.left} exiting.left=${exitingLeft.left}",
            exitingLeft.left < idle.left,
        )

        // 2. 退场中途重开：应通过弹簧平滑回弹（首帧仍处于缩放态而非瞬移满屏）
        compose.runOnUiThread { pageState.targetState = true }
        step(16)
        val reopenFirstFrame = compose.onNodeWithTag("content").getUnclippedBoundsInRoot()
        assertTrue("退场中途重开首帧应仍处于平滑回弹中", scrubbing)
        assertTrue(
            "退场中途重开不得单帧瞬移回满屏：reopen.top=${reopenFirstFrame.top} idle.top=${idle.top}",
            reopenFirstFrame.top > idle.top + 5.dp,
        )

        // 3. 在回弹尚未完全归零时立刻点普通关闭：必须向右退场，不得残留上次右缘手势的左滑方向
        compose.runOnUiThread { pageState.targetState = false }
        step(120)
        val normalCloseMidRebound = compose.onNodeWithTag("content").getUnclippedBoundsInRoot()
        assertTrue(
            "重开回弹中点普通关闭应向右滑出而非残留左滑：idle.left=${idle.left} actual.left=${normalCloseMidRebound.left}",
            normalCloseMidRebound.left > idle.left,
        )

        // 4. 退场中途再次重开并等回弹彻底归位后，再点普通关闭也必须向右滑出
        compose.runOnUiThread { pageState.targetState = true }
        step(600)
        assertFalse("回弹归位后 scrubbing 应为 false", scrubbing)
        val settledAfterReopen = compose.onNodeWithTag("content").getUnclippedBoundsInRoot()
        assertEquals(idle.top.value, settledAfterReopen.top.value, 0.5f)

        compose.runOnUiThread { pageState.targetState = false }
        step(96)
        val normalCloseAfterSettle = compose.onNodeWithTag("content").getUnclippedBoundsInRoot()
        assertTrue(
            "回弹归位后普通关闭应向右滑出：idle.left=${idle.left} actual.left=${normalCloseAfterSettle.left}",
            normalCloseAfterSettle.left > idle.left,
        )
        step(500)
    }

    @Test
    fun externalCloseAndClearingOnBackDuringExitDoNotFightExitPosture() {
        val dispatcher = NavigationEventDispatcher()
        val input = DirectNavigationEventInput()
        dispatcher.addInput(input)
        val owner =
            object : NavigationEventDispatcherOwner {
                override val navigationEventDispatcher = dispatcher
            }
        val pageState = MutableTransitionState(true)
        var hasOnBack by mutableStateOf(true)
        compose.mainClock.autoAdvance = false
        compose.setContent {
            ZetaTheme {
                CompositionLocalProvider(LocalNavigationEventDispatcherOwner provides owner) {
                    SlideInPage(
                        state = pageState,
                        onBack = if (hasOnBack) ({ pageState.targetState = false }) else null,
                    ) {
                        Box(Modifier.fillMaxSize().testTag("content"))
                    }
                }
            }
        }
        step(16)
        val idle = compose.onNodeWithTag("content").getUnclippedBoundsInRoot()

        // 场景 A：手势取消触发 settleToZero 回弹中段被外部关闭 -> back.cancel() 立即停掉回弹，退场姿态不反向撑回满屏
        compose.runOnUiThread {
            input.backStarted(
                NavigationEvent(swipeEdge = NavigationEvent.EDGE_RIGHT, progress = 0f),
            )
            input.backProgressed(
                NavigationEvent(swipeEdge = NavigationEvent.EDGE_RIGHT, progress = 0.85f),
            )
        }
        step(16)
        compose.runOnUiThread { input.backCancelled() }
        step(16)
        val topAfterCancel = compose.onNodeWithTag("content").getUnclippedBoundsInRoot().top
        assertTrue(
            "取消后首帧仍应处于缩放态：top=$topAfterCancel idle.top=${idle.top}",
            topAfterCancel > idle.top + 5.dp,
        )

        compose.runOnUiThread { pageState.targetState = false }
        step(16)
        val topAtExitStart = compose.onNodeWithTag("content").getUnclippedBoundsInRoot().top
        assertTrue(
            "外部关闭瞬间应停留在缩放态：top=$topAtExitStart idle.top=${idle.top}",
            topAtExitStart > idle.top + 5.dp,
        )
        step(96)
        val topDuringExitAfterCancel =
            compose.onNodeWithTag("content").getUnclippedBoundsInRoot().top
        assertEquals(
            "外部关闭应立即取消 settleToZero，退场中卡片缩进不得反向回弹归零",
            topAtExitStart.value,
            topDuringExitAfterCancel.value,
            0.5f,
        )

        // 重开并稳定，进入场景 B：手势退场中段再把 onBack 置空 -> LaunchedEffect(onBack == null) 守卫不反向回弹
        compose.runOnUiThread { pageState.targetState = true }
        step(600)
        assertEquals(
            idle.top.value,
            compose.onNodeWithTag("content").getUnclippedBoundsInRoot().top.value,
            0.5f,
        )

        compose.runOnUiThread {
            input.backStarted(
                NavigationEvent(swipeEdge = NavigationEvent.EDGE_RIGHT, progress = 0f),
            )
            input.backProgressed(
                NavigationEvent(swipeEdge = NavigationEvent.EDGE_RIGHT, progress = 0.8f),
            )
        }
        step(16)
        val topAtScrub = compose.onNodeWithTag("content").getUnclippedBoundsInRoot().top
        assertTrue(
            "二轮手势应处于缩放态：top=$topAtScrub idle.top=${idle.top}",
            topAtScrub > idle.top + 10.dp,
        )

        compose.runOnUiThread { pageState.targetState = false }
        step(16)
        compose.runOnUiThread { hasOnBack = false }
        step(96)
        val topDuringExitWithNullOnBack =
            compose.onNodeWithTag("content").getUnclippedBoundsInRoot().top
        assertEquals(
            "退场期置 onBack=null 不得触发回弹打架",
            topAtScrub.value,
            topDuringExitWithNullOnBack.value,
            0.5f,
        )
        step(500)
    }

    @Test
    fun childBackHandlerIsPoweredOffDuringExitWhileSlideInPageGuardAbsorbsBack() {
        val pageState = MutableTransitionState(true)
        var outerBacks = 0
        var childBacks = 0
        compose.mainClock.autoAdvance = false
        compose.setContent {
            ZetaTheme {
                BackHandler { outerBacks++ }
                SlideInPage(state = pageState, onBack = { pageState.targetState = false }) {
                    BackHandler { childBacks++ }
                    Box(Modifier.fillMaxSize().testTag("content"))
                }
            }
        }
        step(16)

        // 打开时子 BackHandler 正常接管返回键
        compose.runOnUiThread { compose.activity.onBackPressedDispatcher.onBackPressed() }
        step(16)
        assertEquals(1, childBacks)
        assertEquals(0, outerBacks)

        // 退场期间：子 BackHandler 立刻断电，同时 SlideInPage 退场守门吸收返回不穿透到外层
        compose.runOnUiThread { pageState.targetState = false }
        step(32)
        compose.runOnUiThread { compose.activity.onBackPressedDispatcher.onBackPressed() }
        step(16)
        assertEquals("退场期子 BackHandler 必须断电", 1, childBacks)
        assertEquals("退场期外层 BackHandler 不得被穿透", 0, outerBacks)

        // 退场中途重开：子 BackHandler 立即恢复接管
        compose.runOnUiThread { pageState.targetState = true }
        step(32)
        compose.runOnUiThread { compose.activity.onBackPressedDispatcher.onBackPressed() }
        step(16)
        assertEquals("退场中途重开后子 BackHandler 应恢复生效", 2, childBacks)
        assertEquals(0, outerBacks)

        // 彻底退场结束后，返回键交还外层
        compose.runOnUiThread { pageState.targetState = false }
        step(600)
        compose.runOnUiThread { compose.activity.onBackPressedDispatcher.onBackPressed() }
        step(16)
        assertEquals(2, childBacks)
        assertEquals("彻底退场结束后外层应恢复收到返回键", 1, outerBacks)
    }

    @Test
    fun navigationIsolationMidPredictiveBackResetsScrubCardDirectionAndCallback() {
        val dispatcher = NavigationEventDispatcher()
        val input = DirectNavigationEventInput()
        dispatcher.addInput(input)
        val owner =
            object : NavigationEventDispatcherOwner {
                override val navigationEventDispatcher = dispatcher
            }
        val pageState = MutableTransitionState(true)
        var isolated by mutableStateOf(false)
        val scrubEvents = mutableListOf<Boolean>()
        var contentIsolated = false
        compose.mainClock.autoAdvance = false
        compose.setContent {
            ZetaTheme {
                CompositionLocalProvider(
                    LocalNavigationEventDispatcherOwner provides owner,
                    LocalPageNavigationIsolated provides isolated,
                ) {
                    SlideInPage(
                        state = pageState,
                        onBack = { pageState.targetState = false },
                        onBackScrubChange = { scrubEvents += it },
                    ) {
                        contentIsolated = LocalPageNavigationIsolated.current
                        Box(Modifier.fillMaxSize().testTag("content"))
                    }
                }
            }
        }
        step(16)
        val idle = compose.onNodeWithTag("content").getUnclippedBoundsInRoot()
        assertFalse(contentIsolated)
        assertFalse(scrubEvents.last())

        // 1. 右缘预测性返回拖到 0.6f 进入缩卡态
        compose.runOnUiThread {
            input.backStarted(
                NavigationEvent(swipeEdge = NavigationEvent.EDGE_RIGHT, progress = 0f),
            )
            input.backProgressed(
                NavigationEvent(swipeEdge = NavigationEvent.EDGE_RIGHT, progress = 0.6f),
            )
        }
        step(16)
        val scrubbed = compose.onNodeWithTag("content").getUnclippedBoundsInRoot()
        assertTrue("拖到 0.6f 应上报 scrubbing=true：events=$scrubEvents", scrubEvents.last())
        assertTrue(
            "拖到 0.6f 应出现明显缩卡缩进：top=${scrubbed.top} idle.top=${idle.top}",
            scrubbed.top > idle.top + 5.dp,
        )

        // 2. 手势中途外部置 LocalPageNavigationIsolated = true（模拟上层压页，BackHandler 不派发 onCancel）
        compose.runOnUiThread { isolated = true }
        step(16)
        assertTrue("外部导航隔离须向内容透传 LocalPageNavigationIsolated", contentIsolated)
        step(600)
        val afterIsolation = compose.onNodeWithTag("content").getUnclippedBoundsInRoot()
        assertEquals(
            "外部导航隔离后应取消缩卡回弹至满屏",
            idle.top.value,
            afterIsolation.top.value,
            0.5f,
        )
        assertFalse(
            "外部导航隔离复位后 onBackScrubChange 须归 false：events=$scrubEvents",
            scrubEvents.last(),
        )
        compose.runOnUiThread { input.backCancelled() }
        step(16)

        // 3. 解除隔离后普通关闭：必须向右滑出（scrubbedSinceOpen 已清除，不得残留左滑方向）
        compose.runOnUiThread { isolated = false }
        step(16)
        assertFalse("解除隔离后内容应恢复非隔离态", contentIsolated)

        compose.runOnUiThread { pageState.targetState = false }
        step(96)
        val normalClose = compose.onNodeWithTag("content").getUnclippedBoundsInRoot()
        assertTrue(
            "隔离复位后普通关闭应向右滑出而非左滑：idle.left=${idle.left} actual.left=${normalClose.left}",
            normalClose.left > idle.left,
        )
        assertTrue("退场期间 SlideInPage 内部须向内容下传 LocalPageNavigationIsolated=true", contentIsolated)
        step(500)
    }

    @Test
    fun nestedChildSlideInPageFreezesOnParentLeavingAndReboundsSmoothlyOnReopen() {
        val dispatcher = NavigationEventDispatcher()
        val input = DirectNavigationEventInput()
        dispatcher.addInput(input)
        val owner =
            object : NavigationEventDispatcherOwner {
                override val navigationEventDispatcher = dispatcher
            }
        val parentState = MutableTransitionState(true)
        val childState = MutableTransitionState(true)
        val childScrubEvents = mutableListOf<Boolean>()
        var childSawLeaving = false
        var childSawNavIsolated = false
        compose.mainClock.autoAdvance = false
        compose.setContent {
            ZetaTheme {
                CompositionLocalProvider(LocalNavigationEventDispatcherOwner provides owner) {
                    SlideInPage(
                        state = parentState,
                        onBack = { parentState.targetState = false },
                    ) {
                        Box(Modifier.fillMaxSize().testTag("parent")) {
                            SlideInPage(
                                state = childState,
                                onBack = { childState.targetState = false },
                                onBackScrubChange = { childScrubEvents += it },
                            ) {
                                childSawLeaving = LocalPageLeaving.current
                                childSawNavIsolated = LocalPageNavigationIsolated.current
                                Box(Modifier.fillMaxSize().testTag("child"))
                            }
                        }
                    }
                }
            }
        }
        step(16)
        val idleParent = compose.onNodeWithTag("parent").getUnclippedBoundsInRoot()
        val idleChild = compose.onNodeWithTag("child").getUnclippedBoundsInRoot()
        assertFalse(childSawLeaving)
        assertFalse(childSawNavIsolated)

        // 1. 嵌套子 SlideInPage 拖到 0.6f
        compose.runOnUiThread {
            input.backStarted(
                NavigationEvent(swipeEdge = NavigationEvent.EDGE_RIGHT, progress = 0f),
            )
            input.backProgressed(
                NavigationEvent(swipeEdge = NavigationEvent.EDGE_RIGHT, progress = 0.6f),
            )
        }
        step(16)
        val scrubbedChild = compose.onNodeWithTag("child").getUnclippedBoundsInRoot()
        assertTrue("子页拖到 0.6f 应上报 scrubbing=true：events=$childScrubEvents", childScrubEvents.last())
        assertTrue(
            "子页拖到 0.6f 应出现明显缩卡：top=${scrubbedChild.top} idle.top=${idleChild.top}",
            scrubbedChild.top > idleChild.top + 5.dp,
        )
        assertEquals(
            "手势应由嵌套子页接管，父页保持满屏",
            idleParent.top.value,
            compose.onNodeWithTag("parent").getUnclippedBoundsInRoot().top.value,
            0.5f,
        )

        // 2. 父页开始退场（LocalPageLeaving = true）：子卡冻结当前缩进姿态随父页滑出，不反向撑回满屏
        compose.runOnUiThread { parentState.targetState = false }
        step(16)
        assertTrue("父页退场时子页须收到 LocalPageLeaving=true", childSawLeaving)
        assertTrue("父页退场时子页须收到 LocalPageNavigationIsolated=true", childSawNavIsolated)
        val topAtParentExitStart = compose.onNodeWithTag("child").getUnclippedBoundsInRoot().top
        assertEquals(
            "父页开始退场瞬间子卡缩进姿态应冻结不变",
            scrubbedChild.top.value,
            topAtParentExitStart.value,
            0.5f,
        )
        compose.runOnUiThread { input.backCancelled() }
        step(64)
        val parentMidExit = compose.onNodeWithTag("parent").getUnclippedBoundsInRoot()
        val childMidParentExit = compose.onNodeWithTag("child").getUnclippedBoundsInRoot()
        assertTrue(
            "父页应正在向右滑出：idle=${idleParent.left} actual=${parentMidExit.left}",
            parentMidExit.left > idleParent.left,
        )
        assertEquals(
            "父页退场过程中子卡须保持冻结缩进姿态随父退场",
            scrubbedChild.top.value,
            childMidParentExit.top.value,
            0.5f,
        )
        assertTrue("父页退场冻结缩卡期子页 scrubbing 应保持 true 防底页露空", childScrubEvents.last())

        // 3. 父页退场中途重开：子卡先平滑回弹（首帧仍缩卡、中段回弹、最终归零并上报 false）
        compose.runOnUiThread { parentState.targetState = true }
        step(16)
        assertFalse("父页重开后子页 LocalPageLeaving 应恢复 false", childSawLeaving)
        assertFalse("父页重开后子页 LocalPageNavigationIsolated 应恢复 false", childSawNavIsolated)
        val childReopenFirstFrame = compose.onNodeWithTag("child").getUnclippedBoundsInRoot()
        assertTrue("父页重开首帧子卡应仍处于平滑回弹中", childScrubEvents.last())
        assertTrue(
            "父页重开不得单帧瞬移回满屏：firstFrame.top=${childReopenFirstFrame.top} idle.top=${idleChild.top}",
            childReopenFirstFrame.top > idleChild.top + 5.dp,
        )
        step(64)
        val childMidRebound = compose.onNodeWithTag("child").getUnclippedBoundsInRoot()
        assertTrue(
            "父页重开中段子卡应向满屏平滑回弹：mid=${childMidRebound.top} frozen=${scrubbedChild.top}",
            childMidRebound.top < scrubbedChild.top - 2.dp &&
                childMidRebound.top > idleChild.top + 2.dp,
        )
        step(600)
        val childSettled = compose.onNodeWithTag("child").getUnclippedBoundsInRoot()
        assertEquals(
            "父页重开回弹结束后子卡应完全归零恢复满屏",
            idleChild.top.value,
            childSettled.top.value,
            0.5f,
        )
        assertFalse(
            "子卡回弹归零后 onBackScrubChange 须归 false：events=$childScrubEvents",
            childScrubEvents.last(),
        )

        // 4. 恢复后子页普通关闭须向右滑出（scrubbedSinceOpen 已在父页退场时清除）
        compose.runOnUiThread { childState.targetState = false }
        step(96)
        val childNormalClose = compose.onNodeWithTag("child").getUnclippedBoundsInRoot()
        assertTrue(
            "父页重开复位后子页普通关闭应向右滑出：idle.left=${idleChild.left} actual.left=${childNormalClose.left}",
            childNormalClose.left > idleChild.left,
        )
        step(500)
    }

    @Test
    fun sameFrameLowProgressBackAlwaysPairsScrubChangeFalseWithoutLeaking() {
        val dispatcher = NavigationEventDispatcher()
        val input = DirectNavigationEventInput()
        dispatcher.addInput(input)
        val owner =
            object : NavigationEventDispatcherOwner {
                override val navigationEventDispatcher = dispatcher
            }
        val pageState = MutableTransitionState(true)
        var closeOnBack = false
        val scrubEvents = mutableListOf<Boolean>()
        var eventsSnapshotInOnBack: List<Boolean>? = null
        compose.mainClock.autoAdvance = false
        compose.setContent {
            ZetaTheme {
                CompositionLocalProvider(LocalNavigationEventDispatcherOwner provides owner) {
                    SlideInPage(
                        state = pageState,
                        onBack = {
                            eventsSnapshotInOnBack = scrubEvents.toList()
                            if (closeOnBack) pageState.targetState = false
                        },
                        onBackScrubChange = { scrubEvents += it },
                    ) {
                        Box(Modifier.fillMaxSize().testTag("content"))
                    }
                }
            }
        }
        step(16)
        assertEquals(listOf(false), scrubEvents)

        fun startLowProgressBeforeRecomposition() {
            scrubEvents.clear()
            compose.runOnUiThread {
                input.backStarted(
                    NavigationEvent(swipeEdge = NavigationEvent.EDGE_RIGHT, progress = 0f),
                )
                Snapshot.sendApplyNotifications()
            }
            Shadows.shadowOf(Looper.getMainLooper()).idle()
            compose.mainClock.advanceTimeBy(0L, ignoreFrameDuration = true)
            assertEquals("低进度起手应在下次重组前同步上报 true", listOf(true), scrubEvents)
        }

        // 1. 同帧低进度 backStarted(0f) -> backCancelled()
        startLowProgressBeforeRecomposition()
        compose.runOnUiThread { input.backCancelled() }
        assertEquals("同帧低进度取消须立即补发配对 false", listOf(true, false), scrubEvents)
        step(16)
        step(600)
        assertEquals("同帧低进度取消重组后不得重复上报或泄漏 true", listOf(true, false), scrubEvents)

        // 2. 同帧低进度 backStarted(0f) -> backCompleted()（onBack 未关页，如弹出未保存确认框）
        closeOnBack = false
        eventsSnapshotInOnBack = null
        startLowProgressBeforeRecomposition()
        compose.runOnUiThread { input.backCompleted() }
        assertEquals(
            "onBack 回调执行前须先同步复位 scrubbing=false",
            listOf(true, false),
            eventsSnapshotInOnBack,
        )
        assertEquals("同帧低进度提交（未关页）须立即补发配对 false", listOf(true, false), scrubEvents)
        step(16)
        step(600)
        assertEquals("同帧低进度提交（未关页）重组后不得泄漏 true", listOf(true, false), scrubEvents)

        // 3. 同帧低进度 backStarted(0f) -> backCompleted()（onBack 关闭常驻 SlideInPage）
        closeOnBack = true
        eventsSnapshotInOnBack = null
        startLowProgressBeforeRecomposition()
        compose.runOnUiThread { input.backCompleted() }
        assertEquals(
            "关闭页面分支的 onBack 回调前须已同步复位 scrubbing=false",
            listOf(true, false),
            eventsSnapshotInOnBack,
        )
        step(16)
        step(600)
        assertFalse("页面应已完成退场", pageState.currentState)
        assertEquals("同帧低进度提交关页后不得永久泄漏 true", listOf(true, false), scrubEvents)

        // 4. 重开落定后：同帧低进度 backStarted(0f) -> 外部直接关闭（state.targetState = false）
        compose.runOnUiThread { pageState.targetState = true }
        step(600)
        assertTrue("重开后应已落定显示", pageState.currentState)
        startLowProgressBeforeRecomposition()
        compose.runOnUiThread { pageState.targetState = false }
        step(16)
        step(600)
        assertFalse("外部关闭后页面应已完成退场", pageState.currentState)
        assertEquals("同帧低进度起手后外部关闭须收到配对 false 不泄漏 true", listOf(true, false), scrubEvents)
    }
}
