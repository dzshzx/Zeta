package com.dzshzx.zeta.ui.components

import androidx.compose.animation.core.AnimationSpec
import androidx.compose.animation.core.animate
import androidx.compose.runtime.Composable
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
import androidx.navigationevent.NavigationEventInfo
import androidx.navigationevent.NavigationEventTransitionState
import androidx.navigationevent.compose.NavigationBackHandler
import androidx.navigationevent.compose.rememberNavigationEventState
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Job
import kotlinx.coroutines.launch

@Stable
internal class PredictiveBackProgressState(private val scope: CoroutineScope) {
    var progress by mutableFloatStateOf(0f)
        private set

    var swipeEdge by mutableIntStateOf(0)
        private set

    private var settleJob: Job? = null

    fun update(value: Float, edge: Int = swipeEdge) {
        settleJob?.cancel()
        settleJob = null
        swipeEdge = edge
        progress = clampProgress(value)
    }

    fun snapZero() {
        settleJob?.cancel()
        settleJob = null
        progress = 0f
    }

    fun settleToZero(spec: AnimationSpec<Float> = ZetaMotion.SpatialSnappy) {
        settleJob?.cancel()
        val start = clampProgress(progress)
        if (start == 0f) {
            progress = 0f
            settleJob = null
            return
        }
        settleJob = scope.launch {
            if (currentMotionScale() <= 0f) {
                progress = 0f
                return@launch
            }
            animate(start, 0f, animationSpec = spec) { value, _ ->
                progress = clampProgress(value)
            }
            progress = 0f
        }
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
}

/**
 * 预测性返回处理：[enabled] 为真时接管返回手势，在手势拖曳期经 [onProgress] 持续透出归一化进度（`0f..1f`）与边缘方向， 取消时回调
 * [onCancel]，提交完成时回调 [onBack]。当系统手势异常中断直接回到 `Idle` 而未触发 `onBackCancelled` 时兜底复位，防止页面卡死在半途。
 */
@Composable
fun PredictiveBackHandler(
    enabled: Boolean = true,
    onProgress: suspend (progress: Float, edge: Int) -> Unit = { _, _ -> },
    onCancel: () -> Unit = {},
    onBack: () -> Unit,
) {
    val state = rememberNavigationEventState(NavigationEventInfo.None)
    val latestProgress by rememberUpdatedState(onProgress)
    val latestCancel by rememberUpdatedState(onCancel)
    val latestBack by rememberUpdatedState(onBack)
    val tracker = remember { PredictiveBackGestureTracker() }
    LaunchedEffect(state) {
        snapshotFlow { state.transitionState }
            .collect { transition ->
                if (
                    transition is NavigationEventTransitionState.InProgress &&
                        transition.direction == NavigationEventTransitionState.TRANSITIONING_BACK
                ) {
                    // 同步 onBackCompleted/onBackCancelled 可能已将 transitionState 切回 Idle，丢弃排队的过期
                    // InProgress
                    if (state.transitionState != transition) return@collect
                    val gen = tracker.generation
                    tracker.inProgress = true
                    tracker.settled = false
                    val event = transition.latestEvent
                    if (tracker.generation == gen) {
                        latestProgress(clampProgress(event.progress), event.swipeEdge)
                    }
                } else if (tracker.inProgress) {
                    tracker.inProgress = false
                    if (!tracker.settled) {
                        tracker.settled = true
                        tracker.generation++
                        latestCancel()
                    }
                }
            }
    }
    LaunchedEffect(enabled) {
        if (!enabled && tracker.inProgress && !tracker.settled) {
            tracker.inProgress = false
            tracker.settled = true
            tracker.generation++
            latestCancel()
        }
    }
    NavigationBackHandler(
        state = state,
        isBackEnabled = enabled,
        onBackCancelled = {
            tracker.inProgress = false
            tracker.generation++
            if (!tracker.settled) {
                tracker.settled = true
                latestCancel()
            }
        },
        onBackCompleted = {
            tracker.inProgress = false
            tracker.settled = true
            tracker.generation++
            latestBack()
        },
    )
}

private fun clampProgress(value: Float): Float =
    if (value.isFinite()) value.coerceIn(0f, 1f) else 0f

/** 返回键（返回手势）在 [enabled] 时交给 [onBack]。 */
@Composable
fun BackHandler(enabled: Boolean = true, onBack: () -> Unit) {
    NavigationBackHandler(
        state = rememberNavigationEventState(NavigationEventInfo.None),
        isBackEnabled = enabled,
        onBackCompleted = onBack,
    )
}
