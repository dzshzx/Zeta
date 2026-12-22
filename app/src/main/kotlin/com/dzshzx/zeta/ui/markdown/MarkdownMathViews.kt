package com.dzshzx.zeta.ui.markdown

import android.graphics.Paint
import android.graphics.Typeface
import androidx.compose.foundation.Canvas
import androidx.compose.foundation.clickable
import androidx.compose.foundation.interaction.MutableInteractionSource
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxHeight
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.text.InlineTextContent
import androidx.compose.foundation.text.appendInlineContent
import androidx.compose.foundation.text.selection.DisableSelection
import androidx.compose.runtime.Composable
import androidx.compose.runtime.SideEffect
import androidx.compose.runtime.derivedStateOf
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clipToBounds
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.drawscope.DrawScope
import androidx.compose.ui.graphics.drawscope.drawIntoCanvas
import androidx.compose.ui.graphics.isSpecified
import androidx.compose.ui.graphics.nativeCanvas
import androidx.compose.ui.layout.layout
import androidx.compose.ui.platform.LocalConfiguration
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.platform.LocalFontFamilyResolver
import androidx.compose.ui.platform.LocalWindowInfo
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.text.AnnotatedString
import androidx.compose.ui.text.LinkAnnotation
import androidx.compose.ui.text.Placeholder
import androidx.compose.ui.text.PlaceholderVerticalAlign
import androidx.compose.ui.text.TextLayoutResult
import androidx.compose.ui.text.TextStyle
import androidx.compose.ui.text.buildAnnotatedString
import androidx.compose.ui.text.font.FontFamily
import androidx.compose.ui.text.font.FontStyle
import androidx.compose.ui.unit.Density
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.constrainHeight
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.isSpecified
import androidx.compose.ui.unit.sp
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.ui.components.SelectableText
import com.dzshzx.zeta.ui.components.ZetaFontWeight
import com.dzshzx.zeta.ui.components.copyText
import com.dzshzx.zeta.ui.components.horizontalScrollOnOverflow
import com.dzshzx.zeta.ui.components.miuix.MiuixSymbolIcons
import com.dzshzx.zeta.ui.components.miuix.rememberCopiedFeedback
import com.dzshzx.zeta.ui.components.zetaHorizontalScrollbar
import kotlin.math.ceil
import kotlin.math.max
import kotlin.math.min

private const val INLINE_MATH_SCALE = 1.06f

private const val MIN_SHRINK = 0.78f
private const val SCROLL_SCALE = 0.92f

private const val SIDE_EM = 0.05f
private const val WIDE_PAD_EM = 0.11f

private const val EXTRA_HEIGHT_PX = 2f

private val WindowMargin = 56.dp
private val MinInlineMathWidth = 120.dp

private const val BLOCK_MATH_ID = "math"
private const val BLOCK_MATH_REST_ID = "math-rest"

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
    if (MathFonts.failed) return emptyMap()
    val density = LocalDensity.current
    val limit = maxWidth ?: windowMathWidth()
    val resolver = LocalFontFamilyResolver.current
    val typeface =
        resolver
            .resolve(
                style.fontFamily ?: FontFamily.Default,
                style.fontWeight ?: ZetaFontWeight.Body,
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

@Composable
private fun windowMathWidth(): Dp {
    val density = LocalDensity.current
    val windowPx = LocalWindowInfo.current.containerSize.width
    val window =
        if (windowPx > 0) with(density) { windowPx.toDp() }
        else LocalConfiguration.current.screenWidthDp.dp
    return max((window - WindowMargin).value, MinInlineMathWidth.value).dp
}

private fun textCenter(typeface: Typeface?, textPx: Float): Float {
    val paint = Paint()
    paint.textSize = textPx
    if (typeface != null) paint.typeface = typeface
    val metrics = paint.fontMetrics
    return (metrics.ascent + metrics.descent) / 2f
}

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
    val placeholder = density.pxPlaceholder(width, height, PlaceholderVerticalAlign.TextCenter)
    val contentWidth = with(density) { (painter.width + padStart + padEnd).toDp() }
    return InlineTextContent(placeholder) {
        if (scrolls) {
            val inlineScroll = rememberScrollState()
            Box(
                Modifier.fillMaxSize()
                    .zetaHorizontalScrollbar(
                        inlineScroll,
                        bottomInset = 0.dp,
                        horizontalInset = 2.dp,
                    )
                    .horizontalScrollOnOverflow(inlineScroll),
            ) {
                Canvas(Modifier.width(contentWidth).fillMaxHeight()) {
                    drawMath(painter, padStart, baseline)
                }
            }
        } else {
            Canvas(Modifier.fillMaxSize()) { drawMath(painter, padStart, baseline) }
        }
    }
}

private fun DrawScope.drawMath(painter: MathPainter, left: Float, baseline: Float) {
    if (!MathFonts.ready) return
    drawIntoCanvas { painter.draw(it.nativeCanvas, left, baseline) }
}

/**
 * 按像素给出占位尺寸。Compose 把占位的 sp 经同一个 [Density] 的 toPx 换回像素（Android 14 起是非线性的字号换算）， toSp 正是它的逆运算，往返不失真；按
 * density × fontScale 线性折算反而会在大字号下对不上。
 */
internal fun Density.pxPlaceholder(
    widthPx: Float,
    heightPx: Float,
    align: PlaceholderVerticalAlign,
): Placeholder = Placeholder(widthPx.toSp(), heightPx.toSp(), align)

@Composable
internal fun BlockMathView(
    block: MarkdownMath,
    scope: MarkdownScope,
    modifier: Modifier = Modifier,
) {
    val layout = block.layout
    val context = LocalContext.current
    if (layout != null) SideEffect { MathFonts.ensureLoaded(context) }
    if (layout == null || MathFonts.failed) {
        MathSource(block, scope, modifier)
        return
    }
    val style = scope.style
    val density = LocalDensity.current
    val size = if (scope.quoteDepth > 0) style.quoteMathSize else style.mathSize
    val fontPx = with(density) { size.toPx() }
    val painter =
        remember(layout, fontPx, style.textColor) { MathPainter(layout, fontPx, style.textColor) }
    val height = ceil(painter.ascent + painter.descent)
    val text = remember(block.source) { blockMathText(block.source) }
    val inline =
        remember(painter, density) {
            val placeholder =
                density.pxPlaceholder(painter.width, height, PlaceholderVerticalAlign.Top)
            mapOf(
                BLOCK_MATH_ID to
                    InlineTextContent(placeholder) {
                        Canvas(Modifier.fillMaxSize()) { drawMath(painter, 0f, painter.ascent) }
                    },
                BLOCK_MATH_REST_ID to RestOfSource,
            )
        }
    val reveal = scope.reveal
    val revealModifier =
        if (reveal != null) Modifier.revealAtomic(reveal.tracker(block.start)) else Modifier
    val firstLine = remember { FirstLineHeight() }
    val scroll = rememberScrollState()
    val overflowing by
        remember(scroll) { derivedStateOf { scroll.maxValue in 1 until Int.MAX_VALUE } }
    var tapActionsVisible by remember(block.start, block.source) { mutableStateOf(false) }
    val showActionStrip = reveal == null && (overflowing || tapActionsVisible)
    val openMathFullScreen = LocalOpenMathFullScreen.current
    Column(modifier.fillMaxWidth().then(revealModifier)) {
        val canToggleActions = reveal == null && !overflowing
        Box(
            modifier =
                Modifier.fillMaxWidth()
                    .then(
                        if (canToggleActions) {
                            Modifier.heightIn(min = 48.dp).clickable(
                                interactionSource = remember { MutableInteractionSource() },
                                indication = null,
                                role = Role.Button,
                                onClickLabel = Strings.commonMoreActions(),
                            ) {
                                tapActionsVisible = !tapActionsVisible
                            }
                        } else {
                            Modifier
                        },
                    ),
            contentAlignment = Alignment.Center,
        ) {
            Box(
                Modifier.zetaHorizontalScrollbar(scroll)
                    .horizontalScrollOnOverflow(scroll)
                    .padding(bottom = if (overflowing) 8.dp else 0.dp),
            ) {
                SelectableText(
                    text = text,
                    modifier =
                        Modifier.padding(horizontal = 8.dp, vertical = 4.dp)
                            .then(if ('\n' in text.text) firstLine.modifier else Modifier),
                    inlineContent = inline,
                    softWrap = false,
                    onTextLayout = {
                        firstLine.onTextLayout(it)
                    },
                    style = PlaceholderOnly,
                )
            }
        }
        if (showActionStrip) {
            MathActionStrip(
                block = block,
                onOpenFullScreen = openMathFullScreen?.let { open -> { open(block) } },
            )
        }
    }
}

/** 块级公式溢出或轻点显露的非侵入操作条（全屏缩放 / 复制 LaTeX 源码），不遮挡公式字形且置入 [DisableSelection]。 */
@Composable
private fun MathActionStrip(
    block: MarkdownMath,
    onOpenFullScreen: (() -> Unit)?,
) {
    val context = LocalContext.current
    val (copied, markCopied) = rememberCopiedFeedback(block.source)
    DisableSelection {
        Row(
            modifier = Modifier.fillMaxWidth(),
            horizontalArrangement = Arrangement.spacedBy(12.dp, Alignment.End),
            verticalAlignment = Alignment.CenterVertically,
        ) {
            if (onOpenFullScreen != null) {
                CompactInlineAction(
                    icon = MiuixSymbolIcons.Show,
                    label = Strings.markdownFullscreen(),
                    active = false,
                    onClick = onOpenFullScreen,
                )
            }
            CompactInlineAction(
                icon = if (copied) MiuixSymbolIcons.Ok else MiuixSymbolIcons.Copy,
                label = if (copied) Strings.commonCopied() else Strings.markdownCopyLatex(),
                active = copied,
                onClick = {
                    copyText(context, "latex", block.source)
                    markCopied()
                },
            )
        }
    }
}

/**
 * 块级公式整块作为一段文字里的占位，选中复制得到原文，原文里的换行照样保留（`%` 注释只到行尾，换成空格会吞掉后文）。 占位不能跨过换行：Android 的排版在换行处断段，跨段的占位会被拆开、
 * 公式画不出来。所以第一行原文由公式占位顶替，后面每一行各由一个零尺寸的占位顶替，排版只占第一行的高度（见 [FirstLineHeight]）。
 */
internal fun blockMathText(source: String): AnnotatedString {
    val lines = source.split('\n')
    if (lines.size == 1 || lines.first().isEmpty()) {
        return buildAnnotatedString {
            appendInlineContent(BLOCK_MATH_ID, source.replace('\n', ' '))
        }
    }
    return buildAnnotatedString {
        appendInlineContent(BLOCK_MATH_ID, lines.first())
        for (i in 1 until lines.size) {
            append('\n')
            if (lines[i].isNotEmpty()) appendInlineContent(BLOCK_MATH_REST_ID, lines[i])
        }
    }
}

private val RestOfSource =
    InlineTextContent(Placeholder(0.sp, 0.sp, PlaceholderVerticalAlign.Top)) {}

private class FirstLineHeight {
    private var bottom = -1

    fun onTextLayout(layout: TextLayoutResult) {
        bottom = if (layout.lineCount > 1) ceil(layout.getLineBottom(0)).toInt() else -1
    }

    val modifier =
        Modifier.clipToBounds().layout { measurable, constraints ->
            val placeable = measurable.measure(constraints)
            val height = if (bottom >= 0) min(bottom, placeable.height) else placeable.height
            layout(placeable.width, constraints.constrainHeight(height)) { placeable.place(0, 0) }
        }
}

private val PlaceholderOnly = TextStyle(fontSize = 1.sp)

@Composable
private fun MathSource(
    block: MarkdownMath,
    scope: MarkdownScope,
    modifier: Modifier = Modifier,
) {
    val style = scope.style
    val text = remember(block.source) { AnnotatedString(block.source) }
    val textStyle = remember(style) { codeTextStyle(style.tone, style.secondaryColor) }
    val scroll = rememberScrollState()
    Box(
        modifier.fillMaxWidth().zetaHorizontalScrollbar(scroll).horizontalScrollOnOverflow(scroll),
    ) {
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
