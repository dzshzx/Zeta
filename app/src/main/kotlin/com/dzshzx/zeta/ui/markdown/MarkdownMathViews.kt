package com.dzshzx.zeta.ui.markdown

import android.graphics.Paint
import android.graphics.Typeface
import androidx.compose.foundation.Canvas
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.fillMaxHeight
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.text.InlineTextContent
import androidx.compose.foundation.text.appendInlineContent
import androidx.compose.runtime.Composable
import androidx.compose.runtime.SideEffect
import androidx.compose.runtime.remember
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.drawscope.DrawScope
import androidx.compose.ui.graphics.drawscope.drawIntoCanvas
import androidx.compose.ui.graphics.isSpecified
import androidx.compose.ui.graphics.nativeCanvas
import androidx.compose.ui.platform.LocalConfiguration
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.platform.LocalFontFamilyResolver
import androidx.compose.ui.platform.LocalWindowInfo
import androidx.compose.ui.text.AnnotatedString
import androidx.compose.ui.text.LinkAnnotation
import androidx.compose.ui.text.Placeholder
import androidx.compose.ui.text.PlaceholderVerticalAlign
import androidx.compose.ui.text.TextStyle
import androidx.compose.ui.text.buildAnnotatedString
import androidx.compose.ui.text.font.FontFamily
import androidx.compose.ui.text.font.FontStyle
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.unit.Density
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.isSpecified
import androidx.compose.ui.unit.sp
import com.dzshzx.zeta.ui.components.horizontalScrollOnOverflow
import kotlin.math.ceil
import kotlin.math.max
import top.yukonga.miuix.kmp.basic.Text

/** 行内公式字号是所在文字的多少倍。 */
private const val INLINE_MATH_SCALE = 1.06f

/** 放不下时最多等比缩到多少；再小就换小一号字、在占位框里横向滚动。 */
private const val MIN_SHRINK = 0.78f
private const val SCROLL_SCALE = 0.92f

/** 两侧防溢出的余量、紧挨全角字时的补偿间距（以所在文字字号计）。 */
private const val SIDE_EM = 0.05f
private const val WIDE_PAD_EM = 0.11f

/** 占位框总高再多留的像素。 */
private const val EXTRA_HEIGHT_PX = 2f

private val WindowMargin = 56.dp
private val MinInlineMathWidth = 120.dp

private const val BLOCK_MATH_ID = "math"

/** 一个文字块里各行内公式的占位内容，键是公式的 id。 */
@Composable
internal fun rememberInlineMath(
    block: MarkdownTextBlock,
    style: TextStyle,
    markdown: MarkdownStyle,
    maxWidth: Dp?,
): Map<String, InlineTextContent> {
    if (block.maths.isEmpty()) return emptyMap()
    val context = LocalContext.current
    SideEffect { MathFonts.ensureLoaded(context) }
    val density = LocalDensity.current
    val limit = maxWidth ?: windowMathWidth()
    val resolver = LocalFontFamilyResolver.current
    val typeface =
        resolver
            .resolve(
                style.fontFamily ?: FontFamily.Default,
                style.fontWeight ?: FontWeight.Normal,
                style.fontStyle ?: FontStyle.Normal,
            )
            .value as? Typeface
    return remember(block, style, markdown, limit, density, typeface) {
        val textPx =
            with(density) { style.fontSize.takeIf { it.isSpecified }?.toPx() ?: 16.sp.toPx() }
        val center = textCenter(typeface, textPx)
        val maxPx = with(density) { limit.toPx() }
        block.maths.associate { math ->
            val ink = mathInk(block.text, math, style.color, markdown.textColor)
            math.id to inlineMathContent(math, textPx, center, maxPx, ink, density)
        }
    }
}

/** 窗口宽度减 56dp、至少 120dp；取不到窗口宽度时用屏幕宽度。 */
@Composable
private fun windowMathWidth(): Dp {
    val density = LocalDensity.current
    val windowPx = LocalWindowInfo.current.containerSize.width
    val window =
        if (windowPx > 0) with(density) { windowPx.toDp() }
        else LocalConfiguration.current.screenWidthDp.dp
    return max((window - WindowMargin).value, MinInlineMathWidth.value).dp
}

/** 所在文字字体的竖直中线相对基线的位置（向上为负）：行内占位按它上下居中。 */
private fun textCenter(typeface: Typeface?, textPx: Float): Float {
    val paint = Paint()
    paint.textSize = textPx
    if (typeface != null) paint.typeface = typeface
    val metrics = paint.fontMetrics
    return (metrics.ascent + metrics.descent) / 2f
}

/** 公式的颜色：覆盖整个公式的链接或文字样式里的颜色，其次所在文字的颜色，再其次正文色。 */
private fun mathInk(text: AnnotatedString, math: InlineMath, textColor: Color, body: Color): Color {
    val link =
        text.getLinkAnnotations(math.start, math.end).lastOrNull {
            it.start <= math.start && it.end >= math.end
        }
    val linkColor = (link?.item as? LinkAnnotation.Url)?.styles?.style?.color
    if (linkColor != null && linkColor.isSpecified) return linkColor
    val span =
        text.spanStyles.lastOrNull {
            it.start <= math.start && it.end >= math.end && it.item.color.isSpecified
        }
    return span?.item?.color ?: textColor.takeIf { it.isSpecified } ?: body
}

private fun inlineMathContent(
    math: InlineMath,
    textPx: Float,
    center: Float,
    maxPx: Float,
    ink: Color,
    density: Density,
): InlineTextContent {
    var fontPx = textPx * INLINE_MATH_SCALE
    var padStart = textPx * (SIDE_EM + if (math.padStart) WIDE_PAD_EM else 0f)
    var padEnd = textPx * (SIDE_EM + if (math.padEnd) WIDE_PAD_EM else 0f)
    val natural = math.layout.widthEm * fontPx + padStart + padEnd
    var width = natural
    var scrolls = false
    if (natural > maxPx) {
        val scale = maxPx / natural
        width = maxPx
        if (scale >= MIN_SHRINK) {
            fontPx *= scale
            padStart *= scale
            padEnd *= scale
        } else {
            fontPx = textPx * INLINE_MATH_SCALE * SCROLL_SCALE
            scrolls = true
        }
    }
    val painter = MathPainter(math.layout, fontPx, ink)
    val half = max(painter.ascent + center, painter.descent - center)
    val height = 2f * half + EXTRA_HEIGHT_PX
    val baseline = height / 2f - center
    val placeholder =
        with(density) {
            Placeholder(width.toSp(), height.toSp(), PlaceholderVerticalAlign.TextCenter)
        }
    val contentWidth = with(density) { (painter.width + padStart + padEnd).toDp() }
    return InlineTextContent(placeholder) {
        if (scrolls) {
            Box(Modifier.fillMaxSize().horizontalScrollOnOverflow(rememberScrollState())) {
                Canvas(Modifier.width(contentWidth).fillMaxHeight()) {
                    drawMath(painter, padStart, baseline)
                }
            }
        } else {
            Canvas(Modifier.fillMaxSize()) { drawMath(painter, padStart, baseline) }
        }
    }
}

/** 字体就绪后才画（读快照状态，就绪时自动重画）。 */
private fun DrawScope.drawMath(painter: MathPainter, left: Float, baseline: Float) {
    if (!MathFonts.ready) return
    drawIntoCanvas { painter.draw(it.nativeCanvas, left, baseline) }
}

/** 独立的块级公式：排版成功画公式，失败时显示原文。 */
@Composable
internal fun BlockMathView(block: MarkdownMath, scope: MarkdownScope) {
    val layout = block.layout
    if (layout == null) {
        MathSource(block, scope)
        return
    }
    val context = LocalContext.current
    SideEffect { MathFonts.ensureLoaded(context) }
    val style = scope.style
    val density = LocalDensity.current
    val size = if (scope.quoteDepth > 0) style.quoteMathSize else style.mathSize
    val fontPx = with(density) { size.toPx() }
    val painter =
        remember(layout, fontPx, style.textColor) { MathPainter(layout, fontPx, style.textColor) }
    val height = ceil(painter.ascent + painter.descent)
    // 整块作为一段文字里的占位：选中复制得到公式原文
    val text =
        remember(block.source) {
            buildAnnotatedString {
                appendInlineContent(BLOCK_MATH_ID, block.source.replace('\n', ' '))
            }
        }
    val inline =
        remember(painter, density) {
            val placeholder =
                with(density) {
                    Placeholder(painter.width.toSp(), height.toSp(), PlaceholderVerticalAlign.Top)
                }
            mapOf(
                BLOCK_MATH_ID to
                    InlineTextContent(placeholder) {
                        Canvas(Modifier.fillMaxSize()) { drawMath(painter, 0f, painter.ascent) }
                    },
            )
        }
    val reveal = scope.reveal
    val revealModifier =
        if (reveal != null) Modifier.revealAtomic(reveal.tracker(block.start)) else Modifier
    Box(Modifier.fillMaxWidth().then(revealModifier), contentAlignment = Alignment.Center) {
        Box(Modifier.horizontalScrollOnOverflow(rememberScrollState())) {
            Text(
                text = text,
                modifier = Modifier.padding(horizontal = 8.dp, vertical = 4.dp),
                inlineContent = inline,
                softWrap = false,
                style = PlaceholderOnly,
            )
        }
    }
}

/** 只放一个占位的文字：字号极小，行高由占位决定，不受正文行高影响。 */
private val PlaceholderOnly = TextStyle(fontSize = 1.sp)

/** 排版失败或引擎不可用：原文（含原定界符）按代码样式、次要色显示，不折行，超宽时横向滚动。 */
@Composable
private fun MathSource(block: MarkdownMath, scope: MarkdownScope) {
    val style = scope.style
    val text = remember(block.source) { AnnotatedString(block.source) }
    val textStyle = remember(style) { codeTextStyle(style.tone, style.secondaryColor) }
    Box(Modifier.fillMaxWidth().horizontalScrollOnOverflow(rememberScrollState())) {
        MarkdownPlainText(
            text = text,
            key = block.start,
            style = textStyle,
            scope = scope,
            modifier = Modifier.padding(vertical = 2.dp),
            softWrap = false,
        )
    }
}
