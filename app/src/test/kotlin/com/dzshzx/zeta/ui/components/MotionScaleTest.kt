package com.dzshzx.zeta.ui.components

import com.dzshzx.zeta.ui.overlay.OverlayHost
import org.junit.Assert.assertEquals
import org.junit.Test

class MotionScaleTest {
    @Test
    fun scaleDurationMsHandlesZeroNegativeNonFiniteAndPositiveScales() {
        assertEquals(0L, scaleDurationMs(220L, 0f))
        assertEquals(0L, scaleDurationMs(220L, -1f))
        assertEquals(0L, scaleDurationMs(220L, Float.NaN))
        assertEquals(0L, scaleDurationMs(220L, Float.POSITIVE_INFINITY))
        assertEquals(0L, scaleDurationMs(0L, 1f))
        assertEquals(0L, scaleDurationMs(-10L, 2f))
        assertEquals(110L, scaleDurationMs(220L, 0.5f))
        assertEquals(220L, scaleDurationMs(220L, 1f))
        assertEquals(1_100L, scaleDurationMs(220L, 5f))
        assertEquals(1L, scaleDurationMs(1L, 0.1f))
    }

    @Test
    fun scaledPlatformHelpersHonorScaleAndSafetyFloor() {
        assertEquals(0L, scaledPlatformDelayMs(240L, scale = 0f))
        assertEquals(240L, scaledPlatformDelayMs(240L, scale = 1f))
        assertEquals(1_200L, scaledPlatformDelayMs(240L, scale = 5f))

        assertEquals(1_000L, scaledPlatformSafetyTimeoutMs(1_000L, scale = 0f))
        assertEquals(1_000L, scaledPlatformSafetyTimeoutMs(1_000L, scale = 0.5f))
        assertEquals(1_000L, scaledPlatformSafetyTimeoutMs(1_000L, scale = 1f))
        assertEquals(5_000L, scaledPlatformSafetyTimeoutMs(1_000L, scale = 5f))

        assertEquals(500L, scaledPlatformSafetyTimeoutMs(3_000L, minMs = 500L, scale = 0f))
        assertEquals(1_500L, scaledPlatformSafetyTimeoutMs(3_000L, minMs = 500L, scale = 0.5f))
        assertEquals(15_000L, scaledPlatformSafetyTimeoutMs(3_000L, minMs = 500L, scale = 5f))
    }

    @Test
    fun windowSpringElapsedNanosScalesByDurationScale() {
        assertEquals(Long.MAX_VALUE, OverlayHost.windowSpringElapsedNanos(16L, 0f))
        assertEquals(Long.MAX_VALUE, OverlayHost.windowSpringElapsedNanos(16L, -2f))
        assertEquals(500_000_000L, OverlayHost.windowSpringElapsedNanos(500L, 1f))
        assertEquals(100_000_000L, OverlayHost.windowSpringElapsedNanos(500L, 5f))
        assertEquals(1_000_000_000L, OverlayHost.windowSpringElapsedNanos(500L, 0.5f))
        assertEquals(0L, OverlayHost.windowSpringElapsedNanos(-10L, 1f))
    }
}
