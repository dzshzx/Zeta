package com.dzshzx.zeta.ui.chat

import android.content.ClipboardManager
import android.content.Context
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.semantics.SemanticsProperties
import androidx.compose.ui.semantics.getOrNull
import androidx.compose.ui.test.assertIsDisplayed
import androidx.compose.ui.test.assertIsNotEnabled
import androidx.compose.ui.test.hasContentDescription
import androidx.compose.ui.test.hasText
import androidx.compose.ui.test.onAllNodesWithText
import androidx.compose.ui.test.onNodeWithContentDescription
import androidx.compose.ui.test.onNodeWithTag
import androidx.compose.ui.test.onNodeWithText
import androidx.compose.ui.test.performClick
import com.dzshzx.zeta.core.AnswerItem
import com.dzshzx.zeta.core.DiffHunk
import com.dzshzx.zeta.core.DiffKind
import com.dzshzx.zeta.core.DiffLine
import com.dzshzx.zeta.core.FileDiff
import com.dzshzx.zeta.core.ToolTerminalBlock
import com.dzshzx.zeta.core.UserItem
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.ui.ComposeUiTest
import com.dzshzx.zeta.ui.Fixtures
import com.dzshzx.zeta.ui.Fixtures.showChat
import com.dzshzx.zeta.ui.app.ZetaTheme
import com.dzshzx.zeta.ui.components.ProvideAppModules
import com.dzshzx.zeta.ui.markdown.CODE_LINE_GUTTER_TAG
import com.dzshzx.zeta.ui.markdown.LocalOpenMathFullScreen
import com.dzshzx.zeta.ui.markdown.LocalOpenTableFullScreen
import com.dzshzx.zeta.ui.markdown.MarkdownMath
import com.dzshzx.zeta.ui.markdown.MarkdownTable
import com.dzshzx.zeta.ui.markdown.MarkdownTone
import com.dzshzx.zeta.ui.markdown.MathEngine
import com.dzshzx.zeta.ui.markdown.MathLayout
import com.dzshzx.zeta.ui.markdown.MathTypesetter
import com.dzshzx.zeta.ui.markdown.RaTeXMathEngine
import com.dzshzx.zeta.ui.markdown.StaticMarkdown
import com.dzshzx.zeta.ui.markdown.StreamingGfmParserSession
import com.dzshzx.zeta.ui.markdown.SyntaxPalette
import com.dzshzx.zeta.ui.markdown.TestInlineStyle
import com.dzshzx.zeta.ui.markdown.buildVirtualizedMarkdown
import com.dzshzx.zeta.ui.markdown.rememberMarkdownStyle
import com.dzshzx.zeta.ui.markdown.staticMarkdownDocumentCache
import org.junit.After
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNotNull
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test

class Pr09MarkdownDiffUiTest : ComposeUiTest() {
    @After
    fun restoreMathEngine() {
        MathTypesetter.engine = RaTeXMathEngine
    }

    private val testSyntaxPalette =
        SyntaxPalette(
            keyword = Color(0xFF8E24AA),
            string = Color(0xFF2E7D32),
            comment = Color(0xFF6B7280),
            number = Color(0xFFC25E00),
            type = Color(0xFF0B63CE),
            function = Color(0xFF00796B),
            annotation = Color(0xFF9A6700),
        )

    private val testDiffPalette =
        DiffPalette(
            added = Color(0xFF2E7D32),
            removed = Color(0xFFC62828),
            addedBackground = Color(0x2034A853),
            removedBackground = Color(0x20C62828),
            addedWordBackground = Color(0x5034A853),
            removedWordBackground = Color(0x50C62828),
            number = Color(0xFF666666),
            text = Color(0xFF111111),
            gap = Color(0x10000000),
        )

    @Test
    fun diffWordHighlightCombinesSyntaxForegroundAndWordBackgroundContinuously() {
        val lines =
            listOf(
                DiffLine(DiffKind.Context, "fun calc(x: Int): Int {", oldLine = 1, newLine = 1),
                DiffLine(
                    DiffKind.Removed,
                    "    val oldTotal = x + 10",
                    oldLine = 2,
                    newLine = null,
                ),
                DiffLine(DiffKind.Added, "    val newTotal = x + 42", oldLine = null, newLine = 2),
                DiffLine(DiffKind.Context, "}", oldLine = 3, newLine = 3),
            )
        val highlighted =
            highlightDiffHunkLines(
                lines = lines,
                filePath = "src/Calc.kt",
                syntaxPalette = testSyntaxPalette,
                diffPalette = testDiffPalette,
            )
        assertEquals(4, highlighted.size)

        val removed = highlighted[1]
        val added = highlighted[2]
        // 语法前景色生效（val -> keyword, 10/42 -> number）
        assertTrue(removed.spanStyles.any { it.item.color == testSyntaxPalette.keyword })
        assertTrue(added.spanStyles.any { it.item.color == testSyntaxPalette.keyword })
        assertTrue(added.spanStyles.any { it.item.color == testSyntaxPalette.number })

        // 词级行内 Diff 底色精确命中变更词 oldTotal / newTotal 与 10 / 42，不覆盖未变词 val / x
        val oldWordStart = removed.text.indexOf("oldTotal")
        assertTrue(
            removed.spanStyles.any {
                it.item.background == testDiffPalette.removedWordBackground &&
                    oldWordStart in it.start until it.end
            },
        )
        val newWordStart = added.text.indexOf("newTotal")
        assertTrue(
            added.spanStyles.any {
                it.item.background == testDiffPalette.addedWordBackground &&
                    newWordStart in it.start until it.end
            },
        )
        val valStart = added.text.indexOf("val")
        assertFalse(
            "未改动关键词 val 不应叠加词级差异底色",
            added.spanStyles.any {
                it.item.background == testDiffPalette.addedWordBackground &&
                    valStart in it.start until it.end
            },
        )
    }

    @Test
    fun diffWordHighlightCacheHitsAcrossPalettesAndUnequalPairingMatchesReference() {
        resetDiffHunkCacheForTest()
        val lines =
            listOf(
                DiffLine(DiffKind.Context, "fun compute(a: Int, b: Int): Int {", 1, 1),
                DiffLine(DiffKind.Removed, "    val alpha = foo(a, b) + 1", oldLine = 2),
                DiffLine(DiffKind.Removed, "    val tempUnused = 999", oldLine = 3),
                DiffLine(DiffKind.Added, "    val alpha = bar(a, b) + 2", newLine = 2),
                DiffLine(DiffKind.Added, "    val extra = computeExtra()", newLine = 3),
                DiffLine(DiffKind.Added, "    val beta = alpha * 3", newLine = 4),
                DiffLine(DiffKind.Context, "}", 4, 5),
            )
        val first =
            highlightDiffHunkLines(
                lines = lines,
                filePath = "src/Compute.kt",
                syntaxPalette = testSyntaxPalette,
                diffPalette = testDiffPalette,
            )
        assertEquals(0L, diffHunkCacheHitCountForTest())

        // 相同内容换用另一套配色仍应命中主题解耦 LRU 缓存，且输出应用新配色
        val altDiffPalette =
            DiffPalette(
                added = testDiffPalette.added,
                removed = testDiffPalette.removed,
                addedBackground = testDiffPalette.addedBackground,
                removedBackground = testDiffPalette.removedBackground,
                addedWordBackground = Color(0x6600AA00),
                removedWordBackground = Color(0x66AA0000),
                number = testDiffPalette.number,
                text = testDiffPalette.text,
                gap = testDiffPalette.gap,
            )
        val second =
            highlightDiffHunkLines(
                lines = lines,
                filePath = "src/Compute.kt",
                syntaxPalette = testSyntaxPalette,
                diffPalette = altDiffPalette,
            )
        assertEquals(1L, diffHunkCacheHitCountForTest())
        assertEquals(first.map { it.text }, second.map { it.text })

        val addedRange =
            second[3].spanStyles.filter { it.item.background == altDiffPalette.addedWordBackground }
        val removedRange =
            second[1].spanStyles.filter {
                it.item.background == altDiffPalette.removedWordBackground
            }
        assertTrue(
            "胜出配对行 foo/bar 与 1/2 应有词级底色",
            removedRange.isNotEmpty() && addedRange.isNotEmpty(),
        )
        assertTrue(
            "removed 行 foo 应命中词级底色",
            removedRange.any { second[1].text.substring(it.start, it.end).contains("foo") },
        )
        assertTrue(
            "added 行 bar 应命中词级底色",
            addedRange.any { second[3].text.substring(it.start, it.end).contains("bar") },
        )
    }

    @Test
    fun diffWordHighlightUnequalBlockTieBreakMatchesOriginal2DExpectation() {
        // 两条候选新增行与旧行相似度完全相同（各改一个等长词），按原算法 (>= 胜出覆盖) 应匹配后者
        val lines =
            listOf(
                DiffLine(DiffKind.Removed, "    val result = callOne(x, y)", oldLine = 1),
                DiffLine(DiffKind.Added, "    val result = callTwo(x, y)", newLine = 1),
                DiffLine(DiffKind.Added, "    val result = callSix(x, y)", newLine = 2),
            )
        val ranges = computeHunkWordDiffRanges(lines)
        assertTrue("旧行应产出词级差异区间", ranges[0].isNotEmpty())
        assertTrue("较早的等相似度候选行不应被配对", ranges[1].isEmpty())
        assertTrue("较晚的等相似度候选行应按原 >= 规则胜出", ranges[2].isNotEmpty())
        val changedInWinner = ranges[2].joinToString("|") { lines[2].text.substring(it) }
        assertEquals("callSix", changedInWinner)
    }

    @Test
    fun hunkGapExpandsInStepsAndFlushesWhenUnderThreshold() {
        val h1 = DiffHunk(listOf(DiffLine(DiffKind.Context, "line 1", oldLine = 1, newLine = 1)))
        val h2 = DiffHunk(listOf(DiffLine(DiffKind.Context, "line 42", oldLine = 42, newLine = 42)))
        val range = hunkGapRange(h1, h2, numbered = true, gapId = "g1")
        assertNotNull(range)
        assertEquals(2, range!!.startLine)
        assertEquals(41, range.endLine)
        assertEquals(40, range.count)

        val source = (1..50).map { "src line $it" }
        val (firstBatch, rest1) = expandGapFromSource(range, source)
        assertEquals(HUNK_GAP_EXPAND_STEP, firstBatch.size)
        assertEquals(2, firstBatch.first().newLine)
        assertEquals("src line 2", firstBatch.first().text)
        assertNotNull(rest1)
        assertEquals(25, rest1!!.count)

        // 剩余 <= 25 行时一次全部展开完毕
        val (secondBatch, rest2) = expandGapFromSource(rest1, source)
        assertEquals(25, secondBatch.size)
        assertEquals(41, secondBatch.last().newLine)
        assertNull(rest2)
    }

    @Test
    fun clickingExpandableHunkGapInDiffPreviewPageSplicesContextLines() {
        val diff =
            FileDiff(
                created = false,
                path = "src/Sample.kt",
                numbered = true,
                hunks =
                    listOf(
                        DiffHunk(
                            listOf(
                                DiffLine(DiffKind.Context, "fun a() {}", oldLine = 1, newLine = 1),
                            ),
                        ),
                        DiffHunk(
                            listOf(
                                DiffLine(DiffKind.Added, "fun b() {}", oldLine = null, newLine = 8),
                            ),
                        ),
                    ),
            )
        val fakeSource = (1..10).map { "    val contextLine$it = $it" }

        compose.setContent {
            CompositionLocalProvider(LocalDiffContextLoader provides { _, _ -> fakeSource }) {
                ZetaTheme(darkTheme = false) { DiffPreviewPage(diff = diff, onBack = {}) }
            }
        }
        compose.waitForIdle()
        compose.onNodeWithText(Strings.chatUnchangedLines(6)).assertIsDisplayed().performClick()
        awaitNodes(hasText("val contextLine2 = 2", substring = true))
        compose.onNodeWithText("val contextLine7 = 7", substring = true).assertIsDisplayed()
        compose.onNodeWithText(Strings.chatUnchangedLines(6)).assertDoesNotExist()
        // 展开上下文后 DiffJumpBar 仍保持精准 2 处计数与上下跳转按钮
        compose.onNodeWithText(Strings.chatDiffPrevious()).assertIsDisplayed()
        compose.onNodeWithText(Strings.chatDiffNext()).assertIsDisplayed()
        compose.onNodeWithText("fun b() {}", substring = true).assertIsDisplayed()
    }

    @Test
    fun diffJumpBarStartsStayInSyncAfterPartialAndFullHunkGapExpansion() {
        val diff =
            FileDiff(
                created = false,
                path = "src/Long.kt",
                numbered = true,
                hunks =
                    listOf(
                        DiffHunk(
                            listOf(
                                DiffLine(DiffKind.Context, "l1", oldLine = 1, newLine = 1),
                                DiffLine(DiffKind.Added, "l2", oldLine = null, newLine = 2),
                            ),
                        ),
                        DiffHunk(
                            listOf(
                                DiffLine(DiffKind.Added, "l43", oldLine = null, newLine = 43),
                            ),
                        ),
                        DiffHunk(
                            listOf(
                                DiffLine(DiffKind.Added, "l50", oldLine = null, newLine = 50),
                            ),
                        ),
                    ),
            )
        val page = diffPageRows(diff)
        assertEquals(listOf(0, 3, 5), page.starts)
        val gap1 = page.gapRanges[2]!!
        val gap2 = page.gapRanges[4]!!
        val expander =
            DiffContextExpander(
                canLoad = true,
                loadLines = { null },
                scope =
                    kotlinx.coroutines.CoroutineScope(kotlinx.coroutines.Dispatchers.Unconfined),
            )
        val highlights =
            diff.hunks.map { hunk ->
                highlightDiffHunkLines(hunk.lines, diff.path, testSyntaxPalette, testDiffPalette)
            }

        // 初始态与 page.starts 一致
        assertEquals(listOf(0, 3, 5), computeRenderedDiffStarts(page, expander))

        // 第 1 处间隙（40 行）展开 15 行（仍保留剩余 25 行分隔条）：hunk1 与 hunk2 均后移 +15
        val source = (1..60).map { "ctx $it" }
        val (batch1, rest1) = expandGapFromSource(gap1, source)
        expander.expandedByGapId[gap1.gapId] = batch1
        expander.remainingByGapId[gap1.gapId] = rest1
        val partialStarts = computeRenderedDiffStarts(page, expander)
        val partialRendered =
            assembleRenderedDiffPage(
                page = page,
                hunkHighlights = highlights,
                expander = expander,
                highlightExpanded = { _, expanded ->
                    highlightDiffHunkLines(expanded, diff.path, testSyntaxPalette, testDiffPalette)
                },
            )
        assertEquals(listOf(0, 18, 20), partialStarts)
        assertEquals(partialStarts, partialRendered.hunkStarts)
        assertEquals(
            "l43",
            (partialRendered.rows[partialStarts[1]] as RenderedDiffRow.CodeLine).line.text,
        )
        assertEquals(
            "l50",
            (partialRendered.rows[partialStarts[2]] as RenderedDiffRow.CodeLine).line.text,
        )

        // 第 1 处剩余 25 行全展开完毕（原 GapBar 移除，共新增 40 行 - 1 个 GapBar = +39），第 2 处 6 行也全展开（+5）
        val (batch2, rest2) = expandGapFromSource(rest1!!, source)
        expander.expandedByGapId[gap1.gapId] = batch1 + batch2
        expander.remainingByGapId[gap1.gapId] = rest2
        val (batchGap2, restGap2) = expandGapFromSource(gap2, source)
        expander.expandedByGapId[gap2.gapId] = batchGap2
        expander.remainingByGapId[gap2.gapId] = restGap2
        val fullStarts = computeRenderedDiffStarts(page, expander)
        val fullRendered =
            assembleRenderedDiffPage(
                page = page,
                hunkHighlights = highlights,
                expander = expander,
                highlightExpanded = { _, expanded ->
                    highlightDiffHunkLines(expanded, diff.path, testSyntaxPalette, testDiffPalette)
                },
            )
        assertEquals(listOf(0, 42, 49), fullStarts)
        assertEquals(fullStarts, fullRendered.hunkStarts)
        assertEquals(
            "l43",
            (fullRendered.rows[fullStarts[1]] as RenderedDiffRow.CodeLine).line.text,
        )
        assertEquals(
            "l50",
            (fullRendered.rows[fullStarts[2]] as RenderedDiffRow.CodeLine).line.text,
        )
    }

    @Test
    fun codeBlockInWrapModeRendersFixedGutterAndCopiesCleanSource() {
        val code = buildString {
            append("fun demo() {\n")
            for (i in 1..12) {
                append("    val longIndented$i = \"wrapped-segment-alpha-beta-$i\"\n")
            }
            append("}")
        }
        val clipboard = app.getSystemService(Context.CLIPBOARD_SERVICE) as ClipboardManager
        compose.setContent {
            ZetaTheme(darkTheme = false) {
                StaticMarkdown("```kotlin\n$code\n```", MarkdownTone.Answer)
            }
        }
        awaitNodes(hasContentDescription(Strings.markdownCopyCode()))
        compose.waitForIdle()
        compose.onNodeWithTag(CODE_LINE_GUTTER_TAG).assertIsDisplayed()
        compose.onNodeWithContentDescription(Strings.markdownCopyCode()).performClick()
        assertEquals(code, clipboard.primaryClip?.getItemAt(0)?.text?.toString())
    }

    @Test
    fun diffPreviewEmbedRendersColoredPreviewCapsLinesAndTriggersOpenFull() {
        val longLines =
            (1..30).map { i ->
                if (i % 2 == 0) DiffLine(DiffKind.Added, "    val added$i = $i", newLine = i)
                else DiffLine(DiffKind.Removed, "    val removed$i = $i", oldLine = i)
            }
        val diff =
            FileDiff(
                created = false,
                path = "src/Approval.kt",
                numbered = true,
                hunks = listOf(DiffHunk(longLines)),
            )
        var openedFull = false
        compose.setContent {
            ZetaTheme(darkTheme = false) {
                DiffPreviewEmbed(
                    diff = diff,
                    maxLines = 10,
                    onOpenFull = { openedFull = true },
                )
            }
        }
        compose.waitForIdle()
        compose.onNodeWithText("src/Approval.kt").assertIsDisplayed()
        compose.onNodeWithText(Strings.chatViewFullDiff()).assertIsDisplayed().performClick()
        assertTrue(openedFull)
    }

    @Test
    fun multiFileDiffPageSwitchesTabsAndPreservesScrollAcrossSwitch() {
        val alphaHunks =
            (0 until 3).map { h ->
                DiffHunk(
                    (1..20).map { i ->
                        val lineNo = h * 40 + i
                        if (i == 1)
                            DiffLine(DiffKind.Added, "val alphaHunk$h = $lineNo", newLine = lineNo)
                        else
                            DiffLine(
                                DiffKind.Context,
                                "val alphaPad_${h}_$i = $i",
                                oldLine = lineNo,
                                newLine = lineNo,
                            )
                    },
                )
            }
        val diff1 =
            FileDiff(
                created = false,
                path = "src/Alpha.kt",
                numbered = true,
                hunks = alphaHunks,
            )
        val diff2 =
            FileDiff(
                created = false,
                path = "src/Beta.kt",
                numbered = true,
                hunks =
                    listOf(DiffHunk(listOf(DiffLine(DiffKind.Added, "val beta = 2", newLine = 1)))),
            )
        compose.setContent {
            ZetaTheme(darkTheme = false) {
                MultiFileDiffPage(
                    target = MultiFileDiffTarget(listOf(diff1, diff2), initialIndex = 0),
                    onBack = {},
                )
            }
        }
        compose.waitForIdle()
        compose.onNodeWithText("val alphaHunk0", substring = true).assertIsDisplayed()
        compose.onNodeWithTag("diff_hunk_pos").assertIsDisplayed()
        // 跳转到第 2 处改动，记录底栏当前显示的 hunk 进度文案
        compose.onNodeWithTag("diff_next_hunk").performClick()
        compose.waitForIdle()
        val posBeforeSwitch =
            compose
                .onNodeWithTag("diff_hunk_pos")
                .fetchSemanticsNode()
                .config
                .getOrNull(SemanticsProperties.Text)
                ?.joinToString("")
                .orEmpty()
        assertFalse("点击下一处后进度应离开 1 / 3，实际为 $posBeforeSwitch", posBeforeSwitch == "1 / 3")

        // 切到只有 1 处改动的 Beta.kt：顶部标签切换生效，底部三槽位保持显示且按钮置灰
        compose.onNodeWithTag("diff_file_tab_1").performClick()
        compose.waitForIdle()
        compose.onNodeWithText("val beta = 2", substring = true).assertIsDisplayed()
        compose.onNodeWithTag("diff_jump_bar").assertIsDisplayed()
        compose.onNodeWithTag("diff_prev_hunk").assertIsNotEnabled()
        compose.onNodeWithTag("diff_next_hunk").assertIsNotEnabled()
        assertEquals(
            "1 / 1",
            compose
                .onNodeWithTag("diff_hunk_pos")
                .fetchSemanticsNode()
                .config
                .getOrNull(SemanticsProperties.Text)
                ?.joinToString("")
                .orEmpty(),
        )

        // 切回 Alpha.kt：滚动位置与 hunk 进度应保持不重置
        compose.onNodeWithTag("diff_file_tab_0").performClick()
        compose.waitForIdle()
        val posAfterSwitch =
            compose
                .onNodeWithTag("diff_hunk_pos")
                .fetchSemanticsNode()
                .config
                .getOrNull(SemanticsProperties.Text)
                ?.joinToString("")
                .orEmpty()
        assertEquals("切回原文件后 hunk 进度应保持不变", posBeforeSwitch, posAfterSwitch)
    }

    @Test
    fun multiFileDiffSummaryRowRendersInsideWorkTimelineAndOpensMultiDiff() {
        val diff1 =
            FileDiff(
                created = false,
                path = "src/Alpha.kt",
                numbered = true,
                hunks =
                    listOf(
                        DiffHunk(
                            listOf(
                                DiffLine(DiffKind.Added, "val a = 1", newLine = 1),
                                DiffLine(DiffKind.Removed, "val a = 0", oldLine = 1),
                            ),
                        ),
                    ),
            )
        val diff2 =
            FileDiff(
                created = false,
                path = "src/Beta.kt",
                numbered = true,
                hunks =
                    listOf(DiffHunk(listOf(DiffLine(DiffKind.Added, "val b = 2", newLine = 1)))),
            )
        lateinit var host: FilePreviewHostState
        compose.setContent {
            ZetaTheme(darkTheme = false) {
                host = rememberFilePreviewHost("test-host")
                CompositionLocalProvider(LocalFilePreviewHost provides host) {
                    WorkTimeline(
                        steps = emptyList(),
                        folds = rememberWorkFolds("w1"),
                        onOpenSubagent = null,
                        liveThinking = null,
                        header = {
                            MultiFileDiffSummaryRow(
                                diffs = listOf(diff1, diff2),
                                showCounts = true,
                            )
                        },
                    )
                }
            }
        }
        compose.waitForIdle()
        compose.onNodeWithTag("diff_multi_summary").assertIsDisplayed()
        compose.onNodeWithText(Strings.chatViewAllDiffs(2)).assertIsDisplayed()
        compose.onNodeWithText("+2").assertIsDisplayed()
        compose.onNodeWithText("−1").assertIsDisplayed()

        compose.onNodeWithTag("diff_multi_summary").performClick()
        compose.waitForIdle()
        assertEquals(listOf(diff1, diff2), host.openMultiDiff?.diffs)
    }

    @Test
    fun terminalFullScreenThresholdAndPageRender() {
        val shortTerm = ToolTerminalBlock("t1", command = "ls", output = "a\nb\n")
        assertFalse(shouldOfferTerminalFullScreen(shortTerm))

        val manyLines = (1..20).joinToString("\n") { "line $it output" }
        val longLinesTerm = ToolTerminalBlock("t2", command = "go test ./...", output = manyLines)
        assertTrue(shouldOfferTerminalFullScreen(longLinesTerm))

        val longCharsTerm = ToolTerminalBlock("t3", command = "cat", output = "x".repeat(1_250))
        assertTrue(shouldOfferTerminalFullScreen(longCharsTerm))

        val truncTerm =
            ToolTerminalBlock("t4", command = "build", output = "short", truncated = true)
        assertTrue(shouldOfferTerminalFullScreen(truncTerm))

        compose.setContent {
            ZetaTheme(darkTheme = false) {
                TerminalFullScreenPage(terminal = longLinesTerm, onBack = {})
            }
        }
        compose.waitForIdle()
        compose.onNodeWithText("go test ./...").assertIsDisplayed()
        compose.onNodeWithText("line 1 output", substring = true).assertIsDisplayed()
    }

    @Test
    fun wideTableAndBlockMathActionStripsAndFullScreenPagesWork() {
        MathTypesetter.engine = MathEngine { _, _ -> MathLayout(28f, 1.2f, 0.4f) }
        val wideTableMd =
            "| Col1 | Col2 | Col3 | Col4 |\n| --- | --- | --- | --- |\n| a1 | b1 | c1 | d1 |\n| a2 | b2 | c2 | d2 |"
        var openedTable by mutableStateOf<MarkdownTable?>(null)
        var openedMath by mutableStateOf<MarkdownMath?>(null)
        var activePage by mutableStateOf("md")
        val clipboard = app.getSystemService(Context.CLIPBOARD_SERVICE) as ClipboardManager

        compose.setContent {
            CompositionLocalProvider(
                LocalOpenTableFullScreen provides { openedTable = it },
                LocalOpenMathFullScreen provides { openedMath = it },
            ) {
                ZetaTheme(darkTheme = false) {
                    when (activePage) {
                        "table" -> TableFullScreenPage(table = openedTable!!, onBack = {})
                        "math" -> MathFullScreenPage(math = openedMath!!, onBack = {})
                        else ->
                            androidx.compose.foundation.layout.Column {
                                StaticMarkdown(wideTableMd, MarkdownTone.Answer)
                                StaticMarkdown("\$\$\\sum_{i=1}^{n} x_i^2\$\$", MarkdownTone.Answer)
                            }
                    }
                }
            }
        }
        awaitNodes(hasText(Strings.markdownCopyCsv()))
        compose.waitForIdle()
        compose.onNodeWithText(Strings.markdownCopyCsv()).performClick()
        assertTrue(
            clipboard.primaryClip
                ?.getItemAt(0)
                ?.text
                ?.toString()
                ?.startsWith("Col1,Col2,Col3,Col4") == true,
        )
        compose.onNodeWithText(Strings.markdownCopyLatex()).performClick()
        assertEquals(
            "\$\$\\sum_{i=1}^{n} x_i^2\$\$",
            clipboard.primaryClip?.getItemAt(0)?.text?.toString(),
        )
        val fullscreenButtons = compose.onAllNodesWithText(Strings.markdownFullscreen())
        assertEquals(2, fullscreenButtons.fetchSemanticsNodes().size)
        fullscreenButtons[0].performClick()
        assertNotNull(openedTable)
        fullscreenButtons[1].performClick()
        assertNotNull(openedMath)

        // 全屏表格与全屏公式页均可正常渲染
        activePage = "table"
        compose.waitForIdle()
        compose.onNodeWithText("Col1").assertIsDisplayed()

        activePage = "math"
        compose.waitForIdle()
        compose.onNodeWithText(Strings.markdownMathTitle()).assertIsDisplayed()
    }

    @Test
    fun flattenedChatPlanMapsBlocksKeepReadingKeysAndFindMatches() {
        val longMarkdown = (1..8).joinToString("\n\n") { "第 $it 个自然段用于验证块级虚拟化。" }
        val doc =
            StreamingGfmParserSession()
                .parse(longMarkdown, isComplete = true, style = TestInlineStyle)
                .document
        assertEquals(8, doc.blocks.size)

        lateinit var plan: FlattenedChatPlan
        compose.setContent {
            ZetaTheme(darkTheme = false) {
                val style = rememberMarkdownStyle(MarkdownTone.Answer)
                val virt =
                    buildVirtualizedMarkdown(doc, style, minBlocks = VIRTUALIZE_CHAT_MIN_BLOCKS)!!
                val shown =
                    listOf(
                        UserItem("u1", "问"),
                        AnswerItem("a1", longMarkdown, streaming = false),
                        UserItem("u2", "追问"),
                    )
                plan =
                    buildFlattenedChatPlan(
                        shown,
                        leading = 1,
                        virtualizedById = mapOf("a1" to virt),
                    )
            }
        }
        compose.waitForIdle()

        // leading=1 ("earlier"), u1 -> idx 1, a1 8 blocks -> idx 2..9, a1:footer -> idx 10, u2 ->
        // idx 11
        assertEquals(1, plan.index.indexOfKey("u1"))
        assertEquals(2, plan.index.indexOfKey("a1"))
        assertEquals(2, plan.index.indexOfKey("a1:b:b${doc.blocks[0].start}"))
        assertEquals(9, plan.index.indexOfKey("a1:b:b${doc.blocks[7].start}"))
        assertEquals(10, plan.index.indexOfKey("a1:footer"))
        assertEquals(11, plan.index.indexOfKey("u2"))

        // 查找定位到第 5 块偏移应直接落到 idx = 2 + 4 = 6
        assertEquals(6, plan.index.indexOfMatch("a1", doc.blocks[4].start))
        assertEquals(6, plan.index.indexOfMatch("a1", doc.blocks[4].start + 3))
        assertEquals(11, plan.index.indexOfMatch("u2", 0))

        // Alt+Down / Alt+Up 跳轮次适配块级展平下标：跳过 8 块回答 + footer 精准落到 u2 (idx=11) 与 u1 (idx=1)
        val shown =
            listOf(
                UserItem("u1", "问"),
                AnswerItem("a1", longMarkdown, streaming = false),
                UserItem("u2", "追问"),
            )
        val resolver: (String) -> Int = { id -> plan.index.indexOfMatch(id, 0) }
        assertEquals(
            11,
            resolveAdjacentUserTurnIndex(
                items = shown,
                firstVisibleItemIndex = 1,
                leading = 1,
                delta = 1,
                resolveItemIndex = resolver,
            ),
        )
        assertEquals(
            11,
            resolveAdjacentUserTurnIndex(
                items = shown,
                firstVisibleItemIndex = 5,
                leading = 1,
                delta = 1,
                resolveItemIndex = resolver,
            ),
        )
        assertEquals(
            1,
            resolveAdjacentUserTurnIndex(
                items = shown,
                firstVisibleItemIndex = 5,
                leading = 1,
                delta = -1,
                resolveItemIndex = resolver,
            ),
        )
        assertEquals(
            1,
            resolveAdjacentUserTurnIndex(
                items = shown,
                firstVisibleItemIndex = 11,
                leading = 1,
                delta = -1,
                resolveItemIndex = resolver,
            ),
        )
    }

    @Test
    fun flattenedLongAnswerKeepsCopyOptionsAndSelectTextAction() {
        val longMarkdown =
            (1..6).joinToString("\n\n") {
                "第 $it 段用于验证块级展平长回答仍保留 **纯文本复制** 与自由选字入口，每段超过二十字。"
            }
        val runtime =
            Fixtures.readyRuntime(app).apply {
                showChat(
                    "展平长回答动作栏",
                    listOf(
                        UserItem("u1", "请展开说明"),
                        AnswerItem("a1", longMarkdown, streaming = false),
                    ),
                )
            }
        compose.setContent {
            ProvideAppModules(runtime) {
                ZetaTheme(darkTheme = false) { ChatScreen(onOpenPane = {}, onOpenSettings = {}) }
            }
        }
        // 等静态长文解析落缓存并完成块级展平后，再点击 FlattenedAnswerFooter 的复制与选字菜单
        awaitUi { staticMarkdownDocumentCache.hasContent(longMarkdown) }
        advanceUi(300)
        compose
            .onNodeWithContentDescription(Strings.chatCopyOptions())
            .assertIsDisplayed()
            .performClick()
        advanceUi(300)
        compose.onNodeWithText(Strings.chatCopyPlainText()).assertIsDisplayed()
        compose.onNodeWithText(Strings.chatSelectText()).assertIsDisplayed()
    }
}
