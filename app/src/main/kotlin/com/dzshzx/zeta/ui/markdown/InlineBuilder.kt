package com.dzshzx.zeta.ui.markdown

import androidx.compose.foundation.text.appendInlineContent
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.text.AnnotatedString
import androidx.compose.ui.text.LinkAnnotation
import androidx.compose.ui.text.SpanStyle
import androidx.compose.ui.text.TextLinkStyles
import androidx.compose.ui.text.font.FontStyle
import androidx.compose.ui.text.style.TextDecoration
import com.dzshzx.zeta.core.FileLinkTarget
import com.dzshzx.zeta.core.isWide
import com.dzshzx.zeta.core.parseFileLinkTarget
import com.dzshzx.zeta.core.resolveLocalFileReference
import com.dzshzx.zeta.core.toCanonicalFileUrl
import com.dzshzx.zeta.ui.components.ZetaFontWeight
import com.dzshzx.zeta.ui.components.withInlineCode
import org.intellij.markdown.IElementType
import org.intellij.markdown.MarkdownElementTypes
import org.intellij.markdown.MarkdownTokenTypes
import org.intellij.markdown.ast.ASTNode
import org.intellij.markdown.flavours.gfm.GFMElementTypes
import org.intellij.markdown.flavours.gfm.GFMTokenTypes

internal class InlineContext(
    val source: String,
    val style: MarkdownInlineStyle,
    val links: Map<String, String>?,
)

internal class InlineResult(val text: AnnotatedString, val maths: List<InlineMath>)

internal fun buildInline(nodes: List<ASTNode>, context: InlineContext): InlineResult {
    val emitter = InlineEmitter(context)
    emitter.siblings(nodes)
    return emitter.finish()
}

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

    private val pending = StringBuilder()
    private val maths = ArrayList<InlineMath>()
    private val linkRanges = ArrayList<IntRange>()
    private var afterLineBreak = false
    private var justBroke = false
    private var linkNesting = 0
    private var activeLinkDepth = 0

    private val linkStyles =
        TextLinkStyles(
            style = SpanStyle(color = style.linkColor, fontWeight = ZetaFontWeight.MarkdownLink),
            pressedStyle = SpanStyle(background = style.linkColor.copy(alpha = PRESSED_ALPHA)),
        )

    fun finish(): InlineResult {
        flush()
        val built = out.toAnnotatedString()
        val text = built.text
        var start = 0
        var end = text.length
        while (start < end && text[start].isTrimSpace()) start++
        while (end > start && text[end - 1].isTrimSpace()) end--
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
        var needsDecode = false
        var maybeFileLine = false
        var seenDotOrSlash = false
        val len = pending.length
        for (i in 0 until len) {
            val c = pending[i]
            when {
                c == '\\' || c == '&' -> needsDecode = true
                c == '.' || c == '/' -> seenDotOrSlash = true
                c == ':' && seenDotOrSlash && i + 1 < len && pending[i + 1] in '0'..'9' ->
                    maybeFileLine = true
            }
        }
        if (!needsDecode && !(linkNesting == 0 && maybeFileLine)) {
            out.append(pending)
            pending.setLength(0)
            return
        }
        val decoded = if (needsDecode) decodeText(pending.toString()) else pending.toString()
        pending.setLength(0)
        if (
            linkNesting == 0 && (if (needsDecode) hasPotentialFileLine(decoded) else maybeFileLine)
        ) {
            appendTextWithBareFileLinks(decoded)
        } else {
            out.append(decoded)
        }
    }

    private fun hasPotentialFileLine(text: CharSequence): Boolean {
        var seenDotOrSlash = false
        val len = text.length
        for (i in 0 until len) {
            val c = text[i]
            if (c == '.' || c == '/') {
                seenDotOrSlash = true
            } else if (c == ':' && seenDotOrSlash && i + 1 < len && text[i + 1] in '0'..'9') {
                return true
            }
        }
        return false
    }

    private fun appendTextWithBareFileLinks(decoded: String) {
        var cursor = 0
        for (match in BareFileLineRegex.findAll(decoded)) {
            val raw = match.value
            val startIdx = match.range.first
            val endIdx = match.range.last + 1
            if (startIdx < cursor) continue
            // 排除紧跟在协议后的 URL 片段（如 https://host/a.go:12）
            if (startIdx >= 2 && decoded[startIdx - 1] == '/' && decoded[startIdx - 2] == '/') {
                continue
            }
            val target =
                resolveLocalFileReference(
                    raw = raw,
                    cwd = style.cwd,
                    home = style.home,
                    requireLineSpec = true,
                ) ?: continue
            if (startIdx > cursor) out.append(decoded, cursor, startIdx)
            pushedLink(toCanonicalFileUrl(target)) { out.append(raw) }
            cursor = endIdx
        }
        if (cursor < decoded.length) out.append(decoded, cursor, decoded.length)
    }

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
                if (item.char == '*' && item.length == 2) {
                    applyStrong(openedAt[partner], out.length)
                } else {
                    out.addStyle(markerStyle(item), openedAt[partner], out.length)
                }
            }
        }
    }

    private fun markerStyle(item: InlineItem.Marker): SpanStyle =
        when {
            item.char == '~' -> SpanStyle(textDecoration = TextDecoration.LineThrough)
            else -> SpanStyle(fontStyle = FontStyle.Italic)
        }

    /** 加粗字重施加在整段（含链接），强调色只施加在非链接片段上，避免 `**[a](u)**` 压掉链接蓝色。 */
    private fun applyStrong(start: Int, end: Int) {
        if (end <= start) return
        if (style.emphasisColor == Color.Unspecified || activeLinkDepth > 0) {
            out.addStyle(SpanStyle(fontWeight = ZetaFontWeight.Strong), start, end)
            return
        }
        val hasOverlap = linkRanges.any { it.first < end && it.last >= start }
        if (!hasOverlap) {
            out.addStyle(
                SpanStyle(fontWeight = ZetaFontWeight.Strong, color = style.emphasisColor),
                start,
                end,
            )
            return
        }
        out.addStyle(SpanStyle(fontWeight = ZetaFontWeight.Strong), start, end)
        var cursor = start
        for (range in linkRanges) {
            if (range.last < cursor) continue
            if (range.first >= end) break
            val gapEnd = minOf(range.first, end)
            if (gapEnd > cursor) {
                out.addStyle(SpanStyle(color = style.emphasisColor), cursor, gapEnd)
            }
            cursor = maxOf(cursor, range.last + 1)
            if (cursor >= end) break
        }
        if (cursor < end) {
            out.addStyle(SpanStyle(color = style.emphasisColor), cursor, end)
        }
    }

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
        out.withInlineCode(inlineCodeColor()) { append(decodeText(raw)) }
    }

    private fun inlineCodeColor(): Color =
        if (activeLinkDepth > 0) Color.Unspecified else style.codeColor

    private fun text(node: ASTNode): String = source.substring(node.startOffset, node.endOffset)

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
                val decoded = decodeEntities(raw)
                val url =
                    if (decoded.startsWith("www.", ignoreCase = true)) "https://$decoded"
                    else decoded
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
            MarkdownElementTypes.STRONG -> styledStrong(node)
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

    private fun styled(node: ASTNode, delimiter: IElementType, max: Int, span: SpanStyle) {
        val (start, end) = emitDelimited(node, delimiter, max)
        out.addStyle(span, start, end)
    }

    private fun styledStrong(node: ASTNode) {
        val (start, end) = emitDelimited(node, MarkdownTokenTypes.EMPH, 2)
        applyStrong(start, end)
    }

    private fun emitDelimited(node: ASTNode, delimiter: IElementType, max: Int): Pair<Int, Int> {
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
        return start to out.length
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
        val fileTarget =
            if (linkNesting == 0) {
                resolveLocalFileReference(
                    raw = code,
                    cwd = style.cwd,
                    home = style.home,
                    requireLineSpec = false,
                    requireSlashOrLineSpec = true,
                )
            } else {
                null
            }
        if (fileTarget != null) {
            pushedLink(toCanonicalFileUrl(fileTarget)) {
                out.withInlineCode(inlineCodeColor()) { append(code) }
            }
        } else {
            out.withInlineCode(inlineCodeColor()) { append(code) }
        }
    }

    private fun normalizeLinkTarget(url: String?): String? {
        if (url == null) return null
        val trimmed = url.trim()
        if (trimmed.isEmpty()) return null
        if (trimmed.startsWith("file://", ignoreCase = true)) {
            return parseFileLinkTarget(trimmed)?.let(::toCanonicalFileUrl) ?: trimmed
        }
        safeLinkUrl(trimmed)?.let {
            return it
        }
        val local: FileLinkTarget =
            resolveLocalFileReference(
                raw = trimmed,
                cwd = style.cwd,
                home = style.home,
                isLinkTarget = true,
            ) ?: return null
        return toCanonicalFileUrl(local)
    }

    private inline fun link(url: String?, content: () -> Unit) {
        val safe = if (linkNesting == 0) normalizeLinkTarget(url)?.let(::safeLinkUrl) else null
        flush()
        linkNesting++
        try {
            if (safe == null) {
                content()
                flush()
            } else {
                pushedLink(safe) {
                    content()
                    flush()
                }
            }
        } finally {
            linkNesting--
        }
    }

    /** 把 [content] 写出的文字整段做成指向 [url] 的链接，并记下区间，供粗体等后加的颜色避开。 */
    private inline fun pushedLink(url: String, content: () -> Unit) {
        val start = out.length
        out.pushLink(LinkAnnotation.Url(url, linkStyles))
        activeLinkDepth++
        try {
            content()
        } finally {
            activeLinkDepth--
            out.pop()
            if (out.length > start) linkRanges += start until out.length
        }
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
        link(decodeEntities(url)) { pending.append(url) }
    }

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

        // 字符类写全：`\w` 在 Android 上含汉字，在 JVM（单元测试）上不含。
        val BareFileLineRegex =
            Regex(
                """(?<![A-Za-z0-9_/:@\\])((?:~/|\.\.?/|/|[A-Za-z]:/)?[A-Za-z0-9_.\-]+(?:/[A-Za-z0-9_.\-]+)*\.[A-Za-z][A-Za-z0-9]{0,9}:[0-9]+(?::[0-9]+|-[0-9]+)?)(?![A-Za-z0-9_/])""",
            )
    }
}

private fun Char.isTrimSpace() =
    this == ' ' || this == '\t' || this == '\n' || this == '\r' || this == '\u200B'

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

/** 仅解码 HTML 字符实体（不处理反斜杠转义），用于自动链接的目标网址与展示一致。 */
internal fun decodeEntities(raw: String): String {
    if (raw.indexOf('&') < 0) return raw
    val out = StringBuilder(raw.length)
    var i = 0
    while (i < raw.length) {
        val c = raw[i]
        if (c == '&') {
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
