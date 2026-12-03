package com.dzshzx.zeta.ui.markdown

import androidx.compose.ui.graphics.Color

/** 测试用的公式排版：认得的都排成一个只记着原文的假版面，[refuse] 里的写法排不了。 */
internal class FakeMathEngine(private val refuse: Set<String> = emptySet()) : MathLayoutEngine {
    data class Layout(val latex: String, val displayMode: Boolean) : MathLayout

    override fun layout(latex: String, displayMode: Boolean): MathLayout? =
        if (latex in refuse) null else Layout(latex, displayMode)
}

/** 测试用的行内样式：颜色随便给两种看得出的，实际界面按主题取（见 MarkdownStyle）。 */
internal val TestInlineStyle =
    MarkdownInlineStyle(linkColor = Color(0xFF3482FF), codeBackground = Color(0x1F808080))

/** 用假的公式排版解析一段 Markdown，[complete] 为 false 时是流式输出的中途。 */
internal fun parseMarkdown(
    source: String,
    complete: Boolean = true,
    engine: MathLayoutEngine = FakeMathEngine(),
): StreamingGfmSnapshot =
    StreamingGfmParserSession(MarkdownMathLayoutCache(engine))
        .parse(source, isComplete = complete, style = TestInlineStyle)

/** 块的结构写成一行字，表驱动的用例拿它比：类型、层级、正文，行内公式另列 LaTeX。 */
internal fun describe(blocks: List<MarkdownBlock>): List<String> = blocks.map(::describe)

internal fun describe(block: MarkdownBlock): String =
    when (block) {
        is MarkdownParagraph -> "P:" + textOf(block)
        is MarkdownHeading -> "H${block.level}:" + textOf(block)
        is MarkdownCode -> "Code(${block.language}):${block.text.text}"
        is MarkdownTableCell -> textOf(block)
        is MarkdownMath -> "Math:${block.latex}"
        is MarkdownQuote -> "Quote${describe(block.blocks)}"
        is MarkdownAlert -> "Alert(${block.kind})${describe(block.blocks)}"
        is MarkdownList ->
            (if (block.ordered) "OL" else "UL") +
                (if (block.loose) "(loose)" else "") +
                block.items.map { item ->
                    val marker = item.number?.toString() ?: "-"
                    val box =
                        when (item.checked) {
                            true -> "[x]"
                            false -> "[ ]"
                            null -> ""
                        }
                    "$marker$box${describe(item.blocks)}"
                }
        is MarkdownTable ->
            "Table${block.alignments}" +
                block.header.map(::textOf) +
                block.rows.map { row -> row.map(::textOf) }
        is MarkdownRule -> "Rule"
    }

private fun textOf(block: MarkdownTextBlock): String {
    val math = block.inlineMath.map { it.latex }
    return block.text.text + if (math.isEmpty()) "" else " math=$math"
}
