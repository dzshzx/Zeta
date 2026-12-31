package com.dzshzx.zeta.ui.components.miuix

import org.junit.Assert.assertEquals
import org.junit.Assert.assertTrue
import org.junit.Test

class TopBarBandTest {
    @Test
    fun fixedFadeStopsRampFrom98To92ThenSmoothstepToZero() {
        val stops = topBarFixedFadeStops(totalHeight = 132f, fadeHeight = 32f)
        assertEquals(0f, stops.first().first, 1e-4f)
        assertEquals(TopBarBandTopAlpha, stops.first().second, 1e-4f)

        val expectedFadeStart = 100f / 132f
        assertEquals(expectedFadeStart, stops[1].first, 1e-4f)
        assertEquals(TopBarBandBottomAlpha, stops[1].second, 1e-4f)

        assertEquals(1f, stops.last().first, 1e-4f)
        assertEquals(0f, stops.last().second, 1e-4f)

        for (i in 1 until stops.size) {
            assertTrue("位置应单调不减", stops[i].first >= stops[i - 1].first)
            assertTrue("透明度应单调不增", stops[i].second <= stops[i - 1].second + 1e-6f)
        }
    }

    @Test
    fun fixedFadeStopsHandleZeroAndShortHeights() {
        val empty = topBarFixedFadeStops(totalHeight = 0f, fadeHeight = 32f)
        assertEquals(listOf(0f to TopBarBandTopAlpha, 1f to 0f), empty)

        val short = topBarFixedFadeStops(totalHeight = 20f, fadeHeight = 32f)
        assertEquals(0f, short.first().first, 1e-4f)
        assertEquals(TopBarBandTopAlpha, short.first().second, 1e-4f)
        assertEquals(1f, short.last().first, 1e-4f)
        assertEquals(0f, short.last().second, 1e-4f)
    }
}
