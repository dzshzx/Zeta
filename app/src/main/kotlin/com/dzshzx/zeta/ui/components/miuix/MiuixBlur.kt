package com.dzshzx.zeta.ui.components.miuix

import androidx.compose.foundation.background
import androidx.compose.foundation.gestures.detectTapGestures
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.RowScope
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.padding
import androidx.compose.runtime.Composable
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.runtime.remember
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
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
fun Modifier.topBarFallbackScrim(
    surface: Color = MiuixTheme.colorScheme.surface,
    midAlpha: Float = EdgeFallbackMidAlpha,
    edgeAlpha: Float = 1f,
): Modifier = edgeFallbackScrim(surface, midAlpha, edgeAlpha, fromTop = true)

@Composable
private fun Modifier.edgeFallbackScrim(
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
    midAlpha: Float = EdgeFallbackMidAlpha,
    edgeAlpha: Float = 1f,
): Modifier = edgeFallbackScrim(surface, midAlpha, edgeAlpha, fromTop = false)

private const val EdgeFallbackMidAlpha = 0.85f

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
