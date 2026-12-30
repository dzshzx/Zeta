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
import androidx.compose.ui.test.onNodeWithTag
import androidx.compose.ui.test.performClick
import androidx.compose.ui.unit.dp
import androidx.navigationevent.NavigationEvent
import androidx.navigationevent.compose.LocalNavigationEventDispatcherOwner
import androidx.test.core.app.ApplicationProvider
import com.dzshzx.zeta.ui.app.ZetaTheme
import com.dzshzx.zeta.ui.createTestNavInput
import com.dzshzx.zeta.ui.guardedAndroidComposeRule
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Rule
import org.junit.Test
import org.junit.rules.ExternalResource
import org.junit.rules.RuleChain
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.Shadows
import org.robolectric.annotation.Config

@RunWith(RobolectricTestRunner::class)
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
    private val compose = guardedAndroidComposeRule<ComponentActivity>()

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
        val (owner, input) = createTestNavInput()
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

        compose.onNodeWithTag("button").performClick()
        compose.mainClock.advanceTimeBy(600)
        compose.waitForIdle()
        assertEquals("被动自愈不得吞掉页面正常点击", 1, clicks)
        assertFalse("收到页面新按下事件后应自愈退出缩小态", scrubbing)
    }

    @Test
    fun predictiveBackDuringEnterSuppressesScrubCallbackAndStillCloses() {
        val (owner, input) = createTestNavInput()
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
        compose.advanceUi(16)

        compose.runOnUiThread { pageState.targetState = true }
        compose.advanceUi(32)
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
        compose.advanceUi(16)

        assertTrue(
            "进场未落定起手势不得触发 onBackScrubChange(true)：events=$scrubEvents",
            scrubEvents.none { it },
        )

        compose.advanceUi(600)
        assertTrue("进场动画现已落定", pageState.currentState)
        compose.runOnUiThread {
            input.backProgressed(
                NavigationEvent(swipeEdge = NavigationEvent.EDGE_RIGHT, progress = 0.85f),
            )
        }
        compose.advanceUi(16)
        assertTrue("同一手势中途落定也不得突变为缩卡：events=$scrubEvents", scrubEvents.none { it })

        compose.runOnUiThread { input.backCompleted() }
        compose.advanceUi(16)
        assertEquals("进场中提交返回手势仍须触发 onBack", 1, backCalls)
        assertFalse("onBack 应已将页面切为退场", pageState.targetState)

        compose.runOnUiThread { pageState.targetState = true }
        compose.advanceUi(600)
        assertTrue("重开后进场应已落定", pageState.currentState)
        compose.runOnUiThread {
            input.backStarted(
                NavigationEvent(swipeEdge = NavigationEvent.EDGE_RIGHT, progress = 0f),
            )
            input.backProgressed(
                NavigationEvent(swipeEdge = NavigationEvent.EDGE_RIGHT, progress = 0.7f),
            )
        }
        compose.advanceUi(16)
        assertTrue("落定后新一轮手势应触发 onBackScrubChange(true)：events=$scrubEvents", scrubEvents.last())
        compose.runOnUiThread { input.backCancelled() }
        compose.advanceUi(600)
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
        compose.advanceUi(16)

        // 打开时子 BackHandler 正常接管返回键
        compose.runOnUiThread { compose.activity.onBackPressedDispatcher.onBackPressed() }
        compose.advanceUi(16)
        assertEquals(1, childBacks)
        assertEquals(0, outerBacks)

        // 退场期间：子 BackHandler 立刻断电，同时 SlideInPage 退场守门吸收返回不穿透到外层
        compose.runOnUiThread { pageState.targetState = false }
        compose.advanceUi(32)
        compose.runOnUiThread { compose.activity.onBackPressedDispatcher.onBackPressed() }
        compose.advanceUi(16)
        assertEquals("退场期子 BackHandler 必须断电", 1, childBacks)
        assertEquals("退场期外层 BackHandler 不得被穿透", 0, outerBacks)

        // 退场中途重开：子 BackHandler 立即恢复接管
        compose.runOnUiThread { pageState.targetState = true }
        compose.advanceUi(32)
        compose.runOnUiThread { compose.activity.onBackPressedDispatcher.onBackPressed() }
        compose.advanceUi(16)
        assertEquals("退场中途重开后子 BackHandler 应恢复生效", 2, childBacks)
        assertEquals(0, outerBacks)

        // 彻底退场结束后，返回键交还外层
        compose.runOnUiThread { pageState.targetState = false }
        compose.advanceUi(600)
        compose.runOnUiThread { compose.activity.onBackPressedDispatcher.onBackPressed() }
        compose.advanceUi(16)
        assertEquals(2, childBacks)
        assertEquals("彻底退场结束后外层应恢复收到返回键", 1, outerBacks)
    }

    @Test
    fun navigationIsolationMidPredictiveBackResetsScrubCallback() {
        val (owner, input) = createTestNavInput()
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
        compose.advanceUi(16)
        assertFalse(contentIsolated)
        assertFalse(scrubEvents.last())

        compose.runOnUiThread {
            input.backStarted(
                NavigationEvent(swipeEdge = NavigationEvent.EDGE_RIGHT, progress = 0f),
            )
            input.backProgressed(
                NavigationEvent(swipeEdge = NavigationEvent.EDGE_RIGHT, progress = 0.6f),
            )
        }
        compose.advanceUi(16)
        assertTrue("拖到 0.6f 应上报 scrubbing=true：events=$scrubEvents", scrubEvents.last())

        compose.runOnUiThread { isolated = true }
        compose.advanceUi(16)
        assertTrue("外部导航隔离须向内容透传 LocalPageNavigationIsolated", contentIsolated)
        compose.advanceUi(600)
        assertFalse(
            "外部导航隔离复位后 onBackScrubChange 须归 false：events=$scrubEvents",
            scrubEvents.last(),
        )
        compose.runOnUiThread { input.backCancelled() }
        compose.advanceUi(16)

        compose.runOnUiThread { isolated = false }
        compose.advanceUi(16)
        assertFalse("解除隔离后内容应恢复非隔离态", contentIsolated)

        compose.runOnUiThread { pageState.targetState = false }
        compose.advanceUi(96)
        assertTrue("退场期间 SlideInPage 内部须向内容下传 LocalPageNavigationIsolated=true", contentIsolated)
        compose.advanceUi(500)
    }

    @Test
    fun sameFrameLowProgressBackAlwaysPairsScrubChangeFalseWithoutLeaking() {
        val (owner, input) = createTestNavInput()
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
        compose.advanceUi(16)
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
        compose.advanceUi(16)
        compose.advanceUi(600)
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
        compose.advanceUi(16)
        compose.advanceUi(600)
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
        compose.advanceUi(16)
        compose.advanceUi(600)
        assertFalse("页面应已完成退场", pageState.currentState)
        assertEquals("同帧低进度提交关页后不得永久泄漏 true", listOf(true, false), scrubEvents)

        // 4. 重开落定后：同帧低进度 backStarted(0f) -> 外部直接关闭（state.targetState = false）
        compose.runOnUiThread { pageState.targetState = true }
        compose.advanceUi(600)
        assertTrue("重开后应已落定显示", pageState.currentState)
        startLowProgressBeforeRecomposition()
        compose.runOnUiThread { pageState.targetState = false }
        compose.advanceUi(16)
        compose.advanceUi(600)
        assertFalse("外部关闭后页面应已完成退场", pageState.currentState)
        assertEquals("同帧低进度起手后外部关闭须收到配对 false 不泄漏 true", listOf(true, false), scrubEvents)
    }
}
