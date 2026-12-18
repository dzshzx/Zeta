package com.dzshzx.zeta.ui.overlay

import android.graphics.Bitmap
import android.os.SystemClock
import android.view.View
import androidx.compose.animation.core.Animatable
import androidx.compose.animation.core.FastOutSlowInEasing
import androidx.compose.animation.core.LinearEasing
import androidx.compose.animation.core.Spring
import androidx.compose.animation.core.spring
import androidx.compose.animation.core.tween
import androidx.compose.foundation.Canvas
import androidx.compose.foundation.background
import androidx.compose.foundation.gestures.awaitEachGesture
import androidx.compose.foundation.gestures.awaitFirstDown
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.State
import androidx.compose.runtime.derivedStateOf
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberUpdatedState
import androidx.compose.runtime.setValue
import androidx.compose.runtime.snapshotFlow
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.draw.drawBehind
import androidx.compose.ui.draw.drawWithContent
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.geometry.Rect
import androidx.compose.ui.geometry.Size
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.Path
import androidx.compose.ui.graphics.StrokeCap
import androidx.compose.ui.graphics.drawscope.DrawScope
import androidx.compose.ui.graphics.drawscope.Stroke
import androidx.compose.ui.graphics.drawscope.clipPath
import androidx.compose.ui.graphics.graphicsLayer
import androidx.compose.ui.graphics.lerp
import androidx.compose.ui.input.pointer.AwaitPointerEventScope
import androidx.compose.ui.input.pointer.PointerInputChange
import androidx.compose.ui.input.pointer.PointerInputScope
import androidx.compose.ui.input.pointer.pointerInput
import androidx.compose.ui.layout.LayoutCoordinates
import androidx.compose.ui.layout.boundsInRoot
import androidx.compose.ui.layout.onGloballyPositioned
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.platform.LocalView
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.dp
import androidx.compose.ui.util.lerp
import androidx.lifecycle.Lifecycle
import androidx.lifecycle.compose.collectAsStateWithLifecycle
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.phone.OverlayFocus
import com.dzshzx.zeta.phone.TouchMark
import com.dzshzx.zeta.phone.VirtualScreen
import com.dzshzx.zeta.ui.components.AsleepFrameAlpha
import com.dzshzx.zeta.ui.components.FrameRate
import com.dzshzx.zeta.ui.components.LiveFrames
import com.dzshzx.zeta.ui.components.ZetaFontWeight
import com.dzshzx.zeta.ui.components.drawFrame
import com.dzshzx.zeta.ui.components.fill8
import com.dzshzx.zeta.ui.components.miuix.ActionPill
import com.dzshzx.zeta.ui.components.miuix.SquircleShape
import com.dzshzx.zeta.ui.components.miuix.ZetaCorner
import com.dzshzx.zeta.ui.components.miuix.drawSquircleRect
import kotlin.math.hypot
import kotlinx.coroutines.delay
import kotlinx.coroutines.flow.first
import kotlinx.coroutines.launch
import top.yukonga.miuix.kmp.basic.Text
import top.yukonga.miuix.kmp.squircle.addSquircleRect
import top.yukonga.miuix.kmp.theme.Colors
import top.yukonga.miuix.kmp.theme.MiuixTheme

internal class ThumbnailFeed(
    val frame: State<VirtualScreen.Frame?>,
    val asleep: State<Boolean>,
)

internal fun thumbnailIdleBorder(colors: Colors): Color = colors.onBackground.copy(alpha = 0.14f)

@Composable
internal fun MicroLens(
    thumbnail: ThumbnailFeed,
    touch: TouchMark?,
    accent: State<Color>,
) {
    val pulse = rememberTouchPulse(touch)
    val colors = MiuixTheme.colorScheme
    val idleBorder = thumbnailIdleBorder(colors)
    Box(
        modifier =
            Modifier.size(width = MicroLensWidth, height = 32.dp)
                .graphicsLayer {
                    val scale = 1f + 0.06f * pulse.value
                    scaleX = scale
                    scaleY = scale
                }
                .drawBehind { drawLensGlow(pulse.value, accent.value) }
                .clip(LensShape)
                .background(colors.secondaryContainer)
                .drawBehind {
                    val current = thumbnail.frame.value
                    if (current != null) {
                        drawThumbnailFrame(current, thumbnail.asleep.value)
                    } else {
                        drawCircle(
                            color = accent.value.copy(alpha = 0.55f),
                            radius = 2.dp.toPx(),
                            center = center,
                        )
                    }
                }
                .drawBehind {
                    val p = pulse.value
                    val accentColor = accent.value
                    if (touch != null && p > 0.02f) {
                        drawCircle(
                            accentColor.copy(alpha = 0.85f * p),
                            2.2.dp.toPx(),
                            Offset(touch.endX * size.width, touch.endY * size.height),
                        )
                    }
                    drawThumbnailBorder(LensCorner, p, idleBorder, accentColor, activeAlpha = 0.78f)
                },
    )
}

private fun DrawScope.drawLensGlow(p: Float, accent: Color) {
    if (p <= 0.01f) return
    drawGlowLayer(3.dp, 0.16f, p, accent)
    drawGlowLayer(1.5.dp, 0.3f, p, accent)
}

private fun DrawScope.drawGlowLayer(
    spread: Dp,
    alpha: Float,
    p: Float,
    accent: Color,
) {
    val s = spread.toPx() * p
    drawSquircleRect(
        color = accent.copy(alpha = alpha * p),
        topLeft = Offset(-s, -s),
        size = Size(size.width + 2 * s, size.height + 2 * s),
        cornerRadius = LensCorner.toPx() + s,
    )
}

internal fun DrawScope.drawThumbnailFrame(
    frame: VirtualScreen.Frame?,
    asleep: Boolean,
) {
    if (frame != null) {
        drawFrame(
            frame,
            Rect(Offset.Zero, size),
            alpha = if (asleep) AsleepFrameAlpha else 1f,
            crop = true,
        )
    }
}

internal fun DrawScope.drawThumbnailBorder(
    corner: Dp,
    pulse: Float,
    idleBorder: Color,
    accent: Color,
    activeAlpha: Float,
) {
    val stroke = 0.85.dp.toPx()
    drawSquircleRect(
        color = lerp(idleBorder, accent.copy(alpha = activeAlpha), pulse),
        topLeft = Offset(stroke / 2f, stroke / 2f),
        size = Size(size.width - stroke, size.height - stroke),
        cornerRadius = (corner.toPx() - stroke / 2f).coerceAtLeast(0f),
        style = Stroke(stroke),
    )
}

@Composable
internal fun AgentDisplayStage(
    focus: OverlayFocus,
    screen: VirtualScreen,
    canvas: StageSize,
    touch: TouchMark?,
    accent: State<Color>,
    onTakeOver: () -> Unit,
    onFullscreen: (Rect, VirtualScreen.Frame?) -> Unit,
) {
    LiveFrames(screen, FrameRate.Live, keepAwake = true)
    val frame = screen.frames.collectAsStateWithLifecycle(minActiveState = Lifecycle.State.STARTED)
    val hasFrame by remember { derivedStateOf { frame.value != null } }
    val colors = MiuixTheme.colorScheme
    val phase = focus.phase
    val held = phase.held
    val view = LocalView.current
    val placement = remember { arrayOfNulls<LayoutCoordinates>(1) }
    val currentFocus by rememberUpdatedState(focus)
    val takeOver by rememberUpdatedState(onTakeOver)
    val idleLabel = focus.appName?.takeIf { it.isNotBlank() } ?: Strings.overlayStageCanvas()

    Column(
        modifier =
            Modifier.fillMaxWidth()
                .padding(horizontal = CapsuleLayout.STAGE_FRAME_PADDING_DP.dp, vertical = 4.dp),
        horizontalAlignment = Alignment.CenterHorizontally,
    ) {
        Box(
            modifier =
                Modifier.size(canvas.width.dp, canvas.height.dp)
                    .onGloballyPositioned { placement[0] = it }
                    .clip(StageCanvasShape)
                    .background(colors.secondaryContainer)
                    .pointerInput(screen) { forwardTouches({ currentFocus }, { takeOver() }) }
                    .drawWithContent {
                        frame.value?.let { drawFrame(it, Rect(Offset.Zero, size)) }
                        drawContent()
                        val stroke = (if (held) 1.dp else 0.75.dp).toPx()
                        drawSquircleRect(
                            color = if (held) accent.value.copy(alpha = 0.55f) else colors.fill8,
                            topLeft = Offset(stroke / 2f, stroke / 2f),
                            size = Size(size.width - stroke, size.height - stroke),
                            cornerRadius =
                                (StageCanvasCorner.toPx() - stroke / 2f).coerceAtLeast(0f),
                            style = Stroke(stroke),
                        )
                    },
            contentAlignment = Alignment.Center,
        ) {
            if (!hasFrame) {
                Text(
                    text = idleLabel,
                    color = colors.onBackgroundVariant.copy(alpha = 0.6f),
                    style = MiuixTheme.textStyles.footnote2,
                )
            }
            TouchEffect(touch, accent)
        }

        Spacer(Modifier.height(10.dp))

        StageControls(focus, hasFrame, onTakeOver) {
            openFullscreen(placement[0], view, frame.value, onFullscreen)
        }
    }
}

@Composable
private fun StageControls(
    focus: OverlayFocus,
    hasFrame: Boolean,
    onTakeOver: () -> Unit,
    onFullscreen: () -> Unit,
) {
    val phase = focus.phase
    val held = phase.held
    Row(
        modifier = Modifier.fillMaxWidth().padding(horizontal = 2.dp),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        val label =
            focus.appName?.takeIf { it.isNotBlank() }
                ?: Strings.overlayStageCanvas().takeIf { hasFrame }
        if (label != null) {
            Text(
                text = label,
                color = MiuixTheme.colorScheme.onSurfaceVariantSummary,
                style = MiuixTheme.textStyles.footnote2,
                fontWeight = ZetaFontWeight.Label,
                maxLines = 1,
                overflow = TextOverflow.Ellipsis,
                modifier = Modifier.weight(1f),
            )
        } else {
            Spacer(Modifier.weight(1f))
        }
        Spacer(Modifier.width(8.dp))
        // 暂停/接管态下移除「接管」入口时，「全屏」由左侧 weight(1f) 固定锚定右侧不跳位，同时避免出现重复操作按钮。
        if (!held) {
            ActionPill(text = Strings.overlayTakeOver(), onClick = onTakeOver)
            Spacer(Modifier.width(6.dp))
        }
        ActionPill(text = Strings.overlayFullscreen(), onClick = onFullscreen)
    }
}

private fun openFullscreen(
    coordinates: LayoutCoordinates?,
    view: View,
    frame: VirtualScreen.Frame?,
    onFullscreen: (Rect, VirtualScreen.Frame?) -> Unit,
) {
    val placed = coordinates?.takeIf { it.isAttached } ?: return
    val location = IntArray(2).also(view::getLocationOnScreen)
    onFullscreen(
        placed.boundsInRoot().translate(location[0].toFloat(), location[1].toFloat()),
        frame,
    )
}

private suspend fun PointerInputScope.forwardTouches(
    focus: () -> OverlayFocus,
    takeOver: () -> Unit,
) {
    val slop = viewConfiguration.touchSlop
    val longPressMs = viewConfiguration.longPressTimeoutMillis
    awaitEachGesture {
        val down = awaitFirstDown(requireUnconsumed = false)
        down.consume()
        val start = down.position
        val downAt = SystemClock.uptimeMillis()
        val (last, dragged) = followStroke(down, slop)
        val w = size.width.toFloat().coerceAtLeast(1f)
        val h = size.height.toFloat().coerceAtLeast(1f)
        val elapsed = (SystemClock.uptimeMillis() - downAt).toInt()
        takeOver()
        if (dragged) {
            focus()
                .userSwipe(
                    (start.x / w).coerceIn(0f, 1f),
                    (start.y / h).coerceIn(0f, 1f),
                    (last.x / w).coerceIn(0f, 1f),
                    (last.y / h).coerceIn(0f, 1f),
                    elapsed.coerceIn(180, 900),
                )
        } else {
            focus()
                .userTap(
                    (last.x / w).coerceIn(0f, 1f),
                    (last.y / h).coerceIn(0f, 1f),
                    elapsed >= longPressMs,
                )
        }
    }
}

private suspend fun AwaitPointerEventScope.followStroke(
    down: PointerInputChange,
    slop: Float,
): Pair<Offset, Boolean> {
    val start = down.position
    var last = start
    var dragged = false
    do {
        val event = awaitPointerEvent()
        val change = event.changes.firstOrNull { it.id == down.id } ?: event.changes.firstOrNull()
        if (change != null) {
            last = change.position
            if (hypot(last.x - start.x, last.y - start.y) > slop) dragged = true
            change.consume()
        }
    } while (event.changes.any { it.pressed })
    return last to dragged
}

@Composable
private fun TouchEffect(mark: TouchMark?, accent: State<Color>) {
    if (mark == null) return
    val progress = remember(mark) { Animatable(if (mark.isFreshTouch()) 0f else 1f) }
    LaunchedEffect(mark) {
        progress.animateTo(
            1f,
            tween(
                touchEffectMs(mark),
                easing = if (mark.swipe) LinearEasing else FastOutSlowInEasing,
            ),
        )
    }
    Canvas(Modifier.fillMaxSize()) {
        val p = progress.value
        if (p >= 0.99f) return@Canvas
        val accentColor = accent.value
        if (!mark.swipe) drawTapRipple(mark, p, accentColor)
        else drawSwipeTrail(mark, p, accentColor)
    }
}

private fun touchEffectMs(mark: TouchMark): Int =
    when {
        mark.swipe -> SwipeEffectMs
        mark.longPress -> 540
        else -> 380
    }

private fun DrawScope.drawTapRipple(mark: TouchMark, p: Float, accent: Color) {
    val center = Offset(mark.x * size.width, mark.y * size.height)
    val radius = lerp(3.5.dp.toPx(), (if (mark.longPress) 20.dp else 15.dp).toPx(), p)
    val fade = (1f - p).coerceIn(0f, 1f)
    drawCircle(accent.copy(alpha = 0.18f * fade), radius, center)
    drawCircle(
        accent.copy(alpha = 0.88f * fade),
        radius,
        center,
        style = Stroke(1.6.dp.toPx()),
    )
    drawCircle(accent.copy(alpha = 0.92f * (1f - p * 0.7f)), 2.8.dp.toPx(), center)
}

private fun DrawScope.drawSwipeTrail(mark: TouchMark, p: Float, accent: Color) {
    val start = Offset(mark.x * size.width, mark.y * size.height)
    val head =
        Offset(
            lerp(start.x, mark.endX * size.width, p),
            lerp(start.y, mark.endY * size.height, p),
        )
    val fade = if (p < 0.75f) 1f else (1f - (p - 0.75f) / 0.25f).coerceIn(0f, 1f)
    drawLine(accent.copy(alpha = 0.55f * fade), start, head, 2.2.dp.toPx(), StrokeCap.Round)
    drawCircle(accent.copy(alpha = 0.9f * fade), 4.2.dp.toPx(), head)
    drawCircle(
        accent.copy(alpha = 0.36f * fade),
        8.5.dp.toPx(),
        head,
        style = Stroke(1.2.dp.toPx()),
    )
}

@Composable
internal fun MaterializeOverlay(
    screen: VirtualScreen,
    initial: VirtualScreen.Frame?,
    from: Rect,
    endCornerPx: Float,
    onFull: () -> Unit,
    onDone: () -> Unit,
) {
    var still by remember { mutableStateOf<VirtualScreen.Frame?>(null) }
    val live =
        if (still == null) {
            LiveFrames(screen, FrameRate.Live, keepAwake = true)
            screen.frames.collectAsStateWithLifecycle(minActiveState = Lifecycle.State.STARTED)
        } else {
            null
        }
    val latestLive by rememberUpdatedState(live)
    val latestInitial by rememberUpdatedState(initial)
    val latestOnFull by rememberUpdatedState(onFull)
    val latestOnDone by rememberUpdatedState(onDone)
    val progress = remember { Animatable(0f) }
    val fade = remember { Animatable(1f) }
    val startCorner = with(LocalDensity.current) { StageCanvasCorner.toPx() }
    val frameOutline = remember { Path() }
    LaunchedEffect(Unit) {
        val grow = launch { progress.animateTo(1f, spring(0.88f, Spring.StiffnessMediumLow)) }
        snapshotFlow { progress.value }.first { it >= 0.97f }
        still = (latestLive?.value ?: latestInitial)?.let(::freeze)
        latestOnFull()
        delay(HandoffHoldMs)
        grow.join()
        fade.animateTo(0f, tween(220))
        latestOnDone()
    }
    Canvas(Modifier.fillMaxSize()) {
        val frame = still ?: live?.value ?: initial ?: return@Canvas
        val p = progress.value
        val rect =
            Rect(
                lerp(from.left, 0f, p),
                lerp(from.top, 0f, p),
                lerp(from.right, size.width, p),
                lerp(from.bottom, size.height, p),
            )
        val corner = lerp(startCorner, endCornerPx, p.coerceIn(0f, 1f))
        frameOutline.rewind()
        frameOutline.addSquircleRect(rect.width, rect.height, corner)
        frameOutline.translate(rect.topLeft)
        clipPath(frameOutline) {
            drawFrame(frame, rect, alpha = fade.value)
        }
    }
}

private fun freeze(frame: VirtualScreen.Frame): VirtualScreen.Frame = runCatching {
    val bitmap = Bitmap.createBitmap(frame.bitmap, 0, 0, frame.width, frame.height)
    VirtualScreen.Frame(bitmap, bitmap.width, bitmap.height, frame.sequence)
}
    .getOrDefault(frame)

internal fun TouchMark.isFreshTouch(): Boolean = SystemClock.uptimeMillis() - at < FreshTouchMs

@Composable
internal fun rememberTouchPulse(touch: TouchMark?): State<Float> {
    val pulse = remember { Animatable(0f) }
    LaunchedEffect(touch) {
        if (touch == null || !touch.isFreshTouch()) {
            pulse.snapTo(0f)
            return@LaunchedEffect
        }
        pulse.snapTo(1f)
        pulse.animateTo(0f, tween(TouchPulseMs, easing = FastOutSlowInEasing))
    }
    return pulse.asState()
}

private const val FreshTouchMs = 800L
private const val TouchPulseMs = 420

/** 滑动光效的默认时长（Claude 的滑动时长不随触摸一起给）。 */
private const val SwipeEffectMs = 420

private const val HandoffHoldMs = 450L

internal val MicroLensWidth = 18.dp
private val LensCorner = ZetaCorner.Compact
private val LensShape = SquircleShape(LensCorner)
private val StageCanvasCorner = 18.dp
private val StageCanvasShape = SquircleShape(StageCanvasCorner)
