package com.dzshzx.zeta.core

import com.dzshzx.zeta.i18n.UiLanguage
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

    @Test
    fun contextNotesOmitsMeasuredAndMergesMetaAndCompactLines() {
        val typical =
            ChatUsage(
                contextTokens = 214_300,
                contextWindow = 400_000,
                model = "claude-opus-5-5",
                appliedEffort = "high",
                autoCompact = true,
                compactAt = 266_000,
                compactFraction = 266_000f / 400_000,
                compactions = 1,
                level = ContextLevel.Warning,
            )

        UiLanguage.within(UiLanguage.SOURCE) {
            assertEquals(
                listOf("Opus 5.5 · 思考 高", "自动压缩 266K (66%) · 已压缩 1 次"),
                contextNotes(typical, modelLabel = "Opus 5.5", supportsAutoCompact = true),
            )
            assertEquals(
                listOf("Gemini 3 Pro"),
                contextNotes(
                    ChatUsage(
                        contextTokens = 49_320,
                        contextWindow = 200_000,
                        autoCompact = false,
                        compactAt = 160_000,
                        compactFraction = 0.8f,
                    ),
                    modelLabel = "Gemini 3 Pro",
                    supportsAutoCompact = false,
                ),
            )
            assertEquals(
                emptyList<String>(),
                contextNotes(
                    ChatUsage(contextTokens = 10_000),
                    modelLabel = null,
                    supportsAutoCompact = false,
                ),
            )
            assertEquals(
                listOf("首轮后显示"),
                contextNotes(ChatUsage(), modelLabel = null, supportsAutoCompact = true),
            )
            assertEquals(
                listOf("估算值", "自动压缩 160K"),
                contextNotes(
                    ChatUsage(
                        contextTokens = 10_000,
                        contextEstimated = true,
                        compactAt = 160_000,
                    ),
                    modelLabel = null,
                    supportsAutoCompact = true,
                ),
            )
            assertEquals(
                listOf("自动压缩已关", "已压缩 2 次"),
                contextNotes(
                    ChatUsage(
                        contextTokens = 100_000,
                        autoCompact = false,
                        compactAt = 160_000,
                        compactions = 2,
                    ),
                    modelLabel = null,
                    supportsAutoCompact = true,
                ),
            )
            assertEquals(
                listOf("接近上限，请手动压缩"),
                contextNotes(
                    ChatUsage(
                        contextTokens = 190_000,
                        autoCompact = false,
                        level = ContextLevel.Critical,
                    ),
                    modelLabel = null,
                    supportsAutoCompact = true,
                ),
            )
            assertEquals(
                listOf("接近上限，即将自动压缩"),
                contextNotes(
                    ChatUsage(
                        contextTokens = 190_000,
                        autoCompact = true,
                        level = ContextLevel.Critical,
                    ),
                    modelLabel = null,
                    supportsAutoCompact = true,
                ),
            )
        }

        UiLanguage.within(UiLanguage.ENGLISH) {
            assertEquals(
                listOf("Opus 5.5 · High effort", "Auto-compact 266K (66%) · Compacted once"),
                contextNotes(typical, modelLabel = "Opus 5.5", supportsAutoCompact = true),
            )
            assertEquals(
                listOf("Shown after first turn"),
                contextNotes(ChatUsage(), modelLabel = null, supportsAutoCompact = true),
            )
            assertEquals(
                listOf("Estimated", "Auto-compact 160K · Compacted 2 times"),
                contextNotes(
                    ChatUsage(
                        contextTokens = 10_000,
                        contextEstimated = true,
                        compactAt = 160_000,
                        compactions = 2,
                    ),
                    modelLabel = null,
                    supportsAutoCompact = true,
                ),
            )
            assertEquals(
                listOf("Auto-compact off"),
                contextNotes(
                    ChatUsage(contextTokens = 100_000, autoCompact = false),
                    modelLabel = null,
                    supportsAutoCompact = true,
                ),
            )
            assertEquals(
                listOf("Almost full, compact manually"),
                contextNotes(
                    ChatUsage(
                        contextTokens = 190_000,
                        autoCompact = false,
                        level = ContextLevel.Critical,
                    ),
                    modelLabel = null,
                    supportsAutoCompact = true,
                ),
            )
            assertEquals(
                listOf("Almost full, auto-compacting soon"),
                contextNotes(
                    ChatUsage(
                        contextTokens = 190_000,
                        autoCompact = true,
                        level = ContextLevel.Critical,
                    ),
                    modelLabel = null,
                    supportsAutoCompact = true,
                ),
            )
        }
    }

    @Test
    fun totalsNotesOmitsEstimateAndJoinsExceptions() {
        val estimatedOnly = ChatUsage(costEstimated = true)
        val partialAndSkipped = ChatUsage(costEstimated = true, costPartial = true)

        UiLanguage.within(UiLanguage.SOURCE) {
            assertEquals("", totalsNotes(estimatedOnly, skippedHistory = 0))
            assertEquals(
                "部分轮次未计费",
                totalsNotes(ChatUsage(costPartial = true), skippedHistory = 0),
            )
            assertEquals("未含更早历史", totalsNotes(estimatedOnly, skippedHistory = 2))
            assertEquals(
                "部分轮次未计费 · 未含更早历史",
                totalsNotes(partialAndSkipped, skippedHistory = 2),
            )
        }

        UiLanguage.within(UiLanguage.ENGLISH) {
            assertEquals("", totalsNotes(estimatedOnly, skippedHistory = 0))
            assertEquals(
                "Some turns unpriced",
                totalsNotes(ChatUsage(costPartial = true), skippedHistory = 0),
            )
            assertEquals("Earlier history excluded", totalsNotes(estimatedOnly, skippedHistory = 2))
            assertEquals(
                "Some turns unpriced · Earlier history excluded",
                totalsNotes(partialAndSkipped, skippedHistory = 2),
            )
        }
    }

    @Test
    fun effectiveTotalHandlesOmittedTotalField() {
        val tokens = TokenCounts(input = 100, output = 50)
        assertEquals(150L, tokens.effectiveTotal())
        assertTrue(shouldShowTotals(ChatUsage(total = tokens), skippedHistory = 0))
        UiLanguage.within(UiLanguage.SOURCE) {
            assertEquals(
                "输入 100 · 输出 50",
                formatTurnTokens(tokens, showCacheRead = false, showCacheWrite = false),
            )
        }
    }

    @Test
    fun effortLevelsIncludeUltraAndEffortLabelMapsAllSixLevels() {
        assertEquals(
            listOf("low", "medium", "high", "xhigh", "max", "ultra"),
            EffortLevels.map { it.first },
        )
        UiLanguage.within(UiLanguage.SOURCE) {
            assertEquals("极致", effortLabel("ultra"))
            assertEquals("最高", effortLabel("max"))
            assertEquals("custom", effortLabel("custom"))
            assertNull(effortLabel(null))
        }
        UiLanguage.within(UiLanguage.ENGLISH) {
            assertEquals("Ultra", effortLabel("ultra"))
            assertEquals("Max", effortLabel("max"))
        }
    }
}
