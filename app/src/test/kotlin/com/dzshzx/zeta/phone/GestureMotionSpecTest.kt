package com.dzshzx.zeta.phone

import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Test

class GestureMotionSpecTest {
    @Test
    fun constantsAndKindMappingMatchContract() {
        assertEquals(4, GestureMotionSpec.MAX_CONCURRENT_MARKS)
        assertEquals(800L, GestureMotionSpec.FRESH_TOUCH_WINDOW_MS)

        assertEquals(
            GestureKind.TAP,
            GestureMotionSpec.kindOf(swipe = false, longPress = false, isScrollAction = false),
        )
        assertEquals(
            GestureKind.LONG_PRESS,
            GestureMotionSpec.kindOf(swipe = false, longPress = true, isScrollAction = false),
        )
        assertEquals(
            GestureKind.SWIPE,
            GestureMotionSpec.kindOf(swipe = true, longPress = false, isScrollAction = false),
        )
        assertEquals(
            GestureKind.SCROLL_ACTION,
            GestureMotionSpec.kindOf(swipe = true, longPress = false, isScrollAction = true),
        )
        assertEquals(
            GestureKind.SCROLL_ACTION,
            GestureMotionSpec.kindOf(swipe = false, longPress = false, isScrollAction = true),
        )
    }

    @Test
    fun totalDurationsHonorDefaultsAndClamps() {
        assertEquals(480L, GestureMotionSpec.totalDurationMs(GestureKind.TAP))
        assertEquals(700L, GestureMotionSpec.totalDurationMs(GestureKind.LONG_PRESS, 0L))
        assertEquals(620L, GestureMotionSpec.totalDurationMs(GestureKind.LONG_PRESS, 200L))
        assertEquals(1_000L, GestureMotionSpec.totalDurationMs(GestureKind.LONG_PRESS, 5_000L))
        assertEquals(460L, GestureMotionSpec.totalDurationMs(GestureKind.SWIPE, 0L))
        assertEquals(960L, GestureMotionSpec.totalDurationMs(GestureKind.SWIPE, 800L))
        assertEquals(480L, GestureMotionSpec.totalDurationMs(GestureKind.SCROLL_ACTION, 0L))
        assertEquals(400L, GestureMotionSpec.totalDurationMs(GestureKind.SCROLL_ACTION, 100L))
    }

    @Test
    fun pressSamplingHasZeroDelayStartHoldFadeAndLongPressEcho() {
        val tapStart = GestureMotionSpec.samplePress(elapsedMs = 0L, longPress = false)
        assertFalse(tapStart.finished)
        assertTrue("零延迟起笔首帧即可见", tapStart.alpha > 0.2f)
        assertEquals(0f, tapStart.echoAlpha, 0.0001f)

        val tapHold = GestureMotionSpec.samplePress(elapsedMs = 250L, longPress = false)
        assertFalse(tapHold.finished)
        assertEquals(1f, tapHold.alpha, 0.0001f)
        assertEquals(1f, tapHold.scale, 0.0001f)
        assertEquals(0f, tapHold.echoAlpha, 0.0001f)

        val tapFade = GestureMotionSpec.samplePress(elapsedMs = 390L, longPress = false)
        assertFalse(tapFade.finished)
        assertTrue(tapFade.alpha in 0.01f..0.99f)
        assertTrue(tapFade.scale > 1f)

        val tapDone = GestureMotionSpec.samplePress(elapsedMs = 480L, longPress = false)
        assertTrue(tapDone.finished)
        assertEquals(0f, tapDone.alpha, 0.0001f)

        val lpHold =
            GestureMotionSpec.samplePress(
                elapsedMs = 350L,
                longPress = true,
                gestureDurationMs = 700L,
            )
        assertFalse(lpHold.finished)
        assertTrue("长按保持期应带外圈回声环", lpHold.echoAlpha > 0.5f)

        val lpDone =
            GestureMotionSpec.samplePress(
                elapsedMs = 700L,
                longPress = true,
                gestureDurationMs = 700L,
            )
        assertTrue(lpDone.finished)
        assertEquals(0f, lpDone.echoAlpha, 0.0001f)
    }

    @Test
    fun swipeAndScrollActionSamplingDistinguishEasingAndFade() {
        val swipeMid =
            GestureMotionSpec.sampleSwipe(
                elapsedMs = 200L,
                gestureDurationMs = 400L,
                isScrollAction = false,
            )
        assertFalse(swipeMid.finished)
        assertEquals(0.5f, swipeMid.progress, 0.001f)
        assertEquals(1f, swipeMid.fade, 0.001f)
        assertEquals(0f, swipeMid.tailStartFraction, 0.001f)

        val scrollMid =
            GestureMotionSpec.sampleSwipe(
                elapsedMs = 200L,
                gestureDurationMs = 400L,
                isScrollAction = true,
            )
        assertFalse(scrollMid.finished)
        assertTrue("节点滚动反推轨迹采用快起缓停 ease-out", scrollMid.progress > 0.8f)

        val swipeTail =
            GestureMotionSpec.sampleSwipe(
                elapsedMs = 360L,
                gestureDurationMs = 400L,
                isScrollAction = false,
            )
        assertEquals(0.9f, swipeTail.progress, 0.001f)
        assertTrue("后段应裁剪出拖尾起点", swipeTail.tailStartFraction > 0.3f)

        val swipeFade =
            GestureMotionSpec.sampleSwipe(
                elapsedMs = 480L,
                gestureDurationMs = 400L,
                isScrollAction = false,
            )
        assertFalse(swipeFade.finished)
        assertEquals(1f, swipeFade.progress, 0.001f)
        assertEquals(0.5f, swipeFade.fade, 0.01f)

        val swipeDone =
            GestureMotionSpec.sampleSwipe(
                elapsedMs = 560L,
                gestureDurationMs = 400L,
                isScrollAction = false,
            )
        assertTrue(swipeDone.finished)
        assertEquals(0f, swipeDone.fade, 0.001f)
    }

    @Test
    fun touchMarkHasMonotonicSequenceAndAccurateActiveWindow() {
        val first = TouchMark(onAgentDisplay = true, x = 0.2f, y = 0.3f, at = 1_000L)
        val second =
            TouchMark(
                onAgentDisplay = true,
                x = 0.2f,
                y = 0.8f,
                endX = 0.2f,
                endY = 0.2f,
                swipe = true,
                at = 1_050L,
                durationMs = 400L,
                isScrollAction = true,
            )
        assertTrue("sequence 必须严格单调递增", second.sequence > first.sequence)

        val tapTotal = GestureMotionSpec.totalDurationMs(GestureKind.TAP)
        assertFalse(first.isActiveAt(999L))
        assertTrue(first.isActiveAt(1_000L))
        assertTrue(first.isActiveAt(1_000L + tapTotal - 1L))
        assertFalse(first.isActiveAt(1_000L + tapTotal))

        val scrollTotal = GestureMotionSpec.totalDurationMs(GestureKind.SCROLL_ACTION, 400L)
        assertTrue(second.isActiveAt(1_050L + scrollTotal - 1L))
        assertFalse(second.isActiveAt(1_050L + scrollTotal))
    }
}
