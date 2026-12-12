package com.dzshzx.zeta.assistant

import androidx.compose.animation.core.Animatable
import androidx.compose.animation.core.CubicBezierEasing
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
import androidx.compose.ui.graphics.Color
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
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.dp
import com.dzshzx.zeta.ui.components.isDark
import kotlinx.coroutines.coroutineScope
import kotlinx.coroutines.launch
import top.yukonga.miuix.kmp.anim.folmeSpring
import top.yukonga.miuix.kmp.theme.MiuixTheme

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

@Composable
@ReadOnlyComposable
internal fun assistantPalette(): AssistantPalette =
    if (MiuixTheme.colorScheme.isDark) AssistantPalette.Dark else AssistantPalette.Light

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
                drawOutline(outline, palette.outline, style = stroke)
            }
        }
        .clip(shape)
}

internal val EmphasizedEasing = CubicBezierEasing(0.2f, 0f, 0f, 1f)

internal val ExitEasing = CubicBezierEasing(0.3f, 0f, 1f, 1f)

private val PressDownSpring = folmeSpring<Float>(damping = 1f, response = 0.25f)
private val PressUpSpring = folmeSpring<Float>(damping = 0.45f, response = 0.5f)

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
                    launch { scale.animateTo(target, PressDownSpring) }
                    waitForUpOrCancellation()
                    launch { scale.animateTo(1f, PressUpSpring) }
                }
            }
        }
}

@Composable
internal fun SendArrow(color: () -> Color, modifier: Modifier = Modifier) {
    Canvas(modifier = modifier.size(19.dp)) {
        val unit = size.minDimension / ArrowGrid
        val ink = color()
        val stroke = Stroke(width = 2.25f * unit, cap = StrokeCap.Round, join = StrokeJoin.Round)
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
