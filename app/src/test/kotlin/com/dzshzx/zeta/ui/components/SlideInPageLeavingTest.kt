package com.dzshzx.zeta.ui.components

import android.app.Application
import android.content.ComponentName
import androidx.activity.ComponentActivity
import androidx.compose.animation.core.MutableTransitionState
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.text.BasicTextField
import androidx.compose.foundation.text.input.TextFieldState
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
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
}
