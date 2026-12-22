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
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.Shape
import androidx.compose.ui.graphics.compositeOver
import androidx.compose.ui.graphics.takeOrElse
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.dp
import com.dzshzx.zeta.ui.components.ZetaStroke
import com.dzshzx.zeta.ui.components.fill8
import com.dzshzx.zeta.ui.components.isDark
import com.dzshzx.zeta.ui.components.solidCapsuleFill
import com.dzshzx.zeta.ui.components.solidFloatPanelFill
import com.dzshzx.zeta.ui.components.solidPanelCardFill
import com.dzshzx.zeta.ui.components.solidPanelFill
import com.dzshzx.zeta.ui.components.solidPanelStroke
import com.dzshzx.zeta.ui.components.solidSearchCapsuleFill
import com.dzshzx.zeta.ui.components.solidSecondaryPopupFill
import com.dzshzx.zeta.ui.components.solidStroke
import com.dzshzx.zeta.ui.components.tonalFill
import top.yukonga.miuix.kmp.basic.CardDefaults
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

/** B2 纯实色表面样式表（alpha = 1f + 0.5dp 细描边 + 原生超椭圆；底部面板锁定 `EXP-B2-SHEET` S1 参数）。 */
object SolidSurface {
    val StrokeWidth: Dp = ZetaStroke.Hairline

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
internal val FloatingCapsuleShadow: Dp = 4.dp
private val FloatingPanelShadow: Dp = 8.dp
internal val PopupMenuShadow: Dp = 12.dp

@Composable
internal fun Modifier.floatingShadow(shape: Shape, elevation: Dp): Modifier {
    if (elevation <= 0.dp) return this
    val dark = MiuixTheme.colorScheme.isDark
    return shadow(
        elevation = elevation,
        shape = shape,
        clip = false,
        ambientColor = Color.Black.copy(alpha = if (dark) 0.36f else 0.10f),
        spotColor = Color.Black.copy(alpha = if (dark) 0.48f else 0.16f),
    )
}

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

@Composable
fun Modifier.cardSurface(color: Color = cardSurfaceColor(), elevation: Dp = 0.dp): Modifier =
    surfaceShadow(CardShadowShape, elevation).squircleSurface(color, CardDefaults.CornerRadius)

@Composable
@ReadOnlyComposable
fun nestedBlockCompositeColor(backdrop: Color): Color = nestedBlockColor().compositeOver(backdrop)

@Composable
@ReadOnlyComposable
private fun nestedBlockColor(): Color =
    MiuixTheme.colorScheme.let { it.onBackground.copy(alpha = if (it.isDark) 0.06f else 0.04f) }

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

@Composable
fun Modifier.solidPanelSurface(
    cornerRadius: Dp,
    fill: Color = SolidSurface.panelFill(),
    strokeColor: Color = SolidSurface.panelStrokeColor(),
): Modifier =
    squircleSurface(fill, cornerRadius)
        .squircleBorder(SolidSurface.StrokeWidth, strokeColor, cornerRadius)

@Composable
fun Modifier.solidCapsule(
    fill: Color = Color.Unspecified,
    fallbackFill: Color = Color.Unspecified,
): Modifier =
    if (LocalInPanelSurface.current) {
        clip(CircleShape)
            .background(fallbackFill.takeOrElse { MiuixTheme.colorScheme.tonalFill }, CircleShape)
    } else {
        floatingShadow(CircleShape, FloatingCapsuleShadow)
            .clip(CircleShape)
            .background(fill.takeOrElse { SolidSurface.capsuleFill() }, CircleShape)
            .border(SolidSurface.StrokeWidth, SolidSurface.strokeColor(), CircleShape)
    }

val ChatPanelShape: Shape = RoundedCornerShape(ZetaCorner.Sheet)
val ChatPanelContentPadding = PaddingValues(horizontal = 14.dp, vertical = 12.dp)

@Composable
internal fun Modifier.floatingSquircleSurface(
    fill: Color,
    cornerRadius: Dp,
    elevation: Dp,
    shadowShape: Shape =
        if (cornerRadius == ZetaCorner.Sheet) ChatPanelShape
        else remember(cornerRadius) { RoundedCornerShape(cornerRadius) },
): Modifier =
    floatingShadow(shadowShape, elevation)
        .squircleSurface(fill, cornerRadius)
        .squircleBorder(SolidSurface.StrokeWidth, SolidSurface.strokeColor(), cornerRadius)

@Composable
fun Modifier.solidFloatSurface(cornerRadius: Dp = ZetaCorner.Sheet): Modifier {
    if (LocalInPanelSurface.current) {
        return squircleSurface(floatSurfaceColor(), cornerRadius)
            .squircleBorder(SolidSurface.StrokeWidth, SolidSurface.strokeColor(), cornerRadius)
    }
    return floatingSquircleSurface(
        fill = SolidSurface.floatPanelFill(),
        cornerRadius = cornerRadius,
        elevation = FloatingPanelShadow,
    )
}

@Composable
fun Modifier.chatPanelSurface(cornerRadius: Dp = ZetaCorner.Sheet): Modifier =
    solidFloatSurface(cornerRadius)

@Composable
@ReadOnlyComposable
fun paneBaseColor(): Color =
    MiuixTheme.colorScheme.let { if (it.isDark) it.surfaceContainer else it.surface }

@Composable
@ReadOnlyComposable
fun paneCardColor(): Color =
    MiuixTheme.colorScheme.let {
        if (it.isDark) it.fill8.compositeOver(it.surfaceContainer) else it.surfaceContainer
    }
