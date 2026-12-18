package com.dzshzx.zeta.ui.markdown

import androidx.compose.ui.graphics.Color

internal val TestInlineStyle = MarkdownInlineStyle(linkColor = Color(0xFF3482FF))

internal fun parseBlocks(source: String, complete: Boolean = true): List<MarkdownBlock> =
    StreamingGfmParserSession().parse(source, complete, TestInlineStyle).document.blocks

internal fun describe(blocks: List<MarkdownBlock>): String =
    if (blocks.isEmpty()) "（无块）" else blocks.joinToString(", ") { describe(it) }

private fun describe(block: MarkdownBlock): String =
    when (block) {
        is MarkdownParagraph -> "段落\"${block.text.text}\"" + maths(block)
        is MarkdownHeading -> "标题${block.level}\"${block.text.text}\"" + maths(block)
        is MarkdownCodeBlock -> "代码(${block.language ?: "无"})\"${block.code}\""
        is MarkdownTableCell -> "\"${block.text.text}\""
        is MarkdownMath -> "公式\"${block.latex}\""
        is MarkdownQuote -> "引用[${describe(block.blocks)}]"
        is MarkdownAlert -> "提示(${block.kind})[${describe(block.blocks)}]"
        is MarkdownList -> describeList(block)
        is MarkdownTable -> describeTable(block)
        is MarkdownRule -> "分隔线"
        is MarkdownCarousel -> "轮播[${block.slides.joinToString(" | ") { describe(it) }}]"
        is MarkdownImageBlock -> "图片(${block.alt})\"${block.path}\""
        is MarkdownMediaBlock ->
            (if (block.isVideo) "视频" else "音频") + "(${block.caption})\"${block.path}\""
        is MarkdownEmbedBlock -> "嵌入(${block.title},frag=${block.isFragment})\"${block.path}\""
    }

private fun maths(block: MarkdownTextBlock): String =
    if (block.maths.isEmpty()) "" else " 公式=[${block.maths.joinToString(", ") { it.latex }}]"

private fun describeList(list: MarkdownList): String {
    val kind = (if (list.ordered) "有序" else "无序") + if (list.loose) "(松散)" else ""
    val items =
        list.items.joinToString(", ") { item ->
            val mark = if (list.ordered) item.number.toString() else "-"
            val box =
                when (item.checked) {
                    true -> "[x]"
                    false -> "[ ]"
                    null -> ""
                }
            "$mark$box:[${describe(item.blocks)}]"
        }
    return "$kind[$items]"
}

private fun describeTable(table: MarkdownTable): String {
    val align =
        table.alignments.joinToString(",") {
            when (it) {
                MarkdownColumnAlign.Start -> "左"
                MarkdownColumnAlign.Center -> "中"
                MarkdownColumnAlign.End -> "右"
            }
        }
    val header = table.header.joinToString(",") { "\"${it.text.text}\"" }
    val rows =
        table.rows.joinToString(", ") { row ->
            row.joinToString(",", "[", "]") { "\"${it.text.text}\"" }
        }
    return "表格 对齐[$align] 表头[$header] 行[$rows]"
}

internal fun fakeMathEngine(vararg rejected: String) = MathEngine { latex, _ ->
    if (latex in rejected) null else MathLayout(widthEm = 1f, heightEm = 0.7f, depthEm = 0.2f)
}
