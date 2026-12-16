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
import top.yukonga.miuix.kmp.glass.GlassTopAppBarDefaults
import top.yukonga.miuix.kmp.theme.MiuixTheme

/** 顶/底玻璃边栏内容容器：标记 [LocalInGlassTopBar]，让栏内按钮与胶囊按边栏半透明玻璃样式呈现。 */
@Composable
fun EdgeBarHost(content: @Composable () -> Unit) {
    CompositionLocalProvider(LocalInGlassTopBar provides true, content = content)
}

@Composable
fun Modifier.topBarScrim(
    surface: Color = MiuixTheme.colorScheme.surface,
    midAlpha: Float = EdgeScrimMidAlpha,
    edgeAlpha: Float = 1f,
): Modifier = edgeScrim(surface, midAlpha, edgeAlpha, fromTop = true)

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
                if (fromTop) {
                    listOf(
                        surface.copy(alpha = edgeAlpha),
                        surface.copy(alpha = midAlpha),
                        Color.Transparent,
                    )
                } else {
                    listOf(
                        Color.Transparent,
                        surface.copy(alpha = midAlpha),
                        surface.copy(alpha = edgeAlpha),
                    )
                }
            Brush.verticalGradient(colors)
        }
    return background(brush)
}

@Composable
fun Modifier.bottomBarSurface(
    surface: Color = MiuixTheme.colorScheme.surface,
    midAlpha: Float = EdgeScrimMidAlpha,
    edgeAlpha: Float = 1f,
): Modifier = edgeScrim(surface, midAlpha, edgeAlpha, fromTop = false)

internal data class BottomFadeGeometry(
    val gradientTop: Float,
    val gradientBottom: Float,
)

internal fun computeBottomFadeGeometry(
    totalHeight: Float,
    bottomInset: Float,
    navBottom: Float,
    fadeSpan: Float,
): BottomFadeGeometry {
    if (totalHeight <= 0f) return BottomFadeGeometry(0f, 0f)
    val inset = bottomInset.coerceIn(0f, totalHeight)
    val anchorBottom = totalHeight - inset
    if (anchorBottom <= 0f) return BottomFadeGeometry(0f, 0f)
    val gradientTop = if (fadeSpan >= 0f) (anchorBottom - fadeSpan).coerceAtLeast(0f) else 0f
    val gradientBottom = (anchorBottom + navBottom.coerceAtLeast(0f)).coerceAtMost(totalHeight)
    return BottomFadeGeometry(
        gradientTop = gradientTop,
        gradientBottom = gradientBottom,
    )
}

private class BottomFadeBrushCache {
    private var top = Float.NaN
    private var bottom = Float.NaN
    private var surface = Color.Unspecified
    private var midStop = Float.NaN
    private var midAlpha = Float.NaN
    private var edgeAlpha = Float.NaN
    private var brush: Brush? = null

    fun resolve(
        gradientTop: Float,
        gradientBottom: Float,
        surface: Color,
        midStop: Float,
        midAlpha: Float,
        edgeAlpha: Float,
    ): Brush? {
        if (gradientBottom <= gradientTop) return null
        if (
            brush == null ||
                top != gradientTop ||
                bottom != gradientBottom ||
                this.surface != surface ||
                this.midStop != midStop ||
                this.midAlpha != midAlpha ||
                this.edgeAlpha != edgeAlpha
        ) {
            top = gradientTop
            bottom = gradientBottom
            this.surface = surface
            this.midStop = midStop
            this.midAlpha = midAlpha
            this.edgeAlpha = edgeAlpha
            brush =
                Brush.verticalGradient(
                    0f to Color.Transparent,
                    midStop to surface.copy(alpha = midAlpha),
                    1f to surface.copy(alpha = edgeAlpha),
                    startY = gradientTop,
                    endY = gradientBottom,
                )
        }
        return brush
    }
}

/**
 * 跟随底部安全区/软键盘平滑升降的底边渐隐：渐变始终锚定在浮岛或底栏底缘（`size.height - bottomInset`）附近，
 * 软键盘背后的区域铺实底色，避免键盘升降时渐变被拉长或归零瞬间单帧跳变。
 *
 * 注意：依赖未消费的底部 [bottomInsets] 计算浮岛底缘，仅用于未在上层消费底部安全区/软键盘的容器。 [fadeSpan] 为 [Dp.Unspecified]
 * 时渐变从容器顶部（`0f`）铺到底缘；否则从底缘向上延伸固定高度。
 */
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
                totalHeight = size.height,
                bottomInset = bottomInsets.getBottom(this).toFloat(),
                navBottom = navBars.getBottom(this).toFloat(),
                fadeSpan = if (fadeSpan == Dp.Unspecified) -1f else fadeSpan.toPx(),
            )
        val fadeHeight = geom.gradientBottom - geom.gradientTop
        val brush =
            cache.resolve(
                gradientTop = geom.gradientTop,
                gradientBottom = geom.gradientBottom,
                surface = surface,
                midStop = midStop,
                midAlpha = midAlpha,
                edgeAlpha = edgeAlpha,
            )
        if (brush != null) {
            drawRect(
                brush = brush,
                topLeft = Offset(0f, geom.gradientTop),
                size = Size(size.width, fadeHeight),
            )
        }
        val solidHeight = size.height - geom.gradientBottom
        if (solidHeight > 0f) {
            drawRect(
                color = solidColor,
                topLeft = Offset(0f, geom.gradientBottom),
                size = Size(size.width, solidHeight),
            )
        }
    }
}

private const val EdgeScrimMidAlpha = 0.85f

val BottomBarBandHeight: Dp = PageTopBarRowHeight + 12.dp

val BottomBarVerticalPadding: Dp = 8.dp

val GlassPillGroupHeight: Dp = GlassTopAppBarDefaults.ButtonSize

val GlassPillActionGap: Dp = 4.dp

val GlassPillEndInset: Dp = (GlassPillGroupHeight - IconButtonSize.Large.box) / 2

@Composable
fun Modifier.glassActionPillSurface(): Modifier =
    this.height(GlassPillGroupHeight).clearGlassCapsule().pointerInput(Unit) {
        detectTapGestures {}
    }

/** 玻璃操作胶囊容器：把一组操作按钮装进与 [ClearGlassButton] 同材质、同高光边、同高度的半透明玻璃胶囊里。 */
@Composable
fun GlassActionPillGroup(
    modifier: Modifier = Modifier,
    outSidePadding: PaddingValues = PaddingValues(0.dp),
    content: @Composable RowScope.() -> Unit,
) {
    Row(
        modifier =
            modifier
                .padding(outSidePadding)
                .glassActionPillSurface()
                .padding(horizontal = GlassPillEndInset),
        horizontalArrangement = Arrangement.spacedBy(GlassPillActionGap),
        verticalAlignment = Alignment.CenterVertically,
        content = content,
    )
}
