package com.dzshzx.zeta.ui.components

import androidx.compose.animation.core.AnimationSpec
import androidx.compose.animation.core.animate
import androidx.compose.runtime.Composable
import androidx.compose.runtime.DisposableEffect
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.Stable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableFloatStateOf
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.rememberUpdatedState
import androidx.compose.runtime.setValue
import androidx.compose.runtime.snapshotFlow
import androidx.compose.ui.platform.LocalWindowInfo
import androidx.lifecycle.Lifecycle
import androidx.lifecycle.LifecycleEventObserver
import androidx.lifecycle.compose.LocalLifecycleOwner
import androidx.navigationevent.NavigationEvent
import androidx.navigationevent.NavigationEventDispatcher
import androidx.navigationevent.NavigationEventInfo
import androidx.navigationevent.NavigationEventTransitionState
import androidx.navigationevent.compose.LocalNavigationEventDispatcherOwner
import androidx.navigationevent.compose.NavigationBackHandler
import androidx.navigationevent.compose.rememberNavigationEventState
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.CoroutineStart
import kotlinx.coroutines.Job
import kotlinx.coroutines.launch

@Stable
internal class PredictiveBackProgressState(private val scope: CoroutineScope) {
    var progress by mutableFloatStateOf(0f)
        private set

    var swipeEdge by mutableIntStateOf(NavigationEvent.EDGE_NONE)
        private set

    var initialTouchY by mutableFloatStateOf(Float.NaN)
        private set

    var touchDeltaY by mutableFloatStateOf(0f)
        private set

    private var settleJob: Job? = null

    val isSettling: Boolean
        get() = settleJob?.isActive == true

    fun update(
        value: Float,
        edge: Int = swipeEdge,
        touchY: Float = Float.NaN,
        resetAnchor: Boolean = false,
    ) {
        val interruptedSettle = isSettling
        settleJob?.cancel()
        settleJob = null
        val p = clampProgress(value)
        if (resetAnchor || interruptedSettle) {
            initialTouchY = if (touchY.isFinite() && touchY > 0f) touchY else Float.NaN
            touchDeltaY = 0f
        } else if (touchY.isFinite() && touchY > 0f) {
            if (!initialTouchY.isFinite()) {
                initialTouchY = touchY
                touchDeltaY = 0f
            } else {
                touchDeltaY = touchY - initialTouchY
            }
        }
        swipeEdge = edge
        progress = p
    }

    fun snapZero() {
        settleJob?.cancel()
        settleJob = null
        progress = 0f
        touchDeltaY = 0f
        swipeEdge = NavigationEvent.EDGE_NONE
        initialTouchY = Float.NaN
    }

    fun settleToZero(spec: AnimationSpec<Float> = ZetaMotion.SpatialSnappy) {
        settleJob?.cancel()
        val startP = clampProgress(progress)
        val startDy = touchDeltaY
        if (startP == 0f && startDy == 0f) {
            progress = 0f
            touchDeltaY = 0f
            initialTouchY = Float.NaN
            settleJob = null
            return
        }
        var job: Job? = null
        job = scope.launch {
            try {
                if (currentMotionScale() <= 0f) {
                    progress = 0f
                    touchDeltaY = 0f
                    initialTouchY = Float.NaN
                    return@launch
                }
                animate(1f, 0f, animationSpec = spec) { factor, _ ->
                    val f = factor.coerceIn(0f, 1f)
                    progress = clampProgress(startP * f)
                    touchDeltaY = startDy * f
                }
                progress = 0f
                touchDeltaY = 0f
                initialTouchY = Float.NaN
            } finally {
                if (settleJob === job) settleJob = null
            }
        }
        settleJob = job
    }

    fun cancel() {
        settleJob?.cancel()
        settleJob = null
    }
}

@Composable
internal fun rememberPredictiveBackProgress(): PredictiveBackProgressState {
    val scope = rememberCoroutineScope()
    return remember(scope) { PredictiveBackProgressState(scope) }
}

private class PredictiveBackGestureTracker {
    var inProgress: Boolean = false
    var settled: Boolean = false
    var generation: Int = 0
    var disposed: Boolean = false
    var progressJob: Job? = null

    fun cancelProgressJob() {
        progressJob?.cancel()
        progressJob = null
    }

    fun reset() {
        cancelProgressJob()
        inProgress = false
        settled = true
        generation++
    }

    fun cancelIfActive(onCancel: () -> Unit) {
        cancelProgressJob()
        if (!inProgress) return
        inProgress = false
        if (!settled) {
            settled = true
            generation++
            onCancel()
        }
    }
}

/**
 * 预测性返回处理：[enabled] 为真且未被页面导航隔离时接管返回手势，在手势拖曳期经 [onProgress] 持续透出归一化进度（`0f..1f`）与边缘方向， 取消时回调
 * [onCancel]，提交完成时回调 [onBack]。当系统手势异常中断直接回到 `Idle` 而未触发 `onBackCancelled` 时兜底复位，防止页面卡死在半途。 外部将
 * [enabled] 置假、父级导航隔离或组件离树仅重置追踪器并取消挂起中的 [onProgress] 协程，不误派发 [onCancel] 或 [onBack]。
 */
@Composable
fun PredictiveBackHandler(
    enabled: Boolean = true,
    onProgress: suspend (progress: Float, edge: Int) -> Unit = { _, _ -> },
    onEvent: (suspend (NavigationEvent) -> Unit)? = null,
    onCancel: () -> Unit = {},
    onBack: () -> Unit,
) {
    val state = rememberNavigationEventState(NavigationEventInfo.None)
    val effectiveEnabled = enabled && !LocalPageNavigationIsolated.current
    val latestEnabled by rememberUpdatedState(effectiveEnabled)
    val latestNavDispatcher by
        rememberUpdatedState(LocalNavigationEventDispatcherOwner.current?.navigationEventDispatcher)
    val latestProgress by rememberUpdatedState(onProgress)
    val latestEvent by rememberUpdatedState(onEvent)
    val latestCancel by rememberUpdatedState(onCancel)
    val latestBack by rememberUpdatedState(onBack)
    val tracker = remember { PredictiveBackGestureTracker() }
    LaunchedEffect(state, effectiveEnabled) {
        if (!effectiveEnabled) {
            tracker.reset()
            return@LaunchedEffect
        }
        snapshotFlow { state.transitionState }
            .collect { transition ->
                if (
                    transition is NavigationEventTransitionState.InProgress &&
                        transition.direction == NavigationEventTransitionState.TRANSITIONING_BACK
                ) {
                    if (
                        !isBackHandlerActive(latestEnabled, tracker.disposed, latestNavDispatcher)
                    ) {
                        tracker.reset()
                        return@collect
                    }
                    // 同步 onBackCompleted/onBackCancelled 可能已将 transitionState 切回 Idle，丢弃排队的过期
                    // InProgress
                    if (state.transitionState != transition) return@collect
                    val gen = tracker.generation
                    tracker.inProgress = true
                    tracker.settled = false
                    val event = transition.latestEvent
                    tracker.cancelProgressJob()
                    var job: Job? = null
                    job =
                        launch(start = CoroutineStart.UNDISPATCHED) {
                            try {
                                if (
                                    tracker.generation == gen &&
                                        isBackHandlerActive(
                                            latestEnabled,
                                            tracker.disposed,
                                            latestNavDispatcher,
                                        )
                                ) {
                                    latestEvent?.invoke(event)
                                }
                                if (
                                    tracker.generation == gen &&
                                        isBackHandlerActive(
                                            latestEnabled,
                                            tracker.disposed,
                                            latestNavDispatcher,
                                        )
                                ) {
                                    latestProgress(clampProgress(event.progress), event.swipeEdge)
                                }
                            } finally {
                                if (job != null && tracker.progressJob === job) {
                                    tracker.progressJob = null
                                }
                            }
                        }
                    if (tracker.generation == gen && job.isActive) {
                        tracker.progressJob = job
                    } else if (job.isActive) {
                        job.cancel()
                    }
                } else {
                    if (isBackHandlerActive(latestEnabled, tracker.disposed, latestNavDispatcher)) {
                        tracker.cancelIfActive(latestCancel)
                    } else {
                        tracker.reset()
                    }
                }
            }
    }
    // 截屏、录屏浮窗、下拉通知栏或系统中断手势时，HyperOS 可能丢失 onBackCancelled 且状态停在 InProgress；
    // 仅在 effectiveEnabled 时订阅窗口失焦与生命周期，后台/失焦时兜底取消，避免页面长期卡在缩小偏移态。
    if (effectiveEnabled) {
        val windowInfo = LocalWindowInfo.current
        LaunchedEffect(windowInfo) {
            snapshotFlow { windowInfo.isWindowFocused }
                .collect { focused ->
                    if (
                        !focused &&
                            isBackHandlerActive(
                                latestEnabled,
                                tracker.disposed,
                                latestNavDispatcher,
                            )
                    ) {
                        tracker.cancelIfActive(latestCancel)
                    }
                }
        }
        val lifecycleOwner = LocalLifecycleOwner.current
        DisposableEffect(lifecycleOwner) {
            val observer = LifecycleEventObserver { _, event ->
                if (
                    (event == Lifecycle.Event.ON_PAUSE || event == Lifecycle.Event.ON_STOP) &&
                        isBackHandlerActive(latestEnabled, tracker.disposed, latestNavDispatcher)
                ) {
                    tracker.cancelIfActive(latestCancel)
                }
            }
            lifecycleOwner.lifecycle.addObserver(observer)
            onDispose { lifecycleOwner.lifecycle.removeObserver(observer) }
        }
    }
    NavigationBackHandler(
        state = state,
        isBackEnabled = effectiveEnabled,
        onBackCancelled = {
            tracker.cancelProgressJob()
            tracker.inProgress = false
            tracker.generation++
            if (!isBackHandlerActive(latestEnabled, tracker.disposed, latestNavDispatcher)) {
                tracker.settled = true
            } else if (!tracker.settled) {
                tracker.settled = true
                latestCancel()
            }
        },
        onBackCompleted = {
            tracker.reset()
            if (!isBackHandlerActive(latestEnabled, tracker.disposed, latestNavDispatcher)) {
                return@NavigationBackHandler
            }
            latestBack()
        },
    )
    // 必须紧置于 NavigationBackHandler 之后：Compose 按反序执行 onForgotten，确保离树时先置 disposed 再由
    // NavigationBackHandler 注销触发同步 onBackCancelled，从而区分真实手势取消与组件离树。
    DisposableEffect(Unit) {
        onDispose {
            tracker.disposed = true
            tracker.cancelProgressJob()
        }
    }
}

private fun isBackHandlerActive(
    enabled: Boolean,
    disposed: Boolean,
    dispatcher: NavigationEventDispatcher?,
): Boolean = enabled && !disposed && dispatcher?.isEnabled != false

private fun clampProgress(value: Float): Float =
    if (value.isFinite()) value.coerceIn(0f, 1f) else 0f

/** 返回键（返回手势）在 [enabled] 且未被页面导航隔离时交给 [onBack]。 */
@Composable
fun BackHandler(enabled: Boolean = true, onBack: () -> Unit) {
    val effectiveEnabled = enabled && !LocalPageNavigationIsolated.current
    val latestEnabled by rememberUpdatedState(effectiveEnabled)
    val latestNavDispatcher by
        rememberUpdatedState(LocalNavigationEventDispatcherOwner.current?.navigationEventDispatcher)
    val latestOnBack by rememberUpdatedState(onBack)
    NavigationBackHandler(
        state = rememberNavigationEventState(NavigationEventInfo.None),
        isBackEnabled = effectiveEnabled,
        onBackCompleted = {
            if (latestEnabled && latestNavDispatcher?.isEnabled != false) {
                latestOnBack()
            }
        },
    )
}
