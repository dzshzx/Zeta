package com.dzshzx.zeta.phone.tools

import com.dzshzx.zeta.core.arr
import com.dzshzx.zeta.core.str
import kotlinx.serialization.json.JsonElement
import kotlinx.serialization.json.JsonNull
import kotlinx.serialization.json.JsonPrimitive
import kotlinx.serialization.json.jsonPrimitive
import org.junit.Assert.assertEquals
import org.junit.Test

class SoundRecorderTest {
    private fun row(vararg pairs: Pair<String, String?>): Row = pairs.associate { (key, value) ->
        key to (value?.let(::JsonPrimitive) ?: JsonNull) as JsonElement
    }

    @Test
    fun findsTheRecordByFileNameThenTextsBySha1() {
        val record = SoundRecorder.recordOp("录音 001.mp3")
        assertEquals(SoundRecorder.RECORDS, record.str("uri"))
        assertEquals("(file_name = ?)", record.str("selection"))
        assertEquals(listOf("录音 001.mp3"), record.arr("args")!!.map { it.jsonPrimitive.content })
        val texts = SoundRecorder.textOps("abc")
        assertEquals(
            listOf(
                SoundRecorder.SUMMARY,
                SoundRecorder.OUTLINE_SUMMARY,
                SoundRecorder.SENTENCES,
                SoundRecorder.TRANSCRIPTS,
            ),
            texts.map { it.str("uri") },
        )
        assertEquals(
            listOf("(sha1 = ?)", "(sha1 = ?)", "(sha1 = ?)", "(file_sha1 = ?)"),
            texts.map { it.str("selection") },
        )
    }

    @Test
    fun pullsTextOutOfJson() {
        assertEquals("纯文字", SoundRecorder.text(" 纯文字 "))
        assertEquals(
            "周会\n讨论排期",
            SoundRecorder.text(
                """{"id":"0f3a9c1e-5b7d-4c2a-9e8f-1a2b3c4d5e6f","lang":"zh_CN","time":"2026-11-19 09:00","title":"周会","items":[{"text":"讨论排期"}]}""",
            ),
        )
        assertEquals("{坏的", SoundRecorder.text("{坏的"))
        assertEquals("", SoundRecorder.text(null))
    }

    @Test
    fun summaryTakesThemeAndBody() {
        assertEquals(
            "要点一\n要点二",
            SoundRecorder.summary(
                """{"code":"0","traceId":"x","resultContent":"[\"要点一\",\"要点二\"]"}""",
            ),
        )
        assertEquals("纯文字摘要", SoundRecorder.summary("纯文字摘要"))
        assertEquals("", SoundRecorder.summary(null))
    }

    @Test
    fun formatsNoteSummaryAndTranscript() {
        val text =
            SoundRecorder.format(
                row("remark" to "周会", "content" to null),
                listOf(
                    row(
                        "summary_result" to
                            """{"code":"0","traceId":"5f0c2a9b7e3d4c1a8b6f","theme":"排期","summaryContent":"定了下周的排期","aiAsks":["还有什么"]}""",
                    ),
                ),
                listOf(
                    row("speaker" to "说话人1", "content" to "大家好"),
                    row("speaker" to null, "content" to "开始吧"),
                    row("speaker" to "说话人2", "content" to " "),
                    row("speaker" to "3", "content" to "好"),
                ),
                listOf(row("original_content" to "不该用到")),
            )
        assertEquals("录音机备注：周会\n录音机摘要：\n主题：排期\n定了下周的排期\n录音机转写：\n说话人1：大家好\n开始吧\n说话人3：好", text)
        assertEquals(
            "录音机转写：\n整段文字",
            SoundRecorder.format(
                row("content" to null),
                emptyList(),
                emptyList(),
                listOf(row("original_content" to "整段文字")),
            ),
        )
        assertEquals(
            "录音机里这条录音没有备注、摘要或转写。",
            SoundRecorder.format(row(), emptyList(), emptyList(), emptyList()),
        )
    }

    @Test
    fun prefersPolishResultAndIncludesOutlineSummaryAndFullTextSearch() {
        val formatted =
            SoundRecorder.format(
                record = row("remark" to "季会"),
                summary = emptyList(),
                sentences = listOf(row("content" to "原始逐句")),
                transcripts = listOf(row("polish_result" to "润色后完整纪要", "original_content" to "")),
                outlineSummary = listOf(row("summary_result" to "大纲要点一")),
            )
        assertEquals(
            "录音机备注：季会\n录音机大纲摘要：\n大纲要点一\n录音机转写：\n润色后完整纪要",
            formatted,
        )

        assertEquals("%100\\%\\_a\\\\b%", PersonalQueries.likePattern("100%_a\\b"))
        val searchOps = SoundRecorder.searchOps("预算")
        assertEquals(5, searchOps.size)
        assertEquals(
            listOf(
                SoundRecorder.RECORDS,
                SoundRecorder.SUMMARY,
                SoundRecorder.OUTLINE_SUMMARY,
                SoundRecorder.SENTENCES,
                SoundRecorder.TRANSCRIPTS,
            ),
            searchOps.map { it.str("uri") },
        )
        val hits =
            SoundRecorder.mergeSearchHits(
                query = "预算",
                recordsRows = emptyList(),
                summaryRows = listOf(row("sha1" to "s1", "summary_result" to "讨论了 Q4 预算方案")),
                outlineRows = listOf(row("sha1" to "s2", "summary_result" to "大纲：预算审核")),
                sentenceRows = emptyList(),
                transcriptRows =
                    listOf(row("file_sha1" to "s3", "polish_result" to "最终确认预算为 50 万")),
                sha1ToFileName = mapOf("s1" to "a.mp3", "s2" to "b.mp3", "s3" to "c.mp3"),
            )
        assertEquals(listOf("b.mp3", "a.mp3", "c.mp3"), hits.map { it.fileName })
        assertEquals(listOf("大纲摘要", "摘要", "转写"), hits.map { it.field })
    }

    @Test
    fun snippetAroundNeverSplitsSurrogatePairs() {
        val emoji = "\uD83D\uDE00" // 😀
        val text = "a".repeat(3) + emoji.repeat(120) + "关键词" + emoji.repeat(120)
        val around = SoundRecorder.snippetAround(text, "关键词")
        assertFalseOrValidSurrogates(around)

        val fallback = SoundRecorder.snippetAround("b".repeat(179) + emoji + "tail", "不存在")
        assertFalseOrValidSurrogates(fallback)
    }

    private fun assertFalseOrValidSurrogates(value: String) {
        var i = 0
        while (i < value.length) {
            val ch = value[i]
            if (Character.isHighSurrogate(ch)) {
                org.junit.Assert.assertTrue(
                    "高代理后必须紧跟低代理：$i",
                    i + 1 < value.length && Character.isLowSurrogate(value[i + 1]),
                )
                i += 2
            } else {
                org.junit.Assert.assertFalse("不得出现孤立低代理：$i", Character.isLowSurrogate(ch))
                i++
            }
        }
    }
}
