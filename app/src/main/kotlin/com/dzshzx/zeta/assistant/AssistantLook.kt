package com.dzshzx.zeta.assistant

import androidx.compose.animation.core.Animatable
import androidx.compose.animation.core.CubicBezierEasing
import androidx.compose.animation.core.spring
import androidx.compose.foundation.Canvas
import androidx.compose.foundation.gestures.awaitEachGesture
import androidx.compose.foundation.gestures.awaitFirstDown
import androidx.compose.foundation.gestures.waitForUpOrCancellation
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.runtime.Composable
import androidx.compose.runtime.Immutable
import androidx.compose.runtime.ReadOnlyComposable
import androidx.compose.runtime.remember
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.draw.drawWithCache
import androidx.compose.ui.geometry.Size
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.Outline
import androidx.compose.ui.graphics.Path
import androidx.compose.ui.graphics.Shape
import androidx.compose.ui.graphics.StrokeCap
import androidx.compose.ui.graphics.StrokeJoin
import androidx.compose.ui.graphics.drawOutline
import androidx.compose.ui.graphics.drawscope.Stroke
import androidx.compose.ui.graphics.graphicsLayer
import androidx.compose.ui.graphics.nativeCanvas
import androidx.compose.ui.graphics.shadow.Shadow
import androidx.compose.ui.input.pointer.pointerInput
import androidx.compose.ui.platform.LocalGraphicsContext
import androidx.compose.ui.unit.Density
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.LayoutDirection
import androidx.compose.ui.unit.dp
import com.dzshzx.zeta.ui.components.isDark
import kotlin.math.PI
import kotlinx.coroutines.coroutineScope
import kotlinx.coroutines.launch
import top.yukonga.miuix.kmp.squircle.addSquircleRect
import top.yukonga.miuix.kmp.theme.MiuixTheme

/** 浮窗专用的一组颜色，按深浅色各一套。 */
@Immutable
internal data class AssistantPalette(
    val panel: Color,
    val input: Color,
    val inputFocused: Color,
    val capsule: Color,
    val control: Color,
    val text: Color,
    val secondary: Color,
    val faint: Color,
    val handle: Color,
    val panelHighlight: Color,
    val outline: Color,
    val idleDim: Color,
    val panelDim: Color,
    val backing: Color,
    val dark: Boolean,
) {
    companion object {
        val Light =
            AssistantPalette(
                panel = Color(0xFFF7F8FA),
                input = Color(0xF2FAFAFC),
                inputFocused = Color(0xFCFFFFFF),
                capsule = Color(0xEEFAFAFC),
                control = Color(0x0F11141A),
                text = Color(0xEB11141A),
                secondary = Color(0xA611141A),
                faint = Color(0x5411141A),
                handle = Color(0x2411141A),
                panelHighlight = Color(0xEBFFFFFF),
                outline = Color(0x12000000),
                idleDim = Color(0x0A000000),
                panelDim = Color(0x30000000),
                backing = Color(0x7CF3F5F9),
                dark = false,
            )

        val Dark =
            AssistantPalette(
                panel = Color(0xFF17191E),
                input = Color(0xF023262E),
                inputFocused = Color(0xFA2B2F39),
                capsule = Color(0xEB22252D),
                control = Color(0x1CFFFFFF),
                text = Color(0xF2FFFFFF),
                secondary = Color(0xB8FFFFFF),
                faint = Color(0x5CFFFFFF),
                handle = Color(0x36FFFFFF),
                panelHighlight = Color(0x29FFFFFF),
                outline = Color(0x1EFFFFFF),
                idleDim = Color(0x18000000),
                panelDim = Color(0x59000000),
                backing = Color(0x880D1017),
                dark = true,
            )
    }
}

/** 跟着当前主题取浮窗的配色。 */
@Composable
@ReadOnlyComposable
internal fun assistantPalette(): AssistantPalette =
    if (MiuixTheme.colorScheme.isDark) AssistantPalette.Dark else AssistantPalette.Light

/** 浮起面的投影档：输入栏一档，屏幕行、建议问题、说明块这类小胶囊一档。 */
internal enum class Lift(
    private val lightRadius: Dp,
    private val lightAlpha: Float,
    private val darkRadius: Dp,
    private val darkAlpha: Float,
) {
    Input(20.dp, 0.13f, 12.dp, 0.36f),
    Chip(14.dp, 0.10f, 8.dp, 0.28f);

    fun shadow(dark: Boolean): Shadow =
        if (dark) Shadow(radius = darkRadius, color = Color.Black, alpha = darkAlpha)
        else Shadow(radius = lightRadius, color = Color.Black, alpha = lightAlpha)
}

/** 浮起胶囊的细描边宽度。 */
private val CapsuleOutlineWidth = 0.75.dp

/**
 * 浮起面：投影、底色、细描边，内容裁在 [shape] 里，投影不裁。[fill] 只在绘制时读，底色动画只引起重画。
 *
 * 投影用 Compose 的 drop shadow 画：它在软件画布上画不出模糊，所以只在硬件加速的画布上画，软件画布上只有底色和描边。
 */
@Composable
internal fun Modifier.floating(
    palette: AssistantPalette,
    lift: Lift,
    shape: Shape = CircleShape,
    fill: () -> Color = { palette.capsule },
): Modifier {
    val shadows = LocalGraphicsContext.current.shadowContext
    val shadow = lift.shadow(palette.dark)
    return drawWithCache {
            val painter = shadows.createDropShadowPainter(shape, shadow)
            val outline = shape.createOutline(size, layoutDirection, this)
            val stroke = Stroke(CapsuleOutlineWidth.toPx())
            onDrawWithContent {
                if (drawContext.canvas.nativeCanvas.isHardwareAccelerated) {
                    with(painter) { draw(size) }
                }
                drawOutline(outline, fill())
                drawContent()
                // 描边骑在轮廓线上，一半在外，不随内容裁剪
                drawOutline(outline, palette.outline, style = stroke)
            }
        }
        .clip(shape)
}

/** 浮窗里的强调曲线：起步快、收尾很缓。 */
internal val EmphasizedEasing = CubicBezierEasing(0.2f, 0f, 0f, 1f)

/** 出场的曲线：越走越快。 */
internal val ExitEasing = CubicBezierEasing(0.3f, 0f, 1f, 1f)

/** 按「阻尼比、响应时间（秒）」写的弹簧换算成 Compose 的刚度。 */
internal fun springStiffness(response: Float): Float {
    val omega = 2f * PI.toFloat() / response
    return omega * omega
}

private val PressDownStiffness = springStiffness(0.25f)
private val PressUpStiffness = springStiffness(0.5f)

/** 按下时缩到多少：越小的控件缩得越多，38dp 的圆键约 0.867。 */
internal fun pressedScale(shortSideDp: Float): Float =
    0.85f + 0.12f * ((shortSideDp - 20f) / 130f).coerceIn(0f, 1f)

/** 按压缩放：按下时按尺寸缩小（不回弹的弹簧），松手或手指被外层滚动接走时回到原大（带一点回弹）。只监听，不消费事件，和点按、滚动并存。 */
@Composable
internal fun Modifier.pressScale(): Modifier {
    val scale = remember { Animatable(1f) }
    return graphicsLayer {
            scaleX = scale.value
            scaleY = scale.value
        }
        .pointerInput(scale) {
            coroutineScope {
                awaitEachGesture {
                    awaitFirstDown(requireUnconsumed = false)
                    val target = pressedScale(minOf(size.width, size.height) / density)
                    launch {
                        scale.animateTo(target, spring(1f, PressDownStiffness))
                    }
                    waitForUpOrCancellation()
                    launch { scale.animateTo(1f, spring(0.45f, PressUpStiffness)) }
                }
            }
        }
}

/** 发送键的上箭头：19dp 的方形画布上按 24 单位网格画，圆头圆角。 */
@Composable
internal fun SendArrow(color: () -> Color, modifier: Modifier = Modifier) {
    Canvas(modifier = modifier.size(19.dp)) {
        val unit = size.minDimension / ArrowGrid
        val ink = color()
        val stroke = Stroke(width = 2.25f * unit, cap = StrokeCap.Round, join = StrokeJoin.Round)
        // 竖线和箭翼分两笔画：半透明时两笔在箭头尖上叠得更浓
        val stem =
            Path().apply {
                moveTo(12f * unit, 18.4f * unit)
                lineTo(12f * unit, 6.2f * unit)
            }
        val wings =
            Path().apply {
                moveTo(6.8f * unit, 11f * unit)
                lineTo(12f * unit, 5.6f * unit)
                lineTo(17.2f * unit, 11f * unit)
            }
        drawPath(stem, ink, style = stroke)
        drawPath(wings, ink, style = stroke)
    }
}

private const val ArrowGrid = 24f

/** 回答面板的外形：两个顶角是 [radius] 的连续圆角，两个底角是直角。[smooth] 为假时（截图测试里画不出平滑圆角）换成普通圆角。 */
@Immutable
internal class PanelShape(private val radius: Dp, private val smooth: Boolean) : Shape {
    override fun createOutline(
        size: Size,
        layoutDirection: LayoutDirection,
        density: Density,
    ): Outline {
        val r = with(density) { radius.toPx() }.coerceAtMost(minOf(size.width, size.height) / 2)
        return Outline.Generic(
            Path().apply {
                addSquircleRect(
                    width = size.width,
                    height = size.height,
                    topLeft = r,
                    topRight = r,
                    bottomRight = 0f,
                    bottomLeft = 0f,
                    squircleEnabled = smooth,
                )
            },
        )
    }

    override fun equals(other: Any?): Boolean =
        other is PanelShape && other.radius == radius && other.smooth == smooth

    override fun hashCode(): Int = radius.hashCode() * 31 + smooth.hashCode()
}
