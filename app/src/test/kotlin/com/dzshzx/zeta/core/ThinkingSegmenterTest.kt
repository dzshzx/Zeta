package com.dzshzx.zeta.core

import java.io.File
import kotlinx.serialization.Serializable
import kotlinx.serialization.json.Json
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Test

class ThinkingSegmenterTest {
    @Serializable
    private data class GoldenSegment(
        val text: String,
        val separator: String,
        val passthrough: Boolean,
        val open: Boolean,
    )

    @Serializable
    private data class GoldenCase(
        val name: String,
        val running: Boolean,
        val input: String,
        val segments: List<GoldenSegment>,
    )

    private fun loadGoldenCases(): List<GoldenCase> {
        val candidates =
            listOf(
                File("../helper/thinktranslate/testdata/segments_golden.json"),
                File("helper/thinktranslate/testdata/segments_golden.json"),
            )
        val file =
            candidates.firstOrNull { it.isFile }
                ?: error(
                    "segments_golden.json not found from cwd=${File(".").absolutePath}",
                )
        return Json.decodeFromString<List<GoldenCase>>(file.readText(Charsets.UTF_8))
    }

    @Test
    fun matchesSharedGoldenFixtureByteForByte() {
        val cases = loadGoldenCases()
        assertTrue("expected non-empty golden cases", cases.isNotEmpty())
        for (tc in cases) {
            val got = splitThinkingSegments(tc.input, tc.running)
            val expected =
                tc.segments.map {
                    ThinkingSegment(
                        text = it.text,
                        separator = it.separator,
                        passthrough = it.passthrough,
                        open = it.open,
                    )
                }
            assertEquals("case=${tc.name}", expected, got)
            val reconstructed = got.joinToString(separator = "") { it.text + it.separator }
            assertEquals("reconstruct case=${tc.name}", tc.input, reconstructed)
        }
    }

    @Test
    fun long18kThinkingIsPrefixStableAcrossStreamingAndFinalization() {
        val paragraphs =
            (0 until 49).map { i ->
                "Paragraph $i inspects layout constraints, streaming markdown invariants, segment cache keys, " +
                    "and request concurrency budgets carefully across Android and Windows hosts so every finalized block stays identical."
            }
        val full = paragraphs.joinToString("\n\n")
        assertTrue("expected >= 10k chars, got ${full.length}", full.length > 10_000)

        val finalSegs = splitThinkingSegments(full, running = false)
        assertTrue("expected compact segments, got ${finalSegs.size}", finalSegs.size in 8..20)
        assertTrue(finalSegs.all { !it.open })
        assertEquals(full, finalSegs.joinToString("") { it.text + it.separator })

        var prevClosed = emptyList<ThinkingSegment>()
        for (k in 1..paragraphs.size) {
            val prefix = paragraphs.take(k).joinToString("\n\n")
            val partial =
                if (k < paragraphs.size) {
                    splitThinkingSegments(prefix + "\n\n", running = true)
                } else {
                    splitThinkingSegments(prefix, running = false)
                }
            val closedNow = partial.filter { !it.open }
            assertEquals(
                prefix + if (k < paragraphs.size) "\n\n" else "",
                partial.joinToString("") { it.text + it.separator },
            )
            // Previously closed segments must be byte-for-byte identical prefixes.
            assertTrue(
                "closed count regressed at k=$k: prev=${prevClosed.size} now=${closedNow.size}",
                closedNow.size >= prevClosed.size,
            )
            for (i in prevClosed.indices) {
                assertEquals("prefix drift at k=$k idx=$i", prevClosed[i], closedNow[i])
            }
            prevClosed = closedNow
        }

        // Every closed segment observed while streaming matches finalization byte-for-byte.
        assertEquals(finalSegs, prevClosed)
    }

    @Test
    fun oversizedSingleParagraphSubdividesByLineSentenceWhitespaceAndRune() {
        // 1. Line break subdivision
        val line = "A".repeat(400)
        val byLines = (1..6).joinToString("\n") { line }
        val lineSegs = splitThinkingSegments(byLines, running = false)
        assertTrue("expected multiple line-split segments", lineSegs.size >= 2)
        assertEquals(byLines, lineSegs.joinToString("") { it.text + it.separator })
        assertTrue(lineSegs.all { !it.open && !it.passthrough })
        assertTrue(
            lineSegs.all {
                it.text.codePointCount(0, it.text.length) <= DEFAULT_SEGMENT_SOFT_MAX_RUNES
            },
        )

        // 2. Sentence boundary subdivision (CJK + ASCII)
        val bySentences = "这是一句中文测试内容。".repeat(250)
        val sentSegs = splitThinkingSegments(bySentences, running = false)
        assertTrue("expected multiple sentence-split segments", sentSegs.size >= 2)
        assertEquals(bySentences, sentSegs.joinToString("") { it.text + it.separator })
        assertTrue(sentSegs.all { it.text.endsWith("。") })

        // 3. Hard cut with surrogate pairs (Unicode code points > UTF-16 length)
        val emojis = "😀".repeat(2000)
        assertEquals(4000, emojis.length)
        assertEquals(2000, emojis.codePointCount(0, emojis.length))
        val emojiSegs = splitThinkingSegments(emojis, running = false)
        assertEquals(2, emojiSegs.size)
        assertEquals(
            DEFAULT_SEGMENT_SOFT_MAX_RUNES,
            emojiSegs[0].text.codePointCount(0, emojiSegs[0].text.length),
        )
        assertEquals(200, emojiSegs[1].text.codePointCount(0, emojiSegs[1].text.length))
        assertEquals(emojis, emojiSegs.joinToString("") { it.text + it.separator })
        assertFalse(emojiSegs[0].text.last().isHighSurrogate())
    }

    @Test
    fun countsUnicodeCodePointsNotUtf16LengthForFirstSegmentThreshold() {
        // 159 supplementary-plane emoji code points = 318 UTF-16 chars, still < 160 runes!
        val underThreshold = "😀".repeat(159) + "\n\nTail still streaming"
        val segsUnder = splitThinkingSegments(underThreshold, running = true)
        assertEquals(1, segsUnder.size)
        assertTrue(segsUnder[0].open)

        // 160 supplementary-plane emoji code points >= 160 runes => flushes immediately.
        val atThreshold = "😀".repeat(160) + "\n\nTail still streaming"
        val segsAt = splitThinkingSegments(atThreshold, running = true)
        assertEquals(2, segsAt.size)
        assertFalse(segsAt[0].open)
        assertTrue(segsAt[1].open)
        assertEquals("😀".repeat(160), segsAt[0].text)
        assertEquals("\n\n", segsAt[0].separator)
    }

    @Test
    fun runeByRunePrefixStabilityWithFencesAndIndents() {
        val full =
            listOf(
                    "  ",
                    "Short lead-in before inline backticks.",
                    "```inline``` continues on the same line without opening a fence.",
                    "",
                    "Component inspection reveals that ThinkingStepDetail utilizes StreamingMarkdown nested within FoldBlock inside TimelineNode, invalidating the initial alignment line proposal.",
                    "  - indented bullet that starts with spaces before text arrives",
                    "```foo`bar backtick in info string stays prose",
                    "",
                    "```go",
                    "func demo() {",
                    "```more_not_close",
                    "",
                    "\tprintln(\"ok\")",
                    "}",
                    "```",
                    "",
                    "~~~txt",
                    "inside tilde fence",
                    "~~~not_close",
                    "~~~",
                    "",
                    "Final paragraph after fences to confirm transition to running=false keeps every closed prefix verbatim.",
                )
                .joinToString("\n")

        val finalSegs = splitThinkingSegments(full, running = false)
        assertEquals(full, finalSegs.joinToString("") { it.text + it.separator })

        val incrementalSplitter = ThinkingStreamSplitter()
        var prevClosed = emptyList<ThinkingSegment>()
        var cut = 0
        while (cut < full.length) {
            cut += Character.charCount(Character.codePointAt(full, cut))
            val prefix = full.substring(0, cut)
            val liveSegs = splitThinkingSegments(prefix, running = true)
            val incSegs = incrementalSplitter.split(prefix)
            assertEquals("incremental splitter diverged at cut=$cut", liveSegs, incSegs)
            assertEquals(
                "lossy at cut=$cut",
                prefix,
                liveSegs.joinToString("") { it.text + it.separator },
            )
            val openIndices = liveSegs.indices.filter { liveSegs[it].open }
            assertTrue("at most 1 open segment at cut=$cut", openIndices.size <= 1)
            if (openIndices.isNotEmpty()) {
                assertEquals(
                    "open segment must be last at cut=$cut",
                    liveSegs.lastIndex,
                    openIndices.single(),
                )
            }
            val closedNow = liveSegs.filter { !it.open }
            assertTrue(
                "closed count regressed at cut=$cut: prev=${prevClosed.size} now=${closedNow.size}",
                closedNow.size >= prevClosed.size,
            )
            for (i in prevClosed.indices) {
                assertEquals(
                    "closed text drifted at cut=$cut idx=$i",
                    prevClosed[i].text,
                    closedNow[i].text,
                )
                assertEquals(
                    "closed passthrough drifted at cut=$cut idx=$i",
                    prevClosed[i].passthrough,
                    closedNow[i].passthrough,
                )
            }
            for (i in closedNow.indices) {
                assertTrue("closed idx=$i out of finalSegs at cut=$cut", i < finalSegs.size)
                assertEquals(
                    "final text mismatch at cut=$cut idx=$i",
                    finalSegs[i].text,
                    closedNow[i].text,
                )
                assertEquals(
                    "final passthrough mismatch at cut=$cut idx=$i",
                    finalSegs[i].passthrough,
                    closedNow[i].passthrough,
                )
            }
            prevClosed = closedNow
        }
    }

    @Test
    fun incrementalStreamSplitterMatchesFullSplitWithOversizedParagraphsAndShortMerges() {
        val oversized = (1..25).joinToString("\n") { i -> "Line-$i " + "alpha beta ".repeat(15) }
        val full =
            listOf(
                    "Short intro paragraph one.",
                    "Short intro paragraph two.",
                    oversized,
                    "Short post-oversized paragraph A.",
                    "Short post-oversized paragraph B.",
                    "```kt\nval a = 1\n```",
                    "Tail paragraph still growing at the end.",
                )
                .joinToString("\n\n")
        val splitter = ThinkingStreamSplitter()
        for (cut in 1..full.length step 31) {
            val prefix = full.substring(0, cut)
            assertEquals(
                "oversized incremental drift at cut=$cut",
                splitThinkingSegments(prefix, running = true),
                splitter.split(prefix),
            )
        }
        assertEquals(
            splitThinkingSegments(full, running = true),
            splitter.split(full),
        )
        // Non-prefix reset falls back cleanly without stale committed prefix.
        val resetText = "Brand new stream text\n\nSecond paragraph"
        assertEquals(
            splitThinkingSegments(resetText, running = true),
            splitter.split(resetText),
        )
    }
}
