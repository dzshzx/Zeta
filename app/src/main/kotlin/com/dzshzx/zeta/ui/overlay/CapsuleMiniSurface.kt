package com.dzshzx.zeta.ui.overlay

import android.os.SystemClock
import androidx.compose.animation.core.Animatable
import androidx.compose.animation.core.FastOutSlowInEasing
import androidx.compose.animation.core.tween
import androidx.compose.foundation.background
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.State
import androidx.compose.runtime.collectAsState
import androidx.compose.runtime.remember
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.draw.drawBehind
import androidx.compose.ui.geometry.CornerRadius
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.geometry.Rect
import androidx.compose.ui.geometry.Size
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.SolidColor
import androidx.compose.ui.graphics.StrokeCap
import androidx.compose.ui.graphics.StrokeJoin
import androidx.compose.ui.graphics.drawscope.DrawScope
import androidx.compose.ui.graphics.drawscope.Stroke
import androidx.compose.ui.graphics.graphicsLayer
import androidx.compose.ui.graphics.lerp
import androidx.compose.ui.graphics.vector.ImageVector
import androidx.compose.ui.graphics.vector.addPathNodes
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.unit.dp
import androidx.compose.ui.util.lerp
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.phone.OverlayPhase
import com.dzshzx.zeta.phone.TouchMark
import com.dzshzx.zeta.phone.VirtualScreen
import com.dzshzx.zeta.ui.components.AsleepFrameAlpha
import com.dzshzx.zeta.ui.components.FrameRate
import com.dzshzx.zeta.ui.components.IndicatorPace
import com.dzshzx.zeta.ui.components.LiveFrames
import com.dzshzx.zeta.ui.components.StatusMark
import com.dzshzx.zeta.ui.components.StatusMarkSize
import com.dzshzx.zeta.ui.components.drawFrame
import com.dzshzx.zeta.ui.components.miuix.AbsoluteSquircleShape
import com.dzshzx.zeta.ui.components.miuix.SquircleShape
import com.dzshzx.zeta.ui.components.miuix.drawSquircleRect
import com.dzshzx.zeta.ui.components.miuix.floatSurface
import com.dzshzx.zeta.ui.components.rememberIndicatorClock
import kotlin.math.PI
import kotlin.math.sin
import top.yukonga.miuix.kmp.theme.MiuixTheme

/**
 * 侧边磁吸挂件（SideMini）内容：
 * - 无虚拟屏：44×44dp 正圆灵动扣，居中状态记号；
 * - 有虚拟屏：48×86dp 竖向画中画卡片（3dp 留白衬底 + 10.5dp 内画框 + 顶部 14×5dp 微型状态岛 + 实时帧与触控脉冲）。
 */
@Composable
internal fun SideMiniContent(
    phase: OverlayPhase,
    screen: VirtualScreen?,
    touch: TouchMark?,
    accent: Color,
    modifier: Modifier = Modifier,
) {
    if (screen != null) {
        SideMiniPipCard(phase, screen, touch, accent, modifier)
    } else {
        SideMiniCircleBadge(phase, accent, modifier)
    }
}

@Composable
private fun SideMiniCircleBadge(
    phase: OverlayPhase,
    accent: Color,
    modifier: Modifier = Modifier,
) {
    val size = CapsuleLayout.DOCKED_WIDTH_DP.dp
    Box(
        modifier =
            modifier.size(size, CapsuleLayout.DOCKED_HEIGHT_DP.dp).drawBehind {
                val stroke = 1.dp.toPx()
                drawCircle(
                    color = accent.copy(alpha = 0.24f),
                    radius = (minOf(this.size.width, this.size.height) - stroke) / 2f - 2.dp.toPx(),
                    style = Stroke(stroke),
                )
            },
        contentAlignment = Alignment.Center,
    ) {
        StatusMark(phaseMark(phase), StatusMarkSize.Regular)
    }
}

@Composable
private fun SideMiniPipCard(
    phase: OverlayPhase,
    screen: VirtualScreen,
    touch: TouchMark?,
    accent: Color,
    modifier: Modifier = Modifier,
) {
    LiveFrames(screen, FrameRate.Thumbnail)
    val frame = screen.frames.collectAsState()
    val asleep = screen.asleep.collectAsState()
    val pulse = remember { Animatable(0f) }
    LaunchedEffect(touch) {
        if (touch == null || !touch.isFreshTouch()) return@LaunchedEffect
        pulse.snapTo(1f)
        pulse.animateTo(0f, tween(TouchPulseMs, easing = FastOutSlowInEasing))
    }
    val colors = MiuixTheme.colorScheme
    val idleBorder = colors.onBackground.copy(alpha = 0.14f)
    Box(
        modifier =
            modifier
                .size(
                    width = CapsuleLayout.DOCKED_PIP_WIDTH_DP.dp,
                    height = CapsuleLayout.DOCKED_PIP_HEIGHT_DP.dp,
                )
                .padding(CapsuleLayout.DOCKED_PIP_PAD_DP.dp)
                .graphicsLayer {
                    val scale = 1f + 0.03f * pulse.value
                    scaleX = scale
                    scaleY = scale
                }
                .clip(PipInnerShape)
                .background(colors.secondaryContainer)
                .drawBehind {
                    drawPipFrame(frame.value, asleep)
                    drawPipTouchAndBorder(touch, pulse.value, idleBorder, accent)
                },
        contentAlignment = Alignment.TopCenter,
    ) {
        if (frame.value == null) {
            Box(Modifier.fillMaxSize(), contentAlignment = Alignment.Center) {
                StatusMark(phaseMark(phase), StatusMarkSize.Compact)
            }
        }
        PipStatusIsland(accent = accent, pulse = pulse)
    }
}

@Composable
private fun PipStatusIsland(accent: Color, pulse: Animatable<Float, *>) {
    Box(
        modifier =
            Modifier.padding(top = 3.dp)
                .size(
                    width = CapsuleLayout.DOCKED_PIP_ISLAND_WIDTH_DP.dp,
                    height = CapsuleLayout.DOCKED_PIP_ISLAND_HEIGHT_DP.dp,
                )
                .drawBehind {
                    val radius = size.height / 2f
                    drawRoundRect(
                        color = Color.Black.copy(alpha = 0.56f),
                        cornerRadius = CornerRadius(radius),
                    )
                    val glowAlpha = lerp(0.88f, 1f, pulse.value)
                    val inset = 1.dp.toPx()
                    drawRoundRect(
                        color = accent.copy(alpha = glowAlpha),
                        topLeft = Offset(inset, inset),
                        size =
                            Size(
                                (size.width - inset * 2).coerceAtLeast(0f),
                                (size.height - inset * 2).coerceAtLeast(0f),
                            ),
                        cornerRadius = CornerRadius((radius - inset).coerceAtLeast(0f)),
                    )
                },
    )
}

private fun DrawScope.drawPipFrame(current: VirtualScreen.Frame?, asleep: State<Boolean>) {
    if (current != null) {
        drawFrame(
            current,
            Rect(Offset.Zero, size),
            alpha = if (asleep.value) AsleepFrameAlpha else 1f,
            crop = true,
        )
    }
}

private fun DrawScope.drawPipTouchAndBorder(
    mark: TouchMark?,
    p: Float,
    idleBorder: Color,
    accent: Color,
) {
    if (mark != null && p > 0.02f) {
        val center = Offset(mark.endX * size.width, mark.endY * size.height)
        drawCircle(
            color = accent.copy(alpha = 0.34f * p),
            radius = lerp(3.5.dp.toPx(), 7.dp.toPx(), 1f - p),
            center = center,
        )
        drawCircle(
            color = accent.copy(alpha = 0.92f * p),
            radius = 2.6.dp.toPx(),
            center = center,
        )
        drawCircle(
            color = Color.White.copy(alpha = 0.94f * p),
            radius = 1.2.dp.toPx(),
            center = center,
        )
    }
    val stroke = 0.85.dp.toPx()
    drawSquircleRect(
        color = lerp(idleBorder, accent.copy(alpha = 0.85f), p),
        topLeft = Offset(stroke / 2f, stroke / 2f),
        size = Size(size.width - stroke, size.height - stroke),
        cornerRadius =
            (CapsuleLayout.DOCKED_PIP_INNER_CORNER_DP.dp.toPx() - stroke / 2f).coerceAtLeast(0f),
        style = Stroke(stroke),
    )
}

/** 贴物理屏边的半隐光刃耳标（20×58dp）：外侧贴屏边 0dp 直角，内侧 12dp 圆角； 居中 3×22dp 呼吸光刃，虚拟屏收到触摸时脉冲加宽至 4.2×28dp。 */
@Composable
internal fun EdgePeekBlade(
    onLeftEdge: Boolean,
    phase: OverlayPhase,
    touch: TouchMark?,
    accent: Color,
    modifier: Modifier = Modifier,
) {
    val pulse = remember { Animatable(0f) }
    LaunchedEffect(touch) {
        if (touch == null || !touch.isFreshTouch()) return@LaunchedEffect
        pulse.snapTo(1f)
        pulse.animateTo(0f, tween(TouchPulseMs, easing = FastOutSlowInEasing))
    }
    val clock =
        if (phase == OverlayPhase.RUNNING) rememberIndicatorClock(IndicatorPace.Slow) else null
    val shape = if (onLeftEdge) EdgePeekLeftShape else EdgePeekRightShape
    Box(
        modifier =
            modifier
                .size(
                    width = CapsuleLayout.EDGE_PEEK_WIDTH_DP.dp,
                    height = CapsuleLayout.EDGE_PEEK_HEIGHT_DP.dp,
                )
                .floatSurface(shape, elevation = 12.dp)
                .semantics { contentDescription = Strings.overlayEdgePeekLabel() }
                .drawBehind {
                    val p = pulse.value
                    val breath =
                        if (clock != null) {
                            (sin(
                                (clock.value % BladeBreathPeriodMs) /
                                    BladeBreathPeriodMs.toFloat() * 2f * PI.toFloat(),
                            ) + 1f) * 0.5f
                        } else {
                            0.55f
                        }
                    val bladeW =
                        lerp(
                            CapsuleLayout.EDGE_PEEK_BLADE_WIDTH_DP.dp.toPx(),
                            CapsuleLayout.EDGE_PEEK_BLADE_ACTIVE_WIDTH_DP.dp.toPx(),
                            p,
                        )
                    val bladeH =
                        lerp(
                            CapsuleLayout.EDGE_PEEK_BLADE_HEIGHT_DP.dp.toPx(),
                            CapsuleLayout.EDGE_PEEK_BLADE_ACTIVE_HEIGHT_DP.dp.toPx(),
                            p,
                        )
                    val left = (size.width - bladeW) / 2f
                    val top = (size.height - bladeH) / 2f
                    val radius = bladeW / 2f
                    if (p > 0.02f || breath > 0.1f) {
                        val glowPad = lerp(1.5.dp.toPx(), 3.2.dp.toPx(), p)
                        val glowAlpha = lerp(0.10f + 0.14f * breath, 0.38f, p)
                        drawRoundRect(
                            color = accent.copy(alpha = glowAlpha),
                            topLeft = Offset(left - glowPad, top - glowPad),
                            size = Size(bladeW + glowPad * 2f, bladeH + glowPad * 2f),
                            cornerRadius = CornerRadius(radius + glowPad),
                        )
                    }
                    val bladeAlpha = lerp(0.58f + 0.36f * breath, 1f, p)
                    drawRoundRect(
                        color = accent.copy(alpha = bladeAlpha),
                        topLeft = Offset(left, top),
                        size = Size(bladeW, bladeH),
                        cornerRadius = CornerRadius(radius),
                    )
                    val coreW = bladeW * 0.42f
                    val coreH = bladeH * 0.56f
                    drawRoundRect(
                        color = Color.White.copy(alpha = lerp(0.32f, 0.78f, p)),
                        topLeft = Offset((size.width - coreW) / 2f, (size.height - coreH) / 2f),
                        size = Size(coreW, coreH),
                        cornerRadius = CornerRadius(coreW / 2f),
                    )
                },
    )
}

/** “贴边收起”按钮图标（24×24，右向箭头收至竖边光刃，与 ZetaIcons 描边 1.7 圆头风格一致）。 */
internal val EdgePeekActionIcon: ImageVector by lazy {
    ImageVector.Builder(
            defaultWidth = 24.dp,
            defaultHeight = 24.dp,
            viewportWidth = 24f,
            viewportHeight = 24f,
        )
        .apply {
            addPath(
                addPathNodes("M3.5 12h11M11 8.4l3.6 3.6-3.6 3.6M19.5 5.2v13.6"),
                stroke = SolidColor(Color.Black),
                strokeLineWidth = 1.7f,
                strokeLineCap = StrokeCap.Round,
                strokeLineJoin = StrokeJoin.Round,
            )
        }
        .build()
}

private fun TouchMark.isFreshTouch() = SystemClock.uptimeMillis() - at < FreshTouchMs

private const val FreshTouchMs = 800L
private const val TouchPulseMs = 420
private const val BladeBreathPeriodMs = 2_400L

private val PipInnerShape = SquircleShape(CapsuleLayout.DOCKED_PIP_INNER_CORNER_DP.dp)

private val EdgePeekLeftShape =
    AbsoluteSquircleShape(
        topLeft = 0.dp,
        topRight = CapsuleLayout.EDGE_PEEK_CORNER_DP.dp,
        bottomRight = CapsuleLayout.EDGE_PEEK_CORNER_DP.dp,
        bottomLeft = 0.dp,
    )

private val EdgePeekRightShape =
    AbsoluteSquircleShape(
        topLeft = CapsuleLayout.EDGE_PEEK_CORNER_DP.dp,
        topRight = 0.dp,
        bottomRight = 0.dp,
        bottomLeft = CapsuleLayout.EDGE_PEEK_CORNER_DP.dp,
    )
