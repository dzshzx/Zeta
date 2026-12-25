package com.dzshzx.zeta.ui.markdown

import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.layout.widthIn
import androidx.compose.runtime.Composable
import androidx.compose.runtime.key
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
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.dp
import com.dzshzx.zeta.ui.components.SelectableText
import com.dzshzx.zeta.ui.components.miuix.MiuixSymbolIcons
import com.dzshzx.zeta.ui.components.miuix.ZetaIcons
import top.yukonga.miuix.kmp.basic.Icon

private val BulletSlot = 14.dp
private val MarkerGap = 6.dp
private val CheckboxSize = 17.dp
private val HollowStroke = 1.2.dp
private val SquareCorner = 1.dp
private val BulletInset = 2.dp

private val QuoteTopPadding = 8.dp

private const val BULLET_HEIGHT_FRACTION = 0.52f

private const val SHAPES = 3

@Composable
internal fun ListView(list: MarkdownList, scope: MarkdownScope, modifier: Modifier = Modifier) {
    Column(modifier.fillMaxWidth()) {
        var previous: MarkdownListItem? = null
        for (item in list.items) {
            key(item.start) {
                previous?.let { Spacer(Modifier.height(itemGap(list, it, item, scope.style))) }
                ListItemRow(list, item, scope)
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
) {
    val style = scope.style
    val markerModifier = markerVisibility(item, scope.reveal)
    val gaps = if (list.loose) BlockGaps.Normal else BlockGaps.Compact
    // 不能把 Row.alignByBaseline() 挂在承载多块正文的 Column（MarkdownBlocks）上：Compose 在父 Row 测量期查询
    // Column[FirstBaseline] 后，若首块（如 RevealNode）高度从 0 展开，Column 会更新总高但漏掉后续子块的重排，
    // 导致嵌套列表与首段重叠并在项底留白；改用与 GraphicMarker 相同的首行行高/引用顶距对齐序号。
    Row(modifier.fillMaxWidth()) {
        val slot = Modifier.widthIn(min = markerSlot(list)).then(markerModifier)
        if (list.ordered && item.checked == null) {
            OrderedMarker(item, scope, slot)
        } else {
            GraphicMarker(item, scope, slot)
        }
        Spacer(Modifier.width(MarkerGap))
        MarkdownBlocks(
            item.blocks,
            scope.inList(),
            Modifier.weight(1f),
            gaps = gaps,
        )
    }
}

private fun markerVisibility(item: MarkdownListItem, reveal: RevealCoordinator?): Modifier {
    if (reveal == null) return Modifier
    // 只有图片、媒体或嵌入卡片的项没有逐字出现的文字，直接显示
    val key = firstContentKey(item.blocks) ?: if (item.blocks.isEmpty()) null else return Modifier
    return Modifier.graphicsLayer { alpha = if (key != null && reveal.isStarted(key)) 1f else 0f }
}

private fun markerSlot(list: MarkdownList): Dp {
    if (!list.ordered) return BulletSlot
    val last = list.items.lastOrNull()?.number ?: 1
    val digits = last.toString().length
    return if (digits <= 1) 18.dp else (digits * 9 + 6).dp
}

@Composable
private fun markerLineHeight(first: MarkdownBlock?, style: MarkdownStyle): Dp =
    with(LocalDensity.current) {
        (if (first is MarkdownHeading) style.heading(first.level) else style.body).lineHeight.toDp()
    }

private fun markerTopOffset(first: MarkdownBlock?, scope: MarkdownScope): Dp =
    if (first is MarkdownQuote && scope.quoteDepth == 0) QuoteTopPadding else 0.dp

@Composable
private fun OrderedMarker(item: MarkdownListItem, scope: MarkdownScope, modifier: Modifier) {
    val style = scope.style
    val first = item.blocks.firstOrNull()
    val lineHeight = markerLineHeight(first, style)
    val offset = markerTopOffset(first, scope)
    Box(
        modifier.padding(top = offset).heightIn(min = lineHeight),
        contentAlignment = Alignment.CenterStart,
    ) {
        SelectableText(
            text = "${item.number}.",
            style = style.orderedMarker,
            maxLines = 1,
            overflow = TextOverflow.Ellipsis,
        )
    }
}

@Composable
private fun GraphicMarker(item: MarkdownListItem, scope: MarkdownScope, modifier: Modifier) {
    val style = scope.style
    val first = item.blocks.firstOrNull()
    val lineHeight = markerLineHeight(first, style)
    val offset = markerTopOffset(first, scope)
    val checked = item.checked
    if (checked != null) {
        Box(
            modifier.padding(top = offset).height(lineHeight),
            contentAlignment = Alignment.CenterStart,
        ) {
            Icon(
                imageVector = if (checked) MiuixSymbolIcons.Tasks else ZetaIcons.CheckboxBlank,
                contentDescription = null,
                modifier = Modifier.size(CheckboxSize),
                tint = if (checked) style.checked else style.secondaryColor,
            )
        }
        return
    }
    BulletMarker(
        shape = scope.listLevel % SHAPES,
        offset = offset,
        lineHeight = lineHeight,
        color = style.secondaryColor,
        metrics = style.metrics,
        modifier = modifier,
    )
}

@Composable
private fun BulletMarker(
    shape: Int,
    offset: Dp,
    lineHeight: Dp,
    color: Color,
    metrics: ListMetrics,
    modifier: Modifier,
) {
    Box(
        modifier.height(offset + lineHeight).drawBehind {
            val top = offset.toPx()
            val center = Offset(0f, top + (size.height - top) * BULLET_HEIGHT_FRACTION)
            drawBullet(shape, center, color, metrics)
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
