package com.dzshzx.zeta.ui.components

import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.rememberUpdatedState
import androidx.compose.runtime.snapshotFlow
import androidx.navigationevent.NavigationEventInfo
import androidx.navigationevent.NavigationEventTransitionState
import androidx.navigationevent.compose.NavigationBackHandler
import androidx.navigationevent.compose.rememberNavigationEventState
import kotlinx.coroutines.flow.collectLatest

/**
 * 预测性返回处理：[enabled] 为真时接管返回手势，在手势拖曳期经 [onProgress] 持续透出归一化进度（`0f..1f`）与边缘方向， 取消时回调
 * [onCancel]，提交完成时回调 [onBack]。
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
    LaunchedEffect(state) {
        snapshotFlow { state.transitionState }
            .collectLatest { transition ->
                if (
                    transition is NavigationEventTransitionState.InProgress &&
                        transition.direction == NavigationEventTransitionState.TRANSITIONING_BACK
                ) {
                    val event = transition.latestEvent
                    latestProgress(event.progress.coerceIn(0f, 1f), event.swipeEdge)
                }
            }
    }
    NavigationBackHandler(
        state = state,
        isBackEnabled = enabled,
        onBackCancelled = { latestCancel() },
        onBackCompleted = { latestBack() },
    )
}

/** 返回键（返回手势）在 [enabled] 时交给 [onBack]。 */
@Composable
fun BackHandler(enabled: Boolean = true, onBack: () -> Unit) {
    NavigationBackHandler(
        state = rememberNavigationEventState(NavigationEventInfo.None),
        isBackEnabled = enabled,
        onBackCompleted = onBack,
    )
}
