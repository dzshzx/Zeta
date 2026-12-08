package com.dzshzx.zeta.ui.pane

import com.dzshzx.zeta.core.SessionSummary
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.i18n.UiLanguage
import java.util.TimeZone
import kotlinx.serialization.json.JsonPrimitive
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.put
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNotNull
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test

/** [SessionExporter] 与导出命名/文案边界的纯 JVM 单元测试（不依赖 Android/Robolectric，进快速门禁）。 */
class SessionExporterPureTest {
    private fun session(id: String = "s1", title: String = "", preview: String = "") =
        SessionSummary(
            id = id,
            file = "/home/u/.claude/projects/-w/$id.jsonl",
            cwd = "/w",
            title = title,
            preview = preview,
            updated = 0L,
        )

    @Test
    fun exportedMessageCoversFailedSinglePartialAndBatchOutcomes() {
        UiLanguage.within(UiLanguage.SOURCE) {
            assertEquals("导出失败", exportedMessage(0, 1))
            assertEquals("导出失败", exportedMessage(0, 3))
            assertEquals("已导出", exportedMessage(1, 1))
            assertEquals("已导出 2 个对话，3 个导出失败", exportedMessage(2, 5))
            assertEquals("已导出 4 个对话", exportedMessage(4, 4))
        }
        UiLanguage.within(UiLanguage.ENGLISH) {
            assertEquals(Strings.sidebarExportFailed(), exportedMessage(0, 2))
            assertEquals(Strings.sidebarExported(), exportedMessage(1, 1))
            assertEquals("Exported 1 conversation; 2 failed", exportedMessage(1, 3))
            assertEquals("Exported 3 conversations", exportedMessage(3, 3))
        }
    }

    @Test
    fun exportNameCleansUnsafeCharsFallsBackAndTruncates() {
        val stamp = Regex("""\d{8}-\d{4}""")
        val dirty = session(title = "  修复\\/:*?\"<>|\u0000导出\t\n  记录  ")
        val cleanedName = exportName(listOf(dirty))
        assertTrue(
            "应清洗非法文件名字符并折叠空白，实际=$cleanedName",
            Regex("""Zeta-修复导出 记录-${stamp.pattern}\.md""").matches(cleanedName),
        )

        val onlyUnsafe = session(title = "\\/:*?\"<>|\u0001\t")
        assertTrue(
            Regex(
                    """Zeta-${Regex.escape(Strings.sidebarExportNameFallback())}-${stamp.pattern}\.md""",
                )
                .matches(exportName(listOf(onlyUnsafe))),
        )

        val longPreview = "一二三四五六七八九十".repeat(6)
        val fromPreview = exportName(listOf(session(title = "", preview = longPreview)))
        assertTrue(
            Regex("""Zeta-${Regex.escape(longPreview.take(40))}-${stamp.pattern}\.md""")
                .matches(fromPreview),
        )

        val untitled = exportName(listOf(session(title = "", preview = "   ")))
        assertTrue(
            Regex("""Zeta-${Regex.escape(Strings.sidebarUntitled())}-${stamp.pattern}\.md""")
                .matches(untitled),
        )

        val longTitle = "abcdefghijklmnopqrstuvwxyz0123456789EXTRA"
        val truncatedTitle = exportName(listOf(session(title = longTitle)))
        assertTrue(
            Regex("""Zeta-${longTitle.take(40)}-${stamp.pattern}\.md""").matches(truncatedTitle),
        )
    }

    @Test
    fun exportNameFormatsBatchAndCustomExtension() {
        val batch = exportName(listOf(session("s1", "一"), session("s2", "二"), session("s3", "三")))
        assertTrue(
            Regex("""Zeta-${Regex.escape(Strings.sidebarExportManyName(3))}-\d{8}-\d{4}\.md""")
                .matches(batch),
        )

        val previous = TimeZone.getDefault()
        try {
            TimeZone.setDefault(TimeZone.getTimeZone("UTC"))
            assertEquals(
                "Zeta-设置-19700101-0000.json",
                exportFileName("设置", now = 0L, extension = "json"),
            )
            assertEquals(
                "Zeta-012345678901234567890123456789012345678-19700101-0000.md",
                exportFileName("012345678901234567890123456789012345678 90", now = 0L),
            )
        } finally {
            TimeZone.setDefault(previous)
        }
    }

    @Test
    fun maxShareCharsBoundaryAndExportedMarkdownDecoding() {
        assertEquals(200_000, MaxShareChars)
        assertFalse("恰好等于上限时允许直接分享", "a".repeat(MaxShareChars).length > MaxShareChars)
        assertTrue("超过上限 1 个字符即拦截", "a".repeat(MaxShareChars + 1).length > MaxShareChars)

        val decoded =
            exportedMarkdown(
                buildJsonObject {
                    put("title", "标题")
                    put("markdown", "# 正文")
                    put("file_name", "Zeta-标题.md")
                },
            )
        assertNotNull(decoded)
        assertEquals("标题", decoded?.title)
        assertEquals("# 正文", decoded?.markdown)
        assertEquals("Zeta-标题.md", decoded?.fileName)

        assertNull(exportedMarkdown(JsonPrimitive("not-an-object")))
        assertNull(exportedMarkdown(buildJsonObject { put("title", "缺少正文") }))
    }
}
