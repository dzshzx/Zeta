package com.dzshzx.zeta.ui.components

import android.view.RoundedCorner
import androidx.compose.animation.AnimatedVisibility
import androidx.compose.animation.EnterTransition
import androidx.compose.animation.ExitTransition
import androidx.compose.animation.core.MutableTransitionState
import androidx.compose.animation.core.VisibilityThreshold
import androidx.compose.animation.fadeOut
import androidx.compose.animation.slideInHorizontally
import androidx.compose.animation.slideOutHorizontally
import androidx.compose.foundation.background
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.runtime.Composable
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.runtime.DisposableEffect
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.ProvidableCompositionLocal
import androidx.compose.runtime.SideEffect
import androidx.compose.runtime.compositionLocalOf
import androidx.compose.runtime.derivedStateOf
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.rememberUpdatedState
import androidx.compose.runtime.setValue
import androidx.compose.runtime.snapshots.Snapshot
import androidx.compose.runtime.withFrameNanos
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.drawBehind
import androidx.compose.ui.draw.drawWithCache
import androidx.compose.ui.draw.drawWithContent
import androidx.compose.ui.focus.onFocusChanged
import androidx.compose.ui.geometry.CornerRadius
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.geometry.Size
import androidx.compose.ui.graphics.Brush
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.RectangleShape
import androidx.compose.ui.graphics.Shape
import androidx.compose.ui.graphics.drawscope.Stroke
import androidx.compose.ui.graphics.graphicsLayer
import androidx.compose.ui.input.pointer.PointerEventPass
import androidx.compose.ui.input.pointer.PointerEventType
import androidx.compose.ui.input.pointer.PointerInputScope
import androidx.compose.ui.input.pointer.pointerInput
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.platform.LocalFocusManager
import androidx.compose.ui.platform.LocalView
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.IntOffset
import androidx.compose.ui.unit.dp
import androidx.navigationevent.NavigationEvent
import androidx.navigationevent.compose.LocalNavigationEventDispatcherOwner
import com.dzshzx.zeta.ui.components.miuix.SolidSurface
import kotlin.math.roundToInt
import kotlin.math.tanh
import kotlinx.coroutines.Job
import kotlinx.coroutines.launch
import top.yukonga.miuix.kmp.theme.MiuixTheme

/**
 * 盖在下面那页上的一层整页：从右侧滑入，触摸不漏到下面那页。 [onBack] 不为空时，打开期间返回手势交给它并支持跟手预测性返回； 它先于页面内容注册，页面里再往下的一层先收到返回键。
 * 应用里一层层盖上去的页面（聊天页上的页面栈、设置的子页、页面里再往下的一层）都用它。
 */
@Composable
fun SlideInPage(
    visible: Boolean,
    onBack: (() -> Unit)? = null,
    content: @Composable () -> Unit,
) {
    val state = remember { MutableTransitionState(visible) }
    state.targetState = visible
    SlideInPage(state, onBack, content = content)
}

/**
 * 带值的 [SlideInPage]：[value] 不为空时打开，内容拿到这个值。关掉（[value] 变空）后退场动画期间仍用最后一个非空值画， 页面不会先变空再滑走。[value]
 * 从一个值直接换成另一个值时页面不重放动画，内容原地换成新值的。
 */
@Composable
fun <T : Any> SlideInPage(
    value: T?,
    onBack: (() -> Unit)? = null,
    content: @Composable (T) -> Unit,
) {
    val shown = rememberRetained(value)
    SlideInPage(visible = value != null, onBack = onBack) { shown?.let { content(it) } }
}

/**
 * 由 [state] 管显示和动画的 [SlideInPage]：要知道退场动画什么时候放完时用。
 *
 * 退场动画期间（目标是收起）页面还画着，但不再接受输入：触摸在最先的 Initial 阶段整个消费掉，页面里的焦点清掉； 页面内容从 [LocalPageLeaving] 读到真。 当提供
 * [onBack] 时，启用跟手预测性返回并通过 [onBackScrubChange] 通知宿主提前解除底层遮挡。
 */
@Composable
fun SlideInPage(
    state: MutableTransitionState<Boolean>,
    onBack: (() -> Unit)? = null,
    onBackScrubChange: ((Boolean) -> Unit)? = null,
    content: @Composable () -> Unit,
) {
    val exiting = !state.targetState && (state.currentState || !state.isIdle)
    val navIsolated = LocalPageNavigationIsolated.current
    val parentLeaving = LocalPageLeaving.current
    val backDisabled = onBack == null || navIsolated || parentLeaving
    val back = rememberPredictiveBackProgress()
    var gestureInProgress by remember { mutableStateOf(false) }
    var scrubAllowed by remember { mutableStateOf(false) }
    val pendingReset = remember { JobHolder() }
    val exitDirection = remember { ExitDirectionLatch(initialTarget = state.targetState) }
    val scrubReporter = remember { ScrubReporter() }
    val scope = rememberCoroutineScope()
    val latestOnBack by rememberUpdatedState(onBack)
    val latestScrubChange by rememberUpdatedState(onBackScrubChange)
    fun reportScrubbing(active: Boolean) {
        scrubReporter.report(active, latestScrubChange)
    }
    fun syncScrubbing() {
        reportScrubbing((gestureInProgress && scrubAllowed) || back.progress > 0.001f)
    }

    PredictiveBackHandler(
        enabled = state.targetState && onBack != null,
        onEvent = { event ->
            pendingReset.cancel()
            val starting = !gestureInProgress
            if (starting) {
                scrubAllowed = state.currentState
                gestureInProgress = true
                if (scrubAllowed) reportScrubbing(true)
            }
            if (scrubAllowed) {
                exitDirection.markScrubbed()
                back.update(event.progress, event.swipeEdge, event.touchY, resetAnchor = starting)
            }
        },
        onCancel = {
            gestureInProgress = false
            scrubAllowed = false
            pendingReset.cancel()
            if (state.targetState) {
                exitDirection.clearScrubbed()
                if (back.progress > 0f) {
                    back.settleToZero(ZetaMotion.SpatialSnappy)
                }
            }
            syncScrubbing()
        },
        onBack = {
            gestureInProgress = false
            scrubAllowed = false
            pendingReset.cancel()
            back.cancel()
            syncScrubbing()
            if (state.targetState) {
                latestOnBack?.invoke()
                // 若 onBack 未关闭页面（如弹出未保存确认框），下一帧柔和回弹归位；已退场则保持当前缩进卡片姿态无缝续播滑出。
                pendingReset.job = scope.launch {
                    withFrameNanos {}
                    if (state.targetState && !gestureInProgress && back.progress > 0f) {
                        exitDirection.clearScrubbed()
                        back.settleToZero(ZetaMotion.SpatialSnappy)
                    }
                }
            }
        },
    )
    BackHandler(enabled = exiting && onBack != null) {}
    LaunchedEffect(backDisabled, parentLeaving) {
        if (backDisabled) {
            pendingReset.cancel()
            gestureInProgress = false
            scrubAllowed = false
            if (state.targetState) {
                exitDirection.clearScrubbed()
                if (parentLeaving) {
                    back.cancel()
                } else {
                    back.settleToZero(ZetaMotion.SpatialSnappy)
                }
            }
            syncScrubbing()
        } else if (state.targetState && !gestureInProgress && back.progress > 0f) {
            pendingReset.cancel()
            back.settleToZero(ZetaMotion.SpatialSnappy)
            syncScrubbing()
        }
    }

    LaunchedEffect(state.targetState) {
        if (!state.targetState) {
            gestureInProgress = false
            scrubAllowed = false
            pendingReset.cancel()
            back.cancel()
        } else if (!gestureInProgress && back.progress > 0f) {
            pendingReset.cancel()
            back.settleToZero(ZetaMotion.SpatialSnappy)
        }
        syncScrubbing()
    }
    val hiddenIdle = !state.targetState && !state.currentState && state.isIdle
    LaunchedEffect(hiddenIdle) {
        if (hiddenIdle) {
            if (back.progress != 0f || back.swipeEdge != NavigationEvent.EDGE_NONE) {
                pendingReset.cancel()
                back.snapZero()
            }
            syncScrubbing()
        }
    }

    val hasBackProgress by remember { derivedStateOf { back.progress > 0.001f } }
    val scrubbing by remember {
        derivedStateOf { (gestureInProgress && scrubAllowed) || hasBackProgress }
    }
    SideEffect { reportScrubbing(scrubbing) }
    DisposableEffect(Unit) { onDispose { reportScrubbing(false) } }

    val leaving = !state.targetState || parentLeaving
    val surfaceColor = MiuixTheme.colorScheme.surface
    val dark = MiuixTheme.colorScheme.isDark
    val view = LocalView.current
    val density = LocalDensity.current
    val topLeftCornerPx =
        view.rootWindowInsets?.getRoundedCorner(RoundedCorner.POSITION_TOP_LEFT)?.radius ?: 0
    val maxCardCorner =
        remember(topLeftCornerPx, density) {
            if (topLeftCornerPx > 0) {
                with(density) { (topLeftCornerPx.toDp() * 0.92f).coerceIn(28.dp, 44.dp) }
            } else {
                BackScrubFallbackCorner
            }
        }
    val clipShapeCache = remember { CachedScrubCardShape() }
    val rimBrush = SolidSurface.specularRimBrush()
    // 对齐 Telegram 预测性返回：全程保持稳重底层压暗（浅色 ~26%–32%、深色 ~39%–48%），让浅色卡片与底页一眼分离
    val maxScrimAlpha = if (dark) 0.48f else 0.32f
    AnimatedVisibility(
        visible = state.targetState && hasBackProgress,
        enter = EnterTransition.None,
        exit = fadeOut(ZetaMotion.EffectsStandard),
    ) {
        Box(
            Modifier.fillMaxSize().drawBehind {
                val p = back.progress
                val rampIn = (p / 0.15f).coerceIn(0f, 1f)
                val alpha = maxScrimAlpha * rampIn * (1f - p * 0.18f)
                if (alpha > 0.001f) drawRect(Color.Black, alpha = alpha)
            },
        )
    }
    val exitLeft =
        exitDirection.resolve(
            targetState = state.targetState,
            hiddenIdle = hiddenIdle,
            shouldExitLeft = {
                Snapshot.withoutReadObservation {
                    !back.isSettling &&
                        back.progress > 0.001f &&
                        back.swipeEdge == NavigationEvent.EDGE_RIGHT
                }
            },
        )
    val pageExit = if (exitLeft) PageExitLeft else PageExitRight
    AnimatedVisibility(visibleState = state, enter = PageEnter, exit = pageExit) {
        var focused by remember { mutableStateOf(false) }
        val focusManager = LocalFocusManager.current
        LaunchedEffect(leaving) { if (leaving && focused) focusManager.clearFocus(force = true) }
        val shadowAmbient = Color.Black.copy(alpha = if (dark) 0.50f else 0.18f)
        val shadowSpot = Color.Black.copy(alpha = if (dark) 0.65f else 0.28f)
        Box(
            Modifier.fillMaxSize()
                .drawWithCache {
                    val shadowW = PageEdgeShadowWidth.toPx()
                    val edgeAlpha = if (dark) 0.28f else 0.10f
                    val edgeShadowBrush =
                        Brush.horizontalGradient(
                            0f to Color.Transparent,
                            0.65f to Color.Black.copy(alpha = edgeAlpha * 0.35f),
                            1f to Color.Black.copy(alpha = edgeAlpha),
                            startX = -shadowW,
                            endX = 0f,
                        )
                    onDrawBehind {
                        if (back.progress <= 0.001f && !state.isIdle) {
                            drawRect(
                                brush = edgeShadowBrush,
                                topLeft = Offset(-shadowW, 0f),
                                size = Size(shadowW, size.height),
                            )
                        }
                    }
                }
                .pointerInput(leaving) {
                    if (leaving) {
                        swallowAll()
                    } else {
                        // 系统返回手势进行中时输入被系统截走；若页面本身收到新按下事件且仍卡在缩小态，
                        // 说明系统丢了 onBackCancelled，这里无消费自愈弹回全屏。
                        awaitPointerEventScope {
                            while (true) {
                                val event = awaitPointerEvent(PointerEventPass.Initial)
                                if (
                                    event.type == PointerEventType.Press &&
                                        state.targetState &&
                                        !back.isSettling &&
                                        ((gestureInProgress && scrubAllowed) || hasBackProgress)
                                ) {
                                    gestureInProgress = false
                                    scrubAllowed = false
                                    exitDirection.clearScrubbed()
                                    pendingReset.cancel()
                                    back.settleToZero(ZetaMotion.SpatialSnappy)
                                    syncScrubbing()
                                }
                            }
                        }
                    }
                },
        ) {
            Box(
                Modifier.fillMaxSize()
                    .graphicsLayer {
                        val p = back.progress
                        if (p > 0.001f) {
                            val scale = 1f - BackScrubScaleFraction * p
                            scaleX = scale
                            scaleY = scale
                            // 左右缘顺手方向偏移，并严格限制最大位移确保四角完整留在屏内（对侧保留 8dp 细缝）
                            val dir = if (back.swipeEdge == NavigationEvent.EDGE_RIGHT) -1f else 1f
                            val insetX = size.width * (1f - scale) / 2f
                            val maxShiftX = (insetX - BackScrubFarEdgeGap.toPx()).coerceAtLeast(0f)
                            translationX = dir * maxShiftX
                            // 纵向同时响应「初始触发高度」与「跟手上下拖动」，直接走满 (insetY - 8dp) 全行程，
                            // 且因 insetY 本身随 p 线性展开，不再叠乘第二层 p，确保触发偏置与跟手幅度鲜明又不越界。
                            val insetY = size.height * (1f - scale) / 2f
                            val maxShiftY = (insetY - BackScrubFarEdgeGap.toPx()).coerceAtLeast(0f)
                            val anchorOffset =
                                if (back.initialTouchY.isFinite() && size.height > 0f) {
                                    back.initialTouchY - size.height * 0.5f
                                } else {
                                    0f
                                }
                            val combinedY =
                                anchorOffset * BackScrubAnchorWeight +
                                    back.touchDeltaY * BackScrubDragWeight
                            val yNorm =
                                if (size.height > 0f) {
                                    combinedY / (size.height * BackScrubVerticalRange)
                                } else {
                                    0f
                                }
                            translationY = maxShiftY * tanh(yNorm.toDouble()).toFloat()
                            val cornerProgress = (p * 4f).coerceAtMost(1f)
                            shape = clipShapeCache.forProgress(cornerProgress, maxCardCorner)
                            clip = true
                            shadowElevation =
                                BackScrubShadowElevation.toPx() * (p * 2.5f).coerceAtMost(1f)
                            ambientShadowColor = shadowAmbient
                            spotShadowColor = shadowSpot
                        } else {
                            scaleX = 1f
                            scaleY = 1f
                            translationX = 0f
                            translationY = 0f
                            shape = RectangleShape
                            clip = false
                            shadowElevation = 0f
                        }
                    }
                    .background(surfaceColor)
                    .drawWithContent {
                        drawContent()
                        val p = back.progress
                        if (p > 0.001f) {
                            val cornerProgress = (p * 4f).coerceAtMost(1f)
                            val cornerPx = scrubCardCornerDp(cornerProgress, maxCardCorner).toPx()
                            val strokePx = SolidSurface.RimWidth.dp.toPx()
                            drawRoundRect(
                                brush = rimBrush,
                                topLeft = Offset(strokePx / 2f, strokePx / 2f),
                                size = Size(size.width - strokePx, size.height - strokePx),
                                cornerRadius = CornerRadius(cornerPx, cornerPx),
                                style = Stroke(width = strokePx),
                            )
                        }
                    }
                    .onFocusChanged { focused = it.hasFocus },
            ) {
                val parentNavOwner = LocalNavigationEventDispatcherOwner.current
                val contentNavOwner =
                    if (parentNavOwner != null) {
                        rememberSyncNavigationEventDispatcherOwner(
                            enabled = !leaving,
                            parent = parentNavOwner,
                        )
                    } else {
                        null
                    }
                val contentNavIsolated = leaving || LocalPageNavigationIsolated.current
                if (contentNavOwner != null) {
                    CompositionLocalProvider(
                        LocalPageLeaving provides leaving,
                        LocalPageNavigationIsolated provides contentNavIsolated,
                        LocalNavigationEventDispatcherOwner provides contentNavOwner,
                        content = content,
                    )
                } else {
                    CompositionLocalProvider(
                        LocalPageLeaving provides leaving,
                        LocalPageNavigationIsolated provides contentNavIsolated,
                        content = content,
                    )
                }
            }
        }
    }
}

/**
 * 所在的 [SlideInPage] 正在退场：页面已经要关了，退场动画还在放。页面要在这段时间里保持关闭前那一刻的样子时读它（比如原对象刚被删掉、不该闪成新建页）。 不在
 * [SlideInPage] 里时为假。
 */
val LocalPageLeaving: ProvidableCompositionLocal<Boolean> = compositionLocalOf { false }

private class ScrubReporter {
    private var lastReported: Boolean? = null

    fun report(active: Boolean, callback: ((Boolean) -> Unit)?) {
        if (callback == null || lastReported == active) return
        lastReported = active
        callback(active)
    }
}

private class JobHolder(var job: Job? = null) {
    fun cancel() {
        job?.cancel()
        job = null
    }
}

private class ExitDirectionLatch(initialTarget: Boolean) {
    private var lastTarget: Boolean = initialTarget
    private var scrubbedSinceOpen: Boolean = false
    var exitLeft: Boolean = false
        private set

    fun markScrubbed() {
        scrubbedSinceOpen = true
    }

    fun clearScrubbed() {
        scrubbedSinceOpen = false
    }

    fun resolve(
        targetState: Boolean,
        hiddenIdle: Boolean,
        shouldExitLeft: () -> Boolean,
    ): Boolean {
        if (lastTarget && !targetState) {
            exitLeft = scrubbedSinceOpen && shouldExitLeft()
            scrubbedSinceOpen = false
        } else if (targetState || hiddenIdle) {
            exitLeft = false
            if ((targetState && !lastTarget) || hiddenIdle) {
                scrubbedSinceOpen = false
            }
        }
        lastTarget = targetState
        return exitLeft
    }
}

private fun scrubCardCornerDp(progress: Float, maxCorner: Dp): Dp {
    if (progress <= 0f) return 0.dp
    return (maxCorner.value * progress.coerceIn(0f, 1f)).roundToInt().coerceAtLeast(1).dp
}

private class CachedScrubCardShape {
    private var lastDp = -1
    private var cached: Shape = RectangleShape

    fun forProgress(progress: Float, maxCorner: Dp): Shape {
        if (progress <= 0f) return RectangleShape
        val radiusDp = scrubCardCornerDp(progress, maxCorner).value.toInt()
        if (radiusDp != lastDp) {
            lastDp = radiusDp
            cached = RoundedCornerShape(radiusDp.dp)
        }
        return cached
    }
}

internal fun Modifier.swallowPointerWhen(enabled: Boolean): Modifier =
    pointerInput(enabled) { if (enabled) swallowAll() }

internal suspend fun PointerInputScope.swallowAll(): Unit = awaitPointerEventScope {
    while (true) {
        awaitPointerEvent(PointerEventPass.Initial).changes.forEach { it.consume() }
    }
}

private const val BackScrubScaleFraction = 0.16f
private val BackScrubFarEdgeGap = 8.dp
private const val BackScrubAnchorWeight = 0.70f
private const val BackScrubDragWeight = 1.25f
private const val BackScrubVerticalRange = 0.22f
private val BackScrubFallbackCorner = 36.dp
private val BackScrubShadowElevation = 20.dp
private val PageEdgeShadowWidth = 14.dp

private val PageEnter: EnterTransition =
    slideInHorizontally(ZetaMotion.spatialStandard(IntOffset.VisibilityThreshold)) { it }
private val PageExitRight: ExitTransition =
    slideOutHorizontally(ZetaMotion.spatialStandardExit(IntOffset.VisibilityThreshold)) {
        (it * 1.12f).roundToInt()
    }
private val PageExitLeft: ExitTransition =
    slideOutHorizontally(ZetaMotion.spatialStandardExit(IntOffset.VisibilityThreshold)) {
        -(it * 1.12f).roundToInt()
    }
