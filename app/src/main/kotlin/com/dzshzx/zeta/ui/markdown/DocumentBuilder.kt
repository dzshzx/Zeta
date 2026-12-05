package com.dzshzx.zeta.ui.markdown

import androidx.compose.ui.text.AnnotatedString
import org.intellij.markdown.IElementType
import org.intellij.markdown.MarkdownElementTypes
import org.intellij.markdown.MarkdownTokenTypes
import org.intellij.markdown.ast.ASTNode
import org.intellij.markdown.flavours.gfm.GFMElementTypes
import org.intellij.markdown.flavours.gfm.GFMTokenTypes

private val HeadingLevels: Map<IElementType, Int> =
    mapOf(
        MarkdownElementTypes.ATX_1 to 1,
        MarkdownElementTypes.ATX_2 to 2,
        MarkdownElementTypes.ATX_3 to 3,
        MarkdownElementTypes.ATX_4 to 4,
        MarkdownElementTypes.ATX_5 to 5,
        MarkdownElementTypes.ATX_6 to 6,
        MarkdownElementTypes.SETEXT_1 to 1,
        MarkdownElementTypes.SETEXT_2 to 2,
    )

/** 块之间的记号：不成块。 */
private val Separators: Set<IElementType> =
    setOf(
        MarkdownTokenTypes.EOL,
        MarkdownTokenTypes.WHITE_SPACE,
        MarkdownTokenTypes.BLOCK_QUOTE,
        MarkdownTokenTypes.LIST_BULLET,
        MarkdownTokenTypes.LIST_NUMBER,
        GFMTokenTypes.CHECK_BOX,
        GFMTokenTypes.ALERT_TITLE,
        MarkdownElementTypes.LINK_DEFINITION,
    )

private val Containers: Set<IElementType> =
    setOf(
        MarkdownElementTypes.BLOCK_QUOTE,
        GFMElementTypes.ALERT,
        MarkdownElementTypes.UNORDERED_LIST,
        MarkdownElementTypes.ORDERED_LIST,
    )

private val AlertKinds = MarkdownAlertKind.entries.associateBy { it.name.uppercase() }

/** 语法树转成文档模型。[context] 的原文与解析文本等长，块的偏移、公式原文都按它取。 */
internal class DocumentBuilder(private val context: InlineContext) {
    private val source = context.source

    /** 正在构建的容器（引用、提示块、列表）层数。 */
    private var depth = 0

    fun blocks(nodes: List<ASTNode>): List<MarkdownBlock> = nodes.mapNotNull(::block)

    fun block(node: ASTNode): MarkdownBlock? {
        val type = node.type
        val level = HeadingLevels[type]
        return when {
            type in Separators -> null
            level != null -> heading(node, level)
            type == MarkdownElementTypes.PARAGRAPH -> paragraph(node)
            type == MarkdownElementTypes.CODE_FENCE -> codeFence(node)
            type == MarkdownElementTypes.CODE_BLOCK -> indentedCode(node)
            type in Containers -> container(node)
            type == GFMElementTypes.TABLE -> table(node)
            type == MarkdownTokenTypes.HORIZONTAL_RULE -> MarkdownRule(node.startOffset)
            type == GFMElementTypes.BLOCK_MATH -> blockMath(node)
            else -> rawParagraph(node)
        }
    }

    private fun inline(nodes: List<ASTNode>) = buildInline(nodes, context)

    /** 引用、提示块、列表。嵌套超过 [MAX_NESTING] 层时这一层整段按原文显示：文档和界面都逐层递归（构建、组合、测量）， 几千层的引用或列表会压爆线程栈。 */
    private fun container(node: ASTNode): MarkdownBlock? {
        if (depth >= MAX_NESTING) return rawParagraph(node)
        depth++
        try {
            return when (node.type) {
                MarkdownElementTypes.BLOCK_QUOTE ->
                    MarkdownQuote(node.startOffset, blocks(node.children))
                GFMElementTypes.ALERT -> alert(node)
                else -> list(node)
            }
        } finally {
            depth--
        }
    }

    /** 认不出的块（HTML 块等）：原文去掉首尾空白，不做行内处理，宁可露出标记也不丢内容。 */
    private fun rawParagraph(node: ASTNode): MarkdownBlock? {
        val raw = source.substring(node.startOffset, node.endOffset)
        val text = raw.trim()
        if (text.isEmpty()) return null
        val offset = node.startOffset + raw.indexOf(text[0])
        return MarkdownParagraph(offset, AnnotatedString(text), emptyList())
    }

    private fun paragraph(node: ASTNode): MarkdownBlock? {
        val significant = node.children.filter { it.type !in Separators }
        val only = significant.singleOrNull()
        if (only != null && only.type == GFMElementTypes.BLOCK_MATH && !isFromParenthesis(only)) {
            val raw = source.substring(only.startOffset, only.endOffset)
            val open = only.children.first()
            val close = only.children.last()
            val latex = source.substring(open.endOffset, close.startOffset).trim('\n', ' ', '\t')
            return MarkdownMath(node.startOffset, latex, raw, MathTypesetter.layout(latex, true))
        }
        val built = inline(node.children)
        if (built.text.isEmpty()) return null
        return MarkdownParagraph(node.startOffset, built.text, built.maths)
    }

    /** 这个 `$$` 原文是 `\(`：语义上是行内公式。 */
    private fun isFromParenthesis(node: ASTNode) = source.startsWith("\\(", node.startOffset)

    private fun heading(node: ASTNode, level: Int): MarkdownBlock {
        val content =
            node.children.firstOrNull {
                it.type == MarkdownTokenTypes.ATX_CONTENT ||
                    it.type == MarkdownTokenTypes.SETEXT_CONTENT
            }
        val built = inline(content?.children.orEmpty())
        return MarkdownHeading(node.startOffset, level, built.text, built.maths)
    }

    /** [node] 范围里 `[from, to)` 的各行，按行找落在行里的 [type] 子节点取字，没有的行是空行。 */
    private fun linesOf(node: ASTNode, type: IElementType, from: Int, to: Int): List<String> {
        if (to < from) return emptyList()
        val parts = node.children.filter { it.type == type }
        val lines = ArrayList<String>()
        // 子节点按位置排好了序：游标只往前走，每个子节点只看一次
        var cursor = 0
        var lineStart = from
        while (true) {
            val newline = source.indexOf('\n', lineStart).let { if (it < 0 || it > to) to else it }
            while (cursor < parts.size && parts[cursor].startOffset < lineStart) cursor++
            val part = parts.getOrNull(cursor)?.takeIf { it.startOffset <= newline }
            lines +=
                part?.let { source.substring(it.startOffset, minOf(it.endOffset, newline)) } ?: ""
            if (newline >= to) break
            lineStart = newline + 1
        }
        return lines
    }

    private fun codeFence(node: ASTNode): MarkdownBlock {
        val lang =
            node.children
                .firstOrNull { it.type == MarkdownTokenTypes.FENCE_LANG }
                ?.let { source.substring(it.startOffset, it.endOffset).trim() }
                ?.split(' ', '\t')
                ?.firstOrNull()
                ?.takeIf { it.isNotEmpty() }
        val openEnd = source.indexOf('\n', node.startOffset)
        if (openEnd < 0 || openEnd >= node.endOffset) {
            return MarkdownCodeBlock(node.startOffset, lang, "")
        }
        val end = node.children.firstOrNull { it.type == MarkdownTokenTypes.CODE_FENCE_END }
        var bodyEnd =
            end?.let { source.lastIndexOf('\n', it.startOffset - 1).coerceAtLeast(openEnd) }
                ?: node.endOffset
        if (end == null && bodyEnd > openEnd + 1 && source[bodyEnd - 1] == '\n') bodyEnd--
        val lines = linesOf(node, MarkdownTokenTypes.CODE_FENCE_CONTENT, openEnd + 1, bodyEnd)
        val code = if (bodyEnd <= openEnd) "" else lines.joinToString("\n")
        return MarkdownCodeBlock(node.startOffset, lang, code)
    }

    private fun indentedCode(node: ASTNode): MarkdownBlock {
        val lines =
            linesOf(node, MarkdownTokenTypes.CODE_LINE, node.startOffset, node.endOffset).map {
                var cut = 0
                while (cut < INDENT && cut < it.length && it[cut] == ' ') cut++
                it.substring(cut)
            }
        val code = lines.joinToString("\n").trimEnd('\n')
        return MarkdownCodeBlock(node.startOffset, null, code)
    }

    private fun alert(node: ASTNode): MarkdownBlock {
        val title = node.children.firstOrNull { it.type == GFMTokenTypes.ALERT_TITLE }
        val name =
            title
                ?.let { source.substring(it.startOffset, it.endOffset) }
                ?.trim()
                ?.removePrefix("[!")
                ?.removeSuffix("]")
                ?.uppercase()
        val kind = AlertKinds[name] ?: MarkdownAlertKind.Note
        return MarkdownAlert(node.startOffset, kind, blocks(node.children))
    }

    private fun list(node: ASTNode): MarkdownBlock {
        val ordered = node.type == MarkdownElementTypes.ORDERED_LIST
        val itemNodes = node.children.filter { it.type == MarkdownElementTypes.LIST_ITEM }
        val first =
            itemNodes.firstOrNull()?.children?.firstOrNull {
                it.type == MarkdownTokenTypes.LIST_NUMBER
            }
        val startNumber =
            first
                ?.let { source.substring(it.startOffset, it.endOffset) }
                ?.takeWhile { it == ' ' || it.isDigit() }
                ?.trim()
                ?.toIntOrNull() ?: 1
        var loose = false
        val items = itemNodes.mapIndexed { index, item ->
            val content = item.children.filter { it.type !in Separators }
            if (index > 0 && blankBetween(itemNodes[index - 1].endOffset, item.startOffset)) {
                loose = true
            }
            for (k in 1 until content.size) {
                if (blankBetween(content[k - 1].endOffset, content[k].startOffset)) loose = true
            }
            val box = item.children.firstOrNull { it.type == GFMTokenTypes.CHECK_BOX }
            val checked = box?.let {
                source.substring(it.startOffset, it.endOffset).contains('x', true)
            }
            MarkdownListItem(item.startOffset, startNumber + index, checked, blocks(content))
        }
        return MarkdownList(node.startOffset, ordered, loose, items)
    }

    /** 两块之间有没有空行（只有空白和引用记号 `>` 的行也算）。 */
    private fun blankBetween(from: Int, to: Int): Boolean {
        if (to <= from) return false
        val lines = source.substring(from, to).split('\n')
        for (k in 1 until lines.size - 1) if (lines[k].all { it.isWhitespace() || it == '>' })
            return true
        return false
    }

    private fun table(node: ASTNode): MarkdownBlock {
        val header = node.children.firstOrNull { it.type == GFMElementTypes.HEADER }
        val headerCells = header?.children.orEmpty().filter { it.type == GFMTokenTypes.CELL }
        val columns = headerCells.size
        val separator =
            node.children
                .firstOrNull { it.type == GFMTokenTypes.TABLE_SEPARATOR }
                ?.let { source.substring(it.startOffset, it.endOffset) }
        val alignments = alignments(separator, columns)
        val rows =
            node.children
                .filter { it.type == GFMElementTypes.ROW }
                .map { row ->
                    val cells = row.children.filter { it.type == GFMTokenTypes.CELL }
                    List(columns) { col ->
                        cells.getOrNull(col)?.let(::cell) ?: emptyCell(row, col, columns)
                    }
                }
        return MarkdownTable(node.startOffset, alignments, headerCells.map(::cell), rows)
    }

    private fun cell(node: ASTNode): MarkdownTableCell {
        val built = inline(node.children)
        return MarkdownTableCell(node.startOffset, built.text, built.maths)
    }

    /**
     * 补出来的空单元格：没有对应原文，编号取负数，不会和真实块重复（文字为空，查找永远命中不了它）。各行的行尾偏移互不相同， 乘数比列数多 1，同一张表里每个 (行, 列)
     * 落在各自的号段上，列再多也不重复。
     */
    private fun emptyCell(row: ASTNode, col: Int, columns: Int) =
        MarkdownTableCell(
            -(row.endOffset * (columns + 1) + col + 1),
            AnnotatedString(""),
            emptyList(),
        )

    private fun alignments(separator: String?, columns: Int): List<MarkdownColumnAlign> {
        val specs =
            separator
                ?.trim()
                ?.removePrefix("|")
                ?.removeSuffix("|")
                ?.split('|')
                ?.map { it.trim() }
                .orEmpty()
        return List(columns) { col ->
            val spec = specs.getOrNull(col).orEmpty()
            when {
                spec.length > 1 && spec.startsWith(':') && spec.endsWith(':') ->
                    MarkdownColumnAlign.Center
                spec.endsWith(':') -> MarkdownColumnAlign.End
                else -> MarkdownColumnAlign.Start
            }
        }
    }

    /** 块级公式：LaTeX 是开、关定界符之间的各行（不含容器记号）用换行接起来；原文保留原定界符。 */
    private fun blockMath(node: ASTNode): MarkdownBlock {
        val open = node.children.first()
        val close = node.children.last()
        // 公式节点的原文至少有开头的 `$$`，去掉首尾空白后不会是空的
        if (open === close || close.type != GFMTokenTypes.DOLLAR) return rawParagraph(node)!!
        val pieces = linesOf(node, MarkdownTokenTypes.TEXT, open.endOffset, close.startOffset)
        val body = pieces.joinToString("\n")
        val latex = body.trim('\n', ' ', '\t')
        val raw =
            source.substring(open.startOffset, open.endOffset) +
                body +
                source.substring(close.startOffset, close.endOffset)
        return MarkdownMath(node.startOffset, latex, raw, MathTypesetter.layout(latex, true))
    }

    private companion object {
        const val INDENT = 4
        const val MAX_NESTING = 16
    }
}

/** 文中的引用式链接定义：规整后的标签 → 网址，同一标签以第一个为准。 */
internal fun collectLinkDefinitions(root: ASTNode, source: String): Map<String, String> {
    val links = LinkedHashMap<String, String>()
    fun visit(node: ASTNode) {
        if (node.type == MarkdownElementTypes.LINK_DEFINITION) {
            val label = node.children.firstOrNull { it.type == MarkdownElementTypes.LINK_LABEL }
            val dest =
                node.children.firstOrNull { it.type == MarkdownElementTypes.LINK_DESTINATION }
            if (label != null && dest != null) {
                var url = source.substring(dest.startOffset, dest.endOffset)
                if (url.startsWith('<') && url.endsWith('>')) url = url.substring(1, url.length - 1)
                links.putIfAbsent(
                    normalizeLinkLabel(source.substring(label.startOffset, label.endOffset)),
                    decodeText(url),
                )
            }
            return
        }
        node.children.forEach(::visit)
    }
    visit(root)
    return links
}
