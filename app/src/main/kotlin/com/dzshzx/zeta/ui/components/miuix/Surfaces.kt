package com.dzshzx.zeta.ui.components.miuix

import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.runtime.Composable
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.runtime.ReadOnlyComposable
import androidx.compose.runtime.remember
import androidx.compose.runtime.staticCompositionLocalOf
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.draw.shadow
import androidx.compose.ui.geometry.Size
import androidx.compose.ui.graphics.Brush
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.Outline
import androidx.compose.ui.graphics.Path
import androidx.compose.ui.graphics.Shape
import androidx.compose.ui.graphics.compositeOver
import androidx.compose.ui.graphics.takeOrElse
import androidx.compose.ui.unit.Density
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.LayoutDirection
import androidx.compose.ui.unit.dp
import com.dzshzx.zeta.ui.components.ZetaAlpha
import com.dzshzx.zeta.ui.components.ZetaElevation
import com.dzshzx.zeta.ui.components.ZetaSpacing
import com.dzshzx.zeta.ui.components.ZetaStroke
import com.dzshzx.zeta.ui.components.isDark
import com.dzshzx.zeta.ui.components.solidCapsuleFill
import com.dzshzx.zeta.ui.components.solidFloatPanelFill
import com.dzshzx.zeta.ui.components.solidPanelCardFill
import com.dzshzx.zeta.ui.components.solidPanelFill
import com.dzshzx.zeta.ui.components.solidPanelStroke
import com.dzshzx.zeta.ui.components.solidSearchCapsuleFill
import com.dzshzx.zeta.ui.components.solidSecondaryPopupFill
import com.dzshzx.zeta.ui.components.solidStroke
import com.dzshzx.zeta.ui.components.specularRimBottom
import com.dzshzx.zeta.ui.components.specularRimTop
import com.dzshzx.zeta.ui.components.surfaceSheenBottom
import com.dzshzx.zeta.ui.components.surfaceSheenTop
import com.dzshzx.zeta.ui.components.tonalFill
import top.yukonga.miuix.kmp.basic.CardDefaults
import top.yukonga.miuix.kmp.squircle.LocalSquircleEnabled
import top.yukonga.miuix.kmp.squircle.addSquircleRect
import top.yukonga.miuix.kmp.squircle.squircleBorder
import top.yukonga.miuix.kmp.squircle.squircleSurface
import top.yukonga.miuix.kmp.theme.MiuixTheme

object ZetaCorner {
    val Micro = 4.dp
    val Compact = 6.dp
    val Control = 8.dp
    val Nested = 12.dp
    val Card = 16.dp
    val Surface = 20.dp
    val Panel = 24.dp
    val Sheet = 32.dp
}

/** HyperOS 4.0 轻量半透明陶瓷表面样式表（94%–98% 校准透光 + 定向高光描边 + 轻柔环境影；零实时模糊采样）。 */
object SolidSurface {
    val StrokeWidth: Dp = ZetaStroke.Hairline
    val RimWidth: Dp = 0.75.dp

    @Composable
    fun specularRimBrush(): Brush {
        val top = MiuixTheme.colorScheme.specularRimTop
        val bottom = MiuixTheme.colorScheme.specularRimBottom
        return remember(top, bottom) { Brush.verticalGradient(listOf(top, bottom)) }
    }

    @Composable
    fun floatSheenBrush(): Brush {
        val top = MiuixTheme.colorScheme.surfaceSheenTop
        val bottom = MiuixTheme.colorScheme.surfaceSheenBottom
        return remember(top, bottom) { Brush.verticalGradient(listOf(top, bottom)) }
    }

    @Composable
    @ReadOnlyComposable
    fun capsuleFill(): Color = MiuixTheme.colorScheme.solidCapsuleFill

    @Composable
    @ReadOnlyComposable
    fun searchCapsuleFill(): Color = MiuixTheme.colorScheme.solidSearchCapsuleFill

    @Composable
    @ReadOnlyComposable
    fun floatPanelFill(): Color = MiuixTheme.colorScheme.solidFloatPanelFill

    @Composable
    @ReadOnlyComposable
    fun secondaryPopupFill(): Color = MiuixTheme.colorScheme.solidSecondaryPopupFill

    @Composable @ReadOnlyComposable fun panelFill(): Color = MiuixTheme.colorScheme.solidPanelFill

    @Composable
    @ReadOnlyComposable
    fun panelCardColor(): Color = MiuixTheme.colorScheme.solidPanelCardFill

    @Composable @ReadOnlyComposable fun strokeColor(): Color = MiuixTheme.colorScheme.solidStroke

    @Composable
    @ReadOnlyComposable
    fun panelStrokeColor(): Color = MiuixTheme.colorScheme.solidPanelStroke
}

val LocalInPanelSurface = staticCompositionLocalOf { false }

/** 面板内部作用域：标记 [LocalInPanelSurface] 并清除 [LocalInFloatingBar]。 */
@Composable
fun InPanelSurface(content: @Composable () -> Unit) {
    CompositionLocalProvider(
        LocalInPanelSurface provides true,
        LocalInFloatingBar provides false,
        content = content,
    )
}

@Composable @ReadOnlyComposable fun baseSurfaceColor(): Color = MiuixTheme.colorScheme.surface

@Composable
@ReadOnlyComposable
fun cardSurfaceColor(): Color = MiuixTheme.colorScheme.surfaceContainer

@Composable @ReadOnlyComposable fun floatSurfaceColor(): Color = cardSurfaceColor()

private val CardShadowShape: Shape = RoundedCornerShape(CardDefaults.CornerRadius)
internal val FloatingCapsuleShadow: Dp = ZetaElevation.Capsule
private val FloatingPanelShadow: Dp = ZetaElevation.Panel
internal val PopupMenuShadow: Dp = ZetaElevation.Menu

@Composable
internal fun Modifier.floatingShadow(shape: Shape, elevation: Dp): Modifier {
    if (elevation <= 0.dp) return this
    val dark = MiuixTheme.colorScheme.isDark
    if (dark) return this
    return shadow(
        elevation = elevation,
        shape = shape,
        clip = false,
        ambientColor = Color.Black.copy(alpha = 0.12f),
        spotColor = Color.Black.copy(alpha = 0.20f),
    )
}

@Composable
private fun Modifier.surfaceShadow(shape: Shape, elevation: Dp): Modifier {
    if (elevation <= 0.dp) return this
    val dark = MiuixTheme.colorScheme.isDark
    if (dark) return this
    return shadow(
        elevation = elevation,
        shape = shape,
        ambientColor = Color.Black.copy(alpha = 0.16f),
        spotColor = Color.Black.copy(alpha = 0.22f),
    )
}

@Composable
fun Modifier.cardSurface(color: Color = cardSurfaceColor(), elevation: Dp = 0.dp): Modifier =
    surfaceShadow(CardShadowShape, elevation).squircleSurface(color, CardDefaults.CornerRadius)

@Composable
@ReadOnlyComposable
fun nestedBlockCompositeColor(backdrop: Color): Color = nestedBlockColor().compositeOver(backdrop)

@Composable
@ReadOnlyComposable
private fun nestedBlockColor(): Color =
    MiuixTheme.colorScheme.let { it.onBackground.copy(alpha = ZetaAlpha.subtle(it.isDark)) }

@Composable
fun Modifier.nestedBlock(): Modifier = squircleSurface(nestedBlockColor(), ZetaCorner.Nested)

@Composable
fun Modifier.pageBlock(outlined: Boolean = false): Modifier =
    if (outlined) {
        squircleSurface(baseSurfaceColor(), ZetaCorner.Nested)
            .squircleBorder(SolidSurface.StrokeWidth, SolidSurface.strokeColor(), ZetaCorner.Nested)
    } else {
        squircleSurface(cardSurfaceColor(), ZetaCorner.Nested)
    }

@Composable
fun Modifier.floatSurface(shape: Shape, elevation: Dp = 0.dp): Modifier =
    surfaceShadow(shape, elevation)
        .clip(shape)
        .background(floatSurfaceColor())
        .border(SolidSurface.StrokeWidth, SolidSurface.strokeColor(), shape)

private class SquircleOutlineShape(private val cornerRadius: Dp) : Shape {
    override fun createOutline(
        size: Size,
        layoutDirection: LayoutDirection,
        density: Density,
    ): Outline {
        val radiusPx = with(density) { cornerRadius.toPx() }
        val path = Path().apply { addSquircleRect(size.width, size.height, radiusPx) }
        return Outline.Generic(path)
    }

    override fun equals(other: Any?): Boolean =
        other is SquircleOutlineShape && other.cornerRadius == cornerRadius

    override fun hashCode(): Int = cornerRadius.hashCode()
}

private val SheetSquircleShape: Shape = SquircleOutlineShape(ZetaCorner.Sheet)

@Composable
internal fun rememberSquircleShape(cornerRadius: Dp): Shape {
    if (!LocalSquircleEnabled.current) {
        return if (cornerRadius == ZetaCorner.Sheet) ChatPanelShape
        else remember(cornerRadius) { RoundedCornerShape(cornerRadius) }
    }
    return if (cornerRadius == ZetaCorner.Sheet) SheetSquircleShape
    else remember(cornerRadius) { SquircleOutlineShape(cornerRadius) }
}

@Composable
fun Modifier.solidPanelSurface(
    cornerRadius: Dp,
    fill: Color = SolidSurface.panelFill(),
    strokeColor: Color = Color.Unspecified,
): Modifier {
    val defaultStroke = SolidSurface.panelStrokeColor()
    val strokeMod =
        if (strokeColor == Color.Unspecified || strokeColor == defaultStroke) {
            val rimShape = rememberSquircleShape(cornerRadius)
            Modifier.border(SolidSurface.RimWidth, SolidSurface.specularRimBrush(), rimShape)
        } else {
            Modifier.squircleBorder(SolidSurface.StrokeWidth, strokeColor, cornerRadius)
        }
    return squircleSurface(fill, cornerRadius).then(strokeMod)
}

@Composable
fun Modifier.solidCapsule(
    fill: Color = Color.Unspecified,
    fallbackFill: Color = Color.Unspecified,
): Modifier =
    if (LocalInPanelSurface.current) {
        clip(CircleShape)
            .background(fallbackFill.takeOrElse { MiuixTheme.colorScheme.tonalFill }, CircleShape)
    } else {
        val bg =
            if (fill == Color.Unspecified) {
                Modifier.background(SolidSurface.floatSheenBrush(), CircleShape)
            } else {
                Modifier.background(fill, CircleShape)
            }
        floatingShadow(CircleShape, FloatingCapsuleShadow)
            .clip(CircleShape)
            .then(bg)
            .border(SolidSurface.RimWidth, SolidSurface.specularRimBrush(), CircleShape)
    }

val ChatPanelShape: Shape = RoundedCornerShape(ZetaCorner.Sheet)
val ChatPanelContentPadding = PaddingValues(horizontal = ZetaSpacing.Md, vertical = ZetaSpacing.Md)

@Composable
internal fun Modifier.floatingSquircleSurface(
    fill: Color,
    cornerRadius: Dp,
    elevation: Dp,
    shadowShape: Shape =
        if (cornerRadius == ZetaCorner.Sheet) ChatPanelShape
        else remember(cornerRadius) { RoundedCornerShape(cornerRadius) },
): Modifier {
    val rimShape = rememberSquircleShape(cornerRadius)
    return floatingShadow(shadowShape, elevation)
        .squircleSurface(fill, cornerRadius)
        .border(SolidSurface.RimWidth, SolidSurface.specularRimBrush(), rimShape)
}

@Composable
fun Modifier.solidFloatSurface(cornerRadius: Dp = ZetaCorner.Sheet): Modifier {
    if (LocalInPanelSurface.current) {
        return squircleSurface(floatSurfaceColor(), cornerRadius)
            .squircleBorder(SolidSurface.StrokeWidth, SolidSurface.strokeColor(), cornerRadius)
    }
    val shadowShape =
        if (cornerRadius == ZetaCorner.Sheet) ChatPanelShape
        else remember(cornerRadius) { RoundedCornerShape(cornerRadius) }
    val squircleShape = rememberSquircleShape(cornerRadius)
    return floatingShadow(shadowShape, FloatingPanelShadow)
        .clip(squircleShape)
        .background(SolidSurface.floatSheenBrush(), squircleShape)
        .border(SolidSurface.RimWidth, SolidSurface.specularRimBrush(), squircleShape)
}

@Composable
fun Modifier.chatPanelSurface(cornerRadius: Dp = ZetaCorner.Sheet): Modifier =
    solidFloatSurface(cornerRadius)

/** 侧边抽屉统一采用页面主基底（深色回归 True OLED #000000 纯黑，选中行/卡用 #242424 拉开层次）。 */
@Composable @ReadOnlyComposable fun paneBaseColor(): Color = MiuixTheme.colorScheme.surface

@Composable @ReadOnlyComposable fun paneCardColor(): Color = MiuixTheme.colorScheme.surfaceContainer
