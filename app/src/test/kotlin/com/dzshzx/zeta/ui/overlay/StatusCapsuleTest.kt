package com.dzshzx.zeta.ui.overlay

import android.content.res.Configuration
import android.graphics.Bitmap
import android.graphics.PixelFormat
import android.media.ImageReader
import android.os.HandlerThread
import android.os.SystemClock
import android.view.Gravity
import android.view.WindowManager
import android.window.BackEvent
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import androidx.compose.ui.Modifier
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.geometry.Rect
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.platform.LocalConfiguration
import androidx.compose.ui.platform.LocalWindowInfo
import androidx.compose.ui.platform.WindowInfo
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.test.SemanticsNodeInteraction
import androidx.compose.ui.test.assertCountEquals
import androidx.compose.ui.test.click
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
import androidx.compose.ui.test.performTouchInput
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.DpRect
import androidx.compose.ui.unit.dp
import com.dzshzx.zeta.core.NeedsUserQuickResume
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
import org.junit.Assert.assertNotNull
import org.junit.Assert.assertNull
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
    fun stageWithFrameShowsHighlightedResumeWhenHeldAndTakeOverWhenRunning() {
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
            compose.onNodeWithText(Strings.overlayResume()).assertExists()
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
            compose.onNodeWithText(Strings.overlayResume()).assertExists()
            entries(Strings.overlayHandBack()).assertCountEquals(1)
            compose.onNodeWithText("相册 · ${Strings.overlayPhaseControlling()}").assertExists()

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
            compose.onNodeWithText("相册 · ${Strings.overlayStageCanvas()}").assertExists()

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
    fun stageControlsShowAppNameWithCanvasOrControllingSuffix() {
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
            compose.onNodeWithText("相册 · ${Strings.overlayStageCanvas()}").assertExists()
            compose.onAllNodesWithText("相册 · 已暂停，等待继续").assertCountEquals(0)
            compose.onAllNodesWithText("已暂停，等待继续").assertCountEquals(0)
        } finally {
            reader.close()
            worker.quitSafely()
        }
    }

    @Test
    fun sideExpandedShowsRestoreTopCapsuleButtonAndTouchTimelineCapsAtFour() {
        Fixtures.readyRuntime(app)
        var restored = 0
        val controls =
            object : CapsuleControls by NoCapsuleControls {
                override fun restoreHome() {
                    restored++
                }
            }
        val state =
            CapsuleState().apply {
                focus = FakeOverlayFocus(OverlayPhase.RUNNING, step = "正在思考", thought = "")
                spot = CapsuleSpot.docked(1f, 0.3f)
                shown = true
                expanded = true
            }
        compose.setContent { ZetaTheme { StatusCapsule(state, controls) } }
        compose.onNodeWithContentDescription(Strings.overlayRestoreTopCapsule()).performClick()
        assertEquals(1, restored)

        // 验证并发触点队列上限为 4 且自动清理过期项
        val t0 = 10_000L
        var queue = emptyList<TouchMark>()
        repeat(6) { i ->
            queue =
                TouchMarkTimeline.append(
                    queue,
                    TouchMark(onAgentDisplay = true, x = i * 0.1f, y = 0.5f, at = t0 + i * 20L),
                    nowUptimeMs = t0 + i * 20L,
                )
        }
        assertEquals(TouchMarkTimeline.MAX_CONCURRENT_MARKS, queue.size)
        assertEquals(0.2f, queue.first().x, 0.001f)
        assertTrue(TouchMarkTimeline.prune(queue, nowUptimeMs = t0 + 2_000L).isEmpty())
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
        compose.onNodeWithContentDescription(Strings.overlayEdgePeek()).assertExists()
    }

    @Test
    fun sideMiniMatchesCircleWithoutScreenAndPipWithScreen() {
        Fixtures.readyRuntime(app)
        val worker = HandlerThread("capsule-mini-pip").apply { start() }
        val reader = ImageReader.newInstance(320, 640, PixelFormat.RGBA_8888, 2)
        val screen = newFakeScreen(reader, worker)
        val noScreen =
            CapsuleState().apply {
                focus = FakeOverlayFocus(OverlayPhase.RUNNING, step = "正在思考", thought = "")
                shown = true
                spot = CapsuleSpot.docked(1f, 0.3f)
            }
        val withScreen =
            CapsuleState().apply {
                focus =
                    FakeOverlayFocus(
                        OverlayPhase.RUNNING,
                        step = "在后台操作相册",
                        thought = "",
                        screen = screen,
                    )
                shown = true
                spot = CapsuleSpot.docked(1f, 0.12f)
            }
        val marginH = CapsuleLayout.SIDE_MARGIN_DP.dp * 2
        val marginV = CapsuleLayout.CARD_TOUCH_PAD_V_DP.dp * 2
        try {
            compose.setContent {
                ZetaTheme {
                    Column {
                        Box(Modifier.width(CapsuleLayout.dockedWindowWidth(false).dp)) {
                            StatusCapsule(noScreen, NoCapsuleControls)
                        }
                        Box(Modifier.width(CapsuleLayout.dockedWindowWidth(true).dp)) {
                            StatusCapsule(withScreen, NoCapsuleControls)
                        }
                    }
                }
            }
            advanceUi()
            val circleBounds =
                bounds(compose.onNodeWithContentDescription(Strings.overlayCapsuleExpand("正在思考")))
            assertClose(44.dp, circleBounds.right - circleBounds.left - marginH)
            assertClose(44.dp, circleBounds.bottom - circleBounds.top - marginV)

            val pipBounds =
                bounds(
                    compose.onNodeWithContentDescription(Strings.overlayCapsuleExpand("在后台操作相册")),
                )
            assertClose(48.dp, pipBounds.right - pipBounds.left - marginH)
            assertClose(86.dp, pipBounds.bottom - pipBounds.top - marginV)
            compose
                .onNodeWithContentDescription(Strings.overlaySideMiniPreview())
                .assertDoesNotExist()
        } finally {
            reader.close()
            worker.quitSafely()
        }
    }

    @Test
    fun sideMiniPreviewSemanticsReflectsHasFrame() {
        Fixtures.readyRuntime(app)
        val frame = mutableStateOf<VirtualScreen.Frame?>(null)
        val asleep = mutableStateOf(false)
        val accent = mutableStateOf(Color.Blue)
        val bitmap = Bitmap.createBitmap(100, 200, Bitmap.Config.ARGB_8888)
        try {
            compose.setContent {
                ZetaTheme {
                    SideMiniContent(
                        phase = OverlayPhase.RUNNING,
                        thumbnail = ThumbnailFeed(frame, asleep),
                        touch = null,
                        accent = accent,
                    )
                }
            }
            advanceUi()
            compose
                .onNodeWithContentDescription(Strings.overlaySideMiniPreview())
                .assertDoesNotExist()

            compose.runOnUiThread { frame.value = VirtualScreen.Frame(bitmap, 100, 200, 1L) }
            advanceUi()
            compose.onNodeWithContentDescription(Strings.overlaySideMiniPreview()).assertExists()
        } finally {
            bitmap.recycle()
        }
    }

    @Test
    fun edgePeekHasExactBladeSizeAndReportsExclusionRect() {
        Fixtures.readyRuntime(app)
        var reportedRect: IntArray? = null
        var toggled = false
        val state =
            CapsuleState().apply {
                focus = FakeOverlayFocus(OverlayPhase.RUNNING, step = "执行中", thought = "")
                shown = true
                spot = CapsuleSpot.edgePeek(1f, 0.25f)
            }
        val controls =
            object : CapsuleControls by NoCapsuleControls {
                override fun toggle() {
                    toggled = true
                }

                override fun reportEdgePeekRect(left: Int, top: Int, right: Int, bottom: Int) {
                    reportedRect = intArrayOf(left, top, right, bottom)
                }
            }
        compose.setContent {
            ZetaTheme {
                Box(Modifier.width(CapsuleLayout.edgePeekWindowWidth().dp)) {
                    StatusCapsule(state, controls)
                }
            }
        }
        advanceUi()
        val earNode = compose.onNodeWithContentDescription(Strings.overlayEdgePeekLabel())
        val ear = bounds(earNode)
        assertClose(CapsuleLayout.edgePeekWindowWidth().dp, ear.right - ear.left)
        assertTrue("贴边耳标透明热区宽度应达到 48dp", ear.right - ear.left >= 48.dp)
        assertClose(58.dp, ear.bottom - ear.top)
        val visualBlade =
            bounds(compose.onNodeWithTag(EdgePeekBladeVisualTag, useUnmergedTree = true))
        assertClose(20.dp, visualBlade.right - visualBlade.left)
        assertClose(58.dp, visualBlade.bottom - visualBlade.top)
        val rect = reportedRect
        assertTrue("应上报系统手势排除矩形", rect != null && rect[2] > rect[0])
        earNode.performClick()
        assertTrue("点按光刃耳标应触发 toggle 展开", toggled)
    }

    @Test
    fun expandedHeaderIsSymmetricAndFullscreenDoesNotJumpOnPhaseChange() {
        Fixtures.readyRuntime(app)
        val worker = HandlerThread("capsule-stage-symmetry").apply { start() }
        val reader = ImageReader.newInstance(320, 640, PixelFormat.RGBA_8888, 2)
        val screen = newFakeScreen(reader, worker)
        val state =
            CapsuleState().apply {
                focus =
                    FakeOverlayFocus(
                        OverlayPhase.RUNNING,
                        step = "在后台操作相册",
                        thought = "",
                        screen = screen,
                    )
                shown = true
                expanded = true
            }
        try {
            compose.setContent {
                ZetaTheme {
                    Box(
                        Modifier.width(
                            CapsuleLayout.windowWidth(expanded = true, hasScreen = true).dp,
                        ),
                    ) {
                        StatusCapsule(state, NoCapsuleControls)
                    }
                }
            }
            advanceUi()
            val header =
                bounds(
                    compose.onNodeWithContentDescription(Strings.overlayCapsuleCollapse("在后台操作相册")),
                )
            val title = bounds(compose.onNodeWithText("整理相册里的截图"))
            // 标题胶囊右侧留白接近 12dp（内部含 LabelPill 右侧圆角内边距，检查对称且不挤贴到 6dp）
            val titleRightGap = header.right - title.right
            assertTrue("展开顶栏右侧应保持 12dp 左右对称留白：$titleRightGap", titleRightGap >= 11.dp)

            val fsRunning = bounds(compose.onNodeWithText(Strings.overlayFullscreen()))
            compose.runOnUiThread {
                state.focus =
                    FakeOverlayFocus(
                        OverlayPhase.PAUSED,
                        step = "已暂停",
                        thought = "",
                        screen = screen,
                    )
            }
            advanceUi()
            val fsPaused = bounds(compose.onNodeWithText(Strings.overlayFullscreen()))
            compose.runOnUiThread {
                state.focus =
                    FakeOverlayFocus(
                        OverlayPhase.CONTROLLING,
                        step = "接管中",
                        thought = "",
                        screen = screen,
                    )
            }
            advanceUi()
            val fsControlling = bounds(compose.onNodeWithText(Strings.overlayFullscreen()))
            assertClose(fsRunning.left, fsPaused.left)
            assertClose(fsRunning.left, fsControlling.left)
            assertClose(fsRunning.right, fsPaused.right)
            assertClose(fsRunning.right, fsControlling.right)
        } finally {
            reader.close()
            worker.quitSafely()
        }
    }

    @Test
    fun morphProgressTransitionsCleanlyBetweenHomeAndSideMini() {
        Fixtures.readyRuntime(app)
        val state =
            CapsuleState().apply {
                focus = FakeOverlayFocus(OverlayPhase.RUNNING, step = "正在整理截图文件", thought = "")
                shown = true
                dragMorph = 0f
            }
        val windowW = CapsuleLayout.windowWidth(expanded = false, hasScreen = false).dp
        val marginH = CapsuleLayout.SIDE_MARGIN_DP.dp * 2
        compose.setContent {
            ZetaTheme { Box(Modifier.width(windowW)) { StatusCapsule(state, NoCapsuleControls) } }
        }
        advanceUi()
        val startW =
            bounds(compose.onNodeWithContentDescription(Strings.overlayCapsuleExpand("正在整理截图文件")))
                .let { it.right - it.left - marginH }
        compose.runOnUiThread { state.dragMorph = 0.5f }
        advanceUi(16)
        val midW =
            bounds(compose.onNodeWithContentDescription(Strings.overlayCapsuleExpand("正在整理截图文件")))
                .let { it.right - it.left - marginH }
        compose.runOnUiThread { state.dragMorph = 1f }
        advanceUi(16)
        val endW =
            bounds(compose.onNodeWithContentDescription(Strings.overlayCapsuleExpand("正在整理截图文件")))
                .let { it.right - it.left - marginH }
        assertTrue(
            "流变 0.5 宽度应介于顶中与圆扣之间：start=$startW mid=$midW end=$endW",
            midW < startW && midW > endW,
        )
        assertClose(44.dp, endW)
    }

    @Test
    fun inputModeCollapsesCornerAndHidesStage() {
        Fixtures.readyRuntime(app)
        val worker = HandlerThread("capsule-input-corner").apply { start() }
        val reader = ImageReader.newInstance(320, 640, PixelFormat.RGBA_8888, 2)
        val screen = newFakeScreen(reader, worker)
        val state =
            CapsuleState().apply {
                focus =
                    FakeOverlayFocus(
                        OverlayPhase.RUNNING,
                        step = "在后台操作相册",
                        thought = "",
                        screen = screen,
                    )
                shown = true
                expanded = true
                inputMode = true
            }
        try {
            compose.setContent { ZetaTheme { StatusCapsule(state, NoCapsuleControls) } }
            advanceUi(300)
            compose.onNodeWithText(Strings.overlayFullscreen()).assertDoesNotExist()
            compose.onNodeWithText(Strings.overlaySend()).assertExists()
        } finally {
            reader.close()
            worker.quitSafely()
        }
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
    fun homePillTextRemainsVisibleInUnboundedHeight() {
        Fixtures.readyRuntime(app)
        val home =
            CapsuleState().apply {
                focus = FakeOverlayFocus(OverlayPhase.RUNNING, step = "点击相册", thought = "准备筛选")
                shown = true
                expanded = false
                spot = CapsuleSpot.Home
            }
        compose.setContent {
            ZetaTheme {
                Box(Modifier.width(CapsuleLayout.windowWidth(false, false).dp)) {
                    StatusCapsule(home, NoCapsuleControls)
                }
            }
        }
        advanceUi()
        val textBounds = bounds(compose.onNodeWithText("点击相册"))
        assertTrue("顶中胶囊文字不应掉出视口：$textBounds", textBounds.top in 0.dp..100.dp)
        assertTrue("顶中胶囊文字高度有效：$textBounds", textBounds.bottom > textBounds.top)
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

    @Test
    fun supplementSendDispatchesImmediatelyAndClearsInputModeWhenCancelledMidLeave() {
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
        var inputModeCleared = false
        val controls =
            object : CapsuleControls by NoCapsuleControls {
                override fun setInputMode(enabled: Boolean) {
                    state.inputMode = enabled
                    if (!enabled) inputModeCleared = true
                }
            }
        var mounted by mutableStateOf(true)
        compose.mainClock.autoAdvance = false
        compose.setContent { ZetaTheme { if (mounted) StatusCapsule(state, controls) } }
        advanceUi(300)
        compose.onNode(hasSetTextAction()).performTextInput("别丢这条")
        compose.waitForIdle()
        compose.onNodeWithText(Strings.overlaySend()).performClick()
        // 刚点发送后立即卸载（模拟 80ms 键盘收起等待窗口内焦点切换或胶囊退场取消协程）
        compose.runOnUiThread { mounted = false }
        advanceUi(200)
        assertEquals("协程在退场延迟期被取消也不得静默丢弃补充消息", listOf("别丢这条"), sent)
        assertEquals("协程取消后仍须清空 inputMode 防止残留获焦态", true, inputModeCleared)
        assertEquals(false, state.inputMode)
    }

    @Test
    fun supplementInputPreservesDraftOnFocusLossAndClearsOnCancel() {
        Fixtures.readyRuntime(app)
        var focused by mutableStateOf(true)
        val fakeWindowInfo =
            object : WindowInfo {
                override val isWindowFocused: Boolean
                    get() = focused
            }
        val state =
            CapsuleState().apply {
                focus = FakeOverlayFocus(OverlayPhase.RUNNING, step = "执行中", thought = "")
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
        compose.setContent {
            ZetaTheme {
                CompositionLocalProvider(LocalWindowInfo provides fakeWindowInfo) {
                    StatusCapsule(state, controls)
                }
            }
        }
        advanceUi(300)
        compose.onNode(hasSetTextAction()).performTextInput("保留这段补充草稿")
        compose.waitForIdle()

        // 窗口失焦退出输入态，但不得清空未发出的草稿
        compose.runOnUiThread { focused = false }
        advanceUi(200)
        assertEquals(false, state.inputMode)

        // 再次进入补充输入时，先前输入的草稿应完整保留
        compose.runOnUiThread {
            focused = true
            state.inputMode = true
        }
        advanceUi(300)
        compose.onNodeWithText("保留这段补充草稿").assertExists()

        // 用户显式点取消才清空草稿
        compose.onNodeWithText(Strings.commonCancel()).performClick()
        advanceUi(200)
        assertEquals(false, state.inputMode)
        compose.runOnUiThread { state.inputMode = true }
        advanceUi(300)
        compose.onNodeWithText("保留这段补充草稿").assertDoesNotExist()
    }

    @Test
    fun supplementBlurWithin80msAllowsSendAndCancelWithoutRestartingDelayAndPreventsDoubleSend() {
        Fixtures.readyRuntime(app)
        var focused by mutableStateOf(true)
        val fakeWindowInfo =
            object : WindowInfo {
                override val isWindowFocused: Boolean
                    get() = focused
            }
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
        var clearInputModeCount = 0
        val controls =
            object : CapsuleControls by NoCapsuleControls {
                override fun setInputMode(enabled: Boolean) {
                    state.inputMode = enabled
                    if (!enabled) clearInputModeCount++
                }
            }
        compose.mainClock.autoAdvance = false
        compose.setContent {
            ZetaTheme {
                CompositionLocalProvider(LocalWindowInfo provides fakeWindowInfo) {
                    StatusCapsule(state, controls)
                }
            }
        }
        advanceUi(300)
        compose.onNode(hasSetTextAction()).performTextInput("失焦窗口内发送")
        compose.waitForIdle()

        // 路径 A：失焦启动 80ms 退场窗口后，窗口内点发送必须生效且防双击重发，同时不重开第二个 delay(80)
        compose.runOnUiThread { focused = false }
        compose.waitForIdle()
        compose.mainClock.advanceTimeBy(16)
        compose.waitForIdle()
        assertEquals("失焦 16ms 内仍在 80ms 窗口中", true, state.inputMode)

        compose.onNodeWithText(Strings.overlaySend()).performClick()
        compose.waitForIdle()
        assertEquals("失焦 80ms 内点击发送必须生效", listOf("失焦窗口内发送"), sent)
        assertEquals("点发送瞬间仍在原 80ms 退场窗口内", true, state.inputMode)

        // 仍在同一 80ms 窗口内：即使再输入文字并二次点击发送，leaveDispatched 必须防双击重发
        compose.onNode(hasSetTextAction()).performTextInput("重复发送")
        compose.waitForIdle()
        compose.onNodeWithText(Strings.overlaySend()).performClick()
        compose.waitForIdle()
        assertEquals("leaveDispatched 必须阻止同一退场窗口内重复发送", listOf("失焦窗口内发送"), sent)

        // 推进至距失焦超过 80ms（距点发送仍不足 80ms）：应由原定时任务准时关输入态，证明未重开第二个 delay(80)
        compose.mainClock.advanceTimeBy(45)
        compose.waitForIdle()
        assertEquals("未重开第二个 delay(80)，原 80ms 到点应立即退出输入态", false, state.inputMode)
        assertEquals(1, clearInputModeCount)
        compose.mainClock.advanceTimeBy(100)
        compose.waitForIdle()
        assertEquals("不应存在残留的第二个 delay(80) 二次关闭 inputMode", 1, clearInputModeCount)

        // 路径 B：失焦启动 80ms 窗口后，窗口内点取消必须清空草稿且同样不重开第二个 delay(80)
        compose.runOnUiThread {
            focused = true
            state.inputMode = true
        }
        advanceUi(300)
        compose.onNode(hasSetTextAction()).performTextInput("失焦窗口内取消")
        compose.waitForIdle()

        compose.runOnUiThread { focused = false }
        compose.waitForIdle()
        compose.mainClock.advanceTimeBy(20)
        compose.waitForIdle()
        assertEquals(true, state.inputMode)

        compose.onNodeWithText(Strings.commonCancel()).performClick()
        compose.waitForIdle()
        compose.mainClock.advanceTimeBy(60)
        compose.waitForIdle()
        assertEquals("点取消不重开第二个 delay(80)，原 80ms 到点立即退出输入态", false, state.inputMode)
        assertEquals(2, clearInputModeCount)
        compose.mainClock.advanceTimeBy(100)
        compose.waitForIdle()
        assertEquals("点取消后也不应存在第二个 delay(80)", 2, clearInputModeCount)

        compose.runOnUiThread {
            focused = true
            state.inputMode = true
        }
        advanceUi(300)
        compose.onNodeWithText("失焦窗口内取消").assertDoesNotExist()
    }

    @Test
    fun supplementInputDisablesOverlayBackHandlerWhileLeaving() {
        Fixtures.readyRuntime(app)
        val dispatcher = FakeOverlayBackDispatcher(cancelOnUnregister = true)
        var focused by mutableStateOf(true)
        val fakeWindowInfo =
            object : WindowInfo {
                override val isWindowFocused: Boolean
                    get() = focused
            }
        val state =
            CapsuleState().apply {
                focus = FakeOverlayFocus(OverlayPhase.RUNNING, step = "执行中", thought = "")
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
        compose.setContent {
            ZetaTheme {
                CompositionLocalProvider(
                    LocalOverlayBackDispatcher provides dispatcher,
                    LocalWindowInfo provides fakeWindowInfo,
                ) {
                    StatusCapsule(state, controls)
                }
            }
        }
        advanceUi(300)
        val firstCallback = dispatcher.activeCallback
        assertNotNull("进入补充输入时应注册 OverlayBackHandler", firstCallback)

        // 预测性返回提交后，80ms 退场窗口内 OverlayBackHandler 必须立即随 !leavingInput 禁用并注销
        compose.runOnUiThread {
            firstCallback!!.onBackStarted(BackEvent(0f, 100f, 0.7f, BackEvent.EDGE_LEFT))
            firstCallback.onBackInvoked()
        }
        compose.mainClock.advanceTimeByFrame()
        compose.waitForIdle()
        assertEquals("仍在 80ms 退场窗口内", true, state.inputMode)
        assertNull("退场窗口内 OverlayBackHandler 应立即禁用注销", dispatcher.activeCallback)
        assertEquals(1, dispatcher.unregisterCount)

        compose.mainClock.advanceTimeBy(100)
        compose.waitForIdle()
        assertEquals(false, state.inputMode)

        // 重新进入补充输入，手势拖动中点击取消也应立即禁用注销 OverlayBackHandler
        compose.runOnUiThread {
            focused = true
            state.inputMode = true
        }
        advanceUi(300)
        val secondCallback = dispatcher.activeCallback
        assertNotNull(secondCallback)
        compose.runOnUiThread {
            secondCallback!!.onBackStarted(BackEvent(0f, 100f, 0.6f, BackEvent.EDGE_LEFT))
        }
        compose.mainClock.advanceTimeByFrame()
        compose.waitForIdle()
        compose.onNodeWithText(Strings.commonCancel()).performClick()
        compose.mainClock.advanceTimeByFrame()
        compose.waitForIdle()
        assertEquals("点取消后仍在 80ms 退场窗口内", true, state.inputMode)
        assertNull("点取消进入 leavingInput 后应立即注销 OverlayBackHandler", dispatcher.activeCallback)
        assertEquals(2, dispatcher.unregisterCount)
    }

    @Test
    fun rotationResetsCapsuleDragWithoutFreezingSubsequentDrag() {
        var orientation by mutableIntStateOf(Configuration.ORIENTATION_PORTRAIT)
        var starts = 0
        var drags = 0
        var ends = 0
        var cancels = 0
        val controls =
            object : CapsuleControls by NoCapsuleControls {
                override fun onDragStart() {
                    starts++
                }

                override fun onDrag(dx: Float, dy: Float) {
                    drags++
                }

                override fun onDragEnd(velocityX: Float, velocityY: Float) {
                    ends++
                }

                override fun onDragCancel() {
                    cancels++
                }
            }
        compose.setContent {
            val base = LocalConfiguration.current
            val config =
                Configuration(base).apply {
                    this.orientation = orientation
                    this.screenWidthDp =
                        if (orientation == Configuration.ORIENTATION_PORTRAIT) 390 else 844
                    this.screenHeightDp =
                        if (orientation == Configuration.ORIENTATION_PORTRAIT) 844 else 390
                }
            CompositionLocalProvider(LocalConfiguration provides config) {
                Box(
                    Modifier.testTag("drag-target")
                        .size(120.dp)
                        .then(rememberCapsuleDrag(controls)),
                )
            }
        }
        compose.waitForIdle()

        // 拖曳途中发生转屏：取消本次拖曳（不触发 onDragEnd），不冻结本地状态
        compose.onNodeWithTag("drag-target").performTouchInput {
            down(center)
            moveBy(Offset(60f, 0f))
        }
        compose.waitForIdle()
        assertEquals(1, starts)
        assertTrue(drags > 0)

        compose.runOnUiThread { orientation = Configuration.ORIENTATION_LANDSCAPE }
        compose.waitForIdle()
        assertEquals("转屏中断拖曳应走 onDragCancel", 1, cancels)
        assertEquals("转屏中断不得误调 onDragEnd 持久化脏坐标", 0, ends)

        // 抬手后在新方向重新拖曳必须立即可用
        compose.onNodeWithTag("drag-target").performTouchInput {
            up()
            down(center)
            moveBy(Offset(60f, 20f))
            up()
        }
        compose.waitForIdle()
        assertEquals("转屏后下一次拖曳应正常触发 onDragStart", 2, starts)
        assertEquals("转屏后松手应正常触发 onDragEnd", 1, ends)
    }

    @Test
    fun microLensSupportsOneTapHandoffAndActionRowShowsHandoffWhenScreenPresent() {
        Fixtures.readyRuntime(app)
        val worker = HandlerThread("capsule-handoff-test").apply { start() }
        val reader = ImageReader.newInstance(320, 640, PixelFormat.RGBA_8888, 2)
        val screen = newFakeScreen(reader, worker)
        var fullscreenCalls = 0
        var handoffCalls = 0
        val focus =
            object :
                OverlayFocus by FakeOverlayFocus(
                    OverlayPhase.RUNNING,
                    step = "在后台操作相册",
                    thought = "",
                    screen = screen,
                ) {
                override fun handoffToMain() {
                    handoffCalls++
                }
            }
        var stateRef: CapsuleState? = null
        val controls =
            object : CapsuleControls by NoCapsuleControls {
                override fun fullscreen(stage: Rect, frame: VirtualScreen.Frame?) {
                    fullscreenCalls++
                }

                override fun handoffToMain() {
                    stateRef?.expanded = false
                    focus.handoffToMain()
                }
            }
        val state =
            CapsuleState().apply {
                this.focus = focus
                shown = true
                expanded = false
            }
        stateRef = state
        try {
            compose.setContent {
                ZetaTheme {
                    Box(
                        Modifier.width(
                            CapsuleLayout.windowWidth(expanded = true, hasScreen = true).dp,
                        ),
                    ) {
                        StatusCapsule(state, controls)
                    }
                }
            }
            advanceUi()

            // 折叠态 MicroLens 提供 ≥48dp 透明一键交回主屏热区
            val lensNode = compose.onNodeWithContentDescription(Strings.overlayOpenScreen())
            val lensBounds = bounds(lensNode)
            assertTrue(
                "MicroLens 一键交回热区宽 ≥48dp：$lensBounds",
                lensBounds.right - lensBounds.left >= 48.dp,
            )
            assertTrue(
                "MicroLens 一键交回热区高 ≥48dp：$lensBounds",
                lensBounds.bottom - lensBounds.top >= 48.dp,
            )
            lensNode.performClick()
            assertEquals("点按 MicroLens 应一键触发全屏接力交回主屏", 1, fullscreenCalls)

            // 展开态 ActionRow 显示独立的一键交回主屏键并可点击触发接力
            compose.runOnUiThread { state.expanded = true }
            advanceUi(300)
            val actionNode = compose.onNodeWithContentDescription(Strings.overlayOpenScreen())
            actionNode.performClick()
            assertEquals("点按 ActionRow 交回主屏应经 controls 触发 handoffToMain()", 1, handoffCalls)
            assertEquals("点按 ActionRow 交回主屏后必须收起展开面板", false, state.expanded)

            compose.runOnUiThread { state.expanded = true }
            advanceUi(300)
            compose.onNodeWithText(Strings.overlayFullscreen()).assertExists()
        } finally {
            reader.close()
            worker.quitSafely()
        }
    }

    @Test
    fun dismissTargetOverlayAlignsVisualRingCenterWithGeometry() {
        Fixtures.readyRuntime(app)
        val density = app.resources.displayMetrics.density
        val safeBottomDp = 24f
        val safeBottomPx = (safeBottomDp * density).toInt()
        val windowHeightDp = DragTargetZones.OVERLAY_HEIGHT_DP + safeBottomDp
        val screenW = (DragTargetZones.OVERLAY_WIDTH_DP * density).toInt()
        val screenH = (windowHeightDp * density).toInt()
        val geom = DragTargetZones.geometry(screenW, screenH, safeBottomPx, density)

        compose.setContent {
            ZetaTheme {
                Box(Modifier.size(DragTargetZones.OVERLAY_WIDTH_DP.dp, windowHeightDp.dp)) {
                    DismissTargetContent(
                        visible = true,
                        activeZone = DragTargetZone.PAUSE_TOGGLE,
                        phase = OverlayPhase.RUNNING,
                        safeBottomDp = safeBottomDp,
                    )
                }
            }
        }
        advanceUi()

        val pauseCircle =
            bounds(compose.onNodeWithTag("drag_target_pause_circle", useUnmergedTree = true))
        val hideCircle =
            bounds(compose.onNodeWithTag("drag_target_hide_circle", useUnmergedTree = true))
        val visualPauseCenterYDp = (pauseCircle.top.value + pauseCircle.bottom.value) / 2f
        val visualHideCenterYDp = (hideCircle.top.value + hideCircle.bottom.value) / 2f
        val geomPauseCenterYDp = geom.pauseCenterY / density
        val geomHideCenterYDp = geom.hideCenterY / density

        assertTrue(
            "左环视觉圆心应与几何磁吸圆心严格重合：visual=$visualPauseCenterYDp geom=$geomPauseCenterYDp",
            abs(visualPauseCenterYDp - geomPauseCenterYDp) <= 1f,
        )
        assertTrue(
            "右环视觉圆心应与几何磁吸圆心严格重合：visual=$visualHideCenterYDp geom=$geomHideCenterYDp",
            abs(visualHideCenterYDp - geomHideCenterYDp) <= 1f,
        )
        assertTrue(
            "圆环放大 1.18x 后顶部不得被窗口上沿裁切：top=${pauseCircle.top}",
            pauseCircle.top >= 12.dp,
        )
        compose.onNodeWithContentDescription(Strings.overlayPause()).assertExists()
        compose.onNodeWithContentDescription(Strings.overlayEdgePeek()).assertExists()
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
}

@GraphicsMode(GraphicsMode.Mode.NATIVE)
class StatusCapsuleMotionTest : ComposeUiTest(motionScale = 1f) {
    @Test
    fun edgePeekCollapseKeepsCardUntilExpansionFinishes() {
        Fixtures.readyRuntime(app)
        val state =
            CapsuleState().apply {
                focus = FakeOverlayFocus(OverlayPhase.RUNNING, step = "执行中", thought = "")
                shown = true
                expanded = true
                spot = CapsuleSpot.edgePeek(1f, 0.25f)
            }
        compose.mainClock.autoAdvance = false
        compose.setContent {
            ZetaTheme {
                Box(
                    Modifier.width(
                        CapsuleLayout.windowWidth(expanded = true, hasScreen = false).dp,
                    ),
                ) {
                    StatusCapsule(state, NoCapsuleControls)
                }
            }
        }
        advanceUi(300)
        compose.onNodeWithContentDescription(Strings.overlayEdgePeekLabel()).assertDoesNotExist()
        compose.onNodeWithText("整理相册里的截图").assertExists()

        compose.runOnUiThread { state.expanded = false }
        // 第 0 帧及折叠动画进行中应保持 CapsuleCard，不提前切成光刃耳标
        advanceUi(0)
        compose.onNodeWithContentDescription(Strings.overlayEdgePeekLabel()).assertDoesNotExist()
        advanceUi(40)
        compose.onNodeWithContentDescription(Strings.overlayEdgePeekLabel()).assertDoesNotExist()

        // 物理弹簧（ZetaMotion.spatialSnappy）约 ~300ms 收敛，推进 400ms 后完成切回光刃耳标
        advanceUi(400)
        compose.onNodeWithContentDescription(Strings.overlayEdgePeekLabel()).assertExists()
    }

    @Test
    fun touchPulseResetsWhenTouchBecomesNullOrStale() {
        val touch = mutableStateOf<TouchMark?>(null)
        var latestPulse = -1f
        compose.mainClock.autoAdvance = false
        compose.setContent {
            val pulse = rememberTouchPulse(touch.value)
            latestPulse = pulse.value
        }
        advanceUi(16)
        assertEquals(0f, latestPulse, 0.001f)

        compose.runOnUiThread {
            touch.value =
                TouchMark(
                    onAgentDisplay = true,
                    x = 0.5f,
                    y = 0.5f,
                    at = SystemClock.uptimeMillis(),
                )
        }
        advanceUi(60)
        assertTrue("新鲜触摸应触发脉冲：latestPulse=$latestPulse", latestPulse > 0.1f)

        compose.runOnUiThread { touch.value = null }
        advanceUi(32)
        assertEquals("清空 touch 后脉冲应归零", 0f, latestPulse, 0.001f)

        compose.runOnUiThread {
            touch.value =
                TouchMark(
                    onAgentDisplay = true,
                    x = 0.2f,
                    y = 0.2f,
                    at = SystemClock.uptimeMillis(),
                )
        }
        advanceUi(60)
        assertTrue("再次收到新鲜触摸应重新触发脉冲：latestPulse=$latestPulse", latestPulse > 0.1f)

        compose.runOnUiThread {
            touch.value =
                TouchMark(
                    onAgentDisplay = true,
                    x = 0.2f,
                    y = 0.2f,
                    at = SystemClock.uptimeMillis() - 5_000L,
                )
        }
        advanceUi(32)
        assertEquals("过期 touch 后脉冲应归零", 0f, latestPulse, 0.001f)
    }

    @Test
    fun expandedCapsuleShowsQuickContinueButtonForNeedsUserAndInvokesCallback() {
        Fixtures.readyRuntime(app)
        var resumed = false
        val focus =
            object :
                OverlayFocus by FakeOverlayFocus(OverlayPhase.FINISHED, step = "已完成", thought = ""),
                NeedsUserQuickResume {
                override val needsUserResume: Boolean = true

                override fun resumeAfterNeedsUser() {
                    resumed = true
                }
            }
        val state =
            CapsuleState().apply {
                this.focus = focus
                shown = true
                expanded = true
            }
        compose.setContent {
            ZetaTheme {
                Box(Modifier.width(CapsuleLayout.capsuleWidth(true, false, 0f).dp)) {
                    StatusCapsule(state, NoCapsuleControls)
                }
            }
        }
        advanceUi()
        compose.onNodeWithText(Strings.overlayNeedsUserContinue()).assertExists().performClick()
        assertTrue("点击「我已完成，继续」应触发 resumeAfterNeedsUser", resumed)
    }

    @Test
    fun sameFrameExpandAndCollapseStillFiresOnCollapsedSettled() {
        Fixtures.readyRuntime(app)
        var settledCount = 0
        lateinit var state: CapsuleState
        val controls =
            object : CapsuleControls by NoCapsuleControls {
                override fun onCollapsedSettled() {
                    settledCount++
                    state.windowExpanded = false
                }
            }
        state =
            CapsuleState().apply {
                focus = FakeOverlayFocus(OverlayPhase.RUNNING, step = "执行中", thought = "")
                shown = true
                expanded = false
                windowExpanded = false
            }
        compose.mainClock.autoAdvance = false
        compose.setContent {
            ZetaTheme {
                Box(
                    Modifier.width(
                        CapsuleLayout.windowWidth(expanded = true, hasScreen = false).dp,
                    ),
                ) {
                    StatusCapsule(state, controls)
                }
            }
        }
        advanceUi(16)
        assertEquals(0, settledCount)

        // 同帧展开后立刻收起：motion.expansion 仍为 0f，derivedStateOf 必须触发 onCollapsedSettled
        compose.runOnUiThread {
            state.windowExpanded = true
            state.expanded = true
            state.expanded = false
        }
        advanceUi(16)
        assertEquals("同帧开关必须触发一次 onCollapsedSettled", 1, settledCount)
        assertEquals(false, state.windowExpanded)

        // 正常展开后收起：动画中段不提前触发，落定到 <= 0.001f 后触发第二次
        compose.runOnUiThread {
            state.windowExpanded = true
            state.expanded = true
        }
        advanceUi(350)
        assertEquals("展开期间不得误触发 onCollapsedSettled", 1, settledCount)

        compose.runOnUiThread { state.expanded = false }
        advanceUi(32)
        assertEquals("折叠动画中段不得提前触发 onCollapsedSettled", 1, settledCount)

        advanceUi(400)
        assertEquals("折叠动画落定后应触发 onCollapsedSettled", 2, settledCount)
        assertEquals(false, state.windowExpanded)
    }

    @Test
    fun collapsingPanelSwallowsActionRowTouchesWhileHeaderStillReopens() {
        Fixtures.readyRuntime(app)
        val inputModeCalls = mutableListOf<Boolean>()
        var pauseCalls = 0
        var stopCalls = 0
        var toggleCalls = 0
        val focus =
            object :
                OverlayFocus by FakeOverlayFocus(
                    OverlayPhase.RUNNING,
                    step = "执行中",
                    thought = "",
                ) {
                override fun pause() {
                    pauseCalls++
                }

                override fun stop() {
                    stopCalls++
                }
            }
        lateinit var state: CapsuleState
        val controls =
            object : CapsuleControls by NoCapsuleControls {
                override fun toggle() {
                    toggleCalls++
                    state.expanded = !state.expanded
                    if (state.expanded) state.windowExpanded = true
                }

                override fun setInputMode(enabled: Boolean) {
                    inputModeCalls += enabled
                    state.inputMode = enabled
                }

                override fun onCollapsedSettled() {
                    state.windowExpanded = false
                }
            }
        state =
            CapsuleState().apply {
                this.focus = focus
                shown = true
                expanded = true
                windowExpanded = true
            }
        compose.mainClock.autoAdvance = false
        compose.setContent {
            ZetaTheme {
                Box(
                    Modifier.width(
                        CapsuleLayout.windowWidth(expanded = true, hasScreen = false).dp,
                    ),
                ) {
                    StatusCapsule(state, controls)
                }
            }
        }
        advanceUi(350)
        compose.onNodeWithContentDescription(Strings.overlaySupplement()).assertExists()

        // 触发收起后进入折叠动画前半段：面板区仍在视口内，点击 ActionRow 各按钮应全部被 swallowAll 吞掉
        compose.runOnUiThread { state.expanded = false }
        advanceUi(16)
        compose.onNodeWithContentDescription(Strings.overlaySupplement()).performClick()
        compose.onNodeWithContentDescription(Strings.overlayPause()).performClick()
        compose.onNodeWithContentDescription(Strings.overlayStop()).performClick()
        advanceUi(16)
        assertEquals("折叠动画期点击补充输入钮应被吞掉", emptyList<Boolean>(), inputModeCalls)
        assertEquals("折叠动画期 state.inputMode 应保持 false", false, state.inputMode)
        assertEquals("折叠动画期点击暂停钮应被吞掉", 0, pauseCalls)
        assertEquals("折叠动画期点击停止钮应被吞掉", 0, stopCalls)
        assertEquals("折叠动画期点击面板区不得误触发外层 toggle", 0, toggleCalls)

        // 推进至折叠中后段（内层 placeable 上移越入 CapsuleHeader 纵坐标区间，面板仍未卸载）：
        // 即使 CapsulePanelFold 高度缩至 <48dp，点击 CapsuleHeader 仍须触发 toggle 重新展开且不误触面板按钮
        advanceUi(80)
        compose.onNodeWithContentDescription(Strings.overlaySupplement()).assertExists()
        compose.onNodeWithText("执行中", useUnmergedTree = true).performTouchInput { click() }
        advanceUi(16)
        assertEquals("折叠动画期点击 CapsuleHeader 仍应触发 toggle 重新展开", 1, toggleCalls)
        assertEquals("点击 CapsuleHeader 后应切回 expanded = true", true, state.expanded)
        assertEquals("点击 CapsuleHeader 重开时不得误触已裁切的补充输入钮", emptyList<Boolean>(), inputModeCalls)
        assertEquals("点击 CapsuleHeader 重开时不得误触已裁切的暂停钮", 0, pauseCalls)
        assertEquals("点击 CapsuleHeader 重开时不得误触已裁切的停止钮", 0, stopCalls)

        // 重新展开后解除吞触，ActionRow 补充输入钮恢复正常点击
        advanceUi(350)
        compose.onNodeWithContentDescription(Strings.overlaySupplement()).performClick()
        advanceUi(16)
        assertEquals("重新展开后补充输入钮应恢复正常触发", listOf(true), inputModeCalls)
        assertEquals(true, state.inputMode)

        // 再次收起至折叠中后段：直接点击 CapsuleHeader 内与补充输入钮未裁切区域重叠的坐标，
        // 仍须由 CapsuleHeader 命中 toggle 重开，既不被 swallowAll 截胡也不穿透到已裁切按钮
        compose.runOnUiThread {
            state.inputMode = false
            state.expanded = false
        }
        advanceUi(112)
        val suppUnclipped =
            compose
                .onNodeWithContentDescription(Strings.overlaySupplement())
                .getUnclippedBoundsInRoot()
        val headerNode = compose.onNodeWithContentDescription(Strings.overlayCapsuleExpand("执行中"))
        val headerBounds = headerNode.fetchSemanticsNode().boundsInRoot
        val density = app.resources.displayMetrics.density
        assertTrue(
            "折叠中后段补充输入钮未裁切区应上移与 CapsuleHeader 重叠：header=$headerBounds supp=$suppUnclipped",
            suppUnclipped.bottom.value * density > headerBounds.top &&
                suppUnclipped.top.value * density < headerBounds.bottom,
        )
        val overlapX =
            (((suppUnclipped.left.value + suppUnclipped.right.value) / 2f) * density).coerceIn(
                headerBounds.left + 1f,
                headerBounds.right - 1f,
            )
        val overlapY =
            (((suppUnclipped.top.value + suppUnclipped.bottom.value) / 2f) * density).coerceIn(
                headerBounds.top + 1f,
                headerBounds.bottom - 1f,
            )
        headerNode.performTouchInput {
            click(Offset(overlapX - headerBounds.left, overlapY - headerBounds.top))
        }
        advanceUi(16)
        assertEquals("点击与被裁切按钮重叠的 CapsuleHeader 区域仍应触发 toggle", 2, toggleCalls)
        assertEquals(true, state.expanded)
        assertEquals("点击重叠标题区不得误触已裁切的补充输入钮", listOf(true), inputModeCalls)
    }

    @Test
    fun collapsedCapsuleLeavesInputModeWhenInputModeTurnsTrueWhileCollapsed() {
        Fixtures.readyRuntime(app)
        var clearCount = 0
        lateinit var state: CapsuleState
        val controls =
            object : CapsuleControls by NoCapsuleControls {
                override fun setInputMode(enabled: Boolean) {
                    state.inputMode = enabled
                    if (!enabled) clearCount++
                }
            }
        state =
            CapsuleState().apply {
                focus = FakeOverlayFocus(OverlayPhase.RUNNING, step = "执行中", thought = "")
                shown = true
                expanded = false
                inputMode = false
            }
        compose.mainClock.autoAdvance = false
        compose.setContent {
            ZetaTheme {
                Box(
                    Modifier.width(
                        CapsuleLayout.windowWidth(expanded = false, hasScreen = false).dp,
                    ),
                ) {
                    StatusCapsule(state, controls)
                }
            }
        }
        advanceUi(32)

        // 折叠态下若 state.inputMode 被置为 true，LaunchedEffect(expanded, state.inputMode) 须自动退出输入态
        compose.runOnUiThread { state.inputMode = true }
        advanceUi(120)
        assertEquals("折叠态 inputMode 异常置 true 后必须自动清回 false", false, state.inputMode)
        assertEquals("应调用一次 setInputMode(false) 清理输入态", 1, clearCount)
    }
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

    override fun onMorphSettled() = Unit

    override fun onExitSettled() = Unit

    override fun setInputMode(enabled: Boolean) = Unit

    override fun reportContentSize(width: Int, height: Int) = Unit

    override fun reportHomePillSize(widthDp: Float, heightDp: Float) = Unit

    override fun reportEdgePeekRect(left: Int, top: Int, right: Int, bottom: Int) = Unit

    override fun onDragStart() = Unit

    override fun onDrag(dx: Float, dy: Float) = Unit

    override fun onDragEnd(velocityX: Float, velocityY: Float) = Unit

    override fun moveTo(spot: CapsuleSpot) = Unit

    override fun edgePeek() = Unit

    override fun onScreenChanged() = Unit

    override fun takeOver() = Unit

    override fun fullscreen(stage: Rect, frame: VirtualScreen.Frame?) = Unit

    override fun openInZeta() = Unit
}
