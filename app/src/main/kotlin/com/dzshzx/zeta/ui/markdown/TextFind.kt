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
import com.dzshzx.zeta.ui.components.INLINE_CODE_BREAK
import com.dzshzx.zeta.ui.components.INLINE_CODE_PAD
import com.dzshzx.zeta.ui.components.INLINE_CODE_TAG
import com.dzshzx.zeta.ui.components.SelectableText
import com.dzshzx.zeta.ui.components.inlineCodeBackdrop
import com.dzshzx.zeta.ui.components.inlineCodeHasLeadingBreak
import com.dzshzx.zeta.ui.components.inlineCodeHasPads
import com.dzshzx.zeta.ui.components.rememberInlineCodeBackdrop
import com.dzshzx.zeta.ui.components.textHighlight
import java.util.Arrays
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

/** 当前是否处于针对某条消息的非空页面内查找中；是则返回活跃 [TextFinder]，否则为 null。 */
@Composable
internal fun activeTextFinder(): TextFinder? {
    val finder = LocalTextFinder.current ?: return null
    if (LocalFindItem.current == null || finder.query.isEmpty()) return null
    return finder
}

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
            is MarkdownCarousel -> block.slides.forEach { collectSegments(it, into) }
            is MarkdownMath,
            is MarkdownRule,
            is MarkdownImageBlock,
            is MarkdownMediaBlock,
            is MarkdownEmbedBlock -> Unit
        }
    }
}

/** 当前查找到的那一处：在第 [group] 组块里、[block] 段的 [start]。 */
internal data class FindLocation(val group: Int, val block: Int, val start: Int)

/** 当前查找到的那一处落在 [groups] 的哪一组里，都不在时为 null。给没全部画出来的内容用：轮播的其他页、图表的源码。 */
@Composable
internal fun currentFindLocation(groups: List<List<MarkdownBlock>>): FindLocation? {
    val finder = LocalTextFinder.current ?: return null
    val itemId = LocalFindItem.current ?: return null
    val query = finder.query
    val hits =
        remember(groups, query) {
            if (query.isEmpty()) emptyList()
            else
                groups.flatMapIndexed { group, blocks ->
                    ArrayList<Pair<Int, String>>()
                        .also { collectSegments(blocks, it) }
                        .flatMap { (block, text) ->
                            findOccurrences(text, query).map {
                                FindLocation(group, block, it.first)
                            }
                        }
                }
        }
    return hits.firstOrNull { finder.isCurrent(itemId, it.block, it.start) }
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
    fun findOccurrencesMapped(query: String): List<FindHit> {
        if (query.isEmpty() || text.isEmpty()) return emptyList()
        return findOccurrences(text, query).map { clean -> FindHit(clean.first, mapRange(clean)) }
    }

    private fun mapRange(cleanRange: IntRange): IntRange =
        if (sourceOffsets == null) cleanRange
        else sourceOffsets[cleanRange.first]..sourceOffsets[cleanRange.last]
}

internal fun AnnotatedString.searchableText(): String =
    buildSearchableText(needOffsets = false).text

internal fun AnnotatedString.findOccurrencesMapped(query: String): List<FindHit> {
    if (query.isEmpty() || isEmpty()) return emptyList()
    return buildSearchableText(needOffsets = true).findOccurrencesMapped(query)
}

private fun AnnotatedString.buildSearchableText(needOffsets: Boolean): SearchableText {
    val inline = getStringAnnotations(InlineContentTag, 0, length)
    val codeRanges = getStringAnnotations(INLINE_CODE_TAG, 0, length)
    val hasCodeSynthetic = codeRanges.any {
        inlineCodeHasPads(it.item) || inlineCodeHasLeadingBreak(it.item)
    }
    if (inline.isEmpty() && !hasCodeSynthetic) return SearchableText(text, sourceOffsets = null)

    val chars = text.toCharArray()
    for (range in inline) {
        val start = range.start.coerceAtLeast(0)
        val end = range.end.coerceAtMost(chars.size)
        if (start < end) chars.fill(UNSEARCHABLE, start, end)
    }
    if (!hasCodeSynthetic) return SearchableText(String(chars), sourceOffsets = null)

    // 只记录合成字符下标（最多 3 * codeRanges.size），避免分配整段 BooleanArray(length)。
    val skips = IntArray(codeRanges.size * 3)
    var skipCount = 0
    var sorted = true
    var last = -1
    for (range in codeRanges) {
        val start = range.start
        val end = range.end
        if (
            inlineCodeHasLeadingBreak(range.item) &&
                start in 1..chars.size &&
                text[start - 1] == INLINE_CODE_BREAK
        ) {
            val idx = start - 1
            if (idx < last) sorted = false
            last = idx
            skips[skipCount++] = idx
        }
        if (inlineCodeHasPads(range.item) && start >= 0 && end <= chars.size && end - start >= 2) {
            if (text[start] == INLINE_CODE_PAD) {
                if (start < last) sorted = false
                last = start
                skips[skipCount++] = start
            }
            val right = end - 1
            if (text[right] == INLINE_CODE_PAD) {
                if (right < last) sorted = false
                last = right
                skips[skipCount++] = right
            }
        }
    }
    if (skipCount == 0) return SearchableText(String(chars), sourceOffsets = null)
    if (!sorted) Arrays.sort(skips, 0, skipCount)
    var uniqueSkips = 0
    var prev = -1
    for (k in 0 until skipCount) {
        val idx = skips[k]
        if (idx != prev) {
            skips[uniqueSkips++] = idx
            prev = idx
        }
    }

    val offsets = if (needOffsets) IntArray(chars.size - uniqueSkips) else null
    var kept = 0
    var skipPos = 0
    for (i in chars.indices) {
        if (skipPos < uniqueSkips && skips[skipPos] == i) {
            skipPos++
            continue
        }
        chars[kept] = chars[i]
        offsets?.set(kept, i)
        kept++
    }
    return SearchableText(chars.concatToString(0, kept), offsets)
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
    val searchable =
        if (searching) remember(text) { text.buildSearchableText(needOffsets = true) } else null
    val hits =
        if (searchable != null) {
            remember(searchable, query) { searchable.findOccurrencesMapped(query) }
        } else emptyList()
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
    val layoutCallback: ((TextLayoutResult) -> Unit)? =
        when {
            place == null && onTextLayout == null && backdrop == null -> null
            place == null && onTextLayout == null && backdrop != null ->
                remember(backdrop) { backdrop::onTextLayout }
            else ->
                remember(place, backdrop, onTextLayout, current, finder) {
                    { result: TextLayoutResult ->
                        place?.set(0, result)
                        backdrop?.onTextLayout(result)
                        onTextLayout?.invoke(result)
                        report()
                    }
                }
        }
    SelectableText(
        text = shown,
        modifier = positioned.inlineCodeBackdrop(backdrop),
        color = color,
        softWrap = softWrap,
        inlineContent = inlineContent,
        onTextLayout = layoutCallback,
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
