package com.dzshzx.zeta.ui.components.miuix

import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.runtime.Composable
import androidx.compose.runtime.ReadOnlyComposable
import androidx.compose.runtime.remember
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
 * 分组卡的表面，给用不了 Card 的地方：16dp 超椭圆，裁切并铺上 [color]（默认 [cardSurfaceColor]），[elevation] 大于 0
 * 时先画投影。只在要标出状态时才换 [color]（比如协同看板定位到的那条留言）。 用 squircleSurface 而不是 squircleClip 加
 * squircleBackground：后者铺半透明颜色时画不对。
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

/**
 * 卡片里再圈一块（等宽块、文件改动、Markdown 代码块）：12dp 超椭圆（[NestedBlockCorner]）、[nestedBlockColor] 的底，不描边。 用常规路径裁切 +
 * 背景填色，避免在半透明 `GlassCard` 内嵌套第二层离屏 `SquircleShaderMaskNode` 导致整块画空。
 */
@Composable
fun Modifier.nestedBlock(): Modifier = clip(NestedBlockShape).background(nestedBlockColor())

/** 仅按内嵌块形状绘制背景、不施加路径裁切；供内部已按同曲率处理顶角且正文留白避开底角的容器（如代码块）避免每帧软件路径蒙版上传。 */
@Composable
fun Modifier.nestedBlockBackground(): Modifier = background(nestedBlockColor(), NestedBlockShape)

@Composable @ReadOnlyComposable fun floatSurfaceColor(): Color = cardSurfaceColor()

/**
 * 浮层的表面：裁成 [shape]，铺上 [floatSurfaceColor]，描一圈最淡的中性色细边。[elevation] 大于 0 时先画阴影（悬浮窗上的面板， 要和底下别的应用分开）。
 */
@Composable
fun Modifier.floatSurface(shape: Shape, elevation: Dp = 0.dp): Modifier {
    val colors = MiuixTheme.colorScheme
    return surfaceShadow(shape, elevation)
        .clip(shape)
        .background(floatSurfaceColor(), shape)
        .border(0.6.dp, colors.disabledOnSecondaryVariant, shape)
}

private val ChatPanelGlassShape = clearGlassShape(ZetaCorner.Sheet)

val ChatPanelShape: Shape = glassOutlineShape(ChatPanelGlassShape)

val ChatPanelContentPadding = PaddingValues(horizontal = 14.dp, vertical = 12.dp)

/**
 * 浮在正文或网页上的柔光玻璃面板表面（输入栏、查找栏、状态横条、保存浮条、确认栏共用）：走 `shading = false` 降采样模糊与官方柔光叠色，无背景图或位于玻璃面板内时退回
 * [floatSurface]。仅用于 [pageBlurSource] 录制范围之外的浮层，放在录制范围内会自采样。
 */
@Composable
fun Modifier.glassFloatSurface(
    shape: GlassShape = ChatPanelGlassShape,
    fallbackShape: Shape? = null,
): Modifier {
    val resolvedOutline = fallbackShape ?: remember(shape) { glassOutlineShape(shape) }
    return clearGlass(
        backdrop = currentGlassBackdrop(),
        shape = shape,
        edgeShape = resolvedOutline,
        material = ClearGlass.floatPanelMaterial(),
        stroke = ClearGlass.middleStroke(),
        shadow = ClearGlass.shadow(),
        fallback = { Modifier.floatSurface(resolvedOutline) },
    )
}

@Composable
fun Modifier.chatPanelSurface(
    glassShape: GlassShape = ChatPanelGlassShape,
    fallbackShape: Shape? = if (glassShape == ChatPanelGlassShape) ChatPanelShape else null,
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

/** 侧栏里输入框的颜色：浅色和别处的输入框一样取 surfaceContainerHigh；深色下它与 [paneBaseColor] 层次过近，改取 [paneCardColor]。 */
@Composable
@ReadOnlyComposable
fun paneFieldColor(): Color {
    val colors = MiuixTheme.colorScheme
    return if (colors.isDark) paneCardColor() else colors.surfaceContainerHigh
}
