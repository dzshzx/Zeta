package com.dzshzx.zeta.ui.markdown

import androidx.compose.ui.graphics.Color
import androidx.compose.ui.text.AnnotatedString
import androidx.compose.ui.text.TextStyle
import androidx.compose.ui.unit.sp
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNotNull
import org.junit.Assert.assertNull
import org.junit.Assert.assertSame
import org.junit.Assert.assertTrue
import org.junit.Test

/** 纯 JVM 测试：紧凑列表虚拟化门槛修正与 [LazyMarkdownEntry.contentType] 常量映射。 */
class MarkdownListPerfTest {
    private val style = testMarkdownStyle()

    @Test
    fun buildVirtualizedMarkdownFlattensIntroPlusCompactList() {
        val markdown = buildString {
            append("以下是十条紧凑列表项：\n")
            for (i in 1..10) {
                append("- 列表项 $i 内容\n")
            }
        }
        val document = parseStaticDocument(markdown, style.inline)
        assertEquals("应解析为 1 段导语 + 1 个列表块", 2, document.blocks.size)

        val blocks = buildVirtualizedMarkdown(document, style, reveal = null, minBlocks = 4)
        assertNotNull("1 段导语 + 10 项紧凑列表必须启用虚拟化", blocks)
        assertEquals("应展开为 1 段导语 + 10 个列表项条目", 11, blocks!!.entries.size)
        assertEquals("md:Paragraph", blocks.entries.first().contentType)
        assertTrue(blocks.entries.drop(1).all { it.contentType == "md:ListItem" })
    }

    @Test
    fun buildVirtualizedMarkdownEarlyExitsForShortNonListOrTinyList() {
        val twoParagraphs = parseStaticDocument("第一段。\n\n第二段。", style.inline)
        assertNull(
            "不足 minBlocks 且无列表时应早退返回 null",
            buildVirtualizedMarkdown(twoParagraphs, style, reveal = null, minBlocks = 4),
        )

        val tinyList = parseStaticDocument("导语：\n- 一\n- 二\n- 三", style.inline)
        assertNull(
            "1 段导语 + 3 项列表（总条目 4 < 6）应保持整块渲染",
            buildVirtualizedMarkdown(tinyList, style, reveal = null, minBlocks = 4),
        )
    }

    @Test
    fun lazyMarkdownEntryContentTypeUsesStableConstantsPerBlockKind() {
        val samples =
            listOf(
                MarkdownParagraph(0, AnnotatedString("p"), emptyList()) to "md:Paragraph",
                MarkdownHeading(1, 2, AnnotatedString("h"), emptyList()) to "md:Heading",
                MarkdownCodeBlock(2, "kt", "val x = 1") to "md:CodeBlock",
                MarkdownTableCell(3, AnnotatedString("c"), emptyList()) to "md:TableCell",
                MarkdownQuote(4, emptyList()) to "md:Quote",
                MarkdownAlert(5, MarkdownAlertKind.Note, emptyList()) to "md:Alert",
                MarkdownList(6, false, false, emptyList()) to "md:List",
                MarkdownTable(7, emptyList(), emptyList(), emptyList()) to "md:Table",
                MarkdownMath(8, "x", "\$\$x\$\$", null) to "md:Math",
                MarkdownRule(9) to "md:Rule",
                MarkdownCarousel(10, emptyList()) to "md:Carousel",
                MarkdownImageBlock(11, "/a.png") to "md:ImageBlock",
                MarkdownMediaBlock(12, "/a.mp4") to "md:MediaBlock",
                MarkdownEmbedBlock(13, "/a.html") to "md:EmbedBlock",
            )
        for ((block, expected) in samples) {
            val e1 = LazyMarkdownEntry("k1", block.start, block, null, null, 0f, null)
            val e2 = LazyMarkdownEntry("k2", block.start, block, null, null, 0f, null)
            assertEquals(expected, e1.contentType)
            assertSame("应返回编译器驻留字面量常量", e1.contentType, e2.contentType)
        }
        val listItemEntry = LazyMarkdownEntry("i1", 0, null, null, null, 0f, null)
        assertEquals("md:ListItem", listItemEntry.contentType)
    }

    private fun testMarkdownStyle(): MarkdownStyle {
        val body = TextStyle(fontSize = 16.sp, lineHeight = 25.sp)
        val headings =
            listOf(
                TextStyle(fontSize = 20.sp, lineHeight = 28.sp),
                TextStyle(fontSize = 18.sp, lineHeight = 26.sp),
                TextStyle(fontSize = 17.sp, lineHeight = 24.sp),
                TextStyle(fontSize = 16.sp, lineHeight = 24.sp),
                TextStyle(fontSize = 16.sp, lineHeight = 24.sp),
                TextStyle(fontSize = 16.sp, lineHeight = 24.sp),
            )
        val table = TextStyle(fontSize = 14.sp, lineHeight = 21.sp)
        val alertColors = AlertColors(Color.Blue, Color.Blue)
        return MarkdownStyle(
            tone = MarkdownTone.Answer,
            inline = MarkdownInlineStyle(linkColor = Color.Blue),
            secondaryColor = Color.DarkGray,
            textColor = Color.Black,
            body = body,
            headings = headings,
            code = table,
            table = table,
            tableHeader = table,
            orderedMarker = body,
            codeLabel = table,
            alertTitle = TextStyle(fontSize = 14.sp),
            hairline = Color.LightGray,
            divider = Color.LightGray,
            container = Color.White,
            quoteBar = Color.LightGray,
            checked = Color.Blue,
            alerts = MarkdownAlertKind.entries.associateWith { alertColors },
            mathSize = 17.sp,
            quoteMathSize = 16.sp,
            gapScale = 1f,
            metrics = ListMetrics(11f, 10f, 6f, 8f, 5f, 5f, 4f),
        )
    }
}
