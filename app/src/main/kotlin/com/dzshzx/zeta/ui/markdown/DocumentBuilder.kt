package com.dzshzx.zeta.ui.markdown

import androidx.compose.ui.text.AnnotatedString
import com.dzshzx.zeta.core.isAudioFilePath
import com.dzshzx.zeta.core.isImageFilePath
import com.dzshzx.zeta.core.isVideoFilePath
import com.dzshzx.zeta.core.parseFileLinkTarget
import com.dzshzx.zeta.core.resolveLocalFileReference
import com.dzshzx.zeta.core.str
import kotlinx.serialization.json.Json
import kotlinx.serialization.json.JsonObject
import org.intellij.markdown.IElementType
import org.intellij.markdown.MarkdownElementTypes
import org.intellij.markdown.MarkdownTokenTypes
import org.intellij.markdown.ast.ASTNode
import org.intellij.markdown.flavours.gfm.GFMElementTypes
import org.intellij.markdown.flavours.gfm.GFMTokenTypes
import org.intellij.markdown.parser.MarkdownParser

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

private val AgentEmbedRegex =
    Regex(
        """<agent-embed\b([^>]*?)(?:/>|>\s*</agent-embed\s*>)""",
        setOf(RegexOption.IGNORE_CASE, RegexOption.DOT_MATCHES_ALL),
    )

private val HtmlAttrRegex = Regex("""([a-zA-Z0-9_-]+)\s*=\s*(?:"([^"]*)"|'([^']*)')""")

private val CodexVisualizeRegex = Regex("""\uE200visualize\uE202\s*(\{[^\uE201]*\})\s*\uE201""")

private val StandaloneImageLineRegex = Regex("""^[ \t]*!\[([^\]\n]*)]\(([^)\n]+)\)[ \t]*$""")

private val EmbedJson = Json { ignoreUnknownKeys = true }

/** 把 `carousel` 代码块内容按独立行 `<!-- slide -->` 拆分成多页，跳过嵌套围栏代码内的分隔符。 */
internal fun splitCarouselSlides(body: String): List<String> {
    if (body.isBlank()) return emptyList()
    val slides = ArrayList<String>()
    val current = StringBuilder()
    var fenceChar = '\u0000'
    var fenceLen = 0
    val lines = body.lines()
    for (idx in lines.indices) {
        val line = lines[idx]
        val trimmed = line.trim()
        val marker = parseFenceLine(line)
        if (fenceLen == 0) {
            if (marker != null) {
                fenceChar = marker.first
                fenceLen = marker.second
            } else if (isCarouselSlideSeparator(trimmed)) {
                val slide = current.toString().trim()
                if (slide.isNotEmpty()) slides += slide
                current.setLength(0)
                continue
            }
        } else if (
            marker != null &&
                marker.first == fenceChar &&
                marker.second >= fenceLen &&
                trimmed.all { it == fenceChar }
        ) {
            fenceChar = '\u0000'
            fenceLen = 0
        }
        if (current.isNotEmpty()) current.append('\n')
        current.append(line)
    }
    val tail = current.toString().trim()
    if (tail.isNotEmpty()) slides += tail
    return slides
}

private fun parseFenceLine(line: String): Pair<Char, Int>? {
    var i = 0
    while (i < line.length && i < 3 && line[i] == ' ') i++
    if (i >= line.length) return null
    val c = line[i]
    if (c != '`' && c != '~') return null
    var j = i
    while (j < line.length && line[j] == c) j++
    val len = j - i
    return if (len >= 3) c to len else null
}

private fun isCarouselSlideSeparator(trimmed: String): Boolean {
    if (!trimmed.startsWith("<!--") || !trimmed.endsWith("-->")) return false
    return trimmed.substring(4, trimmed.length - 3).trim().equals("slide", ignoreCase = true)
}

/** 将子文档块的起始偏移平移 [delta]，避免轮播页之间或与顶层块的 `start` 键冲突。 */
private fun shiftBlockOffsets(blocks: List<MarkdownBlock>, delta: Int): List<MarkdownBlock> {
    if (delta == 0 || blocks.isEmpty()) return blocks
    return blocks.map { shiftBlockOffset(it, delta) }
}

private fun shiftBlockOffset(block: MarkdownBlock, delta: Int): MarkdownBlock =
    when (block) {
        is MarkdownParagraph -> MarkdownParagraph(block.start + delta, block.text, block.maths)
        is MarkdownHeading ->
            MarkdownHeading(block.start + delta, block.level, block.text, block.maths)
        is MarkdownCodeBlock ->
            MarkdownCodeBlock(block.start + delta, block.language, block.code, block.closed)
        is MarkdownTableCell -> MarkdownTableCell(block.start + delta, block.text, block.maths)
        is MarkdownQuote ->
            MarkdownQuote(block.start + delta, shiftBlockOffsets(block.blocks, delta))
        is MarkdownAlert ->
            MarkdownAlert(block.start + delta, block.kind, shiftBlockOffsets(block.blocks, delta))
        is MarkdownList ->
            MarkdownList(
                block.start + delta,
                block.ordered,
                block.loose,
                block.items.map { item ->
                    MarkdownListItem(
                        item.start + delta,
                        item.number,
                        item.checked,
                        shiftBlockOffsets(item.blocks, delta),
                    )
                },
            )
        is MarkdownTable ->
            MarkdownTable(
                block.start + delta,
                block.alignments,
                block.header.map { shiftBlockOffset(it, delta) as MarkdownTableCell },
                block.rows.map { row ->
                    row.map { shiftBlockOffset(it, delta) as MarkdownTableCell }
                },
            )
        is MarkdownMath ->
            MarkdownMath(block.start + delta, block.latex, block.source, block.layout)
        is MarkdownRule -> MarkdownRule(block.start + delta)
        is MarkdownCarousel ->
            MarkdownCarousel(
                block.start + delta,
                block.slides.map { shiftBlockOffsets(it, delta) },
            )
        is MarkdownImageBlock -> MarkdownImageBlock(block.start + delta, block.path, block.alt)
        is MarkdownMediaBlock ->
            MarkdownMediaBlock(block.start + delta, block.path, block.caption, block.isVideo)
        is MarkdownEmbedBlock ->
            MarkdownEmbedBlock(block.start + delta, block.path, block.title, block.isFragment)
    }

/** 语法树转成文档模型。[context] 的原文与解析文本等长，块的偏移、公式原文都按它取。 */
internal class DocumentBuilder(
    private val context: InlineContext,
    private val parser: MarkdownParser,
    private val normalized: String,
    private val openFenceOffset: Int = -1,
) {
    private val source = context.source

    private var depth = 0

    fun blocks(nodes: List<ASTNode>): List<MarkdownBlock> = nodes.flatMap(::blockNodes)

    fun blockNodes(node: ASTNode): List<MarkdownBlock> {
        val type = node.type
        val level = HeadingLevels[type]
        return when {
            type in Separators -> emptyList()
            level != null -> listOf(heading(node, level))
            type == MarkdownElementTypes.PARAGRAPH -> paragraphBlocks(node)
            type == MarkdownElementTypes.HTML_BLOCK -> htmlBlockNodes(node)
            type == MarkdownElementTypes.CODE_FENCE -> listOf(codeFence(node))
            type == MarkdownElementTypes.CODE_BLOCK -> listOf(indentedCode(node))
            type in Containers -> listOfNotNull(container(node))
            type == GFMElementTypes.TABLE -> listOf(table(node))
            type == MarkdownTokenTypes.HORIZONTAL_RULE -> listOf(MarkdownRule(node.startOffset))
            type == GFMElementTypes.BLOCK_MATH -> listOf(blockMath(node))
            else -> listOfNotNull(rawParagraph(node))
        }
    }

    /** 与 GFM 的行内展开范围一致。保留整段上下文和绝对偏移，公式和链接仍从原文取字。 */
    private fun inlines(node: ASTNode): List<ASTNode> =
        parser.parseInline(node.type, normalized, node.startOffset, node.endOffset).children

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

    private fun rawParagraph(node: ASTNode): MarkdownBlock? {
        val raw = source.substring(node.startOffset, node.endOffset)
        val text = raw.trim()
        if (text.isEmpty()) return null
        val offset = node.startOffset + raw.indexOf(text[0])
        return MarkdownParagraph(offset, AnnotatedString(text), emptyList())
    }

    private fun htmlBlockNodes(node: ASTNode): List<MarkdownBlock> {
        val raw = source.substring(node.startOffset, node.endOffset)
        if ("<agent-embed" in raw.lowercase() || '\uE200' in raw) {
            val extracted = splitSpecialParagraph(node.startOffset, raw)
            if (extracted.isNotEmpty()) return extracted
        }
        return listOfNotNull(rawParagraph(node))
    }

    private fun paragraphBlocks(node: ASTNode): List<MarkdownBlock> {
        val raw = source.substring(node.startOffset, node.endOffset)
        val hasSpecial =
            '\uE200' in raw || raw.contains("<agent-embed", ignoreCase = true) || "![" in raw
        if (hasSpecial) {
            val extracted = splitSpecialParagraph(node.startOffset, raw)
            if (extracted.any { it !is MarkdownParagraph }) return extracted
        }
        return listOfNotNull(paragraph(node))
    }

    private fun findInlineCodeRanges(text: String): List<IntRange> {
        val ranges = ArrayList<IntRange>()
        var i = 0
        val n = text.length
        while (i < n) {
            if (text[i] == '`') {
                var ticks = 0
                while (i + ticks < n && text[i + ticks] == '`') ticks++
                val start = i
                var j = i + ticks
                var close = -1
                while (j < n) {
                    if (text[j] == '`') {
                        var run = 0
                        while (j + run < n && text[j + run] == '`') run++
                        if (run == ticks) {
                            close = j + run - 1
                            break
                        }
                        j += run
                    } else {
                        j++
                    }
                }
                if (close >= 0) {
                    ranges += start..close
                    i = close + 1
                } else {
                    i += ticks
                }
            } else {
                i++
            }
        }
        return ranges
    }

    private fun splitSpecialParagraph(baseOffset: Int, raw: String): List<MarkdownBlock> {
        val codeRanges = if ('`' in raw) findInlineCodeRanges(raw) else emptyList()
        fun insideInlineCode(range: IntRange): Boolean = codeRanges.any {
            it.first <= range.first && it.last >= range.last
        }
        val specialMatches = ArrayList<Pair<IntRange, MarkdownBlock>>()
        for (m in AgentEmbedRegex.findAll(raw)) {
            if (insideInlineCode(m.range)) continue
            parseAgentEmbed(baseOffset + m.range.first, m.groupValues[1])?.let {
                specialMatches += m.range to it
            }
        }
        for (m in CodexVisualizeRegex.findAll(raw)) {
            if (insideInlineCode(m.range)) continue
            parseCodexVisualize(baseOffset + m.range.first, m.groupValues[1])?.let {
                specialMatches += m.range to it
            }
        }
        // 按行扫描独立图片/音视频语法（排除已落在 embed 标记范围内的行）
        var lineStart = 0
        while (lineStart <= raw.length) {
            val nl = raw.indexOf('\n', lineStart).let { if (it < 0) raw.length else it }
            val line = raw.substring(lineStart, nl)
            val lineRange = lineStart until nl
            val overlaps = specialMatches.any {
                it.first.first <= lineRange.last && it.first.last >= lineRange.first
            }
            if (!overlaps && "![" in line) {
                parseStandaloneMediaOrImage(baseOffset + lineStart, line)?.let { block ->
                    val endIncl = if (nl < raw.length) nl else (nl - 1).coerceAtLeast(lineStart)
                    specialMatches += (lineStart..endIncl) to block
                }
            }
            if (nl == raw.length) break
            lineStart = nl + 1
        }
        if (specialMatches.isEmpty()) return emptyList()
        specialMatches.sortBy { it.first.first }
        val out = ArrayList<MarkdownBlock>()
        var cursor = 0
        for ((range, block) in specialMatches) {
            if (range.first < cursor) continue
            if (range.first > cursor) {
                emitSubParagraph(baseOffset + cursor, raw.substring(cursor, range.first), out)
            }
            out += block
            cursor = (range.last + 1).coerceAtMost(raw.length)
        }
        if (cursor < raw.length) {
            emitSubParagraph(baseOffset + cursor, raw.substring(cursor), out)
        }
        return out
    }

    private fun emitSubParagraph(
        baseOffset: Int,
        slice: String,
        into: MutableList<MarkdownBlock>,
    ) {
        val trimmed = slice.trim()
        if (trimmed.isEmpty()) return
        val lead = slice.indexOf(trimmed[0]).coerceAtLeast(0)
        val subParser = MarkdownParser(ChatGfmFlavourDescriptor(originalSource = trimmed))
        val subInline =
            subParser
                .parseInline(MarkdownElementTypes.PARAGRAPH, trimmed, 0, trimmed.length)
                .children
        val built =
            buildInline(
                subInline,
                InlineContext(trimmed, context.style, context.links),
            )
        if (built.text.isNotEmpty()) {
            into += MarkdownParagraph(baseOffset + lead, built.text, built.maths)
        }
    }

    private fun parseAgentEmbed(offset: Int, attrsRaw: String): MarkdownEmbedBlock? {
        val attrs = HashMap<String, String>()
        for (m in HtmlAttrRegex.findAll(attrsRaw)) {
            val k = m.groupValues[1].lowercase()
            val v = m.groupValues[2].ifEmpty { m.groupValues[3] }
            attrs[k] = decodeEntities(v)
        }
        val src = attrs["src"]?.trim().orEmpty()
        if (src.isEmpty()) return null
        val path = resolveEmbedPath(src) ?: return null
        val title = attrs["title"]?.trim().orEmpty()
        val fragRaw = attrs["fragment"]?.trim().orEmpty()
        val isFragment = fragRaw.equals("true", ignoreCase = true) || fragRaw == "1"
        return MarkdownEmbedBlock(offset, path, title, isFragment)
    }

    private fun parseCodexVisualize(offset: Int, jsonRaw: String): MarkdownEmbedBlock? {
        val obj =
            runCatching { EmbedJson.parseToJsonElement(jsonRaw) as? JsonObject }.getOrNull()
                ?: return null
        val rawPath = obj.str("path")?.trim().orEmpty()
        if (rawPath.isEmpty()) return null
        val path = resolveEmbedPath(rawPath) ?: return null
        val title = obj.str("title")?.trim().orEmpty()
        return MarkdownEmbedBlock(offset, path, title, isFragment = true)
    }

    private fun resolveEmbedPath(raw: String): String? =
        (parseFileLinkTarget(raw)
                ?: resolveLocalFileReference(
                    raw = raw,
                    cwd = context.style.cwd,
                    home = context.style.home,
                    requireLineSpec = false,
                ))
            ?.path

    private fun parseStandaloneMediaOrImage(offset: Int, line: String): MarkdownBlock? {
        val m = StandaloneImageLineRegex.matchEntire(line) ?: return null
        val alt = decodeText(m.groupValues[1].trim())
        var rawTarget = m.groupValues[2].trim()
        if (rawTarget.startsWith('<') && rawTarget.endsWith('>')) {
            rawTarget = rawTarget.substring(1, rawTarget.length - 1).trim()
        } else if (' ' in rawTarget) {
            rawTarget = rawTarget.substringBefore(' ').trim()
        }
        if (rawTarget.isEmpty()) return null
        val path = resolveEmbedPath(decodeText(rawTarget)) ?: return null
        return when {
            isAudioFilePath(path) -> MarkdownMediaBlock(offset, path, alt, isVideo = false)
            isVideoFilePath(path) -> MarkdownMediaBlock(offset, path, alt, isVideo = true)
            isImageFilePath(path) -> MarkdownImageBlock(offset, path, alt)
            else -> null
        }
    }

    private fun paragraph(node: ASTNode): MarkdownBlock? {
        val children = inlines(node)
        val only = children.singleOrNull { it.type !in Separators }
        if (only != null && only.type == GFMElementTypes.BLOCK_MATH && !isFromParenthesis(only)) {
            val raw = source.substring(only.startOffset, only.endOffset)
            val open = only.children.first()
            val close = only.children.last()
            val latex = source.substring(open.endOffset, close.startOffset).trim('\n', ' ', '\t')
            return MarkdownMath(node.startOffset, latex, raw, MathTypesetter.layout(latex, true))
        }
        val built = buildInline(children, context)
        if (built.text.isEmpty()) return null
        return MarkdownParagraph(node.startOffset, built.text, built.maths)
    }

    private fun isFromParenthesis(node: ASTNode) = source.startsWith("\\(", node.startOffset)

    private fun heading(node: ASTNode, level: Int): MarkdownBlock {
        val content =
            node.children.firstOrNull {
                it.type == MarkdownTokenTypes.ATX_CONTENT ||
                    it.type == MarkdownTokenTypes.SETEXT_CONTENT
            }
        val built = buildInline(content?.let(::inlines).orEmpty(), context)
        return MarkdownHeading(node.startOffset, level, built.text, built.maths)
    }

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
        val end = node.children.firstOrNull { it.type == MarkdownTokenTypes.CODE_FENCE_END }
        val closed = end != null && node.startOffset != openFenceOffset
        val openEnd = source.indexOf('\n', node.startOffset)
        if (openEnd < 0 || openEnd >= node.endOffset) {
            return MarkdownCodeBlock(node.startOffset, lang, "", closed = closed)
        }
        var bodyEnd =
            end?.let { source.lastIndexOf('\n', it.startOffset - 1).coerceAtLeast(openEnd) }
                ?: node.endOffset
        if (end == null && bodyEnd > openEnd + 1 && source[bodyEnd - 1] == '\n') bodyEnd--
        val lines = linesOf(node, MarkdownTokenTypes.CODE_FENCE_CONTENT, openEnd + 1, bodyEnd)
        val code = if (bodyEnd <= openEnd) "" else lines.joinToString("\n")
        if (lang.equals("carousel", ignoreCase = true) && depth < MAX_NESTING) {
            val rawSlides = splitCarouselSlides(code)
            if (rawSlides.isNotEmpty()) {
                depth++
                try {
                    var slideCursor = 0
                    val parsedSlides = rawSlides.mapIndexed { idx, slideSource ->
                        val found = code.indexOf(slideSource, slideCursor)
                        val slideBase = openEnd + 1 + if (found >= 0) found else slideCursor + idx
                        if (found >= 0) slideCursor = found + slideSource.length
                        val rawBlocks =
                            StreamingGfmParserSession()
                                .parse(slideSource, isComplete = closed, style = context.style)
                                .document
                                .blocks
                        shiftBlockOffsets(rawBlocks, slideBase)
                    }
                    return MarkdownCarousel(node.startOffset, parsedSlides)
                } finally {
                    depth--
                }
            }
        }
        return MarkdownCodeBlock(node.startOffset, lang, code, closed = closed)
    }

    private fun indentedCode(node: ASTNode): MarkdownBlock {
        val lines =
            linesOf(node, MarkdownTokenTypes.CODE_LINE, node.startOffset, node.endOffset).map {
                var cut = 0
                while (cut < INDENT && cut < it.length && it[cut] == ' ') cut++
                it.substring(cut)
            }
        val code = lines.joinToString("\n").trimEnd('\n')
        return MarkdownCodeBlock(node.startOffset, null, code, closed = true)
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
        val built = buildInline(inlines(node), context)
        return MarkdownTableCell(node.startOffset, built.text, built.maths)
    }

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

    private fun blockMath(node: ASTNode): MarkdownBlock {
        val open = node.children.first()
        val close = node.children.last()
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
