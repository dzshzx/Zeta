package com.dzshzx.zeta.ui.markdown

import android.graphics.Typeface
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.size
import androidx.compose.runtime.Composable
import androidx.compose.runtime.Immutable
import androidx.compose.runtime.Stable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.key
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.drawBehind
import androidx.compose.ui.geometry.CornerRadius
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.geometry.Size
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.drawscope.DrawScope
import androidx.compose.ui.graphics.drawscope.Stroke
import androidx.compose.ui.graphics.graphicsLayer
import androidx.compose.ui.layout.AlignmentLine
import androidx.compose.ui.layout.FirstBaseline
import androidx.compose.ui.layout.Layout
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.platform.LocalFontFamilyResolver
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.text.TextStyle
import androidx.compose.ui.text.font.FontFamily
import androidx.compose.ui.text.font.FontStyle
import androidx.compose.ui.text.font.FontSynthesis
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.Constraints
import androidx.compose.ui.unit.Density
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.TextUnit
import androidx.compose.ui.unit.constrainHeight
import androidx.compose.ui.unit.constrainWidth
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.isSpecified
import com.dzshzx.zeta.ui.components.SelectableText
import com.dzshzx.zeta.ui.components.TextLineMetricsSnapshot
import com.dzshzx.zeta.ui.components.ZetaFontWeight
import com.dzshzx.zeta.ui.components.ZetaType
import com.dzshzx.zeta.ui.components.measureOrderedMarkerWidthPx
import com.dzshzx.zeta.ui.components.miuix.MiuixSymbolIcons
import com.dzshzx.zeta.ui.components.miuix.ZetaIcons
import com.dzshzx.zeta.ui.components.rememberEffectiveLocaleTags
import com.dzshzx.zeta.ui.components.rememberTextLineMetrics
import kotlin.math.abs
import kotlin.math.ceil
import kotlin.math.roundToInt
import top.yukonga.miuix.kmp.basic.Icon

internal const val LIST_BULLET_MARKER_TAG = "markdown_list_bullet_marker"
internal const val LIST_CHECKBOX_MARKER_TAG = "markdown_list_checkbox_marker"

private val BulletSlot = 14.dp
private val OrderedSlotMinWidth = 18.dp
private val OrderedSlotPadding = 2.dp
private val MarkerGap = 6.dp
private val CheckboxSize = 17.dp
private val BulletCanvasHeight = 8.dp
private val HollowStroke = 1.2.dp
private val SquareCorner = 1.dp
private val BulletInset = 2.dp

private const val MAX_FIRST_LINE_DEPTH = 16
private const val ANCHOR_EPSILON_PX = 0.5f
private const val SHAPES = 3

internal enum class FirstLineLeafKind {
    Paragraph,
    Heading,
    Alert,
    Rule,
    Fallback,
}

/**
 * 刻意排除 `checked`、`number`、`text`、`headingLevel`，防止复选/序号/内容变化时丢弃已测首行锚点；纳入 [expectsSinkReport]
 * 防止无上报目标复用旧锚点。
 */
@Immutable
internal data class FirstLineTargetKey(
    val leafStart: Int,
    val leafKind: FirstLineLeafKind,
    val topOffsetDp: Dp,
    val expectsSinkReport: Boolean,
)

@Immutable
internal sealed interface FirstLineTarget {
    val cacheKey: FirstLineTargetKey
    val topOffsetDp: Dp
    val expectsSinkReport: Boolean

    @Immutable
    data class Text(
        val leafStart: Int,
        val leafKind: FirstLineLeafKind,
        val style: TextStyle,
        override val topOffsetDp: Dp,
    ) : FirstLineTarget {
        override val expectsSinkReport: Boolean = true
        override val cacheKey: FirstLineTargetKey =
            FirstLineTargetKey(leafStart, leafKind, topOffsetDp, expectsSinkReport = true)
    }

    @Immutable
    data class Rule(
        override val topOffsetDp: Dp,
        val nestedInList: Boolean,
    ) : FirstLineTarget {
        override val expectsSinkReport: Boolean = nestedInList
        override val cacheKey: FirstLineTargetKey =
            FirstLineTargetKey(Int.MIN_VALUE, FirstLineLeafKind.Rule, topOffsetDp, nestedInList)
    }

    @Immutable
    data class Fallback(
        val style: TextStyle,
        override val topOffsetDp: Dp,
        val nestedInList: Boolean = false,
        override val expectsSinkReport: Boolean = nestedInList,
    ) : FirstLineTarget {
        override val cacheKey: FirstLineTargetKey =
            FirstLineTargetKey(
                Int.MIN_VALUE,
                FirstLineLeafKind.Fallback,
                topOffsetDp,
                expectsSinkReport,
            )
    }
}

/** 结构化解析列表项首个视觉锚点，供回退估计、测量缓存键与分隔线对齐共用。 */
internal fun resolveFirstLineTarget(
    blocks: List<MarkdownBlock>,
    quoteDepth: Int,
    style: MarkdownStyle,
): FirstLineTarget =
    resolveFirstLineTargetImpl(
        blocks = blocks,
        quoteDepth = quoteDepth,
        style = style,
        topOffsetDp = 0.dp,
        nestedInList = false,
        depth = 0,
    )

private fun resolveFirstLineTargetImpl(
    blocks: List<MarkdownBlock>,
    quoteDepth: Int,
    style: MarkdownStyle,
    topOffsetDp: Dp,
    nestedInList: Boolean,
    depth: Int,
): FirstLineTarget {
    if (depth >= MAX_FIRST_LINE_DEPTH) {
        return FirstLineTarget.Fallback(
            style = style.body,
            topOffsetDp = topOffsetDp,
            nestedInList = nestedInList,
            expectsSinkReport = false,
        )
    }
    val first =
        blocks.firstOrNull()
            ?: return FirstLineTarget.Fallback(
                style = style.body,
                topOffsetDp = topOffsetDp,
                nestedInList = nestedInList,
            )
    return when (first) {
        is MarkdownParagraph ->
            FirstLineTarget.Text(
                leafStart = first.start,
                leafKind = FirstLineLeafKind.Paragraph,
                style = style.body,
                topOffsetDp = topOffsetDp,
            )
        is MarkdownHeading ->
            FirstLineTarget.Text(
                leafStart = first.start,
                leafKind = FirstLineLeafKind.Heading,
                style = style.heading(first.level),
                topOffsetDp = topOffsetDp,
            )
        is MarkdownAlert ->
            FirstLineTarget.Text(
                leafStart = first.start,
                leafKind = FirstLineLeafKind.Alert,
                style = style.alertTitle,
                topOffsetDp = topOffsetDp + AlertVerticalPadding,
            )
        is MarkdownQuote -> {
            val nextTop = if (quoteDepth == 0) topOffsetDp + QuoteTopPadding else topOffsetDp
            resolveFirstLineTargetImpl(
                blocks = first.blocks,
                quoteDepth = quoteDepth + 1,
                style = style,
                topOffsetDp = nextTop,
                nestedInList = nestedInList,
                depth = depth + 1,
            )
        }
        is MarkdownList ->
            resolveFirstLineTargetImpl(
                blocks = first.items.firstOrNull()?.blocks.orEmpty(),
                quoteDepth = quoteDepth,
                style = style,
                topOffsetDp = topOffsetDp,
                nestedInList = true,
                depth = depth + 1,
            )
        is MarkdownRule ->
            FirstLineTarget.Rule(topOffsetDp = topOffsetDp, nestedInList = nestedInList)
        is MarkdownCodeBlock,
        is MarkdownTableCell,
        is MarkdownTable,
        is MarkdownMath,
        is MarkdownCarousel,
        is MarkdownImageBlock,
        is MarkdownMediaBlock,
        is MarkdownEmbedBlock ->
            FirstLineTarget.Fallback(
                style = style.body,
                topOffsetDp = topOffsetDp,
                nestedInList = nestedInList,
            )
    }
}

@Stable
private class FirstLineAnchor : FirstLineSink {
    var hasMeasured: Boolean = false
    var baselinePx: Float = 0f
    var opticalCenterPx: Float = 0f
    var lineBottomPx: Float = 0f
    var measuring: Boolean = false
    var outOfBandVersion: Int by mutableIntStateOf(0)

    override fun reportTextLine(baselinePx: Float, opticalCenterPx: Float, lineBottomPx: Float) {
        val changed =
            !hasMeasured ||
                abs(this.baselinePx - baselinePx) > ANCHOR_EPSILON_PX ||
                abs(this.opticalCenterPx - opticalCenterPx) > ANCHOR_EPSILON_PX ||
                abs(this.lineBottomPx - lineBottomPx) > ANCHOR_EPSILON_PX
        this.hasMeasured = true
        this.baselinePx = baselinePx
        this.opticalCenterPx = opticalCenterPx
        this.lineBottomPx = lineBottomPx
        if (!measuring && changed) {
            outOfBandVersion++
        }
    }
}

private data class ListItemPlacement(
    val targetBaselinePx: Float,
    val targetCenterPx: Float,
    val targetBottomPx: Float,
    val markerY: Int,
    val contentY: Int,
)

@Composable
internal fun ListView(
    list: MarkdownList,
    scope: MarkdownScope,
    modifier: Modifier = Modifier,
    firstLineSink: FirstLineSink? = null,
) {
    val orderedStyle =
        remember(scope.style.orderedMarker) {
            scope.style.orderedMarker.copy(lineHeight = TextUnit.Unspecified)
        }
    val listMinSlotDp = rememberListMinSlotDp(list, orderedStyle)
    Column(modifier.fillMaxWidth()) {
        var previous: MarkdownListItem? = null
        list.items.forEachIndexed { index, item ->
            val itemSink = if (index == 0) firstLineSink else null
            key(item.start) {
                previous?.let { Spacer(Modifier.height(itemGap(list, it, item, scope.style))) }
                ListItemRow(
                    list = list,
                    item = item,
                    scope = scope,
                    parentFirstLineSink = itemSink,
                    minSlotDpOverride = listMinSlotDp,
                )
            }
            previous = item
        }
    }
}

internal fun itemGap(
    list: MarkdownList,
    previous: MarkdownListItem,
    current: MarkdownListItem,
    style: MarkdownStyle,
): Dp {
    val metrics = style.metrics
    val gap =
        when {
            list.loose -> metrics.looseItemGap
            !previous.isSingleParagraph() || !current.isSingleParagraph() -> metrics.blockItemGap
            else -> metrics.tightItemGap
        }
    return gap.dp
}

private fun MarkdownListItem.isSingleParagraph() =
    blocks.size == 1 && blocks[0] is MarkdownParagraph

@Composable
internal fun ListItemRow(
    list: MarkdownList,
    item: MarkdownListItem,
    scope: MarkdownScope,
    modifier: Modifier = Modifier,
    parentFirstLineSink: FirstLineSink? = null,
    minSlotDpOverride: Dp = Dp.Unspecified,
) {
    val style = scope.style
    val density = LocalDensity.current
    val markerModifier = markerVisibility(item, scope.reveal)
    val gaps = if (list.loose) BlockGaps.Normal else BlockGaps.Compact
    val isOrdered = list.ordered && item.checked == null
    val target =
        remember(item.blocks, scope.quoteDepth, style) {
            resolveFirstLineTarget(item.blocks, scope.quoteDepth, style)
        }
    val needsOrderedStyle = list.ordered || target is FirstLineTarget.Rule
    val orderedStyle =
        if (needsOrderedStyle) {
            remember(style.orderedMarker) {
                style.orderedMarker.copy(lineHeight = TextUnit.Unspecified)
            }
        } else {
            style.orderedMarker
        }
    val targetStyle =
        when (target) {
            is FirstLineTarget.Text -> target.style
            is FirstLineTarget.Fallback -> target.style
            is FirstLineTarget.Rule -> style.body
        }
    val targetMetrics = rememberTextLineMetrics(targetStyle)
    val orderedMetrics =
        if (isOrdered || target is FirstLineTarget.Rule) rememberTextLineMetrics(orderedStyle)
        else targetMetrics
    val anchor = remember(target.cacheKey) { FirstLineAnchor() }
    val minSlotDp =
        if (minSlotDpOverride != Dp.Unspecified) {
            minSlotDpOverride
        } else {
            rememberListMinSlotDp(list, orderedStyle)
        }
    val topOffsetPx = with(density) { target.topOffsetDp.toPx() }
    val ruleCenterPx = with(density) { RuleCenterY.toPx() }
    val minSlotPx = with(density) { minSlotDp.roundToPx() }
    val gapPx = with(density) { MarkerGap.roundToPx() }

    // 红线：严禁对 contentPlaceable（承载多块正文的 MarkdownBlocks Column）查询任何 AlignmentLine（如 FirstBaseline）。
    // Compose 在父测量期查询 Column[FirstBaseline] 后，若首块（如 RevealNode）高度从 0 展开，Column 会更新总高但漏掉后续子块的重排，
    // 导致嵌套列表与首段重叠并在项底留白；仅允许从 markerPlaceable 读取 FirstBaseline，正文首行基线/中线一律经 FirstLineSink 单向上报。
    Layout(
        content = {
            when {
                isOrdered -> OrderedMarker(item, orderedStyle, markerModifier)
                item.checked != null -> CheckboxMarker(item.checked, style, markerModifier)
                else ->
                    BulletMarker(
                        shape = scope.listLevel % SHAPES,
                        color = style.secondaryColor,
                        metrics = style.metrics,
                        modifier = markerModifier,
                    )
            }
            MarkdownBlocks(
                blocks = item.blocks,
                scope = scope.inList(),
                gaps = gaps,
                firstLineSink = if (target.expectsSinkReport) anchor else null,
            )
        },
        modifier = modifier.fillMaxWidth(),
    ) { measurables, constraints ->
        // 订阅带外锚点版本号：仅当子块在 measuring == false 时首行真实变化才会自增，
        // 在 measure 阶段直接观察可同步重算 totalHeight/minFirstLineHeight 并向父层安全上报，绝不在 placement 写状态。
        @Suppress("UNUSED_VARIABLE") val observedAnchorVersion = anchor.outOfBandVersion
        val maxWidth = constraints.maxWidth
        val availableWidth =
            if (constraints.hasBoundedWidth) (maxWidth - gapPx).coerceAtLeast(0)
            else Constraints.Infinity
        val effectiveMinSlotPx =
            if (constraints.hasBoundedWidth) minSlotPx.coerceAtMost(availableWidth) else minSlotPx
        val markerPlaceable =
            measurables[0].measure(
                Constraints(
                    minWidth = effectiveMinSlotPx,
                    maxWidth = availableWidth,
                    minHeight = 0,
                    maxHeight =
                        if (constraints.hasBoundedHeight) constraints.maxHeight
                        else Constraints.Infinity,
                ),
            )
        val rawBaseline =
            if (isOrdered) markerPlaceable[FirstBaseline] else AlignmentLine.Unspecified
        val markerBaselinePx =
            if (rawBaseline != AlignmentLine.Unspecified) {
                rawBaseline.toFloat()
            } else {
                orderedMetrics.fallbackBaselinePx(
                    if (markerPlaceable.height > 0) markerPlaceable.height.toFloat()
                    else orderedMetrics.naturalLineHeight,
                )
            }
        val contentWidth =
            if (constraints.hasBoundedWidth)
                (maxWidth - markerPlaceable.width - gapPx).coerceAtLeast(0)
            else Constraints.Infinity
        val contentConstraints =
            Constraints(
                minWidth = if (constraints.hasBoundedWidth) contentWidth else 0,
                maxWidth = contentWidth,
                minHeight = 0,
                maxHeight = Constraints.Infinity,
            )
        anchor.measuring = true
        val contentPlaceable =
            try {
                measurables[1].measure(contentConstraints)
            } finally {
                anchor.measuring = false
            }
        val placement =
            computeListPlacement(
                target = target,
                anchor = anchor,
                isOrdered = isOrdered,
                markerHeightPx = markerPlaceable.height.toFloat(),
                markerBaselinePx = markerBaselinePx,
                orderedMetrics = orderedMetrics,
                targetStyle = targetStyle,
                targetMetrics = targetMetrics,
                topOffsetPx = topOffsetPx,
                ruleCenterPx = ruleCenterPx,
                density = density,
            )
        parentFirstLineSink?.reportTextLine(
            baselinePx = placement.targetBaselinePx + placement.contentY,
            opticalCenterPx = placement.targetCenterPx + placement.contentY,
            lineBottomPx = placement.targetBottomPx + placement.contentY,
        )
        val minFirstLineHeight =
            if (target is FirstLineTarget.Rule) 0
            else ceil(placement.targetBottomPx + placement.contentY).toInt()
        val totalWidth =
            constraints.constrainWidth(
                if (constraints.hasBoundedWidth) maxWidth
                else markerPlaceable.width + gapPx + contentPlaceable.width,
            )
        val totalHeight =
            constraints.constrainHeight(
                maxOf(
                    placement.contentY + contentPlaceable.height,
                    placement.markerY + markerPlaceable.height,
                    minFirstLineHeight,
                ),
            )
        val contentX = markerPlaceable.width + gapPx
        layout(totalWidth, totalHeight) {
            markerPlaceable.placeRelative(0, placement.markerY)
            contentPlaceable.placeRelative(contentX, placement.contentY)
        }
    }
}

private fun computeListPlacement(
    target: FirstLineTarget,
    anchor: FirstLineAnchor,
    isOrdered: Boolean,
    markerHeightPx: Float,
    markerBaselinePx: Float,
    orderedMetrics: TextLineMetricsSnapshot,
    targetStyle: TextStyle,
    targetMetrics: TextLineMetricsSnapshot,
    topOffsetPx: Float,
    ruleCenterPx: Float,
    density: Density,
): ListItemPlacement {
    val targetBaselinePx: Float
    val targetCenterPx: Float
    val targetBottomPx: Float
    val markerAnchorPx: Float
    val targetAnchorPx: Float
    val useMeasured = target.expectsSinkReport && anchor.hasMeasured
    if (target is FirstLineTarget.Rule) {
        targetCenterPx = if (useMeasured) anchor.opticalCenterPx else topOffsetPx + ruleCenterPx
        targetBaselinePx =
            if (useMeasured) anchor.baselinePx
            else targetCenterPx - orderedMetrics.fontMetricsCenter
        targetBottomPx = 0f
        markerAnchorPx =
            if (isOrdered) markerBaselinePx + orderedMetrics.fontMetricsCenter
            else markerHeightPx / 2f
        targetAnchorPx = targetCenterPx
    } else {
        if (useMeasured) {
            targetBaselinePx = anchor.baselinePx
            targetCenterPx = anchor.opticalCenterPx
            targetBottomPx = anchor.lineBottomPx
        } else {
            val fallbackLineHeightPx = targetMetrics.fallbackLineHeightPx(targetStyle, density)
            targetBaselinePx = topOffsetPx + targetMetrics.fallbackBaselinePx(fallbackLineHeightPx)
            targetCenterPx = targetMetrics.opticalCenterFromBaselinePx(targetBaselinePx)
            targetBottomPx = topOffsetPx + fallbackLineHeightPx
        }
        markerAnchorPx = if (isOrdered) markerBaselinePx else markerHeightPx / 2f
        targetAnchorPx = if (isOrdered) targetBaselinePx else targetCenterPx
    }
    val desiredMarkerY = (targetAnchorPx - markerAnchorPx).roundToInt()
    val markerY = desiredMarkerY.coerceAtLeast(0)
    val contentY = (-desiredMarkerY).coerceAtLeast(0)
    return ListItemPlacement(
        targetBaselinePx = targetBaselinePx,
        targetCenterPx = targetCenterPx,
        targetBottomPx = targetBottomPx,
        markerY = markerY,
        contentY = contentY,
    )
}

private fun markerVisibility(item: MarkdownListItem, reveal: RevealCoordinator?): Modifier {
    if (reveal == null) return Modifier
    // 只有图片、媒体或嵌入卡片的项没有逐字出现的文字，直接显示
    val key = firstContentKey(item.blocks) ?: if (item.blocks.isEmpty()) null else return Modifier
    return Modifier.graphicsLayer { alpha = if (key != null && reveal.isStarted(key)) 1f else 0f }
}

@Composable
private fun rememberListMinSlotDp(list: MarkdownList, orderedStyle: TextStyle): Dp {
    if (!list.ordered) {
        return if (list.hasTaskItem) maxOf(BulletSlot, CheckboxSize) else BulletSlot
    }
    val density = LocalDensity.current
    val resolver = LocalFontFamilyResolver.current
    val typeface =
        resolver
            .resolve(
                fontFamily = orderedStyle.fontFamily ?: FontFamily.Default,
                fontWeight = orderedStyle.fontWeight ?: ZetaFontWeight.Body,
                fontStyle = orderedStyle.fontStyle ?: FontStyle.Normal,
                fontSynthesis = orderedStyle.fontSynthesis ?: FontSynthesis.All,
            )
            .value as? Typeface
    val localeTags = rememberEffectiveLocaleTags(orderedStyle)
    val fallbackSize = ZetaType.Body.fontSize
    val sizePx =
        with(density) {
            (if (orderedStyle.fontSize.isSpecified) orderedStyle.fontSize else fallbackSize).toPx()
        }
    val letterSpacingPx =
        with(density) {
            if (orderedStyle.letterSpacing.isSpecified) orderedStyle.letterSpacing.toPx() else 0f
        }
    val features = orderedStyle.fontFeatureSettings.orEmpty()
    val maxDigits = list.maxNumberDigits
    return remember(typeface, sizePx, letterSpacingPx, features, localeTags, maxDigits, density) {
        val widthPx =
            measureOrderedMarkerWidthPx(
                typeface = typeface,
                sizePx = sizePx,
                letterSpacingPx = letterSpacingPx,
                fontFeatureSettings = features,
                localeTags = localeTags,
                maxDigits = maxDigits,
            )
        maxOf(OrderedSlotMinWidth, with(density) { widthPx.toDp() } + OrderedSlotPadding)
    }
}

@Composable
private fun OrderedMarker(
    item: MarkdownListItem,
    orderedStyle: TextStyle,
    modifier: Modifier,
) {
    SelectableText(
        text = "${item.number}.",
        style = orderedStyle,
        maxLines = 1,
        overflow = TextOverflow.Ellipsis,
        modifier = modifier,
    )
}

@Composable
private fun CheckboxMarker(
    checked: Boolean,
    style: MarkdownStyle,
    modifier: Modifier,
) {
    Box(
        modifier = modifier.testTag(LIST_CHECKBOX_MARKER_TAG),
        contentAlignment = Alignment.CenterStart,
    ) {
        Icon(
            imageVector = if (checked) MiuixSymbolIcons.Tasks else ZetaIcons.CheckboxBlank,
            contentDescription = null,
            modifier = Modifier.size(CheckboxSize),
            tint = if (checked) style.checked else style.secondaryColor,
        )
    }
}

@Composable
private fun BulletMarker(
    shape: Int,
    color: Color,
    metrics: ListMetrics,
    modifier: Modifier,
) {
    Box(
        modifier.height(BulletCanvasHeight).testTag(LIST_BULLET_MARKER_TAG).drawBehind {
            drawBullet(shape, Offset(0f, size.height / 2f), color, metrics)
        },
    )
}

private fun DrawScope.drawBullet(
    shape: Int,
    at: Offset,
    color: Color,
    metrics: ListMetrics,
) {
    val inset = BulletInset.toPx()
    when (shape) {
        0 -> {
            val radius = metrics.dotDiameter.dp.toPx() / 2f
            drawCircle(color, radius, Offset(inset + radius, at.y))
        }
        1 -> {
            val radius = metrics.dotDiameter.dp.toPx() / 2f
            val stroke = HollowStroke.toPx()
            drawCircle(
                color,
                radius,
                Offset(inset + radius, at.y),
                style = Stroke(width = stroke),
            )
        }
        else -> {
            val side = metrics.squareSide.dp.toPx()
            drawRoundRect(
                color = color,
                topLeft = Offset(inset, at.y - side / 2f),
                size = Size(side, side),
                cornerRadius = CornerRadius(SquareCorner.toPx()),
            )
        }
    }
}

internal fun firstContentKey(blocks: List<MarkdownBlock>): Int? {
    for (block in blocks) {
        val key =
            when (block) {
                is MarkdownTextBlock -> block.start.takeIf { block.text.isNotEmpty() }
                is MarkdownMath -> block.start.takeIf { block.source.isNotEmpty() }
                is MarkdownQuote -> firstContentKey(block.blocks)
                is MarkdownAlert -> firstContentKey(block.blocks)
                is MarkdownList -> block.items.firstOrNull()?.let { firstContentKey(it.blocks) }
                is MarkdownTable -> block.header.firstOrNull { it.text.isNotEmpty() }?.start
                is MarkdownCarousel -> block.slides.firstOrNull()?.let(::firstContentKey)
                is MarkdownRule,
                is MarkdownImageBlock,
                is MarkdownMediaBlock,
                is MarkdownEmbedBlock -> null
            }
        if (key != null) return key
    }
    return null
}
