package com.dzshzx.zeta.ui.markdown

import org.junit.Assert.assertEquals
import org.junit.Test

class MarkdownPlainTextTest {
    @Test
    fun stripsHeadingsEmphasisLinksAndInlineCodeWhilePreservingCodeInternals() {
        val md =
            """
            ## 标题一

            这是 **粗体**、*斜体*、***粗斜体***、~~删除线~~ 与 `val x = a * b` 和 [文档](https://example.com)。

            > 引用段落与 ![图示](https://img.test/a.png) 及 <https://zeta.dev>
            """
                .trimIndent()
        val expected =
            """
            标题一

            这是 粗体、斜体、粗斜体、删除线 与 val x = a * b 和 文档。

            引用段落与 图示 及 https://zeta.dev
            """
                .trimIndent()
        assertEquals(expected, markdownToPlainText(md))
    }

    @Test
    fun preservesFencedCodeAndBlockMathVerbatim() {
        val md =
            """
            说明：

            ```kotlin
            // # not a heading
            val product = a * b * c
            ```

            $$
            E = mc^2
            $$
            """
                .trimIndent()
        val expected =
            """
            说明：

            // # not a heading
            val product = a * b * c

            E = mc^2
            """
                .trimIndent()
        assertEquals(expected, markdownToPlainText(md))
    }

    @Test
    fun formatsTablesAndListsCleanly() {
        val md =
            """
            | 名称 | 数值 |
            | --- | ---: |
            | **延迟** | `12ms` |

            - [x] 已完成项
            - [ ] 待办项
            - 普通列表项

            ---

            尾部段落
            """
                .trimIndent()
        val expected =
            """
            名称	数值
            延迟	12ms

            [x] 已完成项
            [ ] 待办项
            普通列表项

            尾部段落
            """
                .trimIndent()
        assertEquals(expected, markdownToPlainText(md))
    }

    @Test
    fun emptyInputReturnsEmpty() {
        assertEquals("", markdownToPlainText(""))
    }
}
