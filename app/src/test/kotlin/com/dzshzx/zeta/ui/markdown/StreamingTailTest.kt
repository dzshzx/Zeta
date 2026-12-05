package com.dzshzx.zeta.ui.markdown

import org.junit.Assert.assertEquals
import org.junit.Assert.assertTrue
import org.junit.Test

/** 流式中途的虚拟结尾：末尾半截的围栏、行内代码、强调、链接、表格先补齐或藏起；已经写完的不动。 */
class StreamingTailTest {
    private fun project(source: String) =
        streamingEnd(TexMathDelimiters.normalize(source)).applyTo(source)

    private val cases =
        listOf(
            "" to "",
            "```kotlin\nval x = 1" to "```kotlin\nval x = 1\n```",
            "```kotlin\nval x\n" to "```kotlin\nval x\n```",
            "~~~~\nx" to "~~~~\nx\n~~~~",
            "```\na\n```\n后面" to "```\na\n```\n后面",
            "看 `foo" to "看 `foo`",
            "``a ` b" to "``a ` b``",
            "**加粗" to "**加粗**",
            "*斜" to "*斜*",
            "~~删" to "~~删~~",
            "**粗 *斜" to "**粗 *斜***",
            "**粗**完" to "**粗**完",
            "***粗斜" to "***粗斜***",
            "***粗***" to "***粗***",
            "***粗斜***后面" to "***粗斜***后面",
            "**粗 *斜***后" to "**粗 *斜***后",
            "段落\n\n***\n\n后文" to "段落\n\n***\n\n后文",
            "段落\n\n___\n\n后文" to "段落\n\n___\n\n后文",
            "snake_case" to "snake_case",
            "_斜" to "_斜_",
            "价格 * 2" to "价格 * 2",
            "\\*不是强调" to "\\*不是强调",
            "看 [文档](https://exa" to "看 ",
            "前 ![图](http://x/a.png" to "前 ",
            "看 [a](https://x/(1)" to "看 ",
            "看 [文档" to "看 ",
            "[文档](https://a.b/c) 后" to "[文档](https://a.b/c) 后",
            "数组 a[0] 和" to "数组 a[0] 和",
            "第一行\n结论 a | b" to "第一行\n",
            "说明\n\n| a | b |" to "说明\n\n",
            "| a | b |\n|--" to "",
            "| a | b |\n" to "",
            "| a | b |\n  " to "",
            "| a | b |\n\n" to "| a | b |\n\n",
            "| a | b |\n  \n" to "| a | b |\n  \n",
            "| a | b |\n|---|---|" to "| a | b |\n|---|---|",
            "\$\$\na | b" to "\$\$\na | b",
            "**粗 \\(*x" to "**粗 \\(*x**",
            "**粗 \$x_" to "**粗 \$x_**",
            "价格 \$4 起 *便宜" to "价格 \$4 起 *便宜*",
            "\$a*b\$ 和 *斜" to "\$a*b\$ 和 *斜*",
            "```\na | b" to "```\na | b\n```",
            // 多行块公式的关闭行不再当成新的开头：后面的表头照常先藏起来
            "\$\$\nx\n\$\$\n\n| a | b |" to "\$\$\nx\n\$\$\n\n",
            "\$\$\nx\n\$\$\n\n\$\$\na | b" to "\$\$\nx\n\$\$\n\n\$\$\na | b",
            // 找行内代码的结尾不跨空行：前一段落单的反引号只是字符
            "it`s ok\n\n用 `ls` 列出 **注意" to "it`s ok\n\n用 `ls` 列出 **注意**",
            // 代码块里的行整行跳过
            "~~~\na[0\n~~~\n\n后文" to "~~~\na[0\n~~~\n\n后文",
            "~~~\nint *p;\n~~~\n后面" to "~~~\nint *p;\n~~~\n后面",
            "```\na *b\n\nc\n```\n后面" to "```\na *b\n\nc\n```\n后面",
            "说明\n\n    int *p;\n\n后面" to "说明\n\n    int *p;\n\n后面",
            "说明\n\n    a[0\n\n后面" to "说明\n\n    a[0\n\n后面",
            // 不是缩进代码：接在段落后面的续行、列表项里多缩进的段落
            "段落\n    *x" to "段落\n    *x*",
            "1. 步骤\n\n    *强调" to "1. 步骤\n\n    *强调*",
            // 引用里的表格：去掉 > 再判断分隔行
            "> | a |\n> |---|" to "> | a |\n> |---|",
            "> | a |\n> |--" to "",
            "> 说明\n>\n> | a |" to "> 说明\n>\n",
            // 块公式的开头后来不成公式（夹着 $$ 的行）时，其间以 \[ 开头的行仍是没闭合的公式，竖线不当表格
            "\$\$\n\\[ a\nx \$\$ y\n| a | b |" to "\$\$\n\\[ a\nx \$\$ y\n| a | b |",
            "\$\$\nx \$\$ y\n| a | b |" to "\$\$\nx \$\$ y\n",
            // CRLF 换行：行尾的 \r 不影响围栏闭合和列表记号的判断
            "```\r\na *b\r\n```\r\n后面 *c" to "```\r\na *b\r\n```\r\n后面 *c*",
            "1.\r\n\r\n    *强调" to "1.\r\n\r\n    *强调*",
        )

    @Test
    fun projectsTheStreamingEnd() {
        val wrong = cases.mapNotNull { (source, expected) ->
            val actual = project(source)
            if (actual == expected) null else "$source → $actual（应为 $expected）"
        }
        assertTrue(wrong.joinToString("\n"), wrong.isEmpty())
    }

    @Test
    fun completeSourceIsLeftAlone() {
        MathTypesetter.engine = fakeMathEngine()
        try {
            for ((source, _) in cases) {
                val snapshot = StreamingGfmParserSession().parse(source, true, TestInlineStyle)
                assertEquals(source, snapshot.originalSource)
                assertEquals(
                    source,
                    describe(parseBlocks(source)),
                    describe(snapshot.document.blocks),
                )
            }
        } finally {
            MathTypesetter.engine = RaTeXMathEngine
        }
    }
}
