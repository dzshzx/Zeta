package com.dzshzx.zeta.ui.markdown

import androidx.compose.foundation.background
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.runtime.Composable
import androidx.compose.runtime.key
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.draw.drawBehind
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.graphics.StrokeCap
import androidx.compose.ui.graphics.graphicsLayer
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.semantics.heading
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.ui.components.miuix.MiuixSymbolIcons
import com.dzshzx.zeta.ui.components.miuix.SquircleShape
import com.dzshzx.zeta.ui.components.miuix.ZetaCorner
import com.dzshzx.zeta.ui.components.miuix.ZetaIcons
import com.dzshzx.zeta.ui.components.noticeSurface
import top.yukonga.miuix.kmp.basic.Icon
import top.yukonga.miuix.kmp.basic.Text

/** 块序列的排法：顶层、引用、提示块、松散列表项里用块间距；紧凑列表项里用紧凑间距。 */
internal enum class BlockGaps {
    Normal,
    Compact,
}

/** 一列块，相邻两块之间放第 2 节的竖直留白（源码里的空行不占高度）。流式回答的顶层块各自一个绘制图层， 只有末尾在长字的块每帧重画。 */
@Composable
internal fun MarkdownBlocks(
    blocks: List<MarkdownBlock>,
    scope: MarkdownScope,
    modifier: Modifier = Modifier,
    gaps: BlockGaps = BlockGaps.Normal,
    layered: Boolean = false,
) {
    Column(modifier) {
        var previous: MarkdownBlock? = null
        for (block in blocks) {
            key(block.start) {
                previous?.let { GapSpacer(blockGap(it, block, scope.style, gaps)) }
                MarkdownBlockView(
                    block,
                    scope,
                    if (layered) Modifier.graphicsLayer() else Modifier,
                )
            }
            previous = block
        }
    }
}

@Composable
internal fun GapSpacer(gapSp: Float) {
    if (gapSp <= 0f) return
    val height = with(LocalDensity.current) { gapSp.sp.toDp() }
    Spacer(Modifier.height(height))
}

@Composable
internal fun MarkdownBlockView(
    block: MarkdownBlock,
    scope: MarkdownScope,
    modifier: Modifier = Modifier,
) {
    val style = scope.style
    when (block) {
        is MarkdownParagraph -> MarkdownTextView(block, style.body, scope, modifier)
        is MarkdownHeading ->
            MarkdownTextView(
                block,
                style.heading(block.level),
                scope,
                modifier.semantics { heading() },
            )
        is MarkdownCodeBlock -> CodeBlockView(block, scope, modifier)
        is MarkdownTableCell -> MarkdownTextView(block, style.table, scope, modifier)
        is MarkdownQuote -> QuoteView(block, scope, modifier)
        is MarkdownAlert -> AlertView(block, scope, modifier)
        is MarkdownList -> ListView(block, scope, modifier)
        is MarkdownTable -> TableView(block, scope, modifier)
        is MarkdownMath -> BlockMathView(block, scope, modifier)
        is MarkdownRule -> RuleView(style, modifier)
    }
}

/** 第 2 节：前一块到当前块之间的留白（sp）。 */
internal fun blockGap(
    previous: MarkdownBlock,
    current: MarkdownBlock,
    style: MarkdownStyle,
    gaps: BlockGaps,
): Float {
    if (gaps == BlockGaps.Compact) {
        val boxed = previous.isBoxed() || current.isBoxed()
        val metrics = style.metrics
        return if (boxed) metrics.compactBoxGap else metrics.compactTextGap
    }
    return normalGap(previous, current) * style.gapScale
}

private fun MarkdownBlock.isBoxed(): Boolean =
    this is MarkdownQuote ||
        this is MarkdownCodeBlock ||
        this is MarkdownMath ||
        this is MarkdownAlert ||
        this is MarkdownTable ||
        this is MarkdownRule

private fun normalGap(previous: MarkdownBlock, current: MarkdownBlock): Float {
    if (previous is MarkdownRule || current is MarkdownRule) return 16f
    if (current is MarkdownHeading) {
        return when {
            previous is MarkdownHeading -> 8f
            current.level == 1 -> 22f
            current.level == 2 -> 20f
            else -> 16f
        }
    }
    if (previous is MarkdownHeading) return if (current is MarkdownMath) 10f else 6f
    return when {
        previous is MarkdownMath && current is MarkdownMath -> 12f
        previous is MarkdownMath || current is MarkdownMath -> 14f
        previous is MarkdownParagraph && current is MarkdownList -> 8f
        previous is MarkdownParagraph && current is MarkdownParagraph -> 11f
        else -> 13f
    }
}

private val QuoteShape =
    SquircleShape(
        topStart = ZetaCorner.Micro,
        bottomStart = ZetaCorner.Micro,
        topEnd = ZetaCorner.Nested,
        bottomEnd = ZetaCorner.Nested,
    )

@Composable
private fun QuoteView(block: MarkdownQuote, scope: MarkdownScope, modifier: Modifier) {
    val style = scope.style
    val inner = scope.inQuote()
    if (scope.quoteDepth == 0) {
        val bar = style.quoteBar
        MarkdownBlocks(
            block.blocks,
            inner,
            modifier
                .fillMaxWidth()
                .clip(QuoteShape)
                .background(style.container)
                .drawBehind { drawRect(bar, size = size.copy(width = 2.5.dp.toPx())) }
                .padding(start = 13.dp, end = 12.dp, top = 8.dp, bottom = 8.dp),
        )
    } else {
        val bar = style.quoteBar
        MarkdownBlocks(
            block.blocks,
            inner,
            modifier
                .fillMaxWidth()
                .drawBehind {
                    val stroke = 2.dp.toPx()
                    val half = stroke / 2f
                    if (size.height > stroke) {
                        drawLine(
                            bar,
                            Offset(half, half),
                            Offset(half, size.height - half),
                            strokeWidth = stroke,
                            cap = StrokeCap.Round,
                        )
                    }
                }
                .padding(start = 12.dp),
        )
    }
}

@Composable
private fun AlertView(block: MarkdownAlert, scope: MarkdownScope, modifier: Modifier) {
    val style = scope.style
    val colors = style.alerts.getValue(block.kind)
    Column(
        modifier
            .fillMaxWidth()
            .noticeSurface(colors.accent, ZetaCorner.Nested)
            .padding(horizontal = 14.dp, vertical = 11.dp),
    ) {
        Row(verticalAlignment = Alignment.CenterVertically) {
            Icon(
                imageVector = alertIcon(block.kind),
                contentDescription = null,
                modifier = Modifier.size(15.dp),
                tint = colors.accent,
            )
            Spacer(Modifier.width(6.dp))
            Text(text = alertTitle(block.kind), style = style.alertTitle, color = colors.title)
        }
        if (block.blocks.isNotEmpty()) {
            Spacer(Modifier.height(6.dp))
            MarkdownBlocks(block.blocks, scope)
        }
    }
}

private fun alertIcon(kind: MarkdownAlertKind) =
    when (kind) {
        MarkdownAlertKind.Note -> MiuixSymbolIcons.Info
        MarkdownAlertKind.Tip -> ZetaIcons.Lightbulb
        MarkdownAlertKind.Important -> MiuixSymbolIcons.Community
        MarkdownAlertKind.Warning -> ZetaIcons.Warning
        MarkdownAlertKind.Caution -> MiuixSymbolIcons.Error2
    }

private fun alertTitle(kind: MarkdownAlertKind): String =
    when (kind) {
        MarkdownAlertKind.Note -> Strings.markdownAlertNote()
        MarkdownAlertKind.Tip -> Strings.markdownAlertTip()
        MarkdownAlertKind.Important -> Strings.markdownAlertImportant()
        MarkdownAlertKind.Warning -> Strings.markdownAlertWarning()
        MarkdownAlertKind.Caution -> Strings.markdownAlertCaution()
    }

@Composable
private fun RuleView(style: MarkdownStyle, modifier: Modifier) {
    Box(
        modifier.fillMaxWidth().padding(vertical = 2.dp).height(0.5.dp).background(style.divider),
    )
}
