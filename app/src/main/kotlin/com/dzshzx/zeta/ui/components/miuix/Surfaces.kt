package com.dzshzx.zeta.ui.components.miuix

import androidx.compose.animation.core.Animatable
import androidx.compose.foundation.IndicationNodeFactory
import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.clickable
import androidx.compose.foundation.interaction.FocusInteraction
import androidx.compose.foundation.interaction.HoverInteraction
import androidx.compose.foundation.interaction.InteractionSource
import androidx.compose.foundation.interaction.MutableInteractionSource
import androidx.compose.foundation.interaction.PressInteraction
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.ColumnScope
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.runtime.Composable
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.runtime.ReadOnlyComposable
import androidx.compose.runtime.remember
import androidx.compose.runtime.staticCompositionLocalOf
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.draw.drawWithCache
import androidx.compose.ui.draw.shadow
import androidx.compose.ui.geometry.CornerRadius
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.geometry.Size
import androidx.compose.ui.graphics.Brush
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.Outline
import androidx.compose.ui.graphics.Path
import androidx.compose.ui.graphics.Shape
import androidx.compose.ui.graphics.compositeOver
import androidx.compose.ui.graphics.drawscope.ContentDrawScope
import androidx.compose.ui.graphics.drawscope.Stroke
import androidx.compose.ui.graphics.drawscope.translate
import androidx.compose.ui.graphics.takeOrElse
import androidx.compose.ui.node.CompositionLocalConsumerModifierNode
import androidx.compose.ui.node.DelegatableNode
import androidx.compose.ui.node.DrawModifierNode
import androidx.compose.ui.node.currentValueOf
import androidx.compose.ui.node.invalidateDraw
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.semantics.isTraversalGroup
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.unit.Density
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.LayoutDirection
import androidx.compose.ui.unit.dp
import com.dzshzx.zeta.ui.components.ZetaAlpha
import com.dzshzx.zeta.ui.components.ZetaElevation
import com.dzshzx.zeta.ui.components.ZetaMotion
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
import kotlinx.coroutines.launch
import top.yukonga.miuix.kmp.basic.CardDefaults
import top.yukonga.miuix.kmp.squircle.LocalSquircleEnabled
import top.yukonga.miuix.kmp.squircle.SquircleDefaults
import top.yukonga.miuix.kmp.squircle.addSquircleRect
import top.yukonga.miuix.kmp.squircle.squircleBackground
import top.yukonga.miuix.kmp.squircle.squircleBorder
import top.yukonga.miuix.kmp.theme.LocalContentColor
import top.yukonga.miuix.kmp.theme.MiuixTheme

/** 全仓圆角九档阶梯（私有构造值类，编译期拒绝任意裸 Dp）。 */
@JvmInline
value class ZetaCorner private constructor(val dp: Dp) {
    companion object {
        val Micro = ZetaCorner(4.dp)
        val Compact = ZetaCorner(6.dp)
        val Control = ZetaCorner(8.dp)
        val Nested = ZetaCorner(12.dp)
        val Card = ZetaCorner(16.dp)
        val Surface = ZetaCorner(20.dp)
        val Menu = ZetaCorner(22.dp)
        val Panel = ZetaCorner(24.dp)
        val Sheet = ZetaCorner(32.dp)
    }
}

/** HyperOS 4.0 轻量半透明陶瓷表面样式表（94%–98% 校准透光 + 定向高光描边 + 轻柔环境影；零实时模糊采样）。 */
object SolidSurface {
    val StrokeWidth: ZetaStroke = ZetaStroke.Hairline
    val RimWidth: ZetaStroke = ZetaStroke.Rim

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
private val CardSquircleShape: Shape = SquircleOutlineShape(CardDefaults.CornerRadius)
internal val FloatingCapsuleShadow: ZetaElevation = ZetaElevation.Capsule
private val FloatingPanelShadow: ZetaElevation = ZetaElevation.Panel

@Composable
internal fun Modifier.floatingShadow(shape: Shape, elevation: ZetaElevation): Modifier {
    if (elevation.dp <= 0.dp) return this
    val dark = MiuixTheme.colorScheme.isDark
    if (dark) return this
    return shadow(
        elevation = elevation.dp,
        shape = shape,
        clip = false,
        ambientColor = Color.Black.copy(alpha = 0.12f),
        spotColor = Color.Black.copy(alpha = 0.20f),
    )
}

@Composable
private fun Modifier.surfaceShadow(shape: Shape, elevation: ZetaElevation): Modifier {
    if (elevation.dp <= 0.dp) return this
    val dark = MiuixTheme.colorScheme.isDark
    if (dark) return this
    return shadow(
        elevation = elevation.dp,
        shape = shape,
        ambientColor = Color.Black.copy(alpha = 0.16f),
        spotColor = Color.Black.copy(alpha = 0.22f),
    )
}

@Composable
fun Modifier.cardSurface(
    color: Color = cardSurfaceColor(),
    elevation: ZetaElevation = ZetaElevation.None,
): Modifier {
    val shape = if (LocalSquircleEnabled.current) CardSquircleShape else CardShadowShape
    return surfaceShadow(CardShadowShape, elevation).clip(shape).background(color)
}

/** 零离屏超椭圆卡片（对齐 Miuix `BasicCard` 的内容色、无障碍分组与默认边距，支持可选点击）。 */
@Composable
fun ZetaCard(
    modifier: Modifier = Modifier,
    color: Color = cardSurfaceColor(),
    contentColor: Color = MiuixTheme.colorScheme.onSurfaceContainer,
    insideMargin: PaddingValues = CardDefaults.InsideMargin,
    elevation: ZetaElevation = ZetaElevation.None,
    onClick: (() -> Unit)? = null,
    enabled: Boolean = true,
    content: @Composable ColumnScope.() -> Unit,
) {
    val clickMod =
        if (onClick != null) {
            Modifier.clickable(
                interactionSource = remember { MutableInteractionSource() },
                indication = rememberSquircleIndication(ZetaCorner.Card),
                enabled = enabled,
                role = Role.Button,
                onClick = onClick,
            )
        } else {
            Modifier
        }
    CompositionLocalProvider(LocalContentColor provides contentColor) {
        Column(
            modifier =
                modifier
                    .semantics { isTraversalGroup = true }
                    .cardSurface(color, elevation)
                    .then(clickMod)
                    .padding(insideMargin),
            content = content,
        )
    }
}

@Composable
@ReadOnlyComposable
fun nestedBlockCompositeColor(backdrop: Color): Color = nestedBlockColor().compositeOver(backdrop)

@Composable
@ReadOnlyComposable
private fun nestedBlockColor(): Color =
    MiuixTheme.colorScheme.let { it.onBackground.copy(alpha = ZetaAlpha.subtle(it.isDark)) }

@Composable
fun Modifier.nestedBlock(): Modifier = squircleBackground(nestedBlockColor(), ZetaCorner.Nested.dp)

@Composable
fun Modifier.pageBlock(outlined: Boolean = false): Modifier =
    if (outlined) {
        squircleBackground(baseSurfaceColor(), ZetaCorner.Nested.dp)
            .squircleBorder(
                SolidSurface.StrokeWidth.dp,
                SolidSurface.strokeColor(),
                ZetaCorner.Nested.dp,
            )
    } else {
        squircleBackground(cardSurfaceColor(), ZetaCorner.Nested.dp)
    }

@Composable
fun Modifier.floatSurface(shape: Shape, elevation: ZetaElevation = ZetaElevation.None): Modifier =
    surfaceShadow(shape, elevation)
        .clip(shape)
        .background(floatSurfaceColor())
        .border(SolidSurface.StrokeWidth.dp, SolidSurface.strokeColor(), shape)

/** 四角独立半径的 G2 连续超椭圆 [Shape]（支持 RTL 翻转）。 */
internal class SquircleOutlineShape(
    private val topStart: Dp,
    private val topEnd: Dp,
    private val bottomEnd: Dp,
    private val bottomStart: Dp,
) : Shape {
    constructor(cornerRadius: Dp) : this(cornerRadius, cornerRadius, cornerRadius, cornerRadius)

    override fun createOutline(
        size: Size,
        layoutDirection: LayoutDirection,
        density: Density,
    ): Outline {
        val rtl = layoutDirection == LayoutDirection.Rtl
        val tl = with(density) { (if (rtl) topEnd else topStart).toPx() }
        val tr = with(density) { (if (rtl) topStart else topEnd).toPx() }
        val br = with(density) { (if (rtl) bottomStart else bottomEnd).toPx() }
        val bl = with(density) { (if (rtl) bottomEnd else bottomStart).toPx() }
        val path =
            Path().apply {
                addSquircleRect(
                    size.width,
                    size.height,
                    tl,
                    tr,
                    br,
                    bl,
                    SquircleDefaults.Extension,
                    true,
                )
            }
        return Outline.Generic(path)
    }

    override fun equals(other: Any?): Boolean =
        other is SquircleOutlineShape &&
            other.topStart == topStart &&
            other.topEnd == topEnd &&
            other.bottomEnd == bottomEnd &&
            other.bottomStart == bottomStart

    override fun hashCode(): Int {
        var result = topStart.hashCode()
        result = 31 * result + topEnd.hashCode()
        result = 31 * result + bottomEnd.hashCode()
        result = 31 * result + bottomStart.hashCode()
        return result
    }
}

private val SheetSquircleShape: Shape = SquircleOutlineShape(ZetaCorner.Sheet.dp)

@Composable
internal fun rememberSquircleShape(cornerRadius: ZetaCorner): Shape {
    if (!LocalSquircleEnabled.current) {
        return if (cornerRadius == ZetaCorner.Sheet) ChatPanelShape
        else remember(cornerRadius) { RoundedCornerShape(cornerRadius.dp) }
    }
    return if (cornerRadius == ZetaCorner.Sheet) SheetSquircleShape
    else remember(cornerRadius) { SquircleOutlineShape(cornerRadius.dp) }
}

/** 零离屏、零 CPU 位图的超椭圆渐变描边（替代会走 `ImageBitmap` 的 `Modifier.border(..., Outline.Generic)`）。 */
@Composable
internal fun Modifier.squircleGradientBorder(
    width: ZetaStroke,
    brush: Brush,
    cornerRadius: ZetaCorner,
): Modifier {
    val squircle = LocalSquircleEnabled.current
    return drawWithCache {
        val strokePx = width.dp.toPx()
        val inset = strokePx / 2f
        val innerW = (size.width - strokePx).coerceAtLeast(0f)
        val innerH = (size.height - strokePx).coerceAtLeast(0f)
        val radiusPx = (cornerRadius.dp.toPx() - inset).coerceAtLeast(0f)
        val stroke = Stroke(width = strokePx)
        val path =
            if (squircle) {
                Path().apply { addSquircleRect(innerW, innerH, radiusPx) }
            } else {
                null
            }
        onDrawWithContent {
            drawContent()
            if (innerW <= 0f || innerH <= 0f || strokePx <= 0f) return@onDrawWithContent
            if (path != null) {
                translate(left = inset, top = inset) {
                    drawPath(path = path, brush = brush, style = stroke)
                }
            } else {
                drawRoundRect(
                    brush = brush,
                    topLeft = Offset(inset, inset),
                    size = Size(innerW, innerH),
                    cornerRadius = CornerRadius(radiusPx, radiusPx),
                    style = stroke,
                )
            }
        }
    }
}

/** 懒分配 `Path` 的超椭圆按压态指示器：空闲态零 `Path`、零离屏层、零 `clipPath`。 */
internal class SquircleIndication(
    private val cornerRadius: Dp,
    private val color: Color,
    private val pressAlpha: Float,
    private val hoverAlpha: Float,
    private val focusAlpha: Float,
) : IndicationNodeFactory {
    override fun create(interactionSource: InteractionSource): DelegatableNode =
        SquircleIndicationNode(
            interactionSource,
            cornerRadius,
            color,
            pressAlpha,
            hoverAlpha,
            focusAlpha,
        )

    override fun equals(other: Any?): Boolean =
        other is SquircleIndication &&
            other.cornerRadius == cornerRadius &&
            other.color == color &&
            other.pressAlpha == pressAlpha &&
            other.hoverAlpha == hoverAlpha &&
            other.focusAlpha == focusAlpha

    override fun hashCode(): Int {
        var result = cornerRadius.hashCode()
        result = 31 * result + color.hashCode()
        result = 31 * result + pressAlpha.hashCode()
        result = 31 * result + hoverAlpha.hashCode()
        result = 31 * result + focusAlpha.hashCode()
        return result
    }
}

internal class SquircleIndicationNode(
    private val interactionSource: InteractionSource,
    private val cornerRadius: Dp,
    private val color: Color,
    private val pressAlpha: Float,
    private val hoverAlpha: Float,
    private val focusAlpha: Float,
) : Modifier.Node(), DrawModifierNode, CompositionLocalConsumerModifierNode {
    private val overlayAlpha = Animatable(0f)
    internal var cachedPath: Path? = null
        private set

    private var lastSize = Size.Unspecified
    private var lastRadiusPx = -1f

    override fun onAttach() {
        coroutineScope.launch {
            var pressed = false
            var hovered = false
            var focused = false
            interactionSource.interactions.collect { interaction ->
                when (interaction) {
                    is PressInteraction.Press -> pressed = true
                    is PressInteraction.Release,
                    is PressInteraction.Cancel -> pressed = false
                    is HoverInteraction.Enter -> hovered = true
                    is HoverInteraction.Exit -> hovered = false
                    is FocusInteraction.Focus -> focused = true
                    is FocusInteraction.Unfocus -> focused = false
                }
                val target =
                    when {
                        pressed -> pressAlpha
                        focused -> focusAlpha
                        hovered -> hoverAlpha
                        else -> 0f
                    }
                val spec =
                    if (target > overlayAlpha.targetValue) ZetaMotion.PressEnter
                    else ZetaMotion.PressExit
                launch {
                    overlayAlpha.animateTo(target, spec) { invalidateDraw() }
                    invalidateDraw()
                }
            }
        }
    }

    override fun onDetach() {
        cachedPath = null
        lastSize = Size.Unspecified
        lastRadiusPx = -1f
    }

    override fun ContentDrawScope.draw() {
        drawContent()
        val a = overlayAlpha.value
        if (a <= 0f) return
        val radiusPx = cornerRadius.toPx()
        val fill = color.copy(alpha = a)
        if (!currentValueOf(LocalSquircleEnabled)) {
            drawRoundRect(color = fill, cornerRadius = CornerRadius(radiusPx, radiusPx))
            return
        }
        val path = cachedPath ?: Path().also { cachedPath = it }
        if (lastSize != size || lastRadiusPx != radiusPx) {
            path.rewind()
            path.addSquircleRect(size.width, size.height, radiusPx)
            lastSize = size
            lastRadiusPx = radiusPx
        }
        drawPath(path = path, color = fill)
    }
}

@Composable
internal fun rememberSquircleIndication(cornerRadius: ZetaCorner): IndicationNodeFactory {
    val color = MiuixTheme.colorScheme.onBackground
    val dark = MiuixTheme.colorScheme.isDark
    return remember(cornerRadius, color, dark) {
        SquircleIndication(
            cornerRadius = cornerRadius.dp,
            color = color,
            pressAlpha = if (dark) 0.141f else 0.078f,
            hoverAlpha = if (dark) 0.06f else 0.08f,
            focusAlpha = if (dark) 0.12f else 0.08f,
        )
    }
}

@Composable
fun Modifier.solidPanelSurface(
    cornerRadius: ZetaCorner,
    fill: Color = SolidSurface.panelFill(),
    strokeColor: Color = Color.Unspecified,
): Modifier {
    val panelShape = rememberSquircleShape(cornerRadius)
    val defaultStroke = SolidSurface.panelStrokeColor()
    val strokeMod =
        if (strokeColor == Color.Unspecified || strokeColor == defaultStroke) {
            Modifier.squircleGradientBorder(
                SolidSurface.RimWidth,
                SolidSurface.specularRimBrush(),
                cornerRadius,
            )
        } else {
            Modifier.squircleBorder(SolidSurface.StrokeWidth.dp, strokeColor, cornerRadius.dp)
        }
    return clip(panelShape).background(fill).then(strokeMod)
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
            .border(SolidSurface.RimWidth.dp, SolidSurface.specularRimBrush(), CircleShape)
    }

val ChatPanelShape: Shape = RoundedCornerShape(ZetaCorner.Sheet.dp)
val ChatPanelContentPadding = PaddingValues(horizontal = ZetaSpacing.Md, vertical = ZetaSpacing.Md)

@Composable
internal fun Modifier.floatingSquircleSurface(
    fill: Color,
    cornerRadius: ZetaCorner,
    elevation: ZetaElevation,
    shadowShape: Shape =
        if (cornerRadius == ZetaCorner.Sheet) ChatPanelShape
        else remember(cornerRadius) { RoundedCornerShape(cornerRadius.dp) },
): Modifier {
    val rimShape = rememberSquircleShape(cornerRadius)
    return floatingShadow(shadowShape, elevation)
        .clip(rimShape)
        .background(fill)
        .squircleGradientBorder(
            SolidSurface.RimWidth,
            SolidSurface.specularRimBrush(),
            cornerRadius,
        )
}

@Composable
fun Modifier.solidFloatSurface(cornerRadius: ZetaCorner = ZetaCorner.Sheet): Modifier {
    val squircleShape = rememberSquircleShape(cornerRadius)
    if (LocalInPanelSurface.current) {
        return clip(squircleShape)
            .background(floatSurfaceColor())
            .squircleBorder(
                SolidSurface.StrokeWidth.dp,
                SolidSurface.strokeColor(),
                cornerRadius.dp,
            )
    }
    val shadowShape =
        if (cornerRadius == ZetaCorner.Sheet) ChatPanelShape
        else remember(cornerRadius) { RoundedCornerShape(cornerRadius.dp) }
    return floatingShadow(shadowShape, FloatingPanelShadow)
        .clip(squircleShape)
        .background(SolidSurface.floatSheenBrush())
        .squircleGradientBorder(
            SolidSurface.RimWidth,
            SolidSurface.specularRimBrush(),
            cornerRadius,
        )
}

@Composable
fun Modifier.chatPanelSurface(cornerRadius: ZetaCorner = ZetaCorner.Sheet): Modifier =
    solidFloatSurface(cornerRadius)

/** 侧边抽屉统一采用页面主基底（深色回归 True OLED #000000 纯黑，选中行/卡用 #242424 拉开层次）。 */
@Composable @ReadOnlyComposable fun paneBaseColor(): Color = MiuixTheme.colorScheme.surface

@Composable @ReadOnlyComposable fun paneCardColor(): Color = MiuixTheme.colorScheme.surfaceContainer
