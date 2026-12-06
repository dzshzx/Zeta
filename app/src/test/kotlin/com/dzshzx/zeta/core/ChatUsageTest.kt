package com.dzshzx.zeta.core

import com.dzshzx.zeta.i18n.UiLanguage
import com.dzshzx.zeta.ui.chat.formatTurnTokens
import com.dzshzx.zeta.ui.chat.shouldShowTotals
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test

class ChatUsageTest {
    @Test
    fun cacheHitRateZeroValuesReturnNull() {
        assertNull(TokenCounts().cacheHitRate())
        assertNull(TokenCounts().formatCacheHitRate())
        assertNull(TokenCounts(input = 1_200, output = 800).formatCacheHitRate())
        assertNull(TokenCounts(cacheWrite = 5_000, output = 300).formatCacheHitRate())
        assertNull(
            TokenCounts(input = 1_000, cacheWrite = 5_000, output = 300).formatCacheHitRate(),
        )
    }

    @Test
    fun cacheHitRateClampsNegativeValues() {
        assertNull(TokenCounts(input = 100, cacheRead = -50).cacheHitRate())
        assertNull(TokenCounts(input = -10, cacheRead = 0, cacheWrite = -5).cacheHitRate())

        val clampedAll = TokenCounts(input = -50, cacheRead = 100, cacheWrite = -20)
        assertEquals(100.0, clampedAll.cacheHitRate()!!, 1e-9)
        assertEquals("100.0%", clampedAll.formatCacheHitRate())

        val clampedWrite = TokenCounts(input = 100, cacheRead = 300, cacheWrite = -999)
        assertEquals(75.0, clampedWrite.cacheHitRate()!!, 1e-9)
        assertEquals("75.0%", clampedWrite.formatCacheHitRate())
    }

    @Test
    fun cacheHitRateComputesAndFormatsStandardAndBoundaryCases() {
        val typical =
            TokenCounts(
                input = 1_500,
                output = 1_960,
                cacheRead = 395_000,
                cacheWrite = 9_340,
                total = 407_800,
            )
        assertEquals(395_000.0 * 100.0 / 405_840.0, typical.cacheHitRate()!!, 1e-9)
        assertEquals("97.3%", typical.formatCacheHitRate())
        // output 不参与分母
        assertEquals("97.3%", typical.copy(output = 9_999_999).formatCacheHitRate())

        // .x5 半进位（1.25 / 0.25 / 10.25 / 10.75 在二进制浮点中精确可表示，验证 HALF_UP 而非 HALF_EVEN）
        assertEquals("0.3%", TokenCounts(input = 9_975, cacheRead = 25).formatCacheHitRate())
        assertEquals("1.3%", TokenCounts(input = 9_875, cacheRead = 125).formatCacheHitRate())
        assertEquals("10.3%", TokenCounts(input = 8_975, cacheRead = 1_025).formatCacheHitRate())
        assertEquals("10.8%", TokenCounts(input = 8_925, cacheRead = 1_075).formatCacheHitRate())

        // 边界：99.96% → 100.0%，0.04% → 0.0%
        assertEquals("100.0%", TokenCounts(input = 4, cacheRead = 9_996).formatCacheHitRate())
        assertEquals("0.0%", TokenCounts(input = 9_996, cacheRead = 4).formatCacheHitRate())
    }

    @Test
    fun shouldShowTotalsMatchesEmptyAndNonEmptyStates() {
        assertFalse(shouldShowTotals(ChatUsage(), skippedHistory = 0))
        assertTrue(shouldShowTotals(ChatUsage(total = TokenCounts(input = 10, total = 10)), 0))
        assertTrue(shouldShowTotals(ChatUsage(turns = listOf(TurnUsage(TokenCounts(), null))), 0))
        assertTrue(shouldShowTotals(ChatUsage(totalCost = 0.0), 0))
        assertTrue(shouldShowTotals(ChatUsage(), skippedHistory = 1))
    }

    @Test
    fun formatTurnTokensHidesZeroTurnsAndUnusedCacheParts() {
        assertEquals(
            "",
            formatTurnTokens(TokenCounts(), showCacheRead = true, showCacheWrite = true),
        )

        val full =
            TokenCounts(
                input = 1_200,
                output = 860,
                cacheRead = 205_000,
                cacheWrite = 7_240,
                total = 214_300,
            )
        val noCacheRead =
            TokenCounts(input = 1_200, output = 640, cacheRead = 0, cacheWrite = 0, total = 1_840)

        UiLanguage.within(UiLanguage.SOURCE) {
            assertEquals(
                "输入 1.2K · 缓存读 205K (96.0%) · 缓存写 7.2K · 输出 860",
                formatTurnTokens(full, showCacheRead = true, showCacheWrite = true),
            )
            assertEquals(
                "输入 1.2K · 缓存读 0 · 输出 640",
                formatTurnTokens(noCacheRead, showCacheRead = true, showCacheWrite = false),
            )
            assertEquals(
                "输入 1.2K · 输出 640",
                formatTurnTokens(noCacheRead, showCacheRead = false, showCacheWrite = false),
            )
        }

        UiLanguage.within(UiLanguage.ENGLISH) {
            assertEquals(
                "In 1.2K · Cache read 205K (96.0%) · Cache write 7.2K · Out 860",
                formatTurnTokens(full, showCacheRead = true, showCacheWrite = true),
            )
            assertEquals(
                "In 1.2K · Cache read 0 · Out 640",
                formatTurnTokens(noCacheRead, showCacheRead = true, showCacheWrite = false),
            )
            assertEquals(
                "In 1.2K · Out 640",
                formatTurnTokens(noCacheRead, showCacheRead = false, showCacheWrite = false),
            )
        }
    }
}
