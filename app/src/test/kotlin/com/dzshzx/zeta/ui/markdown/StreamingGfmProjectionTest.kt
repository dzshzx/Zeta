package com.dzshzx.zeta.ui.markdown

import org.junit.Assert.assertEquals
import org.junit.Test

/**
 * 流式输出中途的“虚拟结尾”（[StreamingGfmProjection]）：没闭合的围栏、行内代码、强调补上闭合符，没写完的链接和还没确认的表格先藏起来，
 * 末尾正在输入的公式里的符号不当正文；终态原样解析。
 */
class StreamingGfmProjectionTest {
    private class Case(val name: String, val source: String, val expected: String = source)

    private val cases =
        listOf(
            Case("空的", ""),
            Case("没闭合的围栏补上同样的记号", "```kotlin\nval x = 1", "```kotlin\nval x = 1\n```"),
            Case("末尾已有换行不再补", "```kotlin\nval x\n", "```kotlin\nval x\n```"),
            Case("围栏按开头的长度和种类补", "~~~~\nx", "~~~~\nx\n~~~~"),
            Case("闭合了的围栏不补", "```\na\n```\n后面"),
            Case("行内代码补反引号", "看 `foo", "看 `foo`"),
            Case("行内代码按开头的个数补", "``a ` b", "``a ` b``"),
            Case("加粗补闭合", "**加粗", "**加粗**"),
            Case("斜体补闭合", "*斜", "*斜*"),
            Case("删除线补闭合", "~~删", "~~删~~"),
            Case("嵌套的按后开先闭补", "**粗 *斜", "**粗 *斜***"),
            Case("已闭合的强调不补", "**粗**完"),
            Case("词中间的下划线不开强调", "snake_case"),
            Case("下划线强调", "_斜", "_斜_"),
            Case("两边是空格的星号不开强调", "价格 * 2"),
            Case("转义的星号不开强调", "\\*不是强调"),
            Case("没写完的链接目标先藏起来", "看 [文档](https://exa", "看 "),
            Case("没写完的图片连感叹号一起藏", "前 ![图](http://x/a.png", "前 "),
            Case("链接目标里的括号要配平", "看 [a](https://x/(1)", "看 "),
            Case("没闭合的方括号也藏", "看 [文档", "看 "),
            Case("写完的链接不动", "[文档](https://a.b/c) 后"),
            Case("不接括号的方括号不是链接", "数组 a[0] 和"),
            Case("只有一行带竖线：可能是表头，先藏", "第一行\n结论 a | b", "第一行\n"),
            Case("空行后的表头先藏", "说明\n\n| a | b |", "说明\n\n"),
            Case("分隔行没写完：连表头一起藏", "| a | b |\n|--", ""),
            Case("表头后刚换行：先藏", "| a | b |\n", ""),
            Case("表头换行后只有缩进空格：先藏", "| a | b |\n  ", ""),
            Case("表头后空了一行：不是表格，照常显示", "| a | b |\n\n"),
            Case("表头后是带空格的空行：不是表格，照常显示", "| a | b |\n  \n"),
            Case("分隔行写完就是表格", "| a | b |\n|---|---|"),
            Case("块公式没闭合时里面的竖线不当表格", "\$\$\na | b"),
            Case("正在输入的 \\( 公式里的符号不当正文", "**粗 \\(*x", "**粗 \\(*x**"),
            Case("正在输入的 \$ 公式里的符号不当正文", "**粗 \$x_", "**粗 \$x_**"),
            Case("像货币的 \$ 照常往后看", "价格 \$4 起 *便宜", "价格 \$4 起 *便宜*"),
            Case("闭合的行内公式里的星号不算强调", "\$a*b\$ 和 *斜", "\$a*b\$ 和 *斜*"),
        )

    @Test
    fun projectsTheStreamingEnd() {
        for (case in cases) {
            assertEquals(
                case.name,
                case.expected,
                StreamingGfmProjection.project(case.source, isComplete = false),
            )
        }
    }

    @Test
    fun completeSourceIsLeftAlone() {
        for (case in cases) {
            assertEquals(
                case.name,
                case.source,
                StreamingGfmProjection.project(case.source, isComplete = true),
            )
        }
    }

    /**
     * 解析会话：流式中途按虚拟结尾解析，结果和把闭合符真写上去的终态一样；虚拟字符只在 renderedSource 里，不进 originalSource。
     * 终态按原文解析，没闭合的就是字面的记号。
     */
    @Test
    fun sessionParsesTheVirtualEndOnlyWhileStreaming() {
        for ((source, closed) in
            listOf(
                "看 `foo" to "看 `foo`",
                "**粗" to "**粗**",
                "```kotlin\nval x" to "```kotlin\nval x\n```",
                "看 [文档](https://exa" to "看 ",
            )) {
            val streaming = parseMarkdown(source, complete = false)
            assertEquals(source, streaming.originalSource)
            assertEquals(closed, streaming.renderedSource)
            assertEquals(
                source,
                describe(parseMarkdown(closed).document.blocks),
                describe(streaming.document.blocks),
            )
        }
        assertEquals(listOf("P:看 `foo"), describe(parseMarkdown("看 `foo").document.blocks))
        assertEquals(listOf("P:**粗"), describe(parseMarkdown("**粗").document.blocks))
        assertEquals(
            "还没确认的表头不显示",
            emptyList<String>(),
            describe(parseMarkdown("| a | b |", false).document.blocks),
        )
        assertEquals(listOf("P:| a | b |"), describe(parseMarkdown("| a | b |").document.blocks))
    }

    /** 引用式链接的定义可能在文末，流式中途不解析，按原文显示；终态才解析。 */
    @Test
    fun referenceLinksResolveOnlyWhenComplete() {
        val source = "[文档][1]\n\n[1]: https://x"
        assertEquals(
            listOf("P:[文档][1]"),
            describe(parseMarkdown(source, complete = false).document.blocks),
        )
        assertEquals(listOf("P:文档"), describe(parseMarkdown(source).document.blocks))
    }

    /** 解析前先把 `\(...\)` 换成等长的 `$$`：renderedSource 是换过的，originalSource 是原文。 */
    @Test
    fun texDelimitersAreNormalisedBeforeParsing() {
        val snapshot = parseMarkdown("面积 \\(x\\)")
        assertEquals("面积 \\(x\\)", snapshot.originalSource)
        assertEquals("面积 \$\$x\$\$", snapshot.renderedSource)
        assertEquals(listOf("P:面积 \\(x\\) math=[x]"), describe(snapshot.document.blocks))
    }
}
