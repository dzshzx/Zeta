package com.dzshzx.zeta.ui.chat

import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import androidx.compose.ui.test.assertIsDisplayed
import androidx.compose.ui.test.hasScrollToIndexAction
import androidx.compose.ui.test.hasText
import androidx.compose.ui.test.onAllNodesWithText
import androidx.compose.ui.test.onNodeWithContentDescription
import androidx.compose.ui.test.onNodeWithText
import androidx.compose.ui.test.performClick
import androidx.compose.ui.test.performScrollTo
import androidx.compose.ui.test.performScrollToNode
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.dp
import com.dzshzx.zeta.core.Compaction
import com.dzshzx.zeta.core.NoticeCode
import com.dzshzx.zeta.core.NoticeDetailData
import com.dzshzx.zeta.core.NoticeItem
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.ui.ComposeUiTest
import com.dzshzx.zeta.ui.app.ZetaTheme
import java.util.concurrent.atomic.AtomicInteger
import kotlinx.coroutines.CompletableDeferred
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Test
import org.robolectric.annotation.Config
import top.yukonga.miuix.kmp.basic.Scaffold

class CompactionSheetTest : ComposeUiTest() {
    @Test
    fun mergeCompactionMetadataPrefersDetailAndGuardsSystemPromptFlag() {
        val merged =
            mergeCompactionMetadata(
                initial =
                    Compaction(
                        trigger = "auto",
                        preTokens = 90_000L,
                        postTokens = null,
                        postTokensExcludesSystem = true,
                        coveredTurns = 3,
                    ),
                detail =
                    NoticeDetailData(
                        available = true,
                        trigger = "",
                        preTokens = null,
                        postTokens = 14_200L,
                        postTokensExcludesSystem = true,
                        coveredTurns = 5,
                    ),
            )
        assertEquals("auto", merged.trigger)
        assertEquals(90_000L, merged.preTokens)
        assertEquals(14_200L, merged.postTokens)
        assertTrue(merged.postTokensExcludesSystem)
        assertEquals(5, merged.coveredTurns)
        assertTrue(merged.hasAnyStat)

        val noPost =
            mergeCompactionMetadata(
                initial = Compaction(preTokens = 50_000L, postTokensExcludesSystem = true),
                detail = null,
            )
        assertFalse(noPost.postTokensExcludesSystem)

        val legacy = mergeCompactionMetadata(initial = null, detail = null)
        assertFalse(legacy.hasAnyStat)
    }

    @Test
    fun lazyLoadsSummaryMarkdownShowsStatsAndTruncationNote() {
        val gate = CompletableDeferred<NoticeDetailData?>()
        val calls = AtomicInteger(0)
        val notice =
            NoticeItem(
                id = "n-1",
                text = "上下文已压缩",
                error = false,
                code = NoticeCode.COMPACTED,
                compaction =
                    Compaction(
                        trigger = "manual",
                        preTokens = 112_000L,
                        postTokens = 21_500L,
                        postTokensExcludesSystem = true,
                        coveredTurns = 4,
                        hasSummary = true,
                    ),
            )

        compose.setContent {
            ZetaTheme {
                Scaffold {
                    CompactionSheet(
                        notice = notice,
                        loadDetail = { id ->
                            assertEquals("n-1", id)
                            calls.incrementAndGet()
                            gate.await()
                        },
                        onDismissRequest = {},
                    )
                }
            }
        }
        compose.waitForIdle()

        // Shows stats immediately and loading placeholder while notice.detail is in flight.
        compose.onNodeWithText(Strings.compactionTriggerManual()).assertIsDisplayed()
        compose.onNodeWithText(Strings.composerTurnCount(4)).assertIsDisplayed()
        compose.onNodeWithText("112K").assertIsDisplayed()
        compose.onNodeWithText("21.5K").assertIsDisplayed()
        compose.onNodeWithText(Strings.compactionPostExcludesSystem()).assertIsDisplayed()
        compose.onNodeWithText(Strings.compactionSummaryLoading()).assertIsDisplayed()
        assertEquals(1, calls.get())

        gate.complete(
            NoticeDetailData(
                summary = "## Handover\n\n- Fixed **parser** bug",
                available = true,
                truncated = true,
                trigger = "manual",
                preTokens = 112_000L,
                postTokens = 21_500L,
                postTokensExcludesSystem = true,
                coveredTurns = 4,
            ),
        )

        awaitUi(5_000) {
            compose
                .onAllNodesWithText("Fixed parser bug", substring = true)
                .fetchSemanticsNodes()
                .isNotEmpty()
        }
        compose.onNodeWithText("Handover", substring = true).assertIsDisplayed()
        compose.onNodeWithText("Fixed parser bug", substring = true).assertIsDisplayed()
        compose.onNodeWithText(Strings.compactionSummaryTruncated()).assertIsDisplayed()
        compose.onNodeWithContentDescription(Strings.commonCopy()).assertIsDisplayed()
    }

    @Test
    fun legacyRecordWithoutMetadataDegradesSmoothlyWithoutRpc() {
        val calls = AtomicInteger(0)
        val legacyNotice =
            NoticeItem(
                id = "n-legacy",
                text = "上下文已压缩",
                error = false,
                code = NoticeCode.COMPACTED,
                compaction = null,
            )

        compose.setContent {
            ZetaTheme {
                Scaffold {
                    CompactionSheet(
                        notice = legacyNotice,
                        loadDetail = {
                            calls.incrementAndGet()
                            null
                        },
                        onDismissRequest = {},
                    )
                }
            }
        }
        compose.waitForIdle()

        assertEquals(0, calls.get())
        compose.onNodeWithText(Strings.compactionSheetTitle()).assertIsDisplayed()
        compose.onNodeWithText("上下文已压缩").assertIsDisplayed()
        compose.onNodeWithText(Strings.compactionSummaryUnavailable()).assertIsDisplayed()
    }

    @Test
    fun unavailableSummaryFromServerDegradesSmoothlyWithoutError() {
        val calls = AtomicInteger(0)
        val notice =
            NoticeItem(
                id = "n-no-anchor",
                text = "上下文已自动压缩",
                error = false,
                code = NoticeCode.AUTO_COMPACTED,
                compaction =
                    Compaction(
                        trigger = "auto",
                        preTokens = 84_000L,
                        coveredTurns = 2,
                        hasSummary = true,
                    ),
            )

        compose.setContent {
            ZetaTheme {
                Scaffold {
                    CompactionSheet(
                        notice = notice,
                        loadDetail = {
                            calls.incrementAndGet()
                            NoticeDetailData(
                                summary = "",
                                available = false,
                                trigger = "auto",
                                preTokens = 84_000L,
                                coveredTurns = 2,
                            )
                        },
                        onDismissRequest = {},
                    )
                }
            }
        }

        awaitUi(5_000) {
            compose
                .onAllNodesWithText(Strings.compactionSummaryUnavailable())
                .fetchSemanticsNodes()
                .isNotEmpty()
        }
        assertEquals(1, calls.get())
        compose.onNodeWithText("84K").assertIsDisplayed()
        compose.onNodeWithText(Strings.composerTurnCount(2)).assertIsDisplayed()
        assertEquals(
            0,
            compose
                .onAllNodesWithText(Strings.compactionSummaryLoadFailed())
                .fetchSemanticsNodes()
                .size,
        )
    }

    @Test
    fun rpcFailureShowsErrorAndRetryRecoversSummary() {
        val calls = AtomicInteger(0)
        val notice =
            NoticeItem(
                id = "n-retry",
                text = "上下文已压缩",
                error = false,
                code = NoticeCode.COMPACTED,
                compaction = Compaction(trigger = "manual", hasSummary = true),
            )

        compose.setContent {
            ZetaTheme {
                Scaffold {
                    CompactionSheet(
                        notice = notice,
                        loadDetail = {
                            if (calls.incrementAndGet() == 1) null
                            else
                                NoticeDetailData(
                                    summary = "Recovered summary body",
                                    available = true,
                                )
                        },
                        onDismissRequest = {},
                    )
                }
            }
        }

        awaitUi(5_000) {
            compose
                .onAllNodesWithText(Strings.compactionSummaryLoadFailed())
                .fetchSemanticsNodes()
                .isNotEmpty()
        }
        compose.onNodeWithText(Strings.commonRetry()).assertIsDisplayed().performClick()

        awaitUi(5_000) {
            compose
                .onAllNodesWithText("Recovered summary body", substring = true)
                .fetchSemanticsNodes()
                .isNotEmpty()
        }
        assertEquals(2, calls.get())
    }

    @Test
    fun switchingNoticePreventsCrossBoundarySummaryMixup() {
        val firstGate = CompletableDeferred<NoticeDetailData?>()
        val firstNotice =
            NoticeItem(
                id = "n-first",
                text = "第一次压缩",
                error = false,
                code = NoticeCode.COMPACTED,
                compaction = Compaction(trigger = "auto", coveredTurns = 2, hasSummary = true),
            )
        val secondNotice =
            NoticeItem(
                id = "n-second",
                text = "第二次压缩",
                error = false,
                code = NoticeCode.COMPACTED,
                compaction = Compaction(trigger = "manual", coveredTurns = 5, hasSummary = true),
            )
        var current by mutableStateOf<NoticeItem?>(firstNotice)

        compose.setContent {
            ZetaTheme {
                Scaffold {
                    CompactionSheet(
                        notice = current,
                        loadDetail = { id ->
                            if (id == "n-first") firstGate.await()
                            else
                                NoticeDetailData(
                                    summary = "Second compaction summary only",
                                    available = true,
                                )
                        },
                        onDismissRequest = {},
                    )
                }
            }
        }
        compose.waitForIdle()

        // Switch to second compaction while first is still loading.
        current = secondNotice
        firstGate.complete(NoticeDetailData(summary = "Stale first summary", available = true))

        awaitUi(5_000) {
            compose
                .onAllNodesWithText("Second compaction summary only", substring = true)
                .fetchSemanticsNodes()
                .isNotEmpty()
        }
        assertEquals(
            0,
            compose
                .onAllNodesWithText("Stale first summary", substring = true)
                .fetchSemanticsNodes()
                .size,
        )
    }

    @Test
    fun longSummaryScrollsAndKeepsTruncationNoteVisible() {
        val longSummary =
            (1..80).joinToString("\n\n") { "### Section $it\n\nSummary body line for item $it." }
        val notice =
            NoticeItem(
                id = "n-long",
                text = "上下文已压缩",
                error = false,
                code = NoticeCode.COMPACTED,
                compaction =
                    Compaction(
                        trigger = "manual",
                        preTokens = 120_000L,
                        postTokens = 24_000L,
                        coveredTurns = 6,
                        hasSummary = true,
                    ),
            )

        compose.setContent {
            ZetaTheme {
                Scaffold {
                    CompactionSheet(
                        notice = notice,
                        loadDetail = {
                            NoticeDetailData(
                                summary = longSummary,
                                available = true,
                                truncated = true,
                                trigger = "manual",
                                preTokens = 120_000L,
                                postTokens = 24_000L,
                                coveredTurns = 6,
                            )
                        },
                        onDismissRequest = {},
                    )
                }
            }
        }

        awaitUi(5_000) {
            compose
                .onAllNodesWithText("Section 1", substring = true)
                .fetchSemanticsNodes()
                .isNotEmpty()
        }
        compose.onNodeWithText(Strings.compactionTriggerManual()).assertIsDisplayed()
        compose.onNodeWithText(Strings.compactionSummaryTruncated()).assertIsDisplayed()
        compose.onNodeWithText("Section 80", substring = true).assertDoesNotExist()

        compose
            .onNode(hasScrollToIndexAction())
            .performScrollToNode(hasText("Section 80", substring = true))
        compose.waitForIdle()
        compose.onNodeWithText("Section 80", substring = true).assertIsDisplayed()
        compose.onNodeWithText(Strings.compactionSummaryTruncated()).assertIsDisplayed()
    }

    @Test
    fun outerScrollDecisionHandlesCompactViewportLargeFontAndMissingSummary() {
        // 正常竖屏且摘要区空间充足：走内层虚拟化滚动，不启外层滚动
        assertFalse(
            shouldUseCompactionOuterScroll(
                hasSummaryBody = true,
                availableHeight = 590.dp,
                statsHeight = 140.dp,
            ),
        )
        // 无摘要正文（加载/失败/不可用）：始终允许外层滚动防裁切
        assertTrue(
            shouldUseCompactionOuterScroll(
                hasSummaryBody = false,
                availableHeight = 590.dp,
                statsHeight = 140.dp,
            ),
        )
        // 横屏短视口：启用外层滚动并给摘要区有界高度
        assertTrue(
            shouldUseCompactionOuterScroll(
                hasSummaryBody = true,
                availableHeight = 320.dp,
                statsHeight = 110.dp,
            ),
        )
        assertEquals(208.dp, compactionBoundedSummaryMaxHeight(320.dp))
        // 竖屏大字体把统计卡撑高，剩余不足 200dp：切换外层滚动
        assertTrue(
            shouldUseCompactionOuterScroll(
                hasSummaryBody = true,
                availableHeight = 520.dp,
                statsHeight = 340.dp,
            ),
        )
        assertEquals(260.dp, compactionBoundedSummaryMaxHeight(Dp.Infinity))
    }

    @Test
    @Config(qualifiers = "w817dp-h360dp-land-520dpi")
    fun landscapeCompactViewportScrollsOuterSheetAndKeepsLongSummaryAccessible() {
        val longSummary =
            (1..40).joinToString("\n\n") { "### LandSection $it\n\nLandscape summary item $it." }
        val notice =
            NoticeItem(
                id = "n-land",
                text = "上下文已压缩",
                error = false,
                code = NoticeCode.COMPACTED,
                compaction =
                    Compaction(
                        trigger = "auto",
                        preTokens = 100_000L,
                        postTokens = 20_000L,
                        postTokensExcludesSystem = true,
                        coveredTurns = 8,
                        hasSummary = true,
                    ),
            )
        compose.setContent {
            ZetaTheme {
                Scaffold {
                    CompactionSheet(
                        notice = notice,
                        loadDetail = {
                            NoticeDetailData(
                                summary = longSummary,
                                available = true,
                                truncated = true,
                                trigger = "auto",
                                preTokens = 100_000L,
                                postTokens = 20_000L,
                                postTokensExcludesSystem = true,
                                coveredTurns = 8,
                            )
                        },
                        onDismissRequest = {},
                    )
                }
            }
        }
        awaitUi(5_000) {
            compose
                .onAllNodesWithText("LandSection 1", substring = true)
                .fetchSemanticsNodes()
                .isNotEmpty()
        }
        // 外层可滚到摘要截断提示，内层 LazyColumn 可虚拟化滚到末段而不崩不裁切
        compose.onNodeWithText("LandSection 40", substring = true).assertDoesNotExist()
        compose
            .onNode(hasScrollToIndexAction())
            .performScrollToNode(hasText("LandSection 40", substring = true))
        compose.waitForIdle()
        compose.onNodeWithText("LandSection 40", substring = true).assertExists()
        compose.onNodeWithText(Strings.compactionSummaryTruncated()).performScrollTo()
        compose.waitForIdle()
        compose.onNodeWithText(Strings.compactionSummaryTruncated()).assertIsDisplayed()
    }
}
