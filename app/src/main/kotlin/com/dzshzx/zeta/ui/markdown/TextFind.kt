package com.dzshzx.zeta.ui.markdown

import androidx.compose.foundation.text.InlineTextContent
import androidx.compose.foundation.text.appendInlineContent
import androidx.compose.runtime.Composable
import androidx.compose.runtime.Stable
import androidx.compose.runtime.remember
import androidx.compose.runtime.staticCompositionLocalOf
import androidx.compose.ui.Modifier
import androidx.compose.ui.geometry.Rect
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.layout.LayoutCoordinates
import androidx.compose.ui.layout.onGloballyPositioned
import androidx.compose.ui.layout.positionInRoot
import androidx.compose.ui.text.AnnotatedString
import androidx.compose.ui.text.SpanStyle
import androidx.compose.ui.text.TextLayoutResult
import androidx.compose.ui.text.TextStyle
import androidx.compose.ui.text.buildAnnotatedString
import com.dzshzx.zeta.ui.components.BREAK_OPPORTUNITY
import com.dzshzx.zeta.ui.components.INLINE_CODE_PAD
import com.dzshzx.zeta.ui.components.INLINE_CODE_TAG
import com.dzshzx.zeta.ui.components.SelectableText
import com.dzshzx.zeta.ui.components.inlineCodeBackdrop
import com.dzshzx.zeta.ui.components.rememberInlineCodeBackdrop
import com.dzshzx.zeta.ui.components.textHighlight
import top.yukonga.miuix.kmp.theme.MiuixTheme

/** 页面内查找：给正文加高亮。由聊天页提供，Markdown 文字块和提问气泡读取。 */
@Stable
interface TextFinder {
    /** 已整理好的查找词；空串时不高亮。 */
    val query: String

    /** 当前那一处是不是 [itemId] 这条消息 [block] 段里从 [start] 开始的那个。 */
    fun isCurrent(itemId: String, block: Int, start: Int): Boolean

    /** 当前那一处排好版后在根坐标里的位置，聊天页据此把它滚进视野。 */
    fun placeCurrent(bounds: Rect)
}

val LocalTextFinder = staticCompositionLocalOf<TextFinder?> { null }

val LocalFindItem = staticCompositionLocalOf<String?> { null }

/** [text] 里 [query] 出现的区间：不分大小写，从前往后，互不重叠。[query] 为空时没有。 */
fun findOccurrences(text: String, query: String): List<IntRange> {
    if (query.isEmpty() || text.length < query.length) return emptyList()
    val found = ArrayList<IntRange>()
    var from = 0
    while (true) {
        val at = text.indexOf(query, from, ignoreCase = true)
        if (at < 0) break
        found += at until at + query.length
        from = at + query.length
    }
    return found
}

/**
 * 文档里能查的文字，按画出来的顺序：每个文字块一段，键是块的源码偏移（同一份文档里各不相同）。 查的是排版后的文字（`**粗体**`
 * 只算“粗体”，链接只算链接文字），和高亮的对象一致。公式和分隔线不算，行内公式的原文也不算（见 [searchableText]）。
 */
fun MarkdownDocument.findSegments(): List<Pair<Int, String>> =
    ArrayList<Pair<Int, String>>().also { collectSegments(blocks, it) }

private fun collectSegments(blocks: List<MarkdownBlock>, into: MutableList<Pair<Int, String>>) {
    for (block in blocks) {
        when (block) {
            is MarkdownTextBlock -> into += block.start to block.text.searchableText()
            is MarkdownQuote -> collectSegments(block.blocks, into)
            is MarkdownAlert -> collectSegments(block.blocks, into)
            is MarkdownList -> block.items.forEach { collectSegments(it.blocks, into) }
            is MarkdownTable ->
                (block.header + block.rows.flatten()).forEach {
                    into += it.start to it.text.searchableText()
                }
            is MarkdownMath,
            is MarkdownRule -> Unit
        }
    }
}

private const val UNSEARCHABLE = '\uFFFC'

/** `appendInlineContent` 写下的注解标签：从 Compose 自己的输出里取，不照抄它的内部常量。 */
private val InlineContentTag: String = buildAnnotatedString {
    appendInlineContent("_", "_")
}
    .getStringAnnotations(0, 1)
    .first()
    .tag

internal data class FindHit(val matchStart: Int, val range: IntRange)

private class SearchableText(val text: String, private val sourceOffsets: IntArray?) {
    fun mapRange(cleanRange: IntRange): IntRange =
        if (sourceOffsets == null) cleanRange
        else sourceOffsets[cleanRange.first]..sourceOffsets[cleanRange.last]
}

internal fun AnnotatedString.searchableText(): String = buildSearchableText().text

internal fun AnnotatedString.findOccurrencesMapped(query: String): List<FindHit> {
    if (query.isEmpty() || isEmpty()) return emptyList()
    val searchable = buildSearchableText()
    val cleanRanges = findOccurrences(searchable.text, query)
    if (cleanRanges.isEmpty()) return emptyList()
    return cleanRanges.map { clean -> FindHit(clean.first, searchable.mapRange(clean)) }
}

private fun AnnotatedString.buildSearchableText(): SearchableText {
    val inline = getStringAnnotations(InlineContentTag, 0, length)
    val codeBlocks = getStringAnnotations(INLINE_CODE_TAG, 0, length)
    if (inline.isEmpty() && codeBlocks.isEmpty()) return SearchableText(text, sourceOffsets = null)

    var skipped: BooleanArray? = null
    for (range in codeBlocks) {
        val start = range.start
        val end = minOf(range.end, length)
        val hasPads =
            end - start >= 2 && text[start] == INLINE_CODE_PAD && text[end - 1] == INLINE_CODE_PAD
        if (!hasPads) continue
        val marks = skipped ?: BooleanArray(length).also { skipped = it }
        marks[start] = true
        marks[end - 1] = true
        if (start > 0 && text[start - 1] == BREAK_OPPORTUNITY) marks[start - 1] = true
    }

    if (skipped == null) {
        if (inline.isEmpty()) return SearchableText(text, sourceOffsets = null)
        val chars = text.toCharArray()
        for (range in inline) chars.fill(UNSEARCHABLE, range.start, range.end)
        return SearchableText(String(chars), sourceOffsets = null)
    }

    val unsearchable =
        if (inline.isEmpty()) null
        else
            BooleanArray(length).also { marks ->
                for (range in inline) marks.fill(true, range.start, range.end)
            }
    val skipMarks = skipped
    val out = StringBuilder(length)
    val offsets = IntArray(length)
    var outLen = 0
    for (i in 0 until length) {
        if (skipMarks[i]) continue
        out.append(if (unsearchable?.get(i) == true) UNSEARCHABLE else text[i])
        offsets[outLen++] = i
    }
    return SearchableText(out.toString(), offsets.copyOf(outLen))
}

@Composable
private fun findStyles(): Pair<SpanStyle, SpanStyle> {
    val colors = MiuixTheme.colorScheme
    val soft = colors.textHighlight
    val primary = colors.primary
    val onPrimary = colors.onPrimary
    return remember(soft, primary, onPrimary) {
        SpanStyle(background = soft) to SpanStyle(color = onPrimary, background = primary)
    }
}

/**
 * 能被页面内查找高亮的一段文字。没在查找、或不知道属于哪条消息时就是普通的 [SelectableText]。 [block] 是这段文字在消息里的编号（Markdown 块的源码偏移，纯文本为
 * 0），和查找时切的段对应。行内公式的原文不参与查找（[searchableText]）。
 */
@Composable
fun FindableText(
    text: AnnotatedString,
    block: Int,
    style: TextStyle,
    modifier: Modifier = Modifier,
    color: Color = Color.Unspecified,
    softWrap: Boolean = true,
    inlineContent: Map<String, InlineTextContent> = emptyMap(),
    itemId: String? = LocalFindItem.current,
    onTextLayout: ((TextLayoutResult) -> Unit)? = null,
) {
    val finder = LocalTextFinder.current
    val query = finder?.query.orEmpty()
    val backdrop = rememberInlineCodeBackdrop(text)
    val searching = finder != null && itemId != null && query.isNotEmpty()
    val hits =
        if (searching) remember(text, query) { text.findOccurrencesMapped(query) } else emptyList()
    val current =
        if (finder != null && itemId != null) {
            hits.firstOrNull { finder.isCurrent(itemId, block, it.matchStart) }
        } else null
    val shown =
        if (hits.isEmpty()) text
        else {
            val (soft, strong) = findStyles()
            remember(text, hits, current, soft, strong) {
                highlightOccurrences(text, hits, current, soft, strong)
            }
        }
    val place = if (searching) remember { arrayOfNulls<Any>(2) } else null
    fun report() {
        val start = current?.range?.first ?: return
        val layout = place?.get(0) as? TextLayoutResult ?: return
        val coordinates = place[1] as? LayoutCoordinates ?: return
        currentMatchBounds(start, layout, coordinates)?.let { finder?.placeCurrent(it) }
    }
    val positioned =
        if (place == null) modifier
        else
            modifier.onGloballyPositioned {
                place[1] = it
                report()
            }
    SelectableText(
        text = shown,
        modifier = positioned.inlineCodeBackdrop(backdrop),
        color = color,
        softWrap = softWrap,
        inlineContent = inlineContent,
        onTextLayout = {
            place?.set(0, it)
            backdrop?.onTextLayout(it)
            onTextLayout?.invoke(it)
            report()
        },
        style = style,
    )
}

private fun highlightOccurrences(
    text: AnnotatedString,
    hits: List<FindHit>,
    current: FindHit?,
    soft: SpanStyle,
    strong: SpanStyle,
): AnnotatedString = buildAnnotatedString {
    append(text)
    for (hit in hits) addStyle(
        if (hit == current) strong else soft,
        hit.range.first,
        hit.range.last + 1,
    )
}

private fun currentMatchBounds(
    start: Int,
    layout: TextLayoutResult,
    coordinates: LayoutCoordinates,
): Rect? {
    if (!coordinates.isAttached || start >= layout.layoutInput.text.length) return null
    val box = layout.getBoundingBox(start)
    val line = layout.getLineForOffset(start)
    val origin = coordinates.positionInRoot()
    return Rect(
        origin.x + box.left,
        origin.y + layout.getLineTop(line),
        origin.x + box.right,
        origin.y + layout.getLineBottom(line),
    )
}

@Composable
fun FindableText(
    text: String,
    block: Int,
    style: TextStyle,
    modifier: Modifier = Modifier,
    color: Color = Color.Unspecified,
    itemId: String? = LocalFindItem.current,
) {
    val annotated = remember(text) { AnnotatedString(text) }
    FindableText(annotated, block, style, modifier, color, itemId = itemId)
}
