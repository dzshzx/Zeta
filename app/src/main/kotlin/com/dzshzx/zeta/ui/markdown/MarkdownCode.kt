package com.dzshzx.zeta.ui.markdown

import android.graphics.Rect as AndroidRect
import androidx.compose.foundation.background
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.BoxWithConstraints
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.RowScope
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.text.selection.DisableSelection
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.drawWithCache
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.nativeCanvas
import androidx.compose.ui.graphics.vector.ImageVector
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.text.TextLayoutResult
import androidx.compose.ui.text.TextMeasurer
import androidx.compose.ui.text.TextStyle
import androidx.compose.ui.text.drawText
import androidx.compose.ui.text.rememberTextMeasurer
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.dp
import com.dzshzx.zeta.core.safeCut
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.ui.components.applyMultilineHangingIndent
import com.dzshzx.zeta.ui.components.horizontalScrollOnOverflow
import com.dzshzx.zeta.ui.components.lockHorizontalDrag
import com.dzshzx.zeta.ui.components.logicalLineStartOffsets
import com.dzshzx.zeta.ui.components.miuix.ContentFoldToggle
import com.dzshzx.zeta.ui.components.miuix.CopyIconButton
import com.dzshzx.zeta.ui.components.miuix.FlatIconButton
import com.dzshzx.zeta.ui.components.miuix.IconButtonSize
import com.dzshzx.zeta.ui.components.miuix.ZetaIcons
import com.dzshzx.zeta.ui.components.miuix.nestedBlock
import com.dzshzx.zeta.ui.components.miuix.rememberContentFoldState
import com.dzshzx.zeta.ui.components.rememberSetWrapLines
import com.dzshzx.zeta.ui.components.rememberWrapLines
import com.dzshzx.zeta.ui.components.zetaHorizontalScrollbar
import top.yukonga.miuix.kmp.basic.Icon
import top.yukonga.miuix.kmp.basic.Text

private const val CODE_COLLAPSE_MIN_LINES = 24
private const val CODE_COLLAPSE_MIN_CHARS = 2_000
private const val CODE_PREVIEW_LINES = 16
private const val CODE_PREVIEW_CHARS = 1_400

internal const val CODE_LINE_GUTTER_TAG = "code_line_gutter"

@Composable
internal fun NestedCodeCardHeader(
    title: String,
    style: MarkdownStyle,
    icon: ImageVector? = null,
    minHeight: Dp = 34.dp,
    actions: @Composable RowScope.() -> Unit,
) {
    DisableSelection {
        Row(
            modifier =
                Modifier.fillMaxWidth()
                    .heightIn(min = minHeight)
                    .background(style.container)
                    .padding(start = 14.dp, end = 14.dp - IconButtonSize.Small.inset),
            verticalAlignment = Alignment.CenterVertically,
        ) {
            if (icon != null) {
                Icon(
                    imageVector = icon,
                    contentDescription = null,
                    modifier = Modifier.size(14.dp),
                    tint = style.secondaryColor,
                )
                Spacer(Modifier.width(6.dp))
            }
            Text(
                text = title,
                modifier = Modifier.weight(1f),
                style = style.codeLabel,
                maxLines = 1,
                overflow = TextOverflow.Ellipsis,
            )
            actions()
        }
    }
    Box(Modifier.fillMaxWidth().height(0.5.dp).background(style.hairline))
}

@Composable
internal fun CardHeaderIconSlot(content: @Composable () -> Unit) {
    Box(Modifier.width(48.dp), contentAlignment = Alignment.Center) { content() }
}

@Composable
internal fun NestedHeaderIconButton(
    icon: ImageVector,
    contentDescription: String,
    tint: Color,
    enabled: Boolean = true,
    selected: Boolean = false,
    maxTopBleed: Dp = 2.dp,
    wrapSlot: Boolean = true,
    onClick: () -> Unit,
) {
    val button: @Composable () -> Unit = {
        FlatIconButton(
            icon = icon,
            contentDescription = contentDescription,
            size = IconButtonSize.Small,
            enabled = enabled,
            selected = selected,
            tint = tint,
            maxTopBleed = maxTopBleed,
            onClick = onClick,
        )
    }
    if (wrapSlot) CardHeaderIconSlot(button) else button()
}

@Composable
internal fun CodeBlockView(
    block: MarkdownCodeBlock,
    scope: MarkdownScope,
    modifier: Modifier,
    extraHeaderAction: (@Composable () -> Unit)? = null,
) {
    val style = scope.style
    val wrap = rememberWrapLines()
    val setWrap = rememberSetWrapLines()
    val overLimit = remember(block.code) { shouldCollapseCode(block.code) }
    val collapsible = block.closed && scope.reveal == null && overLimit
    val saveKey = if (collapsible) block.code.hashCode() else 0
    val saveLen = if (collapsible) block.code.length else 0
    val previewEnd =
        remember(block, collapsible) {
            if (collapsible) codePreviewEnd(block.code).coerceAtMost(block.text.length)
            else block.text.length
        }
    val finder = activeTextFinder()
    // 仅当查找命中落入或跨越折叠尾部时自动展开，避免可见预览区命中导致隐藏收起入口
    val foundInHidden =
        if (collapsible && finder != null) {
            val loc = currentFindLocation(remember(block) { listOf(listOf(block)) })
            loc != null && loc.start + finder.query.length > previewEnd
        } else {
            false
        }
    val fold =
        rememberContentFoldState(
            block.start,
            saveLen,
            saveKey,
            collapsible = collapsible,
            forcedOpen = foundInHidden,
        )
    // 折叠态直接截取已高亮文本前缀并复用 SpanStyle，避免重解析语法高亮
    val displayed =
        remember(block, fold.open, previewEnd) {
            if (fold.open) {
                block
            } else {
                MarkdownCodeBlock(
                    start = block.start,
                    language = block.language,
                    code = block.code.substring(0, previewEnd),
                    closed = block.closed,
                    text = block.text.subSequence(0, previewEnd),
                )
            }
        }
    val lineStarts = remember(displayed.code) { logicalLineStartOffsets(displayed.code) }
    val lineCount = lineStarts.size
    val showGutter = lineCount > 0
    val density = LocalDensity.current
    val textMeasurer = rememberTextMeasurer(cacheSize = 12)
    val charAdvancePx =
        remember(style.code, density) {
            textMeasurer
                .measure("0", style = style.code, softWrap = false, maxLines = 1)
                .size
                .width
                .coerceAtLeast(1)
                .toFloat()
        }
    val charWidthSp = remember(charAdvancePx, density) { with(density) { charAdvancePx.toSp() } }
    val maxDigits = remember(lineCount) { maxOf(lineCount.toString().length, 2) }
    val gutterWidth =
        remember(maxDigits, charAdvancePx, density) {
            with(density) { (maxDigits * charAdvancePx).toDp() } + 14.dp
        }
    val numberStyle =
        remember(style.code, style.secondaryColor) {
            style.code.copy(color = style.secondaryColor, fontFeatureSettings = "tnum")
        }

    Column(modifier.fillMaxWidth().nestedBlock()) {
        NestedCodeCardHeader(title = block.language ?: Strings.markdownCode(), style = style) {
            extraHeaderAction?.let { action -> CardHeaderIconSlot(action) }
            NestedHeaderIconButton(
                icon = ZetaIcons.WrapText,
                contentDescription =
                    if (wrap) Strings.markdownUnwrapLines() else Strings.markdownWrapLines(),
                tint = style.secondaryColor,
                selected = wrap,
            ) {
                setWrap(!wrap)
            }
            CardHeaderIconSlot {
                CopyIconButton(
                    text = block.code,
                    size = IconButtonSize.Small,
                    tint = style.secondaryColor,
                    contentDescription = Strings.markdownCopyCode(),
                    maxTopBleed = 2.dp,
                )
            }
        }
        val verticalPad = 11.dp
        val codeStartPad = 14.dp
        val codeEndPad = 14.dp
        val fallbackLineHeightDp =
            remember(style.code, density) {
                with(density) {
                    val linePx =
                        if (style.code.lineHeight.isSp) style.code.lineHeight.toPx()
                        else style.code.fontSize.toPx() * 1.4f
                    linePx.coerceAtLeast(12f).toDp()
                }
            }
        var textLayout by remember(displayed.code, wrap) { mutableStateOf<TextLayoutResult?>(null) }
        val gutterHeightDp =
            textLayout?.let { with(density) { it.size.height.toDp() } + verticalPad * 2 }
                ?: (fallbackLineHeightDp * lineCount.coerceAtLeast(1) + verticalPad * 2)

        if (wrap) {
            BoxWithConstraints(Modifier.fillMaxWidth()) {
                val codeAreaWidthPx =
                    with(density) {
                        (maxWidth -
                                (if (showGutter) gutterWidth else 0.dp) -
                                codeStartPad -
                                codeEndPad)
                            .toPx()
                            .coerceAtLeast(charAdvancePx)
                    }
                val availableCols = (codeAreaWidthPx / charAdvancePx).toInt().coerceAtLeast(1)
                val indented =
                    remember(displayed, charWidthSp, availableCols) {
                        val styledText =
                            applyMultilineHangingIndent(
                                code = displayed.text,
                                charWidthSp = charWidthSp,
                                availableCols = availableCols,
                            )
                        if (styledText === displayed.text) displayed
                        else
                            MarkdownCodeBlock(
                                start = displayed.start,
                                language = displayed.language,
                                code = displayed.code,
                                closed = displayed.closed,
                                text = styledText,
                            )
                    }
                CodeBlockBody(
                    block = indented,
                    scope = scope,
                    softWrap = true,
                    showGutter = showGutter,
                    lineStarts = lineStarts,
                    textLayout = textLayout,
                    textLength = displayed.code.length,
                    numberStyle = numberStyle,
                    gutterWidth = gutterWidth,
                    gutterHeightDp = gutterHeightDp,
                    codeStartPad = codeStartPad,
                    codeEndPad = codeEndPad,
                    verticalPad = verticalPad,
                    measurer = textMeasurer,
                    onTextLayout = { textLayout = it },
                )
            }
        } else {
            CodeBlockBody(
                block = displayed,
                scope = scope,
                softWrap = false,
                showGutter = showGutter,
                lineStarts = lineStarts,
                textLayout = textLayout,
                textLength = displayed.code.length,
                numberStyle = numberStyle,
                gutterWidth = gutterWidth,
                gutterHeightDp = gutterHeightDp,
                codeStartPad = codeStartPad,
                codeEndPad = codeEndPad,
                verticalPad = verticalPad,
                measurer = textMeasurer,
                onTextLayout = { textLayout = it },
            )
        }
        ContentFoldToggle(fold, contentPadding = PaddingValues(horizontal = 12.dp, vertical = 6.dp))
    }
}

@Composable
private fun CodeBlockBody(
    block: MarkdownCodeBlock,
    scope: MarkdownScope,
    softWrap: Boolean,
    showGutter: Boolean,
    lineStarts: IntArray,
    textLayout: TextLayoutResult?,
    textLength: Int,
    numberStyle: TextStyle,
    gutterWidth: Dp,
    gutterHeightDp: Dp,
    codeStartPad: Dp,
    codeEndPad: Dp,
    verticalPad: Dp,
    measurer: TextMeasurer,
    onTextLayout: (TextLayoutResult) -> Unit,
) {
    val style = scope.style
    val textPadding =
        Modifier.padding(
            start = codeStartPad,
            end = codeEndPad,
            top = verticalPad,
            bottom = verticalPad,
        )
    Row(
        modifier = Modifier.fillMaxWidth().lockHorizontalDrag(),
        verticalAlignment = Alignment.Top,
    ) {
        if (showGutter) {
            CodeLineGutter(
                lineStarts = lineStarts,
                textLayout = textLayout,
                textLength = textLength,
                numberStyle = numberStyle,
                hairline = style.hairline,
                gutterWidth = gutterWidth,
                height = gutterHeightDp,
                topPadding = verticalPad,
                measurer = measurer,
            )
        }
        if (softWrap) {
            MarkdownTextView(
                block = block,
                style = style.code,
                scope = scope,
                modifier = Modifier.weight(1f).then(textPadding),
                onTextLayout = onTextLayout,
            )
        } else {
            val hScroll = rememberScrollState()
            Box(
                modifier =
                    Modifier.weight(1f)
                        .zetaHorizontalScrollbar(hScroll)
                        .horizontalScrollOnOverflow(hScroll),
                propagateMinConstraints = true,
            ) {
                MarkdownTextView(
                    block = block,
                    style = style.code,
                    scope = scope,
                    modifier = textPadding,
                    softWrap = false,
                    onTextLayout = onTextLayout,
                )
            }
        }
    }
}

/**
 * 固定左侧行号槽（自动换行与横滚模式共用）：
 * - 置入 [DisableSelection]，绝不混入复制或全选文本；
 * - 按 `textLayout` 中每个逻辑行的真实首行 Y 坐标绘制行号，折行续行留空且后续逻辑行号精准顶对齐；
 * - 预测量 `'0'..'9'` 十个等宽数字字形并按可见裁切区二分定位首行跳过视口外行，重绘期零 `measure()` 与 `String` 分配；
 * - 右侧绘制 `0.5.dp` 发丝分割线。
 */
@Composable
private fun CodeLineGutter(
    lineStarts: IntArray,
    textLayout: TextLayoutResult?,
    textLength: Int,
    numberStyle: TextStyle,
    hairline: Color,
    gutterWidth: Dp,
    height: Dp,
    topPadding: Dp,
    measurer: TextMeasurer,
) {
    val digits =
        remember(measurer, numberStyle) {
            Array(10) { digit ->
                measurer.measure(
                    text = digit.toString(),
                    style = numberStyle,
                    softWrap = false,
                    maxLines = 1,
                )
            }
        }
    val clipBounds = remember { AndroidRect() }
    DisableSelection {
        Box(
            modifier =
                Modifier.testTag(CODE_LINE_GUTTER_TAG)
                    .width(gutterWidth)
                    .height(height)
                    .drawWithCache {
                        val digitHeight = digits[0].size.height.toFloat()
                        val strokePx = 0.5.dp.toPx()
                        val topOffset = topPadding.toPx()
                        val endPad = 6.dp.toPx()
                        val minX = 2.dp.toPx()
                        onDrawBehind {
                            val dividerX = size.width - strokePx
                            drawLine(
                                color = hairline,
                                start = Offset(dividerX, 0f),
                                end = Offset(dividerX, size.height),
                                strokeWidth = strokePx,
                            )
                            val layout = textLayout ?: return@onDrawBehind
                            if (layout.lineCount <= 0 || lineStarts.isEmpty()) return@onDrawBehind
                            val hasClip = drawContext.canvas.nativeCanvas.getClipBounds(clipBounds)
                            val clipTop = if (hasClip) clipBounds.top.toFloat() else 0f
                            val clipBottom =
                                if (hasClip) clipBounds.bottom.toFloat() else size.height
                            val rightEdge = dividerX - endPad
                            val firstVisualLine =
                                layout.getLineForVerticalPosition(
                                    (clipTop - topOffset).coerceAtLeast(0f),
                                )
                            val firstCharOffset = layout.getLineStart(firstVisualLine)
                            val search = lineStarts.binarySearch(firstCharOffset)
                            val startIndex =
                                if (search >= 0) search else (search.inv() - 1).coerceAtLeast(0)
                            for (i in startIndex until lineStarts.size) {
                                val charOffset = lineStarts[i]
                                val visualLine =
                                    when {
                                        textLength == 0 -> 0
                                        charOffset >= textLength -> layout.lineCount - 1
                                        else -> layout.getLineForOffset(charOffset)
                                    }
                                if (visualLine !in 0 until layout.lineCount) continue
                                val y = topOffset + layout.getLineTop(visualLine)
                                if (y > clipBottom || y > size.height) break
                                if (y + digitHeight < clipTop) continue
                                var value = i + 1
                                var cursorX = rightEdge
                                while (value > 0) {
                                    val glyph = digits[value % 10]
                                    cursorX -= glyph.size.width
                                    drawText(
                                        textLayoutResult = glyph,
                                        topLeft = Offset(cursorX.coerceAtLeast(minX), y),
                                    )
                                    value /= 10
                                }
                            }
                        }
                    },
        )
    }
}

private fun shouldCollapseCode(code: String): Boolean {
    if (code.length > CODE_COLLAPSE_MIN_CHARS) return true
    var lines = 1
    for (i in code.indices) {
        if (code[i] == '\n' && ++lines > CODE_COLLAPSE_MIN_LINES) return true
    }
    return false
}

private fun codePreviewEnd(code: String): Int {
    var lines = 0
    val limit = minOf(code.length, CODE_PREVIEW_CHARS)
    for (i in 0 until limit) {
        if (code[i] == '\n' && ++lines >= CODE_PREVIEW_LINES) {
            return safeCut(code, i)
        }
    }
    return safeCut(code, limit)
}
