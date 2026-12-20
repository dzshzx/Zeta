package com.dzshzx.zeta.ui.chat

import androidx.collection.LruCache
import androidx.compose.foundation.text.input.OutputTransformation
import androidx.compose.foundation.text.input.TextFieldBuffer
import androidx.compose.ui.text.AnnotatedString
import androidx.compose.ui.text.SpanStyle
import androidx.compose.ui.text.buildAnnotatedString
import androidx.compose.ui.text.font.FontStyle
import androidx.compose.ui.text.style.TextDecoration
import androidx.compose.ui.unit.em
import com.dzshzx.zeta.core.safeCut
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
 * 切点只消费相邻两段之间的单个 `\n`（由外层 `Column` 换行补齐），保留空行与原文偏移；短消息直接返回单段。 注意：分段必须留在同一个 `LazyColumn` 条目内（避免破坏
 * `KeepReadingPosition` 与 `ChatFindDriver` 索引）；若后续外包 `TextSelectionContainer`，需保留段间 `\n` 或自定义拼接。
 */
internal fun splitUserTextChunks(text: String): List<UserTextChunk> {
    if (text.length <= USER_CHUNK_THRESHOLD && !hasAtLeastNewlines(text, USER_CHUNK_MAX_LINES)) {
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
        if (nl < 0 || nl + 1 >= text.length) break
        val line = text.substring(lineStart, nl)
        fence = TexMathDelimiters.fenceAfterLine(fence, line)
        chunkLines++
        val chunkLen = nl - chunkStart
        val nextIsBlank = text[nl + 1] == '\n'
        val shouldSplit =
            (chunkLen >= USER_CHUNK_TARGET || chunkLines >= USER_CHUNK_MAX_LINES) ||
                (chunkLen >= USER_CHUNK_SOFT_LIMIT && (line.isBlank() || nextIsBlank))
        if (shouldSplit) {
            out += UserTextChunk(chunkStart, text.substring(chunkStart, nl), chunkFence)
            chunkStart = nl + 1
            chunkFence = fence
            chunkLines = 0
        }
        lineStart = nl + 1
    }
    out += UserTextChunk(chunkStart, text.substring(chunkStart), chunkFence)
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
            val end = safeCut(text, i + 1)
            return text.substring(0, end) to (end < text.length)
        }
        i++
    }
    return text to false
}

/** 按与 [FindSegments] 相同的分段契约判断 [text] 是否命中 [query]：单行词直接短路扫全文，含换行的词逐段匹配，避免跨切点误展开。 */
internal fun hasUserChunkMatch(text: String, query: String): Boolean {
    if (query.isEmpty()) return false
    if (query.indexOf('\n') < 0) return text.contains(query, ignoreCase = true)
    return splitUserTextChunks(text).any { it.text.contains(query, ignoreCase = true) }
}

private fun hasAtLeastNewlines(text: String, limit: Int): Boolean {
    var count = 0
    for (i in text.indices) {
        if (text[i] == '\n' && ++count >= limit) return true
    }
    return false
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
    val firstTick = line.indexOf('`')
    if (firstTick < 0) return emptyList()
    val starts = ArrayList<Int>()
    val lens = ArrayList<Int>()
    var i = firstTick
    while (i < line.length) {
        if (line[i] != '`') {
            i++
            continue
        }
        val run = runOf(line, i, '`')
        starts += i
        lens += run
        i += run
    }
    if (starts.size < 2) return emptyList()
    val nextSame = IntArray(starts.size) { -1 }
    val lastByLen = HashMap<Int, Int>(starts.size)
    for (idx in starts.lastIndex downTo 0) {
        val len = lens[idx]
        lastByLen[len]?.let { nextSame[idx] = it }
        lastByLen[len] = idx
    }
    val found = ArrayList<Triple<Int, Int, Int>>()
    var idx = 0
    while (idx < starts.size) {
        val closeIdx = nextSame[idx]
        if (closeIdx >= 0) {
            found += Triple(starts[idx], starts[closeIdx] + lens[closeIdx], lens[idx])
            idx = closeIdx + 1
        } else {
            idx++
        }
    }
    return found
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

private val BoldStyle = SpanStyle(fontWeight = ZetaFontWeight.Strong)
private val ItalicStyle = SpanStyle(fontStyle = FontStyle.Italic)
private val StrikeStyle = SpanStyle(textDecoration = TextDecoration.LineThrough)
private val HeadingStyle = SpanStyle(fontWeight = ZetaFontWeight.Strong, fontSize = 1.1.em)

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
    val bulletStyle = SpanStyle(color = answer.inline.linkColor, fontWeight = ZetaFontWeight.Strong)
    val spans = composerMarkdownSpans(text, initialFence)
    val strongRanges = ArrayList<ComposerSpan>()
    val markers = ArrayList<ComposerSpan>()
    return buildAnnotatedString {
        append(text)
        for (span in spans) {
            if (span.start >= span.end) continue
            when (span.mark) {
                ComposerMark.Marker -> markers += span
                ComposerMark.Code -> markInlineCode(span.start, span.end)
                ComposerMark.Bold -> {
                    strongRanges += span
                    addStyle(BoldStyle, span.start, span.end)
                }
                ComposerMark.Italic -> addStyle(ItalicStyle, span.start, span.end)
                ComposerMark.Strike -> addStyle(StrikeStyle, span.start, span.end)
                ComposerMark.CodeBlock -> addStyle(InlineCodeFont, span.start, span.end)
                ComposerMark.Heading -> {
                    strongRanges += span
                    addStyle(HeadingStyle, span.start, span.end)
                }
                ComposerMark.Quote -> addStyle(plainMarkerStyle, span.start, span.end)
                ComposerMark.Bullet -> addStyle(bulletStyle, span.start, span.end)
            }
        }
        if (strongRanges.size > 1) strongRanges.sortBy { it.start }
        if (markers.size > 1 && strongRanges.isNotEmpty()) markers.sortBy { it.start }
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
    val secondaryColorValue: ULong,
    val linkColorValue: ULong,
)

private const val SOURCE_CACHE_BUDGET = 256 * 1024
private const val SOURCE_CACHE_MIN_WEIGHT = 256
private const val SOURCE_CACHE_MAX_ENTRY = 64 * 1024
private const val SOURCE_CACHE_SPAN_WEIGHT = 16

private fun markdownSourceEntryWeight(textLength: Int, spanCount: Int): Int =
    maxOf(
            textLength.toLong() + spanCount.toLong() * SOURCE_CACHE_SPAN_WEIGHT,
            SOURCE_CACHE_MIN_WEIGHT.toLong(),
        )
        .coerceAtMost(Int.MAX_VALUE.toLong())
        .toInt()

private val markdownSourceCache =
    object : LruCache<MarkdownSourceCacheKey, AnnotatedString>(SOURCE_CACHE_BUDGET) {
        override fun sizeOf(key: MarkdownSourceCacheKey, value: AnnotatedString): Int =
            markdownSourceEntryWeight(key.text.length, value.spanStyles.size)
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
            secondaryColorValue = answer.secondaryColor.value,
            linkColorValue = answer.inline.linkColor.value,
        )
    markdownSourceCache[key]?.let {
        return it
    }
    val styled = markdownSourceText(text, answer, initialFence)
    if (markdownSourceEntryWeight(text.length, styled.spanStyles.size) <= SOURCE_CACHE_MAX_ENTRY) {
        markdownSourceCache.put(key, styled)
    }
    return styled
}

internal const val MAX_STYLED_DRAFT_CHARS = 12_000
internal const val MAX_STYLED_DRAFT_SPANS = 2_000

/**
 * 接到输入框 `outputTransformation` 上；只加样式、不改文字，所以光标和选区不受影响。样式见 [markdownSourceText]。
 * 输入框只收得下样式、收不下行内代码的注解，底块由输入框按 [styled] 另画。只保私有按行增量缓存而不写入 [markdownSourceCache]，
 * 避免逐字编辑把聊天列表的气泡缓存挤掉；草稿超限（[MAX_STYLED_DRAFT_CHARS] 或 [MAX_STYLED_DRAFT_SPANS]）时降级为纯文本。
 */
class ComposerMarkdownStyle(private val answer: MarkdownStyle) : OutputTransformation {
    private val plainMarkerStyle = SpanStyle(color = answer.secondaryColor)
    private val strongMarkerStyle =
        SpanStyle(color = answer.secondaryColor, fontWeight = ZetaFontWeight.Body)
    private val bulletStyle =
        SpanStyle(color = answer.inline.linkColor, fontWeight = ZetaFontWeight.Strong)

    private class RelativeSpan(
        val style: SpanStyle?,
        val start: Int,
        val end: Int,
        val isCode: Boolean = false,
    )

    private class RelativeMarker(val start: Int, val end: Int, val inStrong: Boolean)

    private class StyledLine(
        val text: String,
        val fenceIn: String?,
        val fenceOut: String?,
        val contentSpans: List<RelativeSpan>,
        val markers: List<RelativeMarker>,
        val hasStrong: Boolean,
    ) {
        val spanCount: Int
            get() = contentSpans.size + markers.size
    }

    private var last: AnnotatedString? = null
    private var cachedLines: List<StyledLine> = emptyList()

    /** 最近一次 [styled] 调用实际重算的行数，供纯 JVM 单测断言增量复用。 */
    internal var recomputedLinesForTest: Int = 0
        private set

    /** [text] 着好色的样子（[markdownSourceText]），输入框画行内代码的底块也用这一份。 */
    fun styled(text: String): AnnotatedString {
        last
            ?.takeIf { it.text == text }
            ?.let {
                recomputedLinesForTest = 0
                return it
            }
        recomputedLinesForTest = 0
        if (text.length > MAX_STYLED_DRAFT_CHARS) {
            clearCache()
            return AnnotatedString(text).also { last = it }
        }
        val lineCount = countLines(text)
        val starts = IntArray(lineCount)
        val ends = IntArray(lineCount)
        fillLineRanges(text, starts, ends)

        val prev = cachedLines
        val minLen = minOf(prev.size, lineCount)
        var prefix = 0
        while (
            prefix < minLen && lineEquals(text, starts[prefix], ends[prefix], prev[prefix].text)
        ) {
            prefix++
        }
        var suffix = 0
        val maxSuffix = minLen - prefix
        while (
            suffix < maxSuffix &&
                lineEquals(
                    text,
                    starts[lineCount - 1 - suffix],
                    ends[lineCount - 1 - suffix],
                    prev[prev.size - 1 - suffix].text,
                )
        ) {
            suffix++
        }

        val midNewEnd = lineCount - suffix
        val prevSuffixStart = prev.size - suffix
        val nextLines = ArrayList<StyledLine>(lineCount)
        var totalSpans = 0
        for (i in 0 until prefix) {
            val reused = prev[i]
            nextLines.add(reused)
            totalSpans += reused.spanCount
            if (totalSpans > MAX_STYLED_DRAFT_SPANS) {
                clearCache()
                return AnnotatedString(text).also { last = it }
            }
        }

        var fence = if (prefix > 0) prev[prefix - 1].fenceOut else null
        var idx = prefix
        while (idx < lineCount) {
            if (idx >= midNewEnd) {
                val prevIdx = prevSuffixStart + (idx - midNewEnd)
                if (fence == prev[prevIdx].fenceIn) {
                    for (k in prevIdx until prev.size) {
                        val reused = prev[k]
                        nextLines.add(reused)
                        totalSpans += reused.spanCount
                        if (totalSpans > MAX_STYLED_DRAFT_SPANS) {
                            clearCache()
                            return AnnotatedString(text).also { last = it }
                        }
                    }
                    break
                }
            }
            val lineText = text.substring(starts[idx], ends[idx])
            val computed = styleLine(lineText, fence)
            recomputedLinesForTest++
            totalSpans += computed.spanCount
            if (totalSpans > MAX_STYLED_DRAFT_SPANS) {
                clearCache()
                return AnnotatedString(text).also { last = it }
            }
            nextLines.add(computed)
            fence = computed.fenceOut
            idx++
        }

        val result = buildStyledText(text, nextLines)
        cachedLines = nextLines
        last = result
        return result
    }

    override fun TextFieldBuffer.transformOutput() {
        for (span in styled(originalText.toString()).spanStyles) {
            addStyle(span.item, span.start, span.end)
        }
    }

    private fun clearCache() {
        cachedLines = emptyList()
    }

    private fun styleLine(line: String, fenceIn: String?): StyledLine {
        val next = TexMathDelimiters.fenceAfterLine(fenceIn, line)
        if (next != fenceIn) {
            val content =
                if (line.isNotEmpty()) listOf(RelativeSpan(InlineCodeFont, 0, line.length))
                else emptyList()
            val markers =
                if (line.isNotEmpty()) listOf(RelativeMarker(0, line.length, inStrong = false))
                else emptyList()
            return StyledLine(
                text = line,
                fenceIn = fenceIn,
                fenceOut = next,
                contentSpans = content,
                markers = markers,
                hasStrong = false,
            )
        }
        if (fenceIn != null) {
            val content =
                if (line.isNotEmpty()) listOf(RelativeSpan(InlineCodeFont, 0, line.length))
                else emptyList()
            return StyledLine(
                text = line,
                fenceIn = fenceIn,
                fenceOut = next,
                contentSpans = content,
                markers = emptyList(),
                hasStrong = false,
            )
        }
        val raw = ArrayList<ComposerSpan>()
        lineSpans(line, 0, raw)
        if (raw.isEmpty()) {
            return StyledLine(
                text = line,
                fenceIn = null,
                fenceOut = null,
                contentSpans = emptyList(),
                markers = emptyList(),
                hasStrong = false,
            )
        }
        val contentSpans = ArrayList<RelativeSpan>()
        val rawMarkers = ArrayList<ComposerSpan>()
        val strongRanges = ArrayList<ComposerSpan>()
        for (span in raw) {
            if (span.start >= span.end) continue
            when (span.mark) {
                ComposerMark.Marker -> rawMarkers += span
                ComposerMark.Code ->
                    contentSpans += RelativeSpan(null, span.start, span.end, isCode = true)
                ComposerMark.Bold -> {
                    strongRanges += span
                    contentSpans += RelativeSpan(BoldStyle, span.start, span.end)
                }
                ComposerMark.Italic ->
                    contentSpans += RelativeSpan(ItalicStyle, span.start, span.end)
                ComposerMark.Strike ->
                    contentSpans += RelativeSpan(StrikeStyle, span.start, span.end)
                ComposerMark.CodeBlock ->
                    contentSpans += RelativeSpan(InlineCodeFont, span.start, span.end)
                ComposerMark.Heading -> {
                    strongRanges += span
                    contentSpans += RelativeSpan(HeadingStyle, span.start, span.end)
                }
                ComposerMark.Quote ->
                    contentSpans += RelativeSpan(plainMarkerStyle, span.start, span.end)
                ComposerMark.Bullet ->
                    contentSpans += RelativeSpan(bulletStyle, span.start, span.end)
            }
        }
        if (strongRanges.size > 1) strongRanges.sortBy { it.start }
        val markers =
            if (rawMarkers.isEmpty()) {
                emptyList()
            } else if (strongRanges.isEmpty()) {
                rawMarkers.map { RelativeMarker(it.start, it.end, inStrong = false) }
            } else {
                // 单行含粗体或标题时，整篇 hasAnyStrong 必为 true，预排序与 markdownSourceText 的跨行排序完全一致
                val sorted = rawMarkers.sortedBy { it.start }
                var strongIdx = 0
                ArrayList<RelativeMarker>(sorted.size).apply {
                    for (marker in sorted) {
                        while (
                            strongIdx < strongRanges.size &&
                                strongRanges[strongIdx].end <= marker.start
                        ) {
                            strongIdx++
                        }
                        val inStrong =
                            strongIdx < strongRanges.size &&
                                strongRanges[strongIdx].start < marker.end
                        add(RelativeMarker(marker.start, marker.end, inStrong = inStrong))
                    }
                }
            }
        return StyledLine(
            text = line,
            fenceIn = null,
            fenceOut = null,
            contentSpans = contentSpans,
            markers = markers,
            hasStrong = strongRanges.isNotEmpty(),
        )
    }

    private fun buildStyledText(text: String, lines: List<StyledLine>): AnnotatedString {
        var hasAnyStrong = false
        var totalMarkers = 0
        for (line in lines) {
            if (line.hasStrong) hasAnyStrong = true
            totalMarkers += line.markers.size
        }
        return buildAnnotatedString {
            append(text)
            var offset = 0
            val allMarkers =
                if (hasAnyStrong && totalMarkers > 0) ArrayList<RelativeMarker>(totalMarkers)
                else null
            for (line in lines) {
                for (span in line.contentSpans) {
                    if (span.isCode) {
                        markInlineCode(offset + span.start, offset + span.end)
                    } else {
                        addStyle(span.style!!, offset + span.start, offset + span.end)
                    }
                }
                if (allMarkers != null) {
                    for (marker in line.markers) {
                        allMarkers +=
                            RelativeMarker(
                                offset + marker.start,
                                offset + marker.end,
                                marker.inStrong,
                            )
                    }
                }
                offset += line.text.length + 1
            }
            if (allMarkers != null) {
                if (allMarkers.size > 1) allMarkers.sortBy { it.start }
                for (marker in allMarkers) {
                    addStyle(
                        if (marker.inStrong) strongMarkerStyle else plainMarkerStyle,
                        marker.start,
                        marker.end,
                    )
                }
            } else if (totalMarkers > 0) {
                var mOffset = 0
                for (line in lines) {
                    for (marker in line.markers) {
                        addStyle(
                            if (marker.inStrong) strongMarkerStyle else plainMarkerStyle,
                            mOffset + marker.start,
                            mOffset + marker.end,
                        )
                    }
                    mOffset += line.text.length + 1
                }
            }
        }
    }
}

private fun countLines(text: String): Int {
    var count = 1
    var pos = 0
    while (true) {
        val nl = text.indexOf('\n', pos)
        if (nl < 0) return count
        count++
        pos = nl + 1
    }
}

private fun fillLineRanges(text: String, starts: IntArray, ends: IntArray) {
    var idx = 0
    var pos = 0
    while (true) {
        val nl = text.indexOf('\n', pos)
        if (nl < 0) {
            starts[idx] = pos
            ends[idx] = text.length
            return
        }
        starts[idx] = pos
        ends[idx] = nl
        idx++
        pos = nl + 1
    }
}

private fun lineEquals(text: String, start: Int, end: Int, other: String): Boolean {
    val len = end - start
    return len == other.length && text.regionMatches(start, other, 0, len)
}
