package com.dzshzx.zeta.ui.components

import android.graphics.Rect as AndroidRect
import androidx.compose.foundation.ScrollState
import androidx.compose.runtime.Composable
import androidx.compose.runtime.SideEffect
import androidx.compose.runtime.Stable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.drawBehind
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.geometry.Rect
import androidx.compose.ui.geometry.Size
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.drawscope.DrawScope
import androidx.compose.ui.graphics.drawscope.clipRect
import androidx.compose.ui.graphics.drawscope.translate
import androidx.compose.ui.graphics.isSpecified
import androidx.compose.ui.graphics.nativeCanvas
import androidx.compose.ui.text.AnnotatedString
import androidx.compose.ui.text.SpanStyle
import androidx.compose.ui.text.TextLayoutResult
import androidx.compose.ui.text.font.FontFamily
import androidx.compose.ui.text.style.ResolvedTextDirection
import androidx.compose.ui.text.withStyle
import androidx.compose.ui.unit.em
import androidx.compose.ui.unit.isSpecified
import androidx.compose.ui.unit.sp
import com.dzshzx.zeta.ui.components.miuix.ZetaCorner
import com.dzshzx.zeta.ui.components.miuix.drawSquircleRect
import top.yukonga.miuix.kmp.theme.MiuixTheme

const val INLINE_CODE_TAG = "zeta.inlineCode"

private const val INLINE_CODE_EM = 0.87f

internal val InlineCodeFont =
    SpanStyle(fontFamily = MonoFont, fontSize = INLINE_CODE_EM.em, letterSpacing = 0.sp)

/** 行内代码两端的留白样式：用比例字族的不间断空格控制宽度在约 0.30em，避免落进等宽字族拉成一整格，也避免在行首被断行拆开或在行尾/段尾被裁剪。 */
private val InlineCodePadStyle =
    SpanStyle(fontFamily = FontFamily.Default, fontSize = 1.05.em, letterSpacing = 0.sp)

private const val INLINE_CODE_PAD = '\u00A0'
private const val BREAK_OPPORTUNITY = '\u200B'
private const val INLINE_CODE_SYNTHETIC_TAG = "zeta.inlineCodeSynthetic"

/**
 * 写入一段行内代码：等宽小一号字，前后各一个不间断空格撑出底块左右对称的留白，整段带上 [INLINE_CODE_TAG] 注解。 [color] 为 [Color.Unspecified]
 * 时跟正文同色。
 */
fun AnnotatedString.Builder.withInlineCode(
    color: Color = Color.Unspecified,
    content: AnnotatedString.Builder.() -> Unit,
) {
    withInlineBlock(
        InlineCodeFont.copy(color = color),
        content = content,
    )
}

/** 写入一段和行内代码同样画法的底块文字（如可点的编号引用），字形由 [style] 定。[fill] 是底块颜色，为 [Color.Unspecified] 时用行内代码的浅灰底。 */
fun AnnotatedString.Builder.withInlineBlock(
    style: SpanStyle,
    fill: Color = Color.Unspecified,
    content: AnnotatedString.Builder.() -> Unit,
) {
    // 不间断空格（U+00A0）属 UAX #14 GL 类，会和前文顿号/汉字粘连；前面补零宽空格允许在前导留白之前换行，但不拆开留白与代码本身。
    if (length > 0) {
        val breakStart = length
        append(BREAK_OPPORTUNITY)
        addStringAnnotation(INLINE_CODE_SYNTHETIC_TAG, "", breakStart, length)
    }
    pushStringAnnotation(INLINE_CODE_TAG, if (fill.isSpecified) fill.value.toString() else "")
    val leftPadStart = length
    withStyle(InlineCodePadStyle) { append(INLINE_CODE_PAD) }
    addStringAnnotation(INLINE_CODE_SYNTHETIC_TAG, "", leftPadStart, length)
    withStyle(style) { content() }
    val rightPadStart = length
    withStyle(InlineCodePadStyle) { append(INLINE_CODE_PAD) }
    addStringAnnotation(INLINE_CODE_SYNTHETIC_TAG, "", rightPadStart, length)
    pop()
}

/** 返回由 [withInlineBlock] 写入的合成断行点与两端留白偏移掩码；不含任何合成字符时返回 null。 */
internal fun AnnotatedString.inlineCodeSyntheticMask(): BooleanArray? {
    val synthetic = getStringAnnotations(INLINE_CODE_SYNTHETIC_TAG, 0, length)
    if (synthetic.isEmpty()) return null
    val marks = BooleanArray(length)
    for (range in synthetic) {
        val start = range.start.coerceAtLeast(0)
        val end = range.end.coerceAtMost(length)
        if (start < end) marks.fill(true, start, end)
    }
    return marks
}

/**
 * 把已经写进去的 [[start], [end]) 标成一段行内代码：字形和底块同 [withInlineCode]，但不另加前后的窄空格，文字一个不变。
 * 用于原文里两头本来就有字当留白的写法（Markdown 原文的反引号）。
 */
fun AnnotatedString.Builder.markInlineCode(start: Int, end: Int) {
    addStringAnnotation(INLINE_CODE_TAG, "", start, end)
    addStyle(InlineCodeFont, start, end)
}

/** 一段文字的行内代码底块。排版结果经 [onTextLayout] 交进来，只在绘制时读取，所以换排版只重画、不重组； 底块位置按可见行懒算并缓存，只画落进裁切视口内的胶囊。 */
@Stable
class InlineCodeBackdrop internal constructor() {
    private var layout by mutableStateOf<TextLayoutResult?>(null)
    internal var color by mutableStateOf(Color.Unspecified)

    /**
     * 标着哪些是行内代码的文字（[rememberInlineCodeBackdrop] 收到的那份）。底块按它的注解画：输入框的排版结果里只有样式、没有注解， 字和它一样，位置对得上。
     */
    internal var source by mutableStateOf(AnnotatedString(""))
    private var measuredFor: TextLayoutResult? = null
    private var measuredSource: AnnotatedString? = null
    private var prepared: PreparedInlineCode? = null
    private val clipBounds = AndroidRect()

    fun onTextLayout(result: TextLayoutResult) {
        layout = result
    }

    internal fun DrawScope.drawBlocks() {
        val current = layout ?: return
        val annotated = source
        if (current !== measuredFor || annotated !== measuredSource) {
            measuredFor = current
            measuredSource = annotated
            prepared = prepareInlineCode(current, annotated)
        }
        val data = prepared ?: return
        if (current.lineCount <= 0) return
        if (!drawContext.canvas.nativeCanvas.getClipBounds(clipBounds) || clipBounds.isEmpty) {
            return
        }
        val visTop = clipBounds.top.toFloat()
        val visBottom = clipBounds.bottom.toFloat()
        val cornerPx = ZetaCorner.Micro.toPx()
        val firstLine = (current.getLineForVerticalPosition(visTop) - 1).coerceAtLeast(0)
        val lastLine =
            (current.getLineForVerticalPosition(visBottom) + 1).coerceAtMost(current.lineCount - 1)
        val minOffset = current.getLineStart(firstLine)
        val maxOffset = current.getLineEnd(lastLine)
        val startIdx = data.firstRangeEndingAfter(minOffset)
        for (i in startIdx until data.ranges.size) {
            val range = data.ranges[i]
            if (range.start >= maxOffset) break
            if (range.end <= minOffset) continue
            val fillColor = if (range.fill.isSpecified) range.fill else color
            val segs = data.blocksFor(current, i)
            for (j in segs.indices) {
                val block = segs[j]
                if (block.bottom < visTop || block.top > visBottom) continue
                val radius = minOf(cornerPx, block.height / 2)
                drawSquircleRect(
                    color = fillColor,
                    topLeft = block.topLeft,
                    size = Size(block.width, block.height),
                    cornerRadius = radius,
                )
            }
        }
    }
}

/** [text] 里有行内代码时给它备一个底块，没有时为 null（不加任何开销）。 */
@Composable
fun rememberInlineCodeBackdrop(text: AnnotatedString): InlineCodeBackdrop? {
    val hasCode = remember(text) { text.hasStringAnnotations(INLINE_CODE_TAG, 0, text.length) }
    if (!hasCode) return null
    val backdrop = remember { InlineCodeBackdrop() }
    val fill = MiuixTheme.colorScheme.fill8
    SideEffect {
        backdrop.color = fill
        backdrop.source = text
    }
    return backdrop
}

/**
 * 在文字后面画 [backdrop] 的底块；接在文字自己的修饰最后，让逐字显现的裁剪也裁到底块。 [scroll] 是会自己上下滚的输入框的滚动位置：底块跟着字一起滚， 滚出输入框的部分不画。
 */
fun Modifier.inlineCodeBackdrop(
    backdrop: InlineCodeBackdrop?,
    scroll: ScrollState? = null,
): Modifier =
    when {
        backdrop == null -> this
        scroll == null -> drawBehind { with(backdrop) { drawBlocks() } }
        else ->
            drawBehind {
                clipRect {
                    translate(top = -scroll.value.toFloat()) { with(backdrop) { drawBlocks() } }
                }
            }
    }

private class PreparedCodeRange(
    val start: Int,
    val end: Int,
    val fill: Color,
    val blockPx: Float,
)

private class PreparedInlineCode(
    val ranges: Array<PreparedCodeRange>,
    private val monotonicEnds: Boolean,
) {
    private val cache = arrayOfNulls<List<Rect>>(ranges.size)

    fun firstRangeEndingAfter(minOffset: Int): Int {
        if (!monotonicEnds) return 0
        var lo = 0
        var hi = ranges.size
        while (lo < hi) {
            val mid = (lo + hi) ushr 1
            if (ranges[mid].end <= minOffset) lo = mid + 1 else hi = mid
        }
        return lo
    }

    fun blocksFor(layout: TextLayoutResult, index: Int): List<Rect> {
        cache[index]?.let {
            return it
        }
        return layout.computeRangeBlocks(ranges[index]).also { cache[index] = it }
    }
}

private fun prepareInlineCode(
    layout: TextLayoutResult,
    annotated: AnnotatedString,
): PreparedInlineCode? {
    val rawRanges = annotated.getStringAnnotations(INLINE_CODE_TAG, 0, annotated.length)
    if (rawRanges.isEmpty()) return null
    val sortedRanges =
        if (isSortedByStart(rawRanges)) rawRanges else rawRanges.sortedBy { it.start }
    val textLen = layout.layoutInput.text.length
    val density = layout.layoutInput.density
    val fontSize = layout.layoutInput.style.fontSize
    val bodyPx =
        with(density) {
            if (fontSize.isSpecified) fontSize.toPx() else FALLBACK_FONT_SP.sp.toPx()
        }
    val syntheticMask = annotated.inlineCodeSyntheticMask()
    val fontSizeSpans = collectFontSizeSpans(annotated.spanStyles)
    val active = ArrayList<IndexedFontSizeSpan>(4)
    var spanIdx = 0
    var monotonicEnds = true
    var prevEnd = -1
    val prepared =
        Array(sortedRanges.size) { i ->
            val range = sortedRanges[i]
            val fill = range.item.toULongOrNull()?.let(::Color) ?: Color.Unspecified
            val start = range.start.coerceAtMost(textLen)
            val end = minOf(range.end, textLen)
            if (end < prevEnd) monotonicEnds = false
            prevEnd = end
            val hasPads =
                end - start > 2 &&
                    syntheticMask != null &&
                    syntheticMask[start] &&
                    syntheticMask[end - 1]
            val innerStart = if (hasPads) start + 1 else start
            val innerEnd = if (hasPads) end - 1 else end
            while (spanIdx < fontSizeSpans.size && fontSizeSpans[spanIdx].start <= innerStart) {
                active += fontSizeSpans[spanIdx]
                spanIdx++
            }
            var write = 0
            var bestOrder = -1
            var bestSpan: IndexedFontSizeSpan? = null
            for (k in active.indices) {
                val s = active[k]
                if (s.end < innerStart) continue
                active[write++] = s
                if (s.start <= innerStart && s.end >= innerEnd && s.order > bestOrder) {
                    bestOrder = s.order
                    bestSpan = s
                }
            }
            while (active.size > write) active.removeAt(active.lastIndex)
            val resolvedFontSize = bestSpan?.fontSize
            val blockPx =
                if (resolvedFontSize == null) {
                    if (hasPads) bodyPx else bodyPx * INLINE_CODE_EM
                } else {
                    when {
                        resolvedFontSize.isEm -> bodyPx * resolvedFontSize.value
                        resolvedFontSize.isSp -> with(density) { resolvedFontSize.toPx() }
                        else -> bodyPx
                    }
                }
            PreparedCodeRange(start, end, fill, blockPx)
        }
    return PreparedInlineCode(prepared, monotonicEnds)
}

private class IndexedFontSizeSpan(
    val order: Int,
    val start: Int,
    val end: Int,
    val fontSize: androidx.compose.ui.unit.TextUnit,
)

private fun isSortedByStart(ranges: List<AnnotatedString.Range<String>>): Boolean {
    for (i in 1 until ranges.size) {
        if (ranges[i].start < ranges[i - 1].start) return false
    }
    return true
}

private fun collectFontSizeSpans(
    spanStyles: List<AnnotatedString.Range<SpanStyle>>,
): List<IndexedFontSizeSpan> {
    val out = ArrayList<IndexedFontSizeSpan>()
    var sorted = true
    var prevStart = Int.MIN_VALUE
    for (i in spanStyles.indices) {
        val s = spanStyles[i]
        if (!s.item.fontSize.isSpecified) continue
        if (s.start < prevStart) sorted = false
        prevStart = s.start
        out += IndexedFontSizeSpan(i, s.start, s.end, s.item.fontSize)
    }
    if (!sorted) out.sortBy { it.start }
    return out
}

internal fun TextLayoutResult.inlineCodeBlocks(
    annotated: AnnotatedString,
): List<Pair<Rect, Color>> {
    val prepared = prepareInlineCode(this, annotated) ?: return emptyList()
    val out = ArrayList<Pair<Rect, Color>>(prepared.ranges.size)
    for (i in prepared.ranges.indices) {
        val range = prepared.ranges[i]
        for (rect in computeRangeBlocks(range)) out += rect to range.fill
    }
    return out
}

private fun TextLayoutResult.computeRangeBlocks(range: PreparedCodeRange): List<Rect> {
    val rawText = layoutInput.text.text
    val out = ArrayList<Rect>(2)
    var start = range.start
    while (start < range.end) {
        val line = getLineForOffset(start)
        val segmentEnd = minOf(range.end, getLineEnd(line))
        if (segmentEnd <= start) break
        segmentBlock(rawText, line, start, segmentEnd, range.start, range.end, range.blockPx)?.let {
            out += it
        }
        start = segmentEnd
    }
    return out
}

private fun TextLayoutResult.segmentBlock(
    text: String,
    line: Int,
    start: Int,
    end: Int,
    codeStart: Int,
    codeEnd: Int,
    codePx: Float,
): Rect? {
    var first = start
    while (first < end && text[first].isBreakableWhitespace()) first++
    var last = end - 1
    while (last >= first && text[last].isBreakableWhitespace()) last--
    if (first > last) return null
    val pad = codePx * PAD_EM
    val lineStart = getLineStart(line)
    val lineEnd = getLineEnd(line)
    val visibleLineEnd = getLineEnd(line, visibleEnd = true)
    val leftIsFull = start == codeStart
    val leftIdx = if (leftIsFull) start else first
    val rightIsFull = end == codeEnd && end <= visibleLineEnd
    val rightIdx = if (rightIsFull) end - 1 else last
    val ellipsized = isLineEllipsized(line)
    val pureLtr =
        !ellipsized &&
            getParagraphDirection(lineStart) == ResolvedTextDirection.Ltr &&
            getBidiRunDirection(leftIdx) == ResolvedTextDirection.Ltr &&
            getBidiRunDirection(rightIdx) == ResolvedTextDirection.Ltr
    val rawLeft: Float
    val rawRight: Float
    if (pureLtr) {
        rawLeft =
            if (leftIdx == lineStart) getLineLeft(line)
            else getHorizontalPosition(leftIdx, usePrimaryDirection = true)
        val nextIdx = rightIdx + 1
        rawRight =
            when {
                nextIdx == visibleLineEnd -> getLineRight(line)
                nextIdx < lineEnd && getBidiRunDirection(nextIdx) == ResolvedTextDirection.Ltr ->
                    getHorizontalPosition(nextIdx, usePrimaryDirection = true)
                else -> getBoundingBox(rightIdx).right
            }
    } else {
        rawLeft = getBoundingBox(leftIdx).left
        rawRight = getBoundingBox(rightIdx).right
    }
    val left = if (leftIsFull) rawLeft else (rawLeft - pad).coerceAtLeast(0f)
    val right =
        (if (rightIsFull) rawRight else rawRight + pad).let {
            if (rightIsFull && !ellipsized) it else it.coerceAtMost(size.width.toFloat())
        }
    if (right <= left) return null
    val baseline = getLineBaseline(line)
    return Rect(
        offset = Offset(left, baseline - codePx * ASCENT_EM),
        size = Size(right - left, codePx * (ASCENT_EM + DESCENT_EM)),
    )
}

private fun Char.isBreakableWhitespace(): Boolean = this != INLINE_CODE_PAD && isWhitespace()

// 行内代码胶囊的垂直包络（基于字号 em 比例）：匹配 JetBrains Mono（asc≈0.73em, desc≈0.23em），上下留白视觉对称
private const val ASCENT_EM = 0.94f
private const val DESCENT_EM = 0.38f

private const val PAD_EM = 0.34f

private const val FALLBACK_FONT_SP = 14f
