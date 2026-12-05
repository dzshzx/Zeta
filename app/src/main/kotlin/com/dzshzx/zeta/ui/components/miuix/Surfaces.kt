package com.dzshzx.zeta.ui.components.miuix

import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.runtime.Composable
import androidx.compose.runtime.ReadOnlyComposable
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.draw.dropShadow
import androidx.compose.ui.draw.shadow
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.Shape
import androidx.compose.ui.graphics.compositeOver
import androidx.compose.ui.graphics.shadow.Shadow
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.dp
import com.dzshzx.zeta.ui.components.fill8
import com.dzshzx.zeta.ui.components.isDark
import top.yukonga.miuix.kmp.basic.CardDefaults
import top.yukonga.miuix.kmp.blur.Backdrop
import top.yukonga.miuix.kmp.glass.GlassFloatingToolbarDefaults
import top.yukonga.miuix.kmp.glass.glassPanel
import top.yukonga.miuix.kmp.material.GlassShape
import top.yukonga.miuix.kmp.material.isRuntimeShaderSupported
import top.yukonga.miuix.kmp.squircle.squircleSurface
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
// 弹层（Miuix 的玻璃底部面板和对话框）的底板是 Miuix 自己画的玻璃，里面的分组卡用 Miuix 的 GlassCard。
// 侧栏在深色下比聊天页亮一档（见 [paneBaseColor]），两边推开时分得清。

/** 底板的颜色：浅色极浅灰，深色纯黑。 */
@Composable @ReadOnlyComposable fun baseSurfaceColor(): Color = MiuixTheme.colorScheme.surface

/** 分组卡的颜色（和 Miuix Card 一样）：浅色纯白，深色深灰。 */
@Composable
@ReadOnlyComposable
fun cardSurfaceColor(): Color = MiuixTheme.colorScheme.surfaceContainer

/**
 * 分组卡的表面，给用不了 Card 的地方：16dp 超椭圆，裁切并铺上 [color]（默认 [cardSurfaceColor]）。只在要标出状态时才换
 * [color]（比如协同看板定位到的那条留言）。 用 squircleSurface 而不是 squircleClip 加 squircleBackground：后者铺半透明颜色时画不对。
 */
@Composable
fun Modifier.cardSurface(color: Color = cardSurfaceColor()): Modifier =
    squircleSurface(color, CardDefaults.CornerRadius)

/** 内嵌块的圆角：比分组卡小一档。 */
private val NestedBlockCorner = ZetaCorner.M

/** 内嵌块的底色：正文色的淡底，放在分组卡上和直接放在底板上都看得出。 */
@Composable
@ReadOnlyComposable
private fun nestedBlockColor(): Color {
    val colors = MiuixTheme.colorScheme
    return colors.onBackground.copy(alpha = if (colors.isDark) 0.06f else 0.04f)
}

/** 卡片里再圈一块（等宽块、文件改动、Markdown 代码块）：12dp 超椭圆（[NestedBlockCorner]）、[nestedBlockColor] 的底，不描边。 */
@Composable
fun Modifier.nestedBlock(): Modifier = squircleSurface(nestedBlockColor(), NestedBlockCorner)

/** 浮层的底色：和分组卡同色。面板里要和底色接上的渐隐也用它。 */
@Composable @ReadOnlyComposable fun floatSurfaceColor(): Color = cardSurfaceColor()

/**
 * 浮层的表面：裁成 [shape]，铺上 [floatSurfaceColor]，描一圈最淡的中性色细边。[elevation] 大于 0 时先画阴影（悬浮窗上的面板， 要和底下别的应用分开）。
 */
@Composable
fun Modifier.floatSurface(shape: Shape, elevation: Dp = 0.dp): Modifier {
    val colors = MiuixTheme.colorScheme
    val dark = colors.isDark
    val shadowed =
        if (elevation > 0.dp)
            shadow(
                elevation = elevation,
                shape = shape,
                ambientColor = Color.Black.copy(alpha = if (dark) 0.45f else 0.18f),
                spotColor = Color.Black.copy(alpha = if (dark) 0.55f else 0.22f),
            )
        else this
    return shadowed
        .clip(shape)
        .background(floatSurfaceColor(), shape)
        .border(0.6.dp, colors.disabledOnSecondaryVariant, shape)
}

/**
 * 玻璃浮层的表面：有页面毛玻璃背景且系统支持运行时着色器时用 Miuix 玻璃材质与光边，否则自动退回 [floatSurface]。 仅用于 [pageBlurSource]
 * 录制范围之外的浮层，放在录制范围内会自采样。
 */
@Composable
fun Modifier.glassFloatSurface(
    cornerRadius: Dp = ZetaCorner.XXL,
    shape: GlassShape = GlassShape(cornerRadius),
    backdrop: Backdrop? = LocalPageBackdrop.current,
): Modifier {
    val active = backdrop != null && isRuntimeShaderSupported()
    return glassPanel(
        backdrop = backdrop,
        shape = shape,
        material = if (active) GlassFloatingToolbarDefaults.material() else null,
        stroke = if (active) GlassFloatingToolbarDefaults.stroke() else null,
        fallback = if (active) null else Modifier.floatSurface(shape),
    )
}

/** 聊天底栏主浮层卡片（输入栏、查找栏、外部会话说明卡）的形状。 */
val ChatPanelShape: Shape = SquircleShape(ZetaCorner.XXL)

/**
 * 输入区浮在聊天列表上的悬浮面板外观（输入卡片、状态横条、查找卡片、外部会话卡共用）。 默认用轻阴影加 [floatSurface]；已移出 [pageBlurSource] 录制范围的面板可传
 * [glass] = true 启用 [glassFloatSurface]。
 */
@Composable
fun Modifier.chatPanelSurface(shape: Shape = ChatPanelShape, glass: Boolean = false): Modifier {
    if (glass) {
        val glassShape = shape as? GlassShape ?: GlassShape(ZetaCorner.XXL)
        return glassFloatSurface(shape = glassShape)
    }
    val dark = MiuixTheme.colorScheme.isDark
    return dropShadow(
            shape = shape,
            shadow =
                Shadow(
                    radius = 16.dp,
                    color = Color.Black,
                    alpha = if (dark) 0.22f else 0.045f,
                ),
        )
        .floatSurface(shape)
}

/** 侧栏的底板：浅色和别的底板一样；深色下纯黑的侧栏和纯黑的聊天页推在一起分不开，提一档用分组卡的深灰。 侧栏里的分组卡（选中的会话行、入口卡）跟着用 [paneCardColor]。 */
@Composable
@ReadOnlyComposable
fun paneBaseColor(): Color {
    val colors = MiuixTheme.colorScheme
    return if (colors.isDark) colors.surfaceContainer else colors.surface
}

/**
 * 侧栏里分组卡的颜色：比 [paneBaseColor] 亮一档。深色下 Miuix 没有比 surfaceContainer 更亮的实色（surfaceContainerHigh 同色），
 * 在它上面叠一层 fill8 的正文色，不透明。
 */
@Composable
@ReadOnlyComposable
fun paneCardColor(): Color {
    val colors = MiuixTheme.colorScheme
    return if (colors.isDark) colors.fill8.compositeOver(colors.surfaceContainer)
    else colors.surfaceContainer
}

/** 侧栏里输入框的颜色：浅色和别处的输入框一样取 surfaceContainerHigh；深色下它和提了一档的 [paneBaseColor] 同色，改取 [paneCardColor]。 */
@Composable
@ReadOnlyComposable
fun paneFieldColor(): Color {
    val colors = MiuixTheme.colorScheme
    return if (colors.isDark) paneCardColor() else colors.surfaceContainerHigh
}
