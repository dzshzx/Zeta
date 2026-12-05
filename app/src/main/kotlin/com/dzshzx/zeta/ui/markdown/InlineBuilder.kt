package com.dzshzx.zeta.ui.markdown

import androidx.compose.foundation.text.appendInlineContent
import androidx.compose.ui.text.AnnotatedString
import androidx.compose.ui.text.LinkAnnotation
import androidx.compose.ui.text.SpanStyle
import androidx.compose.ui.text.TextLinkStyles
import androidx.compose.ui.text.font.FontStyle
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextDecoration
import com.dzshzx.zeta.core.isWide
import com.dzshzx.zeta.ui.components.withInlineCode
import org.intellij.markdown.IElementType
import org.intellij.markdown.MarkdownElementTypes
import org.intellij.markdown.MarkdownTokenTypes
import org.intellij.markdown.ast.ASTNode
import org.intellij.markdown.flavours.gfm.GFMElementTypes
import org.intellij.markdown.flavours.gfm.GFMTokenTypes

/**
 * 行内构建的输入。[source] 与解析的文本等长、偏移一一对应，但取的是调用方的原文（`\(` 换成的 `$$` 在这里还是 `\(`）， 所有显示出来的字都从它取。[links]
 * 是引用式链接定义（标签已规整），流式中途为 null，引用式链接一律按原文显示。
 */
internal class InlineContext(
    val source: String,
    val style: MarkdownInlineStyle,
    val links: Map<String, String>?,
)

internal class InlineResult(val text: AnnotatedString, val maths: List<InlineMath>)

/** 把一个段落（标题内容、表格单元格）的行内语法树换成富文本：记号不显示，行内公式处写原文并挂上占位键，首尾空白去掉。 */
internal fun buildInline(nodes: List<ASTNode>, context: InlineContext): InlineResult {
    val emitter = InlineEmitter(context)
    emitter.siblings(nodes)
    return emitter.finish()
}

/** 同一层兄弟里的一项：普通节点、一串强调记号、一对 `<kbd>` 包住的内容。 */
private sealed interface InlineItem {
    class Node(val node: ASTNode) : InlineItem

    class Marker(val char: Char, val start: Int, val end: Int) : InlineItem {
        val length: Int
            get() = end - start

        val pairable: Boolean
            get() = (char == '*' && length in 1..2) || (char == '~' && length == 2)
    }

    class Kbd(val content: List<ASTNode>) : InlineItem
}

private val KbdOpen = Regex("""<kbd\s*>""", RegexOption.IGNORE_CASE)
private val KbdClose = Regex("""</kbd\s*>""", RegexOption.IGNORE_CASE)
private val LineBreakTag = Regex("""<br\s*/?>""", RegexOption.IGNORE_CASE)

private val SkippedTokens: Set<IElementType> =
    setOf(
        MarkdownTokenTypes.BLOCK_QUOTE,
        GFMTokenTypes.CHECK_BOX,
        MarkdownTokenTypes.ATX_HEADER,
        MarkdownTokenTypes.SETEXT_1,
        MarkdownTokenTypes.SETEXT_2,
        MarkdownTokenTypes.LIST_BULLET,
        MarkdownTokenTypes.LIST_NUMBER,
    )

private class InlineEmitter(private val context: InlineContext) {
    private val source = context.source
    private val style = context.style
    private val out = AnnotatedString.Builder()

    /** 还没写进 [out] 的普通文字：整段一起解码转义和实体，记号切开的转义也能认出来。 */
    private val pending = StringBuilder()
    private val maths = ArrayList<InlineMath>()
    private var afterLineBreak = false
    private var justBroke = false

    private val linkStyles =
        TextLinkStyles(
            style = SpanStyle(color = style.linkColor, fontWeight = FontWeight.Medium),
            pressedStyle = SpanStyle(background = style.linkColor.copy(alpha = PRESSED_ALPHA)),
        )

    fun finish(): InlineResult {
        flush()
        val built = out.toAnnotatedString()
        val text = built.text
        var start = 0
        var end = text.length
        while (start < end && text[start].isLeadingSpace()) start++
        // 块末尾的空白全部去掉，包括行内代码收尾的窄空格：底块右缘紧贴字形，表格列宽也不被它撑开
        while (end > start && text[end - 1].isWhitespace()) end--
        if (start == 0 && end == text.length) return InlineResult(built, maths)
        val trimmed = built.subSequence(start, end)
        val shifted =
            maths
                .filter { it.start >= start && it.end <= end }
                .map {
                    InlineMath(
                        it.id,
                        it.start - start,
                        it.end - start,
                        it.latex,
                        it.layout,
                        it.padStart,
                        it.padEnd,
                    )
                }
        return InlineResult(trimmed, shifted)
    }

    private fun flush() {
        if (pending.isEmpty()) return
        out.append(decodeText(pending.toString()))
        pending.setLength(0)
    }

    /** 一层兄弟节点：先分出强调记号和 `<kbd>`，按宽松规则给记号配对，再依次写出。 */
    fun siblings(nodes: List<ASTNode>) {
        val items = plan(nodes)
        val partner = pairMarkers(items)
        val openedAt = IntArray(items.size)
        for ((index, item) in items.withIndex()) {
            when (item) {
                is InlineItem.Node -> node(item.node)
                is InlineItem.Kbd -> kbd(item.content)
                is InlineItem.Marker -> marker(item, index, partner[index], openedAt)
            }
        }
    }

    private fun marker(item: InlineItem.Marker, index: Int, partner: Int, openedAt: IntArray) {
        markText()
        when {
            partner < 0 -> pending.append(source, item.start, item.end)
            partner > index -> {
                flush()
                openedAt[index] = out.length
            }
            else -> {
                flush()
                out.addStyle(markerStyle(item), openedAt[partner], out.length)
            }
        }
    }

    private fun markerStyle(item: InlineItem.Marker): SpanStyle =
        when {
            item.char == '~' -> SpanStyle(textDecoration = TextDecoration.LineThrough)
            item.length == 2 -> strongStyle()
            else -> SpanStyle(fontStyle = FontStyle.Italic)
        }

    private fun strongStyle() = SpanStyle(fontWeight = FontWeight.Bold, color = style.emphasisColor)

    private fun plan(nodes: List<ASTNode>): List<InlineItem> {
        val items = ArrayList<InlineItem>(nodes.size)
        val kbd = KbdCloses(nodes)
        var i = 0
        while (i < nodes.size) {
            val node = nodes[i]
            val type = node.type
            if (type == MarkdownTokenTypes.EMPH || type == GFMTokenTypes.TILDE) {
                val char = source[node.startOffset]
                var j = i + 1
                while (
                    j < nodes.size &&
                        nodes[j].type == type &&
                        nodes[j].startOffset == nodes[j - 1].endOffset &&
                        source[nodes[j].startOffset] == char
                ) j++
                items += InlineItem.Marker(char, node.startOffset, nodes[j - 1].endOffset)
                i = j
                continue
            }
            val close = if (isTag(node, KbdOpen)) kbd.after(i) else -1
            if (close > 0) {
                items += InlineItem.Kbd(nodes.subList(i + 1, close))
                i = close + 1
            } else {
                items += InlineItem.Node(node)
                i++
            }
        }
        return items
    }

    private fun isTag(node: ASTNode, tag: Regex) =
        node.type == MarkdownTokenTypes.HTML_TAG && tag.matches(text(node))

    /** 一层兄弟里 `</kbd>` 的位置：第一次要找时扫一遍，之后按开头的位置往前走，落单的 `<kbd>` 很多时也不反复扫到行尾。 */
    private inner class KbdCloses(private val nodes: List<ASTNode>) {
        private var closes: IntArray? = null
        private var cursor = 0

        /** [open] 之后第一个 `</kbd>` 的下标，没有时 -1。[open] 只增不减地调用。 */
        fun after(open: Int): Int {
            val all =
                closes
                    ?: nodes.indices
                        .filter { isTag(nodes[it], KbdClose) }
                        .toIntArray()
                        .also { closes = it }
            while (cursor < all.size && all[cursor] <= open) cursor++
            return if (cursor < all.size) all[cursor] else -1
        }
    }

    /** 解析器没消化掉的 `*`、`**`、`~~` 再配一次对：开头记号后面紧跟非空白，结尾记号前面紧跟非空白，同种同长才配，就近配对。 返回每一项配上的另一项下标，没配上为 -1。 */
    private fun pairMarkers(items: List<InlineItem>): IntArray {
        val partner = IntArray(items.size) { -1 }
        val stack = ArrayList<Int>()
        for ((index, item) in items.withIndex()) {
            if (item !is InlineItem.Marker || !item.pairable) continue
            val after = source.getOrNull(item.end)
            val canOpen = after != null && !after.isWhitespace()
            val opener = if (canClose(item)) matchingOpener(items, stack, item) else -1
            if (opener >= 0) {
                val open = stack[opener]
                partner[open] = index
                partner[index] = open
                while (stack.size > opener) stack.removeAt(stack.lastIndex)
            } else if (canOpen) {
                stack += index
            }
        }
        return partner
    }

    private fun canClose(item: InlineItem.Marker): Boolean {
        val before = source.getOrNull(item.start - 1)
        return before != null && !before.isWhitespace()
    }

    /** 栈里离得最近的同种同长开头记号在栈里的下标，没有时 -1。 */
    private fun matchingOpener(items: List<InlineItem>, stack: List<Int>, item: InlineItem.Marker) =
        stack.indexOfLast {
            val other = items[it] as InlineItem.Marker
            other.char == item.char && other.length == item.length
        }

    private fun kbd(content: List<ASTNode>) {
        markText()
        flush()
        val raw = buildString {
            for (node in content) append(source, node.startOffset, node.endOffset)
        }
        out.withInlineCode(style.codeColor) { append(decodeText(raw)) }
    }

    private fun text(node: ASTNode): String = source.substring(node.startOffset, node.endOffset)

    /** 写了非空白的东西：换行后的缩进跳过、硬换行后的换行合并到此为止。 */
    private fun markText() {
        afterLineBreak = false
        justBroke = false
    }

    private fun node(node: ASTNode) {
        if (node.children.isEmpty()) leaf(node) else composite(node)
    }

    private fun leaf(node: ASTNode) {
        when (node.type) {
            MarkdownTokenTypes.EOL -> {
                if (!justBroke) pending.append('\n')
                justBroke = false
                afterLineBreak = true
            }
            MarkdownTokenTypes.WHITE_SPACE -> if (!afterLineBreak) pending.append(' ')
            MarkdownTokenTypes.HARD_LINE_BREAK -> {
                pending.append('\n')
                justBroke = true
                afterLineBreak = true
            }
            in SkippedTokens -> Unit
            MarkdownTokenTypes.HTML_TAG ->
                if (LineBreakTag.matches(text(node))) {
                    // 和硬换行一样：紧跟的换行合并进来，下一行行首的空白跳过
                    pending.append('\n')
                    justBroke = true
                    afterLineBreak = true
                } else {
                    markText()
                    pending.append(text(node))
                }
            GFMTokenTypes.GFM_AUTOLINK -> {
                markText()
                val raw = text(node)
                val url = if (raw.startsWith("www.", ignoreCase = true)) "https://$raw" else raw
                link(url) { pending.append(raw) }
            }
            else -> {
                markText()
                pending.append(source, node.startOffset, node.endOffset)
            }
        }
    }

    private fun composite(node: ASTNode) {
        markText()
        when (node.type) {
            MarkdownElementTypes.CODE_SPAN -> codeSpan(node)
            MarkdownElementTypes.STRONG -> styled(node, MarkdownTokenTypes.EMPH, 2, strongStyle())
            MarkdownElementTypes.EMPH ->
                styled(node, MarkdownTokenTypes.EMPH, 1, SpanStyle(fontStyle = FontStyle.Italic))
            GFMElementTypes.STRIKETHROUGH ->
                styled(
                    node,
                    GFMTokenTypes.TILDE,
                    2,
                    SpanStyle(textDecoration = TextDecoration.LineThrough),
                )
            MarkdownElementTypes.INLINE_LINK -> inlineLink(node)
            MarkdownElementTypes.FULL_REFERENCE_LINK,
            MarkdownElementTypes.SHORT_REFERENCE_LINK -> referenceLink(node)
            MarkdownElementTypes.AUTOLINK -> autolink(node)
            MarkdownElementTypes.IMAGE -> image(node)
            GFMElementTypes.INLINE_MATH,
            GFMElementTypes.BLOCK_MATH -> math(node)
            else -> siblings(node.children)
        }
    }

    /** 强调类节点：去掉两头的分隔记号（最多 [max] 个），中间按样式写。 */
    private fun styled(node: ASTNode, delimiter: IElementType, max: Int, span: SpanStyle) {
        val children = node.children
        var lead = 0
        while (lead < max && lead < children.size && children[lead].type == delimiter) lead++
        var trail = 0
        while (
            trail < lead &&
                children.size - 1 - trail > lead &&
                children[children.size - 1 - trail].type == delimiter
        ) trail++
        val count = minOf(lead, trail)
        flush()
        val start = out.length
        siblings(children.subList(count, children.size - count))
        flush()
        out.addStyle(span, start, out.length)
    }

    private fun codeSpan(node: ASTNode) {
        val children = node.children
        val first = children.first()
        val last = children.last()
        if (first === last || last.type != MarkdownTokenTypes.BACKTICK) {
            pending.append(text(node))
            return
        }
        var code = source.substring(first.endOffset, last.startOffset).replace('\n', ' ')
        if (code.length >= 2 && code.startsWith(' ') && code.endsWith(' ') && code.isNotBlank()) {
            code = code.substring(1, code.length - 1)
        }
        flush()
        out.withInlineCode(style.codeColor) { append(code) }
    }

    /** 能放行的网址写成可点链接，不放行时只写文字（文字里的其他样式保留）。 */
    private inline fun link(url: String?, content: () -> Unit) {
        val safe = url?.let(::safeLinkUrl)
        flush()
        if (safe == null) {
            content()
            flush()
            return
        }
        out.pushLink(LinkAnnotation.Url(safe, linkStyles))
        content()
        flush()
        out.pop()
    }

    private fun linkText(node: ASTNode?): List<ASTNode> {
        val children = node?.children ?: return emptyList()
        if (children.size < 2) return emptyList()
        return children.subList(1, children.size - 1)
    }

    private fun destination(node: ASTNode): String? {
        val dest =
            node.children.firstOrNull { it.type == MarkdownElementTypes.LINK_DESTINATION }
                // 自动链接先于链接认出：`(<https://…>)` 的目标是一个自动链接节点
                ?: node.children.firstOrNull { it.type == MarkdownElementTypes.AUTOLINK }
        var raw = dest?.let(::text) ?: return null
        if (raw.startsWith('<') && raw.endsWith('>')) raw = raw.substring(1, raw.length - 1)
        return decodeText(raw)
    }

    private fun inlineLink(node: ASTNode) {
        val label = node.children.firstOrNull { it.type == MarkdownElementTypes.LINK_TEXT }
        link(destination(node)) { siblings(linkText(label)) }
    }

    private fun referenceTarget(node: ASTNode): String? {
        val links = context.links ?: return null
        val label = node.children.firstOrNull { it.type == MarkdownElementTypes.LINK_LABEL }
        return label?.let { links[normalizeLinkLabel(text(it))] }
    }

    private fun referenceLink(node: ASTNode) {
        val target = referenceTarget(node)
        if (target == null) {
            pending.append(text(node))
            return
        }
        val label =
            node.children.firstOrNull { it.type == MarkdownElementTypes.LINK_TEXT }
                ?: node.children.firstOrNull { it.type == MarkdownElementTypes.LINK_LABEL }
        link(target) { siblings(linkText(label)) }
    }

    private fun autolink(node: ASTNode) {
        val inner = node.children.firstOrNull { it.type == MarkdownTokenTypes.AUTOLINK }
        if (inner == null) {
            pending.append(text(node))
            return
        }
        val url = text(inner)
        link(url) { pending.append(url) }
    }

    /** 图片不加载，显示成替代文字（为空时显示地址），地址能放行时是可点的链接。 */
    private fun image(node: ASTNode) {
        val target =
            node.children.firstOrNull {
                it.type == MarkdownElementTypes.INLINE_LINK ||
                    it.type == MarkdownElementTypes.FULL_REFERENCE_LINK ||
                    it.type == MarkdownElementTypes.SHORT_REFERENCE_LINK
            }
        if (target == null) {
            pending.append(text(node))
            return
        }
        val url =
            if (target.type == MarkdownElementTypes.INLINE_LINK) destination(target)
            else referenceTarget(target)
        val label =
            target.children.firstOrNull { it.type == MarkdownElementTypes.LINK_TEXT }
                ?: target.children.firstOrNull { it.type == MarkdownElementTypes.LINK_LABEL }
        val alt = linkText(label).joinToString("") { text(it) }
        if (url == null && target.type != MarkdownElementTypes.INLINE_LINK) {
            pending.append(text(node))
            return
        }
        link(url) { pending.append(alt.ifEmpty { url.orEmpty() }) }
    }

    /** 行内公式：排得了时写原文（换行换成空格）并挂占位键；排不了时原文照普通文字显示。 */
    private fun math(node: ASTNode) {
        val open = node.children.first()
        val close = node.children.last()
        val start = node.startOffset
        val end = node.endOffset
        val raw = source.substring(start, end)
        val latex = source.substring(open.endOffset, close.startOffset).trim()
        val layout = MathTypesetter.layout(latex, display = false)
        flush()
        if (layout == null) {
            out.append(raw)
            return
        }
        val id = "$MATH_ID_PREFIX${maths.size}"
        val at = out.length
        out.appendInlineContent(id, raw.replace('\n', ' '))
        maths += InlineMath(id, at, out.length, latex, layout, wideBefore(start), wideAfter(end))
    }

    private fun wideBefore(start: Int): Boolean {
        val c = source.getOrNull(start - 1) ?: return false
        return !c.isWhitespace() && c.isWide()
    }

    private fun wideAfter(end: Int): Boolean {
        var i = end
        while (i < source.length && source[i] in "*_~") i++
        val c = source.getOrNull(i) ?: return false
        return !c.isWhitespace() && c.isWide()
    }

    private companion object {
        const val PRESSED_ALPHA = 0.12f
        const val MATH_ID_PREFIX = "zeta.math."
    }
}

/** 块首要去掉的空白：普通空格、制表、换行。块首行内代码前面的窄空格保留，它是底块左边的留白。 */
private fun Char.isLeadingSpace() = this == ' ' || this == '\t' || this == '\n' || this == '\r'

/** 引用式链接的标签规整：去掉方括号，不分大小写，连续空白算一个。 */
internal fun normalizeLinkLabel(label: String): String =
    label.trim().removePrefix("[").removeSuffix("]").trim().lowercase().replace(Whitespace, " ")

private val Whitespace = Regex("""\s+""")

private const val ASCII_PUNCTUATION = """!"#$%&'()*+,-./:;<=>?@[\]^_`{|}~"""
private const val MAX_ENTITY_NAME = 9

private val NamedEntities =
    mapOf(
        "amp" to "&",
        "lt" to "<",
        "gt" to ">",
        "quot" to "\"",
        "apos" to "'",
        "nbsp" to " ",
        "copy" to "©",
        "reg" to "®",
        "trade" to "™",
        "hellip" to "…",
        "mdash" to "—",
        "ndash" to "–",
        "times" to "×",
        "middot" to "·",
    )

/** 普通文字的解码：反斜杠转义 ASCII 标点只留那个标点；数字实体和认得的具名实体换成对应字符，其余原样。 */
internal fun decodeText(raw: String): String {
    if (raw.indexOf('\\') < 0 && raw.indexOf('&') < 0) return raw
    val out = StringBuilder(raw.length)
    var i = 0
    while (i < raw.length) {
        val c = raw[i]
        if (c == '\\' && i + 1 < raw.length && raw[i + 1] in ASCII_PUNCTUATION) {
            out.append(raw[i + 1])
            i += 2
        } else if (c == '&') {
            val entity = entityAt(raw, i)
            if (entity == null) {
                out.append(c)
                i++
            } else {
                out.append(entity.first)
                i = entity.second
            }
        } else {
            out.append(c)
            i++
        }
    }
    return out.toString()
}

/** [at] 处（`&`）的实体：认得时返回（替换文字，实体之后的位置），否则 null。 */
private fun entityAt(raw: String, at: Int): Pair<String, Int>? {
    // 实体名最长 MAX_ENTITY_NAME 个字符：`;` 只在这个范围里找，不往后扫整段
    var semi = -1
    for (k in at + 1 until minOf(raw.length, at + MAX_ENTITY_NAME + 2)) {
        if (raw[k] == ';') {
            semi = k
            break
        }
    }
    if (semi < 0 || semi == at + 1) return null
    val name = raw.substring(at + 1, semi)
    val value = if (name.startsWith('#')) numericEntity(name.substring(1)) else NamedEntities[name]
    return value?.let { it to semi + 1 }
}

private fun numericEntity(digits: String): String? {
    val hex = digits.startsWith('x') || digits.startsWith('X')
    val body = if (hex) digits.substring(1) else digits
    if (body.isEmpty()) return null
    val code = body.toIntOrNull(if (hex) 16 else 10) ?: return null
    val valid =
        code in 1..Character.MAX_CODE_POINT &&
            code !in Character.MIN_SURROGATE.code..Character.MAX_SURROGATE.code
    return if (valid) String(Character.toChars(code)) else null
}
