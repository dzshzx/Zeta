package com.dzshzx.zeta.ui.chat

import androidx.compose.ui.graphics.Color
import androidx.compose.ui.text.TextStyle
import androidx.compose.ui.text.style.BaselineShift
import androidx.compose.ui.unit.sp
import com.dzshzx.zeta.core.collapsedTextPreview
import com.dzshzx.zeta.ui.components.INLINE_CODE_TAG
import com.dzshzx.zeta.ui.markdown.ListMetrics
import com.dzshzx.zeta.ui.markdown.MarkdownStyle
import com.dzshzx.zeta.ui.markdown.MarkdownTone
import com.dzshzx.zeta.ui.markdown.TestInlineStyle
import java.io.File
import kotlinx.serialization.json.Json
import kotlinx.serialization.json.int
import kotlinx.serialization.json.jsonArray
import kotlinx.serialization.json.jsonObject
import kotlinx.serialization.json.jsonPrimitive
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test

class ComposerMarkdownTest {
    private val order =
        compareBy<Pair<String, Pair<Int, Int>>>(
            { it.second.first },
            { it.second.second },
            { it.first },
        )

    @Test
    fun sharedCases() {
        val cases =
            Json.parseToJsonElement(File("../client/mdmarks/testdata/cases.json").readText())
                .jsonArray
        assertTrue("cases.json 里没有用例", cases.isNotEmpty())
        for (case in cases) {
            val obj = case.jsonObject
            val text = obj["text"]!!.jsonPrimitive.content
            val index = { cp: Int -> text.offsetByCodePoints(0, cp) }
            val want =
                obj["spans"]!!.jsonArray.map {
                    val s = it.jsonObject
                    val at = s["at"]!!.jsonPrimitive.int
                    val part = s["text"]!!.jsonPrimitive.content
                    val start = index(at)
                    assertEquals(
                        "$text：用例的 at 对不上原文",
                        part,
                        text.substring(start, start + part.length),
                    )
                    s["kind"]!!.jsonPrimitive.content to (start to start + part.length)
                }
            val got =
                composerMarkdownSpans(text).map {
                    it.mark.name.replaceFirstChar(Char::lowercaseChar) to (it.start to it.end)
                }
            assertEquals(text, want.sortedWith(order), got.sortedWith(order))
        }
    }

    @Test
    fun splitUserTextChunksKeepsShortTextSingleAndSplitsLongTextWithFenceState() {
        val shortText = "短消息 `code` 一行"
        val shortChunks = splitUserTextChunks(shortText)
        assertEquals(1, shortChunks.size)
        assertEquals(0, shortChunks[0].start)
        assertEquals(shortText, shortChunks[0].text)
        assertNull(shortChunks[0].initialFence)

        val longText = buildString {
            append("### A. 第一节\n")
            repeat(12) { i -> append("${i + 1}. 修改 `module_$i/file_$i.kt` 并核对单测结果\n") }
            append("\n```kotlin\n")
            repeat(20) { i -> append("val item$i = \"line_$i\" // `not inline code`\n") }
            append("```\n\n### B. 结尾\n")
            repeat(10) { i -> append("- 检查 `target_$i` 与 **重点项 $i**\n") }
        }
        val chunks = splitUserTextChunks(longText)
        assertTrue("长文本应切成多段，实际 ${chunks.size}", chunks.size >= 3)
        assertEquals("拼回后必须与原文逐字一致", longText, chunks.joinToString("\n") { it.text })
        for (chunk in chunks) {
            assertEquals(
                "分段偏移应精确对齐原文",
                chunk.text,
                longText.substring(chunk.start, chunk.start + chunk.text.length),
            )
        }
        val insideFence = chunks.firstOrNull { it.initialFence != null }
        assertTrue("跨段围栏代码块应传递 initialFence", insideFence != null)
        val fencedSpans = composerMarkdownSpans(insideFence!!.text, insideFence.initialFence)
        assertTrue(
            "带 initialFence 的分段首行应识别为 CodeBlock",
            fencedSpans.any { it.mark == ComposerMark.CodeBlock && it.start == 0 },
        )
    }

    @Test
    fun collapsedTextPreviewTruncatesLongTextWithoutSplittingSurrogate() {
        val shortText = (1..8).joinToString("\n") { "第 $it 行" }
        val (shortPreview, shortTruncated) = collapsedTextPreview(shortText, collapsedLines = 4)
        assertEquals(shortText, shortPreview)
        assertFalse(shortTruncated)

        val emojiLine = "😀".repeat(600)
        val (emojiPreview, emojiTruncated) = collapsedTextPreview(emojiLine, collapsedLines = 4)
        assertTrue(emojiTruncated)
        assertFalse(
            "不能截断在高代理码元上",
            Character.isHighSurrogate(emojiPreview.last()),
        )
    }

    @Test
    fun unmatchedBacktickRunsStayLinearAndMatchValidPairs() {
        val line = (2..200).joinToString("x") { "`".repeat(it) } + " `ok` "
        val spans = composerMarkdownSpans(line)
        val codes = spans.filter { it.mark == ComposerMark.Code }
        assertEquals(1, codes.size)
        assertEquals("`ok`", line.substring(codes.single().start, codes.single().end))
    }

    @Test
    fun hasUserChunkMatchMatchesFindSegmentsContractAcrossChunkNewline() {
        val longText = (1..24).joinToString("\n") { i -> "第 $i 行内容 segment_$i" }
        val chunks = splitUserTextChunks(longText)
        assertTrue(chunks.size >= 2)
        val firstTail = chunks[0].text.substringAfterLast('\n')
        val secondHead = chunks[1].text.substringBefore('\n')
        assertFalse(
            "跨 chunk 边界的含换行词不应误触发自动展开",
            hasUserChunkMatch(longText, "$firstTail\n$secondHead"),
        )
        assertTrue("段内单行词应命中", hasUserChunkMatch(longText, secondHead))
    }

    @Test
    fun estimateVisualColumnsRespectsMaxCharsAndWideChars() {
        assertEquals(0, estimateVisualColumns("abc", maxChars = 0))
        assertEquals(3, estimateVisualColumns("abcdef", maxChars = 3))
        assertEquals(11, estimateVisualColumns("\ta中"))
        assertEquals(9, estimateVisualColumns("\ta中", maxChars = 2))
    }

    private fun testMarkdownStyle(): MarkdownStyle {
        val text = TextStyle(fontSize = 15.sp, lineHeight = 22.sp)
        val metrics =
            ListMetrics(
                looseItemGap = 10f,
                blockItemGap = 8f,
                tightItemGap = 6f,
                compactBoxGap = 8f,
                compactTextGap = 5f,
                dotDiameter = 5f,
                squareSide = 4f,
            )
        return MarkdownStyle(
            tone = MarkdownTone.Answer,
            inline = TestInlineStyle,
            secondaryColor = Color.Gray,
            textColor = Color.Black,
            body = text,
            headings = List(6) { text },
            code = text,
            table = text,
            tableHeader = text,
            orderedMarker = text,
            codeLabel = text,
            alertTitle = text,
            hairline = Color.LightGray,
            divider = Color.LightGray,
            container = Color.White,
            quoteBar = Color.Gray,
            checked = Color.Blue,
            alerts = emptyMap(),
            mathSize = 15.sp,
            quoteMathSize = 15.sp,
            gapScale = 1f,
            metrics = metrics,
        )
    }

    private fun assertExactAnnotatedEquals(
        expected: androidx.compose.ui.text.AnnotatedString,
        actual: androidx.compose.ui.text.AnnotatedString,
    ) {
        assertEquals(expected.text, actual.text)
        assertEquals(expected.spanStyles, actual.spanStyles)
        assertEquals(
            expected.getStringAnnotations(INLINE_CODE_TAG, 0, expected.length),
            actual.getStringAnnotations(INLINE_CODE_TAG, 0, actual.length),
        )
    }

    @Test
    fun composerIncrementalStyleMatchesMarkdownSourceTextAndReusesUnchangedLines() {
        val answer = testMarkdownStyle()
        val style = ComposerMarkdownStyle(answer)
        val doc = buildString {
            append("# 标题 **加粗**\n")
            append("> 引用 `inline` 与 *斜体* ~~删除~~\n")
            append("- 列表项 1 **粗体内的 `code`**\n")
            append("普通行 A\n")
            append("普通行 B\n")
            append("```kotlin\n")
            append("val a = 1 // `not code`\n")
            append("```\n")
            append("普通行 C *a* **b**\n")
            append("末尾行 D")
        }
        val first = style.styled(doc)
        assertExactAnnotatedEquals(markdownSourceText(doc, answer), first)
        assertEquals(10, style.recomputedLinesForTest)

        // 同文本命中单槽缓存，零行重算
        val same = style.styled(doc)
        assertExactAnnotatedEquals(markdownSourceText(doc, answer), same)
        assertEquals(0, style.recomputedLinesForTest)

        // 只编辑中间一行（无围栏变化），仅重算 1 行
        val editedOneLine = doc.replace("普通行 B", "普通行 B **新加粗**")
        val second = style.styled(editedOneLine)
        assertExactAnnotatedEquals(markdownSourceText(editedOneLine, answer), second)
        assertEquals(1, style.recomputedLinesForTest)

        // 插入一行新文本，只重算新增/变动行
        val insertedLine = editedOneLine.replace("普通行 A\n", "普通行 A\n新增一行 `x`\n")
        val third = style.styled(insertedLine)
        assertExactAnnotatedEquals(markdownSourceText(insertedLine, answer), third)
        assertEquals(1, style.recomputedLinesForTest)

        // 删除一行（无围栏变化），前缀与后缀直接对齐复用
        val deletedLine = insertedLine.replace("新增一行 `x`\n", "")
        val fourth = style.styled(deletedLine)
        assertExactAnnotatedEquals(markdownSourceText(deletedLine, answer), fourth)
        assertEquals(0, style.recomputedLinesForTest)
    }

    @Test
    fun composerIncrementalStylePropagatesFenceToggleAndConverges() {
        val answer = testMarkdownStyle()
        val style = ComposerMarkdownStyle(answer)
        val initial =
            listOf(
                    "第 0 行 **bold**",
                    "第 1 行 `code`",
                    "第 2 行 普通文本",
                    "第 3 行 **inside**",
                    "第 4 行 *also inside*",
                    "```",
                    "第 6 行 末尾 `after`",
                    "第 7 行 结尾",
                )
                .joinToString("\n")
        assertExactAnnotatedEquals(markdownSourceText(initial, answer), style.styled(initial))

        // 把第 2 行改成围栏开行：原先第 5 行未闭合围栏把第 6..7 行包进代码块，现在第 5 行变为闭合，第 2..7 行重算
        val toggled = initial.replace("第 2 行 普通文本", "```kotlin")
        val afterToggle = style.styled(toggled)
        assertExactAnnotatedEquals(markdownSourceText(toggled, answer), afterToggle)
        assertEquals(6, style.recomputedLinesForTest)

        // 把第 2 行改成无语言围栏开行：fenceOut 同为 ```，第 3..7 行直接复用
        val sameFence = toggled.replace("```kotlin", "```")
        val afterSameFence = style.styled(sameFence)
        assertExactAnnotatedEquals(markdownSourceText(sameFence, answer), afterSameFence)
        assertEquals(1, style.recomputedLinesForTest)

        // 在围栏块后改第 6 行普通文本：仅重算第 6 行，前后行全复用
        val editTail = sameFence.replace("第 6 行 末尾 `after`", "第 6 行 改完 `ok`")
        val afterEditTail = style.styled(editTail)
        assertExactAnnotatedEquals(markdownSourceText(editTail, answer), afterEditTail)
        assertEquals(1, style.recomputedLinesForTest)
    }

    @Test
    fun composerIncrementalStyleDegradesOverCharAndSpanLimitsAndRecovers() {
        val answer = testMarkdownStyle()
        val style = ComposerMarkdownStyle(answer)

        // 超过字符上限时降级为纯文本（零 spanStyles、零 inlineCode 注解）
        val overChars = "普通文本 `code` ".repeat(1_100)
        assertTrue(overChars.length > MAX_STYLED_DRAFT_CHARS)
        val degradedByChars = style.styled(overChars)
        assertEquals(overChars, degradedByChars.text)
        assertTrue(degradedByChars.spanStyles.isEmpty())
        assertTrue(
            degradedByChars
                .getStringAnnotations(INLINE_CODE_TAG, 0, degradedByChars.length)
                .isEmpty(),
        )

        // 删回字符上限以内后自动恢复着色
        val recoveredFromChars = "恢复 **粗体** 和 `code`"
        val restyledChars = style.styled(recoveredFromChars)
        assertExactAnnotatedEquals(markdownSourceText(recoveredFromChars, answer), restyledChars)
        assertTrue(restyledChars.spanStyles.isNotEmpty())
        assertTrue(
            restyledChars
                .getStringAnnotations(INLINE_CODE_TAG, 0, restyledChars.length)
                .isNotEmpty(),
        )

        // 未超字符上限但累计 span 超上限时同样降级为纯文本
        val overSpans = "**a** ".repeat(750)
        assertTrue(overSpans.length <= MAX_STYLED_DRAFT_CHARS)
        assertTrue(markdownSourceText(overSpans, answer).spanStyles.size > MAX_STYLED_DRAFT_SPANS)
        val degradedBySpans = style.styled(overSpans)
        assertEquals(overSpans, degradedBySpans.text)
        assertTrue(degradedBySpans.spanStyles.isEmpty())
        assertTrue(
            degradedBySpans
                .getStringAnnotations(INLINE_CODE_TAG, 0, degradedBySpans.length)
                .isEmpty(),
        )

        // 删回 span 上限以内后自动恢复着色
        val recoveredFromSpans = "**ok** `ok`"
        val restyledSpans = style.styled(recoveredFromSpans)
        assertExactAnnotatedEquals(markdownSourceText(recoveredFromSpans, answer), restyledSpans)
        assertTrue(restyledSpans.spanStyles.isNotEmpty())
    }

    @Test
    fun fencedCodeHasNoBaselineShiftAndInlineCodeShiftsBaseline() {
        val answer = testMarkdownStyle()
        val doc = "前文 `inline` 正文\n```kotlin\nval x = 1\n```"

        val sourceStyled = markdownSourceText(doc, answer)
        val incrementalStyled = ComposerMarkdownStyle(answer).styled(doc)

        for ((label, styled) in
            listOf(
                "markdownSourceText" to sourceStyled,
                "ComposerMarkdownStyle" to incrementalStyled,
            )) {
            val inlineRange =
                styled.getStringAnnotations(INLINE_CODE_TAG, 0, styled.length).single()
            val inlineFontSpans =
                styled.spanStyles.filter {
                    it.start == inlineRange.start &&
                        it.end == inlineRange.end &&
                        it.item.fontFamily != null
                }
            assertEquals("$label 行内代码应只有一个字体 span", 1, inlineFontSpans.size)
            assertEquals(
                "$label 行内代码应携带 BaselineShift(0.08f)",
                BaselineShift(0.08f),
                inlineFontSpans.single().item.baselineShift,
            )

            val fenceStart = doc.indexOf("```kotlin")
            val bodyStart = doc.indexOf("val x = 1")
            val closeStart = doc.lastIndexOf("```")
            for (offset in listOf(fenceStart, bodyStart, closeStart)) {
                val blockFontSpans =
                    styled.spanStyles.filter {
                        it.start <= offset && it.end > offset && it.item.fontFamily != null
                    }
                assertTrue("$label 偏移 $offset 处应有等宽代码块字体 span", blockFontSpans.isNotEmpty())
                assertTrue(
                    "$label 围栏代码块不应携带 baselineShift",
                    blockFontSpans.all { it.item.baselineShift == null },
                )
            }
        }
    }
}
