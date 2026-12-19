package com.dzshzx.zeta.ui.overlay

import android.graphics.Bitmap
import android.graphics.Canvas
import android.graphics.Color
import android.graphics.Path
import android.os.Handler
import android.os.Looper
import android.os.SystemClock
import android.view.View
import android.view.WindowManager
import android.view.accessibility.AccessibilityEvent
import android.view.inspector.WindowInspector
import androidx.compose.ui.graphics.toArgb
import com.dzshzx.zeta.phone.GestureKind
import com.dzshzx.zeta.phone.GestureMotionSpec
import com.dzshzx.zeta.phone.ZetaAccessibilityService
import com.dzshzx.zeta.ui.ComposeUiTest
import com.dzshzx.zeta.ui.Fixtures
import java.time.Duration
import org.junit.After
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNotEquals
import org.junit.Assert.assertSame
import org.junit.Assert.assertTrue
import org.junit.Test
import org.robolectric.Robolectric
import org.robolectric.Shadows.shadowOf
import org.robolectric.annotation.GraphicsMode
import top.yukonga.miuix.kmp.theme.darkColorScheme
import top.yukonga.miuix.kmp.theme.lightColorScheme

@GraphicsMode(GraphicsMode.Mode.NATIVE)
class GestureIndicatorTest : ComposeUiTest(motionScale = 1f) {
    @After fun tearDown() = GestureIndicator.release()

    private fun indicatorWindows(): List<View> =
        WindowInspector.getGlobalWindowViews().filter {
            (it.layoutParams as? WindowManager.LayoutParams)?.title == GestureIndicator.WINDOW_TITLE
        }

    private fun drainPosted() {
        val looper = shadowOf(Looper.getMainLooper())
        val handler = Handler(Looper.getMainLooper())
        var drained = false
        handler.post { drained = true }
        while (!drained) looper.runOneTask()
    }

    @Test
    fun accentFollowsThemeDarkAndLightMode() {
        Fixtures.readyRuntime(app)
        val lightConfig =
            android.content.res.Configuration(app.resources.configuration).apply {
                uiMode =
                    (uiMode and android.content.res.Configuration.UI_MODE_NIGHT_MASK.inv()) or
                        android.content.res.Configuration.UI_MODE_NIGHT_NO
            }
        val darkConfig =
            android.content.res.Configuration(app.resources.configuration).apply {
                uiMode =
                    (uiMode and android.content.res.Configuration.UI_MODE_NIGHT_MASK.inv()) or
                        android.content.res.Configuration.UI_MODE_NIGHT_YES
            }
        val lightCtx = app.createConfigurationContext(lightConfig)
        val darkCtx = app.createConfigurationContext(darkConfig)
        assertEquals(
            lightColorScheme().primary.toArgb(),
            GestureIndicator.resolveAccentColor(lightCtx),
        )
        assertEquals(
            darkColorScheme().primary.toArgb(),
            GestureIndicator.resolveAccentColor(darkCtx),
        )
        assertNotEquals(lightColorScheme().primary, darkColorScheme().primary)
    }

    @Test
    fun pressAndSwipeDrawMultiLayerContrastOnSingleZeroGcCanvas() {
        val accent = lightColorScheme().primary.toArgb()
        val view = GestureCanvasView(app).apply { accentColor = accent }
        view.measure(
            View.MeasureSpec.makeMeasureSpec(320, View.MeasureSpec.EXACTLY),
            View.MeasureSpec.makeMeasureSpec(260, View.MeasureSpec.EXACTLY),
        )
        view.layout(0, 0, 320, 260)

        // 1. 长按在保持期绘制多层次对比环与白色高光内核
        val pressPath = Path().apply { moveTo(102f, 102f) }
        view.enqueue(
            GestureKind.LONG_PRESS,
            pressPath,
            durationMs = 700L,
            startedAtUptimeMs = 1_000L,
        )
        view.overrideNowUptimeMs = 1_300L
        val pressBmp = Bitmap.createBitmap(320, 260, Bitmap.Config.ARGB_8888)
        view.draw(Canvas(pressBmp))
        val centerPixel = pressBmp.getPixel(102, 102)
        assertTrue("中心白色高光核应清晰不透明", Color.alpha(centerPixel) > 200)
        assertTrue(
            "中心像素亮度应明显高于纯强调色",
            Color.red(centerPixel) > Color.red(accent),
        )
        pressBmp.recycle()

        // 2. 滑动（75% 进度）在彗头绘制白色高光内核与彗尾
        view.clearAll()
        val swipePath =
            Path().apply {
                moveTo(30f, 30f)
                lineTo(240f, 180f)
            }
        view.enqueue(GestureKind.SWIPE, swipePath, durationMs = 400L, startedAtUptimeMs = 2_000L)
        view.overrideNowUptimeMs = 2_300L
        val swipeBmp = Bitmap.createBitmap(320, 260, Bitmap.Config.ARGB_8888)
        view.draw(Canvas(swipeBmp))
        val headX = (30f + (240f - 30f) * 0.75f).toInt()
        val headY = (30f + (180f - 30f) * 0.75f).toInt()
        val headPixel = swipeBmp.getPixel(headX, headY)
        assertTrue("彗头白色内核应不透明", Color.alpha(headPixel) > 220)
        assertTrue(
            "彗头内核应带白色高光",
            Color.red(headPixel) > 220 &&
                Color.green(headPixel) > 220 &&
                Color.blue(headPixel) > 220,
        )
        swipeBmp.recycle()
    }

    @Test
    fun concurrentGesturesShareSingleWindowUpToCap() {
        Fixtures.readyRuntime(app)
        val service = Robolectric.buildService(ZetaAccessibilityService::class.java).get()
        val tap1 =
            Path().apply {
                moveTo(100f, 100f)
                lineTo(220f, 200f)
            }
        val tap2 =
            Path().apply {
                moveTo(260f, 180f)
                lineTo(380f, 260f)
            }
        val tap3 =
            Path().apply {
                moveTo(420f, 260f)
                lineTo(520f, 360f)
            }

        GestureIndicator.show(service, displayId = 0, tap1, durationMs = 2_000L)
        GestureIndicator.show(service, displayId = 0, tap2, durationMs = 2_000L)
        drainPosted()
        assertEquals("并发手势不应粗暴掐断前一手势", 2, GestureIndicator.activeCount)
        assertEquals("应复用单个透明画布窗口", 1, indicatorWindows().size)
        assertEquals(View.VISIBLE, GestureIndicator.windowVisibility)

        // 超过上限时仅淘汰最早的一条，窗口仍维持 1 个
        GestureIndicator.show(service, displayId = 0, tap3, durationMs = 2_000L)
        GestureIndicator.show(service, displayId = 0, tap1, durationMs = 2_000L)
        GestureIndicator.show(service, displayId = 0, tap2, durationMs = 2_000L)
        drainPosted()
        assertEquals(GestureIndicator.MAX_CONCURRENT, GestureIndicator.activeCount)
        assertEquals(1, indicatorWindows().size)

        GestureIndicator.dismiss()
        drainPosted()
        assertEquals(0, GestureIndicator.activeCount)
        assertTrue(indicatorWindows().isEmpty())
    }

    @Test
    fun finishesToGoneImmediatelyReusesWithinIdleWindowAndDetachesAfter2500ms() {
        Fixtures.readyRuntime(app)
        val service = Robolectric.buildService(ZetaAccessibilityService::class.java).get()
        val looper = shadowOf(Looper.getMainLooper())
        val tap = Path().apply { moveTo(150f, 250f) }

        GestureIndicator.show(service, displayId = 0, tap, durationMs = 60L)
        drainPosted()
        assertEquals(1, indicatorWindows().size)
        val firstView = indicatorWindows().single()
        assertEquals(View.VISIBLE, firstView.visibility)
        assertEquals(1, GestureIndicator.activeCount)

        // 推进超过 TAP 总时长（480ms），但远小于 2.5s 空闲拆窗期
        looper.idleFor(Duration.ofMillis(600L))
        assertEquals("动画结束应归零", 0, GestureIndicator.activeCount)
        assertFalse("动画结束应立刻标记非 showing", GestureIndicator.showing)
        assertEquals("播完瞬间必须置 View.GONE 释放 Surface 与 120Hz ARR", View.GONE, firstView.visibility)
        assertTrue("2.5s 热复用期内窗口仍保持挂载", GestureIndicator.windowAttached)
        assertEquals(1, indicatorWindows().size)

        // 1s 后再次触发（处于 2.5s 热复用期内）：复用同一个 View，无需新建窗口
        looper.idleFor(Duration.ofMillis(1_000L))
        val scrollPath =
            Path().apply {
                moveTo(300f, 900f)
                lineTo(300f, 300f)
            }
        GestureIndicator.show(
            service,
            displayId = 0,
            scrollPath,
            durationMs = 320L,
            isScrollAction = true,
        )
        drainPosted()
        assertEquals(1, indicatorWindows().size)
        assertSame("热复用期内必须复用同一个 View 实例", firstView, indicatorWindows().single())
        assertEquals(View.VISIBLE, firstView.visibility)
        assertEquals(1, GestureIndicator.activeCount)

        // 等第二次动画播完（480ms）并进入 GONE
        looper.idleFor(Duration.ofMillis(600L))
        assertEquals(0, GestureIndicator.activeCount)
        assertEquals(View.GONE, firstView.visibility)
        assertTrue(GestureIndicator.windowAttached)

        // 再过 2.5s 空闲阈值：自动 removeViewImmediate 拆窗
        looper.idleFor(Duration.ofMillis(GestureIndicator.IDLE_DETACH_MS + 100L))
        assertFalse("空闲满 2.5s 后必须自动拆窗", GestureIndicator.windowAttached)
        assertTrue(indicatorWindows().isEmpty())
    }

    @Test
    fun staleShowIsDroppedAfterDismissReleaseAndHideForCapture() {
        Fixtures.readyRuntime(app)
        val service = Robolectric.buildService(ZetaAccessibilityService::class.java).get()
        val tap = Path().apply { moveTo(120f, 180f) }

        // 1. show() 未 drain 时 dismiss()
        GestureIndicator.show(service, displayId = 0, tap, durationMs = 1_500L)
        assertTrue(GestureIndicator.showing)
        GestureIndicator.dismiss()
        assertFalse(GestureIndicator.showing)
        drainPosted()
        assertEquals(0, GestureIndicator.activeCount)
        assertTrue(indicatorWindows().isEmpty())
        assertFalse(GestureIndicator.showing)

        // 2. show() 未 drain 时 release()
        GestureIndicator.show(service, displayId = 0, tap, durationMs = 1_500L)
        GestureIndicator.release()
        assertFalse(GestureIndicator.showing)
        drainPosted()
        assertEquals(0, GestureIndicator.activeCount)
        assertTrue(indicatorWindows().isEmpty())
        assertFalse(GestureIndicator.showing)

        // 3. show() 未 drain 时 hideForCapture(true)，且隐藏期间新 show() 不挂窗，成对解除后恢复
        GestureIndicator.show(service, displayId = 0, tap, durationMs = 1_500L)
        GestureIndicator.hideForCapture(true)
        GestureIndicator.hideForCapture(true)
        assertFalse(GestureIndicator.showing)
        GestureIndicator.show(service, displayId = 0, tap, durationMs = 1_500L)
        drainPosted()
        assertEquals(0, GestureIndicator.activeCount)
        assertTrue(indicatorWindows().isEmpty())
        assertFalse(GestureIndicator.showing)

        // 仅解除一层仍处于隐藏态
        GestureIndicator.hideForCapture(false)
        GestureIndicator.show(service, displayId = 0, tap, durationMs = 1_500L)
        drainPosted()
        assertEquals(0, GestureIndicator.activeCount)
        assertTrue(indicatorWindows().isEmpty())

        // 完全解除后恢复正常挂窗
        GestureIndicator.hideForCapture(false)
        GestureIndicator.show(service, displayId = 0, tap, durationMs = 2_000L)
        assertTrue(GestureIndicator.showing)
        drainPosted()
        assertEquals(1, GestureIndicator.activeCount)
        assertEquals(1, indicatorWindows().size)

        // 4. 旧 show() 被 dismiss() 丢弃后，紧接着的新 show() 正常挂窗
        GestureIndicator.show(service, displayId = 0, tap, durationMs = 2_000L)
        GestureIndicator.dismiss()
        GestureIndicator.show(service, displayId = 0, tap, durationMs = 2_000L)
        drainPosted()
        assertEquals(1, GestureIndicator.activeCount)
        assertEquals(1, indicatorWindows().size)
        assertTrue(GestureIndicator.showing)
    }

    @Test
    fun staleCaptureHideReleaseAfterServiceReleaseDoesNotDecrementNewHide() {
        Fixtures.readyRuntime(app)
        val service = Robolectric.buildService(ZetaAccessibilityService::class.java).get()
        val tap = Path().apply { moveTo(120f, 180f) }

        val staleRelease = GestureIndicator.acquireCaptureHide()
        GestureIndicator.release()

        val activeRelease = GestureIndicator.acquireCaptureHide()
        // release() 之后调用旧释放句柄不得误减新一次 acquireCaptureHide() 的抑制计数
        staleRelease()
        GestureIndicator.show(service, displayId = 0, tap, durationMs = 1_500L)
        drainPosted()
        assertEquals(0, GestureIndicator.activeCount)
        assertTrue(indicatorWindows().isEmpty())
        assertFalse(GestureIndicator.showing)

        // 重复释放应保持幂等，不越界递减
        activeRelease()
        activeRelease()
        GestureIndicator.show(service, displayId = 0, tap, durationMs = 2_000L)
        assertTrue(GestureIndicator.showing)
        drainPosted()
        assertEquals(1, GestureIndicator.activeCount)
        assertEquals(1, indicatorWindows().size)
    }

    @Test
    fun uptimeStartTimestampPreventsDelayedStartLag() {
        val accent = lightColorScheme().primary.toArgb()
        val view = GestureCanvasView(app).apply { accentColor = accent }
        val start = SystemClock.uptimeMillis()
        val path =
            Path().apply {
                moveTo(0f, 0f)
                lineTo(100f, 0f)
            }
        view.enqueue(GestureKind.SWIPE, path, durationMs = 400L, startedAtUptimeMs = start)
        assertEquals(1, view.activeCount)
        // 即使首帧晚到 200ms，也按真实派发 uptimeMillis 采样，不从 0 滞后重播
        view.overrideNowUptimeMs = start + 200L
        val frame = GestureMotionSpec.sampleSwipe(200L, 400L, false)
        assertEquals(0.5f, frame.progress, 0.001f)
    }

    @Test
    fun sensitivePermissionWindowImmediatelyDetachesHotCachedOverlay() {
        Fixtures.readyRuntime(app)
        val service = Robolectric.buildService(ZetaAccessibilityService::class.java).get()
        val tap = Path().apply { moveTo(200f, 300f) }

        GestureIndicator.show(service, displayId = 0, tap, durationMs = 2_000L)
        drainPosted()
        assertEquals(1, indicatorWindows().size)
        assertTrue(GestureIndicator.windowAttached)

        val sensitiveEvent =
            AccessibilityEvent(AccessibilityEvent.TYPE_WINDOW_STATE_CHANGED).apply {
                packageName = "com.android.permissioncontroller"
                className =
                    "com.android.permissioncontroller.permission.ui.GrantPermissionsActivity"
            }
        service.onAccessibilityEvent(sensitiveEvent)
        drainPosted()

        assertFalse("敏感授权弹窗出现必须立刻 removeViewImmediate 拆窗", GestureIndicator.windowAttached)
        assertTrue(indicatorWindows().isEmpty())
        assertFalse(GestureIndicator.showing)
    }

    @Test
    fun backToBackShowAcrossPreviousFinishRestoresShowingFlag() {
        Fixtures.readyRuntime(app)
        val service = Robolectric.buildService(ZetaAccessibilityService::class.java).get()
        val tap1 = Path().apply { moveTo(120f, 220f) }
        val swipe2 =
            Path().apply {
                moveTo(200f, 800f)
                lineTo(200f, 200f)
            }

        GestureIndicator.show(service, displayId = 0, tap1, durationMs = 60L)
        drainPosted()
        val view = indicatorWindows().single() as GestureCanvasView
        assertEquals(1, GestureIndicator.activeCount)

        // 1. 后台线程发起第二个手势（已更新 visibleUntil 并向主队列投递 R2，但 R2 尚未执行）
        GestureIndicator.show(service, displayId = 0, swipe2, durationMs = 2_000L)
        assertTrue(GestureIndicator.showing)

        // 2. 在 R2 执行前，前一手势的 frameTick 在主线程先收尾：onAllAnimationsFinished() 置 View.GONE 并清零
        // visibleUntil
        view.overrideNowUptimeMs = SystemClock.uptimeMillis() + 600L
        view.advanceFrameForTest()
        assertEquals(0, GestureIndicator.activeCount)
        assertEquals(View.GONE, view.visibility)
        assertFalse(GestureIndicator.showing)

        // 3. 随后 R2 在主线程执行：重新断言 visibleUntil、恢复 VISIBLE 并入队 swipe2
        view.overrideNowUptimeMs = null
        drainPosted()
        assertEquals(1, GestureIndicator.activeCount)
        assertEquals(View.VISIBLE, GestureIndicator.windowVisibility)
        assertTrue(
            "前一手势收尾清零后，紧接着入队的新手势必须重新断言 showing=true 防截图漏检",
            GestureIndicator.showing,
        )
    }
}
