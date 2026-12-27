package com.dzshzx.zeta.ui.overlay

import android.animation.ValueAnimator
import android.graphics.PixelFormat
import android.media.ImageReader
import android.os.HandlerThread
import android.os.Looper
import android.view.View
import android.view.WindowManager
import android.view.inspector.WindowInspector
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import androidx.compose.runtime.snapshots.Snapshot
import com.dzshzx.zeta.core.BridgeFocus
import com.dzshzx.zeta.core.PhoneCallKind
import com.dzshzx.zeta.core.PhoneHost
import com.dzshzx.zeta.core.ZetaRuntime
import com.dzshzx.zeta.core.diag.DiagLevel
import com.dzshzx.zeta.core.diag.DiagLog
import com.dzshzx.zeta.phone.OverlayFocus
import com.dzshzx.zeta.phone.OverlayPhase
import com.dzshzx.zeta.phone.TouchMark
import com.dzshzx.zeta.phone.VirtualScreen
import com.dzshzx.zeta.phone.ZetaAccessibilityService
import com.dzshzx.zeta.ui.ComposeUiTest
import com.dzshzx.zeta.ui.Fixtures
import com.dzshzx.zeta.ui.newFakeScreen
import java.time.Duration
import kotlin.math.abs
import kotlin.math.roundToInt
import kotlinx.coroutines.flow.MutableSharedFlow
import org.junit.After
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNull
import org.junit.Assert.assertSame
import org.junit.Assert.assertTrue
import org.junit.Before
import org.junit.Test
import org.robolectric.Robolectric
import org.robolectric.Shadows.shadowOf

/**
 * 胶囊窗口的寿命，看 WindowManager 里还有没有它：退场时 `PlatformCoordinator.overlayState.value.capsuleBounds` 马上就是
 * null，窗口漏着也看不出来。
 *
 * 主线程的时间（[idle]）和 Compose 的时钟（[animate]）各走各的：只推前者，就是退场动画一直没有回报的样子。
 */
class OverlayHostTest : ComposeUiTest(motionScale = 1f) {
    private lateinit var runtime: ZetaRuntime
    private lateinit var client: BridgeFocus
    private lateinit var clientDisplayWorker: HandlerThread
    private lateinit var clientDisplayReader: ImageReader

    @Before
    fun setUp() {
        compose.mainClock.autoAdvance = false
        runtime = Fixtures.readyRuntime(app)
        runtime.platform.phoneHost.openLocalBridged(CLIENT) { false }
        client = runtime.platform.bridgeFoci.single { it.key == PhoneHost.localBridgeKey(CLIENT) }
        clientDisplayWorker = HandlerThread("overlay-host-test-vd").apply { start() }
        clientDisplayReader = ImageReader.newInstance(320, 640, PixelFormat.RGBA_8888, 2)
        client.phone.slot.agentDisplay = newFakeScreen(clientDisplayReader, clientDisplayWorker)
        client.phone.slot.agentDisplayAsleep = false
        SnapshotNotifier.ensureStarted()
        OverlayHost.attach(Robolectric.buildService(ZetaAccessibilityService::class.java).get())
    }

    @After
    fun tearDown() {
        OverlayHost.detach()
        client.phone.slot.agentDisplay = null
        clientDisplayWorker.quitSafely()
        clientDisplayWorker.join(1_000)
        clientDisplayReader.close()
    }

    private fun idle(ms: Long = 0) = shadowOf(Looper.getMainLooper()).idleFor(Duration.ofMillis(ms))

    private fun animate() = advanceUi(600)

    private fun capsuleWindows(): List<View> =
        WindowInspector.getGlobalWindowViews().filter {
            (it.layoutParams as? WindowManager.LayoutParams)?.title == "ZetaCapsule"
        }

    private fun warnings(part: String): List<String> =
        DiagLog.entries()
            .filter { it.level == DiagLevel.Warn && part in it.message }
            .map { it.message }

    private fun callPhone() {
        runtime.platform.phoneHost.onLocalBridgeCall(CLIENT, started = true)
        runtime.platform.phoneHost.onLocalBridgeCall(CLIENT, started = false)
        idle()
        animate()
        assertSame("刚调用过：胶囊该显示它", client, runtime.platform.alerts.overlayFocus)
        assertEquals("胶囊窗口挂上", 1, capsuleWindows().size)
    }

    private fun stopClient() {
        client.stop()
        assertNull("停止后焦点没了", runtime.platform.alerts.overlayFocus)
        idle()
    }

    @Test
    fun windowGoesAwayEvenIfTheExitAnimationNeverReports() {
        val before = warnings(FALLBACK).size
        callPhone()
        stopClient()
        idle(900)
        assertEquals("先等退场动画", 1, capsuleWindows().size)
        idle(200)
        assertEquals("动画没有回报也收掉窗口", emptyList<View>(), capsuleWindows())
        val logged = warnings(FALLBACK).drop(before)
        assertEquals("记一条，复现时据此分清是窗口层还是状态层", 1, logged.size)
        assertTrue(logged.single(), "materializing=false" in logged.single())
    }

    @Test
    fun focusComingBackCancelsThePendingRemoval() {
        val before = warnings(FALLBACK).size
        callPhone()
        stopClient()
        idle(500)
        callPhone()
        idle(700)
        assertEquals("又有焦点了：窗口留着", 1, capsuleWindows().size)
        assertEquals("上一次的时限作废", before, warnings(FALLBACK).size)
        stopClient()
        idle(900)
        assertEquals("时限从这一次算起", 1, capsuleWindows().size)
        idle(200)
        assertEquals(emptyList<View>(), capsuleWindows())
    }

    @Test
    fun finishedExitAnimationRemovesTheWindowBeforeTheFallback() {
        val before = warnings(FALLBACK).size
        callPhone()
        stopClient()
        animate()
        assertEquals("退场动画放完就收掉，不等时限", emptyList<View>(), capsuleWindows())
        idle(1_100)
        assertEquals("动画报过了：时限不再响", before, warnings(FALLBACK).size)
    }

    @Test
    fun failedWindowRemovalIsLogged() {
        val before = warnings(REMOVE_FAILED).size
        callPhone()
        app.getSystemService(WindowManager::class.java)
            .removeViewImmediate(capsuleWindows().single())
        OverlayHost.detach()
        val logged = warnings(REMOVE_FAILED).drop(before)
        assertEquals("系统里移不掉要留下记录", 1, logged.size)
        assertTrue(logged.single(), "ZetaCapsule" in logged.single())
    }

    private fun params() = capsuleWindows().single().layoutParams as WindowManager.LayoutParams

    private fun settleMotion() {
        repeat(12) {
            idle(60)
            advanceUi(60)
        }
    }

    @Test
    fun draggedCapsuleDocksAndComesBackWhereItWasLeft() {
        callPhone()
        assertEquals("没挪过：居中靠系统", 0, params().x)
        val wide = params().width
        controls().moveTo(CapsuleSpot(1f, 0.5f, docked = true))
        settleMotion()
        assertTrue("停靠后窗口缩到小标记那么大：${params().width}", params().width < wide / 2)
        assertTrue("在屏幕右半边", params().x > 0)
        assertTrue("停靠着不算显示：超级岛照常", runtime.platform.overlayState.value.capsuleDocked)

        controls().toggle()
        settleMotion()
        assertFalse("展开了就算显示", runtime.platform.overlayState.value.capsuleDocked)
        controls().collapse()
        settleMotion()
        assertTrue(runtime.platform.overlayState.value.capsuleDocked)
        val docked = params().x to params().y

        stopClient()
        animate()
        idle(1_100)
        callPhone()
        settleMotion()
        assertEquals("下次出现还在原处", docked, params().x to params().y)
        controls().moveTo(CapsuleSpot.Home)
        settleMotion()
        assertEquals(0, params().x)
        assertEquals(wide, params().width)
        assertEquals("", runtime.settings.capsuleSpot)
    }

    @Test
    fun keyboardPushesTheCapsuleUpAndBack() {
        callPhone()
        controls().moveTo(CapsuleSpot(0.3f, 1f))
        settleMotion()
        val bottom = params().y
        runtime.platform.updateMainImeTop(bottom - 100)
        idle()
        assertTrue("键盘开着：让到键盘上面", params().y + params().height <= bottom - 100)
        runtime.platform.updateMainImeTop(null)
        idle()
        assertEquals("键盘收了：回到原处", bottom, params().y)
        controls().moveTo(CapsuleSpot.Home)
        settleMotion()
    }

    @Test
    fun edgePeekSticksToPhysicalEdgeAndPublishesDockedFlag() {
        callPhone()
        controls().toggle()
        settleMotion()
        controls().edgePeek()
        settleMotion()
        val density = app.resources.displayMetrics.density
        val screenW = app.resources.displayMetrics.widthPixels
        val lp = params()
        val expectedW = (CapsuleLayout.edgePeekWindowWidth() * density).toInt()
        assertTrue(
            "EdgePeek 窗口宽度应紧贴耳标加内侧 bleed：${lp.width}",
            kotlin.math.abs(lp.width - expectedW) <= 2,
        )
        val winRight = (screenW - lp.width) / 2 + lp.width + lp.x
        assertTrue(
            "右侧 EdgePeek 应直贴物理右边缘：winRight=$winRight screenW=$screenW",
            kotlin.math.abs(winRight - screenW) <= 2,
        )
        assertTrue(
            "EdgePeek 应置 capsuleDocked = true 放行超级岛与完成通知",
            runtime.platform.overlayState.value.capsuleDocked,
        )

        controls().moveTo(CapsuleSpot.Home)
        settleMotion()
    }

    @Test
    fun edgePeekAutoRevealsWhenPausedOrControlling() {
        callPhone()
        controls().moveTo(CapsuleSpot.edgePeek(1f, 0.25f))
        settleMotion()
        assertTrue(runtime.platform.overlayState.value.capsuleDocked)
        val peekWidth = params().width

        client.pause()
        idle(60)
        settleMotion()
        assertTrue("暂停后应从 EdgePeek 探出为 SideMini", params().width > peekWidth)
        assertTrue(
            "SideMini 仍保持 capsuleDocked = true",
            runtime.platform.overlayState.value.capsuleDocked,
        )

        controls().moveTo(CapsuleSpot.Home)
        settleMotion()
    }

    @Test
    fun virtualScreenAutoDocksAfterDelayUnlessUserMoved() {
        val worker = android.os.HandlerThread("host-autodock-screen").apply { start() }
        val reader =
            android.media.ImageReader.newInstance(
                320,
                640,
                android.graphics.PixelFormat.RGBA_8888,
                2,
            )
        val screen = com.dzshzx.zeta.ui.newFakeScreen(reader, worker)
        val screenFocus =
            object : com.dzshzx.zeta.phone.OverlayFocus {
                override val phase = com.dzshzx.zeta.phone.OverlayPhase.RUNNING
                override val step = "在后台操作相册"
                override val thought = ""
                override val title = "整理相册"
                override val inZeta = true
                override val appName = "相册"
                override val userControlling = false
                override val screen = screen
                override val touches =
                    kotlinx.coroutines.flow.MutableSharedFlow<com.dzshzx.zeta.phone.TouchMark>()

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
        try {
            // 先排空 attach 时 combine 的初始 null 发射，避免随后覆盖测试焦点
            idle()
            OverlayHost.onFocusForTest(screenFocus)
            idle()
            animate()
            assertEquals("初始应位于顶中 Home", 0, params().x)
            assertFalse(runtime.platform.overlayState.value.capsuleDocked)

            idle(CapsuleLayout.AUTO_DOCK_DELAY_MS - 100)
            advanceUi(100)
            assertEquals("未满 1.6s 不应提前归边", 0, params().x)

            idle(200)
            settleMotion()
            assertTrue(
                "满 1.6s 应自动归至右上 SideMini",
                params().x > 0 && runtime.platform.overlayState.value.capsuleDocked,
            )

            // 手动挪回 Home 后不应再自动归边
            controls().moveTo(CapsuleSpot.Home)
            settleMotion()
            idle(CapsuleLayout.AUTO_DOCK_DELAY_MS + 300)
            settleMotion()
            assertEquals("用户手动定位后不再自动归边", 0, params().x)
        } finally {
            OverlayHost.onFocusForTest(null)
            idle()
            animate()
            reader.close()
            worker.quitSafely()
        }
    }

    @Test
    fun dragEndNearEdgeShrinksImmediatelyWithoutDeadZone() {
        callPhone()
        val wide = params().width
        controls().onDragStart()
        idle(16)
        advanceUi(16)
        val density = app.resources.displayMetrics.density
        controls().onDrag(240f * density, 120f * density)
        idle(16)
        advanceUi(16)
        controls().onDragEnd(0f)
        idle(16)
        advanceUi(16)
        assertTrue(
            "拖离顶中达阈值后松手应立刻收敛到 SideMini 紧凑窗：${params().width} vs $wide",
            params().width < wide / 2,
        )
        controls().moveTo(CapsuleSpot.Home)
        settleMotion()
    }

    @Test
    fun switchingToHeldFocusFromEdgePeekResizesWindowToSideMini() {
        callPhone()
        controls().moveTo(CapsuleSpot.edgePeek(1f, 0.25f))
        settleMotion()
        val peekWidth = params().width
        assertTrue(runtime.platform.overlayState.value.capsuleDocked)

        val heldFocus =
            object : OverlayFocus {
                override val phase = OverlayPhase.PAUSED
                override val step = "已暂停"
                override val thought = ""
                override val title = "暂停任务"
                override val inZeta = true
                override val appName: String? = null
                override val userControlling = false
                override val screen = null
                override val touches = MutableSharedFlow<TouchMark>()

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
        try {
            OverlayHost.onFocusForTest(heldFocus)
            idle(60)
            advanceUi(60)
            assertTrue(
                "切到 held 焦点后窗口应从 EdgePeek 扩为 SideMini：now=${params().width} peek=$peekWidth",
                params().width > peekWidth,
            )
            assertTrue(runtime.platform.overlayState.value.capsuleDocked)
        } finally {
            controls().moveTo(CapsuleSpot.Home)
            settleMotion()
            OverlayHost.onFocusForTest(null)
            idle()
            animate()
        }
    }

    @Test
    fun onFocusNullDuringDragCancelsDragAndLaterDragEndIsNoop() {
        callPhone()
        val density = app.resources.displayMetrics.density
        controls().onDragStart()
        idle(16)
        advanceUi(16)
        controls().onDrag(240f * density, 120f * density)
        idle(16)
        advanceUi(16)

        OverlayHost.onFocusForTest(null)
        idle(16)
        controls().onDragEnd(0f)
        assertEquals("焦点清空取消拖拽后，后续 onDragEnd 不应持久化位置", "", runtime.settings.capsuleSpot)
        animate()
        assertEquals(emptyList<View>(), capsuleWindows())
    }

    @Test
    fun finishSettleCancelDoesNotTriggerEarlyShrink() {
        callPhone()
        val setDurationScale =
            ValueAnimator::class.java.getMethod("setDurationScale", Float::class.javaPrimitiveType)
        setDurationScale.invoke(null, 1f)
        try {
            val wide = params().width
            controls().moveTo(CapsuleSpot.docked(1f, 0.3f))
            assertEquals("settle 启动后窗口应保持 Normal 宽", wide, params().width)

            // 焦点置空应取消旧 settle 并清 pendingShrink，cancel() 不得同步触发 doOnEnd 提前缩窗
            OverlayHost.onFocusForTest(null)
            assertEquals("取消 settle 瞬间不应同步缩成 SideMini", wide, params().width)
            idle(260)
            assertEquals("取消 settle 后不应误缩成 SideMini", wide, params().width)
            animate()
            assertEquals(emptyList<View>(), capsuleWindows())
        } finally {
            setDurationScale.invoke(null, 0f)
        }
    }

    @Test
    fun screenChangedDuringDragRestoresCompactWindowForm() {
        callPhone()
        controls().moveTo(CapsuleSpot.docked(1f, 0.3f))
        settleMotion()
        val miniWidth = params().width

        controls().onDragStart()
        idle(16)
        advanceUi(16)
        assertTrue("起拖后应切到拖曳宽窗", params().width > miniWidth)

        controls().onScreenChanged()
        idle(16)
        advanceUi(16)
        assertEquals("旋转中断拖拽后应立即恢复 SideMini 紧凑窗口", miniWidth, params().width)

        controls().moveTo(CapsuleSpot.Home)
        settleMotion()
    }

    @Test
    fun expandedDragPreservesWindowSizeAndClampsWithoutJumping() {
        callPhone()
        controls().toggle()
        settleMotion()
        val expandedW = params().width
        val expandedH = params().height
        val expandedX = params().x
        val expandedY = params().y
        val density = app.resources.displayMetrics.density

        controls().onDragStart()
        idle(16)
        advanceUi(16)
        assertEquals(expandedW, params().width)
        assertEquals(expandedH, params().height)
        assertTrue("展开态起拖不应横向跳变", abs(params().x - expandedX) <= 1)
        assertTrue("展开态起拖不应纵向跳变", abs(params().y - expandedY) <= 1)

        controls().onDrag(0f, 120f * density)
        idle(16)
        advanceUi(16)
        assertEquals(expandedW, params().width)
        assertEquals(expandedH, params().height)
        assertTrue("展开态应随手势下移", params().y > expandedY)

        controls().onDragEnd(0f)
        idle(16)
        advanceUi(16)
        assertEquals(expandedW, params().width)
        assertEquals(expandedH, params().height)
        assertFalse("展开态拖动不应进入停靠", runtime.platform.overlayState.value.capsuleDocked)

        controls().collapse()
        settleMotion()
        controls().moveTo(CapsuleSpot.Home)
        settleMotion()
    }

    @Test
    fun dragStartFromBottomAndFreeReleaseKeepVisualAnchor() {
        callPhone()
        val density = app.resources.displayMetrics.density
        val screenW = app.resources.displayMetrics.widthPixels
        controls().moveTo(CapsuleSpot(0.5f, 1f))
        settleMotion()
        val bottomY = params().y

        controls().onDragStart()
        idle(16)
        advanceUi(16)
        val dragStartY = params().y
        assertTrue(
            "从底部起拖应计入 spot.y 竖向余量：bottomY=$bottomY dragStartY=$dragStartY",
            dragStartY >= bottomY,
        )

        controls().onDrag(95f * density, -160f * density)
        idle(16)
        advanceUi(16)
        val dragLp = params()
        val dragCenterX = (screenW - dragLp.width) / 2 + dragLp.x + dragLp.width / 2f

        controls().onDragEnd(0f)
        val saved = CapsuleSpot.decode(runtime.settings.capsuleSpot)
        assertFalse("自由位置松手不应停靠：$saved", saved.docked)
        val expectedContentW =
            (CapsuleLayout.dockedWidth(client.screen != null) + CapsuleLayout.SIDE_MARGIN_DP * 2) *
                density
        val landLp = params()
        val landWinLeft = (screenW - landLp.width) / 2 + landLp.x
        val landCardCenterX =
            landWinLeft +
                ((landLp.width - expectedContentW).coerceAtLeast(0f) * saved.x) +
                expectedContentW / 2f
        assertTrue(
            "松手瞬间卡片视觉中心应对齐拖拽结束中心：drag=$dragCenterX land=$landCardCenterX",
            abs(landCardCenterX - dragCenterX) <= 3f,
        )

        settleMotion()
        controls().moveTo(CapsuleSpot.Home)
        settleMotion()
    }

    @Test
    fun heldPhaseDuringDragDoesNotInterruptAndEdgePeekReleaseFallsBackToSideMini() {
        callPhone()
        controls().moveTo(CapsuleSpot.edgePeek(1f, 0.25f))
        settleMotion()
        val peekW = params().width

        controls().onDragStart()
        idle(16)
        advanceUi(16)
        val dragW = params().width
        assertTrue(dragW > peekW)

        client.pause()
        idle(60)
        advanceUi(60)
        assertEquals("拖拽中途切为 held 不应打断拖拽", dragW, params().width)

        controls().onDrag(80f * app.resources.displayMetrics.density, 0f)
        idle(16)
        advanceUi(16)
        controls().onDragEnd(0f)
        settleMotion()
        assertTrue("held 状态下松手在 EdgePeek 应回落为 SideMini", params().width > peekW)
        assertFalse(CapsuleSpot.decode(runtime.settings.capsuleSpot).isEdgePeek)

        controls().moveTo(CapsuleSpot.Home)
        settleMotion()
    }

    @Test
    fun edgePeekToggleOpensSideMiniFirstThenExpandsOnSecondTap() {
        callPhone()
        controls().moveTo(CapsuleSpot.edgePeek(1f, 0.25f))
        settleMotion()
        val peekView = capsuleWindows().single()
        val peekW = params().width
        controls().reportEdgePeekRect(0, 0, 40, 120)
        idle(16)

        // U6=A：轻点耳标先弹 SideMini（继续保留 SideMini 侧边手势排除区），再点一次才展开完整面板并清空排除区
        controls().toggle()
        settleMotion()
        val sideMiniW = params().width
        assertFalse(
            "SideMini 稳态紧贴屏边，必须保留系统手势排除区防侧滑返回冲突",
            peekView.systemGestureExclusionRects.isEmpty(),
        )
        assertTrue("首次轻点耳标应先弹为 SideMini：sideMini=$sideMiniW peek=$peekW", sideMiniW > peekW)
        assertTrue("SideMini 仍保持停靠收起标记", runtime.platform.overlayState.value.capsuleDocked)

        controls().toggle()
        settleMotion()
        assertTrue("展开完整面板后应清空系统手势排除区", peekView.systemGestureExclusionRects.isEmpty())
        assertTrue(
            "二次轻点 SideMini 应展开完整面板：${params().width} vs $sideMiniW",
            params().width > sideMiniW,
        )
        assertFalse("展开后不再是停靠态", runtime.platform.overlayState.value.capsuleDocked)

        controls().collapse()
        settleMotion()
        controls().moveTo(CapsuleSpot.Home)
        settleMotion()
    }

    @Test
    fun oddScreenWidthEdgePeekAlignsFlush() {
        for ((screenW, width) in listOf(1081 to 96, 1081 to 95, 1080 to 96)) {
            val centerOffset = (screenW - width) / 2
            val leftX = OverlayHost.edgePeekWindowX(screenW, width, leftEdge = true)
            val rightX = OverlayHost.edgePeekWindowX(screenW, width, leftEdge = false)
            assertEquals("左侧 EdgePeek 应直贴 x=0", 0, centerOffset + leftX)
            assertEquals(
                "右侧 EdgePeek 应直贴 x=$screenW",
                screenW,
                centerOffset + rightX + width,
            )
        }
    }

    @Test
    fun screenChangeDuringDragUpdatesDockedSizeAndAnchor() {
        val worker = HandlerThread("host-drag-screen-switch").apply { start() }
        val reader = ImageReader.newInstance(320, 640, PixelFormat.RGBA_8888, 2)
        val fakeScreen = newFakeScreen(reader, worker)
        val focus =
            object : OverlayFocus {
                override val phase = OverlayPhase.RUNNING
                override val step = "执行中"
                override val thought = ""
                override val title = "切换虚拟屏"
                override val inZeta = true
                override val appName = "相册"
                override val userControlling = false
                override var screen by mutableStateOf<VirtualScreen?>(null)
                override val touches = MutableSharedFlow<TouchMark>()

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
        val density = app.resources.displayMetrics.density
        val screenW = app.resources.displayMetrics.widthPixels
        val edgeDx = screenW / 2f - (CapsuleLayout.dockedWidth(false) / 2f - 4f) * density
        try {
            idle()
            OverlayHost.onFocusForTest(focus)
            idle()
            animate()

            controls().onDragStart()
            idle(16)
            advanceUi(16)
            controls().onDrag(edgeDx, 160f * density)
            idle(16)
            advanceUi(16)
            val beforeY = params().y
            val beforeH = params().height

            Snapshot.withMutableSnapshot { focus.screen = fakeScreen }
            idle(60)
            advanceUi(60)
            val expectedPipWinH = (CapsuleLayout.dockedWindowHeight(true) * density).roundToInt()
            assertTrue(
                "拖拽中途出现虚拟屏后窗口高度应扩到至少 $expectedPipWinH：now=${params().height} before=$beforeH",
                params().height >= expectedPipWinH - 1,
            )
            assertTrue(
                "拖拽中途出现虚拟屏后竖向锚点应随 PiP 高度同步上移：beforeY=$beforeY nowY=${params().y}",
                params().y < beforeY,
            )

            controls().onDragEnd(0f)
            settleMotion()
            assertEquals(
                (CapsuleLayout.dockedWindowWidth(true) * density).roundToInt(),
                params().width,
            )
        } finally {
            OverlayHost.onFocusForTest(null)
            idle()
            animate()
            reader.close()
            worker.quitSafely()
        }
    }

    @Test
    fun imeTopChangeDuringDragUpdatesLowerBound() {
        callPhone()
        val density = app.resources.displayMetrics.density
        val screenH = app.resources.displayMetrics.heightPixels
        val imeLimit = screenH / 2
        try {
            controls().onDragStart()
            idle(16)
            advanceUi(16)
            controls().onDrag(0f, screenH.toFloat())
            idle(16)
            advanceUi(16)
            val bottomWithoutIme = params().y

            runtime.platform.updateMainImeTop(imeLimit)
            idle(16)
            controls().onDrag(0f, screenH.toFloat())
            idle(16)
            advanceUi(16)
            val topOffset = (CapsuleLayout.CARD_TOP_OFFSET_DP * density).roundToInt()
            assertTrue(
                "拖拽中键盘弹出应实时收紧下界：withoutIme=$bottomWithoutIme withIme=${params().y} ime=$imeLimit",
                params().y < bottomWithoutIme && params().y + topOffset < imeLimit,
            )

            controls().onDragEnd(0f)
            settleMotion()
            assertTrue(
                "松手落位应受实时键盘下界约束：y=${params().y} ime=$imeLimit",
                params().y + topOffset < imeLimit,
            )
        } finally {
            runtime.platform.updateMainImeTop(null)
            idle()
            controls().moveTo(CapsuleSpot.Home)
            settleMotion()
        }
    }

    @Test
    fun edgePeekYieldedClearsSystemGestureExclusion() {
        callPhone()
        controls().moveTo(CapsuleSpot.edgePeek(1f, 0.25f))
        settleMotion()
        val peekView = capsuleWindows().single()
        controls().reportEdgePeekRect(0, 0, 40, 120)
        idle(16)
        assertFalse("稳态 EdgePeek 应注册排除区", peekView.systemGestureExclusionRects.isEmpty())

        try {
            runtime.platform.setGestureYielded(true)
            idle(16)
            assertTrue("yielded=true 时应清空系统手势排除区", peekView.systemGestureExclusionRects.isEmpty())
            runtime.platform.setGestureYielded(false)
            idle(16)
            assertFalse("恢复显示后应重新挂回排除区", peekView.systemGestureExclusionRects.isEmpty())
        } finally {
            runtime.platform.setGestureYielded(false)
            idle()
            controls().moveTo(CapsuleSpot.Home)
            settleMotion()
        }
    }

    @Test
    fun pendingShrinkWithVirtualScreenKeepsSideMiniHeight() {
        val worker = HandlerThread("host-pending-shrink-screen").apply { start() }
        val reader = ImageReader.newInstance(320, 640, PixelFormat.RGBA_8888, 2)
        val fakeScreen = newFakeScreen(reader, worker)
        val screenFocus =
            object : OverlayFocus {
                override val phase = OverlayPhase.RUNNING
                override val step = "在后台操作相册"
                override val thought = ""
                override val title = "整理相册"
                override val inZeta = true
                override val appName = "相册"
                override val userControlling = false
                override val screen = fakeScreen
                override val touches = MutableSharedFlow<TouchMark>()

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
        val setDurationScale =
            ValueAnimator::class.java.getMethod("setDurationScale", Float::class.javaPrimitiveType)
        setDurationScale.invoke(null, 1f)
        val density = app.resources.displayMetrics.density
        try {
            idle()
            OverlayHost.onFocusForTest(screenFocus)
            idle()
            animate()

            controls().moveTo(CapsuleSpot.docked(1f, 0.3f))
            val minHeight = (CapsuleLayout.dockedWindowHeight(true) * density).roundToInt()
            val miniWidth = (CapsuleLayout.dockedWindowWidth(true) * density).roundToInt()
            assertTrue("settle 过渡期窗口仍应保持 Normal 宽度", params().width > miniWidth)
            assertTrue(
                "pendingShrink 过渡期有虚拟屏时窗口高度不应低于 $minHeight：now=${params().height}",
                params().height >= minHeight - 1,
            )
        } finally {
            setDurationScale.invoke(null, 0f)
            OverlayHost.onFocusForTest(null)
            idle()
            animate()
            reader.close()
            worker.quitSafely()
        }
    }

    @Test
    fun heldPhaseDisablesPeekElasticOvershootDuringDrag() {
        callPhone()
        val screenW = app.resources.displayMetrics.widthPixels
        controls().onDragStart()
        idle(16)
        advanceUi(16)
        controls().onDrag(screenW.toFloat(), 0f)
        idle(16)
        advanceUi(16)
        val runningEdgeX = params().x

        client.pause()
        idle(60)
        advanceUi(60)
        controls().onDrag(screenW.toFloat(), 0f)
        idle(16)
        advanceUi(16)
        val heldEdgeX = params().x
        assertTrue(
            "held 态拖过屏边应禁止弹性越界：runningX=$runningEdgeX heldX=$heldEdgeX",
            heldEdgeX < runningEdgeX,
        )

        controls().onDragEnd(0f)
        settleMotion()
        controls().moveTo(CapsuleSpot.Home)
        settleMotion()
    }

    @Test
    fun expandedEdgePeekRevealsAfterCollapsingWhenPaused() {
        callPhone()
        controls().moveTo(CapsuleSpot.edgePeek(1f, 0.25f))
        settleMotion()
        val peekWidth = params().width

        controls().toggle()
        settleMotion()
        client.pause()
        idle(60)
        advanceUi(60)
        assertTrue("展开期间保持宽窗口不提前探出", params().width > peekWidth)

        controls().collapse()
        settleMotion()
        assertTrue("展开态进入 PAUSED 后收起仍应自动探出为 SideMini", params().width > peekWidth)
        assertTrue(runtime.platform.overlayState.value.capsuleDocked)

        controls().moveTo(CapsuleSpot.Home)
        settleMotion()
    }

    @Test
    fun edgePeekFromExpandedWaitsForCollapseAnimationToShrinkWindow() {
        callPhone()
        controls().toggle()
        settleMotion()
        val expandedW = params().width
        val expandedH = params().height
        val density = app.resources.displayMetrics.density
        val screenW = app.resources.displayMetrics.widthPixels

        controls().edgePeek()
        idle(16)
        advanceUi(16)
        assertEquals("折叠动画中帧不应提前缩窗宽度", expandedW, params().width)
        assertEquals("折叠动画中帧不应提前缩窗高度", expandedH, params().height)

        settleMotion()
        val lp = params()
        val expectedW = (CapsuleLayout.edgePeekWindowWidth() * density).roundToInt()
        assertTrue("落定后应缩至 EdgePeek 宽度：${lp.width}", abs(lp.width - expectedW) <= 2)
        val winRight = (screenW - lp.width) / 2 + lp.width + lp.x
        assertTrue("落定后右侧应直贴物理屏边：winRight=$winRight screenW=$screenW", abs(winRight - screenW) <= 2)
        assertTrue(runtime.platform.overlayState.value.capsuleDocked)

        controls().moveTo(CapsuleSpot.Home)
        settleMotion()
    }

    @Test
    fun dragStartDuringCollapseAnimationIsIgnored() {
        callPhone()
        controls().toggle()
        settleMotion()
        val expandedX = params().x
        val expandedY = params().y
        val expandedW = params().width
        val density = app.resources.displayMetrics.density

        controls().collapse()
        idle(16)
        advanceUi(16)
        controls().onDragStart()
        controls().onDrag(240f * density, 120f * density)
        idle(16)
        advanceUi(16)
        assertEquals("折叠中起拖应被拦截，横向位置不变", expandedX, params().x)
        assertEquals("折叠中起拖应被拦截，纵向位置不变", expandedY, params().y)
        assertEquals("折叠中起拖应被拦截，窗口宽度不变", expandedW, params().width)

        controls().onDragEnd(0f)
        settleMotion()
        assertEquals("未起拖不应持久化位置", "", runtime.settings.capsuleSpot)
    }

    @Test
    fun newTaskAutoDemotesLingeringEdgePeekToSideMini() {
        callPhone()
        controls().moveTo(CapsuleSpot.edgePeek(1f, 0.25f))
        settleMotion()
        val peekW = params().width
        assertTrue(CapsuleSpot.decode(runtime.settings.capsuleSpot).isEdgePeek)

        stopClient()
        animate()
        idle(1_100)
        assertEquals(emptyList<View>(), capsuleWindows())

        // 新任务到来时，残留的 EdgePeek 自动降级为可见的 SideMini
        callPhone()
        settleMotion()
        assertTrue(
            "新任务启动应将残留 EdgePeek 自动降级为 SideMini：now=${params().width} peek=$peekW",
            params().width > peekW,
        )
        assertTrue(CapsuleSpot.decode(runtime.settings.capsuleSpot).isSideMini)

        controls().moveTo(CapsuleSpot.Home)
        settleMotion()
    }

    @Test
    fun sideExpandedRestoreHomeCollapsesAndReturnsToTopCenter() {
        callPhone()
        controls().moveTo(CapsuleSpot.docked(1f, 0.35f))
        settleMotion()
        assertTrue(params().x > 0)

        controls().toggle()
        settleMotion()
        assertFalse(runtime.platform.overlayState.value.capsuleDocked)

        controls().restoreHome()
        settleMotion()
        assertEquals("恢复顶部胶囊后应回到顶中 x=0", 0, params().x)
        assertFalse(runtime.platform.overlayState.value.capsuleDocked)
        assertEquals("", runtime.settings.capsuleSpot)
    }

    @Test
    fun edgePeekExclusionHeightIsClampedToAtMost200Dp() {
        callPhone()
        controls().moveTo(CapsuleSpot.edgePeek(1f, 0.25f))
        settleMotion()
        val density = app.resources.displayMetrics.density
        val maxPx = (CapsulePlacement.MAX_SIDE_EXCLUSION_DP * density).roundToInt()
        controls().reportEdgePeekRect(0, 100, 40, 100 + maxPx + 400)
        idle(16)
        val rects = capsuleWindows().single().systemGestureExclusionRects
        assertEquals(1, rects.size)
        assertTrue(
            "侧边手势排除区高度应被限制在 <=200dp(${maxPx}px)：actual=${rects.single().height()}",
            rects.single().height() <= maxPx,
        )

        controls().moveTo(CapsuleSpot.Home)
        settleMotion()
    }

    @Test
    fun imeAvoidanceUsesSpringWhenAnimatorsEnabled() {
        callPhone()
        controls().moveTo(CapsuleSpot(0.3f, 1f))
        settleMotion()
        val bottomY = params().y
        val setDurationScale =
            ValueAnimator::class.java.getMethod("setDurationScale", Float::class.javaPrimitiveType)
        setDurationScale.invoke(null, 1f)
        try {
            val targetImeTop = bottomY - 120
            runtime.platform.updateMainImeTop(targetImeTop)
            idle(16)
            assertTrue("键盘避让启动后应开始向目标平滑上移", params().y <= bottomY)
            repeat(12) { idle(20) }
            assertTrue(
                "140ms 弹簧落定后应让到键盘上方：y=${params().y} h=${params().height} ime=$targetImeTop",
                params().y + params().height <= targetImeTop,
            )
        } finally {
            setDurationScale.invoke(null, 0f)
            runtime.platform.updateMainImeTop(null)
            idle()
            controls().moveTo(CapsuleSpot.Home)
            settleMotion()
        }
    }

    @Test
    fun sideMiniRegistersSystemGestureExclusionAndClearsOnYieldOrHome() {
        callPhone()
        val view = capsuleWindows().single()
        assertTrue("顶中 Home 态不应设置侧边排除区", view.systemGestureExclusionRects.isEmpty())

        controls().moveTo(CapsuleSpot.docked(1f, 0.3f))
        settleMotion()
        val density = app.resources.displayMetrics.density
        val maxPx = (CapsulePlacement.MAX_SIDE_EXCLUSION_DP * density).roundToInt()
        val rects = view.systemGestureExclusionRects
        assertEquals("稳态 SideMini 应注册 1 个系统手势排除区", 1, rects.size)
        assertTrue("SideMini 排除区非空", !rects.single().isEmpty)
        assertTrue("SideMini 排除区高度不超过 200dp", rects.single().height() <= maxPx)

        try {
            runtime.platform.setGestureYielded(true)
            idle(16)
            assertTrue("SideMini yielded=true 时清空排除区", view.systemGestureExclusionRects.isEmpty())
            runtime.platform.setGestureYielded(false)
            idle(16)
            assertEquals("恢复后重新注册 SideMini 排除区", 1, view.systemGestureExclusionRects.size)
        } finally {
            runtime.platform.setGestureYielded(false)
            idle()
        }

        controls().moveTo(CapsuleSpot.Home)
        settleMotion()
        assertTrue("回到顶中 Home 后清空排除区", view.systemGestureExclusionRects.isEmpty())
    }

    @Test
    fun landscapeEdgePeekWindowXAvoidsDisplayCutout() {
        val screenW = 2656
        val width = 104
        val centerOffset = (screenW - width) / 2
        val leftX =
            OverlayHost.edgePeekWindowX(
                screenWidth = screenW,
                width = width,
                leftEdge = true,
                cutoutLeft = 120,
                cutoutRight = 0,
            )
        assertEquals("横屏左挖孔时左耳标左缘让出 cutoutLeft", 120, centerOffset + leftX)
        val rightX =
            OverlayHost.edgePeekWindowX(
                screenWidth = screenW,
                width = width,
                leftEdge = false,
                cutoutLeft = 0,
                cutoutRight = 120,
            )
        assertEquals(
            "横屏右挖孔时右耳标右缘让出 cutoutRight",
            screenW - 120,
            centerOffset + rightX + width,
        )
    }

    @Test
    fun foregroundAutoRetreatsHomeCapsuleToSideMiniWithoutPersistingAndRestoresOnBackground() {
        callPhone()
        assertEquals("后台初始在顶中 Home", 0, params().x)
        assertFalse(runtime.platform.overlayState.value.capsuleDocked)

        OverlayHost.onForegroundChangedForTest(true)
        settleMotion()
        assertTrue(
            "切入 Zeta 前台后顶中胶囊立即退避至右侧 SideMini",
            params().x > 0 && runtime.platform.overlayState.value.capsuleDocked,
        )
        assertEquals("前台自动退避不得覆盖用户持久化位置", "", runtime.settings.capsuleSpot)

        OverlayHost.onForegroundChangedForTest(false)
        settleMotion()
        assertEquals("离开 Zeta 前台且未手动拖曳时平滑回位 Home", 0, params().x)
        assertFalse(runtime.platform.overlayState.value.capsuleDocked)
    }

    @Test
    fun foregroundRetreatRestoresHomeAcrossMidExitFocusAndExpandedBackgroundSwitch() {
        // 路径 A：前台退避后退场动画未完成前离开前台并收到新焦点，必须恢复 Home 而非永久卡在 SideMini
        callPhone()
        OverlayHost.onForegroundChangedForTest(true)
        settleMotion()
        assertTrue(
            "切入前台退避至 SideMini",
            params().x > 0 && runtime.platform.overlayState.value.capsuleDocked,
        )

        stopClient()
        idle(40) // 退场动画进行中（未满 160ms）
        OverlayHost.onForegroundChangedForTest(false)
        idle(20)
        callPhone()
        settleMotion()
        assertEquals("退场中离开前台后新焦点到来应恢复顶中 Home", 0, params().x)
        assertFalse(runtime.platform.overlayState.value.capsuleDocked)

        // 路径 B：前台退避后展开大面板，展开期离开前台，随后收起应自动非持久化回位 Home
        OverlayHost.onForegroundChangedForTest(true)
        settleMotion()
        assertTrue(params().x > 0 && runtime.platform.overlayState.value.capsuleDocked)
        controls().toggle()
        settleMotion()
        assertFalse("展开后 capsuleDocked = false", runtime.platform.overlayState.value.capsuleDocked)

        OverlayHost.onForegroundChangedForTest(false)
        idle(40)
        controls().collapse()
        settleMotion()
        assertEquals("展开期切离前台后收起应自动回位 Home", 0, params().x)
        assertFalse(runtime.platform.overlayState.value.capsuleDocked)
        assertEquals("非持久化自动回位不得覆写用户位置设置", "", runtime.settings.capsuleSpot)
    }

    @Test
    fun actionRowHandoffCollapsesExpandedPanelAndInvokesFocusHandoff() {
        var handoffCount = 0
        val worker = HandlerThread("host-handoff-collapse").apply { start() }
        val reader = ImageReader.newInstance(320, 640, PixelFormat.RGBA_8888, 2)
        val screen = newFakeScreen(reader, worker)
        val focus =
            object : OverlayFocus {
                override val phase = OverlayPhase.RUNNING
                override val step = "在后台操作相册"
                override val thought = ""
                override val title = "整理相册"
                override val inZeta = true
                override val appName = "相册"
                override val userControlling = false
                override val screen = screen
                override val touches = MutableSharedFlow<TouchMark>()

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

                override fun handoffToMain() {
                    handoffCount++
                }

                override fun openInZeta() = Unit
            }
        try {
            idle()
            OverlayHost.onFocusForTest(focus)
            idle()
            animate()
            val collapsedHeight = params().height

            controls().toggle()
            settleMotion()
            assertTrue("展开后面板高度应显著大于折叠态", params().height > collapsedHeight + 80)

            controls().handoffToMain()
            settleMotion()
            assertEquals("controls.handoffToMain 应触发 focus.handoffToMain()", 1, handoffCount)
            assertTrue(
                "交回主屏后大面板必须收起回到折叠高度：${params().height} vs $collapsedHeight",
                params().height <= collapsedHeight + 4,
            )
        } finally {
            OverlayHost.onFocusForTest(null)
            idle()
            animate()
            reader.close()
            worker.quitSafely()
        }
    }

    @Test
    fun bottomDragTargetsPauseAndProtectHeldTasksAndCleanUpWindow() {
        fun dragTargetWindows(): List<View> =
            WindowInspector.getGlobalWindowViews().filter {
                (it.layoutParams as? WindowManager.LayoutParams)?.title ==
                    DismissTargetOverlay.WINDOW_TITLE
            }

        callPhone()
        assertTrue("非拖曳态不应常驻底部目标窗口", dragTargetWindows().isEmpty())

        controls().onDragStart()
        idle(16)
        advanceUi(16)
        val targetViews = dragTargetWindows()
        assertEquals("起拖折叠态胶囊时应弹出底部双环目标窗", 1, targetViews.size)
        val targetParams = targetViews.single().layoutParams as WindowManager.LayoutParams
        assertTrue(
            "目标窗不得抢焦点",
            (targetParams.flags and WindowManager.LayoutParams.FLAG_NOT_FOCUSABLE) != 0,
        )
        assertTrue(
            "目标窗不得吞触摸",
            (targetParams.flags and WindowManager.LayoutParams.FLAG_NOT_TOUCHABLE) != 0,
        )

        val density = app.resources.displayMetrics.density
        val screenW = app.resources.displayMetrics.widthPixels
        val screenH = app.resources.displayMetrics.heightPixels
        val geom = DragTargetZones.geometry(screenW, screenH, safeBottomPx = 0, density = density)
        val startLp = params()
        val startCenterX = (screenW - startLp.width) / 2 + startLp.x + startLp.width / 2f
        val startCenterY = startLp.y + CapsuleLayout.CARD_TOP_OFFSET_DP * density + 18f * density

        // 拖入左环（暂停）并松手：应触发 pause()、销毁目标窗，并落在可见 SideMini
        controls().onDrag(geom.pauseCenterX - startCenterX, geom.pauseCenterY - startCenterY)
        idle(16)
        advanceUi(16)
        controls().onDragEnd(0f, 0f)
        settleMotion()
        assertTrue("松手后底部目标窗立即销毁", dragTargetWindows().isEmpty())
        assertEquals("拖入左环应暂停任务", OverlayPhase.PAUSED, client.phase)
        assertTrue(
            "暂停后应落位可见 SideMini（非 EdgePeek）",
            runtime.platform.overlayState.value.capsuleDocked,
        )
        val sideMiniWidth = params().width

        // 暂停态再拖入右环（收起）：受保护降级为可见 SideMini，绝不藏成窄耳标
        controls().onDragStart()
        idle(16)
        advanceUi(16)
        assertEquals(1, dragTargetWindows().size)
        val pausedLp = params()
        val pausedCenterX = (screenW - pausedLp.width) / 2 + pausedLp.x + pausedLp.width / 2f
        val pausedCenterY = pausedLp.y + CapsuleLayout.CARD_TOP_OFFSET_DP * density + 22f * density
        controls().onDrag(geom.hideCenterX - pausedCenterX, geom.hideCenterY - pausedCenterY)
        idle(16)
        advanceUi(16)
        controls().onDragEnd(0f, 0f)
        settleMotion()
        assertTrue("二次松手后底部目标窗立即销毁", dragTargetWindows().isEmpty())
        assertEquals("暂停态拖入右环受保护保持 SideMini 宽度", sideMiniWidth, params().width)

        controls().moveTo(CapsuleSpot.Home)
        settleMotion()
    }

    @Test
    fun nonGuiBridgeCallDoesNotSpawnCapsuleOrOverwriteActiveGuiFocus() {
        runtime.platform.phoneHost.onLocalBridgeCall(
            CLIENT,
            started = true,
            callKind = PhoneCallKind.NON_GUI,
        )
        runtime.platform.phoneHost.onLocalBridgeCall(
            CLIENT,
            started = false,
            callKind = PhoneCallKind.NON_GUI,
        )
        idle()
        animate()
        assertFalse("非 GUI 调用绝不点亮 BridgeFocus", client.shown)
        assertEquals("非 GUI 调用绝不刷新 usedAt", 0L, client.usedAt)
        assertNull("非 GUI 调用绝不抢占 overlayFocus", runtime.platform.alerts.overlayFocus)
        assertTrue("非 GUI 调用绝不弹出胶囊窗口", capsuleWindows().isEmpty())

        // 发起真正的 GUI 工具调用后再穿插非 GUI 调用，usedAt 与焦点均保持不变
        callPhone()
        val guiUsedAt = client.usedAt
        assertTrue(guiUsedAt > 0L)
        runtime.platform.phoneHost.onLocalBridgeCall(
            CLIENT,
            started = true,
            callKind = PhoneCallKind.NON_GUI,
        )
        runtime.platform.phoneHost.onLocalBridgeCall(
            CLIENT,
            started = false,
            callKind = PhoneCallKind.NON_GUI,
        )
        idle()
        assertEquals("非 GUI 调用绝不覆盖活跃 GUI 的 usedAt", guiUsedAt, client.usedAt)
        assertSame(client, runtime.platform.alerts.overlayFocus)
    }

    @Test
    fun foregroundRetreatRestoreToHomeWithVirtualScreenDoesNotPingPongBackToSideMini() {
        val worker = HandlerThread("host-retreat-no-pingpong").apply { start() }
        val reader = ImageReader.newInstance(320, 640, PixelFormat.RGBA_8888, 2)
        val screen = newFakeScreen(reader, worker)
        val focus =
            object : OverlayFocus {
                override val phase = OverlayPhase.RUNNING
                override val step = "在后台操作设置"
                override val thought = ""
                override val title = "打开设置"
                override val inZeta = true
                override val appName = "设置"
                override val userControlling = false
                override val screen = screen
                override val touches = MutableSharedFlow<TouchMark>()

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
        try {
            idle()
            OverlayHost.onForegroundChangedForTest(true)
            OverlayHost.onFocusForTest(focus)
            idle()
            settleMotion()
            assertTrue(
                "Zeta 前台带后台虚拟屏时应自动退避至右侧 SideMini",
                params().x > 0 && runtime.platform.overlayState.value.capsuleDocked,
            )
            val sideMiniHeight = params().height

            OverlayHost.onForegroundChangedForTest(false)
            settleMotion()
            assertEquals("离开 Zeta 前台后应回到顶中 Home", 0, params().x)
            assertFalse(runtime.platform.overlayState.value.capsuleDocked)
            assertTrue(
                "从带虚拟屏 SideMini 回位 Home 后窗口高度必须收回折叠胶囊高度：${params().height} vs $sideMiniHeight",
                params().height < sideMiniHeight,
            )

            // 超过 1.6s autoDock 延迟后，必须稳态留在 Home，不得乒乓拉回 SideMini
            idle(CapsuleLayout.AUTO_DOCK_DELAY_MS + 500L)
            settleMotion()
            assertEquals("离开前台回位 Home 后不得被 1.6s autoDock 乒乓拉回 SideMini", 0, params().x)
            assertFalse(runtime.platform.overlayState.value.capsuleDocked)

            // 再次切回 Zeta 前台时，仍应正常退避至 SideMini
            OverlayHost.onForegroundChangedForTest(true)
            settleMotion()
            assertTrue(
                "再次切回 Zeta 前台应继续退避至右侧 SideMini",
                params().x > 0 && runtime.platform.overlayState.value.capsuleDocked,
            )
        } finally {
            OverlayHost.onForegroundChangedForTest(false)
            OverlayHost.onFocusForTest(null)
            idle()
            animate()
            reader.close()
            worker.quitSafely()
        }
    }

    @Test
    fun focusSwitchAndNullResetInputModeAndWindowFocusableFlag() {
        callPhone()
        controls().toggle()
        settleMotion()
        controls().setInputMode(true)
        idle()
        assertEquals(
            "进入补充输入后悬浮窗应清除 FLAG_NOT_FOCUSABLE",
            0,
            params().flags and WindowManager.LayoutParams.FLAG_NOT_FOCUSABLE,
        )

        val otherFocus =
            object : OverlayFocus {
                override val phase = OverlayPhase.RUNNING
                override val step = "第二个任务"
                override val thought = ""
                override val title = "任务 B"
                override val inZeta = true
                override val appName: String? = null
                override val userControlling = false
                override val screen = null
                override val touches = MutableSharedFlow<TouchMark>()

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
        try {
            OverlayHost.onFocusForTest(otherFocus)
            idle()
            assertTrue(
                "切换焦点后必须重置 inputMode 并恢复 FLAG_NOT_FOCUSABLE",
                params().flags and WindowManager.LayoutParams.FLAG_NOT_FOCUSABLE != 0,
            )

            controls().toggle()
            settleMotion()
            controls().setInputMode(true)
            idle()
            OverlayHost.onFocusForTest(null)
            idle()
            assertTrue(
                "焦点置空进入退场后也必须重置 inputMode 并恢复 FLAG_NOT_FOCUSABLE",
                params().flags and WindowManager.LayoutParams.FLAG_NOT_FOCUSABLE != 0,
            )
        } finally {
            OverlayHost.onFocusForTest(null)
            idle()
            animate()
        }
    }

    @Test
    fun sameFrameExpandAndCollapseDoesNotDeadlockWindowExpanded() {
        callPhone()
        val collapsedW = params().width
        val collapsedH = params().height
        val collapsedY = params().y
        val density = app.resources.displayMetrics.density

        // 同帧展开后立刻收起：即使 expansion 动画尚未起步，windowExpanded 也必须收敛回 false
        controls().toggle()
        controls().collapse()
        idle(16)
        advanceUi(16)
        idle(16)
        advanceUi(16)

        assertEquals("同帧开关后窗口宽度必须收回折叠态", collapsedW, params().width)
        assertTrue(
            "同帧开关后窗口高度必须收回折叠态：now=${params().height} collapsed=$collapsedH",
            params().height <= collapsedH + 4,
        )
        assertEquals(
            "同帧开关后必须清除 FLAG_WATCH_OUTSIDE_TOUCH",
            0,
            params().flags and WindowManager.LayoutParams.FLAG_WATCH_OUTSIDE_TOUCH,
        )

        // 验证未锁死：随后的起拖与移动必须正常响应
        controls().onDragStart()
        idle(16)
        advanceUi(16)
        controls().onDrag(120f * density, 140f * density)
        idle(16)
        advanceUi(16)
        assertTrue(
            "同帧开关收起后起拖不得被 windowExpanded 锁死：x=${params().x} y=${params().y}",
            params().x != 0 || params().y != collapsedY,
        )
        controls().onDragCancel()
        settleMotion()
    }

    @Test
    fun onDragCancelFromSideMiniWaitsMorphShrinkOnlyWhenMidMorphWithAnimatorsEnabled() {
        callPhone()
        controls().moveTo(CapsuleSpot.docked(1f, 0.3f))
        settleMotion()
        val miniWidth = params().width
        val screenW = app.resources.displayMetrics.widthPixels
        val setDurationScale =
            ValueAnimator::class.java.getMethod("setDurationScale", Float::class.javaPrimitiveType)

        fun dragTowardHomeFromSideMini() {
            controls().onDragStart()
            idle(16)
            advanceUi(16)
            val lp = params()
            val startCenterX = (screenW - lp.width) / 2 + lp.x + lp.width / 2f
            controls().onDrag(screenW / 2f - startCenterX, -lp.y.toFloat())
            idle(16)
            advanceUi(16)
            assertTrue("拖向顶中期间窗口应维持宽窗", params().width > miniWidth)
        }

        try {
            setDurationScale.invoke(null, 1f)

            // 1. SideMini + 开启动画 + 拖离中段（dragMorph 远离 1f）：onDragCancel 挂 pendingShrink 等流变落定
            dragTowardHomeFromSideMini()
            controls().onDragCancel()
            assertTrue(
                "中段取消拖拽应等待流变动画而非立即裁切缩窗：now=${params().width} mini=$miniWidth",
                params().width > miniWidth,
            )
            // 仅推进 Compose 时钟（不推进主 Looper 延时任务），确保由 onMorphSettled() 而非 shrinkFallback 缩窗
            advanceUi(16)
            assertTrue(
                "流变动画进行中不应提前缩窗：now=${params().width} mini=$miniWidth",
                params().width > miniWidth,
            )
            advanceUi(400)
            assertEquals("流变落定（onMorphSettled）后应缩回 SideMini 紧凑窗", miniWidth, params().width)
            idle(450)
            assertEquals(
                "onMorphSettled 已撤掉 shrinkFallback，兜底超时后仍保持 SideMini",
                miniWidth,
                params().width,
            )

            // 2. 流变未回报时，shrinkFallback 在 400ms 后兜底缩回 SideMini
            dragTowardHomeFromSideMini()
            controls().onDragCancel()
            idle(340)
            assertTrue("未满 shrinkFallback 超时前仍维持宽窗等待流变", params().width > miniWidth)
            idle(80)
            assertEquals("超过 shrinkFallback 后应兜底缩回 SideMini", miniWidth, params().width)
            settleMotion()

            // 3. SideMini 起拖未离位（dragMorph == 1f，abs(dragMorph - 1f) <= 0.01f）：立即缩窗
            controls().onDragStart()
            idle(16)
            advanceUi(16)
            assertTrue(params().width > miniWidth)
            controls().onDragCancel()
            assertEquals("dragMorph 仍在 1f 时 onDragCancel 应立即缩回 SideMini", miniWidth, params().width)

            // 4. 同样拖离中段但遇 onScreenChanged：维持立即缩窗
            dragTowardHomeFromSideMini()
            controls().onScreenChanged()
            assertEquals("onScreenChanged 应维持立即缩回 SideMini", miniWidth, params().width)

            // 5. 关闭系统动画（platformMotionScale() == 0f）下中段 onDragCancel：立即缩窗
            setDurationScale.invoke(null, 0f)
            dragTowardHomeFromSideMini()
            controls().onDragCancel()
            assertEquals("动画关闭时 onDragCancel 应立即缩回 SideMini", miniWidth, params().width)
        } finally {
            setDurationScale.invoke(null, 0f)
            controls().moveTo(CapsuleSpot.Home)
            settleMotion()
        }
    }

    @Test
    fun setInputModeTrueIsRejectedWhenNotExpandedOrNotShownAndKeepsNotFocusable() {
        callPhone()
        val density = app.resources.displayMetrics.density
        assertTrue(
            "折叠态初始应置 FLAG_NOT_FOCUSABLE",
            params().flags and WindowManager.LayoutParams.FLAG_NOT_FOCUSABLE != 0,
        )

        // 1. 稳态折叠（!expanded）：setInputMode(true) 必须被拦截且不阻断后续拖曳
        controls().setInputMode(true)
        idle()
        assertTrue(
            "未展开时 setInputMode(true) 必须被拦截并维持 FLAG_NOT_FOCUSABLE",
            params().flags and WindowManager.LayoutParams.FLAG_NOT_FOCUSABLE != 0,
        )
        val startY = params().y
        controls().onDragStart()
        idle(16)
        advanceUi(16)
        controls().onDrag(100f * density, 120f * density)
        idle(16)
        advanceUi(16)
        assertTrue(
            "拦截 setInputMode(true) 后折叠态起拖不得被 inputMode 锁死",
            params().x != 0 || params().y != startY,
        )
        controls().onDragCancel()
        settleMotion()

        // 2. 折叠动画进行中（windowExpanded=true, expanded=false）：setInputMode(true) 同样被拦截
        controls().toggle()
        settleMotion()
        controls().collapse()
        idle(16)
        advanceUi(16)
        controls().setInputMode(true)
        idle()
        assertTrue(
            "折叠动画期 !expanded 调用 setInputMode(true) 必须被拦截并维持 FLAG_NOT_FOCUSABLE",
            params().flags and WindowManager.LayoutParams.FLAG_NOT_FOCUSABLE != 0,
        )
        settleMotion()
        assertTrue(
            "折叠动画落定后仍维持 FLAG_NOT_FOCUSABLE",
            params().flags and WindowManager.LayoutParams.FLAG_NOT_FOCUSABLE != 0,
        )

        // 3. 正常展开态仍可正常开关 inputMode
        controls().toggle()
        settleMotion()
        controls().setInputMode(true)
        idle()
        assertEquals(
            "正常展开态应允许进入补充输入并清除 FLAG_NOT_FOCUSABLE",
            0,
            params().flags and WindowManager.LayoutParams.FLAG_NOT_FOCUSABLE,
        )
        controls().setInputMode(false)
        idle()
        assertTrue(
            "退出补充输入后应恢复 FLAG_NOT_FOCUSABLE",
            params().flags and WindowManager.LayoutParams.FLAG_NOT_FOCUSABLE != 0,
        )

        // 4. 退场期（!shown）窗口尚未卸载时调用 setInputMode(true) 同样被拦截
        stopClient()
        idle(16)
        assertEquals(1, capsuleWindows().size)
        controls().setInputMode(true)
        idle()
        assertTrue(
            "退场期 !shown 调用 setInputMode(true) 必须被拦截并维持 FLAG_NOT_FOCUSABLE",
            params().flags and WindowManager.LayoutParams.FLAG_NOT_FOCUSABLE != 0,
        )
        animate()
        assertEquals(emptyList<View>(), capsuleWindows())
    }

    private fun controls() = OverlayHost.controls

    private companion object {
        const val CLIENT = "workstation"
        const val FALLBACK = "退场动画没有回报"
        const val REMOVE_FAILED = "移除悬浮窗口"
    }
}
