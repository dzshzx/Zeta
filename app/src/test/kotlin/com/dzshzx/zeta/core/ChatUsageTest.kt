package com.dzshzx.zeta.core

import com.dzshzx.zeta.i18n.UiLanguage
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNull
import org.junit.Test

class ChatUsageTest {
    @Test
    fun contextLevelNormalizesEmptyAndUnknownStrings() {
        assertEquals(ContextLevel.Normal, ContextLevel.of(""))
        assertEquals(ContextLevel.Normal, ContextLevel.of("normal"))
        assertEquals(ContextLevel.Warning, ContextLevel.of("warning"))
        assertEquals(ContextLevel.Critical, ContextLevel.of("critical"))
        assertEquals(ContextLevel.Normal, ContextLevel.of("other"))
    }

    @Test
    fun formatTokensFormatsShortUnitsWithExpectedPrecision() {
        assertEquals("0", formatTokens(-10))
        assertEquals("999", formatTokens(999))
        assertEquals("1.2K", formatTokens(1_234))
        assertEquals("26.6K", formatTokens(26_618))
        assertEquals("100K", formatTokens(99_950))
        assertEquals("1M", formatTokens(999_500))
        assertEquals("1.23M", formatTokens(1_234_567))
    }

    @Test
    fun contextNotesOmitsMeasuredAndMergesMetaAndCompactLines() {
        val typical =
            UsageView(
                fraction = 214_300f / 400_000,
                level = ContextLevel.Warning,
                context = "214K / 400K · 53.6%",
                contextKnown = true,
                compactAt = "266K",
                compactPercent = 66,
                compactions = 1,
                model = "Opus 5.5",
                appliedEffort = "high",
            )

        UiLanguage.within(UiLanguage.SOURCE) {
            assertEquals(
                listOf("Opus 5.5 · 思考 高", "自动压缩 266K（66%） · 已压缩 1 次"),
                contextNotes(typical),
            )
            assertEquals(
                listOf("Gemini 3 Pro"),
                contextNotes(
                    UsageView(
                        context = "49.3K / 200K · 24.7%",
                        contextKnown = true,
                        model = "Gemini 3 Pro",
                    ),
                ),
            )
            assertEquals(
                emptyList<String>(),
                contextNotes(UsageView(context = "10K", contextKnown = true)),
            )
            assertEquals(listOf("首轮后显示"), contextNotes(UsageView()))
            assertEquals(
                listOf("估算值", "自动压缩 160K"),
                contextNotes(
                    UsageView(
                        context = "10K",
                        contextKnown = true,
                        contextEstimated = true,
                        compactAt = "160K",
                    ),
                ),
            )
            assertEquals(
                listOf("自动压缩已关", "已压缩 2 次"),
                contextNotes(
                    UsageView(
                        context = "100K",
                        contextKnown = true,
                        autoCompactOff = true,
                        compactAt = "160K",
                        compactions = 2,
                    ),
                ),
            )
            assertEquals(
                listOf("接近上限，请手动压缩"),
                contextNotes(
                    UsageView(
                        context = "190K",
                        contextKnown = true,
                        autoCompactOff = true,
                        level = ContextLevel.Critical,
                    ),
                ),
            )
            assertEquals(
                listOf("接近上限，即将自动压缩"),
                contextNotes(
                    UsageView(
                        context = "190K",
                        contextKnown = true,
                        level = ContextLevel.Critical,
                    ),
                ),
            )
        }

        UiLanguage.within(UiLanguage.ENGLISH) {
            assertEquals(
                listOf("Opus 5.5 · High effort", "Auto-compact 266K (66%) · Compacted once"),
                contextNotes(typical),
            )
            assertEquals(listOf("Shown after first turn"), contextNotes(UsageView()))
            assertEquals(
                listOf("Estimated", "Auto-compact 160K · Compacted 2 times"),
                contextNotes(
                    UsageView(
                        context = "10K",
                        contextKnown = true,
                        contextEstimated = true,
                        compactAt = "160K",
                        compactions = 2,
                    ),
                ),
            )
            assertEquals(
                listOf("Auto-compact off"),
                contextNotes(
                    UsageView(context = "100K", contextKnown = true, autoCompactOff = true),
                ),
            )
            assertEquals(
                listOf("Almost full, compact manually"),
                contextNotes(
                    UsageView(
                        context = "190K",
                        contextKnown = true,
                        autoCompactOff = true,
                        level = ContextLevel.Critical,
                    ),
                ),
            )
            assertEquals(
                listOf("Almost full, auto-compacting soon"),
                contextNotes(
                    UsageView(
                        context = "190K",
                        contextKnown = true,
                        level = ContextLevel.Critical,
                    ),
                ),
            )
        }
    }

    @Test
    fun totalsNotesJoinsCostPartialAndEarlierFlags() {
        UiLanguage.within(UiLanguage.SOURCE) {
            assertEquals("", totalsNotes(UsageView()))
            assertEquals("部分轮次的费用未计入", totalsNotes(UsageView(costPartial = true)))
            assertEquals("未含更早的记录", totalsNotes(UsageView(earlier = true)))
            assertEquals(
                "部分轮次的费用未计入 · 未含更早的记录",
                totalsNotes(UsageView(costPartial = true, earlier = true)),
            )
        }

        UiLanguage.within(UiLanguage.ENGLISH) {
            assertEquals("", totalsNotes(UsageView()))
            assertEquals("Some turns unpriced", totalsNotes(UsageView(costPartial = true)))
            assertEquals("Earlier history excluded", totalsNotes(UsageView(earlier = true)))
            assertEquals(
                "Some turns unpriced · Earlier history excluded",
                totalsNotes(UsageView(costPartial = true, earlier = true)),
            )
        }
    }

    @Test
    fun effortLevelsIncludeNoneAndUltraAndEffortLabelMapsAllLevels() {
        assertEquals(
            listOf("none", "low", "medium", "high", "xhigh", "max", "ultra"),
            EffortLevels.map { it.first },
        )
        // 工具级思考强度菜单照打包的工具描述（核心按工具算好），不含 none（不思考只有模型声明了才列）
        assertEquals(
            listOf("low", "medium", "high", "xhigh", "max", "ultra"),
            defaultEffortLevels(Harnesses.CODEX).map { it.first },
        )
        assertEquals(
            listOf("low", "medium", "high", "xhigh", "max"),
            defaultEffortLevels(Harnesses.CLAUDE).map { it.first },
        )
        assertEquals(
            listOf("none", "medium", "ultra"),
            filterEffortLevels(listOf("ultra", "medium", "none")).map { it.first },
        )
        UiLanguage.within(UiLanguage.SOURCE) {
            assertEquals("不思考", effortLabel("none"))
            assertEquals("极致", effortLabel("ultra"))
            assertEquals("最高", effortLabel("max"))
            assertEquals("custom", effortLabel("custom"))
            assertNull(effortLabel(null))
            assertEquals(
                listOf("low" to "低", "custom" to "custom"),
                effortChoices(listOf("low", "custom")),
            )
        }
        UiLanguage.within(UiLanguage.ENGLISH) {
            assertEquals("None", effortLabel("none"))
            assertEquals("Ultra", effortLabel("ultra"))
            assertEquals("Max", effortLabel("max"))
        }
    }
}
