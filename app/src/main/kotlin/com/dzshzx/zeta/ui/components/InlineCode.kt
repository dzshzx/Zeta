package com.dzshzx.zeta.ui.components

import android.graphics.Rect as AndroidRect
import android.graphics.Typeface
import android.os.LocaleList
import androidx.collection.LruCache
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
import androidx.compose.ui.geometry.CornerRadius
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
import androidx.compose.ui.text.font.FontStyle
import androidx.compose.ui.text.font.FontSynthesis
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.BaselineShift
import androidx.compose.ui.text.style.ResolvedTextDirection
import androidx.compose.ui.text.withStyle
import androidx.compose.ui.unit.em
import androidx.compose.ui.unit.isSpecified
import androidx.compose.ui.unit.sp
import com.dzshzx.zeta.ui.components.miuix.ZetaCorner
import kotlin.math.ceil
import kotlin.math.roundToInt
import top.yukonga.miuix.kmp.theme.MiuixTheme

const val INLINE_CODE_TAG = "zeta.inlineCode"

private const val INLINE_CODE_EM = 0.87f
private const val INLINE_CODE_BASELINE_SHIFT = 0.08f
private const val VERTICAL_PAD_EM = 0.08f
private const val MIN_HALF_GAP_DP = 0.5f

/** 无基线偏移的等宽内联字形，专供围栏代码块（`ComposerMark.CodeBlock`）等无胶囊场景。 */
internal val MonoCodeFont =
    SpanStyle(fontFamily = MonoFont, fontSize = INLINE_CODE_EM.em, letterSpacing = 0.sp)

/** 行内代码胶囊字形：含静态光学基线微抬，对齐正文 CJK 中线；线程安全可用于后台解析。 */
internal val InlineCodeFont =
    MonoCodeFont.copy(baselineShift = BaselineShift(INLINE_CODE_BASELINE_SHIFT))

/** 行内代码两端的留白样式：用比例字族的不间断空格控制宽度在约 0.30em，避免落进等宽字族拉成一整格，也避免在行首被断行拆开或在行尾/段尾被裁剪。 */
private val InlineCodePadStyle =
    SpanStyle(fontFamily = FontFamily.Default, fontSize = 1.05.em, letterSpacing = 0.sp)

internal const val INLINE_CODE_PAD = '\u00A0'
internal const val INLINE_CODE_BREAK = '\u200B'

private const val TAG_PADS = "p"
private const val TAG_BREAK = "b"
private const val INLINE_CODE_FONT_CACHE_LIMIT = 32

private val inlineCodeFontCache =
    object : LruCache<Long, SpanStyle>(INLINE_CODE_FONT_CACHE_LIMIT) {
        override fun create(key: Long): SpanStyle =
            InlineCodeFont.copy(color = Color(key.toULong()))
    }

private fun inlineCodeFontFor(color: Color): SpanStyle =
    if (color == Color.Unspecified) InlineCodeFont
    else inlineCodeFontCache[color.value.toLong()] ?: InlineCodeFont.copy(color = color)

private fun encodeInlineCodeTag(hasLeadingBreak: Boolean, fill: Color): String {
    val prefix = if (hasLeadingBreak) TAG_BREAK else TAG_PADS
    return if (fill.isSpecified) "$prefix:${fill.value}" else prefix
}

internal fun inlineCodeHasPads(item: String): Boolean =
    (item.length == 1 || (item.length >= 2 && item[1] == ':')) && (item[0] == 'p' || item[0] == 'b')

internal fun inlineCodeHasLeadingBreak(item: String): Boolean =
    (item.length == 1 || (item.length >= 2 && item[1] == ':')) && item[0] == 'b'

internal fun decodeInlineCodeFill(item: String): Color {
    if (item.isEmpty()) return Color.Unspecified
    val c0 = item[0]
    if (c0 == 'p' || c0 == 'b') {
        if (item.length <= 2 || item[1] != ':') return Color.Unspecified
        return item.substring(2).toULongOrNull()?.let(::Color) ?: Color.Unspecified
    }
    return item.toULongOrNull()?.let(::Color) ?: Color.Unspecified
}

/**
 * 写入一段行内代码：等宽小一号字，前后各一个不间断空格撑出底块左右对称的留白，整段带上 [INLINE_CODE_TAG] 注解。 [color] 为 [Color.Unspecified]
 * 时跟正文同色。
 */
fun AnnotatedString.Builder.withInlineCode(
    color: Color = Color.Unspecified,
    content: AnnotatedString.Builder.() -> Unit,
) {
    withInlineBlock(
        inlineCodeFontFor(color),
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
    val hasLeadingBreak = length > 0
    if (hasLeadingBreak) {
        append(INLINE_CODE_BREAK)
    }
    pushStringAnnotation(INLINE_CODE_TAG, encodeInlineCodeTag(hasLeadingBreak, fill))
    withStyle(InlineCodePadStyle) { append(INLINE_CODE_PAD) }
    withStyle(style) { content() }
    withStyle(InlineCodePadStyle) { append(INLINE_CODE_PAD) }
    pop()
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
        val cornerPx = ZetaCorner.Micro.dp.toPx()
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
                drawRoundRect(
                    color = fillColor,
                    topLeft = block.topLeft,
                    size = Size(block.width, block.height),
                    cornerRadius = CornerRadius(radius),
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

internal class PreparedCodeRange(
    val start: Int,
    val end: Int,
    val fill: Color,
    val codePx: Float,
    val outerPx: Float,
    val shiftPx: Float,
    val bodyCenterRel: Float,
    val inkTopRel: Float,
    val inkBottomRel: Float,
    val verticalPad: Float,
    val desiredHalf: Float,
    val minHalfGapPx: Float,
)

@JvmInline
internal value class CapsuleVerticalSpan(private val packed: Long) {
    val top: Float
        get() = Float.fromBits((packed ushr 32).toInt())

    val bottom: Float
        get() = Float.fromBits(packed.toInt())

    constructor(
        top: Float,
        bottom: Float,
    ) : this((top.toRawBits().toLong() shl 32) or (bottom.toRawBits().toLong() and 0xFFFFFFFFL))
}

internal fun computeCapsuleVerticalBounds(
    baseline: Float,
    lineTop: Float,
    lineBottom: Float,
    bodyCenterRel: Float,
    inkTopRel: Float,
    inkBottomRel: Float,
    verticalPad: Float,
    desiredHalf: Float,
    minHalfGapPx: Float,
): CapsuleVerticalSpan {
    val lineHeight = (lineBottom - lineTop).coerceAtLeast(0f)
    if (lineHeight <= 0f) return CapsuleVerticalSpan(lineTop, lineBottom)
    val inkTop = baseline + inkTopRel
    val inkBottom = baseline + inkBottomRel
    val inkHeight = (inkBottom - inkTop).coerceAtLeast(0f)
    val maxGapInset = ((lineHeight - inkHeight) / 2f).coerceAtLeast(0f)
    val gapInset = minOf(minHalfGapPx, lineHeight * 0.1f, maxGapInset)
    val safeTop = lineTop + gapInset
    val safeBottom = lineBottom - gapInset
    val center = baseline + bodyCenterRel
    val desiredTop = center - desiredHalf
    val desiredBottom = center + desiredHalf
    val symHalf = minOf(desiredHalf, center - safeTop, safeBottom - center).coerceAtLeast(0f)
    var top = center - symHalf
    var bottom = center + symHalf
    if (top > inkTop || bottom < inkBottom) {
        val paddedInkTop = maxOf(desiredTop, inkTop - verticalPad)
        val paddedInkBottom = minOf(desiredBottom, inkBottom + verticalPad)
        top = minOf(top, maxOf(safeTop, paddedInkTop))
        bottom = maxOf(bottom, minOf(safeBottom, paddedInkBottom))
    }
    top = top.coerceIn(lineTop, lineBottom)
    bottom = bottom.coerceIn(top, lineBottom)
    return CapsuleVerticalSpan(top, bottom)
}

internal class PreparedInlineCode(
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

private data class TypefaceKey(
    val fontFamily: FontFamily?,
    val fontWeight: FontWeight,
    val fontStyle: FontStyle,
    val fontSynthesis: FontSynthesis,
)

private class IndexedMetricSpan(
    val order: Int,
    val start: Int,
    val end: Int,
    val span: SpanStyle,
)

internal fun prepareInlineCode(
    layout: TextLayoutResult,
    annotated: AnnotatedString,
): PreparedInlineCode? {
    val rawRanges = annotated.getStringAnnotations(INLINE_CODE_TAG, 0, annotated.length)
    if (rawRanges.isEmpty()) return null
    val sortedRanges =
        if (isSortedByStart(rawRanges)) rawRanges else rawRanges.sortedBy { it.start }
    val textLen = layout.layoutInput.text.length
    val density = layout.layoutInput.density
    val baseStyle = layout.layoutInput.style
    val fontSize = baseStyle.fontSize
    val bodyPx =
        with(density) {
            if (fontSize.isSpecified) fontSize.toPx() else FALLBACK_FONT_SP.sp.toPx()
        }
    val resolver = layout.layoutInput.fontFamilyResolver
    val typefaceCache = HashMap<TypefaceKey, Typeface?>(4)
    fun resolveTypeface(
        fontFamily: FontFamily?,
        fontWeight: FontWeight,
        fontStyle: FontStyle,
        fontSynthesis: FontSynthesis,
    ): Typeface? {
        val key = TypefaceKey(fontFamily, fontWeight, fontStyle, fontSynthesis)
        return typefaceCache.getOrPut(key) {
            resolver
                .resolve(
                    fontFamily = fontFamily,
                    fontWeight = fontWeight,
                    fontStyle = fontStyle,
                    fontSynthesis = fontSynthesis,
                )
                .value as? Typeface
        }
    }
    val baseFontFamily = baseStyle.fontFamily ?: FontFamily.Default
    val baseFontWeight = baseStyle.fontWeight ?: ZetaFontWeight.Body
    val baseFontStyle = baseStyle.fontStyle ?: FontStyle.Normal
    val baseFontSynthesis = baseStyle.fontSynthesis ?: FontSynthesis.All
    val baseTypeface =
        resolveTypeface(baseFontFamily, baseFontWeight, baseFontStyle, baseFontSynthesis)
    val localeTags =
        baseStyle.localeList?.toTagsString() ?: LocaleList.getDefault().toLanguageTags()
    val rawText = layout.layoutInput.text.text
    val minHalfGapPx = MIN_HALF_GAP_DP * density.density
    val metricSpans = collectMetricSpans(annotated.spanStyles)
    val active = ArrayList<IndexedMetricSpan>(4)
    val covering = ArrayList<IndexedMetricSpan>(4)
    var spanIdx = 0
    var prevInnerStart = Int.MIN_VALUE
    var monotonicEnds = true
    var prevEnd = -1
    val prepared =
        Array(sortedRanges.size) { i ->
            val range = sortedRanges[i]
            val fill = decodeInlineCodeFill(range.item)
            val start = range.start.coerceAtMost(textLen)
            val end = minOf(range.end, textLen)
            if (end < prevEnd) monotonicEnds = false
            prevEnd = end
            val hasPads =
                end - start > 2 &&
                    inlineCodeHasPads(range.item) &&
                    rawText[start] == INLINE_CODE_PAD &&
                    rawText[end - 1] == INLINE_CODE_PAD
            val innerStart = if (hasPads) start + 1 else start
            val innerEnd = if (hasPads) end - 1 else end
            if (innerStart < prevInnerStart) {
                spanIdx = 0
                active.clear()
            }
            prevInnerStart = innerStart
            while (spanIdx < metricSpans.size && metricSpans[spanIdx].start <= innerStart) {
                active += metricSpans[spanIdx]
                spanIdx++
            }
            var write = 0
            covering.clear()
            for (k in active.indices) {
                val s = active[k]
                if (s.end < innerStart) continue
                active[write++] = s
                if (s.start <= innerStart && s.end >= innerEnd) {
                    covering += s
                }
            }
            while (active.size > write) active.removeAt(active.lastIndex)
            if (covering.size > 1) covering.sortBy { it.order }

            // Pass 1：对齐 Compose setFontAttributes 语义，全覆盖 span 决定 codeTypeface，外层覆盖 span 决定
            // outerTypeface
            var codeFamily = baseFontFamily
            var codeWeight = baseFontWeight
            var codeStyle = baseFontStyle
            var codeSynthesis = baseFontSynthesis
            var outerFamily = baseFontFamily
            var outerWeight = baseFontWeight
            var outerStyle = baseFontStyle
            var outerSynthesis = baseFontSynthesis
            for (k in covering.indices) {
                val s = covering[k]
                val item = s.span
                val isOuter = s.start < innerStart || s.end > innerEnd
                item.fontFamily?.let {
                    codeFamily = it
                    if (isOuter) outerFamily = it
                }
                item.fontWeight?.let {
                    codeWeight = it
                    if (isOuter) outerWeight = it
                }
                item.fontStyle?.let {
                    codeStyle = it
                    if (isOuter) outerStyle = it
                }
                item.fontSynthesis?.let {
                    codeSynthesis = it
                    if (isOuter) outerSynthesis = it
                }
            }
            val codeTypeface =
                if (covering.isEmpty()) baseTypeface
                else resolveTypeface(codeFamily, codeWeight, codeStyle, codeSynthesis)
            val outerTypeface =
                if (covering.isEmpty()) baseTypeface
                else resolveTypeface(outerFamily, outerWeight, outerStyle, outerSynthesis)

            // Pass 2：对齐 Compose setSpanStyle 语义，按原始顺序先应用 baselineShift 再应用 fontSize
            var currentPx = bodyPx
            var outerPx = bodyPx
            var shiftPx = 0f
            for (k in covering.indices) {
                val s = covering[k]
                val item = s.span
                val bs = item.baselineShift
                if (bs != null && bs.multiplier.isFinite() && bs.multiplier != 0f) {
                    val preAscent =
                        measureTextLineMetrics(codeTypeface, currentPx, localeTags).ascent
                    shiftPx += ceil(preAscent.toDouble() * bs.multiplier).toInt().toFloat()
                }
                val fs = item.fontSize
                if (fs.isSpecified) {
                    val nextPx =
                        when {
                            fs.isEm -> currentPx * fs.value
                            fs.isSp -> with(density) { fs.toPx() }.roundToInt().toFloat()
                            else -> currentPx
                        }
                    if (s.start < innerStart || s.end > innerEnd) {
                        outerPx = nextPx
                    }
                    currentPx = nextPx
                }
            }
            val codePx = currentPx

            // Pass 3：基于真实字体度量计算光学锚点、墨迹包络与期望半高
            val bodyMetrics = measureTextLineMetrics(outerTypeface, outerPx, localeTags)
            val codeMetrics = measureTextLineMetrics(codeTypeface, codePx, localeTags)
            val bodyCenterRel = bodyMetrics.opticalInkCenter
            val inkTopRel = codeMetrics.inkTop + shiftPx
            val inkBottomRel = codeMetrics.inkBottom + shiftPx
            val verticalPad = codePx * VERTICAL_PAD_EM
            val desiredHalf =
                maxOf(bodyCenterRel - inkTopRel, inkBottomRel - bodyCenterRel) + verticalPad
            PreparedCodeRange(
                start = start,
                end = end,
                fill = fill,
                codePx = codePx,
                outerPx = outerPx,
                shiftPx = shiftPx,
                bodyCenterRel = bodyCenterRel,
                inkTopRel = inkTopRel,
                inkBottomRel = inkBottomRel,
                verticalPad = verticalPad,
                desiredHalf = desiredHalf,
                minHalfGapPx = minHalfGapPx,
            )
        }
    return PreparedInlineCode(prepared, monotonicEnds)
}

private fun isSortedByStart(ranges: List<AnnotatedString.Range<String>>): Boolean {
    for (i in 1 until ranges.size) {
        if (ranges[i].start < ranges[i - 1].start) return false
    }
    return true
}

private fun collectMetricSpans(
    spanStyles: List<AnnotatedString.Range<SpanStyle>>,
): List<IndexedMetricSpan> {
    val out = ArrayList<IndexedMetricSpan>()
    var sorted = true
    var prevStart = Int.MIN_VALUE
    for (i in spanStyles.indices) {
        val s = spanStyles[i]
        val item = s.item
        val affectsMetrics =
            item.fontSize.isSpecified ||
                item.fontFamily != null ||
                item.fontWeight != null ||
                item.fontStyle != null ||
                item.fontSynthesis != null ||
                item.baselineShift != null
        if (!affectsMetrics) continue
        if (s.start < prevStart) sorted = false
        prevStart = s.start
        out += IndexedMetricSpan(i, s.start, s.end, item)
    }
    if (!sorted) out.sortBy { it.start }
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
        segmentBlock(rawText, line, start, segmentEnd, range)?.let { out += it }
        start = segmentEnd
    }
    return out
}

private fun TextLayoutResult.segmentBlock(
    text: String,
    line: Int,
    start: Int,
    end: Int,
    range: PreparedCodeRange,
): Rect? {
    var first = start
    while (first < end && text[first].isBreakableWhitespace()) first++
    var last = end - 1
    while (last >= first && text[last].isBreakableWhitespace()) last--
    if (first > last) return null
    val pad = range.codePx * PAD_EM
    val lineStart = getLineStart(line)
    val lineEnd = getLineEnd(line)
    val visibleLineEnd = getLineEnd(line, visibleEnd = true)
    val leftIsFull = start == range.start
    val leftIdx = if (leftIsFull) start else first
    val rightIsFull = end == range.end && end <= visibleLineEnd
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
    val span =
        computeCapsuleVerticalBounds(
            baseline = getLineBaseline(line),
            lineTop = getLineTop(line),
            lineBottom = getLineBottom(line),
            bodyCenterRel = range.bodyCenterRel,
            inkTopRel = range.inkTopRel,
            inkBottomRel = range.inkBottomRel,
            verticalPad = range.verticalPad,
            desiredHalf = range.desiredHalf,
            minHalfGapPx = range.minHalfGapPx,
        )
    if (span.bottom <= span.top) return null
    return Rect(left, span.top, right, span.bottom)
}

private fun Char.isBreakableWhitespace(): Boolean = this != INLINE_CODE_PAD && isWhitespace()

private const val PAD_EM = 0.34f

private const val FALLBACK_FONT_SP = 14f
