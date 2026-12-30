package com.dzshzx.zeta.ui.chat

import androidx.compose.foundation.Canvas
import androidx.compose.foundation.background
import androidx.compose.foundation.gestures.detectTransformGestures
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.rememberScrollState
import androidx.compose.runtime.Composable
import androidx.compose.runtime.SideEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableFloatStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clipToBounds
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.graphics.drawscope.drawIntoCanvas
import androidx.compose.ui.graphics.graphicsLayer
import androidx.compose.ui.graphics.nativeCanvas
import androidx.compose.ui.input.pointer.pointerInput
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.unit.sp
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.ui.components.SelectableText
import com.dzshzx.zeta.ui.components.TextSelectionContainer
import com.dzshzx.zeta.ui.components.ZetaSpacing
import com.dzshzx.zeta.ui.components.copyText
import com.dzshzx.zeta.ui.components.horizontalScrollOnOverflow
import com.dzshzx.zeta.ui.components.miuix.CopyIconButton
import com.dzshzx.zeta.ui.components.miuix.IconActionButton
import com.dzshzx.zeta.ui.components.miuix.IconButtonSize
import com.dzshzx.zeta.ui.components.miuix.MiuixPageScaffold
import com.dzshzx.zeta.ui.components.miuix.MiuixSymbolIcons
import com.dzshzx.zeta.ui.components.miuix.SmallNote
import com.dzshzx.zeta.ui.components.miuix.nestedBlock
import com.dzshzx.zeta.ui.components.mono
import com.dzshzx.zeta.ui.components.zetaHorizontalScrollbar
import com.dzshzx.zeta.ui.markdown.MarkdownMath
import com.dzshzx.zeta.ui.markdown.MathFonts
import com.dzshzx.zeta.ui.markdown.MathPainter
import kotlin.math.ceil
import top.yukonga.miuix.kmp.theme.MiuixTheme

private const val MATH_ZOOM_MIN = 0.6f
private const val MATH_ZOOM_MAX = 4.0f

/** 块级 LaTeX 公式全屏查看页：支持双指缩放和平移 RaTeX 原生画布、重置缩放与一键复制原始 LaTeX 源码。 */
@Composable
internal fun MathFullScreenPage(math: MarkdownMath, onBack: () -> Unit) {
    val context = LocalContext.current
    val colors = MiuixTheme.colorScheme
    val density = LocalDensity.current
    val layout = math.layout
    if (layout != null) SideEffect { MathFonts.ensureLoaded(context) }
    val canZoom = layout != null && !MathFonts.failed

    var scale by remember(math.source) { mutableFloatStateOf(1f) }
    var offset by remember(math.source) { mutableStateOf(Offset.Zero) }
    val zoomed = canZoom && (scale != 1f || offset != Offset.Zero)

    MiuixPageScaffold(
        title = Strings.markdownMathTitle(),
        subtitle = if (canZoom) "${(scale * 100).toInt()}%" else "",
        onBack = onBack,
        actions = {
            if (zoomed) {
                IconActionButton(
                    icon = MiuixSymbolIcons.Refresh,
                    contentDescription = Strings.markdownMathResetZoom(),
                    onClick = {
                        scale = 1f
                        offset = Offset.Zero
                    },
                )
            }
            CopyIconButton(
                text = math.source,
                size = IconButtonSize.Medium,
                tint = colors.onSurfaceVariantSummary,
                contentDescription = Strings.markdownCopyLatex(),
                clipLabel = "latex",
            )
            FilePreviewMenu {
                action(Strings.markdownCopyLatex(), MiuixSymbolIcons.Copy) {
                    copyText(context, "latex", math.source)
                }
            }
        },
    ) { scope ->
        Column(
            modifier =
                Modifier.fillMaxSize().background(colors.background).padding(scope.contentPadding),
        ) {
            Box(
                modifier =
                    Modifier.weight(1f).fillMaxWidth().clipToBounds().let { base ->
                        if (canZoom) {
                            base.pointerInput(math.source) {
                                detectTransformGestures { _, pan, zoom, _ ->
                                    val nextScale =
                                        (scale * zoom).coerceIn(MATH_ZOOM_MIN, MATH_ZOOM_MAX)
                                    scale = nextScale
                                    offset += pan
                                }
                            }
                        } else {
                            base
                        }
                    },
                contentAlignment = Alignment.Center,
            ) {
                if (canZoom && layout != null) {
                    val fontPx = with(density) { 24.sp.toPx() }
                    val ink = colors.onBackground
                    val painter = remember(layout, fontPx, ink) { MathPainter(layout, fontPx, ink) }
                    val heightPx = ceil(painter.ascent + painter.descent)
                    Canvas(
                        modifier =
                            Modifier.fillMaxSize().graphicsLayer {
                                scaleX = scale
                                scaleY = scale
                                translationX = offset.x
                                translationY = offset.y
                            },
                    ) {
                        if (!MathFonts.ready) return@Canvas
                        val left = (size.width - painter.width) / 2f
                        val top = (size.height - heightPx) / 2f
                        drawIntoCanvas { canvas ->
                            painter.draw(canvas.nativeCanvas, left, top + painter.ascent)
                        }
                    }
                } else {
                    TextSelectionContainer(Modifier.padding(ZetaSpacing.Xl)) {
                        SelectableText(
                            text = math.source,
                            style = MiuixTheme.textStyles.body2.mono(),
                            color = colors.onBackground,
                        )
                    }
                }
            }

            // 底部轻量 LaTeX 源码条，支持选中复制与统一横向滚动条
            val sourceScroll = rememberScrollState()
            Column(
                modifier =
                    Modifier.fillMaxWidth()
                        .padding(horizontal = ZetaSpacing.Lg, vertical = ZetaSpacing.Md)
                        .nestedBlock()
                        .padding(horizontal = ZetaSpacing.Md, vertical = ZetaSpacing.SmPlus),
                verticalArrangement = Arrangement.spacedBy(ZetaSpacing.Xs),
            ) {
                Row(
                    modifier = Modifier.fillMaxWidth(),
                    verticalAlignment = Alignment.CenterVertically,
                    horizontalArrangement = Arrangement.SpaceBetween,
                ) {
                    SmallNote("LaTeX")
                }
                TextSelectionContainer(Modifier.fillMaxWidth()) {
                    Box(
                        modifier =
                            Modifier.fillMaxWidth()
                                .zetaHorizontalScrollbar(sourceScroll)
                                .horizontalScrollOnOverflow(sourceScroll)
                                .padding(bottom = ZetaSpacing.XsPlus),
                    ) {
                        SelectableText(
                            text = math.source,
                            style = MiuixTheme.textStyles.footnote1.mono(),
                            color = colors.onSurfaceVariantSummary,
                            softWrap = false,
                        )
                    }
                }
            }
        }
    }
}
