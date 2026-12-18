package com.dzshzx.zeta.ui.overlay

import android.graphics.Bitmap
import android.graphics.Canvas
import android.graphics.Path
import android.os.Looper
import android.view.View
import android.view.WindowManager
import android.view.inspector.WindowInspector
import androidx.compose.ui.graphics.toArgb
import com.dzshzx.zeta.phone.ZetaAccessibilityService
import com.dzshzx.zeta.ui.ComposeUiTest
import com.dzshzx.zeta.ui.Fixtures
import org.junit.After
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNotEquals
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
    fun pressAndSwipeDrawMultiLayerContrastWithoutClipping() {
        val accent = lightColorScheme().primary.toArgb()
        val press = PressIndicatorView(app, longPress = true, holdMs = 300L, accentColor = accent)
        press.measure(
            View.MeasureSpec.makeMeasureSpec(204, View.MeasureSpec.EXACTLY),
            View.MeasureSpec.makeMeasureSpec(204, View.MeasureSpec.EXACTLY),
        )
        press.layout(0, 0, 204, 204)
        val pressBmp = Bitmap.createBitmap(204, 204, Bitmap.Config.ARGB_8888)
        press.draw(Canvas(pressBmp))
        val centerPixel = pressBmp.getPixel(102, 102)
        assertTrue("中心白色高光核应清晰不透明", android.graphics.Color.alpha(centerPixel) > 200)
        assertTrue(
            "中心像素亮度应明显高于纯强调色",
            android.graphics.Color.red(centerPixel) > android.graphics.Color.red(accent),
        )
        pressBmp.recycle()

        val path =
            Path().apply {
                moveTo(30f, 30f)
                lineTo(240f, 180f)
            }
        val swipe = SwipeIndicatorView(app, path, durationMs = 400L, accentColor = accent)
        swipe.measure(
            View.MeasureSpec.makeMeasureSpec(280, View.MeasureSpec.EXACTLY),
            View.MeasureSpec.makeMeasureSpec(220, View.MeasureSpec.EXACTLY),
        )
        swipe.layout(0, 0, 280, 220)
        swipe.setFrameForTest(progress = 0.75f, fade = 1f)
        val swipeBmp = Bitmap.createBitmap(280, 220, Bitmap.Config.ARGB_8888)
        swipe.draw(Canvas(swipeBmp))
        val headX = (30f + (240f - 30f) * 0.75f).toInt()
        val headY = (30f + (180f - 30f) * 0.75f).toInt()
        val headPixel = swipeBmp.getPixel(headX, headY)
        assertTrue("彗头白色内核应不透明", android.graphics.Color.alpha(headPixel) > 220)
        assertTrue(
            "彗头内核应带白色高光",
            android.graphics.Color.red(headPixel) > 220 &&
                android.graphics.Color.green(headPixel) > 220 &&
                android.graphics.Color.blue(headPixel) > 220,
        )
        swipeBmp.recycle()
    }

    @Test
    fun concurrentGesturesPlayTogetherUpToCap() {
        Fixtures.readyRuntime(app)
        val service = Robolectric.buildService(ZetaAccessibilityService::class.java).get()
        val setDurationScale =
            android.animation.ValueAnimator::class
                .java
                .getMethod(
                    "setDurationScale",
                    Float::class.javaPrimitiveType,
                )
        // ComposeUiTest 默认将 ValueAnimator 倍率置为 0，此处临时恢复 1 以观察真实并发存活
        setDurationScale.invoke(null, 1f)
        try {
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
            val looper = shadowOf(Looper.getMainLooper())
            val handler = android.os.Handler(Looper.getMainLooper())
            fun drainPosted() {
                var drained = false
                handler.post { drained = true }
                while (!drained) looper.runOneTask()
            }
            GestureIndicator.show(service, displayId = 0, tap1, durationMs = 2_000L)
            GestureIndicator.show(service, displayId = 0, tap2, durationMs = 2_000L)
            drainPosted()
            assertEquals("并发手势不应粗暴掐断前一手势", 2, GestureIndicator.activeCount)
            assertEquals(2, indicatorWindows().size)

            // 超过上限时仅淘汰最早的一条
            GestureIndicator.show(service, displayId = 0, tap3, durationMs = 2_000L)
            GestureIndicator.show(service, displayId = 0, tap1, durationMs = 2_000L)
            GestureIndicator.show(service, displayId = 0, tap2, durationMs = 2_000L)
            drainPosted()
            assertEquals(GestureIndicator.MAX_CONCURRENT, GestureIndicator.activeCount)
            assertEquals(GestureIndicator.MAX_CONCURRENT, indicatorWindows().size)

            GestureIndicator.dismiss()
            drainPosted()
            assertEquals(0, GestureIndicator.activeCount)
            assertTrue(indicatorWindows().isEmpty())
        } finally {
            setDurationScale.invoke(null, 0f)
        }
    }

    @Test
    fun staleShowIsDroppedAfterDismissReleaseAndHideForCapture() {
        Fixtures.readyRuntime(app)
        val service = Robolectric.buildService(ZetaAccessibilityService::class.java).get()
        val tap = Path().apply { moveTo(120f, 180f) }
        val looper = shadowOf(Looper.getMainLooper())
        val handler = android.os.Handler(Looper.getMainLooper())
        fun drainPosted() {
            var drained = false
            handler.post { drained = true }
            while (!drained) looper.runOneTask()
        }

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
        val setDurationScale =
            android.animation.ValueAnimator::class
                .java
                .getMethod("setDurationScale", Float::class.javaPrimitiveType)
        setDurationScale.invoke(null, 1f)
        try {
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
        } finally {
            setDurationScale.invoke(null, 0f)
        }
    }

    @Test
    fun staleCaptureHideReleaseAfterServiceReleaseDoesNotDecrementNewHide() {
        Fixtures.readyRuntime(app)
        val service = Robolectric.buildService(ZetaAccessibilityService::class.java).get()
        val tap = Path().apply { moveTo(120f, 180f) }
        val looper = shadowOf(Looper.getMainLooper())
        val handler = android.os.Handler(Looper.getMainLooper())
        fun drainPosted() {
            var drained = false
            handler.post { drained = true }
            while (!drained) looper.runOneTask()
        }
        val setDurationScale =
            android.animation.ValueAnimator::class
                .java
                .getMethod("setDurationScale", Float::class.javaPrimitiveType)
        setDurationScale.invoke(null, 1f)
        try {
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
        } finally {
            setDurationScale.invoke(null, 0f)
        }
    }
}
