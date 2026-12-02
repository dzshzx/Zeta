package com.dzshzx.zeta.ui.markdown

import androidx.compose.ui.graphics.Color
import org.intellij.markdown.flavours.gfm.GFMFlavourDescriptor
import org.intellij.markdown.parser.MarkdownParser
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNotSame
import org.junit.Assert.assertSame
import org.junit.Test

/** GFM 语法树转成界面画的块：各种块的结构，流式追加时前面的块复用同一实例。 */
class MarkdownDocumentBuilderTest {
    private class Case(val name: String, val source: String, val expected: List<String>)

    private val cases =
        listOf(
            Case(
                "ATX 与 Setext 标题",
                "# 一\n## 二\n三\n===\n四\n---",
                listOf("H1:一", "H2:二", "H1:三", "H2:四"),
            ),
            Case(
                "围栏代码只取语言的第一个词",
                "```kotlin title\nval x = 1\n```",
                listOf("Code(kotlin):val x = 1"),
            ),
            Case("没写语言的围栏", "```\na\n\nb\n```", listOf("Code(null):a\n\nb")),
            Case("缩进代码去掉四格", "    code\n      more", listOf("Code(null):code\n  more")),
            Case("有序列表从第一项的序号数起", "3. a\n4. b", listOf("OL[3[P:a], 4[P:b]]")),
            Case("紧凑列表", "- a\n- b", listOf("UL[-[P:a], -[P:b]]")),
            Case("项之间空一行是松散列表", "- a\n\n- b", listOf("UL(loose)[-[P:a], -[P:b]]")),
            Case("列表后面的空行不算松散", "- a\n- b\n\n后文", listOf("UL[-[P:a], -[P:b]]", "P:后文")),
            Case("任务列表", "- [x] 做完\n- [ ] 没做", listOf("UL[-[x][P:做完], -[ ][P:没做]]")),
            Case("嵌套列表", "- 外\n  - 内", listOf("UL[-[P:外, UL[-[P:内]]]]")),
            Case(
                "表格：对齐、缺的单元格补空、多的丢掉",
                "| a | b | c |\n|:-|:-:|-:|\n| 1 | 2 |\n| 1 | 2 | 3 | 4 |",
                listOf("Table[Start, Center, End][a, b, c][[1, 2, ], [1, 2, 3]]"),
            ),
            Case("提示块认得种类", "> [!WARNING]\n> 小心", listOf("Alert(Warning)[P:小心]")),
            Case("提示块种类不分大小写", "> [!tip]\n> 提示", listOf("Alert(Tip)[P:提示]")),
            Case("引用", "> 引用\n>\n> 第二段", listOf("Quote[P:引用, P:第二段]")),
            Case("分隔线", "***", listOf("Rule")),
            Case("认不出的块按原文显示", "<div>html</div>", listOf("P:<div>html</div>")),
            Case("引用式链接按定义解析，定义本身不显示", "[文档][1]\n\n[1]: https://x", listOf("P:文档")),
        )

    @Test
    fun blocksFollowTheSyntaxTree() {
        for (case in cases) {
            assertEquals(
                case.name,
                case.expected,
                describe(parseMarkdown(case.source).document.blocks),
            )
        }
    }

    /** 列表项的圆点跟着项里第一个有字的块一起显现；整篇参与显现的块都列在 revealKeys 里，表格按单元格。 */
    @Test
    fun revealKeysCoverEveryTextBlock() {
        val document = parseMarkdown("- 甲\n- 乙\n\n| a |\n|---|\n| 1 |\n\n***").document
        val list = document.blocks[0] as MarkdownList
        val first = list.items[0]
        assertEquals(
            RevealBlockKey((first.blocks.single() as MarkdownParagraph).offset),
            first.markerRevealKey,
        )
        val table = document.blocks[1] as MarkdownTable
        val expected =
            list.items.map { (it.blocks.single() as MarkdownParagraph).revealKey } +
                table.header.map { it.revealKey } +
                table.rows.flatten().map { it.revealKey }
        assertEquals(expected.toSet(), document.revealKeys)
    }

    /** 流式追加时尾部以外的块源码没变，直接复用上一次的实例；行内样式换了就整体重建。 */
    @Test
    fun unchangedBlocksAreReusedUntilTheStyleChanges() {
        val builder = MarkdownDocumentBuilder(MarkdownMathLayoutCache(FakeMathEngine()))
        fun build(source: String, style: MarkdownInlineStyle = MarkdownInlineStyle.Default) =
            builder.build(
                root = MarkdownParser(GFMFlavourDescriptor()).buildMarkdownTreeFromString(source),
                renderedSource = source,
                links = null,
                style = style,
            )
        val first = build("第一段\n\n第二")
        val second = build("第一段\n\n第二段写完了")
        assertSame(first.blocks[0], second.blocks[0])
        assertNotSame(first.blocks[1], second.blocks[1])
        assertEquals(listOf("P:第一段", "P:第二段写完了"), describe(second.blocks))

        val restyled =
            build("第一段\n\n第二段写完了", MarkdownInlineStyle.Default.copy(linkColor = Color.Red))
        assertNotSame(second.blocks[0], restyled.blocks[0])
    }
}
