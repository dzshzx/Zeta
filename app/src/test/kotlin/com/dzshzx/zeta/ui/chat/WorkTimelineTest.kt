package com.dzshzx.zeta.ui.chat

import com.dzshzx.zeta.core.DiffHunk
import com.dzshzx.zeta.core.DiffKind
import com.dzshzx.zeta.core.DiffLine
import com.dzshzx.zeta.core.FileDiff
import com.dzshzx.zeta.core.InlineImage
import com.dzshzx.zeta.core.ThinkingStep
import com.dzshzx.zeta.core.ToolLook
import com.dzshzx.zeta.core.ToolStatus
import com.dzshzx.zeta.core.ToolStep
import com.dzshzx.zeta.core.WorkStep
import com.dzshzx.zeta.core.hub.wire.HubWireJson
import com.dzshzx.zeta.core.hub.wire.ToolLookWire
import com.dzshzx.zeta.core.toToolLook
import com.dzshzx.zeta.i18n.UiLanguage
import java.io.File
import kotlinx.serialization.json.Json
import kotlinx.serialization.json.JsonArray
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.int
import kotlinx.serialization.json.jsonArray
import kotlinx.serialization.json.jsonObject
import kotlinx.serialization.json.jsonPrimitive
import kotlinx.serialization.json.long
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Test

/** 时间轴合并、标题、用时与头尾预览，用例同中枢的 `hub/chat/items/timeline_test.go`。 */
class WorkTimelineTest {
    private val cases =
        Json.parseToJsonElement(File("../hub/chat/items/testdata/timeline.json").readText())
            .jsonObject

    private fun JsonObject.text(key: String) = this[key]?.jsonPrimitive?.content.orEmpty()

    private fun JsonObject.number(key: String) = this[key]?.jsonPrimitive?.int ?: 0

    private fun JsonObject.long(key: String) = this[key]?.jsonPrimitive?.long ?: 0L

    private fun step(o: JsonObject): WorkStep =
        if (o.text("kind") == "thinking")
            ThinkingStep(
                id = o.text("id"),
                text = o.text("text"),
                running = o.text("running") == "true",
                seconds = null,
                startedAt = o.long("started_at"),
            )
        else
            ToolStep(
                id = o.text("id"),
                name = "",
                input = null,
                status =
                    when (o.text("status")) {
                        "running" -> ToolStatus.Running
                        "in_progress" -> ToolStatus.InProgress
                        "failed" -> ToolStatus.Failed
                        else -> ToolStatus.Success
                    },
                result = null,
                images = o["images"]?.jsonArray.orEmpty().map { InlineImage("k", "") },
                diff =
                    o["diff"]?.jsonObject?.let {
                        FileDiff(
                            created = false,
                            hunks = emptyList(),
                            path = it.text("path"),
                            deferred = true,
                            addedCount = it.number("added"),
                            removedCount = it.number("removed"),
                            totalLineCount = it.number("line_count"),
                        )
                    },
                subagent = o.text("subagent") == "true",
                startedAt = o.long("started_at"),
                endedAt = o.long("ended_at"),
                look = HubWireJson.decode(ToolLookWire.serializer(), o, "tool_look").toToolLook(),
            )

    @Test
    fun sharedTimelineCases() {
        for (case in cases.getValue("timeline").jsonArray.map { it.jsonObject }) {
            val name = case.text("name")
            val steps = case.getValue("steps").jsonArray.map { step(it.jsonObject) }
            assertEquals(
                name,
                case.text("summary"),
                UiLanguage.within("zh-Hans") { workSummarySaid(steps) },
            )
            assertEquals(
                name,
                case.text("summary_en"),
                UiLanguage.within("en") { workSummarySaid(steps) },
            )
            val rows = timelineRows(steps)
            val want = case.getValue("rows").jsonArray.map { it.jsonObject }
            assertEquals(
                name,
                want.map { row -> row.getValue("ids").jsonArray.map { it.jsonPrimitive.content } },
                rows.map { row -> row.steps.map { it.id } },
            )
            rows.zip(want).forEach { (row, expected) ->
                assertEquals(name, "title" in expected, row.merged)
                if (!row.merged) return@forEach
                assertEquals(
                    name,
                    expected.text("title"),
                    UiLanguage.within("zh-Hans") { row.titleSaid() },
                )
                assertEquals(
                    name,
                    expected.text("title_en"),
                    UiLanguage.within("en") { row.titleSaid() },
                )
                val diffs = row.steps.mapNotNull { (it as ToolStep).diff }
                assertEquals(name, expected.number("added"), diffs.sumOf { it.added })
                assertEquals(name, expected.number("removed"), diffs.sumOf { it.removed })
            }
        }
    }

    @Test
    fun sharedPreviewCases() {
        fun JsonObject.lengths(key: String) =
            (getValue(key) as JsonArray).map { it.jsonPrimitive.int }
        for (case in cases.getValue("preview").jsonArray.map { it.jsonObject }) {
            val hunks = case.lengths("hunks").map { n -> DiffHunk(List(n) { line(it + 1) }) }
            val preview = previewHunks(hunks)
            val name = case.text("name")
            assertEquals(name, case.lengths("head"), preview.head.map { it.lines.size })
            assertEquals(name, case.lengths("tail"), preview.tail.map { it.lines.size })
            assertEquals(name, case.number("omitted"), preview.omitted)
        }
    }

    private fun line(n: Int) = DiffLine(DiffKind.Context, "l$n", oldLine = n, newLine = n)

    @Test
    fun wholePageFlattensHunksAndCountsUnchangedLines() {
        val diff =
            FileDiff(
                created = false,
                numbered = true,
                hunks = listOf(DiffHunk(listOf(line(3), line(4))), DiffHunk(listOf(line(20)))),
            )
        val page = diffPageRows(diff)
        assertEquals(listOf(0, 3), page.starts)
        assertEquals(DiffPageRow.Gap(15), page.rows[2])
        assertEquals(4, page.rows.size)
        assertEquals(DiffPageRow.Gap(0), diffPageRows(diff.copy(numbered = false)).rows[2])
    }

    @Test
    fun openStepKeepsItsMergedRowOpen() {
        fun read(id: String) =
            ToolStep(id, "Read", null, ToolStatus.Success, null, look = ToolLook(act = "read"))
        val row = timelineRows(listOf(read("a"), read("b"))).single()
        val folds = WorkFolds()
        assertFalse(folds.rowOpen(row))
        folds.set("b", true)
        assertTrue("正展开着的一步并进来后，合并行跟着展开", folds.rowOpen(row))
        folds.setRow(row, false)
        assertFalse(folds.rowOpen(row))
        assertFalse(folds.isOpen("b"))
    }

    @Test
    fun pathParts() {
        assertEquals("b.go", pathName("/w/a/b.go"))
        assertEquals("/w/a", pathDir("/w/a/b.go"))
        assertEquals("", pathDir("b.go"))
        assertEquals("/", pathDir("/b.go"))
        assertEquals("/w", pathDir("/w/dir/"))
    }

    @Test
    fun sharedElapsedCases() {
        val elapsedCases = cases.getValue("elapsed").jsonArray.map { it.jsonObject }
        assertTrue("testdata/timeline.json 缺少 elapsed 用例", elapsedCases.isNotEmpty())
        for (case in elapsedCases) {
            val name = case.text("name")
            val steps = case.getValue("steps").jsonArray.map { step(it.jsonObject) }
            val now = case.long("now")
            val want = case.long("want")
            assertEquals(name, want, TimelineRow("read", steps).elapsedMs(now))
        }
    }
}
