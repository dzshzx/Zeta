package com.dzshzx.zeta.ui.chat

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
    fun collapsedUserPreviewTruncatesLongTextWithoutSplittingSurrogate() {
        val shortText = (1..8).joinToString("\n") { "第 $it 行" }
        val (shortPreview, shortTruncated) = collapsedUserPreview(shortText, collapsedLines = 4)
        assertEquals(shortText, shortPreview)
        assertFalse(shortTruncated)

        val emojiLine = "😀".repeat(600)
        val (emojiPreview, emojiTruncated) = collapsedUserPreview(emojiLine, collapsedLines = 4)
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
}
