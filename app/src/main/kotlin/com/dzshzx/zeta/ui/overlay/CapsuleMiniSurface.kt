package com.dzshzx.zeta.ui.overlay

import androidx.compose.foundation.background
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.shape.AbsoluteRoundedCornerShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.runtime.Composable
import androidx.compose.runtime.State
import androidx.compose.runtime.derivedStateOf
import androidx.compose.runtime.getValue
import androidx.compose.runtime.remember
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.draw.drawBehind
import androidx.compose.ui.geometry.CornerRadius
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.geometry.Size
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.StrokeCap
import androidx.compose.ui.graphics.drawscope.DrawScope
import androidx.compose.ui.graphics.drawscope.Stroke
import androidx.compose.ui.graphics.graphicsLayer
import androidx.compose.ui.layout.boundsInRoot
import androidx.compose.ui.layout.onGloballyPositioned
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.unit.dp
import androidx.compose.ui.util.lerp
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.phone.OverlayPhase
import com.dzshzx.zeta.phone.TouchMark
import com.dzshzx.zeta.ui.components.IndicatorPace
import com.dzshzx.zeta.ui.components.StatusMark
import com.dzshzx.zeta.ui.components.StatusMarkSize
import com.dzshzx.zeta.ui.components.ZetaElevation
import com.dzshzx.zeta.ui.components.ZetaStroke
import com.dzshzx.zeta.ui.components.miuix.floatSurface
import com.dzshzx.zeta.ui.components.pingPong
import com.dzshzx.zeta.ui.components.rememberIndicatorClock
import kotlin.math.roundToInt
import top.yukonga.miuix.kmp.theme.MiuixTheme

/**
 * 侧边磁吸挂件（SideMini）内容：
 * - 无虚拟屏：44×44dp 正圆灵动扣，居中状态记号；
 * - 有虚拟屏：48×86dp 竖向画中画卡片（3dp 留白衬底 + 10.5dp 内画框 + 顶部 14×5dp 微型状态岛 + 实时帧与触控脉冲）。
 */
@Composable
internal fun SideMiniContent(
    phase: OverlayPhase,
    thumbnail: ThumbnailFeed?,
    touch: TouchMark?,
    accent: State<Color>,
    modifier: Modifier = Modifier,
    onBoundsChanged: ((left: Int, top: Int, right: Int, bottom: Int) -> Unit)? = null,
) {
    val positioned =
        if (onBoundsChanged != null) {
            modifier.onGloballyPositioned { coords ->
                if (!coords.isAttached) return@onGloballyPositioned
                val r = coords.boundsInRoot()
                onBoundsChanged(
                    r.left.roundToInt(),
                    r.top.roundToInt(),
                    r.right.roundToInt(),
                    r.bottom.roundToInt(),
                )
            }
        } else {
            modifier
        }
    if (thumbnail != null) {
        SideMiniPipCard(phase, thumbnail, touch, accent, positioned)
    } else {
        SideMiniCircleBadge(phase, accent, positioned)
    }
}

@Composable
private fun SideMiniCircleBadge(
    phase: OverlayPhase,
    accent: State<Color>,
    modifier: Modifier = Modifier,
) {
    val size = CapsuleLayout.DOCKED_WIDTH_DP.dp
    Box(
        modifier =
            modifier.size(size, CapsuleLayout.DOCKED_HEIGHT_DP.dp).drawBehind {
                val stroke = 1.dp.toPx()
                drawCircle(
                    color = accent.value.copy(alpha = 0.24f),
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
    thumbnail: ThumbnailFeed,
    touch: TouchMark?,
    accent: State<Color>,
    modifier: Modifier = Modifier,
) {
    val hasFrame by remember(thumbnail) { derivedStateOf { thumbnail.frame.value != null } }
    val pulse = rememberTouchPulse(touch)
    val colors = MiuixTheme.colorScheme
    val idleBorder = thumbnailIdleBorder(colors)
    Box(
        modifier =
            modifier
                .size(
                    width = CapsuleLayout.DOCKED_PIP_WIDTH_DP.dp,
                    height = CapsuleLayout.DOCKED_PIP_HEIGHT_DP.dp,
                )
                .padding(CapsuleLayout.DOCKED_PIP_PAD_DP.dp)
                .semantics(mergeDescendants = true) {
                    if (hasFrame) contentDescription = Strings.overlaySideMiniPreview()
                }
                .graphicsLayer {
                    val scale = 1f + 0.03f * pulse.value
                    scaleX = scale
                    scaleY = scale
                }
                .clip(PipInnerShape)
                .background(colors.secondaryContainer)
                .drawBehind {
                    drawThumbnailFrame(
                        frame = thumbnail.frame.value,
                        asleep = thumbnail.asleep.value,
                        held = phase.held,
                    )
                }
                .drawBehind {
                    val p = pulse.value
                    val accentColor = accent.value
                    drawPipTouch(touch, p, accentColor)
                    drawThumbnailBorder(
                        corner = CapsuleLayout.DOCKED_PIP_INNER_CORNER_DP.dp,
                        pulse = if (phase.held) maxOf(p, 0.55f) else p,
                        idleBorder = idleBorder,
                        accent = accentColor,
                        activeAlpha = 0.85f,
                    )
                },
        contentAlignment = Alignment.TopCenter,
    ) {
        if (!hasFrame) {
            Box(Modifier.fillMaxSize(), contentAlignment = Alignment.Center) {
                StatusMark(phaseMark(phase), StatusMarkSize.Compact)
            }
        }
        PipStatusIsland(accent = accent, pulse = pulse, held = phase.held)
    }
}

@Composable
private fun PipStatusIsland(accent: State<Color>, pulse: State<Float>, held: Boolean) {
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
                    if (held) {
                        // 暂停或接管态显示宽条，视觉显著区别于运行圆点
                        drawRoundRect(
                            color = accent.value.copy(alpha = glowAlpha),
                            topLeft = Offset(inset, inset),
                            size =
                                Size(
                                    (size.width - inset * 2).coerceAtLeast(0f),
                                    (size.height - inset * 2).coerceAtLeast(0f),
                                ),
                            cornerRadius = CornerRadius((radius - inset).coerceAtLeast(0f)),
                        )
                    } else {
                        // 运行态居中圆点，触控时轻微脉冲
                        val dotRadius =
                            ((size.height - inset * 2) / 2f).coerceAtLeast(1f) *
                                lerp(1f, 1.22f, pulse.value)
                        drawCircle(
                            color = accent.value.copy(alpha = glowAlpha),
                            radius = dotRadius,
                            center = center,
                        )
                    }
                },
    )
}

private fun DrawScope.drawPipTouch(mark: TouchMark?, p: Float, accent: Color) {
    if (mark == null || p <= 0.02f) return
    val head =
        if (mark.swipe || mark.isScrollAction) {
            val progress = (1f - p).coerceIn(0f, 1f)
            val start = Offset(mark.x * size.width, mark.y * size.height)
            val end = Offset(mark.endX * size.width, mark.endY * size.height)
            val cur = Offset(lerp(start.x, end.x, progress), lerp(start.y, end.y, progress))
            drawLine(
                color = accent.copy(alpha = 0.65f * p),
                start = start,
                end = cur,
                strokeWidth = ZetaStroke.AccentBar.dp.toPx(),
                cap = StrokeCap.Round,
            )
            cur
        } else {
            Offset(mark.endX * size.width, mark.endY * size.height)
        }
    drawCircle(
        color = accent.copy(alpha = 0.34f * p),
        radius = lerp(3.5.dp.toPx(), 7.dp.toPx(), 1f - p),
        center = head,
    )
    drawCircle(
        color = accent.copy(alpha = 0.92f * p),
        radius = 2.6.dp.toPx(),
        center = head,
    )
    drawCircle(
        color = Color.White.copy(alpha = 0.94f * p),
        radius = 1.2.dp.toPx(),
        center = head,
    )
}

internal const val EdgePeekBladeVisualTag = "edge-peek-blade-visual"

/** 贴物理屏边的半隐光刃耳标（20×58dp）：外侧贴屏边 0dp 直角，内侧 12dp 圆角； 居中 3×22dp 呼吸光刃，虚拟屏收到触摸时脉冲加宽至 4.2×28dp。 */
@Composable
internal fun EdgePeekBlade(
    onLeftEdge: Boolean,
    breathing: Boolean,
    touch: TouchMark?,
    accent: State<Color>,
    modifier: Modifier = Modifier,
) {
    val pulse = rememberTouchPulse(touch)
    val clock = if (breathing) rememberIndicatorClock(IndicatorPace.Slow) else null
    val shape = if (onLeftEdge) EdgePeekLeftShape else EdgePeekRightShape
    Box(
        modifier =
            modifier
                .testTag(EdgePeekBladeVisualTag)
                .size(
                    width = CapsuleLayout.EDGE_PEEK_WIDTH_DP.dp,
                    height = CapsuleLayout.EDGE_PEEK_HEIGHT_DP.dp,
                )
                .floatSurface(shape, elevation = ZetaElevation.Menu)
                .drawBehind {
                    val p = pulse.value
                    val accentColor = accent.value
                    val breath =
                        if (clock != null) pingPong(clock.value, BladeBreathHalfMs, 0f, 1f)
                        else 0.55f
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
                            color = accentColor.copy(alpha = glowAlpha),
                            topLeft = Offset(left - glowPad, top - glowPad),
                            size = Size(bladeW + glowPad * 2f, bladeH + glowPad * 2f),
                            cornerRadius = CornerRadius(radius + glowPad),
                        )
                    }
                    val bladeAlpha = lerp(0.58f + 0.36f * breath, 1f, p)
                    drawRoundRect(
                        color = accentColor.copy(alpha = bladeAlpha),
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

private const val BladeBreathHalfMs = 1_200

private val PipInnerShape = RoundedCornerShape(CapsuleLayout.DOCKED_PIP_INNER_CORNER_DP.dp)

private val EdgePeekLeftShape =
    AbsoluteRoundedCornerShape(
        topLeft = 0.dp,
        topRight = CapsuleLayout.EDGE_PEEK_CORNER_DP.dp,
        bottomRight = CapsuleLayout.EDGE_PEEK_CORNER_DP.dp,
        bottomLeft = 0.dp,
    )

private val EdgePeekRightShape =
    AbsoluteRoundedCornerShape(
        topLeft = CapsuleLayout.EDGE_PEEK_CORNER_DP.dp,
        topRight = 0.dp,
        bottomRight = 0.dp,
        bottomLeft = CapsuleLayout.EDGE_PEEK_CORNER_DP.dp,
    )
