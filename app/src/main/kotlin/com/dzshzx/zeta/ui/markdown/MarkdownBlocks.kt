package com.dzshzx.zeta.ui.markdown

import androidx.compose.foundation.background
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.text.selection.DisableSelection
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
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import com.dzshzx.zeta.core.FileImage
import com.dzshzx.zeta.core.FileLinkTarget
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.ui.components.ZetaFontWeight
import com.dzshzx.zeta.ui.components.miuix.CardRowPadding
import com.dzshzx.zeta.ui.components.miuix.LabelPill
import com.dzshzx.zeta.ui.components.miuix.MiuixSymbolIcons
import com.dzshzx.zeta.ui.components.miuix.SquircleShape
import com.dzshzx.zeta.ui.components.miuix.TextTag
import com.dzshzx.zeta.ui.components.miuix.ZetaCorner
import com.dzshzx.zeta.ui.components.miuix.ZetaIcons
import com.dzshzx.zeta.ui.components.miuix.cardSurface
import com.dzshzx.zeta.ui.components.miuix.nestedBlock
import com.dzshzx.zeta.ui.components.noticeSurface
import top.yukonga.miuix.kmp.basic.Icon
import top.yukonga.miuix.kmp.basic.Text
import top.yukonga.miuix.kmp.theme.MiuixTheme

internal enum class BlockGaps {
    Normal,
    Compact,
}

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
        is MarkdownCarousel -> CarouselBlockView(block, scope, modifier)
        is MarkdownImageBlock -> ImageBlockView(block, modifier)
        is MarkdownMediaBlock -> MediaBlockView(block, modifier)
        is MarkdownEmbedBlock -> EmbedBlockView(block, modifier)
    }
}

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
        this is MarkdownRule ||
        this is MarkdownCarousel ||
        this is MarkdownImageBlock ||
        this is MarkdownMediaBlock ||
        this is MarkdownEmbedBlock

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
        DisableSelection {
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

@Composable
private fun ImageBlockView(block: MarkdownImageBlock, modifier: Modifier) {
    val renderer = LocalMarkdownImageRenderer.current
    val versions = LocalArtifactImageVersions.current
    val ref = FileImage(block.path, versions[block.path].orEmpty())
    if (renderer != null) {
        renderer(ref, modifier)
        return
    }
    val openFile = LocalOpenFileLink.current
    val label = block.alt.ifBlank { block.path.substringAfterLast('/').substringAfterLast('\\') }
    LabelPill(
        text = label,
        icon = MiuixSymbolIcons.Image,
        onClick = openFile?.let { { it(FileLinkTarget(block.path)) } },
        modifier = modifier,
    )
}

@Composable
private fun MediaBlockView(block: MarkdownMediaBlock, modifier: Modifier) {
    val colors = MiuixTheme.colorScheme
    val styles = MiuixTheme.textStyles
    val openFile = LocalOpenFileLink.current
    val fileName =
        block.path.substringAfterLast('/').substringAfterLast('\\').ifBlank { block.path }
    val title = block.caption.ifBlank { fileName }
    val badge =
        if (block.isVideo) Strings.filePreviewVideoBadge() else Strings.filePreviewAudioBadge()
    val icon = if (block.isVideo) MiuixSymbolIcons.Video else MiuixSymbolIcons.Music1
    DisableSelection {
        Row(
            modifier =
                modifier
                    .fillMaxWidth()
                    .nestedBlock()
                    .clickable(enabled = openFile != null) {
                        openFile?.invoke(FileLinkTarget(block.path))
                    }
                    .padding(CardRowPadding),
            verticalAlignment = Alignment.CenterVertically,
            horizontalArrangement = Arrangement.spacedBy(10.dp),
        ) {
            Icon(
                imageVector = icon,
                contentDescription = badge,
                modifier = Modifier.size(20.dp),
                tint = colors.primary,
            )
            Column(modifier = Modifier.weight(1f)) {
                Text(
                    text = title,
                    style = styles.body2,
                    fontWeight = ZetaFontWeight.ItemTitle,
                    color = colors.onSurface,
                    maxLines = 1,
                    overflow = TextOverflow.MiddleEllipsis,
                )
                if (title != fileName) {
                    Text(
                        text = fileName,
                        style = styles.footnote1,
                        color = colors.onSurfaceVariantSummary,
                        maxLines = 1,
                        overflow = TextOverflow.MiddleEllipsis,
                    )
                }
            }
            TextTag(badge)
            Icon(
                imageVector = MiuixSymbolIcons.Play,
                contentDescription = Strings.filePreviewPlay(),
                modifier = Modifier.size(16.dp),
                tint = colors.onSurfaceVariantSummary,
            )
        }
    }
}

@Composable
private fun EmbedBlockView(block: MarkdownEmbedBlock, modifier: Modifier) {
    val colors = MiuixTheme.colorScheme
    val styles = MiuixTheme.textStyles
    val openEmbed = LocalOpenWebEmbed.current
    val openFile = LocalOpenFileLink.current
    val fileName =
        block.path.substringAfterLast('/').substringAfterLast('\\').ifBlank { block.path }
    val title = block.title.ifBlank { fileName }
    val onOpen: (() -> Unit)? =
        when {
            openEmbed != null -> ({ openEmbed(block.path, title, block.isFragment) })
            openFile != null -> ({ openFile(FileLinkTarget(block.path)) })
            else -> null
        }
    DisableSelection {
        Row(
            modifier =
                modifier
                    .fillMaxWidth()
                    .cardSurface()
                    .clickable(enabled = onOpen != null) { onOpen?.invoke() }
                    .padding(CardRowPadding),
            verticalAlignment = Alignment.CenterVertically,
            horizontalArrangement = Arrangement.spacedBy(10.dp),
        ) {
            Icon(
                imageVector = ZetaIcons.Globe,
                contentDescription = Strings.markdownInteractiveEmbed(),
                modifier = Modifier.size(20.dp),
                tint = colors.primary,
            )
            Column(modifier = Modifier.weight(1f)) {
                Text(
                    text = title,
                    style = styles.body2,
                    fontWeight = ZetaFontWeight.ItemTitle,
                    color = colors.onSurface,
                    maxLines = 1,
                    overflow = TextOverflow.MiddleEllipsis,
                )
                Text(
                    text = Strings.markdownInteractiveEmbedOpen(),
                    style = styles.footnote1,
                    color = colors.onSurfaceVariantSummary,
                    maxLines = 1,
                    overflow = TextOverflow.Ellipsis,
                )
            }
            TextTag(Strings.markdownInteractiveEmbed())
            Icon(
                imageVector = MiuixSymbolIcons.ChevronForward,
                contentDescription = null,
                modifier = Modifier.size(15.dp),
                tint = colors.onSurfaceVariantSummary,
            )
        }
    }
}
