package com.dzshzx.zeta.ui.components.miuix

import androidx.compose.foundation.background
import androidx.compose.foundation.gestures.detectTapGestures
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.RowScope
import androidx.compose.foundation.layout.WindowInsets
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.navigationBars
import androidx.compose.foundation.layout.padding
import androidx.compose.runtime.Composable
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.runtime.remember
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.drawBehind
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.geometry.Size
import androidx.compose.ui.graphics.Brush
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.input.pointer.pointerInput
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.dp
import top.yukonga.miuix.kmp.theme.MiuixTheme

/** 顶/底浮起边栏内容容器：标记 [LocalInFloatingBar]，让栏内按钮与胶囊默认采用 B2 纯实色浮起样式。 */
@Composable
fun FloatingBarHost(content: @Composable () -> Unit) {
    CompositionLocalProvider(LocalInFloatingBar provides true, content = content)
}

@Composable
fun Modifier.topBarScrim(
    surface: Color = MiuixTheme.colorScheme.surface,
    midAlpha: Float = EdgeScrimMidAlpha,
    edgeAlpha: Float = 1f,
): Modifier = edgeScrim(surface, midAlpha, edgeAlpha, fromTop = true)

@Composable
fun Modifier.bottomBarSurface(
    surface: Color = MiuixTheme.colorScheme.surface,
    midAlpha: Float = EdgeScrimMidAlpha,
    edgeAlpha: Float = 1f,
): Modifier = edgeScrim(surface, midAlpha, edgeAlpha, fromTop = false)

@Composable
private fun Modifier.edgeScrim(
    surface: Color,
    midAlpha: Float,
    edgeAlpha: Float,
    fromTop: Boolean,
): Modifier {
    val brush =
        remember(surface, midAlpha, edgeAlpha, fromTop) {
            val colors =
                listOf(
                    surface.copy(alpha = edgeAlpha),
                    surface.copy(alpha = midAlpha),
                    Color.Transparent,
                )
            Brush.verticalGradient(if (fromTop) colors else colors.asReversed())
        }
    return background(brush)
}

internal data class BottomFadeGeometry(val gradientTop: Float, val gradientBottom: Float)

internal fun computeBottomFadeGeometry(
    totalHeight: Float,
    bottomInset: Float,
    navBottom: Float,
    fadeSpan: Float,
): BottomFadeGeometry {
    if (totalHeight <= 0f) return BottomFadeGeometry(0f, 0f)
    val anchorBottom = totalHeight - bottomInset.coerceIn(0f, totalHeight)
    if (anchorBottom <= 0f) return BottomFadeGeometry(0f, 0f)
    val top = if (fadeSpan >= 0f) (anchorBottom - fadeSpan).coerceAtLeast(0f) else 0f
    val bottom = (anchorBottom + navBottom.coerceAtLeast(0f)).coerceAtMost(totalHeight)
    return BottomFadeGeometry(top, bottom)
}

private class BottomFadeBrushCache {
    var top: Float = Float.NaN
    var bottom: Float = Float.NaN
    var surface: Color = Color.Unspecified
    var midStop: Float = Float.NaN
    var midAlpha: Float = Float.NaN
    var edgeAlpha: Float = Float.NaN
    var brush: Brush? = null

    fun resolve(
        top: Float,
        bottom: Float,
        surface: Color,
        midStop: Float,
        midAlpha: Float,
        edgeAlpha: Float,
    ): Brush {
        val cached = brush
        if (
            cached != null &&
                this.top == top &&
                this.bottom == bottom &&
                this.surface == surface &&
                this.midStop == midStop &&
                this.midAlpha == midAlpha &&
                this.edgeAlpha == edgeAlpha
        ) {
            return cached
        }
        return Brush.verticalGradient(
                0f to Color.Transparent,
                midStop to surface.copy(alpha = midAlpha),
                1f to surface.copy(alpha = edgeAlpha),
                startY = top,
                endY = bottom,
            )
            .also {
                this.top = top
                this.bottom = bottom
                this.surface = surface
                this.midStop = midStop
                this.midAlpha = midAlpha
                this.edgeAlpha = edgeAlpha
                this.brush = it
            }
    }
}

/** 跟随底部安全区/软键盘平滑升降的底边渐隐，软键盘背后区域铺实底色。 */
@Composable
fun Modifier.floatingBottomEdgeFade(
    bottomInsets: WindowInsets,
    surface: Color = MiuixTheme.colorScheme.surface,
    fadeSpan: Dp = Dp.Unspecified,
    midStop: Float = 0.5f,
    midAlpha: Float = EdgeScrimMidAlpha,
    edgeAlpha: Float = 1f,
): Modifier {
    val navBars = WindowInsets.navigationBars
    val cache = remember { BottomFadeBrushCache() }
    val solidColor = surface.copy(alpha = edgeAlpha)
    return drawBehind {
        val geom =
            computeBottomFadeGeometry(
                size.height,
                bottomInsets.getBottom(this).toFloat(),
                navBars.getBottom(this).toFloat(),
                if (fadeSpan == Dp.Unspecified) -1f else fadeSpan.toPx(),
            )
        if (geom.gradientBottom > geom.gradientTop) {
            val brush =
                cache.resolve(
                    top = geom.gradientTop,
                    bottom = geom.gradientBottom,
                    surface = surface,
                    midStop = midStop,
                    midAlpha = midAlpha,
                    edgeAlpha = edgeAlpha,
                )
            drawRect(
                brush,
                Offset(0f, geom.gradientTop),
                Size(size.width, geom.gradientBottom - geom.gradientTop),
            )
        }
        val solidHeight = size.height - geom.gradientBottom
        if (solidHeight > 0f)
            drawRect(solidColor, Offset(0f, geom.gradientBottom), Size(size.width, solidHeight))
    }
}

private const val EdgeScrimMidAlpha = 0.85f
val BottomBarBandHeight: Dp = PageTopBarRowHeight + 12.dp
val BottomBarVerticalPadding: Dp = 8.dp
val FloatingPillHeight: Dp = 44.dp
val FloatingPillActionGap: Dp = 4.dp
val FloatingPillEndInset: Dp = (FloatingPillHeight - IconButtonSize.Large.box) / 2

@Composable
fun Modifier.solidActionPillSurface(): Modifier =
    height(FloatingPillHeight).solidCapsule().pointerInput(Unit) { detectTapGestures {} }

/** 纯实色操作胶囊容器：B2 纯实色底 + 0.5dp 细描边。 */
@Composable
fun ActionPillGroup(
    modifier: Modifier = Modifier,
    outSidePadding: PaddingValues = PaddingValues(0.dp),
    content: @Composable RowScope.() -> Unit,
) {
    Row(
        modifier =
            modifier
                .padding(outSidePadding)
                .solidActionPillSurface()
                .padding(horizontal = FloatingPillEndInset),
        horizontalArrangement = Arrangement.spacedBy(FloatingPillActionGap),
        verticalAlignment = Alignment.CenterVertically,
        content = content,
    )
}
