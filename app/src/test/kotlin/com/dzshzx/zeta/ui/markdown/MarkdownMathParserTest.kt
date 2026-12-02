package com.dzshzx.zeta.ui.markdown

import org.junit.Assert.assertEquals
import org.junit.Assert.assertNull
import org.junit.Test

/**
 * 聊天排版的公式语法（ChatGfmFlavourDescriptor）：块公式 `$$...$$` 只在闭合后成块，能打断段落、护住里面的 `-`、`=`； 行内 `$...$`
 * 能贴着中文，排除货币写法。经整条解析（[StreamingGfmParserSession]）看结果，公式排版用假的。
 */
class MarkdownMathParserTest {
    private class Case(val name: String, val source: String, val expected: List<String>)

    private val cases =
        listOf(
            Case("一行的块公式", "\$\$x^2\$\$", listOf("Math:x^2")),
            Case("\\[ \\] 写的块公式", "\\[\nx^2\n\\]", listOf("Math:x^2")),
            Case("块公式打断没留空行的段落", "说明：\n\$\$\na=b\n\$\$", listOf("P:说明：", "Math:a=b")),
            Case("块公式里的 - 和 = 不拆成列表、标题", "\$\$\n- a\n= b\n\$\$", listOf("Math:- a\n= b")),
            Case("没闭合的块公式是普通段落", "\$\$\nx", listOf("P:\$\$\nx")),
            Case("空的块公式不算", "\$\$ \$\$", listOf("P:\$\$ \$\$")),
            Case("只有开头结尾、中间没内容不算", "\$\$\n\$\$", listOf("P:\$\$\n\$\$")),
            Case("块公式不跨过代码围栏", "\$\$\na\n```\n\$\$", listOf("P:\$\$\na", "Code(null):\$\$")),
            Case("引用里的块公式不带上 >", "> \$\$\n> a\n> \$\$", listOf("Quote[Math:a]")),
            Case("行内公式", "面积 \$\\pi r^2\$ 平方", listOf("P:面积 \$\\pi r^2\$ 平方 math=[\\pi r^2]")),
            Case("行内公式贴着中文", "紧贴中文\$x\$字", listOf("P:紧贴中文\$x\$字 math=[x]")),
            Case("两个货币金额不是公式", "\$4 和 \$20", listOf("P:\$4 和 \$20")),
            Case("货币区间不是公式", "\$4-\$20", listOf("P:\$4-\$20")),
            Case("货币后面的真公式照样认", "\$4 和 \$x\$", listOf("P:\$4 和 \$x\$ math=[x]")),
            Case("贴着英文字母的 \$ 不开公式", "a\$x\$b", listOf("P:a\$x\$b")),
            Case("前面紧挨英文的 \$ 不开公式", "cost\$x\$ 后", listOf("P:cost\$x\$ 后")),
            Case("后面是空格的 \$ 不开公式", "\$ x\$ 和", listOf("P:\$ x\$ 和")),
            Case("行首的 \\( \\) 仍是行内公式，不升成块", "\\(x\\)", listOf("P:\\(x\\) math=[x]")),
            Case("句中的 \\( \\)", "前 \\(x\\) 后", listOf("P:前 \\(x\\) 后 math=[x]")),
            Case("段落里的 \$\$ \$\$ 是行内排的公式", "行内 \$\$c\$\$ 块", listOf("P:行内 \$\$c\$\$ 块 math=[c]")),
            Case("链接文字里的 \$ 不当公式", "[价格 \$5\$](https://x)", listOf("P:价格 \$5\$")),
            // 行内代码前后各垫一个窄空格（U+2009）
            Case("行内代码里的 \$ 不当公式", "`\$x\$` 后", listOf("P:\u2009\$x\$\u2009 后")),
        )

    @Test
    fun formulasAreRecognisedOnlyWhereTheGrammarSays() {
        for (case in cases) {
            assertEquals(
                case.name,
                case.expected,
                describe(parseMarkdown(case.source).document.blocks),
            )
        }
    }

    /** 排不了的公式保留带定界符的原文：块公式没有版面、照样是公式块；行内公式退回原文，不算公式。 */
    @Test
    fun formulasTheEngineCannotLayOutKeepTheirSource() {
        val engine = FakeMathEngine(refuse = setOf("x^2", "y"))
        val block = parseMarkdown("\$\$x^2\$\$", engine = engine).document.blocks.single()
        block as MarkdownMath
        assertEquals("x^2", block.latex)
        assertEquals("\$\$x^2\$\$", block.rawSource)
        assertNull(block.layout)

        val inline = parseMarkdown("看 \\(y\\) 和 \$z\$", engine = engine).document.blocks
        assertEquals(listOf("P:看 \\(y\\) 和 \$z\$ math=[z]"), describe(inline))
    }

    /** 块公式的原文带着原来写的定界符（`\[`、`\]`），复制出来和模型写的一样。 */
    @Test
    fun displayMathKeepsTheOriginalDelimiters() {
        val block = parseMarkdown("\\[\nx^2\n\\]").document.blocks.single() as MarkdownMath
        assertEquals("\\[\nx^2\n\\]", block.rawSource)
        assertEquals(FakeMathEngine.Layout("x^2", displayMode = true), block.layout)
    }
}
