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
                compactions = 1,
                model = "Opus 5.5",
                appliedEffort = "high",
            )

        UiLanguage.within(UiLanguage.SOURCE) {
            assertEquals(
                listOf("Opus 5.5 · 思考 高", "已压缩 1 次"),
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
                listOf("估算值"),
                contextNotes(
                    UsageView(
                        context = "10K",
                        contextKnown = true,
                        contextEstimated = true,
                    ),
                ),
            )
            assertEquals(
                listOf("已压缩 2 次"),
                contextNotes(
                    UsageView(
                        context = "100K",
                        contextKnown = true,
                        compactions = 2,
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
                listOf("Opus 5.5 · High effort", "Compacted once"),
                contextNotes(typical),
            )
            assertEquals(listOf("Shown after first turn"), contextNotes(UsageView()))
            assertEquals(
                listOf("Estimated", "Compacted 2 times"),
                contextNotes(
                    UsageView(
                        context = "10K",
                        contextKnown = true,
                        contextEstimated = true,
                        compactions = 2,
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
    fun turnHeaderAndTruncationNoteFormatInFlightAndTruncatedList() {
        UiLanguage.within(UiLanguage.SOURCE) {
            assertEquals("第 56 轮 · 进行中", turnHeader(UsageTurnView(n = 56, inFlight = true)))
            assertEquals(
                "第 56 轮 · 进行中 · 12 秒",
                turnHeader(UsageTurnView(n = 56, inFlight = true, duration = "12 秒")),
            )
            assertEquals("第 3 轮 · 5 秒", turnHeader(UsageTurnView(n = 3, duration = "5 秒")))
            assertEquals(
                "仅显示最近 50 轮，共 56 轮",
                turnsTruncatedNote(
                    UsageView(turnCount = 56, turns = List(50) { UsageTurnView(n = it + 7) }),
                ),
            )
            assertEquals(
                "",
                turnsTruncatedNote(
                    UsageView(turnCount = 3, turns = List(3) { UsageTurnView(n = it + 1) }),
                ),
            )
        }

        UiLanguage.within(UiLanguage.ENGLISH) {
            assertEquals(
                "Turn 56 · In progress",
                turnHeader(UsageTurnView(n = 56, inFlight = true)),
            )
            assertEquals(
                "Showing latest 50 of 56 turns",
                turnsTruncatedNote(
                    UsageView(turnCount = 56, turns = List(50) { UsageTurnView(n = it + 7) }),
                ),
            )
        }
    }

    @Test
    fun ordinaryEffortsExcludeCodexModes() {
        assertEquals(
            listOf("none", "low", "medium", "high", "xhigh", "max"),
            EffortLevels.map { it.first },
        )
        assertEquals(
            listOf("low", "medium", "high", "xhigh", "max"),
            defaultEffortLevels(Harnesses.CODEX).map { it.first },
        )
        assertEquals(
            listOf("low", "medium", "high", "xhigh"),
            defaultEffortLevels(Harnesses.AGY).map { it.first },
        )
        assertEquals(
            listOf("none", "medium"),
            filterEffortLevels(listOf("ultra", "medium", "none")).map { it.first },
        )
        UiLanguage.within(UiLanguage.SOURCE) {
            assertEquals("不思考", effortLabel("none"))
            assertEquals("ultra", effortLabel("ultra"))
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
            assertEquals("persistent", effortLabel("persistent"))
            assertEquals("Max", effortLabel("max"))
        }
    }
}
