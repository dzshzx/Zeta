package com.dzshzx.zeta.ui.markdown

import org.junit.Assert.assertEquals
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
        )

    @Test
    fun projectsTheStreamingEnd() {
        for ((source, expected) in cases) assertEquals(source, expected, project(source))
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
