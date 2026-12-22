package com.dzshzx.zeta.ui.overlay

import android.graphics.Bitmap
import android.os.SystemClock
import android.view.View
import androidx.compose.animation.core.Animatable
import androidx.compose.foundation.Canvas
import androidx.compose.foundation.background
import androidx.compose.foundation.clickable
import androidx.compose.foundation.gestures.awaitEachGesture
import androidx.compose.foundation.gestures.awaitFirstDown
import androidx.compose.foundation.interaction.MutableInteractionSource
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.requiredSize
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.State
import androidx.compose.runtime.derivedStateOf
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableLongStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberUpdatedState
import androidx.compose.runtime.setValue
import androidx.compose.runtime.snapshotFlow
import androidx.compose.runtime.withFrameNanos
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.draw.drawBehind
import androidx.compose.ui.draw.drawWithContent
import androidx.compose.ui.geometry.CornerRadius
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
import androidx.compose.ui.layout.layout
import androidx.compose.ui.layout.onGloballyPositioned
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.platform.LocalView
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.role
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.Constraints
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.dp
import androidx.compose.ui.util.lerp
import androidx.lifecycle.Lifecycle
import androidx.lifecycle.compose.LocalLifecycleOwner
import androidx.lifecycle.compose.collectAsStateWithLifecycle
import androidx.lifecycle.compose.currentStateAsState
import androidx.lifecycle.repeatOnLifecycle
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.phone.GestureMotionSpec
import com.dzshzx.zeta.phone.OverlayFocus
import com.dzshzx.zeta.phone.OverlayPhase
import com.dzshzx.zeta.phone.TouchMark
import com.dzshzx.zeta.phone.VirtualScreen
import com.dzshzx.zeta.phone.isActiveAt
import com.dzshzx.zeta.ui.components.AsleepFrameAlpha
import com.dzshzx.zeta.ui.components.FrameRate
import com.dzshzx.zeta.ui.components.LiveFrames
import com.dzshzx.zeta.ui.components.PausedAsleepFrameAlpha
import com.dzshzx.zeta.ui.components.ZetaFontWeight
import com.dzshzx.zeta.ui.components.ZetaMotion
import com.dzshzx.zeta.ui.components.drawFrame
import com.dzshzx.zeta.ui.components.fill8
import com.dzshzx.zeta.ui.components.miuix.ZetaCorner
import com.dzshzx.zeta.ui.components.scaledDelay
import com.dzshzx.zeta.ui.components.tonalFill
import kotlin.math.hypot
import kotlinx.coroutines.flow.first
import kotlinx.coroutines.isActive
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
    onHandoff: ((Rect, VirtualScreen.Frame?) -> Unit)? = null,
) {
    val pulse = rememberTouchPulse(touch)
    val colors = MiuixTheme.colorScheme
    val idleBorder = thumbnailIdleBorder(colors)
    val view = LocalView.current
    val placement = remember { arrayOfNulls<LayoutCoordinates>(1) }
    val currentHandoff by rememberUpdatedState(onHandoff)
    val handoffLabel = Strings.overlayOpenScreen()
    Box(
        modifier = Modifier.size(width = MicroLensWidth, height = 32.dp),
        contentAlignment = Alignment.Center,
    ) {
        Box(
            modifier =
                Modifier.fillMaxSize()
                    .onGloballyPositioned { placement[0] = it }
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
                        drawThumbnailBorder(
                            LensCorner,
                            p,
                            idleBorder,
                            accentColor,
                            activeAlpha = 0.78f,
                        )
                    },
        )
        if (currentHandoff != null) {
            Box(
                modifier =
                    Modifier.requiredSize(48.dp)
                        .semantics {
                            contentDescription = handoffLabel
                            role = Role.Button
                        }
                        .clickable(
                            interactionSource = remember { MutableInteractionSource() },
                            indication = null,
                            onClickLabel = handoffLabel,
                            role = Role.Button,
                        ) {
                            val cb = currentHandoff ?: return@clickable
                            openFullscreen(placement[0], view, thumbnail.frame.value, cb)
                        },
            )
        }
    }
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
    drawRoundRect(
        color = accent.copy(alpha = alpha * p),
        topLeft = Offset(-s, -s),
        size = Size(size.width + 2 * s, size.height + 2 * s),
        cornerRadius = CornerRadius(LensCorner.toPx() + s),
    )
}

internal fun DrawScope.drawThumbnailFrame(
    frame: VirtualScreen.Frame?,
    asleep: Boolean,
    held: Boolean = false,
) {
    if (frame != null) {
        val alpha =
            when {
                !asleep -> 1f
                held -> PausedAsleepFrameAlpha
                else -> AsleepFrameAlpha
            }
        drawFrame(
            frame,
            Rect(Offset.Zero, size),
            alpha = alpha,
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
    drawRoundRect(
        color = lerp(idleBorder, accent.copy(alpha = activeAlpha), pulse),
        topLeft = Offset(stroke / 2f, stroke / 2f),
        size = Size(size.width - stroke, size.height - stroke),
        cornerRadius = CornerRadius((corner.toPx() - stroke / 2f).coerceAtLeast(0f)),
        style = Stroke(stroke),
    )
}

@Composable
internal fun AgentDisplayStage(
    focus: OverlayFocus,
    screen: VirtualScreen,
    canvas: StageSize,
    touches: ActiveTouchFeed,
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
                        drawRoundRect(
                            color = if (held) accent.value.copy(alpha = 0.55f) else colors.fill8,
                            topLeft = Offset(stroke / 2f, stroke / 2f),
                            size = Size(size.width - stroke, size.height - stroke),
                            cornerRadius =
                                CornerRadius(
                                    (StageCanvasCorner.toPx() - stroke / 2f).coerceAtLeast(0f),
                                ),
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
            TouchEffects(touches, accent)
        }

        Spacer(Modifier.height(10.dp))

        StageControls(focus, hasFrame, onTakeOver) {
            openFullscreen(placement[0], view, frame.value, onFullscreen)
        }
    }
}

internal fun stageControlLabel(
    appName: String?,
    phase: OverlayPhase,
    hasFrame: Boolean,
): String? {
    val cleanApp = appName?.trim()?.takeIf { it.isNotEmpty() }
    val suffix =
        if (phase == OverlayPhase.CONTROLLING) Strings.overlayPhaseControlling()
        else Strings.overlayStageCanvas()
    return when {
        cleanApp != null -> "$cleanApp · $suffix"
        phase == OverlayPhase.CONTROLLING -> Strings.overlayPhaseControlling()
        hasFrame -> Strings.overlayStageCanvas()
        else -> null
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
        val label = stageControlLabel(focus.appName, phase, hasFrame)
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
        if (held) {
            StageActionPill(
                text = Strings.overlayResume(),
                onClick = {
                    if (phase == OverlayPhase.CONTROLLING) focus.resumeAuto() else focus.resume()
                },
                primary = true,
            )
            Spacer(Modifier.width(6.dp))
        } else {
            StageActionPill(text = Strings.overlayTakeOver(), onClick = onTakeOver)
            Spacer(Modifier.width(6.dp))
        }
        StageActionPill(text = Strings.overlayFullscreen(), onClick = onFullscreen)
    }
}

/** 保持视觉药丸尺寸与水平对齐不变，仅以透明点击盒将交互热区外扩至 ≥48×48dp。 */
@Composable
private fun StageActionPill(
    text: String,
    onClick: () -> Unit,
    primary: Boolean = false,
) {
    val colors = MiuixTheme.colorScheme
    val background = if (primary) colors.primary else colors.tonalFill
    val ink = if (primary) colors.onPrimary else colors.onBackground
    val interaction = remember { MutableInteractionSource() }
    Box(
        modifier =
            Modifier.layout { measurable, constraints ->
                    val minHit = 48.dp.roundToPx()
                    val visualH = 28.dp.roundToPx()
                    val childMinW = maxOf(constraints.minWidth, minHit)
                    val childMinH = maxOf(constraints.minHeight, minHit)
                    val childMaxW =
                        if (constraints.hasBoundedWidth) maxOf(constraints.maxWidth, childMinW)
                        else Constraints.Infinity
                    val childMaxH =
                        if (constraints.hasBoundedHeight) maxOf(constraints.maxHeight, childMinH)
                        else Constraints.Infinity
                    val placeable =
                        measurable.measure(
                            constraints.copy(
                                minWidth = childMinW,
                                maxWidth = childMaxW,
                                minHeight = childMinH,
                                maxHeight = childMaxH,
                            ),
                        )
                    val slotW = placeable.width.coerceIn(constraints.minWidth, constraints.maxWidth)
                    val slotH =
                        minOf(visualH, placeable.height)
                            .coerceIn(constraints.minHeight, constraints.maxHeight)
                    layout(slotW, slotH) {
                        placeable.placeRelative(
                            (slotW - placeable.width) / 2,
                            (slotH - placeable.height) / 2,
                        )
                    }
                }
                .clickable(
                    interactionSource = interaction,
                    indication = null,
                    role = Role.Button,
                    onClick = onClick,
                ),
        contentAlignment = Alignment.Center,
    ) {
        Box(
            modifier =
                Modifier.heightIn(min = 28.dp)
                    .widthIn(min = 28.dp)
                    .clip(CircleShape)
                    .background(background, CircleShape)
                    .padding(horizontal = 12.dp, vertical = 4.dp),
            contentAlignment = Alignment.Center,
        ) {
            Text(
                text = text,
                style = MiuixTheme.textStyles.footnote1,
                color = ink,
                maxLines = 1,
                overflow = TextOverflow.Ellipsis,
            )
        }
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
        frame?.let(::freezeFrame),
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

/** 虚拟屏多触控并发队列时间线：直接消费 1B [GestureMotionSpec] 与 [TouchMark] 共享契约（最多 4 并发，空队列零帧循环）。 */
internal object TouchMarkTimeline {
    const val MAX_CONCURRENT_MARKS = GestureMotionSpec.MAX_CONCURRENT_MARKS
    const val FRESH_TOUCH_WINDOW_MS = GestureMotionSpec.FRESH_TOUCH_WINDOW_MS

    fun prune(active: List<TouchMark>, nowUptimeMs: Long): List<TouchMark> {
        if (active.isEmpty()) return emptyList()
        var kept: ArrayList<TouchMark>? = null
        for (i in active.indices) {
            val mark = active[i]
            if (mark.isActiveAt(nowUptimeMs)) {
                kept?.add(mark)
            } else if (kept == null) {
                kept = ArrayList<TouchMark>(active.size - 1)
                for (j in 0 until i) kept.add(active[j])
            }
        }
        return kept ?: active
    }

    fun append(active: List<TouchMark>, next: TouchMark, nowUptimeMs: Long): List<TouchMark> {
        val pruned = prune(active, nowUptimeMs)
        if (nowUptimeMs - next.at >= FRESH_TOUCH_WINDOW_MS) return pruned
        if (!next.isActiveAt(nowUptimeMs)) return pruned
        val deduped = pruned.filterNot { it.sequence == next.sequence }
        val merged = deduped + next
        return if (merged.size > MAX_CONCURRENT_MARKS) {
            merged.takeLast(MAX_CONCURRENT_MARKS)
        } else {
            merged
        }
    }
}

internal class ActiveTouchFeed(
    val marks: State<List<TouchMark>>,
    val nowUptimeMs: State<Long>,
) {
    val latest: TouchMark?
        get() = marks.value.lastOrNull()
}

@Composable
internal fun rememberActiveTouchFeed(focus: OverlayFocus): ActiveTouchFeed {
    val lifecycleOwner = LocalLifecycleOwner.current
    val lifecycleState by lifecycleOwner.lifecycle.currentStateAsState()
    val started = lifecycleState.isAtLeast(Lifecycle.State.STARTED)
    val marks = remember(focus) { mutableStateOf<List<TouchMark>>(emptyList()) }
    val nowUptimeMs = remember(focus) { mutableLongStateOf(SystemClock.uptimeMillis()) }

    LaunchedEffect(focus, lifecycleOwner) {
        lifecycleOwner.lifecycle.repeatOnLifecycle(Lifecycle.State.STARTED) {
            focus.touches.collect { mark ->
                if (!mark.onAgentDisplay) return@collect
                val now = SystemClock.uptimeMillis()
                nowUptimeMs.longValue = now
                marks.value = TouchMarkTimeline.append(marks.value, mark, now)
            }
        }
    }

    val hasActiveMarks by remember(marks) { derivedStateOf { marks.value.isNotEmpty() } }
    // 空队列或退后台时零帧循环，仅在 STARTED 且有活跃触点时按帧推进
    LaunchedEffect(focus, started, hasActiveMarks) {
        if (!started || !hasActiveMarks) return@LaunchedEffect
        while (isActive && marks.value.isNotEmpty()) {
            withFrameNanos {
                val now = SystemClock.uptimeMillis()
                nowUptimeMs.longValue = now
                val remaining = TouchMarkTimeline.prune(marks.value, now)
                if (remaining !== marks.value) marks.value = remaining
            }
        }
    }

    return remember(focus, marks, nowUptimeMs) { ActiveTouchFeed(marks, nowUptimeMs) }
}

@Composable
private fun TouchEffects(touches: ActiveTouchFeed, accent: State<Color>) {
    val active = touches.marks.value
    if (active.isEmpty()) return
    val swipeFrame = remember { GestureMotionSpec.MutableSwipeFrame() }
    val pressFrame = remember { GestureMotionSpec.MutablePressFrame() }
    Canvas(Modifier.fillMaxSize()) {
        val now = touches.nowUptimeMs.value
        val accentColor = accent.value
        for (mark in active) {
            val elapsedMs = (now - mark.at).coerceAtLeast(0L)
            if (mark.swipe || mark.isScrollAction) {
                GestureMotionSpec.sampleSwipeInto(
                    elapsedMs = elapsedMs,
                    gestureDurationMs = mark.durationMs,
                    isScrollAction = mark.isScrollAction,
                    out = swipeFrame,
                )
                if (!swipeFrame.finished) drawSwipeTrail(mark, swipeFrame, accentColor)
            } else {
                GestureMotionSpec.samplePressInto(
                    elapsedMs = elapsedMs,
                    longPress = mark.longPress,
                    gestureDurationMs = mark.durationMs,
                    out = pressFrame,
                )
                if (!pressFrame.finished) drawTapRipple(mark, pressFrame, accentColor)
            }
        }
    }
}

private fun DrawScope.drawTapRipple(
    mark: TouchMark,
    frame: GestureMotionSpec.MutablePressFrame,
    accent: Color,
) {
    val center = Offset(mark.x * size.width, mark.y * size.height)
    val baseRadius = (if (mark.longPress) 18.dp else 14.dp).toPx()
    val ringRadius = baseRadius * frame.ringRadiusRatio
    val alpha = frame.alpha.coerceIn(0f, 1f)
    if (frame.echoAlpha > 0.01f) {
        drawCircle(
            accent.copy(alpha = 0.28f * frame.echoAlpha),
            ringRadius * 1.24f,
            center,
            style = Stroke(1.2.dp.toPx()),
        )
    }
    drawCircle(accent.copy(alpha = 0.18f * alpha), ringRadius, center)
    drawCircle(
        accent.copy(alpha = 0.88f * alpha),
        ringRadius,
        center,
        style = Stroke(1.6.dp.toPx()),
    )
    drawCircle(
        accent.copy(alpha = 0.92f * alpha),
        (2.8.dp.toPx() * frame.scale).coerceAtLeast(1f),
        center,
    )
}

private fun DrawScope.drawSwipeTrail(
    mark: TouchMark,
    frame: GestureMotionSpec.MutableSwipeFrame,
    accent: Color,
) {
    val start = Offset(mark.x * size.width, mark.y * size.height)
    val end = Offset(mark.endX * size.width, mark.endY * size.height)
    val head = Offset(lerp(start.x, end.x, frame.progress), lerp(start.y, end.y, frame.progress))
    val tail =
        Offset(
            lerp(start.x, end.x, frame.tailStartFraction),
            lerp(start.y, end.y, frame.tailStartFraction),
        )
    val fade = frame.fade.coerceIn(0f, 1f)
    drawLine(accent.copy(alpha = 0.55f * fade), tail, head, 2.2.dp.toPx(), StrokeCap.Round)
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
        val grow = launch { progress.animateTo(1f, ZetaMotion.SpatialStandard) }
        snapshotFlow { progress.value }.first { it >= 0.97f }
        still = (latestLive?.value ?: latestInitial)?.let(::freezeFrame)
        latestOnFull()
        scaledDelay(HandoffHoldMs)
        grow.join()
        fade.animateTo(0f, ZetaMotion.EffectsStandard)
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

/** 冻结一帧用于过渡动画或淡出缓存；兼容零拷贝 [Bitmap.Config.HARDWARE] 位图，先转软件 ARGB_8888 再裁剪。 */
internal fun freezeFrame(frame: VirtualScreen.Frame): VirtualScreen.Frame = runCatching {
    val src = frame.bitmap
    if (src.isRecycled) return@runCatching frame
    val copy =
        if (src.config == Bitmap.Config.HARDWARE) {
            val software = src.copy(Bitmap.Config.ARGB_8888, false) ?: return@runCatching frame
            if (software.width == frame.width && software.height == frame.height) {
                software
            } else {
                try {
                    Bitmap.createBitmap(
                        software,
                        0,
                        0,
                        minOf(frame.width, software.width),
                        minOf(frame.height, software.height),
                    )
                } finally {
                    software.recycle()
                }
            }
        } else {
            Bitmap.createBitmap(
                src,
                0,
                0,
                minOf(frame.width, src.width),
                minOf(frame.height, src.height),
            )
        }
    VirtualScreen.Frame(copy, copy.width, copy.height, frame.sequence)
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
        pulse.animateTo(0f, ZetaMotion.EffectsFast)
    }
    return pulse.asState()
}

private const val FreshTouchMs = TouchMarkTimeline.FRESH_TOUCH_WINDOW_MS

private const val HandoffHoldMs = 450L

internal val MicroLensWidth = 18.dp
private val LensCorner = ZetaCorner.Compact
private val LensShape = RoundedCornerShape(LensCorner)
private val StageCanvasCorner = ZetaCorner.Card
private val StageCanvasShape = RoundedCornerShape(StageCanvasCorner)
