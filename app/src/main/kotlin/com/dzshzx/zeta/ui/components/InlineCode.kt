package com.dzshzx.zeta.ui.components

import androidx.compose.foundation.ScrollState
import androidx.compose.runtime.Composable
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
import androidx.compose.ui.graphics.Path
import androidx.compose.ui.graphics.drawscope.DrawScope
import androidx.compose.ui.graphics.drawscope.clipRect
import androidx.compose.ui.graphics.drawscope.translate
import androidx.compose.ui.graphics.isSpecified
import androidx.compose.ui.text.AnnotatedString
import androidx.compose.ui.text.SpanStyle
import androidx.compose.ui.text.TextLayoutResult
import androidx.compose.ui.text.withStyle
import androidx.compose.ui.unit.em
import androidx.compose.ui.unit.isSpecified
import androidx.compose.ui.unit.sp
import com.dzshzx.zeta.ui.components.miuix.ZetaCorner
import com.dzshzx.zeta.ui.components.miuix.drawSquircleRect
import top.yukonga.miuix.kmp.theme.MiuixTheme

/**
 * 行内代码：一句话里夹的一段等宽字，背后是一块圆角浅底。
 *
 * 底块不用 [SpanStyle.background]：那样画出来是顶满行高的直角块，折行或上下两行都有代码时会连成一片。 这里在文字里只给代码段标注
 * [INLINE_CODE_TAG]，排好版后由 [inlineCodeBackdrop] 按每一行各画一块比行高矮的圆角底，上下行之间留出缝。
 */
const val INLINE_CODE_TAG = "zeta.inlineCode"

/** 行内代码相对正文的字号：等宽字的字面比同字号的正文大，缩一点才和正文一样高。 */
private const val INLINE_CODE_EM = 0.87f

/** 行内代码的字形：等宽、小一号（[INLINE_CODE_EM]）。 */
internal val InlineCodeFont = SpanStyle(fontFamily = MonoFont, fontSize = INLINE_CODE_EM.em)

/** 窄空格（U+2009）：留白够让底块不贴字，又不像整个空格那样把代码和前后文字隔得太开。 */
private const val INLINE_CODE_PAD = ' '

/**
 * 写入一段行内代码：等宽小一号字，前后各一个窄空格撑出底块左右的留白，整段带上 [INLINE_CODE_TAG] 注解。 [color] 为 [Color.Unspecified]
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
    pushStringAnnotation(INLINE_CODE_TAG, if (fill.isSpecified) fill.value.toString() else "")
    withStyle(style) {
        append(INLINE_CODE_PAD)
        content()
        append(INLINE_CODE_PAD)
    }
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

/** 一段文字的行内代码底块。排版结果经 [onTextLayout] 交进来，只在绘制时读取，所以换排版只重画、不重组； 底块的位置按排版结果缓存，同一个排版只算一次。 */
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
    private var blocks: List<Pair<Rect, Color>> = emptyList()
    private var cornerPx = 0f
    private val blockPath = Path()

    fun onTextLayout(result: TextLayoutResult) {
        layout = result
    }

    internal fun DrawScope.drawBlocks() {
        val current = layout ?: return
        val annotated = source
        if (current !== measuredFor || annotated !== measuredSource) {
            measuredFor = current
            measuredSource = annotated
            blocks = current.inlineCodeBlocks(annotated)
            cornerPx = ZetaCorner.Micro.toPx()
        }
        for ((block, fill) in blocks) {
            val radius = minOf(cornerPx, block.height / 2)
            drawSquircleRect(
                color = if (fill.isSpecified) fill else color,
                topLeft = block.topLeft,
                size = Size(block.width, block.height),
                cornerRadius = radius,
                path = blockPath,
            )
        }
    }
}

/** [text] 里有行内代码时给它备一个底块，没有时为 null（不加任何开销）。 */
@Composable
fun rememberInlineCodeBackdrop(text: AnnotatedString): InlineCodeBackdrop? {
    val hasCode = remember(text) { text.hasStringAnnotations(INLINE_CODE_TAG, 0, text.length) }
    if (!hasCode) return null
    val backdrop = remember { InlineCodeBackdrop() }
    backdrop.color = MiuixTheme.colorScheme.fill8
    backdrop.source = text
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

/** 每段行内代码（按 [annotated] 的注解）在每一行上的底块，和它自己的底色（没另给时为 [Color.Unspecified]）。 */
private fun TextLayoutResult.inlineCodeBlocks(annotated: AnnotatedString): List<Pair<Rect, Color>> {
    val text = layoutInput.text
    val ranges = annotated.getStringAnnotations(INLINE_CODE_TAG, 0, annotated.length)
    if (ranges.isEmpty()) return emptyList()
    val fontSize = layoutInput.style.fontSize
    val bodyPx =
        with(layoutInput.density) {
            if (fontSize.isSpecified) fontSize.toPx() else FALLBACK_FONT_SP.sp.toPx()
        }
    val codePx = bodyPx * INLINE_CODE_EM
    val out = ArrayList<Pair<Rect, Color>>()
    for (range in ranges) {
        val fill = range.item.toULongOrNull()?.let(::Color) ?: Color.Unspecified
        val end = minOf(range.end, text.length)
        var start = range.start
        while (start < end) {
            val line = getLineForOffset(start)
            val segmentEnd = minOf(end, getLineEnd(line))
            if (segmentEnd <= start) break
            segmentBlock(text.text, line, start, segmentEnd, range.start, end, codePx)?.let {
                out += it to fill
            }
            start = segmentEnd
        }
    }
    return out
}

/**
 * 一段行内代码落在第 [line] 行的那一截 [[start], [end]) 的底块。左右：两头是这段代码自己的首尾时，前后那个空格就是留白；在折行处断开的一头，
 * 底块越过字形大约一个空格宽（不出文字边界）。上下：以基线为准，比行高矮一截，上下两行之间留缝。
 */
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
    while (first < end && text[first].isWhitespace()) first++
    var last = end - 1
    while (last >= first && text[last].isWhitespace()) last--
    // 只剩空格的一截（折到上一行末尾的那个前置空格）不画
    if (first > last) return null
    val pad = codePx * PAD_EM
    // 留白不越出文字的左右边界：折到行首的那一截底块和段落左缘对齐，不探进左边的缩进或列表记号
    val left =
        if (start == codeStart) getBoundingBox(start).left
        else (getBoundingBox(first).left - pad).coerceAtLeast(0f)
    // 收尾的空格若恰好落在行尾，排版会把它挂在行外，宽度不可信，同样改用字形右缘加留白
    val visibleLineEnd = getLineEnd(line, visibleEnd = true)
    val right =
        if (end == codeEnd && end <= visibleLineEnd) getBoundingBox(end - 1).right
        else (getBoundingBox(last).right + pad).coerceAtMost(size.width.toFloat())
    val baseline = getLineBaseline(line)
    return Rect(
        offset = Offset(left, baseline - codePx * ASCENT_EM),
        size = Size(right - left, codePx * (ASCENT_EM + DESCENT_EM)),
    )
}

/** 底块在基线以上、以下各占代码字号的多少：略高于等宽字的字面，比正文行高矮。 */
private const val ASCENT_EM = 1.0f
private const val DESCENT_EM = 0.38f

/** 折行处断开的一头留出的宽度，和行内代码前后那个空格差不多宽。 */
private const val PAD_EM = 0.3f

private const val FALLBACK_FONT_SP = 14f
