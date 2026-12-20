package com.dzshzx.zeta.ui.chat

import androidx.collection.LruCache
import androidx.compose.foundation.text.input.OutputTransformation
import androidx.compose.foundation.text.input.TextFieldBuffer
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.text.AnnotatedString
import androidx.compose.ui.text.SpanStyle
import androidx.compose.ui.text.buildAnnotatedString
import androidx.compose.ui.text.font.FontStyle
import androidx.compose.ui.text.style.TextDecoration
import androidx.compose.ui.unit.em
import com.dzshzx.zeta.ui.components.InlineCodeFont
import com.dzshzx.zeta.ui.components.ZetaFontWeight
import com.dzshzx.zeta.ui.components.markInlineCode
import com.dzshzx.zeta.ui.components.rememberInlineCodeBackdrop
import com.dzshzx.zeta.ui.markdown.MarkdownStyle
import com.dzshzx.zeta.ui.markdown.TexMathDelimiters

enum class ComposerMark {
    Marker,
    Bold,
    Italic,
    Strike,
    Code,
    CodeBlock,
    Heading,
    Quote,
    Bullet,
}

/** 一段要加样式的文字，[start]、[end] 按 UTF-16 下标算，左闭右开。 */
data class ComposerSpan(val mark: ComposerMark, val start: Int, val end: Int)

/** 长用户消息按换行切出的一个分段：[start] 是它在原文里的 UTF-16 偏移，[initialFence] 是进入该段前的围栏代码块状态。 */
internal data class UserTextChunk(
    val start: Int,
    val text: String,
    val initialFence: String? = null,
)

private const val USER_CHUNK_THRESHOLD = 800
private const val USER_CHUNK_SOFT_LIMIT = 360
private const val USER_CHUNK_TARGET = 600
private const val USER_CHUNK_MAX_LINES = 16

private val HeadingPrefix = Regex("^ {0,3}(#{1,6})( |$)")
private val QuotePrefix = Regex("^ {0,3}>")
private val BulletPrefix = Regex("""^\s*([-*+]|\d{1,9}[.)]) """)

private val Delims =
    listOf(
        "**" to ComposerMark.Bold,
        "__" to ComposerMark.Bold,
        "~~" to ComposerMark.Strike,
        "*" to ComposerMark.Italic,
        "_" to ComposerMark.Italic,
    )

/**
 * 把超长用户消息按换行边界切成多段，避免单块 `Text` / `SpannableString` 塞进数千个 Span 触发 `StaticLayout` 测量退化。
 * 切点只消费相邻两段之间的单个 `\n`（由外层 `Column` 换行补齐），保留空行与原文偏移；短消息直接返回单段。
 */
internal fun splitUserTextChunks(text: String): List<UserTextChunk> {
    if (text.length <= USER_CHUNK_THRESHOLD && countNewlines(text) < USER_CHUNK_MAX_LINES) {
        return listOf(UserTextChunk(start = 0, text = text, initialFence = null))
    }
    val out = ArrayList<UserTextChunk>()
    var chunkStart = 0
    var chunkFence: String? = null
    var chunkLines = 0
    var fence: String? = null
    var lineStart = 0
    while (lineStart <= text.length) {
        val nl = text.indexOf('\n', lineStart)
        val lineEnd = if (nl < 0) text.length else nl
        val line = text.substring(lineStart, lineEnd)
        fence = TexMathDelimiters.fenceAfterLine(fence, line)
        chunkLines++
        if (nl < 0) break
        val hasMore = nl + 1 < text.length
        val chunkLen = lineEnd - chunkStart
        val nextIsBlank = hasMore && text[nl + 1] == '\n'
        val shouldSplit =
            hasMore &&
                ((chunkLen >= USER_CHUNK_TARGET || chunkLines >= USER_CHUNK_MAX_LINES) ||
                    (chunkLen >= USER_CHUNK_SOFT_LIMIT && (line.isBlank() || nextIsBlank)))
        if (shouldSplit) {
            out += UserTextChunk(chunkStart, text.substring(chunkStart, lineEnd), chunkFence)
            chunkStart = nl + 1
            chunkFence = fence
            chunkLines = 0
        }
        lineStart = nl + 1
    }
    if (chunkStart <= text.length) {
        out += UserTextChunk(chunkStart, text.substring(chunkStart), chunkFence)
    }
    return out
}

/** 折叠态下截出足够填满 [collapsedLines] 并触发省略号的预览前缀，避免未展开时解析和排版全篇超长正文。 */
internal fun collapsedUserPreview(text: String, collapsedLines: Int): Pair<String, Boolean> {
    val maxLines = collapsedLines + 6
    val maxChars = maxOf(collapsedLines * 90, 900)
    var lines = 0
    var i = 0
    while (i < text.length) {
        if (text[i] == '\n') {
            lines++
            if (lines >= maxLines) return text.substring(0, i) to true
        }
        if (i >= maxChars) {
            val end =
                if (Character.isHighSurrogate(text[i]) && i + 1 < text.length) i + 2 else i + 1
            return text.substring(0, end) to (end < text.length)
        }
        i++
    }
    return text to false
}

private fun countNewlines(text: String): Int {
    var count = 0
    for (i in text.indices) if (text[i] == '\n') count++
    return count
}

fun composerMarkdownSpans(text: String, initialFence: String? = null): List<ComposerSpan> {
    val out = mutableListOf<ComposerSpan>()
    var fence = initialFence
    var offset = 0
    for (line in text.split('\n')) {
        val end = offset + line.length
        val next = TexMathDelimiters.fenceAfterLine(fence, line)
        when {
            next != fence -> {
                out += ComposerSpan(ComposerMark.CodeBlock, offset, end)
                out += ComposerSpan(ComposerMark.Marker, offset, end)
            }
            fence != null -> out += ComposerSpan(ComposerMark.CodeBlock, offset, end)
            else -> lineSpans(line, offset, out)
        }
        fence = next
        offset = end + 1
    }
    return out
}

private fun lineSpans(line: String, offset: Int, out: MutableList<ComposerSpan>) {
    HeadingPrefix.find(line)?.let {
        out += ComposerSpan(ComposerMark.Heading, offset, offset + line.length)
        out += ComposerSpan(ComposerMark.Marker, offset, offset + it.groups[1]!!.range.last + 1)
    }
    QuotePrefix.find(line)?.let {
        out += ComposerSpan(ComposerMark.Quote, offset, offset + line.length)
        out += ComposerSpan(ComposerMark.Marker, offset, offset + it.range.last + 1)
    }
    BulletPrefix.find(line)?.groups?.get(1)?.let {
        out +=
            ComposerSpan(ComposerMark.Bullet, offset + it.range.first, offset + it.range.last + 1)
    }
    val busy = BooleanArray(line.length)
    for ((s, e, run) in codeSpans(line)) {
        for (i in s until e) busy[i] = true
        out += ComposerSpan(ComposerMark.Code, offset + s, offset + e)
        out += ComposerSpan(ComposerMark.Marker, offset + s, offset + s + run)
        out += ComposerSpan(ComposerMark.Marker, offset + e - run, offset + e)
    }
    for ((mark, kind) in Delims) {
        for ((s, e) in emphasis(line, busy, mark)) {
            out += ComposerSpan(kind, offset + s, offset + e)
            out += ComposerSpan(ComposerMark.Marker, offset + s, offset + s + mark.length)
            out += ComposerSpan(ComposerMark.Marker, offset + e - mark.length, offset + e)
        }
    }
}

private fun codeSpans(line: String): List<Triple<Int, Int, Int>> {
    val found = mutableListOf<Triple<Int, Int, Int>>()
    var i = 0
    while (i < line.length) {
        if (line[i] != '`') {
            i++
            continue
        }
        val run = runOf(line, i, '`')
        val close = codeSpanClose(line, i + run, run)
        if (close >= 0) found += Triple(i, close + run, run)
        i = if (close >= 0) close + run else i + run
    }
    return found
}

private fun codeSpanClose(line: String, from: Int, run: Int): Int {
    var j = from
    while (j < line.length) {
        val n = runOf(line, j, '`')
        if (n == run) return j
        j += maxOf(n, 1)
    }
    return -1
}

private fun runOf(line: String, start: Int, char: Char): Int {
    var end = start
    while (end < line.length && line[end] == char) end++
    return end - start
}

private fun emphasis(line: String, busy: BooleanArray, mark: String): List<Pair<Int, Int>> {
    val found = mutableListOf<Pair<Int, Int>>()
    val w = mark.length
    var i = 0
    while (i + w < line.length) {
        if (!opens(line, busy, mark, i)) {
            i++
            continue
        }
        var j = i + w + 1
        while (j + w <= line.length && !busy[j] && !closes(line, mark, j)) j++
        val closed = j + w <= line.length && !busy[j]
        if (closed) found += i to j + w
        i = if (closed) j + w else j
    }
    return found
}

private fun opens(line: String, busy: BooleanArray, mark: String, i: Int): Boolean {
    if (!line.startsWith(mark, i) || busy[i]) return false
    val c = mark[0]
    val prev = line.getOrNull(i - 1)
    if (prev != null && (prev == c || prev == '\\' || c == '_' && prev.isLetterOrDigit()))
        return false
    val next = line[i + mark.length]
    return !next.isWhitespace() && next != c
}

private fun closes(line: String, mark: String, j: Int): Boolean {
    if (!line.startsWith(mark, j)) return false
    val c = mark[0]
    val prev = line[j - 1]
    if (prev.isWhitespace() || prev == c || prev == '\\') return false
    val next = line.getOrNull(j + mark.length) ?: return true
    return next != c && !(c == '_' && next.isLetterOrDigit())
}

/**
 * 把原文 [text] 按输入框里的样子着色：文字还是原文，只加样式。输入框（[ComposerMarkdownStyle]）和用户自己的消息气泡都用它， 发出去以后看到的和打字时一样。
 *
 * 颜色取回答的 Markdown 样式 [answer]：标记符号用它的 secondaryColor，引用也用它，列表记号的颜色同回答的链接。行内代码（连两头的反引号）标成
 * [markInlineCode]，字形和圆角底块同回答里的行内代码，底块由显示它的地方按排版画（[rememberInlineCodeBackdrop]），反引号就是底块左右的留白。
 * 只有落在粗体或标题范围内的标记符号才重置 `fontWeight = Body`，避免给成百上千个反引号额外挂 `TypefaceSpan`（`MetricAffectingSpan`）。
 */
fun markdownSourceText(
    text: String,
    answer: MarkdownStyle,
    initialFence: String? = null,
): AnnotatedString {
    val plainMarkerStyle = SpanStyle(color = answer.secondaryColor)
    val strongMarkerStyle =
        SpanStyle(color = answer.secondaryColor, fontWeight = ZetaFontWeight.Body)
    val boldStyle = SpanStyle(fontWeight = ZetaFontWeight.Strong)
    val italicStyle = SpanStyle(fontStyle = FontStyle.Italic)
    val strikeStyle = SpanStyle(textDecoration = TextDecoration.LineThrough)
    val headingStyle = SpanStyle(fontWeight = ZetaFontWeight.Strong, fontSize = 1.1.em)
    val quoteStyle = SpanStyle(color = answer.secondaryColor)
    val bulletStyle = SpanStyle(color = answer.inline.linkColor, fontWeight = ZetaFontWeight.Strong)
    val spans = composerMarkdownSpans(text, initialFence)
    val strongRanges = ArrayList<ComposerSpan>()
    val markers = ArrayList<ComposerSpan>()
    val content = ArrayList<ComposerSpan>(spans.size)
    for (span in spans) {
        if (span.start >= span.end) continue
        if (span.mark == ComposerMark.Marker) {
            markers += span
        } else {
            content += span
            if (span.mark == ComposerMark.Bold || span.mark == ComposerMark.Heading) {
                strongRanges += span
            }
        }
    }
    if (strongRanges.size > 1) strongRanges.sortBy { it.start }
    if (markers.size > 1 && strongRanges.isNotEmpty()) markers.sortBy { it.start }
    return buildAnnotatedString {
        append(text)
        for (span in content) {
            when (span.mark) {
                ComposerMark.Code -> markInlineCode(span.start, span.end)
                ComposerMark.Bold -> addStyle(boldStyle, span.start, span.end)
                ComposerMark.Italic -> addStyle(italicStyle, span.start, span.end)
                ComposerMark.Strike -> addStyle(strikeStyle, span.start, span.end)
                ComposerMark.CodeBlock -> addStyle(InlineCodeFont, span.start, span.end)
                ComposerMark.Heading -> addStyle(headingStyle, span.start, span.end)
                ComposerMark.Quote -> addStyle(quoteStyle, span.start, span.end)
                ComposerMark.Bullet -> addStyle(bulletStyle, span.start, span.end)
                ComposerMark.Marker -> Unit
            }
        }
        var strongIdx = 0
        for (marker in markers) {
            while (strongIdx < strongRanges.size && strongRanges[strongIdx].end <= marker.start) {
                strongIdx++
            }
            val inStrong =
                strongIdx < strongRanges.size && strongRanges[strongIdx].start < marker.end
            addStyle(
                if (inStrong) strongMarkerStyle else plainMarkerStyle,
                marker.start,
                marker.end,
            )
        }
    }
}

private data class MarkdownSourceCacheKey(
    val text: String,
    val initialFence: String?,
    val secondaryColor: Color,
    val linkColor: Color,
)

private const val SOURCE_CACHE_BUDGET = 256 * 1024
private const val SOURCE_CACHE_MIN_WEIGHT = 256
private const val SOURCE_CACHE_MAX_ENTRY = 64 * 1024

private val markdownSourceCache =
    object : LruCache<MarkdownSourceCacheKey, AnnotatedString>(SOURCE_CACHE_BUDGET) {
        override fun sizeOf(key: MarkdownSourceCacheKey, value: AnnotatedString): Int =
            maxOf(key.text.length, SOURCE_CACHE_MIN_WEIGHT)
    }

/** 带进程级 LRU 缓存的 [markdownSourceText]：用户气泡滚出 `LazyColumn` 被回收再滚回来时直接命中，避免主线程重算。 */
internal fun cachedMarkdownSourceText(
    text: String,
    answer: MarkdownStyle,
    initialFence: String? = null,
): AnnotatedString {
    if (text.length > SOURCE_CACHE_MAX_ENTRY) {
        return markdownSourceText(text, answer, initialFence)
    }
    val key =
        MarkdownSourceCacheKey(
            text = text,
            initialFence = initialFence,
            secondaryColor = answer.secondaryColor,
            linkColor = answer.inline.linkColor,
        )
    markdownSourceCache[key]?.let {
        return it
    }
    return markdownSourceText(text, answer, initialFence).also { markdownSourceCache.put(key, it) }
}

/**
 * 接到输入框 `outputTransformation` 上；只加样式、不改文字，所以光标和选区不受影响。样式见 [markdownSourceText]。
 * 输入框只收得下样式、收不下行内代码的注解， 底块由输入框按 [styled] 另画。
 */
class ComposerMarkdownStyle(private val answer: MarkdownStyle) : OutputTransformation {
    private var last: AnnotatedString? = null

    /** [text] 着好色的样子（[markdownSourceText]），输入框画行内代码的底块也用这一份。 */
    fun styled(text: String): AnnotatedString =
        last?.takeIf { it.text == text } ?: markdownSourceText(text, answer).also { last = it }

    override fun TextFieldBuffer.transformOutput() {
        for (span in styled(originalText.toString()).spanStyles) {
            addStyle(span.item, span.start, span.end)
        }
    }
}
