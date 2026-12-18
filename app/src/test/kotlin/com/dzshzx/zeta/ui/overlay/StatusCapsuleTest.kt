package com.dzshzx.zeta.ui.overlay

import android.graphics.PixelFormat
import android.media.ImageReader
import android.os.HandlerThread
import android.view.Gravity
import android.view.WindowManager
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.width
import androidx.compose.ui.Modifier
import androidx.compose.ui.geometry.Rect
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.test.SemanticsNodeInteraction
import androidx.compose.ui.test.assertCountEquals
import androidx.compose.ui.test.getUnclippedBoundsInRoot
import androidx.compose.ui.test.hasContentDescription
import androidx.compose.ui.test.hasSetTextAction
import androidx.compose.ui.test.hasText
import androidx.compose.ui.test.onAllNodesWithText
import androidx.compose.ui.test.onNodeWithContentDescription
import androidx.compose.ui.test.onNodeWithTag
import androidx.compose.ui.test.onNodeWithText
import androidx.compose.ui.test.performClick
import androidx.compose.ui.test.performTextInput
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.DpRect
import androidx.compose.ui.unit.dp
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.phone.OverlayFocus
import com.dzshzx.zeta.phone.OverlayPhase
import com.dzshzx.zeta.phone.TouchMark
import com.dzshzx.zeta.phone.VirtualScreen
import com.dzshzx.zeta.ui.ComposeUiTest
import com.dzshzx.zeta.ui.Fixtures
import com.dzshzx.zeta.ui.app.ZetaTheme
import com.dzshzx.zeta.ui.newFakeScreen
import kotlin.math.abs
import kotlinx.coroutines.flow.MutableSharedFlow
import kotlinx.coroutines.flow.SharedFlow
import org.junit.Assert.assertEquals
import org.junit.Assert.assertTrue
import org.junit.Test
import org.robolectric.annotation.GraphicsMode

@GraphicsMode(GraphicsMode.Mode.NATIVE)
class StatusCapsuleTest : ComposeUiTest() {
    @Test
    fun conversationHasSupplementAndTitle() {
        Fixtures.readyRuntime(app)
        val expanded =
            CapsuleState().apply {
                focus = FakeOverlayFocus(OverlayPhase.RUNNING, step = "在后台操作相册", thought = "")
                shown = true
                this.expanded = true
            }
        compose.setContent {
            ZetaTheme { StatusCapsule(expanded, NoCapsuleControls) }
        }
        compose.onNodeWithContentDescription(Strings.overlaySupplement()).assertExists()
        compose.onNodeWithText("整理相册里的截图").assertExists()
    }

    @Test
    fun stageWithFrameHasSingleResumeEntry() {
        Fixtures.readyRuntime(app)
        val worker = HandlerThread("capsule-test-screen").apply { start() }
        val reader = ImageReader.newInstance(320, 640, PixelFormat.RGBA_8888, 2)
        val screen = newFakeScreen(reader, worker)
        val state =
            CapsuleState().apply {
                focus =
                    FakeOverlayFocus(
                        OverlayPhase.PAUSED,
                        step = "在后台操作相册",
                        thought = "",
                        screen = screen,
                    )
                shown = true
                expanded = true
            }
        try {
            compose.setContent {
                ZetaTheme { StatusCapsule(state, NoCapsuleControls) }
            }
            entries(Strings.overlayResume()).assertCountEquals(1)
            entries(Strings.overlayTakeOver()).assertCountEquals(0)
            entries(Strings.overlayFullscreen()).assertCountEquals(1)

            compose.runOnUiThread {
                state.focus =
                    FakeOverlayFocus(
                        OverlayPhase.CONTROLLING,
                        step = "在后台操作相册",
                        thought = "",
                        screen = screen,
                    )
            }
            entries(Strings.overlayHandBack()).assertCountEquals(1)
            entries(Strings.overlayResume()).assertCountEquals(0)

            compose.runOnUiThread {
                state.focus =
                    FakeOverlayFocus(
                        OverlayPhase.RUNNING,
                        step = "在后台操作相册",
                        thought = "",
                        screen = screen,
                    )
            }
            entries(Strings.overlayTakeOver()).assertCountEquals(1)

            compose.runOnUiThread {
                state.focus =
                    FakeOverlayFocus(
                        OverlayPhase.PAUSED,
                        step = "已暂停",
                        thought = "",
                        screen = screen,
                        appName = null,
                    )
            }
            compose.onAllNodesWithText(Strings.overlayStageCanvas()).assertCountEquals(1)
            compose.onAllNodesWithText("已暂停，等待继续").assertCountEquals(0)
        } finally {
            reader.close()
            worker.quitSafely()
        }
    }

    @Test
    fun stageControlsShowAppNameWithoutDuplicatePhaseLabel() {
        Fixtures.readyRuntime(app)
        val worker = HandlerThread("capsule-stage-label").apply { start() }
        val reader = ImageReader.newInstance(320, 640, PixelFormat.RGBA_8888, 2)
        val screen = newFakeScreen(reader, worker)
        val state =
            CapsuleState().apply {
                focus =
                    FakeOverlayFocus(
                        OverlayPhase.PAUSED,
                        step = "已暂停",
                        thought = "",
                        screen = screen,
                        appName = "相册",
                    )
                shown = true
                expanded = true
            }
        try {
            compose.setContent { ZetaTheme { StatusCapsule(state, NoCapsuleControls) } }
            compose.onAllNodesWithText("相册").assertCountEquals(2)
            compose.onAllNodesWithText("相册 · 已暂停，等待继续").assertCountEquals(0)
            compose.onAllNodesWithText("已暂停，等待继续").assertCountEquals(0)
        } finally {
            reader.close()
            worker.quitSafely()
        }
    }

    private fun entries(label: String) =
        compose.onAllNodes(hasText(label) or hasContentDescription(label), useUnmergedTree = true)

    @Test
    fun bridgeClientOmitsSupplementAndTitle() {
        Fixtures.readyRuntime(app)
        val expanded =
            CapsuleState().apply {
                focus =
                    FakeOverlayFocus(
                        OverlayPhase.RUNNING,
                        step = "点按「截图」",
                        thought = "电脑在操作 · 相册",
                        title = "电脑在操作",
                        inZeta = false,
                    )
                shown = true
                this.expanded = true
            }
        compose.setContent {
            ZetaTheme { StatusCapsule(expanded, NoCapsuleControls) }
        }
        compose.onNodeWithContentDescription(Strings.overlaySupplement()).assertDoesNotExist()
        compose.onNodeWithText("电脑在操作").assertDoesNotExist()
        compose.onNodeWithContentDescription(Strings.overlayPause()).assertExists()
        compose.onNodeWithContentDescription(Strings.overlayStop()).assertExists()
    }

    /**
     * 窗口相对屏幕居中靠系统：只给 Gravity.CENTER_HORIZONTAL、x 为 0，不避让系统栏和挖孔（系统摆窗口的范围就是整块屏），
     * 不按量出来的像素偏移摆。这几项改了，胶囊就不再是相对屏幕居中。
     */
    @Test
    fun windowCentersOnWholeScreen() {
        val params = OverlayHost.capsuleParams()
        assertEquals(Gravity.CENTER_HORIZONTAL, params.gravity and Gravity.HORIZONTAL_GRAVITY_MASK)
        assertEquals(0, params.x)
        assertEquals(0f, params.horizontalMargin)
        assertEquals(0, params.fitInsetsTypes)
        assertEquals(
            WindowManager.LayoutParams.LAYOUT_IN_DISPLAY_CUTOUT_MODE_ALWAYS,
            params.layoutInDisplayCutoutMode,
        )
    }

    @Test
    fun capsuleCentersInWindowAndFollowsContent() {
        Fixtures.readyRuntime(app)
        fun capsule(phase: OverlayPhase, step: String, thought: String, open: Boolean) =
            CapsuleState().apply {
                focus = FakeOverlayFocus(phase, step = step, thought = thought)
                shown = true
                expanded = open
            }
        val narrow = capsule(OverlayPhase.RUNNING, "正在思考", "", open = false)
        val wide =
            capsule(OverlayPhase.RUNNING, "在后台操作相册", "先找到截图文件夹，再按月份归档，最后把重复的删掉", open = false)
        val expanded = capsule(OverlayPhase.PAUSED, "已暂停", "", open = true)
        val collapsedWindow = CapsuleLayout.windowWidth(expanded = false, hasScreen = false).dp
        val expandedWindow = CapsuleLayout.windowWidth(expanded = true, hasScreen = false).dp
        compose.setContent {
            ZetaTheme {
                Column {
                    for ((tag, state, width) in
                        listOf(
                            Triple("narrow", narrow, collapsedWindow),
                            Triple("wide", wide, collapsedWindow),
                            Triple("expanded", expanded, expandedWindow),
                        )) {
                        Box(Modifier.testTag(tag).width(width)) {
                            StatusCapsule(state, NoCapsuleControls)
                        }
                    }
                }
            }
        }
        advanceUi()
        val margin = CapsuleLayout.SIDE_MARGIN_DP.dp

        val narrowTouch =
            bounds(compose.onNodeWithContentDescription(Strings.overlayCapsuleExpand("正在思考")))
        assertCentered(bounds(compose.onNodeWithTag("narrow")), narrowTouch)
        val narrowWidth = narrowTouch.right - narrowTouch.left - margin * 2
        assertTrue(
            "一行短字时比上限窄：$narrowWidth",
            narrowWidth < CapsuleLayout.COLLAPSED_MAX_WIDTH_DP.dp - 60.dp,
        )
        assertTrue("点按区域不矮于 48dp", narrowTouch.bottom - narrowTouch.top >= 48.dp)

        val wideTouch =
            bounds(compose.onNodeWithContentDescription(Strings.overlayCapsuleExpand("在后台操作相册")))
        assertCentered(bounds(compose.onNodeWithTag("wide")), wideTouch)
        assertClose(
            CapsuleLayout.COLLAPSED_MAX_WIDTH_DP.dp,
            wideTouch.right - wideTouch.left - margin * 2,
        )

        val header =
            bounds(compose.onNodeWithContentDescription(Strings.overlayCapsuleCollapse("已暂停")))
        assertCentered(bounds(compose.onNodeWithTag("expanded")), header)
        assertClose(CapsuleLayout.CONTROLS_WIDTH_DP.dp, header.right - header.left)
    }

    @Test
    fun doubleTapSendInSupplementInputOnlySendsOnce() {
        Fixtures.readyRuntime(app)
        val sent = mutableListOf<String>()
        val focus =
            object :
                OverlayFocus by FakeOverlayFocus(
                    OverlayPhase.RUNNING,
                    step = "执行中",
                    thought = "",
                ) {
                override fun supplement(text: String) {
                    sent += text
                }
            }
        val state =
            CapsuleState().apply {
                this.focus = focus
                shown = true
                expanded = true
                inputMode = true
            }
        val controls =
            object : CapsuleControls by NoCapsuleControls {
                override fun setInputMode(enabled: Boolean) {
                    state.inputMode = enabled
                }
            }
        compose.mainClock.autoAdvance = false
        compose.setContent { ZetaTheme { StatusCapsule(state, controls) } }
        advanceUi(300)
        compose.onNode(hasSetTextAction()).performTextInput("补充一句")
        compose.waitForIdle()
        compose.onNodeWithText(Strings.overlaySend()).performClick()
        compose.mainClock.advanceTimeBy(20)
        compose.onNodeWithText(Strings.overlaySend()).performClick()
        advanceUi(200)
        assertEquals(listOf("补充一句"), sent)
    }

    private fun bounds(node: SemanticsNodeInteraction): DpRect = node.getUnclippedBoundsInRoot()

    private fun assertCentered(window: DpRect, capsule: DpRect) {
        val left = capsule.left - window.left
        val right = window.right - capsule.right
        assertTrue("左边 $left、右边 $right 应一样宽", abs((left - right).value) <= 0.5f)
    }

    private fun assertClose(expected: Dp, actual: Dp) {
        assertTrue("应是 $expected，实际 $actual", abs((expected - actual).value) <= 0.5f)
    }

    private class FakeOverlayFocus(
        override val phase: OverlayPhase,
        override val step: String,
        override val thought: String,
        override val screen: VirtualScreen? = null,
        override val title: String = "整理相册里的截图",
        override val inZeta: Boolean = true,
        override val appName: String? = "相册",
    ) : OverlayFocus {
        override val actingOnMain = false
        override val userControlling = phase == OverlayPhase.CONTROLLING
        override val touches: SharedFlow<TouchMark> = MutableSharedFlow()

        override fun takeOver() = Unit

        override fun resumeAuto() = Unit

        override fun pause() = Unit

        override fun resume() = Unit

        override fun stop() = Unit

        override fun supplement(text: String) = Unit

        override fun userTap(x: Float, y: Float, longPress: Boolean) = Unit

        override fun userSwipe(
            startX: Float,
            startY: Float,
            endX: Float,
            endY: Float,
            durationMs: Int,
        ) = Unit

        override fun handoffToMain() = Unit

        override fun openInZeta() = Unit
    }

    private object NoCapsuleControls : CapsuleControls {
        override fun toggle() = Unit

        override fun collapse() = Unit

        override fun onCollapsedSettled() = Unit

        override fun onExitSettled() = Unit

        override fun setInputMode(enabled: Boolean) = Unit

        override fun reportContentSize(width: Int, height: Int) = Unit

        override fun onDragStart() = Unit

        override fun onDrag(dx: Float, dy: Float) = Unit

        override fun onDragEnd(velocityX: Float) = Unit

        override fun moveTo(spot: CapsuleSpot) = Unit

        override fun onScreenChanged() = Unit

        override fun takeOver() = Unit

        override fun fullscreen(stage: Rect, frame: VirtualScreen.Frame?) = Unit

        override fun openInZeta() = Unit
    }
}
