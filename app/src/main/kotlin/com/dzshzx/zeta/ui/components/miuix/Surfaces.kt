package com.dzshzx.zeta.ui.components.miuix

import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.runtime.Composable
import androidx.compose.runtime.ReadOnlyComposable
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.draw.shadow
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.Shape
import androidx.compose.ui.graphics.compositeOver
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.dp
import com.dzshzx.zeta.ui.components.fill8
import com.dzshzx.zeta.ui.components.isDark
import top.yukonga.miuix.kmp.basic.CardDefaults
import top.yukonga.miuix.kmp.material.GlassShape
import top.yukonga.miuix.kmp.theme.MiuixTheme

@Composable @ReadOnlyComposable fun baseSurfaceColor(): Color = MiuixTheme.colorScheme.surface

@Composable
@ReadOnlyComposable
fun cardSurfaceColor(): Color = MiuixTheme.colorScheme.surfaceContainer

internal val CardSurfaceShape: Shape = SquircleShape(CardDefaults.CornerRadius)

@Composable
private fun Modifier.surfaceShadow(shape: Shape, elevation: Dp): Modifier {
    if (elevation <= 0.dp) return this
    val dark = MiuixTheme.colorScheme.isDark
    return shadow(
        elevation = elevation,
        shape = shape,
        ambientColor = Color.Black.copy(alpha = if (dark) 0.45f else 0.18f),
        spotColor = Color.Black.copy(alpha = if (dark) 0.55f else 0.22f),
    )
}

/**
 * 分组卡的表面，给用不了 Card 的地方：16dp 硬件圆角，裁切并铺上 [color]（默认 [cardSurfaceColor]），[elevation] 大于 0
 * 时先画投影。只在要标出状态时才换 [color]（比如协同看板定位到的那条留言）。
 */
@Composable
fun Modifier.cardSurface(
    color: Color = cardSurfaceColor(),
    elevation: Dp = 0.dp,
): Modifier =
    surfaceShadow(CardSurfaceShape, elevation).zetaSquircleSurface(color, CardDefaults.CornerRadius)

private val NestedBlockCorner = ZetaCorner.Nested

/** 内嵌块的合成实底色（以已知实色底板 [backdrop] 为底），供纯实色容器内的 [overflowFade] 跳过 `saveLayer`。 */
@Composable
@ReadOnlyComposable
fun nestedBlockCompositeColor(backdrop: Color): Color = nestedBlockColor().compositeOver(backdrop)

@Composable
@ReadOnlyComposable
private fun nestedBlockColor(): Color {
    val colors = MiuixTheme.colorScheme
    return colors.onBackground.copy(alpha = if (colors.isDark) 0.06f else 0.04f)
}

private val NestedBlockShape: Shape = SquircleShape(NestedBlockCorner)

private val PageBlockShape: Shape = SquircleShape(10.dp)

/** 卡片里再圈一块（等宽块、文件改动、Markdown 代码块）：12dp 硬件圆角（[NestedBlockCorner]）、[nestedBlockColor] 的底，不描边。 */
@Composable
fun Modifier.nestedBlock(): Modifier = clip(NestedBlockShape).background(nestedBlockColor())

/** 直接在页面底色上的一块：输出、对比用卡片色的实底（[outlined] 为假），命令这类输入用页面底色描一圈细边；10dp 紧凑圆角。 */
@Composable
fun Modifier.pageBlock(outlined: Boolean = false): Modifier =
    if (outlined) {
        clip(PageBlockShape)
            .background(baseSurfaceColor())
            .border(
                0.5.dp,
                MiuixTheme.colorScheme.outline.copy(alpha = 0.5f),
                PageBlockShape,
            )
    } else {
        clip(PageBlockShape).background(cardSurfaceColor())
    }

@Composable @ReadOnlyComposable fun floatSurfaceColor(): Color = cardSurfaceColor()

/**
 * 浮层的表面：裁成 [shape]，铺上 [floatSurfaceColor]，描一圈最淡的中性色细边。[elevation] 大于 0 时先画阴影（悬浮窗上的面板， 要和底下别的应用分开）。
 */
@Composable
fun Modifier.floatSurface(shape: Shape, elevation: Dp = 0.dp): Modifier {
    val colors = MiuixTheme.colorScheme
    return surfaceShadow(shape, elevation)
        .clip(shape)
        .background(floatSurfaceColor())
        .border(0.6.dp, colors.disabledOnSecondaryVariant, shape)
}

private val ChatPanelGlassShape = clearGlassShape(ZetaCorner.Sheet)

val ChatPanelShape: Shape = ChatPanelGlassShape

val ChatPanelContentPadding = PaddingValues(horizontal = 14.dp, vertical = 12.dp)

/**
 * 浮在正文或网页上的半透明玻璃面板表面（输入栏、查找栏、状态横条、保存浮条、确认栏共用）：轻量半透明填充 + 边缘高光描边 + 缓存柔和投影，位于玻璃面板内时退回 [floatSurface]。
 */
@Composable
fun Modifier.glassFloatSurface(
    shape: GlassShape = ChatPanelGlassShape,
    fallbackShape: Shape = shape,
): Modifier {
    if (LocalOnGlassPanel.current) return floatSurface(fallbackShape)
    return clearGlass(
        shape = shape,
        fill = ClearGlass.floatPanelFill(),
        stroke = ClearGlass.middleStroke(),
        shadow = ClearGlass.shadow(),
    )
}

@Composable
fun Modifier.chatPanelSurface(
    glassShape: GlassShape = ChatPanelGlassShape,
    fallbackShape: Shape = glassShape,
): Modifier = glassFloatSurface(shape = glassShape, fallbackShape = fallbackShape)

@Composable
@ReadOnlyComposable
fun paneBaseColor(): Color {
    val colors = MiuixTheme.colorScheme
    return if (colors.isDark) colors.surfaceContainer else colors.surface
}

@Composable
@ReadOnlyComposable
fun paneCardColor(): Color {
    val colors = MiuixTheme.colorScheme
    return if (colors.isDark) colors.fill8.compositeOver(colors.surfaceContainer)
    else colors.surfaceContainer
}
