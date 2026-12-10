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

// 全应用的表面只有三档，照 HyperOS 设置页的样子（浅色是极浅灰的底上放白卡，深色是纯黑的底上放深灰卡）：
//
// 底板：页面、侧栏、弹层的底，取 Miuix 的 surface。聊天页、设置页、协同看板都是底板。
// 分组卡：放内容的卡片，直接用 Miuix 的 Card（16dp 超椭圆、surfaceContainer 底、不描边）。放不进 Card 的
//   （要随内容改高度的折叠卡、整张可点的列表项）用 [cardSurface]，取值和 Card 一样。
//   卡片里还要再圈一块（等宽块、文件改动、代码块）时用 [nestedBlock]：小一档的超椭圆，半透明的中性底，不描边。
//   最多就这两层，内嵌块里不再圈块。
// 浮层：浮在别的东西上面的面板（悬浮窗的胶囊和结果卡、输入栏一带的面板），用 [floatSurface]：分组卡的底色加一圈细描边，
//   悬浮窗另加阴影。
//
// 弹层（Miuix 的玻璃底部面板和对话框）的底板是玻璃材质，里面的分组卡统一用 [GlassSectionCard]。
// 侧栏在深色下比聊天页亮一档（见 [paneBaseColor]），两边推开时分得清。

/** 底板的颜色：浅色极浅灰，深色纯黑。 */
@Composable @ReadOnlyComposable fun baseSurfaceColor(): Color = MiuixTheme.colorScheme.surface

/** 分组卡的颜色（和 Miuix Card 一样）：浅色纯白，深色深灰。 */
@Composable
@ReadOnlyComposable
fun cardSurfaceColor(): Color = MiuixTheme.colorScheme.surfaceContainer

internal val CardSurfaceShape: Shape = SquircleShape(CardDefaults.CornerRadius)

/** 按当前深浅色主题为 [shape] 绘制投影；[elevation] 不大于 0 时跳过。 */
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

/** 内嵌块的圆角：比分组卡小一档。 */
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

/** 浮层的底色：和分组卡同色。面板里要和底色接上的渐隐也用它。 */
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

/** 聊天底栏主浮层卡片（输入栏、查找栏、外部会话说明卡）的 32dp 连续曲率轮廓，与底部面板、对话框一致并与液态玻璃轮廓重合。 */
val ChatPanelShape: Shape = glassOutlineShape(ChatPanelGlassShape)

/** 聊天底栏输入浮岛与查找栏共享内边距：水平 14dp 与 32dp 外壳减 14dp 得到 18dp（36dp 底栏圆钮半径）同心，垂直 12dp 保持单行无截断。 */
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

/** 输入区浮在聊天列表上的液态玻璃面板外观（输入卡片、状态横条、查找卡片、外部会话卡共用）。 */
@Composable
fun Modifier.chatPanelSurface(
    glassShape: GlassShape = ChatPanelGlassShape,
    fallbackShape: Shape? = if (glassShape == ChatPanelGlassShape) ChatPanelShape else null,
): Modifier = glassFloatSurface(shape = glassShape, fallbackShape = fallbackShape)

/** 侧栏的底板：浅色和别的底板一样；深色下纯黑的侧栏和纯黑的聊天页推在一起分不开，提一档用分组卡的深灰。 侧栏里的分组卡（选中的会话行、入口卡）跟着用 [paneCardColor]。 */
@Composable
@ReadOnlyComposable
fun paneBaseColor(): Color {
    val colors = MiuixTheme.colorScheme
    return if (colors.isDark) colors.surfaceContainer else colors.surface
}

/**
 * 侧栏里分组卡的颜色：比 [paneBaseColor] 亮一档。深色下 Miuix 的 surfaceContainerHigh / surfaceContainerHighest 仅比
 * surfaceContainer 略亮，层次偏弱，改在 surfaceContainer 上叠一层 fill8 的正文色（不透明）以拉开可见层次。
 */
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
