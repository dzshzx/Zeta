package com.dzshzx.zeta.ui.markdown

import org.junit.Assert.assertEquals
import org.junit.Assert.assertNull
import org.junit.Assert.assertSame
import org.junit.Test

/** LaTeX 的 `\(...\)`、`\[...\]` 在解析前等长换成 `$$`：只换能确认是公式的，代码、转义和没闭合的保持原文。 */
class TexMathDelimitersTest {
    private class Case(val name: String, val source: String, val expected: String = source)

    private val cases =
        listOf(
            Case("行内公式", "面积 \\(\\pi r^2\\) 平方米", "面积 \$\$\\pi r^2\$\$ 平方米"),
            Case("一行两个", "\\(a\\) 和 \\(b\\)", "\$\$a\$\$ 和 \$\$b\$\$"),
            Case("行内公式可以跨一个换行", "\\(a +\nb\\)", "\$\$a +\nb\$\$"),
            Case("行内公式遇到空行不再配对", "\\(a\n\nb\\)"),
            Case("行内公式遇到只有空白的行也不配对", "\\(a\n  \nb\\)"),
            Case("没闭合的保持原文", "看 \\(x + 1"),
            Case("内容为空不算公式", "\\( \\)"),
            Case("转义的反斜杠后面不是定界符", "路径 \\\\(x\\)"),
            Case("块公式独占一行", "\\[\nx^2\n\\]", "\$\$\nx^2\n\$\$"),
            Case("块公式一行写完", "\\[x^2\\]", "\$\$x^2\$\$"),
            Case("块公式前后可以有空格", "  \\[x\\]  ", "  \$\$x\$\$  "),
            Case("块公式里可以有空行", "\\[\na\n\nb\n\\]", "\$\$\na\n\nb\n\$\$"),
            Case("前面有字时不是块公式（Markdown 转义的方括号）", "arr\\[0\\] = 1"),
            Case("前面有字、后面没字也不是块公式", "数组 a\\[0\\]"),
            Case("后面有字时不是块公式", "\\[x\\] 是什么"),
            Case("块公式不跨进代码围栏", "\\[\na\n```\n\\]\n```"),
            Case("行内代码里的不换", "`\\(x\\)` 和 \\(y\\)", "`\\(x\\)` 和 \$\$y\$\$"),
            Case("多个反引号的行内代码", "``a ` \\(x\\)`` \\(y\\)", "``a ` \\(x\\)`` \$\$y\$\$"),
            Case("没闭合的反引号只是普通字符", "`a \\(x\\)", "`a \$\$x\$\$"),
            Case("行内代码不跨空行", "`a\n\n\\(x\\)`", "`a\n\n\$\$x\$\$`"),
            Case("围栏代码里的不换", "```\n\\(x\\)\n```\n\\(y\\)", "```\n\\(x\\)\n```\n\$\$y\$\$"),
            Case("波浪线围栏", "~~~\n\\(x\\)\n~~~\n\\(y\\)", "~~~\n\\(x\\)\n~~~\n\$\$y\$\$"),
            Case("围栏里短一截的记号不闭合", "````\n```\n\\(x\\)\n````", "````\n```\n\\(x\\)\n````"),
            Case("围栏里另一种记号不闭合", "```\n~~~\n\\(x\\)\n```"),
            Case("没闭合的围栏一直到文末", "```kotlin\n\\(x\\)"),
            Case("缩进四格不算围栏", "    ```\n\\(x\\)", "    ```\n\$\$x\$\$"),
        )

    @Test
    fun replacesOnlyConfirmedFormulasKeepingOffsets() {
        for (case in cases) {
            val actual = TexMathDelimiters.normalize(case.source)
            assertEquals(case.name, case.expected, actual)
            assertEquals("${case.name}：长度不变", case.source.length, actual.length)
        }
    }

    @Test
    fun sourceWithoutDelimitersIsReturnedAsIs() {
        val source = "没有公式，只有 \$x\$ 和 `code`"
        assertSame(source, TexMathDelimiters.normalize(source))
    }

    @Test
    fun fenceClosesOnlyWithTheSameMarkerAtLeastAsLong() {
        assertEquals("```", TexMathDelimiters.fenceAfterLine(null, "```kotlin"))
        assertEquals("~~~~", TexMathDelimiters.fenceAfterLine(null, "   ~~~~"))
        assertNull("缩进四格不开围栏", TexMathDelimiters.fenceAfterLine(null, "    ```"))
        assertNull("两个反引号不开围栏", TexMathDelimiters.fenceAfterLine(null, "``"))
        assertNull(TexMathDelimiters.fenceAfterLine("```", "````"))
        assertEquals("短了不闭合", "````", TexMathDelimiters.fenceAfterLine("````", "```"))
        assertEquals("换了记号不闭合", "```", TexMathDelimiters.fenceAfterLine("```", "~~~"))
        assertEquals("后面还有字不闭合", "```", TexMathDelimiters.fenceAfterLine("```", "``` x"))
        assertEquals("普通行不动", "```", TexMathDelimiters.fenceAfterLine("```", "\\(x\\)"))
    }
}
